package handlers

import (
	"errors"
	"net/http"
	"strings"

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
	req.Channel = strings.ToLower(strings.TrimSpace(req.Channel))
	if req.Channel != "" && req.Channel != "email" && req.Channel != "whatsapp" {
		RespondError(c, http.StatusBadRequest, "channel must be whatsapp or email")
		return
	}
	// Unknown accounts keep the generic success response. Delivery failures are
	// returned so a real user can choose the other channel or retry.
	if err := h.svc.RequestPasswordReset(c.Request.Context(), &req); err != nil {
		if errors.Is(err, auth.ErrInvalidPhone) {
			RespondError(c, http.StatusBadRequest, "enter a valid Kenyan mobile number")
			return
		}
		if h.logger != nil {
			h.logger.Error("forgot password request failed", "error", err)
		}
		RespondError(c, http.StatusServiceUnavailable, "reset code could not be delivered; try the other option or retry later")
		return
	}
	RespondOK(c, gin.H{
		"message": "If an account exists for those details, a reset code was sent using the selected option.",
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
