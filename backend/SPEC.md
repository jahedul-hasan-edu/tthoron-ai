# Backend — Implementation Specs (Go · Gin · PostgreSQL)

> Status: **Draft v0.1** · 2026-11-25 · Parent spec: [`docs/specs/01-backend-spec.md`](../docs/specs/01-backend-spec.md) · Product rules: [`docs/specs/00-product-spec.md`](../docs/specs/00-product-spec.md)

## 1. How these specs work

- `docs/specs/*` covers the **what and why**: cross-cutting rules, SLOs, business logic.
- Each folder below has a `SPEC.md` that covers **how** to implement *that folder*: files, types, signatures, queries, tests, and acceptance criteria.
- To start work on a folder, read its `SPEC.md`, then §4–§9 of this README (the shared contracts).
- **Conflicts:** `docs/specs` wins. Fix both documents in the same PR.
- A folder is **done** when its acceptance checklist is fully ticked and its backlog IDs are closed.

## 2. Spec index

| Folder | Covers | Parent § | Backlog |
|--------|--------|----------|---------|
| [`../api/`](../api/SPEC.md) | OpenAPI 3.1 contract, codegen (Go and Kotlin), versioning | 01 §6 | BE-008 |
| [`cmd/` + `internal/app/`](internal/app/SPEC.md) | Binaries, composition root, lifecycle, graceful shutdown, typed config (`internal/config`) | 01 §2.1, §7.8, §15 | BE-002, BE-003 |
| [`internal/pkg/`](internal/pkg/SPEC.md) | Shared kernel: `ids`, `money`, `credits`, `cursor`, `clock`, `apperr`, `principal`, `llm` | 01 §3, §5.1 | BE-007 |
| [`internal/platform/httpx/`](internal/platform/httpx/SPEC.md) | Server, middleware chain, `RouteSpec`, SSE writer, problem+json, idempotency | 01 §6.1, §6.3, §7.7 | BE-003, BE-007 |
| [`internal/platform/guard/`](internal/platform/guard/SPEC.md) | Admission: one-RTT Lua (rate limit, concurrency slots, session denylist), ingress limiter, load shedder, local fallback | 01 §6.5, §7.2–7.4, §11 | BE-104 |
| [`internal/platform/db/`](internal/platform/db/SPEC.md) | pgxpool, GORM, `TxManager` (join semantics), retries, explicit replica routing, Supabase mode, partitions job | 01 §8 | BE-004 |
| [`internal/platform/redis/`](internal/platform/redis/SPEC.md) | Client, Lua script registry, Streams fan-out, pub/sub invalidation | 01 §7.5 | BE-108 |
| [`internal/platform/queue/`](internal/platform/queue/SPEC.md) | River setup, queues, job conventions, periodic jobs, transactional enqueue | 01 §7.2, §8.4 | BE-004 |
| [`internal/platform/observability/`](internal/platform/observability/SPEC.md) | slog, Prometheus, OpenTelemetry, Pyroscope, pprof listener, PGO pipeline | 01 §12 | BE-006 |
| [`internal/platform/storage/`](internal/platform/storage/SPEC.md) | S3-compatible presign, put/get, signed CDN URLs | 01 §4.17 | BE-119 |
| [`internal/platform/integrity/`](internal/platform/integrity/SPEC.md) | Play Integrity verdict decoding, risk tiers | 01 §4.1, §10 | BE-102 |
| [`internal/platform/messaging/`](internal/platform/messaging/SPEC.md) | SMS (dual provider and failover), email, FCM push adapters | 01 §4.1, §4.18 | BE-101, BE-207 |
| [`internal/modules/auth/`](internal/modules/auth/SPEC.md) | OTP, Google sign-in, JWT, refresh rotation, sessions, step-up | 01 §4.1 | BE-101 |
| [`internal/modules/user/`](internal/modules/user/SPEC.md) | Profile, devices, export, deletion | 01 §4.2 | BE-103, BE-121 |
| [`internal/modules/workspace/`](internal/modules/workspace/SPEC.md) | Personal and team workspaces, roles, invites | 01 §4.3 | BE-103, BE-301 |
| [`internal/modules/catalog/`](internal/modules/catalog/SPEC.md) | Models, versioned prices, plans, products, FX, kill switches | 01 §4.4 | BE-105 |
| [`internal/modules/gateway/`](internal/modules/gateway/SPEC.md) | Provider adapters, key pools, breakers, routing and fallback, spend guard | 01 §4.5 | BE-106, BE-107, BE-123 |
| [`internal/modules/generation/`](internal/modules/generation/SPEC.md) | Generation Manager, lifecycle, streaming, reattach, cancel, Weave lanes | 01 §2.3, §4.6 | BE-108, BE-206 |
| [`internal/modules/chat/`](internal/modules/chat/SPEC.md) | Conversations, messages, branching, context assembly, summaries, titles | 01 §4.7 | BE-109, BE-110 |
| [`internal/modules/moderation/`](internal/modules/moderation/SPEC.md) | Local filter, speculative moderation, output monitor, strikes, reports | 01 §4.16 | BE-112 |
| [`internal/modules/entitlement/`](internal/modules/entitlement/SPEC.md) | Effective limits, cache and invalidation | 01 §4.11 | BE-114 |
| [`internal/modules/credit/`](internal/modules/credit/SPEC.md) | Wallet, grants, holds, ledger, sweeper, reconciliation | 01 §4.14, §5.5 | BE-113 |
| [`internal/modules/payment/`](internal/modules/payment/SPEC.md) | Intents, gateway adapters (bKash, SSLCommerz, Nagad, Play), webhooks, reconciliation, refunds, invoices | 01 §4.13 | BE-116, BE-117, BE-126 |
| [`internal/modules/subscription/`](internal/modules/subscription/SPEC.md) | Lifecycle, renewals, reminders, proration, daily free allowance | 01 §4.12 | BE-115 |
| [`internal/modules/usage/`](internal/modules/usage/SPEC.md) | Usage events, rollups, summary API, margin view | 01 §4.15 | BE-118 |
| [`internal/modules/file/`](internal/modules/file/SPEC.md) | Presigned uploads, scan pipeline, re-encode, dedupe | 01 §4.17 | BE-119 |
| [`internal/modules/image/`](internal/modules/image/SPEC.md) | Image generation jobs, thumbnails, blurhash, safety | 01 §4.8 | BE-201 |
| [`internal/modules/document/`](internal/modules/document/SPEC.md) | Extraction, chunking, embeddings, hybrid retrieval, citations | 01 §4.9 | BE-202, BE-203 |
| [`internal/modules/agent/`](internal/modules/agent/SPEC.md) | Agents, versions, tool runtime, tools v1, SSRF guard | 01 §4.10 | BE-204, BE-205 |
| [`internal/modules/notification/`](internal/modules/notification/SPEC.md) | Notification types, quiet hours, token hygiene | 01 §4.18 | BE-207 |
| [`internal/modules/remoteconfig/`](internal/modules/remoteconfig/SPEC.md) | `/config`, feature flags, force update, maintenance | 01 §4.19 | BE-120 |
| [`internal/modules/admin/`](internal/modules/admin/SPEC.md) | Admin API, RBAC, dual control, audit log | 01 §4.20 | BE-122 |
| [`migrations/`](migrations/SPEC.md) | Migration order, baseline DDL, roles and grants, partitions | 01 §5, §8.8 | BE-005 |
| [`test/`](test/SPEC.md) | Fake provider, integration harness, k6 load, chaos, security suites | 01 §13, §14 | BE-009, BE-124 |
| [`deploy/`](deploy/SPEC.md) | Dockerfiles, Helm/K8s, CI/CD pipeline, environments, secrets | 01 §15 | BE-010 |

