package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/config"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/realtime"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
)

type healthResponseEnvelope struct {
	Success bool             `json:"success"`
	Data    map[string]any   `json:"data"`
	Error   *httpx.ErrorBody `json:"error"`
}

type noopAuthDB struct{}

func (noopAuthDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (noopAuthDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("not implemented")
}

func (noopAuthDB) QueryRow(context.Context, string, ...any) pgx.Row {
	return failingRow{err: pgx.ErrNoRows}
}

type failingRow struct {
	err error
}

func (r failingRow) Scan(...any) error {
	return r.err
}

func newTestConfig() *config.Config {
	return &config.Config{
		App: config.AppConfig{
			Env:                "development",
			Port:               8080,
			Timezone:           "America/Lima",
			CORSAllowedOrigins: []string{"http://localhost:3000"},
		},
	}
}

func newTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

type storageHealthSpy struct {
	storage.StorageProvider
	check func(context.Context) error
}

func (s storageHealthSpy) HealthCheck(ctx context.Context) error {
	return s.check(ctx)
}

func TestLivez_DoesNotCheckDependencies(t *testing.T) {
	router := NewRouter(AppDependencies{
		Logger: newTestLogger(),
		DBHealthCheck: func(context.Context) (string, error) {
			t.Fatal("GET /livez must not check the database")
			return "", nil
		},
		Storage: storageHealthSpy{check: func(context.Context) error {
			t.Fatal("GET /livez must not check object storage")
			return nil
		}},
	})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/livez", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var env healthResponseEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if !env.Success || len(env.Data) != 1 || env.Data["status"] != "ok" {
		t.Errorf("response = %+v, want success with only the liveness status", env)
	}
}

func TestHealthz_Healthy(t *testing.T) {
	mockStore := storage.NewMockStorage()
	deps := AppDependencies{
		Config:  newTestConfig(),
		Logger:  newTestLogger(),
		Storage: mockStore,
		DBHealthCheck: func(context.Context) (string, error) {
			return "3.4 USE_GEOS=1 USE_PROJ=1", nil
		},
	}

	router := NewRouter(deps)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set(httpx.RequestIDHeader, "req-health-123")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if got := rec.Header().Get(httpx.RequestIDHeader); got != "req-health-123" {
		t.Errorf("%s = %q, want %q", httpx.RequestIDHeader, got, "req-health-123")
	}

	var env healthResponseEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if !env.Success {
		t.Fatalf("expected success=true, got false (error=%+v)", env.Error)
	}
	if env.Data["status"] != "ok" {
		t.Errorf("data.status = %v, want ok", env.Data["status"])
	}
	if env.Data["postgis"] != "3.4 USE_GEOS=1 USE_PROJ=1" {
		t.Errorf("data.postgis = %v, want PostGIS version string", env.Data["postgis"])
	}
	if env.Data["storage"] != "ok" {
		t.Errorf("data.storage = %v, want ok", env.Data["storage"])
	}
	if env.Data["timezone"] != "America/Lima" {
		t.Errorf("data.timezone = %v, want America/Lima", env.Data["timezone"])
	}
}

func TestHealthz_Unhealthy(t *testing.T) {
	cases := []struct {
		name        string
		dbErr       error
		storageErr  error
		wantPostGIS string
		wantStorage string
		wantDetails string
	}{
		{
			name:        "database check fails",
			dbErr:       errors.New("postgres unreachable"),
			wantPostGIS: "error",
			wantStorage: "ok",
			wantDetails: "db: check failed",
		},
		{
			name:        "storage check fails",
			storageErr:  errors.New("s3 storage unreachable"),
			wantPostGIS: "3.4",
			wantStorage: "error",
			wantDetails: "storage: check failed",
		},
		{
			name:        "both checks fail",
			dbErr:       errors.New("internal database failure"),
			storageErr:  errors.New("internal object storage failure"),
			wantPostGIS: "error",
			wantStorage: "error",
			wantDetails: "db: check failed; storage: check failed",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mockStore := storage.NewMockStorage()
			mockStore.SetHealthError(tc.storageErr)

			deps := AppDependencies{
				Config:  newTestConfig(),
				Logger:  newTestLogger(),
				Storage: mockStore,
				DBHealthCheck: func(context.Context) (string, error) {
					if tc.dbErr != nil {
						return "", tc.dbErr
					}
					return "3.4", nil
				},
			}

			router := NewRouter(deps)
			req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
			}

			var env healthResponseEnvelope
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("unmarshal response: %v", err)
			}
			if env.Data["status"] != "unhealthy" {
				t.Errorf("data.status = %v, want unhealthy", env.Data["status"])
			}
			if env.Data["postgis"] != tc.wantPostGIS {
				t.Errorf("data.postgis = %v, want %s", env.Data["postgis"], tc.wantPostGIS)
			}
			if env.Data["storage"] != tc.wantStorage {
				t.Errorf("data.storage = %v, want %s", env.Data["storage"], tc.wantStorage)
			}
			if env.Data["details"] != tc.wantDetails {
				t.Error("data.details must identify failing dependencies without exposing underlying errors")
			}
		})
	}
}

