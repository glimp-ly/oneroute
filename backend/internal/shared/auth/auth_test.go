package auth_test

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/realtime"
)

type stubRow struct {
	val bool
	err error
}

func (r stubRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	if len(dest) == 0 {
		return errors.New("stubRow: no scan destinations")
	}
	ptr, ok := dest[0].(*bool)
	if !ok {
		return errors.New("stubRow: expected *bool scan destination")
	}
	*ptr = r.val
	return nil
}

type queryCall struct {
	sql  string
	args []any
}

type stubDBTX struct {
	fn    func(ctx context.Context, sql string, args ...any) pgx.Row
	calls []queryCall
}

func (s *stubDBTX) Exec(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (s *stubDBTX) Query(_ context.Context, _ string, _ ...any) (pgx.Rows, error) {
	return nil, errors.New("stubDBTX.Query not implemented")
}

func (s *stubDBTX) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	s.calls = append(s.calls, queryCall{sql: sql, args: args})
	if s.fn != nil {
		return s.fn(ctx, sql, args...)
	}
	return stubRow{val: true}
}

func newTestManager(t *testing.T, accessTTL, refreshTTL time.Duration) *auth.Manager {
	t.Helper()
	mgr, err := auth.NewManager(
		"test-access-secret-key-at-least-32-chars",
		"test-refresh-secret-key-at-least-32-chars",
		accessTTL,
		refreshTTL,
	)
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}
	return mgr
}

func decodeEnvelope(t *testing.T, rec *httptest.ResponseRecorder) httpx.Envelope {
	t.Helper()
	var env httpx.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode response envelope failed: %v (body=%q)", err, rec.Body.String())
	}
	return env
}

func TestNewManagerValidation(t *testing.T) {
	cases := []struct {
		name          string
		accessSecret  string
		refreshSecret string
		accessTTL     time.Duration
		refreshTTL    time.Duration
		wantErr       bool
	}{
		{
			name:          "valid config",
			accessSecret:  "access-secret",
			refreshSecret: "refresh-secret",
			accessTTL:     15 * time.Minute,
			refreshTTL:    30 * 24 * time.Hour,
			wantErr:       false,
		},
		{
			name:          "empty access secret",
			accessSecret:  "   ",
			refreshSecret: "refresh-secret",
			accessTTL:     15 * time.Minute,
			refreshTTL:    24 * time.Hour,
			wantErr:       true,
		},
		{
			name:          "empty refresh secret",
			accessSecret:  "access-secret",
			refreshSecret: "",
			accessTTL:     15 * time.Minute,
			refreshTTL:    24 * time.Hour,
			wantErr:       true,
		},
		{
			name:          "non-positive access ttl",
			accessSecret:  "access-secret",
			refreshSecret: "refresh-secret",
			accessTTL:     0,
			refreshTTL:    24 * time.Hour,
			wantErr:       true,
		},
		{
			name:          "non-positive refresh ttl",
			accessSecret:  "access-secret",
			refreshSecret: "refresh-secret",
			accessTTL:     15 * time.Minute,
			refreshTTL:    -time.Second,
			wantErr:       true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mgr, err := auth.NewManager(tc.accessSecret, tc.refreshSecret, tc.accessTTL, tc.refreshTTL)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if mgr.AccessTTL() != tc.accessTTL {
				t.Errorf("AccessTTL() = %v, want %v", mgr.AccessTTL(), tc.accessTTL)
			}
			if mgr.RefreshTTL() != tc.refreshTTL {
				t.Errorf("RefreshTTL() = %v, want %v", mgr.RefreshTTL(), tc.refreshTTL)
			}
		})
	}
}

