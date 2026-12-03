# payment — Implementation Spec

> Folder: `backend/internal/modules/payment/` · Parent: 01 §4.13, §6.2, §10 (BE-AB-07); 00 §7 · Backlog: BE-116, BE-117, BE-126 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- BDT payment intents and the gateway adapter port.
- Adapters: `bkash`, `sslcommerz`, `nagad`, and `playbilling` (conditional on D-01).
- Server-to-server verification, webhooks/IPN, the idempotent fulfilment transaction, reconciliation, refunds, and chargebacks.
- Invoices (numbering, VAT line, PDF) and gateway availability for `/config`.

**Does NOT own:** what a purchase grants. That belongs to the registered `Fulfiller`s: `credit` handles `topup`, `subscription` handles `subscription`. Payment also doesn't own prices (it reads them via a `Quoter`, which snapshots catalog prices) or renewal scheduling (subscription calls `ChargeRecurring`).

**Prime directive:** money received is always honored or refunded. Fulfilment happens **exactly once**. The client redirect is never trusted.

## 2. Files to create

```
payment/
├── module.go
├── domain/
│   ├── entities.go          # Intent, Snapshot, Refund, Invoice, PaymentEvent, Verification, statuses
│   ├── ports.go             # Gateway, RecurringGateway, Fulfiller, Quoter, Reverser, Repository, InvoiceRenderer
│   ├── statemachine.go      # allowed transitions (pure)
│   ├── vat.go               # VAT-inclusive split (pure)
│   └── errors.go
├── app/
│   ├── service.go           # facade
│   ├── usecase_create_intent.go
│   ├── usecase_verify.go    # GET intent verify + webhook + reconcile share this path
│   ├── usecase_fulfil.go    # the single fulfilment tx
│   ├── usecase_refund.go    # refunds + chargebacks
│   ├── usecase_recurring.go # ChargeRecurring (called by subscription)
│   ├── usecase_play.go      # Play purchase verify + ack + RTDN (D-01)
│   ├── invoices.go          # numbering, VAT, render job enqueue
│   └── availability.go      # gateway visibility for remoteconfig
├── infra/
│   ├── gateways/{bkash,sslcommerz,nagad,playbilling}/adapter.go   # each implements domain.Gateway
│   ├── repo_gorm.go, models_gorm.go
│   ├── pdf/renderer.go      # invoice PDF (see §5.8)
│   ├── jobs.go              # payment.verify, payment.reconcile, payment.settlement_report, payment.refund_retry,
│   │                        # payment.play_ack, invoice.render
│   └── metrics.go
└── transport/
    ├── handler.go           # /v1/payments/*, /v1/billing/invoices*, /v1/billing/play/verify
    ├── webhook.go           # /webhooks/payments/{gateway}, /webhooks/google-play
    ├── return_page.go       # GET /pay/return (App Link fallback page)
    ├── dto.go
    └── routes.go
```

## 3. Domain model

```go
type Purpose string // topup | subscription
type Status  string // created | pending | succeeded | failed | cancelled | expired | review | refunded | partially_refunded | disputed

type Snapshot struct {        // frozen at intent creation by the Quoter; fulfilment reads ONLY this
    Kind         string        // topup | sub_new | sub_renew | sub_upgrade
    ProductID    string; PlanID string; PriceVersion int
    CreditsMC    credits.MC    // credits to grant
    ValidityDays int           // topup
    PeriodDays   int           // subscription
    Proration    *Proration    // upgrade only: {FromPlan, ToPlan, FractionPPM int64, PeriodEnd time.Time}
}
type Intent struct {
    ID, WorkspaceID, UserID uuid.UUID; Purpose Purpose; RefID string
    AmountPoisha, VATPoisha money.Poisha; Currency string /* "BDT" */
    Gateway, GatewayRef, GatewayTxnID, CheckoutURL string; Status Status; Snapshot Snapshot
    IdempotencyKey string; ExpiresAt time.Time; PaidAt *time.Time; LastVerifiedAt *time.Time
    ErrorCode string; CreatedAt, UpdatedAt time.Time
}
type GatewayStatus string // paid | pending | failed | cancelled | unknown
type Verification struct{ GatewayRef, GatewayTxnID, MerchantID, Currency string; AmountPoisha money.Poisha
                          Status GatewayStatus; PaidAt *time.Time; Raw []byte }
```

