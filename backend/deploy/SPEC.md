# deploy — Implementation Spec (containers, Kubernetes, CI/CD)

> Folder: `backend/deploy/` (+ `.github/workflows/backend.yml`) · Parent: 01 §2.2, §7.8, §9.5, §15 · Backlog: BE-010 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- Container images, Helm chart, and Kubernetes manifests.
- Edge and load-balancer requirements.
- Network policies.
- The backend CI/CD pipeline, environments, secret wiring, and migration ordering.

**Does NOT own:**
- Cloud account and IaC for managed services (Postgres, Redis, buckets, CDN, secret manager). A separate `infra/` repo or folder is listed in §11 as a dependency.
- The Android pipeline.

> Decision BE-D3 is open: Kubernetes or a managed container platform. This spec targets Kubernetes. If a managed platform is chosen, the same images, probes, limits, and LB rules apply.

## 2. Files to create

```
backend/deploy/
├── docker/
│   ├── Dockerfile               # multi-stage, PGO, distroless (api|worker|migrate via build arg)
│   ├── Dockerfile.fakeprovider
│   └── compose.local.yaml       # pg18+pgvector, valkey, minio, fakeprovider, mailpit, sms-sink, clamd, extractor
├── helm/tthoron-backend/
│   ├── Chart.yaml
│   ├── values.yaml              # defaults (§3)
│   ├── values-{dev,staging,prod}.yaml
│   └── templates/
│       ├── api-deployment.yaml  worker-deployment.yaml  migrate-job.yaml (pre-upgrade hook)
│       ├── service.yaml  ingress.yaml (or gateway-api HTTPRoute)  admin-service.yaml (internal only)
│       ├── hpa-api.yaml  hpa-worker.yaml  pdb.yaml
│       ├── networkpolicy.yaml  serviceaccount.yaml  externalsecrets.yaml
│       ├── rollout-api.yaml     # Argo Rollouts canary (or Flagger) + AnalysisTemplate
│       └── servicemonitor.yaml
└── pgo/
    └── merge-profiles.sh        # weekly: fetch prod CPU profiles → go tool pprof -proto merge → default.pgo PR
.github/workflows/backend.yml    # §5 pipeline
.github/workflows/backend-pgo.yml
```

## 3. Domain model — runtime shape

**Image** (`Dockerfile`):
```dockerfile
FROM golang:1.26-bookworm AS build                    # pinned by digest
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG BIN=api TAGS=sonic VERSION COMMIT
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -pgo=auto -tags="${TAGS}" \
    -ldflags="-s -w -X tthoron/backend/internal/app.version=${VERSION} -X tthoron/backend/internal/app.commit=${COMMIT}" \
    -o /out/app ./cmd/${BIN}                            # default.pgo lives in cmd/${BIN}/ (copied by pgo job)
FROM gcr.io/distroless/static-debian12:nonroot        # pinned by digest
COPY --from=build /out/app /app
USER 65532:65532
ENTRYPOINT ["/app"]
```
- The JSON tag is `sonic` on amd64 (`go_json` fallback for arm64 via build arg). Chosen by benchmark (01 §2.4).
- **Worker image exception:** the worker links **libvips** (govips, CGO) for image thumbnails and re-encoding (image/file SPECs), so it builds with `CGO_ENABLED=1` on a stage with `libvips-dev` and runs on **`gcr.io/distroless/cc-debian12:nonroot`** with the libvips runtime libraries copied in. `api` and `migrate` stay `CGO_ENABLED=0` on `distroless/static`.
- Images are signed with **cosign** (keyless OIDC). An SBOM (Syft, SPDX) is attached as an attestation and verified at admission (Kyverno/policy-controller).

**Helm `values.yaml` defaults** (prod overrides are in `values-prod.yaml`):

| Setting | api | worker |
|---------|-----|--------|
| replicas (min/max via HPA) | 3 / 30 | 2 / 12 |
| resources | req 1 vCPU / 3 Gi, lim 2 vCPU / 4 Gi | req 1 vCPU / 2 Gi, lim 2 vCPU / 3 Gi |
| `GOMEMLIMIT` | `3400MiB` (≈ 85% of 4 Gi) | `2550MiB` |
| `GOGC` | `100` | `100` |
| HPA metrics | CPU 65% **and** `sse_clients` avg 4,000/pod (Prometheus Adapter) | CPU 70% and River queue depth (`river_queue_available{queue=images}` > 200) |
| PDB | `minAvailable: 66%` | `maxUnavailable: 1` |
| `terminationGracePeriodSeconds` | **120** | 90 |
| preStop | none (app handles SIGTERM, internal/app §5.3) | none |
| readiness | `GET :9091/readyz` (`OPS_ADDR`) period 2 s, failure 1 | same |
| liveness | `GET :9091/healthz` period 10 s, failure 6 (never DB-dependent) | same |
| sidecars | — | `clamd` (`CLAMD_ADDR=127.0.0.1:3310`), `doc-extractor` (`DOC_EXTRACTOR_URL=http://127.0.0.1:7080`, CPU/mem-limited per document SPEC §4.3) |
| startup probe | `/healthz` failure 30 × 2 s | same |
| securityContext | `runAsNonRoot`, `readOnlyRootFilesystem`, `allowPrivilegeEscalation:false`, `capabilities.drop:[ALL]`, `seccompProfile: RuntimeDefault` | same |
| topology | spread across zones (`topologySpreadConstraints`, maxSkew 1) | same |

