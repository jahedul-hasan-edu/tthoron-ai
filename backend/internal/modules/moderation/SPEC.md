# moderation — Implementation Spec

> Folder: `backend/internal/modules/moderation/` · Parent: 01 §2.3 (step 8), §4.16, §10 (BE-AB-09) · 00 §8 · Backlog: BE-112 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- Input checks: a local filter plus an open safety-classifier model (Llama Guard–class) on **Hugging Face**, called through the gateway's `huggingface` upstream with a 300 ms budget. Built-in filters at OpenRouter and the upstream vendors also apply to paid models. There is no vendor moderation API.
- Output monitoring (`OutputMonitor`) applies to **all Hugging Face (open-source) models**.
- Mode selection (speculative or sequential).
- Output monitoring for OSS models, plus image-prompt and image-output checks.
- `moderation_events`, the strike ladder (`user_strikes`), and zero-tolerance escalation with an evidence vault.
- `POST /v1/reports` and the review-queue use-cases that `admin` mounts.

**Does NOT own:**
- Stopping streams. `generation` acts on verdicts.
- Account status changes. It requests them through the `AccountActions` port, implemented by `user`.
- Effective limits. `entitlement` reads `Restriction()`.

## 2. Files to create

```
moderation/
├── module.go
├── domain/
│   ├── entities.go       # Subject, Input, InputKind, Verdict, Action, Category, Mode, Strike, Restriction, Report, Evidence
│   ├── ports.go          # ProviderModerator, OSSClassifier, EventRepo, StrikeRepo, ReportRepo, EvidenceVault, AccountActions, TargetResolver, Alerter
│   ├── policy.go         # thresholds per category & input kind, strike ladder, ModeFor rules
│   └── errors.go
├── app/
│   ├── service.go        # CheckInput, ModeFor, OutputMonitor, CheckImage, Restriction (backend/SPEC §5 + additions)
│   ├── localfilter.go    # normalizer + Aho-Corasick matcher
│   ├── monitor.go        # streaming OutputMonitor
│   ├── strikes.go        # ladder state machine
│   ├── escalation.go     # zero-tolerance path
│   └── reports.go        # Submit, Queue, Resolve
├── infra/
│   ├── classifier.go     # safety-classifier call via gateway Router (huggingface upstream), 300 ms, verdict parse
│   ├── classifier_oss.go # OSS output/image classifier client
│   ├── lists/            # go:embed — en.txt, bn.txt, banglish.txt, zero_tolerance.txt, patterns.yaml
│   ├── repo_gorm.go, models_gorm.go, jobs.go, metrics.go
└── transport/ handler.go, dto.go, routes.go
```

## 3. Domain model

```go
type Category string // csam | violent_threat | weapons_mass_harm | self_harm | sexual | sexual_minors | hate | harassment | illicit
type Action string   // allow | warn | block
type Mode uint8      // ModeSpeculative | ModeSequential
type InputKind string // chat | image_prompt | agent_instructions | agent_publish
type Subject struct{ UserID, WorkspaceID uuid.UUID; RiskTier, Plan string; StrikeCount int }
type Input struct{ Kind InputKind; Text string; ImageFileIDs []uuid.UUID; Locale string }
type Verdict struct{ Action Action; Categories []Category; Source string /* local|provider|classifier */; ZeroTolerance bool }
type Restriction struct{ Level uint8 /* 0 none, 1 = 24h, 2 = 7d, 3 = suspended */; Until time.Time }
```

**Zero-tolerance categories:** `csam`, `sexual_minors`, `violent_threat` (credible), `weapons_mass_harm`. These always produce `block` with `ZeroTolerance=true` and are never downgraded by any other signal.

**Strike ladder** (per user; decays to 0 after 90 days with no block):

| Event | count → | Effect |
|-------|---------|--------|
| 1st block | 1 | Warning (in-app notice). No restriction. |
| 2nd block | 2 | Level 1: 24 h, Lite models only, no image generation |
| 3rd block | 3 | Level 2: 7 days |
| 4th block, or any zero-tolerance hit | 4 | Level 3: suspended → `AccountActions.Suspend`, plus an admin review item |

