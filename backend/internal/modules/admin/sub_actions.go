package admin

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/platform/db"
)

// Admin create, edit and delete for subscriptions. Cancel and extend live in actions.go.
// A workspace has at most one live (active or past_due) subscription; the database enforces it.

// SubWriteP creates or edits a subscription. Absent fields are left as they are.
type SubWriteP struct {
	SubscriptionID    uuid.UUID  `json:"subscription_id"`
	UserID            uuid.UUID  `json:"user_id,omitempty"` // create only: the subscription goes on this user's workspace
	PlanID            *string    `json:"plan_id,omitempty"`
	Status            *string    `json:"status,omitempty"`
	PeriodEnd         *time.Time `json:"current_period_end,omitempty"`
	CancelAtPeriodEnd *bool      `json:"cancel_at_period_end,omitempty"`
	GrantCredits      bool       `json:"grant_credits,omitempty"` // create only: also grant the plan's monthly credits until the period end
}

var subStatuses = map[string]bool{"active": true, "past_due": true, "cancelled": true, "expired": true}

func (s *Service) checkPlan(ctx context.Context, id string) error {
	if id == "bronze" {
		return apperr.New(apperr.Validation, "Bronze is the free default and has no subscription")
	}
	_, err := s.cat.Plan(ctx, id)
	return err
}

func subConflict(err error) error {
	if db.IsUnique(err, "subscriptions_one_live") {
		return apperr.New(apperr.Conflict, "This user already has a live subscription. End it first or set this one to cancelled or expired")
	}
	return err
}

func (s *Service) subActions(m map[string]action) {
	subTarget := target("subscription", func(p SubWriteP) string { return p.SubscriptionID.String() })

	m["subscriptions.create"] = action{Perm: PermSubsWrite, Target: subTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[SubWriteP](raw)
			if err != nil {
				return nil, err
			}
			if p.PlanID == nil {
				return nil, apperr.New(apperr.Validation, "plan_id is required")
			}
			if err := s.checkPlan(ctx, *p.PlanID); err != nil {
				return nil, err
			}
			var u struct {
				WorkspaceID string
				Status      string
			}
			if err := s.db.Conn(ctx).Raw(`SELECT (SELECT w.id::text FROM app.workspaces w WHERE w.owner_id = u.id ORDER BY w.created_at LIMIT 1) AS workspace_id, u.status
				FROM app.users u WHERE u.id = ?`, p.UserID).Scan(&u).Error; err != nil {
				return nil, err
			}
			if u.Status == "" || u.Status == "deleted" {
				return nil, apperr.New(apperr.NotFound, "user not found")
			}
			ws, err := uuid.Parse(u.WorkspaceID)
			if err != nil {
				return nil, apperr.New(apperr.Validation, "this user has no workspace")
			}
			now := time.Now()
			end := now.Add(30 * 24 * time.Hour)
			if p.PeriodEnd != nil {
				end = *p.PeriodEnd
			}
			if !end.After(now) {
				return nil, apperr.New(apperr.Validation, "the period must end in the future")
			}
			cancel := p.CancelAtPeriodEnd != nil && *p.CancelAtPeriodEnd
			// Like a paid upgrade: the previous live subscription ends now.
			if err := s.db.Conn(ctx).Exec(`UPDATE app.subscriptions SET status = 'cancelled', current_period_end = now()
				WHERE workspace_id = ? AND status IN ('active','past_due')`, ws).Error; err != nil {
				return nil, err
			}
			if err := s.exec(ctx, `INSERT INTO app.subscriptions (id, workspace_id, plan_id, status, current_period_start, current_period_end, cancel_at_period_end, gateway)
				VALUES (?, ?, ?, 'active', ?, ?, ?, 'admin')`, p.SubscriptionID, ws, *p.PlanID, now, end, cancel); err != nil {
				return nil, subConflict(err)
			}
			if p.GrantCredits {
				plan, _ := s.cat.Plan(ctx, *p.PlanID)
				if err := s.crd.Grant(ctx, ws, "plan", plan.MonthlyCreditsMC, end, "plan:admin:"+p.SubscriptionID.String(), plan.Name+" plan credits"); err != nil {
					return nil, err
				}
			}
			return map[string]any{"subscription_id": p.SubscriptionID, "workspace_id": ws}, nil
		}}

	m["subscriptions.update"] = action{Perm: PermSubsWrite, Target: subTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[SubWriteP](raw)
			if err != nil {
				return nil, err
			}
			var cur struct {
				Start  time.Time
				Status string
			}
			if err := s.db.Conn(ctx).Raw(`SELECT current_period_start AS start, status FROM app.subscriptions WHERE id = ? FOR UPDATE`, p.SubscriptionID).Scan(&cur).Error; err != nil {
				return nil, err
			}
			if cur.Status == "" {
				return nil, apperr.New(apperr.NotFound, "subscription not found")
			}
			set, args := []string{}, []any{}
			if p.PlanID != nil {
				if err := s.checkPlan(ctx, *p.PlanID); err != nil {
					return nil, err
				}
				set, args = append(set, "plan_id = ?"), append(args, *p.PlanID)
			}
			if p.Status != nil {
				if !subStatuses[*p.Status] {
					return nil, apperr.New(apperr.Validation, "status must be active, past_due, cancelled or expired")
				}
				set, args = append(set, "status = ?"), append(args, *p.Status)
			}
			if p.PeriodEnd != nil {
				if !p.PeriodEnd.After(cur.Start) {
					return nil, apperr.New(apperr.Validation, "the period must end after it starts")
				}
				set, args = append(set, "current_period_end = ?"), append(args, *p.PeriodEnd)
			}
			if p.CancelAtPeriodEnd != nil {
				set, args = append(set, "cancel_at_period_end = ?"), append(args, *p.CancelAtPeriodEnd)
			}
			if len(set) == 0 {
				return nil, apperr.New(apperr.Validation, "nothing to change")
			}
			q := "UPDATE app.subscriptions SET "
			for i, x := range set {
				if i > 0 {
					q += ", "
				}
				q += x
			}
			return nil, subConflict(s.exec(ctx, q+" WHERE id = ?", append(args, p.SubscriptionID)...))
		}}

	m["subscriptions.delete"] = action{Perm: PermSubsWrite, Target: subTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[SubWriteP](raw)
			if err != nil {
				return nil, err
			}
			// Credits already granted stay until they expire; take them back with a credit adjustment.
			res := s.db.Conn(ctx).Exec(`DELETE FROM app.subscriptions WHERE id = ?`, p.SubscriptionID)
			if res.Error != nil {
				return nil, res.Error
			}
			if res.RowsAffected == 0 {
				return nil, apperr.New(apperr.NotFound, "subscription not found")
			}
			return nil, nil
		}}
}
