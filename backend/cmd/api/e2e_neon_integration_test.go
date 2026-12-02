//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/glimp-ly/oneroute/backend/internal/shared/config"
)

type apiEnvelope struct {
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
	Error   *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func TestEndToEndNeonModulesConnected(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load() failed: %v", err)
	}
	cfg.Scheduler.Enabled = false

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	deps, err := buildDependencies(ctx, cfg, logger)
	if err != nil {
		t.Fatalf("buildDependencies() failed: %v", err)
	}
	defer deps.Pool.Close()

	router := NewRouter(*deps)
	srv := httptest.NewServer(router)
	defer srv.Close()

	httpClient := &http.Client{Timeout: 15 * time.Second}
	email := fmt.Sprintf("e2e_%s@oneroute.test", strings.ReplaceAll(uuid.NewString(), "-", "")[:12])
	phone := fmt.Sprintf("+519%08d", time.Now().UnixNano()%100000000)

	var createdUserID string
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanCancel()
		if createdUserID == "" {
			_ = deps.Pool.QueryRow(cleanCtx, `SELECT id::text FROM usuario WHERE correo = $1`, email).Scan(&createdUserID)
		}
		if createdUserID != "" {
			_, _ = deps.Pool.Exec(cleanCtx, `DELETE FROM usuario_sesion WHERE usuario_id = $1`, createdUserID)
			_, _ = deps.Pool.Exec(cleanCtx, `DELETE FROM codigo_verificacion WHERE usuario_id = $1`, createdUserID)
			_, _ = deps.Pool.Exec(cleanCtx, `DELETE FROM consentimiento_usuario WHERE usuario_id = $1`, createdUserID)
			_, _ = deps.Pool.Exec(cleanCtx, `DELETE FROM movimiento_billetera WHERE billetera_id IN (SELECT id FROM billetera WHERE usuario_id = $1)`, createdUserID)
			_, _ = deps.Pool.Exec(cleanCtx, `DELETE FROM billetera WHERE usuario_id = $1`, createdUserID)
			_, _ = deps.Pool.Exec(cleanCtx, `DELETE FROM usuario_rol WHERE usuario_id = $1`, createdUserID)
			_, _ = deps.Pool.Exec(cleanCtx, `DELETE FROM usuario WHERE id = $1`, createdUserID)
		} else {
			_, _ = deps.Pool.Exec(cleanCtx, `DELETE FROM usuario WHERE correo = $1`, email)
		}
	})

	// 1. GET /healthz
	{
		code, env := doJSONRequest(t, httpClient, http.MethodGet, srv.URL+"/healthz", "", nil)
		if code != http.StatusOK || !env.Success {
			t.Fatalf("GET /healthz failed: code=%d env=%+v", code, env)
		}
		var data map[string]any
		_ = json.Unmarshal(env.Data, &data)
		if data["status"] != "ok" {
			t.Fatalf("expected status=ok, got %v", data["status"])
		}
	}

	// 2. POST /api/v1/auth/register + verify user & pasajero wallet in Neon dev
	{
		body := map[string]any{
			"nombres":   "Prueba",
			"apellidos": "Neon E2E",
			"correo":    email,
			"telefono":  phone,
			"password":  "Password123!",
			"consentimientos": []map[string]any{
				{"tipo": "terminos_condiciones", "version_documento": "1.0", "aceptado": true},
				{"tipo": "politica_privacidad", "version_documento": "1.0", "aceptado": true},
			},
		}
		code, env := doJSONRequest(t, httpClient, http.MethodPost, srv.URL+"/api/v1/auth/register", "", body)
		if (code != http.StatusOK && code != http.StatusCreated) || !env.Success {
			t.Fatalf("POST /api/v1/auth/register failed: code=%d err=%+v", code, env.Error)
		}
		var idResp struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(env.Data, &idResp); err != nil || idResp.ID == "" {
			t.Fatalf("expected user id in register response, got %s (%v)", string(env.Data), err)
		}
		createdUserID = idResp.ID

		var userCount, walletCount int
		if err := deps.Pool.QueryRow(ctx, `SELECT count(*) FROM usuario WHERE id = $1`, createdUserID).Scan(&userCount); err != nil {
			t.Fatalf("query usuario: %v", err)
		}
		if err := deps.Pool.QueryRow(ctx, `SELECT count(*) FROM billetera WHERE usuario_id = $1 AND tipo = 'pasajero' AND permite_saldo_negativo = FALSE`, createdUserID).Scan(&walletCount); err != nil {
			t.Fatalf("query billetera: %v", err)
		}
		if userCount != 1 || walletCount != 1 {
			t.Fatalf("expected userCount=1 and walletCount=1, got user=%d wallet=%d", userCount, walletCount)
		}
	}

	// 3. POST /api/v1/auth/login with newly created user
	var userToken string
	{
		body := map[string]any{
			"correo":   email,
			"password": "Password123!",
		}
		code, env := doJSONRequest(t, httpClient, http.MethodPost, srv.URL+"/api/v1/auth/login", "", body)
		if code != http.StatusOK || !env.Success {
			t.Fatalf("POST /api/v1/auth/login (new user) failed: code=%d err=%+v", code, env.Error)
		}
		var loginData struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
		}
		if err := json.Unmarshal(env.Data, &loginData); err != nil {
			t.Fatalf("unmarshal login response: %v", err)
		}
		if loginData.AccessToken == "" || loginData.RefreshToken == "" {
			t.Fatalf("expected non-empty access and refresh tokens")
		}
		userToken = loginData.AccessToken
	}

	// 4. GET /api/v1/me
	{
		code, env := doJSONRequest(t, httpClient, http.MethodGet, srv.URL+"/api/v1/me", userToken, nil)
		if code != http.StatusOK || !env.Success {
			t.Fatalf("GET /api/v1/me failed: code=%d err=%+v", code, env.Error)
		}
		var me struct {
			Correo string `json:"correo"`
		}
		_ = json.Unmarshal(env.Data, &me)
		if me.Correo != email {
			t.Fatalf("GET /api/v1/me correo = %q, want %q", me.Correo, email)
		}
	}

	// 5. POST /api/v1/auth/login with seeded driver conductor@rutacompartida.pe
	var driverToken string
	{
		body := map[string]any{
			"correo":   "conductor@rutacompartida.pe",
			"password": "Password123!",
		}
		code, env := doJSONRequest(t, httpClient, http.MethodPost, srv.URL+"/api/v1/auth/login", "", body)
		if code != http.StatusOK || !env.Success {
			t.Fatalf("POST /api/v1/auth/login (driver) failed: code=%d err=%+v", code, env.Error)
		}
		var loginData struct {
			AccessToken string   `json:"access_token"`
			Roles       []string `json:"roles"`
		}
		if err := json.Unmarshal(env.Data, &loginData); err != nil {
			t.Fatalf("unmarshal driver login response: %v", err)
		}
		hasDriverRole := false
		for _, r := range loginData.Roles {
			if r == "conductor" {
				hasDriverRole = true
				break
			}
		}
		if !hasDriverRole {
			t.Fatalf("expected conductor role for seeded driver, got %v", loginData.Roles)
		}
		driverToken = loginData.AccessToken
	}

	// 6. Module 2: GET /api/v1/trips/mine/driver
	{
		code, env := doJSONRequest(t, httpClient, http.MethodGet, srv.URL+"/api/v1/trips/mine/driver", driverToken, nil)
		if code != http.StatusOK || !env.Success {
			t.Fatalf("GET /api/v1/trips/mine/driver failed: code=%d err=%+v", code, env.Error)
		}
	}

	// 7. Module 3: GET /api/v1/trips/search
	{
		url := srv.URL + "/api/v1/trips/search?origin_lat=-12.1191&origin_lng=-77.0290&dest_lat=-12.0942&dest_lng=-77.0365&seats=1"
		code, env := doJSONRequest(t, httpClient, http.MethodGet, url, userToken, nil)
		if code != http.StatusOK || !env.Success {
			t.Fatalf("GET /api/v1/trips/search failed: code=%d err=%+v", code, env.Error)
		}
	}

	// 8. Module 6: GET /api/v1/chats and GET /api/v1/notifications
	{
		code, env := doJSONRequest(t, httpClient, http.MethodGet, srv.URL+"/api/v1/chats", userToken, nil)
		if code != http.StatusOK || !env.Success {
			t.Fatalf("GET /api/v1/chats failed: code=%d err=%+v", code, env.Error)
		}

		code, env = doJSONRequest(t, httpClient, http.MethodGet, srv.URL+"/api/v1/notifications", userToken, nil)
		if code != http.StatusOK || !env.Success {
			t.Fatalf("GET /api/v1/notifications failed: code=%d err=%+v", code, env.Error)
		}
	}
}

func doJSONRequest(
	t *testing.T,
	client *http.Client,
	method string,
	url string,
	token string,
	payload any,
) (int, apiEnvelope) {
	t.Helper()

	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, url, err)
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, url, err)
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response %s %s: %v", method, url, err)
	}
	var env apiEnvelope
	if err := json.Unmarshal(rawResp, &env); err != nil {
		t.Fatalf("decode envelope %s %s (status %d): %v; body=%s", method, url, resp.StatusCode, err, string(rawResp))
	}
	return resp.StatusCode, env
}
