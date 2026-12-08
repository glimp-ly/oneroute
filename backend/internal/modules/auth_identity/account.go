package authidentity

import (
	"context"
	"errors"
	"net"
	"net/mail"
	"strings"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func validPassword(p string) bool { return len(p) >= 8 && len(p) <= 72 }

func validateRegistrationConsents(consents []consent) error {
	if len(consents) == 0 {
		return httpx.BadRequest("Debes aceptar los terminos y la politica de privacidad.")
	}
	seen := make(map[string]bool, len(consents))
	for _, c := range consents {
		switch c.Tipo {
		case "terminos_condiciones", "politica_privacidad", "comunicaciones_comerciales":
		default:
			return httpx.BadRequest("Tipo de consentimiento invalido.")
		}
		if c.Version != "1.0" || seen[c.Tipo] {
			return httpx.BadRequest("Version o tipo de consentimiento invalido o duplicado.")
		}
		seen[c.Tipo] = true
		if c.Tipo != "comunicaciones_comerciales" && !c.Aceptado {
			return httpx.BadRequest("Debes aceptar los terminos y la politica de privacidad.")
		}
	}
	if !seen["terminos_condiciones"] || !seen["politica_privacidad"] {
		return httpx.BadRequest("Debes aceptar los terminos y la politica de privacidad.")
	}
	return nil
}

func (s *Service) register(ctx context.Context, req registration) (any, error) {
	req.Correo = strings.ToLower(strings.TrimSpace(req.Correo))
	addr, err := mail.ParseAddress(req.Correo)
	if err != nil || addr.Address != req.Correo || strings.TrimSpace(req.Nombres) == "" || strings.TrimSpace(req.Apellidos) == "" || !validPassword(req.Password) || len(req.Consentimientos) == 0 {
		return nil, httpx.BadRequest("Datos de registro incompletos o invalidos.")
	}
	if err := validateRegistrationConsents(req.Consentimientos); err != nil {
		return nil, err
	}
	if s.wallet == nil || s.otp == nil {
		return nil, unavailable()
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		return nil, err
	}
	var user uuid.UUID
	var msg providers.OTPMessage
	err = db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		var err error
		user, err = createPassenger(ctx, tx, req, hash)
		if err != nil {
			return err
		}
		if err = s.wallet.EnsureUserWallets(ctx, tx, user); err != nil {
			return err
		}
		msg, err = s.issueOTP(ctx, tx, user, req.Correo, "verificar_correo")
		return err
	})
	if err != nil {
		return nil, err
	}
	return map[string]uuid.UUID{"id": user}, s.deliverOTP(ctx, msg)
}

func unavailable() error {
	return &httpx.AppError{Status: 503, Code: "SERVICE_UNAVAILABLE", Message: "Dependencia del modulo no disponible."}
}

func (s *Service) issueOTP(ctx context.Context, tx pgx.Tx, user uuid.UUID, dest, purpose string) (providers.OTPMessage, error) {
	msg := providers.OTPMessage{Destination: dest, Channel: "correo", Purpose: purpose, ExpiresIn: s.otpTTL}
	if purpose == "verificar_telefono" {
		msg.Channel = "sms"
	}
	code, err := providers.GenerateNumericOTP(6)
	if err != nil {
		return msg, err
	}
	hash, err := providers.HashOTP(code)
	if err != nil {
		return msg, err
	}
	err = replaceOTP(ctx, tx, user, msg, hash)
	msg.Code = code
	return msg, err
}

func (s *Service) sendOTP(ctx context.Context, req otpRequest) (any, error) {
	if s.otp == nil {
		return nil, unavailable()
	}
	var msg providers.OTPMessage
	err := db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		user, err := req.lockUser(ctx, tx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		recent, err := recentOTP(ctx, tx, user, req.Proposito)
		if err != nil || recent {
			return err
		}
		msg, err = s.issueOTP(ctx, tx, user, req.Destino, req.Proposito)
		return err
	})
	if err != nil || msg.Code == "" {
		return nil, err
	}
	return nil, s.deliverOTP(ctx, msg)
}

func (s *Service) verifyOTP(ctx context.Context, req verifyRequest) (any, error) {
	invalid := httpx.Unauthorized("Codigo invalido o vencido.")
	if len(req.Codigo) != 6 {
		return nil, invalid
	}
	var passwordHash string
	if req.Proposito == "recuperar_password" {
		if !validPassword(req.Password) {
			return nil, httpx.BadRequest("Password invalido.")
		}
		// Compute bcrypt outside the DB transaction so row locks are not held during hashing.
		var err error
		passwordHash, err = auth.HashPassword(req.Password)
		if err != nil {
			return nil, err
		}
	}
	if s.repo == nil || s.repo.pool == nil {
		return nil, unavailable()
	}
	accepted := false
	err := db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		user, err := req.lockUser(ctx, tx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		id, hash, err := lockOTP(ctx, tx, user, req.otpRequest)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if !providers.VerifyOTP(hash, req.Codigo) {
			return recordWrongCode(ctx, tx, id)
		}
		err = consumeOTP(ctx, tx, id, user, req.Proposito, passwordHash)
		accepted = err == nil
		return err
	})
	if err == nil && !accepted {
		err = invalid
	}
	return nil, err
}

// Mailpit is optional in development. The shared console provider records the
// code before dialing SMTP, so a local connection failure still delivers it.
func (s *Service) deliverOTP(ctx context.Context, msg providers.OTPMessage) error {
	err := s.otp.SendOTP(ctx, msg)
	var connErr *net.OpError
	if _, ok := s.otp.(*providers.MailpitConsoleOTPProvider); ok && ctx.Err() == nil && errors.As(err, &connErr) && connErr.Op == "dial" {
		return nil
	}
	return err
}
