# platform/storage — Implementation Spec

> Folder: `backend/internal/platform/storage/` · Parent: 01 §4.8, §4.9, §4.17, §9.4 · Backlog: BE-119, BE-201 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:** S3-compatible object access (R2 / S3 / Supabase Storage / MinIO locally):
- presigned PUT and GET
- server-side put, get-stream, delete, and head
- signed CDN URLs for generated media
- the key scheme

**Does NOT own:**
- File lifecycle and status (`modules/file`)
- Scanning, image processing, and thumbnails (`modules/file`, `modules/image`)
- Retention decisions (owning modules call `Delete`)

## 2. Files to create

```
platform/storage/
├── storage.go        # Service struct, New(cfg, creds), bucket handles
├── presign.go        # PresignPut (POST policy), PresignGet
├── objects.go        # Put (streaming), Open (io.ReadCloser), Head, Delete, DeletePrefix (batch)
├── cdn.go            # SignedURL for media via CDN (HMAC token) — no network call
├── keys.go           # key builders (§3) — the only place keys are composed
└── storage_test.go   # MinIO testcontainer tests
```

## 3. Domain model

**Buckets.** All are private. There is no public ACL anywhere.

| Bucket | Content | Lifecycle rule |
|--------|---------|----------------|
| `uploads` | User uploads (attachments, knowledge files, image inputs) | Abort incomplete uploads after 1 d. Objects under `tmp/` deleted after 1 d. |
| `media` | Generated images + thumbnails, invoice PDFs | none (owner deletes) |
| `exports` | Account exports (ZIP) | delete after 7 d |
| `quarantine` | Rejected/infected files (evidence) | delete after 30 d (legal hold overrides) |

**Key scheme** (`keys.go`). Keys are opaque and contain no user-provided names:
```
uploads/ws/{workspaceID}/files/{fileID}/original          # sha256 verified after upload
uploads/ws/{workspaceID}/files/{fileID}/derived/{name}    # re-encoded image, extracted text (if stored)
media/ws/{workspaceID}/images/{imageID}/full.{webp|png}
media/ws/{workspaceID}/images/{imageID}/thumb.webp
media/ws/{workspaceID}/invoices/{fy}/{invoiceNumber}.pdf
exports/users/{userID}/{exportID}.zip
quarantine/{fileID}/original
```

**Types:**
```go
type PutPolicy struct{ Bucket, Key, ContentType string; MinBytes, MaxBytes int64; SHA256 []byte; Expires time.Duration }
type Presigned struct{ Method, URL string; Headers map[string]string; FormFields map[string]string; ExpiresAt time.Time }
type ObjectInfo struct{ Size int64; ContentType string; SHA256 []byte; ETag string; LastModified time.Time }
```

## 4. Ports & contracts

```go
type Service struct{ /* s3 client, cfg, cdnKey atomic.Pointer[[]byte] */ }
func (s *Service) PresignPut(ctx context.Context, p PutPolicy) (Presigned, error)         // no network call
func (s *Service) PresignGet(ctx context.Context, bucket, key string, ttl time.Duration, downloadName string) (Presigned, error)
func (s *Service) SignedURL(bucket, key string, ttl time.Duration) (string, time.Time)    // CDN token URL, default ttl 15m
func (s *Service) Put(ctx context.Context, bucket, key, contentType string, r io.Reader, size int64) (ObjectInfo, error)
func (s *Service) Open(ctx context.Context, bucket, key string) (io.ReadCloser, ObjectInfo, error)
func (s *Service) Head(ctx context.Context, bucket, key string) (ObjectInfo, error)
func (s *Service) Copy(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey string) error // quarantine moves
func (s *Service) Delete(ctx context.Context, bucket, key string) error                    // idempotent (404 = ok)
func (s *Service) DeletePrefix(ctx context.Context, bucket, prefix string) (int, error)    // batched 1000/req, for account deletion
```

Modules see this through their own small consumer interfaces (BE-STD-02). For example, `file/domain.ObjectStore{ PresignPut; Head; Open; Copy; Delete }`.

## 5. Use-cases