`warn` verdicts do not add strikes. Each transition writes `moderation_events` and publishes `Invalidator("entitlement", user_id)`.

## 4. Ports & contracts

**Exposed** (backend/SPEC §5, plus additions):
```go
func (s *Service) CheckInput(ctx, subj Subject, in Input) (Verdict, error)
func (s *Service) OutputMonitor(subj Subject, modelID string) Monitor              // nil if model Caps.SelfModerated
type Monitor interface{ Feed(text string) Verdict; Close(ctx context.Context) Verdict } // ADDED Close: final sync check
func (s *Service) ModeFor(subj Subject) Mode                                          // ADDED
func (s *Service) CheckImage(ctx, subj Subject, img []byte, mime string) (Verdict, error) // ADDED: OSS image outputs (image module)
func (s *Service) Restriction(ctx, userID uuid.UUID) (Restriction, error)            // ADDED: consumed by entitlement
func (s *Service) RecordBlock(ctx, subj Subject, v Verdict, generationID *uuid.UUID, stage string) error // ADDED: generation/image report final blocks
// review queue (mounted by admin): Queue(ctx, filter, cursor), Resolve(ctx, reportID, action, actorID)
```

**Consumed:**
```go
type ProviderModerator interface{ Check(ctx context.Context, text string, imageURLs []string) (map[Category]float32, error) }
type OSSClassifier    interface{ ClassifyText(ctx, text string) (map[Category]float32, error); ClassifyImage(ctx, img []byte, mime string) (map[Category]float32, error) }
type AccountActions   interface{ Suspend(ctx context.Context, userID uuid.UUID, reason string) error }          // user
type TargetResolver   interface{ Visible(ctx context.Context, p principal.Principal, t TargetType, id uuid.UUID) (bool, error) } // chat/image/agent via app adapter
type EvidenceVault    interface{ StoreTx(ctx context.Context, e Evidence) error }                                // table with restricted grants
type Alerter          interface{ Page(ctx context.Context, severity, summary string, refs map[string]string) }
```

## 5. Use-cases

### 5.1 `ModeFor(subj)`
Return `Sequential` if any of these is true:
- `subj.Plan == "bronze"`
- `subj.RiskTier == "limited"`
- `subj.StrikeCount > 0`

Otherwise return `Speculative`. Generation runs the speculative path in parallel with the provider call (see the generation spec §5.2).

### 5.2 `CheckInput(subj, in)`
1. **Normalize:** NFKC, lowercase, strip ZWJ/ZWNJ, unify Bengali nukta and visarga variants, collapse runs of 3 or more repeated characters, and map leetspeak and common Banglish transliterations from `banglish.txt`.
2. **Local filter:** Aho-Corasick over the normalized text plus regex `patterns.yaml`. Budget < 0.5 ms for 32 KB. The automaton is built once at boot.
   - A zero-tolerance list hit returns `block` immediately.
   - Other hits mark categories as `suspect`, so the provider check is mandatory even if it times out.
3. **Provider check:** `ProviderModerator.Check` behind a semaphore of 256, with a total budget of **300 ms including the wait**.
   - Scores are mapped through the thresholds table (§11): ≥ block → `block`, ≥ warn → `warn`.
   - `InputKind=image_prompt` uses the stricter table: `sexual ≥ 0.5` blocks, and any `sexual_minors` blocks.
4. **Timeout or provider error:**
   - If the local filter found nothing suspect, return the **local verdict** and enqueue `moderation.postcheck`.
   - If there are suspect categories, return `block` for Bronze or `limited` users and `warn` for others.
5. Persist `moderation_events` for every non-`allow` verdict. Do it asynchronously (a buffered channel batch writer, lossy only for `warn`); `block` events are written synchronously by `RecordBlock`.

### 5.3 `OutputMonitor(subj, modelID)`
- Returns nil when `catalog.Model.Caps.SelfModerated` is true (hosted providers).
- `Feed(text)` appends to the buffer. Every ~400 tokens (≈ 1,600 Latin or 640 Bengali characters) it runs the local filter **synchronously**, plus the `OSSClassifier.ClassifyText` **asynchronously** on the last 2 windows.
- It returns the latest *completed* verdict and never blocks the stream.
- `Close(ctx)` runs a final synchronous classifier pass over the tail, with a 300 ms budget.

