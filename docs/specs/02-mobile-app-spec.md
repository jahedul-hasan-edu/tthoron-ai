# 02 · Mobile App Specification — Kotlin + Jetpack Compose

> Status: **Draft v0.1** · 2026-11-25 · Business rules come from [00 Product](00-product-spec.md). The API contract is [01 Backend §6](01-backend-spec.md#6-api-contract).
> **Wireframes pending.** When they arrive, each frame is mapped to an `APP-SCR-*` ID (§7). Wireframes decide **layout**. This spec decides **tokens, interaction patterns, states, accessibility, performance, and security**.

> **Superseded in part (2026-12-05):** the "Kantha" visual identity (§3) and every visual detail that depends on it (stitch, knot, fold, indigo/marigold, `K*` component styling in §6–§9) are replaced by [04 Mobile UI Spec](04-mobile-ui-spec.md). Where 02 and 04 disagree on look, layout, navigation or components, **04 wins**. Behavior, states, performance and security in 02 still apply.

---

## 1. Scope and platform

| Item | Decision |
|------|----------|
| Platform | **Android**, native Kotlin + Jetpack Compose. Phones first; adaptive layouts for foldables and tablets (§5.3). |
| OS support | `minSdk 26` (Android 8.0). `targetSdk` = latest required by Google Play (36). `compileSdk` = latest stable. |
| Devices | Must be smooth on **3 GB RAM low-end devices**, which are common in Bangladesh (e.g., Galaxy A0x, Redmi A-series). |
| Languages | English and Bangla (bn-BD). The app follows the system locale, with an in-app override (per-app language API). |
| Theme | Light and dark (follows system, with override). Dark is a first-class design, not an inversion. |
| iOS | Out of scope. Domain and data modules stay pure Kotlin to keep a future Compose Multiplatform port possible. |

---

## 2. Experience principles (product-specific)

1. **Show, don't tell.** Icons, glyphs, meters, and motion carry meaning. Text is the last resort (rules in §2.1).
2. **Cost is never a surprise.** Every expensive action previews its credit cost before it is spent.
3. **One thing in focus.** Each screen has a single focal point and at most **one accent-colored primary action**.
4. **Instant feel.** Every touch gets feedback in < 100 ms, and the first token renders within one frame of arrival.
5. **Forgiving.** Stop, undo, edit, and branch are always available. Destructive actions can be undone.
6. **Local by heart.** Bangla-first typography quality, BDT, bKash/Nagad, and data-saver behavior for metered networks.

### 2.1 "Not too textual" rules (enforced in design review)

| Rule | Limit |
|------|-------|
| Button labels | ≤ 2 words. Icon + label for primary actions, icon-only for repeated actions (always with `contentDescription` and a long-press tooltip). |
| Empty states | Illustration + **≤ 8 words** + one action |
| Onboarding | ≤ 3 panels, ≤ 12 words each, skippable |
| Errors | Icon + ≤ 6-word title + one recovery action. Details stay collapsed. |
| Numbers | Prefer visuals: credit meter, cost halo, usage charts. The exact number shows on tap. |
| Model info | Capability badges and 3 mini-bars (speed, quality, cost) instead of descriptions |
| Settings | Grouped icon rows. No explanatory paragraphs; one-line helper text only where legally needed. |

---

## 3. Visual identity — the "Kantha" design language (SUPERSEDED)

> ⚠️ **Superseded by [04 Mobile UI Spec](04-mobile-ui-spec.md) §2–§7.** Kept for history only; do not implement.

### 3.1 Concept
Inspired by **Nakshi Kantha**, the Bengali running-stitch quilt. The design abstracts it into geometry and never uses literal folk ornament:

- **The running stitch**: a dashed line that is the app's signature element. It is a streaming indicator, a progress bar, a credit meter, and the left rule of AI responses. The idea: *your work is being stitched together.*
- **The knot**: a small filled dot marking where a stitch ends or splits. It marks a finished response and a branch point.
- **Indigo and marigold**: natural indigo dye (Bengal's indigo history) and the marigold of festivals. Together with a muslin-white base they form the 60-30-10 system.

**Originality guardrails:**
- No left sidebar chat list.
- No centered empty-chat greeting with a big logo.
- No gradient "sparkle" iconography.
- No chat-bubble pairs for AI output.
- No copying of any AI product's layout, color, or iconography.

### 3.2 Color system — 60 / 30 / 10

| Share | Role | Token | Light | Dark | Used for |
|-------|------|-------|-------|------|----------|
| **60%** | Dominant (Muslin / Night) | `canvas` | `#F7F5F0` | `#0E1117` | Screen backgrounds, AI response area |
| | | `surface` | `#FFFDF9` | `#151922` | Cards, sheets |
| | | `surfaceSunken` | `#EFECE5` | `#0A0C11` | Code blocks, inputs inside cards |
| | | `hairline` | `#E2DED5` | `#262B36` | Dividers (prefer spacing over lines) |
| | | `ink` | `#14161C` | `#ECEAE4` | Primary text |
| | | `inkMuted` | `#5B5F6B` | `#9DA3B0` | Secondary text, inactive icons |
| **30%** | Brand (Indigo) | `brand` | `#2B3A67` | `#9DAEF0` | Brand icons/text, selected states |
| | | `brandSurface` | `#E4E8F4` | `#1C2340` | Top band, nav bar, user message tags, chips |
| | | `brandStrong` | `#2B3A67` | `#26305A` | **Composer Dock**, plan hero cards |
| | | `onBrandStrong` | `#FFFFFF` | `#E3E8FB` | Text and icons on the dock |
| | | `onBrandSurface` | `#1E2A4F` | `#E3E8FB` | Text on tinted brand surfaces |
| **10%** | Accent (Marigold) | `accent` | `#F2A93B` | `#F5B451` | **Send button**, single primary CTA, live stitch, active nav dot, credit meter fill |
| | | `accentStrong` | `#A35F00` | `#FFCB7A` | Accent strokes, icons, or text on canvas (meets contrast) |
| | | `onAccent` | `#1A1300` | `#1A1300` | Text and icons on accent fills |
| — | Semantic (inside the 10% budget, status only) | `success` / `danger` | `#2E7D5B` / `#B3261E` | `#5CC08F` / `#F2958E` | Payment success, destructive confirm, errors |

**Contrast** (WCAG 2.2):
- `ink`/`canvas` ≈ 17:1
- `inkMuted`/`canvas` ≈ 5.8:1
- `brand`/`canvas` ≈ 10:1
- `onAccent`/`accent` ≈ 9.4:1
- `accentStrong`/`canvas` ≈ 4.6:1
- **Raw `accent` is never used as text or as a thin stroke on light `canvas`** (≈ 1.8:1). Use `accentStrong` there.

**60-30-10 enforcement:**
- Coverage targets per screen archetype (±5%):
  - Desk 60/30/10
  - Thread 62/30/8
  - Wallet and Plans 55/35/10
  - Settings 70/27/3
- **Max one accent-filled primary action per screen.**
- A design-QA script maps Roborazzi screenshot pixels to their nearest token family and reports coverage per screen in CI. It warns, it does not block.
- Hard-coded colors are banned: a custom lint/detekt rule flags `Color(0x…)` outside `:core:designsystem`.

### 3.3 Typography (all SIL OFL fonts, licensed for commercial use)

| Style | Font | Size / line (sp) | Weight | Use |
|-------|------|------------------|--------|-----|
| Display | **Anek Bangla** (variable) | 34 / 40 | 600 | Wallet balance, paywall hero |
| Headline | Anek Bangla | 26 / 32 | 600 | Screen titles (rare) |
| Title | Anek Bangla | 20 / 26 | 600 | Section and card titles |
| Body | **Hind Siliguri** | 16 / 24 | 400 | Messages, inputs |
| Body S | Hind Siliguri | 14 / 20 | 400 | Secondary text |
| Label | Hind Siliguri | 13 / 16 | 500 | Buttons, chips, tabs |
| Caption | Hind Siliguri | 12 / 16 | 400 | Metadata, timestamps |
| Code | **JetBrains Mono** | 14 / 20 | 400 | Code blocks, code-mode input |

- **Bangla locale:** line height × 1.1 so conjuncts and matras don't clip. Tested at 200% font scale.
- Fonts are bundled and subset (Latin + Bengali + punctuation) to keep the APK small. Text never uses fixed `dp` sizes.

### 3.4 Shape — the "fold" signature
- Radius scale: `xs 6` · `sm 10` · `md 16` · `lg 20` · `xl 28` (dp).
- **Fold corner:** containers are `lg 20` on three corners and `xs 6` on one, so the shape is recognizable at a glance.
  - User message tags fold at **bottom-end**, pointing toward the composer and the user.
  - Cards fold at **top-start**.
  - The Composer Dock folds at **top-end**, where the Lens bar sits.
- AI responses have **no container**. They sit directly on `canvas`, marked by a 2 dp stitch rule on the leading edge. This is minimalist, unlike chat-bubble layouts.

### 3.5 Spacing, layout, elevation
- 4 dp base grid: `4 · 8 · 12 · 16 · 24 · 32 · 48`. Screen gutter is 16 dp (20 dp at ≥ 600 dp width). Reading width for messages is ≤ 680 dp.
- **Elevation is tonal, not shadowed:** depth comes from `surface` over `canvas` plus a scrim for sheets. Shadows appear only on the floating dock (one soft shadow, 8 dp blur, 6% opacity).

### 3.6 Iconography and glyphs
- Custom icon set (~70 icons): 24 dp grid, 1.75 dp stroke, rounded caps and joins. A filled variant marks the selected state. Implemented as `ImageVector`s.
- **"Stitch" variants**, dashed versions of icons, signal in-progress states (uploading, generating, syncing).
- **Model glyphs:** abstract geometric marks per **model family**, monochrome in `brand`. Provider logos and trademarks are **not used** unless the provider's brand guidelines permit it. Model names are always shown as text alongside.
- **Capability badges:** vision · files · code · reasoning · images · Bangla✓, as small outlined glyphs.

### 3.7 Motion and haptics

| Token | Duration | Easing | Use |
|-------|----------|--------|-----|
| `press` | 90 ms | standard | Pressed states |
| `quick` | 160 ms | standard `(0.2,0,0,1)` | Chips, toggles, icon swaps |
| `move` | 240 ms | emphasized-decelerate `(0.05,0.7,0.1,1)` | Screen transitions, card expand |
| `sheet` | 360 ms | spring (damping 0.85, stiffness 380) | Sheets, dock morph |
| `stitch` | Continuous | Linear phase offset | Live streaming indicator |

- **Signature transitions:**
  - The Desk dock expands into a new Thread (shared-element transform).
  - Thread cards expand into the Thread.
  - Credits "stitch" into the wallet meter after purchase.
- **Reduced motion:** if the system "Remove animations" setting is on, or the in-app setting is on, every transition becomes a 120 ms crossfade and the stitch becomes static.
- **Haptics** (respect the system setting):
  - Tick on Lens snap.
  - Confirm on send.
  - Soft double-tap when a reply completes, only if the user scrolled away.
  - Reject buzz on a block or error.

### 3.8 Illustration and brand voice
- Line-art illustrations in stitch style, two-tone (indigo lines plus a single marigold knot), for empty states and onboarding (~8 pieces). They use animated vectors (`AnimatedImageVector`), **no Lottie**, to keep the APK lean.
- **Voice:** concise, warm, confident. Verbs first. Bangla copy is written natively, not machine-translated.

---

## 4. The 11 design principles → concrete rules

> We assumed this list of 11 principles. If you meant a different set, we will remap it (decision D-10).

| # | Principle | How the app applies it |
|---|-----------|------------------------|
| 1 | **Visual hierarchy** | One focal point per screen (the composer on Desk and Thread). Type scale used strictly. Accent reserved for the single primary action. |
| 2 | **Progressive disclosure** | Advanced controls (temperature, system prompt, max length) live behind "Tune" in the Lens sheet. The agent builder is a stepper. Message details and cost open on demand. |
| 3 | **Consistency** | One design system (`:core:designsystem`). The same gestures in every mode. Tokens only; raw values fail lint. |
| 4 | **Contrast** | WCAG AA text contrast. The 60-30-10 split creates contrast of importance: marigold always means "the action". |
| 5 | **Proximity (Gestalt grouping)** | Model, mode, and cost sit together in the Lens bar. Message actions sit directly under their message. Related settings are grouped. |
| 6 | **Alignment and grid** | 4 dp grid, fixed gutters, text baselines aligned, a single leading edge for the reading column |
| 7 | **Balance and white space (minimalism)** | Generous margins. AI output sits on open canvas with no container. No more than 2 levels of visual nesting. |
| 8 | **Feedback** | Pressed states < 100 ms, haptics, live stitch while streaming, optimistic sends, progress for uploads and jobs, cost shown after each reply |
| 9 | **Affordance and signifiers** | Tappable things look tappable. Sheets have handles. Every gesture has a visible alternative (button or menu). |
| 10 | **Accessibility and inclusion** | TalkBack-complete, 200% font scale, color never the only signal, Bangla typography, low-end device performance, data-saver mode (§10) |
| 11 | **User control and forgiveness** | Stop anytime, undo delete (5 s snackbar), edit and branch, confirm costly actions, one-tap cancel subscription, export and delete data |

---

## 5. Information architecture and navigation

### 5.1 Map
```
Launch → (Onboarding) → Sign-in → OTP → Profile setup (name, language)
                                         ↓
┌──────────────── Bottom bar (brandSurface) ─────────────────┐
│  Desk          Library          Agents           You       │
└────────────────────────────────────────────────────────────┘
Desk ──► Thread (full-screen, bar hidden; Chat · Write · Code · Docs Q&A · Agent) ──► Lens sheet · Attach sheet · Weave · Message details
     │        └─ citation ──► Doc preview (page)
     ├─► Image Studio (own screen; Lens bar ⇄ Thread by replace-navigation, draft carried) ──► Image viewer
     └─► Docs manager (upload · status · summary) ──► "Ask" ──► Thread (Docs mode, files attached)
Library ──► Threads · Images · Files (tabs) ──► thread / image viewer / doc preview
Agents ──► Gallery ──► Agent detail ──► Thread(agent) · Builder (stepper)
You ──► Wallet ──► Top-up ──► Checkout ──► Result
    ──► Plans ──► Checkout
    ──► Usage · Settings (Appearance, Language, Notifications, Privacy & data, Security, Help, Legal) · Sessions
```

### 5.2 Rules
- Navigation Compose with **type-safe routes** (`@Serializable` route objects). Evaluate Navigation 3 if it is stable at project start.
- Bottom bar: 4 destinations with icon + short label. The active state is a filled icon plus a **marigold knot dot**. The bar hides on Thread.
- System back always works. Predictive back animations are enabled.
- Deep links use verified App Links only: `/t/{threadId}`, `/pay/return`, `/invite/{token}`, `/agents/{id}`.

### 5.3 Adaptive layouts
- Compact (< 600 dp): single pane.
- Medium and expanded: navigation rail, plus **list-detail** (Library or Desk list | Thread). Uses the Compose adaptive library (`ListDetailPaneScaffold`).
- Foldables: tabletop posture splits the Thread with output on top and the dock below.

---

## 6. Signature interaction patterns (original)

| ID | Pattern | Behavior | Accessible alternative |
|----|---------|----------|------------------------|
| APP-PAT-01 | **Composer Dock** | A floating `brandStrong` dock at the bottom: attach (+), auto-growing input (≤ 6 lines, then scroll), and a marigold **send** that becomes **stop** while streaming. It morphs per mode: Image shows aspect and style chips, Code uses a mono input, Docs shows attached-file chips. On Desk it is collapsed into a single line and expands into a new Thread. | Standard text field semantics. Send and stop are labelled buttons. |
| APP-PAT-02 | **Lens bar and Model Lens** | A slim row on top of the dock shows `[model glyph · name] [mode icon] [cost halo]`. **Swipe horizontally on the Lens bar to change mode.** Tap opens the **Model Lens sheet**: a snapping carousel of models grouped by tier. Each card shows glyph, name, capability badges, and 3 mini-bars (speed, quality, cost). Locked models show a lock and plan badge and lead to upgrade. "Tune" opens advanced options. | Mode is also a segmented control inside the sheet. The carousel is also a list. |
| APP-PAT-03 | **Stitch Stream** | While streaming, a marigold running stitch draws down the AI response's leading rule. It animates in the **draw phase only**, with zero recompositions. When finished, it ends in a knot and the rule turns `hairline`. | TalkBack announces "Responding…" and "Response complete" (polite live region). |
| APP-PAT-04 | **Cost Halo** | A thin ring around the send button. Fill = estimated cost relative to the remaining balance (local estimate from catalog rates). It turns `accentStrong` above 25%. Long-press shows the exact range. Expensive operations (Frontier, Weave, image ×4, large docs) show a one-time inline confirm chip with "Don't ask again". | The halo state is included in the send button's description ("Send, about 12 credits"). |
| APP-PAT-05 | **Weave (compare)** | Long-press send, or the Weave icon, then pick 2–3 lenses. Responses stream as a **stack of swipeable cards** (lanes) with a lane indicator of knots. "Keep" continues the thread with that model; the other lanes collapse into a reopenable knot. | Lanes are also tabs. "Keep" is a button per lane. |
| APP-PAT-06 | **Knots (branches)** | Regenerate, edit a prompt, or "ask another model" all create a branch. A small knot switcher `◂ ● ○ ○ ▸` sits under the message (dots, not text). | Buttons "Previous version" and "Next version" with a position announcement |
| APP-PAT-07 | **Ask another model** | Tap the model glyph on any AI response, pick a lens, and the response re-runs as a new branch | In the message actions menu |
| APP-PAT-08 | **Credit Stitch Meter** | In the Desk header, a stitched bar shows the remaining plan and top-up credits, with expiry marked by a knot. Tap opens Wallet. Below 10% the fill turns accent and a gentle nudge chip appears. | Labelled progress semantics with the exact value |
| APP-PAT-09 | **Peek** | Long-press a thread or agent card to open a preview sheet with quick actions (pin, rename, delete). | Overflow menu on every card |
| APP-PAT-10 | **Citation stitches** | In Docs mode, citations render as small numbered stitched markers. Tap opens a sheet with a page preview and the highlighted passage. | Each citation is a button: "Source 2, page 14" |
| APP-PAT-11 | **Jump-to-live** | If the user scrolls up during streaming, auto-follow stops and an indigo "↓" pill appears with a pulsing knot. | Labelled button |

---

## 7. Screen inventory (itemized, wireframe-ready)

> Every screen implements **all** relevant states from §9: loading (stitch skeleton), empty, error, offline, plus any special states listed.

| ID | Screen | Purpose and key elements | Primary action | Special states |
|----|--------|--------------------------|----------------|----------------|
| APP-SCR-01 | Launch | System SplashScreen API: brand knot mark animates once, ≤ 400 ms extra | — | Force update (426) and maintenance redirect |
| APP-SCR-02 | Onboarding | 3 illustrated panels: *Many minds, one place* · *See cost first* · *Pay with bKash*. Skip available. | Continue | — |
| APP-SCR-03 | Sign-in | Phone (+880 prefilled), Google button, email link. Brand illustration. Terms checkbox. | Continue | Integrity failed → limited-mode notice |
| APP-SCR-04 | OTP verify | 6-digit boxes. SMS Retriever / User Consent autofill (no SMS permission). Resend timer ring. | Auto-submit | Locked (cooldown ring), wrong code (shake + haptic) |
| APP-SCR-05 | Profile setup | Name + language toggle (EN/বাংলা). One screen. | Start | — |
| APP-SCR-06 | **Desk (home)** | Header band: avatar, Credit Stitch Meter, search. **Mode tiles** (Chat, Write, Code, Image, Video, Docs; Image is locked on Bronze and Video on Bronze/Silver, showing a tier badge that opens Plans) as large icon tiles. "Continue" carousel of recent thread cards (model glyph, first line, time). Pinned agents row. Collapsed dock at the bottom. | Dock | First run: starter prompt cards. Low credits: nudge chip. |
| APP-SCR-07 | **Thread** | Top bar: back, title (tap to rename), current model glyph, overflow (pin, export, delete). User tags (`brandSurface`, fold bottom-end) and AI responses (canvas + stitch rule) with markdown, code blocks, inline images, citations, collapsible tool steps. Icon-only action row per AI message: copy, ask-another (lens), 👍/👎, share, more (details: model, tokens, credits, time). Knot switcher. Dock. | Send | Streaming, interrupted (resume chip), failed (retry), blocked card, insufficient credits sheet, cooldown, offline queued (clock glyph) |
| APP-SCR-08 | Model Lens sheet | APP-PAT-02. Tier groups, locks, "Tune" (temperature, length, custom instructions). | Select | Model degraded badge, disabled model hidden |
| APP-SCR-09 | Attach sheet | Camera · Photos (system Photo Picker) · Files (SAF). Limits shown as icons (size, pages). | Pick | Over limit → inline reason + upgrade |
| APP-SCR-10 | Weave | APP-PAT-05 lanes, per-lane cost, Keep | Keep | Lane failure (retry that lane only) |
| APP-SCR-11 | Image Studio | **Own screen** (`ImageStudioRoute`, `:feature:image`) that looks like a thread in Image mode. Switching the Lens bar to/from Image replace-navigates between Thread and Studio, carrying the draft. Dock shows aspect chips (1:1, 4:5, 16:9, 9:16), style presets as visual swatches, count (1–4). Results are a grid with blurhash placeholders and per-tile progress. | Generate | Job queued or running (works in background, push when done), blocked prompt |
| APP-SCR-12 | Image viewer | Full screen, pinch zoom, swipe between images, actions: save, share, remix (prompt to dock), variations, delete, report | Save | Expired URL (silent refresh) |
| APP-SCR-13 | Docs | Two parts. **Docs manager** (`DocsRoute`, `:feature:docs`): file list with processing stitch ring (`scanning → processing → ready`), summary card on ready, "Ask" hands off to the thread. **Q&A** happens in the Thread in Docs mode (file chips, citation stitches). A citation opens the **Doc preview** (`DocPreviewRoute`): the page rendered from the local file, or the snippet. | Ask | Rejected file (reason icon), too large (upgrade) |
| APP-SCR-14 | Library | Tabs: Threads · Images · Files. Search, filters (mode, model, pinned), multi-select (archive, delete). Grid for images. | Open | Empty per tab |
| APP-SCR-15 | Agents gallery | Segments: Mine · Workspace (Phase 3) · Featured. Agent cards (glyph avatar, name, one-line purpose, model glyph). | Create | — |
| APP-SCR-16 | Agent builder | **Stepper** with a stitched progress line: ① Identity (name, glyph or color picker, one line) ② Instructions (with templates) ③ Model ④ Knowledge (files) ⑤ Tools (toggles with icons) ⑥ Starters ⑦ Test (live preview chat) → Publish | Publish | Draft autosave, validation per step, plan cap reached |
| APP-SCR-17 | Agent detail | Hero glyph, description, starters as tap-chips, tool and knowledge badges, version | Start chat | Blocked or unpublished agent |
| APP-SCR-18 | You (hub) | Avatar, plan card (`brandStrong`), wallet mini-meter, 7-day usage sparkline, rows: Wallet, Plans, Usage, Settings, Help | — | — |
| APP-SCR-19 | Wallet | Balance (Display type) + stitch meter split by buckets (daily, plan, top-up) with expiry knots. Ledger list (icon per kind, signed amounts). | Top up | Pending payment banner |
| APP-SCR-20 | Plans | Plan cards (swipe), visual entitlement grid (icons + check-knots), current-plan marker. Prices in BDT (VAT-inclusive). | Upgrade | Already on plan, downgrade scheduled |
| APP-SCR-21 | Checkout | Summary (item, price, VAT line). **Payment method tiles** (bKash, Nagad, Card/Other). Opens a Custom Tab. | Pay | Gateway hidden by `/config` (outage) |
| APP-SCR-22 | Payment result | Success (credits stitch-in animation + new balance) · Pending (we'll notify you) · Failed (retry, other method) | Done | Verify via polling. Never trust the redirect alone. |
| APP-SCR-23 | Usage | Range chips (7d / 30d / 90d), stacked bars by mode, donut by model, top threads by spend | — | Stale data flag (degraded backend) |
| APP-SCR-24 | Settings | Icon-grouped rows: Appearance (theme, text size preview, reduce motion), Language, Notifications, Privacy & data, Security, Data saver, About | — | — |
| APP-SCR-25 | Security | App lock (biometric), sessions and devices list (revoke, revoke all), sign-out | — | Step-up OTP for sensitive changes |
| APP-SCR-26 | Privacy & data | History retention, auto-fallback toggle, analytics toggle, **Export data**, **Delete account** (step-up + typed confirm) | — | Export ready (push + link) |
| APP-SCR-27 | Workspace (Phase 3) | Members, roles, invites (share link or QR), pooled wallet, per-member caps | Invite | Seat limit |
| APP-SCR-28 | Report sheet | Category icons + optional note. Available on any AI output, image, or agent. | Send | — |
| APP-SCR-29 | Global search | Pull down on Desk, or tap search. Threads, agents, files. Recent searches. | — | No results illustration |
| APP-SCR-30 | System screens | Force update · Maintenance · Account restricted (strike state + until-time ring) · Limited mode (integrity) | Update / OK | — |

---

## 8. Design-system components (`:core:designsystem`)

Every component ships with:
- Light and dark previews.
- Screenshot tests at font scale 1.0 and 2.0, in en and bn.
- Semantics.
- All interaction states: enabled, pressed, focused, disabled, loading.

| Group | Components |
|-------|-----------|
| Foundations | `KTheme`, `KColors`, `KType`, `KShapes` (fold), `KSpacing`, `KMotion`, `KHaptics`, `KIcons` |
| Actions | `KPrimaryButton` (accent, one per screen), `KBrandButton`, `KGhostButton`, `KIconButton`, `KSendButton` (with Cost Halo and stop morph) |
| Inputs | `KTextField`, `KOtpField`, `KSearchField`, `KToggle`, `KSegmented`, `KSlider`, `KChip` (filter, mode, aspect, style) |
| Composer | `KComposerDock`, `KLensBar`, `KModelLensSheet`, `KAttachmentChip` |
| Messages | `KUserTag`, `KAiResponse` (stitch rule), `KMarkdown` (incremental), `KCodeBlock`, `KCitationStitch`, `KToolStep`, `KKnotSwitcher`, `KMessageActions` |
| Progress | `KStitchLine` (determinate/indeterminate), `KStitchRing`, `KStitchSkeleton`, `KCreditMeter`, `KCooldownRing` |
| Containers | `KCard` (fold), `KSheet`, `KDialog` (rare; destructive confirm only), `KTopBar`, `KNavBar`, `KNavRail`, `KBanner` (offline, maintenance, limited) |
| Content | `KThreadCard`, `KAgentCard`, `KPlanCard`, `KPaymentMethodTile`, `KImageTile` (blurhash), `KModelGlyph`, `KCapabilityBadge`, `KAvatar` |
| Feedback | `KSnackbar` (with Undo), `KEmptyState`, `KErrorState`, `KTooltip` |
| Data viz | `KBarChart`, `KDonut`, `KSparkline`. Canvas-drawn, token colors, accessible data table fallback. |

---

## 9. UX states and error handling

| Backend code (01 §6.4) | UX |
|------------------------|----|
| `credits.insufficient` | Bottom sheet with three icon choices: **Top up** · **Upgrade** · **Use cheaper lens** (pre-selects the cheapest capable model). The draft is preserved. |
| `plan.model_not_allowed` | Lens shows a lock. Tapping opens a compact upgrade sheet listing what unlocks. |
| `rate_limited` / `concurrency_limited` | The send button becomes a **cooldown ring** counting down `Retry-After`. Concurrency adds a "Stop current reply" shortcut. |
| `moderation.blocked` | Inline blocked card (shield icon, ≤ 6 words, policy link). The prompt stays editable. |
| `provider.unavailable` / `overloaded` | Inline chip: retry · try another lens. If a fallback happened, the response shows a small "via <model>" glyph. |
| `auth.*` | Silent refresh. On failure, a gentle sign-in sheet that preserves the current screen state. |
| `app.update_required` | APP-SCR-30 force update (Play In-App Updates, immediate flow) |
| `maintenance` | APP-SCR-30 maintenance screen. History is readable if cached. |
| `integrity.failed` | Limited-mode banner (paid features work, free credits disabled) with "Why?" |
| Offline | Top banner (stitch-dashed). Sends queue in the outbox with a clock glyph and go out on reconnect. Cached content stays browsable. |
| Stream dropped | Automatic silent reattach (§14). After it fails, the message shows a "Resume" chip. |

- **Skeletons:** stitch-pattern shimmer on the dominant surface. Show only if loading takes > 150 ms (avoid flashes).
- **Undo:** delete actions apply optimistically, with a 5 s snackbar before the server call commits.
- **Confirmation dialogs** are only for irreversible actions: delete account, revoke all sessions, cancel subscription (one dialog, no guilt copy).

---

## 10. Accessibility

- **WCAG 2.2 AA:** contrast per §3.2, touch targets ≥ 48 dp, focus order logical, no color-only meaning (badges have shapes, states have icons).
- **TalkBack:**
  - Every icon-only control has `contentDescription`.
  - Messages are grouped semantically ("You said…", "Claude-family model replied…").
  - Live regions announce streaming start and complete, not every token.
  - Custom actions on messages (copy, ask another, report).
- **Font scale up to 200%:** layouts reflow. The dock grows. Nothing truncates critical info.
- **Reduced motion:** honored (§3.7).
- **Switch Access and keyboard:** full traversal. `Enter` sends with a hardware keyboard, `Shift+Enter` inserts a newline.
- **Data saver** (auto when the system Data Saver is on):
  - Thumbnails only.
  - Remote images in AI markdown load on tap.
  - No prefetch.
  - Compressed image uploads.
- **Validation:** Accessibility Test Framework checks in UI tests, plus a manual TalkBack pass per release on the top 10 flows.

---

## 11. Localization (en, bn-BD)

- All strings live in resources (no hard-coded text, enforced by lint). Plurals and ICU formats are used. Bangla is written by native writers and reviewed in context with screenshots.
- **Numbers:** BDT formatting `৳1,449` and lakh grouping `৳1,00,000` for bn. Optional Bangla digits (১২৩) follow the locale.
- Dates use relative time ("2 min", "গতকাল"), in the Asia/Dhaka zone.
- Input supports Bangla keyboards, mixed Banglish, and correct cursor handling for conjuncts. Bangla text rendering is tested in the markdown renderer (line breaking, combining marks).
- `Accept-Language` is sent to the backend, so server messages, model safety notices, and invoices come back localized.

---

## 12. Architecture

### 12.1 Modules (Gradle, convention plugins in `build-logic`, versions in `libs.versions.toml`)
```
android/
├── app/                         # Application, MainActivity (AppCompatActivity), NavHost, DI root
├── build-logic/                 # convention plugins (android-library, compose, feature, hilt, test)
├── core/
│   ├── common/                  # dispatchers, Clock, UuidV7 (pure Kotlin)
│   ├── model/                   # pure Kotlin data types incl. Outcome, AppError (no Android)
│   ├── domain/                  # use-cases + repository interfaces (pure Kotlin)
│   ├── data/                    # repository implementations, offline-first logic, outbox
│   ├── network/                 # OkHttp, Retrofit, SSE client, auth/refresh, pinning, generated API client
│   ├── database/                # Room (entities, DAOs, migrations)
│   ├── datastore/               # Proto DataStore (prefs), Tink-encrypted token store
│   ├── security/                # Keystore/Tink, TokenStore interface, Play Integrity, app lock (FLAG_SECURE/tapjacking helpers live in core/ui)
│   ├── designsystem/            # tokens, theme, components (§8)
│   ├── ui/                      # shared composables: markdown, code highlight, charts, states, doc UI, SecureScreen, mappers
│   ├── navigation/              # route contracts (features never depend on each other)
│   ├── billing/                 # payment launchers (Custom Tabs, Play Billing adapter)
│   ├── notifications/           # FCM, channels
│   ├── analytics/               # event taxonomy, consent gate, crash reporting
│   └── testing/                 # fakes, test rules, screenshot config
├── feature/
│   ├── onboarding/  auth/  desk/  thread/  lens/  weave/  image/  docs/
│   ├── library/  agents/  wallet/  plans/  usage/  settings/  workspace/
└── benchmark/                   # Macrobenchmark + Baseline Profile generator
```
**Dependency rules:**
- `feature → core:{domain, model, ui, designsystem, navigation}` only.
- Features never import other features.
- `core:domain` and `core:model` have no Android dependencies.
- Enforced with a module-graph check in CI.

### 12.2 Presentation pattern — UDF / MVI
```kotlin
@Immutable data class ThreadUiState(
    val messages: ImmutableList<MessageUi>,
    val streaming: StreamingUi?,         // separate, frequently-updated slice
    val lens: LensUi,
    val composer: ComposerUi,
    val banner: BannerUi?,
)
sealed interface ThreadIntent { data class Send(val text: String) : ThreadIntent; data object Stop : ThreadIntent; /* … */ }
sealed interface ThreadEffect { data class OpenSheet(val sheet: Sheet) : ThreadEffect; /* one-shot via Channel */ }
```
- The ViewModel exposes `StateFlow<UiState>`. UI collects it with `collectAsStateWithLifecycle()`. One-shot effects go through a `Channel` → `Flow`.
- **The frequently-changing streaming slice is a separate `StateFlow`**, so the message list doesn't recompose on every chunk.
- Coroutines: `viewModelScope`, injected dispatchers, structured concurrency only. No `GlobalScope`. The repository layer maps errors to a sealed `AppError` that mirrors backend codes.

### 12.3 Tech stack

| Concern | Choice |
|---------|--------|
| Language and build | Kotlin 2.x (K2), AGP latest stable, Gradle version catalog, KSP |
| UI | Jetpack Compose (BOM), Compose Foundation + Material 3 **as a base only**. All visuals come from `KTheme` tokens; stock Material styling is never shipped. |
| DI | Hilt |
| Navigation | Navigation Compose (type-safe), Compose adaptive (list-detail) |
| Network | OkHttp 4/5 + Retrofit + kotlinx.serialization. `okhttp-sse` for streaming. Client generated from `api/openapi.yaml`. |
| Local data | Room (KSP), Proto DataStore, Paging 3 (+ RemoteMediator) |
| Crypto | **Tink** (AEAD) with an Android Keystore-backed master key (StrongBox when available). **Not** `androidx.security:security-crypto`, which Google has deprecated. |
| Images | Coil 3 (shared OkHttp, sized requests, blurhash placeholder) |
| Markdown and code | CommonMark-based parser to an `AnnotatedString` renderer (incremental, §16.3). Lightweight tokenizer-based syntax highlighting off the main thread. |
| Payments | AndroidX Browser (Custom Tabs). Play Billing Library (conditional on D-01). |
| Push | Firebase Cloud Messaging |
| Integrity | Play Integrity API (standard requests) |
| Updates | Play In-App Updates |
| Observability | Firebase Crashlytics (PII-scrubbed), JankStats, privacy-respecting product analytics (behind consent) |
| Quality | detekt + ktlint (spotless), Android Lint (custom rules: raw colors, hard-coded strings), Compose compiler reports |
| Tests | JUnit5, Turbine, MockK (sparingly; prefer fakes), Compose UI test, **Roborazzi** (screenshots), MockWebServer, Macrobenchmark |

---

## 13. Networking

- **One `OkHttpClient`:**
  - HTTP/2, shared connection pool, gzip.
  - Timeouts: connect 10 s, read 30 s. The SSE call uses read timeout 0 plus an app-level **45 s heartbeat watchdog**.
  - TLS 1.2+, cleartext disabled (`network_security_config`).
- **Certificate pinning:**
  - `CertificatePinner` with **≥ 2 SPKI pins**: the current intermediate plus a backup key not yet in use.
  - The pin expiry date is tracked. The rotation runbook ships a new app version ≥ 60 days before rotation.
  - Debug builds may trust user CAs. Release builds never do.
- **Auth:**
  - Access token is held **in memory only**.
  - An `Authenticator` on 401 runs a **single-flight refresh** (Mutex), then retries once. Refresh failure means wipe and sign-in sheet.
  - Headers per 01 §6.1: `X-App-Version`, `X-Device-Id`, `Accept-Language`, `Idempotency-Key`.
- **Idempotency:** the client generates a UUIDv7 key per send or payment and **persists it with the outbox item**, so retries after a process death never double-charge.
- **Retries:** exponential backoff with jitter, only for idempotent requests (GET, or POST with a key). `Retry-After` is honored. 4xx (except 408/429) is never auto-retried.
- **Serialization:** `ignoreUnknownKeys = true`, explicit defaults. Forward compatible with additive API changes.
- The generated client is checked against the spec in CI. A contract test runs against the staging API nightly.

---

## 14. Streaming (SSE) client

1. The send request (`Accept: text/event-stream`) is opened through an `EventSource` on the IO dispatcher.
2. Events are parsed into a `Flow<StreamEvent>`. Text deltas append into a `StringBuilder`-backed buffer **off the main thread**.
3. **UI throttling:** the streaming slice is emitted with `conflate()` and sampled to the display rate (~30 fps, `sample(33ms)`). At most one recomposition per frame, regardless of token rate.
4. **Incremental markdown:** only the trailing open block is re-parsed. Completed blocks are cached as `AnnotatedString` keyed by block hash. Code highlighting runs when a code block closes.
5. **Drop handling:**
   - Connectivity loss or watchdog timeout triggers an immediate reattach to `GET /generations/{id}/stream` with `Last-Event-ID`.
   - Backoff runs 0.5 s → 8 s, up to 6 attempts. A `ConnectivityManager` callback triggers an instant retry on network return.
   - After that, a "Resume" chip appears. The generation is still finishing server-side.
6. **Process death:** the generation ID and last event ID are persisted in Room. On relaunch, the thread reattaches or fetches the final message.
7. **Weave:** one stream with a `lane` field fans out to per-lane slices.

---

## 15. Offline and data

- **Room is the single source of truth for UI.** Network results are written to Room and the UI observes Room. This makes the app offline-first and the Desk render instantly from cache.
- Cached: conversations (all metadata), the last ~200 messages per recent thread, model catalog (ETag), plans, wallet snapshot, drafts, outbox, agent list.
- **Outbox:** queued sends with idempotency keys, flushed by WorkManager (network constraint) or immediately when online.
- Drafts are autosaved per thread (debounced 300 ms).
- History uses **Paging 3 + RemoteMediator** with keyset cursors (page size 30).
- **Encryption at rest:** the OS file-based encryption plus the app sandbox protects Room. SQLCipher is **not** used, because it costs too much performance on low-end devices. Tokens and secrets use Tink. The optional **App Lock** gates UI access. *(Revisit if the threat model changes.)*
- **Sign-out and account deletion** wipe Room, DataStore, Coil caches, the Tink keyset, and WorkManager jobs.

---

## 16. Performance

### 16.1 Budgets

| Metric | Target | Measured by |
|--------|--------|-------------|
| Cold start (TTID) | < 800 ms mid-range · < 1.5 s low-end (3 GB) | Macrobenchmark `StartupTimingMetric` |
| Warm start | < 400 ms | Macrobenchmark |
| Frame time during streaming and scroll | P95 < 16.6 ms (60 Hz), < 1% janky frames | `FrameTimingMetric`, JankStats |
| Token arrival → rendered | < 1 frame after the throttled emission (≤ 50 ms) | Trace markers |
| Memory (PSS, typical session) | < 180 MB on low-end | Android Studio profiler, CI on device |
| Download size (AAB splits) | < 15 MB | Play Console / bundletool |
| ANR rate / crash-free users | < 0.2% / ≥ 99.5% | Play Vitals, Crashlytics |

### 16.2 Techniques (required)
- **Baseline Profiles + Startup Profiles** generated in CI (`:benchmark`) and shipped with every release.
- R8 full mode, resource shrinking, font subsetting, vector icons, no Lottie, minimal SDKs.
- Lazy initialization via App Startup. No disk or network I/O on the main thread (StrictMode in debug fails the build in instrumented tests).
- **Compose:**
  - Strong skipping (default in Kotlin 2.x).
  - `@Immutable` UI models with `ImmutableList`.
  - Stable lambdas.
  - `key` + `contentType` in every `LazyColumn`/`LazyVerticalGrid`.
  - `derivedStateOf` for scroll-dependent UI.
  - **Deferred state reads** (`Modifier.offset { }`, `graphicsLayer { }`, `drawBehind { }`). The stitch animation never recomposes.
  - Compose compiler reports in CI fail on new unstable parameters in `:core:designsystem`.
- Images: Coil size-to-view, `RGB_565`-equivalent on low-RAM devices, memory cache ≤ 15% heap, disk cache 250 MB.
- Lists: message items keep text layout via `remember(text)`. Very long messages render collapsed with "expand".
- Network: payloads are gzipped and pages capped. Large images are never decoded on the main thread.

### 16.3 Streaming render path

```
SSE bytes (IO) → event parse (IO) → buffer append (Default) → tail-block markdown parse (Default)
→ StateFlow<StreamingUi> conflate + sample(33ms) → single Text recomposition per frame (Main)
```

---

## 17. Security (itemized, OWASP MASVS L2)

| ID | Control |
|----|---------|
| APP-SEC-01 | **No secrets in the APK.** No provider keys and no gateway secrets. All AI calls go through our backend. |
| APP-SEC-02 | Access token **in memory**. Refresh token encrypted with **Tink AEAD** (Keystore-backed master key, StrongBox when available) in DataStore. |
| APP-SEC-03 | TLS only (`cleartextTrafficPermitted=false`). Release builds don't trust user CAs. **SPKI pinning with backup pins** (§13). |
| APP-SEC-04 | **Play Integrity** (standard request; request hash binds the action payload) on sign-in, OTP send, free-credit claim, payment intent, and session refresh. Never per message (quota). |
| APP-SEC-05 | R8 full obfuscation. Logging stripped in release (no-op logger). `debuggable=false`. WebView debugging disabled. |
| APP-SEC-06 | Backup rules (`dataExtractionRules` / `fullBackupContent`) **exclude** tokens, the Tink keyset, and Room chat caches. |
| APP-SEC-07 | `FLAG_SECURE` on checkout, payment result, OTP, and security screens. Optional "Hide app content in Recents" setting for chats. |
| APP-SEC-08 | **Biometric App Lock** (`BiometricPrompt`, `BIOMETRIC_STRONG or DEVICE_CREDENTIAL`). Re-lock after configurable inactivity. |
| APP-SEC-09 | Verified App Links only (`autoVerify`). Deep-link parameters validated. All non-launcher components `exported=false`. `PendingIntent.FLAG_IMMUTABLE`. |
| APP-SEC-10 | **Tapjacking guards** on pay, delete-account, and revoke-all: `filterTouchesWhenObscured`, plus `setHideOverlayWindows(true)` on API 31+. |
| APP-SEC-11 | **Safe rendering of AI output.** Markdown never auto-loads remote images (tap to load, with the domain shown). Links open only after a confirm sheet showing the **full domain** (anti-phishing). No HTML or JS rendering. |
| APP-SEC-12 | Payments use **Custom Tabs**, never an embedded WebView. The return URL is an App Link. Success is decided **only by backend verification**. |
| APP-SEC-13 | Clipboard: sensitive copies (e.g., BYOK key) are marked with `ClipDescription.EXTRA_IS_SENSITIVE` (API 33+). |
| APP-SEC-14 | Minimal permissions, exactly: `INTERNET`, `ACCESS_NETWORK_STATE` (network monitor), `POST_NOTIFICATIONS` (asked in context), `USE_BIOMETRIC`, `HIDE_OVERLAY_WINDOWS` (tapjacking guard, API 31+). All are normal or runtime-in-context permissions. **No storage, camera, or SMS permissions:** Photo Picker, SAF, `ACTION_IMAGE_CAPTURE` with no `CAMERA` declared, and the SMS User Consent API. |
| APP-SEC-15 | Root and emulator detection comes **only from the integrity verdict**. It degrades (no free credits) and does not block. Paid users keep access. |
| APP-SEC-16 | Remote session revocation is honored: a 401 with `auth.reuse_detected` wipes local data immediately. |
| APP-SEC-17 | Dependency hygiene: Gradle dependency verification (`verification-metadata.xml`), Renovate, OWASP dependency-check in CI, a vetted third-party SDK list. |
| APP-SEC-18 | Crash and analytics payloads are scrubbed: no prompts, outputs, phone numbers, emails, or tokens. |

---

## 18. Client-side anti-abuse (complements 01 §10, never replaces it)

- Send is disabled while a reply streams in the same thread. Stop is shown instead. At most one in-flight send per thread.
- Idempotency keys on every send and payment, so double taps and retries never double-charge.
- Throttled and debounced actions (regenerate, Weave, image generate). Rapid repeated taps are ignored, with a visual hint.
- Cost preview and confirmation for expensive operations (APP-PAT-04).
- Attachment pre-checks for type, size, and page estimate against plan limits from `/config` **before** upload.
- Integrity tokens on sensitive flows (APP-SEC-04).
- No hidden debug menus or feature toggles in release. All flags are server-controlled.
- **In-app reporting** on every AI output, image, and agent (APP-SCR-28), as Google Play's AI-generated content policy requires.

---

## 19. Payments UX and integration

```
Wallet / Plans → Checkout (method tiles) → POST /payments/intents (Idempotency-Key)
→ Custom Tab (gateway) → App Link https://<domain>/pay/return?intent=…
→ Payment Result: poll GET /payments/intents/{id} (1s, 2s, 3s, 5s … ≤ 60 s) → success | pending | failed
→ pending: "We'll notify you" + push on completion; banner in Wallet until resolved
```
- Gateway tiles show logos only where the gateway's merchant brand guidelines allow it. Methods hidden by `/config` (outage) disappear gracefully.
- Prices are shown in BDT, VAT-inclusive, with the VAT line in the summary. Prices come from `/plans` and `/products`, never hard-coded.
- **Subscription management:** a clear renewal date, one-tap cancel (end of period), a reminder schedule visible, and no dark patterns.
- **Play Billing path (if D-01 requires it):** `BillingClient` with products mapped from the backend. The purchase token goes to `POST /billing/play/verify`. **Acknowledgement happens server-side.** The same result screens are used.
- Receipts and invoices list in Wallet, with a PDF opened through a signed URL.

---

## 20. Notifications

- Channels (user-controllable):
  - **Jobs** (image or doc ready).
  - **Billing** (payment result, renewal, low credits).
  - **Security** (new device sign-in). This channel is high importance and recommended on.
- `POST_NOTIFICATIONS` is requested **in context**: after the first long job or after the first purchase, never at launch.
- Notification taps deep-link to the exact thread, image, or wallet item. The payload carries only IDs, never content.

---

## 21. Analytics, crash reporting, privacy

- **Consent:** first-run privacy choice (analytics on or off), changeable in Privacy & data. Crash reporting is scrubbed (APP-SEC-18).
- **Event taxonomy** (no content, IDs and enums only):
  - `app_open`, `onboarding_step`, `sign_in_{start,success,fail}`
  - `message_send{mode,model_tier}`, `stream_ttft_client_ms`, `stream_reattach{success}`
  - `lens_change`, `weave_start`, `image_generate`, `doc_upload`, `agent_create`
  - `paywall_view{source}`, `checkout_{start,success,fail,pending}{gateway}`
  - `report_submit`, `error_shown{code}`
  - Feature events: `image_action{action}`, `doc_summarize{source}`, `citation_open{has_page_render}`
  - `library_{view,search,filter,bulk_action,undo}`, `agent_builder_step{step}`, `agent_publish`
  - `plan_change{stage,direction}`, `subscription_cancel`, `invoice_open`, `usage_view{range}`
  - `settings_change{key}`, `app_lock_toggle`, `session_revoke{current}`, `session_revoke_all`
  - `account_delete_{step,result}`, `system_screen_view{kind}`, `workspace_action{action}`, `invite_accept`, `weave_{keep,leave}`
  - The canonical list, with typed params, lives in `android/core/analytics/SPEC.md` §4.
- Events are batched to `POST /v1/events` (≤ 50 per batch, flushed on background or every 60 s).
- The Play **Data safety** form is maintained from this taxonomy and the SDK list.

---

## 22. Testing and quality

| Layer | Coverage |
|-------|----------|
| Unit | ViewModels (Turbine), use-cases, mappers, cost estimator, markdown incremental parser, outbox logic |
| Repository | Room in-memory + MockWebServer, covering refresh races, idempotent retries, and offline → online |
| SSE | MockWebServer scripted streams: slow chunks, mid-stream drop, duplicate IDs, malformed events, heartbeat loss |
| UI | Compose UI tests for critical flows: sign-in, send/stop, Lens switch, insufficient credits, top-up result, delete account |
| Screenshots | **Roborazzi**: every component and screen state in light/dark × en/bn × font 1.0/2.0. The 60-30-10 coverage report runs from these images. |
| Accessibility | ATF checks in UI tests, plus a manual TalkBack pass per release |
| Performance | Macrobenchmark (startup, Desk scroll, Thread scroll, streaming render) on a low-end reference device in Firebase Test Lab, nightly. Regression > 10% fails. |
| Device matrix | Low (3 GB, API 26–29), mid (6 GB, API 33), high (API 36), one foldable, one tablet |
| Security | MobSF static scan in CI, a manual MASVS checklist before release, external mobile pentest before launch |

---

## 23. Release engineering

- **Flavors:** `dev` / `staging` / `prod` with different API bases, app ID suffixes, icons, and pins.
- **Signing:** Play App Signing. The upload key is stored only in CI secrets.
- **CI (GitHub Actions):**
  1. spotless/detekt/lint
  2. unit tests
  3. Roborazzi verify
  4. assemble release (R8)
  5. Baseline Profile generation
  6. MobSF
  7. upload to the **internal track** (Gradle Play Publisher)
- **Rollout:** internal → closed beta → production staged **5% → 20% → 50% → 100%**. The gate at each step: crash-free ≥ 99.5%, ANR < 0.2%, no P0 bugs.
- **Remote control:** `/config` provides flags, force update (`min_supported_version`), maintenance, and hidden payment methods.

---

## 24. Google Play compliance checklist

- [ ] Payments policy for digital goods (**D-01**). Billing integration matches the decision.
- [ ] **AI-generated content policy:** in-app reporting (APP-SCR-28) plus safeguards against prohibited content.
- [ ] **Account deletion** in-app (APP-SCR-26) plus a web deletion URL in the listing.
- [ ] Data safety form accurate. Privacy policy URL.
- [ ] Target audience and content rating questionnaire (D-06: 18+ at launch).
- [ ] Target API level requirement met at every release.
- [ ] Permissions justified (APP-SEC-14). No restricted permissions.
- [ ] Subscription transparency: price, period, renewal, and cancellation clearly shown.

---

## 25. Delivery backlog (itemized)

### Phase 0 — Foundation
| ID | Item | P |
|----|------|---|
| APP-001 | Project scaffold, `build-logic` convention plugins, version catalog, flavors | P0 |
| APP-002 | CI: spotless, detekt, lint (custom rules), unit tests, Roborazzi, MobSF, internal-track upload | P0 |
| APP-003 | Design-system v0: tokens (color, type, shape, spacing, motion), `KTheme`, light/dark, fonts subset | P0 |
| APP-004 | Core components: buttons, fields, chips, sheets, cards (fold), stitch progress, states, snackbar | P0 |
| APP-005 | Network core: OkHttp, pinning, auth interceptor, single-flight refresh, generated OpenAPI client | P0 |
| APP-006 | Room + DataStore + Tink token store, DI graph | P0 |
| APP-007 | Baseline Profile + Macrobenchmark module | P0 |

### Phase 1 — Core launch
| ID | Item | P |
|----|------|---|
| APP-101 | Onboarding, Sign-in (phone/Google/email), OTP with User Consent autofill, profile setup | P0 |
| APP-102 | Play Integrity integration (sign-in, OTP, payments, refresh) | P0 |
| APP-103 | Desk: header band, Credit Stitch Meter, mode tiles, continue carousel, collapsed dock | P0 |
| APP-104 | Thread: messages, AI response with stitch rule, markdown, code blocks, action row, details | P0 |
| APP-105 | Composer Dock + Lens bar + Model Lens sheet + mode swipe + Tune | P0 |
| APP-106 | SSE client: throttled render, incremental markdown, reattach, resume, process-death recovery | P0 |
| APP-107 | Cost Halo + estimates + expensive-action confirm | P0 |
| APP-108 | Knots: regenerate, edit, ask another model, branch switcher | P1 |
| APP-109 | Vision attachments (Photo Picker, camera intent, compression) | P1 |
| APP-110 | Library (threads tab), search, pin, rename, delete with undo | P0 |
| APP-111 | Wallet (buckets, ledger), Plans, Checkout (bKash, SSLCommerz, Nagad), Payment result | P0 |
| APP-112 | Play Billing adapter (conditional on D-01) | P0* |
| APP-113 | Usage screen (summary + charts) | P0 / P1 |
| APP-114 | Error and state system (§9) incl. insufficient credits sheet, cooldown ring, blocked card, offline outbox | P0 |
| APP-115 | Settings: appearance, language (per-app locale), data saver, notifications | P0 |
| APP-116 | Security: app lock, sessions and devices, FLAG_SECURE, tapjacking guards | P0 |
| APP-117 | Privacy & data: export, delete account (step-up), analytics consent | P0 |
| APP-118 | Report sheet on all AI output | P0 |
| APP-119 | System screens: force update (In-App Updates), maintenance, restricted, limited mode | P0 |
| APP-120 | Bangla localization pass + typography QA at 200% | P0 |
| APP-121 | Accessibility pass (TalkBack, ATF, focus order) | P0 |
| APP-122 | Performance pass: budgets met on the low-end reference device | P0 |
| APP-123 | Mobile pentest + MASVS checklist fixes | P0 |

### Phase 2 — Creation suite
| ID | Item | P |
|----|------|---|
| APP-201 | Image Studio (aspect/style/count), results grid, viewer, remix and variations, background job + push | P0 |
| APP-202 | Docs: manager screen (upload with status ring, summary card, Ask hand-off), Docs-mode Q&A in Thread with citation stitches, Doc preview screen | P0 |
| APP-203 | Agents gallery, agent detail, **builder stepper** with live test | P0 |
| APP-204 | Weave (lanes, keep, per-lane cost) | P1 |
| APP-205 | Push notifications (channels, in-context permission, deep links) | P1 |
| APP-206 | Library: images and files tabs, multi-select | P1 |
| APP-207 | Invoices list + PDF | P1 |
| APP-208 | Promo code redeem, referral share | P2 |
| APP-209 | Auto lens option | P2 |

### Phase 3 — Teams and scale
| ID | Item | P |
|----|------|---|
| APP-301 | Workspace switcher, members, invites (link/QR), roles, pooled wallet view | P1 |
| APP-302 | Agent sharing (workspace) + public gallery browsing | P2 |
| APP-303 | Tablet and foldable list-detail polish, tabletop mode | P2 |
| APP-304 | BYOK settings (sensitive clipboard, step-up) | P2 |
| APP-305 | Share thread link (read-only) | P2 |

---

## 26. Open decisions (app)

| ID | Question | Recommendation |
|----|----------|----------------|
| APP-D1 | Hilt vs. Koin | **Hilt** (Android-only, compile-time safety). Switch to Koin only if a Compose Multiplatform port is started. |
| APP-D2 | Navigation Compose vs. Navigation 3 | Use whichever is stable at project start. Route contracts in `:core:navigation` keep it swappable. |
| APP-D3 | Markdown library vs. in-house renderer | In-house thin renderer over a CommonMark parser (streaming-incremental is a hard requirement) |
| APP-D4 | Product analytics vendor | Self-hosted or privacy-first, behind consent. Decide with legal (D-03). |
| APP-D5 | Model glyph set vs. provider logos | Own glyphs by default. Use logos only with written permission or per published brand guidelines. |
| APP-D6 | Wireframe reconciliation | On receipt: map frames to APP-SCR IDs, log deviations, and update §7 and §6 in a v0.2 of this spec |

---

## 27. Device-only images (overrides §7 APP-SCR-11/12/14 and §15 where they conflict)

- **Where images live:** app-private storage, `filesDir/images/<conversationId>/<localRef>.webp`, indexed in the Room table `local_images` (localRef, conversationId, messageId, path, sha256, w, h, bytes, createdAt, source=`sent|generated`).
- **Before sending:** the client compresses each image to ≤ 2048 px, WebP or JPEG at q≈80, and ≤ 1.5 MB. Images go in a multipart send, and the `localRef` is a UUIDv7.
- **Continuing a thread:** `MessageRepository` re-attaches the local bytes (`reattach_images`) for images still within the context window.
- **Generated images:**
  1. On the `image` event, fetch `/images/{id}/content?token=` once.
  2. Verify the sha256, then write the file and index it.
  3. Retry within the 10-minute window. If the app goes to the background, a WorkManager expedited job takes over.
- **Rendering:** Coil loads from the local file. If the file is missing (data cleared, reinstall, or another device), show a blurhash placeholder with an "Image only on original device" glyph and caption.
- **Save to gallery** is optional, via MediaStore with no storage permission.
- **Backup:** images are **not backed up**, and they are excluded in the backup rules. Settings says so plainly.
- **Wipe:** sign-out and account deletion delete the images via a `WipeHook`.
- **Settings → Storage:** shows total image size, with "Clear images" per thread or for all threads (with confirm and undo).
- **Library → Images tab** shows only the local index.
