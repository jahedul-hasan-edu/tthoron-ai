package redisx

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Runs against a migrated database: TEST_DB_DSN=postgres://... go test ./internal/platform/redisx
func newPG(t *testing.T) (*Postgres, string) {
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TEST_DB_DSN not set")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	p := NewPostgres(pool, slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	t.Cleanup(func() { _ = p.Close() })
	pre := "test:" + uuid.NewString() + ":"
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM app.ephemeral WHERE key LIKE '%' || $1 || '%'`, pre)
		_, _ = pool.Exec(ctx, `DELETE FROM app.ephemeral_slots WHERE user_key LIKE $1 || '%'`, pre)
	})
	return p, pre
}

func TestPostgresAllow(t *testing.T) {
	p, pre := newPG(t)
	ctx := context.Background()
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, _, err := p.Allow(ctx, pre+"rl", 5, time.Hour)
			if err != nil {
				t.Error(err)
			}
			if ok {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if allowed.Load() != 5 {
		t.Fatalf("allowed %d, want 5", allowed.Load())
	}
	if ok, ttl, _ := p.Allow(ctx, pre+"rl", 5, time.Hour); ok || ttl <= 0 {
		t.Fatalf("want blocked with retry, got ok=%v ttl=%v", ok, ttl)
	}
}

func TestPostgresSlots(t *testing.T) {
	p, pre := newPG(t)
	ctx := context.Background()
	user := pre + "u"
	var got atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := p.AcquireSlot(ctx, user, uuid.NewString(), 2, time.Minute)
			if err != nil {
				t.Error(err)
			}
			if ok {
				got.Add(1)
			}
		}()
	}
	wg.Wait()
	if got.Load() != 2 {
		t.Fatalf("acquired %d, want 2", got.Load())
	}
	u2 := pre + "u2"
	if ok, _ := p.AcquireSlot(ctx, u2, "a", 1, time.Minute); !ok {
		t.Fatal("first slot refused")
	}
	if ok, _ := p.AcquireSlot(ctx, u2, "b", 1, time.Minute); ok {
		t.Fatal("second slot allowed")
	}
	p.ReleaseSlot(ctx, u2, "a")
	if ok, _ := p.AcquireSlot(ctx, u2, "b", 1, time.Minute); !ok {
		t.Fatal("slot not freed by release")
	}
	if ok, _ := p.AcquireSlot(ctx, pre+"u3", "x", 1, 50*time.Millisecond); !ok {
		t.Fatal("slot refused")
	}
	time.Sleep(100 * time.Millisecond)
	if ok, _ := p.AcquireSlot(ctx, pre+"u3", "y", 1, time.Minute); !ok {
		t.Fatal("expired slot still counted")
	}
}

func TestPostgresKVAndHash(t *testing.T) {
	p, pre := newPG(t)
	ctx := context.Background()

	if _, ok, _ := p.Get(ctx, pre+"k"); ok {
		t.Fatal("missing key found")
	}
	_ = p.Set(ctx, pre+"k", "v", time.Minute)
	if v, ok, _ := p.Get(ctx, pre+"k"); !ok || v != "v" {
		t.Fatalf("get = %q %v", v, ok)
	}
	_ = p.Del(ctx, pre+"k")
	if _, ok, _ := p.Get(ctx, pre+"k"); ok {
		t.Fatal("deleted key found")
	}
	_ = p.Set(ctx, pre+"short", "v", 50*time.Millisecond)
	time.Sleep(100 * time.Millisecond)
	if _, ok, _ := p.Get(ctx, pre+"short"); ok {
		t.Fatal("expired key found")
	}

	if d, _ := p.Denied(ctx, pre+"sid"); d {
		t.Fatal("denied before deny")
	}
	_ = p.Deny(ctx, pre+"sid", time.Minute)
	if d, _ := p.Denied(ctx, pre+"sid"); !d {
		t.Fatal("not denied")
	}

	h := pre + "otp"
	if n, _ := p.IncrHash(ctx, h, "tries"); n != 0 {
		t.Fatalf("incr on missing hash = %d", n)
	}
	_ = p.PutHash(ctx, h, map[string]string{"code": "123", "tries": "0"}, time.Minute)
	_ = p.PutHash(ctx, h, map[string]string{"extra": "x"}, time.Minute)
	for want := int64(1); want <= 3; want++ {
		if n, err := p.IncrHash(ctx, h, "tries"); err != nil || n != want {
			t.Fatalf("incr = %d %v, want %d", n, err, want)
		}
	}
	got, _ := p.GetHash(ctx, h)
	if got["code"] != "123" || got["tries"] != "3" || got["extra"] != "x" {
		t.Fatalf("hash = %v", got)
	}
	if g, _ := p.GetHash(ctx, pre+"none"); len(g) != 0 {
		t.Fatalf("missing hash = %v", g)
	}

	_ = p.Set(ctx, pre+"old", "v", -time.Second)
	if err := p.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
}