## 3. Go module and file conventions

- **Module path:** `tthoron/backend`. This is a placeholder; rename it when the repo host is fixed. Go ≥ 1.26.
- **Per-module layout:**

  | Layer | Files | May import |
  |-------|-------|------------|
  | `domain/` | `entities.go`, `ports.go`, `errors.go`, `policy.go` | `internal/pkg/*`, other modules' `domain` (per §4) |
  | `app/` | `service.go` (facade), `usecase_<name>.go` | Own `domain`, `internal/pkg/*`, other modules' `domain` |
  | `infra/` | `repo_gorm.go`, `models_gorm.go`, `jobs.go`, `<adapter>.go` | Own `domain`, `platform/*`, `internal/pkg/*` |
  | `transport/` | `handler.go`, `dto.go`, `routes.go` | Own `app` + `domain`, `platform/httpx`, `internal/pkg/*` |
  | (module root) | `module.go`: constructor `New(deps Deps) *Module` + `Register(*httpx.Router)` + `Jobs() []queue.JobDef` | everything in the module |

- Metrics live in `infra/metrics.go`. Names follow 01 §12.
- Tests sit next to the code they cover. `infra` repository tests use testcontainers (`test/` harness).

## 4. Import rules (acyclic; enforced by `depguard` + `go build`)

