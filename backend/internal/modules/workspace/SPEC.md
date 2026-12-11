# workspace — Implementation Spec
> Folder: `backend/internal/modules/workspace/` · Parent: 01 §4.3, 00 §5 (Team) · Backlog: BE-103 (personal), BE-301 (team, Phase 3) · Status: Draft v0.1

## 1. Purpose & boundaries
**Owns:**
- Tables `workspaces`, `workspace_members`, and `workspace_invites` (addition).
- Personal workspace creation, with wallet opening in the same tx.
- Membership and role lookups on the hot path.
- Team workspaces, invites, and role management (Phase 3).

**Does NOT own:**
- Wallets (`credit`, via the `WalletEnsurer` port → `credit.EnsureWalletTx`).
- Subscriptions and seats (`subscription`).
- Authorization decisions of other modules. They call `Role()` and apply their own rules.

## 2. Files to create
```
workspace/
├── module.go
├── domain/
│   ├── entities.go     # Workspace, Member, Role, Invite, Permission matrix
│   ├── ports.go        # WorkspaceRepo, MemberRepo, InviteRepo, WalletEnsurer, SeatCapacity (Phase 3)
│   ├── policy.go       # role permissions, invite TTL, name rules
│   └── errors.go
├── app/
│   ├── service.go              # facade: Personal, Role, CreatePersonalTx, Get
│   ├── usecase_team.go         # Phase 3: create team, rename, members, roles
│   └── usecase_invites.go      # Phase 3: create/revoke/accept
├── infra/ models_gorm.go · repo_gorm.go · cache.go (otter + Invalidator) · metrics.go
└── transport/ dto.go · handler.go · routes.go   (Phase 3 routes only)
```

## 3. Domain model
```go
type Workspace struct{ ID uuid.UUID; Kind string /* personal|team */; Name string; OwnerID uuid.UUID; CreatedAt time.Time }
type Role string // owner|admin|member
type Member struct{ WorkspaceID, UserID uuid.UUID; Role Role; CreatedAt time.Time }
type Invite struct{ ID, WorkspaceID, InvitedBy uuid.UUID; Role Role; TokenHash []byte; ExpiresAt time.Time
    AcceptedAt *time.Time; AcceptedBy *uuid.UUID; RevokedAt *time.Time }
```

**Invariants:**
- Exactly one `personal` workspace per user (partial unique index). The personal workspace has exactly one member, the owner, and accepts no invites.
- A team always has ≥ 1 owner. The last owner cannot leave or be demoted.
- **Permissions matrix** (`policy.go`):

  | Action | owner | admin | member |
  |--------|-------|-------|--------|
  | Use workspace (chat, files, agents) | ✓ | ✓ | ✓ |
  | View pooled wallet | ✓ | ✓ | – |
  | Invite and remove members | ✓ | ✓ (not owners) | – |
  | Change roles | ✓ | – | – |
  | Billing (plan, top-up) | ✓ | ✓ | – |
  | Delete workspace | ✓ | – | – |

## 4. Ports & contracts
```go
// Facade (backend/SPEC §5 canonical + additions)
func (s *Service) Personal(ctx context.Context, userID uuid.UUID) (Workspace, error)                // canonical
func (s *Service) Role(ctx context.Context, workspaceID, userID uuid.UUID) (Role, error)            // canonical; not member → apperr not_found
func (s *Service) CreatePersonalTx(ctx context.Context, ownerID uuid.UUID, name string) (uuid.UUID, error) // satisfies user.PersonalWorkspaceCreator
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Workspace, error)
func (s *Service) Can(ctx context.Context, workspaceID, userID uuid.UUID, perm Permission) error    // helper; not_found on non-member

// Consumer ports
type WalletEnsurer interface{ EnsureWalletTx(ctx context.Context, workspaceID uuid.UUID) (uuid.UUID, error) } // credit facade (credit SPEC §4; idempotent)
type SeatCapacity interface{ Seats(ctx context.Context, workspaceID uuid.UUID) (int, error) } // subscription adapter, Phase 3
```

