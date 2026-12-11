# internal/pkg — Implementation Spec (shared kernel)

> Folder: `backend/internal/pkg/` · Parent: 01 §3 (BE-STD-04/07/08), §5.1, §6.1, §6.4 · Backlog: BE-007 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns** small, dependency-free value types and helpers that every layer may import (backend/SPEC §4, L0):
- `ids`
- `money`
- `credits`
- `cursor`
- `clock`
- `apperr`
- `principal`
- `sse`
- `llm`
- `audit` (interface + `Entry` only; implemented by `admin/infra`, used by every module)

**Does NOT own:**
- Anything with I/O.
- Anything framework-specific: no Gin, GORM, Redis, or SDK imports.
- Business policy (pricing rates, plan limits).

**Allowed external import:** `github.com/google/uuid` only. Everything else comes from the standard library.

## 2. Files to create

```
internal/pkg/
├── ids/ids.go            # UUIDv7 generation/parsing
├── money/money.go        # Poisha, formatting helpers (no FX)
├── credits/credits.go    # MC arithmetic, rate math, ceil helpers
├── cursor/cursor.go      # opaque HMAC-signed keyset cursors
├── clock/clock.go        # Clock interface, real + fake, Dhaka helpers
├── apperr/apperr.go      # Error type, codes, HTTP mapping
├── apperr/codes.go       # code constants + status table (generated docs check)
├── principal/principal.go
├── sse/sse.go            # wire event
├── audit/audit.go        # Entry{ActorType, ActorID, Action, TargetType, TargetID, IP, Meta}; Writer{WriteTx, Write}
└── llm/                  # normalized provider-agnostic types
    ├── message.go  request.go  event.go  image.go  embed.go  stream.go
```

## 3. Domain model (full definitions)

