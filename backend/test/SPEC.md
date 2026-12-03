# test — Implementation Spec (harness, fake provider, load, chaos, security)

> Folder: `backend/test/` · Parent: 01 §13, §14, BE-STD-13 · Backlog: BE-009, BE-124, BE-125 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- Shared test infrastructure: the integration harness, fixtures, and test data builders.
- The **fake provider** service.
- k6 load, soak, and spike suites with SLO thresholds.
- Chaos scenarios.
- Cross-cutting security suites (authz matrix, SSRF, upload bombs).

**Does NOT own:**
- Unit tests. These live next to the code (`*_test.go` in each package).
- Module-specific integration tests. These live in the module and **use** this harness.

## 2. Files to create

```
backend/test/
├── harness/
│   ├── containers.go      # testcontainers: Postgres 18 + pgvector, Redis 7/Valkey, MinIO, Toxiproxy (opt-in)
│   ├── db.go              # migrate once per package (template DB clone per test: CREATE DATABASE … TEMPLATE)
│   ├── app.go             # boots internal/app API with fakes (in-process httptest.Server), returns Client
│   ├── client.go          # typed HTTP client (uses api/ generated types) + SSE reader + auth helpers
│   ├── builders.go        # NewUser(), NewWorkspace(), WithPlan("gold"), WithCredits(mc), NewConversation()…
│   └── clock.go           # shared fake clock wiring
├── fakeprovider/
│   ├── main.go            # standalone binary (docker image `fakeprovider`) + library for in-process use
│   ├── chat.go            # OpenAI-compatible /v1/chat/completions (stream + non-stream)
│   ├── images.go          # /v1/images/generations (returns deterministic PNG)
│   ├── embeddings.go      # /v1/embeddings (deterministic hash-seeded vectors)
│   ├── moderation.go      # /v1/moderations (flags on trigger words)
│   └── knobs.go           # §3 knobs: config + per-request headers
├── fixtures/
│   ├── sse/               # recorded provider streams per adapter (openai, anthropic, gemini, oss) incl. malformed
│   ├── files/             # pdf/docx/csv samples incl. bombs (zip bomb docx, deeply nested PDF, 10k-page PDF)
│   └── payments/          # gateway webhook/callback payload samples (sandbox captures, sanitized)
├── authz/
│   ├── matrix_gen.go      # generates endpoint × role × tenant cases from RouteSpec dump + OpenAPI
│   └── matrix_test.go
├── security/
│   ├── ssrf_test.go       # url_fetch guard suite
│   ├── upload_test.go     # bombs, polyglots, type spoofing
│   └── headers_test.go    # trusted proxies / ClientIP spoof, CORS, security headers
├── property/              # cross-module invariants (ledger, idempotency) — rapid
│   └── ledger_prop_test.go
├── chaos/
│   └── scenarios_test.go  # Toxiproxy-driven (tag: chaos)
└── load/                  # k6 (JavaScript)
    ├── lib/               # auth.js (pre-provisioned tokens), sse.js (k6 streaming helper), checks.js
    ├── smoke.js  baseline.js  sse_streams.js  spike.js  soak.js  payments.js
    └── thresholds.json    # single source of SLO thresholds (01 §13)
```

## 3. Domain model — fake provider knobs

These are set by config (`FAKE_*` env) as defaults and overridden per request by headers. The gateway forwards `X-Fake-*` headers **only when `APP_ENV != prod`**.

| Knob | Header | Default | Effect |
|------|--------|---------|--------|
| TTFT | `X-Fake-TTFT-Ms` | 400 | Delay before the first chunk |
| Tokens/sec | `X-Fake-TPS` | 60 | Chunk cadence (1 token ≈ 4 chars) |
| Output tokens | `X-Fake-Out-Tokens` | min(max_tokens, 300) | Length of the reply |
| Error rate | `X-Fake-Error-Rate` | 0 | Probability of 5xx before the first byte |
| Mid-stream error | `X-Fake-Fail-After-Tokens` | — | Abort the stream with an error event after N tokens |
| Stall | `X-Fake-Stall-Ms` / `X-Fake-Stall-After` | — | Pause mid-stream (tests the 45 s idle timeout) |
| Rate limit | `X-Fake-429-Rate` | 0 | 429 with rate-limit headers (tests key-pool header learning) |
| Usage | `X-Fake-Usage` | computed | Override the reported `{in,cached_in,out,reasoning}` |
| Malformed | `X-Fake-Malformed` | — | `bad_json`, `missing_done`, `split_utf8`, `dup_ids` |
| Tool call | `X-Fake-Tool-Call` | — | Emit a tool_call with the given name and args |

Output is a deterministic lorem in English and Bangla (`X-Fake-Lang: bn`), seeded by the request hash, so golden tests are stable.

## 4. Ports & contracts