A module may import **only the `domain` package** of another module, never its `app`, `infra`, or `transport`. All wiring happens in `internal/app`. The allowed `domain → domain` edges are:

```
L0  internal/pkg/{ids,money,credits,cursor,clock,apperr,principal,llm,sse,audit}   ← every module may import these
L1  workspace · catalog · remoteconfig · credit · payment · file · moderation · usage · notification
L1' user → notification
L2  auth → user, workspace, notification
    entitlement → catalog, workspace
    gateway → catalog
    generation → catalog, usage
    document → file
    subscription → payment, credit, catalog
L3  agent → generation, file, document
    image → generation, file
L4  chat → generation, agent, file, catalog, document
L5  admin → any domain
```

- `credit/app` implements `payment/domain.Fulfiller`, `Quoter`, `Reverser` for `topup`; `subscription/app` implements them for `subscription`. The payment module never imports either of them.
- `subscription/app` implements `credit/domain.AllowanceProvider` (Bronze daily allowance).
- `chat/app` implements `generation/domain.ContextBuilder`, `TurnWriter`, `Finalizer`, and `image/domain.ThreadSink` (primitive-typed; adapter in `internal/app`, no import edge).
- `document/app` (`Retriever`) implements `chat/domain.DocumentContext` (identical `Plan` signature).
- `agent/app` implements `generation/domain.ToolRuntime`.
- `entitlement/app` implements `guard.LimitsProvider`; `admin/infra` implements `pkg/audit.Writer` and `catalog/domain.ApprovalGate`; `gateway` implements `catalog/domain.TokenEstimator`.
- chat, agent, file, image, document, credit, payment implement `user/domain.ExportSource` / `Purger` (account export and deletion).

## 5. Cross-module contracts (canonical signatures)

Every folder spec **must** use these exact names. If a module needs more, it adds methods. It does not rename or remove these.