func TestCORSAndWebSocketAuthWiring(t *testing.T) {
	mgr, err := auth.NewManager(
		"test_access_secret_32_characters!!",
		"test_refresh_secret_32_characters!",
		15*time.Minute,
		24*time.Hour,
	)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	hub := realtime.NewHub(newTestLogger())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go hub.Run(ctx)

	deps := AppDependencies{
		Config:         newTestConfig(),
		Logger:         newTestLogger(),
		Storage:        storage.NewMockStorage(),
		Hub:            hub,
		AuthManager:    mgr,
		AuthMiddleware: auth.NewMiddleware(mgr, noopAuthDB{}),
		DBHealthCheck: func(context.Context) (string, error) {
			return "3.4", nil
		},
	}

	router := NewRouter(deps)

	// Verify CORS preflight headers.
	preReq := httptest.NewRequest(http.MethodOptions, "/healthz", nil)
	preReq.Header.Set("Origin", "http://localhost:3000")
	preReq.Header.Set("Access-Control-Request-Method", http.MethodGet)
	preRec := httptest.NewRecorder()
	router.ServeHTTP(preRec, preReq)

	if got := preRec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Errorf("Access-Control-Allow-Origin = %q, want http://localhost:3000", got)
	}

	// Verify WebSocket rejects unauthenticated connections with 401.
	srv := httptest.NewServer(router)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/ws"
	conn, resp, dialErr := websocket.DefaultDialer.Dial(wsURL, nil)
	if conn != nil {
		_ = conn.Close()
	}
	if dialErr == nil {
		t.Fatal("expected unauthenticated websocket dial to fail")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("ws unauthenticated status = %d, want %d", status, http.StatusUnauthorized)
	}

	// Verify defaultRoomAuthorizer enforces user room isolation.
	authorizer := defaultRoomAuthorizer(nil)
	selfID := uuid.New()
	otherID := uuid.New()

	if err := authorizer(context.Background(), selfID, realtime.UserRoom(selfID)); err != nil {
		t.Errorf("self user room should be allowed, got: %v", err)
	}
	if err := authorizer(context.Background(), selfID, realtime.UserRoom(otherID)); err == nil {
		t.Error("other user room should be rejected")
	}
	if err := authorizer(context.Background(), selfID, "invalid-room"); err == nil {
		t.Error("invalid room format should be rejected")
	}
}

