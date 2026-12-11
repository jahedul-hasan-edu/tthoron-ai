# auth — Implementation Spec
> Folder: `backend/internal/modules/auth/` · Parent: 01 §4.1, §6.2, §9.2 (API2), §10 (BE-AB-03/06/12) · Backlog: BE-101, BE-102 · Status: Draft v0.1

## 1. Purpose & boundaries
**Owns:**
- Sign-in methods: phone OTP, email OTP, Google ID token.
- The OTP challenge lifecycle in Redis.
- Access JWT issuance and verification (EdDSA, `kid` ring).
- Refresh-token rotation with family reuse detection.
- Sessions: list, revoke, logout.
- Step-up tokens.
- Account restore during the deletion window.
- Tables `auth_identities` and `sessions`.

**Does NOT own:**
- User profile and devices (`user`). Auth calls `user.CreateTx` and `user.UpsertDeviceTx`.
- Workspace creation (inside `user.CreateTx`).
- The session denylist *check*: the `platform/guard` Lua does it. Auth only *writes* entries via `Guard.RevokeSession(ctx, sid, until)` (the single denylist writer).
- Integrity decoding (`platform/integrity`).
- SMS and email transport (`platform/messaging`).

## 2. Files to create
```
auth/
├── module.go                 # New(Deps) *Module; Register(*httpx.Router); Jobs() []queue.JobDef
├── domain/
│   ├── entities.go           # Identity, SessionRow, SessionFamily, OTPChallenge, TokenPair, AccessClaims, StepUpScope
│   ├── ports.go              # repos + consumer ports (below)
│   ├── errors.go             # constructors for auth.* / integrity.failed / account.suspended
│   └── policy.go             # BD phone normalization, OTP limits, TTL math, request-hash format
├── app/
│   ├── service.go            # facade: VerifyAccess, ConsumeStepUp, RevokeAllTx, DeviceCount
│   ├── tokens.go             # JWT sign/verify over keyring; refresh token gen + SHA-256
│   ├── usecase_otp_send.go
│   ├── usecase_otp_verify.go
│   ├── usecase_google.go
│   ├── usecase_signin.go     # shared: resolve/create identity, status checks, device cap, issue tokens
│   ├── usecase_refresh.go
│   ├── usecase_sessions.go   # list, revoke one, revoke-all, logout
│   ├── usecase_stepup.go
│   └── usecase_restore.go
├── infra/
│   ├── models_gorm.go        # identityModel, sessionModel
│   ├── repo_gorm.go
│   ├── otp_redis.go          # challenge store + Lua (attempt counter, consume)
│   ├── google_jwks.go        # JWKS fetch/cache/singleflight
│   ├── keyring.go            # Ed25519 keys from secret manager; hot reload on rotation
│   ├── jobs.go               # sessions.prune
│   └── metrics.go
└── transport/
    ├── dto.go  ├── handler.go  └── routes.go
```

## 3. Domain model
```go
type Identity struct{ ID, UserID uuid.UUID; Provider string /* phone|email|google */; Subject string /* E.164 | lower(email) | google sub */ }
type SessionRow struct{ ID, UserID, DeviceID, FamilyID uuid.UUID; RefreshHash []byte; ExpiresAt, AbsoluteExpiresAt time.Time
    RevokedAt, ReplacedBy *time.Time /* ReplacedBy: id of the next generation */; IP netip.Addr; CreatedAt time.Time }
type SessionFamily struct{ ID uuid.UUID /* = sid claim */; DeviceID uuid.UUID; CreatedAt, LastUsedAt time.Time; Current bool }
type AccessClaims struct{ Sub, Sid, Wid, Did uuid.UUID; Rt string /* risk tier */; Typ string /* "access" */ ; jwt.RegisteredClaims }
type TokenPair struct{ Access string; AccessExpiresIn int; Refresh string; RefreshExpiresAt time.Time }
type StepUpScope string // "account.delete" | "phone.change" | "byok"
```

