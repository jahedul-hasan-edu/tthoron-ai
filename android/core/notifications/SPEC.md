# :core:notifications — Implementation Spec

> Folder: `android/core/notifications/` · Parent: 02 §20, 01 §4.18 · Backlog: APP-205 · Status: Draft v0.1

## 1. Purpose & scope

**Owns:**
- `TthoronMessagingService` (FCM).
- Notification channels.
- Rendering localized notifications from **ID-only payloads**.
- Push-token handoff.
- The in-context `POST_NOTIFICATIONS` permission helper.
- `NotificationTarget` (the tap destination) and foreground suppression with an in-app event stream.

**Does NOT own:**
- Uploading the token to the backend: `PushTokenSink` is implemented in `:core:data` (`PUT /v1/devices/current/push-token`).
- Mapping targets to routes: `:app` owns `NotificationTarget → route`.
- Quiet hours: those are server-side (01 §4.18).

**Dependencies:** `:core:common`, `:core:model`, Firebase Messaging, `androidx.core` (`NotificationCompat`), `lifecycle-process`.

## 2. Package & file layout

```
ai.tthoron.core.notifications/
  TthoronMessagingService.kt      onNewToken / onMessageReceived
  Channels.kt                     channel ids, creation (idempotent), importance
  PushPayload.kt                  wire format parser (data-only)
  NotificationRenderer.kt         builds NotificationCompat from payload + string resources
  NotificationTarget.kt           sealed targets + Intent extras encoding
  PushTokenSink.kt                interface (impl in :core:data)
  ForegroundPresence.kt           tracks visible screen key for suppression
  InAppNotifications.kt           SharedFlow for foreground events
  permission/ NotificationPermission.kt, rememberNotificationPermissionRequest.kt, AskPolicy.kt
res/        drawable/ic_notification_knot.xml (monochrome), values{,-bn}/strings.xml
```

## 3. Public API

```kotlin
object Channels { const val JOBS = "jobs"; const val BILLING = "billing"; const val SECURITY = "security"; fun ensure(context: Context) }
interface PushTokenSink { suspend fun upload(token: String) }                    // :core:data, retried by WorkManager
sealed interface NotificationTarget {
    data class Thread(val conversationId: String) : NotificationTarget
    data class Image(val imageId: String) : NotificationTarget
    data class Docs(val conversationId: String, val fileId: String) : NotificationTarget
    data class PaymentResult(val intentId: String) : NotificationTarget
    data object Wallet : NotificationTarget
    data object Security : NotificationTarget
    companion object { const val EXTRA = "tt.notification_target"; fun fromIntent(intent: Intent): NotificationTarget? }
}
interface InAppNotifications { val events: SharedFlow<PushPayload> }           // emitted instead of a system notification when suppressed
class ForegroundPresence @Inject constructor() { fun enter(key: String); fun exit(key: String); fun isVisible(key: String): Boolean }
enum class AskTrigger { FirstLongJob, FirstPurchase }
@Composable fun rememberNotificationPermissionRequest(onResult: (granted: Boolean) -> Unit): (AskTrigger) -> Unit
object AskPolicy { fun shouldAsk(context: Context, trigger: AskTrigger, asks: Int, permanentlyDenied: Boolean): Boolean } // ≤ 2 asks total
```

## 4. State model

**Wire payload (data-only FCM message; never contains user content):**

```json
{ "type": "job_done|payment_result|low_credits|renewal_reminder|security_alert",
  "sub": "image|doc|…", "conversation_id": "…", "image_id": "…", "file_id": "…", "intent_id": "…",
  "status": "succeeded|failed|pending", "n": "3" }
```

| `type` (+`sub`) | Channel | Title / body (string resources, en/bn) | Target |
|---|---|---|---|
| `job_done` + `image` | Jobs | "Images ready" / "Tap to view" | `Image(imageId)` |
| `job_done` + `doc` | Jobs | "Document ready" / "Ask anything" | `Docs(conversationId, fileId)` |
| `payment_result` (`status`) | Billing | "Payment successful" / "Payment failed" / "Payment pending" | `PaymentResult(intentId)` |
| `low_credits` | Billing | "Credits running low" | `Wallet` |
| `renewal_reminder` (`n` days) | Billing | "Plan renews in N days" | `Wallet` |
| `security_alert` | Security | "New sign-in on another device" | `Security` |