func TestIdentityModuleMounted(t *testing.T) {
	server := httptest.NewServer(NewRouter(AppDependencies{Logger: newTestLogger(), AuthMiddleware: auth.NewMiddleware(nil, nil)}))
	defer server.Close()
	resp, err := server.Client().Get(server.URL + "/api/v1/me")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body struct {
		Error *httpx.ErrorBody `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || resp.StatusCode != http.StatusUnauthorized || body.Error == nil || body.Error.Code != "UNAUTHORIZED" {
		t.Fatal("La ruta /api/v1/me debe exigir sesion.")
	}
}

func TestSearchBookingsAndRoutesTripsCoexistWithoutRouteCollision(t *testing.T) {
	router := NewRouter(AppDependencies{
		Logger:         newTestLogger(),
		AuthMiddleware: auth.NewMiddleware(nil, nil),
	})

	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/trips/search"},
		{http.MethodGet, "/api/v1/trips/11111111-1111-1111-1111-111111111111"},
		{http.MethodPost, "/api/v1/trips/11111111-1111-1111-1111-111111111111/quote"},
		{http.MethodPost, "/api/v1/trips/11111111-1111-1111-1111-111111111111/requests"},
		{http.MethodDelete, "/api/v1/requests/11111111-1111-1111-1111-111111111111"},
		{http.MethodPost, "/api/v1/reservations/11111111-1111-1111-1111-111111111111/confirm"},
		{http.MethodGet, "/api/v1/reservations/mine"},
		{http.MethodGet, "/api/v1/trips/mine/driver"},
		{http.MethodPost, "/api/v1/requests/11111111-1111-1111-1111-111111111111/accept"},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code == http.StatusNotFound || rec.Code == http.StatusMethodNotAllowed {
			t.Errorf("%s %s devolvio %d (colision de rutas)", tc.method, tc.path, rec.Code)
		}
	}
}

func TestAllSixModulesMountedAndSafetyPresignProtected(t *testing.T) {
	dbConfig, err := pgxpool.ParseConfig("postgres://test@localhost/test?sslmode=disable")
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	dbConfig.BeforeConnect = func(context.Context, *pgx.ConnConfig) error {
		return errors.New("conexion deshabilitada en prueba de rutas")
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), dbConfig)
	if err != nil {
		t.Fatalf("NewWithConfig: %v", err)
	}
	defer pool.Close()

	hub := realtime.NewHub(newTestLogger())
	router := NewRouter(AppDependencies{
		Config:         newTestConfig(),
		Logger:         newTestLogger(),
		Pool:           pool,
		Storage:        storage.NewMockStorage(),
		Hub:            hub,
		AuthMiddleware: auth.NewMiddleware(nil, noopAuthDB{}),
	})

	// Verify POST /api/v1/safety/presign-upload is mounted and requires auth (401 UNAUTHORIZED).
	presignReq := httptest.NewRequest(http.MethodPost, "/api/v1/safety/presign-upload", strings.NewReader(`{"contexto":"reporte","mime_type":"image/jpeg","content_length":1024}`))
	presignReq.Header.Set("Content-Type", "application/json")
	presignRec := httptest.NewRecorder()
	router.ServeHTTP(presignRec, presignReq)
	if presignRec.Code != http.StatusUnauthorized {
		t.Fatalf("POST /api/v1/safety/presign-upload status = %d, want %d; body = %s", presignRec.Code, http.StatusUnauthorized, presignRec.Body.String())
	}
	var errEnv struct {
		Success bool             `json:"success"`
		Error   *httpx.ErrorBody `json:"error"`
	}
	if err := json.Unmarshal(presignRec.Body.Bytes(), &errEnv); err != nil {
		t.Fatalf("unmarshal presign error response: %v", err)
	}
	if errEnv.Success || errEnv.Error == nil || errEnv.Error.Code != "UNAUTHORIZED" {
		t.Fatalf("expected UNAUTHORIZED envelope, got %+v", errEnv)
	}

	// Verify all 6 modules are mounted without route collisions (protected routes reject with 401, never 404/405).
	const sampleID = "11111111-1111-1111-1111-111111111111"
	cases := []struct {
		module string
		method string
		path   string
	}{
		// Module 1: auth_identity
		{"auth_identity", http.MethodGet, "/api/v1/me"},
		{"auth_identity", http.MethodGet, "/api/v1/identity/verification"},
		{"auth_identity", http.MethodGet, "/api/v1/driver/status"},
		// Module 2: routes_trips
		{"routes_trips", http.MethodGet, "/api/v1/trips/mine/driver"},
		{"routes_trips", http.MethodPost, "/api/v1/requests/" + sampleID + "/accept"},
		// Module 3: search_bookings
		{"search_bookings", http.MethodGet, "/api/v1/trips/search"},
		{"search_bookings", http.MethodGet, "/api/v1/reservations/mine"},
		// Module 4: active_trip_gps
		{"active_trip_gps", http.MethodPost, "/api/v1/trips/" + sampleID + "/start"},
		{"active_trip_gps", http.MethodPost, "/api/v1/trips/" + sampleID + "/gps"},
		{"active_trip_gps", http.MethodPost, "/api/v1/reservations/" + sampleID + "/board"},
		// Module 5: payments_wallets
		{"payments_wallets", http.MethodGet, "/api/v1/wallets"},
		{"payments_wallets", http.MethodPost, "/api/v1/wallets/recharges"},
		{"payments_wallets", http.MethodPost, "/api/v1/promotions/validate"},
		// Module 6: messaging_safety_support
		{"messaging_safety_support", http.MethodPost, "/api/v1/safety/presign-upload"},
		{"messaging_safety_support", http.MethodGet, "/api/v1/chats"},
		{"messaging_safety_support", http.MethodPost, "/api/v1/sos"},
		{"messaging_safety_support", http.MethodGet, "/api/v1/notifications"},
		{"messaging_safety_support", http.MethodGet, "/api/v1/support/tickets"},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code == http.StatusNotFound || rec.Code == http.StatusMethodNotAllowed {
			t.Errorf("[%s] %s %s devolvio %d (ruta faltante o colision)", tc.module, tc.method, tc.path, rec.Code)
		}
	}
}

func TestHealthz_CacheAndRateLimit_AndRESTGzip(t *testing.T) {
	t.Run("caches /healthz for 30s and enforces 20 req/min rate limit", func(t *testing.T) {
		var dbCalls atomic.Int32
		var storageCalls atomic.Int32

		deps := AppDependencies{
			Config: newTestConfig(),
			Logger: newTestLogger(),
			DBHealthCheck: func(context.Context) (string, error) {
				dbCalls.Add(1)
				return "3.4", nil
			},
			Storage: storageHealthSpy{check: func(context.Context) error {
				storageCalls.Add(1)
				return nil
			}},
		}

		router := NewRouter(deps)

		for i := 0; i < 20; i++ {
			req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
			req.RemoteAddr = "198.51.100.10:1234"
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("request %d status = %d, want 200", i, rec.Code)
			}
		}

		if dbCalls.Load() != 1 || storageCalls.Load() != 1 {
			t.Fatalf("expected 1 DB and 1 Storage check due to 30s cache, got db=%d storage=%d", dbCalls.Load(), storageCalls.Load())
		}

		req21 := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		req21.RemoteAddr = "198.51.100.10:1234"
		rec21 := httptest.NewRecorder()
		router.ServeHTTP(rec21, req21)
		if rec21.Code != http.StatusTooManyRequests {
			t.Fatalf("21st /healthz status = %d, want 429", rec21.Code)
		}
	})

	t.Run("REST /api/v1 compresses with gzip while /api/v1/ws is excluded", func(t *testing.T) {
		router := NewRouter(AppDependencies{
			Logger:         newTestLogger(),
			Hub:            realtime.NewHub(newTestLogger()),
			AuthMiddleware: auth.NewMiddleware(nil, nil),
		})

		req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}

		gr, err := gzip.NewReader(rec.Body)
		if err != nil {
			t.Fatalf("gzip.NewReader: %v", err)
		}
		defer gr.Close()
		var body struct {
			Error *httpx.ErrorBody `json:"error"`
		}
		if err := json.NewDecoder(gr).Decode(&body); err != nil || body.Error == nil || body.Error.Code != "UNAUTHORIZED" {
			t.Fatalf("expected gunzipped UNAUTHORIZED body, got %+v (err=%v)", body, err)
		}

		// /api/v1/ws must not be gzip-wrapped.
		wsReq := httptest.NewRequest(http.MethodGet, "/api/v1/ws", nil)
		wsReq.Header.Set("Accept-Encoding", "gzip")
		wsRec := httptest.NewRecorder()
		router.ServeHTTP(wsRec, wsReq)
		if wsRec.Code != http.StatusUnauthorized {
			t.Fatalf("ws status = %d, want 401", wsRec.Code)
		}
		if got := wsRec.Header().Get("Content-Encoding"); got != "" {
			t.Fatalf("ws Content-Encoding = %q, want empty", got)
		}
	})
}

func TestREST_LimitRequestBodyAndLivezLogging(t *testing.T) {
	t.Run("REST /api/v1 enforces LimitRequestBody 1 MiB", func(t *testing.T) {
		router := NewRouter(AppDependencies{
			Logger:         newTestLogger(),
			AuthMiddleware: auth.NewMiddleware(nil, nil),
		})

		oversized := `{"correo":"user@example.com","password":"` + strings.Repeat("p", (1<<20)+64) + `"}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(oversized))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusRequestEntityTooLarge, rec.Body.String())
		}
	})

	t.Run("/livez does not emit INFO logs", func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
		router := NewRouter(AppDependencies{
			Logger: logger,
		})

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/livez", nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if buf.Len() != 0 {
			t.Fatalf("expected /livez 200 to emit no logs, got %s", buf.String())
		}
	})
}
