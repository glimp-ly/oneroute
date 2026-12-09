package authidentity

import (
	"context"
	"errors"
	"fmt"
	"github.com/glimp-ly/oneroute/backend/internal/shared/realtime"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type Dependencies struct {
	Wallet           contracts.WalletPort
	OTP              providers.OTPProvider
	Identity         providers.IdentityProvider
	AdminNotifier    providers.AdminNotifier
	Storage          storage.PresignedStorage
	GoogleVerifier   GoogleTokenVerifier
	ReportDispatcher contracts.ReportQueueDispatcher
	DashboardURL     string
	OTPTTL           time.Duration
	Logger           *slog.Logger
}
type Service struct {
	pushNotifier     realtime.PushProvider
	wallet           contracts.WalletPort
	otp              providers.OTPProvider
	identity         providers.IdentityProvider
	adminNotifier    providers.AdminNotifier
	storage          storage.PresignedStorage
	googleVerifier   GoogleTokenVerifier
	reportDispatcher contracts.ReportQueueDispatcher
	dashboardURL     string
	otpTTL           time.Duration
	logger           *slog.Logger
	repo             *Repository
	tokens           *auth.Manager
}

func NewService(r *Repository, m *auth.Manager, d Dependencies) *Service {
	logger := d.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		repo:             r,
		tokens:           m,
		wallet:           d.Wallet,
		otp:              d.OTP,
		identity:         d.Identity,
		adminNotifier:    d.AdminNotifier,
		storage:          d.Storage,
		googleVerifier:   d.GoogleVerifier,
		reportDispatcher: d.ReportDispatcher,
		dashboardURL:     strings.TrimRight(strings.TrimSpace(d.DashboardURL), "/"),
		otpTTL:           d.OTPTTL,
		logger:           logger,
	}
}

// SetReportDispatcher attaches the cross-module report queue dispatcher.
func (s *Service) SetReportDispatcher(d contracts.ReportQueueDispatcher) {
	s.reportDispatcher = d
}

func (s *Service) SetPushProvider(provider realtime.PushProvider) {
	s.pushNotifier = provider
}

func (s *Service) notifyReview(ctx context.Context, user, target uuid.UUID, kind, title, message string) {
	if s.pushNotifier == nil {
		return
	}
	if err := s.pushNotifier.SendPush(ctx, user, title, message, "identidad", map[string]any{
		"notification_type": kind, "target_id": target.String(), "event_id": kind + ":" + target.String(),
	}); err != nil {
		s.logger.Warn("no se pudo enviar el aviso de revisión", "tipo", kind, "referencia", target.String())
	}
}

func buildDashboardItemURL(baseURL, tab string, id uuid.UUID, unassigned bool) string {
	cleanBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if cleanBase == "" {
		return ""
	}
	target := fmt.Sprintf("%s/?tab=%s&id=%s", cleanBase, url.QueryEscape(strings.TrimSpace(tab)), id.String())
	if unassigned {
		target += "&scope=unassigned"
	}
	return target
}

func shortReferenceCode(prefix string, id uuid.UUID) string {
	hexID := strings.ToUpper(strings.ReplaceAll(id.String(), "-", ""))
	if len(hexID) > 8 {
		hexID = hexID[:8]
	}
	return fmt.Sprintf("#%s-%s", strings.ToUpper(strings.TrimSpace(prefix)), hexID)
}

func reviewerContactsToRecipients(contacts []contracts.ReviewerContact) []providers.AdminRecipient {
	if len(contacts) == 0 {
		return nil
	}
	out := make([]providers.AdminRecipient, 0, len(contacts))
	for _, c := range contacts {
		email := strings.TrimSpace(c.Email)
		if email == "" {
			continue
		}
		out = append(out, providers.AdminRecipient{
			Name:  strings.TrimSpace(c.Name),
			Email: email,
		})
	}
	return out
}

