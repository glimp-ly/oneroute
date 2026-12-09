package config_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/config"
)

func setBaseValidEnv(t *testing.T) {
	t.Helper()
	t.Setenv("APP_ENV", "development")
	t.Setenv("DATABASE_URL", "postgresql://neondb_owner:secret@ep-test-pooler.us-east-1.aws.neon.tech/neondb?sslmode=require")
	t.Setenv("JWT_ACCESS_SECRET", "dev_access_secret_16+")
	t.Setenv("JWT_REFRESH_SECRET", "dev_refresh_secret_16+")
}

func clearAllConfigEnv(t *testing.T) {
	t.Helper()
	keys := []string{
		"APP_ENV", "APP_PORT", "APP_BASE_URL", "APP_TIMEZONE", "CORS_ALLOWED_ORIGINS", "CLOUD_PUBLIC_API_URL", "DASHBOARD_PUBLIC_URL",
		"DATABASE_URL", "DATABASE_URL_DIRECT", "DATABASE_URL_UNPOOLED",
		"JWT_ACCESS_SECRET", "JWT_REFRESH_SECRET", "JWT_ACCESS_TTL_MINUTES", "JWT_REFRESH_TTL_DAYS",
		"STORAGE_PROVIDER", "STORAGE_PRESIGNED_TTL_SECONDS",
		"S3_ENDPOINT", "S3_REGION", "S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY", "S3_PUBLIC_BUCKET", "S3_PRIVATE_BUCKET", "S3_PUBLIC_URL", "S3_USE_PATH_STYLE",
		"AWS_ENDPOINT_URL_S3", "AWS_REGION", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY",
		"ROUTING_PROVIDER", "OSRM_BASE_URL", "OSRM_LOCAL_URL", "OSRM_TIMEOUT_SECONDS",
		"PAYMENT_PROVIDER", "PAYMENT_MOCK_DEFAULT_RESULT",
		"IDENTITY_PROVIDER", "IDENTITY_MOCK_AUTO_APPROVE", "APISPERU_API_TOKEN", "APISPERU_BASE_URL",
		"OTP_PROVIDER", "SMTP_HOST", "SMTP_PORT", "SMTP_USER", "SMTP_PASSWORD", "SMTP_FROM", "OTP_TTL_MINUTES",
		"RESEND_API_KEY", "RESEND_FROM_EMAIL", "RESEND_BASE_URL",
		"ADMIN_NOTIFIER_PROVIDER", "BREVO_API_KEY", "BREVO_FROM_EMAIL", "BREVO_FROM_NAME", "BREVO_ADMIN_EMAIL", "BREVO_BASE_URL",
		"PUSH_PROVIDER", "FCM_CREDENTIALS_JSON",
		"SCHEDULER_ENABLED", "SCHEDULER_HOLD_POLL_SECONDS", "SCHEDULER_CREDITS_POLL_SECONDS",
		"SCHEDULER_RATINGS_POLL_SECONDS", "SCHEDULER_GPS_RETENTION_POLL_MINUTES",
	}
	for _, k := range keys {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
}

func TestLoadFromEnvExample(t *testing.T) {
	clearAllConfigEnv(t)

	envExamplePath := filepath.Join("..", "..", "..", ".env.example")
	cfg, err := config.Load(envExamplePath)
	if err != nil {
		t.Fatalf("expected .env.example to load without error, got: %v", err)
	}

	if cfg.App.Env != "development" {
		t.Errorf("App.Env = %q, want development", cfg.App.Env)
	}
	if cfg.App.Port != 8080 {
		t.Errorf("App.Port = %d, want 8080", cfg.App.Port)
	}
	if cfg.App.BaseURL != "http://localhost:8080" {
		t.Errorf("App.BaseURL = %q, want http://localhost:8080", cfg.App.BaseURL)
	}
	if cfg.App.Timezone != "America/Lima" {
		t.Errorf("App.Timezone = %q, want America/Lima", cfg.App.Timezone)
	}
	if len(cfg.App.CORSAllowedOrigins) != 2 || cfg.App.CORSAllowedOrigins[0] != "http://localhost:3000" {
		t.Errorf("App.CORSAllowedOrigins = %v, want [http://localhost:3000 http://localhost:8080]", cfg.App.CORSAllowedOrigins)
	}
	if cfg.DB.DatabaseURL == "" || cfg.DB.DirectDatabaseURL == "" {
		t.Errorf("DB.DatabaseURL and DB.DirectDatabaseURL should not be empty")
	}
	if cfg.JWT.AccessTTL != 15*time.Minute {
		t.Errorf("JWT.AccessTTL = %v, want 15m", cfg.JWT.AccessTTL)
	}
	if cfg.JWT.RefreshTTL != 30*24*time.Hour {
		t.Errorf("JWT.RefreshTTL = %v, want 720h", cfg.JWT.RefreshTTL)
	}
	if cfg.Storage.Provider != "s3" || !cfg.Storage.UsePathStyle || cfg.Storage.Region != "auto" || cfg.Storage.PublicURL != "https://pub-xxxx.r2.dev" {
		t.Errorf("unexpected Storage fields: %+v", cfg.Storage)
	}
	if cfg.Storage.BucketPublic != "public-media" || cfg.Storage.BucketPrivate != "private-docs" {
		t.Errorf("unexpected S3 bucket names: public=%q private=%q", cfg.Storage.BucketPublic, cfg.Storage.BucketPrivate)
	}
	if cfg.Storage.PresignedTTL != 300*time.Second {
		t.Errorf("Storage.PresignedTTL = %v, want 300s", cfg.Storage.PresignedTTL)
	}
	if cfg.Routing.Provider != "osrm_public" || cfg.Routing.Timeout != 8*time.Second {
		t.Errorf("unexpected Routing fields: %+v", cfg.Routing)
	}
	if cfg.Providers.PaymentProvider != "mock" || cfg.Providers.PaymentMockDefaultResult != "success" {
		t.Errorf("unexpected Payment provider fields: %+v", cfg.Providers)
	}
	if cfg.Providers.IdentityProvider != "mock" || cfg.Providers.IdentityMockAutoApprove {
		t.Errorf("unexpected Identity provider fields: %+v", cfg.Providers)
	}
	if cfg.Providers.OTPProvider != "mailpit_console" || cfg.Providers.SMTPPort != 1025 || cfg.Providers.OTPTTL != 10*time.Minute {
		t.Errorf("unexpected OTP provider fields: %+v", cfg.Providers)
	}
	if cfg.Providers.ResendFromEmail != "One Route <no-reply@auth.byglimp.dev>" || cfg.Providers.ResendBaseURL != "https://api.resend.com" {
		t.Errorf("unexpected Resend defaults: %+v", cfg.Providers)
	}
	if cfg.Providers.APIsPeruBaseURL != "https://dniruc.apisperu.com/api/v1" {
		t.Errorf("unexpected APIsPeruBaseURL = %q", cfg.Providers.APIsPeruBaseURL)
	}
	if cfg.Providers.AdminNotifierProvider != "mock" || cfg.Providers.BrevoFromEmail != "notificaciones@vrd.byglimp.dev" ||
		cfg.Providers.BrevoFromName != "Notificaciones One Route" || cfg.Providers.BrevoBaseURL != "https://api.brevo.com/v3" {
		t.Errorf("unexpected AdminNotifier defaults: %+v", cfg.Providers)
	}
	if cfg.Providers.PushProvider != "mock" {
		t.Errorf("Providers.PushProvider = %q, want mock", cfg.Providers.PushProvider)
	}
	if cfg.Scheduler.Enabled || cfg.Scheduler.HoldPollInterval != 5*time.Second ||
		cfg.Scheduler.CreditsPollInterval != 60*time.Second ||
		cfg.Scheduler.RatingsPollInterval != 60*time.Second ||
		cfg.Scheduler.GPSRetentionPollInterval != 60*time.Minute {
		t.Errorf("unexpected Scheduler fields: %+v", cfg.Scheduler)
	}
}

func TestLoadIgnoresMissingDotEnvAndAppliesDefaults(t *testing.T) {
	clearAllConfigEnv(t)
	setBaseValidEnv(t)

	cfg, err := config.Load(filepath.Join(t.TempDir(), "does-not-exist.env"))
	if err != nil {
		t.Fatalf("expected missing .env to be ignored, got error: %v", err)
	}

	if cfg.App.Port != 8080 {
		t.Errorf("default App.Port = %d, want 8080", cfg.App.Port)
	}
	if cfg.App.Timezone != "America/Lima" {
		t.Errorf("default App.Timezone = %q, want America/Lima", cfg.App.Timezone)
	}
	if cfg.Storage.Provider != "s3" {
		t.Errorf("default Storage.Provider = %q, want s3", cfg.Storage.Provider)
	}
	if cfg.Routing.Provider != "osrm_public" {
		t.Errorf("default Routing.Provider = %q, want osrm_public", cfg.Routing.Provider)
	}
	if cfg.Scheduler.Enabled != false {
		t.Errorf("default Scheduler.Enabled = %v, want false", cfg.Scheduler.Enabled)
	}
}

func TestLoadDirectDatabaseURLValidation(t *testing.T) {
	clearAllConfigEnv(t)
	setBaseValidEnv(t)
	direct := "postgresql://neondb_owner:secret@ep-test.us-east-1.aws.neon.tech/neondb?sslmode=require"
	t.Setenv("DATABASE_URL_DIRECT", direct)

	cfg, err := config.Load(filepath.Join(t.TempDir(), "missing.env"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.DB.DirectDatabaseURL != direct {
		t.Errorf("DB.DirectDatabaseURL = %q, want %q", cfg.DB.DirectDatabaseURL, direct)
	}

	t.Setenv("DATABASE_URL_DIRECT", "mysql://user:pass@localhost:3306/db")
	if _, err := config.Load(filepath.Join(t.TempDir(), "missing.env")); err == nil {
		t.Fatalf("expected invalid DATABASE_URL_DIRECT to fail")
	}
}

func TestLoadValidationErrors(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T)
	}{
		{
			name: "missing database url",
			setup: func(t *testing.T) {
				t.Setenv("JWT_ACCESS_SECRET", "access_secret_16chars")
				t.Setenv("JWT_REFRESH_SECRET", "refresh_secret_16chars")
			},
		},
		{
			name: "invalid database url scheme",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("DATABASE_URL", "mysql://user:pass@localhost:3306/db")
			},
		},
		{
			name: "invalid APP_ENV",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("APP_ENV", "local_invalid")
			},
		},
		{
			name: "invalid APP_PORT non-numeric",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("APP_PORT", "abc")
			},
		},
		{
			name: "invalid APP_PORT out of range",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("APP_PORT", "70000")
			},
		},
		{
			name: "invalid APP_TIMEZONE",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("APP_TIMEZONE", "Mars/Olympus_Mons")
			},
		},
		{
			name: "jwt access secret too short in dev",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("JWT_ACCESS_SECRET", "short")
			},
		},
		{
			name: "jwt access secret too short in production",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("APP_ENV", "production")
				t.Setenv("JWT_ACCESS_SECRET", "twenty_chars_long_12")
				t.Setenv("JWT_REFRESH_SECRET", "refresh_secret_32_characters_minimum")
			},
		},
		{
			name: "jwt refresh secret too short in production",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("APP_ENV", "production")
				t.Setenv("JWT_ACCESS_SECRET", "access_secret_32_characters_minimum")
				t.Setenv("JWT_REFRESH_SECRET", "twenty_chars_long_12")
			},
		},
		{
			name: "non-positive JWT access ttl",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("JWT_ACCESS_TTL_MINUTES", "0")
			},
		},
		{
			name: "non-positive JWT refresh ttl",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("JWT_REFRESH_TTL_DAYS", "-5")
			},
		},
		{
			name: "non-positive presigned ttl",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("STORAGE_PRESIGNED_TTL_SECONDS", "0")
			},
		},
		{
			name: "non-positive osrm timeout",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("OSRM_TIMEOUT_SECONDS", "0")
			},
		},
		{
			name: "non-positive otp ttl",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("OTP_TTL_MINUTES", "0")
			},
		},
		{
			name: "non-positive scheduler hold poll",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("SCHEDULER_HOLD_POLL_SECONDS", "0")
			},
		},
		{
			name: "invalid STORAGE_PROVIDER rejects minio",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("STORAGE_PROVIDER", "minio")
			},
		},
		{
			name: "invalid S3_USE_PATH_STYLE bool",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("S3_USE_PATH_STYLE", "maybe")
			},
		},
		{
			name: "invalid ROUTING_PROVIDER",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("ROUTING_PROVIDER", "google_maps")
			},
		},
		{
			name: "invalid PAYMENT_PROVIDER",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("PAYMENT_PROVIDER", "stripe")
			},
		},
		{
			name: "invalid PAYMENT_MOCK_DEFAULT_RESULT",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("PAYMENT_MOCK_DEFAULT_RESULT", "pending")
			},
		},
		{
			name: "invalid IDENTITY_PROVIDER",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("IDENTITY_PROVIDER", "manual")
			},
		},
		{
			name: "invalid OTP_PROVIDER",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("OTP_PROVIDER", "sendgrid")
			},
		},
		{
			name: "invalid PUSH_PROVIDER",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("PUSH_PROVIDER", "apns")
			},
		},
		{
			name: "apisperu without APISPERU_API_TOKEN",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("IDENTITY_PROVIDER", "apisperu")
			},
		},
		{
			name: "resend without RESEND_API_KEY",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("OTP_PROVIDER", "resend")
			},
		},
		{
			name: "invalid ADMIN_NOTIFIER_PROVIDER",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("ADMIN_NOTIFIER_PROVIDER", "ses")
			},
		},
		{
			name: "brevo without BREVO_API_KEY",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("ADMIN_NOTIFIER_PROVIDER", "brevo")
			},
		},
		{
			name: "invalid DASHBOARD_PUBLIC_URL",
			setup: func(t *testing.T) {
				setBaseValidEnv(t)
				t.Setenv("DASHBOARD_PUBLIC_URL", "ftp://panel.byglimp.dev")
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearAllConfigEnv(t)
			tc.setup(t)
			_, err := config.Load(filepath.Join(t.TempDir(), "missing.env"))
			if err == nil {
				t.Fatalf("expected validation error for case %q, got nil", tc.name)
			}
		})
	}
}