**State machine** (`statemachine.go`, enforced by conditional `UPDATE … WHERE status IN (…)`):

| From | Event | To |
|------|-------|----|
| — | intent row inserted | `created` |
| `created` | gateway create OK | `pending` |
| `created` | gateway create error | `failed` |
| `created`, `pending`, `expired`, `cancelled`, `failed` | verified `paid` + all checks pass | `succeeded` (late money is **honored**) |
| `created`, `pending`, `expired`, `cancelled`, `failed` | verified `paid` + amount/currency/merchant mismatch | `review` (finance queue, no fulfilment) |
| `pending` | verified `failed` / `cancelled` | `failed` / `cancelled` |
| `pending` | `expires_at` passed and gateway ≠ paid | `expired` |
| `succeeded` | refund (full / partial) | `refunded` / `partially_refunded` |
| `succeeded`, `partially_refunded` | chargeback / dispute notice | `disputed` |

## 4. Ports & contracts

**Canonical:** `Fulfiller` (backend README §5).

```go
type Fulfiller interface{ Purpose() string; FulfilTx(ctx context.Context, in Intent) error }
// ADDED ports (implemented by credit for "topup", subscription for "subscription"; registered by Purpose in internal/app)
type Quoter   interface{ Purpose() string; Quote(ctx context.Context, p principal.Principal, refID string) (Quote, error) } // Quote{AmountPoisha; Snapshot}
type Reverser interface{ Purpose() string; ReverseTx(ctx context.Context, in Intent, mode RefundMode) (ReverseResult, error) } // {ReversedMC, GrantedMC}

type Gateway interface {
    ID() string
    Capabilities() Capabilities // {Recurring, RefundPartial, Webhook, RequiresExecute bool}
    CreatePayment(ctx context.Context, in CreateInput) (CreateOutput, error)      // → GatewayRef, CheckoutURL, ExpiresAt
    Verify(ctx context.Context, in Intent) (Verification, error)                 // execute/validate step; idempotent; uses GatewayRef only
    Query(ctx context.Context, gatewayRef string) (Verification, error)
    Refund(ctx context.Context, in RefundInput) (RefundResult, error)            // RefundInput{Intent, AmountPoisha, RefundRef(idempotent)}
    ParseWebhook(ctx context.Context, r *http.Request, body []byte) (WebhookEvent, error) // authenticity check inside
}
type RecurringGateway interface {
    Gateway
    CreateAgreement(ctx context.Context, in AgreementInput) (CreateOutput, error)
    ChargeAgreement(ctx context.Context, agreementRef string, amount money.Poisha, key string) (Verification, error)
    CancelAgreement(ctx context.Context, agreementRef string) error
}
```

**Facade** (`app/service.go`):

```go
func (s *Service) CreateIntent(ctx, p principal.Principal, in CreateIntentInput /*purpose, ref_id, gateway, idem key*/) (Intent, error)
func (s *Service) GetIntent(ctx, p principal.Principal, id uuid.UUID) (Intent, error)          // triggers verify if pending
func (s *Service) ChargeRecurring(ctx, r ChargeRequest) (Intent, error)                       // subscription.renew
func (s *Service) Refund(ctx, r RefundRequest) (Refund, error)                                // admin
func (s *Service) Availability(ctx) []GatewayAvailability                                     // remoteconfig: hidden gateways
```

**Gateway adapters.** Port-level descriptions only. Exact endpoints, field names, and signing schemes come **from each vendor's merchant docs**.