func TestAccessTokenSignAndParse(t *testing.T) {
	mgr := newTestManager(t, 15*time.Minute, 30*24*time.Hour)
	userID := uuid.New()
	sessionID := uuid.New()
	roles := []string{"pasajero", "conductor"}

	t.Run("round trip valid HS256 token", func(t *testing.T) {
		tok, err := mgr.GenerateAccessToken(userID, sessionID, roles, true, false)
		if err != nil {
			t.Fatalf("GenerateAccessToken failed: %v", err)
		}
		// Mutate caller slice to verify defensive copy.
		roles[0] = "admin"

		claims, err := mgr.ParseAccessToken(tok)
		if err != nil {
			t.Fatalf("ParseAccessToken failed: %v", err)
		}
		if claims.UserID != userID {
			t.Errorf("UserID = %s, want %s", claims.UserID, userID)
		}
		if claims.SessionID != sessionID {
			t.Errorf("SessionID = %s, want %s", claims.SessionID, sessionID)
		}
		if !reflect.DeepEqual(claims.Roles, []string{"pasajero", "conductor"}) {
			t.Errorf("Roles = %v, want [pasajero conductor]", claims.Roles)
		}
		if !claims.IdentityVerified {
			t.Errorf("IdentityVerified = false, want true")
		}
		if claims.DriverApproved {
			t.Errorf("DriverApproved = true, want false")
		}
		if claims.ExpiresAt == nil || claims.IssuedAt == nil {
			t.Errorf("expected ExpiresAt and IssuedAt to be populated")
		}
	})

	t.Run("reject nil user or session ID", func(t *testing.T) {
		if _, err := mgr.GenerateAccessToken(uuid.Nil, sessionID, nil, false, false); err == nil {
			t.Errorf("expected error for nil userID")
		}
		if _, err := mgr.GenerateAccessToken(userID, uuid.Nil, nil, false, false); err == nil {
			t.Errorf("expected error for nil sessionID")
		}
	})

	t.Run("expired token returns ErrTokenExpired", func(t *testing.T) {
		past := time.Now().UTC().Add(-5 * time.Minute)
		expiredClaims := auth.Claims{
			UserID:    userID,
			SessionID: sessionID,
			Roles:     []string{"pasajero"},
			RegisteredClaims: jwt.RegisteredClaims{
				IssuedAt:  jwt.NewNumericDate(past.Add(-15 * time.Minute)),
				NotBefore: jwt.NewNumericDate(past.Add(-15 * time.Minute)),
				ExpiresAt: jwt.NewNumericDate(past),
			},
		}
		tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, expiredClaims).SignedString([]byte("test-access-secret-key-at-least-32-chars"))
		if err != nil {
			t.Fatalf("sign expired token failed: %v", err)
		}

		_, err = mgr.ParseAccessToken(tok)
		if !errors.Is(err, auth.ErrTokenExpired) {
			t.Fatalf("err = %v, want ErrTokenExpired", err)
		}
		if errors.Is(err, auth.ErrInvalidToken) {
			t.Fatalf("expired token must not match ErrInvalidToken")
		}
	})

	t.Run("invalid tokens return ErrInvalidToken", func(t *testing.T) {
		validTok, err := mgr.GenerateAccessToken(userID, sessionID, nil, false, false)
		if err != nil {
			t.Fatalf("GenerateAccessToken failed: %v", err)
		}

		otherMgr, _ := auth.NewManager("another-secret-key-completely-different", "refresh-secret", 15*time.Minute, time.Hour)
		wrongSecretTok, _ := otherMgr.GenerateAccessToken(userID, sessionID, nil, false, false)

		algNoneTok, _ := jwt.NewWithClaims(jwt.SigningMethodNone, auth.Claims{
			UserID:    userID,
			SessionID: sessionID,
			RegisteredClaims: jwt.RegisteredClaims{
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
			},
		}).SignedString(jwt.UnsafeAllowNoneSignatureType)

		missingSubTok, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, auth.Claims{
			UserID:    uuid.Nil,
			SessionID: sessionID,
			RegisteredClaims: jwt.RegisteredClaims{
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
			},
		}).SignedString([]byte("test-access-secret-key-at-least-32-chars"))

		tampered := validTok[:len(validTok)-2] + "aa"
		if tampered == validTok {
			tampered = validTok[:len(validTok)-2] + "bb"
		}

		invalidInputs := []struct {
			name  string
			token string
		}{
			{name: "empty", token: ""},
			{name: "malformed", token: "not.a.jwt"},
			{name: "tampered signature", token: tampered},
			{name: "wrong secret", token: wrongSecretTok},
			{name: "alg none rejected", token: algNoneTok},
			{name: "nil user id", token: missingSubTok},
		}

		for _, tc := range invalidInputs {
			t.Run(tc.name, func(t *testing.T) {
				_, err := mgr.ParseAccessToken(tc.token)
				if !errors.Is(err, auth.ErrInvalidToken) {
					t.Fatalf("err = %v, want ErrInvalidToken", err)
				}
			})
		}
	})
}

func TestRefreshTokenGenerationAndHashing(t *testing.T) {
	mgr := newTestManager(t, 15*time.Minute, 30*24*time.Hour)

	raw1, hash1, err := mgr.GenerateRefreshToken()
	if err != nil {
		t.Fatalf("GenerateRefreshToken failed: %v", err)
	}
	raw2, hash2, err := mgr.GenerateRefreshToken()
	if err != nil {
		t.Fatalf("GenerateRefreshToken 2 failed: %v", err)
	}

	if len(raw1) != 64 {
		t.Errorf("len(rawHex) = %d, want 64", len(raw1))
	}
	if _, err := hex.DecodeString(raw1); err != nil {
		t.Errorf("rawHex is not valid hex: %v", err)
	}
	if len(hash1) != 64 {
		t.Errorf("len(sha256Hex) = %d, want 64", len(hash1))
	}
	if got := mgr.HashRefreshToken(raw1); got != hash1 {
		t.Errorf("HashRefreshToken = %q, want %q", got, hash1)
	}
	if raw1 == raw2 || hash1 == hash2 {
		t.Errorf("expected unique random refresh tokens")
	}
}

