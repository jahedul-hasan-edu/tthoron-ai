package admin

import (
	"context"
	"encoding/json"
	"time"

	"tthoron/backend/internal/pkg/apperr"
)

// Deletes for catalog and finance rows the console lists. Each refuses when something still
// depends on the row, so history (payments, conversations, models) is never orphaned; the
// row's "turn off" control is the alternative. Users and devices have their own deletes.

func (s *Service) count(ctx context.Context, q string, args ...any) (int64, error) {
	var n int64
	err := s.db.Conn(ctx).Raw(q, args...).Row().Scan(&n)
	return n, err
}

func inUse(what string) error { return apperr.New(apperr.ConflictState, what) }

func (s *Service) deleteActions(m map[string]action) {
	m["prompts.delete"] = action{Perm: PermCatalogWrite,
		Target: target("prompt_category", func(p PromptP) string { return p.CategoryID }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[PromptP](raw)
			if err != nil {
				return nil, err
			}
			if p.CategoryID == "general" {
				return nil, inUse("The General prompt goes to every chat and can't be deleted")
			}
			n, err := s.count(ctx, `SELECT count(*) FROM app.conversations WHERE category_id = ?`, p.CategoryID)
			if err != nil {
				return nil, err
			}
			if n > 0 {
				return nil, inUse("Conversations use this category: turn it off instead")
			}
			return nil, s.exec(ctx, `DELETE FROM app.prompt_categories WHERE id = ?`, p.CategoryID)
		}}

	m["providers.delete"] = action{Perm: PermCatalogWrite,
		Target: target("provider", func(p ProviderP) string { return p.ProviderID }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[ProviderP](raw)
			if err != nil {
				return nil, err
			}
			n, err := s.count(ctx, `SELECT count(*) FROM app.models WHERE provider_id = ?`, p.ProviderID)
			if err != nil {
				return nil, err
			}
			if n > 0 {
				return nil, inUse("This provider still has models: disable it instead")
			}
			return nil, s.exec(ctx, `DELETE FROM app.providers WHERE id = ?`, p.ProviderID)
		}}

	// Packs need a second admin, like every other pack change.
	m["products.delete"] = action{Perm: PermCatalogWrite, Needs: always,
		Target: target("product", func(p ProductP) string { return p.ProductID }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[ProductP](raw)
			if err != nil {
				return nil, err
			}
			n, err := s.count(ctx, `SELECT count(*) FROM app.payment_intents WHERE purpose = 'topup' AND ref_id = ?`, p.ProductID)
			if err != nil {
				return nil, err
			}
			if n > 0 {
				return nil, inUse("This pack has payments: take it off sale instead")
			}
			return nil, s.exec(ctx, `DELETE FROM app.products WHERE id = ? AND kind = 'topup'`, p.ProductID)
		}}

	m["finance.fx_delete"] = action{Perm: PermFinanceWrite, Target: target("fx_rate", func(p FXP) string { return p.Day }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[FXP](raw)
			if err != nil {
				return nil, err
			}
			if _, err := time.Parse("2006-01-02", p.Day); err != nil {
				return nil, apperr.New(apperr.Validation, "day must be YYYY-MM-DD")
			}
			return nil, s.exec(ctx, `DELETE FROM app.fx_rates WHERE day = ?::date`, p.Day)
		}}

	m["finance.infra_delete"] = action{Perm: PermFinanceWrite, Target: target("infra_cost", func(p InfraP) string { return p.Month }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[InfraP](raw)
			if err != nil {
				return nil, err
			}
			t, err := time.Parse("2006-01", p.Month)
			if err != nil {
				return nil, apperr.New(apperr.Validation, "month must be YYYY-MM")
			}
			return nil, s.exec(ctx, `DELETE FROM app.infra_costs WHERE month = ?::date`, t.Format("2006-01-02"))
		}}
}
