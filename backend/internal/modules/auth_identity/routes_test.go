package authidentity

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/go-chi/chi/v5"
)

var _ contracts.IdentityPort = (*Repository)(nil)

func testRouter() http.Handler {
	r := chi.NewRouter()
	h := NewHandler(NewService(NewRepository(nil), nil, Dependencies{}))
	r.Route("/api/v1", func(api chi.Router) { h.RegisterRoutes(api, auth.NewMiddleware(nil, nil)) })
	return r
}

// Dado un cliente anonimo, cuando intenta una operacion privada,
// entonces la API exige una sesion antes de leer el cuerpo o la BD.
func TestProtectedRoutesRequireSession(t *testing.T) {
	r := testRouter()
	for _, tc := range []struct{ method, path string }{
		{"POST", "/auth/logout"}, {"GET", "/me"}, {"PATCH", "/me"}, {"POST", "/me/device"},
		{"POST", "/identity/verification"}, {"GET", "/identity/verification"}, {"POST", "/admin/identity/123/review"},
		{"POST", "/driver/apply"}, {"GET", "/driver/status"}, {"POST", "/admin/driver/123/review"},
		{"GET", "/me/emergency-contacts"}, {"POST", "/me/emergency-contacts"}, {"PATCH", "/me/emergency-contacts"}, {"DELETE", "/me/emergency-contacts"},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(tc.method, "/api/v1"+tc.path, nil))
			var env httpx.Envelope
			if err := json.NewDecoder(w.Body).Decode(&env); err != nil || w.Code != 401 || env.Error == nil || env.Error.Code != "UNAUTHORIZED" || env.Success {
				t.Fatalf("estado o envelope incorrecto: %d", w.Code)
			}
		})
	}
}

// Dado un cuerpo fuera del contrato, cuando llega a una ruta publica,
// entonces la API rechaza el campo sin ejecutar la operacion.
func TestPublicRoutesRejectUnknownFields(t *testing.T) {
	r := testRouter()
	for _, path := range []string{"register", "login", "google", "refresh", "otp/send", "otp/verify"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/auth/"+path, strings.NewReader(`{"rol":"admin"}`)))
		if w.Code != 400 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
}

func TestDriverDocuments(t *testing.T) {
	v := vehicle{Placa: "ABC-123", Marca: "Toyota", Modelo: "Yaris", Capacidad: 4}
	for _, tc := range []struct {
		name  string
		kinds []string
		valid bool
	}{
		{"complete", []string{"licencia", "soat", "tarjeta_propiedad"}, true}, {"missing", []string{"licencia", "soat"}, false}, {"duplicate", []string{"licencia", "soat", "soat"}, false}, {"unknown", []string{"licencia", "soat", "otro"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := driverRequest{Vehiculo: v}
			for _, kind := range tc.kinds {
				p.Documentos = append(p.Documentos, document{Tipo: kind})
			}
			if (p.validate() == nil) != tc.valid {
				t.Fatal("validacion de documentos incorrecta")
			}
		})
	}
}
