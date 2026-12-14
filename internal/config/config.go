package config

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

// Config holds application configuration loaded from environment variables.
type Config struct {
	AppEnv        string
	EnableAPIDocs bool
	HTTPPort      int
	DatabaseURL   string
	LogLevel      string

	DBMaxOpenConns    int
	DBMaxIdleConns    int
	DBConnMaxLifetime time.Duration

	JWTAccessSecret  string
	JWTRefreshSecret string
	JWTAccessTTL     time.Duration
	JWTRefreshTTL    time.Duration

	OTPCodeLength     int
	OTPCodeTTL        time.Duration
	OTPResendCooldown time.Duration
	OTPRequestWindow  time.Duration
	OTPMaxPerWindow   int
	OTPMaxAttempts    int
	OTPProvider       string
	OTPSMSTemplate    string

	TwilioAccountSID          string
	TwilioAuthToken           string
	TwilioFromNumber          string
	TwilioMessagingServiceSID string
	TwilioWhatsAppFromNumber  string
	OTPWhatsAppTemplate       string

	RazorpayKeyID         string
	RazorpayKeySecret     string
	RazorpayWebhookSecret string

	FCMProjectID       string
	FCMCredentialsJSON string

	SMTPHost string
	SMTPPort int
	SMTPUser string
	SMTPPass string
	SMTPFrom string

	StorageProvider string
	S3Bucket        string
	S3Region        string
	S3AccessKey     string
	S3SecretKey     string
	S3Endpoint      string
	S3BaseURL       string
}