| Use-case | Steps | Errors |
|----------|-------|--------|
| **Presigned upload** (`file` module) | 1. Validate MIME against the allow-list for the purpose, and `size ≤ plan cap`. 2. Build the key with `keys.Upload(ws, fileID)`. 3. Produce a **POST policy** with `content-length-range [1, MaxBytes]`, `Content-Type` exact match, `x-amz-checksum-sha256` = client-declared hash, `success_action_status=204`, expiry 10 min. If the provider has no POST policy support, use a presigned PUT with signed `Content-Length` + `Content-Type` + checksum headers. | `validation.failed` (type/size) |
| **Complete verification** (`file` module) | `Head` and verify `size == declared`, `sha256 == declared` (checksum attribute), and content-type match. Mismatch → `rejected` + `Delete`. | `conflict.state` |
| **Media delivery** | `SignedURL(media, key, 15m)` → `https://{CDN_BASE}/{key}?exp={unix}&sig={b64url(HMAC-SHA256(cdnKey, key|exp))}`. A CDN edge rule (worker/function) validates the token. The origin bucket is reachable **only** from the CDN. | — |
| **Download fallback** (no CDN, local/dev) | `PresignGet` with `response-content-disposition` and TTL 15 min | — |
| **Server-side write** (images, exports, invoices) | `Put` streams from an `io.Reader` with a known size. Multipart is **not used**: all objects are ≤ 50 MB (plan cap) and are written in a single PUT. Content-Type is set explicitly. | `provider.unavailable` → caller retries (job) |

## 6. Transport

N/A. There are no routes; the `files` and `images` modules expose URLs in their DTOs.

## 7. Persistence

N/A. Objects are referenced by `files.storage_key`, `images.storage_key`/`thumb_key`, and `invoices.pdf_key` (01 §5.2). Keys are stored **without** the bucket prefix; the bucket is implied by the column.

## 8. Jobs

N/A here. Lifecycle rules (§3) are configured on the buckets by deploy IaC.

## 9. Concurrency & performance

- Presigning and `SignedURL` are CPU-only (SigV4 or HMAC). Budget < 50 µs. Zero network on the request path.
- The S3 client uses an `http.Transport` with `MaxIdleConnsPerHost=128`, HTTP/2 where supported, and a 5 s timeout per call (01 §11.2). Uploads and downloads use streaming bodies with no full buffering.
- `Open` returns a streaming body. Callers must close it (linted by `bodyclose`-style review).

## 10. Security & abuse

- Buckets are private. Block-public-access is on. Bucket policy denies non-TLS. Server-side encryption is on (provider default or KMS).
- The API never proxies bytes (01 §4.17). Presigned URLs are single-object, short TTL (upload 10 min, download 15 min) and bound to content type and length range (BE-AB-11).
- Keys contain only UUIDs, so user file names never become paths (path traversal is impossible). Download names are passed via `response-content-disposition` and sanitized (RFC 6266 `filename*`).
- The CDN signing key is rotated with a two-key overlap (`CDN_SIGNING_KEY` active + previous) and validated at the edge.
- Credentials are least-privilege: the api role may presign and head; the worker role may put, get, copy, and delete.

## 11. Config

| Key | Default |
|-----|---------|
| `S3_ENDPOINT`, `S3_REGION` | — (MinIO `http://minio:9000` local) |
| `S3_BUCKET_UPLOADS` / `_MEDIA` / `_EXPORTS` / `_QUARANTINE` | `tth-uploads` / `tth-media` / `tth-exports` / `tth-quarantine` |
| `S3_CREDS_SECRET_REF` | required |
| `S3_FORCE_PATH_STYLE` | `false` (`true` for MinIO) |
| `CDN_BASE_URL` | required in prod |
| `CDN_SIGNING_KEY` (secret ref; active, previous) | required in prod |
| `STORAGE_UPLOAD_TTL` / `STORAGE_DOWNLOAD_TTL` | `10m` / `15m` |

## 12. Observability

- `storage_ops_total{op,bucket,result}`, `storage_op_seconds{op}`, `storage_bytes_total{op,bucket}`.
- Spans `storage.<op>` with bucket and size attributes. **Never log full keys together with user IDs.** Log `fileID` only.

## 13. Tests & acceptance checklist

- [ ] MinIO testcontainer: a presigned upload with the correct type and size succeeds. Wrong content type → 403. Size above the cap → rejected by policy. An expired URL → 403.
- [ ] Checksum mismatch detected by `Head` → caller gets a mismatch.
- [ ] `SignedURL`: deterministic for a fixed clock. Tampered `sig` or `exp` is rejected by the edge validator unit test (shared HMAC function). Previous key still validates during rotation.
- [ ] `DeletePrefix` removes > 1000 objects across batches and is idempotent.
- [ ] `keys.go` is the only place keys are composed (grep test: no `"uploads/"` literals elsewhere).
- [ ] Benchmarks: `PresignPut` < 50 µs, `SignedURL` < 5 µs, 0 network calls (transport stub asserts).

## Device-only images (overrides earlier sections)

Chat images (input and generated) are **out of scope**. Buckets serve documents and exports only, and the `media` bucket is no longer used for images.
