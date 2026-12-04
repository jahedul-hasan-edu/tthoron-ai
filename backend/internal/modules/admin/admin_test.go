package admin

import (
	"crypto/ed25519"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tthoron/backend/internal/config"
	"tthoron/backend/internal/platform/redisx"
)

func testService(t *testing.T) *Service {
	t.Helper()
	var cfg config.Config
	cfg.Admin.Priv = ed25519.NewKeyFromSeed(make([]byte, 32))
	cfg.Admin.TOTPKey = make([]byte, 32)
	return New(cfg, nil, redisx.NewMemory(), nil, nil, nil, nil, slog.New(slog.DiscardHandler))
}

// Every admin route declares a permission, and the engine boots (h panics otherwise).
func TestEveryRouteHasPermission(t *testing.T) {
	gin.SetMode(gin.TestMode)
	routeTable = nil
	testService(t).Engine()
	if len(routeTable) < 40 {
		t.Fatalf("expected the full route table, got %d routes", len(routeTable))
	}
	seen := map[string]bool{}
	for _, r := range routeTable {
		if r.Perm == "" {
			t.Errorf("%s %s has no permission", r.Method, r.Path)
		}
		k := r.Method + " " + r.Path
		if seen[k] {
			t.Errorf("duplicate route %s", k)
		}
		seen[k] = true
	}
}

func TestRouteWithoutPermissionPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	router{g: gin.New().Group("/x"), s: testService(t)}.h(http.MethodGet, "/y", "", nil)
}

func TestRBACMatrix(t *testing.T) {
	cases := []struct {
		role string
		perm Perm
		want bool
	}{
		{"support", PermUsersRead, true},
		{"support", PermRefunds, false},
		{"support", PermCatalogWrite, false},
		{"support", PermApprovalsDecide, false},
		{"finance", PermRefunds, true},
		{"finance", PermUsersSuspend, false},
		{"trust_safety", PermUsersSuspend, true},
		{"trust_safety", PermPricingWrite, false},
		{"catalog", PermPricingWrite, true},
		{"catalog", PermRefunds, false},
		{"superadmin", PermRefunds, true},
		{"superadmin", PermCatalogWrite, true},
		{"nobody", PermOverview, false},
	}
	for _, c := range cases {
		if got := Allows([]string{c.role}, c.perm); got != c.want {
			t.Errorf("Allows(%s, %s) = %v, want %v", c.role, c.perm, got, c.want)
		}
	}
	if !Allows([]string{"support", "catalog"}, PermPricingWrite) {
		t.Error("roles should combine")
	}
	if !validRoles([]string{"finance"}) || validRoles([]string{"root"}) {
		t.Error("validRoles")
	}
}

// RFC 6238 appendix B, SHA-1: T=59 → 94287082 (6-digit form 287082).
func TestTOTPVector(t *testing.T) {
	secret := []byte("12345678901234567890")
	if got := hotp(secret, 1); got != "287082" {
		t.Fatalf("hotp = %s", got)
	}
	now := time.Unix(59, 0)
	if _, ok := totpCheck(secret, "287082", now); !ok {
		t.Fatal("valid code rejected")
	}
	if _, ok := totpCheck(secret, "287082", now.Add(2*time.Minute)); ok {
		t.Fatal("code accepted outside ±1 step")
	}
	if _, ok := totpCheck(secret, "28708", now); ok {
		t.Fatal("short code accepted")
	}
}

func TestSealRoundTrip(t *testing.T) {
	s := testService(t)
	box, err := s.seal([]byte("JBSWY3DPEHPK3PXP"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := s.open(box)
	if err != nil || string(plain) != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("open = %q, %v", plain, err)
	}
	box[len(box)-1] ^= 1
	if _, err := s.open(box); err == nil {
		t.Fatal("tampered ciphertext opened")
	}
}

func TestSameIP(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"10.0.0.1", "10.0.0.1", true},
		{"10.0.0.1", "10.0.0.2", false},
		{"127.0.0.1", "::1", true},
		{"::ffff:10.0.0.1", "10.0.0.1", true},
	} {
		if sameIP(c.a, c.b) != c.want {
			t.Errorf("sameIP(%s, %s) != %v", c.a, c.b, c.want)
		}
	}
}

func TestWriteRateLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := testService(t)
	e := gin.New()
	a := &Actor{ID: uuid.New(), Roles: []string{"superadmin"}}
	g := e.Group("", func(c *gin.Context) { c.Set(actorKey, a) })
	router{g: g, s: s}.h(http.MethodPost, "/w", PermSelf, func(*gin.Context, *Actor) (any, error) { return gin.H{}, nil })
	var last int
	for i := 0; i <= writesPerMin; i++ {
		w := httptest.NewRecorder()
		e.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/w", nil))
		last = w.Code
		if i < writesPerMin && w.Code != 200 {
			t.Fatalf("request %d: %d", i, w.Code)
		}
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("write %d: got %d, want 429", writesPerMin+1, last)
	}
}

func TestInFlightCap(t *testing.T) {
	gin.SetMode(gin.TestMode)
	e := gin.New()
	release := make(chan struct{})
	var started sync.WaitGroup
	started.Add(2)
	e.GET("/", inFlight(2), func(c *gin.Context) { started.Done(); <-release; c.Status(200) })
	codes := make(chan int, 2)
	for range 2 {
		go func() {
			w := httptest.NewRecorder()
			e.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
			codes <- w.Code
		}()
	}
	started.Wait()
	w := httptest.NewRecorder()
	e.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	close(release)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("third request: %d, want 503", w.Code)
	}
	got := []int{<-codes, <-codes}
	if !slices.Equal(got, []int{200, 200}) {
		t.Fatalf("held requests: %v", got)
	}
}
