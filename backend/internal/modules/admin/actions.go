package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"tthoron/backend/internal/modules/catalog"
	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/pkg/ids"
)

func dec[T any](raw json.RawMessage) (T, error) {
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, apperr.New(apperr.Validation, "invalid payload", map[string]any{"detail": err.Error()})
	}
	return v, nil
}

func target[T any](typ string, key func(T) string) func(json.RawMessage) (string, string) {
	return func(raw json.RawMessage) (string, string) {
		v, _ := dec[T](raw)
		return typ, key(v)
	}
}

// Payloads (stored verbatim in admin_approvals.payload).
type (
	AdjustP struct {
		WorkspaceID uuid.UUID `json:"workspace_id"`
		UserID      uuid.UUID `json:"user_id"`
		AmountMC    int64     `json:"amount_mc"`
		Label       string    `json:"label"`
	}
	RefundP struct {
		IntentID     uuid.UUID `json:"intent_id"`
		AmountPoisha int64     `json:"amount_poisha"`
	}
	PriceP struct {
		ModelID         string `json:"model_id"`
		InMCPer1k       int64  `json:"in_mc_per_1k"`
		CachedInMCPer1k int64  `json:"cached_in_mc_per_1k"`
		OutMCPer1k      int64  `json:"out_mc_per_1k"`
		ImageMC         int64  `json:"image_mc"`
	}
	PlanP struct {
		PlanID           string           `json:"plan_id"`
		Name             *string          `json:"name,omitempty"`
		PricePoisha      *int64           `json:"price_poisha,omitempty"`
		MonthlyCreditsMC *int64           `json:"monthly_credits_mc,omitempty"`
		Entitlements     *json.RawMessage `json:"entitlements,omitempty"`
		Active           *bool            `json:"active,omitempty"`
	}
	ProductP struct {
		ProductID    string `json:"product_id"`
		Create       bool   `json:"create"`
		PricePoisha  int64  `json:"price_poisha"`
		CreditsMC    int64  `json:"credits_mc"`
		ValidityDays int    `json:"validity_days"`
		Active       bool   `json:"active"`
	}
	ModelP struct {
		ModelID          string    `json:"model_id"`
		DisplayName      *string   `json:"display_name,omitempty"`
		Description      *string   `json:"description,omitempty"`
		Tier             *string   `json:"tier,omitempty"`
		Sort             *int      `json:"sort,omitempty"`
		ContextWindow    *int      `json:"context_window,omitempty"`
		MaxOutput        *int      `json:"max_output,omitempty"`
		FallbackModelIDs *[]string `json:"fallback_model_ids,omitempty"`
		ModelSettingsP
	}
	StatusP struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	UserP struct {
		UserID uuid.UUID  `json:"user_id"`
		Until  *time.Time `json:"until,omitempty"`
		Tier   string     `json:"tier,omitempty"`
	}
	SubP struct {
		SubscriptionID uuid.UUID `json:"subscription_id"`
		Immediate      bool      `json:"immediate,omitempty"`
		Days           int       `json:"days,omitempty"`
	}
	KVP struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	}
	FXP struct {
		Day              string  `json:"day"`
		UsdBdt           float64 `json:"usd_bdt"`
		EffectiveUsdBdt  float64 `json:"effective_usd_bdt"`
		OpenrouterFeePct float64 `json:"openrouter_fee_pct"`
	}
	InfraP struct {
		Month              string `json:"month"`
		StorageVMBdtPoisha int64  `json:"storage_vm_bdt_poisha"`
	}
	AdminP struct {
		AdminID     uuid.UUID `json:"admin_id"`
		Email       string    `json:"email,omitempty"`
		DisplayName string    `json:"display_name,omitempty"`
		Roles       []string  `json:"roles,omitempty"`
	}
)

func (s *Service) exec(ctx context.Context, q string, args ...any) error {
	res := s.db.Conn(ctx).Exec(q, args...)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return apperr.New(apperr.NotFound, "not found")
	}
	return nil
}