| Adapter | Create | Verify / execute | Webhook | Refund | Recurring |
|---------|--------|------------------|---------|--------|-----------|
| `bkash` | Tokenized checkout create (token grant with cached, auto-refreshed auth token) → checkout URL | **Execute is required** after the customer returns, then query by `GatewayRef` | Per gateway docs (if enabled). Otherwise rely on GET verify + reconcile. | Refund API | Agreement-based tokenized flow **where enabled for the merchant** |
| `sslcommerz` | Session init → hosted gateway page URL | **Validation API call** on IPN or return. Never trust IPN fields alone. | IPN to `/webhooks/payments/sslcommerz` | Refund API (async status query) | Card tokenization if enabled (capability flag) |
| `nagad` | Signed initialize + complete (request signing and response verification per gateway docs) → checkout URL | Verify by payment reference | Callback per gateway docs | Per gateway docs | No (initially) |
| `playbilling` | N/A (purchase happens in the app) | Google Play Developer API purchase lookup | RTDN via Pub/Sub push | Voided purchases + refund API | Play subscriptions |

## 5. Use-cases

### 5.1 CreateIntent (`POST /v1/payments/intents`)

1. **Validate:**
   - `purpose` and `gateway` are enabled and not hidden (§5.9).
   - The gateway breaker is closed.
   - The user has ≤ 5 `created|pending` intents (`pay` rate class).
2. `quote := quoters[purpose].Quote(p, ref_id)`. The amount is **always** server-computed. `vat = round_half_up(amount × r / (10000 + r))` with `r = VAT_RATE_BPS` (VAT-inclusive, D-04).
3. **Tx A:**
   ```sql
   INSERT INTO app.payment_intents (…, status = 'created', snapshot, request_hash)
   ON CONFLICT (user_id, idempotency_key) DO NOTHING RETURNING id
   ```
   On conflict: same `request_hash` returns the existing intent. A different hash returns `409 conflict.idempotency`.
4. **No tx:** `gateway.CreatePayment` (timeout 15 s, breaker), with return URL `PAY_RETURN_URL?intent=<id>`.
5. **Tx B:**
   - Success: `UPDATE … SET status='pending', gateway_ref, checkout_url, expires_at WHERE id=$id AND status='created'`.
   - Error: `status='failed', error_code`. The client retries with a **new** idempotency key.
6. Return `{intent_id, checkout_url, expires_at, amount_poisha, vat_poisha}`.

### 5.2 Verify (shared path)

The triggers are:
- `GET /v1/payments/intents/{id}` while `pending` and `last_verified_at < now() − 2 s`.
- A webhook.
- The `payment.verify` job (enqueued by `/pay/return`).
- Reconciliation.

**Singleflight** per intent ID inside the instance. Steps:
1. `v := gateway.Verify(intent)`. **No tx; network.**
2. Map `v` to an event and run **Fulfil** (5.3) or a failure transition.
3. Stamp `last_verified_at`.

**Checks before success:**
- `v.AmountPoisha == intent.AmountPoisha`
- `v.Currency == "BDT"`
- `v.MerchantID == configured merchant`
- `v.GatewayRef == intent.GatewayRef`

Any mismatch transitions to `review` and alerts finance.

### 5.3 Fulfil — the single exactly-once transaction

```go
txm.WithTx(ctx, func(ctx context.Context) error {
    // 1) conditional transition — the race arbiter (webhook vs GET vs reconcile)
    //    UPDATE app.payment_intents SET status='succeeded', paid_at=$paid, gateway_txn_id=$txn, updated_at=now()
    //     WHERE id=$id AND status IN ('created','pending','expired','cancelled','failed') RETURNING *;
    //    0 rows ⇒ already fulfilled/terminal ⇒ return nil (no-op)
    // 2) fulfillers[intent.Purpose].FulfilTx(ctx, intent)       // credit GrantTx / subscription activation
    // 3) invoice: allocate number (gapless, §7) + INSERT invoices
    // 4) enq.InsertTx(invoice.render{invoice_id}); notification.EnqueueTx(payment_result{intent_id})
    return nil
})
```

Exactly-once has three layers of defense:
1. The conditional status update.
2. `UNIQUE(gateway, gateway_ref)`.
3. The fulfiller's ledger idempotency keys (`topup:<intent>` and `plan:<sub>:<period_start>`).

### 5.4 Webhooks (`POST /webhooks/payments/{gateway}`)