**Invariants:**
- **`sid` = session family ID.** It stays stable for the life of a device login. Each refresh inserts a new `sessions` row (a "generation") in the same family. `principal.Principal.SessionID` is the family ID.
- Each family has exactly one live generation: `revoked_at IS NULL AND replaced_by IS NULL`.
- `expires_at = min(now + 30d, absolute_expires_at)`. `absolute_expires_at` is copied from the first generation (login + 90d).
- Refresh tokens are `rt_` + base64url(32 random bytes). Only `SHA-256(token)` is stored.
- Access JWT:
  - Header `{"alg":"EdDSA","kid":<kid>,"typ":"JWT"}`, TTL 15 min.
  - Claims `sub, sid, wid, did, rt, typ, iat, exp, aud, iss, jti`.
  - **`did` and `rt` are additions to 01 §4.1.**

**OTP challenge state** (Redis hash, TTL 300 s): `created → (attempts++)* → consumed | locked | expired`.

## 4. Ports & contracts
```go
// Facade (backend/SPEC §5 + additions)
func (s *Service) VerifyAccess(ctx context.Context, raw string) (principal.Principal, error)               // canonical
func (s *Service) ConsumeStepUp(ctx context.Context, p principal.Principal, token string, scope StepUpScope) error // single-use
func (s *Service) RevokeAllTx(ctx context.Context, userID uuid.UUID, reason string) error                   // used by user (delete), admin
func (s *Service) RevokeFamily(ctx context.Context, p principal.Principal, familyID uuid.UUID) error

// Consumer ports (domain/ports.go)
type IdentityRepo interface{ Find(ctx context.Context, provider, subject string) (Identity, error); CreateTx(ctx context.Context, i Identity) error }
type SessionRepo interface{ /* see §7 */ }
type OTPStore interface{ Create(ctx context.Context, c OTPChallenge) error; Attempt(ctx context.Context, id string, mac []byte) (AttemptResult, error); Consume(ctx context.Context, id string) error }
type Users interface{ // implemented by user/app (auth → user domain edge)
    CreateTx(ctx context.Context, in user.NewUser) (user.User, uuid.UUID /*workspaceID*/, error)
    Get(ctx context.Context, id uuid.UUID) (user.User, error)
    UpsertDeviceTx(ctx context.Context, in user.DeviceUpsert) (user.Device, error)
    RestoreTx(ctx context.Context, userID uuid.UUID) error }
type Workspaces interface{ Personal(ctx context.Context, userID uuid.UUID) (workspace.Workspace, error) }
type DeviceCapProvider interface{ DeviceCap(ctx context.Context, userID uuid.UUID) (int, error) } // entitlement.Service.DeviceCap
type IntegrityChecker interface{ Check(ctx context.Context, token string, action integrity.Action, requestHash string /* b64url, integrity.RequestHash */) (riskTier string, verdict json.RawMessage, err error) } // adapter over platform/integrity; actions: sign_in | otp_send | refresh
type OTPDelivery interface{ Send(ctx context.Context, channel, destination, code, locale string) error } // platform/messaging (SMS failover / email)
type SessionRevoker interface{ RevokeSession(ctx context.Context, sid uuid.UUID, until time.Time) error } // platform/guard (*Guard).RevokeSession; until = now + AccessTTL
type Alerts interface{ EnqueueTx(ctx context.Context, n notification.Notification) error }                // notification (DAG addition auth → notification)
type Audit = audit.Writer                                                                                   // internal/pkg/audit (addition)
```

## 5. Use-cases

**OTP send** `(channel, destination, integrityToken, deviceInstallID, ip)`:
1. Normalize the destination.
   - SMS: `phonenumbers.Parse` → E.164. Region must be `BD` and the number must be a mobile in the `+8801[3-9]` range. Anything else returns `validation.failed{field:destination}`.
   - Email: lowercase, RFC 5322 basic check, disposable-domain blocklist.
2. If `AUTH_INTEGRITY_ENFORCE`, check integrity with action `otp_send` and `requestHash = integrity.RequestHash(integrity.ActOTPSend, installID, channel, dest)` (canonical action strings and hash construction: platform/integrity SPEC, api/SPEC.md cross-platform contract).
   - Missing token or not `PLAY_RECOGNIZED` → `integrity.failed` (403). SMS costs money (BE-AB-06).
   - `limited` tier → stricter limits (1 / 15 min).
