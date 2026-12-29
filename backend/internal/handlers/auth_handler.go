package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/zeni-lending/backend/internal/auth"
	"github.com/zeni-lending/backend/internal/middleware"
	"github.com/zeni-lending/backend/pkg/logger"
)

type AuthHandler struct {
	svc     *auth.Service
	logger  *logger.Logger
	adminH  *AdminHandler
	lockout middleware.LockoutStore
	ipAbuse *middleware.IPAbuseTracker
}

func NewAuthHandler(svc *auth.Service, log *logger.Logger) *AuthHandler {
	return &AuthHandler{svc: svc, logger: log}
}

func (h *AuthHandler) SetAdminHandler(a *AdminHandler) {
	h.adminH = a
}

func (h *AuthHandler) SetLockout(l middleware.LockoutStore) {
	h.lockout = l
}

func (h *AuthHandler) SetIPAbuse(t *middleware.IPAbuseTracker) {
	h.ipAbuse = t
}

func (h *AuthHandler) Register(c *gin.Context) {
	var req auth.RegisterRequest
	if err := middleware.BindJSONStrict(c, &req); err != nil {
		RespondValidationError(c, err)
		return
	}
	req.Phone = middleware.SanitizeString(req.Phone, 20)
	req.Email = middleware.SanitizeString(strings.ToLower(req.Email), 254)
	req.FirstName = middleware.SanitizeString(req.FirstName, 50)
	req.LastName = middleware.SanitizeString(req.LastName, 50)
	req.Password = strings.TrimSpace(req.Password)
	if !isStrongPassword(req.Password) {
		RespondError(c, http.StatusBadRequest, "password must be 10–128 characters with letters, numbers, and a symbol")
		return
	}
	user, err := h.svc.Register(c.Request.Context(), &req)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidPhone) {
			RespondError(c, http.StatusBadRequest, "enter a valid Kenyan mobile number")
			return
		}
		if errors.Is(err, auth.ErrOTPEmailRequired) {
			RespondError(c, http.StatusBadRequest, "email is required to receive your verification code")
			return
		}
		if user != nil && errors.Is(err, auth.ErrOTPDelivery) {
			RespondCreated(c, gin.H{
				"user": user, "otp_sent": false,
				"message": "Account created, but the verification code could not be delivered. Choose a delivery option and resend it.",
			})
			return
		}
		if errors.Is(err, auth.ErrUserExists) {
			RespondError(c, http.StatusConflict, "user already exists")
			return
		}
		h.logger.Error("register failed", "error", err)
		RespondError(c, http.StatusInternalServerError, "registration failed")
		return
	}
	channel := h.svc.DefaultOTPChannel()
	RespondCreated(c, gin.H{"user": user, "otp_sent": true, "message": "Verification code sent via " + channel + "."})
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req auth.LoginRequest
	if err := middleware.BindJSONStrict(c, &req); err != nil {
		RespondValidationError(c, err)
		return
	}
	if strings.TrimSpace(req.Password) == "" {
		RespondError(c, http.StatusBadRequest, "password is required")
		return
	}
	if strings.TrimSpace(req.Phone) == "" && strings.TrimSpace(req.Email) == "" {
		RespondError(c, http.StatusBadRequest, "phone or email is required")
		return
	}

	identifier := strings.TrimSpace(req.Email)
	if identifier == "" {
		identifier = strings.TrimSpace(req.Phone)
	}
	ip := c.ClientIP()
	lockKey := middleware.LockoutKey(strings.ToLower(identifier), ip)

	// Progressive lockout: block after repeated failures from same identity+IP.
	if h.lockout != nil {
		if locked, until, _ := h.lockout.IsLocked(c.Request.Context(), lockKey); locked {
			retry := int(time.Until(until).Seconds())
			if retry < 1 {
				retry = 1
			}
			c.Header("Retry-After", fmt.Sprintf("%d", retry))
			RespondError(c, http.StatusTooManyRequests, "too many failed attempts; try again later")
			return
		}
	}

	result, err := h.svc.LoginWithEmailOrPhone(c.Request.Context(), req.Phone, req.Email, req.Password)
	if err != nil || result == nil {
		if h.lockout != nil {
			_, lockedUntil, _ := h.lockout.Fail(c.Request.Context(), lockKey)
			if !lockedUntil.IsZero() && time.Now().Before(lockedUntil) {
				if h.adminH != nil {
					h.adminH.RecordFailedLogin(c.Request.Context(), identifier, ip, c.GetHeader("User-Agent"))
				}
				retry := int(time.Until(lockedUntil).Seconds())
				if retry < 1 {
					retry = 1
				}
				c.Header("Retry-After", fmt.Sprintf("%d", retry))
				RespondError(c, http.StatusTooManyRequests, "too many failed attempts; account temporarily locked")
				return
			}
		}
		if h.adminH != nil {
			h.adminH.RecordFailedLogin(c.Request.Context(), identifier, ip, c.GetHeader("User-Agent"))
		}
		if h.ipAbuse != nil {
			h.ipAbuse.RecordAuthFailure(c.Request.Context(), ip)
		}
		if errors.Is(err, auth.ErrEmailRequired) {
			RespondError(c, http.StatusForbidden, "staff account must have an email address. Ask the CEO to update your profile.")
			return
		}
		if errors.Is(err, auth.ErrAccountClosed) {
			RespondError(c, http.StatusForbidden, "account closed or suspended — contact support")
			return
		}
		RespondError(c, http.StatusUnauthorized, "invalid credentials")
		return
	}
	// Success path: clear lockout counter (password accepted; staff may still need OTP).
	if h.lockout != nil {
		_ = h.lockout.Clear(c.Request.Context(), lockKey)
	}

	// Staff: password OK → require email OTP (no tokens yet)
	if result.Challenge != nil {
		if h.adminH != nil {
			h.adminH.RecordStaffOTPSent(c.Request.Context(), result.Challenge.UserID, c.ClientIP(), c.GetHeader("User-Agent"))
		}
		RespondOK(c, result.Challenge)
		return
	}

	resp := result.Auth
	if resp == nil {
		RespondError(c, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if h.adminH != nil && resp.User != nil && auth.IsStaffRole(resp.User.Role) {
		h.adminH.RecordLogin(c.Request.Context(), resp.User.ID, c.ClientIP(), c.GetHeader("User-Agent"))
	}
	if resp.User != nil {
		resp.User.PasswordHash = ""
	}
	RespondOK(c, resp)
}

// VerifyStaffEmailOTP completes staff 2-step login after the email code is entered.
func (h *AuthHandler) VerifyStaffEmailOTP(c *gin.Context) {
	var body struct {
		UserID string `json:"user_id" binding:"required"`
		Code   string `json:"code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondValidationError(c, err)
		return
	}
	uid, err := uuid.Parse(body.UserID)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "invalid user_id")
		return
	}
	ip := c.ClientIP()
	lockKey := middleware.LockoutKey("otp:"+uid.String(), ip)
	if h.lockout != nil {
		if locked, until, _ := h.lockout.IsLocked(c.Request.Context(), lockKey); locked {
			retry := int(time.Until(until).Seconds())
			if retry < 1 {
				retry = 1
			}
			c.Header("Retry-After", fmt.Sprintf("%d", retry))
			RespondError(c, http.StatusTooManyRequests, "too many failed codes; try again later")
			return
		}
	}
	resp, err := h.svc.VerifyStaffEmailOTP(c.Request.Context(), uid, body.Code)
	if err != nil {
		if h.lockout != nil {
			_, lockedUntil, _ := h.lockout.Fail(c.Request.Context(), lockKey)
			if !lockedUntil.IsZero() && time.Now().Before(lockedUntil) {
				if h.adminH != nil {
					h.adminH.RecordStaffOTPFailed(c.Request.Context(), uid, ip, c.GetHeader("User-Agent"))
				}
				retry := int(time.Until(lockedUntil).Seconds())
				if retry < 1 {
					retry = 1
				}
				c.Header("Retry-After", fmt.Sprintf("%d", retry))
				RespondError(c, http.StatusTooManyRequests, "too many failed codes; temporarily locked")
				return
			}
		}
		if h.adminH != nil {
			h.adminH.RecordStaffOTPFailed(c.Request.Context(), uid, ip, c.GetHeader("User-Agent"))
		}
		if h.ipAbuse != nil {
			h.ipAbuse.RecordAuthFailure(c.Request.Context(), ip)
		}
		if errors.Is(err, auth.ErrInvalidOTP) {
			RespondError(c, http.StatusUnauthorized, "invalid or expired code")
			return
		}
		RespondError(c, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if h.lockout != nil {
		_ = h.lockout.Clear(c.Request.Context(), lockKey)
	}
	if h.adminH != nil && resp.User != nil {
		h.adminH.RecordStaffOTPVerified(c.Request.Context(), resp.User.ID, ip, c.GetHeader("User-Agent"))
		h.adminH.RecordLogin(c.Request.Context(), resp.User.ID, ip, c.GetHeader("User-Agent"))
	}
	if resp.User != nil {
		resp.User.PasswordHash = ""
	}
	RespondOK(c, resp)
}

func (h *AuthHandler) ResendStaffEmailOTP(c *gin.Context) {
	var body struct {
		UserID string `json:"user_id"`
	}
	if err := middleware.BindJSONStrict(c, &body); err != nil {
		RespondValidationError(c, err)
		return
	}
	body.UserID = middleware.SanitizeString(body.UserID, 64)
	uid, err := uuid.Parse(body.UserID)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "invalid user_id")
		return
	}
	challenge, err := h.svc.ResendStaffEmailOTP(c.Request.Context(), uid)
	if err != nil {
		RespondError(c, http.StatusUnauthorized, "unable to resend code")
		return
	}
	if h.adminH != nil {
		h.adminH.RecordStaffOTPSent(c.Request.Context(), uid, c.ClientIP(), c.GetHeader("User-Agent"))
	}
	RespondOK(c, challenge)
}

func (h *AuthHandler) VerifyOTP(c *gin.Context) {
	var req struct {
		Phone string `json:"phone" binding:"required"`
		Code  string `json:"code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondValidationError(c, err)
		return
	}
	if err := h.svc.VerifyOTP(c.Request.Context(), req.Phone, req.Code); err != nil {
		RespondError(c, http.StatusBadRequest, "invalid or expired OTP")
		return
	}
	RespondOK(c, gin.H{"message": "phone verified"})
}

func (h *AuthHandler) SendOTP(c *gin.Context) {
	var req struct {
		Phone   string `json:"phone" binding:"required"`
		Channel string `json:"channel"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondValidationError(c, err)
		return
	}
	channel := strings.ToLower(strings.TrimSpace(req.Channel))
	if channel == "" {
		channel = h.svc.DefaultOTPChannel()
	}
	if channel != "" && channel != "whatsapp" && channel != "email" {
		RespondError(c, http.StatusBadRequest, "channel must be whatsapp or email")
		return
	}
	if err := h.svc.SendOTP(c.Request.Context(), req.Phone, channel); err != nil {
		if errors.Is(err, auth.ErrInvalidPhone) {
			RespondError(c, http.StatusBadRequest, "enter a valid Kenyan mobile number")
			return
		}
		if errors.Is(err, auth.ErrUserNotFound) {
			RespondError(c, http.StatusNotFound, "phone verification is unavailable for this account")
			return
		}
		h.logger.Error("phone OTP delivery failed", "channel", channel, "error", err)
		RespondError(c, http.StatusServiceUnavailable, "code could not be delivered; try the other option or retry later")
		return
	}
	RespondOK(c, gin.H{"message": "Verification code sent via " + channel + ".", "channel": channel})
}

func (h *AuthHandler) RefreshToken(c *gin.Context) {
	var req struct {
		RefreshToken string `json:"refresh_token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondValidationError(c, err)
		return
	}
	resp, err := h.svc.RefreshTokenWithMeta(c.Request.Context(), req.RefreshToken, c.ClientIP(), c.GetHeader("User-Agent"))
	if err != nil {
		RespondError(c, http.StatusUnauthorized, "invalid refresh token")
		return
	}
	if resp.User != nil {
		resp.User.PasswordHash = ""
	}
	RespondOK(c, resp)
}

func (h *AuthHandler) Profile(c *gin.Context) {
	uid, _ := c.Get("user_id")
	userID, ok := uid.(uuid.UUID)
	if !ok {
		RespondError(c, http.StatusUnauthorized, "invalid session")
		return
	}
	user, err := h.svc.GetProfile(c.Request.Context(), userID)
	if err != nil {
		RespondError(c, http.StatusNotFound, "user not found")
		return
	}
	RespondOK(c, user)
}

func (h *AuthHandler) ChangePassword(c *gin.Context) {
	uid, _ := c.Get("user_id")
	userID := uid.(uuid.UUID)
	var req struct {
		OldPassword string `json:"old_password" binding:"required"`
		NewPassword string `json:"new_password" binding:"required,min=8"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondValidationError(c, err)
		return
	}
	if !isStrongPassword(req.NewPassword) {
		RespondError(c, http.StatusBadRequest, "password must be 10–128 characters with letters, numbers, and a symbol")
		return
	}
	if err := h.svc.ChangePassword(c.Request.Context(), userID, req.OldPassword, req.NewPassword); err != nil {
		RespondError(c, http.StatusBadRequest, "password change failed")
		return
	}
	if h.adminH != nil {
		h.adminH.RecordPasswordChanged(c.Request.Context(), userID, c.ClientIP(), c.GetHeader("User-Agent"))
	}
	RespondOK(c, gin.H{"message": "password updated"})
}

// isStrongPassword requires min 10 chars, letter, digit, and one symbol.
// Extreme policy for a regulated lending stack.
func isStrongPassword(p string) bool {
	if len(p) < 10 || len(p) > 128 {
		return false
	}
	hasLetter, hasDigit, hasSymbol := false, false, false
	for _, r := range p {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			hasLetter = true
		case r >= '0' && r <= '9':
			hasDigit = true
		case r >= 33 && r <= 126:
			hasSymbol = true
		}
	}
	return hasLetter && hasDigit && hasSymbol
}
