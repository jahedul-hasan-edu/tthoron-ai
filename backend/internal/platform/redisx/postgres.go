package redisx

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Postgres is a Store backed by the app database (migration 0006), so the API runs without Redis.
// It is shared across instances: every operation is a single atomic statement, except AcquireSlot,
// which serialises per user with a transaction-scoped advisory lock.
type Postgres struct {
	pool *pgxpool.Pool
	log  *slog.Logger
	stop context.CancelFunc
}

// NewPostgres uses the given pool (it does not own it) and sweeps expired rows every sweepEvery.
func NewPostgres(pool *pgxpool.Pool, log *slog.Logger, sweepEvery time.Duration) *Postgres {
	ctx, stop := context.WithCancel(context.Background())
	p := &Postgres{pool: pool, log: log, stop: stop}
	if sweepEvery > 0 {
		go p.sweepLoop(ctx, sweepEvery)
	}
	return p
}

func (p *Postgres) sweepLoop(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := p.Sweep(ctx); err != nil && ctx.Err() == nil {
				p.log.Warn("ephemeral sweep failed", "err", err)
			}
		}
	}
}

// Sweep deletes expired rows. Readers already ignore them; this only keeps the tables small.
func (p *Postgres) Sweep(ctx context.Context) error {
	now := time.Now()
	if _, err := p.pool.Exec(ctx, `DELETE FROM app.ephemeral WHERE expires_at <= $1`, now); err != nil {
		return err
	}
	_, err := p.pool.Exec(ctx, `DELETE FROM app.ephemeral_slots WHERE expires_at <= $1`, now)
	return err
}

func (p *Postgres) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, time.Duration, error) {
	secs := int64(window.Seconds())
	if secs < 1 {
		secs = 1
	}
	now := time.Now()
	bucket := now.Unix() / secs
	k := fmt.Sprintf("rl:%s:%d", key, bucket)
	exp := time.Unix((bucket+1)*secs, 0)
	var n int64
	var e time.Time
	err := p.pool.QueryRow(ctx, `
INSERT INTO app.ephemeral (key, n, expires_at) VALUES ($1, 1, $2)
ON CONFLICT (key) DO UPDATE SET
  n          = CASE WHEN app.ephemeral.expires_at <= $3 THEN 1 ELSE app.ephemeral.n + 1 END,
  expires_at = CASE WHEN app.ephemeral.expires_at <= $3 THEN EXCLUDED.expires_at ELSE app.ephemeral.expires_at END
RETURNING n, expires_at`, k, exp, now).Scan(&n, &e)
	if err != nil {
		return false, 0, err
	}
	if n > int64(limit) {
		return false, time.Until(e), nil
	}
	return true, 0, nil
}

func (p *Postgres) AcquireSlot(ctx context.Context, user, id string, max int, ttl time.Duration) (bool, error) {
	ok := false
	err := pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		now := time.Now()
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('slots:' || $1, 0))`, user); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM app.ephemeral_slots WHERE user_key = $1 AND expires_at <= $2`, user, now); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM app.ephemeral_slots WHERE user_key = $1 AND id <> $2`, user, id).Scan(&n); err != nil {
			return err
		}
		if n >= max {
			return nil
		}
		_, err := tx.Exec(ctx, `
INSERT INTO app.ephemeral_slots (user_key, id, expires_at) VALUES ($1, $2, $3)
ON CONFLICT (user_key, id) DO UPDATE SET expires_at = EXCLUDED.expires_at`, user, id, now.Add(ttl))
		ok = err == nil
		return err
	})
	return ok, err
}

func (p *Postgres) ReleaseSlot(ctx context.Context, user, id string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := p.pool.Exec(ctx, `DELETE FROM app.ephemeral_slots WHERE user_key = $1 AND id = $2`, user, id); err != nil {
		p.log.Warn("release slot failed (it expires on its own)", "err", err)
	}
}

func (p *Postgres) Deny(ctx context.Context, sid string, ttl time.Duration) error {
	return p.Set(ctx, "deny:"+sid, "1", ttl)
}

func (p *Postgres) Denied(ctx context.Context, sid string) (bool, error) {
	_, ok, err := p.Get(ctx, "deny:"+sid)
	return ok, err
}

// PutHash merges fields into a live hash (like Redis HSET) or starts a new one, and resets the expiry.
func (p *Postgres) PutHash(ctx context.Context, key string, fields map[string]string, ttl time.Duration) error {
	now := time.Now()
	_, err := p.pool.Exec(ctx, `
INSERT INTO app.ephemeral (key, h, expires_at) VALUES ($1, $2, $3)
ON CONFLICT (key) DO UPDATE SET
  h          = CASE WHEN app.ephemeral.expires_at <= $4 THEN EXCLUDED.h ELSE app.ephemeral.h || EXCLUDED.h END,
  val        = CASE WHEN app.ephemeral.expires_at <= $4 THEN '' ELSE app.ephemeral.val END,
  expires_at = EXCLUDED.expires_at`, key, fields, now.Add(ttl), now)
	return err
}

func (p *Postgres) GetHash(ctx context.Context, key string) (map[string]string, error) {
	out := map[string]string{}
	err := p.pool.QueryRow(ctx, `SELECT h FROM app.ephemeral WHERE key = $1 AND expires_at > $2`, key, time.Now()).Scan(&out)
	if errors.Is(err, pgx.ErrNoRows) {
		return map[string]string{}, nil
	}
	if out == nil {
		out = map[string]string{}
	}
	return out, err
}

// IncrHash increments a field of a live hash. A missing or expired hash returns 0, like Memory:
// callers treat an empty hash as an expired challenge.
func (p *Postgres) IncrHash(ctx context.Context, key, field string) (int64, error) {
	var s string
	err := p.pool.QueryRow(ctx, `
UPDATE app.ephemeral
SET h = jsonb_set(h, ARRAY[$2::text], to_jsonb((COALESCE(h->>$2, '0')::bigint + 1)::text))
WHERE key = $1 AND expires_at > $3
RETURNING h->>$2`, key, field, time.Now()).Scan(&s)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(s, 10, 64)
}

func (p *Postgres) Get(ctx context.Context, key string) (string, bool, error) {
	var v string
	err := p.pool.QueryRow(ctx, `SELECT val FROM app.ephemeral WHERE key = $1 AND expires_at > $2`, key, time.Now()).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return v, err == nil, err
}

func (p *Postgres) Set(ctx context.Context, key, val string, ttl time.Duration) error {
	_, err := p.pool.Exec(ctx, `
INSERT INTO app.ephemeral (key, val, h, expires_at) VALUES ($1, $2, '{}', $3)
ON CONFLICT (key) DO UPDATE SET val = EXCLUDED.val, h = '{}', n = 0, expires_at = EXCLUDED.expires_at`,
		key, val, time.Now().Add(ttl))
	return err
}

func (p *Postgres) Del(ctx context.Context, key string) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM app.ephemeral WHERE key = $1`, key)
	return err
}

func (p *Postgres) Ping(ctx context.Context) error { return p.pool.Ping(ctx) }

// Close stops the sweeper. The pool belongs to the caller.
func (p *Postgres) Close() error { p.stop(); return nil }
