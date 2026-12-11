# :feature:wallet — Implementation Spec

> Folder: `android/feature/wallet/` · Parent: 02 §7, §9, §17, §19 · Product: 00 §5–§7 · Screens: APP-SCR-19 (Wallet), APP-SCR-21 (Checkout), APP-SCR-22 (Payment result) + Receipts · Backlog: APP-111, APP-112, APP-207 · Status: Draft v0.1

## 1. Purpose and scope

**Owns:**
- **Wallet**:
  - Balance, and a bucketed **Credit Stitch Meter** with expiry knots.
  - Ledger (paged).
  - Top-up packs, plus a custom amount (minimum purchase **৳5**).
  - Pending-payment banner.
  - Receipts and invoices, with PDF via signed URL.
- **Checkout**:
  - Summary with the VAT line.
  - Payment method tiles.
  - Pay, through `PaymentLauncher` (Custom Tabs).
  - The Play Billing branch (D-01).
- **Payment result**: server-verified polling, then Success, Pending, or Failed.

Checkout and result are reused by `:feature:plans` through `CheckoutRoute(PaymentPurpose.Subscription, planId)`.

**Does not own:**
- Plan comparison (`:feature:plans`).
- Gateway SDKs and Custom Tabs plumbing (`:core:billing`).
- Intent creation and idempotency-key persistence (`:core:data` `BillingRepository`).
- The App Link mapping `/pay/return?intent=` → `PaymentResultRoute` (`:core:navigation`, `:app`).

## 2. Package and file layout

```
ai.tthoron.feature.wallet/
├── navigation/WalletNavigation.kt               # walletScreen(), checkoutScreen(), paymentResultScreen()
├── wallet/{WalletContract, WalletViewModel, MeterMapper}.kt     # MeterMapper: pure Wallet → MeterUi
├── wallet/ui/{WalletScreen, WalletContent}.kt
│   └── components/{BalanceHeader, BucketMeter, LedgerRow, LedgerDetailSheet, TopUpSheet, PackCard, ReceiptRow, PendingBanner}.kt
├── checkout/{CheckoutContract, CheckoutViewModel, VatCalculator}.kt
├── checkout/ui/{CheckoutScreen, CheckoutContent}.kt
│   └── components/{OrderSummaryCard, MethodTile, PayButton}.kt
├── result/{PaymentResultContract, PaymentResultViewModel, PollSchedule}.kt   # PollSchedule: pure delay sequence
└── result/ui/{PaymentResultScreen, PaymentResultContent, CreditsStitchInAnimation}.kt
```

## 3. Public API

```kotlin
fun NavGraphBuilder.walletScreen(navigator: AppNavigator)          // WalletRoute
fun NavGraphBuilder.checkoutScreen(navigator: AppNavigator)        // CheckoutRoute(purpose, refId)
fun NavGraphBuilder.paymentResultScreen(navigator: AppNavigator)   // PaymentResultRoute(intentId)
```

**Contract additions:**

```kotlin
interface BillingRepository {                                       // + android/SPEC §5
    fun pendingIntents(): Flow<List<PaymentIntent>>                 // intents created on this device not yet terminal (Room)
    suspend fun invoicePdfUrl(invoiceId: String): Outcome<String>   // fresh signed URL (short TTL)
    suspend fun verifyPlayPurchase(productId: String, purchaseToken: String): Outcome<PaymentIntent> // D-01 branch → POST /v1/billing/play/verify
}
```

- `ClientConfig` must expose:
  - `billingMode: BillingMode { Gateways, PlayBilling }`
  - `hiddenGateways: Set<PaymentGateway>`
  - `vatRateBps: Int` (e.g., 1500 = 15%; *value to be confirmed*, D-04)
  - `lowCreditThreshold` (default 10%)
- `PaymentGateway` must include `Bkash, Nagad, SslCommerz, GooglePlay`.
- `PaymentIntent` must expose `id, status (Created|Pending|Review|Succeeded|Failed|Cancelled|Expired|Refunded|PartiallyRefunded), amount: Money, credits: Credits?, checkoutUrl?, gateway`. `Review` renders as Pending; `Refunded`/`PartiallyRefunded` appear only in history.

**Shared UI helpers:** `SecureScreen { }` and `Modifier.obscuredTouchGuard()` from **`:core:ui`** (canonical home; see core/ui SPEC §3). No `:core:security` dependency.

## 4. State model

