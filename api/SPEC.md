# api — Implementation Spec (OpenAPI contract)

> Folder: `api/` · Parent: 01 §6 · Backlog: BE-008 · Status: Draft v0.1
> Consumers: `backend/` (Gin server interfaces via oapi-codegen), `android/core/network` (Retrofit client via openapi-generator).

## 1. Purpose & boundaries

**Owns:**
- The single machine-readable contract for the public API (`/v1`) and the webhook surface.
- Codegen configuration for both sides.
- Lint rules and the breaking-change policy.

**Does NOT own:**
- Admin API (`/admin/v1`). It has a separate spec file, `api/admin.yaml`, with the same conventions, and is **not** generated into the Kotlin client.
- Internal ops endpoints (`/healthz`, `/readyz`, `/metrics`, `/debug/pprof`). These are not in the public contract.
- Business rules. Those live in 00/01; this spec only shapes the wire format.

## 2. Files to create

```
api/
├── openapi.yaml                  # root: info, servers, security, tags, paths ($ref into paths/*)
├── admin.yaml                    # admin API (same components, separate root)
├── paths/                        # one file per tag: auth.yaml, me.yaml, catalog.yaml, conversations.yaml,
│                                 # generations.yaml, images.yaml, files.yaml, agents.yaml, billing.yaml,
│                                 # credits.yaml, usage.yaml, trust.yaml, notifications.yaml (P2), workspaces.yaml (P3),
│                                 # webhooks.yaml (incl. /webhooks/sms/{vendor}, /pay/return)
├── components/
│   ├── schemas/                  # one file per resource: Problem.yaml, Cursor.yaml, Model.yaml, Plan.yaml, Product.yaml,
│   │                             # Conversation.yaml, Message.yaml, Part.yaml, Generation.yaml, SseEvents.yaml, Image.yaml,
│   │                             # File.yaml, Agent.yaml, Wallet.yaml, LedgerEntry.yaml, PaymentIntent.yaml, Subscription.yaml,
│   │                             # Invoice.yaml, UsageSummary.yaml, ClientConfig.yaml, Session.yaml, Device.yaml, Report.yaml
│   ├── parameters/               # Cursor.yaml, Limit.yaml, IdempotencyKey.yaml, AppVersion.yaml, DeviceId.yaml,
│   │                             # AcceptLanguage.yaml, IntegrityToken.yaml, LastEventId.yaml, IfNoneMatch.yaml
│   ├── responses/                # Problem400.yaml … Problem503.yaml, NotModified304.yaml, Accepted202.yaml
│   ├── headers/                  # RateLimit.yaml, RateLimitPolicy.yaml, RetryAfter.yaml, ETag.yaml, Sunset.yaml, Deprecation.yaml, RequestId.yaml
│   └── examples/                 # named examples referenced by paths (≥1 success + ≥1 problem per operation)
├── .spectral.yaml                # lint ruleset (§10)
├── codegen/
│   ├── oapi-codegen.server.yaml  # Go Gin server interfaces + models
│   ├── oapi-codegen.types.yaml   # (optional) types-only package for tests/fake clients
│   └── openapi-generator.kotlin.yaml
├── scripts/
│   ├── bundle.sh                 # redocly bundle → dist/openapi.bundled.yaml (single file for generators)
│   └── check-breaking.sh         # oasdiff vs main
└── dist/                         # generated bundle (gitignored; built in CI)
```

## 3. Domain model

N/A. The contract has no domain logic. Schema rules:

- **IDs:** `type: string, format: uuid` (UUIDv7). Cursors are `type: string` (opaque, ≤ 512 chars).
- **Money and credits:** integers only.
  - `*_poisha: integer, format: int64`.
  - `*_mc: integer, format: int64`.
  - Display helpers (`credits_display`) are **not** sent. The client formats them.
- **Time:** `format: date-time` (RFC 3339, UTC). Dates use `format: date`.
- **Enums:** `type: string` + `enum`, plus `x-extensible-enum: true`. Clients must tolerate unknown values (01 §6.1).
- **Nullability:** OpenAPI 3.1 `type: [string, "null"]`. No `nullable`.
- **Polymorphic message parts:** `oneOf` + `discriminator.propertyName: kind`. Kinds: `text | image | file | tool_call | tool_result | citation`.
- **Lists:** `{ items: [...], next_cursor: string|null }` (schema `Page<T>`, modelled per resource as `ConversationPage`, etc.).

