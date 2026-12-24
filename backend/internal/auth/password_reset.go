package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const resetTTL = 15 * time.Minute

type ForgotPasswordRequest struct {
	Phone string `json:"phone"`
	Email string `json:"email"`
}

type ResetPasswordRequest struct {
	Token       string `json:"token"`
	NewPassword string `json:"new_password"`
}

func (s *Service) RequestPasswordReset(ctx context.Context, req *ForgotPasswordRequest) error {
	if req == nil {
		return fmt.Errorf("phone or email is required")
	}
	phone := strings.TrimSpace(req.Phone)
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if phone == "" && email == "" {
		return fmt.Errorf("phone or email is required")
	}
	if s.otpStore == nil {
		return nil
	}

	var user *User
	var err error
	if phone != "" {
		user, err = s.repo.FindByPhone(ctx, normalizePhone(phone))
	} else if finder, ok := s.repo.(interface {
		FindByEmail(context.Context, string) (*User, error)
	}); ok {
		user, err = finder.FindByEmail(ctx, email)
	} else {
		return nil
	}
	if err != nil || user == nil || !user.IsActive {
		return nil
	}

	token, err := randomToken(24)
	if err != nil {
		return nil
	}

	key := "pwdreset:" + token
	if err := s.otpStore.Set(ctx, key, &OTP{
		Code:      user.ID.String(),
		ExpiresAt: time.Now().Add(resetTTL),
		Attempts:  0,
	}); err != nil {
		if s.logger != nil {
			s.logger.Error("password reset otp store failed", "user_id", user.ID, "error", err)
		}
		return err
	}

	if s.emailSender != nil && strings.TrimSpace(user.Email) != "" {
		subj := "ZENI — reset your password"
		body := fmt.Sprintf("Hi %s,\n\nUse this code to reset your ZENI password (valid 15 minutes):\n\n%s\n\nIf you did not ask for this, ignore this message.\n\n- ZENI Security\n",
			strings.TrimSpace(user.FirstName), token)
		if err := s.emailSender.Send(user.Email, subj, body); err != nil {
			if s.logger != nil {
				s.logger.Error("password reset email send failed", "user_id", user.ID, "error", err)
			}
			return err
		}
	}

	if s.cfg != nil && s.cfg.Server.Mode != "release" && s.logger != nil {
		s.logger.Info("PASSWORD RESET TOKEN (dev only)", "user_id", user.ID)
	}
	return nil
}

func (s *Service) ResetPasswordWithToken(ctx context.Context, req *ResetPasswordRequest) error {
	if req == nil {
		return fmt.Errorf("invalid reset request")
	}
	token := strings.TrimSpace(req.Token)
	if token == "" || !strongResetPassword(req.NewPassword) {
		return fmt.Errorf("invalid reset request")
	}
	if s.otpStore == nil {
		return fmt.Errorf("reset unavailable")
	}

	key := "pwdreset:" + token
	rec, err := s.otpStore.Get(ctx, key)
	if err != nil || rec == nil {
		return fmt.Errorf("invalid or expired reset code")
	}
	if time.Now().After(rec.ExpiresAt) {
		_ = s.otpStore.Delete(ctx, key)
		return fmt.Errorf("invalid or expired reset code")
	}

	uid, err := uuid.Parse(rec.Code)
	if err != nil {
		return fmt.Errorf("invalid or expired reset code")
	}

	hash, err := HashPassword(req.NewPassword)
	if err != nil {
		return fmt.Errorf("could not update password")
	}
	if err := s.repo.UpdatePassword(ctx, uid, hash); err != nil {
		return fmt.Errorf("could not update password")
	}
	if s.refreshStore != nil {
		_ = s.refreshStore.RevokeUser(ctx, uid)
	}

	_ = s.otpStore.Delete(ctx, key)
	return nil
}

func strongResetPassword(password string) bool {
	if len(password) < 10 || len(password) > 128 {
		return false
	}
	hasLetter, hasDigit, hasSymbol := false, false, false
	for _, r := range password {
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

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
