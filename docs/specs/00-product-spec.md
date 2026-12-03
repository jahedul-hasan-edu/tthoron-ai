# 00 · Product Specification — Tthoron AI

> Status: **Draft v0.1** · 2026-11-25 · Companion specs: [01 Backend](01-backend-spec.md) · [02 Mobile App](02-mobile-app-spec.md)

---

## 1. Product in one paragraph

Tthoron AI is a premium AI workspace for users in Bangladesh first. One account and one BDT wallet give access to many models. **We build and host no models.**
- Membership has three tiers: **Bronze** (text), **Silver** (text + image), and **Gold** (text + image + video) (§5).
- **Silver and Gold** reach premium models (GPT, Claude, Gemini and others) through **OpenRouter**.
- **Bronze** is the entry tier. It runs **open-source models via Hugging Face Inference** on our HF account, and wallet top-ups unlock pay-as-you-go premium text models. Users chat, write, code, generate images (Silver+) and video (Gold), analyse documents, and build custom agents. They pay through bKash, Nagad, or cards, and credit usage is transparent: **the cost is shown before it is spent**.

## 2. Goals and non-goals

| ID | Goal | Measured by |
|----|------|-------------|
| PRD-G1 | One workspace for many providers. Switch model mid-thread without losing context. | % threads using ≥2 models |
| PRD-G2 | Predictable cost: estimate before send, exact cost after | Support tickets about billing < 1% of payers |
| PRD-G3 | Local payments in BDT with high success | Payment success ≥ 92% per gateway |
| PRD-G4 | Abuse-resistant economics: no request can drive a wallet negative, and every model keeps a positive margin | Margin floor alerts = 0 unresolved > 24 h |
| PRD-G5 | Original, premium, accessible UX in English and Bangla | WCAG 2.2 AA; store rating ≥ 4.5 |
| PRD-G6 | Low latency: the platform adds < 40 ms (p95) to provider time-to-first-token | Gateway overhead metric |

**Non-goals for v1:** iOS app, web client (Phase 3), voice mode, code execution sandbox, fine-tuning, a public developer API, and **training on user data (never)**.

## 3. Users and personas

**Launch scope:** 6 customer categories, 18 subcategories, and their initial domains (source of truth: the Tthoron AI Notion page). Featured agents (PRD-F21), Write presets (PRD-F03), and onboarding interest picks map onto these domains.

| Customer category | Subcategory | Initial domains |
|---|---|---|
| **1. Students** | School students | Study help, topic explanations, homework guidance |
| | College / HSC students | Subject learning, exam preparation, notes and summaries |
| | University students | Research assistance, assignment support, presentations |
| **2. Job seekers** | Government job candidates | BCS preparation, general knowledge, exam practice |
| | Private job candidates | CV/resume, cover letters, interview preparation |
| | Freelancers / remote job seekers | Proposals, client communication, portfolio writing |
| **3. Content creators** | Social media creators | Facebook posts, captions, content ideas |
| | YouTube creators | Video scripts, titles, descriptions, thumbnails |
| | Short-video creators | Reels/TikTok scripts, hooks, story ideas |
| **4. Small business owners** | Online sellers | Product descriptions, marketing copy, customer replies |
| | Retail / shop owners | Promotions, product information, business communication |
| | Restaurants / food businesses | Menu descriptions, promotional content, social media posts |
| **5. Language learners** | English learners | Grammar, vocabulary, writing correction |
| | IELTS candidates | Speaking practice, writing feedback, vocabulary |
| | Other language learners | Translation, conversation practice, basic learning |
| **6. Health & wellness** | General health information seekers | General health education, medical term explanations, health FAQs |
| | Patients & caregivers | Understanding medical reports, preparing questions for doctors, care instructions in plain language |
| | Fitness & nutrition seekers | Healthy meal ideas, nutrition education, beginner fitness guidance |

**Health & wellness guardrails (P0).** Health answers are **general education, never diagnosis, prescription, or dosing advice**. Every health-domain reply carries a "not medical advice — consult a qualified doctor" notice. Emergency signals (chest pain, suicidal intent, overdose, and similar) get a fixed response with Bangladesh emergency numbers (999) instead of model output. Medical-report uploads follow the document data controls (§8) and are never used for anything but the user's own request.

