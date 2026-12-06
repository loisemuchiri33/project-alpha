package middleware

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// LockoutStore tracks failed auth attempts and temporary account/IP locks.
// Designed to work with Redis (preferred) or pure in-memory fallback.
type LockoutStore interface {
	// Fail increments the failure counter for key and returns remaining attempts before lock.
	// When locked, lockedUntil is non-zero.
	Fail(ctx context.Context, key string) (failures int, lockedUntil time.Time, err error)
	// Clear resets the failure counter (call on successful login).
	Clear(ctx context.Context, key string) error
	// IsLocked reports whether key is currently locked and until when.
	IsLocked(ctx context.Context, key string) (locked bool, until time.Time, err error)
}

// MemoryLockout is a process-local lockout store (not multi-instance safe).
type MemoryLockout struct {
	mu      sync.Mutex
	fails   map[string]*failState
	maxFail int
	window  time.Duration
	lockFor time.Duration
}

type failState struct {
	count    int
	firstAt  time.Time
	lockedUntil time.Time
}

// NewMemoryLockout locks a key for lockFor after maxFail failures inside window.
func NewMemoryLockout(maxFail int, window, lockFor time.Duration) *MemoryLockout {
	if maxFail < 3 {
		maxFail = 5
	}
	if window < time.Minute {
		window = 15 * time.Minute
	}
	if lockFor < time.Minute {
		lockFor = 15 * time.Minute
	}
	m := &MemoryLockout{
		fails:   make(map[string]*failState),
		maxFail: maxFail,
		window:  window,
		lockFor: lockFor,
	}
	go func() {
		for {
			time.Sleep(time.Minute)
			m.cleanup()
		}
	}()
	return m
}

func (m *MemoryLockout) Fail(_ context.Context, key string) (int, time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	s, ok := m.fails[key]
	if !ok || now.Sub(s.firstAt) > m.window {
		s = &failState{count: 0, firstAt: now}
		m.fails[key] = s
	}
	if !s.lockedUntil.IsZero() && now.Before(s.lockedUntil) {
		return s.count, s.lockedUntil, nil
	}
	s.count++
	if s.count >= m.maxFail {
		s.lockedUntil = now.Add(m.lockFor)
	}
	return s.count, s.lockedUntil, nil
}

func (m *MemoryLockout) Clear(_ context.Context, key string) error {
	m.mu.Lock()
	delete(m.fails, key)
	m.mu.Unlock()
	return nil
}

func (m *MemoryLockout) IsLocked(_ context.Context, key string) (bool, time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.fails[key]
	if !ok {
		return false, time.Time{}, nil
	}
	if !s.lockedUntil.IsZero() && time.Now().Before(s.lockedUntil) {
		return true, s.lockedUntil, nil
	}
	return false, time.Time{}, nil
}

func (m *MemoryLockout) cleanup() {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for k, s := range m.fails {
		if !s.lockedUntil.IsZero() && now.After(s.lockedUntil) && now.Sub(s.firstAt) > m.window {
			delete(m.fails, k)
		} else if s.lockedUntil.IsZero() && now.Sub(s.firstAt) > m.window {
			delete(m.fails, k)
		}
	}
}

// RedisLockout uses the cache Increment/Expire primitives.
type RedisCounter interface {
	Increment(ctx context.Context, key string) (int64, error)
	Expire(ctx context.Context, key string, ttl time.Duration) error
	Delete(ctx context.Context, keys ...string) error
	Get(ctx context.Context, key string, dest interface{}) error
	Set(ctx context.Context, key string, value interface{}, ttl time.Duration) error
	Exists(ctx context.Context, key string) (bool, error)
}

type RedisLockout struct {
	cache   RedisCounter
	maxFail int
	window  time.Duration
	lockFor time.Duration
	prefix  string
}

func NewRedisLockout(c RedisCounter, maxFail int, window, lockFor time.Duration) *RedisLockout {
	if maxFail < 3 {
		maxFail = 5
	}
	if window < time.Minute {
		window = 15 * time.Minute
	}
	if lockFor < time.Minute {
		lockFor = 15 * time.Minute
	}
	return &RedisLockout{cache: c, maxFail: maxFail, window: window, lockFor: lockFor, prefix: "lockout:"}
}

func (r *RedisLockout) failKey(key string) string { return r.prefix + "fail:" + key }
func (r *RedisLockout) lockKey(key string) string { return r.prefix + "lock:" + key }

func (r *RedisLockout) Fail(ctx context.Context, key string) (int, time.Time, error) {
	// Already locked?
	if locked, until, err := r.IsLocked(ctx, key); err == nil && locked {
		return r.maxFail, until, nil
	}
	n, err := r.cache.Increment(ctx, r.failKey(key))
	if err != nil {
		return 0, time.Time{}, err
	}
	if n == 1 {
		_ = r.cache.Expire(ctx, r.failKey(key), r.window)
	}
	var lockedUntil time.Time
	if int(n) >= r.maxFail {
		lockedUntil = time.Now().Add(r.lockFor)
		_ = r.cache.Set(ctx, r.lockKey(key), lockedUntil.Unix(), r.lockFor)
	}
	return int(n), lockedUntil, nil
}

func (r *RedisLockout) Clear(ctx context.Context, key string) error {
	_ = r.cache.Delete(ctx, r.failKey(key), r.lockKey(key))
	return nil
}

func (r *RedisLockout) IsLocked(ctx context.Context, key string) (bool, time.Time, error) {
	ok, err := r.cache.Exists(ctx, r.lockKey(key))
	if err != nil || !ok {
		return false, time.Time{}, err
	}
	var unix int64
	if err := r.cache.Get(ctx, r.lockKey(key), &unix); err != nil {
		// Key exists but unreadable — treat as locked for safety window
		return true, time.Now().Add(r.lockFor), nil
	}
	until := time.Unix(unix, 0)
	if time.Now().After(until) {
		_ = r.cache.Delete(ctx, r.lockKey(key))
		return false, time.Time{}, nil
	}
	return true, until, nil
}

// LockoutKey builds a stable key from identifier + IP (limits credential stuffing).
func LockoutKey(identifier, ip string) string {
	return fmt.Sprintf("%s|%s", identifier, ip)
}
