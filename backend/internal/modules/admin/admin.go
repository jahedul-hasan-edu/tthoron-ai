// Package admin is the operator console API (admin SPEC): a separate listener and identity,
// RBAC on every route, an append-only audit log, and dual control for money and catalog changes.
package admin

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tthoron/backend/internal/config"
	"tthoron/backend/internal/modules/auth"
	"tthoron/backend/internal/modules/catalog"
	"tthoron/backend/internal/modules/credit"
	"tthoron/backend/internal/modules/subscription"
	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/pkg/secretbox"
	"tthoron/backend/internal/platform/db"
	"tthoron/backend/internal/platform/httpx"
	"tthoron/backend/internal/platform/redisx"
)

type Service struct {
	cfg     config.Config
	db      *db.DB
	rdb     redisx.Store
	auth    *auth.Service
	cat     *catalog.Service
	crd     *credit.Service
	sub     *subscription.Service
	log     *slog.Logger
	pub     ed25519.PublicKey
	actions map[string]action
	keys    *secretbox.Box // seals provider API keys before they enter a payload; nil = PROVIDER_KEYS_KEY unset
}

func New(cfg config.Config, d *db.DB, r redisx.Store, au *auth.Service, cat *catalog.Service, crd *credit.Service, sub *subscription.Service, log *slog.Logger) *Service {
	s := &Service{cfg: cfg, db: d, rdb: r, auth: au, cat: cat, crd: crd, sub: sub, log: log,
		pub: cfg.Admin.Priv.Public().(ed25519.PublicKey)}
	s.keys, _ = secretbox.New(cfg.Providers.KeysKey) // length validated by config
	s.actions = s.registry()
	return s
}

// Actor is the signed-in admin.
type Actor struct {
	ID    uuid.UUID
	SID   uuid.UUID
	Email string
	Roles []string
	IP    string
}

const actorKey = "admin.actor"

func actorOf(c *gin.Context) *Actor { a, _ := c.Get(actorKey); return a.(*Actor) }

// accepted marks a response as 202 (queued for a second admin's approval).
type accepted struct {
	Status     string    `json:"status"`
	ApprovalID uuid.UUID `json:"approval_id"`
	Action     string    `json:"action"`
}

const (
	readsPerMin  = 300
	writesPerMin = 60
	maxInFlight  = 100
)

type routeInfo struct {
	Method, Path string
	Perm         Perm
}

// routeTable records every registered admin route (used by tests to prove each declares a permission).
var routeTable []routeInfo

type router struct {
	g *gin.RouterGroup
	s *Service
}

// h registers a route. Every route must declare a permission (admin SPEC §6); none fails at boot.
func (r router) h(method, path string, perm Perm, fn func(c *gin.Context, a *Actor) (any, error)) {
	if perm == "" {
		panic("admin route without permission: " + method + " " + path)
	}
	routeTable = append(routeTable, routeInfo{method, r.g.BasePath() + path, perm})
	r.g.Handle(method, path, func(c *gin.Context) {
		a := actorOf(c)
		if !Allows(a.Roles, perm) {
			httpx.Fail(c, apperr.New(apperr.Forbidden, "Your role can't do this", map[string]any{"permission": perm}))
			return
		}
		// Per-admin rate limits (SPEC §9): reads 300/min, writes 60/min.
		kind, limit := "r", readsPerMin
		if method != http.MethodGet {
			kind, limit = "w", writesPerMin
		}
		if ok, ttl, err := r.s.rdb.Allow(c.Request.Context(), "admrl:"+kind+":"+a.ID.String(), limit, time.Minute); err == nil && !ok {
			c.Header("Retry-After", fmt.Sprint(int(ttl.Seconds())+1))
			httpx.Fail(c, apperr.New(apperr.RateLimited, "Too many requests. Slow down.", map[string]any{"retry_after_s": int(ttl.Seconds()) + 1}))
			return
		}
		v, err := fn(c, a)
		if err == httpx.ErrHandled {
			return
		}
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		if method == http.MethodGet && perm != PermSelf {
			// Reads are audited too (SPEC §8): route + path params only, never query values (PII).
			meta := map[string]any{"route": c.FullPath()}
			for _, p := range c.Params {
				meta[p.Key] = p.Value
			}
			if err := r.s.audit(c.Request.Context(), a, string(perm)+".read", "route", c.FullPath(), meta); err != nil {
				r.s.log.Error("audit read failed", "err", err)
			}
		}
		if acc, ok := v.(accepted); ok {
			c.JSON(http.StatusAccepted, acc)
			return
		}
		c.JSON(http.StatusOK, v)
	})
}

