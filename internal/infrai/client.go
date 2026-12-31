package infrai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
	MaxRetries int
	Sleep      func(context.Context, time.Duration) error
}

type APIError struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	Hint       string `json:"hint"`
	StatusCode int    `json:"-"`
}

func (e *APIError) Error() string {
	detail := e.Message
	if detail == "" {
		detail = e.Hint
	}
	if detail == "" {
		detail = "request rejected"
	}
	return fmt.Sprintf("Infrai %s: %s", e.Code, detail)
}

type envelope[T any] struct {
	OK       bool            `json:"ok"`
	Data     T               `json:"data"`
	Error    json.RawMessage `json:"error"`
	Metadata json.RawMessage `json:"metadata"`
}

type PresignResult struct {
	URL string `json:"url"`
}

func New(baseURL, apiKey string) *Client {
	return &Client{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		APIKey:     apiKey,
		HTTPClient: &http.Client{Timeout: 10 * time.Second},
		MaxRetries: 3,
		Sleep: func(ctx context.Context, d time.Duration) error {
			select {
			case <-time.After(d):
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	}
}

func (c *Client) EnsureBucket(ctx context.Context, bucket string) error {
	path := "/v1/storage/bucket/get/" + url.PathEscape(bucket)
	if err := c.call(ctx, http.MethodGet, path, nil, &struct{}{}); err == nil {
		return nil
	} else {
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound {
			return err
		}
	}

	body := struct {
		Name string `json:"name"`
	}{Name: bucket}
	return c.call(ctx, http.MethodPost, "/v1/storage/bucket/create", body, &struct{}{})
}

func (c *Client) VerifySession(ctx context.Context, sessionID string) error {
	// infrai.auth.session.verify keeps the session ID in the path.
	path := "/v1/auth/session/verify/" + url.PathEscape(sessionID)
	return c.call(ctx, http.MethodGet, path, nil, &struct{}{})
}

func (c *Client) ObjectExists(ctx context.Context, bucket, key string) (bool, error) {
	// A missing object is a successful response with found=false.
	var data struct {
		Found bool `json:"found"`
	}
	path := "/v1/storage/object/head/" + url.PathEscape(bucket) + "/" + url.PathEscape(key)
	if err := c.call(ctx, http.MethodGet, path, nil, &data); err != nil {
		return false, err
	}
	return data.Found, nil
}

func (c *Client) StorageObjectPresign(ctx context.Context, bucket, key string, expiresSeconds int) (PresignResult, error) {
	// infrai.storage.object.presign: bucket and key are path segments.
	body := struct {
		Op             string `json:"op"`
		ExpiresSeconds int    `json:"expires_seconds"`
	}{Op: "get", ExpiresSeconds: expiresSeconds}
	path := "/v1/storage/object/presign/" + url.PathEscape(bucket) + "/" + url.PathEscape(key)
	var result PresignResult
	err := c.call(ctx, http.MethodPost, path, body, &result)
	return result, err
}

func (c *Client) call(ctx context.Context, method, path string, body, out any) error {
	var encoded []byte
	var err error
	if body != nil {
		encoded, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
	}

	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, bytes.NewReader(encoded))
		if err != nil {
			return fmt.Errorf("build request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		res, err := c.HTTPClient.Do(req)
		if err != nil {
			return fmt.Errorf("send request: %w", err)
		}
		payload, readErr := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		res.Body.Close()
		if readErr != nil {
			return fmt.Errorf("read response: %w", readErr)
		}

		var env envelope[json.RawMessage]
		if err := json.Unmarshal(payload, &env); err != nil {
			return fmt.Errorf("decode response envelope (status %d): %w", res.StatusCode, err)
		}
		canRetry := method == http.MethodGet || strings.Contains(path, "/presign/")
		if res.StatusCode == http.StatusTooManyRequests && canRetry && attempt < c.MaxRetries {
			if err := c.Sleep(ctx, retryDelay(res.Header.Get("Retry-After"), attempt)); err != nil {
				return err
			}
			continue
		}
		if !env.OK {
			apiErr := &APIError{StatusCode: res.StatusCode}
			if len(env.Error) > 0 && string(env.Error) != "null" {
				if err := json.Unmarshal(env.Error, apiErr); err != nil {
					return fmt.Errorf("decode API error (status %d): %w", res.StatusCode, err)
				}
			}
			return apiErr
		}
		if res.StatusCode >= http.StatusInternalServerError {
			return fmt.Errorf("Infrai transport status %d", res.StatusCode)
		}
		if out == nil || len(env.Data) == 0 || string(env.Data) == "null" {
			return nil
		}
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("decode response data: %w", err)
		}
		return nil
	}
}

func retryDelay(header string, attempt int) time.Duration {
	if seconds, err := strconv.Atoi(header); err == nil && seconds >= 0 {
		return time.Duration(seconds) * time.Second
	}
	return time.Duration(1<<attempt) * 250 * time.Millisecond
}