```kotlin
// wallet
@Immutable data class WalletUiState(
    val balance: Credits? = null,
    val meter: MeterUi = MeterUi(),                       // segments in consumption order (00 §6.4)
    val low: Boolean = false,                             // ≤ lowCreditThreshold of plan credits
    val pending: ImmutableList<PendingPaymentUi> = persistentListOf(),
    val packs: ImmutableList<PackUi> = persistentListOf(),
    val section: WalletSection = WalletSection.Ledger,    // Ledger | Receipts
    val refreshing: Boolean = false,
    val offline: Boolean = false,
    val stale: Boolean = false,
)
@Immutable data class MeterUi(val segments: ImmutableList<MeterSegment> = persistentListOf(), val periodUsedFraction: Float? = null)
@Immutable data class MeterSegment(val bucket: BucketKind /* Daily, Plan, Promo, TopUp */, val amount: Credits, val fraction: Float,
                                   val expiresAt: Instant?, val expiringSoon: Boolean /* ≤ 7 days */)
// ledger: Flow<PagingData<LedgerRowUi>>, receipts: Flow<PagingData<ReceiptRowUi>> exposed separately, cachedIn(viewModelScope)
sealed interface WalletIntent { data object Refresh : WalletIntent; data object OpenTopUp : WalletIntent; data class PackSelected(val productId: String) : WalletIntent; data class CustomAmountEntered(val taka: Int) : WalletIntent /* ≥ 5, whole taka */
    data class SectionSelected(val section: WalletSection) : WalletIntent; data class LedgerTapped(val entryId: String) : WalletIntent
    data class ReceiptTapped(val invoiceId: String) : WalletIntent; data class PendingTapped(val intentId: String) : WalletIntent
    data object OpenPlans : WalletIntent }
sealed interface WalletEffect { data class Navigate(val route: Any) : WalletEffect; data class ShowSheet(val sheet: WalletSheet) : WalletEffect // TopUp | LedgerDetail(id)
    data class OpenUrl(val url: String) : WalletEffect; data class Snackbar(val message: String) : WalletEffect }

// checkout
@Immutable data class CheckoutUiState(
    val purpose: PaymentPurpose, val refId: String,
    val item: OrderItemUi? = null,                        // title, credits?, period?, price: Money, vat: Money, total: Money
    val methods: ImmutableList<MethodTileUi> = persistentListOf(), // filtered by hiddenGateways; Play-only when billingMode = PlayBilling
    val selected: PaymentGateway? = null,
    val phase: CheckoutPhase = CheckoutPhase.Idle,        // Idle | CreatingIntent | Launching | AwaitingReturn(intentId)
    val error: ErrorUx? = null,
)
sealed interface CheckoutIntent { data class MethodSelected(val gateway: PaymentGateway) : CheckoutIntent; data object Pay : CheckoutIntent
    data object Resumed : CheckoutIntent /* lifecycle ON_RESUME */; data object Back : CheckoutIntent }
sealed interface CheckoutEffect { data class LaunchCheckout(val url: String) : CheckoutEffect          // PaymentLauncher (Custom Tabs)
    data class LaunchPlayPurchase(val productId: String) : CheckoutEffect                                // :core:billing PlayBillingAdapter.launch
    data class Navigate(val route: Any, val replace: Boolean = true) : CheckoutEffect }

// result
@Immutable data class PaymentResultUiState(val intentId: String, val phase: ResultPhase = ResultPhase.Verifying, val elapsedSec: Int = 0)
sealed interface ResultPhase { data object Verifying : ResultPhase; data class Success(val added: Credits?, val newBalance: Credits?, val planName: String?) : ResultPhase
    data object Pending : ResultPhase; data class Failed(val reason: ErrorUx?, val retryable: Boolean) : ResultPhase }
sealed interface PaymentResultIntent { data object Done : PaymentResultIntent; data object TryAgain : PaymentResultIntent; data object OtherMethod : PaymentResultIntent }
```

### 4.1 Payment flow and state machine

```
Checkout.Idle ─Pay→ CreatingIntent ─Ok(intent)→ Launching ─→ AwaitingReturn(intentId)  [intentId saved in SavedStateHandle]
      │                 └─Err→ Idle + error (rate_limited "Too many pending payments", provider down → method hidden on next /config)
      │
      ├─ App Link /pay/return?intent=… ─────────────────────┐
      └─ ON_RESUME while AwaitingReturn (tab closed) ───────┴→ Navigate(PaymentResultRoute(intentId), replace)

PaymentResult.Verifying: poll BillingRepository.intent(id) on PollSchedule = [1,2,3,5,5,5,…] s, until Σ ≥ 60 s
   Succeeded → Success (refresh wallet; stitch-in animation; success haptic)
   Failed | Cancelled | Expired → Failed
   Created | Pending | Review after 60 s → Pending ("We'll notify you"; push payment_result resolves it; Wallet PendingBanner)
```

