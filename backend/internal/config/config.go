package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Server            ServerConfig
	Database          DatabaseConfig
	Redis             RedisConfig
	JWT               JWTConfig
	Mpesa             MpesaConfig
	SMS               SMSConfig
	Email             EmailConfig
	WhatsApp          WhatsAppConfig
	OTPDefaultChannel string
	Storage           StorageConfig
}

type ServerConfig struct {
	Port         string
	Mode         string
	Timeout      int
	ReadTimeout  int
	WriteTimeout int
}

type DatabaseConfig struct {
	Host            string
	Port            string
	User            string
	Password        string
	Name            string
	SSLMode         string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	MigrationsPath  string
}

type RedisConfig struct {
	Host         string
	Port         string
	Password     string
	DB           int
	PoolSize     int
	MinIdleConns int
}

type JWTConfig struct {
	Secret     string
	AccessTTL  int
	RefreshTTL int
	Issuer     string
}

type MpesaConfig struct {
	ConsumerKey    string
	ConsumerSecret string
	Passkey        string
	ShortCode      string
	InitiatorName  string
	Certificate    string
	BaseURL        string
	CallbackURL    string
	TimeoutURL     string
	ResultURL      string
	CallbackSecret string // shared secret required on callback header
}

type SMSConfig struct {
	Username string
	Provider string
	APIKey   string
	SenderID string
	BaseURL  string
}

type EmailConfig struct {
	Host     string
	Port     int
	User     string
	Password string
	From     string
}

type WhatsAppConfig struct {
	TwilioAccountSID string
	TwilioAuthToken  string
	TwilioFrom       string
	TwilioContentSID string
}

type StorageConfig struct {
	Endpoint  string
	AccessKey string
	SecretKey string
	Bucket    string
	UseSSL    bool
}

var knownWeakJWT = map[string]struct{}{
	"":                                     {},
	"zeni-jwt-secret-change-in-production": {},
	"change-me-to-a-long-random-secret-at-least-32-chars":        {},
	"change-me-to-a-long-random-secret-at-least-32-chars-please": {},
}

