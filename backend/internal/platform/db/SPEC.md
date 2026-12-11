# platform/db — Implementation Spec

> Folder: `backend/internal/platform/db/` · Parent: 01 §5.4, §8 (all), §11 L3 · Backlog: BE-004 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- The single `pgxpool` per process, and GORM on top of it.
- `TxManager` and `Conn(ctx, base)`, with transaction propagation via ctx.
- Retry classification, Postgres error → `apperr` mapping, and read routing (primary/replica + read-your-writes).
- Pooler-mode validation (direct, session, transaction), replica-lag probing, the `partitions.maintain` job, and pool metrics.

**Does NOT own:**
- The schema and DDL (`migrations/`).
- Module queries (each module's `infra/`).
- River tables or workers (`platform/queue`). This package does expose the `*sql.Tx` that River's insert-only client needs.

## 2. Files to create

```
db/
├── pool.go        # NewPool(ctx, cfg) (*pgxpool.Pool, error): DSN parse, sizing (§5.1), exec mode, tracer, AfterConnect
├── gorm.go        # NewGorm(pool, cfg, log) (*gorm.DB, error): stdlib.OpenDBFromPool → gorm.Open(postgres.New{Conn}), plugins
├── handles.go     # Handles{Primary, Replica *gorm.DB}; Read(ctx, ReadOpt) *gorm.DB; RYW marker
├── tx.go          # Manager (implements TxManager), Conn, MustTx, SQLTx, InTx, WithTxLabel
├── retry.go       # IsRetryable(err) (40001, 40P01), backoff with jitter
├── errors.go      # Classify(err) → apperr; constraint helpers (IsUnique(err, "constraint_name"))
├── lag.go         # replica lag prober (5 s), exposes Lag() and Healthy()
├── modes.go       # PoolerMode (none|session|transaction) validation matrix
├── partitions.go  # partitions.maintain worker (River) + registry of partitioned tables
├── stats.go       # Prometheus collector for pgxpool.Stat + AcquireTracer histogram
├── health.go      # Ping(ctx) for /readyz
└── logger.go      # GORM logger → slog: slow threshold, ParameterizedQueries, ignore ErrRecordNotFound
```

## 3. Domain model

```go
type PoolerMode string // "none" (direct) | "session" | "transaction"
type Handles struct{ Primary *gorm.DB; Replica *gorm.DB } // Replica == Primary when DB_REPLICA_DSN is empty
type ReadOpt uint8
const ( ReadPrimary ReadOpt = iota; ReadReplicaOK )         // replica only when explicitly allowed
type txKey struct{}
type PartitionedTable struct{ Name string; Interval string /* month */; AheadMonths, KeepMonths int }
```

**Partition registry (01 §5.4):**
- `usage_events`: ahead 3, keep 24.
- `audit_logs`: ahead 3, keep 36.

**Pooler-mode matrix (validated at boot; any mismatch fails fast):**

| Mode | pgx exec mode | GORM `PrepareStmt` | River | Runtime params in startup packet |
|------|---------------|--------------------|-------|----------------------------------|
| `none` (direct) | `QueryExecModeCacheStatement` (cache 512) | `DB_GORM_PREPARE_STMT` (default `true`, per 01 §8.2) | LISTEN/NOTIFY | allowed |
| `session` | `QueryExecModeCacheStatement` | default `true` | LISTEN/NOTIFY | **not sent** (use `ALTER ROLE`) |
| `transaction` | `QueryExecModeExec` (unnamed statements) | **`false`** | **poll-only** | **not sent** |

> Benchmark gate (BE-STD-14): pgx's statement cache already prepares per connection. If `PrepareStmt=true` shows no gain over the cache alone in `BenchmarkHotQueries`, set the default to `false`. The decision is recorded in this file.

## 4. Ports & contracts

Canonical (backend/SPEC §6):

```go
type TxManager interface{ WithTx(ctx context.Context, fn func(ctx context.Context) error) error }
func Conn(ctx context.Context, base *gorm.DB) *gorm.DB
```

Additions (✚):

```go
func NewManager(primary *gorm.DB, cfg TxConfig, m *Metrics) *Manager   // implements TxManager
func MustTx(ctx context.Context) (*gorm.DB, error)        // for *Tx methods; apperr internal "tx required" if absent
func InTx(ctx context.Context) bool
func SQLTx(ctx context.Context) (*sql.Tx, bool)           // underlying database/sql tx (for River insert-only client)
func Detached(ctx context.Context) context.Context        // strips the ambient tx (keeps values/deadline); work runs in its own tx.
                                                          // Used e.g. by credit.Reserve → AllowanceProvider.Ensure (credit SPEC)
func WithTxLabel(ctx context.Context, label string) context.Context  // metric/span label, e.g. "generation.settle"
func (h Handles) Read(ctx context.Context, opt ReadOpt) *gorm.DB
func (h Handles) MarkWrite(ctx context.Context, userID uuid.UUID)    // implements httpx.RYWMarker
func Classify(err error) error                            // pg errors → *apperr.Error (see §5.5); passthrough otherwise
func IsUnique(err error, constraint string) bool
func Ping(ctx context.Context) error
```

## 5. Use-cases

### 5.1 Pool construction (`NewPool`)

- `vcpu = runtime.GOMAXPROCS(0)`, which is cgroup-aware in current Go.
- `max = DB_MAX_CONNS` if > 0, else `min(2*vcpu + 2 + extra, floor(DB_CONN_BUDGET / DB_INSTANCES_MAX))`. `extra = 2` for the worker binary (River producers and leader), `0` for the API. Floor at 4. For example, 2 vCPU gives API 6 and worker 8 (01 §8.1).
- `MinConns = 2`, `MaxConnLifetime = 45m`, `MaxConnLifetimeJitter = 4m30s` (10%), `MaxConnIdleTime = 5m`, `HealthCheckPeriod = 30s`.
- `ConnConfig.DefaultQueryExecMode` and `StatementCacheCapacity` come from the §3 matrix. `ConnConfig.Tracer` is a multi-tracer: OTel query tracer plus the slow-query logger.
- `RuntimeParams` (direct mode only):
  - `application_name=tthoron-<binary>`
  - `statement_timeout` (api `3s`, worker `60s`)
  - `lock_timeout=2s`
  - `idle_in_transaction_session_timeout=10s`
  - `search_path=app`
- **The same values are also set with `ALTER ROLE app_api|app_worker SET …` in migrations.** That is the authoritative path and works behind any pooler.
- The `AcquireTracer` records acquire duration into the `db_pool_acquire_wait_seconds` histogram.

### 5.2 GORM (`NewGorm`)

```go
sqlDB := stdlib.OpenDBFromPool(pool)   // database/sql view over the SAME pool (no second pool)
sqlDB.SetMaxOpenConns(0)               // pgxpool enforces limits; database/sql must not add its own cap
gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
    SkipDefaultTransaction: true,
    PrepareStmt:            cfg.PrepareStmt,            // §3 matrix
    Logger:                 newSlogLogger(log, 100*time.Millisecond, /*ParameterizedQueries*/ true),
    NowFunc:                clock.NowUTC,
    CreateBatchSize:        500,
    TranslateError:         true,
    DisableAutomaticPing:   false,
})
gdb.Use(tracing.NewPlugin(tracing.WithoutQueryVariables(), tracing.WithoutMetrics()))
```

`AutoMigrate` is banned (lint: `forbidigo` on `\.AutoMigrate\(` outside `_test.go`).

### 5.3 Read routing and read-your-writes

- **Decision:** explicit `Handles.Read(ctx, ReadReplicaOK)` replaces dbresolver's automatic read/write splitting.
  - Automatic splitting would send *every* `SELECT` outside a transaction (including read-then-write paths and wallet reads) to the replica.
  - A separate replica `pgxpool` (sized at half of primary) and its `*gorm.DB` are built only when `DB_REPLICA_DSN` is set.
  - 01 §8.2 and §8.7 have been updated to match.
- `Read(ctx, ReadReplicaOK)` returns **Primary** if any of these hold:
  - `InTx(ctx)`.
  - No replica is configured.
  - `lag.Healthy()` is false (lag > `DB_REPLICA_MAX_LAG`, 2 s).
  - The principal in ctx has the RYW flag: a local `otter` entry (TTL 5 s) **or** Redis `db:ryw:{uid}`. Redis is checked only when the local cache misses and replica routing is otherwise possible.
  - Otherwise it returns Replica.
- `MarkWrite(ctx, uid)`: set the local entry, plus `SET db:ryw:{uid} 1 EX 5` (fire-and-forget, 20 ms timeout). Called by httpx after successful write routes.
- Replica-eligible reads, as listed by 01 §8.7: usage summaries and events, ledger and history pages older than 60 s, and admin search. Modules opt in explicitly.

### 5.4 Transactions (`Manager.WithTx`)

```go
func (m *Manager) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
    if InTx(ctx) { return fn(ctx) }                    // join outer tx; nested calls never open savepoints
    label := txLabel(ctx)                               // "unlabeled" default
    for attempt := 0; ; attempt++ {
        start := time.Now()
        err := m.primary.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
            return fn(context.WithValue(ctx, txKey{}, tx))
        }, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
        m.metrics.observe(label, time.Since(start), err)
        if err == nil || attempt >= m.cfg.MaxRetries || !IsRetryable(err) || ctx.Err() != nil { return Classify(err) }
        m.metrics.retry(label, pgCode(err))
        sleepCtx(ctx, backoff(attempt))                 // 5ms·2^n, ±50% jitter, cap 100 ms
    }
}
```

- `fn` **must be re-runnable**. Its only side effects are DB writes in the transaction, plus `queue.InsertTx`, which is in the same transaction. No channel sends, no network I/O, and no in-memory mutation that persists across attempts (01 §8.4).
- `Conn(ctx, base)`: returns the tx from ctx if present (it already carries ctx), else `base.WithContext(ctx)`.
- `SQLTx(ctx)`: `tx.Statement.ConnPool.(*sql.Tx)`, used by `queue.InsertTx`.
- **Lock order** (documented here, enforced in code review): `credit_wallets → credit_grants → credit_holds → credit_ledger → other rows`.

### 5.5 Error classification (`Classify`)

| SQLSTATE | Meaning | Result |
|----------|---------|--------|
| `40001`, `40P01` | Serialization failure / deadlock | Retried (§5.4). After the last attempt → `conflict.state` (409). |
| `23505` | Unique violation | Returned as `ErrUnique{Constraint}` for module handling (e.g. idempotent no-op), else `conflict.state` |
| `23514`, `23503`, `23502` | Check / foreign-key / not-null | `apperr internal`. **Alert:** these indicate a bug, e.g. a wallet `CHECK`. |
| `55P03` | `lock_not_available` (lock_timeout) | `overloaded` (503, `Retry-After: 1`) |
| `57014` | `query_canceled` (statement_timeout) | `overloaded` |
| `08*`, `57P0*` | Connection failure, admin shutdown | `overloaded` (retryable by client) |
| `gorm.ErrRecordNotFound` | No row | `not_found` |

### 5.6 Replica lag probe (`lag.go`)

- Every 5 s, read primary `pg_current_wal_lsn()` and replica `pg_last_wal_replay_lsn()`, plus `pg_last_xact_replay_timestamp()`.
- `lag_bytes = diff`. `lag_s = now - replay_ts` when `lag_bytes > 0`, else 0. This avoids false lag on an idle primary.
- `Healthy() = lag_s ≤ DB_REPLICA_MAX_LAG`.

## 6. Transport

N/A. `Ping` backs `/readyz`: `SELECT 1` on the primary with a 500 ms timeout.

## 7. Persistence

- Owns no business tables.
- Relies on migration-defined SECURITY DEFINER functions, owned by `app_migrator`, with `EXECUTE` granted to `app_worker`:
  - `app.ensure_partitions(parent regclass, months_ahead int)`: creates monthly partitions `<parent>_yYYYYmMM`. UTC boundaries. `IF NOT EXISTS`. Partitioned indexes on the parent propagate automatically.
  - `app.drop_partitions_older_than(parent regclass, months int)` (canonical names shared with migrations SPEC §4): `DETACH PARTITION … CONCURRENTLY`, then `DROP TABLE`, for partitions entirely older than the cutoff.
- **Supabase (01 §8.9):**
  - Tables live in schema `app`. Privileges are revoked from `anon`/`authenticated`, with RLS enabled and no policies.
  - The API connects as `app_api`, never `postgres`.
  - The direct host may be IPv6-only. If the cluster lacks IPv6 egress, use the **session** pooler (mode `session`).

## 8. Jobs

| Kind | Queue | Schedule | Behavior |
|------|-------|----------|----------|
| `partitions.maintain` | maintenance | daily 01:00 UTC + RunOnStart | Under `pg_try_advisory_lock(hashtext('partitions.maintain'))`: for each registry entry, `SELECT app.ensure_partitions($1,$2)` and `SELECT app.drop_partitions_older_than($1,$3)`. Idempotent. Max 3 attempts. **Alerts if the next month's partition is missing on day 25.** |

## 9. Concurrency & performance

- One pool per process, shared by GORM (via stdlib) and River (native `riverpgxv5`). `database/sql` must not cap or idle-close independently: `SetMaxOpenConns(0)`, `SetMaxIdleConns(0)` delegate to pgxpool.
- Hot path:
  - Transactions are **short and network-free** (01 §8.4).
  - `Conn` costs O(1) (one ctx lookup).
  - `WithTx` overhead excluding SQL is < 5 µs.
- Budgets: acquire wait p99 < 2 ms (01 §13). Alert at p99 > 5 ms or `acquired/max > 0.8` for 5 minutes (01 §8.1). The acquire-wait p99 is registered as a shedder signal with `guard`.
- Slow-query log at ≥ 100 ms (warn), without parameters. `pg_stat_statements` is reviewed weekly (01 §8.5).

## 10. Security & abuse

- Least-privilege roles: `app_api`, `app_worker`, `app_migrator`, `app_readonly` (defined in `migrations/`). `credit_ledger` has no `UPDATE`/`DELETE` grant for `app_api`/`app_worker`.
- DSNs come from the secret manager. `sslmode=verify-full` in prod (boot fails otherwise).
- GORM logs are parameterized, so values (PII, prompts) never reach logs.
- Supabase Data API exposure is mitigated (§7).

## 11. Config

| Key | Default |
|-----|---------|
| `DB_DSN` / `DB_REPLICA_DSN` | — / `""` |
| `DB_POOLER_MODE` | `none` |
| `DB_MAX_CONNS` | `0` (auto, §5.1) |
| `DB_CONN_BUDGET` | `160` |
| `DB_INSTANCES_MAX` | `10` (HPA max replicas) |
| `DB_MIN_CONNS` | `2` |
| `DB_MAX_CONN_LIFETIME` / `DB_MAX_CONN_IDLE` / `DB_HEALTH_CHECK` | `45m` / `5m` / `30s` |
| `DB_STATEMENT_CACHE` | `512` |
| `DB_GORM_PREPARE_STMT` | `true` (forced `false` in transaction mode) |
| `DB_SLOW_QUERY_MS` | `100` |
| `DB_TX_MAX_RETRIES` | `3` |
| `DB_RYW_WINDOW` / `DB_REPLICA_MAX_LAG` | `5s` / `2s` |
| `DB_STATEMENT_TIMEOUT` | `3s` (api) / `60s` (worker); direct mode only, roles are authoritative |

## 12. Observability

- **Metrics:**
  - `db_pool_max_conns`, `db_pool_total_conns`, `db_pool_acquired_conns`, `db_pool_idle_conns`
  - `db_pool_acquire_wait_seconds` (histogram)
  - `db_pool_empty_acquire_total`, `db_pool_canceled_acquire_total`
  - `db_tx_duration_seconds{label}`
  - `db_tx_retries_total{label,sqlstate}`
  - `db_errors_total{class}`
  - `db_replica_lag_seconds`, `db_replica_routed_total{target}`
  - `db_partitions_ahead{table}`
- **Spans:** GORM plugin spans (no variables). `db.tx` span per `WithTx` with `label` and `attempts`.
- **Logs:** slow queries (statement fingerprint, duration, rows), retry exhaustion (warn), integrity-class errors (error).

## 13. Tests & acceptance checklist

- [ ] Sizing formula table test (vCPU × budget × instances, API vs. worker). Explicit `DB_MAX_CONNS` override wins.
- [ ] Boot validation: `transaction` mode with `PrepareStmt=true` or cache-statement exec mode → fatal. `prod` without `verify-full` → fatal.
- [ ] `WithTx` (testcontainers PG 17 and 18): commit and rollback. Nested call joins the outer tx. A forced `40001` (two conflicting `SERIALIZABLE` probes, or an injected error) retries ≤ 3 times, then `conflict.state`. ctx cancel stops retries.
- [ ] Two goroutines locking `wallet A → B` and `B → A` deadlock, are classified, retried, and both eventually succeed (proves the retry path).
- [ ] `Conn` returns the tx inside `WithTx` and base outside. `MustTx` errors outside. `SQLTx` returns a usable `*sql.Tx` (River insert test lives in `queue/`).
- [ ] `Detached(ctx)` inside `WithTx`: `InTx` is false, a `WithTx` on it opens a separate tx that commits even if the outer tx rolls back; ctx values and deadline are preserved.
- [ ] `Classify` golden tests for every SQLSTATE row in §5.5.
- [ ] Read routing: replica used only with `ReadReplicaOK`, outside tx, no RYW flag, and lag healthy. A `MarkWrite` → read within 5 s hits the primary.
- [ ] Replica lag probe: idle primary reports 0 lag. A stopped replica's replay crosses the threshold, flips `Healthy()`, and increments the metric.
- [ ] `partitions.maintain`: creates 3 months ahead, is idempotent on rerun, drops partitions older than retention, and the advisory lock prevents a concurrent run.
- [ ] `BenchmarkHotQueries` (keyset message page, wallet lock + update) with PrepareStmt on/off recorded. p95 < 5 ms on the CI container.
- [ ] No `AutoMigrate` outside tests (lint). `goleak` clean (lag prober stops on ctx).