// Load reads configuration from the environment.
// A .env file in the working directory is loaded when present (local dev);
// variables already set in the process environment take precedence.
func Load() (*Config, error) {
	_ = godotenv.Load()

	port, err := strconv.Atoi(getEnv("PORT", getEnv("HTTP_PORT", "8080")))
	if err != nil {
		return nil, fmt.Errorf("invalid HTTP_PORT: %w", err)
	}

	maxOpen, err := strconv.Atoi(getEnv("DB_MAX_OPEN_CONNS", "10"))
	if err != nil {
		return nil, fmt.Errorf("invalid DB_MAX_OPEN_CONNS: %w", err)
	}

	maxIdle, err := strconv.Atoi(getEnv("DB_MAX_IDLE_CONNS", "5"))
	if err != nil {
		return nil, fmt.Errorf("invalid DB_MAX_IDLE_CONNS: %w", err)
	}

	connLifetimeSec, err := strconv.Atoi(getEnv("DB_CONN_MAX_LIFETIME_SEC", "300"))
	if err != nil {
		return nil, fmt.Errorf("invalid DB_CONN_MAX_LIFETIME_SEC: %w", err)
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}

	accessSecret := os.Getenv("JWT_ACCESS_SECRET")
	if accessSecret == "" {
		return nil, fmt.Errorf("JWT_ACCESS_SECRET is required")
	}

	refreshSecret := os.Getenv("JWT_REFRESH_SECRET")
	if refreshSecret == "" {
		return nil, fmt.Errorf("JWT_REFRESH_SECRET is required")
	}

	accessTTLMin, err := strconv.Atoi(getEnv("JWT_ACCESS_TTL_MINUTES", "15"))
	if err != nil {
		return nil, fmt.Errorf("invalid JWT_ACCESS_TTL_MINUTES: %w", err)
	}

	refreshTTLDays, err := strconv.Atoi(getEnv("JWT_REFRESH_TTL_DAYS", "7"))
	if err != nil {
		return nil, fmt.Errorf("invalid JWT_REFRESH_TTL_DAYS: %w", err)
	}

	smtpPort, err := strconv.Atoi(getEnv("SMTP_PORT", "587"))
	if err != nil {
		return nil, fmt.Errorf("invalid SMTP_PORT: %w", err)
	}

	otpCodeLength, err := strconv.Atoi(getEnv("OTP_CODE_LENGTH", "6"))
	if err != nil {
		return nil, fmt.Errorf("invalid OTP_CODE_LENGTH: %w", err)
	}

	otpCodeTTLMin, err := strconv.Atoi(getEnv("OTP_CODE_TTL_MINUTES", "5"))
	if err != nil {
		return nil, fmt.Errorf("invalid OTP_CODE_TTL_MINUTES: %w", err)
	}

	otpResendCooldownSec, err := strconv.Atoi(getEnv("OTP_RESEND_COOLDOWN_SECONDS", "60"))
	if err != nil {
		return nil, fmt.Errorf("invalid OTP_RESEND_COOLDOWN_SECONDS: %w", err)
	}

	otpMaxPerWindow, err := strconv.Atoi(getEnv("OTP_MAX_PER_WINDOW", "5"))
	if err != nil {
		return nil, fmt.Errorf("invalid OTP_MAX_PER_WINDOW: %w", err)
	}

	otpWindowMin, err := strconv.Atoi(getEnv("OTP_WINDOW_MINUTES", "15"))
	if err != nil {
		return nil, fmt.Errorf("invalid OTP_WINDOW_MINUTES: %w", err)
	}

	otpMaxAttempts, err := strconv.Atoi(getEnv("OTP_MAX_ATTEMPTS", "5"))
	if err != nil {
		return nil, fmt.Errorf("invalid OTP_MAX_ATTEMPTS: %w", err)
	}

	return &Config{
		AppEnv:            getEnv("APP_ENV", "development"),
		EnableAPIDocs:     os.Getenv("ENABLE_API_DOCS") == "true",
		HTTPPort:          port,
		DatabaseURL:       databaseURL,
		LogLevel:          getEnv("LOG_LEVEL", "info"),
		DBMaxOpenConns:    maxOpen,
		DBMaxIdleConns:    maxIdle,
		DBConnMaxLifetime: time.Duration(connLifetimeSec) * time.Second,
		JWTAccessSecret:   accessSecret,
		JWTRefreshSecret:  refreshSecret,
		JWTAccessTTL:      time.Duration(accessTTLMin) * time.Minute,
		JWTRefreshTTL:     time.Duration(refreshTTLDays) * 24 * time.Hour,
		OTPCodeLength:     otpCodeLength,
		OTPCodeTTL:        time.Duration(otpCodeTTLMin) * time.Minute,
		OTPResendCooldown: time.Duration(otpResendCooldownSec) * time.Second,
		OTPRequestWindow:  time.Duration(otpWindowMin) * time.Minute,
		OTPMaxPerWindow:   otpMaxPerWindow,
		OTPMaxAttempts:    otpMaxAttempts,
		OTPProvider:       getEnv("OTP_PROVIDER", ""),
		OTPSMSTemplate:    getEnv("OTP_SMS_TEMPLATE", "Your Go Connect verification code is {code}. It expires in a few minutes."),

		TwilioAccountSID:          os.Getenv("TWILIO_ACCOUNT_SID"),
		TwilioAuthToken:           os.Getenv("TWILIO_AUTH_TOKEN"),
		TwilioFromNumber:          os.Getenv("TWILIO_FROM_NUMBER"),
		TwilioMessagingServiceSID: os.Getenv("TWILIO_MESSAGING_SERVICE_SID"),
		TwilioWhatsAppFromNumber:  os.Getenv("TWILIO_WHATSAPP_FROM_NUMBER"),
		OTPWhatsAppTemplate:       getEnv("OTP_WHATSAPP_TEMPLATE", "Your Go Connect verification code is {code}. It expires in a few minutes."),
		RazorpayKeyID:             os.Getenv("RAZORPAY_KEY_ID"),
		RazorpayKeySecret:         os.Getenv("RAZORPAY_KEY_SECRET"),
		RazorpayWebhookSecret:     os.Getenv("RAZORPAY_WEBHOOK_SECRET"),
		FCMProjectID:              os.Getenv("FCM_PROJECT_ID"),
		FCMCredentialsJSON:        os.Getenv("FCM_CREDENTIALS_JSON"),
		SMTPHost:                  os.Getenv("SMTP_HOST"),
		SMTPPort:                  smtpPort,
		SMTPUser:                  os.Getenv("SMTP_USER"),
		SMTPPass:                  os.Getenv("SMTP_PASS"),
		SMTPFrom:                  os.Getenv("SMTP_FROM"),
		StorageProvider:           getEnv("STORAGE_PROVIDER", ""),
		S3Bucket:                  os.Getenv("S3_BUCKET"),
		S3Region:                  getEnv("S3_REGION", "us-east-1"),
		S3AccessKey:               os.Getenv("S3_ACCESS_KEY"),
		S3SecretKey:               os.Getenv("S3_SECRET_KEY"),
		S3Endpoint:                os.Getenv("S3_ENDPOINT"),
		S3BaseURL:                 os.Getenv("S3_BASE_URL"),
	}, nil
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// FCMEnabled reports whether FCM push is configured.
func (c *Config) FCMEnabled() bool {
	return c.FCMProjectID != "" && c.FCMCredentialsJSON != ""
}

// StorageEnabled reports whether S3 storage is configured.
func (c *Config) StorageEnabled() bool {
	return c.StorageProvider == "s3" && c.S3Bucket != "" && c.S3Region != ""
}

// TwilioEnabled reports whether Twilio SMS delivery is configured: an account
// SID + auth token, plus either a from number or a messaging service SID.
func (c *Config) TwilioEnabled() bool {
	return c.TwilioAccountSID != "" && c.TwilioAuthToken != "" &&
		(c.TwilioFromNumber != "" || c.TwilioMessagingServiceSID != "")
}

// WhatsAppEnabled reports whether Twilio WhatsApp delivery is configured: an
// account SID + auth token, plus a WhatsApp from number. The messaging service
// SID is not used for the WhatsApp sandbox/number flow.
func (c *Config) WhatsAppEnabled() bool {
	return c.TwilioAccountSID != "" && c.TwilioAuthToken != "" && c.TwilioWhatsAppFromNumber != ""
}

// EmailOTPEnabled reports whether the SMTP-based OTP email fallback can be used
// (it reuses the configured SMTP sender).
func (c *Config) EmailOTPEnabled() bool {
	return c.SMTPHost != ""
}