func TestContextHelpers(t *testing.T) {
	if c, ok := auth.ClaimsFromContext(nil); ok || c != nil {
		t.Errorf("ClaimsFromContext(nil) = (%v, %v), want (nil, false)", c, ok)
	}
	if id, ok := auth.UserIDFromContext(nil); ok || id != uuid.Nil {
		t.Errorf("UserIDFromContext(nil) = (%v, %v), want (Nil, false)", id, ok)
	}

	userID := uuid.New()
	claims := &auth.Claims{UserID: userID, SessionID: uuid.New()}
	ctx := auth.WithClaims(context.Background(), claims)

	got, ok := auth.ClaimsFromContext(ctx)
	if !ok || got == nil || got.UserID != userID {
		t.Fatalf("ClaimsFromContext failed: got=(%v, %v)", got, ok)
	}
	gotID, ok := auth.UserIDFromContext(ctx)
	if !ok || gotID != userID {
		t.Fatalf("UserIDFromContext failed: got=(%v, %v)", gotID, ok)
	}
}

func TestPasswordHashingAndVerification(t *testing.T) {
	plain := "Password123!"
	hash, err := auth.HashPassword(plain)
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}

	cost, err := bcrypt.Cost([]byte(hash))
	if err != nil {
		t.Fatalf("bcrypt.Cost failed: %v", err)
	}
	if cost != auth.DefaultBcryptCost {
		t.Errorf("bcrypt cost = %d, want %d", cost, auth.DefaultBcryptCost)
	}

	if !auth.VerifyPassword(hash, plain) {
		t.Errorf("VerifyPassword returned false for matching password")
	}
	if auth.VerifyPassword(hash, "WrongPass!") {
		t.Errorf("VerifyPassword returned true for wrong password")
	}
	if auth.VerifyPassword("", plain) {
		t.Errorf("VerifyPassword returned true for empty hash")
	}
	if auth.VerifyPassword(hash, "") {
		t.Errorf("VerifyPassword returned true for empty plaintext")
	}
	if _, err := auth.HashPassword(""); err == nil {
		t.Errorf("HashPassword should reject empty password")
	}
}

