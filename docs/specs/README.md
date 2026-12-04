# Tthoron AI — Specification Set

> Status: **Draft v0.1** · 2026-11-25 · "Tthoron AI" is a working name taken from the repo folder. Replace it once the brand is final.

A unified AI workspace. One account, one BDT wallet, many models (GPT, Claude, Gemini, open-source). It covers chat, text and code generation, image generation, document analysis, and custom agents.

## Documents

| # | Document | Owns (source of truth for…) |
|---|----------|-----------------------------|
| 00 | [Product spec](00-product-spec.md) | Business rules, plans, credit economics, payments, fair-use policy, phases, KPIs |
| 01 | [Backend spec](01-backend-spec.md) | Go (Gin) and PostgreSQL architecture, API contract, data model, concurrency, DB performance, security, anti-abuse |
| 02 | [Mobile app spec](02-mobile-app-spec.md) | Kotlin and Jetpack Compose app, screens, UX states, performance, security |
| 03 | [Abuse hardening](03-abuse-hardening.md) | Endpoint-by-endpoint abuse matrix, abuse scoring, spend guards, kill switches, unbounded-resource checklist, abuse release gate. **Wins over any conflicting limit in 01 or the folder specs.** |
| 04 | [Mobile UI spec](04-mobile-ui-spec.md) | ChatGPT-inspired visual and interaction system: light/dark tokens, typography, icons, components, navigation, screen layouts. **Supersedes 02 §3 and wins over 02 on look, layout and components.** |

**Precedence:** 00 Product > 01 Backend / 02 App. If 01 and 02 disagree on the API, **01 §6 wins**. Once `api/openapi.yaml` exists, it becomes the canonical contract and 01 §6 becomes its summary.

## Implementation specs (per folder)

The specs above cover the **what and why**. Each implementation folder has its own `SPEC.md` covering the **how**:

| Side | Index | Count |
|------|-------|-------|
| Backend | [`backend/README.md`](../../backend/README.md): module map, import DAG, cross-module Go signatures, tx and job conventions | 34 specs |
| Android | [`android/README.md`](../../android/README.md): module map, dependency rules, shared Kotlin contracts | 33 specs |
| Contract | [`api/SPEC.md`](../../api/SPEC.md): OpenAPI and codegen | 1 spec |

## Conventions

- **MUST / SHOULD / MAY** follow RFC 2119.
- **IDs:** `PRD-*` (product), `BE-*` (backend), `APP-*` (app). Backlog items are `BE-###` / `APP-###`.
- **Priority:** P0 = launch blocker · P1 = needed at or soon after launch · P2 = later.
- **Phases:** 0 Foundation → 1 Core launch → 2 Creation suite → 3 Teams & scale. See 00 §11.
- Figures marked *(illustrative)* are placeholders. A cost model or a measurement must confirm them before launch.

## Proposed monorepo layout

```
tthoron-ai/
├── api/openapi.yaml          # contract shared by backend + app (codegen both sides)
├── backend/                  # Go module (see 01 §2.5)
├── android/                  # Gradle project (see 02 §12)
├── docs/specs/               # this folder
└── .github/workflows/        # CI for both
```

## Pending inputs

| Input | Affects | Status |
|-------|---------|--------|
| Wireframes | 02 §7 (screen layouts) | Awaiting. Wireframes decide **layout**. This spec decides **tokens, behaviors, states, constraints**. |
| Final brand name, logo and brand color | 00, 04 §2.1 | Open (D-07) |
| Google Play billing decision | 00 §7, 01 BE-PAY, 02 §19 | **Critical** (D-01) |
