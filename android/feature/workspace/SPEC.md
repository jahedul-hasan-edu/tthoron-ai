# :feature:workspace — Implementation Spec (Phase 3)

> Folder: `android/feature/workspace/` · Parent: 02 §7 · Product: 00 §5 (Team), PRD-F40 · Backend: 01 §4.3 · Screens: APP-SCR-27 · Backlog: APP-301 · Status: Draft v0.1 (Phase 3, behind flag `workspaces`)

## 1. Purpose and scope

**Owns:**
- The **Workspace** screen: workspace switcher, member list with roles, invites (share link and QR), pending invites, the pooled wallet view, per-member credit caps, seat count and seat limit, and leaving the workspace.
- Accepting an invite deep link (`/invite/{token}`), through `InviteRoute(token)`.

**Does not own:**
- Team purchase or seat checkout (`:feature:plans` and `:feature:wallet`).
- The pooled wallet ledger detail (`:feature:wallet`, scoped to the active workspace).
- Scoping data by workspace (`:core:data`, via the active workspace ID).

## 2. Package and file layout

```
ai.tthoron.feature.workspace/
├── navigation/WorkspaceNavigation.kt              # workspaceScreen(), inviteScreen()
├── WorkspaceContract.kt / WorkspaceViewModel.kt
├── invite/{InviteAcceptContract, InviteAcceptViewModel}.kt
├── qr/QrBitmapEncoder.kt                          # ZXing core (encode only), Dispatchers.Default
└── ui/
    ├── WorkspaceScreen.kt / WorkspaceContent.kt
    └── components/{WorkspaceSwitcherSheet, MemberRow, RoleSheet, InviteSheet, QrCard, PooledWalletCard, MemberCapSheet, SeatBar}.kt
```

## 3. Public API

```kotlin
fun NavGraphBuilder.workspaceScreen(navigator: AppNavigator)      // WorkspaceRoute
fun NavGraphBuilder.inviteScreen(navigator: AppNavigator)         // InviteRoute(token)
```

**Contracts used** (canonical):
- `:core:navigation`: `WorkspaceRoute`, `InviteRoute(token)` (App Link `https://<domain>/invite/{token}`).
- `:core:domain`: `WorkspaceRepository` (core/domain §3: `active`, `workspaces`, `switchTo`, `members`, `invites`, `createInvite`, `revokeInvite`, `previewInvite`, `acceptInvite`, `changeRole`, `setMemberCap`, `removeMember`, `leave`).
- `:core:model`: `Workspace`, `WorkspaceMember`, `WorkspaceInvite(id, token, url, workspaceName, inviterName, role, expiresAt)`, `WorkspaceRole { Owner, Admin, Member }`.

The backend endpoints that back these are Phase 3 (BE-301). They are listed in 01 §6.2 under workspaces when added.

## 4. State model

```kotlin
@Immutable data class WorkspaceUiState(
    val active: WorkspaceSummaryUi? = null,                    // name, kind (Personal|Team), my role
    val members: ImmutableList<MemberRowUi> = persistentListOf(),
    val invites: ImmutableList<InviteRowUi> = persistentListOf(),
    val pooled: PooledWalletUi? = null,                         // balance, used this period, per-member top spenders
    val seats: SeatUi? = null,                                  // used, total, atLimit
    val canManage: Boolean = false,                             // Owner|Admin
    val sheet: WorkspaceSheet? = null,                          // Switcher | Invite(qr) | Role(userId) | Cap(userId) | ConfirmRemove(userId) | ConfirmLeave
    val offline: Boolean = false,
)
@Immutable data class MemberRowUi(val userId: String, val name: String, val role: WorkspaceRole, val isMe: Boolean,
                                  val usedThisPeriod: String, val cap: String?, val capFraction: Float?)
sealed interface WorkspaceIntent {
    data object OpenSwitcher : WorkspaceIntent; data class Switch(val workspaceId: String) : WorkspaceIntent
    data class CreateInvite(val role: WorkspaceRole) : WorkspaceIntent; data class ShareInvite(val inviteId: String) : WorkspaceIntent
    data class RevokeInvite(val inviteId: String) : WorkspaceIntent
    data class EditRole(val userId: String) : WorkspaceIntent; data class SetRole(val userId: String, val role: WorkspaceRole) : WorkspaceIntent
    data class EditCap(val userId: String) : WorkspaceIntent; data class SetCap(val userId: String, val cap: Credits?) : WorkspaceIntent
    data class Remove(val userId: String) : WorkspaceIntent; data object ConfirmSheet : WorkspaceIntent; data object DismissSheet : WorkspaceIntent
    data object Leave : WorkspaceIntent; data object AddSeats : WorkspaceIntent; data object OpenPooledWallet : WorkspaceIntent
}
sealed interface WorkspaceEffect { data class ShareText(val text: String) : WorkspaceEffect; data class Navigate(val route: Any) : WorkspaceEffect
    data class Snackbar(val message: String) : WorkspaceEffect }
```