func Load() *Config {
	return &Config{
		Server: ServerConfig{
			Port:         getEnv("SERVER_PORT", "8080"),
			Mode:         getEnv("GIN_MODE", "release"),
			Timeout:      getEnvInt("SERVER_TIMEOUT", 30),
			ReadTimeout:  getEnvInt("SERVER_READ_TIMEOUT", 10),
			WriteTimeout: getEnvInt("SERVER_WRITE_TIMEOUT", 30),
		},
		Database: DatabaseConfig{
			Host:            getEnv("DB_HOST", "localhost"),
			Port:            getEnv("DB_PORT", "5432"),
			User:            getEnv("DB_USER", "zeni"),
			Password:        getEnv("DB_PASSWORD", ""),
			Name:            getEnv("DB_NAME", "zeni"),
			SSLMode:         getEnv("DB_SSLMODE", "disable"),
			MaxOpenConns:    getEnvInt("DB_MAX_OPEN_CONNS", 25),
			MaxIdleConns:    getEnvInt("DB_MAX_IDLE_CONNS", 5),
			ConnMaxLifetime: time.Duration(getEnvInt("DB_CONN_MAX_LIFETIME", 30)) * time.Minute,
			MigrationsPath:  getEnv("DB_MIGRATIONS_PATH", "migrations"),
		},
		Redis: RedisConfig{
			Host:         getEnv("REDIS_HOST", "localhost"),
			Port:         getEnv("REDIS_PORT", "6379"),
			Password:     getEnv("REDIS_PASSWORD", ""),
			DB:           getEnvInt("REDIS_DB", 0),
			PoolSize:     getEnvInt("REDIS_POOL_SIZE", 20),
			MinIdleConns: getEnvInt("REDIS_MIN_IDLE", 5),
		},
		JWT: JWTConfig{
			Secret:     getEnv("JWT_SECRET", ""),
			AccessTTL:  getEnvInt("JWT_ACCESS_TTL", 900),
			RefreshTTL: getEnvInt("JWT_REFRESH_TTL", 1209600),
			Issuer:     getEnv("JWT_ISSUER", "zeni-lending"),
		},
		Mpesa: MpesaConfig{
			ConsumerKey:    getEnv("MPESA_CONSUMER_KEY", ""),
			ConsumerSecret: getEnv("MPESA_CONSUMER_SECRET", ""),
			Passkey:        getEnv("MPESA_PASSKEY", ""),
			ShortCode:      getEnv("MPESA_SHORTCODE", "174379"),
			InitiatorName:  getEnv("MPESA_INITIATOR_NAME", "testapi"),
			Certificate:    getEnv("MPESA_CERTIFICATE", ""),
			BaseURL:        getEnv("MPESA_BASE_URL", "https://sandbox.safaricom.co.ke"),
			CallbackURL:    getEnv("MPESA_CALLBACK_URL", "https://api.zeni.co.ke/api/v1/payments/callback"),
			TimeoutURL:     getEnv("MPESA_TIMEOUT_URL", "https://api.zeni.co.ke/api/v1/payments/timeout"),
			ResultURL:      getEnv("MPESA_RESULT_URL", "https://api.zeni.co.ke/api/v1/payments/result"),
			CallbackSecret: getEnv("MPESA_CALLBACK_SECRET", ""),
		},
		SMS: SMSConfig{
			Username: getEnv("SMS_USERNAME", ""),
			Provider: getEnv("SMS_PROVIDER", "africastalking"),
			APIKey:   getEnv("SMS_API_KEY", ""),
			SenderID: getEnv("SMS_SENDER_ID", "ZENI"),
			BaseURL:  getEnv("SMS_BASE_URL", "https://api.africastalking.com"),
		},
		Email: EmailConfig{
			Host:     getEnv("SMTP_HOST", ""),
			Port:     getEnvInt("SMTP_PORT", 587),
			User:     getEnv("SMTP_USER", ""),
			Password: getEnv("SMTP_PASSWORD", ""),
			From:     getEnv("SMTP_FROM", ""),
		},
		WhatsApp: WhatsAppConfig{
			TwilioAccountSID: getEnv("TWILIO_ACCOUNT_SID", ""),
			TwilioAuthToken:  getEnv("TWILIO_AUTH_TOKEN", ""),
			TwilioFrom:       getEnv("TWILIO_WHATSAPP_FROM", ""),
			TwilioContentSID: getEnv("TWILIO_WHATSAPP_CONTENT_SID", ""),
		},
		OTPDefaultChannel: strings.ToLower(strings.TrimSpace(getEnv("OTP_DEFAULT_CHANNEL", "email"))),
		Storage: StorageConfig{
			Endpoint:  getEnv("STORAGE_ENDPOINT", "localhost:9000"),
			AccessKey: getEnv("STORAGE_ACCESS_KEY", ""),
			SecretKey: getEnv("STORAGE_SECRET_KEY", ""),
			Bucket:    getEnv("STORAGE_BUCKET", "zeni-documents"),
			UseSSL:    getEnvBool("STORAGE_USE_SSL", false),
		},
	}
}

// ValidateJWT returns error if JWT secret is missing/weak in release mode.
// In non-release, supplies a deterministic local-only secret for scaffold demos.
func (c *Config) ValidateJWT() error {
	_, weakKnown := knownWeakJWT[c.JWT.Secret]
	// Extreme: production requires ≥64 chars of high-entropy secret.
	minLen := 32
	if c.Server.Mode == "release" {
		minLen = 64
	}
	weak := weakKnown || len(c.JWT.Secret) < minLen
	if c.Server.Mode == "release" {
		if weak {
			return fmt.Errorf("JWT_SECRET must be a random value of at least 64 characters (not a documented default)")
		}
		// Cap access token lifetime — long-lived bearer tokens are high risk if stolen.
		if c.JWT.AccessTTL <= 0 || c.JWT.AccessTTL > 900 {
			c.JWT.AccessTTL = 600 // 10 minutes max in production
		}
		if c.JWT.RefreshTTL <= 0 || c.JWT.RefreshTTL > 7*24*3600 {
			c.JWT.RefreshTTL = 7 * 24 * 3600 // 7 days max
		}
		return nil
	}
	if weak {
		// Local/dev scaffold only — never rely on this in production.
		c.JWT.Secret = "zeni-local-dev-only-secret-do-not-use-in-prod!!"
	}
	return nil
}

func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return strings.TrimSpace(val)
	}
	return defaultVal
}

