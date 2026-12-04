// Package httpx holds the Gin server plumbing: middleware, RFC 9457 problem responses,
// auth, CORS, and the SSE writer (01 §6.1, §6.3).
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/pkg/principal"
)

// Verifier validates an access token and returns the caller (implemented by the auth module).
type Verifier interface {
	Verify(c *gin.Context, token string) (principal.Principal, error)
}

// NewEngine builds a Gin engine. X-Forwarded-For is honoured only from trustedProxies
// (IPs or CIDRs); with none, ClientIP is the TCP peer address, so clients can't spoof it.
func NewEngine(log *slog.Logger, origins, trustedProxies []string) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	if err := r.SetTrustedProxies(trustedProxies); err != nil {
		panic("httpx: bad trusted proxies: " + err.Error()) // validated in config.Load
	}
	r.Use(gin.Recovery(), requestID(), accessLog(log), cors(origins))
	return r
}

func requestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader("X-Request-Id")
		if id == "" || len(id) > 64 {
			id = uuid.NewString()
		}
		c.Set("request_id", id)
		c.Header("X-Request-Id", id)
		c.Next()
	}
}

func accessLog(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		// Never log bodies or query strings: prompt content must not appear in logs (00 §8).
		log.Info("http", "method", c.Request.Method, "route", c.FullPath(), "status", c.Writer.Status(),
			"ms", time.Since(start).Milliseconds(), "request_id", c.GetString("request_id"))
	}
}

func cors(origins []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		o := c.GetHeader("Origin")
		if o != "" && slices.Contains(origins, o) {
			h := c.Writer.Header()
			h.Set("Access-Control-Allow-Origin", o)
			h.Set("Vary", "Origin")
			h.Set("Access-Control-Allow-Credentials", "true")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, X-Request-Id, X-Device-Id, X-App-Version, Last-Event-ID")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
			h.Set("Access-Control-Expose-Headers", "X-Request-Id, Retry-After")
			h.Set("Access-Control-Max-Age", "600")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// Auth requires a valid bearer token and puts the principal in the request context.
func Auth(v Verifier) gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.GetHeader("Authorization")
		tok, ok := strings.CutPrefix(h, "Bearer ")
		if !ok || tok == "" {
			Fail(c, apperr.New(apperr.AuthInvalid, "missing bearer token"))
			c.Abort()
			return
		}
		p, err := v.Verify(c, tok)
		if err != nil {
			Fail(c, err)
			c.Abort()
			return
		}
		c.Request = c.Request.WithContext(principal.With(c.Request.Context(), p))
		c.Header("Cache-Control", "no-store")
		c.Next()
	}
}

// P returns the authenticated principal (Auth must have run).
func P(c *gin.Context) principal.Principal {
	p, _ := principal.From(c.Request.Context())
	return p
}

// Fail writes an RFC 9457 problem+json response. Internal errors are logged, never leaked.
func Fail(c *gin.Context, err error) {
	e, ok := apperr.As(err)
	if !ok || e.Code == apperr.Internal {
		slog.Error("internal error", "err", err, "request_id", c.GetString("request_id"))
		e = apperr.New(apperr.Internal, "Something went wrong")
	}
	body := map[string]any{
		"type":       "https://docs.tthoron.ai/errors/" + string(e.Code),
		"title":      e.Msg,
		"status":     e.HTTPStatus(),
		"code":       e.Code,
		"request_id": c.GetString("request_id"),
	}
	for k, v := range e.Meta {
		body[k] = v
	}
	if ra, ok := e.Meta["retry_after_s"]; ok {
		c.Header("Retry-After", fmt.Sprint(ra))
	}
	c.Header("Content-Type", "application/problem+json")
	c.AbortWithStatusJSON(e.HTTPStatus(), body)
}

// Bind decodes JSON (unknown fields rejected, 1 MB cap) or fails with validation.failed.
func Bind(c *gin.Context, dst any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		Fail(c, apperr.New(apperr.Validation, "invalid JSON body", map[string]any{"detail": err.Error()}))
		return false
	}
	return true
}

// ErrHandled means the response was already written (e.g. by Bind).
var ErrHandled = errors.New("response already written")

// Handle adapts a func returning (value, error) to a Gin handler.
func Handle[T any](fn func(c *gin.Context) (T, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		v, err := fn(c)
		if errors.Is(err, ErrHandled) {
			return
		}
		if err != nil {
			Fail(c, err)
			return
		}
		c.JSON(http.StatusOK, v)
	}
}

// ParamUUID parses a path parameter; a bad id is a 404 (no enumeration hints).
func ParamUUID(c *gin.Context, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		return uuid.Nil, apperr.New(apperr.NotFound, "not found")
	}
	return id, nil
}

// ── SSE (01 §6.3) ────────────────────────────────────────────────────────

type SSE struct {
	c *gin.Context
	f http.Flusher
}

func StartSSE(c *gin.Context) (*SSE, error) {
	f, ok := c.Writer.(http.Flusher)
	if !ok {
		return nil, errors.New("streaming unsupported")
	}
	h := c.Writer.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	f.Flush()
	return &SSE{c: c, f: f}, nil
}

func (s *SSE) Event(id int, name string, data []byte) error {
	if _, err := fmt.Fprintf(s.c.Writer, "id: %d\nevent: %s\ndata: %s\n\n", id, name, data); err != nil {
		return err
	}
	s.f.Flush()
	return nil
}

func (s *SSE) Heartbeat() error {
	if _, err := fmt.Fprint(s.c.Writer, ": hb\n\n"); err != nil {
		return err
	}
	s.f.Flush()
	return nil
}