**Rules:**
- Only an Owner can assign Owner or Admin. An Admin can invite Members and set caps.
- The last Owner can't leave or demote themselves; they must transfer ownership first.
- At the seat limit, `CreateInvite` is blocked, and the screen shows `SeatBar.atLimit` with "Add seats", which navigates to `PlansRoute(source = "seats")`.

## 5. UI composition (wireframe-agnostic; 60/30/10)

> Screen roots are `KScreen`.

- **Header** (`brandSurface`): the workspace name with a switcher chevron (opens `WorkspaceSwitcherSheet`, listing Personal plus Teams), and a `SeatBar` (stitch meter: used / total seats).
- **`PooledWalletCard`** (`brandStrong`, fold top-start): pooled balance (Title), period usage stitch, top 3 spenders. Tapping opens `WalletRoute` (scoped to this workspace).
- **Members:** `MemberRow` (avatar, name, role chip, used this period, cap mini-meter). The overflow menu has Role, Cap, and Remove.
- **Invites:** pending invite rows (role, expiry, Revoke).
- **"Invite" is the single accent CTA.** It opens `InviteSheet`: a role picker, then a `QrCard` (QR on `surface` with high contrast, encoding the invite URL), Copy link, and Share.

## 6. Interactions and states

| Interaction / state | UI |
|---------------------|----|
| Switch workspace | `switchTo()`, then a snackbar "Now in ⟨name⟩". Desk, Library, and Wallet re-scope (`:core:data`). |
| Invite share | `ShareText(url)` through the system share sheet. A QR is shown for in-person joining. |
| Accept invite (deep link) | `InviteRoute(token)`: `previewInvite(token)` (workspace name, inviter, role), then Join (accent) or Not now. On success, `switchTo` and Desk. Expired or used tokens show a clear "Invite expired" state. Accepting while signed out goes through sign-in, then resumes the route. |
| Role change | `RoleSheet` (radio). Server rejection (e.g., last owner) shows a snackbar with the reason. |
| Member cap | `MemberCapSheet`: a slider plus a numeric field. "No cap" sets null. Reaching the cap blocks that member's generations server-side (`plan.limit_exceeded`). |
| Remove member / leave | A confirm `KSheet` (single, plain copy). Remove is optimistic with rollback on error. |
| Seat limit | Invite disabled + "Add seats" |
| Personal workspace active | Only the switcher and "Create team" (→ `PlansRoute(source = "team")`) |
| Offline | Read-only cached view. Mutations are disabled. |
| Flag off | The destination isn't registered and entry points are hidden |

## 7. Data and dependencies

- `WorkspaceRepository` (above), `WalletRepository.wallet()` (active workspace), `ConfigRepository.config` (flag `workspaces`, seat limits), `ProfileRepository.me()`
- **QR:** ZXing core encoder (encode only, no camera). Joining by scanning uses any camera app plus the App Link.

## 8. Accessibility and localization

- Member rows read "⟨name⟩, Admin, 1,240 credits used of 5,000 cap".
- Role chips have text, not just color.
- The QR card has the alt text "Invite QR code for ⟨workspace⟩" and an adjacent Copy link (QR is never the only path).
- Seat and cap numbers use locale digits and grouping.

## 9. Performance

- Member lists are capped (≤ 100 members; 00 §5), so a `LazyColumn` with `key = userId` is enough, with no paging.
- QR bitmaps are generated on `Dispatchers.Default`, cached per invite ID, at 512 px.

## 10. Security and abuse

- Invite tokens are single-use and expire (default 72 h). They are revocable, never logged, and never sent to analytics.
- Role-gated controls are hidden for Members. The server enforces RBAC regardless (01 §4.3).
- `obscuredTouchGuard` on Remove member and Leave confirm (APP-SEC-10).
- Accepting an invite requires an authenticated session. The App Link is validated (`autoVerify`, token format check) before any call.

## 11. Analytics

`workspace_view{kind}` · `workspace_switch` · `invite_create{role}` · `invite_share{method: link|qr}` · `invite_accept{result}` · `member_role_change{role}` · `member_cap_set{has_cap}` · `member_remove` · `workspace_leave` · `paywall_view{source=seats|team}`

## 12. Tests and acceptance checklist

- [ ] Role rules: an Admin can't assign Owner or Admin, the last Owner can't leave or demote, and a Member sees no manage controls.
- [ ] Seat limit: `CreateInvite` is blocked and "Add seats" navigates to `PlansRoute("seats")`.
- [ ] Invite accept: valid token, then switch and Desk. Expired shows the expired state. Signed out goes through sign-in, then resumes the route.
- [ ] Switch workspace emits a snackbar, and `active` updates downstream (fake `WorkspaceRepository`).
- [ ] Cap set to null means "No cap". The cap fraction renders on the mini-meter.
- [ ] Remove member is optimistic and rolls back on error.
- [ ] Flag off: the destination isn't registered and the You hub entry is hidden.
- [ ] Screenshots: owner view, member view, seat limit, invite sheet with QR, accept preview, expired invite, personal workspace, in light/dark × en/bn × font 1.0/2.0.
- [ ] TalkBack: member row summaries, the QR alternative text, and role radio semantics.