## 4. Ports & contracts

| Artifact | Producer | Consumer | Contract |
|----------|----------|----------|----------|
| `dist/openapi.bundled.yaml` | `scripts/bundle.sh` | both generators | Single resolved file. Generators never read the split tree directly. |
| Go server interfaces | oapi-codegen (`gin-server`, `strict-server: false`, `models`) | `backend/internal/modules/*/transport` | Handlers implement the generated `ServerInterface` methods **per tag**. Registration still goes through `httpx.Router.Handle(RouteSpec, …)` (README §8). The generated `RegisterHandlers` is **not** used. |
| Go models | oapi-codegen | transport DTO mapping | Generated into `backend/internal/platform/httpx/apigen` (package `apigen`). Modules map `apigen` ↔ domain explicitly (BE-STD-06). |
| Kotlin client | openapi-generator `kotlin`, library `jvm-retrofit2`, `serializationLibrary=kotlinx_serialization` | `android/core/network` | Package `ai.tthoron.core.network.api`. A single Retrofit interface **`TthoronApi`** (all tags merged, via `useTags=false` + post-processing script that renames `DefaultApi` → `TthoronApi`). |
| Route inventory | `x-rate-class`, `x-idempotency`, `x-auth`, `x-timeout` vendor extensions per operation | `backend` CI check | Must equal the `RouteSpec` registered at boot (README §8). |

SSE operations are excluded from the Kotlin client. The client uses the hand-written `StreamingApi` (android README §5).
- They are tagged `x-codegen-skip-client: true`.
- The server stubs are still generated, so the Go side keeps the route.

## 5. Use-cases

| Use-case | Steps | Output / failure |
|----------|-------|------------------|
| Add an endpoint | 1. Add the path in `paths/<tag>.yaml` with `operationId` (`verbNoun`, e.g. `createPaymentIntent`), `x-*` extensions, ≥ 1 success example, every applicable problem response. 2. `make api` (bundle → lint → codegen). 3. Implement the handler + `RouteSpec`. | CI fails on lint, drift, or missing `RouteSpec` |
| Change a schema | Additive only within `/v1`: new optional fields, new enum values (extensible), new endpoints | `oasdiff breaking` fails on removal, type change, required-ness increase, or renamed operationId |
| Deprecate | `deprecated: true` + response headers `Deprecation` and `Sunset` (RFC 8594) + `Link: <…>; rel="successor-version"`. Minimum 180 days or two app releases past `min_supported_version`, whichever is longer. | Listed in `CHANGELOG.md` under "Deprecated" |
| Breaking change | Requires `/v2` path prefix, a new root `openapi.v2.yaml`, and both versions served side by side | — |
| Regenerate clients | `make api-gen` runs both generators from the bundle. Generated Go is committed; generated Kotlin is produced by the Gradle task `:core:network:openApiGenerate` (build-time, not committed). | — |

## 6. Transport (conventions every operation must follow)

**Security schemes:**
- `bearerAuth` (HTTP bearer, JWT): the default for all operations.
- `webhookSignature`: documentation only, on `/webhooks/*`.
- `security: []` on auth bootstrap (`/auth/*` except step-up) and catalog GETs that work signed-out (`/plans`, `/products`). `/config` declares `security: [{}, {bearerAuth: []}]` (**optional auth**, `x-auth: optional` → `AuthOptional`).
- `/pay/return` (outside `/v1`, `security: []`) and `/webhooks/*` (incl. `/webhooks/sms/{vendor}`) live in `paths/webhooks.yaml` and are excluded from the Kotlin client.

**Parameters:**
- Common headers (`X-App-Version` required, `X-Device-Id` required on authed routes, `Accept-Language`, `X-Request-Id` optional) are `$ref`ed on every operation via path-level `parameters`.
- `Idempotency-Key` (`type: string, format: uuid`, **required**) is on every operation with `x-idempotency != none`.
- `X-Integrity-Token` is required on `sendOtp`, `signInWithGoogle`, `createPaymentIntent`, and `refreshSession` (01 §10 BE-AB-02).
- `X-Step-Up-Token` (`type: string`, short-lived, single-use) is **required** on step-up-protected operations (`deleteMe`, phone change, BYOK); missing/invalid → `auth.step_up_required` (401).
- Pagination: `limit` (1–100, default 30) and `cursor`.

