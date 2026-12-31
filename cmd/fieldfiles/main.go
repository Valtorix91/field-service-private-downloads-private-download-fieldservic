package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/infrai-examples/field-service-private-downloads/internal/fieldservice"
	"github.com/infrai-examples/field-service-private-downloads/internal/infrai"
)

const bucket = "field-service-private"

func main() {
	apiKey := os.Getenv("INFRAI_API_KEY")
	if apiKey == "" {
		log.Fatal("INFRAI_API_KEY is required")
	}
	baseURL := os.Getenv("INFRAI_BASE_URL")
	if baseURL == "" {
		baseURL = "https://api.infrai.cc"
	}

	client := infrai.New(baseURL, apiKey)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := client.EnsureBucket(ctx, bucket); err != nil {
		log.Fatalf("prepare private photo bucket: %v", err)
	}

	service := fieldservice.DownloadService{
		Gateway:        gatewayAdapter{client: client},
		Bucket:         bucket,
		ExpiresSeconds: 300,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /work-order-photo-links", downloadHandler(service))

	server := &http.Server{
		Addr:              ":8080",
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("field-service file gateway listening on %s", server.Addr)
	log.Fatal(server.ListenAndServe())
}

type gatewayAdapter struct {
	client *infrai.Client
}

func (g gatewayAdapter) VerifySession(ctx context.Context, sessionID string) error {
	return g.client.VerifySession(ctx, sessionID)
}

func (g gatewayAdapter) ObjectExists(ctx context.Context, bucket, key string) (bool, error) {
	return g.client.ObjectExists(ctx, bucket, key)
}

func (g gatewayAdapter) StorageObjectPresign(ctx context.Context, bucket, key string, expires int) (fieldservice.PresignResult, error) {
	result, err := g.client.StorageObjectPresign(ctx, bucket, key, expires)
	return fieldservice.PresignResult{URL: result.URL}, err
}

func downloadHandler(service fieldservice.DownloadService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		var req fieldservice.DownloadRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}

		grant, err := service.Grant(r.Context(), req)
		if err != nil {
			writeJSON(w, responseStatus(err), map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, grant)
	}
}

func responseStatus(err error) int {
	switch {
	case errors.Is(err, fieldservice.ErrInvalidRequest):
		return http.StatusBadRequest
	case errors.Is(err, fieldservice.ErrDispatchNotReady):
		return http.StatusConflict
	case errors.Is(err, fieldservice.ErrPhotoNotFound):
		return http.StatusNotFound
	}
	var apiErr *infrai.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode >= 400 && apiErr.StatusCode < 500 {
		return http.StatusForbidden
	}
	return http.StatusBadGateway
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("encode response: %v", err)
	}
}
