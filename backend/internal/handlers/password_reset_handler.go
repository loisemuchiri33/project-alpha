package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/zeni-lending/backend/internal/auth"
	"github.com/zeni-lending/backend/internal/middleware"
)

func (h *AuthHandler) ForgotPassword(c *gin.Context) {
	var req auth.ForgotPasswordRequest
	if err := middleware.BindJSONStrict(c, &req); err != nil {
		RespondError(c, http.StatusBadRequest, "phone or email is required")
		return
	}
	if h.svc == nil {
		RespondError(c, http.StatusServiceUnavailable, "auth unavailable")
		return
	}
	// Always return the same response so callers cannot discover registered accounts.
	if err := h.svc.RequestPasswordReset(c.Request.Context(), &req); err != nil && h.logger != nil {
		h.logger.Error("forgot password request failed", "error", err)
	}
	RespondOK(c, gin.H{
		"message": "If an account exists for those details, a reset code was sent. Check your email.",
	})
}

func (h *AuthHandler) ResetPasswordPublic(c *gin.Context) {
	var req auth.ResetPasswordRequest
	if err := middleware.BindJSONStrict(c, &req); err != nil {
		RespondError(c, http.StatusBadRequest, "token and new_password are required")
		return
	}
	if h.svc == nil {
		RespondError(c, http.StatusServiceUnavailable, "auth unavailable")
		return
	}
	if err := h.svc.ResetPasswordWithToken(c.Request.Context(), &req); err != nil {
		RespondError(c, http.StatusBadRequest, err.Error())
		return
	}
	RespondOK(c, gin.H{
		"message": "Password updated. You can sign in with the new password.",
	})
}
