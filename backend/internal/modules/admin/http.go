package admin

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/pkg/ids"
)

type reasoned struct {
	Reason string `json:"reason"`
}

// mutate binds {reason, ...fields} into P, lets fill complete it from path params, and submits.
func mutate[P any](r router, method, path, name string, fill func(c *gin.Context, p *P) error) {
	act := r.s.actions[name]
	r.h(method, path, act.Perm, func(c *gin.Context, a *Actor) (any, error) {
		body, err := bind[struct {
			Reason string          `json:"reason"`
			Data   json.RawMessage `json:"data"`
		}](c)
		if err != nil {
			return nil, err
		}
		var p P
		if len(body.Data) > 0 {
			if err := json.Unmarshal(body.Data, &p); err != nil {
				return nil, apperr.New(apperr.Validation, "invalid data", map[string]any{"detail": err.Error()})
			}
		}
		if fill != nil {
			if err := fill(c, &p); err != nil {
				return nil, err
			}
		}
		return r.s.submit(c, a, name, p, body.Reason)
	})
}

func pathUUID(c *gin.Context, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		return uuid.Nil, apperr.New(apperr.NotFound, "not found")
	}
	return id, nil
}

func (s *Service) routes(r router) {
	// Self
	r.h(http.MethodGet, "/me", PermSelf, func(c *gin.Context, a *Actor) (any, error) {
		return gin.H{"id": a.ID, "email": a.Email, "roles": a.Roles, "permissions": PermsFor(a.Roles),
			"env": s.cfg.Env, "idle_timeout_s": int(sessionIdle.Seconds())}, nil
	})
	r.h(http.MethodPost, "/auth/logout", PermSelf, func(c *gin.Context, a *Actor) (any, error) {
		err := s.db.Conn(c.Request.Context()).Exec(`UPDATE app.admin_sessions SET revoked_at = now() WHERE id = ?`, a.SID).Error
		_ = s.audit(c.Request.Context(), a, "admin.logout", "admin", a.ID.String(), nil)
		return gin.H{"ok": true}, err
	})

	// Overview & ops
	r.h(http.MethodGet, "/overview", PermOverview, s.overview)
	r.h(http.MethodGet, "/generations", PermUsageRead, s.generations)
	r.h(http.MethodGet, "/usage", PermUsageRead, s.usageReport)
	r.h(http.MethodGet, "/usage/models", PermUsageRead, s.usageModels)

	// Users
	r.h(http.MethodGet, "/users", PermUsersRead, s.users)
	r.h(http.MethodGet, "/users/:id", PermUsersRead, s.userDetail)
	r.h(http.MethodGet, "/users/:id/sessions", PermUsersRead, s.userSessions)
	r.h(http.MethodPost, "/users/:id/reveal", PermUsersRead, s.reveal)
	userID := func(c *gin.Context, p *UserP) (err error) { p.UserID, err = pathUUID(c, "id"); return }
	mutate(r, http.MethodPost, "/users/:id/suspend", "users.suspend", userID)
	mutate(r, http.MethodPost, "/users/:id/restore", "users.restore", userID)
	mutate(r, http.MethodPost, "/users/:id/sessions/revoke", "users.sessions_revoke", userID)
	mutate(r, http.MethodPost, "/users/:id/risk-tier", "users.risk_tier", userID)

	// User and device management (create / edit / delete; plan and balance have their own actions).
	mutate(r, http.MethodPost, "/users", "users.create", func(_ *gin.Context, p *UserWriteP) error {
		p.UserID = ids.New()
		return nil
	})
	mutate(r, http.MethodPatch, "/users/:id", "users.update", func(c *gin.Context, p *UserWriteP) error {
		id, err := pathUUID(c, "id")
		p.UserID = id
		return err
	})
	mutate(r, http.MethodDelete, "/users/:id", "users.delete", func(c *gin.Context, p *UserWriteP) error {
		id, err := pathUUID(c, "id")
		*p = UserWriteP{UserID: id}
		return err
	})
	r.h(http.MethodGet, "/users/:id/devices", PermUsersRead, s.userDevices)
	mutate(r, http.MethodPost, "/users/:id/devices", "devices.create", func(c *gin.Context, p *DeviceP) error {
		id, err := pathUUID(c, "id")
		p.UserID, p.ID = id, ids.New()
		return err
	})
	mutate(r, http.MethodPatch, "/devices/:id", "devices.update", func(c *gin.Context, p *DeviceP) error {
		id, err := pathUUID(c, "id")
		p.ID, p.UserID = id, uuid.Nil
		return err
	})
	mutate(r, http.MethodDelete, "/devices/:id", "devices.delete", func(c *gin.Context, p *DeviceP) error {
		id, err := pathUUID(c, "id")
		*p = DeviceP{ID: id}
		return err
	})

	// Wallets & credits
	r.h(http.MethodGet, "/workspaces/:id/ledger", PermUsersRead, s.ledger)
	r.h(http.MethodGet, "/workspaces/:id/grants", PermUsersRead, s.grants)
	mutate(r, http.MethodPost, "/workspaces/:id/credits", "credits.adjust", func(c *gin.Context, p *AdjustP) (err error) {
		p.WorkspaceID, err = pathUUID(c, "id")
		if err == nil && p.AmountMC == 0 {
			err = apperr.New(apperr.Validation, "amount_mc must not be zero")
		}
		return
	})

	// Payments & subscriptions
	r.h(http.MethodGet, "/payments", PermPaymentsRead, s.payments)
	r.h(http.MethodGet, "/payments/:id", PermPaymentsRead, s.paymentDetail)
	mutate(r, http.MethodPost, "/payments/:id/refund", "refunds.create", func(c *gin.Context, p *RefundP) error {
		id, err := pathUUID(c, "id")
		if err != nil {
			return err
		}
		p.IntentID = id
		var left int64
		if err := s.db.Conn(c.Request.Context()).Raw(`SELECT amount_poisha - refunded_poisha FROM app.payment_intents WHERE id = ?`, id).Row().Scan(&left); err != nil {
			return apperr.New(apperr.NotFound, "payment not found")
		}
		// Omitted amount = refund everything not yet refunded. The threshold applies to the requested amount.
		if p.AmountPoisha == 0 {
			p.AmountPoisha = left
		}
		if p.AmountPoisha < 0 || p.AmountPoisha > left {
			return apperr.New(apperr.Validation, fmt.Sprintf("Amount must be at most ৳%.2f (not yet refunded)", float64(left)/100))
		}
		return nil
	})
	r.h(http.MethodGet, "/subscriptions", PermPaymentsRead, s.subscriptions)
	subID := func(c *gin.Context, p *SubP) (err error) { p.SubscriptionID, err = pathUUID(c, "id"); return }
	mutate(r, http.MethodPost, "/subscriptions/:id/cancel", "subscriptions.cancel", subID)
	mutate(r, http.MethodPost, "/subscriptions/:id/extend", "subscriptions.extend", subID)
	mutate(r, http.MethodPost, "/users/:id/subscriptions", "subscriptions.create", func(c *gin.Context, p *SubWriteP) (err error) {
		p.SubscriptionID = ids.New()
		p.UserID, err = pathUUID(c, "id")
		return
	})
	subWID := func(c *gin.Context, p *SubWriteP) (err error) { p.SubscriptionID, err = pathUUID(c, "id"); return }
	mutate(r, http.MethodPatch, "/subscriptions/:id", "subscriptions.update", subWID)
	mutate(r, http.MethodDelete, "/subscriptions/:id", "subscriptions.delete", subWID)

	// Catalog
	r.h(http.MethodGet, "/catalog/models", PermCatalogRead, s.models)
	r.h(http.MethodGet, "/catalog/models/:id/prices", PermCatalogRead, s.prices)
	r.h(http.MethodGet, "/catalog/providers", PermCatalogRead, s.providers)
	r.h(http.MethodGet, "/catalog/plans", PermCatalogRead, s.plans)
	r.h(http.MethodGet, "/catalog/products", PermCatalogRead, s.products)
	mutate(r, http.MethodPatch, "/catalog/models/:id", "models.update", func(c *gin.Context, p *ModelP) error { p.ModelID = c.Param("id"); return nil })
	mutate(r, http.MethodPost, "/catalog/models/:id/status", "killswitch.model", func(c *gin.Context, p *StatusP) error { p.ID = c.Param("id"); return nil })
	mutate(r, http.MethodPost, "/catalog/models/:id/prices", "pricing.publish", func(c *gin.Context, p *PriceP) error { p.ModelID = c.Param("id"); return nil })
	mutate(r, http.MethodPost, "/catalog/providers/:id/status", "killswitch.provider", func(c *gin.Context, p *StatusP) error { p.ID = c.Param("id"); return nil })
	mutate[PlanNewP](r, http.MethodPost, "/catalog/plans", "plans.create", nil)
	mutate(r, http.MethodDelete, "/catalog/plans/:id", "plans.delete", func(c *gin.Context, p *PlanP) error {
		*p = PlanP{PlanID: c.Param("id")}
		return nil
	})
	mutate(r, http.MethodPatch, "/catalog/plans/:id", "plans.update", func(c *gin.Context, p *PlanP) error { p.PlanID = c.Param("id"); return nil })
	mutate(r, http.MethodPut, "/catalog/products/:id", "products.upsert", func(c *gin.Context, p *ProductP) error { p.ProductID = c.Param("id"); return nil })
	mutate(r, http.MethodPost, "/catalog/models", "models.create", func(c *gin.Context, p *ModelCreateP) error { return nil })
	r.h(http.MethodGet, "/catalog/defaults", PermCatalogRead, s.modalityDefaults)
	mutate(r, http.MethodPut, "/catalog/defaults/:modality", "models.assign", func(c *gin.Context, p *AssignP) error { p.Modality = c.Param("modality"); return nil })
	mutate(r, http.MethodPut, "/catalog/providers/:id", "providers.upsert", func(c *gin.Context, p *ProviderP) error {
		p.ProviderID = c.Param("id")
		return s.sealProviderKey(p)
	})
	r.h(http.MethodGet, "/catalog/prompts", PermCatalogRead, s.prompts)
	mutate(r, http.MethodPut, "/catalog/prompts/:id", "prompts.upsert", func(c *gin.Context, p *PromptP) error { p.CategoryID = c.Param("id"); return nil })
	mutate(r, http.MethodDelete, "/catalog/prompts/:id", "prompts.delete", func(c *gin.Context, p *PromptP) error {
		*p = PromptP{CategoryID: c.Param("id")}
		return nil
	})
	mutate(r, http.MethodDelete, "/catalog/providers/:id", "providers.delete", func(c *gin.Context, p *ProviderP) error {
		*p = ProviderP{ProviderID: c.Param("id")}
		return nil
	})
	mutate(r, http.MethodDelete, "/catalog/products/:id", "products.delete", func(c *gin.Context, p *ProductP) error {
		*p = ProductP{ProductID: c.Param("id")}
		return nil
	})

	// Finance
	r.h(http.MethodGet, "/finance/fx", PermFinanceRead, s.fx)
	r.h(http.MethodGet, "/finance/infra", PermFinanceRead, s.infra)
	r.h(http.MethodGet, "/finance/margin", PermFinanceRead, s.margin)
	r.h(http.MethodGet, "/finance/margin/models", PermFinanceRead, s.marginModels)
	mutate[FXP](r, http.MethodPut, "/finance/fx", "finance.fx", nil)
	mutate[InfraP](r, http.MethodPut, "/finance/infra", "finance.infra", nil)
	mutate(r, http.MethodDelete, "/finance/fx/:day", "finance.fx_delete", func(c *gin.Context, p *FXP) error {
		*p = FXP{Day: c.Param("day")}
		return nil
	})
	mutate(r, http.MethodDelete, "/finance/infra/:month", "finance.infra_delete", func(c *gin.Context, p *InfraP) error {
		*p = InfraP{Month: c.Param("month")}
		return nil
	})

	// Flags & settings
	r.h(http.MethodGet, "/flags", PermOverview, s.flags)
	r.h(http.MethodGet, "/settings", PermOverview, s.settings)
	mutate(r, http.MethodPut, "/flags/:key", "flags.set", func(c *gin.Context, p *KVP) error { p.Key = c.Param("key"); return nil })
	mutate(r, http.MethodPut, "/settings/:key", "settings.set", func(c *gin.Context, p *KVP) error { p.Key = c.Param("key"); return nil })

	// Approvals
	r.h(http.MethodGet, "/approvals", PermApprovalsRead, s.approvals)
	r.h(http.MethodPost, "/approvals/:id/approve", PermApprovalsDecide, func(c *gin.Context, a *Actor) (any, error) { return s.decide(c, a, true) })
	r.h(http.MethodPost, "/approvals/:id/reject", PermApprovalsDecide, func(c *gin.Context, a *Actor) (any, error) { return s.decide(c, a, false) })
	r.h(http.MethodPost, "/approvals/:id/retry", PermApprovalsDecide, s.retry)

	// Audit
	r.h(http.MethodGet, "/audit", PermAuditRead, s.auditSearch)

	// Admins
	r.h(http.MethodGet, "/admins", PermAdminsManage, s.admins)
	mutate[AdminP](r, http.MethodPost, "/admins", "admins.create", nil)
	adminID := func(c *gin.Context, p *AdminP) (err error) { p.AdminID, err = pathUUID(c, "id"); return }
	mutate(r, http.MethodPost, "/admins/:id/roles", "admins.roles", adminID)
	mutate(r, http.MethodPost, "/admins/:id/disable", "admins.disable", adminID)
	mutate(r, http.MethodPost, "/admins/:id/enable", "admins.enable", adminID)
	mutate(r, http.MethodPost, "/admins/:id/reset-totp", "admins.reset_totp", adminID)
}