## 4. Capabilities (itemized)

| ID | Capability | Priority | Phase |
|----|-----------|----------|-------|
| **Core workspace** ||||
| PRD-F01 | Multi-provider chat with token streaming | P0 | 1 |
| PRD-F02 | **Model Lens**: pick a model per message, switch mid-thread with context carried over | P0 | 1 |
| PRD-F03 | **Write mode**: text generation presets (email, post, summary, rewrite, translate EN↔BN) | P0 | 1 |
| PRD-F04 | **Code mode**: code-tuned prompting, syntax highlighting, copy, full-screen code view | P0 | 1 |
| PRD-F05 | Threads: history, search, pin, rename, delete with undo | P0 | 1 |
| PRD-F06 | Regenerate or "ask another model" as **branches** (knots) | P1 | 1 |
| PRD-F07 | Vision input: ask about a photo or screenshot | P1 | 1 |
| PRD-F08 | **Weave**: the same prompt to 2–3 models side by side, keep the best | P1 | 2 |
| PRD-F09 | **Auto lens**: the platform picks the cheapest capable model | P2 | 2 |
| **Creation** ||||
| PRD-F10 | Image generation: text→image, aspect ratios, style presets, variations | P0 | 2 |
| PRD-F12 | Video generation: text→video and image→video, short clips, async job with progress (**Gold only**) | P1 | 2 |
| PRD-F11 | Document analysis: PDF, DOCX, TXT, MD, CSV. Q&A with page citations, summaries | P0 | 2 |
| **Agents** ||||
| PRD-F20 | Custom agent builder: identity, instructions, model, knowledge files, tools, starters | P0 | 2 |
| PRD-F21 | Featured agents curated by the platform | P1 | 2 |
| PRD-F22 | Share agents to a workspace or a public gallery (reviewed) | P2 | 3 |
| **Commerce** ||||
| PRD-F30 | Plans and subscriptions (§5) | P0 | 1 |
| PRD-F31 | Credit wallet: grants, holds, expiry, ledger (§6) | P0 | 1 |
| PRD-F32 | BDT payments through bKash, Nagad, and SSLCommerz (cards and other methods) (§7) | P0 | 1 |
| PRD-F33 | Invoices and receipts with VAT breakdown | P1 | 1 |
| PRD-F34 | Usage dashboard by day, model, and mode | P0 (summary) / P1 (charts) | 1 |
| PRD-F35 | Promo codes and referrals | P2 | 2 |
| **Teams** ||||
| PRD-F40 | Team workspaces: pooled credits, roles, invites, member caps | P1 | 3 |
| PRD-F41 | Bring-your-own-key (BYOK) for business | P2 | 3 |
| **Trust and platform** ||||
| PRD-F50 | Moderation, strike system, in-app content reporting | P0 | 1 |
| PRD-F51 | Data controls: history retention, export, in-app account deletion | P0 | 1 |
| PRD-F52 | Sessions and devices management, sign out everywhere | P0 | 1 |
| PRD-F53 | Biometric app lock | P1 | 1 |
| PRD-F60 | English and Bangla UI (bn-BD) | P0 | 1 |
| PRD-F61 | Push notifications (job done, low credits, renewal, security) | P1 | 2 |
| PRD-F62 | Remote config: feature flags, force update, maintenance mode | P0 | 1 |
| PRD-F63 | Admin API: users, credits, catalog, pricing, refunds, abuse queue, audit | P0 | 1 |

**Differentiators to protect:** Weave, the Cost Halo (cost before you send), Bangla-quality badges on models (from an internal eval set), and local payments.

## 5. Membership tiers and entitlements *(illustrative; prices are VAT-inclusive)*

The feature matrix is fixed by the Notion source of truth:

| Feature | **Bronze** | **Silver** | **Gold** |
|---|---|---|---|
| Text generation | ✓ | ✓ | ✓ |
| Image generation | ✗ | ✓ | ✓ |
| Video generation | ✗ | ✗ | ✓ |

**Minimum wallet purchase: ৳5.**

Limits per tier *(illustrative; tune from data)*:

