package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

const defaultMaxBodyBytes = 64 << 10 // 64 KiB for JSON APIs

// MaxBodyBytes rejects bodies larger than n (default 64KiB when n <= 0).
func MaxBodyBytes(n int64) gin.HandlerFunc {
	if n <= 0 {
		n = defaultMaxBodyBytes
	}
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, n)
		c.Next()
	}
}

// BindJSONStrict decodes JSON into dst, rejecting unknown fields and non-objects.
// Use instead of ShouldBindJSON on sensitive public endpoints.
func BindJSONStrict(c *gin.Context, dst any) error {
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	// Reject trailing junk
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return err
	}
	return nil
}

// SanitizeString trims, limits length, strips null bytes and control chars (except newline/tab).
func SanitizeString(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\x00", "")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' || r >= 32 {
			b.WriteRune(r)
		}
	}
	s = b.String()
	if maxLen > 0 && utf8.RuneCountInString(s) > maxLen {
		runes := []rune(s)
		s = string(runes[:maxLen])
	}
	return s
}

// ReadBodyCap reads the body with a size cap for custom parsers.
func ReadBodyCap(c *gin.Context, max int64) ([]byte, error) {
	if max <= 0 {
		max = defaultMaxBodyBytes
	}
	return io.ReadAll(io.LimitReader(c.Request.Body, max+1))
}

// RejectOversized is used after ReadBodyCap when len > max.
func BodyTooLarge(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{
		"success": false,
		"error":   "request body too large",
	})
}

// Restore body for downstream (after peek).
func RestoreBody(c *gin.Context, data []byte) {
	c.Request.Body = io.NopCloser(bytes.NewReader(data))
}
