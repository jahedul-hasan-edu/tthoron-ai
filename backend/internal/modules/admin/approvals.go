package admin

import (
	"context"
	"encoding/json"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/pkg/ids"
)

// action is one mutation the console can perform. Every mutation goes through submit, so the
// dual-control policy (admin SPEC §3) is applied in one place.
type action struct {
	Perm  Perm
	Needs func(ctx context.Context, a *Actor, payload json.RawMessage) (bool, error) // nil = never
	// Exec runs inside a transaction. approvalID is uuid.Nil for immediate actions; executors use
	// idem (approval:{id} or a request-scoped key) so a retried execution is a no-op.
	Exec   func(ctx context.Context, a *Actor, payload json.RawMessage, idem string) (any, error)
	Target func(payload json.RawMessage) (string, string)
	// Secret lists payload fields kept out of the audit log (e.g. a sealed API key): the audit row
	// records that the field was set, never its value.
	Secret []string
}

func always(context.Context, *Actor, json.RawMessage) (bool, error) { return true, nil }

const approvalTTL = 24 * time.Hour

// submit validates, then either executes now (with its audit row in the same tx) or queues an
// approval and returns 202.
func (s *Service) submit(c *gin.Context, a *Actor, name string, payload any, reason string) (any, error) {
	if err := reasonOK(reason); err != nil {
		return nil, err
	}
	act, ok := s.actions[name]
	if !ok {
		return nil, apperr.New(apperr.Internal, "unknown action "+name)
	}
	if !Allows(a.Roles, act.Perm) {
		return nil, apperr.New(apperr.Forbidden, "Your role can't do this", map[string]any{"permission": act.Perm})
	}
	raw := mustJSON(payload)
	ctx := c.Request.Context()
	tt, tid := act.Target(raw)
	needs := false
	if act.Needs != nil {
		var err error
		if needs, err = act.Needs(ctx, a, raw); err != nil {
			return nil, err
		}
	}
	if needs {
		id := ids.New()
		err := s.db.WithTx(ctx, func(ctx context.Context) error {
			if err := s.db.Conn(ctx).Exec(`INSERT INTO app.admin_approvals (id, action, payload, payload_hash, reason, requested_by, status, expires_at)
				VALUES (?, ?, CAST(? AS jsonb), sha256(convert_to(CAST(? AS jsonb)::text, 'UTF8')), ?, ?, 'pending', ?)`, id, name, string(raw), string(raw), reason, a.ID, time.Now().Add(approvalTTL)).Error; err != nil {
				return err
			}
			return s.audit(ctx, a, "approval.requested", tt, tid, map[string]any{"approval_id": id, "action": name, "reason": reason, "payload": redact(raw, act.Secret)})
		})
		if err != nil {
			return nil, err
		}
		return accepted{Status: "pending_approval", ApprovalID: id, Action: name}, nil
	}
	var out any
	err := s.db.WithTx(ctx, func(ctx context.Context) error {
		var err error
		if out, err = act.Exec(ctx, a, raw, "admin:"+ids.New().String()); err != nil {
			return err
		}
		return s.audit(ctx, a, name, tt, tid, map[string]any{"reason": reason, "payload": redact(raw, act.Secret)})
	})
	if err != nil {
		return nil, err
	}
	s.cat.Invalidate()
	return gin.H{"status": "executed", "result": out}, nil
}

// redact replaces the named top-level fields of an action payload for the audit log.
func redact(raw json.RawMessage, fields []string) json.RawMessage {
	if len(fields) == 0 {
		return raw
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return json.RawMessage(`{"redacted":true}`)
	}
	for _, f := range fields {
		if v, ok := m[f]; ok && string(v) != "null" && string(v) != `""` {
			m[f] = json.RawMessage(`"[set, not logged]"`)
		}
	}
	return mustJSON(m)
}