```go
// harness
func Postgres(t testing.TB) *pgxpool.Pool                 // migrated template clone; parallel-safe
func Redis(t testing.TB) *redis.Client                     // FLUSHDB per test via key prefix isolation
func MinIO(t testing.TB) storage.Config
func StartAPI(t testing.TB, opts ...Option) *Client         // full app graph; fake provider, sms sink, fake integrity
type Client struct{ /* baseURL, http */ }
func (c *Client) As(u builders.User) *Client                 // sets bearer + device headers
func (c *Client) Stream(path string, body any, idem string) (*SSEReader, error)
type SSEReader struct{ /* Next() (sse.Event, error); All() []sse.Event */ }
// fakeprovider
func NewServer(cfg Knobs) *httptest.Server                    // in-process
```

- The integrity fake returns the tier from the `X-Test-Integrity: trusted|standard|limited` header.
- The SMS sink exposes the last OTP via `harness.LastOTP(phone)`.

## 5. Use-cases (suites)

| Suite | Location | Trigger | Content |
|-------|----------|---------|---------|
| Integration | modules + `harness` | every PR | Repositories against real PG/Redis/MinIO. API flows via `StartAPI`. |
| Property | `test/property` | every PR | Ledger invariants (§5.1), idempotency replay equivalence |
| Concurrency | `test/property` + credit module | every PR | 200 parallel reserve/settle on one wallet: never negative, no double capture, no deadlock (01 §14) |
| Authz matrix | `test/authz` | every PR | §5.2 |
| Security | `test/security` | every PR | §5.3 |
| Contract | `api/` + schemathesis vs staging | nightly | api/SPEC §13 |
| Load | `test/load` | PR (smoke), nightly (baseline, sse, spike), weekly (soak) | §5.4 |
| Chaos | `test/chaos` | nightly on staging | §5.5 |

### 5.1 Ledger property test (`property/ledger_prop_test.go`)

Random sequences of grant, reserve, settle (actual ≤ hold), release, expire-sweep, top-up fulfil, and refund reversal, run against the real DB. After each step:
- `Σ ledger.amount_mc == wallet.balance_mc`
- `Σ active holds == wallet.held_mc`
- `0 ≤ held ≤ balance`
- `Σ grants.remaining == balance`
- No grant is consumed out of expiry order (00 §6.4).

### 5.2 Authz matrix

- `matrix_gen.go` reads the `RouteSpec` dump (internal/app boot test) and OpenAPI path params.
- For every route × {anonymous, owner, same-workspace member (Phase 3), other-tenant user, suspended user, admin token on public API} it generates the expected outcome:
  - 401 for anonymous on `AuthRequired`
  - **404** for a foreign tenant (01 §6.1)
  - 403 for suspended on generation and payments
- Fixture IDs come from builders. CI fails if a route lacks a case (coverage = 100% of routes).

### 5.3 Security suites

**SSRF** (`url_fetch` tool guard, BE-AB-10/API7). Targets, all of which must be blocked:
- `127.0.0.1`, `[::1]`, `10/8`, `172.16/12`, `192.168/16`, `100.64/10`, `169.254.169.254`, `fd00::/8`
- decimal and octal IP encodings
- a DNS name resolving to a private IP
- **DNS rebinding** (a resolver fake alternating public/private)
- a redirect chain to private (> 3 hops is blocked anyway)
- `file://`, `gopher://`, non-80/443 ports
- 2 MB size cap and 10 s timeout enforced

**Upload:**
- zip-bomb DOCX
- PDF with 10k pages (page-cap reject)
- deeply nested PDF objects (extractor time/memory limit)
- polyglot JPEG/HTML
- MIME spoof (`.pdf` that is an EXE)
- EICAR test string (ClamAV reject → quarantine)
- oversized upload vs presign policy

**Headers:**
- spoofed `X-Forwarded-For` from an untrusted peer does not change `ClientIP`
- no CORS on public routes
- `Cache-Control: no-store` on authed responses

### 5.4 k6 load scenarios (`thresholds.json` = 01 §13)

| Script | Shape | Thresholds |
|--------|-------|------------|
| `smoke.js` | 1 min, 20 VUs, all read routes + 1 stream | `http_req_failed < 0.5%` |
| `baseline.js` | Cached GETs ramping to 3,000 RPS per instance | `p(50)<15ms, p(95)<50ms, p(99)<120ms` (server time via `Server-Timing`) |
| `sse_streams.js` | Ramp to 5,000 concurrent streams per instance (fake provider TPS 60, 300 tokens) | Gateway overhead p95 < 40 ms (scraped metric), chunk delivery p95 < 30 ms, 0 dropped settlements, idle stream memory < 64 KB (RSS delta / streams) |
| `spike.js` | 0 → 3× peak in 30 s | Bronze-tier gen is shed **first**: paid success ≥ 99%, 503s carry `Retry-After`, no 5xx other than 503, recovery < 60 s |
| `soak.js` | 1 h at 2× launch peak (01 §9) | No upward trend in heap or goroutines (Pyroscope diff), DB pool acquire p99 < 2 ms, ledger drift 0 |
| `payments.js` | Intent create + simulated webhook races (duplicate, out-of-order, webhook-before-redirect) | Exactly one fulfilment per intent. Credits visible p95 < 10 s. |

