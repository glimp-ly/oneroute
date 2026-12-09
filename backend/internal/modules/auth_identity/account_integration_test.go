//go:build integration

package authidentity

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type recordOTP struct{ code string }

func (p *recordOTP) SendOTP(_ context.Context, msg providers.OTPMessage) error {
	p.code = msg.Code
	return nil
}

type walletSpy struct {
	contracts.WalletPort
	calls int
}

func (w *walletSpy) EnsureUserWallets(ctx context.Context, tx pgx.Tx, user uuid.UUID) error {
	var assigned bool
	err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM usuario_rol WHERE usuario_id=$1 AND activo)", user).Scan(&assigned)
	if err == nil && assigned {
		w.calls++
	}
	return err
}

// Dado un usuario nuevo, cuando dos clientes rotan el mismo refresh,
// entonces solo una operacion obtiene nuevas credenciales.
func TestAccountLifecycleIntegration(t *testing.T) {
	if os.Getenv("APP_ENV") != "development" || os.Getenv("DATABASE_URL") == "" {
		t.Skip("requiere el entorno dev cargado por SOPS")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	pool, err := db.NewPool(ctx, os.Getenv("DATABASE_URL"), "America/Lima")
	if err != nil {
		t.Fatal("No se pudo abrir Neon dev.")
	}
	t.Cleanup(pool.Close)
	mgr, err := auth.NewManager(uuid.NewString(), uuid.NewString(), 15*time.Minute, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	otp := &recordOTP{}
	wallet := &walletSpy{}
	store, err := storage.NewS3Storage(ctx, storage.S3Config{Endpoint: "https://storage.example.invalid", PublicURL: "https://media.example.invalid", Region: "us-east-1", AccessKeyID: "test", SecretAccessKey: uuid.NewString(), PublicBucket: "public-media", PrivateBucket: "private-docs", UsePathStyle: true})
	if err != nil {
		t.Fatal("No se pudo inicializar el firmante de prueba.")
	}
	service := NewService(NewRepository(pool), mgr, Dependencies{OTP: otp, Wallet: wallet, Identity: providers.NewMockIdentityProvider(false), Storage: store, OTPTTL: 10 * time.Minute})
	router := chi.NewRouter()
	NewHandler(service).RegisterRoutes(router, auth.NewMiddleware(mgr, pool))
	request := func(method, path, token string, data any) (int, json.RawMessage) {
		body, _ := json.Marshal(data)
		r := httptest.NewRequest(method, path, bytes.NewReader(body)).WithContext(ctx)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		var env struct{ Data json.RawMessage }
		if json.Unmarshal(w.Body.Bytes(), &env) != nil {
			t.Error("Envelope invalido.")
		}
		return w.Code, env.Data
	}
	must := func(method, path, token string, data any) json.RawMessage {
		t.Helper()
		status, output := request(method, path, token, data)
		if status != 200 {
			t.Fatalf("%s %s: HTTP %d", method, path, status)
		}
		return output
	}
	email := uuid.NewString() + "@example.invalid"
	t.Cleanup(func() {
		c, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		if err := db.WithTx(c, pool, func(tx pgx.Tx) error {
			for _, q := range []string{
				"DELETE FROM documento_conductor WHERE perfil_conductor_id IN (SELECT p.id FROM perfil_conductor p JOIN usuario u ON u.id=p.usuario_id WHERE u.correo=$1)",
				"DELETE FROM solicitud_conductor WHERE usuario_id=(SELECT id FROM usuario WHERE correo=$1)",
				"DELETE FROM vehiculo WHERE perfil_conductor_id IN (SELECT p.id FROM perfil_conductor p JOIN usuario u ON u.id=p.usuario_id WHERE u.correo=$1)",
				"DELETE FROM perfil_conductor WHERE usuario_id=(SELECT id FROM usuario WHERE correo=$1)",
				"DELETE FROM documento_privado WHERE usuario_id=(SELECT id FROM usuario WHERE correo=$1)",
				"DELETE FROM verificacion_identidad WHERE usuario_id=(SELECT id FROM usuario WHERE correo=$1)",
				"DELETE FROM consentimiento_usuario WHERE usuario_id=(SELECT id FROM usuario WHERE correo=$1)",
				"DELETE FROM usuario WHERE correo=$1",
			} {
				if _, err := tx.Exec(c, q, email); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Error("No se pudo limpiar la cuenta de prueba.")
		}
	})
	password := uuid.NewString()
	must("POST", "/auth/register", "", registration{
		Correo:    email,
		Nombres:   "Prueba",
		Apellidos: "Integracion",
		Password:  password,
		Consentimientos: []consent{
			{Tipo: "terminos_condiciones", Version: "1.0", Aceptado: true},
			{Tipo: "politica_privacidad", Version: "1.0", Aceptado: true},
		},
	})
	if wallet.calls != 1 || len(otp.code) != 6 {
		t.Fatal("Fallo la provision de billetera u OTP.")
	}
	verify := verifyRequest{otpRequest: otpRequest{"verificar_correo", email}, Codigo: otp.code}
	must("POST", "/auth/otp/verify", "", verify)
	if status, _ := request("POST", "/auth/otp/verify", "", verify); status != 401 {
		t.Fatal("Se reutilizo un OTP.")
	}
	var session sessionTokens
	if err := json.Unmarshal(must("POST", "/auth/login", "", map[string]string{"correo": email, "password": password}), &session); err != nil || session.AccessToken == "" || session.RefreshToken == "" {
		t.Fatal("Credenciales incompletas.")
	}
	var me struct {
		Verified   bool   `json:"correo_verificado"`
		Pending    bool   `json:"perfil_inicial_pendiente"`
		Department string `json:"departamento"`
		Surname    string `json:"apellidos"`
	}
	if json.Unmarshal(must("GET", "/me", session.AccessToken, nil), &me) != nil || !me.Verified {
		t.Fatal("El correo sigue sin verificar.")
	}
	if !me.Pending || me.Department != "" {
		t.Fatal("La cuenta nueva debe completar su perfil.")
	}
	must("PATCH", "/me", session.AccessToken, map[string]string{
		"nombres": "Prueba", "apellidos": "", "departamento": "15",
	})
	if json.Unmarshal(must("GET", "/me", session.AccessToken, nil), &me) != nil ||
		me.Pending || me.Department != "15" || me.Surname != "" {
		t.Fatal("Los datos iniciales del perfil no quedaron guardados.")
	}
	must("POST", "/me/device", session.AccessToken, Device{Identificador: "test", Plataforma: "android"})
	var userID uuid.UUID
	if err := pool.QueryRow(ctx, "SELECT id FROM usuario WHERE correo=$1", email).Scan(&userID); err != nil {
		t.Fatal("Cuenta de prueba ausente.")
	}
	token := session.AccessToken
	must("PATCH", "/me", token, map[string]string{"nombres": "Prueba modificada"})
	var contact contactID
	if json.Unmarshal(must("POST", "/me/emergency-contacts", token, map[string]any{"nombre": "Contacto", "telefono": "999999999", "es_principal": true}), &contact) != nil || contact.ID == uuid.Nil {
		t.Fatal("Contacto sin identificador.")
	}
	must("PATCH", "/me/emergency-contacts", token, map[string]any{"id": contact.ID, "parentesco": "Familiar"})
	var contacts []contracts.EmergencyContactDTO
	if json.Unmarshal(must("GET", "/me/emergency-contacts", token, nil), &contacts) != nil || len(contacts) != 1 || !contacts[0].EsPrincipal {
		t.Fatal("Lista de contactos incorrecta.")
	}
	must("DELETE", "/me/emergency-contacts", token, contact)
	if status, _ := request("POST", "/driver/apply", token, nil); status != 403 {
		t.Fatal("Postulacion permitida sin DNI.")
	}
	doc := func(kind string) document { return document{kind, upload{"image/png", 1024}} }
	var verification applicationResult
	dni := fmt.Sprintf("%08d", 1+binary.BigEndian.Uint32(userID[:4])%99999999)
	if json.Unmarshal(must("POST", "/identity/verification", token, identityRequest{dni, "DNI", []document{doc("dni")}}), &verification) != nil || verification.Estado != "en_revision" {
		t.Fatal("Revision de DNI incorrecta.")
	}
	must("GET", "/identity/verification", token, nil)
	reviewPath := "/admin/identity/" + verification.ID.String() + "/review"
	if status, _ := request("POST", reviewPath, token, decision{Estado: "aprobado"}); status != 403 {
		t.Fatal("Revision permitida sin rol.")
	}
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error { return assignRole(ctx, tx, userID, "moderador") }); err != nil {
		t.Fatal("No se pudo asignar rol a la cuenta de prueba.")
	}
	must("POST", reviewPath, token, decision{Estado: "aprobado"})
	var driver applicationResult
	application := driverRequest{vehicle{Placa: "T" + userID.String()[:8], Marca: "Prueba", Modelo: "Test", Color: "Blanco", Capacidad: 3}, []document{doc("licencia"), doc("soat"), doc("tarjeta_propiedad")}}
	if json.Unmarshal(must("POST", "/driver/apply", token, application), &driver) != nil || len(driver.Documentos) != 3 {
		t.Fatal("Solicitud de conductor incompleta.")
	}
	must("POST", "/admin/driver/"+driver.ID.String()+"/review", token, driverDecision{Estado: "aprobado"})
	var profile struct {
		Estado     string
		Documentos []docStatus
	}
	if json.Unmarshal(must("GET", "/driver/status", token, nil), &profile) != nil || profile.Estado != "aprobado" || len(profile.Documentos) != 3 || wallet.calls != 2 {
		t.Fatal("Habilitacion incompleta.")
	}
	var wg sync.WaitGroup
	statuses := make(chan int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status, _ := request("POST", "/auth/refresh", "", refreshRequest{session.RefreshToken})
			statuses <- status
		}()
	}
	wg.Wait()
	close(statuses)
	counts := map[int]int{}
	for status := range statuses {
		counts[status]++
	}
	if counts[200] != 1 || counts[401] != 1 {
		t.Fatalf("Resultados de rotacion: %v", counts)
	}
	must("POST", "/auth/logout", session.AccessToken, nil)
	if status, _ := request("GET", "/me", session.AccessToken, nil); status != 401 {
		t.Fatal("La sesion sigue activa.")
	}
	must("POST", "/auth/otp/send", "", otpRequest{"recuperar_password", email})
	must("POST", "/auth/otp/verify", "", verifyRequest{otpRequest: otpRequest{"recuperar_password", email}, Codigo: otp.code, Password: uuid.NewString()})
	if status, _ := request("POST", "/auth/login", "", map[string]string{"correo": email, "password": password}); status != 401 {
		t.Fatal("Password anterior aun valido.")
	}

}

type stubGoogleVerifier struct {
	identity GoogleIdentity
	err      error
}

func (s *stubGoogleVerifier) VerifyIDToken(_ context.Context, _ string) (GoogleIdentity, error) {
	return s.identity, s.err
}

// Dado un usuario nuevo autenticado por Google, cuando envia su ID token al backend
// por primera vez y luego vuelve a iniciar sesion, entonces la primera llamada crea la
// cuenta con correo verificado, billeteras y rol pasajero, y la segunda reutiliza el mismo usuario.
func TestGoogleAuthIntegration(t *testing.T) {
	if os.Getenv("APP_ENV") != "development" || os.Getenv("DATABASE_URL") == "" {
		t.Skip("requiere el entorno dev cargado por SOPS")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := db.NewPool(ctx, os.Getenv("DATABASE_URL"), "America/Lima")
	if err != nil {
		t.Fatal("No se pudo abrir Neon dev.")
	}
	t.Cleanup(pool.Close)
	mgr, err := auth.NewManager(uuid.NewString(), uuid.NewString(), 15*time.Minute, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	email := "google-" + uuid.NewString() + "@example.invalid"
	localEmail := "local-" + uuid.NewString() + "@example.invalid"
	wallet := &walletSpy{}
	verifier := &stubGoogleVerifier{
		identity: GoogleIdentity{
			Subject:            "sub-" + uuid.NewString(),
			Email:              email,
			EmailVerified:      true,
			EmailAuthoritative: true,
			GivenName:          "Camila",
			FamilyName:         "Rojas",
			FullName:           "Camila Rojas",
			Picture:            "https://lh3.googleusercontent.com/a/test-avatar",
		},
	}
	service := NewService(NewRepository(pool), mgr, Dependencies{
		Wallet:         wallet,
		GoogleVerifier: verifier,
	})
	router := chi.NewRouter()
	NewHandler(service).RegisterRoutes(router, auth.NewMiddleware(mgr, pool))

	t.Cleanup(func() {
		c, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		if err := db.WithTx(c, pool, func(tx pgx.Tx) error {
			for _, q := range []string{
				"DELETE FROM consentimiento_usuario WHERE usuario_id IN (SELECT id FROM usuario WHERE correo IN ($1,$2))",
				"DELETE FROM usuario WHERE correo IN ($1,$2)",
			} {
				if _, err := tx.Exec(c, q, email, localEmail); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Error("No se pudo limpiar la cuenta Google de prueba.")
		}
	})

	issueChallenge := func() {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("POST", "/auth/google/challenge", nil).WithContext(ctx))
		var env struct {
			Data googleChallengeResponse `json:"data"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &env) != nil || env.Data.Nonce == "" {
			t.Fatalf("No se pudo emitir el reto Google: HTTP %d", w.Code)
		}
		verifier.identity.Nonce = env.Data.Nonce
	}
	googleRequest := func(payload map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(payload)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("POST", "/auth/google", bytes.NewReader(raw)).WithContext(ctx))
		return w
	}
	callGoogle := func(payload map[string]any) loginResponse {
		t.Helper()
		issueChallenge()
		w := googleRequest(payload)
		if w.Code != http.StatusOK {
			t.Fatalf("POST /auth/google: HTTP %d", w.Code)
		}
		var env struct {
			Success bool          `json:"success"`
			Data    loginResponse `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || !env.Success {
			t.Fatal("respuesta de autenticación inválida")
		}
		return env.Data
	}

	first := callGoogle(map[string]any{
		"id_token": "mock-id-token",
		"consentimientos": []consent{
			{Tipo: "terminos_condiciones", Version: "1.0", Aceptado: true},
			{Tipo: "politica_privacidad", Version: "1.0", Aceptado: true},
		},
	})
	if !first.IsNewUser || first.User == nil || first.User.Correo != email || first.AccessToken == "" || first.RefreshToken == "" {
		t.Fatal("primera autenticación Google inesperada")
	}
	if len(first.Roles) != 1 || first.Roles[0] != "pasajero" {
		t.Fatalf("roles inesperados en primera autenticacion: %v", first.Roles)
	}

	var correoVerificado bool
	if err := pool.QueryRow(ctx, "SELECT correo_verificado FROM usuario WHERE id=$1", first.User.ID).Scan(&correoVerificado); err != nil || !correoVerificado {
		t.Fatalf("correo_verificado debe ser true, err=%v val=%v", err, correoVerificado)
	}

	if replay := googleRequest(map[string]any{"id_token": "mock-id-token"}); replay.Code != http.StatusBadRequest {
		t.Fatalf("se esperaba rechazar la reutilización del reto, HTTP %d", replay.Code)
	}
	originalSubject := verifier.identity.Subject
	verifier.identity.Subject = "other-" + uuid.NewString()
	issueChallenge()
	if collision := googleRequest(map[string]any{"id_token": "mock-id-token"}); collision.Code != http.StatusConflict || !bytes.Contains(collision.Body.Bytes(), []byte("GOOGLE_LINK_REQUIRED")) {
		t.Fatalf("se esperaba pedir vinculación explícita, HTTP %d", collision.Code)
	}
	verifier.identity.Subject = originalSubject
	verifier.identity.Email = "changed-" + uuid.NewString() + "@example.invalid"

	second := callGoogle(map[string]any{
		"id_token": "mock-id-token",
	})
	if second.IsNewUser || second.User == nil || second.User.ID != first.User.ID {
		t.Fatal("la segunda autenticación Google debe reutilizar el usuario por sub")
	}
	if wallet.calls != 2 {
		t.Fatalf("se esperaba EnsureUserWallets en ambos flujos, llamadas=%d", wallet.calls)
	}

	var localUser, localSession uuid.UUID
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		localUser, err = createPassenger(ctx, tx, registration{Nombres: "Cuenta", Apellidos: "Local", Correo: localEmail}, "hash-de-fixture")
		if err != nil {
			return err
		}
		localSession, err = createSession(ctx, tx, localUser, nil, uuid.NewString(), time.Now().Add(time.Hour))
		return err
	}); err != nil {
		t.Fatal("No se pudo preparar la sesión local de prueba")
	}
	access, err := mgr.GenerateAccessToken(localUser, localSession, []string{"pasajero"}, false, false)
	if err != nil {
		t.Fatal("No se pudo generar la sesión local de prueba")
	}
	postAsLocalUser := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer "+access)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	verifier.identity.Subject = "link-" + uuid.NewString()
	verifier.identity.Email = localEmail
	issueChallenge()
	if w := postAsLocalUser("/me/google", `{"id_token":"mock-id-token"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("un reto público no puede vincular una cuenta, HTTP %d", w.Code)
	}
	challenge := postAsLocalUser("/me/google/challenge", "")
	var linkChallenge struct {
		Data googleChallengeResponse `json:"data"`
	}
	if challenge.Code != http.StatusOK || json.Unmarshal(challenge.Body.Bytes(), &linkChallenge) != nil || linkChallenge.Data.Nonce == "" {
		t.Fatalf("no se pudo emitir el reto de vinculación, HTTP %d", challenge.Code)
	}
	verifier.identity.Nonce = linkChallenge.Data.Nonce
	if w := postAsLocalUser("/me/google", `{"id_token":"mock-id-token"}`); w.Code != http.StatusOK {
		t.Fatalf("falló la vinculación desde la sesión local, HTTP %d", w.Code)
	}
	linked := callGoogle(map[string]any{"id_token": "mock-id-token"})
	if linked.IsNewUser || linked.User == nil || linked.User.ID != localUser {
		t.Fatal("Google debe abrir la cuenta local vinculada")
	}
}