| | **Bronze** | **Silver** | **Gold** | **Team** (Phase 3, Gold features) |
|---|---|---|---|---|
| Price | ৳0 (pay-as-you-go wallet) | ৳449 / month | ৳1,449 / month | ৳1,199 / seat / month (min. 3) |
| Credits | 40 / day free allowance (resets 00:00 Asia/Dhaka, no rollover) + wallet top-ups | 5,000 / month | 18,000 / month | 14,000 / seat / month, pooled |
| Models (upstream) | Open-source via **Hugging Face** (Lite); Standard via **OpenRouter** when the wallet has top-up credits (D-11) | Premium via **OpenRouter**: Lite + Standard | Premium via **OpenRouter**: Lite + Standard + Frontier | All (OpenRouter) |
| Concurrent generations | 1 | 2 | 4 | 4 per seat |
| Requests / minute (generation) | 6 | 20 | 40 | 40 per seat |
| Max input per message | 8k tokens | 32k | 128k (model limit applies) | 128k |
| Image generation | ✗ | ✓ standard quality | ✓ incl. HD | ✓ incl. HD |
| Video generation | ✗ | ✗ | ✓ (short clips, daily cap) | ✓ |
| Documents | 2 / day · 10 MB · 30 pages | 20 MB · 150 pages | 50 MB · 500 pages | 50 MB · 500 pages |
| Custom agents | 1 (Lite models) | 5 | 25 | 100 shared |
| Weave (compare) | — | 2 models | 3 models | 3 models |
| Active devices | 2 | 2 | 3 | 3 / seat |
| History retention | 90 days | Unlimited | Unlimited | Unlimited + admin policy |

**Model tiers.** The catalog assigns each model a tier, so no code change is needed:
- **Lite**: fast, low-cost models (small or "mini/flash/haiku"-class models, small open-source models).
- **Standard**: mainstream flagship models.
- **Frontier**: top reasoning and largest models.

**Wallet top-ups.** Valid for 12 months and available on every tier. **Minimum purchase ৳5**; any whole-taka amount ≥ ৳5 is accepted (custom amount), at the base rate of 10 credits per ৳1. Suggested packs *(illustrative)* carry a bonus:

| Pack | ৳5 (min.) | ৳100 | ৳300 | ৳500 | ৳1,000 |
|------|------|------|------|------|--------|
| Credits | 50 | 1,000 | 3,150 | 5,400 | 11,200 |

> Small top-ups: SSLCommerz and MFS fees have fixed or minimum components, so the payment fee on a ৳5 top-up can exceed the margin. The checkout shows the gateway fee where one applies; the pricing guard (§6.6) tracks margin **per top-up size band**, and the per-day `pay` limits (01 §rate limits) cap micro-payment abuse.

> Decision D-11 (resolved): on Bronze, a positive top-up balance unlocks the Standard text tier (pay-as-you-go), never Frontier, image, or video.

## 6. Credit economics

### 6.1 Unit
- **1 credit = 1,000 millicredits (mc).** All storage and arithmetic use integer `mc`. Floats are never used for money or credits.
- Retail reference: **1 credit ≈ ৳0.10** *(illustrative)*.
- Money is stored as integer **poisha** (৳1 = 100 poisha).

### 6.2 Pricing formula (per model, versioned)
```
charge_mc = ceil( in_tokens/1000        × in_rate_mc
                + cached_in_tokens/1000 × cached_in_rate_mc
                + out_tokens/1000       × out_rate_mc      # reasoning tokens bill as output
                + images × image_rate_mc
                + pages  × page_rate_mc
                + tool_calls × tool_rate_mc )
rate_mc = provider_cost_usd × fx_usd_bdt ÷ credit_value_bdt × 1000 × (1 + markup)
```
- `markup` is set so that **gross margin ≥ 45%** after every cost component below, measured at P90 usage.

**Cost components.** Every customer transaction and AI generation must account for:

