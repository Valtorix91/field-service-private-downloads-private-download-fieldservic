package fieldservice

import (
	"context"
	"errors"
	"fmt"
	"regexp"
)

var safeID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

var (
	ErrInvalidRequest   = errors.New("work order, photo, and session IDs are required")
	ErrDispatchNotReady = errors.New("dispatch status does not permit photo access")
	ErrPhotoNotFound    = errors.New("work-order photo not found")
)

type Gateway interface {
	VerifySession(context.Context, string) error
	ObjectExists(context.Context, string, string) (bool, error)
	StorageObjectPresign(context.Context, string, string, int) (PresignResult, error)
}

type PresignResult struct {
	URL string `json:"url"`
}

type DownloadRequest struct {
	WorkOrderID      string `json:"work_order_id"`
	PhotoID          string `json:"photo_id"`
	SessionID        string `json:"session_id"`
	DispatchStatus   string `json:"dispatch_status"`
	FollowUpRequired bool   `json:"follow_up_required"`
}

type DownloadGrant struct {
	WorkOrderID      string `json:"work_order_id"`
	DispatchStatus   string `json:"dispatch_status"`
	FollowUpRequired bool   `json:"follow_up_required"`
	DownloadURL      string `json:"download_url"`
	ExpiresSeconds   int    `json:"expires_seconds"`
}

type DownloadService struct {
	Gateway        Gateway
	Bucket         string
	ExpiresSeconds int
}

func (s DownloadService) Grant(ctx context.Context, req DownloadRequest) (DownloadGrant, error) {
	if !safeID.MatchString(req.WorkOrderID) || !safeID.MatchString(req.PhotoID) || !safeID.MatchString(req.SessionID) {
		return DownloadGrant{}, ErrInvalidRequest
	}
	if !downloadableStatus(req.DispatchStatus) {
		return DownloadGrant{}, ErrDispatchNotReady
	}
	if err := s.Gateway.VerifySession(ctx, req.SessionID); err != nil {
		return DownloadGrant{}, fmt.Errorf("verify technician session: %w", err)
	}

	key := "work-orders/" + req.WorkOrderID + "/photos/" + req.PhotoID + ".jpg"
	found, err := s.Gateway.ObjectExists(ctx, s.Bucket, key)
	if err != nil {
		return DownloadGrant{}, fmt.Errorf("check work-order photo: %w", err)
	}
	if !found {
		return DownloadGrant{}, ErrPhotoNotFound
	}
	result, err := s.Gateway.StorageObjectPresign(ctx, s.Bucket, key, s.ExpiresSeconds)
	if err != nil {
		return DownloadGrant{}, fmt.Errorf("sign work-order photo: %w", err)
	}
	return DownloadGrant{
		WorkOrderID:      req.WorkOrderID,
		DispatchStatus:   req.DispatchStatus,
		FollowUpRequired: req.FollowUpRequired,
		DownloadURL:      result.URL,
		ExpiresSeconds:   s.ExpiresSeconds,
	}, nil
}

func downloadableStatus(status string) bool {
	switch status {
	case "dispatched", "on_site", "completed":
		return true
	default:
		return false
	}
}