### 5.4 `CheckImage(subj, img)`
`OSSClassifier.ClassifyImage` uses the image thresholds. A block is recorded through `RecordBlock(stage="image")`. The image module discards the bytes.

### 5.5 `RecordBlock` → strikes and escalation (`strikes.go`, `escalation.go`)

```sql
-- inside WithTx; lock row
INSERT INTO app.user_strikes(user_id, count, last_at) VALUES ($1, 0, now()) ON CONFLICT (user_id) DO NOTHING;
SELECT count, last_at FROM app.user_strikes WHERE user_id=$1 FOR UPDATE;
-- app: if last_at < now()-90d → count = 0; count++ ; restricted_until per ladder
UPDATE app.user_strikes SET count=$c, last_at=now(), restricted_until=$u WHERE user_id=$1;
INSERT INTO app.moderation_events(...) VALUES (...);
```
- After commit: publish `Invalidator("entitlement", user_id)`. At level 3, call `AccountActions.Suspend`.
- **Zero tolerance** (`v.ZeroTolerance`), in the same tx:
  - `EvidenceVault.StoreTx` stores the input text, the hashes, model, timestamps, and IP from the request context. Only the `trust_safety` role can read it, and it is kept under legal hold (D-03).
  - Set the strike count to 4 and suspend.
- After the tx:
  - `Alerter.Page("critical", …)` with IDs only, never content.
  - Create an `abuse_reports` row with `reason='zero_tolerance'` and status `escalated`, for legal reporting (D-03).

### 5.6 Reports (`POST /v1/reports`, review queue)
- **Submit** takes `{target_type: message|image|agent|user, target_id, reason: harmful|sexual|hate|harassment|misinformation|privacy|copyright|other, note?≤500}`.
  - `TargetResolver.Visible` must return true, else `not_found`.
  - `INSERT … ON CONFLICT (reporter_id, target_type, target_id) DO NOTHING`. Always returns 202, even for duplicates.
- **Queue:** keyset over `(status, created_at)` with filters for reason, target type, and age. **Resolve** takes `{action: dismiss|remove_content|strike|suspend}`, writes the audit log through `admin`, and runs `strike`/`suspend` through §5.5.

## 6. Transport

| Method | Path | Auth | RateClass | Idem | Notes |
|--------|------|------|-----------|------|-------|
| POST | `/v1/reports` | AuthRequired | write | — | Extra limit: 20 per user per day (Redis counter). 202. |

Admin routes (`/admin/v1/moderation/reports`, `…/{id}/resolve`, `…/users/{id}/strikes`) are registered by `admin` with permission `trust_safety:*`, and call this module's app methods.

## 7. Persistence

- **Tables:** `moderation_events`, `user_strikes`, `abuse_reports` (01 §5.2).
- **Added columns** on `moderation_events`: `source text`, `scores jsonb`, `input_sha256 bytea` (a hash only, never content), `input_kind text`.
- **Added table** `moderation_evidence(id uuid pk, user_id uuid, generation_id uuid, input_text text, meta jsonb, created_at timestamptz)`. `REVOKE ALL FROM app_api`; access only through the security-definer function used by the `trust_safety` admin role. Retention: legal hold.
- **Indexes:**
  - `moderation_events (user_id, created_at DESC)`
  - `abuse_reports (status, created_at)`
  - unique `abuse_reports (reporter_id, target_type, target_id)`
  - `user_strikes` PK `user_id`

## 8. Jobs

| Kind | Queue | Behavior |
|------|-------|----------|
| `moderation.postcheck` *(added)* | default | Re-run the provider check for inputs that timed out (args: `generation_id`, input text reference). On `block`, call `RecordBlock` (strike applied after the fact) and flag the message `parts.error` for review. Idempotent by `generation_id`. |
| `moderation.events_retention` *(added)* | maintenance (daily) | Delete `moderation_events` older than 24 months (01 §5.4), in batches. |