1. IP allowlist check (per gateway, from config). Body ≤ 64 KB, read raw.
2. `ev := gateway.ParseWebhook(r, body)`. Authenticity is checked by signature or by the validation API, per gateway.
3. Run `INSERT INTO app.payment_events … ON CONFLICT (gateway, gateway_event_id) DO NOTHING`. Duplicates return 200 immediately.
4. Look up the intent by `gateway_ref`:
   - **Found:** Verify + Fulfil synchronously (≤ 10 s budget). On timeout, enqueue `payment.verify`.
   - **Not found** (webhook raced ahead of Tx B): store the event with `intent_id NULL` and enqueue `payment.verify{gateway_ref}` with a 30 s delay. Reconciliation is the backstop.
5. Always return `200` once the event is persisted. Persist failures return `5xx` so the gateway retries.

### 5.5 Reconciliation

| Job | What it does |
|-----|--------------|
| `payment.reconcile` (5 min) | `SELECT … WHERE status IN ('created','pending') AND created_at BETWEEN now()−48h AND now()−2min ORDER BY created_at LIMIT 200`, then `gateway.Query` and Verify/Fulfil or `failed` or `expired`. Also re-drives `payment_events` with `intent_id IS NULL`. |
| `payment.settlement_report` (daily, 06:00 Asia/Dhaka) | Fetches each gateway's settlement report (per gateway docs) and matches by `gateway_txn_id`. Mismatches (missing, extra, amount) are written to `payment_reconcile_issues` and land in the finance queue (admin). |

### 5.6 Refunds (admin-initiated; `Refund(ctx, RefundRequest{IntentID, Mode: unused_credits|platform_fault, Reason, ActorID, IdempotencyKey})`)

1. **Tx 1:**
   - Lock the intent (`FOR UPDATE`). It must be `succeeded` or `partially_refunded`.
   - `rr := reversers[purpose].ReverseTx(intent, mode)`. Credits are removed **first**, so they can't be spent during the refund.
   - Compute the refund amount:
     - `unused_credits`: `refund = floor(amount × rr.ReversedMC / rr.GrantedMC)`.
     - `platform_fault`: `refund = amount − already_refunded`.
   - Insert `payment_refunds` (status `pending`, unique idempotency key).
2. **No tx:** `gateway.Refund(intent, refund, refund_ref = refund.ID)`.
3. **Tx 2:** refund `succeeded`. Intent becomes `refunded` if the refund total equals the amount, otherwise `partially_refunded`. Write an invoice credit note row (§7).
   - On gateway failure: `payment.refund_retry` (×5, backoff), then `failed` and the finance queue. **Credits stay reversed.** Finance resolves manually.

### 5.7 Chargebacks and disputes

A dispute notice (webhook or manual) runs one tx:
- Intent becomes `disputed`.
- `ReverseTx(mode=all_remaining)`.
- Insert `payment_holds(workspace_id, reason='chargeback')`.
- Notify trust and safety.

Entitlements treat an active `payment_holds` row as **paid features restricted** (BE-AB-07). Release happens only through admin.

### 5.8 Invoices (BE-117)

- **Numbering** is gapless, sequential per **fiscal year**. The Bangladesh fiscal year runs July–June; **verify with finance (D-04)**. `fy := clock.FiscalYearBD(now)` (Asia/Dhaka; label = start year, e.g. `2026` for 2026-27).
  ```sql
  SELECT app.next_invoice_number($fy);   -- canonical, owned by migrations (app.invoice_counters); returns 'INV-{fy}-{000000}'
  ```
  This runs inside the fulfil tx, so a rollback leaves no gap. Postgres `SEQUENCE` is **not** used, because sequences are not gapless. The payment module never touches `invoice_counters` directly.
- **Content:** seller details (legal entity, VAT reg no — config), buyer workspace, item, amount, VAT line, total, gateway and transaction reference.
- **Render:** `invoice.render` runs in the worker and produces a PDF in the private bucket (`pdf_key`).
  - v1 renders in **English** with a Go PDF library.
  - A Bangla invoice needs complex-script shaping (HarfBuzz). Use a headless-Chromium sidecar when a bn invoice is required (P2).
- **Download:** `GET /v1/billing/invoices/{id}` returns metadata plus a **signed URL (TTL 15 min)**. Refunds produce a credit-note row that references the original invoice.