func TestRequireAuthAndAuthenticateToken(t *testing.T) {
	mgr := newTestManager(t, 15*time.Minute, 30*24*time.Hour)
	userID := uuid.New()
	sessionID := uuid.New()
	validToken, err := mgr.GenerateAccessToken(userID, sessionID, []string{"pasajero"}, true, false)
	if err != nil {
		t.Fatalf("GenerateAccessToken failed: %v", err)
	}

	past := time.Now().UTC().Add(-time.Minute)
	expiredToken, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, auth.Claims{
		UserID:    userID,
		SessionID: sessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(past.Add(-15 * time.Minute)),
			ExpiresAt: jwt.NewNumericDate(past),
		},
	}).SignedString([]byte("test-access-secret-key-at-least-32-chars"))

	cases := []struct {
		name       string
		authHeader string
		dbRow      stubRow
		wantStatus int
		wantCode   string
		wantNext   bool
	}{
		{
			name:       "missing authorization header",
			authHeader: "",
			wantStatus: http.StatusUnauthorized,
			wantCode:   "UNAUTHORIZED",
		},
		{
			name:       "non-bearer scheme",
			authHeader: "Basic abc123",
			wantStatus: http.StatusUnauthorized,
			wantCode:   "UNAUTHORIZED",
		},
		{
			name:       "expired token",
			authHeader: "Bearer " + expiredToken,
			wantStatus: http.StatusUnauthorized,
			wantCode:   "TOKEN_EXPIRED",
		},
		{
			name:       "invalid token",
			authHeader: "Bearer invalid.jwt.token",
			wantStatus: http.StatusUnauthorized,
			wantCode:   "UNAUTHORIZED",
		},
		{
			name:       "revoked or inactive session in db",
			authHeader: "Bearer " + validToken,
			dbRow:      stubRow{val: false},
			wantStatus: http.StatusUnauthorized,
			wantCode:   "UNAUTHORIZED",
		},
		{
			name:       "db query error returns 500",
			authHeader: "Bearer " + validToken,
			dbRow:      stubRow{err: errors.New("connection refused")},
			wantStatus: http.StatusInternalServerError,
			wantCode:   "INTERNAL_ERROR",
		},
		{
			name:       "valid token and active session passes",
			authHeader: "bearer " + validToken,
			dbRow:      stubRow{val: true},
			wantStatus: http.StatusOK,
			wantNext:   true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &stubDBTX{
				fn: func(_ context.Context, _ string, _ ...any) pgx.Row {
					return tc.dbRow
				},
			}
			mw := auth.NewMiddleware(mgr, store)

			nextCalled := false
			handler := mw.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				gotID, ok := auth.UserIDFromContext(r.Context())
				if !ok || gotID != userID {
					t.Errorf("UserIDFromContext = (%s, %v), want %s", gotID, ok, userID)
				}
				httpx.WriteJSON(w, http.StatusOK, map[string]string{"ok": "true"}, nil)
			}))

			req := httptest.NewRequest(http.MethodGet, "/api/v1/protected", nil)
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if nextCalled != tc.wantNext {
				t.Errorf("nextCalled = %v, want %v", nextCalled, tc.wantNext)
			}
			if tc.wantCode != "" {
				env := decodeEnvelope(t, rec)
				if env.Error == nil || env.Error.Code != tc.wantCode {
					t.Errorf("error code = %+v, want %q", env.Error, tc.wantCode)
				}
			}
		})
	}

	t.Run("AuthenticateToken satisfies realtime.TokenValidator", func(t *testing.T) {
		store := &stubDBTX{
			fn: func(_ context.Context, _ string, _ ...any) pgx.Row {
				return stubRow{val: true}
			},
		}
		mw := auth.NewMiddleware(mgr, store)

		var validator realtime.TokenValidator = mw.AuthenticateToken
		gotID, err := validator(context.Background(), validToken)
		if err != nil {
			t.Fatalf("validator returned unexpected error: %v", err)
		}
		if gotID != userID {
			t.Errorf("gotID = %s, want %s", gotID, userID)
		}

		if _, err := validator(context.Background(), expiredToken); !errors.Is(err, auth.ErrTokenExpired) {
			t.Errorf("expected ErrTokenExpired or wrapped AppError, got %v", err)
		}
	})
}

