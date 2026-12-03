# platform/observability — Implementation Spec

> Folder: `backend/internal/platform/observability/` · Parent: 01 §9.4, §12, §13 · Backlog: BE-006 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- The process-wide logger: slog JSON, with context fields, redaction, and sampling.
- The Prometheus registry and metric helpers, including naming and cardinality rules.
- Runtime metrics export, plus the `RuntimeSampler` that `guard`'s shedder reads.
- OTel tracing setup: providers, samplers, propagation, and the `ProviderSpan` helper for TTFT.
- Pyroscope continuous profiling, and the pprof handlers mounted on the ops listener.
- The weekly PGO pipeline definition.

**Does NOT own:**
- Dashboards and alert files: authored here (§12), shipped by `deploy/`.
- The access-log middleware (`httpx` calls the logger from here).
- Module-specific metric definitions (each module's `infra/metrics.go`, using the helpers here).

## 2. Files to create

```
observability/
├── init.go          # Init(ctx, cfg, binary string) (*Obs, shutdown func(context.Context) error)
├── log.go           # NewLogger: handler chain ctx → redact → sample → slog.JSONHandler(stdout)
├── log_ctx.go       # WithAttrs(ctx, ...slog.Attr) ctx; Logger(ctx) *slog.Logger; uid pseudonymization
├── redact.go        # key denylist, Redacted type, ReplaceAttr
├── sample.go        # deterministic success-sampling handler (by request_id hash)
├── metrics.go       # Registry wrapper; Counter/Gauge/Histogram helpers with name+label validation; bucket presets
├── runtime.go       # Go runtime collector config; RuntimeSampler (sched p99 delta, heap/GOMEMLIMIT)
├── tracing.go       # TracerProvider (OTLP), route-class sampler, propagators, resource
├── provider_span.go # ProviderSpan helper (gen_ai.* attrs, first_token event)
├── profiling.go     # Pyroscope start/stop; mutex/block rates; label helpers
├── pprof.go         # Mount(mux *http.ServeMux) on the ops listener only
└── pgo/
    ├── README.md            # runbook
    └── fetch_profiles.sh    # profilecli merge → default.pgo (used by CI workflow)
```

## 3. Domain model

```go
type Obs struct{ Log *slog.Logger; Metrics *Registry; Tracer trace.TracerProvider; Runtime *RuntimeSampler }
type Registry struct{ reg *prometheus.Registry }   // exposed at /metrics on the ops listener
type Buckets []float64
var (
    LatencyBuckets = Buckets{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10}
    TTFTBuckets    = Buckets{.1, .25, .5, .75, 1, 1.5, 2, 3, 5, 8, 13, 20}
    SizeBuckets    = Buckets{256, 1 << 10, 4 << 10, 16 << 10, 64 << 10, 256 << 10, 1 << 20}
)
```

**Metric naming rules**, enforced by the helpers (panic at registration):
- `snake_case`, with an area prefix from the set {`http_`, `sse_`, `guard_`, `db_`, `redis_`, `queue_`, `gen_`, `provider_`, `credits_`, `ledger_`, `payment_`, `moderation_`, `doc_`, `image_`, `agent_`, `auth_`, `notify_`, `usage_`}. There is no global prefix, matching the names in 01 §12.
- Unit suffix: `_seconds`, `_bytes`, `_total` (counters), `_ratio`, or a bare unitless gauge.
- **Labels** must come from an allowlist: `route, method, code_class, code, class, result, provider, model, op, queue, kind, status, reason, gateway, pool, priority, mode, table, label, signal, topic, client, cmd, dir, listener, sqlstate, target, lane_count`.
- `user_id`, `workspace_id`, `ip`, `request_id`, and other high-cardinality values are **forbidden** as labels.

## 4. Ports & contracts

```go
func Init(ctx context.Context, cfg Config, binary string) (*Obs, func(context.Context) error, error)
func Logger(ctx context.Context) *slog.Logger
func WithAttrs(ctx context.Context, attrs ...slog.Attr) context.Context
func PseudoUID(uid uuid.UUID) string                         // HMAC-SHA256(uid, LOG_UID_KEY)[:12] hex
func (r *Registry) Counter(name, help string, labels ...string) *prometheus.CounterVec
func (r *Registry) Gauge(name, help string, labels ...string) *prometheus.GaugeVec
func (r *Registry) Histogram(name, help string, b Buckets, labels ...string) *prometheus.HistogramVec
func (r *Registry) Handler() http.Handler
type RuntimeSampler struct{ /* … */ }
func (s *RuntimeSampler) SchedLatencyP99() time.Duration     // delta-histogram p99 over the last sample window; used by guard
func (s *RuntimeSampler) HeapToLimitRatio() float64          // /memory/classes/heap/objects:bytes ÷ /gc/gomemlimit:bytes
// Provider TTFT instrumentation (used by gateway adapters)
func StartProviderSpan(ctx context.Context, provider, model, op string) (context.Context, *ProviderSpan)
func (p *ProviderSpan) FirstToken()                          // records event + gen_ttft_seconds{provider,model}
func (p *ProviderSpan) Usage(in, cachedIn, out, reasoning int)
func (p *ProviderSpan) End(err error)
func Mount(mux *http.ServeMux)                               // pprof handlers; ops listener ONLY
func ProfileLabels(ctx context.Context, kv ...string) context.Context // pprof.WithLabels + SetGoroutineLabels for pools/gen
```

## 5. Use-cases

### 5.1 Logging

- **Handler chain:** `ctxHandler → redactHandler → sampleHandler → slog.NewJSONHandler(os.Stdout, {Level, AddSource: false})`.
- `ctxHandler` adds, from ctx:
  - `request_id`, `trace_id`, `span_id`
  - `uid` (pseudonymous via `PseudoUID`, never the raw UUID)
  - `route`, `job_id`, `kind`
- **Static attributes:** `svc` (`tthoron-api`/`tthoron-worker`), `env`, `ver` (git SHA), `instance`.
- `redactHandler` (`ReplaceAttr`):
  - Keys matching (case-insensitive) `authorization|token|refresh|password|otp|otp_code|secret|api_key|cookie|phone|email|prompt|content|message|text|body`. `code` is deliberately absent: it carries the apperr code in access logs, and OTP values must be logged as `otp_code`, never `code`. → value `"[redacted]"`.
  - Values of type `Redacted` print `"[redacted]"`.
  - Logging `[]byte` or `string` longer than 512 bytes is truncated with a marker.
  - This backs the rule "**no prompt or response content, OTPs, tokens**" (01 §12).
- `sampleHandler`:
  - Records at `Info` level flagged `access=true` are kept when `fnv32(request_id) % 100 < LOG_SAMPLE_SUCCESS×100`.
  - `Warn` and above are always kept.
  - Deterministic sampling keeps all lines of one request together.
- **Static analysis:** `forbidigo` patterns ban `slog.*("…", "prompt", …)`-style keys and `fmt.Print*` in non-test code.

### 5.2 Metrics

- One `prometheus.Registry` per process (the allowed global per BE-STD-02 lives in `Obs`, injected).
- Registered collectors: `collectors.NewGoCollector(WithGoCollectorRuntimeMetrics(...))` restricted to:
  - `/sched/latencies:seconds`, `/sched/goroutines:goroutines`
  - `/gc/pauses:seconds`, `/gc/gomemlimit:bytes`, `/gc/heap/goal:bytes`
  - `/memory/classes/heap/objects:bytes`, `/memory/classes/total:bytes`
  - `/cpu/classes/gc/total:cpu-seconds`

  Plus `collectors.NewProcessCollector`.
- **Exemplars:** latency histograms attach `trace_id` when the span is sampled (`ObserveWithExemplar`).
- Optional native histograms (`METRICS_NATIVE_HISTOGRAMS=true` sets the bucket factor to 1.1, alongside classic buckets).
- `RuntimeSampler`:
  - Owns `[]metrics.Sample` (reused) and reads every 250 ms when asked by `guard`'s loop.
  - Computes the p99 from the **delta** of the `/sched/latencies` histogram between reads. Zero allocations after init.

### 5.3 Tracing

- **TracerProvider:**
  - OTLP exporter (gRPC; HTTP fallback) to `OTEL_EXPORTER_OTLP_ENDPOINT`.
  - `BatchSpanProcessor`: queue 4096, batch 512, timeout 5 s, drop on full (never block requests).
  - Resource: `service.name`, `service.version`, `deployment.environment`, `service.instance.id`.
- **Sampler** (head), `ParentBased(routeClassSampler)`:
  - Always sample when the span attribute `rate_class ∈ OTEL_TRACES_ALWAYS_CLASSES` (`gen,pay,auth,auth-otp,webhook`) and for jobs of kinds `payment.*`, `settle.retry`, `subscription.renew`.
  - Otherwise `TraceIDRatioBased(OTEL_TRACES_RATIO)` (0.2).
  - The **OTel Collector** applies **tail sampling** (config shipped by `deploy/`): keep 100% errors, 100% of spans slower than the route-class SLO (01 §13), and 5% of the rest.
- **Propagation:**
  - W3C `tracecontext` + `baggage` inbound and internal.
  - **No propagation headers on third-party egress** (providers, payment gateways, SMS): `otelhttp.NewTransport(base, otelhttp.WithPropagators(propagation.NewCompositeTextMapPropagator()))` (empty).
- **Instrumentation sources:**
  - `otelgin` (via httpx): span name `METHOD /route/template`.
  - GORM tracing plugin with `WithoutQueryVariables()` (via db).
  - `redisotel` (via redis).
  - The River job wrapper (via queue).
  - `otelhttp` transports (gateway, payment, messaging).
- **`ProviderSpan`** follows OTel GenAI semantic conventions:
  - Attributes: `gen_ai.system=<provider>`, `gen_ai.request.model`, `gen_ai.operation.name=chat|image|embed`, `gen_ai.usage.input_tokens`, `gen_ai.usage.output_tokens`, `tthoron.cached_input_tokens`, `tthoron.reasoning_tokens`.
  - `FirstToken()` adds the event `first_token` and observes `gen_ttft_seconds{provider,model}` (`TTFTBuckets`).
  - `End(err)` sets the span status and observes `provider_request_duration_seconds{provider,model,op,result}`.
  - Prompts and outputs are **never** recorded as span attributes or events.

### 5.4 Continuous profiling (Pyroscope)

- `pyroscope.Start(pyroscope.Config{…})`:
  - `ApplicationName`: `tthoron.api` or `tthoron.worker`.
  - `ServerAddress`: `PYROSCOPE_URL`, with basic auth or a tenant ID from the secret manager.
  - `Tags`: `env`, `version`, `instance`.
  - `ProfileTypes`: CPU, AllocObjects, AllocSpace, InuseObjects, InuseSpace, Goroutines, MutexCount, MutexDuration, BlockCount, BlockDuration.
- `runtime.SetMutexProfileFraction(PYROSCOPE_MUTEX_FRACTION)` (5) and `runtime.SetBlockProfileRate(PYROSCOPE_BLOCK_RATE_NS)` (1,000,000 ns, i.e. one sample per 1 ms blocked). These are low overhead (01 §12).
- **Labels:** `ProfileLabels(ctx, "pool", name)` / `("route_class", class)` / `("kind", jobKind)` is applied at **goroutine boundaries only**: generation goroutines, pool workers, and River jobs. It is not applied per HTTP request, to avoid allocations on the hot path.
- If Pyroscope is unreachable, the agent buffers or drops. It never affects request latency. Disable with `PYROSCOPE_ENABLED=false`.

### 5.5 pprof

`Mount(mux)` registers the `net/http/pprof` handlers (`/debug/pprof/`, `cmdline`, `profile`, `symbol`, `trace`) **on the ops mux only**. They are never on `http.DefaultServeMux`, which `httpx` never serves. There is a test for this.

### 5.6 PGO pipeline (weekly)

1. Weekly CI workflow (owned by `deploy/`, runbook in `pgo/README.md`). Run `fetch_profiles.sh`:
   ```
   profilecli query merge --url=$PYROSCOPE_URL \
     --profile-type=process_cpu:cpu:nanoseconds:cpu:nanoseconds \
     --query='{service_name="tthoron.api",env="prod"}' --from=now-7d --to=now \
     --output=pprof=backend/cmd/api/default.pgo
   ```
   Repeat for `cmd/worker`.
2. Sanity checks: profile ≥ 10 min of CPU samples, size ≤ 20 MB, and `go build -pgo=auto ./cmd/...` succeeds.
3. Run `go test -bench` on the hot-path benchmarks (httpx chain, guard admit, SSE encode, credit settle) with the old and new profiles, plus `benchstat`. Open a PR containing `default.pgo` and the benchstat table. A human merges it.
4. Release builds use `-pgo=auto` (the default since Go 1.21), which picks up `default.pgo` in each main package.

## 6. Transport

The ops listener (`OPS_ADDR`, mounted by `httpx/ops.go`) serves `GET /metrics` (`Registry.Handler()`, with OpenMetrics negotiation for exemplars) and `/debug/pprof/*`. Nothing here is exposed publicly.

## 7. Persistence

N/A. Telemetry backends (Prometheus or Mimir, Tempo or Jaeger, Loki, Pyroscope) are deployed by `deploy/`.

**Retention:**
- Logs: 30 days. Logs contain IPs, a security need noted in the 01 §16 compliance checklist.
- Traces: 7 days.
- Metrics: 13 months (downsampled).
- Profiles: 30 days.

## 8. Jobs

N/A. PGO runs in CI (§5.6), not River.

## 9. Concurrency & performance

- Logging: a sampled-out access line costs < 300 ns and 0 allocations (`Enabled` short-circuit plus a precomputed hash). JSON encoding uses slog's handler with a pooled buffer.
- Metrics: vectors are cached per label set with `WithLabelValues` handles. Hot paths pre-resolve handles at construction (e.g. per-route histograms in httpx). No `With(prometheus.Labels{…})` maps in hot loops.
- Tracing: the batch processor drops rather than blocks. Each sampled-out span costs about the same as a non-recording span.
- Profiling overhead budget ≤ 2–3% CPU (measured in staging k6 runs, profiling on vs. off).

## 10. Security & abuse

- Redaction (§5.1). Pseudonymous `uid` (`LOG_UID_KEY` is secret, rotated yearly; old logs stay unlinkable). IPs only in access logs with a 30-day retention.
- pprof and metrics are only on the cluster-internal ops listener. Network policy allows only the Prometheus and collector namespaces.
- **Cardinality guard:** label allowlist (§3). The `route` label always uses the template (never the raw path) to stop unbounded series from scanned URLs (BE-AB-13).
- Telemetry exporters use TLS and per-tenant credentials from the secret manager.

## 11. Config

| Key | Default |
|-----|---------|
| `LOG_LEVEL` | `info` |
| `LOG_SAMPLE_SUCCESS` | `0.1` |
| `LOG_UID_KEY_SECRET_REF` | — |
| `METRICS_NATIVE_HISTOGRAMS` | `false` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | — |
| `OTEL_TRACES_RATIO` | `0.2` |
| `OTEL_TRACES_ALWAYS_CLASSES` | `gen,pay,auth,auth-otp,webhook` |
| `PYROSCOPE_ENABLED` / `PYROSCOPE_URL` | `true` / — |
| `PYROSCOPE_MUTEX_FRACTION` / `PYROSCOPE_BLOCK_RATE_NS` | `5` / `1000000` |

## 12. Observability

Assets authored here and shipped by `deploy/observability/`:

- **Dashboards (01 §12):** API golden signals, streaming (TTFT, gateway overhead, SSE clients and drops), providers (latency, errors, cost), DB (pool, tx, replica lag), credits and payments, abuse and moderation, Go runtime (scheduler latency, GC, heap vs. limit, goroutines), queues.
- **Alert rules** (SLO burn rates on 2 h/6 h windows, 01 §13):
  - Non-AI p95 > 50 ms.
  - `gen_gateway_overhead_seconds` p95 > 40 ms.
  - `ledger_drift_mc != 0`.
  - `payment_success_ratio` drop.
  - Spend guard at 80%.
  - Replica lag > 2 s.
  - Pool saturation > 0.8.
  - `go_goroutines` > 3× baseline per active stream.
  - `queue_lag_seconds` thresholds.
- **Self-metrics:** `otel_exporter_dropped_spans_total`, `pyroscope_upload_errors_total`, `log_redactions_total{key}`.

## 13. Tests & acceptance checklist

- [ ] Redaction golden test: each denylisted key and the `Redacted` type produce `"[redacted]"`. Long values are truncated. A full request through httpx with a prompt body leaves **no prompt text** in the captured log output.
- [ ] Sampling is deterministic per `request_id` (all lines kept or dropped together). Warn and error are never dropped.
- [ ] Metric helpers panic on bad names, missing unit suffixes, and labels outside the allowlist (table test).
- [ ] `RuntimeSampler`: a synthetic scheduler-pressure test (many busy goroutines) raises `SchedLatencyP99`. 0 allocs/op after warm-up.
- [ ] Sampler: `gen` and `pay` routes always sampled. `read` sampled at about 20% ±3% over 10k spans. Child spans follow the parent.
- [ ] Egress to a provider test server carries **no** `traceparent` header. Internal egress does.
- [ ] `ProviderSpan`: `FirstToken` emits the event and the TTFT histogram observation. Usage attributes are set. No content attributes exist (attribute-key scan).
- [ ] pprof reachable on the ops listener, 404 on the public and admin listeners.
- [ ] `fetch_profiles.sh` dry-run against a fixture pprof yields a valid `default.pgo`. `go build -pgo=auto` uses it (`go version -m` shows `-pgo`).
- [ ] Shutdown flushes spans and stops Pyroscope within 5 s. `goleak` clean.
