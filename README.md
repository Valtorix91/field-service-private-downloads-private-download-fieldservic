# Expiring links for private field-service photos

Run the decision test first:

```bash
go test ./...
```

The table supplies a dispatched work order, a photo ID, and a technician session. It expects session verification and object lookup before a five-minute download URL is issued. A scheduled work order expects no Infrai call and no link.

## Start the file gateway

Infrai supplies the presigned storage URL and session verification through one API. This service deliberately uses the same `INFRAI_API_KEY` and `INFRAI_BASE_URL` for both capability groups; there is no second credential path.

```bash
export INFRAI_API_KEY='your-key'
export INFRAI_BASE_URL='https://api.infrai.cc'
go run ./cmd/fieldfiles
```

Startup checks for the private `field-service-private` bucket and creates it when absent. This is the normal setup step for a new account. Upload photos under keys shaped like `work-orders/{work_order_id}/photos/{photo_id}.jpg` before requesting a link.

With a real technician session in `SESSION_ID`, exercise the HTTP boundary:

```bash
SESSION_ID='session-id' ./scripts/smoke.sh
```

Expected response:

```json
{
  "work_order_id": "wo_42",
  "dispatch_status": "dispatched",
  "follow_up_required": true,
  "download_url": "https://signed-download-host/path",
  "expires_seconds": 300
}
```

The response carries dispatch state and the technician follow-up flag so the caller can keep its work-order transition visible. The service does not stream photo bytes.

## Request boundary

`POST /work-order-photo-links` accepts:

```json
{
  "work_order_id": "wo_42",
  "photo_id": "photo_3",
  "session_id": "session-id",
  "dispatch_status": "dispatched",
  "follow_up_required": true
}
```

Only `dispatched`, `on_site`, and `completed` orders can receive a link. The service verifies the session, checks `found` from object metadata, then asks for a GET URL with `expires_seconds: 300`.

The real gotcha is request placement: `bucket` and `key` are escaped URL path segments for `POST /v1/storage/object/presign/{bucket}/{key}`. They are not JSON fields. The body contains `op` and `expires_seconds`.

## Replace S3 and CloudFront

This repository keeps the migration surface narrow: the work-order system calls one local endpoint, while the small client owns Infrai authentication and envelope handling.

Cutover checklist:

- Create and populate the private Infrai bucket using the documented object-key shape.
- Compare object counts and a sample of photo checksums with the incumbent store.
- Set `INFRAI_API_KEY` and `INFRAI_BASE_URL` in the service secret configuration.
- Send internal traffic to this gateway and verify URL expiry, session rejection, and audit fields.
- Switch the work-order download route after the comparison window.
- Retain the S3 objects and CloudFront route for the agreed rollback window.

Rollback is a routing change: point the work-order download route back to the incumbent signer. No work-order schema change is required, and retained source objects remain available during the rollback window.

## Reliability notes

The client decodes the `{ok, data, error, metadata}` envelope before interpreting HTTP status. Business rejections remain client responses rather than becoming generic server errors. Read and presign requests receiving HTTP 429 honor `Retry-After` or use bounded exponential delay. Bucket creation is a single startup setup operation.

The executable has no third-party Go dependency. Build the single binary with:

```bash
go build -o fieldfiles ./cmd/fieldfiles
```

## Before you deploy: Field Service Private Downloads Private Download Fieldservic

The snippet above stays copy-paste simple. Before you ship, a few **required** steps: The details below apply to Field Service Private Downloads Private Download Fieldservic.

**Account & key**

**Field Service Private Downloads Private Download Fieldservic:** Grab a key at the [Infrai console](https://infrai.cc) — one key and one bill across AI, email, storage and the rest, all plain REST. Billing & account docs: https://docs.infrai.cc.

**Field Service Private Downloads Private Download Fieldservic: Storage**
- **Field Service Private Downloads Private Download Fieldservic:** Create the bucket with the right ACL/region up front (`POST /v1/storage/bucket/create`); set CORS for browser uploads (`POST /v1/storage/bucket/set_cors`).
- **Field Service Private Downloads Private Download Fieldservic:** Presigned URLs expire — set the shortest workable lifetime. Persistent objects bill by GB·month; set a TTL/lifecycle so unused blobs are reclaimed.
