package authidentity

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func encodeJWK(kid string, pub *rsa.PublicKey) map[string]string {
	nEnc := base64.RawURLEncoding.EncodeToString(pub.N.Bytes())
	eEnc := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes())
	return map[string]string{
		"kid": kid,
		"kty": "RSA",
		"use": "sig",
		"alg": "RS256",
		"n":   nEnc,
		"e":   eEnc,
	}
}

func testGoogleClaims(aud string) googleClaims {
	now := time.Now()
	return googleClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "google-sub-sf",
			Issuer:    "https://accounts.google.com",
			Audience:  jwt.ClaimStrings{aud},
			ExpiresAt: jwt.NewNumericDate(now.Add(15 * time.Minute)),
			IssuedAt:  jwt.NewNumericDate(now.Add(-1 * time.Minute)),
		},
		Email:         "viajero@gmail.com",
		EmailVerified: true,
		GivenName:     "Lucia",
		FamilyName:    "Vargas",
	}
}

func TestGoogleJWKSConcurrentSingleflightCoalescesRequests(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	const kid = "kid-concurrent-1"
	const aud = "client-concurrent.apps.googleusercontent.com"

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(25 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]string{encodeJWK(kid, &priv.PublicKey)},
		})
	}))
	t.Cleanup(srv.Close)

	var clockMu sync.Mutex
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	verifier := NewGoogleJWKSIDTokenVerifierWithURL([]string{aud}, srv.URL, srv.Client())
	verifier.setNowFn(func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	})

	tok := signTestGoogleJWT(t, priv, kid, testGoogleClaims(aud))

	runBurst := func() {
		const workers = 10
		var wg sync.WaitGroup
		start := make(chan struct{})
		errs := make(chan error, workers)
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, verifyErr := verifier.VerifyIDToken(context.Background(), tok)
				errs <- verifyErr
			}()
		}
		close(start)
		wg.Wait()
		close(errs)
		for verifyErr := range errs {
			if verifyErr != nil {
				t.Fatalf("VerifyIDToken failed: %v", verifyErr)
			}
		}
	}

	// Empty cache: 10 concurrent verifications must issue exactly 1 HTTP request.
	runBurst()
	if got := hits.Load(); got != 1 {
		t.Fatalf("HTTP hits after empty-cache burst = %d, want 1", got)
	}

	// Expired cache: advancing past TTL and firing 10 concurrent verifications must issue 1 more HTTP request.
	clockMu.Lock()
	now = now.Add(2 * time.Hour)
	clockMu.Unlock()

	runBurst()
	if got := hits.Load(); got != 2 {
		t.Fatalf("HTTP hits after expired-cache burst = %d, want 2", got)
	}
}

func TestGoogleJWKSUnknownKidRespectsRefreshCooldown(t *testing.T) {
	priv1, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key 1: %v", err)
	}
	priv2, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key 2: %v", err)
	}
	const kid1 = "kid-1"
	const kid2 = "kid-2"
	const aud = "client-cooldown.apps.googleusercontent.com"

	var hits atomic.Int32
	var mu sync.Mutex
	activeKeys := []map[string]string{encodeJWK(kid1, &priv1.PublicKey)}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		mu.Lock()
		keysCopy := append([]map[string]string(nil), activeKeys...)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": keysCopy})
	}))
	t.Cleanup(srv.Close)

	var clockMu sync.Mutex
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	verifier := NewGoogleJWKSIDTokenVerifierWithURL([]string{aud}, srv.URL, srv.Client())
	verifier.setRefreshCooldown(30 * time.Second)
	verifier.setNowFn(func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	})

	// Prime cache with kid1.
	tok1 := signTestGoogleJWT(t, priv1, kid1, testGoogleClaims(aud))
	if _, err := verifier.VerifyIDToken(context.Background(), tok1); err != nil {
		t.Fatalf("initial VerifyIDToken failed: %v", err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("initial HTTP hits = %d, want 1", got)
	}

	// Simulate key rotation on server, then hit verifier with unknown kid2 inside cooldown.
	mu.Lock()
	activeKeys = append(activeKeys, encodeJWK(kid2, &priv2.PublicKey))
	mu.Unlock()

	tokUnknown := signTestGoogleJWT(t, priv2, "kid-unknown", testGoogleClaims(aud))
	for i := 0; i < 5; i++ {
		if _, err := verifier.VerifyIDToken(context.Background(), tokUnknown); err == nil {
			t.Fatalf("attempt %d: expected error for unknown kid", i)
		}
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("HTTP hits during cooldown = %d, want 1 (no extra fetches)", got)
	}

	// Still within cooldown (t + 29s): unknown kid must not trigger HTTP refresh.
	clockMu.Lock()
	now = now.Add(29 * time.Second)
	clockMu.Unlock()
	if _, err := verifier.VerifyIDToken(context.Background(), tokUnknown); err == nil {
		t.Fatal("expected error for unknown kid at t+29s")
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("HTTP hits at t+29s = %d, want 1", got)
	}

	// Past cooldown (t + 30s): token with newly rotated kid2 triggers refresh and succeeds.
	clockMu.Lock()
	now = now.Add(1 * time.Second)
	clockMu.Unlock()

	tok2 := signTestGoogleJWT(t, priv2, kid2, testGoogleClaims(aud))
	if _, err := verifier.VerifyIDToken(context.Background(), tok2); err != nil {
		t.Fatalf("VerifyIDToken after cooldown failed: %v", err)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("HTTP hits after cooldown = %d, want 2", got)
	}
}