| Cost component | Description | How it is captured |
|---|---|---|
| SSLCommerz fee | Payment gateway transaction fee (and bKash/Nagad equivalents) | Per payment, from the gateway settlement record |
| OpenRouter fee | Fee charged when buying OpenRouter credits | % of each OpenRouter credit purchase, amortised into `provider_cost_usd` |
| Currency exchange fee | BDT→USD conversion and bank charges | Spread + bank charges on each USD purchase, folded into `fx_usd_bdt` (effective rate, not mid-market) |
| Storage / VM cost | Database, storage, server and infrastructure | Monthly infra cost ÷ credits consumed, as a per-credit overhead |
| AI generation cost | Actual text, image and video generation charges | Per generation, from the upstream usage record |

```
Total cost = SSLCommerz fee + OpenRouter fee + currency exchange fee + storage/VM cost + AI generation cost
Profit     = Customer payment (net of VAT) − Total cost
```
The nightly margin job (§6.6) reports each component separately per model, per tier, and per day.
- Prices are versioned (`model_prices.effective_from`). A settlement always references the price version that was active **when the hold was created**. Price changes are never retroactive.

**Typical cost per action** *(illustrative)*:

| Action | Credits |
|--------|---------|
| Lite reply (~600 output tokens) | 1–2 |
| Standard reply | 6–15 |
| Frontier reply | 30–90 |
| Heavy reasoning reply | 50–300 |
| Image 1024² | 25–60 |
| Video clip (~5 s) | 300–1,500 |
| Document ingestion | 0.5 / page |

### 6.3 Holds (reserve → settle)
1. Before any paid operation, the platform **reserves** a hold: `estimated input + max_output_tokens × out_rate`.
2. If `available < full estimate`, the platform **lowers `max_output_tokens`** to fit the balance. If the result would be under 256 output tokens, the request is rejected with *insufficient credits*. This degrades gracefully instead of failing hard.
3. On completion, the platform captures the **actual** cost (≤ hold) and releases the rest. Any overage beyond the hold, caused by token-estimate error, is **absorbed by the platform**. Wallets never go negative.
4. Holds expire automatically (the sweeper releases them), so a crashed instance never locks a user's credits. The expiry is set by the caller: the model's maximum run duration + 5 minutes, defaulting to 15 minutes when unset.

### 6.4 Consumption order
Daily free allowance → plan credits (expire at period end) → promo credits → top-up credits (FIFO by expiry, 12-month validity).

### 6.5 What gets charged

| Situation | Charge |
|-----------|--------|
| Failure before the first token, or a moderation block before the provider call | **0** (hold released) |
| User cancels mid-stream | Input + output delivered up to cancel |
| Provider or platform error mid-stream | Input + output delivered. Auto-refunded in full if < 20 tokens were delivered. |
| Weave with N models | Sum of all lanes. The estimate is shown before send. |

### 6.6 FX and margin guard
- A `fx_rates` (USD→BDT) value is stored daily. A nightly job computes margin per model per day.
- Margin < 30% on any model → alert. Repricing requires **dual approval** in the admin console, is announced in-app, and is never retroactive.
- **Global spend guard**, with two budgets:
  - **OpenRouter (paid traffic):** a daily USD budget, plus credit-balance monitoring. At 80% the platform alerts. At 100%, paid traffic falls back to HF models where allowed.
  - **Hugging Face (Bronze traffic):** a monthly USD budget. At 100%, the Bronze tier shows a "busy" state.
  - **Bronze traffic never spills over to OpenRouter.**

### 6.7 Transparency (UX contract)
- A cost estimate (**Cost Halo**) appears before send.
- The exact cost is shown in each message's details.
- The full ledger is visible in Wallet.
- A low-credit nudge appears at ≤10% of plan credits.

## 7. Payments (BDT)

| Method | Gateway | Use | Phase |
|--------|---------|-----|-------|
| bKash | bKash Tokenized Checkout (agreement where available) | Top-ups, subscriptions | 1 (P0) |
| Cards, Rocket, other MFS, internet banking | SSLCommerz (alternatives: aamarPay, ShurjoPay) | Top-ups, subscriptions | 1 (P0) |
| Nagad | Nagad PGW | Top-ups, subscriptions | 1 (P1) |
| Google Play Billing | Play Billing Library + server verification | **Required if D-01 resolves that way** | 1 (conditional P0) |