### 5.9 Availability (`/config` integration)

`Availability()` returns `[]{gateway, visible bool, reason}`. A gateway is hidden when:
- an admin disabled it,
- its breaker is open, or
- its success ratio over 15 min is < 50% (≥ 20 attempts).

`remoteconfig` lists visible gateways, so the app hides the method tile gracefully.

### 5.10 Google Play path (conditional on D-01)

**`POST /v1/billing/play/verify {purchase_token, product_id, kind}`:**
1. Google Play Developer API lookup with a service account.
2. Check: package name, product → catalog mapping, purchase state = purchased, and `obfuscatedAccountId == HMAC(workspace_id)`, which the app set at purchase.
3. Upsert the intent: `gateway='playbilling'`, `gateway_ref = order ID`, unique.
4. Fulfil tx.
5. Then **acknowledge server-side** with job `payment.play_ack`, retried until success, alerting if not acknowledged within 48 h. Google auto-refunds unacknowledged purchases.

**RTDN** arrives at `POST /webhooks/google-play`:
- Pub/Sub push with **OIDC JWT verification** (audience and service account).
- Renewals become new intents per period (`sub_renew`). Cancellations and expirations notify subscription. Voided purchases follow the refund/chargeback path.
- Margin config accounts for Play's service fee.

## 6. Transport

| Method | Path | Auth | RateClass | Idempotency | Timeout | Priority |
|--------|------|------|-----------|-------------|---------|----------|
| POST | `/v1/payments/intents` | AuthRequired | pay | IdemPostgres | 20 s | Critical |
| GET | `/v1/payments/intents/{id}` | AuthRequired | read | IdemNone | 15 s | Critical |
| POST | `/v1/billing/play/verify` | AuthRequired | pay | IdemPostgres | 15 s | Critical |
| GET | `/v1/billing/invoices` | AuthRequired | read | IdemNone | 3 s | Normal |
| GET | `/v1/billing/invoices/{id}` | AuthRequired | read | IdemNone | 3 s | Normal |
| POST | `/webhooks/payments/{gateway}` | AuthWebhook | webhook | IdemNone (event-ID dedupe) | 10 s | Critical |
| POST | `/webhooks/google-play` | AuthWebhook | webhook | IdemNone | 10 s | Critical |
| GET | `/pay/return` *(ADDED; not under /v1)* | AuthNone | auth | IdemNone | 2 s | Normal |

`/pay/return` is the App Link target. If the OS opens the app, the server never sees it. Otherwise it serves a minimal static HTML page ("Return to app" button + deep link) and enqueues `payment.verify{intent}`. Query params are **hints only**.

**DTO and validation:**
- `purpose ∈ {topup, subscription}`.
- `ref_id` is a non-empty catalog ID (`topup`: product ID; `subscription`: `ref_id` from the subscription `change` quote, e.g. `sub_new:<plan>` or `sub_upgrade:<plan>`).
- `gateway ∈` visible gateways.
- An intent belonging to a different workspace returns 404.

## 7. Persistence

**Tables owned:** `payment_intents`, `payment_events`, `invoices` (01 §5.2), plus these additions:

