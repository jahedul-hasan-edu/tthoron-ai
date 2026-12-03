// Package entitlement computes the effective limits for a workspace (01 §4.11, entitlement SPEC):
// the active plan's entitlements, the D-11 top-up unlock for Bronze, and risk-tier restrictions.
package entitlement

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/google/uuid"

	"tthoron/backend/internal/modules/catalog"
	"tthoron/backend/internal/pkg/apperr"
)

type Features struct {
	Text  bool `json:"text"`
	Image bool `json:"image"`
	Video bool `json:"video"`
}

type Set struct {
	PlanID           string   `json:"plan_id"`
	Paid             bool     `json:"paid"`
	Features         Features `json:"features"`
	Tiers            []string `json:"tiers"`
	Upstreams        []string `json:"upstreams"`
	DailyAllowanceMC int64    `json:"daily_allowance_mc"`
	Concurrency      int      `json:"concurrency"`
	RPM              int      `json:"rpm"`
	MaxInputTokens   int      `json:"max_input_tokens"`
	ImagesPerDay     int      `json:"images_per_day"`
	VideosPerDay     int      `json:"videos_per_day"`
	WeaveMax         int      `json:"weave_max"`
	TopupUnlock      bool     `json:"topup_unlock"` // D-11 applied
}

// PlanResolver returns the workspace's active plan id ("bronze" when none).
type PlanResolver interface {
	ActivePlanID(ctx context.Context, workspaceID uuid.UUID) (string, error)
}

// TopupBalance returns unexpired top-up credits remaining (for D-11).
type TopupBalance interface {
	TopupMC(ctx context.Context, workspaceID uuid.UUID) (int64, error)
}

type Service struct {
	cat   *catalog.Service
	plans PlanResolver
	topup TopupBalance
}

func New(cat *catalog.Service, plans PlanResolver, topup TopupBalance) *Service {
	return &Service{cat: cat, plans: plans, topup: topup}
}

func (s *Service) For(ctx context.Context, workspaceID uuid.UUID, riskTier string) (Set, error) {
	planID, err := s.plans.ActivePlanID(ctx, workspaceID)
	if err != nil {
		return Set{}, err
	}
	plan, err := s.cat.Plan(ctx, planID)
	if err != nil {
		return Set{}, err
	}
	var set Set
	if err := json.Unmarshal(plan.Entitlements, &set); err != nil {
		return Set{}, apperr.Wrap(err, "plan entitlements")
	}
	set.PlanID, set.Paid = planID, planID != "bronze"

	// D-11: Bronze with a positive top-up balance unlocks Standard text models via OpenRouter, never Frontier.
	if planID == "bronze" {
		if mc, err := s.topup.TopupMC(ctx, workspaceID); err == nil && mc > 0 {
			set.TopupUnlock = true
			set.Tiers = appendOnce(set.Tiers, "lite", "standard")
			set.Upstreams = appendOnce(set.Upstreams, "openrouter")
		}
	}
	if riskTier == "limited" {
		set.ImagesPerDay, set.VideosPerDay, set.RPM = 0, 0, max(1, set.RPM/2)
	}
	return set, nil
}

func appendOnce(s []string, v ...string) []string {
	for _, x := range v {
		if !slices.Contains(s, x) {
			s = append(s, x)
		}
	}
	return s
}

// AllowsModel enforces tier and upstream (gateway enforces upstream again).
func (s Set) AllowsModel(m catalog.Model) error {
	if !slices.Contains(s.Tiers, m.Tier) || !slices.Contains(s.Upstreams, m.ProviderID) {
		need := "silver"
		if m.Tier == "frontier" {
			need = "gold"
		}
		return apperr.New(apperr.PlanModelNotAllow, "Your plan doesn't include this model.",
			map[string]any{"model_id": m.ID, "tier": m.Tier, "upgrade_to": need})
	}
	return nil
}
