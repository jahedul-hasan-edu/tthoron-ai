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

// audit appends one row. Uses the ambient transaction when called inside WithTx, so a mutation
// and its audit row commit together. The table is append-only (trigger blocks UPDATE/DELETE).
func (s *Service) audit(ctx context.Context, a *Actor, action, targetType, targetID string, meta map[string]any) error {
	if meta == nil {
		meta = map[string]any{}
	}
	var actor *uuid.UUID
	ip := ""
	actorType := "system"
	if a != nil {
		actor, ip, actorType = &a.ID, a.IP, "admin"
	}
	return s.db.Conn(ctx).Exec(`INSERT INTO app.audit_logs (id, actor_type, actor_id, action, target_type, target_id, ip, meta)
		VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, '')::inet, ?)`, ids.New(), actorType, actor, action, targetType, targetID, ip, string(mustJSON(meta))).Error
}

type auditRow struct {
	ID         uuid.UUID       `json:"id"`
	CreatedAt  time.Time       `json:"created_at"`
	ActorType  string          `json:"actor_type"`
	ActorID    *uuid.UUID      `json:"actor_id"`
	ActorEmail string          `json:"actor_email"`
	Action     string          `json:"action"`
	TargetType string          `json:"target_type"`
	TargetID   string          `json:"target_id"`
	IP         string          `json:"ip"`
	Meta       json.RawMessage `json:"meta"`
}

// auditSearch: from/to are required and at most 31 days apart (partition pruning, SPEC §6).
func (s *Service) auditSearch(c *gin.Context, a *Actor) (any, error) {
	from, err1 := time.Parse(time.RFC3339, c.Query("from"))
	to, err2 := time.Parse(time.RFC3339, c.Query("to"))
	if err1 != nil || err2 != nil || !to.After(from) || to.Sub(from) > 31*24*time.Hour {
		return nil, apperr.New(apperr.Validation, "from and to (RFC 3339) are required and at most 31 days apart")
	}
	q := `SELECT l.id, l.created_at, l.actor_type, l.actor_id, COALESCE(au.email::text, '') AS actor_email, l.action,
		l.target_type, l.target_id, COALESCE(host(l.ip), '') AS ip, l.meta
		FROM app.audit_logs l LEFT JOIN app.admin_users au ON au.id = l.actor_id
		WHERE l.created_at >= ? AND l.created_at < ?`
	args := []any{from, to}
	actorID := c.Query("actor_id")
	if auditScopeSelf(a.Roles) {
		actorID = a.ID.String()
	}
	if actorID != "" {
		q += ` AND l.actor_id = ?`
		args = append(args, actorID)
	}
	if v := c.Query("action"); v != "" {
		q += ` AND l.action LIKE ?`
		args = append(args, v+"%")
	}
	if v := c.Query("target_type"); v != "" {
		q += ` AND l.target_type = ?`
		args = append(args, v)
	}
	if v := c.Query("target_id"); v != "" {
		q += ` AND l.target_id = ?`
		args = append(args, v)
	}
	if !c.GetBool("audit.include_reads") && c.Query("include_reads") != "1" {
		q += ` AND l.action NOT LIKE '%.read'`
	}
	if t, id, ok := decCursor(c.Query("cursor")); ok {
		q += ` AND (l.created_at, l.id) < (?, ?)`
		args = append(args, t, id)
	}
	lim := limitOf(c)
	q += ` ORDER BY l.created_at DESC, l.id DESC LIMIT ?`
	args = append(args, lim)
	rows, err := list[auditRow](c.Request.Context(), s.db, q, args...)
	if err != nil {
		return nil, err
	}
	var next string
	if len(rows) == lim {
		last := rows[len(rows)-1]
		next = encCursor(last.CreatedAt, last.ID.String())
	}
	return gin.H{"items": rows, "next_cursor": next}, nil
}