func (s *Service) registry() map[string]action {
	m := map[string]action{}
	s.catalogActions(m)
	s.userActions(m)
	s.subActions(m)
	s.deleteActions(m)
	s.planActions(m)

	// ── Money ──
	m["credits.adjust"] = action{Perm: PermCreditsAdjust,
		Target: target("workspace", func(p AdjustP) string { return p.WorkspaceID.String() }),
		Needs: func(ctx context.Context, a *Actor, raw json.RawMessage) (bool, error) {
			p, err := dec[AdjustP](raw)
			if err != nil {
				return false, err
			}
			amt := max(p.AmountMC, -p.AmountMC)
			if amt > s.cfg.Admin.DualCreditsMC {
				return true, nil
			}
			var day int64
			err = s.db.Conn(ctx).Raw(`SELECT COALESCE(SUM(abs(amount_mc)), 0) FROM app.credit_ledger
				WHERE kind = 'adjust' AND actor_id = ? AND created_at > now() - interval '24 hours'`, a.ID).Row().Scan(&day)
			return day+amt > s.cfg.Admin.DualDailyMC, err
		},
		Exec: func(ctx context.Context, a *Actor, raw json.RawMessage, idem string) (any, error) {
			p, err := dec[AdjustP](raw)
			if err != nil {
				return nil, err
			}
			label := "Adjustment"
			if p.Label != "" {
				label = "Adjustment: " + p.Label
			}
			bal, err := s.crd.Adjust(ctx, p.WorkspaceID, p.AmountMC, label, 365*24*time.Hour, a.ID, idem)
			return map[string]any{"balance_mc": bal}, err
		}}

	m["refunds.create"] = action{Perm: PermRefunds,
		Target: target("payment_intent", func(p RefundP) string { return p.IntentID.String() }),
		Needs: func(_ context.Context, _ *Actor, raw json.RawMessage) (bool, error) {
			p, err := dec[RefundP](raw)
			return p.AmountPoisha > s.cfg.Admin.DualRefundPsh, err
		},
		Exec: func(ctx context.Context, a *Actor, raw json.RawMessage, idem string) (any, error) {
			p, err := dec[RefundP](raw)
			if err != nil {
				return nil, err
			}
			in, err := one[struct {
				WorkspaceID    uuid.UUID
				Purpose        string
				RefID          string
				AmountPoisha   int64
				RefundedPoisha int64
				Status         string
				Gateway        string
			}](ctx, s.db, `SELECT workspace_id, purpose, ref_id, amount_poisha, refunded_poisha, status, gateway FROM app.payment_intents WHERE id = ? FOR UPDATE`, p.IntentID)
			if err != nil {
				return nil, err
			}
			if in.Status != "succeeded" && in.Status != "partially_refunded" {
				return nil, apperr.New(apperr.ConflictState, "Only succeeded payments can be refunded (status: "+in.Status+")")
			}
			left := in.AmountPoisha - in.RefundedPoisha
			if p.AmountPoisha <= 0 || p.AmountPoisha > left {
				return nil, apperr.New(apperr.ConflictState, fmt.Sprintf("Refund must be between ৳0.01 and the ৳%.2f not yet refunded", float64(left)/100))
			}
			full := p.AmountPoisha == left
			ref := "topup:" + p.IntentID.String()
			if in.Purpose == "subscription" {
				ref = "plan:" + p.IntentID.String()
			}
			reversed, err := s.crd.Reverse(ctx, in.WorkspaceID, ref, "Refund reversal", p.AmountPoisha, in.AmountPoisha, a.ID, idem)
			if err != nil {
				return nil, err
			}
			if in.Purpose == "subscription" && full {
				if err := s.db.Conn(ctx).Exec(`UPDATE app.subscriptions SET status = 'cancelled', current_period_end = now()
					WHERE workspace_id = ? AND plan_id = ? AND status IN ('active','past_due')`, in.WorkspaceID, in.RefID).Error; err != nil {
					return nil, err
				}
			}
			status := "partially_refunded"
			if full {
				status = "refunded"
			}
			if err := s.exec(ctx, `UPDATE app.payment_intents SET status = ?, refunded_poisha = refunded_poisha + ?, updated_at = now() WHERE id = ?`, status, p.AmountPoisha, p.IntentID); err != nil {
				return nil, err
			}
			// Gateway refund call: the fake gateway needs none; real adapters plug in here.
			err = s.db.Conn(ctx).Exec(`INSERT INTO app.payment_events (id, gateway, gateway_event_id, intent_id, kind, payload, verified)
				VALUES (?, ?, ?, ?, 'refund.manual', ?, true) ON CONFLICT DO NOTHING`, ids.New(), in.Gateway, "refund:"+p.IntentID.String()+":"+idem, p.IntentID,
				string(mustJSON(map[string]any{"amount_poisha": p.AmountPoisha, "reversed_mc": reversed, "admin_id": a.ID}))).Error
			return map[string]any{"refunded_poisha": p.AmountPoisha, "status": status, "reversed_mc": reversed}, err
		}}

	// ── Catalog (prices and plans always need a second admin, 00 §6.6) ──
	m["pricing.publish"] = action{Perm: PermPricingWrite, Needs: always,
		Target: target("model", func(p PriceP) string { return p.ModelID }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[PriceP](raw)
			if err != nil {
				return nil, err
			}
			if p.InMCPer1k < 0 || p.OutMCPer1k <= 0 || p.ImageMC < 0 {
				return nil, apperr.New(apperr.Validation, "prices must be positive")
			}
			id := ids.New()
			err = s.db.Conn(ctx).Exec(`INSERT INTO app.model_prices (id, model_id, effective_from, in_mc_per_1k, cached_in_mc_per_1k, out_mc_per_1k, image_mc)
				VALUES (?, ?, now(), ?, ?, ?, ?)`, id, p.ModelID, p.InMCPer1k, p.CachedInMCPer1k, p.OutMCPer1k, p.ImageMC).Error
			return map[string]any{"price_id": id}, err
		}}

	m["plans.update"] = action{Perm: PermCatalogWrite, Needs: always,
		Target: target("plan", func(p PlanP) string { return p.PlanID }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[PlanP](raw)
			if err != nil {
				return nil, err
			}
			if p.PricePoisha != nil && *p.PricePoisha < 0 || p.MonthlyCreditsMC != nil && *p.MonthlyCreditsMC < 0 {
				return nil, apperr.New(apperr.Validation, "amounts must not be negative")
			}
			var ent any
			if p.Entitlements != nil {
				var probe map[string]any
				if json.Unmarshal(*p.Entitlements, &probe) != nil {
					return nil, apperr.New(apperr.Validation, "entitlements must be a JSON object")
				}
				ent = string(*p.Entitlements)
			}
			return nil, s.exec(ctx, `UPDATE app.plans SET name = COALESCE(?, name), price_poisha = COALESCE(?, price_poisha),
				monthly_credits_mc = COALESCE(?, monthly_credits_mc), entitlements = COALESCE(CAST(? AS jsonb), entitlements),
				active = COALESCE(?, active), version = version + 1 WHERE id = ?`,
				p.Name, p.PricePoisha, p.MonthlyCreditsMC, ent, p.Active, p.PlanID)
		}}

	m["products.upsert"] = action{Perm: PermCatalogWrite, Needs: always,
		Target: target("product", func(p ProductP) string { return p.ProductID }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[ProductP](raw)
			if err != nil {
				return nil, err
			}
			if p.PricePoisha < catalog.MinTopupPoisha {
				return nil, apperr.New(apperr.AmountBelowMin, "Top-up products start at ৳5")
			}
			if p.CreditsMC <= 0 || p.ValidityDays <= 0 {
				return nil, apperr.New(apperr.Validation, "credits and validity must be positive")
			}
			if p.Create {
				return nil, s.db.Conn(ctx).Exec(`INSERT INTO app.products (id, kind, price_poisha, credits_mc, validity_days, active) VALUES (?, 'topup', ?, ?, ?, ?)`,
					p.ProductID, p.PricePoisha, p.CreditsMC, p.ValidityDays, p.Active).Error
			}
			return nil, s.exec(ctx, `UPDATE app.products SET price_poisha = ?, credits_mc = ?, validity_days = ?, active = ? WHERE id = ?`,
				p.PricePoisha, p.CreditsMC, p.ValidityDays, p.Active, p.ProductID)
		}}

	m["models.update"] = action{Perm: PermCatalogWrite,
		Target: target("model", func(p ModelP) string { return p.ModelID }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[ModelP](raw)
			if err != nil {
				return nil, err
			}
			if err := p.ModelSettingsP.validate(); err != nil {
				return nil, err
			}
			if p.DisplayName != nil && strings.TrimSpace(*p.DisplayName) == "" {
				return nil, errField("model name is required")
			}
			if p.Tier != nil && !slices.Contains(tiers, *p.Tier) {
				return nil, errField("tier must be lite, standard or frontier")
			}
			if (p.ContextWindow != nil && *p.ContextWindow < 1000) || (p.MaxOutput != nil && *p.MaxOutput < 256) {
				return nil, errField("context window must be ≥ 1,000 and max output ≥ 256")
			}
			var fb any
			if p.FallbackModelIDs != nil {
				fb = "{" + strings.Join(*p.FallbackModelIDs, ",") + "}"
			}
			if err := s.exec(ctx, `UPDATE app.models SET display_name = COALESCE(?, display_name), description = COALESCE(?, description),
				tier = COALESCE(?, tier), sort = COALESCE(?, sort), context_window = COALESCE(?, context_window), max_output = COALESCE(?, max_output),
				fallback_model_ids = COALESCE(CAST(? AS text[]), fallback_model_ids) WHERE id = ?`,
				p.DisplayName, p.Description, p.Tier, p.Sort, p.ContextWindow, p.MaxOutput, fb, p.ModelID); err != nil {
				return nil, err
			}
			if p.Modes != nil {
				// A model that no longer serves a modality cannot stay its default.
				if err := s.db.Conn(ctx).Exec(`DELETE FROM app.modality_defaults WHERE model_id = ? AND NOT (modality = ANY(CAST(? AS text[])))`,
					p.ModelID, "{"+strings.Join(*p.Modes, ",")+"}").Error; err != nil {
					return nil, err
				}
			}
			return nil, s.applySettings(ctx, p.ModelID, p.ModelSettingsP)
		}}

	// Kill switches are single-control emergency levers (audited).
	m["killswitch.model"] = action{Perm: PermKillswitch,
		Target: target("model", func(p StatusP) string { return p.ID }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[StatusP](raw)
			if err != nil {
				return nil, err
			}
			if p.Status != "active" && p.Status != "degraded" && p.Status != "disabled" {
				return nil, apperr.New(apperr.Validation, "status must be active, degraded or disabled")
			}
			return nil, s.exec(ctx, `UPDATE app.models SET status = ? WHERE id = ?`, p.Status, p.ID)
		}}
	m["killswitch.provider"] = action{Perm: PermKillswitch,
		Target: target("provider", func(p StatusP) string { return p.ID }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[StatusP](raw)
			if err != nil {
				return nil, err
			}
			if p.Status != "active" && p.Status != "disabled" {
				return nil, apperr.New(apperr.Validation, "status must be active or disabled")
			}
			return nil, s.exec(ctx, `UPDATE app.providers SET status = ? WHERE id = ?`, p.Status, p.ID)
		}}

	// ── Users ──
	userTarget := target("user", func(p UserP) string { return p.UserID.String() })
	m["users.suspend"] = action{Perm: PermUsersSuspend, Target: userTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[UserP](raw)
			if err != nil {
				return nil, err
			}
			if err := s.exec(ctx, `UPDATE app.users SET status = 'suspended', suspended_until = ?, updated_at = now() WHERE id = ? AND status <> 'deleted'`, p.Until, p.UserID); err != nil {
				return nil, err
			}
			n, err := s.revokeUserSessions(ctx, p.UserID)
			return map[string]any{"sessions_revoked": n}, err
		}}
	m["users.restore"] = action{Perm: PermUsersSuspend, Target: userTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[UserP](raw)
			if err != nil {
				return nil, err
			}
			return nil, s.exec(ctx, `UPDATE app.users SET status = 'active', suspended_until = NULL, updated_at = now() WHERE id = ? AND status IN ('suspended','restricted')`, p.UserID)
		}}
	m["users.sessions_revoke"] = action{Perm: PermSessionsRevoke, Target: userTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[UserP](raw)
			if err != nil {
				return nil, err
			}
			n, err := s.revokeUserSessions(ctx, p.UserID)
			return map[string]any{"sessions_revoked": n}, err
		}}
	m["users.risk_tier"] = action{Perm: PermEntitlements, Target: userTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[UserP](raw)
			if err != nil {
				return nil, err
			}
			if p.Tier != "trusted" && p.Tier != "standard" && p.Tier != "limited" {
				return nil, apperr.New(apperr.Validation, "tier must be trusted, standard or limited")
			}
			// Takes effect on the user's next token refresh (risk tier is a token claim).
			return nil, s.exec(ctx, `UPDATE app.users SET risk_tier = ?, updated_at = now() WHERE id = ?`, p.Tier, p.UserID)
		}}

	// ── Subscriptions ──
	subTarget := target("subscription", func(p SubP) string { return p.SubscriptionID.String() })
	m["subscriptions.cancel"] = action{Perm: PermSubsWrite, Target: subTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[SubP](raw)
			if err != nil {
				return nil, err
			}
			if p.Immediate {
				return nil, s.exec(ctx, `UPDATE app.subscriptions SET status = 'cancelled', current_period_end = now() WHERE id = ? AND status IN ('active','past_due')`, p.SubscriptionID)
			}
			return nil, s.exec(ctx, `UPDATE app.subscriptions SET cancel_at_period_end = true WHERE id = ? AND status IN ('active','past_due')`, p.SubscriptionID)
		}}
	m["subscriptions.extend"] = action{Perm: PermSubsWrite, Target: subTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[SubP](raw)
			if err != nil {
				return nil, err
			}
			if p.Days < 1 || p.Days > 90 {
				return nil, apperr.New(apperr.Validation, "days must be 1–90")
			}
			return nil, s.exec(ctx, `UPDATE app.subscriptions SET current_period_end = current_period_end + make_interval(days => ?) WHERE id = ? AND status IN ('active','past_due')`, p.Days, p.SubscriptionID)
		}}

	// ── Flags & settings (single control, audited) ──
	m["flags.set"] = action{Perm: PermFlagsWrite, Target: target("flag", func(p KVP) string { return p.Key }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[KVP](raw)
			if err != nil || p.Key == "" {
				return nil, apperr.New(apperr.Validation, "key and rules are required")
			}
			return nil, s.db.Conn(ctx).Exec(`INSERT INTO app.feature_flags (key, rules, updated_at) VALUES (?, CAST(? AS jsonb), now())
				ON CONFLICT (key) DO UPDATE SET rules = EXCLUDED.rules, updated_at = now()`, p.Key, string(p.Value)).Error
		}}
	m["settings.set"] = action{Perm: PermFlagsWrite, Target: target("setting", func(p KVP) string { return p.Key }),
		Exec: func(ctx context.Context, a *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[KVP](raw)
			if err != nil || p.Key == "" {
				return nil, apperr.New(apperr.Validation, "key and value are required")
			}
			return nil, s.db.Conn(ctx).Exec(`INSERT INTO app.app_settings (key, value, updated_at, updated_by) VALUES (?, CAST(? AS jsonb), now(), ?)
				ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now(), updated_by = EXCLUDED.updated_by`, p.Key, string(p.Value), a.ID).Error
		}}

	// ── Finance inputs ──
	m["finance.fx"] = action{Perm: PermFinanceWrite, Target: target("fx_rate", func(p FXP) string { return p.Day }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[FXP](raw)
			if err != nil {
				return nil, err
			}
			if _, err := time.Parse("2006-01-02", p.Day); err != nil || p.UsdBdt <= 0 || p.EffectiveUsdBdt < p.UsdBdt || p.OpenrouterFeePct < 0 {
				return nil, apperr.New(apperr.Validation, "day (YYYY-MM-DD), usd_bdt > 0 and effective_usd_bdt ≥ usd_bdt are required")
			}
			return nil, s.db.Conn(ctx).Exec(`INSERT INTO app.fx_rates (day, usd_bdt, effective_usd_bdt, openrouter_fee_pct) VALUES (?, ?, ?, ?)
				ON CONFLICT (day) DO UPDATE SET usd_bdt = EXCLUDED.usd_bdt, effective_usd_bdt = EXCLUDED.effective_usd_bdt, openrouter_fee_pct = EXCLUDED.openrouter_fee_pct`,
				p.Day, p.UsdBdt, p.EffectiveUsdBdt, p.OpenrouterFeePct).Error
		}}
	m["finance.infra"] = action{Perm: PermFinanceWrite, Target: target("infra_cost", func(p InfraP) string { return p.Month }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[InfraP](raw)
			if err != nil {
				return nil, err
			}
			t, err := time.Parse("2006-01", p.Month)
			if err != nil || p.StorageVMBdtPoisha < 0 {
				return nil, apperr.New(apperr.Validation, "month (YYYY-MM) and a non-negative amount are required")
			}
			return nil, s.db.Conn(ctx).Exec(`INSERT INTO app.infra_costs (month, storage_vm_bdt_poisha) VALUES (?, ?)
				ON CONFLICT (month) DO UPDATE SET storage_vm_bdt_poisha = EXCLUDED.storage_vm_bdt_poisha`, t.Format("2006-01-02"), p.StorageVMBdtPoisha).Error
		}}

	// ── Admins (role grants always need a second admin) ──
	adminTarget := target("admin", func(p AdminP) string {
		if p.AdminID == uuid.Nil {
			return p.Email
		}
		return p.AdminID.String()
	})
	m["admins.create"] = action{Perm: PermAdminsManage, Needs: always, Target: adminTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[AdminP](raw)
			if err != nil {
				return nil, err
			}
			if !strings.Contains(p.Email, "@") || !validRoles(p.Roles) {
				return nil, apperr.New(apperr.Validation, "a valid email and at least one known role are required")
			}
			id := ids.New()
			err = s.db.Conn(ctx).Exec(`INSERT INTO app.admin_users (id, email, display_name, roles) VALUES (?, ?, ?, ?)`,
				id, strings.ToLower(p.Email), p.DisplayName, "{"+strings.Join(p.Roles, ",")+"}").Error
			if err != nil && strings.Contains(err.Error(), "admin_users_email_key") {
				return nil, apperr.New(apperr.Conflict, "An admin with this email already exists")
			}
			return map[string]any{"admin_id": id}, err
		}}
	m["admins.roles"] = action{Perm: PermAdminsManage, Needs: always, Target: adminTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[AdminP](raw)
			if err != nil {
				return nil, err
			}
			if !validRoles(p.Roles) {
				return nil, apperr.New(apperr.Validation, "at least one known role is required")
			}
			return nil, s.exec(ctx, `UPDATE app.admin_users SET roles = ? WHERE id = ?`, "{"+strings.Join(p.Roles, ",")+"}", p.AdminID)
		}}
	setAdmin := func(q string, revoke bool) func(context.Context, *Actor, json.RawMessage, string) (any, error) {
		return func(ctx context.Context, a *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[AdminP](raw)
			if err != nil {
				return nil, err
			}
			if p.AdminID == a.ID {
				return nil, apperr.New(apperr.ConflictState, "You can't do this to your own account")
			}
			if err := s.exec(ctx, q, p.AdminID); err != nil {
				return nil, err
			}
			if revoke {
				return nil, s.db.Conn(ctx).Exec(`UPDATE app.admin_sessions SET revoked_at = now() WHERE admin_user_id = ? AND revoked_at IS NULL`, p.AdminID).Error
			}
			return nil, nil
		}
	}
	m["admins.disable"] = action{Perm: PermAdminsManage, Target: adminTarget,
		Exec: setAdmin(`UPDATE app.admin_users SET status = 'disabled' WHERE id = ?`, true)}
	m["admins.enable"] = action{Perm: PermAdminsManage, Target: adminTarget,
		Exec: setAdmin(`UPDATE app.admin_users SET status = 'active' WHERE id = ?`, false)}
	m["admins.reset_totp"] = action{Perm: PermAdminsManage, Target: adminTarget,
		Exec: setAdmin(`UPDATE app.admin_users SET totp_enc = NULL, totp_pending = NULL WHERE id = ?`, true)}
	return m
}

// revokeUserSessions ends every live session and denies its family so access tokens stop at once.
func (s *Service) revokeUserSessions(ctx context.Context, userID uuid.UUID) (int, error) {
	fams, err := list[struct{ FamilyID uuid.UUID }](ctx, s.db, `UPDATE app.sessions SET revoked_at = now()
		WHERE user_id = ? AND revoked_at IS NULL RETURNING family_id`, userID)
	if err != nil {
		return 0, err
	}
	for _, f := range fams {
		_ = s.rdb.Deny(ctx, f.FamilyID.String(), 20*time.Minute) // > access token TTL
	}
	return len(fams), nil
}
