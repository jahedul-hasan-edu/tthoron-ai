// Package user serves the profile (/me) and creates per-user resources on first sign-in (01 §4.2–4.3).
package user

import (
	"context"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tthoron/backend/internal/modules/credit"
	"tthoron/backend/internal/modules/entitlement"
	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/pkg/ids"
	"tthoron/backend/internal/platform/db"
	"tthoron/backend/internal/platform/httpx"
)

type Service struct {
	db  *db.DB
	crd *credit.Service
	ent *entitlement.Service
}

func New(d *db.DB, crd *credit.Service, ent *entitlement.Service) *Service {
	return &Service{db: d, crd: crd, ent: ent}
}

// Bootstrap implements auth.Bootstrapper: personal workspace + owner membership + wallet, in the caller's tx.
func (s *Service) Bootstrap(ctx context.Context, userID uuid.UUID, name string) (uuid.UUID, error) {
	ws := ids.New()
	c := s.db.Conn(ctx)
	if err := c.Exec(`INSERT INTO app.workspaces (id, kind, name, owner_id) VALUES (?, 'personal', ?, ?)`, ws, name, userID).Error; err != nil {
		return uuid.Nil, err
	}
	if err := c.Exec(`INSERT INTO app.workspace_members (workspace_id, user_id, role) VALUES (?, ?, 'owner')`, ws, userID).Error; err != nil {
		return uuid.Nil, err
	}
	_, err := s.crd.EnsureWallet(ctx, ws)
	return ws, err
}

type Me struct {
	ID           uuid.UUID       `json:"id"`
	DisplayName  string          `json:"display_name"`
	Email        *string         `json:"email"`
	Phone        *string         `json:"phone"`
	Locale       string          `json:"locale"`
	CreatedAt    time.Time       `json:"created_at"`
	WorkspaceID  uuid.UUID       `json:"workspace_id" gorm:"-"`
	Entitlements entitlement.Set `json:"entitlements" gorm:"-"`
}

func (s *Service) me(ctx context.Context, userID, wsID uuid.UUID, risk string) (Me, error) {
	var m Me
	res := s.db.Conn(ctx).Raw(`SELECT id, display_name, email::text AS email, phone_e164 AS phone, locale, created_at FROM app.users WHERE id = ?`, userID).Scan(&m)
	if res.Error != nil {
		return m, res.Error
	}
	if res.RowsAffected == 0 {
		return m, apperr.New(apperr.NotFound, "not found")
	}
	m.WorkspaceID = wsID
	ent, err := s.ent.For(ctx, wsID, risk)
	m.Entitlements = ent
	return m, err
}

func (s *Service) Register(authed *gin.RouterGroup) {
	s.registerDevices(authed)
	authed.GET("/me", httpx.Handle(func(c *gin.Context) (Me, error) {
		p := httpx.P(c)
		return s.me(c.Request.Context(), p.UserID, p.WorkspaceID, p.RiskTier)
	}))
	authed.PATCH("/me", httpx.Handle(func(c *gin.Context) (Me, error) {
		var req struct {
			DisplayName *string `json:"display_name"`
			Locale      *string `json:"locale"`
		}
		if !httpx.Bind(c, &req) {
			return Me{}, httpx.ErrHandled
		}
		p := httpx.P(c)
		set := map[string]any{"updated_at": time.Now()}
		if req.DisplayName != nil {
			n := strings.TrimSpace(*req.DisplayName)
			if n == "" || len([]rune(n)) > 60 {
				return Me{}, apperr.New(apperr.Validation, "name must be 1–60 characters")
			}
			set["display_name"] = n
		}
		if req.Locale != nil {
			if *req.Locale != "en" && *req.Locale != "bn" {
				return Me{}, apperr.New(apperr.Validation, "locale must be en or bn")
			}
			set["locale"] = *req.Locale
		}
		if err := s.db.Conn(c.Request.Context()).Table("app.users").Where("id = ?", p.UserID).Updates(set).Error; err != nil {
			return Me{}, err
		}
		return s.me(c.Request.Context(), p.UserID, p.WorkspaceID, p.RiskTier)
	}))
}
