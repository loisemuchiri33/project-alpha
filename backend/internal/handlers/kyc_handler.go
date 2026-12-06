package handlers

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/zeni-lending/backend/internal/auth"
	"github.com/zeni-lending/backend/internal/identity"
	"github.com/zeni-lending/backend/pkg/logger"
)

type KYCHandler struct {
	logger   *logger.Logger
	users    auth.UserRepository
	identity *identity.Service
}

func NewKYCHandler(log *logger.Logger) *KYCHandler {
	return &KYCHandler{logger: log}
}

func (h *KYCHandler) SetUserRepo(r auth.UserRepository) { h.users = r }
func (h *KYCHandler) SetIdentity(s *identity.Service)   { h.identity = s }

// Submit — legacy simple upload (still sets pending). Prefer SubmitIdentity.
func (h *KYCHandler) Submit(c *gin.Context) {
	userID := c.MustGet("user_id").(uuid.UUID)
	var req struct {
		DocumentType string `json:"document_type" binding:"required"`
		DocumentURL  string `json:"document_url" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondValidationError(c, err)
		return
	}
	// Gallery-only legacy path is not enough to borrow.
	if h.users != nil {
		u, err := h.users.FindByID(c.Request.Context(), userID)
		if err == nil && u != nil {
			if u.KYCStatus != "verified" && u.KYCStatus != "approved" {
				u.KYCStatus = "pending"
				u.UpdatedAt = time.Now()
				_ = h.users.Update(c.Request.Context(), u)
			}
		}
	}
	h.logger.Info("kyc submitted (legacy)", "user", userID, "type", req.DocumentType)
	RespondCreated(c, gin.H{
		"status":  "pending",
		"message": "Document received. Complete live selfie + ID identity flow before borrowing.",
		"user_id": userID,
	})
}

// SubmitIdentity runs liveness, face match, IPRS, national ID uniqueness, device binding.
// POST /api/v1/kyc/identity
func (h *KYCHandler) SubmitIdentity(c *gin.Context) {
	if h.identity == nil {
		RespondError(c, http.StatusServiceUnavailable, "identity service unavailable")
		return
	}
	userID := c.MustGet("user_id").(uuid.UUID)
	var req identity.SubmitIdentityRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondValidationError(c, err)
		return
	}
	// Fill names from profile if omitted
	if h.users != nil && (req.FirstName == "" || req.LastName == "") {
		if u, err := h.users.FindByID(c.Request.Context(), userID); err == nil && u != nil {
			if req.FirstName == "" {
				req.FirstName = u.FirstName
			}
			if req.LastName == "" {
				req.LastName = u.LastName
			}
		}
	}
	res, err := h.identity.Submit(c.Request.Context(), userID, req)
	if res != nil {
		// Always return structured result; HTTP status reflects hard failures
		if err != nil {
			code := http.StatusBadRequest
			switch {
			case errors.Is(err, identity.ErrDuplicateNationalID):
				code = http.StatusConflict
			case errors.Is(err, identity.ErrLivenessRequired),
				errors.Is(err, identity.ErrFaceMatchRequired),
				errors.Is(err, identity.ErrIPRSMismatch),
				errors.Is(err, identity.ErrDeviceRiskHigh):
				code = http.StatusUnprocessableEntity
			}
			c.JSON(code, gin.H{"success": false, "error": err.Error(), "data": res})
			return
		}
		RespondOK(c, res)
		return
	}
	RespondError(c, http.StatusBadRequest, err.Error())
}

func (h *KYCHandler) Status(c *gin.Context) {
	userID := c.MustGet("user_id").(uuid.UUID)
	status := "not_submitted"
	limit := 0.0
	out := gin.H{"user_id": userID, "kyc_status": status, "loan_limit": limit}
	if h.users != nil {
		if u, err := h.users.FindByID(c.Request.Context(), userID); err == nil && u != nil {
			status = u.KYCStatus
			limit = u.LoanLimit
			out["kyc_status"] = status
			out["loan_limit"] = limit
		}
	}
	// Rich status from identity columns when DB available via identity service pool path is in users table —
	// Status endpoint keeps payload light; clients use can_borrow from apply errors.
	out["requirements"] = gin.H{
		"live_selfie":        true,
		"face_match":         true,
		"iprs":               true,
		"unique_national_id": true,
		"device_binding":     true,
		"staff_review":       true,
		"gallery_allowed":    false,
	}
	RespondOK(c, out)
}

// CanBorrow helper for clients
func (h *KYCHandler) CanBorrow(c *gin.Context) {
	if h.identity == nil {
		RespondError(c, http.StatusServiceUnavailable, "identity service unavailable")
		return
	}
	userID := c.MustGet("user_id").(uuid.UUID)
	err := h.identity.CanBorrow(c.Request.Context(), userID)
	if err != nil {
		RespondOK(c, gin.H{"can_borrow": false, "reason": err.Error()})
		return
	}
	RespondOK(c, gin.H{"can_borrow": true})
}

func identityErrMessage(err error) string {
	if err == nil {
		return ""
	}
	return strings.TrimSpace(err.Error())
}