type approvalRow struct {
	ID             uuid.UUID       `json:"id"`
	Action         string          `json:"action"`
	Payload        json.RawMessage `json:"payload"`
	PayloadHash    []byte          `json:"-"`
	Reason         string          `json:"reason"`
	RequestedBy    uuid.UUID       `json:"requested_by"`
	RequesterEmail string          `json:"requester_email"`
	RequestedAt    time.Time       `json:"requested_at"`
	Status         string          `json:"status"`
	DecidedBy      *uuid.UUID      `json:"decided_by"`
	DeciderEmail   *string         `json:"decider_email"`
	DecidedAt      *time.Time      `json:"decided_at"`
	DecisionNote   *string         `json:"decision_note"`
	ExecutedAt     *time.Time      `json:"executed_at"`
	ExpiresAt      time.Time       `json:"expires_at"`
	Error          *string         `json:"error"`
}

const approvalSelect = `SELECT p.id, p.action, p.payload, p.payload_hash, p.reason, p.requested_by, r.email::text AS requester_email,
	p.requested_at, p.status, p.decided_by, d.email::text AS decider_email, p.decided_at, p.decision_note, p.executed_at, p.expires_at, p.error
	FROM app.admin_approvals p JOIN app.admin_users r ON r.id = p.requested_by LEFT JOIN app.admin_users d ON d.id = p.decided_by`

func (s *Service) approvals(c *gin.Context, _ *Actor) (any, error) {
	return runList[approvalRow](c, s.db, listing{from: approvalSelect, sort: "requested_at", cols: []col{
		txt("action").searchable(), txt("status"), txt("reason").searchable(), txt("requester_email").searchable(),
		txt("requested_by"), tim("requested_at"), txt("decider_email").nullable().searchable(), tim("decided_at").nullable(),
		tim("executed_at").nullable(), tim("expires_at"), txt("error").nullable().searchable(),
	}})
}

// decide approves (then executes) or rejects. The decider must differ from the requester
// (also a DB CHECK) and hold the action's underlying permission.
func (s *Service) decide(c *gin.Context, a *Actor, approve bool) (any, error) {
	id, err := uuidParam(c)
	if err != nil {
		return nil, err
	}
	req, err := bind[struct {
		Note string `json:"note"`
	}](c)
	if err != nil {
		return nil, err
	}
	ctx := c.Request.Context()
	var p approvalRow
	err = s.db.WithTx(ctx, func(ctx context.Context) error {
		if p, err = one[approvalRow](ctx, s.db, approvalSelect+` WHERE p.id = ? FOR UPDATE OF p`, id); err != nil {
			return err
		}
		if err := s.canDecide(a, p); err != nil {
			return err
		}
		if p.Status != "pending" {
			return apperr.New(apperr.ConflictState, "This request is already "+p.Status)
		}
		if time.Now().After(p.ExpiresAt) {
			return apperr.New(apperr.ConflictState, "This request has expired")
		}
		st := "rejected"
		if approve {
			st = "approved"
		}
		if err := s.db.Conn(ctx).Exec(`UPDATE app.admin_approvals SET status = ?, decided_by = ?, decided_at = now(), decision_note = ? WHERE id = ?`,
			st, a.ID, req.Note, id).Error; err != nil {
			return err
		}
		tt, tid := s.actions[p.Action].Target(p.Payload)
		return s.audit(ctx, a, "approval."+st, tt, tid, map[string]any{"approval_id": id, "action": p.Action, "note": req.Note})
	})
	if err != nil {
		return nil, err
	}
	if !approve {
		return gin.H{"status": "rejected"}, nil
	}
	return s.execute(ctx, a, id)
}

func (s *Service) canDecide(a *Actor, p approvalRow) error {
	if p.RequestedBy == a.ID {
		return apperr.New(apperr.ConflictState, "You can't decide your own request. Another admin must approve it.")
	}
	act, ok := s.actions[p.Action]
	if !ok || !Allows(a.Roles, act.Perm) || !Allows(a.Roles, PermApprovalsDecide) {
		return apperr.New(apperr.Forbidden, "Your role can't approve this action")
	}
	return nil
}