```go
// ── internal/pkg ───────────────────────────────────────────────────────────
package principal
type Principal struct{ UserID, SessionID, WorkspaceID, DeviceID uuid.UUID; RiskTier string /* trusted|standard|limited */ }
func From(ctx context.Context) (Principal, bool)
func With(ctx context.Context, p Principal) context.Context

package apperr  // codes = 01 §6.4
type Code string
type Error struct{ Code Code; Msg string; Meta map[string]any; Err error } // implements error, Unwrap
func New(code Code, msg string, meta ...map[string]any) *Error

package credits; type MC int64      // millicredits
package money;   type Poisha int64  // ৳1 = 100

package llm // normalized, provider-agnostic
type Role string                    // system|user|assistant|tool
type Part struct{ Kind PartKind; Text string; FileID uuid.UUID; MIME string; URL string; Data []byte; ToolCall *ToolCall; ToolResult *ToolResult }
type Message struct{ Role Role; Parts []Part }
type ToolSpec struct{ Name, Description string; JSONSchema []byte }
type ToolCall struct{ ID, Name string; Args []byte }
type ToolResult struct{ CallID string; Content string; IsError bool; Units int /* billable units × price.ToolMC */ }
type ChatRequest struct{ ProviderModelID string; System []Part; Messages []Message; Tools []ToolSpec;
    MaxOutputTokens int; Temperature *float32; Reasoning *ReasoningOpts; CacheBreakpoints []int; UserRef string
    Citations []Citation /* pre-numbered doc passages; NEVER sent to the provider; emitted as `citation` events after `meta` */ }
type EventKind uint8                // Delta|Reasoning|ToolCall|Citation|Usage|Done
type Event struct{ Kind EventKind; Text string; ToolCall *ToolCall; Citation *Citation; Usage *Usage; StopReason string }
type Usage struct{ In, CachedIn, Out, Reasoning int }
type ChatStream interface{ Recv() (Event, error); Close() error } // io.EOF after Done

package sse // wire-level event shared by generation (producer) and httpx (writer)
type Event struct{ ID uint64; Name string /* meta|delta|reasoning|tool|citation|image|usage|error|done|reconnect */; Data []byte }

package audit // internal/pkg/audit — implemented by admin/infra, used by every module
type Writer interface{ WriteTx(ctx context.Context, e Entry) error; Write(ctx context.Context, e Entry) error }

// ── platform contracts used by modules ────────────────────────────────────
// platform/guard: concurrency slot acquired by httpx middleware for RateClass "gen"
type Lease interface{ Release(); KeepAlive(ctx context.Context) }           // lease TTL 15 min (safety net), heartbeat every 60 s
func LeaseFrom(ctx context.Context) (Lease, bool)                           // peek only
func TakeLease(ctx context.Context) (Lease, bool)                           // TRANSFER ownership; httpx no longer releases it
func (g *Guard) AcquireSlots(ctx context.Context, p principal.Principal, n int) ([]Lease, error) // extra Weave lanes, one lease per lane
func (g *Guard) Allow(ctx context.Context, class string, subjects ...Subject) (Decision, error) // body-derived keys (e.g. hashed phone)
func (g *Guard) RevokeSession(ctx context.Context, sid uuid.UUID, until time.Time) error        // the ONLY denylist writer (auth)
func (g *Guard) Level() int                                                                      // shed level 0–3 (01 §11)
type Priority uint8 // Critical | Gen | Normal | Background; runtime PriorityPaidGen | PriorityFreeGen. httpx.Priority = guard.Priority
// Ownership: gen handlers call TakeLease and hand the Lease to generation.StartRequest.Slot (typed as generation/domain.SlotLease,
// an identical interface); the Generation Manager releases it when the generation ends — NOT when the HTTP request ends.
// platform/httpx: SSE writer (coalescing ≤20 ms/1 KB, heartbeat 15 s, flush per write, slow-client drop)
func StreamSSE(c *gin.Context, events <-chan sse.Event, opts SSEOptions) error
// platform/guard: plan-aware limits are injected (guard never imports modules); entitlement/app implements this
type LimitsProvider interface{ Limits(ctx context.Context, p principal.Principal) (guard.Limits, error) } // Limits{GenRPM, MaxConcurrent int; Class Priority}
// platform/redis
type StreamPublisher interface{ Append(ctx context.Context, key string, evs []sse.Event) error; Expire(ctx context.Context, key string, ttl time.Duration) error }
type StreamReader    interface{ Range(ctx context.Context, key string, afterID uint64) ([]sse.Event, error)
                                Follow(ctx context.Context, key string, afterID uint64) (<-chan sse.Event, error) }
type Invalidator     interface{ Publish(ctx context.Context, topic, key string) error; Subscribe(ctx context.Context, topic string, fn func(key string)) }
// platform/queue (River) — METHODS on *queue.Client (no package-level state, BE-STD-02)
type JobDef struct{ Kind, Queue string; Worker any; Periodic *PeriodicSpec; MaxAttempts int }
func (c *Client) InsertTx(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) error // tx from ctx (db.SQLTx) — outbox
func (c *Client) Insert(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) error
func (c *Client) InsertManyTx(ctx context.Context, params []river.InsertManyParams) error
// Modules depend on a consumer-side interface and never import queue functions directly:
type Enqueuer interface{ InsertTx(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) error
                         Insert(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) error }
// platform/httpx additions: AuthOptional mode (/v1/config); idempotent gen replay → IdemReplayRef/IdemSetRef
// (a repeated gen POST with the same Idempotency-Key reattaches to the stored generation instead of starting a new one)

// ── auth ──────────────────────────────────────────────────────────────────
func (s *auth.Service) VerifyAccess(ctx context.Context, raw string) (principal.Principal, error)

// ── entitlement ───────────────────────────────────────────────────────────
func (s *entitlement.Service) For(ctx context.Context, p principal.Principal) (entitlement.Set, error)
// Set{Plan; Tiers; MaxConcurrent; GenRPM; MaxInputTokens; WeaveMax; ImagesPerDay; FileMaxBytes; FileMaxPages;
//     DocsPerDay; AgentCap; DeviceCap; HistoryRetentionDays; Restricted bool; RestrictedUntil time.Time}

// ── catalog ───────────────────────────────────────────────────────────────
func (s *catalog.Service) Model(ctx context.Context, id string) (catalog.Model, error)
func (s *catalog.Service) Price(ctx context.Context, modelID string) (catalog.Price, error) // active version
func (s *catalog.Service) PriceByID(ctx context.Context, id uuid.UUID) (catalog.Price, error) // settlement uses hold.price_id
func (s *catalog.Service) CheapestCapable(ctx context.Context, need catalog.Capabilities, maxTier catalog.Tier) (catalog.Model, error)
func (s *catalog.Service) Snapshot(ctx context.Context) (catalog.Snapshot, string /*etag*/, error)
func (s *catalog.Service) Plan(ctx context.Context, id string) (catalog.Plan, error)
func (s *catalog.Service) Product(ctx context.Context, id string) (catalog.Product, error)
type ApprovalGate   interface{ Require(ctx context.Context, action string, payload any) (approved bool, requestID uuid.UUID, err error) } // admin
type TokenEstimator interface{ EstimateText(modelID, text string) int; EstimateImage(modelID string, w, h int) int }               // gateway

// ── gateway ───────────────────────────────────────────────────────────────
func (r *gateway.Router) Stream(ctx context.Context, req gateway.RouteRequest) (llm.ChatStream, gateway.RouteInfo, error)
func (r *gateway.Router) Image(ctx context.Context, req gateway.ImageRouteRequest) (llm.ImageResult, gateway.RouteInfo, error)
func (r *gateway.Router) Embed(ctx context.Context, req llm.EmbedRequest) (llm.EmbedResult, error)
// RouteRequest{ModelID; AllowFallback bool; Chat llm.ChatRequest; Priority}; RouteInfo{ModelUsed, FallbackFrom string; KeyID string}

// ── credit ────────────────────────────────────────────────────────────────
func (s *credit.Service) Reserve(ctx context.Context, r credit.ReserveRequest) (credit.Hold, error) // joins ambient tx, else own tx
//   ReserveRequest{WorkspaceID, GenerationID, PriceID uuid.UUID; FullMC, MinMC credits.MC; TTL time.Duration; Actor *principal.Principal}
//   TTL is caller-set (generation: model max duration + 5 min); 0 ⇒ CREDIT_HOLD_TTL_DEFAULT (15 min)
//   grants min(available, FullMC) if ≥ MinMC, else apperr credits.insufficient{required_mc, available_mc}
//   Actor set ⇒ AllowanceProvider.Ensure runs first on db.Detached(ctx)
func (s *credit.Service) SettleTx(ctx context.Context, r credit.SettleRequest) (credit.Settlement, error) // inside db.WithTx
//   ActualMC = 0 ⇒ hold released, NO ledger entry. Replay ⇒ Settlement{AlreadySettled: true} (caller skips usage.RecordTx)
func (s *credit.Service) Release(ctx context.Context, holdID uuid.UUID, reason string) error        // joins ambient tx, else own tx
func (s *credit.Service) GrantTx(ctx context.Context, g credit.GrantRequest) error                      // inside db.WithTx
func (s *credit.Service) Wallet(ctx context.Context, workspaceID uuid.UUID) (credit.WalletView, error)
func (s *credit.Service) EnsureWalletTx(ctx context.Context, workspaceID uuid.UUID) (uuid.UUID, error) // workspace bootstrap, idempotent
func (s *credit.Service) ReverseGrantTx(ctx context.Context, r credit.ReverseRequest) (reversed, granted credits.MC, err error) // refunds/chargebacks
func (s *credit.Service) AdjustTx(ctx context.Context, r credit.AdjustRequest) error                    // admin (dual control upstream)
func (s *credit.Service) Ledger(ctx context.Context, workspaceID uuid.UUID, cur cursor.Cursor, limit int) ([]credit.LedgerEntry, cursor.Cursor, error)
type AllowanceProvider interface{ Ensure(ctx context.Context, p principal.Principal, workspaceID uuid.UUID) error } // subscription

// ── moderation ────────────────────────────────────────────────────────────
func (s *moderation.Service) CheckInput(ctx context.Context, subj moderation.Subject, in moderation.Input) (moderation.Verdict, error)
func (s *moderation.Service) OutputMonitor(subj moderation.Subject, modelID string) moderation.Monitor // Feed(text) Verdict; Close(ctx) Verdict
func (s *moderation.Service) ModeFor(subj moderation.Subject) moderation.Mode                          // speculative | sequential
func (s *moderation.Service) CheckImage(ctx context.Context, subj moderation.Subject, img []byte, mime string) (moderation.Verdict, error)
func (s *moderation.Service) Restriction(ctx context.Context, userID uuid.UUID) (moderation.Restriction, error) // entitlement
func (s *moderation.Service) RecordBlock(ctx context.Context, subj moderation.Subject, v moderation.Verdict, generationID *uuid.UUID, stage string) error
// Verdict{Action: allow|warn|block; Categories []string}

// ── generation ────────────────────────────────────────────────────────────
func (m *generation.Manager) Start(ctx context.Context, r generation.StartRequest) (generation.Handle, error)
func (m *generation.Manager) Attach(ctx context.Context, p principal.Principal, genID uuid.UUID, lastEventID uint64) (<-chan sse.Event, error)
// Handle{ID uuid.UUID; MessageID uuid.UUID; Events <-chan sse.Event}
func (m *generation.Manager) Cancel(ctx context.Context, p principal.Principal, genID uuid.UUID) error
func (m *generation.Manager) StartCompare(ctx context.Context, r generation.CompareRequest) (generation.Handle, error) // Handle.ID = compare id
func (m *generation.Manager) Get(ctx context.Context, p principal.Principal, genID uuid.UUID) (generation.GenerationView, error)
func (m *generation.Manager) Drain(ctx context.Context) error                                                         // internal/app shutdown
func (m *generation.Manager) CreateExternalTx(ctx context.Context, g generation.External) error // image | doc_ingest rows; events → gen:{id}
func (m *generation.Manager) FinishExternalTx(ctx context.Context, id uuid.UUID, status generation.Status, errorCode string) error
// generation/domain ports (implemented elsewhere, wired in internal/app):
type ContextBuilder interface{ Build(ctx context.Context, t generation.Turn) (llm.ChatRequest, error) }   // chat
type TurnWriter     interface{ BeginTx(ctx context.Context, t generation.Turn, g generation.TurnIDs) error } // chat (user msg + placeholders + head in tx#1)
type Finalizer      interface{ FinalizeTx(ctx context.Context, r generation.Result) error }              // chat
type ToolRuntime    interface{ Specs(ctx context.Context, agentVersionID uuid.UUID) ([]llm.ToolSpec, error)
                               Execute(ctx context.Context, call llm.ToolCall, scope generation.ToolScope) (llm.ToolResult, error) } // agent

// ── usage ─────────────────────────────────────────────────────────────────
func (s *usage.Service) RecordTx(ctx context.Context, e usage.Event) error // inside db.WithTx

// ── payment ───────────────────────────────────────────────────────────────
type Fulfiller interface{ Purpose() string /* topup|subscription */; FulfilTx(ctx context.Context, in payment.Intent) error }
type Quoter    interface{ Purpose() string; Quote(ctx context.Context, p principal.Principal, refID string) (payment.Quote, error) } // frozen Snapshot
type Reverser  interface{ Purpose() string; ReverseTx(ctx context.Context, in payment.Intent, mode payment.RefundMode) (payment.ReverseResult, error) }
func (s *payment.Service) ChargeRecurring(ctx context.Context, r payment.ChargeRequest) (payment.Intent, error) // subscription.renew
func (s *payment.Service) Refund(ctx context.Context, r payment.RefundRequest) (payment.Refund, error)          // admin
func (s *payment.Service) Availability(ctx context.Context) []payment.GatewayAvailability                     // remoteconfig (hidden gateways)

// ── user (account export / deletion hooks) ────────────────────────────────
type ExportSource interface{ Name() string; Export(ctx context.Context, userID, workspaceID uuid.UUID, sink user.ExportSink) error }
type Purger       interface{ Name() string; Purge(ctx context.Context, userID, workspaceID uuid.UUID) error } // idempotent, ≤1,000 rows/tx

// ── subscription / workspace / file / notification / remoteconfig ─────────
func (s *subscription.Service) Current(ctx context.Context, workspaceID uuid.UUID) (subscription.View, error)
func (s *workspace.Service) Personal(ctx context.Context, userID uuid.UUID) (workspace.Workspace, error)
func (s *workspace.Service) Role(ctx context.Context, workspaceID, userID uuid.UUID) (workspace.Role, error)
func (s *file.Service) GetReady(ctx context.Context, p principal.Principal, id uuid.UUID) (file.File, error)
func (s *file.Service) Open(ctx context.Context, f file.File) (io.ReadCloser, error)
func (s *notification.Service) EnqueueTx(ctx context.Context, n notification.Notification) error
func (s *remoteconfig.Service) ForClient(ctx context.Context, p *principal.Principal, appVersion string) (remoteconfig.ClientConfig, string /*etag*/, error)
```