```go
// ── ids ──
package ids
func New() uuid.UUID                       // uuid.Must(uuid.NewV7())
func Parse(s string) (uuid.UUID, error)    // rejects non-v7 for IDs we mint (version check), accepts any for foreign refs via ParseAny
func ParseAny(s string) (uuid.UUID, error)
func Time(id uuid.UUID) time.Time          // extracts the v7 timestamp (ms) — used for keyset cursors & partition routing

// ── money ──
package money
type Poisha int64                          // ৳1 = 100
func FromTaka(t int64) Poisha              // whole taka only; fractional input is a programming error
func (p Poisha) Taka() (whole int64, poisha int64)
func (p Poisha) Add(q Poisha) Poisha; func (p Poisha) Sub(q Poisha) Poisha
func (p Poisha) MulRatio(num, den int64) Poisha   // integer proration, rounds half-up; panics on den==0
func (p Poisha) VATPortion(rateBP int64) Poisha   // VAT inside a VAT-inclusive price; rateBP=1500 for 15%; = p*rate/(10000+rate), half-up
const Currency = "BDT"

// ── credits ──
package credits
type MC int64                              // millicredits; 1 credit = 1000 MC
const PerCredit MC = 1000
type RatePer1K int64                       // MC per 1,000 units (tokens) — matches model_prices.*_mc_per_1k
func Tokens(n int, r RatePer1K) MC         // ceil(n * r / 1000) — never under-charges
func Sum(parts ...MC) MC
func CeilDiv(a, b int64) int64             // shared helper, b>0
func (m MC) Credits() (whole int64, frac MC)
func (m MC) Clamp(lo, hi MC) MC
func Min(a, b MC) MC; func Max(a, b MC) MC
// Charge composes 00 §6.2: Charge(in, cachedIn, out, images, pages, tools, Rates) MC — computes each term in MC
// with per-term ceil, then sums (per-term ceil documented as policy: rounding favours platform by ≤ 6 MC/call).
type Rates struct{ In, CachedIn, Out RatePer1K; Image, Page, Tool MC }
type Units struct{ In, CachedIn, Out, Reasoning, Images, Pages, ToolCalls int }   // Reasoning billed at Out rate
func Charge(u Units, r Rates) MC

// ── cursor ──
package cursor
// Opaque keyset cursor: base64url( version(1B) | payload | HMAC-SHA256(key, version|payload)[:16] ).
// payload = JSON-free compact binary: kind(1B) | uuid(16B) | optional ts(8B) | optional sort key(len-prefixed ≤ 64B)
type Kind uint8                            // per list: ConversationsByLastMsg, MessagesByID, LedgerByID, ImagesByID, …
type Position struct{ Kind Kind; ID uuid.UUID; TS time.Time; Key []byte }
type Codec struct{ /* keys []([]byte) — first = active, rest = verify-only for rotation */ }
func NewCodec(active []byte, previous ...[]byte) *Codec    // keys ≥ 32 bytes
func (c *Codec) Encode(p Position) string
func (c *Codec) Decode(s string, want Kind) (Position, error) // apperr validation.failed on tamper/kind mismatch/version unknown
const MaxLen = 512

// ── clock ──
package clock
type Clock interface{ Now() time.Time }    // always UTC
type Real struct{}                         // time.Now().UTC()
type Fake struct{ /* mu; t */ }            // Set, Advance — tests only (build tag not required)
var Dhaka = time.FixedZone("Asia/Dhaka", 6*3600)          // BD has no DST
func StartOfDayDhaka(t time.Time) time.Time               // daily free allowance reset (00 §5)
func FiscalYearBD(t time.Time) int                        // July–June; FY label = start year (invoice numbering)

// ── principal ──
package principal
type Principal struct{ UserID, SessionID, WorkspaceID, DeviceID uuid.UUID; RiskTier string /* trusted|standard|limited */ }
func From(ctx context.Context) (Principal, bool)
func With(ctx context.Context, p Principal) context.Context
func MustFrom(ctx context.Context) Principal              // panics — only for handlers behind AuthRequired (covered by tests)
const (RiskTrusted = "trusted"; RiskStandard = "standard"; RiskLimited = "limited")

// ── sse ──
package sse
type Event struct{ ID uint64; Name string; Data []byte }  // Data = compact JSON (01 §6.3); no trailing newline
const (Meta = "meta"; Delta = "delta"; Reasoning = "reasoning"; Tool = "tool"; Citation = "citation"; Image = "image"
       Usage = "usage"; Error = "error"; Done = "done"; Reconnect = "reconnect")
func (e Event) AppendTo(b []byte) []byte  // "event: <name>\nid: <id>\ndata: <data>\n\n" — zero-alloc into caller buffer
```

### 3.1 `apperr`

```go
type Code string
type Error struct{ Code Code; Msg string; Meta map[string]any; Err error }
func (e *Error) Error() string; func (e *Error) Unwrap() error
func New(code Code, msg string, meta ...map[string]any) *Error
func Wrap(err error, code Code, msg string) *Error
func CodeOf(err error) Code                 // errors.As → Code; default Internal
func Status(c Code) int                     // table below
func Retryable(c Code) bool
```

| Constant | Code | HTTP | Retryable |
|----------|------|------|-----------|
| `ValidationFailed` | `validation.failed` | 400 | no |
| `AuthInvalid` / `AuthExpired` / `AuthReuseDetected` | `auth.invalid` / `auth.expired` / `auth.reuse_detected` | 401 | no |
| `AuthOTPInvalid` | `auth.otp_invalid` | 400 | no |
| `AuthOTPLocked` | `auth.otp_locked` | 429 | after `retry_after_s` |
| `AuthStepUpRequired` *(added)* | `auth.step_up_required` | 401 | no |
| `IntegrityFailed` | `integrity.failed` | 403 | no |
| `AccountSuspended` *(added)* | `account.suspended` | 403 | no |
| `PlanModelNotAllowed` / `PlanLimitExceeded` | `plan.model_not_allowed` / `plan.limit_exceeded` | 403 | no |
| `CreditsInsufficient` | `credits.insufficient` | 402 | no |
| `NotFound` | `not_found` | 404 | no |
| `ConflictIdempotency` / `ConflictState` | `conflict.idempotency` / `conflict.state` | 409 | no |
| `ModerationBlocked` | `moderation.blocked` | 422 | no |
| `RateLimited` / `ConcurrencyLimited` | `rate_limited` / `concurrency_limited` | 429 | yes (`Retry-After`) |
| `AppUpdateRequired` | `app.update_required` | 426 | no |
| `ProviderUnavailable` / `ProviderTimeout` / `Overloaded` | `provider.unavailable` / `provider.timeout` / `overloaded` | 503 | yes |
| `Maintenance` | `maintenance` | 503 | yes |
| `PaymentFailed` *(added)* | `payment.failed` | 402 | no |
| `Internal` | `internal` | 500 | no (never exposes `Msg`/`Err` to clients) |