- **Subscription model:** prepaid 30-day periods.
  - **Auto-renew only where the gateway supports tokenized recurring charges.** Otherwise the user gets renewal reminders at T-3d, T-1d, and T0, then a 3-day grace period, then a downgrade to Bronze. Top-up credits survive a downgrade.
  - **Upgrade** takes effect immediately and charges a prorated difference.
  - **Downgrade** takes effect at period end.
  - **Cancel** is one tap and takes effect at period end. No dark patterns.
- **Source of truth:** the gateway's server-to-server verification. Client redirects are only hints.
- **Refunds:** admin-initiated. Unused purchased credits are refunded pro-rata. Consumed credits are not refundable unless a platform fault occurred.
- **Invoices:** sequential per fiscal year, with a VAT line. The VAT treatment needs confirmation (D-04).

> ⚠️ **D-01 (critical).** Google Play generally requires Play Billing for in-app purchases of digital goods, including subscriptions and credits. Alternative billing programs exist only in specific countries. **Confirm the current policy for Bangladesh before building checkout.** The payment layer is adapter-based, so either outcome is supported. What changes is the gating, the UX, and the margin, because Play's service fee applies.

## 8. Trust, safety, and fair use

- **Strike ladder:** warning → 24 h restriction (Lite models only, no images) → 7-day restriction → suspension and review.
- **Zero tolerance:** child sexual abuse material, credible violent threats, and weapons of mass harm. These trigger an immediate block and preserved evidence, and are reported where the law requires (D-03).
- **Bronze-tier integrity:** free credits require a verified phone number and an integrity-passing device. One free grant per phone and per device.
- **No "unlimited" marketing.** Every plan has explicit caps (§5).
- **In-app reporting** on every AI output (text and images). Google Play's AI-generated content policy requires it.
- **Privacy:**
  - User content is never used for training.
  - Zero/limited data-retention options are used with providers where available.
  - Prompt content never appears in logs.

## 9. Non-functional requirements (cross-cutting)

| Area | Requirement |
|------|-------------|
| Latency | Non-AI API p95 < 50 ms (server time). Gateway TTFT overhead p95 < 40 ms. App cold start < 800 ms (mid-range device). |
| Availability | API 99.9% monthly. Generation success ≥ 99.5%, excluding upstream outages that are mitigated by fallback. |
| Scale (launch) | 50k MAU, 5k peak concurrent streams. Architecture must reach 10× without redesign. |
| Security | OWASP ASVS L2 (backend), OWASP MASVS L2 (app). Pentest before launch. |
| Accessibility | WCAG 2.2 AA, TalkBack, 200% font scale |
| Localization | en, bn-BD. BDT formatting with lakh grouping (৳1,00,000). Asia/Dhaka time. |
| Devices | Android 8.0+ (API 26). Smooth on 3 GB RAM devices. |
| Data | Encrypted in transit (TLS 1.2+, 1.3 preferred) and at rest. Account deletion completes in ≤ 30 days. |

## 10. Glossary

| Term | Meaning |
|------|---------|
| Workspace | Billing and ownership boundary. Every user has a personal one. Teams share one. |
| Thread | A conversation (internally `conversation`) |
| Lens | The selected model, plus its tier, capabilities, and cost |
| Mode | Chat · Write · Code · Image · Docs · Agent |
| Generation | One model execution (one reply, image job, or Weave lane) |
| Hold | Credits reserved before a generation, then captured or released |
| Grant | A bucket of credits with a source and an expiry |
| Ledger | Append-only record of every credit movement |
| Knot | A branch point (regenerate, edit, or "ask another model") |
| Weave | Side-by-side comparison of 2–3 models |
| Tier | Lite / Standard / Frontier model class used for plan gating and pricing |

## 11. Release plan (scope, not dates)

| Phase | Scope | Exit criteria |
|-------|-------|---------------|
| **0 Foundation** | Repos, CI, design system v0, OpenAPI skeleton, infra, fake provider | Hello-world stream end to end in staging |
| **1 Core launch** | Auth, chat/write/code across providers, Model Lens, vision, credits, plans, BDT payments, usage summary, moderation, data controls, admin API, en/bn | SLOs met under load test. Pentest fixed. Play internal → closed → production. |
| **2 Creation suite** | Image studio, document analysis, custom agents, Weave, push, invoices PDF, promos/referrals, prompt caching | Feature SLOs and margin positive per feature |
| **3 Teams and scale** | Team workspaces, pooled wallets, agent sharing/gallery, BYOK, share links, web client | — |

