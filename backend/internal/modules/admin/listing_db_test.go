package admin

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"tthoron/backend/internal/config"
	"tthoron/backend/internal/platform/db"
	"tthoron/backend/internal/platform/redisx"
)

// Runs every console table against a real database (read-only). Set ADMIN_TEST_DSN to enable:
//
//	ADMIN_TEST_DSN=postgres://…/tthoron go test ./internal/modules/admin -run TestListingsAgainstDB
func TestListingsAgainstDB(t *testing.T) {
	dsn := os.Getenv("ADMIN_TEST_DSN")
	if dsn == "" {
		t.Skip("ADMIN_TEST_DSN not set")
	}
	gin.SetMode(gin.TestMode)
	var cfg config.Config
	cfg.DB.DSN = dsn
	cfg.DB.MaxConns = 4
	cfg.Admin.Priv = ed25519.NewKeyFromSeed(make([]byte, 32))
	cfg.Admin.TOTPKey = make([]byte, 32)
	d, err := db.Open(context.Background(), cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	s := New(cfg, d, redisx.NewMemory(), nil, nil, nil, nil, slog.New(slog.DiscardHandler))
	actor := &Actor{Roles: []string{"superadmin"}}

	call := func(h func(*gin.Context, *Actor) (any, error), path string, params map[string]string, q url.Values) (map[string]any, error) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", path+"?"+q.Encode(), nil)
		for k, v := range params {
			c.Params = append(c.Params, gin.Param{Key: k, Value: v})
		}
		out, err := h(c, actor)
		if err != nil {
			return nil, err
		}
		b, _ := json.Marshal(out)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return m, nil
	}
	f := func(fs ...filterIn) string { b, _ := json.Marshal(fs); return string(b) }
	now := time.Now().UTC()

	// Pick ids for the nested tables.
	var userID, wsID string
	_ = d.Conn(context.Background()).Raw(`SELECT u.id::text, w.id::text FROM app.users u JOIN app.workspaces w ON w.owner_id = u.id AND w.kind = 'personal' LIMIT 1`).Row().Scan(&userID, &wsID)

	type tc struct {
		name   string
		h      func(*gin.Context, *Actor) (any, error)
		params map[string]string
		q      url.Values
	}
	audit := url.Values{"from": {now.Add(-30 * 24 * time.Hour).Format(time.RFC3339)}, "to": {now.Add(time.Minute).Format(time.RFC3339)}}
	with := func(base url.Values, kv ...string) url.Values {
		v := url.Values{}
		for k, x := range base {
			v[k] = x
		}
		for i := 0; i+1 < len(kv); i += 2 {
			v.Set(kv[i], kv[i+1])
		}
		return v
	}
	cases := []tc{
		{"users", s.users, nil, url.Values{"sort": {"balance_mc"}, "order": {"desc"}, "filters": {f(filterIn{"status", "in", []any{"active", "restricted"}}, filterIn{"balance_mc", "gte", 0})}}},
		{"users search", s.users, nil, url.Values{"q": {"nobody@example.test"}}},
		{"users by name", s.users, nil, url.Values{"sort": {"display_name"}, "order": {"asc"}, "filters": {f(filterIn{"created_at", "between", []any{"2020-01-01", nil}})}}},
		{"generations", s.generations, nil, url.Values{"sort": {"ttft_ms"}, "filters": {f(filterIn{"status", "in", []any{"complete", "failed"}}, filterIn{"ttft_ms", "notnull", nil})}}},
		{"usage models", s.usageModels, nil, url.Values{"range": {"90d"}, "sort": {"avg_ttft_ms"}}},
		{"payments", s.payments, nil, url.Values{"q": {"topup"}, "sort": {"amount_poisha"}, "filters": {f(filterIn{"purpose", "eq", "topup"})}}},
		{"subscriptions", s.subscriptions, nil, url.Values{"sort": {"current_period_end"}, "filters": {f(filterIn{"cancel_at_period_end", "eq", false})}}},
		{"models", s.models, nil, url.Values{"sort": {"in_mc_per_1k"}, "filters": {f(filterIn{"modes", "contains", "text"})}}},
		{"providers", s.providers, nil, url.Values{"sort": {"models"}, "order": {"desc"}}},
		{"plans", s.plans, nil, url.Values{"sort": {"price_poisha"}}},
		{"products", s.products, nil, url.Values{"sort": {"sold_30d"}, "filters": {f(filterIn{"active", "eq", true})}}},
		{"prompts", s.prompts, nil, url.Values{"q": {"general"}}},
		{"fx", s.fx, nil, url.Values{"sort": {"effective_usd_bdt"}}},
		{"infra", s.infra, nil, nil},
		{"margin models", s.marginModels, nil, url.Values{"range": {"90d"}, "sort": {"margin_pct"}}},
		{"flags", s.flags, nil, url.Values{"filters": {f(filterIn{"enabled", "eq", true})}}},
		{"approvals", s.approvals, nil, url.Values{"sort": {"decided_at"}, "filters": {f(filterIn{"status", "nin", []any{"pending"}})}}},
		{"audit", s.auditSearch, nil, with(audit, "q", "users", "sort", "action")},
		{"admins", s.admins, nil, url.Values{"sort": {"last_login_at"}, "filters": {f(filterIn{"roles", "contains", "super"})}}},
	}
	if userID != "" {
		cases = append(cases,
			tc{"devices", s.userDevices, map[string]string{"id": userID}, url.Values{"sort": {"is_active"}}},
			tc{"sessions", s.userSessions, map[string]string{"id": userID}, url.Values{"filters": {f(filterIn{"state", "eq", "active"})}}},
			tc{"ledger", s.ledger, map[string]string{"id": wsID}, url.Values{"sort": {"amount_mc"}, "filters": {f(filterIn{"actor_email", "null", nil})}}},
			tc{"grants", s.grants, map[string]string{"id": wsID}, url.Values{"sort": {"expires_at"}, "order": {"asc"}}},
		)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Walk up to three pages of 2 with the cursor and check rows never repeat.
			q := with(c.q, "limit", "2")
			seen := map[string]bool{}
			var total float64 = -1
			for page := 0; page < 3; page++ {
				m, err := call(c.h, "/x", c.params, q)
				if err != nil {
					t.Fatalf("page %d: %v", page, err)
				}
				if page == 0 {
					if tv, ok := m["total"].(float64); ok {
						total = tv
					} else {
						t.Fatalf("first page has no total: %v", m)
					}
				}
				items, _ := m["items"].([]any)
				for _, it := range items {
					b, _ := json.Marshal(it)
					if seen[string(b)] {
						t.Fatalf("row repeated across pages: %s", b)
					}
					seen[string(b)] = true
				}
				next, _ := m["next_cursor"].(string)
				if next == "" {
					break
				}
				q = with(q, "cursor", next)
			}
			if total >= 0 && float64(len(seen)) > total {
				t.Fatalf("saw %d rows but total is %v", len(seen), total)
			}
			t.Logf("total=%v walked=%d", total, len(seen))
		})
	}

	// A bad column or operator is a 4xx, never SQL.
	if _, err := call(s.users, "/x", nil, url.Values{"filters": {f(filterIn{"email", "contains", "a"})}}); err == nil {
		t.Error("filtering users by email must be refused (PII)")
	}
	if _, err := call(s.users, "/x", nil, url.Values{"sort": {"created_at"}, "cursor": {"bm9wZQ"}}); err == nil {
		t.Error("a foreign cursor must be refused")
	}
}