func TestAuthorizationMiddlewares(t *testing.T) {
	mgr := newTestManager(t, 15*time.Minute, 30*24*time.Hour)
	userID := uuid.New()
	claimsCtx := auth.WithClaims(context.Background(), &auth.Claims{
		UserID:    userID,
		SessionID: uuid.New(),
		Roles:     []string{"pasajero"},
	})

	t.Run("RequireRoles", func(t *testing.T) {
		cases := []struct {
			name       string
			ctx        context.Context
			roles      []string
			dbRow      stubRow
			wantStatus int
			wantCode   string
		}{
			{
				name:       "missing context claims",
				ctx:        context.Background(),
				roles:      []string{"admin"},
				wantStatus: http.StatusUnauthorized,
				wantCode:   "UNAUTHORIZED",
			},
			{
				name:       "empty roles fail closed",
				ctx:        claimsCtx,
				roles:      nil,
				wantStatus: http.StatusForbidden,
				wantCode:   "FORBIDDEN",
			},
			{
				name:       "user lacks required role",
				ctx:        claimsCtx,
				roles:      []string{"admin", "moderador"},
				dbRow:      stubRow{val: false},
				wantStatus: http.StatusForbidden,
				wantCode:   "FORBIDDEN",
			},
			{
				name:       "db failure returns 500",
				ctx:        claimsCtx,
				roles:      []string{"admin"},
				dbRow:      stubRow{err: errors.New("db down")},
				wantStatus: http.StatusInternalServerError,
				wantCode:   "INTERNAL_ERROR",
			},
			{
				name:       "user has matching active role",
				ctx:        claimsCtx,
				roles:      []string{"soporte", "admin"},
				dbRow:      stubRow{val: true},
				wantStatus: http.StatusOK,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				store := &stubDBTX{fn: func(_ context.Context, _ string, _ ...any) pgx.Row { return tc.dbRow }}
				mw := auth.NewMiddleware(mgr, store)
				h := mw.RequireRoles(tc.roles...)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					httpx.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true}, nil)
				}))

				req := httptest.NewRequest(http.MethodGet, "/admin", nil).WithContext(tc.ctx)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)

				if rec.Code != tc.wantStatus {
					t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
				}
				if tc.wantCode != "" {
					env := decodeEnvelope(t, rec)
					if env.Error == nil || env.Error.Code != tc.wantCode {
						t.Errorf("error code = %+v, want %q", env.Error, tc.wantCode)
					}
				}
			})
		}
	})

	t.Run("RequireVerifiedIdentity", func(t *testing.T) {
		cases := []struct {
			name       string
			ctx        context.Context
			dbRow      stubRow
			wantStatus int
			wantCode   string
		}{
			{
				name:       "missing claims",
				ctx:        context.Background(),
				wantStatus: http.StatusUnauthorized,
				wantCode:   "UNAUTHORIZED",
			},
			{
				name:       "identity not verified",
				ctx:        claimsCtx,
				dbRow:      stubRow{val: false},
				wantStatus: http.StatusForbidden,
				wantCode:   "IDENTITY_NOT_VERIFIED",
			},
			{
				name:       "db error",
				ctx:        claimsCtx,
				dbRow:      stubRow{err: errors.New("timeout")},
				wantStatus: http.StatusInternalServerError,
				wantCode:   "INTERNAL_ERROR",
			},
			{
				name:       "identity verified",
				ctx:        claimsCtx,
				dbRow:      stubRow{val: true},
				wantStatus: http.StatusOK,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				store := &stubDBTX{fn: func(_ context.Context, _ string, _ ...any) pgx.Row { return tc.dbRow }}
				mw := auth.NewMiddleware(mgr, store)
				h := mw.RequireVerifiedIdentity(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					httpx.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true}, nil)
				}))

				req := httptest.NewRequest(http.MethodPost, "/bookings", nil).WithContext(tc.ctx)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)

				if rec.Code != tc.wantStatus {
					t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
				}
				if tc.wantCode != "" {
					env := decodeEnvelope(t, rec)
					if env.Error == nil || env.Error.Code != tc.wantCode {
						t.Errorf("error code = %+v, want %q", env.Error, tc.wantCode)
					}
				}
			})
		}
	})

	t.Run("RequireApprovedDriver", func(t *testing.T) {
		cases := []struct {
			name       string
			ctx        context.Context
			dbRow      stubRow
			wantStatus int
			wantCode   string
		}{
			{
				name:       "missing claims",
				ctx:        context.Background(),
				wantStatus: http.StatusUnauthorized,
				wantCode:   "UNAUTHORIZED",
			},
			{
				name:       "driver not approved",
				ctx:        claimsCtx,
				dbRow:      stubRow{val: false},
				wantStatus: http.StatusForbidden,
				wantCode:   "DRIVER_NOT_APPROVED",
			},
			{
				name:       "db error",
				ctx:        claimsCtx,
				dbRow:      stubRow{err: errors.New("timeout")},
				wantStatus: http.StatusInternalServerError,
				wantCode:   "INTERNAL_ERROR",
			},
			{
				name:       "driver approved",
				ctx:        claimsCtx,
				dbRow:      stubRow{val: true},
				wantStatus: http.StatusOK,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				store := &stubDBTX{fn: func(_ context.Context, _ string, _ ...any) pgx.Row { return tc.dbRow }}
				mw := auth.NewMiddleware(mgr, store)
				h := mw.RequireApprovedDriver(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					httpx.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true}, nil)
				}))

				req := httptest.NewRequest(http.MethodPost, "/trips", nil).WithContext(tc.ctx)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)

				if rec.Code != tc.wantStatus {
					t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
				}
				if tc.wantCode != "" {
					env := decodeEnvelope(t, rec)
					if env.Error == nil || env.Error.Code != tc.wantCode {
						t.Errorf("error code = %+v, want %q", env.Error, tc.wantCode)
					}
				}
			})
		}
	})

	t.Run("CheckActiveRestrictions", func(t *testing.T) {
		cases := []struct {
			name       string
			ctx        context.Context
			scopes     []string
			dbRow      stubRow
			wantStatus int
			wantCode   string
			wantScopes []string
		}{
			{
				name:       "missing claims",
				ctx:        context.Background(),
				scopes:     []string{"pasajero"},
				wantStatus: http.StatusUnauthorized,
				wantCode:   "UNAUTHORIZED",
			},
			{
				name:       "restricted returns 403 USER_RESTRICTED and includes total automatically",
				ctx:        claimsCtx,
				scopes:     []string{"pasajero"},
				dbRow:      stubRow{val: true},
				wantStatus: http.StatusForbidden,
				wantCode:   "USER_RESTRICTED",
				wantScopes: []string{"pasajero", "total"},
			},
			{
				name:       "no scopes still checks total",
				ctx:        claimsCtx,
				scopes:     nil,
				dbRow:      stubRow{val: false},
				wantStatus: http.StatusOK,
				wantScopes: []string{"total"},
			},
			{
				name:       "db error",
				ctx:        claimsCtx,
				scopes:     []string{"conductor"},
				dbRow:      stubRow{err: errors.New("db error")},
				wantStatus: http.StatusInternalServerError,
				wantCode:   "INTERNAL_ERROR",
				wantScopes: []string{"conductor", "total"},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				store := &stubDBTX{fn: func(_ context.Context, _ string, _ ...any) pgx.Row { return tc.dbRow }}
				mw := auth.NewMiddleware(mgr, store)
				h := mw.CheckActiveRestrictions(tc.scopes...)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					httpx.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true}, nil)
				}))

				req := httptest.NewRequest(http.MethodPost, "/action", nil).WithContext(tc.ctx)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)

				if rec.Code != tc.wantStatus {
					t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
				}
				if tc.wantCode != "" {
					env := decodeEnvelope(t, rec)
					if env.Error == nil || env.Error.Code != tc.wantCode {
						t.Errorf("error code = %+v, want %q", env.Error, tc.wantCode)
					}
				}
				if tc.wantScopes != nil {
					if len(store.calls) != 1 || len(store.calls[0].args) != 2 {
						t.Fatalf("expected 1 query call with 2 args, got %+v", store.calls)
					}
					if !strings.Contains(store.calls[0].sql, "restriccion_preventiva") {
						t.Errorf("expected query against restriccion_preventiva, got %q", store.calls[0].sql)
					}
					gotScopes, ok := store.calls[0].args[1].([]string)
					if !ok {
						t.Fatalf("expected []string arg[1], got %T", store.calls[0].args[1])
					}
					for _, wantScope := range tc.wantScopes {
						if !slices.Contains(gotScopes, wantScope) {
							t.Errorf("scopes %v missing %q", gotScopes, wantScope)
						}
					}
				}
			})
		}
	})
}

