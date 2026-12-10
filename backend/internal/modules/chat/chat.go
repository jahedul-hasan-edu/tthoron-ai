// Package chat owns conversations, messages and the chat generation lifecycle (01 §2.3, §4.6, §4.7).
package chat

import (
	"context"
	"encoding/base64"
	"log/slog"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tthoron/backend/internal/modules/catalog"
	"tthoron/backend/internal/modules/credit"
	"tthoron/backend/internal/modules/entitlement"
	"tthoron/backend/internal/modules/gateway"
	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/pkg/ids"
	"tthoron/backend/internal/platform/db"
	"tthoron/backend/internal/platform/httpx"
	"tthoron/backend/internal/platform/redisx"
)

type Service struct {
	db  *db.DB
	rdb redisx.Store
	cat *catalog.Service
	ent *entitlement.Service
	crd *credit.Service
	gw  *gateway.Gateway
	hub *hub
	log *slog.Logger
}

func New(d *db.DB, r redisx.Store, cat *catalog.Service, ent *entitlement.Service, crd *credit.Service, gw *gateway.Gateway, log *slog.Logger) *Service {
	return &Service{db: d, rdb: r, cat: cat, ent: ent, crd: crd, gw: gw, hub: newHub(), log: log}
}

type Conversation struct {
	ID            uuid.UUID  `json:"id"`
	Title         string     `json:"title"`
	Mode          string     `json:"mode"`
	ModelID       *string    `json:"model_id"`
	CategoryID    *string    `json:"category_id"`
	HeadMessageID *uuid.UUID `json:"head_message_id"`
	Pinned        bool       `json:"pinned"`
	Archived      bool       `json:"archived"`
	LastMessageAt time.Time  `json:"last_message_at"`
	CreatedAt     time.Time  `json:"created_at"`
}

type Message struct {
	ID           uuid.UUID  `json:"id"`
	ParentID     *uuid.UUID `json:"parent_id"`
	Role         string     `json:"role"`
	Content      string     `json:"content"`
	ModelID      *string    `json:"model_id"`
	Status       string     `json:"status"`
	InTokens     int        `json:"in_tokens"`
	OutTokens    int        `json:"out_tokens"`
	CreditsMC    int64      `json:"credits_mc"`
	GenerationID *uuid.UUID `json:"generation_id"`
	CreatedAt    time.Time  `json:"created_at"`
}

const convCols = "id, title, mode, model_id, category_id, head_message_id, pinned, archived, last_message_at, created_at"

func (s *Service) create(ctx context.Context, userID, wsID uuid.UUID, modelID, mode, categoryID string) (Conversation, error) {
	if mode == "" {
		mode = "chat"
	}
	var mid, cid *string
	if modelID != "" {
		if _, err := s.cat.Model(ctx, modelID); err != nil {
			return Conversation{}, err
		}
		mid = &modelID
	}
	if categoryID != "" {
		if err := s.cat.Category(ctx, categoryID); err != nil {
			return Conversation{}, err
		}
		cid = &categoryID
	}
	c := Conversation{ID: ids.New(), Mode: mode, ModelID: mid, CategoryID: cid, LastMessageAt: time.Now(), CreatedAt: time.Now()}
	return c, s.db.Conn(ctx).Exec(`INSERT INTO app.conversations (id, workspace_id, user_id, mode, model_id, category_id) VALUES (?, ?, ?, ?, ?, ?)`,
		c.ID, wsID, userID, mode, mid, cid).Error
}

func (s *Service) get(ctx context.Context, userID, id uuid.UUID) (Conversation, error) {
	var c Conversation
	res := s.db.Conn(ctx).Raw(`SELECT `+convCols+` FROM app.conversations WHERE id = ? AND user_id = ? AND deleted_at IS NULL`, id, userID).Scan(&c)
	if res.Error == nil && res.RowsAffected == 0 {
		return c, apperr.New(apperr.NotFound, "not found") // 404, never 403 (no enumeration)
	}
	return c, res.Error
}

// list is keyset-paginated on (last_message_at, id) DESC.
func (s *Service) list(ctx context.Context, userID uuid.UUID, cursor, q string, limit int) ([]Conversation, string, error) {
	tx := s.db.Conn(ctx).Table("app.conversations").Select(convCols).
		Where("user_id = ? AND deleted_at IS NULL AND NOT archived", userID)
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		parts := strings.SplitN(string(raw), "|", 2)
		if err != nil || len(parts) != 2 {
			return nil, "", apperr.New(apperr.Validation, "bad cursor")
		}
		ts, err1 := time.Parse(time.RFC3339Nano, parts[0])
		id, err2 := uuid.Parse(parts[1])
		if err1 != nil || err2 != nil {
			return nil, "", apperr.New(apperr.Validation, "bad cursor")
		}
		tx = tx.Where("(last_message_at, id) < (?, ?)", ts, id)
	}
	if q = strings.TrimSpace(q); q != "" {
		if len(q) < 2 || len(q) > 64 {
			return nil, "", apperr.New(apperr.Validation, "search must be 2–64 characters")
		}
		tx = tx.Where("title ILIKE ?", "%"+strings.NewReplacer("%", `\%`, "_", `\_`).Replace(q)+"%")
	}
	var items []Conversation
	if err := tx.Order("pinned DESC, last_message_at DESC, id DESC").Limit(limit + 1).Scan(&items).Error; err != nil {
		return nil, "", err
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		next = base64.RawURLEncoding.EncodeToString([]byte(last.LastMessageAt.Format(time.RFC3339Nano) + "|" + last.ID.String()))
	}
	if items == nil {
		items = []Conversation{}
	}
	return items, next, nil
}

