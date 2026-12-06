package middleware

import (
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type visitor struct {
	count       int
	windowStart time.Time
}

type rateLimiter struct {
	mu     sync.Mutex
	visits map[string]*visitor
	rate   int
	window time.Duration
}

// RateLimit fixed-window limiter keyed by client IP.
// Returns 429 with Retry-After and X-RateLimit-* headers. In-memory (use Redis at multi-replica scale).
func RateLimit(requestsPerWindow int, window time.Duration) gin.HandlerFunc {
	return dualRateLimit(requestsPerWindow, window, false)
}

// RateLimitIPUser limits by "ip" and, when authenticated, also by "user:<id>".
// Either bucket exceeding the limit returns 429. Use on protected routes.
func RateLimitIPUser(requestsPerWindow int, window time.Duration) gin.HandlerFunc {
	return dualRateLimit(requestsPerWindow, window, true)
}

func dualRateLimit(requestsPerWindow int, window time.Duration, includeUser bool) gin.HandlerFunc {
	if requestsPerWindow < 1 {
		requestsPerWindow = 1
	}
	if window < time.Second {
		window = time.Second
	}
	rl := &rateLimiter{
		visits: make(map[string]*visitor),
		rate:   requestsPerWindow,
		window: window,
	}
	go rl.cleanup()

	return func(c *gin.Context) {
		ip := c.ClientIP()
		if ip == "" {
			ip = "unknown"
		}
		keys := []string{"ip:" + ip}
		if includeUser {
			if uid, ok := c.Get("user_id"); ok {
				keys = append(keys, fmt.Sprintf("user:%v", uid))
			}
		}

		now := time.Now()
		rl.mu.Lock()
		defer rl.mu.Unlock()

		for _, key := range keys {
			v, exists := rl.visits[key]
			if !exists || now.Sub(v.windowStart) >= rl.window {
				rl.visits[key] = &visitor{count: 1, windowStart: now}
				continue
			}
			v.count++
			remaining := rl.rate - v.count
			if remaining < 0 {
				remaining = 0
			}
			retry := int(rl.window.Seconds() - now.Sub(v.windowStart).Seconds())
			if retry < 1 {
				retry = 1
			}
			c.Header("X-RateLimit-Limit", fmt.Sprintf("%d", rl.rate))
			c.Header("X-RateLimit-Remaining", fmt.Sprintf("%d", remaining))
			c.Header("Retry-After", fmt.Sprintf("%d", retry))
			if v.count > rl.rate {
				c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
					"success":     false,
					"error":       "rate limit exceeded",
					"retry_after": retry,
					"message":     "Too many requests. Please wait and try again.",
				})
				return
			}
		}
		c.Header("X-RateLimit-Limit", fmt.Sprintf("%d", rl.rate))
		c.Next()
	}
}

func (rl *rateLimiter) cleanup() {
	for {
		time.Sleep(time.Minute)
		rl.mu.Lock()
		now := time.Now()
		for k, v := range rl.visits {
			if now.Sub(v.windowStart) > rl.window*2 {
				delete(rl.visits, k)
			}
		}
		rl.mu.Unlock()
	}
}
