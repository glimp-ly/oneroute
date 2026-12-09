package main

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"

	"github.com/glimp-ly/oneroute/backend/internal/shared/config"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
	"github.com/glimp-ly/oneroute/backend/internal/shared/realtime"
)

type appProviders struct {
	otp           providers.OTPProvider
	identity      providers.IdentityProvider
	payment       providers.PaymentGateway
	push          realtime.PushProvider
	adminNotifier providers.AdminNotifier
}

func allowStagingMockProviders(env string) bool {
	if env != "staging" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("ALLOW_STAGING_MOCK_PROVIDERS")), "true")
}

func buildProviders(cfg *config.Config, hub *realtime.Hub, logger *slog.Logger) (appProviders, error) {
	settings := cfg.Providers
	var selected appProviders
	useMocks := cfg.App.IsDevelopment() || cfg.App.Env == "test" || allowStagingMockProviders(cfg.App.Env)

	switch settings.OTPProvider {
	case "smtp":
		otp, err := newSMTPOTPProvider(settings)
		if err != nil {
			return appProviders{}, err
		}
		selected.otp = otp
	case "resend":
		otp, err := providers.NewResendOTPProvider(settings.ResendAPIKey, settings.ResendFromEmail, settings.ResendBaseURL, nil)
		if err != nil {
			return appProviders{}, err
		}
		selected.otp = otp
	case "mailpit_console":
		if useMocks {
			selected.otp = providers.NewMailpitConsoleOTPProvider(
				settings.SMTPHost, strconv.Itoa(settings.SMTPPort), settings.SMTPFrom, settings.OTPProvider, logger,
			)
		}
	default:
		return appProviders{}, fmt.Errorf("OTP_PROVIDER=%s: adaptador no implementado", settings.OTPProvider)
	}

	switch settings.IdentityProvider {
	case "apisperu":
		identity, err := providers.NewAPIsPeruIdentityProvider(settings.APIsPeruToken, settings.APIsPeruBaseURL, nil)
		if err != nil {
			return appProviders{}, err
		}
		selected.identity = identity
	case "mock":
		if useMocks {
			selected.identity = providers.NewMockIdentityProvider(settings.IdentityMockAutoApprove)
		}
	default:
		return appProviders{}, fmt.Errorf("IDENTITY_PROVIDER=%s: adaptador no implementado", settings.IdentityProvider)
	}

	switch settings.AdminNotifierProvider {
	case "brevo":
		notifier, err := providers.NewBrevoAdminNotifier(
			settings.BrevoAPIKey,
			settings.BrevoFromEmail,
			settings.BrevoFromName,
			settings.BrevoAdminEmail,
			settings.BrevoBaseURL,
			nil,
		)
		if err != nil {
			return appProviders{}, err
		}
		selected.adminNotifier = notifier
	case "", "mock":
		if useMocks {
			selected.adminNotifier = providers.NewMockAdminNotifier(logger)
		}
	default:
		return appProviders{}, fmt.Errorf("ADMIN_NOTIFIER_PROVIDER=%s: adaptador no implementado", settings.AdminNotifierProvider)
	}

	if settings.PaymentProvider != "mock" {
		return appProviders{}, fmt.Errorf("PAYMENT_PROVIDER=%s: adaptador no implementado", settings.PaymentProvider)
	}
	switch settings.PushProvider {
	case "mock":
		if useMocks {
			selected.push = realtime.NewMockPushProvider(hub, logger)
		}
	case "fcm":
		push, err := newFCMPush(settings.FCMCredentialsJSON)
		if err != nil {
			return appProviders{}, fmt.Errorf("PUSH_PROVIDER=fcm: %w", err)
		}
		selected.push = push
	default:
		return appProviders{}, fmt.Errorf("PUSH_PROVIDER=%s: adaptador no implementado", settings.PushProvider)
	}
	if useMocks {
		selected.payment = providers.NewMockPaymentGateway(settings.PaymentMockDefaultResult)
	}
	return selected, nil
}
