package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// Config holds all validated runtime configuration loaded from environment variables.
type Config struct {
	App       AppConfig
	DB        DBConfig
	JWT       JWTConfig
	Storage   StorageConfig
	Routing   RoutingConfig
	Providers ProvidersConfig
	Scheduler SchedulerConfig
}

// AppConfig defines HTTP server, environment, localization, and CORS settings.
type AppConfig struct {
	Env                string
	Port               int
	BaseURL            string
	Timezone           string
	CORSAllowedOrigins []string
	CloudPublicAPIURL  string
	DashboardPublicURL string
}

// IsProduction reports whether the application is running in production mode.
func (a AppConfig) IsProduction() bool {
	return a.Env == "production"
}

// IsDevelopment reports whether the application is running in development mode.
func (a AppConfig) IsDevelopment() bool {
	return a.Env == "development"
}

// DBConfig holds centralized Neon Serverless PostgreSQL connection settings.
type DBConfig struct {
	DatabaseURL       string
	DirectDatabaseURL string
}

// JWTConfig holds signing secrets and token lifetimes.
type JWTConfig struct {
	AccessSecret  string
	RefreshSecret string
	AccessTTL     time.Duration
	RefreshTTL    time.Duration
}

// StorageConfig holds Neon Object Storage (S3-compatible) configuration.
type StorageConfig struct {
	Provider      string
	Endpoint      string
	PublicURL     string
	Region        string
	AccessKey     string
	SecretKey     string
	BucketPublic  string
	BucketPrivate string
	UsePathStyle  bool
	PresignedTTL  time.Duration
}

// RoutingConfig holds OSRM / mock routing provider settings.
type RoutingConfig struct {
	Provider     string
	OSRMBaseURL  string
	OSRMLocalURL string
	Timeout      time.Duration
}

// ProvidersConfig holds payment, identity, OTP, SMTP, admin notifier, and push notification settings.
type ProvidersConfig struct {
	PaymentProvider          string
	PaymentMockDefaultResult string
	IdentityProvider         string
	IdentityMockAutoApprove  bool
	APIsPeruToken            string
	APIsPeruBaseURL          string
	OTPProvider              string
	SMTPHost                 string
	SMTPPort                 int
	SMTPUser                 string
	SMTPPassword             string
	SMTPFrom                 string
	ResendAPIKey             string
	ResendFromEmail          string
	ResendBaseURL            string
	OTPTTL                   time.Duration
	AdminNotifierProvider    string
	BrevoAPIKey              string
	BrevoFromEmail           string
	BrevoFromName            string
	BrevoAdminEmail          string
	BrevoBaseURL             string
	PushProvider             string
	FCMCredentialsJSON       string
	GoogleClientIDs          []string
}

// SchedulerConfig holds background worker intervals.
type SchedulerConfig struct {
	Enabled                  bool
	HoldPollInterval         time.Duration
	CreditsPollInterval      time.Duration
	RatingsPollInterval      time.Duration
	GPSRetentionPollInterval time.Duration
}