- **The client never decides success on its own.** Only `PaymentIntent.status == Succeeded` from the server counts. Redirect query parameters are ignored, except for `intent`, which is used for lookup.
- **Polling** runs in `viewModelScope` and stops on leave. Coming back to the screen resumes from the current elapsed time.
- **Pending intents** are re-checked on every Wallet open and app foreground (`:core:data`).
- **Play Billing branch** (`billingMode == PlayBilling`):
  1. The method list is a single "Google Play" tile.
  2. Pay emits `LaunchPlayPurchase(productId)`.
  3. `PlayBillingAdapter.launch(...)` (`:core:billing`) completes, and its `purchases` flow yields the `purchaseToken`.
  4. `verifyPlayPurchase` returns an intent, and the flow goes to `PaymentResultRoute(intent.id)` with the same polling.
  - **Acknowledgement is server-side only.**

## 5. UI composition (wireframe-agnostic; 55/35/10)

- **Wallet:**
  - Every screen root is `KScreen`. The design system takes primitives only: segments come from `Wallet.toMeterSegments()` (`:core:ui`).
  - `BalanceHeader` on a `brandStrong` card (fold top-start): the balance in Display type, then `BucketMeter` (a `KCreditMeter` whose segments are tonal brand shades).
  - Expiry knots (`accentStrong` dots) mark segments expiring within 7 days. The caption reads, for example, "1,200 expire in 3 days".
  - `PendingBanner` (`KBanner`) when there are pending payments.
  - **"Top up" is the single accent primary.** "Plans" is a brand button.
  - `KSegmented` switches Ledger / Receipts. `LedgerRow` shows a kind icon (grant, debit, refund, expire, adjust, reversal), a short label, a signed amount (+ in `success`, − in `ink`), and a time.
- **TopUpSheet:** `PackCard`s showing credits in Title type and the BDT price, with a bonus % badge (`brandSurface`). VAT-inclusive. Below the packs, a **custom amount** field (numeric, whole taka) shows the credits it buys (10 per ৳1) and any gateway fee; amounts under ৳5 disable Pay with the inline error "Minimum top-up is ৳5".
- **Checkout:**
  - `OrderSummaryCard` (`surface`): item, period or credits, price, **VAT line**, total.
  - `MethodTile` grid (bKash · Nagad · Card/Other), with a logo only where merchant brand guidelines allow it, otherwise a glyph and name. The selected tile gets a `brand` outline plus a check knot.
  - `PayButton` (accent, `obscuredTouchGuard`) reads "Pay ৳449".
- **Payment result:**
  - Success: the `CreditsStitchInAnimation`, where the stitch runs from the amount into the meter.
  - Pending: a stitch-ring clock with "We'll notify you".
  - Failed: an icon, a ≤ 6-word title, then Try again (accent) and Other method (ghost).
  - Reduced motion turns the animation into a crossfade.

## 6. Interactions and states

| State | UI |
|-------|----|
| Wallet loading | Skeleton balance and meter (shown after > 150 ms) |
| Low credits | The meter fill turns `accent`, and a nudge chip reads "Running low · Top up" |
| Offline | Cached wallet with a "stale" caption. Top up and Pay are disabled with the offline banner. |
| Ledger empty | "No activity yet" |
| Ledger tap | `LedgerDetailSheet`: kind, amount, balance after, reference. A debit links to its thread (`ThreadRoute`). |
| Receipt tap | `invoicePdfUrl`, then `OpenUrl` (Custom Tab). Errors show a snackbar retry. |
| Gateway hidden (outage) | Its tile is removed. If none remain: "Payments paused" state with Retry. |
| `rate_limited` on Pay | "Too many pending payments" + a link to the pending list |
| Process death during AwaitingReturn | `SavedStateHandle` restores `intentId`. ON_RESUME navigates to the result screen. |
| Back from result (Success) | Returns to the origin: Wallet, or Plans → You (`popUpTo` checkout) |

## 7. Data and dependencies