## 4. Ports & contracts

**Edge and load balancer requirements** (01 §2.2):
- **Idle timeout ≥ 300 s** for SSE.
- HTTP/2 to clients.
- HTTP/2 or keep-alive to origin.
- No response buffering on `/v1/conversations/*/messages`, `/v1/messages/*/regenerate`, `/v1/compare`, `/v1/generations/*/stream`.
- Compression disabled on `text/event-stream`.
- WAF + bot management in front.
- Origin accepts traffic **only** from edge CIDRs. These must equal `HTTP_TRUSTED_PROXIES`.

**Webhook ingress:** `/webhooks/*` keeps the source IP (`X-Forwarded-For` from trusted edge) for gateway IP allow-lists. A per-path WAF rule exempts webhooks from bot challenges.

**Admin surfaces:**
- `admin-service` (`ADMIN_ADDR` `:9090`, admin API only) is ClusterIP, exposed only through the zero-trust proxy.
- Ops (`OPS_ADDR` `:9091`: health, metrics, pprof) is ClusterIP and scraped by Prometheus. It is **never** exposed via ingress or the zero-trust proxy.

## 5. Use-cases — CI/CD pipeline (`.github/workflows/backend.yml`)

```
on: pull_request (paths backend/**, api/**) · push main · workflow_dispatch(promote)
jobs:
 1 lint            golangci-lint (BE-STD-12), spectral (api), depguard
 2 unit            go test -race -shuffle=on ./...   (+ goleak)
 3 integration     testcontainers suites (test/harness), authz matrix, security suites, property tests
 4 vuln            govulncheck ./..., gitleaks (secret scan)
 5 api-drift       make api && git diff --exit-code; oasdiff breaking
 6 build           docker buildx (api, worker, migrate, fakeprovider) with PGO; push to registry (sha tag)
 7 scan            trivy image --severity HIGH,CRITICAL --exit-code 1
 8 sbom+sign       syft → attest; cosign sign (keyless)
 ── main only ──
 9 deploy-staging  helm upgrade (pre-upgrade hook = migrate Job: `migrate up` as app_migrator; River migrate)
10 smoke+k6-short  test/load/smoke.js + 5-min sse_streams at 20% → thresholds.json
11 promote-prod    manual approval (environment protection) →
12 canary          Argo Rollouts: 10% (15 min) → 50% (15 min) → 100%
                   AnalysisTemplate (Prometheus): 5xx ratio < 0.5%, p95 non-AI < 50ms,
                   gen_gateway_overhead p95 < 40ms, payment_success_ratio not −5pp vs stable,
                   app_component_panics_total == 0  → auto-rollback on failure
```

**Migration ordering:**
1. The `migrate` Job runs as a Helm **pre-upgrade hook** before any new pods. Only expand-phase migrations are allowed in the same release as the code that needs them (01 §8.8).
2. A migration failure fails the release, and no pods roll.
3. Contract-phase migrations ship in a later release, behind a checklist confirming no running version uses the dropped object.

**PGO pipeline** (`backend-pgo.yml`, weekly):
1. Pull 7 days of prod CPU profiles per binary from Pyroscope.
2. Merge them.
3. Open a PR that updates `cmd/{api,worker}/default.pgo`.
4. The benchmark job attaches the delta (01 §12).

## 6. Transport

| Service | Port | Exposure |
|---------|------|----------|
| api (public) | 8080 | Ingress / LB (edge only) |
| api (admin API, `ADMIN_ADDR`) | 9090 | Internal, zero-trust proxy |
| api/worker (ops, `OPS_ADDR`) | 9091 | ClusterIP: Prometheus, Pyroscope pull (if pull mode) |
| worker sidecars: clamd / doc-extractor | 3310 / 7080 | Pod-local (loopback) only |
| egress proxy pool | 3128 | Cluster-internal; target of `EGRESS_PROXY_URL` (agent `url_fetch`, `web_search`) |
| fakeprovider | 7070 | Non-prod namespaces only |

## 7. Persistence

N/A. Managed Postgres, Redis, and buckets are provisioned by IaC. Required settings:
- PG `shared_preload_libraries=pg_stat_statements`
- `max_connections` ≈ 200 (01 §8.1)
- PITR enabled, backups retained 35 days (01 §9.4)
- Redis persistence AOF everysec; eviction `noeviction` for the guard/stream DB

## 8. Jobs

- The `migrate` Job is a Helm hook (`hook-weight: -5`, `backoffLimit: 0`, `activeDeadlineSeconds: 900`).
- River periodic jobs run inside the worker deployment. No Kubernetes CronJobs, so there is a single scheduler.