func TestLoadProductionValidSecretsPass(t *testing.T) {
	clearAllConfigEnv(t)
	setBaseValidEnv(t)
	t.Setenv("APP_ENV", "production")
	t.Setenv("JWT_ACCESS_SECRET", "prod_access_secret_with_at_least_32_characters")
	t.Setenv("JWT_REFRESH_SECRET", "prod_refresh_secret_with_at_least_32_characters")

	cfg, err := config.Load(filepath.Join(t.TempDir(), "missing.env"))
	if err != nil {
		t.Fatalf("expected valid production config, got: %v", err)
	}
	if !cfg.App.IsProduction() || cfg.App.IsDevelopment() {
		t.Errorf("expected IsProduction=true, IsDevelopment=false")
	}
}

func TestLoadMalformedEnvFileReturnsError(t *testing.T) {
	clearAllConfigEnv(t)
	setBaseValidEnv(t)

	badEnv := filepath.Join(t.TempDir(), "bad.env")
	if err := os.WriteFile(badEnv, []byte("INVALID LINE WITHOUT EQUALS \"unclosed\n"), 0o600); err != nil {
		t.Fatalf("write bad env: %v", err)
	}
	if _, err := config.Load(badEnv); err == nil {
		t.Fatalf("expected error for malformed .env file, got nil")
	}
}