- `WalletRepository.wallet / ledger / refresh`
- `BillingRepository.createIntent / intent / pendingIntents / invoices / invoicePdfUrl / verifyPlayPurchase`
- `CatalogRepository.products / plans`
- `ConfigRepository.config`
- `:core:billing`: `PaymentLauncher` (Custom Tabs) and `PlayBillingAdapter`
- **Endpoints** (via `:core:data`):
  - `GET /v1/credits/wallet`, `GET /v1/credits/ledger`
  - `GET /v1/products`
  - `POST /v1/payments/intents` (Idempotency-Key generated and persisted by `:core:data` per attempt), `GET /v1/payments/intents/{id}`
  - `GET /v1/billing/invoices`, `GET /v1/billing/invoices/{id}`
  - `POST /v1/billing/play/verify`
- **`VatCalculator`** (pure): `vat = round(total × rate / (10000 + rate))` in poisha, for display. The server invoice is authoritative.

## 8. Accessibility and localization

- Balance: "Balance 4,520 credits". The meter is announced as a list ("Plan credits 3,000, top-up credits 1,520, 1,200 expiring in 3 days"). An accessible data-table alternative is available on long-press.
- Method tiles are radio-group semantics. Pay reads "Pay 449 taka with bKash".
- Result phases are announced politely ("Verifying payment", "Payment successful, 5,000 credits added").
- Money format: `৳1,449` (en) and `৳১,৪৪৯` with lakh grouping in bn (`৳১,০০,০০০`). Credits use the same grouping. All formatting goes through the shared formatter in `:core:ui`.

## 9. Performance

- Wallet renders from Room instantly. The network refresh runs in parallel (stale-while-revalidate).
- `MeterMapper` is a pure, allocation-light function, memoized by wallet `version`.
- The ledger and receipts paging uses `pageSize = 30` with `key = id`.
- The stitch-in animation runs in the draw phase (`drawBehind` with an animated phase), so it causes no recomposition.

## 10. Security and abuse

| Ref | Control |
|-----|---------|
| APP-SEC-07 | Checkout and Payment result are wrapped in `:core:ui` `SecureScreen` (`FLAG_SECURE`) |
| APP-SEC-10 | `PayButton` uses `obscuredTouchGuard` (tapjacking) |
| APP-SEC-12 | Custom Tabs only, never a WebView. Success comes only from backend verification. |
| — | Pay is disabled during `CreatingIntent` and `Launching`. The idempotency key makes retries after a crash safe. Double taps are ignored. |
| — | No prices are hard-coded. Everything comes from `/plans` and `/products`. Hidden gateways are respected. |
| APP-SEC-18 | No intent payloads or URLs in logs or analytics. Signed invoice URLs are never persisted. |

## 11. Analytics

| Event | Properties |
|-------|------------|
| `wallet_view` | `low`, `pending_count` |
| `topup_sheet_view` | — |
| `pack_select` | `product_id` |
| `custom_amount_select` | `amount_bucket` (5–49, 50–99, 100+) |
| `checkout_start` | `purpose`, `gateway` |
| `checkout_success` / `checkout_fail` / `checkout_pending` | `purpose`, `gateway`, `elapsed_bucket` |
| `invoice_open` | — |
| `ledger_detail_open` | `kind` |
| `error_shown` | `code` |

## 12. Tests and acceptance checklist

- [ ] `PollSchedule` yields 1, 2, 3, 5, 5… and stops once Σ ≥ 60 s. The result VM maps each status correctly (fake clock).
- [ ] The result VM **never** reaches `Success` without a `Succeeded` intent from the repository. A tampered return URL with `status=success` is ignored.
- [ ] Checkout: `Pay` → `createIntent` → `LaunchCheckout(url)` → phase `AwaitingReturn(id)` saved. Recreating the VM restores it, and `Resumed` navigates to the result.
- [ ] Double `Pay` taps create exactly one intent.
- [ ] `billingMode = PlayBilling` shows only the Play tile. A purchase token calls `verifyPlayPurchase`, then the result route.
- [ ] Hidden gateways are excluded. With all hidden, the "Payments paused" state shows.
- [ ] `VatCalculator`: ৳449 at 15% gives a VAT of ৳58.57 (5857 poisha), rounded half-up. Edge case 0%.
- [ ] `MeterMapper`: segment order follows consumption order, fractions sum to 1, and the expiring-soon flag is set at ≤ 7 days.
- [ ] Instrumented: `FLAG_SECURE` is set on Checkout and Result (window flags assertion). `filterTouchesWhenObscured` is true on Pay.
- [ ] Screenshots: wallet (normal, low, pending, offline/stale, empty ledger), top-up sheet, checkout (gateways, Play-only, paused), result (verifying, success, pending, failed), in light/dark × en/bn × font 1.0/2.0.
- [ ] TalkBack: the meter list reading, radio semantics, and result announcements work.
