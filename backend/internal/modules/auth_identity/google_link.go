package authidentity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type googleLinkRequest struct {
	IDToken string `json:"id_token"`
}

type googleChallengeResponse struct {
	Nonce string `json:"nonce"`
}

func newGoogleNonce() (string, error) {
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(random[:]), nil
}

func (s *Service) googleChallenge(ctx context.Context) (any, error) {
	if s.googleVerifier == nil || s.repo == nil || s.repo.pool == nil {
		return nil, unavailable()
	}
	var session *uuid.UUID
	if claims, ok := auth.ClaimsFromContext(ctx); ok {
		if err := s.requireRecentGoogleLinkSession(ctx, claims); err != nil {
			return nil, err
		}
		session = &claims.SessionID
	}
	nonce, err := newGoogleNonce()
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256([]byte(nonce))
	if err := s.repo.saveGoogleChallenge(ctx, digest[:], session); err != nil {
		return nil, err
	}
	return googleChallengeResponse{Nonce: nonce}, nil
}

func (s *Service) consumeGoogleIdentity(ctx context.Context, identity GoogleIdentity, session *uuid.UUID) error {
	if s.repo == nil || s.repo.pool == nil {
		return unavailable()
	}
	if strings.TrimSpace(identity.Subject) == "" || len(identity.Subject) > 255 {
		return httpx.Unauthorized("La identidad de Google no es válida.")
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(identity.Nonce)
	if err != nil || len(decoded) != 32 {
		return invalidGoogleChallenge()
	}
	digest := sha256.Sum256([]byte(identity.Nonce))
	return s.repo.consumeGoogleChallenge(ctx, digest[:], session)
}

func (s *Service) googleLink(ctx context.Context, req googleLinkRequest) (any, error) {
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok {
		return nil, httpx.Unauthorized("Inicia sesión en OneRoute para vincular Google.")
	}
	if strings.TrimSpace(req.IDToken) == "" {
		return nil, httpx.BadRequest("Se requiere el id_token de Google.")
	}
	if s.googleVerifier == nil || s.repo == nil || s.repo.pool == nil {
		return nil, unavailable()
	}
	if err := s.requireRecentGoogleLinkSession(ctx, claims); err != nil {
		return nil, err
	}
	identity, err := s.googleVerifier.VerifyIDToken(ctx, req.IDToken)
	if err != nil {
		return nil, err
	}
	if err := s.consumeGoogleIdentity(ctx, identity, &claims.SessionID); err != nil {
		return nil, err
	}
	err = db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		return attachGoogleIdentity(ctx, tx, claims.UserID, identity.Subject)
	})
	return nil, err
}

func (s *Service) requireRecentGoogleLinkSession(ctx context.Context, claims *auth.Claims) error {
	recent, err := s.repo.googleLinkSessionIsRecent(ctx, claims.SessionID, claims.UserID)
	if err != nil {
		return err
	}
	if !recent {
		return &httpx.AppError{Status: http.StatusForbidden, Code: "GOOGLE_REAUTH_REQUIRED", Message: "Cierra sesión y vuelve a ingresar a OneRoute para vincular Google."}
	}
	return nil
}

func invalidGoogleChallenge() error {
	return &httpx.AppError{Status: http.StatusBadRequest, Code: "GOOGLE_CHALLENGE_INVALID", Message: "La solicitud de Google venció o ya se usó. Vuelve a intentarlo."}
}

func googleLinkRequired() error {
	return httpx.Conflict("GOOGLE_LINK_REQUIRED", "Ya existe una cuenta OneRoute. Inicia sesión con tu método habitual y vincula Google desde tu perfil.")
}

func validateGoogleRegistrationConsents(consents []consent) error {
	seen := make(map[string]bool, len(consents))
	for _, c := range consents {
		switch c.Tipo {
		case "terminos_condiciones", "politica_privacidad", "comunicaciones_comerciales":
		default:
			return httpx.BadRequest("Tipo de consentimiento inválido.")
		}
		if c.Version != "1.0" || seen[c.Tipo] {
			return httpx.BadRequest("Versión o tipo de consentimiento inválido o duplicado.")
		}
		seen[c.Tipo] = true
	}
	if !seen["terminos_condiciones"] || !seen["politica_privacidad"] {
		return httpx.Conflict("GOOGLE_CONSENT_REQUIRED", "Para continuar, abre Crear cuenta y acepta los términos y la política de privacidad.")
	}
	for _, c := range consents {
		if c.Tipo != "comunicaciones_comerciales" && !c.Aceptado {
			return httpx.BadRequest("Debes aceptar los términos y la política de privacidad.")
		}
	}
	return nil
}