## 5. Use-cases
**CreatePersonalTx** (inside the caller's tx):
1. `INSERT workspaces(kind='personal', name=coalesce(name,'Personal'), owner_id)`.
2. `INSERT workspace_members(role='owner')`.
3. `WalletEnsurer.EnsureWalletTx(wsID)`.
4. A unique violation on the personal index returns the existing ID (idempotent).

**Personal** (hot-ish; usually avoided because `Principal.WorkspaceID` is in the JWT):
- Cache → `SELECT id, kind, name, owner_id, created_at FROM app.workspaces WHERE owner_id=$1 AND kind='personal'`.

**Role:**
- Cache key `(ws, user)`.
- Personal fast path: if the cached workspace is personal and `owner_id == userID` → `owner`.
- Otherwise `SELECT role FROM app.workspace_members WHERE workspace_id=$1 AND user_id=$2`.
- No row → `not_found` (never 403, to prevent enumeration).

**Phase 3 — team:**
- *Create team:* the creator becomes owner. The team wallet is created via `WalletEnsurer.EnsureWalletTx`. Billing starts when subscription activates the Team plan.
- *Invite:*
  1. Requires `Can(invite)` and `members < Seats`.
  2. Token: 32 random bytes, base64url. Store `SHA-256(token)`. TTL 7 d.
  3. The response returns `{invite_id, url: https://<domain>/invite/{token}, expires_at}` exactly **once**.
- *Accept:*
  ```sql
  UPDATE app.workspace_invites SET accepted_at=now(), accepted_by=$user
  WHERE token_hash=$1 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > now()
  RETURNING workspace_id, role;
  ```
  - 0 rows → `not_found`.
  - Then insert the member (`ON CONFLICT DO NOTHING`), with a seat re-check in the same tx (`SELECT count(*) … FOR UPDATE` on the workspace row).
- *Remove member / change role:* last-owner guard → `conflict.state{reason:"last_owner"}`. Publish invalidation. Removed members lose access immediately through the `Role()` cache flush.
- *Switch workspace:* a Phase 3 auth addition. `POST /v1/auth/refresh` accepts an optional `workspace_id`, verified with `Role()`, and the access token is reissued with the new `wid`.

## 6. Transport
Phase 1 exposes **no public routes** (personal workspace only). All routes below are **Phase 3 (BE-301)** and are additions to 01 §6.2:

| Method | Path | Auth | RateClass | Idempotency | Notes |
|--------|------|------|-----------|-------------|-------|
| GET | `/v1/workspaces` | AuthRequired | read | IdemNone | Memberships of the caller |
| POST | `/v1/workspaces` | AuthRequired | write | IdemRedis | Create team |
| GET / PATCH | `/v1/workspaces/{id}` | AuthRequired | read / write | IdemNone | Rename (owner/admin) |
| GET | `/v1/workspaces/{id}/members` | AuthRequired | read | IdemNone | Keyset |
| PATCH / DELETE | `/v1/workspaces/{id}/members/{userId}` | AuthRequired | write | IdemNone | Role change / remove / leave (self) |
| POST | `/v1/workspaces/{id}/invites` | AuthRequired | write | IdemRedis | `{role}` |
| DELETE | `/v1/workspaces/{id}/invites/{inviteId}` | AuthRequired | write | IdemNone | Revoke |
| POST | `/v1/invites/{token}/accept` | AuthRequired | write | IdemNone | Token in path, ≤ 64 chars |

## 7. Persistence
- `workspaces`, `workspace_members` (01 §5.2) plus the **addition** `workspace_invites(id uuid pk, workspace_id uuid, invited_by uuid, role text, token_hash bytea unique, expires_at timestamptz, accepted_at timestamptz, accepted_by uuid, revoked_at timestamptz, created_at timestamptz)`.
- Indexes:
  - `UNIQUE workspaces(owner_id) WHERE kind='personal'`
  - `workspace_members(user_id)` (memberships list)
  - `workspace_invites(workspace_id) WHERE accepted_at IS NULL AND revoked_at IS NULL`
- **Tx boundaries:** `CreatePersonalTx` runs inside the signup tx. Accept and remove are each a single short tx with a row lock on the workspace for seat counting.

## 8. Jobs
N/A. Expired invites are filtered at query time. A purge happens through `user` Purger for personal workspaces (implements `user.Purger`: delete members/workspace after other purgers ran — registered **last**).

## 9. Concurrency & performance
- **Cache:** otter, 100k entries.
  - `ws:{id}` TTL 10 min (immutable except rename).
  - `personal:{user}` TTL 10 min.
  - `role:{ws}:{user}` TTL 60 s.
  - Singleflight on miss.
- **Invalidation:**
  - `Invalidator.Publish("workspace", "member:{ws}:{user}")` on role change or removal.
  - `"ws:{id}"` on rename.
  - Subscribers drop matching keys. A miss costs one indexed PK lookup (< 1 ms).
- `Role()` budget: p99 < 50 µs on a cache hit.

## 10. Security & abuse
- Invite tokens are random, hashed, single-use, and expiring. They are never logged, and the raw token is returned only once.
- Non-membership → `not_found` (BOLA, BE-AB-12).
- Every module's repository scopes SQL by `workspace_id` taken from the `Principal` and then checked with `Role()`. The authz matrix test covers foreign-workspace access on every endpoint.
- Audit: `workspace.invite_created`, `workspace.invite_accepted`, `workspace.member_removed`, `workspace.role_changed`.

## 11. Config
| Key | Default |
|-----|---------|
| `WS_INVITE_TTL` | `168h` |
| `WS_CACHE_ROLE_TTL` / `WS_CACHE_WS_TTL` | `60s` / `10m` |
| `WS_TEAM_MIN_SEATS` | `3` (00 §5) |

## 12. Observability
- **Metrics:**
  - `workspace_role_lookup_total{cache=hit|miss}`
  - `workspace_invites_total{result}`
  - `workspace_members_gauge` (team only, sampled nightly)
- **Spans:** `workspace.role` (only on a miss), `workspace.accept_invite`.

## 13. Tests & acceptance checklist
- [ ] `CreatePersonalTx` twice for the same user returns the same ID, with one workspace, one member, and one wallet.
- [ ] `Role()` for a non-member → `not_found`. A personal owner → `owner` without a members-table query (query counter = 0 on a warm cache).
- [ ] Role-change invalidation reaches another instance within 1 s (pub/sub test with two service instances).
- [ ] *(Phase 3)* An invite accepted twice → second call `not_found`. Expired → `not_found`. Revoked → `not_found`.
- [ ] *(Phase 3)* Seat limit enforced under 20 concurrent accepts: the member count never exceeds seats.
- [ ] *(Phase 3)* Removing or demoting the last owner → 409 `conflict.state{last_owner}`.
- [ ] *(Phase 3)* A foreign user hitting `/workspaces/{id}/members` → 404.

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- Invites ≤20/day per workspace; invite accept 10/h per IP; >10 failed accepts per hour per IP → block. Canonical matrix row: 03 §3; bounds: 03 §7.

