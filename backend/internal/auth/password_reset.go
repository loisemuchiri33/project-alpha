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
	Phone   string `json:"phone"`
	Email   string `json:"email"`
	Channel string `json:"channel"`
}

type ResetPasswordRequest struct {
	Token       string `json:"token"`
	NewPassword string `json:"new_password"`
}

func (s *Service) RequestPasswordReset(ctx context.Context, req *ForgotPasswordRequest) error {
	if req == nil {
		return fmt.Errorf("phone or email is required")
	}
	phoneInput := strings.TrimSpace(req.Phone)
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if phoneInput == "" && email == "" {
		return fmt.Errorf("phone or email is required")
	}
	if s.otpStore == nil {
		return fmt.Errorf("reset code storage unavailable")
	}

	var user *User
	var err error
	phone := ""
	if phoneInput != "" {
		phone = normalizePhone(phoneInput)
		if phone == "" {
			return ErrInvalidPhone
		}
		user, err = s.repo.FindByPhone(ctx, phone)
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
	user.Phone = normalizePhone(user.Phone)
	channel := strings.ToLower(strings.TrimSpace(req.Channel))
	if channel == "" {
		channel = s.defaultOTPChannel()
	}
	if channel != "whatsapp" && channel != "email" {
		return fmt.Errorf("unsupported OTP delivery channel")
	}

	token, err := randomToken(24)
	if err != nil {
		return fmt.Errorf("generate password reset token: %w", err)
	}

	key := "pwdreset:" + hashOTP(token, s.otpSecret())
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

	if err := s.deliverOTP(ctx, user, channel, token, "ZENI password reset code", "password reset", resetTTL); err != nil {
		_ = s.otpStore.Delete(ctx, key)
		if s.logger != nil {
			s.logger.Error("password reset code delivery failed", "user_id", user.ID, "channel", channel, "error", err)
		}
		return fmt.Errorf("%w: %v", ErrOTPDelivery, err)
	}

	if s.logger != nil {
		s.logger.Info("password reset code delivered", "user_id", user.ID, "channel", channel)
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

	key := "pwdreset:" + hashOTP(token, s.otpSecret())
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