```sql
ALTER TABLE app.payment_intents ADD COLUMN vat_poisha bigint NOT NULL DEFAULT 0, ADD COLUMN snapshot jsonb NOT NULL,
  ADD COLUMN request_hash bytea NOT NULL, ADD COLUMN checkout_url text, ADD COLUMN gateway_txn_id text,
  ADD COLUMN paid_at timestamptz, ADD COLUMN last_verified_at timestamptz, ADD COLUMN error_code text;
ALTER TABLE app.invoices ADD COLUMN fiscal_year int NOT NULL,
  ADD COLUMN kind text NOT NULL DEFAULT 'invoice' CHECK (kind IN ('invoice','credit_note')), ADD COLUMN original_invoice_id uuid;
-- invoices.number (unique) comes from app.next_invoice_number(fy); counters live in app.invoice_counters (migrations SPEC)
CREATE TABLE app.payment_refunds (id uuid PRIMARY KEY, intent_id uuid NOT NULL, amount_poisha bigint NOT NULL CHECK (amount_poisha > 0),
  reversed_mc bigint NOT NULL, mode text NOT NULL, status text NOT NULL, gateway_refund_ref text, reason text, actor_id uuid NOT NULL,
  idempotency_key text NOT NULL UNIQUE, created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL);
CREATE TABLE app.payment_holds (id uuid PRIMARY KEY, workspace_id uuid NOT NULL, reason text NOT NULL, intent_id uuid,
  created_at timestamptz NOT NULL, cleared_at timestamptz, cleared_by uuid);
CREATE TABLE app.payment_reconcile_issues (id uuid PRIMARY KEY, gateway text, kind text, gateway_txn_id text, intent_id uuid,
  detail jsonb, detected_at timestamptz, resolved_at timestamptz, resolved_by uuid);
CREATE INDEX ON app.payment_intents (status, created_at) WHERE status IN ('created','pending');
CREATE INDEX ON app.payment_intents (workspace_id, created_at DESC);
CREATE INDEX ON app.payment_events (intent_id) ; CREATE INDEX ON app.payment_events (received_at) WHERE intent_id IS NULL;
CREATE UNIQUE INDEX ON app.payment_holds (workspace_id) WHERE cleared_at IS NULL;
CREATE INDEX ON app.invoices (workspace_id, issued_at DESC);
```

