# :feature:plans — Implementation Spec

> Folder: `android/feature/plans/` · Parent: 02 §7, §19 · Product: 00 §5, §7 · Screens: APP-SCR-20 · Backlog: APP-111 · Status: Draft v0.1

## 1. Purpose and scope

**Owns:**
- The **Plans** screen: swipeable plan cards, a visual entitlement grid, and the current-plan marker.
- The **upgrade, downgrade, cancel, and resume** flows, with a proration preview.
- The `source` attribution for analytics.

**Does not own:**
- Payment (it hands off to `CheckoutRoute` in `:feature:wallet`).
- Plan data and pricing (backend `/v1/plans`).
- The `UpgradeSheet` UI used by other features (`:core:ui`). That sheet links here with `PlansRoute(source)`.

## 2. Package and file layout

```
ai.tthoron.feature.plans/
├── navigation/PlansNavigation.kt                 # plansScreen(navigator)
├── PlansContract.kt / PlansViewModel.kt
├── ProrationPreview.kt                           # pure: (current, target, periodEnd, now) → Money preview
├── EntitlementGridMapper.kt                      # pure: Plan → ImmutableList<EntitlementCellUi>
└── ui/
    ├── PlansScreen.kt / PlansContent.kt
    └── components/{PlanPager, PlanCard, EntitlementGrid, CurrentPlanMarker, ChangeSummarySheet, CancelSheet}.kt
```

## 3. Public API

```kotlin
fun NavGraphBuilder.plansScreen(navigator: AppNavigator)   // PlansRoute(source)
```

- `Plan` must expose (owned by `:core:model`): `id, name, price: Money, period, monthlyCredits: Credits, dailyCredits: Credits?, tiers: Set<Tier>, entitlements` (text/image/video feature flags per the Bronze · Silver · Gold matrix, concurrency, images per day, video clips per day, doc limits, agent cap, Weave max, devices, retention), `rank: Int`.
- `Subscription` must expose: `planId, status (Active|PastDue|Cancelled|Expired), currentPeriodEnd, cancelAtPeriodEnd, scheduledPlanId?, autoRenew: Boolean`.

## 4. State model

```kotlin
@Immutable data class PlansUiState(
    val plans: ImmutableList<PlanCardUi> = persistentListOf(),
    val currentPlanId: String? = null,
    val subscription: SubscriptionUi? = null,          // status, renews/ends date, scheduled change
    val focusedIndex: Int = 0,                         // pager; starts at the plan suggested by `source` or the next tier up
    val change: ChangeUi? = null,                      // open ChangeSummarySheet
    val busy: Boolean = false,
    val offline: Boolean = false,
)
@Immutable data class PlanCardUi(val id: String, val name: String, val price: String /* "৳1,449 / month" */, val credits: String,
    val grid: ImmutableList<EntitlementCellUi>, val badge: PlanBadge? /* Current | Popular | Scheduled */, val action: PlanAction)
enum class PlanAction { Current, Upgrade, Downgrade, Resume, None }
@Immutable data class EntitlementCellUi(val icon: String, val label: String, val value: String?, val included: Boolean)
@Immutable data class ChangeUi(val kind: ChangeKind /* Upgrade | Downgrade | Cancel | Resume */, val targetPlanId: String?,
    val todayPreview: Money?, val effectiveDate: LocalDate?, val creditsDelta: Credits?)

sealed interface PlansIntent {
    data class Focus(val index: Int) : PlansIntent
    data class ActionTapped(val planId: String) : PlansIntent
    data object ConfirmChange : PlansIntent
    data object DismissChange : PlansIntent
    data object CancelSubscription : PlansIntent
    data object ResumeSubscription : PlansIntent
}
sealed interface PlansEffect { data class Navigate(val route: Any) : PlansEffect; data class Snackbar(val message: String) : PlansEffect
    data class Announce(val message: String) : PlansEffect }
```

**Flows** (all server-authoritative):

| From → To | Behavior |
|-----------|----------|
| Bronze → Silver/Gold | `ChangeSummarySheet` (price, credits, renewal date), then `Navigate(CheckoutRoute(PaymentPurpose.Subscription, planId))` |
| Paid → higher (upgrade) | The sheet shows the **proration preview**: `ProrationPreview` = (target − current price) × remaining days ÷ period days, rounded up to whole taka, labelled "about". Then Checkout. The intent amount from the server is authoritative, and the gateway page shows the final amount. If the server's amount differs from the preview by more than ৳1, Checkout shows the server value before Pay. |
| Paid → lower (downgrade) | The sheet shows "Changes on ⟨period end⟩, credits until then unchanged". `BillingRepository.changePlan(planId)` schedules the change. No payment. |
| **Cancel** | `CancelSheet` is **one** sheet with **plain copy**: what you keep (top-up credits, history), and when it ends. Two equal-weight buttons: "Keep plan" (ghost) and "Cancel at period end" (`danger` text). Then `BillingRepository.cancel()`. **No retention offers, no countdowns, no guilt copy.** |
| Resume (`cancelAtPeriodEnd` or a scheduled downgrade) | `BillingRepository.resume()` |

## 5. UI composition (wireframe-agnostic; 55/35/10)

