package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/config"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testProviderConfig(env string) config.Config {
	return config.Config{
		App: config.AppConfig{Env: env},
		Providers: config.ProvidersConfig{
			OTPProvider: "mailpit_console", IdentityProvider: "mock", PushProvider: "mock",
			PaymentProvider: "mock",
		},
	}
}

func TestBuildProviders(t *testing.T) {
	t.Run("development uses the configured mocks", func(t *testing.T) {
		cfg := testProviderConfig("development")
		selected, err := buildProviders(&cfg, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := selected.otp.(*providers.MailpitConsoleOTPProvider); !ok {
			t.Fatalf("tipo de OTP en desarrollo: %T", selected.otp)
		}
		if selected.identity == nil || selected.payment == nil || selected.push == nil {
			t.Fatal("faltan adaptadores de desarrollo")
		}
	})
	for _, env := range []string{"staging", "production"} {
		t.Run(env+" disables development mocks", func(t *testing.T) {
			cfg := testProviderConfig(env)
			selected, err := buildProviders(&cfg, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if selected.otp != nil || selected.identity != nil || selected.payment != nil || selected.push != nil {
				t.Fatal("se habilitó un adaptador de desarrollo fuera de desarrollo")
			}
		})
		t.Run(env+" selects real SMTP", func(t *testing.T) {
			cfg := testProviderConfig(env)
			cfg.Providers.OTPProvider = "smtp"
			cfg.Providers.SMTPHost = "smtp.example.test"
			cfg.Providers.SMTPPort = 587
			cfg.Providers.SMTPFrom = "oneroute@example.test"
			cfg.Providers.SMTPUser = "test-user"
			cfg.Providers.SMTPPassword = "test-pass"
			selected, err := buildProviders(&cfg, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := selected.otp.(*smtpOTPProvider); !ok {
				t.Fatalf("tipo de OTP en %s: %T", env, selected.otp)
			}
		})
	}
	for _, tt := range []struct {
		key string
		set func(*config.ProvidersConfig)
	}{
		{"OTP_PROVIDER", func(p *config.ProvidersConfig) { p.OTPProvider = "twilio" }},
		{"IDENTITY_PROVIDER", func(p *config.ProvidersConfig) { p.IdentityProvider = "reniec_kyc" }},
		{"PAYMENT_PROVIDER", func(p *config.ProvidersConfig) { p.PaymentProvider = "culqi" }},
		{"PAYMENT_PROVIDER", func(p *config.ProvidersConfig) { p.PaymentProvider = "mercadopago" }},
		{"PUSH_PROVIDER", func(p *config.ProvidersConfig) { p.PushProvider = "fcm" }},
	} {
		cfg := testProviderConfig("production")
		tt.set(&cfg.Providers)
		if _, err := buildProviders(&cfg, nil, nil); err == nil || !strings.Contains(err.Error(), tt.key) {
			t.Errorf("se esperaba el error de %s, se recibió %v", tt.key, err)
		}
	}
}

func TestProductionRegisterReceivesConfiguredOTP(t *testing.T) {
	for _, tt := range []struct {
		provider string
		needsDB  bool
		status   int
	}{
		{"mailpit_console", false, http.StatusServiceUnavailable},
		{"smtp", true, http.StatusInternalServerError},
	} {
		t.Run(tt.provider, func(t *testing.T) {
			cfg := testProviderConfig("production")
			cfg.Providers.OTPProvider = tt.provider
			cfg.Providers.SMTPHost = "smtp.example.test"
			cfg.Providers.SMTPPort = 587
			cfg.Providers.SMTPFrom = "oneroute@example.test"
			cfg.Providers.SMTPUser = "test-user"
			cfg.Providers.SMTPPassword = "test-pass"
			selected, err := buildProviders(&cfg, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			dbConfig, err := pgxpool.ParseConfig("postgres://test@localhost/test?sslmode=disable")
			if err != nil {
				t.Fatal(err)
			}
			var attempted atomic.Bool
			dbConfig.BeforeConnect = func(context.Context, *pgx.ConnConfig) error {
				attempted.Store(true)
				return errors.New("conexión deshabilitada en la prueba")
			}
			pool, err := pgxpool.NewWithConfig(context.Background(), dbConfig)
			if err != nil {
				t.Fatal(err)
			}
			defer pool.Close()
			router := NewRouter(AppDependencies{
				Config: &cfg, OTPProvider: selected.otp, Pool: pool, AuthMiddleware: auth.NewMiddleware(nil, pool),
			})
			body := `{"correo":"oneroute@example.test","password":"Password123","nombres":"Ana","apellidos":"Flores","consentimientos":[{"tipo":"terminos_condiciones","version_documento":"1.0","aceptado":true}]}`
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if res.Code != tt.status || attempted.Load() != tt.needsDB {
				t.Errorf("registro con %s: HTTP %d, intento de conexión=%t", tt.provider, res.Code, attempted.Load())
			}
		})
	}
}