## 6. Transactions across modules

```go
// platform/db
type TxManager interface{ WithTx(ctx context.Context, fn func(ctx context.Context) error) error } // retries 40001/40P01 ×3
func Conn(ctx context.Context, base *gorm.DB) *gorm.DB // tx from ctx if present, else base.WithContext(ctx)
func SQLTx(ctx context.Context) (*sql.Tx, bool)        // underlying database/sql tx (River InsertTx)
func Detached(ctx context.Context) context.Context     // strips the ambient tx; work runs in its own tx
func (h Handles) Read(ctx context.Context, opt ReadOpt) *gorm.DB // explicit replica routing (ReadReplicaOK); no dbresolver auto-split
func (h Handles) MarkWrite(ctx context.Context, userID uuid.UUID) // read-your-writes flag (called by httpx after successful writes)
```

- **`WithTx` joins an ambient tx** if `ctx` already carries one (no nesting, no savepoints); only the outermost call commits and retries.
- The transaction travels in `ctx`. Every repository resolves its handle with `db.Conn(ctx, r.db)`.
- Methods with the suffix **`Tx` must run inside `WithTx`**. If no transaction is present they return `apperr internal` (and assert in tests).
- **The orchestrator owns the transaction.** For example, generation settlement runs:
  ```go
  tx.WithTx(ctx, func(ctx) error {
      st := credit.SettleTx(...)          // if st.AlreadySettled → return nil (replay)
      chat.FinalizeTx(...)
      usage.RecordTx(...)
      enq.InsertTx(...)                   // Enqueuer = *queue.Client
  })
  ```
