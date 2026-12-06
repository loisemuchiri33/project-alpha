package middleware

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
)

// TokenRevoker persists denylist entries (Postgres). Optional — when nil, only memory is used.
type TokenRevoker interface {
	Revoke(ctx context.Context, jti string, userID *uuid.UUID, expiresAt time.Time, reason string) error
	IsRevoked(ctx context.Context, jti string) (bool, error)
}

// In-memory access-token denylist with optional durable backend.
// Memory is checked first (fast path); durable store is consulted on miss
// so multi-replica and post-restart revocations still work.
type tokenDenylist struct {
	mu       sync.RWMutex
	deny     map[string]time.Time // jti -> expires
	backend  TokenRevoker
}

var globalDeny = &tokenDenylist{deny: make(map[string]time.Time)}

func init() {
	go func() {
		for {
			time.Sleep(2 * time.Minute)
			globalDeny.cleanup()
		}
	}()
}

// SetTokenRevoker attaches a durable backend (call once at startup).
func SetTokenRevoker(r TokenRevoker) {
	globalDeny.mu.Lock()
	globalDeny.backend = r
	globalDeny.mu.Unlock()
}

// DenyToken marks a JWT ID as revoked until exp.
func DenyToken(jti string, exp time.Time) {
	DenyTokenWithReason(context.Background(), jti, nil, exp, "logout")
}

// DenyTokenWithReason revokes a token in memory and (when configured) in the database.
func DenyTokenWithReason(ctx context.Context, jti string, userID *uuid.UUID, exp time.Time, reason string) {
	if jti == "" {
		return
	}
	if exp.IsZero() {
		exp = time.Now().Add(24 * time.Hour)
	}
	globalDeny.mu.Lock()
	globalDeny.deny[jti] = exp
	backend := globalDeny.backend
	globalDeny.mu.Unlock()

	if backend != nil {
		_ = backend.Revoke(ctx, jti, userID, exp, reason)
	}
}

// IsTokenDenied reports whether jti was revoked (memory first, then durable store).
func IsTokenDenied(jti string) bool {
	if jti == "" {
		return false
	}
	globalDeny.mu.RLock()
	exp, ok := globalDeny.deny[jti]
	backend := globalDeny.backend
	globalDeny.mu.RUnlock()

	if ok {
		if time.Now().After(exp) {
			globalDeny.mu.Lock()
			delete(globalDeny.deny, jti)
			globalDeny.mu.Unlock()
			return false
		}
		return true
	}

	// Durable fallback (other replica may have revoked, or we restarted).
	if backend != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
		deferred, err := backend.IsRevoked(ctx, jti)
		cancel()
		if err == nil && deferred {
			// Warm memory so subsequent checks are free.
			globalDeny.mu.Lock()
			globalDeny.deny[jti] = time.Now().Add(15 * time.Minute)
			globalDeny.mu.Unlock()
			return true
		}
	}
	return false
}

func (d *tokenDenylist) cleanup() {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	for k, exp := range d.deny {
		if now.After(exp) {
			delete(d.deny, k)
		}
	}
}