func (s *Service) sendAdminNotification(ctx context.Context, msg providers.AdminNotification, attrs ...any) {
	if s == nil || s.adminNotifier == nil {
		return
	}
	logger := s.logger
	if logger == nil {
		logger = slog.Default()
	}
	err := s.adminNotifier.NotifyAdmin(ctx, msg)
	if err == nil {
		return
	}
	fields := append([]any{
		slog.String("event_type", msg.EventType),
		slog.String("reference_id", msg.ReferenceID),
	}, attrs...)
	if errors.Is(err, providers.ErrNoAdminRecipients) {
		logger.Warn("auth_identity: no active worker recipients resolved for admin notification", fields...)
		return
	}
	fields = append(fields, slog.String("error", err.Error()))
	logger.Warn("auth_identity: failed to send admin notification", fields...)
}

// Rotation takes a row lock so concurrent refreshes cannot reuse a credential.
func (s *Service) refresh(ctx context.Context, raw string) (sessionTokens, error) {
	var out sessionTokens
	err := db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		session, user, err := lockRefreshSession(ctx, tx, s.tokens.HashRefreshToken(raw))
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Unauthorized("Sesion invalida.")
		}
		if err != nil {
			return err
		}
		summary, err := userSummary(ctx, tx, user)
		if err != nil {
			return err
		}
		token, hash, err := s.tokens.GenerateRefreshToken()
		if err != nil {
			return err
		}
		err = replaceRefreshToken(ctx, tx, session, hash, time.Now().Add(s.tokens.RefreshTTL()))
		if err != nil {
			return err
		}
		access, err := s.tokens.GenerateAccessToken(user, session, summary.Roles, summary.IdentidadVerificada, summary.DriverApproved)
		out = sessionTokens{access, token}
		return err
	})
	return out, err
}

func (d Device) validate() error {
	if d.TokenPush != nil && len(*d.TokenPush) > 4096 {
		return httpx.BadRequest("El token del dispositivo supera el tamaño permitido.")
	}
	if strings.TrimSpace(d.Identificador) == "" || len(d.Identificador) > 255 {
		return httpx.BadRequest("Identificador de dispositivo invalido.")
	}
	switch d.Plataforma {
	case "", "android", "ios", "web":
	default:
		return httpx.BadRequest("Plataforma invalida.")
	}
	return nil
}

func (s *Service) login(ctx context.Context, email, password string, device *Device) (*loginResponse, error) {
	if device != nil {
		if err := device.validate(); err != nil {
			return nil, err
		}
	}
	if s.repo == nil || s.repo.pool == nil {
		return nil, unavailable()
	}

	var user uuid.UUID
	var hash string
	err := s.repo.pool.QueryRow(ctx, `
		SELECT id, password_hash
		FROM usuario
		WHERE correo = $1 AND estado = 'activo'`, strings.ToLower(strings.TrimSpace(email))).Scan(&user, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.Unauthorized("Credenciales invalidas.")
	}
	if err != nil {
		return nil, err
	}
	// Verify bcrypt outside any DB transaction to avoid holding connections or locks during CPU hashing.
	if !auth.VerifyPassword(hash, password) {
		return nil, httpx.Unauthorized("Credenciales invalidas.")
	}

	var out loginResponse
	err = db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		var estado string
		if err := tx.QueryRow(ctx, `SELECT estado FROM usuario WHERE id = $1`, user).Scan(&estado); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.Unauthorized("Credenciales invalidas.")
			}
			return err
		}
		if estado != "activo" {
			return httpx.Unauthorized("Credenciales invalidas.")
		}
		var deviceID *uuid.UUID
		if device != nil {
			id, err := saveDevice(ctx, tx, user, *device)
			if err != nil {
				return err
			}
			deviceID = &id
		}
		summary, err := userSummary(ctx, tx, user)
		if err != nil {
			return err
		}
		raw, digest, err := s.tokens.GenerateRefreshToken()
		if err != nil {
			return err
		}
		session, err := createSession(ctx, tx, user, deviceID, digest, time.Now().Add(s.tokens.RefreshTTL()))
		if err != nil {
			return err
		}
		access, err := s.tokens.GenerateAccessToken(user, session, summary.Roles, summary.IdentidadVerificada, summary.DriverApproved)
		out = loginResponse{
			sessionTokens: sessionTokens{AccessToken: access, RefreshToken: raw},
			User:          summary,
			Roles:         summary.Roles,
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}