// execute runs an approved (or failed, on retry) request exactly once: the status flip and the
// effect share a transaction, and effects are keyed by approval:{id}.
func (s *Service) execute(ctx context.Context, a *Actor, id uuid.UUID) (any, error) {
	var out any
	err := s.db.WithTx(ctx, func(ctx context.Context) error {
		p, err := one[approvalRow](ctx, s.db, approvalSelect+` WHERE p.id = ? FOR UPDATE OF p`, id)
		if err != nil {
			return err
		}
		if p.Status != "approved" && p.Status != "failed" {
			return apperr.New(apperr.ConflictState, "Nothing to execute: request is "+p.Status)
		}
		var intact bool
		if err := s.db.Conn(ctx).Raw(`SELECT payload_hash = sha256(convert_to(payload::text, 'UTF8')) FROM app.admin_approvals WHERE id = ?`, id).Row().Scan(&intact); err != nil {
			return err
		}
		if !intact {
			return apperr.New(apperr.ConflictState, "Approval payload does not match its hash")
		}
		act := s.actions[p.Action]
		if out, err = act.Exec(ctx, a, p.Payload, "approval:"+id.String()); err != nil {
			return err
		}
		if err := s.db.Conn(ctx).Exec(`UPDATE app.admin_approvals SET status = 'executed', executed_at = now(), error = NULL WHERE id = ?`, id).Error; err != nil {
			return err
		}
		tt, tid := act.Target(p.Payload)
		return s.audit(ctx, a, p.Action, tt, tid, map[string]any{"approval_id": id, "requested_by": p.RequestedBy, "reason": p.Reason, "payload": p.Payload})
	})
	if err != nil {
		if e, ok := apperr.As(err); ok && (e.Code == apperr.ConflictState || e.Code == apperr.NotFound) {
			return nil, err
		}
		msg := err.Error()
		if e, ok := apperr.As(err); ok {
			msg = e.Msg
		}
		_ = s.db.Conn(ctx).Exec(`UPDATE app.admin_approvals SET status = 'failed', error = ? WHERE id = ? AND status IN ('approved','failed')`, msg, id).Error
		_ = s.audit(ctx, a, "approval.failed", "approval", id.String(), map[string]any{"error": msg})
		return gin.H{"status": "failed", "error": msg}, nil
	}
	s.cat.Invalidate()
	return gin.H{"status": "executed", "result": out}, nil
}

func (s *Service) retry(c *gin.Context, a *Actor) (any, error) {
	id, err := uuidParam(c)
	if err != nil {
		return nil, err
	}
	p, err := one[approvalRow](c.Request.Context(), s.db, approvalSelect+` WHERE p.id = ?`, id)
	if err != nil {
		return nil, err
	}
	if err := s.canDecide(a, p); err != nil {
		return nil, err
	}
	return s.execute(c.Request.Context(), a, id)
}

// ExpireApprovals moves stale pending requests to expired (run by a ticker).
func (s *Service) ExpireApprovals(ctx context.Context) (int64, error) {
	var rows []struct {
		ID     uuid.UUID
		Action string
	}
	if err := s.db.Conn(ctx).Raw(`UPDATE app.admin_approvals SET status = 'expired'
		WHERE status = 'pending' AND expires_at < now() RETURNING id, action`).Scan(&rows).Error; err != nil {
		return 0, err
	}
	for _, r := range rows {
		if err := s.audit(ctx, nil, "approval.expired", "approval", r.ID.String(), map[string]any{"action": r.Action}); err != nil {
			s.log.Error("audit expiry failed", "err", err)
		}
	}
	return int64(len(rows)), nil
}

// PruneSessions deletes admin sessions that ended more than 30 days ago.
func (s *Service) PruneSessions(ctx context.Context) (int64, error) {
	res := s.db.Conn(ctx).Exec(`DELETE FROM app.admin_sessions
		WHERE COALESCE(revoked_at, expires_at) < now() - interval '30 days'`)
	return res.RowsAffected, res.Error
}

func uuidParam(c *gin.Context) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return uuid.Nil, apperr.New(apperr.NotFound, "not found")
	}
	return id, nil
}
