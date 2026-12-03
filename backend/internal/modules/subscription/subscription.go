// Package subscription tracks the active membership tier per workspace (01 §4.12).
// Bronze has no row: Current() synthesizes it. Paid periods are prepaid 30 days.
package subscription

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tthoron/backend/internal/modules/catalog"
	"tthoron/backend/internal/modules/credit"
	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/pkg/ids"
	"tthoron/backend/internal/platform/db"
	"tthoron/backend/internal/platform/httpx"
)

const period = 30 * 24 * time.Hour

type Service struct {
	db  *db.DB
	cat *catalog.Service
	crd *credit.Service
}

func New(d *db.DB, cat *catalog.Service, crd *credit.Service) *Service {
	return &Service{db: d, cat: cat, crd: crd}
}

type View struct {
	ID                *uuid.UUID `json:"id"`
	PlanID            string     `json:"plan_id"`
	Status            string     `json:"status"`
	CurrentPeriodEnd  *time.Time `json:"current_period_end"`
	CancelAtPeriodEnd bool       `json:"cancel_at_period_end"`
}

func (s *Service) Current(ctx context.Context, workspaceID uuid.UUID) (View, error) {
	var v View
	res := s.db.Conn(ctx).Raw(`SELECT id, plan_id, status, current_period_end, cancel_at_period_end FROM app.subscriptions
		WHERE workspace_id = ? AND status IN ('active','past_due') AND current_period_end > now()`, workspaceID).Scan(&v)
	if res.Error != nil {
		return v, res.Error
	}
	if res.RowsAffected == 0 {
		// Lapsed rows become 'expired' lazily; Bronze is the floor.
		s.db.Conn(ctx).Exec(`UPDATE app.subscriptions SET status = 'expired' WHERE workspace_id = ? AND status IN ('active','past_due') AND current_period_end <= now()`, workspaceID)
		return View{PlanID: "bronze", Status: "active"}, nil
	}
	return v, nil
}

// ActivePlanID implements entitlement.PlanResolver.
func (s *Service) ActivePlanID(ctx context.Context, workspaceID uuid.UUID) (string, error) {
	v, err := s.Current(ctx, workspaceID)
	return v.PlanID, err
}

// Quote validates a purchase of planID and returns its price (payment calls this before creating an intent).
func (s *Service) Quote(ctx context.Context, workspaceID uuid.UUID, planID string) (int64, int64, error) {
	p, err := s.cat.Plan(ctx, planID)
	if err != nil || p.PricePoisha == 0 {
		return 0, 0, apperr.New(apperr.Validation, "choose Silver or Gold")
	}
	cur, err := s.Current(ctx, workspaceID)
	if err != nil {
		return 0, 0, err
	}
	if cur.PlanID == planID && !cur.CancelAtPeriodEnd {
		return 0, 0, apperr.New(apperr.Conflict, "You're already on this plan.")
	}
	return p.PricePoisha, p.MonthlyCreditsMC, nil
}

// Fulfil runs inside the payment fulfilment tx. Upgrades take effect immediately with a fresh
// 30-day period; the previous paid row is closed. Top-up credits always survive plan changes.
func (s *Service) Fulfil(ctx context.Context, workspaceID uuid.UUID, planID string, intentID uuid.UUID, gateway string) error {
	p, err := s.cat.Plan(ctx, planID)
	if err != nil {
		return err
	}
	now := time.Now()
	if err := s.db.Conn(ctx).Exec(`UPDATE app.subscriptions SET status = 'cancelled', current_period_end = ?
		WHERE workspace_id = ? AND status IN ('active','past_due')`, now, workspaceID).Error; err != nil {
		return err
	}
	end := now.Add(period)
	if err := s.db.Conn(ctx).Exec(`INSERT INTO app.subscriptions (id, workspace_id, plan_id, status, current_period_start, current_period_end, gateway, agreement_ref)
		VALUES (?, ?, ?, 'active', ?, ?, ?, ?)`, ids.New(), workspaceID, planID, now, end, gateway, intentID.String()).Error; err != nil {
		return err
	}
	return s.crd.Grant(ctx, workspaceID, "plan", p.MonthlyCreditsMC, end, "plan:"+intentID.String(), p.Name+" plan credits")
}

func (s *Service) Cancel(ctx context.Context, workspaceID uuid.UUID, cancel bool) (View, error) {
	res := s.db.Conn(ctx).Exec(`UPDATE app.subscriptions SET cancel_at_period_end = ? WHERE workspace_id = ? AND status = 'active'`, cancel, workspaceID)
	if res.Error != nil {
		return View{}, res.Error
	}
	if res.RowsAffected == 0 {
		return View{}, apperr.New(apperr.NotFound, "no paid subscription")
	}
	return s.Current(ctx, workspaceID)
}

func (s *Service) Register(authed *gin.RouterGroup) {
	authed.GET("/billing/subscription", httpx.Handle(func(c *gin.Context) (View, error) {
		return s.Current(c.Request.Context(), httpx.P(c).WorkspaceID)
	}))
	authed.POST("/billing/subscription/cancel", httpx.Handle(func(c *gin.Context) (View, error) {
		return s.Cancel(c.Request.Context(), httpx.P(c).WorkspaceID, true)
	}))
	authed.POST("/billing/subscription/resume", httpx.Handle(func(c *gin.Context) (View, error) {
		return s.Cancel(c.Request.Context(), httpx.P(c).WorkspaceID, false)
	}))
}