- **No network I/O inside `fn`.** This applies to providers, gateways, Redis, and S3 (01 §8.4).

## 7. Job registry (River)

| Kind | Queue | Schedule | Owner |
|------|-------|----------|-------|
| `file.scan` | default | on demand | file |
| `doc.extract`, `doc.embed` | docs | on demand | document |
| `image.generate` | images | on demand | image |
| `conversation.title`, `conversation.summarize` | default | on demand | chat |
| `settle.retry` | default | on demand | generation |
| `holds.sweep` | maintenance | every 30 s | credit |
| `credits.expire` | maintenance | hourly | credit |
| `ledger.reconcile` | maintenance | nightly 03:00 Asia/Dhaka | credit |
| `payment.reconcile` / `payment.settlement_report` | default | 5 min / daily | payment |
| `subscription.renew` / `.remind` / `.expire` | default | hourly scan | subscription |
| `usage.rollup` / `margin.compute` | maintenance | 5 min / nightly | usage |
| `fx.refresh` | maintenance | daily | catalog |
| `spend.guard` | maintenance | every 1 min | gateway |
| `notify.push` | default | on demand | notification |
| `account.export` / `account.delete` | default | on demand | user |
| `partitions.maintain` | maintenance | daily | platform/db |
| `file.purge` / `file.gc` | default / maintenance | on demand / every 15 min | file |
| `image.purge` | default | on demand | image |
| `doc.summarize` | docs | on demand | document |
| `agent.prune_previews` | maintenance | daily | agent |
| `generations.prune` | maintenance | daily | generation |
| `conversation.purge` | maintenance | daily | chat |
| `moderation.postcheck` / `moderation.events_retention` | default / maintenance | on demand / daily | moderation |
| `payment.verify` / `payment.refund_retry` / `payment.play_ack` | default | on demand | payment |
| `invoice.render` | default | on demand | payment |
| `sessions.prune` | maintenance | daily | auth |
| `approvals.expire` / `admin_sessions.prune` | maintenance | every 15 min / daily | admin |
| `notifications.prune` | maintenance | daily | notification |
| `idempotency.prune` | maintenance | hourly | platform/httpx |

