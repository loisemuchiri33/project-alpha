package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/argon2"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"

	"github.com/zeni-lending/backend/internal/config"
	"github.com/zeni-lending/backend/pkg/logger"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrAccountClosed      = errors.New("account closed or suspended — contact support")
	ErrUserNotFound       = errors.New("user not found")
	ErrUserExists         = errors.New("user already exists")
	ErrInvalidPhone       = errors.New("invalid Kenyan phone number")
	ErrOTPEmailRequired   = errors.New("email is required for verification")
	ErrInvalidOTP         = errors.New("invalid or expired OTP")
	ErrOTPDelivery        = errors.New("OTP delivery failed")
	ErrEmailRequired      = errors.New("staff account requires a verified email")
	ErrStaffOTPRequired   = errors.New("email verification code required")
	ErrTokenExpired       = errors.New("token expired")
	ErrTokenInvalid       = errors.New("token invalid")
)

// EnsureAccountUsable blocks login for closed or suspended accounts.
// CloseAccount sets is_active=false so the user cannot access the app.
func EnsureAccountUsable(u *User) error {
	if u == nil {
		return ErrInvalidCredentials
	}
	if !u.IsActive {
		return ErrAccountClosed
	}
	return nil
}

type Service struct {
	cfg           *config.Config
	logger        *logger.Logger
	repo          UserRepository
	otpStore      OTPStore
	referral      ReferralApplier
	tokenGen      TokenGenerator
	emailSender   EmailSender
	otpDispatcher OTPDispatcher
	refreshStore  RefreshTokenStore
	alerter       SecurityAlerter
}

// SecurityAlerter notifies the CEO / security channel of high-risk events.
type SecurityAlerter interface {
	Alert(ctx context.Context, title, body string) error
}

// EmailSender sends transactional email (staff login OTP).
type EmailSender interface {
	Send(to, subject, body string) error
}

// OTPDispatcher sends phone OTPs over WhatsApp or another phone channel.
// phoneE164 is always in +254... form.
type OTPDispatcher interface {
	SendPhoneOTP(ctx context.Context, phoneE164, code string) error
}

type UserRepository interface {
	Create(ctx context.Context, user *User) error
	FindByPhone(ctx context.Context, phone string) (*User, error)
	FindByID(ctx context.Context, id uuid.UUID) (*User, error)
	Update(ctx context.Context, user *User) error
	UpdatePassword(ctx context.Context, userID uuid.UUID, hash string) error
}

type OTPStore interface {
	Set(ctx context.Context, key string, otp *OTP) error
	Get(ctx context.Context, key string) (*OTP, error)
	Delete(ctx context.Context, key string) error
}

type TokenGenerator interface {
	GenerateAccessToken(user *User) (string, error)
	GenerateRefreshToken(user *User) (string, error)
	VerifyToken(tokenStr string) (*Claims, error)
	VerifyTokenOfType(tokenStr string, wantType string) (*Claims, error)
}

// RefreshTokenStore persists refresh tokens for rotation and reuse detection.
type RefreshTokenStore interface {
	Store(ctx context.Context, userID, familyID uuid.UUID, rawToken string, expiresAt time.Time, ip, ua string) error
	Lookup(ctx context.Context, hash string) (id, userID, familyID uuid.UUID, expiresAt time.Time, revoked bool, err error)
	Rotate(ctx context.Context, oldID, userID, familyID uuid.UUID, newRaw string, expiresAt time.Time, ip, ua string) error
	RevokeFamily(ctx context.Context, familyID uuid.UUID) error
	RevokeUser(ctx context.Context, userID uuid.UUID) error
}

type User struct {
	ID              uuid.UUID `json:"id" db:"id"`
	Phone           string    `json:"phone" db:"phone"`
	Email           string    `json:"email" db:"email"`
	FirstName       string    `json:"first_name" db:"first_name"`
	LastName        string    `json:"last_name" db:"last_name"`
	PasswordHash    string    `json:"-" db:"password_hash"`
	Role            string    `json:"role" db:"role"`
	KYCStatus       string    `json:"kyc_status" db:"kyc_status"`
	CreditScore     int       `json:"credit_score" db:"credit_score"`
	RiskLevel       string    `json:"risk_level" db:"risk_level"`
	LoanLimit       float64   `json:"loan_limit" db:"loan_limit"`
	IsActive        bool      `json:"is_active" db:"is_active"`
	IsPhoneVerified bool      `json:"is_phone_verified" db:"is_phone_verified"`
	CreatedAt       time.Time `json:"created_at" db:"created_at"`
	UpdatedAt       time.Time `json:"updated_at" db:"updated_at"`
}

