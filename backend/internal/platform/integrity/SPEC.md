# platform/integrity — Implementation Spec (Play Integrity)

> Folder: `backend/internal/platform/integrity/` · Parent: 01 §4.1, §4.2, §10 (BE-AB-01/02/06), 02 APP-SEC-04 · Backlog: BE-102 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- Decoding Google Play Integrity **standard request** tokens through Google's server-side decode API.
- Validating the verdict against the expected package, certificate, and request hash.
- Mapping verdicts to a **risk tier** (`trusted | standard | limited`).

**Does NOT own:**
- Where the risk tier is stored (`modules/user` device record, 24 h cache).
- What each tier permits (`modules/entitlement`, `modules/auth`).
- Device-recall bits, which are optional and depend on API availability. See §5.

## 2. Files to create

```
platform/integrity/
├── verifier.go     # Verifier: Verify(ctx, token, Expect) (Verdict, error)
├── decode.go       # Google decodeIntegrityToken call (playintegrity v1 REST) with service-account auth
├── policy.go       # Verdict → RiskTier mapping (pure, table-driven)
├── hash.go         # RequestHash(action, canonical fields) — shared algorithm with Android (02 APP-SEC-04)
└── verifier_test.go
```

## 3. Domain model

```go
type Action string // must match android IntegrityAction
const (ActSignIn Action = "sign_in"; ActOTPSend = "otp_send"; ActRefresh = "refresh"; ActFreeCredit = "free_credit"; ActPaymentIntent = "payment_intent")

type Expect struct{ Action Action; RequestHash string /* b64url SHA-256 */; DeviceInstallID string }

type Verdict struct {
    AppRecognized   bool      // appIntegrity.appRecognitionVerdict == PLAY_RECOGNIZED
    CertMatch       bool      // certificateSha256Digest ∈ configured release certs
    PackageMatch    bool
    DeviceIntegrity []string  // e.g. MEETS_DEVICE_INTEGRITY, MEETS_BASIC_INTEGRITY, MEETS_STRONG_INTEGRITY
    Licensed        bool      // accountDetails.appLicensingVerdict == LICENSED
    RequestHashOK   bool
    TokenAge        time.Duration
    Raw             []byte    // compacted JSON for device record (no PII)
}
type RiskTier string // "trusted" | "standard" | "limited" (= principal.Risk*)
```

**Request hash (canonical).** Both sides compute this identically:
```
RequestHash = base64url( SHA-256( action | "\n" | install_id | "\n" | canonical_payload ) )
canonical_payload:
  sign_in        → provider ("phone"|"google"|"email") + "\n" + sha256hex(destination or google sub claim pre-verify: id_token jti)
  otp_send       → channel + "\n" + E.164 or lowercase email
  refresh        → session_id
  free_credit    → workspace_id + "\n" + YYYY-MM-DD (Asia/Dhaka)
  payment_intent → purpose + "\n" + ref_id + "\n" + gateway + "\n" + Idempotency-Key
```

## 4. Ports & contracts

```go
type Verifier struct{ /* http client, token source, cfg */ }
func (v *Verifier) Verify(ctx context.Context, token string, exp Expect) (Verdict, error)
func Tier(v Verdict, now time.Time) RiskTier          // pure (policy.go)
func RequestHash(a Action, installID string, fields ...string) string
```

**Consumers:**
- `modules/auth` (sign-in, OTP send, refresh)
- `modules/credit` / `subscription` (free daily grant)
- `modules/payment` (intent creation)
- `modules/user` (persists `devices.integrity`, `integrity_checked_at`, `risk_tier`)

They consume it through consumer interfaces, e.g. `auth/domain.IntegrityChecker{ Verify(ctx, token, Expect) (Verdict, error) }`.

## 5. Use-cases

**Verify:**
1. Reject an empty token, or one > 16 KB, with `integrity.failed`.
2. Call `POST https://playintegrity.googleapis.com/v1/{packageName}:decodeIntegrityToken` with an OAuth2 service-account token (scope `playintegrity`). Timeout 1.5 s.
3. Check `requestDetails`:
   - `requestPackageName == cfg.PackageName`
   - `requestHash == exp.RequestHash` (constant-time)
   - `timestampMillis` within **5 min**, otherwise stale
4. Check `appIntegrity`: recognition verdict and certificate digest ∈ `cfg.CertSHA256s`.
5. Read `deviceIntegrity.deviceRecognitionVerdict[]` and `accountDetails.appLicensingVerdict`.
6. If the API returns device-recall fields for the app, expose them via `Verdict.Raw` for `modules/auth` (one-free-grant-per-device, BE-AB-01). Code must not depend on them being present.

