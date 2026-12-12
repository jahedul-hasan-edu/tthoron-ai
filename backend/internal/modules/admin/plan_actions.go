package admin

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/platform/db"
)

// Creating and deleting subscription plans. Editing is plans.update in actions.go. Like edits,
// both need a second admin's approval: plans set what people pay and what they get.

// PlanNewP creates a paid plan.
type PlanNewP struct {
	PlanID           string          `json:"plan_id"`
	Name             string          `json:"name"`
	Rank             int             `json:"rank"`
	PricePoisha      int64           `json:"price_poisha"`
	MonthlyCreditsMC int64           `json:"monthly_credits_mc"`
	Entitlements     json.RawMessage `json:"entitlements"`
	Active           bool            `json:"active"`
}

var planID = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)

func (p *PlanNewP) validate() error {
	p.PlanID, p.Name = strings.ToLower(strings.TrimSpace(p.PlanID)), strings.TrimSpace(p.Name)
	switch {
	case !planID.MatchString(p.PlanID):
		return errField("plan ID must be 2–32 lowercase letters, digits, - or _, starting with a letter")
	case p.Name == "":
		return errField("plan name is required")
	case p.Rank < 1:
		return errField("rank must be 1 or more (Bronze, the free plan, is 0)")
	case p.PricePoisha <= 0:
		return errField("a paid plan needs a price above ৳0")
	case p.MonthlyCreditsMC < 0:
		return errField("monthly credits must not be negative")
	}
	var probe map[string]any
	if json.Unmarshal(p.Entitlements, &probe) != nil || probe == nil {
		return errField("entitlements must be a JSON object")
	}
	return nil
}

func (s *Service) planActions(m map[string]action) {
	// Needs checks the input before an approval is requested, so a bad plan is refused straight away.
	m["plans.create"] = action{Perm: PermCatalogWrite,
		Needs: func(ctx context.Context, _ *Actor, raw json.RawMessage) (bool, error) {
			p, err := dec[PlanNewP](raw)
			if err != nil {
				return false, err
			}
			if err := p.validate(); err != nil {
				return false, err
			}
			if n, err := s.count(ctx, `SELECT count(*) FROM app.plans WHERE id = ?`, p.PlanID); err != nil || n > 0 {
				if err == nil {
					err = apperr.New(apperr.Conflict, "A plan with this ID already exists")
				}
				return false, err
			}
			return true, nil
		},
		Target: target("plan", func(p PlanNewP) string { return p.PlanID }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[PlanNewP](raw)
			if err != nil {
				return nil, err
			}
			if err := p.validate(); err != nil {
				return nil, err
			}
			if err := s.db.Conn(ctx).Exec(`INSERT INTO app.plans (id, name, rank, price_poisha, monthly_credits_mc, entitlements, active)
				VALUES (?, ?, ?, ?, ?, CAST(? AS jsonb), ?)`,
				p.PlanID, p.Name, p.Rank, p.PricePoisha, p.MonthlyCreditsMC, string(p.Entitlements), p.Active).Error; err != nil {
				if db.IsUnique(err, "") {
					return nil, apperr.New(apperr.Conflict, "A plan with this ID already exists")
				}
				return nil, err
			}
			return map[string]any{"plan_id": p.PlanID}, nil
		}}

	m["plans.delete"] = action{Perm: PermCatalogWrite,
		Needs: func(ctx context.Context, _ *Actor, raw json.RawMessage) (bool, error) {
			p, err := dec[PlanP](raw)
			if err != nil {
				return false, err
			}
			return true, s.planDeletable(ctx, p.PlanID)
		},
		Target: target("plan", func(p PlanP) string { return p.PlanID }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[PlanP](raw)
			if err != nil {
				return nil, err
			}
			// Checked again: someone may have subscribed while the deletion waited for approval.
			if err := s.planDeletable(ctx, p.PlanID); err != nil {
				return nil, err
			}
			return nil, s.exec(ctx, `DELETE FROM app.plans WHERE id = ?`, p.PlanID)
		}}
}

// planDeletable refuses Bronze and any plan that a subscription or payment refers to.
func (s *Service) planDeletable(ctx context.Context, id string) error {
	if id == "bronze" {
		return inUse("Bronze is the free plan everyone falls back to and can't be deleted")
	}
	n, err := s.count(ctx, `SELECT (SELECT count(*) FROM app.subscriptions WHERE plan_id = ?)
		+ (SELECT count(*) FROM app.payment_intents WHERE purpose = 'subscription' AND ref_id = ?)`, id, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return inUse("This plan has subscriptions or payments: turn off “Offered” to take it off sale instead")
	}
	return nil
}