> Screen root is `KScreen`. Plan cards are `KPlanCard` fed with primitives (name, price label, `KEntitlement` list) built in the ViewModel mapper.

- `PlanPager`: a `HorizontalPager` of `PlanCard`s with peeking neighbors.
- **Current plan:** a `brandStrong` hero card (fold top-start) with a `CurrentPlanMarker` knot.
- **Other plans:** `surface` cards with a `brand` outline.
- **Card content:**
  - Name (Title).
  - Price (Display, BDT, VAT-inclusive) and credits.
  - `EntitlementGrid`: icon cells with a value, with a check-knot for included and a muted dash for excluded. Leads with the three Notion feature rows (Text · Image · Video: Bronze ✓✗✗, Silver ✓✓✗, Gold ✓✓✓), then model tiers (Lite/Standard/Frontier glyphs), concurrency, images, docs, agents, Weave, devices, and history.
- **The focused card's action button is the single accent element**, labelled "Upgrade" or "Choose". Downgrade is a brand button, and "Current" is a disabled label.
- A subscription status row under the pager reads "Renews 12 Dec" / "Ends 12 Dec" / "Changes to Silver on 12 Dec" / "Payment due". The Cancel link is a ghost text button that is always visible on paid plans, never hidden.

## 6. Interactions and states

| Interaction / state | UI |
|---------------------|----|
| Swipe pager | Focus the plan. Page indicator knots below. Alternative: previous/next buttons and a list mode at font scale ≥ 1.5. |
| Opened with `source=…` | The pager initially focuses the plan that unlocks the blocked feature (e.g., `source=model_frontier` → Gold). |
| Loading | Skeleton cards |
| Offline | Cached plans with a stale caption. Actions are disabled with a banner. |
| `PastDue` | Banner: "Payment due · Renew" → Checkout for the current plan |
| Scheduled downgrade | The badge "Scheduled" appears on the target. The current card shows the "Resume current plan" action. |
| Error on `changePlan` / `cancel` / `resume` | Snackbar with retry. State is refreshed from the server. |

## 7. Data and dependencies

- `CatalogRepository.plans()`
- `BillingRepository.subscription / changePlan / cancel / resume`
- `ConfigRepository.config` (billing mode for D-01, VAT copy)
- **Endpoints:** `GET /v1/plans`, `GET /v1/billing/subscription`, `POST /v1/billing/subscription/change|cancel|resume` (Idempotency-Key via `:core:data`)
- **Navigation:** `CheckoutRoute` (wallet), `WalletRoute`

## 8. Accessibility and localization

- Each card is a merged semantics group: "Gold, 1,449 taka per month, 18,000 credits, includes Frontier models, 4 parallel replies…". The grid is also readable cell by cell.
- The pager has a "Plan 2 of 3" announcement and custom actions for next and previous.
- Prices and dates are localized (bn digits, lakh grouping, `d MMM` in the bn locale). Plan names come from the server, already localized via `Accept-Language`.

## 9. Performance

- Cards are `@Immutable` and pre-mapped by `EntitlementGridMapper` off the main thread when plans change. The pager keeps 1 neighbor composed.
- There is no image loading. Plan glyphs are vector icons.

## 10. Security and abuse

- Prices are **never hard-coded**. They come only from the server, and Checkout re-reads them.
- No dark patterns:
  - Cancel is always reachable within 2 taps from You → Plans.
  - The copy is reviewed against Play's subscriptions policy (02 §24).
- Plan changes go through server endpoints with idempotency keys. No client-side entitlement change happens until the server confirms.

## 11. Analytics

| Event | Properties |
|-------|------------|
| `paywall_view` | `source` (e.g., `you`, `model_frontier`, `image_limit` (→ Silver), `video_locked` (→ Gold), `agent_cap`, `weave`, `low_credits`) |
| `plan_focus` | `plan_id` |
| `plan_change_start` | `kind`, `from`, `to`, `source` |
| `plan_change_result` | `kind`, `result` |
| `subscription_cancel` | `days_left_bucket` |
| `subscription_resume` | — |

## 12. Tests and acceptance checklist

- [ ] `ProrationPreview`:
  - Upgrade ৳449 → ৳1,449 with 15 of 30 days left gives ৳500.
  - 0 days left gives ৳0.
  - Rounding always goes up to whole taka.
  - Downgrade gives `null`.
- [ ] `EntitlementGridMapper` covers every entitlement and marks exclusions.
- [ ] Action mapping: current gets `Current`, a higher rank gets `Upgrade`, a lower rank gets `Downgrade`, and the cancelled current plan gets `Resume`.
- [ ] Bronze → Gold: the confirm navigates to `CheckoutRoute(Subscription, "gold")`. Downgrade calls `changePlan` and **does not** navigate to Checkout.
- [ ] Cancel: one sheet, two equal-weight buttons, then `cancel()` called once. Snackbar plus status updated to "Ends ⟨date⟩".
- [ ] `source=model_frontier` focuses the plan that includes Frontier.
- [ ] Screenshots: Bronze user, Silver user, scheduled downgrade, past due, cancel sheet, change sheet with proration, offline, in light/dark × en/bn × font 1.0/2.0 (list mode at 2.0).
- [ ] TalkBack: card summaries and pager actions work. Cancel is reachable without swiping.