The `Meta` keys that are serialized into problem+json form an allow-list: `required_mc`, `available_mc`, `retry_after_s`, `fields`, `category`, `required_plan`, `limit`, `reason` (for `conflict.state`: `device_cap`, `account_pending_deletion`, `team_owner`, `last_owner`, `export_recent`, …), `until` (for `account.suspended`). All other keys are log-only.

### 3.2 `llm` (normalized types)

```go
type Role string
const (RoleSystem Role = "system"; RoleUser = "user"; RoleAssistant = "assistant"; RoleTool = "tool")
type PartKind uint8
const (PartText PartKind = iota + 1; PartImage; PartFile; PartToolCall; PartToolResult)
type Part struct{ Kind PartKind; Text string; FileID uuid.UUID; MIME string
    URL string  /* short-lived signed URL for image/file inputs (filled by chat ContextBuilder) */
    Data []byte /* inline bytes when the provider requires them (adapter choice) */
    ToolCall *ToolCall; ToolResult *ToolResult }
type Message struct{ Role Role; Parts []Part }
type ToolSpec struct{ Name, Description string; JSONSchema []byte }
type ToolCall struct{ ID, Name string; Args []byte }
type ToolResult struct{ CallID string; Content string; IsError bool; Units int /* billable units; generation bills Units × price.ToolMC */ }
type ReasoningOpts struct{ Effort string /* low|medium|high */; BudgetTokens int; ExposeSummary bool }
type ChatRequest struct{ ProviderModelID string; System []Part; Messages []Message; Tools []ToolSpec
    MaxOutputTokens int; Temperature *float32; Reasoning *ReasoningOpts
    CacheBreakpoints []int /* indexes into Messages after which a provider cache marker may be placed */; UserRef string /* pseudonymous */
    Citations []Citation /* pre-numbered doc passages from document.Plan; NEVER sent to the provider; generation emits them as `citation` events after `meta` */ }
type EventKind uint8
const (EvDelta EventKind = iota + 1; EvReasoning; EvToolCall; EvCitation; EvUsage; EvDone)
type Citation struct{ N int; FileID uuid.UUID; FileName string; Page, PageTo int; Snippet string } // FileName/PageTo additive (document SPEC §4.2)
type Usage struct{ In, CachedIn, Out, Reasoning int }
type Event struct{ Kind EventKind; Text string; ToolCall *ToolCall; Citation *Citation; Usage *Usage; StopReason string }
const (StopEnd = "end"; StopMaxTokens = "max_tokens"; StopToolUse = "tool_use"; StopContentFilter = "content_filter")
type ChatStream interface{ Recv() (Event, error); Close() error } // io.EOF after Done; Close idempotent & safe concurrently with Recv
type ImageRequest struct{ ProviderModelID, Prompt, NegativePrompt string; Width, Height, N int; Style, Quality string; Seed *int64; UserRef string }
type ImageResult struct{ Images []ImageOut; Usage Usage }
type ImageOut struct{ Bytes []byte; MIME string; RevisedPrompt string; SafetyFlags []string; Provenance []byte /* C2PA if any */ }
type EmbedRequest struct{ ProviderModelID string; Inputs []string; Dimensions int }
type EmbedResult struct{ Vectors [][]float32; Usage Usage }
```

## 4. Ports & contracts