## 9. Concurrency & performance

- One pgxpool per pod. `DB_MAX_CONNS` api=6, worker=8.
- **Connection budget check in CI:** `(api.maxReplicas × 6) + (worker.maxReplicas × 8) + migrate + admin ≤ DB_CONN_BUDGET (default 180)`. If it fails, a pooler (§8.1 of 01) is required.
- `GOMAXPROCS` follows the CPU limit (Go runtime cgroup awareness).
- Node pools: api on compute-optimized nodes. Worker image and document queues on a separate pool so CPU-bound extraction never starves streaming.

## 10. Security & abuse

**NetworkPolicies:**
- Default deny ingress and egress per namespace.
- Allowed egress, all by FQDN/CIDR via egress gateway or Cilium FQDN policy:
  - api/worker → PG, Redis, object storage, the secret manager
  - AI upstream hosts (`openrouter.ai`, `router.huggingface.co`, any `HF_ENDPOINT_URLS` hosts), payment gateway hosts, SMS and email vendors, FCM, Play Integrity, Pyroscope, OTLP collector
- **Agent `url_fetch` / `web_search` egress goes only through the egress proxy pool** (`EGRESS_PROXY_URL`, 01 §9.2 API7). Worker pods cannot reach the internet directly.

**Secrets:**
- External Secrets Operator syncs from the secret manager into Kubernetes Secrets mounted as files (not env). The app reads `*_SECRET_REF` paths.
- Rotation is picked up by app hot reload (internal/app §10).

**Supply chain** (01 §9.5): digests pinned, cosign verify at admission, Renovate weekly, distroless nonroot.

**Supabase checklist (if used, 01 §8.9):** Data API exposed schemas exclude `app`. Direct or session-mode connection string for api/worker. Dedicated roles from migrations.

## 11. Config — environments

| Env | Purpose | Providers | Payments | Notes |
|-----|---------|-----------|----------|-------|
| `local` | `compose.local.yaml` | fakeprovider | sandbox stubs | SMS/email sinks, MinIO |
| `dev` | Shared integration | fakeprovider + 1 real Lite model (low budget) | sandbox | Auto-deploy on main |
| `staging` | Prod-like | real providers (low daily budget), fakeprovider for load | gateway sandboxes | Nightly k6, chaos |
| `loadtest` | Isolated, ephemeral | **fakeprovider only** (validated) | stubs | Spun up for spike/soak |
| `prod` | Production | real | live | Canary + approvals |

**Required per-environment secret refs:**
- `DB_DSN`, `DB_MIGRATOR_DSN`, `DB_REPLICA_DSN`, `REDIS_URL`
- `S3_CREDS`, `CDN_SIGNING_KEY`, `JWT_KEYS`, `OTP_PEPPER`, `CURSOR_KEYS`
- `OPENROUTER_API_KEYS`, `PAY_*`, `SMS_*`, `EMAIL_*`, `FCM_SA`, `PLAY_INTEGRITY_SA`, `ADMIN_OIDC_SECRET`

**Infra dependency:** an `infra/` IaC module (out of scope) provides the managed services, buckets with lifecycle rules (storage/SPEC §3), CDN with an edge token validator, the WAF, and DNS.

## 12. Observability

- `ServiceMonitor` for `:9091/metrics` (`OPS_ADDR`).
- Pyroscope SDK push (app-side).
- OTLP to a collector DaemonSet.
- Grafana dashboards are provisioned as code (`deploy/dashboards/*.json`, linked from 01 §12).
- Alertmanager routes P1 (ledger drift, payment success drop, spend guard, SLO fast-burn) to on-call.

## 13. Tests & acceptance checklist

- [ ] `helm lint` + `kubeconform` on all values files in CI.
- [ ] Image runs as UID 65532 with a read-only rootfs (`docker run --read-only` smoke) and is < 40 MB compressed.
- [ ] Kill-pod drill in staging: SIGTERM → readiness drops in < 2 s, SSE clients reattach elsewhere, pod exits < 120 s, zero settlement loss.
- [ ] LB test: an SSE stream idle with heartbeats survives 10 min. A stream with heartbeats disabled is cut at no less than 300 s.
- [ ] NetworkPolicy test: a worker pod cannot reach `example.com` directly but can through the egress proxy. An api pod cannot reach the metadata IP.
- [ ] Canary analysis is verified by an injected-failure release that is auto-rolled back.
- [ ] The migrate hook failing blocks rollout (test with an intentionally broken migration in a dev namespace).
- [ ] The connection budget check fails CI when maxReplicas would exceed `DB_CONN_BUDGET`.

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- Edge WAF: managed rules, bot management, 600 req/min per IP hard cap, country allowlist for /v1/auth/*, query-param stripping on cached GETs; the OPS listener is never routed through the LB. Canonical matrix row: 03 §3; bounds: 03 §7.


## Device-only images (overrides earlier sections)

Redis memory must be sized for the image buffers (≤8 MB × concurrent undelivered images; alarm at 70%). CDN signing for images is removed.
