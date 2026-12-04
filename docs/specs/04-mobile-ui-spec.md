# 04 · Mobile UI Specification — Visual & Interaction System

> Status: **Draft v0.1** · 2026-12-04 · Platform: Android, Kotlin + Jetpack Compose (Material 3).
> Builds on [02 Mobile App Spec](02-mobile-app-spec.md) (architecture, security, performance). **This document owns look, feel, components and screen layouts.**
> Inspiration: ChatGPT's mobile app — a calm, neutral, content-first conversational UI. We borrow its *principles* (quiet chrome, one composer, conversation as the hero), not its brand, logo, colors or exact layouts.

> ⚠️ **Conflict to resolve:** 02 §3 ("Kantha" identity) forbids a left-drawer chat list and a centered empty-chat greeting. This spec adopts both because they are the most familiar pattern for chat-first users. Once approved, 02 §3 should be marked superseded by this document.

---

## 1. Design principles

| # | Principle | What it means in practice |
|---|-----------|---------------------------|
| 1 | **Content is the interface** | Chrome is neutral and thin; the conversation fills the screen. No heavy cards around AI text. |
| 2 | **One obvious action** | Each screen has one primary action. In chat it is always *Send*. |
| 3 | **Calm by default** | Monochrome UI; color is reserved for state (brand accent, success, danger). |
| 4 | **Instant feedback** | Every tap responds in < 100 ms (ripple, haptic, or state change). Streaming starts with a visible indicator immediately. |
| 5 | **Forgiving** | Stop, regenerate, edit, copy and undo are always one tap away. |
| 6 | **Cost is never a surprise** | Credit cost is previewed before expensive actions (image, long docs). |
| 7 | **Thumb-first** | Primary controls sit in the bottom 40% of the screen. |

---

## 2. Theming (light / dark / system)

- Theme mode: **System (default) · Light · Dark**, set in *Settings → Appearance*. Stored in DataStore, applied before first frame (no flash).
- Implementation: one `TthoronTheme(darkTheme = …)` wrapping `MaterialTheme` with custom `ColorScheme` + `Typography` + `Shapes`. All UI reads tokens; **no hard-coded hex in feature modules** (lint rule).
- Dynamic color (Material You) is **off** to keep brand consistency; may be offered later as an opt-in.
- Status & navigation bars: edge-to-edge (`enableEdgeToEdge()`), icon tint flips with theme.
- Dark mode is designed, not inverted: surfaces get *lighter* with elevation, not shadowed.

### 2.1 Color tokens

Neutral-first palette (ChatGPT-like calm), one brand accent.

| Token | Light | Dark | Usage |
|-------|-------|------|-------|
| `background` | `#FFFFFF` | `#121212` | Screen background, chat canvas |
| `surface` | `#FFFFFF` | `#1C1C1E` | Sheets, dialogs, drawer |
| `surfaceVariant` | `#F4F4F5` | `#2A2A2D` | User message bubble, composer field, chips |
| `surfaceContainerHigh` | `#ECECEE` | `#323236` | Pressed rows, code block header |
| `codeBackground` | `#F6F6F7` | `#0D0D0F` | Code blocks |
| `outline` | `#E4E4E7` | `#3A3A3E` | Hairlines, input borders |
| `onBackground` | `#0D0D0D` | `#ECECEC` | Primary text |
| `onSurfaceVariant` | `#6B6B73` | `#A1A1AA` | Secondary text, inactive icons |
| `disabled` | `#C4C4C8` | `#55555B` | Disabled text/icons |
| `primary` (brand) | `#10A37F`* | `#19C37D`* | Active states, links, toggles, focus ring |
| `onPrimary` | `#FFFFFF` | `#0B2B20` | Content on primary |
| `inverse` | `#0D0D0D` | `#ECECEC` | **Send button fill** (high contrast, ChatGPT-style) |
| `onInverse` | `#FFFFFF` | `#0D0D0D` | Send arrow icon |
| `success` | `#16A34A` | `#4ADE80` | Payment success, credit top-up |
| `warning` | `#D97706` | `#FBBF24` | Low credit |
| `danger` | `#DC2626` | `#F87171` | Errors, destructive actions |
| `scrim` | `#000000` @ 40% | `#000000` @ 60% | Behind drawer/sheets |

