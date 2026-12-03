// Package redisx provides the ephemeral-state primitives the API needs: fixed-window rate limits,
// concurrency slots, the session denylist, OTP challenges and idempotency markers
// (subset of platform/guard SPEC).
//
// Two backends implement Store:
//   - Redis (required in staging/prod; shared across instances).
//   - Memory (local dev only, single instance) when REDIS_URL is empty.
package redisx

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

type Store interface {
	Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, time.Duration, error)
	AcquireSlot(ctx context.Context, user, id string, max int, ttl time.Duration) (bool, error)
	ReleaseSlot(ctx context.Context, user, id string)
	Deny(ctx context.Context, sid string, ttl time.Duration) error
	Denied(ctx context.Context, sid string) (bool, error)

	PutHash(ctx context.Context, key string, fields map[string]string, ttl time.Duration) error
	GetHash(ctx context.Context, key string) (map[string]string, error)
	IncrHash(ctx context.Context, key, field string) (int64, error)
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
	Del(ctx context.Context, key string) error

	Ping(ctx context.Context) error
	Close() error
}

// ── Redis ─────────────────────────────────────────────────────────────────

type Redis struct{ c *redis.Client }

func OpenRedis(ctx context.Context, url string) (*Redis, error) {
	opt, err := redis.ParseURL(url)
	if err != nil {
		return nil, err
	}
	c := redis.NewClient(opt)
	if err := c.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("redis ping: %w", err)
	}
	return &Redis{c}, nil
}

func (r *Redis) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, time.Duration, error) {
	k := fmt.Sprintf("rl:%s:%d", key, time.Now().Unix()/int64(window.Seconds()))
	n, err := r.c.Incr(ctx, k).Result()
	if err != nil {
		return false, 0, err
	}
	if n == 1 {
		r.c.Expire(ctx, k, window)
	}
	if int(n) > limit {
		ttl, _ := r.c.TTL(ctx, k).Result()
		return false, ttl, nil
	}
	return true, 0, nil
}

var acquireScript = redis.NewScript(`
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', ARGV[1])
if redis.call('ZCARD', KEYS[1]) >= tonumber(ARGV[3]) then return 0 end
redis.call('ZADD', KEYS[1], ARGV[2], ARGV[4])
redis.call('EXPIRE', KEYS[1], 900)
return 1`)

func (r *Redis) AcquireSlot(ctx context.Context, user, id string, max int, ttl time.Duration) (bool, error) {
	now := time.Now()
	n, err := acquireScript.Run(ctx, r.c, []string{"slots:" + user}, now.UnixMilli(), now.Add(ttl).UnixMilli(), max, id).Int()
	return n == 1, err
}

func (r *Redis) ReleaseSlot(ctx context.Context, user, id string) {
	r.c.ZRem(context.WithoutCancel(ctx), "slots:"+user, id)
}

func (r *Redis) Deny(ctx context.Context, sid string, ttl time.Duration) error {
	return r.c.Set(ctx, "deny:"+sid, 1, ttl).Err()
}

func (r *Redis) Denied(ctx context.Context, sid string) (bool, error) {
	n, err := r.c.Exists(ctx, "deny:"+sid).Result()
	return n == 1, err
}

func (r *Redis) PutHash(ctx context.Context, key string, fields map[string]string, ttl time.Duration) error {
	p := r.c.TxPipeline()
	p.HSet(ctx, key, fields)
	p.Expire(ctx, key, ttl)
	_, err := p.Exec(ctx)
	return err
}

func (r *Redis) GetHash(ctx context.Context, key string) (map[string]string, error) {
	return r.c.HGetAll(ctx, key).Result()
}

func (r *Redis) IncrHash(ctx context.Context, key, field string) (int64, error) {
	return r.c.HIncrBy(ctx, key, field, 1).Result()
}

func (r *Redis) Get(ctx context.Context, key string) (string, bool, error) {
	v, err := r.c.Get(ctx, key).Result()
	if err == redis.Nil {
		return "", false, nil
	}
	return v, err == nil, err
}

func (r *Redis) Set(ctx context.Context, key, val string, ttl time.Duration) error {
	return r.c.Set(ctx, key, val, ttl).Err()
}

func (r *Redis) Del(ctx context.Context, key string) error { return r.c.Del(ctx, key).Err() }
func (r *Redis) Ping(ctx context.Context) error            { return r.c.Ping(ctx).Err() }
func (r *Redis) Close() error                              { return r.c.Close() }
