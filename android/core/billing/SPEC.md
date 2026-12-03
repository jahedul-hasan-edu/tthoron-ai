# :core:billing — Implementation Spec

> Folder: `android/core/billing/` · Parent: 02 §19, §17 (APP-SEC-12), 00 §7 (D-01), 01 §4.13 · Screens: used by APP-SCR-21, 22 · Backlog: APP-111, APP-112 · Status: Draft v0.1

## 1. Purpose & scope

**Owns:**
- **`PaymentLauncher`:** opens gateway checkout (bKash, Nagad, SSLCommerz) in **Custom Tabs**, never a WebView. It also detects the return-without-redirect case.
- **`PlayBillingAdapter`** (conditional on D-01): `BillingClient` lifecycle, product details for backend-provided Play product IDs, the purchase flow, and surfacing purchase tokens for **server-side verification and acknowledgement**.

**Does NOT own:**
- Creating or polling payment intents (`BillingRepository` in `:core:data`).
- Screens (`:feature:wallet`, `:feature:plans`).
- Prices: prices **always come from the backend** (`/plans`, `/products`). Play `ProductDetails` are used only to launch the flow and to show the store price when D-01 mandates Play.
- Acknowledging or consuming Play purchases. **The client never acknowledges.** The server acknowledges or consumes via the Play Developer API.

**Dependencies:** `:core:common`, `:core:model` (`PaymentGateway`, `PaymentIntent`, `Product`, `Plan`), `androidx.browser`, Play Billing Library (latest major), `lifecycle-process`.

## 2. Package & file layout

```
ai.tthoron.core.billing/
  launcher/   PaymentLauncher.kt (interface), CustomTabsPaymentLauncher.kt, rememberPaymentLauncher.kt, CheckoutUrlPolicy.kt
  play/       PlayBillingAdapter.kt, PlayBillingAdapterImpl.kt, PlayProductMapper.kt, PlayPurchase.kt, BillingConnection.kt
  di/         BillingModule.kt (binds Play impl or NoOp by BuildConfig.PLAY_BILLING_ENABLED / remote flag)
```

## 3. Public API

```kotlin
sealed interface LaunchResult { data object Launched : LaunchResult; data class Rejected(val reason: String) : LaunchResult }
interface PaymentLauncher {
    fun launch(activity: Activity, checkoutUrl: String, allowedHosts: Set<String>): LaunchResult
}
@Composable fun rememberPaymentLauncher(onReturnedWithoutRedirect: () -> Unit): PaymentLauncher
// ↑ fires when the app resumes after a launch and no /pay/return App Link arrived within 1.5 s → feature navigates to PaymentResultRoute(intentId) to poll

interface PlayBillingAdapter {
    val available: StateFlow<Boolean>                                   // connected + feature supported
    val purchases: SharedFlow<PlayPurchase>                             // PURCHASED (not PENDING) from listener or recovery query
    suspend fun productDetails(playProductIds: List<String>): Outcome<Map<String, PlayProductInfo>>
    suspend fun launch(activity: Activity, playProductId: String, offerToken: String?, obfuscatedAccountId: String): Outcome<Unit>
    suspend fun recoverUnverified(): List<PlayPurchase>                 // queryPurchasesAsync on start/resume
}
data class PlayPurchase(val purchaseToken: String, val productId: String, val orderId: String?, val isSubscription: Boolean, val purchaseTimeMs: Long)
data class PlayProductInfo(val productId: String, val formattedPrice: String, val priceMicros: Long, val currency: String, val offerTokens: List<String>)
```

`:core:data` (`BillingRepository` impl) collects `purchases` and `recoverUnverified()`, then calls `POST /v1/billing/play/verify { purchase_token, product_id }` with an `Idempotency-Key` equal to the purchase token. The server acknowledges or consumes.

## 4. State model

| Component | State |
|-----------|-------|
| `CustomTabsPaymentLauncher` | `pendingLaunchAt: Instant?`, set on launch and cleared when the App Link arrives or the fallback fires |
| `PlayBillingAdapterImpl` | `BillingConnection` state: Disconnected · Connecting · Connected · Unavailable(code). `available` flow. In-flight launch guard (one at a time). |

## 5. UI composition

N/A. There are no screens here.

- The Custom Tab toolbar color is `KColors.brandStrong` (light and dark color scheme params), with the title shown and the share menu hidden.

## 6. Interactions & states

### 6.1 Gateway checkout (bKash, Nagad, SSLCommerz)
1. The feature calls `BillingRepository.createIntent(purpose, refId, gateway)` and gets `{intentId, checkoutUrl}`.
2. **`CheckoutUrlPolicy`:**
   - Requires an `https` scheme.
   - The host must be in `allowedHosts`, which comes from `ClientConfig` (the gateway hosts the backend publishes).
   - No userinfo. Length ≤ 4 KB.
   - On failure: `Rejected` and the feature shows an error. **Never** open an arbitrary URL.