## 8. Route registration

```go
// platform/httpx
type RouteSpec struct {
    Method, Path string
    Auth         AuthMode      // AuthRequired | AuthOptional (/v1/config) | AuthNone | AuthWebhook | AuthAdmin
    RateClass    string        // 01 §6.5: auth-otp, auth, read, write, gen, upload, pay, events, webhook
    Idempotency  IdemMode      // IdemNone | IdemRedis | IdemPostgres
    Timeout      time.Duration // 0 = class default; httpx.Streaming for SSE
    Priority     Priority      // Critical | Gen | Normal | Background (gen splits paid/free at runtime)
    Permission   string        // admin routes only, e.g. "credits:adjust"
}
func (r *Router) Handle(spec RouteSpec, h gin.HandlerFunc)
```

- Every route **must** declare a `RouteSpec`. Registering a route without one fails at boot.
- CI checks that every route in OpenAPI has a matching `RouteSpec`, and vice versa.

## 9. `SPEC.md` template (every folder)

```
# <folder> — Implementation Spec
> Folder: `backend/…` · Parent: 01 §x · Backlog: BE-… · Status: Draft v0.1

1. Purpose & boundaries          — owns / does NOT own
2. Files to create               — tree with one-line purpose per file
3. Domain model                  — types, invariants, state machines
4. Ports & contracts             — interfaces defined/consumed (must match backend/SPEC §5)
5. Use-cases                     — per use-case: input → steps → output → errors (apperr codes)
6. Transport                     — RouteSpec table, DTOs, validation rules
7. Persistence                   — tables owned, key queries (SQL), indexes, tx boundaries
8. Jobs                          — kinds, args, idempotency, retry policy
9. Concurrency & performance     — bounds, hot-path budget, allocations, caching
10. Security & abuse             — controls (BE-AB-xx refs)
11. Config                       — keys, defaults
12. Observability                — metrics, spans, log fields
13. Tests & acceptance checklist — concrete, checkable items
```

Sections that don't apply say "N/A". Each spec stays **implementation-ready**: concrete names, signatures, and SQL, with no restated product prose.