// middleware: IP allowlist, admin JWT (own key ring, aud=tthoron-admin), live session with 30 min idle / 8 h absolute.
func (s *Service) middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		tok, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || tok == "" {
			httpx.Fail(c, apperr.New(apperr.AuthInvalid, "missing bearer token"))
			return
		}
		a, err := s.verify(c.Request.Context(), tok, c.ClientIP())
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		a.IP = c.ClientIP()
		c.Set(actorKey, a)
		c.Next()
	}
}

func (s *Service) ipAllowed() gin.HandlerFunc {
	return func(c *gin.Context) {
		if len(s.cfg.Admin.AllowedCIDRs) > 0 {
			ip, err := netip.ParseAddr(c.ClientIP())
			allowed := false
			for _, p := range s.cfg.Admin.AllowedCIDRs {
				if err == nil && p.Contains(ip.Unmap()) {
					allowed = true
				}
			}
			if !allowed {
				httpx.Fail(c, apperr.New(apperr.Forbidden, "not allowed from this network"))
				return
			}
		}
		c.Next()
	}
}

// Engine builds the admin HTTP handler (served on ADMIN_ADDR).
func (s *Service) Engine() *gin.Engine {
	e := httpx.NewEngine(s.log, s.cfg.Admin.ConsoleOrigins, s.cfg.TrustedProxies)
	e.GET("/healthz", func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })
	root := e.Group("/admin/v1", inFlight(maxInFlight), s.ipAllowed())
	s.registerAuth(root)
	r := router{g: root.Group("", s.middleware()), s: s}
	s.routes(r)
	return e
}

// inFlight caps concurrent admin requests; beyond it the console gets 503 overloaded.
func inFlight(n int) gin.HandlerFunc {
	sem := make(chan struct{}, n)
	return func(c *gin.Context) {
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
			c.Next()
		default:
			c.Header("Retry-After", "1")
			httpx.Fail(c, apperr.New(apperr.Overloaded, "Admin API is busy. Retry shortly."))
		}
	}
}

// ── small helpers ──────────────────────────────────────────────────────

func list[T any](ctx context.Context, d *db.DB, q string, args ...any) ([]T, error) {
	out := []T{}
	err := d.Conn(ctx).Raw(q, args...).Scan(&out).Error
	return out, err
}

func one[T any](ctx context.Context, d *db.DB, q string, args ...any) (T, error) {
	var out T
	res := d.Conn(ctx).Raw(q, args...).Scan(&out)
	if res.Error != nil {
		return out, res.Error
	}
	if res.RowsAffected == 0 {
		return out, apperr.New(apperr.NotFound, "not found")
	}
	return out, nil
}

func encCursor(t time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(t.UTC().Format(time.RFC3339Nano) + "|" + id))
}

func decCursor(c string) (time.Time, string, bool) {
	if c == "" {
		return time.Time{}, "", false
	}
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return time.Time{}, "", false
	}
	ts, id, ok := strings.Cut(string(b), "|")
	t, err := time.Parse(time.RFC3339Nano, ts)
	return t, id, ok && err == nil
}

func limitOf(c *gin.Context) int {
	var n int
	fmt.Sscan(c.DefaultQuery("limit", "50"), &n)
	return max(1, min(n, 200))
}

func maskEmail(e string) string {
	if e == "" {
		return ""
	}
	u, d, ok := strings.Cut(e, "@")
	if !ok || len(u) == 0 {
		return "***"
	}
	return u[:1] + "***@" + d
}

func maskPhone(p string) string {
	if len(p) < 6 {
		return strings.Repeat("*", len(p))
	}
	return p[:4] + strings.Repeat("*", len(p)-6) + p[len(p)-2:]
}

func reasonOK(r string) error {
	if len(strings.TrimSpace(r)) < 3 {
		return apperr.New(apperr.Validation, "A reason is required")
	}
	return nil
}

func bind[T any](c *gin.Context) (T, error) {
	var v T
	if !httpx.Bind(c, &v) {
		return v, httpx.ErrHandled
	}
	return v, nil
}

func mustJSON(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