3. `destHash = HMAC-SHA256(pepper, dest)`. Run the limit Lua (§7). If over the limit → `auth.otp_locked` (429) with `Retry-After`. The cooldown doubles on each lock: 15 min → 30 → 60, capped at 24 h.
4. Generate the code (`crypto/rand`, 6 digits, uniform). `mac = HMAC-SHA256(pepper, challengeID+"|"+code)`. Store the challenge.
5. `OTPDelivery.Send` (localized template). On delivery failure the SMS adapter fails over. If both fail, return `provider.unavailable` (503, retryable).
6. **Uniform response.** It is identical whether or not an account exists: `202 {challenge_id, expires_in_s:300, resend_after_s:60}`.

**OTP verify** `(challengeID, code, device, confirmReplaceOldest)`:
1. `OTPStore.Attempt` (atomic Lua):
   - Not found or expired → `auth.otp_invalid`.
   - Attempts > 5 → delete the challenge, then `auth.otp_locked`.
   - MAC mismatch (`hmac.Equal`) → `auth.otp_invalid{attempts_left}`.
2. Run **SignIn**(provider=phone|email, subject=dest). The challenge is consumed only after SignIn succeeds or fails terminally, so a `device_cap` 409 lets the client resubmit the same code with `confirm_replace_oldest=true`.

**Google** `(idToken, device)`:
1. Verify the signature against the cached JWKS (on an unknown `kid`, refetch once via singleflight).
2. Check `iss ∈ {accounts.google.com, https://accounts.google.com}`, `aud ∈ GOOGLE_OAUTH_CLIENT_IDS`, `exp`, and `email_verified=true`. **Note:** ID tokens obtained through Android Credential Manager carry the **server (web) OAuth client ID** as `aud` (the Android client ID appears in `azp`), so `GOOGLE_OAUTH_CLIENT_IDS` must contain the web client ID; optionally assert `azp` ∈ the Android client IDs.
3. Integrity is optional here: missing → `limited`.
4. SignIn(provider=google, subject=sub).
5. **No auto-linking** to existing phone or email identities in v1.

**SignIn** (shared). Runs in `TxManager.WithTx` for steps 1–5. Steps 6–7 run after commit.
1. `IdentityRepo.Find`. If absent: `Users.CreateTx` (creates user + personal workspace + wallet), then `IdentityRepo.CreateTx`.
2. Check `Users.Get` status:
   - `suspended` → `account.suspended` (403, **new code**).
   - `deleted` with `purge_after > now` → `conflict.state{reason:"account_pending_deletion", restore_token}`. The restore token is a JWT with `typ=restore`, 10 min TTL.
   - `purged` → treated as a new user with a new user ID.
3. `Users.UpsertDeviceTx` (install ID, model, app version, integrity verdict, risk tier).
4. **Device cap:** count live families for the user, excluding this device's family.
   - If `≥ DeviceCap` and not confirmed → `conflict.state{reason:"device_cap", oldest:{family_id, device_model, last_used_at}}`.
   - If confirmed → revoke the oldest family (§7 SQL) and `RevokeSession(oldSid, now+AccessTTL)`.
   - An existing live family for the same `device_id` is revoked first. Re-login on the same device never consumes a slot.
5. Insert the first generation: new `family_id`, `absolute_expires_at = now+90d`.
6. Issue a TokenPair. `wid` comes from `Workspaces.Personal`; `rt` is the risk tier.
7. If the device is new to this user and they have other live families, call `Alerts.EnqueueTx(security_alert{kind:new_device})`. Audit `auth.sign_in`.

**Refresh** `(refreshToken, deviceID, integrityToken?)`:
- Runs the §7 rotation tx.
- **Reuse:** the hash matches a row with `replaced_by` or `revoked_at` set.
  - **Grace exception:** if `replaced_by` was set less than 10 s ago from the same `device_id`, return the sealed response cached at `auth:rt:grace:{oldHash}`. This covers a lost-response retry.
  - Otherwise revoke the whole family, call `RevokeSession(sid, now+AccessTTL)`, send `security_alert{kind:refresh_reuse}`, audit, and return `auth.reuse_detected` (401).