Unknown `type` values are dropped silently (forward compatible).

## 5. UI composition

- The small icon `ic_notification_knot` is monochrome. The accent color is `KColors.brand` (light) as the notification color.
- No large images and no content previews (privacy).
- One notification per `(type, id)`: notification id = `hash(type + id)`, so updates replace instead of stacking. Job notifications for the same conversation are grouped.

## 6. Interactions & states

1. **`onNewToken(token)`:** `PushTokenSink.upload(token)`, enqueued in WorkManager by the data layer with a network constraint. It also runs on every sign-in (the data layer calls `FirebaseMessaging.getToken()`).
2. **`onMessageReceived(msg)`:**
   1. Parse `PushPayload`.
   2. If `ForegroundPresence.isVisible(key)` (e.g., the user is viewing that thread, image grid, or Wallet), emit on `InAppNotifications` instead of posting.
   3. Otherwise render and post if notifications are enabled for that channel.
3. **Tap:**
   - `PendingIntent.getActivity(…, packageManager.getLaunchIntentForPackage(packageName).apply { putExtra(NotificationTarget.EXTRA, encoded); flags = NEW_TASK or CLEAR_TOP }, FLAG_IMMUTABLE or FLAG_UPDATE_CURRENT)`.
   - `:app` decodes the target, maps it to a route, and applies `PendingDeepLink` rules if the user is signed out or the app is locked.
4. **Permission (API 33+):**
   - Ask **in context** only: after the first long job (image or doc started) or after the first purchase.
   - At most 2 asks in total. After a permanent denial, show a one-line chip linking to the app notification settings (`Settings.ACTION_APP_NOTIFICATION_SETTINGS`).
   - API < 33: no-op.
   - Never ask at launch.
5. **Channels:**
   - Created at app start (idempotent, cheap).
   - Importance: Jobs = DEFAULT, Billing = DEFAULT, Security = HIGH.
   - Users control them in system settings. `:feature:settings` deep-links per channel.
6. **Sign-out:** `FirebaseMessaging.deleteToken()` (called by `:core:data`), plus `NotificationManagerCompat.cancelAll()`.

## 7. Data & dependencies

- `PushTokenSink` → `PUT /v1/devices/current/push-token` (01 §6.2).
- `ForegroundPresence` is fed by features through `DisposableEffect(key)`. Keys: `thread:{id}`, `images`, `wallet`, `security`.

## 8. Accessibility & localization

- Titles and bodies are resources in `values/` and `values-bn/`. Plurals use `getQuantityString` (e.g., N days).
- Notifications carry `setCategory` (`CATEGORY_STATUS` for Jobs, `CATEGORY_RECOMMENDATION` for Billing reminders, `CATEGORY_SYSTEM` for Security) so they read sensibly with TalkBack.

## 9. Performance

- `onMessageReceived` must finish in < 2 s: parse, render, post. No network calls inside the service. Anything heavier is enqueued as WorkManager work.
- Channel creation is idempotent and runs once per process.

## 10. Security & abuse

- **Payload contains IDs only.** No prompts, outputs, amounts, phone numbers, or emails.
- `PendingIntent.FLAG_IMMUTABLE` (APP-SEC-09). The launch intent is explicit to our own package.
- `TthoronMessagingService` is `exported=false` with the FCM intent filter (the standard pattern).
- Payloads are validated: IDs must match the UUID regex, otherwise the message is dropped.

## 11. Analytics

N/A. Push opens are not tracked separately. The resulting screens emit their own events.

## 12. Tests & acceptance checklist

- [ ] Each payload in §4 renders the correct channel, title (en and bn), and target. Unknown types and malformed IDs are dropped.
- [ ] Suppression: with `ForegroundPresence` showing `thread:{id}`, a `job_done` for that thread posts nothing and emits `InAppNotifications`.
- [ ] The tap intent is immutable and explicit, and `NotificationTarget.fromIntent` round-trips every target.
- [ ] Permission helper: never prompts on API < 33. Asks at most twice. Permanent denial shows the settings chip.
- [ ] Channel ids and importance are correct. `ensure()` is idempotent.
- [ ] `onNewToken` calls `PushTokenSink.upload` exactly once per token.