3. **Launch:** `CustomTabsIntent.Builder().setShowTitle(true).setShareState(SHARE_STATE_OFF).setUrlBarHidingEnabled(false).setDefaultColorSchemeParams(…)`.
   - If no browser supports Custom Tabs, fall back to an `ACTION_VIEW` browser intent with `CATEGORY_BROWSABLE`, **excluding our own package**.
   - Never a WebView (APP-SEC-12).
4. **Return:** the gateway redirects to `https://{host}/pay/return?intent=…`. The verified App Link opens `PaymentResultRoute(intentId)` (`:core:navigation`), which polls `GET /payments/intents/{id}` with backoff 1, 2, 3, 5 … ≤ 60 s.
5. **Closed tab or abandoned payment:** on `ON_RESUME` after a launch, with no App Link within 1.5 s, `onReturnedWithoutRedirect()` fires. The feature navigates to the result screen for the same intent, and the backend says pending, cancelled, or succeeded.
6. **Never** decide success on the client. Success is the backend intent status `succeeded` (01 §4.13).

### 6.2 Play Billing (only if D-01 requires it; otherwise bound to a no-op with `available = false`)
- **Connection:** `BillingClient.newBuilder(ctx).setListener(listener).enablePendingPurchases(PendingPurchasesParams.newBuilder().enableOneTimeProducts().build()).enableAutoServiceReconnection().build()`. It connects lazily on the first `productDetails`/`launch` call and disconnects on process stop.
- **Products:** the backend's `Plan` and `Product` carry `play_product_id` (subscriptions) and `play_offer_id`. `productDetails` queries both `SUBS` and `INAPP`.
- **Launch:**
  - `obfuscatedAccountId` = SHA-256(workspaceId) hex (no PII), so the server can bind the purchase to the workspace.
  - One launch at a time. A concurrent call returns `Conflict("billing.in_progress")`.
- **Listener:**
  - `PURCHASED` purchases are emitted on `purchases`.
  - `PENDING` are ignored; they appear later via recovery.
  - `USER_CANCELED` is silent.
  - Errors map to `AppError.Unknown("play.<code>")`.
- **Recovery:** `recoverUnverified()` on app start and on Wallet resume runs `queryPurchasesAsync` for SUBS and INAPP and returns purchases **not yet acknowledged**. The data layer re-verifies them idempotently.
- **No client-side `acknowledgePurchase`/`consumeAsync`.** The server uses the Play Developer API (`purchases.subscriptions.acknowledge` / `purchases.products.consume`). An unacknowledged purchase auto-refunds after 3 days, so verification retries are mandatory (handled by WorkManager in `:core:data`).

## 7. Data & dependencies

- `allowedHosts` comes from `ClientConfig` (`:core:model`), fetched through `ConfigRepository`.
- Endpoints (via `:core:data`, not called here): `POST /payments/intents`, `GET /payments/intents/{id}`, `POST /billing/play/verify`.
- Flags: `BuildConfig.PLAY_BILLING_ENABLED`, plus `ClientConfig` gateway visibility (hidden methods disappear in the picker).

## 8. Accessibility & localization

- Custom Tabs inherit the system accessibility features.
- Play's purchase sheet is system UI.
- `PlayProductInfo.formattedPrice` is shown only when Play is mandated. Otherwise prices are BDT from the backend, formatted by `BdtFormatter`.

## 9. Performance

- Custom Tabs: call `CustomTabsClient.warmup(0)` and `mayLaunchUrl(checkoutUrl)` as soon as the intent is created, before the user taps "Pay". This cuts gateway load time.
- `BillingClient` connects only on demand. There is no cost at app start unless recovery is needed (one query per start, debounced to 10 min).

## 10. Security & abuse

- **APP-SEC-12:** Custom Tabs only. The return is a verified App Link. Success is backend-verified. The URL policy is enforced.
- Idempotency: `createIntent` uses a client UUIDv7 key persisted with the pending checkout (in `:core:data`). Play verification uses the purchase token as its key.
- No payment instrument data ever touches the app; gateways host the card and MFS entry. `FLAG_SECURE` is applied by the features via the `:core:ui` `SecureScreen {}` wrapper.
- No logging of checkout URLs (they contain gateway session IDs) or purchase tokens.

## 11. Analytics

The feature emits `checkout_start{gateway}` on `Launched`. The result screen emits `checkout_success|fail|pending{gateway}`. Play uses `gateway = play`.

## 12. Tests & acceptance checklist

- [ ] `CheckoutUrlPolicy` rejects `http`, unknown hosts, userinfo, `javascript:`, oversized URLs, and accepts `https` on an allowlisted host.
- [ ] With no Custom Tabs browser, the launcher uses a browser `ACTION_VIEW` and never resolves to our own app.
- [ ] Return-without-redirect fires once after resume when no App Link arrives within 1.5 s, and not at all when one does (Robolectric lifecycle test).
- [ ] Play (fake `BillingClient`): connect/retry, a PURCHASED event is emitted once, PENDING is not emitted, user cancel is silent, and a concurrent launch is rejected.
- [ ] Recovery returns unacknowledged purchases only. **No code path calls `acknowledgePurchase` or `consumeAsync`** (detekt forbidden-call rule).
- [ ] The DI binding is the no-op when `PLAY_BILLING_ENABLED = false` and `available` stays false.