## 12. KPIs

- **Activation:** first AI reply within 10 minutes of signup (target ≥ 70%).
- **Retention:** D1 / D7 / D30.
- **Monetisation:** Bronze→Silver/Gold conversion (target 3–5% by month 3), ARPPU (BDT), gross margin per credit.
- **Quality:** TTFT p50/p95 per model, generation error rate, crash-free users ≥ 99.5%, ANR < 0.2%.
- **Payments:** success rate per gateway, time-to-credit after payment (p95 < 10 s).
- **Trust:** moderation block rate, reports per 1k messages, abuse-flagged accounts.

## 13. Risks and open decisions

| ID | Decision / risk | Owner | Recommendation |
|----|-----------------|-------|----------------|
| **D-01** | Play Billing vs. local gateways for in-app digital purchases | Product + legal | **Verify the Play policy for Bangladesh first.** Keep payment adapters pluggable. |
| D-02 | Upstream terms: OpenRouter and Hugging Face (resale/wrapping, availability for BD users), the upstream vendors' usage policies, and **open-model licenses** (e.g. the Llama and Gemma licenses for commercial use) | Legal | Review all of them and pass usage policies through to users. Keep a license register per Bronze model. |
| D-12 | Single-vendor dependency (OpenRouter for paid, HF for Bronze) | Eng | The `Provider` port allows adding a direct upstream later. Monitor upstream status. Paid can degrade to HF models, and maintenance mode is the last resort. |
| D-03 | Bangladesh data-protection law status and obligations (incl. reporting duties) | Legal | Engage counsel and design for consent, export, and deletion now |
| D-04 | VAT and tax treatment of digital services, and invoice format | Finance | Tax advisor. Prices shown VAT-inclusive. |
| D-05 | Hosting region (Singapore vs. Mumbai) | Eng | Measure RTT from major BD ISPs. Co-locate the API and DB. |
| D-06 | Minimum age / content rating | Product + legal | **Conflict:** the launch scope (§3) targets school and HSC students, many under 18. Either lower the minimum age (needs parental consent, a teen content profile, and a Play "Teacher Approved"/Families review) or limit the Students category to 18+ at launch. Decide before Phase 1. |
| D-07 | Final brand name and logo | Product | — |
| D-08 | Bronze-tier open-source lineup on Hugging Face | Eng | Validate with a Bangla and English eval. Candidates: an 8B-class Llama 3.x instruct, a 7B-class Qwen2.5/Qwen3 instruct, a small Gemma instruct, a multilingual e5/bge embedding model, a Llama Guard–class safety model, and FLUX.1-schnell for images. Start on HF Inference Providers and move hot models to dedicated Inference Endpoints. |
| D-09 | SMS OTP gateway (local BD aggregator) | Eng | Two providers with failover |
| D-10 | Confirm the list of "11 design principles" | Design | 02 §4 proposes a list. Remap if a different canon is intended. |
| D-11 | Bronze tier + top-up unlocks Standard tier? | Product | Yes (excluding Frontier) |

## 14. Device-only images (decision 2026-11-25; overrides earlier image storage wording)

- **Images in conversations are stored only on the user's device. We never keep them in cloud storage.** This applies both to photos users send and to AI-generated images, and it removes image storage and CDN cost.
- **Trade-offs we accept:**
  - Images don't sync across devices, and they are lost when the app's data is cleared or the app is reinstalled. The app shows "Image only on original device" with a blurred placeholder.
  - Images aren't backed up by default. An optional export may come later.
- **Generated images** are held server-side for **≤10 minutes** until the device downloads them once. If the device never downloads an image, the user is **refunded** for it.
- **Documents** (PDF, DOCX, and so on) still live in cloud storage, because document Q&A needs them server-side.
- **D-12 (legal):** for zero-tolerance moderation hits, we keep only a perceptual hash, SHA-256 and metadata, never pixels. Counsel must confirm whether Bangladeshi law requires preserving the actual content.
