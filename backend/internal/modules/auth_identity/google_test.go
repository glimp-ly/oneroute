package authidentity

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
)

func TestGoogleRegistrationRequiresCurrentDocumentConsents(t *testing.T) {
	terms := consent{Tipo: "terminos_condiciones", Version: "1.0", Aceptado: true}
	privacy := consent{Tipo: "politica_privacidad", Version: "1.0", Aceptado: true}
	for _, tc := range []struct {
		name  string
		input []consent
		ok    bool
	}{
		{"explicit acceptance", []consent{terms, privacy}, true},
		{"missing one document", []consent{terms}, false},
		{"no implied acceptance", nil, false},
		{"duplicate acceptance", []consent{terms, privacy, terms}, false},
		{"old version", []consent{terms, {Tipo: privacy.Tipo, Version: "0.9", Aceptado: true}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateGoogleRegistrationConsents(tc.input); (err == nil) != tc.ok {
				t.Fatalf("consents validation: %v, want success=%v", err, tc.ok)
			}
		})
	}
}

func signTestGoogleJWT(t *testing.T, priv *rsa.PrivateKey, kid string, claims googleClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = kid
	signed, err := tok.SignedString(priv)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func startTestJWKSServer(t *testing.T, kid string, pub *rsa.PublicKey) *httptest.Server {
	t.Helper()
	nEnc := base64.RawURLEncoding.EncodeToString(pub.N.Bytes())
	eBytes := big.NewInt(int64(pub.E)).Bytes()
	eEnc := base64.RawURLEncoding.EncodeToString(eBytes)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]string{
				{
					"kid": kid,
					"kty": "RSA",
					"use": "sig",
					"alg": "RS256",
					"n":   nEnc,
					"e":   eEnc,
				},
			},
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestGoogleJWKSIDTokenVerifier(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	const kid = "test-kid-1"
	const webClientID = "1234567890-test.apps.googleusercontent.com"
	jwks := startTestJWKSServer(t, kid, &priv.PublicKey)

	validClaims := func() googleClaims {
		return googleClaims{
			RegisteredClaims: jwt.RegisteredClaims{
				Subject:   "google-sub-123",
				Issuer:    "https://accounts.google.com",
				Audience:  jwt.ClaimStrings{webClientID},
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(15 * time.Minute)),
				IssuedAt:  jwt.NewNumericDate(time.Now().Add(-1 * time.Minute)),
			},
			Email:         "Sofia.Morales@Example.com",
			EmailVerified: true,
			Nonce:         "server-issued-nonce",
			GivenName:     "Sofia",
			FamilyName:    "Morales",
			Name:          "Sofia Morales",
			Picture:       "https://lh3.googleusercontent.com/a/avatar",
		}
	}

	t.Run("unconfigured verifier returns 503", func(t *testing.T) {
		verifier := NewGoogleJWKSIDTokenVerifierWithURL(nil, jwks.URL, jwks.Client())
		_, err := verifier.VerifyIDToken(context.Background(), "anything")
		var appErr *httpx.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 AppError, got %v", err)
		}
	})

	verifier := NewGoogleJWKSIDTokenVerifierWithURL([]string{webClientID}, jwks.URL, jwks.Client())

	t.Run("valid RS256 token extracts normalized identity", func(t *testing.T) {
		tok := signTestGoogleJWT(t, priv, kid, validClaims())
		id, err := verifier.VerifyIDToken(context.Background(), tok)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if id.Email != "sofia.morales@example.com" || id.GivenName != "Sofia" || id.FamilyName != "Morales" || id.Subject != "google-sub-123" || id.Nonce != "server-issued-nonce" || id.EmailAuthoritative {
			t.Fatalf("unexpected identity: %+v", id)
		}
	})

	t.Run("rejects wrong audience", func(t *testing.T) {
		c := validClaims()
		c.Audience = jwt.ClaimStrings{"other-client.apps.googleusercontent.com"}
		tok := signTestGoogleJWT(t, priv, kid, c)
		if _, err := verifier.VerifyIDToken(context.Background(), tok); err == nil {
			t.Fatal("expected error for mismatched audience")
		}
	})

	t.Run("rejects wrong issuer", func(t *testing.T) {
		c := validClaims()
		c.Issuer = "https://evil.example.com"
		tok := signTestGoogleJWT(t, priv, kid, c)
		if _, err := verifier.VerifyIDToken(context.Background(), tok); err == nil {
			t.Fatal("expected error for invalid issuer")
		}
	})

	t.Run("rejects expired token", func(t *testing.T) {
		c := validClaims()
		c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-5 * time.Minute))
		tok := signTestGoogleJWT(t, priv, kid, c)
		if _, err := verifier.VerifyIDToken(context.Background(), tok); err == nil {
			t.Fatal("expected error for expired token")
		}
	})

	t.Run("rejects unverified email", func(t *testing.T) {
		c := validClaims()
		c.EmailVerified = false
		tok := signTestGoogleJWT(t, priv, kid, c)
		if _, err := verifier.VerifyIDToken(context.Background(), tok); err == nil {
			t.Fatal("expected error for unverified email")
		}
	})

	t.Run("rejects tampered signature", func(t *testing.T) {
		tok := signTestGoogleJWT(t, priv, kid, validClaims())
		otherPriv, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatalf("generate other key: %v", err)
		}
		parts := strings.Split(tok, ".")
		otherTok := signTestGoogleJWT(t, otherPriv, kid, validClaims())
		otherParts := strings.Split(otherTok, ".")
		tampered := parts[0] + "." + parts[1] + "." + otherParts[2]
		if _, err := verifier.VerifyIDToken(context.Background(), tampered); err == nil {
			t.Fatal("expected error for tampered signature")
		}
	})
}