**Cross-platform contract — Play Integrity actions.** The canonical action strings are **`sign_in`, `otp_send`, `refresh`, `free_credit`, `payment_intent`** (exactly these, lowercase snake_case). Both sides compute the request hash with the same canonical payload (`backend/internal/platform/integrity` `RequestHash(action, installID, fields...)`; Android `IntegrityTokenProvider` with `IntegrityAction`). Shared test vectors live in `api/components/examples/integrity/request-hash-vectors.json` (action, install ID, fields → hex hash) and are asserted by both the Go and Kotlin test suites. Each token is accepted once (server-side replay guard).

**Errors:**
- Every non-2xx uses `application/problem+json` → `components/schemas/Problem.yaml`:
  ```yaml
  Problem: { type: object, required: [type, title, status, code, request_id],
    properties: { type: {type: string, format: uri}, title: {type: string}, status: {type: integer},
      code: {$ref: '#/components/schemas/ErrorCode'}, detail: {type: string}, request_id: {type: string},
      required_mc: {type: integer, format: int64}, available_mc: {type: integer, format: int64},
      retry_after_s: {type: integer}, fields: {type: object, additionalProperties: {type: string}},
      category: {type: string}, required_plan: {type: string}, limit: {type: string},
      reason: {type: string}, until: {type: string, format: date-time} } }
  ErrorCode: { type: string, x-extensible-enum: true, enum: [validation.failed, auth.invalid, auth.expired,
    auth.reuse_detected, auth.otp_invalid, auth.otp_locked, auth.step_up_required, integrity.failed,
    account.suspended, plan.model_not_allowed, plan.limit_exceeded, credits.insufficient, payment.failed,
    not_found, conflict.idempotency, conflict.state, moderation.blocked, rate_limited, concurrency_limited,
    app.update_required, provider.unavailable, provider.timeout, overloaded, maintenance, internal] }
  ```
- The enum and HTTP statuses mirror `backend/internal/pkg/apperr` and 01 §6.4 exactly; CI diffs the three.

**Rate-limit headers:**
- Every operation declares `RateLimit-Policy` and `RateLimit` on 2xx.
- 429 and 503 declare `Retry-After`.

**Caching:** `GET /config|/models|/plans|/products` declare an `ETag` response header, an `If-None-Match` request parameter, and a `304` response.

**SSE operations** (`sendMessage`, `regenerateMessage`, `createComparison`, `streamGeneration`):

```yaml
responses:
  '200':
    description: Server-sent events stream (01 §6.3)
    content:
      text/event-stream:
        schema: { type: string, description: "Sequence of SSE frames; see x-sse-events" }
    x-sse-events: { $ref: '../components/schemas/SseEvents.yaml' }
```

- `SseEvents.yaml` defines one schema per event name (`SseMeta`, `SseDelta`, `SseReasoning`, `SseTool`, `SseCitation`, `SseImage`, `SseUsage`, `SseError`, `SseDone`, `SseReconnect`) plus an `SseEnvelope { event, id, data }`.
  - `SseMeta` includes `lane` and nullable `parent_id` (the compare id for Weave lanes).
  - `SseDelta` = `{ t: string, replace?: boolean }`. `replace: true` means the client must **replace** the accumulated text with `t` (sent only on reattach when the gap is no longer retained).
  - `SseCitation` adds optional `file_name`, `page_to`; `SseImage` adds optional `thumb_url`, `blurhash`, `width`, `height`.
  - Fixtures in `api/components/examples/sse/` must include: a Weave stream (2 lanes with `parent_id`), a `replace` delta after reattach, and a `reconnect` during drain.
- The Kotlin `StreamingApi` parser and the Go writer are both contract-tested against these schemas (§13).
- `streamGeneration` declares the `Last-Event-ID` request header.

## 7. Persistence

N/A.

## 8. Jobs

N/A.

## 9. Concurrency & performance

**Generated Go code must not add per-request reflection.**
- Use `oapi-codegen` with `generate: { gin-server: true, models: true }`.
- `output-options: { skip-prune: false }`.
- Request binding uses Gin's `ShouldBindJSON` with the build-tag JSON engine (01 §2.4), not generated validators.
- Validation tags are emitted via `x-oapi-codegen-extra-tags: { binding: "required,max=…" }` so `go-playground/validator` enforces schema limits once.

**Schema-level size limits are mandatory, because they double as abuse caps:**
- every `string` has `maxLength`
- every `array` has `maxItems`
- `content` ≤ 200 000 chars
- `parts` ≤ 20
- `attachments` ≤ 10

