package authidentity

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/singleflight"
)

const (
	defaultGoogleJWKSURL        = "https://www.googleapis.com/oauth2/v3/certs"
	defaultGoogleCacheTTL       = time.Hour
	defaultGoogleRefreshCooldown = 30 * time.Second
	maxGoogleJWKSBytes          = 1 << 20
)

// GoogleIdentity holds the verified identity attributes extracted from a Google ID token.
type GoogleIdentity struct {
	Subject            string
	Email              string
	EmailVerified      bool
	EmailAuthoritative bool
	Nonce              string
	GivenName          string
	FamilyName         string
	FullName           string
	Picture            string
}

// GoogleTokenVerifier validates Google ID tokens and extracts verified claims.
type GoogleTokenVerifier interface {
	VerifyIDToken(ctx context.Context, idToken string) (GoogleIdentity, error)
}

// GoogleJWKSIDTokenVerifier verifies Google RS256 ID tokens against Google's JWKS endpoint.
type GoogleJWKSIDTokenVerifier struct {
	allowedAudiences []string
	jwksURL          string
	httpClient       *http.Client

	sf              singleflight.Group
	mu              sync.RWMutex
	keys            map[string]*rsa.PublicKey
	expiresAt       time.Time
	lastRefreshAt   time.Time
	refreshCooldown time.Duration
	nowFn           func() time.Time
}

// NewGoogleJWKSIDTokenVerifier constructs a verifier backed by Google's public JWKS endpoint.
func NewGoogleJWKSIDTokenVerifier(allowedAudiences []string, httpClient *http.Client) *GoogleJWKSIDTokenVerifier {
	return NewGoogleJWKSIDTokenVerifierWithURL(allowedAudiences, defaultGoogleJWKSURL, httpClient)
}

