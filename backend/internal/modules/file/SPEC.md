# file — Implementation Spec

> Folder: `backend/internal/modules/file/` · Parent: 01 §4.17, §5.2, §6.2, §10 (BE-AB-11) · Backlog: BE-119 · Status: Draft v0.1

## 1. Purpose and boundaries

**Owns:**
- The upload lifecycle: presign → client PUT → complete → scan → hand-off.
- The `files` table, the per-plan upload quotas, and dedupe.
- Malware scanning, and image re-encoding (EXIF strip, ≤ 2048 px).
- Deletion and object purge.
- The `GetReady`/`Open` read API used by chat, document, image, and agent.

**Does NOT own:**
- Text extraction, chunking, or page counting for documents (`document`).
- Generated images (`image`).
- Storage primitives (`platform/storage`).
- Plan limit values (`entitlement`).

## 2. Files to create

```
file/
├── module.go                 # New(Deps) *Module; Register(*httpx.Router); Jobs() []queue.JobDef
├── domain/
│   ├── entities.go           # File, Purpose, Status, MimeClass, UploadTicket
│   ├── policy.go             # mime allowlists per purpose/phase, key layout, limits check
│   ├── ports.go              # Repo, Scanner, Sniffer, ImageProcessor, Storage (consumer-defined)
│   └── errors.go             # file.* apperr codes
├── app/
│   ├── service.go            # facade: GetReady, GetReadyMany, Open, SetProcessedTx, MarkFailedTx
│   ├── usecase_presign.go    # CreateUpload
│   ├── usecase_complete.go   # Complete
│   ├── usecase_scan.go       # Scan (job body)
│   └── usecase_delete.go     # Delete, Purge
├── infra/
│   ├── repo_gorm.go, models_gorm.go
│   ├── clamd.go              # clamd INSTREAM client (TCP)
│   ├── sniff.go              # gabriel-vasile/mimetype wrapper
│   ├── imgproc_vips.go       # govips (libvips) re-encode — worker binary only
│   ├── jobs.go               # file.scan, file.purge, file.gc
│   └── metrics.go
└── transport/ handler.go, dto.go, routes.go
```

## 3. Domain model

```go
type Purpose string   // "attachment" | "knowledge" | "image_input"
type Status  string   // "pending" | "uploaded" | "scanning" | "processing" | "ready" | "rejected" | "failed"
type MimeClass string // "image" | "document" | "text"

type File struct {
    ID, WorkspaceID, UserID uuid.UUID
    Purpose  Purpose; Name string; MIME string; Class MimeClass
    SizeBytes int64; SHA256 [32]byte; StorageKey string
    Status Status; Pages *int; ErrorCode string
    CreatedAt time.Time; DeletedAt *time.Time
}
```

**State machine.** Every transition is a conditional `UPDATE … WHERE status = <from>`.

```
pending ──complete──▶ uploaded ──scan job──▶ scanning ─┬─ image ─▶ (re-encode) ─▶ ready
   │ (1 h, gc)                                         ├─ document/text ─▶ processing ─(document module)─▶ ready | failed
   ▼                                                    ├─ malware / sniff mismatch / hash mismatch ─▶ rejected
 deleted                                                └─ scanner down after retries ─▶ failed   (fail-closed)
```

- `pending` is an **addition** to the 01 §6.2 enum. It means the row exists and is waiting for the client PUT.
- **Key layout** (no user-supplied names in keys): `u/{workspace_id}/{file_id}/original` and `u/{workspace_id}/{file_id}/derived.webp`.

**Allowlists by purpose and phase:**

| Purpose | Phase 1 | Phase 2 | Phase 2b |
|---------|---------|---------|----------|
| `image_input` | jpeg, png, webp | — | heic (decode) |
| `attachment` | jpeg, png, webp | + pdf, docx, txt, md, csv | + xlsx |
| `knowledge` | — | pdf, docx, txt, md, csv | + xlsx |

**Invariants:**
- One live row per `(workspace_id, sha256, purpose)`.
- `ready` implies the scan passed and the hash was verified.
- A file is never served (`GetReady`/`Open`) unless its status is `ready`.

## 4. Ports and contracts

**Facade.** The first two methods are canonical (backend/SPEC §5). The rest are additions.

```go
func (s *Service) GetReady(ctx context.Context, p principal.Principal, id uuid.UUID) (domain.File, error)
func (s *Service) Open(ctx context.Context, f domain.File) (io.ReadCloser, error)
func (s *Service) GetReadyMany(ctx context.Context, p principal.Principal, ids []uuid.UUID) ([]domain.File, error) // ≤ 50; all-or-error
func (s *Service) SetProcessedTx(ctx context.Context, id uuid.UUID, pages int) error                                // processing → ready (document)
func (s *Service) MarkFailedTx(ctx context.Context, id uuid.UUID, code string) error                                 // processing → failed|rejected
```

**Consumed ports** (defined in `domain/ports.go`):