// path returns the messages on the head branch, oldest first (bounded).
func (s *Service) path(ctx context.Context, convID uuid.UUID, head *uuid.UUID, limit int) ([]Message, error) {
	var msgs []Message
	if head == nil {
		return []Message{}, nil
	}
	err := s.db.Conn(ctx).Raw(`
		WITH RECURSIVE p AS (
		  SELECT m.*, 1 AS depth FROM app.messages m WHERE m.id = ? AND m.conversation_id = ?
		  UNION ALL
		  SELECT m.*, p.depth + 1 FROM app.messages m JOIN p ON m.id = p.parent_id WHERE p.depth < ?
		)
		SELECT id, parent_id, role, content, model_id, status, in_tokens, out_tokens, credits_mc, generation_id, created_at
		FROM p ORDER BY id`, *head, convID, limit).Scan(&msgs).Error
	if msgs == nil {
		msgs = []Message{}
	}
	return msgs, err
}

type patchReq struct {
	Title    *string `json:"title"`
	Category *string `json:"category_id"` // "" clears it (general prompt only)
	Pinned   *bool   `json:"pinned"`
	Archived *bool   `json:"archived"`
	Deleted  *bool   `json:"deleted"`
}

func (s *Service) patch(ctx context.Context, userID, id uuid.UUID, r patchReq) (Conversation, error) {
	set := map[string]any{}
	if r.Title != nil {
		t := strings.TrimSpace(*r.Title)
		if t == "" || len([]rune(t)) > 120 {
			return Conversation{}, apperr.New(apperr.Validation, "title must be 1–120 characters")
		}
		set["title"] = t
	}
	if r.Pinned != nil {
		set["pinned"] = *r.Pinned
	}
	if r.Category != nil {
		if err := s.cat.Category(ctx, *r.Category); err != nil {
			return Conversation{}, err
		}
		if *r.Category == "" {
			set["category_id"] = nil
		} else {
			set["category_id"] = *r.Category
		}
	}
	if r.Archived != nil {
		set["archived"] = *r.Archived
	}
	q := s.db.Conn(ctx).Table("app.conversations").Where("id = ? AND user_id = ?", id, userID)
	if r.Deleted != nil {
		if *r.Deleted {
			set["deleted_at"] = time.Now()
			q = q.Where("deleted_at IS NULL")
		} else { // restore within 7 days
			set["deleted_at"] = nil
			q = q.Where("deleted_at > now() - interval '7 days'")
		}
	} else {
		q = q.Where("deleted_at IS NULL")
	}
	if len(set) == 0 {
		return s.get(ctx, userID, id)
	}
	res := q.Updates(set)
	if res.Error != nil {
		return Conversation{}, res.Error
	}
	if res.RowsAffected == 0 {
		return Conversation{}, apperr.New(apperr.NotFound, "not found")
	}
	if r.Deleted != nil && *r.Deleted {
		return Conversation{ID: id}, nil
	}
	return s.get(ctx, userID, id)
}

func (s *Service) Register(authed *gin.RouterGroup) {
	authed.GET("/conversations", httpx.Handle(func(c *gin.Context) (any, error) {
		items, next, err := s.list(c.Request.Context(), httpx.P(c).UserID, c.Query("cursor"), c.Query("q"), 30)
		return gin.H{"items": items, "next_cursor": next}, err
	}))
	authed.POST("/conversations", httpx.Handle(func(c *gin.Context) (Conversation, error) {
		var req struct {
			ModelID    string `json:"model_id"`
			Mode       string `json:"mode"`
			CategoryID string `json:"category_id"`
		}
		if !httpx.Bind(c, &req) {
			return Conversation{}, httpx.ErrHandled
		}
		p := httpx.P(c)
		return s.create(c.Request.Context(), p.UserID, p.WorkspaceID, req.ModelID, req.Mode, req.CategoryID)
	}))
	authed.GET("/conversations/:id", httpx.Handle(func(c *gin.Context) (Conversation, error) {
		id, err := httpx.ParamUUID(c, "id")
		if err != nil {
			return Conversation{}, err
		}
		return s.get(c.Request.Context(), httpx.P(c).UserID, id)
	}))
	authed.PATCH("/conversations/:id", httpx.Handle(func(c *gin.Context) (Conversation, error) {
		id, err := httpx.ParamUUID(c, "id")
		if err != nil {
			return Conversation{}, err
		}
		var req patchReq
		if !httpx.Bind(c, &req) {
			return Conversation{}, httpx.ErrHandled
		}
		return s.patch(c.Request.Context(), httpx.P(c).UserID, id, req)
	}))
	authed.DELETE("/conversations/:id", httpx.Handle(func(c *gin.Context) (any, error) {
		id, err := httpx.ParamUUID(c, "id")
		if err != nil {
			return nil, err
		}
		t := true
		_, err = s.patch(c.Request.Context(), httpx.P(c).UserID, id, patchReq{Deleted: &t})
		return gin.H{"deleted": true}, err
	}))
	authed.GET("/conversations/:id/messages", httpx.Handle(func(c *gin.Context) (any, error) {
		id, err := httpx.ParamUUID(c, "id")
		if err != nil {
			return nil, err
		}
		conv, err := s.get(c.Request.Context(), httpx.P(c).UserID, id)
		if err != nil {
			return nil, err
		}
		msgs, err := s.path(c.Request.Context(), id, conv.HeadMessageID, 400)
		return gin.H{"items": msgs}, err
	}))
	authed.POST("/conversations/:id/messages", s.handleSend)
	authed.GET("/generations/:id/stream", s.handleReattach)
	authed.POST("/generations/:id/cancel", s.handleCancel)
}