// Load reads optional .env files via godotenv (ignoring missing files),
// applies defaults for non-secret settings, and validates the resulting Config.
func Load(envPaths ...string) (*Config, error) {
	paths := envPaths
	if len(paths) == 0 {
		paths = []string{".env"}
	}
	for _, p := range paths {
		if err := godotenv.Load(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("config: load env file %q: %w", p, err)
		}
	}

	var errs []error
	cfg := &Config{}

	// App
	cfg.App.Env = strings.ToLower(getEnvDefault("APP_ENV", "development"))
	cfg.App.Port = parseIntEnv("APP_PORT", 8080, &errs)
	cfg.App.BaseURL = getEnvDefault("APP_BASE_URL", "http://localhost:8080")
	cfg.App.Timezone = getEnvDefault("APP_TIMEZONE", "America/Lima")
	cfg.App.CORSAllowedOrigins = parseCSVEnv("CORS_ALLOWED_ORIGINS", []string{"http://localhost:3000", "http://localhost:8080"})
	cfg.App.CloudPublicAPIURL = strings.TrimSpace(os.Getenv("CLOUD_PUBLIC_API_URL"))
	cfg.App.DashboardPublicURL = strings.TrimRight(strings.TrimSpace(os.Getenv("DASHBOARD_PUBLIC_URL")), "/")

	// DB (Neon PostgreSQL)
	cfg.DB.DatabaseURL = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	cfg.DB.DirectDatabaseURL = getFirstEnvDefault("", "DATABASE_URL_DIRECT", "DATABASE_URL_UNPOOLED")

	// JWT
	cfg.JWT.AccessSecret = os.Getenv("JWT_ACCESS_SECRET")
	cfg.JWT.RefreshSecret = os.Getenv("JWT_REFRESH_SECRET")
	accessTTLMin := parseIntEnv("JWT_ACCESS_TTL_MINUTES", 15, &errs)
	refreshTTLDays := parseIntEnv("JWT_REFRESH_TTL_DAYS", 30, &errs)
	cfg.JWT.AccessTTL = time.Duration(accessTTLMin) * time.Minute
	cfg.JWT.RefreshTTL = time.Duration(refreshTTLDays) * 24 * time.Hour

	// Storage (Neon Object Storage S3)
	cfg.Storage.Provider = strings.ToLower(getEnvDefault("STORAGE_PROVIDER", "s3"))
	cfg.Storage.Endpoint = getFirstEnvDefault("", "S3_ENDPOINT", "AWS_ENDPOINT_URL_S3")
	cfg.Storage.PublicURL = getFirstEnvDefault(cfg.Storage.Endpoint, "S3_PUBLIC_URL")
	cfg.Storage.Region = getFirstEnvDefault("us-east-1", "S3_REGION", "AWS_REGION")
	cfg.Storage.AccessKey = getFirstEnvDefault("", "S3_ACCESS_KEY_ID", "AWS_ACCESS_KEY_ID")
	cfg.Storage.SecretKey = getFirstEnvRaw("S3_SECRET_ACCESS_KEY", "AWS_SECRET_ACCESS_KEY")
	cfg.Storage.BucketPublic = getFirstEnvDefault("public-media", "S3_PUBLIC_BUCKET")
	cfg.Storage.BucketPrivate = getFirstEnvDefault("private-docs", "S3_PRIVATE_BUCKET")
	cfg.Storage.UsePathStyle = parseBoolEnv("S3_USE_PATH_STYLE", true, &errs)
	presignedTTLSec := parseIntEnv("STORAGE_PRESIGNED_TTL_SECONDS", 300, &errs)
	cfg.Storage.PresignedTTL = time.Duration(presignedTTLSec) * time.Second

	// Routing
	cfg.Routing.Provider = strings.ToLower(getEnvDefault("ROUTING_PROVIDER", "osrm_public"))
	cfg.Routing.OSRMBaseURL = getEnvDefault("OSRM_BASE_URL", "https://router.project-osrm.org")
	cfg.Routing.OSRMLocalURL = getEnvDefault("OSRM_LOCAL_URL", "http://localhost:5000")
	osrmTimeoutSec := parseIntEnv("OSRM_TIMEOUT_SECONDS", 8, &errs)
	cfg.Routing.Timeout = time.Duration(osrmTimeoutSec) * time.Second

	// Providers
	cfg.Providers.PaymentProvider = strings.ToLower(getEnvDefault("PAYMENT_PROVIDER", "mock"))
	cfg.Providers.PaymentMockDefaultResult = strings.ToLower(getEnvDefault("PAYMENT_MOCK_DEFAULT_RESULT", "success"))
	cfg.Providers.IdentityProvider = strings.ToLower(getEnvDefault("IDENTITY_PROVIDER", "mock"))
	cfg.Providers.IdentityMockAutoApprove = parseBoolEnv("IDENTITY_MOCK_AUTO_APPROVE", false, &errs)
	cfg.Providers.APIsPeruToken = strings.TrimSpace(os.Getenv("APISPERU_API_TOKEN"))
	cfg.Providers.APIsPeruBaseURL = getEnvDefault("APISPERU_BASE_URL", "https://dniruc.apisperu.com/api/v1")
	cfg.Providers.OTPProvider = strings.ToLower(getEnvDefault("OTP_PROVIDER", "mailpit_console"))
	cfg.Providers.SMTPHost = getEnvDefault("SMTP_HOST", "localhost")
	cfg.Providers.SMTPPort = parseIntEnv("SMTP_PORT", 1025, &errs)
	cfg.Providers.SMTPUser = strings.TrimSpace(os.Getenv("SMTP_USER"))
	cfg.Providers.SMTPPassword = os.Getenv("SMTP_PASSWORD")
	cfg.Providers.SMTPFrom = getEnvDefault("SMTP_FROM", "no-reply@oneroute.local")
	cfg.Providers.ResendAPIKey = strings.TrimSpace(os.Getenv("RESEND_API_KEY"))
	cfg.Providers.ResendFromEmail = getEnvDefault("RESEND_FROM_EMAIL", "One Route <no-reply@auth.byglimp.dev>")
	cfg.Providers.ResendBaseURL = getEnvDefault("RESEND_BASE_URL", "https://api.resend.com")
	otpTTLMin := parseIntEnv("OTP_TTL_MINUTES", 10, &errs)
	cfg.Providers.OTPTTL = time.Duration(otpTTLMin) * time.Minute
	cfg.Providers.AdminNotifierProvider = strings.ToLower(getEnvDefault("ADMIN_NOTIFIER_PROVIDER", "mock"))
	cfg.Providers.BrevoAPIKey = strings.TrimSpace(os.Getenv("BREVO_API_KEY"))
	cfg.Providers.BrevoFromEmail = getEnvDefault("BREVO_FROM_EMAIL", "notificaciones@vrd.byglimp.dev")
	cfg.Providers.BrevoFromName = getEnvDefault("BREVO_FROM_NAME", "Notificaciones One Route")
	cfg.Providers.BrevoAdminEmail = strings.TrimSpace(os.Getenv("BREVO_ADMIN_EMAIL"))
	cfg.Providers.BrevoBaseURL = getEnvDefault("BREVO_BASE_URL", "https://api.brevo.com/v3")
	cfg.Providers.PushProvider = strings.ToLower(getEnvDefault("PUSH_PROVIDER", "mock"))
	cfg.Providers.FCMCredentialsJSON = strings.TrimSpace(os.Getenv("FCM_CREDENTIALS_JSON"))
	cfg.Providers.GoogleClientIDs = mergeUniqueCSV(
		parseCSVEnv("GOOGLE_CLIENT_IDS", nil),
		strings.TrimSpace(os.Getenv("GOOGLE_WEB_CLIENT_ID")),
	)

	// Scheduler (disabled by default in dev to preserve Neon scale-to-zero)
	cfg.Scheduler.Enabled = parseBoolEnv("SCHEDULER_ENABLED", false, &errs)
	holdPollSec := parseIntEnv("SCHEDULER_HOLD_POLL_SECONDS", 5, &errs)
	creditsPollSec := parseIntEnv("SCHEDULER_CREDITS_POLL_SECONDS", 60, &errs)
	ratingsPollSec := parseIntEnv("SCHEDULER_RATINGS_POLL_SECONDS", 60, &errs)
	gpsRetentionMin := parseIntEnv("SCHEDULER_GPS_RETENTION_POLL_MINUTES", 60, &errs)
	cfg.Scheduler.HoldPollInterval = time.Duration(holdPollSec) * time.Second
	cfg.Scheduler.CreditsPollInterval = time.Duration(creditsPollSec) * time.Second
	cfg.Scheduler.RatingsPollInterval = time.Duration(ratingsPollSec) * time.Second
	cfg.Scheduler.GPSRetentionPollInterval = time.Duration(gpsRetentionMin) * time.Minute

	validateConfig(cfg, &errs)
	if len(errs) > 0 {
		return nil, fmt.Errorf("config validation failed: %w", errors.Join(errs...))
	}

	return cfg, nil
}