The canonical backend/SPEC §5 definitions above are **verbatim**. These names are additions:
- `ids.Time`, `cursor.Codec`, `clock.Fake`
- `credits.Charge` / `Rates` / `Units`
- `apperr.AuthStepUpRequired`, `apperr.PaymentFailed`, `apperr.Wrap` / `CodeOf` / `Status` / `Retryable`
- `principal.MustFrom`
- `sse.Event.AppendTo`
- the `llm` image/embed result fields

## 5. Use-cases

| Helper | Rule |
|--------|------|
| `credits.Charge` | Per-term ceil, then sum. Reasoning tokens use the `Out` rate. Negative units are a programming error (panic in debug, clamp to 0 in release with a metric). |
| `credits.Tokens` | `CeilDiv(int64(n)*int64(r), 1000)`. Overflow is guarded: `n ≤ 10M`, `r ≤ 10^9`, otherwise panic (caught by tests). |
| `money.VATPortion` | VAT-inclusive extraction for invoices (00 §7). The rate comes from config, not hard-coded. |
| `cursor.Decode` | Constant-time MAC compare. Tries the active key, then previous keys. Returns `validation.failed` (code), never 500. |
| `apperr` mapping | Only `platform/httpx/problem` turns `*Error` into problem+json. Modules never write HTTP statuses. |

## 6. Transport

N/A. `apperr.Status` is consumed by `platform/httpx`.

## 7. Persistence

N/A. `ids.Time` aligns with UUIDv7 ordering used by `(…, id DESC)` indexes (01 §5.3).

## 8. Jobs

N/A.

## 9. Concurrency & performance

- All types are value types or immutable after construction. `cursor.Codec` is safe for concurrent use (keys are read-only).
- `sse.Event.AppendTo` and `credits.Charge` do **0 allocations** (enforced by `testing.AllocsPerRun` = 0).
- `ids.New` stays under 100 ns/op. A v7 monotonic counter within the same millisecond is provided by `google/uuid`.

## 10. Security & abuse

- Cursor HMAC prevents forged keyset positions (BE-AB-12). Cursors never contain workspace or user IDs. Authorization is re-applied by every query.
- `apperr.Internal` never leaks `Msg`, `Err`, or SQL text to clients.
- `principal` has no setters other than `With`, which only `httpx` auth middleware calls (enforced by a depguard rule on `principal.With` callers).

## 11. Config

| Key | Used by | Default |
|-----|---------|---------|
| `CURSOR_KEYS_SECRET_REF` | `cursor.NewCodec` (active + previous) | required (≥ 32 B each) |
| `VAT_RATE_BP` | `money.VATPortion` callers (payment/invoices) | `1500` (verify, D-04) |

## 12. Observability

- `credits_negative_units_total` (should be 0).
- `cursor_decode_fail_total{reason=mac|kind|version|format}`.
- `apperr` codes are counted by httpx (`http_problems_total{code}`), not here.

## 13. Tests & acceptance checklist

- [ ] `credits.Charge` table tests: zero units → 0. One token at rate 1 → 1 MC (ceil). Reasoning billed at Out. Matches the 00 §6.2 worked examples.
- [ ] Property test (`rapid`): `Charge(u, r) ≥ exact rational cost` and `≤ exact + 6 MC`.
- [ ] `money.MulRatio` / `VATPortion` table tests: half-up rounding, `৳449` @15% → `VAT = 5857` poisha.
- [ ] `cursor`: round-trip, tamper (any bit flip → error), wrong kind → error, key rotation (old key verifies, new key encodes), `len ≤ MaxLen`.
- [ ] `clock.StartOfDayDhaka`: 2026-11-25T17:59:59Z → 2026-11-24T18:00Z; 18:00:00Z → 2026-11-25T18:00Z. `FiscalYearBD`: June→prev year, July→same year.
- [ ] `apperr`: every code in 01 §6.4 has a constant and a status. The test fails if `codes.go` and `api/components/schemas/ErrorCode` enum diverge (generated list compare).
- [ ] `sse.AppendTo` golden output matches `api/components/examples/sse/*.txt`. 0 allocs.
- [ ] `ids.Parse` rejects v4. `ids.Time` round-trips within 1 ms.
- [ ] `go list -deps ./internal/pkg/...` shows no non-std imports except `github.com/google/uuid`.
