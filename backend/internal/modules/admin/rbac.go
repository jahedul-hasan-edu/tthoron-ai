package admin

import "slices"

// Perm is a permission string (admin SPEC §3). superadmin holds every permission.
type Perm string

const (
	PermSelf            Perm = "self" // any signed-in admin; not audited as a read
	PermOverview        Perm = "overview:read"
	PermUsersRead       Perm = "users:read"
	PermUsersWrite      Perm = "users:write" // create, edit and delete users and their devices
	PermSessionsRevoke  Perm = "users:sessions_revoke"
	PermUsersSuspend    Perm = "users:suspend"
	PermEntitlements    Perm = "entitlements:write"
	PermCreditsAdjust   Perm = "credits:adjust"
	PermPaymentsRead    Perm = "payments:read"
	PermRefunds         Perm = "refunds:create"
	PermSubsWrite       Perm = "subscriptions:write"
	PermCatalogRead     Perm = "catalog:read"
	PermCatalogWrite    Perm = "catalog:write"
	PermPricingWrite    Perm = "pricing:write"
	PermKillswitch      Perm = "killswitch:write"
	PermFinanceRead     Perm = "finance:read"
	PermFinanceWrite    Perm = "finance:write"
	PermUsageRead       Perm = "usage:read"
	PermApprovalsRead   Perm = "approvals:read"
	PermApprovalsDecide Perm = "approvals:decide"
	PermFlagsWrite      Perm = "flags:write"
	PermAdminsManage    Perm = "admins:manage"
	PermAuditRead       Perm = "audit:read"
)

var Roles = []string{"support", "finance", "trust_safety", "catalog", "superadmin"}

var rolePerms = map[string][]Perm{
	"support": {PermOverview, PermUsersRead, PermSessionsRevoke, PermCreditsAdjust, PermPaymentsRead,
		PermUsageRead, PermApprovalsRead, PermAuditRead},
	"finance": {PermOverview, PermUsersRead, PermCreditsAdjust, PermPaymentsRead, PermRefunds, PermSubsWrite,
		PermCatalogRead, PermFinanceRead, PermFinanceWrite, PermUsageRead, PermApprovalsRead, PermApprovalsDecide, PermAuditRead},
	"trust_safety": {PermOverview, PermUsersRead, PermUsersWrite, PermSessionsRevoke, PermUsersSuspend, PermEntitlements,
		PermUsageRead, PermApprovalsRead, PermApprovalsDecide, PermAuditRead},
	"catalog": {PermOverview, PermCatalogRead, PermCatalogWrite, PermPricingWrite, PermKillswitch,
		PermFinanceRead, PermUsageRead, PermApprovalsRead, PermApprovalsDecide, PermAuditRead},
}

// Allows reports whether any of roles grants perm.
func Allows(roles []string, perm Perm) bool {
	if perm == PermSelf {
		return true
	}
	for _, r := range roles {
		if r == "superadmin" || slices.Contains(rolePerms[r], perm) {
			return true
		}
	}
	return false
}

// PermsFor lists the effective permissions (drives the console's navigation).
func PermsFor(roles []string) []Perm {
	var out []Perm
	all := append([]Perm{}, rolePerms["finance"]...)
	for _, r := range []string{"support", "trust_safety", "catalog"} {
		all = append(all, rolePerms[r]...)
	}
	all = append(all, PermFlagsWrite, PermAdminsManage)
	for _, p := range all {
		if !slices.Contains(out, p) && Allows(roles, p) {
			out = append(out, p)
		}
	}
	return out
}

// auditScopeSelf: support sees only its own audit entries (SPEC §3 "own actions").
func auditScopeSelf(roles []string) bool {
	for _, r := range roles {
		if r != "support" {
			return false
		}
	}
	return true
}

func validRoles(rs []string) bool {
	if len(rs) == 0 {
		return false
	}
	for _, r := range rs {
		if !slices.Contains(Roles, r) {
			return false
		}
	}
	return true
}