```go
type Storage interface { // satisfied by platform/storage
    PresignPut(ctx context.Context, key string, pol storage.PutPolicy) (storage.PresignedPut, error)
    Head(ctx context.Context, key string) (storage.ObjectInfo, error)
    Get(ctx context.Context, key string) (io.ReadCloser, error)
    Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
    Delete(ctx context.Context, keys ...string) error
}
type Scanner interface{ Scan(ctx context.Context, r io.Reader) (clean bool, signature string, err error) }
type ImageProcessor interface{ Reencode(ctx context.Context, r io.Reader, maxEdge int) (io.Reader, int64, error) }
```

Also consumed: `entitlement.Set` (FileMaxBytes, DocsPerDay), `db.TxManager`, and an `Enqueuer` (`InsertTx`/`Insert`, methods of `*queue.Client`).

**Hand-off to other pipelines:**
- Document and text files: `enq.InsertTx(doc.extract{file_id})` in the same tx as `scanning → processing`.
- Image files: become `ready` directly.

## 5. Use-cases

**CreateUpload** — `POST /files/uploads`
1. Validate the input: purpose, mime in the allowlist, `1 ≤ size ≤ FileMaxBytes`, `name ≤ 200` chars (sanitized), and `sha256` as a 64-char hex string.
2. Check the daily quota for documents: `DocsPerDay` counts today's (Asia/Dhaka) document-class files. Over quota → `plan.limit_exceeded{limit:"docs_per_day"}`.
3. **Dedupe:** if a non-deleted row exists for `(ws, sha256, purpose)` with status `ready`/`processing`, return it with `put_url: null`. If the existing row is `pending`, re-presign it.
4. Insert a `pending` row, then `PresignPut` with TTL 15 min. The signed headers are `Content-Type`, `Content-Length` (exact size, which is stricter than a length range), and `x-amz-checksum-sha256` where the store supports it.
5. Output: `{file_id, put_url, headers, expires_at, status}`.

**Complete** — `POST /files/{id}/complete`
1. Load the row (owner workspace) and require `pending`.
2. `Head(key)`: the size must equal the declared size, else `validation.failed{field:"size"}` and the object is deleted.
3. In one tx: `pending → uploaded` and `InsertTx(file.scan)`.
4. Return the status.

**Scan** — the `file.scan` job (§8)
1. Set `scanning`.
2. `Get(key)` and stream it through a `TeeReader` → SHA-256 hasher → clamd INSTREAM.
3. Sniff the first 3 KB with `mimetype.DetectReader`. The detected type must be in the purpose's allowlist and must match the declared class. Mismatch → `rejected{file.type_mismatch}`.
4. Computed hash ≠ declared hash → `rejected{file.hash_mismatch}`.
5. clamd returns `FOUND` → `rejected{file.malware}`. Also write `moderation_events` (stage `upload`) and increment the user's abuse counter.
6. If the file is an image: re-encode (EXIF and metadata stripped, long edge ≤ 2048 px, WebP q85) → `Put(derived.webp)` → swap `storage_key` → delete the original → `ready`.
7. If the file is a document or text: `processing` + `InsertTx(doc.extract)`.

**GetReady**
- Query: `WHERE id=$1 AND workspace_id=$2 AND deleted_at IS NULL`.
- Missing → `not_found`. Status not `ready` → `conflict.state{reason:"file_not_ready", status}`.

**Delete** — `DELETE /files/{id}`
- Soft delete (`deleted_at = now()`) + `InsertTx(file.purge, ScheduledAt: now)`.
- Purge removes the objects, then **hard-deletes the row**. `document_chunks` cascade via FK.
- References in message `parts` and agent `knowledge_file_ids` dangle; readers must tolerate `not_found`.

## 6. Transport

| Method | Path | RateClass | Idempotency | Timeout | Notes |
|--------|------|-----------|-------------|---------|-------|
| POST | `/v1/files/uploads` | upload | IdemRedis | 3 s | Returns 201, or 200 on a dedupe hit |
| POST | `/v1/files/{id}/complete` | upload | IdemNone (state-guarded) | 3 s | Returns 202 `{status}` |
| GET | `/v1/files` | read | — | 2 s | `?cursor&limit≤50&purpose` |
| GET | `/v1/files/{id}` | read | — | 2 s | `{id,name,mime,size,purpose,status,pages,error_code,created_at}` |
| DELETE | `/v1/files/{id}` | write | — | 2 s | 204 |

DTO validation uses `binding` tags: `purpose` is `oneof=attachment knowledge image_input` and `size` is `min=1`. DTOs never expose `storage_key` or `sha256` bytes.

## 7. Persistence

- **Table** `files` (01 §5.2). Add columns `class text`, `error_code text`, `updated_at timestamptz`.
- **Indexes:**
  - `UNIQUE (workspace_id, sha256, purpose) WHERE deleted_at IS NULL`
  - `(user_id, created_at DESC) WHERE deleted_at IS NULL`, for quota and list
  - `(status, updated_at) WHERE status IN ('pending','scanning')`, for gc and stuck-job detection
- **Daily quota query:**
  ```sql
  SELECT count(*) FROM app.files
  WHERE user_id = $1 AND created_at >= $2 AND class IN ('document','text') AND deleted_at IS NULL;
  ```