- **Device mismatch:** the `X-Device-Id` header differs from `device_id` → `auth.invalid` and audit.
- If an integrity token is present, re-check it and update the device risk tier. A changed tier is reflected in the new `rt` claim.

**Logout / revoke:**
- Revoke the family in the DB, then `RevokeSession(sid, now+AccessTTL)`.
- `revoke-all{keep_current}` revokes every family except the current one if requested.

**Step-up:**
- `send{scope}` sends an OTP to the user's verified phone (email if there is no phone), bound to `scope` and `sid`.
- `verify` returns `step_up_token`: JWT `typ=stepup`, `scope`, `sid`, `jti`, TTL 5 min.
- `ConsumeStepUp` verifies signature, `typ`, `scope`, and `sid == p.SessionID`, then runs `SETNX auth:stepup:used:{jti} EX 300`. Already set → `auth.invalid`.

**Restore:**
1. `POST /auth/restore {restore_token, device}` verifies the token (`typ=restore`, `sub`).
2. `Users.RestoreTx` sets `status=active` and clears the deletion fields.
3. Then SignIn steps 3–7.

**VerifyAccess (hot path):**
- Parse with a cached `jwt.Parser(WithValidMethods{"EdDSA"}, WithAudience, WithIssuer, WithLeeway(30s))`.
- Look up `kid` in the in-memory ring and require `typ=="access"`, then build `Principal`.
- **No DB, no Redis.** Revocation is checked by the guard Lua via `guard:deny:sid:{sid}`.

## 6. Transport
| Method | Path | Auth | RateClass | Idempotency | Timeout | Priority |
|--------|------|------|-----------|-------------|---------|----------|
| POST | `/v1/auth/otp/send` | AuthNone | auth-otp | IdemNone | 8 s | Critical |
| POST | `/v1/auth/otp/verify` | AuthNone | auth | IdemNone | 5 s | Critical |
| POST | `/v1/auth/google` | AuthNone | auth | IdemNone | 5 s | Critical |
| POST | `/v1/auth/refresh` | AuthNone | auth | IdemNone | 3 s | Critical |
| POST | `/v1/auth/logout` | AuthRequired | write | IdemNone | 3 s | Normal |
| POST | `/v1/auth/step-up/send` *(addition)* | AuthRequired | auth-otp | IdemNone | 8 s | Normal |
| POST | `/v1/auth/step-up/verify` *(addition)* | AuthRequired | auth | IdemNone | 3 s | Normal |
| POST | `/v1/auth/restore` *(addition)* | AuthNone | auth | IdemNone | 5 s | Critical |
| GET | `/v1/me/sessions` | AuthRequired | read | IdemNone | 0 | Normal |
| DELETE | `/v1/me/sessions/{id}` | AuthRequired | write | IdemNone | 0 | Normal |
| POST | `/v1/me/sessions/revoke-all` | AuthRequired | write | IdemNone | 0 | Normal |

**DTOs:**
- `DeviceDTO{install_id (uuid, required), platform ("android"), app_version (semver), model (≤64)}`
- `TokenPairDTO{access_token, access_expires_in, refresh_token, refresh_expires_at, user:{id, is_new}, workspace_id}`
- `SessionDTO{id, device:{model, platform, app_version}, created_at, last_used_at, current}`

**Validation:**
- `code` is `^\d{6}$`.
- `challenge_id` is a UUID.
- `id_token` ≤ 4 KB.
- Bodies are capped at 8 KB.

## 7. Persistence
**Tables:** `auth_identities` (unique `(provider, subject)`) and `sessions` (01 §5.2). Indexes:
- `sessions(refresh_hash)` unique
- `(family_id)`
- `(user_id) WHERE revoked_at IS NULL AND replaced_by IS NULL`

