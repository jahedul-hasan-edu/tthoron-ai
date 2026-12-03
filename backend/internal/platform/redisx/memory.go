package redisx

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"
)

// Memory is an in-process Store for single-instance local development only.
// State is lost on restart and is not shared between instances, so config refuses it outside local/dev.
type Memory struct {
	mu    sync.Mutex
	vals  map[string]entry
	slots map[string]map[string]time.Time
}

type entry struct {
	s   string
	h   map[string]string
	exp time.Time
}

func NewMemory() *Memory {
	m := &Memory{vals: map[string]entry{}, slots: map[string]map[string]time.Time{}}
	go m.gc()
	return m
}

func (m *Memory) gc() {
	for range time.Tick(time.Minute) {
		now := time.Now()
		m.mu.Lock()
		for k, e := range m.vals {
			if !e.exp.IsZero() && now.After(e.exp) {
				delete(m.vals, k)
			}
		}
		m.mu.Unlock()
	}
}

// live returns the entry if present and unexpired. Caller holds mu.
func (m *Memory) live(k string) (entry, bool) {
	e, ok := m.vals[k]
	if ok && !e.exp.IsZero() && time.Now().After(e.exp) {
		delete(m.vals, k)
		return entry{}, false
	}
	return e, ok
}

func (m *Memory) Allow(_ context.Context, key string, limit int, window time.Duration) (bool, time.Duration, error) {
	bucket := time.Now().Unix() / int64(window.Seconds())
	k := fmt.Sprintf("rl:%s:%d", key, bucket)
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.live(k)
	n := 1
	if ok {
		n, _ = strconv.Atoi(e.s)
		n++
	} else {
		e.exp = time.Unix((bucket+1)*int64(window.Seconds()), 0)
	}
	e.s = strconv.Itoa(n)
	m.vals[k] = e
	if n > limit {
		return false, time.Until(e.exp), nil
	}
	return true, 0, nil
}

func (m *Memory) AcquireSlot(_ context.Context, user, id string, max int, ttl time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.slots[user]
	if s == nil {
		s = map[string]time.Time{}
		m.slots[user] = s
	}
	now := time.Now()
	for k, exp := range s {
		if now.After(exp) {
			delete(s, k)
		}
	}
	if len(s) >= max {
		return false, nil
	}
	s[id] = now.Add(ttl)
	return true, nil
}

func (m *Memory) ReleaseSlot(_ context.Context, user, id string) {
	m.mu.Lock()
	delete(m.slots[user], id)
	m.mu.Unlock()
}

func (m *Memory) Deny(ctx context.Context, sid string, ttl time.Duration) error {
	return m.Set(ctx, "deny:"+sid, "1", ttl)
}

func (m *Memory) Denied(ctx context.Context, sid string) (bool, error) {
	_, ok, err := m.Get(ctx, "deny:"+sid)
	return ok, err
}

func (m *Memory) PutHash(_ context.Context, key string, fields map[string]string, ttl time.Duration) error {
	h := make(map[string]string, len(fields))
	for k, v := range fields {
		h[k] = v
	}
	m.mu.Lock()
	m.vals[key] = entry{h: h, exp: time.Now().Add(ttl)}
	m.mu.Unlock()
	return nil
}

func (m *Memory) GetHash(_ context.Context, key string) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.live(key)
	out := map[string]string{}
	if ok {
		for k, v := range e.h {
			out[k] = v
		}
	}
	return out, nil
}

func (m *Memory) IncrHash(_ context.Context, key, field string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.live(key)
	if !ok {
		return 0, nil // challenge gone; the caller treats an empty hash as expired
	}
	n, _ := strconv.ParseInt(e.h[field], 10, 64)
	n++
	e.h[field] = strconv.FormatInt(n, 10)
	return n, nil
}

func (m *Memory) Get(_ context.Context, key string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.live(key)
	return e.s, ok, nil
}

func (m *Memory) Set(_ context.Context, key, val string, ttl time.Duration) error {
	m.mu.Lock()
	m.vals[key] = entry{s: val, exp: time.Now().Add(ttl)}
	m.mu.Unlock()
	return nil
}

func (m *Memory) Del(_ context.Context, key string) error {
	m.mu.Lock()
	delete(m.vals, key)
	m.mu.Unlock()
	return nil
}

func (m *Memory) Ping(context.Context) error { return nil }
func (m *Memory) Close() error               { return nil }