func validateConfig(cfg *Config, errs *[]error) {
	if !isOneOf(cfg.App.Env, "development", "staging", "production", "test") {
		*errs = append(*errs, fmt.Errorf("APP_ENV %q must be one of development, staging, production, test", cfg.App.Env))
	}
	if cfg.App.Port < 1 || cfg.App.Port > 65535 {
		*errs = append(*errs, fmt.Errorf("APP_PORT %d must be between 1 and 65535", cfg.App.Port))
	}
	if cfg.App.Timezone == "" {
		*errs = append(*errs, errors.New("APP_TIMEZONE must not be empty"))
	} else if _, err := time.LoadLocation(cfg.App.Timezone); err != nil {
		*errs = append(*errs, fmt.Errorf("APP_TIMEZONE %q is invalid: %w", cfg.App.Timezone, err))
	}
	if cfg.App.DashboardPublicURL != "" {
		parsed, err := url.Parse(cfg.App.DashboardPublicURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			*errs = append(*errs, errors.New("DASHBOARD_PUBLIC_URL must be a valid http:// or https:// URL"))
		}
	}

	// Database validation (centralized Neon DATABASE_URL required).
	if cfg.DB.DatabaseURL == "" {
		*errs = append(*errs, errors.New("DATABASE_URL must be configured"))
	} else {
		parsed, err := url.Parse(cfg.DB.DatabaseURL)
		if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") || parsed.Host == "" {
			*errs = append(*errs, errors.New("DATABASE_URL must be a valid postgres:// or postgresql:// URL"))
		}
	}
	if cfg.DB.DirectDatabaseURL != "" {
		parsed, err := url.Parse(cfg.DB.DirectDatabaseURL)
		if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") || parsed.Host == "" {
			*errs = append(*errs, errors.New("DATABASE_URL_DIRECT must be a valid postgres:// or postgresql:// URL"))
		}
	}

	// JWT secrets and TTLs.
	minSecretLen := 16
	if cfg.App.IsProduction() {
		minSecretLen = 32
	}
	if len(cfg.JWT.AccessSecret) < minSecretLen {
		*errs = append(*errs, fmt.Errorf("JWT_ACCESS_SECRET must be at least %d characters", minSecretLen))
	}
	if len(cfg.JWT.RefreshSecret) < minSecretLen {
		*errs = append(*errs, fmt.Errorf("JWT_REFRESH_SECRET must be at least %d characters", minSecretLen))
	}
	if cfg.JWT.AccessTTL <= 0 {
		*errs = append(*errs, errors.New("JWT_ACCESS_TTL_MINUTES must be positive"))
	}
	if cfg.JWT.RefreshTTL <= 0 {
		*errs = append(*errs, errors.New("JWT_REFRESH_TTL_DAYS must be positive"))
	}

	// Storage (Neon S3 only).
	if !isOneOf(cfg.Storage.Provider, "s3") {
		*errs = append(*errs, fmt.Errorf("STORAGE_PROVIDER %q must be s3", cfg.Storage.Provider))
	}
	if cfg.Storage.PresignedTTL <= 0 {
		*errs = append(*errs, errors.New("STORAGE_PRESIGNED_TTL_SECONDS must be positive"))
	}

	// Routing.
	if !isOneOf(cfg.Routing.Provider, "osrm_public", "osrm_local", "mock") {
		*errs = append(*errs, fmt.Errorf("ROUTING_PROVIDER %q must be osrm_public, osrm_local, or mock", cfg.Routing.Provider))
	}
	if cfg.Routing.Timeout <= 0 {
		*errs = append(*errs, errors.New("OSRM_TIMEOUT_SECONDS must be positive"))
	}

	// Providers.
	if !isOneOf(cfg.Providers.PaymentProvider, "mock", "culqi", "mercadopago") {
		*errs = append(*errs, fmt.Errorf("PAYMENT_PROVIDER %q must be mock, culqi, or mercadopago", cfg.Providers.PaymentProvider))
	}
	if !isOneOf(cfg.Providers.PaymentMockDefaultResult, "success", "failed") {
		*errs = append(*errs, fmt.Errorf("PAYMENT_MOCK_DEFAULT_RESULT %q must be success or failed", cfg.Providers.PaymentMockDefaultResult))
	}
	if !isOneOf(cfg.Providers.IdentityProvider, "mock", "reniec_kyc", "apisperu") {
		*errs = append(*errs, fmt.Errorf("IDENTITY_PROVIDER %q must be mock, reniec_kyc, or apisperu", cfg.Providers.IdentityProvider))
	}
	if cfg.Providers.IdentityProvider == "apisperu" && cfg.Providers.APIsPeruToken == "" {
		*errs = append(*errs, errors.New("APISPERU_API_TOKEN must be configured when IDENTITY_PROVIDER=apisperu"))
	}
	if !isOneOf(cfg.Providers.OTPProvider, "mailpit_console", "smtp", "twilio", "resend") {
		*errs = append(*errs, fmt.Errorf("OTP_PROVIDER %q must be mailpit_console, smtp, twilio, or resend", cfg.Providers.OTPProvider))
	}
	if cfg.Providers.OTPProvider == "resend" {
		if cfg.Providers.ResendAPIKey == "" {
			*errs = append(*errs, errors.New("RESEND_API_KEY must be configured when OTP_PROVIDER=resend"))
		}
		if cfg.Providers.ResendFromEmail == "" {
			*errs = append(*errs, errors.New("RESEND_FROM_EMAIL must be configured when OTP_PROVIDER=resend"))
		}
	}
	if !isOneOf(cfg.Providers.AdminNotifierProvider, "mock", "brevo") {
		*errs = append(*errs, fmt.Errorf("ADMIN_NOTIFIER_PROVIDER %q must be mock or brevo", cfg.Providers.AdminNotifierProvider))
	}
	if cfg.Providers.AdminNotifierProvider == "brevo" {
		if cfg.Providers.BrevoAPIKey == "" {
			*errs = append(*errs, errors.New("BREVO_API_KEY must be configured when ADMIN_NOTIFIER_PROVIDER=brevo"))
		}
		if cfg.Providers.BrevoFromEmail == "" {
			*errs = append(*errs, errors.New("BREVO_FROM_EMAIL must be configured when ADMIN_NOTIFIER_PROVIDER=brevo"))
		}
	}
	if cfg.Providers.SMTPPort < 1 || cfg.Providers.SMTPPort > 65535 {
		*errs = append(*errs, fmt.Errorf("SMTP_PORT %d must be between 1 and 65535", cfg.Providers.SMTPPort))
	}
	if !isOneOf(cfg.Providers.PushProvider, "mock", "fcm") {
		*errs = append(*errs, fmt.Errorf("PUSH_PROVIDER %q must be mock or fcm", cfg.Providers.PushProvider))
	}
	if cfg.Providers.OTPTTL <= 0 {
		*errs = append(*errs, errors.New("OTP_TTL_MINUTES must be positive"))
	}

	// Scheduler.
	if cfg.Scheduler.HoldPollInterval <= 0 {
		*errs = append(*errs, errors.New("SCHEDULER_HOLD_POLL_SECONDS must be positive"))
	}
	if cfg.Scheduler.CreditsPollInterval <= 0 {
		*errs = append(*errs, errors.New("SCHEDULER_CREDITS_POLL_SECONDS must be positive"))
	}
	if cfg.Scheduler.RatingsPollInterval <= 0 {
		*errs = append(*errs, errors.New("SCHEDULER_RATINGS_POLL_SECONDS must be positive"))
	}
	if cfg.Scheduler.GPSRetentionPollInterval <= 0 {
		*errs = append(*errs, errors.New("SCHEDULER_GPS_RETENTION_POLL_MINUTES must be positive"))
	}
}