```sql
-- Rotation (tx; READ COMMITTED)
SELECT id, user_id, device_id, family_id, expires_at, absolute_expires_at, revoked_at, replaced_by
FROM app.sessions WHERE refresh_hash = $1 FOR UPDATE;
-- live & not expired → rotate:
INSERT INTO app.sessions (id, user_id, device_id, family_id, refresh_hash, expires_at, absolute_expires_at, ip, created_at)
VALUES ($new, $uid, $did, $fam, $newHash, LEAST(now() + interval '30 days', $abs), $abs, $ip, now());
UPDATE app.sessions SET replaced_by = $new WHERE id = $old;
-- reuse → revoke family:
UPDATE app.sessions SET revoked_at = now() WHERE family_id = $fam AND revoked_at IS NULL;
-- live families (device cap / list):
SELECT DISTINCT ON (family_id) family_id, device_id, created_at FROM app.sessions
WHERE user_id = $1 AND revoked_at IS NULL AND replaced_by IS NULL AND expires_at > now()
ORDER BY family_id, created_at DESC;
```

**Redis keys** (values never contain raw phone or email):

| Key | Type / TTL | Content |
|-----|-----------|---------|
| `auth:otp:{challengeID}` | hash / 300 s | `dest_hash, mac, channel, purpose, sid?, device, attempts` |
| `auth:otp:rl:dest:{destHash}:15m` / `:1d` | counter / 900 s / 86400 s | sends |
| `auth:otp:rl:dev:{installID}:1h` | counter / 3600 s | sends |
| `auth:otp:cool:{destHash}` | string / doubling | lock level |
| `auth:rt:grace:{oldHashHex}` | string / 10 s | AES-GCM sealed TokenPair (key `AUTH_GRACE_SEAL_KEY`) |
| `auth:stepup:used:{jti}` | string / 300 s | consumed flag |

The per-IP limit is the guard's `auth-otp` class. Per-destination and per-device limits are one Lua script in `otp_redis.go` (INCR + EXPIRE NX + compare, returning `{allowed, retry_after}`).

## 8. Jobs
| Kind | Queue | Schedule | Behavior |
|------|-------|----------|----------|
| `sessions.prune` *(addition)* | maintenance | daily 04:00 Asia/Dhaka | Delete generations where `absolute_expires_at < now() - 7d` or `revoked_at < now() - 30d`, in batches of 5,000. Idempotent. |

## 9. Concurrency & performance
- **VerifyAccess budget:** p99 < 60 µs, ≤ 6 allocations. The keyring is an `atomic.Pointer[map[string]ed25519.PublicKey]`, swapped on reload.
- The JWKS cache honors `Cache-Control: max-age`, with a floor of 1 h. An unknown `kid` triggers one singleflight refetch, rate-limited to once per minute.
- The rotation tx holds one row lock (`FOR UPDATE` on the generation). Duplicate concurrent refreshes serialize, and the loser hits the grace path.
- No network calls inside txs: OTP send, integrity check, and Google JWKS all happen before `WithTx`.

## 10. Security & abuse
- **BE-AB-06 (SMS pumping):** `+880` mobiles only, integrity required, per-destination/device/IP limits, doubling cooldown, and SMS spend alarms (from messaging metrics).
- **BE-AB-12 (enumeration):** uniform send responses. `verify` errors never say whether the account exists.
- **BE-AB-03 (sharing):** device cap and family-per-device.
- **Tokens:**
  - EdDSA only (no `alg` confusion). Refresh tokens are hashed, rotated, and bound to the device.
  - Reuse revokes the family.
  - OTP codes and tokens never reach logs.
  - The dev-only `AUTH_DEV_FIXED_OTP` refuses to boot when `APP_ENV=prod`.
- **Audit** (`pkg/audit`): `auth.sign_in`, `auth.refresh_reuse`, `auth.session_revoke`, `auth.revoke_all`, `auth.step_up`, `auth.restore`.

