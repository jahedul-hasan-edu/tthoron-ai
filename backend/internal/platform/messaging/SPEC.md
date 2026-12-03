# platform/messaging — Implementation Spec (SMS · Email · Push)

> Folder: `backend/internal/platform/messaging/` · Parent: 01 §4.1, §4.18, §10 (BE-AB-06), §11.2 · Backlog: BE-101, BE-207 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns** transport adapters for outbound messages:
- **SMS:** two Bangladesh aggregators behind one port, with failover and a spend guard
- **Email:** transactional OTP and receipts
- **Push:** FCM HTTP v1

**Does NOT own:**
- OTP generation and verification, and send-rate limits (`modules/auth` + `platform/guard`)
- Notification types, quiet hours, and preferences (`modules/notification`)
- Templates' business copy (callers pass rendered, localized text)

## 2. Files to create

```
platform/messaging/
├── sms/
│   ├── port.go         # SMSSender, Message, Result, errors
│   ├── failover.go     # FailoverSender{primary, secondary}: breaker per provider, spend guard
│   ├── vendor_a.go     # adapter #1 (BD aggregator) — request/response fields per vendor docs
│   ├── vendor_b.go     # adapter #2 (BD aggregator) — per vendor docs
│   ├── sink.go         # local/dev sink (logs masked + exposes last OTP to test harness)
│   └── sms_test.go
├── email/
│   ├── port.go         # EmailSender
│   ├── provider.go     # transactional email API adapter (per vendor docs) — SMTP fallback optional
│   ├── sink.go         # local mail sink (Mailpit)
│   └── email_test.go
└── push/
    ├── port.go         # PushSender, PushMessage, PushResult
    ├── fcm.go          # FCM HTTP v1: projects/{id}/messages:send, OAuth2 service account
    └── fcm_test.go
```

## 3. Domain model

```go
// sms
type SMS struct{ ToE164 string; Text string; Kind string /* otp|transactional */; IdempotencyKey string }
type SMSResult struct{ Provider string; ProviderMsgID string; Segments int; CostPoisha money.Poisha /* if reported, else estimated */ }
// email
type Email struct{ To string; Subject, Text, HTML string; Kind string; IdempotencyKey string }
// push
type PushMessage struct{ Token string; Data map[string]string /* IDs only, no content (02 §20) */
    Title, Body string /* localized by caller */; Channel string /* jobs|billing|security */; Priority string /* normal|high */
    CollapseKey string; TTL time.Duration }
type PushResult struct{ MessageID string; TokenInvalid bool /* UNREGISTERED or INVALID_ARGUMENT on token */ }
```

## 4. Ports & contracts

```go
type SMSSender   interface{ Send(ctx context.Context, m SMS) (SMSResult, error) }
type EmailSender interface{ Send(ctx context.Context, m Email) error }
type PushSender  interface{ Send(ctx context.Context, m PushMessage) (PushResult, error) }
var ( ErrSMSSpendCap = errors.New("sms: daily spend cap reached")
      ErrDestinationNotAllowed = errors.New("sms: country not allowed") )
```

**Consumers:**
- `modules/auth` uses `SMSSender` and `EmailSender` for OTP.
- `modules/notification` uses `PushSender` (from the `notify.push` job) and `EmailSender` for receipts.
- `modules/user` uses `EmailSender` for export-ready links.

## 5. Use-cases

**SMS send** (`FailoverSender.Send`):
1. **Country allow-list:** `ToE164` must start with a code in `OTP.AllowedCC` (launch: `+880`). Otherwise `ErrDestinationNotAllowed` (BE-AB-06).
2. **Spend guard:** Redis `INCRBY sms:spend:{YYYYMMDD Dhaka}` by the estimated cost (segments × per-segment cost from config). Above the daily cap → `ErrSMSSpendCap` + P1 alert. At 80% → warn.
3. Send via the **primary** if its breaker is closed (gobreaker: 5 consecutive failures or > 50% failures in 60 s opens it for 30 s).
4. On transport error, timeout (5 s), or vendor 5xx/throttle, send via the **secondary** with the **same idempotency key** (vendor-side dedupe where supported, per vendor docs).
5. If both fail, return an error. `auth` then offers email OTP (01 §11.2).
6. **Vendor field mapping** (sender ID/mask, Unicode flag for Bangla text, message ID, delivery-report callback) is implemented strictly **per vendor docs** and isolated in `vendor_*.go`.
   - Bangla text forces UCS-2 encoding (70-char segments). Segment counting is computed locally for cost estimates.

**Email send:** a single provider with retries (2, jittered) and a 5 s timeout. The OTP template is a short plaintext + HTML pair, localized by the caller. `List-Unsubscribe` is not set on transactional OTP.