**Tier policy** (`policy.go`, single table):

| Condition | Tier |
|-----------|------|
| AppRecognized ∧ CertMatch ∧ PackageMatch ∧ RequestHashOK ∧ `MEETS_DEVICE_INTEGRITY` ∧ Licensed | `trusted` |
| Recognized app, hash ok, only `MEETS_BASIC_INTEGRITY` or unlicensed (sideload) | `standard` |
| Anything else: unrecognized app, cert/hash mismatch, no device integrity, stale token, decode error | `limited` |

**Failure modes.** Integrity degrades service; it never fully blocks:

| Failure | Behavior |
|---------|----------|
| Google API 5xx or timeout | Return `ErrUnavailable`. The caller keeps the **last cached tier ≤ 24 h**, otherwise `standard`. Paid users are never locked out. Free-allowance and OTP flows require `trusted` and therefore pause, with a retry hint. |
| Quota exhausted (429) | Same as unavailable, plus a P1 alert. The default daily quota must be raised before launch (01 §10 BE-AB-02). |
| Hash mismatch, wrong cert, unrecognized app | `limited` + `abuse_flags`-style event via the caller (counted) |
| Missing token (old app version, client failure) | `limited` for this action. Paid features continue. |

**Call budget.** Calls happen only at: sign-in, OTP send, refresh (at most once per 24 h per device, using the cached verdict otherwise), free-credit claim, and payment intent. **Never per message** (Play quota).

## 6. Transport

N/A. Tokens arrive in the `X-Integrity-Token` header (01 §6.1) and are passed through by handlers.

## 7. Persistence

N/A here. `modules/user` stores `devices.integrity` (= `Verdict.Raw`) and `integrity_checked_at` (01 §5.2).

## 8. Jobs

N/A.

## 9. Concurrency & performance

- A dedicated `http.Client` (HTTP/2, `MaxIdleConnsPerHost=32`, 1.5 s timeout) and an `oauth2.TokenSource` cached until expiry minus 60 s.
- A **bulkhead** of max 64 concurrent decode calls per instance. Overflow returns `ErrUnavailable` immediately; integrity never queues.
- `singleflight` keyed by token hash collapses duplicate decodes from client retries.

## 10. Security & abuse

- Verdicts are trusted only from the server-side decode. Client-reported verdicts are ignored.
- The request hash binds each token to one action and payload, so replaying a token for another action fails (BE-AB-02, BE-AB-07).
- Token freshness ≤ 5 min. A token hash is accepted only once (Redis `SETNX integ:{sha256(token)}` with 10 min TTL), which blocks replay.
- Service-account credentials come from the secret manager, with the least-privilege role "Play Integrity API".

## 11. Config

| Key | Default |
|-----|---------|
| `PLAY_INTEGRITY_PACKAGE` | `ai.tthoron.app` (prod). Debug and staging package names are allow-listed per env. |
| `PLAY_INTEGRITY_CERT_SHA256S` | required (release signing cert digests, from Play App Signing) |
| `PLAY_INTEGRITY_SA_SECRET_REF` | required |
| `INTEGRITY_MAX_TOKEN_AGE` | `5m` |
| `INTEGRITY_TIMEOUT` / `INTEGRITY_MAX_INFLIGHT` | `1.5s` / `64` |
| `INTEGRITY_ENFORCE` | `true` in prod. `false` in local/dev (tier = `standard`, with a warning log). |

## 12. Observability

- `integrity_verify_total{action,tier,result=ok|unavailable|invalid}`
- `integrity_verify_seconds`
- `integrity_quota_errors_total`
- `integrity_replay_rejected_total`

Spans `integrity.verify`. Logs carry action, tier, and reason codes only. No raw tokens.

## 13. Tests & acceptance checklist

- [ ] `policy.go` table test covers every row of the tier table, including stale token and missing licensing.
- [ ] `RequestHash` golden vectors are shared with Android (`core/security` test fixtures). Identical output for all 5 actions.
- [ ] Decode client: an `httptest` fake Google endpoint covers success, 5xx, 429, timeout, and malformed JSON, each mapped correctly.
- [ ] Replay: the same token twice → second call rejected.
- [ ] Bulkhead: 65th concurrent call returns `ErrUnavailable` in < 1 ms.
- [ ] With `INTEGRITY_ENFORCE=false`, no network call is made and the tier is `standard`.