// Staff roles that may access /admin routes.
// Custom titles created by the CEO (e.g. "collections", "underwriter") count as staff
// so they receive email OTP and can use the workers portal.
func IsStaffRole(role string) bool {
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" || role == "user" || role == "borrower" {
		return false
	}
	switch role {
	case "admin", "superadmin", "agent", "worker", "underwriter", "collections", "support", "ops":
		return true
	default:
		// Any other non-borrower title is treated as staff (CEO-defined roles).
		return true
	}
}

// Roles allowed to approve/reject loans.
func CanApproveLoans(role string) bool {
	return role == "admin" || role == "superadmin"
}

type OTP struct {
	// Code is only populated in-memory when generating; never persisted in production stores.
	// CodeHash is HMAC-SHA256 hex of the code (what Redis/DB should hold).
	Code      string    `json:"code,omitempty"`
	CodeHash  string    `json:"code_hash,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
	Attempts  int       `json:"attempts"`
}

type RegisterRequest struct {
	Phone        string `json:"phone" validate:"required"`
	FirstName    string `json:"first_name" validate:"required,min=2,max=50"`
	LastName     string `json:"last_name" validate:"required,min=2,max=50"`
	Email        string `json:"email" validate:"omitempty,email"`
	Password     string `json:"password" validate:"required,min=8,max=128"`
	ReferralCode string `json:"referral_code"`
}

type LoginRequest struct {
	Phone    string `json:"phone"`
	Email    string `json:"email"`
	Password string `json:"password" validate:"required"`
}

type AuthResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	User         *User  `json:"user"`
}

type Claims struct {
	UserID    uuid.UUID `json:"user_id"`
	Phone     string    `json:"phone"`
	Role      string    `json:"role"`
	TokenType string    `json:"typ,omitempty"`
	jwt.RegisteredClaims
}

func NewService(cfg *config.Config, logger *logger.Logger, repo UserRepository, otpStore OTPStore, tokenGen TokenGenerator) *Service {
	return &Service{cfg: cfg, logger: logger, repo: repo, otpStore: otpStore, tokenGen: tokenGen}
}

func (s *Service) SetEmailSender(e EmailSender)        { s.emailSender = e }
func (s *Service) SetOTPDispatcher(d OTPDispatcher)    { s.otpDispatcher = d }
func (s *Service) SetRefreshStore(r RefreshTokenStore) { s.refreshStore = r }
func (s *Service) SetAlerter(a SecurityAlerter)        { s.alerter = a }

// ReferralApplier links referred_by on register (implemented by referral.Service).
type ReferralApplier interface {
	ApplyCodeOnRegister(ctx context.Context, newUserID uuid.UUID, referralCode string) error
}

func (s *Service) SetReferral(r ReferralApplier) { s.referral = r }

func (s *Service) Register(ctx context.Context, req *RegisterRequest) (*User, error) {
	phone := normalizePhone(req.Phone)
	if phone == "" {
		return nil, ErrInvalidPhone
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if s.defaultOTPChannel() == "email" && req.Email == "" {
		return nil, ErrOTPEmailRequired
	}
	req.Phone = phone
	existing, _ := s.repo.FindByPhone(ctx, phone)
	if existing != nil {
		return nil, ErrUserExists
	}
	hash, err := hashPassword(req.Password)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}
	user := &User{
		ID: uuid.New(), Phone: phone, Email: req.Email,
		FirstName: toTitle(req.FirstName), LastName: toTitle(req.LastName),
		PasswordHash: hash, Role: "user", KYCStatus: "not_submitted", CreditScore: 500,
		RiskLevel: "medium", LoanLimit: 0, IsActive: true,
		IsPhoneVerified: false, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := s.repo.Create(ctx, user); err != nil {
		return nil, fmt.Errorf("failed to create user: %w", err)
	}
	if s.referral != nil && strings.TrimSpace(req.ReferralCode) != "" {
		if err := s.referral.ApplyCodeOnRegister(ctx, user.ID, req.ReferralCode); err != nil {
			// Soft-fail: account exists; invalid code is ignored (logged).
			s.logger.Warn("referral code not applied", "user_id", user.ID, "error", err)
		}
	}
	if err := s.SendOTP(ctx, phone, s.defaultOTPChannel()); err != nil {
		return user, fmt.Errorf("%w: %v", ErrOTPDelivery, err)
	}
	if s.logger != nil {
		s.logger.Info("user registered", "user_id", user.ID, "phone", maskPhone(phone))
	}
	return user, nil
}

func (s *Service) Login(ctx context.Context, req *LoginRequest) (*AuthResponse, error) {
	phone := normalizePhone(req.Phone)
	user, err := s.repo.FindByPhone(ctx, phone)
	if err != nil || user == nil {
		return nil, ErrInvalidCredentials
	}
	if err := EnsureAccountUsable(user); err != nil {
		return nil, err
	}
	if !verifyPassword(user.PasswordHash, req.Password) {
		return nil, ErrInvalidCredentials
	}
	accessToken, err := s.tokenGen.GenerateAccessToken(user)
	if err != nil {
		return nil, fmt.Errorf("failed to generate access token: %w", err)
	}
	refreshToken, err := s.tokenGen.GenerateRefreshToken(user)
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}
	s.logger.Info("user logged in", "user_id", user.ID)
	return &AuthResponse{AccessToken: accessToken, RefreshToken: refreshToken, ExpiresIn: s.cfg.JWT.AccessTTL, User: user}, nil
}

func (s *Service) SendOTP(ctx context.Context, phone, channel string) error {
	phone = normalizePhone(phone)
	if phone == "" {
		return ErrInvalidPhone
	}
	if s.otpStore == nil {
		return fmt.Errorf("OTP storage is unavailable")
	}
	user, err := s.repo.FindByPhone(ctx, phone)
	if err != nil || user == nil || user.IsPhoneVerified {
		return ErrUserNotFound
	}
	if strings.TrimSpace(channel) == "" {
		channel = s.defaultOTPChannel()
	}
	code, err := generateNumericOTP(6)
	if err != nil {
		return fmt.Errorf("generate OTP: %w", err)
	}
	secret := ""
	if s.cfg != nil {
		secret = s.cfg.JWT.Secret
	}
	key := fmt.Sprintf("otp:%s", phone)
	if err := s.otpStore.Set(ctx, key, &OTP{
		CodeHash: hashOTP(code, secret), ExpiresAt: time.Now().Add(10 * time.Minute),
	}); err != nil {
		return fmt.Errorf("failed to store OTP: %w", err)
	}
	user.Phone = phone
	if err := s.deliverOTP(ctx, user, channel, code, "ZENI phone verification code", "phone verification", 10*time.Minute); err != nil {
		_ = s.otpStore.Delete(ctx, key)
		return fmt.Errorf("%w: %v", ErrOTPDelivery, err)
	}
	if s.logger != nil {
		s.logger.Info("phone OTP delivered", "phone", maskPhone(phone), "channel", strings.ToLower(channel))
	}
	return nil
}

func (s *Service) deliverOTP(ctx context.Context, user *User, channel, code, subject, purpose string, ttl time.Duration) error {
	switch strings.ToLower(strings.TrimSpace(channel)) {
	case "whatsapp":
		if s.otpDispatcher == nil {
			return fmt.Errorf("WhatsApp OTP delivery is unavailable")
		}
		return s.otpDispatcher.SendPhoneOTP(ctx, user.Phone, code)
	case "email":
		if s.emailSender == nil || strings.TrimSpace(user.Email) == "" {
			return fmt.Errorf("email OTP delivery is unavailable")
		}
		body := fmt.Sprintf("Hi %s,\n\nYour ZENI %s code is %s. It expires in %d minutes. If you did not request this, ignore this message.\n\n- ZENI Security\n",
			strings.TrimSpace(user.FirstName), purpose, code, int(ttl.Minutes()))
		return s.emailSender.Send(user.Email, subject, body)
	default:
		return fmt.Errorf("unsupported OTP delivery channel")
	}
}

func (s *Service) VerifyOTP(ctx context.Context, phone string, code string) error {
	phone = normalizePhone(phone)
	if phone == "" || s.otpStore == nil {
		return ErrInvalidOTP
	}
	key := fmt.Sprintf("otp:%s", phone)
	otp, err := s.otpStore.Get(ctx, key)
	if err != nil {
		return ErrInvalidOTP
	}
	// Max 3 attempts within the 10-minute verification window.
	if time.Now().After(otp.ExpiresAt) || otp.Attempts >= 3 {
		_ = s.otpStore.Delete(ctx, key)
		return ErrInvalidOTP
	}
	if !verifyOTP(code, otp.CodeHash, s.otpSecret()) {
		otp.Attempts++
		otp.Code = "" // never keep plaintext
		_ = s.otpStore.Set(ctx, key, otp)
		return ErrInvalidOTP
	}
	user, err := s.repo.FindByPhone(ctx, phone)
	if err == nil {
		user.IsPhoneVerified = true
		user.UpdatedAt = time.Now()
		_ = s.repo.Update(ctx, user)
	}
	_ = s.otpStore.Delete(ctx, key)
	return nil
}

func (s *Service) RefreshToken(ctx context.Context, refreshToken string) (*AuthResponse, error) {
	return s.RefreshTokenWithMeta(ctx, refreshToken, "", "")
}

// RefreshTokenWithMeta rotates refresh tokens. Reuse of a revoked token burns the whole family.
func (s *Service) RefreshTokenWithMeta(ctx context.Context, refreshToken, ip, ua string) (*AuthResponse, error) {
	claims, err := s.tokenGen.VerifyTokenOfType(refreshToken, TokenTypeRefresh)
	if err != nil {
		return nil, ErrTokenInvalid
	}
	user, err := s.repo.FindByID(ctx, claims.UserID)
	if err != nil || user == nil || !user.IsActive {
		return nil, ErrUserNotFound
	}

	// Server-side store: rotation + reuse detection
	if s.refreshStore != nil {
		hash := hashRefresh(refreshToken)
		id, uid, familyID, exp, revoked, gerr := s.refreshStore.Lookup(ctx, hash)
		if gerr != nil || uid != user.ID {
			return nil, ErrTokenInvalid
		}
		if revoked || time.Now().After(exp) {
			// Possible token theft: revoke entire family
			_ = s.refreshStore.RevokeFamily(ctx, familyID)
			if s.alerter != nil {
				_ = s.alerter.Alert(ctx, "ZENI Security: refresh token reuse",
					fmt.Sprintf("Revoked refresh family for user %s from IP %s (reuse or expired token).", user.ID, ip))
			}
			s.logger.Error("refresh token reuse or expired — family revoked", "user_id", user.ID, "ip", ip)
			return nil, ErrTokenInvalid
		}
		accessToken, err := s.tokenGen.GenerateAccessToken(user)
		if err != nil {
			return nil, err
		}
		newRefresh, err := s.tokenGen.GenerateRefreshToken(user)
		if err != nil {
			return nil, err
		}
		ttl := time.Duration(s.cfg.JWT.RefreshTTL) * time.Second
		if err := s.refreshStore.Rotate(ctx, id, user.ID, familyID, newRefresh, time.Now().Add(ttl), ip, ua); err != nil {
			s.logger.Error("refresh rotate failed", "error", err)
			return nil, ErrTokenInvalid
		}
		return &AuthResponse{AccessToken: accessToken, RefreshToken: newRefresh, ExpiresIn: s.cfg.JWT.AccessTTL, User: user}, nil
	}

	// Fallback without store (dev only)
	accessToken, _ := s.tokenGen.GenerateAccessToken(user)
	newRefreshToken, _ := s.tokenGen.GenerateRefreshToken(user)
	return &AuthResponse{AccessToken: accessToken, RefreshToken: newRefreshToken, ExpiresIn: s.cfg.JWT.AccessTTL, User: user}, nil
}

func hashRefresh(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (s *Service) GetProfile(ctx context.Context, userID uuid.UUID) (*User, error) {
	user, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		return nil, ErrUserNotFound
	}
	return user, nil
}

func (s *Service) ChangePassword(ctx context.Context, userID uuid.UUID, oldPassword, newPassword string) error {
	user, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		return ErrUserNotFound
	}
	if !verifyPassword(user.PasswordHash, oldPassword) {
		return ErrInvalidCredentials
	}
	hash, err := hashPassword(newPassword)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}
	if err := s.repo.UpdatePassword(ctx, userID, hash); err != nil {
		return err
	}
	if s.refreshStore != nil {
		_ = s.refreshStore.RevokeUser(ctx, userID)
	}
	return nil
}

const (
	// Argon2id parameters — deliberately expensive for offline-crack resistance.
	// ~128 MiB memory, 4 iterations, 4 lanes (adjust only with load testing).
	argonTime    = 4
	argonMemory  = 128 * 1024
	argonThreads = 4
	argonKeyLen  = 32
	argonSaltLen = 16
)

func hashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b64Salt := base64.RawStdEncoding.EncodeToString(salt)
	b64Hash := base64.RawStdEncoding.EncodeToString(hash)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", argonMemory, argonTime, argonThreads, b64Salt, b64Hash), nil
}

func verifyPassword(encodedHash, password string) bool {
	// PHC string format: $argon2id$v=19$m=MEMORY,t=TIME,p=THREADS$SALT$HASH
	parts := splitPHC(encodedHash)
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var version, memory, timeVal, threads int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil {
		return false
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &timeVal, &threads); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	expectedHash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	computedHash := argon2.IDKey([]byte(password), salt, uint32(timeVal), uint32(memory), uint8(threads), uint32(len(expectedHash)))
	return subtleConstantTimeCompare(computedHash, expectedHash)
}

func splitPHC(s string) []string {
	if s == "" {
		return nil
	}
	// split on $ keeping empty leading if starts with $
	out := make([]string, 0, 6)
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '$' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	out = append(out, s[start:])
	return out
}

func subtleConstantTimeCompare(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var result byte
	for i := 0; i < len(a); i++ {
		result |= a[i] ^ b[i]
	}
	return result == 0
}

// hashOTP returns HMAC-SHA256(code, secret) hex — OTP never stored in plaintext.
func hashOTP(code, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(code))
	return hex.EncodeToString(mac.Sum(nil))
}

func verifyOTP(code, codeHash, secret string) bool {
	if codeHash == "" {
		return false
	}
	computed := hashOTP(code, secret)
	return subtle.ConstantTimeCompare([]byte(computed), []byte(codeHash)) == 1
}

func maskPhone(phone string) string {
	if len(phone) < 4 {
		return "****"
	}
	start := 0
	if strings.HasPrefix(phone, "+") {
		start = 1
	}
	return phone[:start+3] + "****" + phone[len(phone)-2:]
}

func normalizePhone(phone string) string {
	cleaned := make([]byte, 0, len(phone))
	for _, c := range phone {
		if c >= '0' && c <= '9' {
			cleaned = append(cleaned, byte(c))
		}
	}
	digits := string(cleaned)
	switch {
	case len(digits) == 10 && digits[0] == '0' && (digits[1] == '7' || digits[1] == '1'):
		digits = "254" + digits[1:]
	case len(digits) == 9 && (digits[0] == '7' || digits[0] == '1'):
		digits = "254" + digits
	case len(digits) == 12 && strings.HasPrefix(digits, "254"):
	default:
		return ""
	}
	if digits[3] != '7' && digits[3] != '1' {
		return ""
	}
	return "+" + digits
}

func (s *Service) otpSecret() string {
	if s.cfg == nil {
		return ""
	}
	return s.cfg.JWT.Secret
}

func (s *Service) defaultOTPChannel() string {
	if s.cfg == nil || strings.TrimSpace(s.cfg.OTPDefaultChannel) == "" {
		return "email"
	}
	return strings.ToLower(strings.TrimSpace(s.cfg.OTPDefaultChannel))
}

func (s *Service) DefaultOTPChannel() string { return s.defaultOTPChannel() }

func toTitle(s string) string { return cases.Title(language.English).String(s) }