\* **Placeholder brand hue.** Replace with Tthoron's brand color; it must meet 4.5:1 on `background` in both themes when used as text. Using the exact ChatGPT green in production is not recommended — pick our own.

**Rules**
- 90% of any screen is neutral (`background`/`surface`/text). Brand color ≤ 5%.
- Never put meaning in color alone — pair with icon or label.
- Contrast: body text ≥ 4.5:1, large text/icons ≥ 3:1 (WCAG 2.2 AA). Verified in both themes.

### 2.2 Elevation

| Level | Light | Dark |
|-------|-------|------|
| 0 – canvas | no shadow | `#121212` |
| 1 – composer, top bar on scroll | 1 dp shadow 6% | `#1C1C1E` |
| 2 – sheets, drawer, menus | 8 dp shadow 12% | `#232326` |
| 3 – dialogs | 16 dp shadow 16% | `#2A2A2D` |

---

## 3. Typography

- **Latin:** *Inter* (variable) — neutral, highly legible, close to ChatGPT's feel. Fallback: system Roboto.
- **Bangla:** *Noto Sans Bengali* (paired, matched x-height). Line height +10% for Bangla text.
- **Code:** *JetBrains Mono* (fallback: `FontFamily.Monospace`).
- All sizes in `sp`; layouts must survive **200% font scale** without clipping.

| Style (M3 role) | Size / Line | Weight | Usage |
|-----------------|-------------|--------|-------|
| `displaySmall` | 28 / 36 | 600 | Empty-chat greeting |
| `headlineSmall` | 22 / 28 | 600 | Screen titles (Plans, Wallet) |
| `titleMedium` | 17 / 24 | 600 | Top-bar title, section headers |
| `titleSmall` | 15 / 20 | 600 | List row titles, card titles |
| `bodyLarge` | **16 / 26** | 400 | **Chat messages** (generous line height for reading) |
| `bodyMedium` | 15 / 22 | 400 | General body, settings rows |
| `bodySmall` | 13 / 18 | 400 | Secondary text, timestamps |
| `labelLarge` | 15 / 20 | 500 | Buttons |
| `labelMedium` | 13 / 16 | 500 | Chips, tabs |
| `labelSmall` | 11 / 14 | 500 | Badges, captions |
| `code` | 14 / 22 | 400 | Inline/block code |

Markdown in AI responses: H1 → `titleLarge` 20sp, H2 → `titleMedium`, H3 → `titleSmall`; lists 8 dp indent per level; links `primary` + underline.

---

## 4. Spacing, shape, layout

- **Spacing scale (dp):** 2 · 4 · 8 · 12 · 16 · 20 · 24 · 32 · 48. Screen side gutter **16 dp**; chat text column max width **720 dp** (tablets/foldables center it).
- **Corner radius:** small 8 (chips, code), medium 12 (cards, menus), large 20 (bubbles, composer), extra-large 28 (bottom sheets top corners), full (pills, send button, avatars).
- **Touch targets:** ≥ 48×48 dp, even if the visual icon is 24 dp.
- **Grid:** 4 dp baseline. Breakpoints: compact < 600 dp (phone, drawer modal), medium 600–839 (drawer modal, wider column), expanded ≥ 840 (permanent side panel + chat).

---

## 5. Iconography

- **Set:** *Material Symbols Rounded* (variable font), weight 400, grade 0, optical size 24. Filled variant (`FILL 1`) only for selected/active states.
- Sizes: 24 dp default, 20 dp in dense rows/chips, 16 dp inline with text.
- Color: `onBackground` active, `onSurfaceVariant` inactive.
- Icon-only buttons always have `contentDescription` and a long-press tooltip.