**Load runs always target the fake provider. Real provider keys are forbidden in load environments** (enforced by config validation in `APP_ENV=loadtest`).

### 5.5 Chaos scenarios (Toxiproxy between api ↔ PG/Redis/fake provider)

| Scenario | Expected (01 §11) |
|----------|-------------------|
| Redis down | L4: local limiter at half limits, reattach disabled, generation continues, no 500s |
| PG +200 ms latency | Pool wait alert. Non-AI p99 degrades but no timeouts beyond the statement timeout. Usage charts serve stale. |
| Provider 100% 5xx | Breaker opens. Fallback model used (`meta.fallback_from`). Holds released for failed-before-first-token. |
| Provider stall 60 s mid-stream | Idle timeout at 45 s. Generation `interrupted`. Partial settled. Client receives `error{retryable}`. |
| Kill an api pod mid-stream | Client reattaches on another pod via Redis Streams, with no duplicate or missing event IDs |
| Moderation API timeout | Local filter + async post-check. TTFT unaffected. |

## 6. Transport

The fake provider is a **fake OpenAI-compatible upstream** serving **both** adapters. It listens on `:7070`. Routes: `/v1/chat/completions`, `/v1/images/generations`, `/v1/embeddings`, `/healthz`. In local, CI, and loadtest environments, `OPENROUTER_BASE_URL` and `HF_BASE_URL` both point at `http://fakeprovider:7070/v1`.
- It can emulate OpenRouter's comment keep-alives and usage-cost field.
- It can emulate HF's 503 "loading" cold start (knob `cold_start_ms`).

## 7. Persistence

- Each test gets a DB cloned from a migrated template (`CREATE DATABASE t_<rand> TEMPLATE app_template`) in about 50 ms.
- Redis isolation uses a per-test key prefix (`t:<rand>:`), configured through the redis client's prefix option.

## 8. Jobs

- `harness.RunJobs(t, kinds...)` drains River queues synchronously for deterministic tests.
- Periodic jobs are invoked directly with the fake clock.

## 9. Concurrency & performance

- `go test -race -shuffle=on -count=1` in CI. Packages run in parallel. Containers are shared per package via `TestMain`.
- `goleak.VerifyTestMain` runs in every package that starts goroutines (BE-STD-13).
- Benchmarks (`-bench`, `benchstat` vs main) are required on hot-path PRs (BE-STD-14). The CI job comments the delta.

## 10. Security & abuse

- Fixtures contain no real PII or secrets. Payment captures are sanitized (scripted redaction plus review).
- The fake provider refuses to start if `APP_ENV=prod`.

## 11. Config

| Key | Default |
|-----|---------|
| `TEST_PG_IMAGE` | `pgvector/pgvector:pg18` |
| `TEST_REDIS_IMAGE` | `valkey/valkey:8` |
| `TEST_MINIO_IMAGE` | `minio/minio:latest-pinned-digest` |
| `FAKE_TTFT_MS`, `FAKE_TPS`, `FAKE_ERROR_RATE` | `400`, `60`, `0` |
| `K6_TARGET`, `K6_TOKENS_FILE` | staging URL, pre-provisioned token pool |

## 12. Observability

- k6 outputs to Prometheus remote-write (staging Grafana). Each run is annotated on dashboards.
- The soak test captures Pyroscope profile diffs vs the previous release (01 §12 regression gate).

## 13. Tests & acceptance checklist

- [ ] `harness.StartAPI` boots the full graph in < 3 s with containers warm.
- [ ] The fake provider passes every adapter golden test for its OpenAI-compatible format. Each knob has a test.
- [ ] Ledger property test runs 10k sequences in CI (≤ 60 s) with zero invariant violations.
- [ ] Authz matrix covers 100% of registered routes. A new route without a case fails CI.
- [ ] SSRF suite: all listed vectors are blocked, and the public-URL control case succeeds.
- [ ] k6 thresholds are loaded from `thresholds.json` only. Nightly fails on breach. The release pipeline gates on the last nightly.
- [ ] Each chaos scenario has an automated assertion and runs nightly on staging.
- [ ] No test depends on wall-clock time (fake clock everywhere, lint: no `time.Sleep` in `_test.go` except chaos).

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- Abuse suite in backend/test/abuse/ is a release gate: per-class rate limits, ceilings, authz matrix, Bronze→OpenRouter leak test, replay, enumeration timing, SSRF and upload corpora, fuzzing, cost bombs, abuse-score convergence. Canonical matrix row: 03 §3; bounds: 03 §7.


## Device-only images (overrides earlier sections)

Add tests: multipart limits and bomb inputs, `reattach_images` sha mismatch, download-token single use and replay, and a refund when an image expires undelivered.