type snapshotStubStore struct {
	stubDBTX
	mu           sync.Mutex
	snapshotCalls int
	fn           func(ctx context.Context, userID, sessionID uuid.UUID) (auth.AuthSnapshot, error)
}

func (s *snapshotStubStore) LoadAuthSnapshot(ctx context.Context, userID, sessionID uuid.UUID) (auth.AuthSnapshot, error) {
	s.mu.Lock()
	s.snapshotCalls++
	s.mu.Unlock()
	if s.fn != nil {
		return s.fn(ctx, userID, sessionID)
	}
	return auth.AuthSnapshot{SessionActive: true}, nil
}

func (s *snapshotStubStore) callsCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotCalls
}

func TestMiddlewareAuthSnapshotCacheAndGuards(t *testing.T) {
	mgr := newTestManager(t, 15*time.Minute, 30*24*time.Hour)
	userID := uuid.New()
	sessionID := uuid.New()
	tok, err := mgr.GenerateAccessToken(userID, sessionID, []string{"conductor"}, true, true)
	if err != nil {
		t.Fatalf("GenerateAccessToken: %v", err)
	}

	t.Run("snapshot hit eliminates extra queries in chained guards and across requests", func(t *testing.T) {
		store := &snapshotStubStore{
			fn: func(_ context.Context, uid, sid uuid.UUID) (auth.AuthSnapshot, error) {
				if uid != userID || sid != sessionID {
					t.Errorf("unexpected ids (%s, %s)", uid, sid)
				}
				return auth.AuthSnapshot{
					SessionActive:     true,
					IdentityVerified:  true,
					DriverApproved:    true,
					Roles:             []string{"pasajero", "conductor"},
					RestrictionScopes: nil,
				}, nil
			},
		}
		mw := auth.NewMiddleware(mgr, store)
		chained := mw.RequireAuth(
			mw.RequireRoles("conductor")(
				mw.RequireVerifiedIdentity(
					mw.RequireApprovedDriver(
						mw.CheckActiveRestrictions("conductor")(
							http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
								if _, ok := auth.AuthSnapshotFromContext(r.Context()); !ok {
									t.Errorf("expected AuthSnapshot in request context")
								}
								httpx.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true}, nil)
							}),
						),
					),
				),
			),
		)

		for i := range 2 {
			req := httptest.NewRequest(http.MethodPost, "/trips", nil)
			req.Header.Set("Authorization", "Bearer "+tok)
			rec := httptest.NewRecorder()
			chained.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("request %d status = %d, want 200 (body=%s)", i+1, rec.Code, rec.Body.String())
			}
		}

		if got := store.callsCount(); got != 1 {
			t.Errorf("snapshotCalls = %d, want 1 (second request must hit cache)", got)
		}
		if len(store.calls) != 0 {
			t.Errorf("expected 0 fallback QueryRow calls, got %d", len(store.calls))
		}
	})

	t.Run("snapshot enforces negative guard states with zero extra queries", func(t *testing.T) {
		cases := []struct {
			name       string
			snap       auth.AuthSnapshot
			wrap       func(*auth.Middleware, http.Handler) http.Handler
			wantStatus int
			wantCode   string
		}{
			{
				name: "missing role",
				snap: auth.AuthSnapshot{SessionActive: true, Roles: []string{"pasajero"}},
				wrap: func(mw *auth.Middleware, h http.Handler) http.Handler {
					return mw.RequireAuth(mw.RequireRoles("admin")(h))
				},
				wantStatus: http.StatusForbidden,
				wantCode:   "FORBIDDEN",
			},
			{
				name: "identity not verified",
				snap: auth.AuthSnapshot{SessionActive: true, IdentityVerified: false},
				wrap: func(mw *auth.Middleware, h http.Handler) http.Handler {
					return mw.RequireAuth(mw.RequireVerifiedIdentity(h))
				},
				wantStatus: http.StatusForbidden,
				wantCode:   "IDENTITY_NOT_VERIFIED",
			},
			{
				name: "driver not approved",
				snap: auth.AuthSnapshot{SessionActive: true, DriverApproved: false},
				wrap: func(mw *auth.Middleware, h http.Handler) http.Handler {
					return mw.RequireAuth(mw.RequireApprovedDriver(h))
				},
				wantStatus: http.StatusForbidden,
				wantCode:   "DRIVER_NOT_APPROVED",
			},
			{
				name: "total restriction blocks scope check",
				snap: auth.AuthSnapshot{SessionActive: true, RestrictionScopes: []string{"total"}},
				wrap: func(mw *auth.Middleware, h http.Handler) http.Handler {
					return mw.RequireAuth(mw.CheckActiveRestrictions("pasajero")(h))
				},
				wantStatus: http.StatusForbidden,
				wantCode:   "USER_RESTRICTED",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				store := &snapshotStubStore{
					fn: func(context.Context, uuid.UUID, uuid.UUID) (auth.AuthSnapshot, error) {
						return tc.snap, nil
					},
				}
				mw := auth.NewMiddleware(mgr, store)
				handler := tc.wrap(mw, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					t.Fatal("next handler should not be called")
				}))

				req := httptest.NewRequest(http.MethodGet, "/test", nil)
				req.Header.Set("Authorization", "Bearer "+tok)
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)

				if rec.Code != tc.wantStatus {
					t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
				}
				env := decodeEnvelope(t, rec)
				if env.Error == nil || env.Error.Code != tc.wantCode {
					t.Errorf("error = %+v, want %q", env.Error, tc.wantCode)
				}
				if len(store.calls) != 0 {
					t.Errorf("expected 0 fallback QueryRow calls, got %d", len(store.calls))
				}
			})
		}
	})

	t.Run("inactive session is not cached", func(t *testing.T) {
		store := &snapshotStubStore{
			fn: func(context.Context, uuid.UUID, uuid.UUID) (auth.AuthSnapshot, error) {
				return auth.AuthSnapshot{SessionActive: false}, nil
			},
		}
		mw := auth.NewMiddleware(mgr, store)
		for range 2 {
			_, err := mw.AuthenticateToken(context.Background(), tok)
			if err == nil {
				t.Fatal("expected error for inactive session")
			}
		}
		if got := store.callsCount(); got != 2 {
			t.Errorf("snapshotCalls = %d, want 2 (inactive session must not be cached)", got)
		}
	})
}

