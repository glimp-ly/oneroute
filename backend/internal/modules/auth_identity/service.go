package authidentity

import (
	"context"
	"errors"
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
	Storage          storage.PresignedStorage
	GoogleVerifier   GoogleTokenVerifier
	ReportDispatcher contracts.ReportQueueDispatcher
	OTPTTL           time.Duration
}
type Service struct {
	wallet           contracts.WalletPort
	otp              providers.OTPProvider
	identity         providers.IdentityProvider
	storage          storage.PresignedStorage
	googleVerifier   GoogleTokenVerifier
	reportDispatcher contracts.ReportQueueDispatcher
	otpTTL           time.Duration
	repo             *Repository
	tokens           *auth.Manager
}

func NewService(r *Repository, m *auth.Manager, d Dependencies) *Service {
	return &Service{
		repo:             r,
		tokens:           m,
		wallet:           d.Wallet,
		otp:              d.OTP,
		identity:         d.Identity,
		storage:          d.Storage,
		googleVerifier:   d.GoogleVerifier,
		reportDispatcher: d.ReportDispatcher,
		otpTTL:           d.OTPTTL,
	}
}

// SetReportDispatcher attaches the cross-module report queue dispatcher.
func (s *Service) SetReportDispatcher(d contracts.ReportQueueDispatcher) {
	s.reportDispatcher = d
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