func getEnvInt(key string, defaultVal int) int {
	if val := os.Getenv(key); val != "" {
		if i, err := strconv.Atoi(strings.TrimSpace(val)); err == nil {
			return i
		}
	}
	return defaultVal
}

func getEnvBool(key string, defaultVal bool) bool {
	if val := os.Getenv(key); val != "" {
		switch strings.ToLower(strings.TrimSpace(val)) {
		case "true", "1", "yes":
			return true
		case "false", "0", "no":
			return false
		}
	}
	return defaultVal
}

// ValidateSecrets fails closed in release when critical secrets are weak or missing.
// Goal: external attackers should not benefit from default/dev configuration.
func (c *Config) ValidateSecrets() error {
	if c.Server.Mode != "release" {
		return nil
	}
	if err := c.ValidateJWT(); err != nil {
		return err
	}

	weakDB := map[string]struct{}{
		"": {}, "zeni": {}, "password": {}, "postgres": {}, "change-me": {},
		"zeni_dev_only_change_me": {}, "zeni123": {}, "admin": {}, "root": {},
	}
	if _, bad := weakDB[strings.TrimSpace(c.Database.Password)]; bad || len(strings.TrimSpace(c.Database.Password)) < 16 {
		return fmt.Errorf("DB_PASSWORD must be a strong secret (≥16 chars, not a documented default) in release mode")
	}
	ssl := strings.ToLower(strings.TrimSpace(c.Database.SSLMode))
	if ssl == "" || ssl == "disable" || ssl == "allow" {
		return fmt.Errorf("DB_SSLMODE must be require (or verify-full) in release mode — plaintext DB is not allowed")
	}

	if strings.TrimSpace(c.Redis.Password) == "" || len(strings.TrimSpace(c.Redis.Password)) < 12 {
		return fmt.Errorf("REDIS_PASSWORD must be set (≥12 chars) in release mode for OTP/lockout safety")
	}

	// Staff OTP delivery must work in production
	if strings.TrimSpace(c.Email.Host) == "" || strings.TrimSpace(c.Email.User) == "" || strings.TrimSpace(c.Email.Password) == "" {
		return fmt.Errorf("SMTP_HOST, SMTP_USER and SMTP_PASSWORD are required in release mode (staff OTP)")
	}
	if c.OTPDefaultChannel != "email" && c.OTPDefaultChannel != "whatsapp" {
		return fmt.Errorf("OTP_DEFAULT_CHANNEL must be email or whatsapp")
	}
	if c.OTPDefaultChannel == "whatsapp" && (strings.TrimSpace(c.WhatsApp.TwilioAccountSID) == "" || strings.TrimSpace(c.WhatsApp.TwilioAuthToken) == "" || strings.TrimSpace(c.WhatsApp.TwilioFrom) == "" || strings.TrimSpace(c.WhatsApp.TwilioContentSID) == "") {
		return fmt.Errorf("TWILIO_ACCOUNT_SID, TWILIO_AUTH_TOKEN, TWILIO_WHATSAPP_FROM, and TWILIO_WHATSAPP_CONTENT_SID are required in release mode (WhatsApp OTP)")
	}

	if strings.TrimSpace(c.Mpesa.CallbackSecret) == "" {
		return fmt.Errorf("MPESA_CALLBACK_SECRET is required in release mode")
	}
	if len(strings.TrimSpace(c.Mpesa.CallbackSecret)) < 16 {
		return fmt.Errorf("MPESA_CALLBACK_SECRET must be at least 16 characters")
	}
	if c.Mpesa.ConsumerKey != "" || c.Mpesa.ConsumerSecret != "" || c.Mpesa.Passkey != "" {
		if c.Mpesa.ConsumerKey == "" || c.Mpesa.ConsumerSecret == "" || c.Mpesa.Passkey == "" {
			return fmt.Errorf("incomplete M-Pesa credentials in release mode")
		}
	}

	// CORS: production must explicitly list browser origins (no implicit *).
	if strings.TrimSpace(os.Getenv("CORS_ORIGINS")) == "" {
		// Allow if fixed product domains are enough; still recommend CORS_ORIGINS.
		// Not fatal — fixed allowlist in middleware covers zeni.co.ke hosts.
	}
	return nil
}
