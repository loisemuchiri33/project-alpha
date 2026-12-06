package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// AdminActionLogger records privileged API access for the security desk.
type AdminActionLogger interface {
	LogAdminAction(c *gin.Context, action, resource, resourceID string, details map[string]interface{})
}

// AuditAdminWrites logs POST/PUT/PATCH/DELETE on admin routes after the handler runs.
// Skips pure GET noise; focuses on actions that change state or move money.
func AuditAdminWrites(logger AdminActionLogger) gin.HandlerFunc {
	if logger == nil {
		return func(c *gin.Context) { c.Next() }
	}
	return func(c *gin.Context) {
		method := c.Request.Method
		if method == "GET" || method == "HEAD" || method == "OPTIONS" {
			c.Next()
			return
		}
		// Capture a small body sample for audit (never log passwords).
		var bodySample map[string]interface{}
		if c.Request.Body != nil && c.Request.ContentLength > 0 && c.Request.ContentLength < 4096 {
			raw, _ := io.ReadAll(c.Request.Body)
			c.Request.Body = io.NopCloser(bytes.NewBuffer(raw))
			_ = json.Unmarshal(raw, &bodySample)
			if bodySample != nil {
				for _, k := range []string{"password", "old_password", "new_password", "pin", "code", "otp"} {
					if _, ok := bodySample[k]; ok {
						bodySample[k] = "[redacted]"
					}
				}
			}
		}

		start := time.Now()
		c.Next()

		uid, _ := c.Get("user_id")
		var userID *uuid.UUID
		if id, ok := uid.(uuid.UUID); ok {
			userID = &id
		}
		_ = userID // available for future use; logger receives full gin context

		status := c.Writer.Status()
		details := map[string]interface{}{
			"method":      method,
			"path":        c.FullPath(),
			"status":      status,
			"duration_ms": time.Since(start).Milliseconds(),
		}
		if bodySample != nil {
			details["body"] = bodySample
		}
		action := "api_access_sensitive"
		if status >= 400 {
			action = "api_access_failed"
		}
		resource := "admin"
		resourceID := c.Param("id")
		logger.LogAdminAction(c, action, resource, resourceID, details)
	}
}