func TestLoadDefaultNoArgsIgnoresMissingDotEnv(t *testing.T) {
	clearAllConfigEnv(t)
	setBaseValidEnv(t)

	origDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	tmpDir := t.TempDir()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(origDir) })

	if _, err := config.Load(); err != nil {
		t.Fatalf("expected Load() with no args and missing .env to succeed, got: %v", err)
	}
}

func TestLoadExternalProviderConfigs(t *testing.T) {
	t.Run("valid resend apisperu and brevo configuration", func(t *testing.T) {
		clearAllConfigEnv(t)
		setBaseValidEnv(t)
		t.Setenv("OTP_PROVIDER", "resend")
		t.Setenv("RESEND_API_KEY", "re_test_key")
		t.Setenv("RESEND_FROM_EMAIL", "Soporte OneRoute <soporte@oneroute.pe>")
		t.Setenv("RESEND_BASE_URL", "https://resend.example.test")
		t.Setenv("IDENTITY_PROVIDER", "apisperu")
		t.Setenv("APISPERU_API_TOKEN", "apisperu_test_token")
		t.Setenv("APISPERU_BASE_URL", "https://apisperu.example.test/api/v1")
		t.Setenv("ADMIN_NOTIFIER_PROVIDER", "brevo")
		t.Setenv("BREVO_API_KEY", "brevo_test_key")
		t.Setenv("BREVO_FROM_EMAIL", "notificaciones@vrd.byglimp.dev")
		t.Setenv("BREVO_FROM_NAME", "Notificaciones One Route")
		t.Setenv("BREVO_BASE_URL", "https://brevo.example.test/v3")
		t.Setenv("DASHBOARD_PUBLIC_URL", "https://panel.byglimp.dev/")

		cfg, err := config.Load(filepath.Join(t.TempDir(), "missing.env"))
		if err != nil {
			t.Fatalf("expected valid external provider config, got: %v", err)
		}
		if cfg.App.DashboardPublicURL != "https://panel.byglimp.dev" {
			t.Errorf("DashboardPublicURL = %q, want https://panel.byglimp.dev", cfg.App.DashboardPublicURL)
		}
		if cfg.Providers.OTPProvider != "resend" || cfg.Providers.ResendAPIKey != "re_test_key" ||
			cfg.Providers.ResendFromEmail != "Soporte OneRoute <soporte@oneroute.pe>" ||
			cfg.Providers.ResendBaseURL != "https://resend.example.test" {
			t.Errorf("unexpected Resend config: %+v", cfg.Providers)
		}
		if cfg.Providers.IdentityProvider != "apisperu" || cfg.Providers.APIsPeruToken != "apisperu_test_token" ||
			cfg.Providers.APIsPeruBaseURL != "https://apisperu.example.test/api/v1" {
			t.Errorf("unexpected APIsPeru config: %+v", cfg.Providers)
		}
		if cfg.Providers.AdminNotifierProvider != "brevo" || cfg.Providers.BrevoAPIKey != "brevo_test_key" ||
			cfg.Providers.BrevoFromEmail != "notificaciones@vrd.byglimp.dev" || cfg.Providers.BrevoFromName != "Notificaciones One Route" ||
			cfg.Providers.BrevoAdminEmail != "" || cfg.Providers.BrevoBaseURL != "https://brevo.example.test/v3" {
			t.Errorf("unexpected Brevo config: %+v", cfg.Providers)
		}
	})
}