## 10. Security & abuse

**Spectral ruleset** (`.spectral.yaml`, extends `spectral:oas` + `@stoplight/spectral-owasp-ruleset`), with custom rules:

| Rule | Severity |
|------|----------|
| `operation-operationId-camel`, unique | error |
| `every-operation-has-x-rate-class` (values from 01 §6.5) | error |
| `money-post-has-idempotency` (`x-idempotency != none` ⇒ `Idempotency-Key` required) | error |
| `no-offset-pagination` (forbid `offset`/`page` params) | error |
| `strings-have-maxLength`, `arrays-have-maxItems`, `integers-have-format` | error |
| `no-float-money` (`*_mc`, `*_poisha`, `price*`, `amount*` must be `integer`) | error |
| `problem-json-for-errors` (4xx/5xx → `application/problem+json`) | error |
| `examples-required` (≥ 1 request example where a body exists, ≥ 1 success + ≥ 1 problem response example) | error |
| `no-sensitive-in-query` (`token`, `otp`, `code`, `phone`, `email` forbidden as query params) | error |
| `owasp:api3:2019-define-error-responses-401/429/500` | error |
| `security-defined` (non-empty `security` unless allow-listed bootstrap op) | error |

## 11. Config

| File | Key settings |
|------|--------------|
| `codegen/oapi-codegen.server.yaml` | `package: apigen`, `output: ../backend/internal/platform/httpx/apigen/apigen.gen.go`, `generate: {gin-server: true, models: true}`, `compatibility: {always-prefix-enum-values: true}` |
| `codegen/openapi-generator.kotlin.yaml` | `generatorName: kotlin`, `library: jvm-retrofit2`, `packageName: ai.tthoron.core.network.api`, `serializationLibrary: kotlinx_serialization`, `useCoroutines: true`, `enumUnknownDefaultCase: true`, `dateLibrary: kotlinx-datetime`, `omitGradleWrapper: true`, `sourceFolder: src/main/kotlin` |
| `Makefile` targets | `api-bundle`, `api-lint`, `api-gen`, `api-breaking`, `api` (= all) |

Tool versions are pinned in `api/tools.lock`: redocly-cli, spectral, oapi-codegen, openapi-generator, oasdiff.

## 12. Observability

N/A at runtime. In CI:
- Publish the bundled spec + Redoc HTML as a build artifact.
- `oasdiff changelog` output is attached to the PR as a comment.

## 13. Tests & acceptance checklist

- [ ] `make api` passes locally and in CI (bundle, Spectral with zero errors, codegen).
- [ ] **Drift check:** CI regenerates Go code and fails if `git diff --exit-code backend/internal/platform/httpx/apigen` is non-empty.
- [ ] **Breaking check:** `oasdiff breaking --fail-on ERR main:dist/openapi.bundled.yaml dist/openapi.bundled.yaml`.
- [ ] **Route parity:** the backend boot test dumps registered `RouteSpec`s and compares (method, path, rate class, idempotency, auth) to the `x-*` extensions. Zero diff.
- [ ] **Contract fuzz:** schemathesis runs against staging for all non-SSE operations (`--checks all`), including problem+json shape.
- [ ] **SSE contract:** Go golden test (writer output → parse → validate against `SseEvents.yaml`) and Kotlin test (fixture stream → `StreamEvent` mapping) use the **same fixture files** in `api/components/examples/sse/*.txt`.
- [ ] The Kotlin client compiles in `:core:network` and `TthoronApi` exposes every non-SSE operation.
- [ ] Every operation in 01 §6.2 is present with an operationId, examples, `x-rate-class`, and `x-idempotency` — including `/auth/step-up/send`, `/auth/step-up/verify`, `/auth/restore`, `/agents/{id}/preview`, `/notifications` (P2), workspace and invite routes (P3), `/webhooks/sms/{vendor}`, and `/pay/return`.
- [ ] `ErrorCode` enum == `apperr` constants == 01 §6.4 table (CI diff).
- [ ] Integrity request-hash vectors pass in both the Go (`platform/integrity`) and Kotlin (`:core:security`) test suites.

## Device-only images (overrides earlier sections)

Messages route: add a multipart variant. New `GET /images/{id}/content?token=` returns binary `image/webp` and is single-use. The `image` event schema changes. `image_input` is removed from file purposes.
