package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/zeni-lending/backend/internal/referral"
)

type ReferralHandler struct {
	svc *referral.Service
}

func NewReferralHandler(svc *referral.Service) *ReferralHandler {
	return &ReferralHandler{svc: svc}
}

// GET /api/v1/user/referral
func (h *ReferralHandler) GetMine(c *gin.Context) {
	if h.svc == nil {
		RespondError(c, http.StatusServiceUnavailable, "referral service unavailable")
		return
	}
	uid, ok := c.Get("user_id")
	if !ok {
		RespondError(c, http.StatusUnauthorized, "unauthorized")
		return
	}
	id, ok := uid.(uuid.UUID)
	if !ok {
		RespondError(c, http.StatusUnauthorized, "unauthorized")
		return
	}
	sum, err := h.svc.GetSummary(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "failed to load referral info")
		return
	}
	RespondOK(c, sum)
}
