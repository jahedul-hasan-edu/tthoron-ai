# 03 · Abuse Hardening Specification

> Status: **Draft v0.1** · 2026-11-25 · Canonical for abuse controls. Rate classes and ceilings live in [01 §6.5](01-backend-spec.md#65-rate-limit-classes-initial-values-tune-from-data) and controls in 01 §10; this document maps **every endpoint** to its defenses. All numbers are initial values, **tune from data**.
> **Rule:** no endpoint ships unless its row below is implemented and covered by the abuse test suite (§8).

---

## 1. Principles

1. **Every request costs the abuser more than it costs us.** Expensive work (upstream model calls, uploads, scans) sits behind auth, integrity, credits holds, and ceilings.
2. **Defense in depth.** Edge WAF, then guard (rate, concurrency, ceilings), then entitlement, then credits hold, then the upstream spend guard. No single layer is trusted alone.
3. **Fail closed on money, fail soft on reads.** Payment and credit paths reject on doubt. Read paths degrade.
4. **No unbounded resource** (§7).
5. **Uniform responses** wherever the answer would leak existence (accounts, resources, codes).
6. **The server decides trust.** The APK holds no secrets. Device trust comes only from the Play Integrity verdict.

## 2. Threat actors

| Actor | Goal | Primary defenses |
|-------|------|------------------|
| Bronze-tier farmer | Many accounts to collect free credits | Phone OTP (+880), one free grant per phone, device, and install. Integrity `trusted` required. Signup velocity per IP/ASN. |
| Reseller / proxy scraper | Use our API as a cheap model proxy | Integrity bound to the session, bot score (§4.4), daily ceilings, Bronze tier limited to Hugging Face models, anomaly holds |
| Credential stuffer / OTP pumper | Account takeover, SMS toll fraud | `auth-otp` limits, uniform 202, `+880` only, SMS spend alarm, attempt lockout |
| Payment fraudster | Free credits via forged or replayed payments, chargebacks | Server-to-server verification only, snapshot pricing, unique gateway refs, ≤ 5 pending intents, chargeback hold |
| Prompt-injector | Exfiltrate data or abuse tools | Untrusted-data wrapping, workspace-scoped retrieval, no side-effect tools, SSRF guard, step and budget caps |
| Scraper / enumerator | Harvest IDs and content | 404-on-unauthorized, UUIDv7 + authz on every query, signed cursors, `search` class |
| DoS bot | Exhaust capacity | Edge WAF, ingress limiter, priority shedding, strict timeouts, body caps |
| Malicious uploader | Malware, decompression bombs, storage farming | Presigned size and type policy, sniffing, ClamAV, sandboxed extractor, quotas, Bronze 90-day retention |
| Compromised admin / insider | Grant credits, refund, exfiltrate | Separate listener, VPN, SSO+MFA, RBAC, dual control, immutable audit, export rate limits |
| Modified APK / emulator | Bypass client limits | All limits server-side. Integrity verdict sets the risk tier; untrusted devices get limited mode (no free credits). |
| Account sharer | One paid plan used by many people | Device cap per plan, concurrency slots, IP churn and impossible-travel detection → step-up |

## 3. Endpoint abuse matrix

Legend:
- **Int** = integrity token required (A = always; R = on risky actions or session refresh; — = no).
- **Idem** = Idempotency-Key required.
- Body cap is the JSON limit; the default is 256 KB.
- All authenticated endpoints scope every query by workspace and actor and return 404 on foreign IDs.

### 3.1 Auth and account

| Endpoint | Abuse vectors | Authn/z | Rate limits | Cost/quota | Int | Input caps | Idem/replay | Anomaly signal → response | Residual |
|----------|---------------|---------|-------------|-----------|-----|-----------|-------------|---------------------------|----------|
| POST `/auth/otp/send` | SMS pumping, enumeration, flooding | None | Per phone 3 / 15 min and 10 / day · per device 5 / h · per IP 20 / h · per ASN 500 / h | SMS spend alarm per hour. Circuit breaker on vendor cost. | A | destination ≤ 254 chars; `+880` E.164 only; email RFC-validated, disposable domains blocked | Uniform 202, constant-time path | Over 3 phones per device per day → device flagged; ASN spike → edge challenge | SIM-farm attacks with real BD numbers |
| POST `/auth/otp/verify` | Brute force | Challenge ID | 5 attempts per challenge, then locked · per IP 30 / min | — | — | code exactly 6 digits | Challenge is single-use | Over 3 locks per device per day → device cooldown 24 h | — |
| POST `/auth/google` | Token replay, account farming | Google ID token (aud = server client ID, nonce) | auth: 30 / min per IP · 10 / min per device | Bronze grant only after phone verification | A | id_token ≤ 4 KB | Integrity token single-use, nonce single-use | New account rate per device and IP → no free grant | Bought aged Google accounts (phone still required for free credits) |
| POST `/auth/refresh` | Token theft, replay | Refresh token + device ID | 10 / min per device | — | R (≤ 1 per 24 h) | token ≤ 512 B | Rotation; reuse revokes the family + security alert | Reuse → revoke all sessions in the family | Theft before first reuse |
| POST `/auth/logout` | — | Access token | write | — | — | — | Idempotent by nature | — | — |
| POST `/auth/step-up/send` · `/verify` | OTP pumping, brute force | Access token | Same as `otp/send` and `otp/verify`, plus 5 / day per user | — | A on send | as above | Step-up token single-use, TTL 5 min, bound to the action | Repeated failures → `limited` risk + alert | — |
| POST `/auth/restore` | Hijack of a pending deletion | Fresh OTP | auth | — | A | — | Single-use | — | — |
| GET/PATCH `/me` | Field stuffing, XSS-in-name | Access token | read / write | — | — | display_name ≤ 64 chars, Unicode letters only (normalized NFC, no control chars); PATCH allowlist | — | Over 20 renames per day → reject | — |
| DELETE `/me`, POST `/me/export` | Destructive replay, export flooding | Access + step-up token | write; export 1 per 24 h | Export job bounded (≤ 2 GB, ≤ 30 min) | — | — | Idem | — | — |
| `/me/sessions*`, PUT `/devices/current/push-token` | Revoking someone else's session, token stuffing | Access token, own sessions only | write; push-token 10 / day per device | — | — | push token ≤ 4 KB | — | — | — |

### 3.2 Catalog, config, estimate

| Endpoint | Abuse vectors | Authn/z | Rate limits | Cost/quota | Int | Input caps | Idem | Anomaly → response | Residual |
|----------|---------------|---------|-------------|-----------|-----|-----------|------|--------------------|----------|
| GET `/config` | Cache-busting, scraping | Optional | `public` 60 / min per IP | Served from cache; ETag; query strings ignored | — | Unknown params ignored | — | — | — |
| GET `/models` `/plans` `/products` | Cache-busting | Access token | read | In-process snapshot, ETag | — | — | — | — | Public pricing is visible (acceptable) |
| POST `/estimate` | CPU burn | Access token | `estimate` 30 / min | Pure CPU, never calls an upstream | — | attachments ≤ 10, n ≤ 4 | — | — | — |

### 3.3 Conversations and generation (highest cost)

| Endpoint | Abuse vectors | Authn/z | Rate limits | Cost/quota | Int | Input caps | Idem | Anomaly → response | Residual |
|----------|---------------|---------|-------------|-----------|-----|-----------|------|--------------------|----------|
| GET `/conversations` | Enumeration, search DoS | Own workspace | read; `search` 20 / min if `q` is set | limit ≤ 50; signed cursor; trigram `statement_timeout` 500 ms | — | q 2–64 chars, ≤ 8 terms | — | — | — |
| POST `/conversations` | Row farming | Own workspace | write; ≤ 500 / day per user | Bronze retention 90 days | — | title ≤ 120 chars | Idem | — | — |
| GET/PATCH/DELETE `/conversations/{id}`, PUT `/head` | IDOR | Owner | read / write | — | — | PATCH allowlist | — | 404 storm (over 50 / min) → bot score + | — |
| GET `/conversations/{id}/messages` | Scraping | Owner | read | limit ≤ 50 | — | — | — | — | — |
| **POST `/conversations/{id}/messages`** | Cost bombs, proxying, concurrency flood, jailbreaks | Owner; entitlement checks tier and upstream (Bronze = Hugging Face only) | `gen`: plan RPM (6 / 20 / 40) · IP 120 / min · concurrency 1 / 2 / 4 · daily ceiling (01 §6.5) | **Credits hold** fitted to balance; `max_output_tokens` capped; per-model max duration; upstream spend guard | R (session-bound) | content ≤ plan max input (8k / 32k / 128k tokens) and ≤ 400 KB; parts ≤ 10; attachments ≤ 10 owned and ready files | **Idem** (a replay reattaches to the same generation, never re-runs) | Bot score (§4.4) high → step-up, then limited mode; moderation strikes → restriction | Abuse inside paid limits (bounded by ceilings) |
| POST `/messages/{id}/regenerate` | Same as messages | Owner | `gen` (counts against the same RPM, concurrency and ceilings) | Hold | R | model_id must be allowed | Idem | Over 10 regenerations of the same message per hour → reject | — |
| POST `/compare` | N× cost | Owner; plan WeaveMax | `gen` × N slots (atomic) · Weave 10 / h per user | N holds; Bronze has no Weave | R | model_ids 2..3 distinct and allowed | Idem | — | — |
| POST `/compare/{id}/keep`, `/messages/{id}/feedback` | Spam | Owner | write; feedback 1 per message | — | — | reason ≤ 500 chars | — | — | — |
| GET `/generations/{id}` | ID probing | Owner | read | — | — | — | — | — | — |
| GET `/generations/{id}/stream` | Stream-hold DoS, reattach storms | Owner | `stream`: 30 reattaches / min · ≤ 2 concurrent per generation · ≤ 6 open SSE per user · ≤ 50 per IP | Max SSE life = model max duration + 2 min; idle with no client heartbeat 45 s → close | — | Last-Event-ID numeric | — | Over 3 reattaches in 10 s on one generation → 429 | — |
| POST `/generations/{id}/cancel` | — | Owner | write | Settles delivered tokens | — | — | Idempotent | — | — |

### 3.4 Images, files, documents, agents

| Endpoint | Abuse vectors | Authn/z | Rate limits | Cost/quota | Int | Input caps | Idem | Anomaly → response | Residual |
|----------|---------------|---------|-------------|-----------|-----|-----------|------|--------------------|----------|
| POST `/images/generations` | Cost, NSFW/CSAM | Owner; Silver+ only (Bronze → `plan.feature_not_included`) | `gen` + images/day ceiling (0 / 60 / 200) + concurrency | Hold n × rate; job queue bounded per user (≤ 4 queued) | R | prompt ≤ 2,000 chars; n ≤ 4; size in allowlist; source_image_id must be owned | Idem | Prompt blocks → strike ladder; zero-tolerance → suspend + preserve evidence | Classifier false negatives |
| GET/DELETE `/images*` | URL scraping | Owner | read / write | Signed URLs, TTL 15 min, bound to the object | — | — | — | — | Leaked URL usable until TTL |
| POST `/files/uploads` | Storage farming, malware, bombs | Owner | `upload` (Bronze 5 / h, paid 30 / h) + uploads/day ceiling + plan bytes per day | Presigned PUT: exact content-length-range, mime, expiry 10 min; pending uploads ≤ 5 per user | — | name ≤ 255 chars; mime in allowlist; size ≤ plan cap; sha256 required | Idem | Over 3 rejected files per day → upload disabled 24 h | — |
| POST `/files/{id}/complete` | Scan amplification | Owner | upload | Object must match the declared size and sha256, else rejected; scan ≤ 60 s; extractor CPU/memory/time sandbox; pages ≤ plan cap | — | — | Idempotent (status machine) | — | Zero-day files that pass ClamAV |
| GET/DELETE `/files*` | Enumeration | Owner | read / write | limit ≤ 50 | — | — | — | — | — |
| GET/POST `/agents`, PATCH/DELETE `/agents/{id}` | Agent spam, instruction stuffing | Owner | write; ≤ 30 creates per day | Plan agent cap | — | instructions ≤ 8k chars; starters ≤ 6 × 200 chars; tools from allowlist; knowledge files ≤ 20 owned | POST Idem; PATCH If-Match | — | — |
| POST `/agents/{id}/preview` | Unmetered tool runs | Owner | `gen` (counts as generation) | Hold + run budget | R | — | Idem | — | — |
| POST `/agents/{id}/publish` | Version spam | Owner | 20 / day | — | — | — | Idem | Public listing requires review (Phase 3) | — |
| GET `/agent-tools` | — | Access token | read | — | — | — | — | — | — |
| **Agent tool runs** (inside generation) | SSRF, exfiltration, cost loops | Workspace scope | steps ≤ 8, parallel ≤ 3, step 20 s, run 120 s | Credit budget 3× estimate; web_search ≤ 5 per run, charged; url_fetch ≤ 5 per run, 2 MB, 10 s, egress proxy | — | — | — | Loop detection (same tool and args 3×) → stop | Injection that stays within allowed tools |

### 3.5 Billing, credits, usage

| Endpoint | Abuse vectors | Authn/z | Rate limits | Cost/quota | Int | Input caps | Idem | Anomaly → response | Residual |
|----------|---------------|---------|-------------|-----------|-----|-----------|------|--------------------|----------|
| POST `/payments/intents` | Intent flooding, price tampering | Owner | `pay` 10 / h, ≤ 5 pending, 20 / day | Price taken **only** from the server snapshot; client amount ignored | A | ref_id must exist and be active; gateway must be allowed | **Idem** | Over 3 failed payments per day → card/MFS cooldown | Gateway-side fraud |
| GET `/payments/intents/{id}` | Verification amplification | Owner | read; server verification at most 1 / 5 s per intent | — | — | — | — | — | — |
| POST `/billing/subscription/change` `/cancel` `/resume` | Proration gaming (upgrade, use, downgrade) | Owner (owner/admin role for Team) | `pay`; ≤ 3 plan changes per period | Upgrade credits are prorated; downgrade only at period end; credits granted on upgrade are reversed on a refund | — | plan_id allowlist | Idem | — | — |
| POST `/billing/play/verify` | Token replay | Owner | `pay` | Purchase token unique; server acknowledgement | A | token ≤ 4 KB | Idem = purchase token | — | — |
| POST `/billing/promo/redeem` | Code brute force, multi-account redemption | Owner | 5 / h per user, 20 / day per IP | One per user, phone, and device | A | code 6–24 chars [A-Z0-9] | Idem | Over 10 failures per day → promo locked 7 days | — |
| GET `/billing/invoices*`, `/credits/*`, `/usage/*` | Scraping, replica load | Owner | read; `/usage/*` 30 / min | limit ≤ 100; range ≤ 90 days; served from the replica | — | — | — | — | — |

### 3.6 Trust, telemetry, workspaces

| Endpoint | Abuse vectors | Authn/z | Rate limits | Cost/quota | Int | Input caps | Idem | Anomaly → response | Residual |
|----------|---------------|---------|-------------|-----------|-----|-----------|------|--------------------|----------|
| POST `/reports` | Report flooding, harassment via reports | Access token | 20 / day per user | Review queue bounded; dedupe per (reporter, target) | — | note ≤ 1,000 chars | — | Reporter accuracy score; low score → deprioritized | — |
| POST `/events` | Analytics flooding | Access token | `events` 6 batches / min per device | ≤ 50 events, ≤ 64 KB per batch; bounded channel, lossy by design | — | Event names from an allowlist; props ≤ 20 keys, ≤ 256 chars | — | — | Fake analytics (lossy, non-billing) |
| `/notifications*` | — | Access token | read / write | limit ≤ 50 | — | ids ≤ 100 per call | — | — | — |
| `/workspaces*`, `/invites/{token}/accept` | Invite spam, token brute force, seat farming | Role-checked (owner/admin) | Invites 20 / day per workspace; accept 10 / h per IP | Seat cap | — | email ≤ 254 chars | Invite tokens 128-bit, hashed, single-use, TTL 7 days | Failed accepts > 10 / h per IP → block | — |

### 3.7 Webhooks, public, admin, ops

| Endpoint | Abuse vectors | Authn/z | Rate limits | Controls | Residual |
|----------|---------------|---------|-------------|----------|----------|
| POST `/webhooks/payments/{gateway}` | Forged success | Signature or validation API + IP allowlist | 300 / min per IP | Body ≤ 64 KB; never trusted alone — always re-verified server-to-server; dedupe by `(gateway, gateway_event_id)`; amount and currency must match | Gateway compromise |
| POST `/webhooks/google-play` | Forged RTDN | Pub/Sub push auth (OIDC token audience check) | 300 / min | Re-verify the purchase with the Play API | — |
| POST `/webhooks/sms/{vendor}` | Fake DLRs | Shared secret / allowlist per vendor | 300 / min | Informational only; never changes auth state | — |
| GET `/pay/return` | Open redirect, phishing | None | `public` 60 / min per IP | Static page; query params are hints; only an App Link redirect to the allowlisted host; no reflected input | — |
| `/admin/v1/*` | Insider abuse, credential theft | Separate listener, VPN/zero-trust, SSO+MFA, RBAC | `admin` 120 / min; bulk/export 5 / min | Dual control above thresholds; immutable audit; sessions 8 h; IP pinning; export row caps (≤ 10k) | Two colluding admins |
| `/healthz` `/readyz` `/metrics` `/debug/pprof/*` | Info leak, CPU burn | `OPS_ADDR`, private network only | — | Never routed via the LB; pprof CPU profile ≤ 30 s | — |

**Coverage:** 62 endpoint operations (every row of 01 §6.2 plus admin, ops, and the agent tool runtime).

## 4. Cross-cutting controls

### 4.1 Spend guards (backend: gateway `spend.guard`)
| Guard | Limit | 80% | 100% |
|-------|-------|-----|------|
| OpenRouter daily USD | `OPENROUTER_DAILY_BUDGET_USD` | Alert | Paid users fall back to cheaper models; Frontier paused |
| OpenRouter credit balance | Below 3 days of average spend | Alert + finance page | Maintenance level L2 for paid |
| Hugging Face monthly USD | `HF_MONTHLY_BUDGET_USD` | Alert | Bronze generation queued and throttled to 50% |
| Per-user daily | 01 §6.5 ceilings | Nudge | `plan.limit_exceeded` |
| Per-user anomaly | Spend > 5× own 14-day median **and** > 3σ | — | Credits hold for review + step-up |

**Bronze tier = Hugging Face only.** This is enforced three times:
1. Entitlement rejects OpenRouter models.
2. The router refuses OpenRouter for the Bronze class.
3. Fallback never crosses upstreams.

A test asserts that zero Bronze requests ever reach OpenRouter, except the D-11 pay-as-you-go path funded by top-up credits.

### 4.2 Velocity rules
- Signups: ≤ 3 per device per 30 days; ≤ 20 per IP per day; ≤ 200 per ASN per hour (above that, an edge challenge).
- Bronze grants: one per phone, per device (integrity device recall if available, otherwise install ID), and per payment instrument.
- Payment instruments: ≤ 3 accounts per instrument.

### 4.3 Reputation
- IP and ASN reputation: datacenter, hosting, and VPN ASNs get the Bronze tier disabled; paid users are allowed but count +20 toward the abuse score.
- Device reputation comes from the integrity verdict (`trusted`, `standard`, `limited`).

### 4.4 Abuse score (per user, 0–100, decays 10 points per day)

| Signal | Weight |
|--------|--------|
| Integrity missing or failed | +30 |
| Datacenter / VPN ASN | +20 |
| Timing regularity (coefficient of variation of inter-request gaps < 0.1 over 50 requests) | +25 |
| Header fingerprint ≠ the official app (missing `X-App-Version`, unknown UA pattern) | +25 |
| 404/403 rate > 10% over 100 requests | +15 |
| Moderation warn / block | +10 / +25 |
| Distinct IPs > 10 per day | +15 |
| Distinct devices > plan cap | +20 |

| Score | Action |
|-------|--------|
| ≥ 40 | Throttle to 50% of RPM |
| ≥ 60 | Step-up OTP |
| ≥ 75 | Limited mode: Lite only, no images, no Weave, free credits frozen |
| ≥ 90 | Hold credits + suspend generation pending review |

The score is computed in the guard (Redis hash per user, updated asynchronously) and read in the same Lua round trip.

### 4.5 Bot and automation detection
A non-app client is one without integrity, with an unknown header order, or without app headers. It is never served on the Bronze tier, and on paid tiers it receives the score penalties above.

**Request signing stance:** we do **not** use HMAC request signing with a key embedded in the APK. Any key in the APK is extractable. Trust comes from Play Integrity bound to the session plus server-side limits.

### 4.6 Uniform responses
- OTP send and verify, invite accept, promo redeem: same status, body shape, and timing (±25 ms padding).
- Unauthorized resources return 404.

### 4.7 Edge and protocol limits
- WAF: managed rules, bot management, per-IP 600 req/min hard cap, country allowlist for auth (BD + configurable).
- Header ≤ 16 KB, JSON body ≤ 256 KB, `ReadHeaderTimeout` 5 s.
- Requests with no body progress for 10 s are dropped.
- Max SSE lifetime = model max duration + 2 min.
- Open SSE: ≤ 6 per user, ≤ 50 per IP, ≤ 6,000 per instance.

### 4.8 Cache, pagination, search
- ETag/config: unknown query params are stripped at the edge, so they can't bust the cache.
- Cursors are HMAC-signed and versioned; a tampered cursor returns 400. `limit` is capped at 50 (100 for ledger and usage).
- Search: see the `search` class (01 §6.5).

### 4.9 Uploads, agents, prompt injection, payments, promo, admin
These are covered by matrix §3.4–§3.7, the owning specs (file, document, agent, payment, admin), and 01 §10.

**Data-exfiltration containment:** retrieval is filtered by `workspace_id` in SQL; tool output is wrapped as untrusted; markdown never auto-loads remote images (APP-SEC-11), which closes the image-URL exfiltration channel.

### 4.10 Kill switches (remoteconfig + catalog, propagate in < 2 s)
Available per endpoint (route disable), feature (Weave, images, docs, agents, promo), model, upstream (OpenRouter, Hugging Face), gateway, plan, and the free tier as a whole. Each switch is audited and needs a single admin with the `killswitch` permission. Re-enabling needs dual approval.

## 5. Observability and alerts per vector

| Vector | Metric | Alert |
|--------|--------|-------|
| OTP pumping | `otp_send_total{country,asn}`, SMS cost per hour | > 3× baseline in 15 min |
| Farming | Signups per device/IP/ASN, free grants per day | > 2× baseline |
| Proxying | Users with score ≥ 75, non-app share | > 1% of active users |
| Cost | `spend_usd{upstream}`, per-user anomaly holds | 80% budget, any hold |
| Payments | Failed/pending ratio per gateway, chargebacks | Success < 85%, any chargeback |
| DoS | 429/503 rate, shed level | Shed ≥ L2 for 5 min |
| Enumeration | 404 rate per user | > 10% |
| Moderation | Blocks per hour, zero-tolerance hits | Any zero-tolerance hit (page immediately) |
| Admin | Sensitive actions per admin per hour | > 20 |

## 6. Incident runbook

1. **Detect:** an alert fires (§5) and the on-call engineer opens the abuse dashboard.
2. **Contain** (minutes):
   - Kill switch for the feature, model, or upstream.
   - Raise the edge challenge for the ASN or country.
   - Tighten the rate class via remoteconfig.
   - Freeze free grants.
   - Bulk-move flagged users to limited mode.
3. **Eradicate:** revoke sessions or token families, suspend accounts, claw back credits (ledger reversal), and block instruments.
4. **Recover:** lift switches gradually (10% → 100%) and verify the metrics are back to baseline.
5. **Review:** a postmortem within 5 business days, new test cases added to §8, and thresholds tuned.

## 7. No-unbounded-resource checklist

| Resource | Bound | Owner spec |
|----------|-------|-----------|
| HTTP bodies / headers | 256 KB / 16 KB | httpx |
| In-flight requests | 2,000 per instance | guard |
| SSE streams | 6 per user · 50 per IP · 6,000 per instance · lifetime max duration + 2 min | httpx, generation |
| Per-client SSE buffer | 256 events, then drop the client | httpx |
| Generation ring buffer | 2,000 events | generation |
| Redis stream per generation | MAXLEN ~2,000, TTL 10 min | redis |
| Provider slots | Per upstream/model pool, wait ≤ 2 s | gateway |
| Retries (upstream) | ≤ 2, before the first token only | gateway |
| Tx retries | ≤ 3 | db |
| Agent loop | 8 steps, 3 parallel, 120 s, budget 3× | agent, generation |
| Image jobs | ≤ 4 queued per user | image |
| Pending uploads | ≤ 5 per user; presign TTL 10 min | file |
| Scan / extract | 60 s / CPU, memory, time sandbox | file, document |
| Embedding batches | Pool 16, channel 1,024 | document |
| River queues | MaxWorkers per queue; MaxAttempts per job | queue |
| Analytics ingest | Channel 10k, lossy | usage |
| Lists | limit ≤ 50 (≤ 100 ledger/usage) | httpx, chat |
| Search | q ≤ 64 chars, 500 ms timeout | chat |
| Caches (in-process) | Size-bounded (otter max cost) + TTL | catalog, entitlement |
| Idempotency keys | TTL 24 h (Redis) / pruned hourly (Postgres) | httpx |
| Export | ≤ 2 GB, ≤ 30 min, 1 per 24 h | user |
| Admin exports | ≤ 10k rows | admin |

## 8. Abuse test suite (release gate)

Location: `backend/test/abuse/`. It runs in CI against staging nightly and before every release.

- **Rate limits:** a k6 scenario per rate class asserts a 429 exactly at the limit, plus correct `Retry-After` and `RateLimit` headers.
- **Ceilings:** daily ceilings, concurrency, atomic Weave slots.
- **Authz matrix:** every endpoint × role × foreign tenant returns 404.
- **Bronze→OpenRouter leak test:** zero Bronze requests without a top-up balance (D-11) reach the OpenRouter fake.
- **Replay:** same Idempotency-Key with a different body → 409; replayed gen POST → reattach, single charge; webhook duplicates; integrity token reuse.
- **Enumeration timing:** OTP/promo/invite responses are indistinguishable (p95 delta < 30 ms).
- **SSRF corpus:** private IPs, DNS rebinding, redirects, IPv6-mapped addresses, metadata IPs.
- **Upload corpus:** zip/PDF bombs, polyglots, EICAR, size and sha256 mismatch.
- **Fuzzing:** JSON bodies, cursors, SSE Last-Event-ID, query params (Go fuzz + schemathesis).
- **Cost bomb:** maximum input plus maximum output never exceeds the hold, and the wallet never goes negative.
- **Abuse score:** synthetic bot traffic reaches limited mode within 200 requests.

## Addendum: device-only image endpoints

| Endpoint | Abuse vector | Controls |
|---|---|---|
| `POST /conversations/{id}/messages` (multipart) | Large bodies, decompression bombs, polyglot files, image flooding | 6 MB route-only body cap; ≤3 images at ≤1.5 MB each; magic-byte allowlist; header dimension check before decode (≤2048², ≤4.2 MP); in-memory decode with a 2 s timeout; image inputs count toward the daily image-input ceiling (Bronze 10, Silver 60, Gold 200; tune from data); moderation runs before the upstream call |
| `reattach_images` | Swapping in a different image to get past moderation | sha256 must match the stored placeholder, otherwise 400 `image_mismatch` plus an abuse-score signal; reattached images are moderated again |
| `GET /images/{id}/content` | Token replay, scraping, enumeration | Single-use token (`GETDEL`), owner check, 10-minute TTL, 404 for any failure, `read` rate class; repeated invalid tokens raise the abuse score |
| Generated-image buffer | Redis memory exhaustion | 8 MB maximum per image, ≤4 undelivered buffers per user, global buffer budget alarm, TTL eviction |