| Action | Symbol |
|--------|--------|
| Menu / drawer | `menu` (or two-line `notes` style glyph) |
| New chat | `edit_square` |
| Send | `arrow_upward` |
| Stop generating | `stop` (filled square) |
| Attach | `add` (opens attach sheet) |
| Voice input | `mic` |
| Voice mode | `graphic_eq` |
| Copy | `content_copy` → `check` for 1.5 s after copy |
| Regenerate | `refresh` |
| Like / dislike | `thumb_up` / `thumb_down` |
| Share | `ios_share` / `share` |
| Edit message | `edit` |
| More | `more_horiz` |
| Model picker | `expand_more` next to model name |
| Image gen | `image` · Docs `description` · Agents `smart_toy` · Library `photo_library` |
| Credits / wallet | `toll` / `account_balance_wallet` |
| Settings | `settings` |
| Search | `search` |

---

## 6. Motion & haptics

| Token | Duration | Easing | Use |
|-------|----------|--------|-----|
| `fast` | 100 ms | standard | Press states, icon swaps (send ↔ stop) |
| `medium` | 220 ms | emphasized decelerate | Sheets, drawer, message appear |
| `slow` | 350 ms | emphasized | Screen transitions |

- Message appear: fade + 8 dp rise. Streaming text: append tokens, no per-token animation; a **pulsing dot** (●) at the cursor while generating.
- "Thinking" state: shimmer text "Thinking…" in `onSurfaceVariant`, collapsible to show reasoning summary if available.
- Respect *Remove animations* system setting → crossfades only.
- Haptics: `CLICK` on send, `CONFIRM` on copy/payment success, `REJECT` on error. Never on scroll.

---

## 7. Core components

### 7.1 Top app bar (chat)
`[≡ menu]   Model name ▾   [✎ new chat]` — height 56 dp, transparent on `background`; gains elevation-1 + hairline when content scrolls under it. Model name is `titleMedium`; tapping opens the **Model picker sheet**.

### 7.2 Composer (the hero component)
- Pinned to bottom above the IME (`imePadding()`), floating pill: `surfaceVariant`, radius 20 → full when single-line, 12 dp outer margin.
- Layout: `[+ attach]  [text field — "Message Tthoron"]  [🎤 mic | ⬆ send | ■ stop]`
- Grows to **6 lines**, then scrolls internally. Expand icon appears at 4+ lines → full-screen editor.
- Trailing button states: empty → `mic`; has text/attachment → **Send** (circle 36 dp, `inverse` fill); generating → **Stop** (same circle, square icon). Swap animated with `fast`.
- Attachments render as 56 dp thumbnails / file chips *above* the text inside the pill, each with ✕.
- **Cost hint:** for paid actions (image gen, doc analysis) a small `toll` chip “~4 credits” appears left of Send.
- Disabled while offline with inline hint “You're offline”.

### 7.3 Messages
- **User message:** right-aligned bubble, `surfaceVariant`, radius 20 (bottom-right 6), max width 80%, `bodyLarge`. Long-press → Copy · Edit · Select text.
- **AI message:** **no bubble**, full width, left-aligned, `bodyLarge` on `background`. **No avatar**, which keeps it clean like ChatGPT. The model name is shown in the message's ⋯ menu.
- **Action row** under each finished AI message (icons 20 dp, `onSurfaceVariant`): Copy · 👍 · 👎 · Regenerate · Share · More (⋯ → Read aloud, Branch, Report).
- **Code block:** `codeBackground`, radius 8, header bar with language label + `Copy` button, horizontal scroll (no wrap), syntax highlight theme per light/dark.
- **Tables:** horizontally scrollable, hairline borders, header row `titleSmall`.
- **Images (generated):** radius 12, tap → full-screen viewer (pinch-zoom, save, share).
- **Error inline:** `danger` icon + “Something went wrong” + `Retry` text button.
- **Scroll-to-bottom FAB:** 36 dp circle `surface` + outline, `arrow_downward`, appears when > 1 screen away from bottom.