## 11. Config
| Key | Default |
|-----|---------|
| `AUTH_OTP_TTL` / `AUTH_OTP_MAX_ATTEMPTS` / `AUTH_OTP_RESEND_AFTER` | `5m` / `5` / `60s` |
| `AUTH_OTP_LIMIT_DEST_15M` / `_DEST_DAY` / `_DEVICE_HOUR` | `3` / `10` / `5` |
| `AUTH_OTP_PEPPER_SECRET_REF` | — (required) |
| `AUTH_OTP_ALLOWED_REGIONS` | `BD` |
| `AUTH_ACCESS_TTL` / `AUTH_REFRESH_SLIDING_TTL` / `AUTH_REFRESH_ABSOLUTE_TTL` | `15m` / `720h` / `2160h` |
| `AUTH_REFRESH_GRACE` / `AUTH_GRACE_SEAL_KEY_SECRET_REF` | `10s` / — |
| `AUTH_STEPUP_TTL` / `AUTH_RESTORE_TTL` | `5m` / `10m` |
| `JWT_ACTIVE_KID`, `JWT_KEYS_SECRET_REF`, `JWT_ISSUER`, `JWT_AUDIENCE` | —, —, `https://api.<domain>`, `tthoron-app` |
| `GOOGLE_OAUTH_CLIENT_IDS`, `GOOGLE_JWKS_URL` | —, `https://www.googleapis.com/oauth2/v3/certs` |
| `AUTH_INTEGRITY_ENFORCE` | `true` (`false` in local/dev) |
| `AUTH_DEV_FIXED_OTP` | empty (dev only) |

**Key rotation runbook:**
1. Add the new key as verify-only and deploy.
2. Set `JWT_ACTIVE_KID` to the new key.
3. After `AUTH_ACCESS_TTL` + 5 min, remove the old key.

## 12. Observability
- **Metrics:**
  - `auth_otp_sent_total{channel,result}`
  - `auth_otp_verify_total{result}`
  - `auth_signin_total{method,result,new_user}`
  - `auth_refresh_total{result}`
  - `auth_refresh_reuse_total`
  - `auth_device_cap_conflict_total`
  - `auth_integrity_total{action,tier}`
  - `auth_verify_access_seconds` (histogram, sampled at 1%)
- **Spans:** `auth.otp_send`, `auth.otp_verify`, `auth.signin`, `auth.refresh`. No PII attributes.
- **Logs:** `uid` (pseudonymous), `sid`, `did`, `method`, `result`. **Never** the code, token, or destination.

## 13. Tests & acceptance checklist
- [ ] Phone normalization table: valid BD mobiles pass. Landlines, non-BD numbers, and malformed input give `validation.failed`.
- [ ] OTP send returns a byte-identical body for existing and new destinations.
- [ ] 4th send within 15 min → 429 `auth.otp_locked` with `Retry-After`. Cooldown doubles on repeated locks.
- [ ] 6th wrong attempt deletes the challenge. The correct code afterwards fails.
- [ ] Missing integrity token on `otp/send` with enforcement on → 403 `integrity.failed`. On Google sign-in → succeeds with `rt=limited`.
- [ ] New user sign-in creates identity, user, personal workspace, wallet, device, and session in **one tx**. Fault injection after `user.CreateTx` leaves no rows.
- [ ] Device cap: the (cap+1)th device gets 409 `device_cap`. Re-submitting with confirm revokes the oldest family, and the old `sid` is denied within 1 s.
- [ ] Refresh rotation: the old token reused after 10 s → 401 `auth.reuse_detected`, whole family revoked, security alert enqueued.
- [ ] Refresh retry within 10 s on the same device returns the identical TokenPair (grace path).
- [ ] Refresh with a mismatched `X-Device-Id` → 401 `auth.invalid`.
- [ ] Step-up token: wrong scope rejected, second use rejected, different `sid` rejected.
- [ ] Suspended user → 403 `account.suspended`. Pending-deletion user → 409 with `restore_token`, and restore works.
- [ ] VerifyAccess benchmark: p99 < 60 µs. `alg=none`, HS256, and an unknown `kid` are all rejected.
- [ ] The keyring hot-reload test verifies old and new keys during the overlap.
- [ ] `goleak` clean. Integration tests use testcontainers Postgres + Redis.

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- Per-ASN OTP cap 500/h; ≥3 phones per device per day flags the device; step-up send 5/day per user; signups ≤3 per device per 30 days, ≤20 per IP per day; datacenter/VPN ASN → no free grant. Canonical matrix row: 03 §3; bounds: 03 §7.