func TestResolveGoogleNames(t *testing.T) {
	cases := []struct {
		name                string
		given, family       string
		full, email         string
		wantFirst, wantLast string
	}{
		{"given and family", "Ana Maria", "Perez Diaz", "Ana Maria Perez Diaz", "ana@example.com", "Ana Maria", "Perez Diaz"},
		{"full name only", "", "", "Carlos Mendoza", "carlos@example.com", "Carlos", "Mendoza"},
		{"given name with multiple words", "Ana Maria", "", "Ana Maria", "ana@example.com", "Ana Maria", ""},
		{"single name fallback", "", "", "Valeria", "valeria@example.com", "Valeria", ""},
		{"email only fallback", "", "", "", "viajero@example.com", "viajero", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			first, last := resolveGoogleNames(tc.given, tc.family, tc.full, tc.email)
			if first != tc.wantFirst || last != tc.wantLast {
				t.Fatalf("got (%q, %q), want (%q, %q)", first, last, tc.wantFirst, tc.wantLast)
			}
		})
	}
}

func TestGoogleAuthEndpointValidation(t *testing.T) {
	r := chi.NewRouter()
	h := NewHandler(NewService(NewRepository(nil), nil, Dependencies{}))
	r.Route("/api/v1", func(api chi.Router) {
		h.RegisterRoutes(api, auth.NewMiddleware(nil, nil))
	})
	for _, path := range []string{"/api/v1/me/google", "/api/v1/me/google/challenge"} {
		t.Run(path+" requires a OneRoute session", func(t *testing.T) {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("POST", path, nil))
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("expected 401, got %d", w.Code)
			}
		})
	}

	t.Run("empty id_token returns 400", func(t *testing.T) {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/auth/google", strings.NewReader(`{"id_token":"  "}`)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", w.Code)
		}
	})

	t.Run("rejected required terms consent returns 400", func(t *testing.T) {
		body := `{"id_token":"tok","consentimientos":[{"tipo":"terminos_condiciones","version_documento":"1.0","aceptado":false}]}`
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/auth/google", strings.NewReader(body)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", w.Code)
		}
	})
}