### 7.4 Buttons

| Type | Style | Use |
|------|-------|-----|
| Primary | Filled `inverse` (black / white), radius full, 48 dp tall | One per screen: Continue, Buy, Upgrade |
| Secondary | Outlined `outline`, text `onBackground` | Alternative actions |
| Tertiary | Text button, `onBackground` | Cancel, Skip, inline links |
| Destructive | Text/filled `danger` | Delete chat, sign out (only in confirm dialogs) |
| Icon | 48 dp target, 24 dp icon | Toolbars, action rows |

Loading state: label replaced by 18 dp spinner, width locked. Disabled: 38% opacity.

### 7.5 Lists & rows
Row 56 dp (one line) / 72 dp (two lines): `[icon 24] 16 [title / subtitle]  [trailing: chevron | switch | value]`. Grouped settings rows sit in a `surfaceVariant` rounded-12 container (iOS-like grouping, as in ChatGPT settings).

### 7.6 Sheets, dialogs, menus
- **Bottom sheet** (preferred over dialogs): drag handle, top radius 28, `surface`, scrim; max height 90%.
- **Dialog**: only for destructive confirmations; title + 1 sentence + `Cancel` / `Delete`.
- **Menu (popup)**: radius 12, elevation 2, rows 48 dp with leading icon.

### 7.7 Feedback
- **Snackbar:** bottom, above composer, `inverse` background; optional single action (`Undo`). 4 s.
- **Toast-like confirm:** “Copied” inline icon swap instead of snackbar.
- **Skeletons:** shimmer blocks for drawer list, plans, wallet history. Never spinners on full screens > 300 ms.
- **Empty states:** icon 48 dp + one line + one action.

### 7.8 Inputs
Outlined text fields, radius 12, 52 dp tall, label above, error text below in `danger`. OTP: 6 boxes 48×56, auto-advance, SMS Retriever autofill.

### 7.9 Chips
Suggestion chips (empty chat): `surfaceVariant` outline-less, radius 16, icon + 2-line label (`labelLarge` title + `bodySmall` hint).

---

## 8. Navigation model

```
Splash → (Onboarding, first launch) → Sign in → Chat (home)
                                              ├─ Drawer (modal, swipe from left edge or ≡)
                                              │    ├─ Search chats
                                              │    ├─ New chat
                                              │    ├─ Explore: Images · Docs · Agents · Library
                                              │    ├─ Workspaces / Projects
                                              │    ├─ Recent chats (grouped: Today · Yesterday · Previous 7 days · Older)
                                              │    └─ Footer: Avatar + name + credits pill → Account
                                              ├─ Model picker (sheet)
                                              └─ Attach sheet (Camera · Photos · Files)
Account (full screen) → Plans · Wallet · Usage · Settings · Sign out
```

- **No bottom navigation bar** — chat is the single home; everything else is reached through the drawer (ChatGPT pattern). Keeps the composer uncluttered.
- Back: from any feature returns to chat; system back closes sheet → drawer → screen in that order.
- Predictive back gesture supported (Android 14+).
- Expanded width (≥ 840 dp): drawer becomes a permanent 300 dp side panel.

---

## 9. Screen specs

Each screen lists: purpose · layout · states. Screen IDs map to 02 §7 (`APP-SCR-*`) and Android feature modules.

### 9.1 Splash (`app`)
Android 12 SplashScreen API: brand mark centered on `background`, no text. Max 1 s while session restores.

### 9.2 Onboarding (`feature/onboarding`)
- 3 panels max, swipeable, dots indicator, `Skip` top-right.
- Each: illustration (monoline, theme-aware) + `headlineSmall` (≤ 6 words) + `bodyMedium` (≤ 12 words).
- Final panel primary: **Get started**.