func TestMiddlewareSnapshotTTLExpirationAndInvalidation(t *testing.T) {
	mgr := newTestManager(t, 15*time.Minute, 30*24*time.Hour)
	baseTime := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

	t.Run("TTL expiration triggers reload after 15 seconds", func(t *testing.T) {
		var offsetNanos atomic.Int64
		store := &snapshotStubStore{
			fn: func(context.Context, uuid.UUID, uuid.UUID) (auth.AuthSnapshot, error) {
				return auth.AuthSnapshot{SessionActive: true, Roles: []string{"pasajero"}}, nil
			},
		}
		mw := auth.NewMiddleware(mgr, store).WithClock(func() time.Time {
			return baseTime.Add(time.Duration(offsetNanos.Load()))
		})

		uid := uuid.New()
		sid := uuid.New()
		tok, _ := mgr.GenerateAccessToken(uid, sid, []string{"pasajero"}, false, false)

		if _, err := mw.AuthenticateToken(context.Background(), tok); err != nil {
			t.Fatalf("first auth failed: %v", err)
		}
		offsetNanos.Store(int64(14 * time.Second))
		if _, err := mw.AuthenticateToken(context.Background(), tok); err != nil {
			t.Fatalf("cached auth failed: %v", err)
		}
		if got := store.callsCount(); got != 1 {
			t.Fatalf("calls at +14s = %d, want 1", got)
		}

		offsetNanos.Store(int64(15 * time.Second))
		if _, err := mw.AuthenticateToken(context.Background(), tok); err != nil {
			t.Fatalf("post-expiry auth failed: %v", err)
		}
		if got := store.callsCount(); got != 2 {
			t.Fatalf("calls at +15s = %d, want 2", got)
		}
	})

	t.Run("InvalidateSession and InvalidateUser evict targeted snapshots", func(t *testing.T) {
		store := &snapshotStubStore{
			fn: func(context.Context, uuid.UUID, uuid.UUID) (auth.AuthSnapshot, error) {
				return auth.AuthSnapshot{SessionActive: true}, nil
			},
		}
		mw := auth.NewMiddleware(mgr, store)

		userA := uuid.New()
		userASess1 := uuid.New()
		userASess2 := uuid.New()
		userB := uuid.New()
		userBSess := uuid.New()

		tokA1, _ := mgr.GenerateAccessToken(userA, userASess1, nil, false, false)
		tokA2, _ := mgr.GenerateAccessToken(userA, userASess2, nil, false, false)
		tokB, _ := mgr.GenerateAccessToken(userB, userBSess, nil, false, false)

		for _, tok := range []string{tokA1, tokA2, tokB} {
			if _, err := mw.AuthenticateToken(context.Background(), tok); err != nil {
				t.Fatalf("AuthenticateToken: %v", err)
			}
		}
		if got := store.callsCount(); got != 3 {
			t.Fatalf("initial calls = %d, want 3", got)
		}

		mw.InvalidateSession(userASess1)
		if _, err := mw.AuthenticateToken(context.Background(), tokA2); err != nil {
			t.Fatalf("AuthenticateToken tokA2: %v", err)
		}
		if got := store.callsCount(); got != 3 {
			t.Fatalf("calls after tokA2 = %d, want 3 (session 2 stays cached)", got)
		}
		if _, err := mw.AuthenticateToken(context.Background(), tokA1); err != nil {
			t.Fatalf("AuthenticateToken tokA1: %v", err)
		}
		if got := store.callsCount(); got != 4 {
			t.Fatalf("calls after invalidated tokA1 = %d, want 4", got)
		}

		mw.InvalidateUser(userA)
		if _, err := mw.AuthenticateToken(context.Background(), tokB); err != nil {
			t.Fatalf("AuthenticateToken tokB: %v", err)
		}
		if got := store.callsCount(); got != 4 {
			t.Fatalf("calls after tokB = %d, want 4 (other user stays cached)", got)
		}
		if _, err := mw.AuthenticateToken(context.Background(), tokA1); err != nil {
			t.Fatalf("AuthenticateToken tokA1 after user invalidation: %v", err)
		}
		if _, err := mw.AuthenticateToken(context.Background(), tokA2); err != nil {
			t.Fatalf("AuthenticateToken tokA2 after user invalidation: %v", err)
		}
		if got := store.callsCount(); got != 6 {
			t.Fatalf("calls after userA sessions re-authenticated = %d, want 6", got)
		}
	})

	t.Run("capacity eviction and concurrent access stay race-free", func(t *testing.T) {
		store := &snapshotStubStore{
			fn: func(context.Context, uuid.UUID, uuid.UUID) (auth.AuthSnapshot, error) {
				return auth.AuthSnapshot{SessionActive: true, Roles: []string{"pasajero"}}, nil
			},
		}
		mw := auth.NewMiddleware(mgr, store)

		// Fill beyond maxSnapshotEntries (2048) to exercise eviction path.
		for i := range 2060 {
			uid := uuid.New()
			sid := uuid.New()
			tok, _ := mgr.GenerateAccessToken(uid, sid, []string{"pasajero"}, false, false)
			if _, err := mw.AuthenticateToken(context.Background(), tok); err != nil {
				t.Fatalf("insert %d failed: %v", i, err)
			}
		}

		uid := uuid.New()
		sid := uuid.New()
		tok, _ := mgr.GenerateAccessToken(uid, sid, []string{"pasajero"}, false, false)

		var wg sync.WaitGroup
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for range 10 {
					_, _ = mw.AuthenticateToken(context.Background(), tok)
					mw.InvalidateSession(sid)
					mw.InvalidateUser(uid)
				}
			}()
		}
		wg.Wait()
	})
}
