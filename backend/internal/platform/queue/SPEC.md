# platform/queue — Implementation Spec

> Folder: `backend/internal/platform/queue/` · Parent: 01 §2.1, §7.1–§7.2, §8.4 (rule 5), §8.9 · Backlog: BE-004 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:** River setup for both binaries:
- an **insert-only** client in `api` and `worker`;
- a **worker** client in `worker` only.

It also owns the `JobDef` registry, periodic-job scheduling, the transactional outbox (`InsertTx`), retry and backoff defaults, job instrumentation, and River table migrations (invoked by `cmd/migrate`).

**Does NOT own:** job logic (each module's `infra/jobs.go`), and the job-kind catalogue, which lives in backend/SPEC §7 and is the source of truth.

## 2. Files to create

```
queue/
├── client.go      # New(cfg, pool *pgxpool.Pool, sqlDB *sql.DB, reg *Registry) (*Client, error); Start/Stop
├── registry.go    # Registry: Add(defs ...JobDef); Validate (unique kinds, known queues, backend/SPEC §7 parity)
├── worker.go      # Worker[T](w river.Worker[T]) any — typed wrapper w/ instrumentation (recover, span, metrics, timeout)
├── insert.go      # (*Client).InsertTx / Insert / InsertManyTx
├── periodic.go    # PeriodicSpec → river.PeriodicJob (interval or cron in Asia/Dhaka)
├── queues.go      # queue names + MaxWorkers + timeouts (§3)
├── retry.go       # RetryPolicy (exp backoff + jitter, cap)
├── migrate.go     # RunRiverMigrations(ctx, pool) — called only by cmd/migrate
├── depth.go       # leader-only depth/lag sampler
└── metrics.go
```

## 3. Domain model

**Canonical (backend/SPEC §5):**

```go
type JobDef struct{ Kind, Queue string; Worker any; Periodic *PeriodicSpec; MaxAttempts int }
```

**Additions (✚):**

```go
type PeriodicSpec struct{ Every time.Duration; Cron string /* Asia/Dhaka */; Args func() river.JobArgs; RunOnStart bool }
const ( QueueDefault = "default"; QueueImages = "images"; QueueDocs = "docs"; QueueMaintenance = "maintenance" )
```

| Queue | MaxWorkers (per worker instance) | Default job timeout | Notes |
|-------|----------------------------------|---------------------|-------|
| `default` | 64 | 60 s | I/O-bound |
| `images` | 32 | 180 s | Provider-bound; priority 1 paid / 3 free |
| `docs` | `GOMAXPROCS` | 600 s | CPU-bound extraction and embedding |
| `maintenance` | 4 | 300 s | Periodic sweepers and rollups |

Values come from 01 §7.2. Jobs are durable, so when a queue is full the job waits.

**Job args conventions:**
- A struct with `Kind() string` returning the backend/SPEC §7 kind (e.g. `"file.scan"`) and JSON tags.
- **IDs and small scalars only.** Total args ≤ 4 KB. Large payloads live in DB or S3.
- Breaking changes to args require a new kind version suffix (`file.scan.v2`).

## 4. Ports & contracts

`InsertTx`, `Insert`, and `InsertManyTx` are **methods on `*queue.Client`** (backend/SPEC §5, canonical), because BE-STD-02 forbids package-level mutable state. Modules declare the consumer interface:

```go
type Enqueuer interface {
    InsertTx(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) error // tx from ctx (db.SQLTx) — outbox
    Insert(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) error   // no tx
}
func Worker[T river.JobArgs](w river.Worker[T]) any        // ✚ value for JobDef.Worker
func (c *Client) InsertManyTx(ctx context.Context, params []river.InsertManyParams) error // ✚ bulk (e.g., embed batches)
```

**Dependencies:**
- `platform/db`: `db.SQLTx(ctx)` for the insert-only client running inside a GORM tx; the shared `*pgxpool.Pool` for the worker client.
- `platform/observability`: logger, metrics, tracer.

## 5. Use-cases

### 5.1 Client construction

- **Insert-only client** (both binaries): `river.NewClient(riverdatabasesql.New(sqlDB), &river.Config{})` with no `Queues`.
  - `sqlDB` is the `stdlib.OpenDBFromPool` view over the shared pool, so GORM transactions and job inserts commit atomically.
- **Worker client** (worker binary): `river.NewClient(riverpgxv5.New(pool), &river.Config{…})`:
  - `Queues`: from the §3 table.
  - `Workers`: built from the Registry.
  - `PeriodicJobs`: from the Registry.
  - `RetryPolicy`: §5.4.
  - `JobTimeout`: per queue default (a worker may override `Timeout(job)`).
  - `PollOnly`: `true` when `DB_POOLER_MODE=transaction` (01 §8.9).
  - `FetchPollInterval`: 1 s with LISTEN/NOTIFY, **250 ms** in poll-only mode.
  - `CompletedJobRetentionPeriod`: 24 h. `CancelledJobRetentionPeriod` and `DiscardedJobRetentionPeriod`: 7 days.
  - `Logger`: the observability slog logger.
- River tables are migrated by `cmd/migrate` via `rivermigrate` at the **pinned River version**, run **before** app migrations. They live in schema `app` (`search_path=app` for all app roles).

### 5.2 Registry and validation

- Each module's `Jobs()` returns `[]JobDef`. `internal/app` calls `reg.Add(...)` for all modules, then `reg.Validate()`.
- **`Validate` fails boot on:** duplicate kinds, unknown queues, a `Worker` not built via `queue.Worker`, or `Periodic` with both `Every` and `Cron` set (or neither). It also fails on any kind missing from, or extra to, the backend/SPEC §7 list, which is compared from a generated constant list.

### 5.3 InsertTx (transactional outbox)

```go
func (c *Client) InsertTx(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) error {
    tx, ok := db.SQLTx(ctx)
    if !ok { return apperr.New("internal", "queue.InsertTx outside transaction") }
    _, err := c.inserter.InsertTx(ctx, tx, args, opts)
    return err
}
```

- The job becomes visible **only if the business transaction commits** (01 §8.4 rule 5). For example, `credit.SettleTx` and `enq.InsertTx(settle follow-ups)` (an `Enqueuer` backed by `*queue.Client`) run in one `WithTx`.
- **Uniqueness** for idempotent enqueue uses `opts.UniqueOpts`:
  - `conversation.title` and `conversation.summarize`: `ByArgs` (conversation ID) + `ByState` (non-final).
  - `settle.retry`: `ByArgs` (generation ID).
  - Periodic jobs: River's periodic scheduler with `ByPeriod`.

### 5.4 Retry and backoff

- `RetryPolicy`: `delay = min(2^attempt seconds, 10 min) × (1 ± 0.2 jitter)`.
- `MaxAttempts`: default **10**. Per-kind overrides via `JobDef.MaxAttempts`, e.g. `notify.push` 5, `payment.reconcile` 20, `settle.retry` 25.
- Workers return:
  - `river.JobCancel(err)` for permanent failures (validation, not found, forbidden) → `discarded`, no retries.
  - `river.JobSnooze(d)` for "not yet" (e.g. gateway still pending).
  - A plain `error` for transient failures.
- **At-least-once:** every worker MUST be idempotent. Guard with DB uniqueness or conditional updates, e.g. `WHERE status='pending'`.

### 5.5 Instrumented worker wrapper (`Worker[T]`)

Wraps `Work(ctx, job)` with:
1. A panic recover, turned into an error with the stack logged.
2. An OTel span `job <kind>` linked to the enqueuing trace (trace context stored in job metadata at insert).
3. Pyroscope/pprof labels `{queue, kind}`.
4. A slog logger in ctx carrying `job_id`, `kind`, `attempt`.
5. Metrics (§12).

This keeps instrumentation independent of the River version.

### 5.6 Periodic jobs

- `Every` → `river.PeriodicInterval(d)`. `Cron` → a cron schedule (`robfig/cron/v3` parser in the `Asia/Dhaka` location) implementing `river.PeriodicSchedule`.
- Only River's elected leader enqueues periodic jobs, so multiple worker replicas are safe.
- Schedules are listed in backend/SPEC §7, e.g. `holds.sweep` every 30 s, `ledger.reconcile` nightly at 03:00 Asia/Dhaka.

### 5.7 Shutdown (01 §7.8)

`SIGTERM`:
1. `client.Stop(ctx)` with a soft-stop deadline of `QUEUE_SOFT_STOP_S` (60 s). Running jobs finish; no new fetches.
2. Then `StopAndCancel` for the remainder (jobs see ctx cancel and are retried later).
3. Worker pod `terminationGracePeriodSeconds` is 120.

## 6. Transport

N/A. Worker `/readyz` (ops listener) reports `ready` only after `client.Start` succeeds and the DB ping passes.

## 7. Persistence

- River's own tables (`river_job`, `river_leader`, `river_queue`, `river_migration`, …) in schema `app`, migrated via `rivermigrate`.
- **Grants:** `app_api` gets `INSERT` (and needed `SELECT`) on `river_job`. `app_worker` gets full River DML.
- Depth query (leader-only, every 30 s):
  ```sql
  SELECT queue, state, count(*) FROM app.river_job
  WHERE state IN ('available','scheduled','retryable','running') GROUP BY 1,2;
  SELECT queue, extract(epoch from now() - min(scheduled_at)) FROM app.river_job WHERE state='available' GROUP BY 1;
  ```

## 8. Jobs

This package registers no business jobs. It hosts the registry for all kinds in backend/SPEC §7, plus the platform jobs registered by sibling packages: `partitions.maintain` (db) and `idempotency.prune` (httpx).

## 9. Concurrency & performance

- Concurrency is **bounded** by the per-queue `MaxWorkers` (§3). No job spawns untracked goroutines. Fan-out inside a job uses `errgroup` with `SetLimit`.
- CPU-bound `docs` is capped at `GOMAXPROCS`, so extraction never starves `default` I/O jobs (01 §7.2).
- Insert cost: one `INSERT` in the caller's transaction (~0.2 ms). Batch inserts via `InsertManyTx` (River uses `COPY`/multi-row).
- Poll-only mode load: 4 queues × 4 polls/s × N workers. Keep N small or use direct connections for workers (preferred).
- DB pool: the worker binary adds +2 connections for River (db §5.1).

## 10. Security & abuse

- Job args contain IDs only. **No prompts, outputs, phone numbers, emails, or tokens** (review rule plus a unit test scanning registered arg structs for forbidden field names).
- `JobCancel` on authorization-related failures prevents retry storms.
- `app_api` cannot `UPDATE`/`DELETE` jobs, so job state can't be manipulated from the API role.

## 11. Config

| Key | Default |
|-----|---------|
| `QUEUE_DEFAULT_WORKERS` / `QUEUE_IMAGES_WORKERS` / `QUEUE_DOCS_WORKERS` / `QUEUE_MAINTENANCE_WORKERS` | `64` / `32` / `0` (= GOMAXPROCS) / `4` |
| `QUEUE_POLL_ONLY` | `auto` (true iff `DB_POOLER_MODE=transaction`) |
| `QUEUE_FETCH_POLL_MS` | `1000` (listen) / `250` (poll-only) |
| `QUEUE_MAX_ATTEMPTS` | `10` |
| `QUEUE_BACKOFF_CAP` | `10m` |
| `QUEUE_COMPLETED_RETENTION` / `QUEUE_DISCARDED_RETENTION` | `24h` / `168h` |
| `QUEUE_SOFT_STOP_S` | `60` |

## 12. Observability

- **Metrics:**
  - `queue_jobs_inserted_total{kind}`
  - `queue_job_duration_seconds{kind,status=ok|error|cancel|snooze|panic}`
  - `queue_job_attempt{kind}` (histogram)
  - `queue_jobs_discarded_total{kind}`
  - `queue_depth{queue,state}`
  - `queue_lag_seconds{queue}`
  - `queue_workers_busy{queue}`
  - `queue_periodic_enqueued_total{kind}`
- **Alerts:** `queue_lag_seconds{queue="default"} > 30s` for 5 min, any `queue_jobs_discarded_total{kind=~"payment.*|settle.retry"}` increase, `maintenance` lag > 5 min.
- **Spans:** one per job (linked to the enqueuer's trace).
- **Logs:** each job start at debug, finish at info (sampled 10% on success), errors at warn/error with attempt number.

## 13. Tests & acceptance checklist

- [ ] `InsertTx` inside `db.WithTx`: rollback means no job; commit means job visible. Outside a transaction returns an error.
- [ ] Insert-only client works through the `database/sql` view of the shared pool. No second pool is created (pool stats assert).
- [ ] Registry: duplicate kind, unknown queue, raw worker without the wrapper, and backend/SPEC §7 mismatch each fail `Validate`.
- [ ] Retry policy: delays follow `2^n` with ±20% jitter, capped at 10 min. `JobCancel` discards immediately. `JobSnooze` reschedules, and repeated snoozes never push the job to discarded. Verify this against the snooze/attempt semantics of the pinned River version.
- [ ] Unique opts: double-enqueue of `conversation.title` for the same conversation yields one job.
- [ ] Periodic: interval and cron (Asia/Dhaka) schedules fire on the leader only, with two worker clients in the test.
- [ ] Poll-only mode picks up jobs ≤ 300 ms after insert. LISTEN mode ≤ 100 ms.
- [ ] Panic in a worker is recovered, the job retried, and `status="panic"` counted.
- [ ] Soft stop: a running 2 s job completes. A 90 s job is cancelled after `QUEUE_SOFT_STOP_S` and later retried.
- [ ] Args scanner: no registered args struct has fields named `prompt|content|text|phone|email|token`.
- [ ] `goleak` clean after Stop.