func getEnvDefault(key, def string) string {
	val, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(val) == "" {
		return def
	}
	return strings.TrimSpace(val)
}

func getFirstEnvDefault(def string, keys ...string) string {
	for _, key := range keys {
		if val, ok := os.LookupEnv(key); ok && strings.TrimSpace(val) != "" {
			return strings.TrimSpace(val)
		}
	}
	return def
}

func getFirstEnvRaw(keys ...string) string {
	for _, key := range keys {
		if val, ok := os.LookupEnv(key); ok && val != "" {
			return val
		}
	}
	return ""
}

func parseIntEnv(key string, def int, errs *[]error) int {
	val, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(val) == "" {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(val))
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s=%q must be an integer: %w", key, val, err))
		return def
	}
	return n
}

func parseBoolEnv(key string, def bool, errs *[]error) bool {
	val, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(val) == "" {
		return def
	}
	b, err := strconv.ParseBool(strings.TrimSpace(val))
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s=%q must be a boolean: %w", key, val, err))
		return def
	}
	return b
}

func parseCSVEnv(key string, def []string) []string {
	val, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(val) == "" {
		out := make([]string, len(def))
		copy(out, def)
		return out
	}
	parts := strings.Split(val, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func mergeUniqueCSV(base []string, extra string) []string {
	seen := make(map[string]struct{}, len(base)+1)
	out := make([]string, 0, len(base)+1)
	for _, item := range base {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; !ok {
			seen[trimmed] = struct{}{}
			out = append(out, trimmed)
		}
	}
	if extra != "" {
		if _, ok := seen[extra]; !ok {
			out = append(out, extra)
		}
	}
	return out
}

func isOneOf(val string, allowed ...string) bool {
	for _, a := range allowed {
		if val == a {
			return true
		}
	}
	return false
}
