package fieldservice

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type fakeGateway struct {
	found bool
	calls []string
}

func (f *fakeGateway) VerifySession(_ context.Context, sessionID string) error {
	f.calls = append(f.calls, "verify:"+sessionID)
	return nil
}

func (f *fakeGateway) ObjectExists(_ context.Context, bucket, key string) (bool, error) {
	f.calls = append(f.calls, "head:"+bucket+":"+key)
	return f.found, nil
}

func (f *fakeGateway) StorageObjectPresign(_ context.Context, bucket, key string, expires int) (PresignResult, error) {
	f.calls = append(f.calls, "presign:"+bucket+":"+key)
	return PresignResult{URL: "https://download.example/signed"}, nil
}

func TestDownloadDecision(t *testing.T) {
	tests := []struct {
		name      string
		status    string
		found     bool
		wantErr   error
		wantCalls []string
	}{
		{
			name:   "dispatched photo is granted after session and object checks",
			status: "dispatched",
			found:  true,
			wantCalls: []string{
				"verify:sess_7",
				"head:field-service-private:work-orders/wo_42/photos/photo_3.jpg",
				"presign:field-service-private:work-orders/wo_42/photos/photo_3.jpg",
			},
		},
		{
			name:    "scheduled work is denied before external calls",
			status:  "scheduled",
			found:   true,
			wantErr: ErrDispatchNotReady,
		},
		{
			name:    "missing photo is reported after verification",
			status:  "on_site",
			found:   false,
			wantErr: ErrPhotoNotFound,
			wantCalls: []string{
				"verify:sess_7",
				"head:field-service-private:work-orders/wo_42/photos/photo_3.jpg",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gateway := &fakeGateway{found: tt.found}
			service := DownloadService{Gateway: gateway, Bucket: "field-service-private", ExpiresSeconds: 300}
			grant, err := service.Grant(context.Background(), DownloadRequest{
				WorkOrderID:      "wo_42",
				PhotoID:          "photo_3",
				SessionID:        "sess_7",
				DispatchStatus:   tt.status,
				FollowUpRequired: true,
			})

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(gateway.calls, tt.wantCalls) {
				t.Fatalf("calls = %#v, want %#v", gateway.calls, tt.wantCalls)
			}
			if tt.wantErr == nil && (grant.DownloadURL == "" || !grant.FollowUpRequired) {
				t.Fatalf("grant = %#v, want signed URL with follow-up state", grant)
			}
		})
	}
}
