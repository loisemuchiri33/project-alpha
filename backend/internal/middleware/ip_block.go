package middleware

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// IPBlockChecker is implemented by repositories.IPBlocklistRepo.
type IPBlockChecker interface {
	IsBlocked(ctx context.Context, ip string) (bool, time.Time, error)
	RecordAbuse(ctx context.Context, ip, reason string, blockFor time.Duration) error
}

// IPAbuseTracker counts auth failures per IP in-process and promotes to durable blocklist.
type IPAbuseTracker struct {
	mu        sync.Mutex
	hits      map[string]*ipHit
	threshold int
	window    time.Duration
	blockFor  time.Duration
	backend   IPBlockChecker
	OnBlock   func(ctx context.Context, ip string, hits int) // optional security alert hook
}

type ipHit struct {
	count   int
	firstAt time.Time
}

func NewIPAbuseTracker(backend IPBlockChecker, threshold int, window, blockFor time.Duration) *IPAbuseTracker {
	if threshold < 5 {
		threshold = 15
	}
	if window < time.Minute {
		window = time.Hour
	}
	if blockFor < time.Minute {
		blockFor = time.Hour
	}
	t := &IPAbuseTracker{
		hits:      make(map[string]*ipHit),
		threshold: threshold,
		window:    window,
		blockFor:  blockFor,
		backend:   backend,
	}
	go func() {
		for {
			time.Sleep(2 * time.Minute)
			t.cleanup()
		}
	}()
	return t
}

func (t *IPAbuseTracker) cleanup() {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	for k, h := range t.hits {
		if now.Sub(h.firstAt) > t.window {
			delete(t.hits, k)
		}
	}
}

// RecordAuthFailure notes a failed login/OTP from ip; may durable-block the IP.
func (t *IPAbuseTracker) RecordAuthFailure(ctx context.Context, ip string) {
	if t == nil || ip == "" {
		return
	}
	t.mu.Lock()
	h, ok := t.hits[ip]
	now := time.Now()
	if !ok || now.Sub(h.firstAt) > t.window {
		h = &ipHit{count: 0, firstAt: now}
		t.hits[ip] = h
	}
	h.count++
	count := h.count
	t.mu.Unlock()

	if count >= t.threshold && t.backend != nil {
		_ = t.backend.RecordAbuse(ctx, ip, "auth_bruteforce", t.blockFor)
		if t.OnBlock != nil {
			t.OnBlock(ctx, ip, count)
		}
	}
}

// BlockedIPMiddleware rejects requests from durable-blocked IPs early.
func BlockedIPMiddleware(checker IPBlockChecker) gin.HandlerFunc {
	if checker == nil {
		return func(c *gin.Context) { c.Next() }
	}
	return func(c *gin.Context) {
		ip := c.ClientIP()
		if ip == "" {
			c.Next()
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 300*time.Millisecond)
		blocked, until, err := checker.IsBlocked(ctx, ip)
		cancel()
		if err == nil && blocked {
			retry := int(time.Until(until).Seconds())
			if retry < 1 {
				retry = 1
			}
			c.Header("Retry-After", itoa(retry))
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"success": false,
				"error":   "access temporarily denied",
			})
			return
		}
		c.Next()
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