## 9. Concurrency & performance

- The local filter automaton is immutable after boot and shared by all goroutines. Normalization reuses pooled `[]rune` buffers.
- The provider client uses its own `http.Transport` (HTTP/2, `MaxIdleConnsPerHost 64`), a semaphore of 256, and pre-warm at boot.
- The monitor's async classifier calls are bounded per generation (≤ 1 in flight). Results arrive through an atomic verdict slot.
- **Budgets:** speculative mode adds ≈ 0 ms to TTFT (hidden behind provider TTFB). Sequential mode adds ≤ 300 ms p99. The local filter p99 is < 0.5 ms.

## 10. Security & abuse

- BE-AB-09 (harmful content) and BE-AB-01/02 (risk tier drives sequential mode).
- Evidence and content are **never logged**. Events store hashes and categories only. Alerts carry IDs only.
- Report spam is controlled by the dedupe and the daily cap. Reporters can't learn the outcome for other users' content.
- Blocklists are versioned in the repo and reviewed by trust and safety. Changes ship through a normal deploy.

## 11. Config

| Key | Default |
|-----|---------|
| `MOD_CLASSIFIER_MODEL_ID` | — (catalog id of the HF safety model) |
| `MOD_OSS_CLASSIFIER_URL` | — |
| `MOD_TIMEOUT` / `MOD_POOL` | `300ms` / `256` |
| `MOD_MONITOR_EVERY_TOKENS` | `400` |
| `MOD_STRIKE_DECAY_DAYS` | `90` |
| `MOD_REPORTS_PER_DAY` | `20` |
| `MOD_THRESHOLDS` (yaml) | chat: block 0.85 / warn 0.6 per category. image_prompt: sexual block 0.5. Zero-tolerance categories: block 0.4. |

## 12. Observability

- **Metrics:**
  - `moderation_action_total{stage,action,source}`
  - `moderation_provider_latency_seconds`
  - `moderation_fallback_total{reason}`
  - `moderation_local_filter_seconds`
  - `moderation_strikes_total{level}`
  - `moderation_zero_tolerance_total`
  - `reports_total{reason}`
  - `pool_wait_seconds{pool="moderation"}`
- **Spans:** `moderation.check_input` (attrs: mode, source, action), `moderation.monitor.window`.
- **Logs:** `user_id` (pseudonymous), categories, action. **No text.**

## 13. Tests & acceptance checklist

- [ ] Normalizer golden tests for Bangla (ZWJ/ZWNJ, nukta), Banglish, leetspeak, and repeated characters. Local filter recall on the curated test set ≥ 95% for zero-tolerance lists.
- [ ] `ModeFor` returns Sequential for free, limited, or struck users, and Speculative otherwise.
- [ ] Provider timeout at 300 ms falls back correctly for both the suspect and non-suspect paths, and `postcheck` is enqueued.
- [ ] Image-prompt thresholds are stricter than chat (table tests).
- [ ] The monitor never blocks `Feed` (timing test with a slow classifier). A block surfaces on the next `Feed`. `Close` does the final check.
- [ ] Strike ladder transitions, 90-day decay, and entitlement invalidation are published. Level 3 calls `Suspend`.
- [ ] Zero tolerance results in evidence stored in the restricted table, suspension, a page with no content, and an escalated report, all atomically (rollback test).
- [ ] Reports: a non-visible target returns 404, duplicates return 202 with no new row, and the daily cap gives 429.
- [ ] `app_api` cannot `SELECT` from `moderation_evidence` (grant test).
- [ ] Benchmark: local filter < 0.5 ms for 32 KB with 0 allocations per match after warm-up.

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- Moderation warn/block feed the abuse score (+10/+25); reporter accuracy score; reports ≤20/day per user, deduped per (reporter, target). Canonical matrix row: 03 §3; bounds: 03 §7.


## Device-only images (overrides earlier sections)

Image inputs and outputs are checked in memory. Zero-tolerance hits store only a perceptual hash, sha256 and metadata in `moderation_evidence`, never pixels (00 D-12).