- **Keyset list:**
  ```sql
  SELECT id, name, mime, size_bytes, purpose, status, pages, created_at FROM app.files
  WHERE workspace_id = $1 AND deleted_at IS NULL AND ($2::uuid IS NULL OR id < $2)
  ORDER BY id DESC LIMIT $3;
  ```
- **Transactions:** every status change is one short tx. Storage, clamd, and libvips calls always happen **outside** the tx.

## 8. Jobs

| Kind | Queue | Args | Retry | Idempotency |
|------|-------|------|-------|-------------|
| `file.scan` | default | `{file_id}` | 5 attempts, exponential 10 s → 5 min (clamd or storage errors only) | Skips unless the status is `uploaded` or `scanning` |
| `file.purge` | default | `{file_id}` | 10 attempts | `Delete` of missing keys is a no-op |
| `file.gc` | maintenance | periodic, 15 min | — | Purges `pending` rows > 1 h and re-enqueues `scanning` rows stuck > 15 min |

When `file.scan` exhausts its retries, the file goes to `failed{file.scan_unavailable}`. This is **fail-closed**: a file is never marked `ready` without a scan.

## 9. Concurrency and performance

- File bytes never pass through the API process. Upload is a direct PUT to storage.
- The scan streams the object (64 KB buffers from `sync.Pool`), so the full file is never held in memory.
- **clamd** limits: connect 2 s, total 60 s. Chunks are 64 KB. The clamd `StreamMaxLength` must be ≥ 60 MB.
- **libvips** runs in the worker only. `vips.Startup` concurrency is 2, cache is disabled, and each job uses ≤ 128 MB.
- `GetReady` is a single PK lookup with a workspace predicate. Target p95 < 2 ms.

## 10. Security and abuse

**BE-AB-11 (upload abuse):**
- Exact signed length. Magic-byte sniffing (the declared mime is never trusted). Server-verified SHA-256.
- ClamAV, fail-closed. Plan byte and day quotas. Bronze retention of 90 days, enforced by the `user` retention job.

**Other controls:**
- Object keys contain no user input. Filenames are sanitized (control characters and path separators stripped, NFC-normalized) and appear only in DTOs.
- Re-encoding removes EXIF and GPS data before any image reaches a provider.
- Authorization is enforced by the workspace predicate in every query. Unauthorized access returns `not_found`.

## 11. Config

| Key | Default |
|-----|---------|
| `FILE_PRESIGN_TTL` | `15m` |
| `FILE_PENDING_TTL` | `1h` |
| `FILE_IMAGE_MAX_EDGE` | `2048` |
| `CLAMD_ADDR` | `clamd:3310` |
| `CLAMD_TIMEOUT` | `60s` |
| `FILE_SCAN_MAX_ATTEMPTS` | `5` |

## 12. Observability

- **Metrics:**
  - `file_uploads_total{purpose,result}`
  - `file_dedupe_hits_total`
  - `file_scan_seconds{class}`
  - `file_scan_result_total{result=clean|malware|mismatch|error}`
  - `clamd_errors_total`
  - `file_reencode_seconds`
  - `file_stuck_total`
- **Spans:** `file.presign`, `file.complete`, `file.scan` (children: `storage.get`, `clamd.instream`, `vips.reencode`).
- **Log fields:** `file_id`, `purpose`, `class`, `size`, `result`. Never filenames.

## 13. Tests and acceptance checklist

- [ ] Presign signs exact `Content-Length` and `Content-Type`. A PUT with a different length is rejected (MinIO in testcontainers).
- [ ] Dedupe returns the existing `ready` file with `put_url: null`. No cross-workspace dedupe.
- [ ] Complete with a size mismatch → `validation.failed`, and the object is deleted.
- [ ] Sniff: a `.pdf` declared file that is really a ZIP → `rejected{file.type_mismatch}`.
- [ ] EICAR test file → `rejected{file.malware}` + moderation event.
- [ ] clamd down → retries → `failed{file.scan_unavailable}`. The file is never `ready`.
- [ ] A JPEG with GPS EXIF → the derived WebP has no metadata and long edge ≤ 2048.
- [ ] A document goes to `processing`, and `doc.extract` is enqueued in the same tx (rollback test).
- [ ] `GetReady` on another workspace's file → `not_found`. On a non-ready file → `conflict.state`.
- [ ] Bronze quota: the 3rd document upload in a day → `plan.limit_exceeded`.
- [ ] Purge deletes objects and the row, and `document_chunks` cascade.
- [ ] `file.gc` cleans `pending` rows > 1 h.
- [ ] Authz matrix rows for all 5 routes. `goleak` passes in the scan tests.

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- Pending uploads ≤5 per user; presign TTL 10 min; uploads/day ceiling; >3 rejected files per day disables uploads for 24 h; object must match the declared size and sha256. Canonical matrix row: 03 §3; bounds: 03 §7.


## Device-only images (overrides earlier sections)

The `image_input` purpose and its presigned upload are **removed**. Chat images never create a `files` row. This module now covers documents (knowledge and attachments) only.