**Push send** (FCM HTTP v1):
1. `POST https://fcm.googleapis.com/v1/projects/{PROJECT_ID}/messages:send` with an OAuth2 service-account token (scope `firebase.messaging`), cached until expiry minus 60 s.
2. The message uses `android.priority` (`high` only for the `security` channel and `payment_result`), `android.notification.channel_id`, `collapse_key`, `ttl`, and `data` (IDs).
3. **Error handling:**
   - `UNREGISTERED`, or `INVALID_ARGUMENT` referencing the token → `PushResult.TokenInvalid=true`. The caller prunes `devices.push_token` (01 §4.18).
   - `QUOTA_EXCEEDED` / `UNAVAILABLE` / `INTERNAL` → retryable error (River job backoff, honoring `Retry-After`).
   - `SENDER_ID_MISMATCH` / `THIRD_PARTY_AUTH_ERROR` → non-retryable, alert.

## 6. Transport

N/A outbound. If a vendor's delivery-report callbacks are enabled, they arrive at `POST /webhooks/sms/{vendor}` (`AuthWebhook`, rate class `webhook`, IP allow-list), handled by `modules/auth` to record delivery metrics only.

## 7. Persistence

None in Postgres. Redis keys:
- `sms:spend:{YYYYMMDD}` (TTL 48 h)
- `sms:breaker:{vendor}` is optional. In-process breakers suffice; state is not shared.

## 8. Jobs

N/A here. `notify.push` lives in `modules/notification` and calls `PushSender`. OTP SMS is sent **synchronously** in the request (latency-critical) with the 5 s budget and failover.

## 9. Concurrency & performance

- One `http.Client` per vendor (HTTP/2 where supported, `MaxIdleConnsPerHost=32`, 5 s timeout). The FCM client uses `MaxIdleConnsPerHost=64`.
- Bulkheads: SMS max 64 in-flight per instance, FCM max 256. On overflow, SMS fails fast (auth shows retry) and push is retried by the job.
- Token sources are shared and refreshed in the background. Request paths never block on token refresh.

## 10. Security & abuse

- **SMS pumping defence (BE-AB-06):** country allow-list, daily spend cap, and per-phone/device/IP limits enforced upstream by `guard`.
- **Logs:** phone and email are **masked** (`+88017******89`, `a***@d***.com`). OTP text and push bodies are **never** logged.
- Credentials (vendor API keys, FCM service account) live in the secret manager and hot-reload.
- The push payload carries IDs only (02 §20). No message content ever goes to Google.

## 11. Config

| Key | Default |
|-----|---------|
| `SMS_PRIMARY` / `SMS_SECONDARY` | vendor IDs (`vendor_a` / `vendor_b`; `sink` locally) |
| `SMS_<VENDOR>_SECRET_REF`, `SMS_<VENDOR>_SENDER_ID`, `SMS_<VENDOR>_BASE_URL` | per vendor |
| `SMS_SEGMENT_COST_POISHA_<VENDOR>` | estimated per-segment cost (finance to confirm) |
| `SMS_DAILY_BUDGET_BDT` | `5000` |
| `OTP_ALLOWED_CC` | `+880` |
| `EMAIL_PROVIDER`, `EMAIL_SECRET_REF`, `EMAIL_FROM` | — / — / `no-reply@<domain>` |
| `FCM_PROJECT_ID`, `FCM_SA_SECRET_REF` | required in prod |

## 12. Observability

- `sms_send_total{provider,result,failover}`, `sms_send_seconds{provider}`, `sms_spend_poisha_total`, `sms_spend_cap_hits_total`
- `email_send_total{result}`
- `push_send_total{channel,result}`, `push_invalid_tokens_total`
- Alerts: primary breaker open > 5 min, SMS spend > 80% of cap, OTP SMS success < 95% over 15 min.

## 13. Tests & acceptance checklist

- [ ] Failover: primary 5xx → secondary used with the same idempotency key. Both down → error in ≤ 5.5 s total.
- [ ] Breaker opens after the threshold and half-opens after 30 s (fake clock).
- [ ] Non-`+880` destination → `ErrDestinationNotAllowed` with no vendor call.
- [ ] Spend cap: concurrent sends crossing the cap → exactly the over-cap ones fail. The 80% alert metric fires.
- [ ] Bangla OTP text → UCS-2 flag set and segment count correct (golden).
- [ ] FCM fake server: `UNREGISTERED` → `TokenInvalid=true`. 503 → retryable. Auth-token refresh is not on the hot path.
- [ ] Log capture test: no unmasked phone, email, or OTP appears in any log line.