**Transaction boundaries:**
- Tx A (insert), Tx B (gateway result), the Fulfil tx, refund Tx 1 and Tx 2.
- **No gateway call is ever inside a tx.**
- Lock order: intent → (fulfiller's wallet → grants → …) → invoice_counters (via `app.next_invoice_number`).

**Data handling:**
- `payment_events.payload` stores the raw gateway payload with secrets redacted.
- Card data never reaches us, because checkout is on hosted pages (SAQ-A scope).
- Recurring `agreement_ref` values are envelope-encrypted (01 §9.3), owned by subscription.

## 8. Jobs

| Kind | Queue | Trigger | Idempotency / retry |
|------|-------|---------|---------------------|
| `payment.verify` *(ADDED)* | default | `/pay/return`, webhook race, timeout | Unique by intent (River unique args, 30 s window). 5×, backoff. |
| `payment.reconcile` | default | every 5 min | Safe to re-run (conditional transitions) |
| `payment.settlement_report` | default | daily | Per (gateway, date) unique |
| `payment.refund_retry` *(ADDED)* | default | refund gateway failure | `RefundRef` = refund ID, so the gateway dedupes. 5×. |
| `payment.play_ack` *(ADDED)* | default | after Play fulfilment | Retries until acknowledged. Alert at 48 h. |
| `invoice.render` *(ADDED)* | default | after fulfil and refund | Unique by invoice ID. 5×. |

## 9. Concurrency & performance

- Payments are low-volume: tens per minute at launch. **Correctness beats latency.** Gateway calls run on a dedicated `http.Transport` per gateway (timeouts: connect 5 s, total 15 s). A breaker per gateway (`gobreaker`) feeds availability.
- **Singleflight** per intent prevents verify storms from app polling (1, 2, 3, 5 s … ≤ 60 s).
- The `invoice_counters` row lock (taken inside `app.next_invoice_number`) serializes invoice allocation. This is acceptable at payment rates. If it ever becomes a bottleneck, allocate numbers in `invoice.render` instead.
- Time-to-credit target is p95 < 10 s after the gateway confirms (00 §12). The webhook path is synchronous; the GET path verifies at most every 2 s.

## 10. Security & abuse

- **BE-AB-07:** server-to-server verification only, amount/currency/merchant match, unique gateway refs, idempotent fulfilment, ≤ 5 pending intents, and chargeback leads to `payment_holds` plus credit clawback.
- **Webhooks:** IP allowlist and per-gateway authenticity (signature, validation API, or Pub/Sub OIDC JWT). Raw payloads are stored. Fulfilment is never driven by unverified fields.
- **Secrets:** gateway credentials and the Play service account live in the secret manager. The bKash auth token is cached in memory only, refreshed before expiry, and never logged.
- **Logs:** intent ID and gateway ref only. No phone numbers or wallet numbers from payloads (redacted).
- **Enumeration:** another workspace's intent returns 404.

## 11. Config

| Key | Default |
|-----|---------|
| `PAY_RETURN_URL` | `https://<domain>/pay/return` |
| `PAY_INTENT_TTL` | `30m` |
| `PAY_MAX_PENDING` | `5` |
| `PAY_VERIFY_MIN_INTERVAL` | `2s` |
| `VAT_RATE_BPS` | `1500` (verify D-04) |
| `INVOICE_PREFIX` | `INV` |
| `SELLER_LEGAL_NAME`, `SELLER_VAT_REG_NO`, `SELLER_ADDRESS` | — |
| `PAY_BKASH_{BASE_URL,APP_KEY_REF,APP_SECRET_REF,USERNAME_REF,PASSWORD_REF,SANDBOX}` | — |
| `PAY_SSLCZ_{STORE_ID_REF,STORE_PASS_REF,SANDBOX}` | — |
| `PAY_NAGAD_{MERCHANT_ID,PRIVATE_KEY_REF,PG_PUBLIC_KEY_REF,SANDBOX}` | — |
| `PAY_PLAY_{PACKAGE_NAME,SERVICE_ACCOUNT_REF,PUBSUB_AUDIENCE}` | — |
| `PAY_WEBHOOK_ALLOWLIST_<GATEWAY>` | CIDR list |
| `PAY_HIDE_SUCCESS_RATIO` | `0.5` |

## 12. Observability

| Type | Name |
|------|------|
| Ratio | `payment_success_ratio{gateway}` |
| Counter | `payment_intents_total{gateway,purpose,status}`, `payment_webhook_total{gateway,result}`, `payment_reconcile_mismatch_total{gateway}`, `payment_refunds_total{status}`, `payment_review_total` |
| Histogram | `payment_gateway_latency_seconds{gateway,op}`, `payment_time_to_credit_seconds` |
| Gauge | `payment_breaker_state{gateway}`, `payment_play_unacked_total` |

- **Spans:** `payment.create`, `payment.verify`, `payment.fulfil`, `payment.refund`, with `gateway` and `intent_id`.
- **Alerts:** success ratio drop > 20% vs. 7-day baseline, any `review` or mismatch, unacknowledged Play purchase > 48 h.

## 13. Tests & acceptance checklist

- [ ] Sandbox integration for bKash, SSLCommerz, and Nagad: create → pay → verify → credits visible.
- [ ] **Race:** webhook before Tx B (intent still `created`) gives exactly one fulfilment.
- [ ] **Race:** 100 concurrent `GET intent` + webhook + reconcile give one fulfilment, one invoice number, and one ledger grant.
- [ ] Duplicate webhook (same event ID) returns 200 with no second effect.
- [ ] Late payment after `expired` or `cancelled` is honored (`succeeded`).
- [ ] Amount or merchant mismatch goes to `review` with no fulfilment and an alert.
- [ ] Gateway create timeout gives `failed`. Same idempotency key + same body returns the same intent. Different body returns 409.
- [ ] Refund `unused_credits` with partial consumption: correct pro-rata `floor`, credits reversed before the gateway call, retry path on gateway failure.
- [ ] Chargeback: credits reversed, `payment_holds` active, entitlements restricted (integration with entitlement).
- [ ] Invoice numbers are gapless under 50 concurrent fulfilments and across the fiscal-year boundary (June 30 23:59 → July 1 00:00 Asia/Dhaka).
- [ ] VAT split: `amount = net + vat` exactly, for edge amounts.
- [ ] Play: obfuscated account mismatch is rejected. Ack is retried until success. RTDN dedupe. Voided purchase leads to clawback.
- [ ] Webhook from a non-allowlisted IP gets 403 and nothing is persisted.
- [ ] Hidden gateway disappears from `/config` when its breaker opens.

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- Payment intents ≤20/day; server verification ≤1 per 5 s per intent; >3 failed payments/day → instrument cooldown; ≤3 accounts per payment instrument; promo redeem 5/h per user, 20/day per IP, lock 7 days after 10 failures. Canonical matrix row: 03 §3; bounds: 03 §7.