### 9.3 Sign in (`feature/auth`)
- Top: brand mark + “Welcome to Tthoron” (`headlineSmall`).
- Buttons stacked, full width, 48 dp, 12 dp gap: **Continue with Google** (outlined, Google logo per brand guidelines) · **Continue with phone** (outlined).
- Phone flow: country code (🇧🇩 +880 default) + number → **Continue** → OTP screen (resend timer 30 s).
- Footer `bodySmall`: Terms · Privacy links.
- States: loading (button spinner), error (inline under field), rate-limited (timer).

### 9.4 Chat — empty (`feature/desk`)
- Top bar (7.1). Centered vertically: greeting `displaySmall` “What can I help with?” (localized).
- Below greeting or just above composer: **4 suggestion chips** in a 2×2 grid or horizontal scroll (e.g., *Create an image*, *Summarize a document*, *Help me write*, *Explain code*). Tapping fills/sends.
- Composer focused only on user tap (don't pop keyboard on launch).

### 9.5 Chat — thread (`feature/thread`)
- Message list (`LazyColumn`, reverse layout, stable keys), 24 dp between turns, 8 dp between AI paragraphs.
- Streaming: pulsing dot; Send becomes Stop; auto-scroll follows unless user scrolled up (then show scroll FAB).
- Edit user message → inline edit field with `Cancel` / `Send`; creates a branch (`< 2/2 >` switcher under the message).
- Top bar title changes to chat title (auto-generated) after first response; `⋯` adds Rename · Share · Archive · Delete.
- States: loading history (skeleton bubbles), offline banner (thin `warning` strip under top bar), credit exhausted (inline card with **Top up** button instead of response).

### 9.6 Model picker sheet
- Rows: model name (`titleSmall`) + one-line description (`bodySmall`) + trailing ✓ on selected. Pro-only models show a lock + `Upgrade` chip.
- Optional per-row credit cost badge (`toll` + number).

### 9.7 Attach sheet
Grid of 3 large tiles (72 dp): **Camera · Photos · Files**; below, recent photos strip (Photo Picker API — no storage permission).

### 9.8 Drawer (`feature/desk`)
- Width 85% (max 320 dp), `surface`.
- Top: search field (pill, `surfaceVariant`) + new-chat icon.
- Section “Explore”: rows with icon — Images, Docs, Agents, Library.
- Recent chats: single-line titles, `bodyMedium`, grouped headers `labelMedium` `onSurfaceVariant`. Long-press → Rename · Pin · Delete. Selected chat → `surfaceContainerHigh` pill background.
- Footer (sticky): avatar 32 dp + name + **credits pill** (`toll` 1,240) → Account. Low credit: pill turns `warning`.

### 9.9 Images (`feature/image`)
- Prompt composer (same component) + style chips row (Photo, Illustration, 3D, Sketch) + aspect ratio selector (1:1, 3:4, 16:9 segmented).
- Results: 2-column masonry grid, radius 12. Generating tiles show shimmer + progress.
- Cost chip mandatory before generating.

### 9.10 Docs (`feature/docs`) / Lens (`feature/lens`)
- Upload area: dashed outline card “Add a document” + supported types caption. After upload: file chip + chat composer scoped to the doc.
- Lens: camera viewfinder full-bleed, shutter 72 dp centered bottom, gallery thumbnail left, flash right.

### 9.11 Agents (`feature/agents`)
- Search + category chips; list of agent cards (avatar 40 dp, name, one-line description, uses count). Tap → agent detail sheet → **Start chat**.

### 9.12 Library (`feature/library`)
- 3-column grid of generated images & files, segmented filter (All · Images · Files). Tap → viewer.

### 9.13 Workspaces (`feature/workspace`)
- List of projects with icon/color dot, chat count; inside a project: instructions card + files + chats list.

### 9.14 Account (`feature/settings`)
- Header: avatar 64 dp, name, email/phone, plan badge (Free / Plus / Pro).
- Grouped rows: **Plan** (→ Plans) · **Wallet & credits** (→ Wallet, trailing balance) · **Usage** · **Personalization** · **Data controls** · **Appearance** · **Language** · **Notifications** · **Help** · **About**.
- Bottom: **Sign out** (danger text row), app version `bodySmall`.

### 9.15 Appearance (sub-screen)
Radio rows with preview thumbnails: **System · Light · Dark**. Text size slider (preview message above). Changes apply live.

### 9.16 Plans (`feature/plans`)
- Segmented control: Monthly / Yearly (“Save 20%” tag).
- Horizontally swipeable plan cards (full width − 32 dp, peek next card): name, price (BDT, `headlineSmall`), 4–5 feature rows with ✓ icons, current plan badge.
- Recommended card: 2 dp `primary` border + “Popular” tag.
- Sticky bottom primary button: **Upgrade to Plus**; secondary text “Restore purchase”.

### 9.17 Wallet (`feature/wallet`)
- Balance card: big number `displaySmall` + “credits” label + mini usage meter (this month).
- **Top up** packs: 3 selectable tiles (credits + BDT price), selected = `primary` border + ✓.
- Payment method sheet: bKash · Nagad · Card (logos per provider guidelines) → handoff to provider → result screen (success ✓ animation in `success` / failure with Retry).
- Transaction history list: icon (in/out), title, date, amount (`success` for +, `onBackground` for −), partial refunds marked with a “Refunded” chip.

### 9.18 Usage (`feature/usage`)
- Period selector (7d / 30d / 90d). Bar chart of daily credits (neutral bars, today highlighted `primary`), breakdown list by feature (Chat, Images, Docs) with percentage bars.

### 9.19 Notifications / Offline / Errors (global)
- Offline: thin banner under top bar, composer disabled with hint; queued drafts kept.
- Force update (remote config): full-screen blocker with **Update** button.
- Maintenance: full-screen illustration + message + retry.

---

## 10. Accessibility

- TalkBack: every icon button labeled; AI message read as one node with actions (Copy, Regenerate) exposed via custom accessibility actions.
- Streaming announced politely (`LiveRegion.Polite`) once at start and once at completion — not per token.
- Font scale up to 200%; no fixed-height text containers.
- Focus order: top bar → messages → composer. Composer reachable via keyboard (Tab) on Chromebooks.
- Minimum contrast verified per token pair in both themes (automated test).
- Reduced motion honored (§6).

---

## 11. Localization

- English + Bangla; all strings in resources, no concatenation. Bangla numerals optional (setting follows locale).
- Currency: `৳` with locale formatting (`৳1,250`). Dates: relative (“Yesterday”) then localized absolute.
- RTL not required now, but use `start`/`end` everywhere so it works later.

---

## 12. Design-to-code handoff

| Artifact | Location |
|----------|----------|
| Tokens (color, type, shape, spacing) | `android/core/designsystem/theme/` (`Color.kt`, `Type.kt`, `Shape.kt`, `Spacing.kt`) |
| Components (Composer, MessageBubble, AiMessage, CodeBlock, CreditsPill, PlanCard, etc.) | `android/core/designsystem/component/` |
| Previews | Every component: `@PreviewLightDark` + font-scale 2.0 preview |
| Screenshot tests | Roborazzi, light + dark per screen |
| Icons | Material Symbols Rounded via downloadable font or vector assets |

**Definition of done for any screen:** light + dark previews, 200% font preview, TalkBack labels, empty/loading/error states, no hard-coded colors.

---

## 13. Open questions

1. Final brand color (placeholder green must be replaced).
2. Approve dropping the “Kantha” identity in 02 §3, or blend: keep Kantha stitch as the streaming indicator only?
3. Voice mode in v1 or later?
4. Should credits pill be always visible in the chat top bar, or only in the drawer (current proposal)?