// NewGoogleJWKSIDTokenVerifierWithURL constructs a verifier with a custom JWKS endpoint (useful for tests).
func NewGoogleJWKSIDTokenVerifierWithURL(allowedAudiences []string, jwksURL string, httpClient *http.Client) *GoogleJWKSIDTokenVerifier {
	cleaned := make([]string, 0, len(allowedAudiences))
	for _, aud := range allowedAudiences {
		if trimmed := strings.TrimSpace(aud); trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	client := httpClient
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	if strings.TrimSpace(jwksURL) == "" {
		jwksURL = defaultGoogleJWKSURL
	}
	return &GoogleJWKSIDTokenVerifier{
		allowedAudiences: cleaned,
		jwksURL:          jwksURL,
		httpClient:       client,
		keys:             make(map[string]*rsa.PublicKey),
		refreshCooldown:  defaultGoogleRefreshCooldown,
		nowFn:            time.Now,
	}
}

func (v *GoogleJWKSIDTokenVerifier) now() time.Time {
	v.mu.RLock()
	fn := v.nowFn
	v.mu.RUnlock()
	if fn != nil {
		return fn()
	}
	return time.Now()
}

func (v *GoogleJWKSIDTokenVerifier) setRefreshCooldown(d time.Duration) {
	v.mu.Lock()
	v.refreshCooldown = d
	v.mu.Unlock()
}

func (v *GoogleJWKSIDTokenVerifier) setNowFn(fn func() time.Time) {
	v.mu.Lock()
	v.nowFn = fn
	v.mu.Unlock()
}

type googleClaims struct {
	jwt.RegisteredClaims
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	HostedDomain  string `json:"hd"`
	Nonce         string `json:"nonce"`
	GivenName     string `json:"given_name"`
	FamilyName    string `json:"family_name"`
	Name          string `json:"name"`
	Picture       string `json:"picture"`
}

func (v *GoogleJWKSIDTokenVerifier) VerifyIDToken(ctx context.Context, idToken string) (GoogleIdentity, error) {
	if len(v.allowedAudiences) == 0 {
		return GoogleIdentity{}, &httpx.AppError{
			Status:  http.StatusServiceUnavailable,
			Code:    "SERVICE_UNAVAILABLE",
			Message: "Inicio de sesion con Google no configurado en el servidor (falta GOOGLE_WEB_CLIENT_ID).",
		}
	}
	raw := strings.TrimSpace(idToken)
	if raw == "" {
		return GoogleIdentity{}, httpx.Unauthorized("Token de Google invalido o vencido.")
	}

	var claims googleClaims
	refreshed := false
	parsed, err := jwt.ParseWithClaims(
		raw,
		&claims,
		func(token *jwt.Token) (any, error) {
			kid, _ := token.Header["kid"].(string)
			if strings.TrimSpace(kid) == "" {
				return nil, errors.New("missing kid")
			}
			key, err := v.publicKey(ctx, kid, !refreshed)
			refreshed = true
			return key, err
		},
		jwt.WithValidMethods([]string{"RS256"}),
	)
	if err != nil {
		var appErr *httpx.AppError
		if errors.As(err, &appErr) {
			return GoogleIdentity{}, appErr
		}
		return GoogleIdentity{}, httpx.Unauthorized("Token de Google invalido o vencido.")
	}
	if !parsed.Valid {
		return GoogleIdentity{}, httpx.Unauthorized("Token de Google invalido o vencido.")
	}
	if claims.ExpiresAt == nil {
		return GoogleIdentity{}, httpx.Unauthorized("Token de Google invalido o vencido.")
	}
	if claims.Issuer != "https://accounts.google.com" && claims.Issuer != "accounts.google.com" {
		return GoogleIdentity{}, httpx.Unauthorized("Token de Google invalido o vencido.")
	}
	if !audienceMatches(claims.Audience, v.allowedAudiences) {
		return GoogleIdentity{}, httpx.Unauthorized("Token de Google invalido o vencido.")
	}
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	addr, addrErr := mail.ParseAddress(email)
	if addrErr != nil || addr.Address != email || !claims.EmailVerified {
		return GoogleIdentity{}, httpx.Unauthorized("La cuenta de Google no tiene un correo verificado valido.")
	}

	subject := strings.TrimSpace(claims.Subject)
	if subject == "" || len(subject) > 255 {
		return GoogleIdentity{}, httpx.Unauthorized("La identidad de Google no es válida.")
	}
	return GoogleIdentity{
		Subject:            subject,
		Email:              email,
		EmailVerified:      claims.EmailVerified,
		EmailAuthoritative: strings.HasSuffix(email, "@gmail.com") || strings.TrimSpace(claims.HostedDomain) != "",
		Nonce:              claims.Nonce,
		GivenName:          strings.TrimSpace(claims.GivenName),
		FamilyName:         strings.TrimSpace(claims.FamilyName),
		FullName:           strings.TrimSpace(claims.Name),
		Picture:            strings.TrimSpace(claims.Picture),
	}, nil
}

func (v *GoogleJWKSIDTokenVerifier) publicKey(ctx context.Context, kid string, allowRefresh bool) (*rsa.PublicKey, error) {
	now := v.now()
	v.mu.RLock()
	key := v.keys[kid]
	expired := len(v.keys) == 0 || now.After(v.expiresAt)
	v.mu.RUnlock()

	if key != nil && !expired {
		return key, nil
	}
	if !allowRefresh {
		return nil, errors.New("unknown kid")
	}
	if err := v.refreshKeys(ctx); err != nil {
		return nil, err
	}
	v.mu.RLock()
	key = v.keys[kid]
	v.mu.RUnlock()
	if key == nil {
		return nil, errors.New("unknown kid")
	}
	return key, nil
}

func (v *GoogleJWKSIDTokenVerifier) refreshKeys(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err, _ := v.sf.Do("jwks", func() (any, error) {
		now := v.now()
		v.mu.RLock()
		cacheValid := len(v.keys) > 0 && !now.After(v.expiresAt)
		withinCooldown := !v.lastRefreshAt.IsZero() && v.refreshCooldown > 0 && now.Sub(v.lastRefreshAt) < v.refreshCooldown
		v.mu.RUnlock()
		if cacheValid && withinCooldown {
			return nil, nil
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.jwksURL, nil)
		if err != nil {
			return nil, err
		}
		resp, err := v.httpClient.Do(req)
		if err != nil {
			return nil, &httpx.AppError{
				Status:  http.StatusServiceUnavailable,
				Code:    "SERVICE_UNAVAILABLE",
				Message: "No se pudo validar las llaves publicas de Google en este momento.",
			}
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return nil, &httpx.AppError{
				Status:  http.StatusServiceUnavailable,
				Code:    "SERVICE_UNAVAILABLE",
				Message: "No se pudo validar las llaves publicas de Google en este momento.",
			}
		}

		body, err := io.ReadAll(io.LimitReader(resp.Body, maxGoogleJWKSBytes))
		if err != nil {
			return nil, err
		}
		var payload struct {
			Keys []struct {
				Kid string `json:"kid"`
				Kty string `json:"kty"`
				N   string `json:"n"`
				E   string `json:"e"`
			} `json:"keys"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, err
		}

		parsed := make(map[string]*rsa.PublicKey, len(payload.Keys))
		for _, k := range payload.Keys {
			if k.Kty != "RSA" || strings.TrimSpace(k.Kid) == "" || k.N == "" || k.E == "" {
				continue
			}
			pub, err := parseRSAPublicKey(k.N, k.E)
			if err != nil {
				continue
			}
			parsed[k.Kid] = pub
		}
		if len(parsed) == 0 {
			return nil, fmt.Errorf("jwks response contained no RSA keys")
		}

		ttl := parseCacheControlMaxAge(resp.Header.Get("Cache-Control"))
		if ttl <= 0 {
			ttl = defaultGoogleCacheTTL
		}

		fetchedAt := v.now()
		v.mu.Lock()
		v.keys = parsed
		v.expiresAt = fetchedAt.Add(ttl)
		v.lastRefreshAt = fetchedAt
		v.mu.Unlock()
		return nil, nil
	})
	return err
}

func parseRSAPublicKey(nEnc, eEnc string) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(nEnc)
	if err != nil || len(nBytes) == 0 {
		return nil, errors.New("invalid modulus")
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(eEnc)
	if err != nil || len(eBytes) == 0 {
		return nil, errors.New("invalid exponent")
	}
	eVal := new(big.Int).SetBytes(eBytes).Int64()
	if eVal <= 1 {
		return nil, errors.New("invalid exponent value")
	}
	return &rsa.PublicKey{
		N: new(big.Int).SetBytes(nBytes),
		E: int(eVal),
	}, nil
}

func parseCacheControlMaxAge(header string) time.Duration {
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(strings.ToLower(part))
		if strings.HasPrefix(part, "max-age=") {
			secs, err := strconv.Atoi(strings.TrimPrefix(part, "max-age="))
			if err == nil && secs > 0 {
				return time.Duration(secs) * time.Second
			}
		}
	}
	return 0
}

func audienceMatches(tokenAud jwt.ClaimStrings, allowed []string) bool {
	for _, a := range tokenAud {
		for _, okAud := range allowed {
			if a == okAud {
				return true
			}
		}
	}
	return false
}

func resolveGoogleNames(givenName, familyName, fullName, email string) (string, string) {
	first := truncateRunes(strings.TrimSpace(givenName), 120)
	last := truncateRunes(strings.TrimSpace(familyName), 120)
	if first != "" && last != "" {
		return first, last
	}
	parts := strings.Fields(strings.TrimSpace(fullName))
	if first == "" && len(parts) > 0 {
		first = truncateRunes(parts[0], 120)
	}
	if last == "" && len(parts) > 1 {
		last = truncateRunes(strings.Join(parts[1:], " "), 120)
	}
	if first == "" {
		local, _, _ := strings.Cut(strings.TrimSpace(email), "@")
		local = strings.TrimSpace(local)
		if local == "" {
			local = "Usuario"
		}
		first = truncateRunes(local, 120)
	}
	if last == "" {
		last = "OneRoute"
	}
	return first, last
}

func truncateRunes(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen])
}

func (s *Service) googleAuth(ctx context.Context, req googleAuthRequest) (*loginResponse, error) {
	if strings.TrimSpace(req.IDToken) == "" {
		return nil, httpx.BadRequest("Se requiere el id_token de Google.")
	}
	if req.Dispositivo != nil {
		if err := req.Dispositivo.validate(); err != nil {
			return nil, err
		}
	}
	for _, c := range req.Consentimientos {
		if strings.TrimSpace(c.Tipo) == "" || strings.TrimSpace(c.Version) == "" {
			return nil, httpx.BadRequest("Consentimiento incompleto.")
		}
		if (c.Tipo == "terminos_condiciones" || c.Tipo == "politica_privacidad") && !c.Aceptado {
			return nil, httpx.BadRequest("Debes aceptar los terminos y la politica de privacidad.")
		}
	}
	if s.googleVerifier == nil || s.wallet == nil {
		return nil, unavailable()
	}

	identity, err := s.googleVerifier.VerifyIDToken(ctx, req.IDToken)
	if err != nil {
		return nil, err
	}

	if err = s.consumeGoogleIdentity(ctx, identity, nil); err != nil {
		return nil, err
	}

	var existingGoogleUser bool
	err = s.repo.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM identidad_google WHERE sujeto = $1)`, identity.Subject).Scan(&existingGoogleUser)
	if err != nil {
		return nil, googleStorageError(err)
	}
	// Precompute bcrypt password hash outside the DB transaction for new Google users.
	var precomputedHash string
	if !existingGoogleUser {
		secret, err := newGoogleNonce()
		if err != nil {
			return nil, err
		}
		precomputedHash, err = auth.HashPassword(secret)
		if err != nil {
			return nil, err
		}
	}

	var out loginResponse
	err = db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		userID, estado, err := lockGoogleUser(ctx, tx, identity.Subject)
		isNewUser := errors.Is(err, pgx.ErrNoRows)
		if isNewUser {
			if _, _, err = lockUserByEmail(ctx, tx, identity.Email); err == nil {
				return googleLinkRequired()
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if !identity.EmailAuthoritative {
				return httpx.Conflict("GOOGLE_EMAIL_PROOF_REQUIRED", "Crea tu cuenta OneRoute con correo e inicia sesión antes de vincular Google desde tu perfil.")
			}
			if err = validateGoogleRegistrationConsents(req.Consentimientos); err != nil {
				return err
			}
			hash := precomputedHash
			if hash == "" {
				secret, err := newGoogleNonce()
				if err != nil {
					return err
				}
				hash, err = auth.HashPassword(secret)
				if err != nil {
					return err
				}
			}
			nombres, apellidos := resolveGoogleNames(identity.GivenName, identity.FamilyName, identity.FullName, identity.Email)
			userID, err = createGooglePassenger(ctx, tx, nombres, apellidos, identity.Email, identity.Picture, hash, req.Consentimientos)
			if errors.Is(err, pgx.ErrNoRows) {
				return googleLinkRequired()
			}
			if err != nil {
				return err
			}
			if err = attachGoogleIdentity(ctx, tx, userID, identity.Subject); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else if estado != "activo" {
			return httpx.Forbidden("Tu cuenta no se encuentra activa.")
		}
		if err = s.wallet.EnsureUserWallets(ctx, tx, userID); err != nil {
			return err
		}

		var deviceID *uuid.UUID
		if req.Dispositivo != nil {
			id, devErr := saveDevice(ctx, tx, userID, *req.Dispositivo)
			if devErr != nil {
				return devErr
			}
			deviceID = &id
		}

		summary, err := userSummary(ctx, tx, userID)
		if err != nil {
			return err
		}
		raw, digest, err := s.tokens.GenerateRefreshToken()
		if err != nil {
			return err
		}
		session, err := createSession(ctx, tx, userID, deviceID, digest, time.Now().Add(s.tokens.RefreshTTL()))
		if err != nil {
			return err
		}
		access, err := s.tokens.GenerateAccessToken(userID, session, summary.Roles, summary.IdentidadVerificada, summary.DriverApproved)
		if err != nil {
			return err
		}
		out = loginResponse{
			sessionTokens: sessionTokens{AccessToken: access, RefreshToken: raw},
			User:          summary,
			Roles:         summary.Roles,
			IsNewUser:     isNewUser,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}
