package authidentity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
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
		{"POST", "/identity/verification"}, {"GET", "/identity/verification"},
		{"GET", "/admin/summary"}, {"GET", "/admin/availability"}, {"PATCH", "/admin/availability"},
		{"GET", "/admin/reviewers"}, {"POST", "/admin/reviewers"},
		{"GET", "/admin/identity/requests"}, {"GET", "/admin/identity/requests/123/documents"}, {"POST", "/admin/identity/123/review"}, {"PATCH", "/admin/identity/123/assign"},
		{"POST", "/driver/apply"}, {"GET", "/driver/status"}, {"GET", "/admin/driver/requests"}, {"GET", "/admin/driver/requests/123/documents"}, {"POST", "/admin/driver/123/review"}, {"PATCH", "/admin/driver/123/assign"},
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
	v := vehicle{Placa: "ABC-123", Marca: "Toyota", Modelo: "Yaris", Color: "Blanco", Capacidad: 4}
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

func TestDriverVehicleRequiredFields(t *testing.T) {
	docs := []document{{Tipo: "licencia"}, {Tipo: "soat"}, {Tipo: "tarjeta_propiedad"}}
	cases := []struct {
		name  string
		v     vehicle
		valid bool
	}{
		{
			name:  "complete",
			v:     vehicle{Placa: "ABC-123", Marca: "Toyota", Modelo: "Yaris", Color: "Gris", Capacidad: 4},
			valid: true,
		},
		{
			name:  "missing plate",
			v:     vehicle{Placa: "  ", Marca: "Toyota", Modelo: "Yaris", Color: "Gris", Capacidad: 4},
			valid: false,
		},
		{
			name:  "missing brand",
			v:     vehicle{Placa: "ABC-123", Marca: "", Modelo: "Yaris", Color: "Gris", Capacidad: 4},
			valid: false,
		},
		{
			name:  "missing model",
			v:     vehicle{Placa: "ABC-123", Marca: "Toyota", Modelo: "   ", Color: "Gris", Capacidad: 4},
			valid: false,
		},
		{
			name:  "missing color",
			v:     vehicle{Placa: "ABC-123", Marca: "Toyota", Modelo: "Yaris", Color: "  ", Capacidad: 4},
			valid: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := (driverRequest{Vehiculo: tc.v, Documentos: docs}).validate()
			if (err == nil) != tc.valid {
				t.Fatalf("validate(%+v) = %v, want valid=%v", tc.v, err, tc.valid)
			}
		})
	}
}

func TestRegisterConsentsValidation(t *testing.T) {
	terms := consent{Tipo: "terminos_condiciones", Version: "1.0", Aceptado: true}
	privacy := consent{Tipo: "politica_privacidad", Version: "1.0", Aceptado: true}
	marketing := consent{Tipo: "comunicaciones_comerciales", Version: "1.0", Aceptado: false}

	for _, tc := range []struct {
		name     string
		consents []consent
		wantOK   bool
	}{
		{"both required accepted", []consent{terms, privacy}, true},
		{"both required plus optional marketing declined", []consent{terms, privacy, marketing}, true},
		{"missing privacy", []consent{terms}, false},
		{"missing terms", []consent{privacy}, false},
		{"terms not accepted", []consent{{Tipo: "terminos_condiciones", Version: "1.0", Aceptado: false}, privacy}, false},
		{"privacy not accepted", []consent{terms, {Tipo: "politica_privacidad", Version: "1.0", Aceptado: false}}, false},
		{"duplicate consent", []consent{terms, privacy, terms}, false},
		{"invalid version", []consent{terms, {Tipo: "politica_privacidad", Version: "0.9", Aceptado: true}}, false},
		{"unknown type", []consent{terms, privacy, {Tipo: "otro", Version: "1.0", Aceptado: true}}, false},
		{"empty consents", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateRegistrationConsents(tc.consents)
			if (err == nil) != tc.wantOK {
				t.Fatalf("validateRegistrationConsents(%+v) = %v, wantOK=%v", tc.consents, err, tc.wantOK)
			}
		})
	}

	r := testRouter()
	t.Run("HTTP register rejects missing privacy consent with 400", func(t *testing.T) {
		body := `{"nombres":"Ana","apellidos":"Flores","correo":"ana@example.test","password":"Password123","consentimientos":[{"tipo":"terminos_condiciones","version_documento":"1.0","aceptado":true}]}`
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(body)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", w.Code)
		}
	})

	t.Run("HTTP register rejects unaccepted terms with 400", func(t *testing.T) {
		body := `{"nombres":"Ana","apellidos":"Flores","correo":"ana@example.test","password":"Password123","consentimientos":[{"tipo":"terminos_condiciones","version_documento":"1.0","aceptado":false},{"tipo":"politica_privacidad","version_documento":"1.0","aceptado":true}]}`
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(body)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", w.Code)
		}
	})

	t.Run("HTTP register passes consent validation when both required consents accepted", func(t *testing.T) {
		body := `{"nombres":"Ana","apellidos":"Flores","correo":"ana@example.test","password":"Password123","consentimientos":[{"tipo":"terminos_condiciones","version_documento":"1.0","aceptado":true},{"tipo":"politica_privacidad","version_documento":"1.0","aceptado":true}]}`
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(body)))
		// Without wallet/otp dependencies injected in testRouter, passing validation reaches 503.
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503 after passing consent validation", w.Code)
		}
	})
}

type spyDownloadStorage struct {
	storage.PresignedStorage
	keys      []string
	filenames []string
}

func (s *spyDownloadStorage) GeneratePresignedDownloadURL(_ context.Context, key, downloadFilename string, _ time.Duration) (string, error) {
	s.keys = append(s.keys, key)
	s.filenames = append(s.filenames, downloadFilename)
	return "https://signed.example.invalid/" + downloadFilename, nil
}

func TestSignDownloadsPreservesObjectKeyExtension(t *testing.T) {
	spy := &spyDownloadStorage{}
	svc := NewService(nil, nil, Dependencies{Storage: spy})
	id1 := uuid.New()
	id2 := uuid.New()
	id3 := uuid.New()

	docs := []docStatus{
		{ID: id1, Tipo: "dni", Estado: "vigente", URL: "user-1/abc123.PNG"},
		{ID: id2, Tipo: "soat", Estado: "aprobado", URL: "user-1/def456.pdf"},
		{ID: id3, Tipo: "licencia", Estado: "pendiente", URL: "user-1/noext"},
	}

	if err := svc.signDownloads(context.Background(), docs); err != nil {
		t.Fatalf("signDownloads failed: %v", err)
	}

	wantFilenames := []string{id1.String() + ".png", id2.String() + ".pdf", id3.String()}
	for i, want := range wantFilenames {
		if spy.filenames[i] != want {
			t.Errorf("doc[%d] downloadFilename = %q, want %q", i, spy.filenames[i], want)
		}
		if docs[i].URL != "https://signed.example.invalid/"+want {
			t.Errorf("doc[%d] signed URL = %q", i, docs[i].URL)
		}
	}
}

func TestPrivateDocStatusForVerificationDecision(t *testing.T) {
	if got := privateDocStatusForVerificationDecision("aprobado"); got != "vigente" {
		t.Fatalf("aprobado -> %q, want vigente", got)
	}
	if got := privateDocStatusForVerificationDecision("rechazado"); got != "rechazado" {
		t.Fatalf("rechazado -> %q, want rechazado", got)
	}
	for _, frag := range []string{"UPDATE documento_privado", "verificacion_identidad_id=$1", "usuario_id=$2"} {
		if !strings.Contains(updatePrivateDocsDecisionSQL, frag) {
			t.Errorf("updatePrivateDocsDecisionSQL missing %q", frag)
		}
	}
}

func TestProfileQueryIncludesEnrichedFields(t *testing.T) {
	required := []string{
		"u.id", "u.nombres", "u.apellidos", "u.correo", "u.telefono",
		"u.fecha_nacimiento", "u.foto_perfil", "u.correo_verificado",
		"u.telefono_verificado", "u.identidad_verificada",
		"AS driver_approved", "AS calificacion_pasajero", "AS calificacion_conductor",
		"u.total_viajes_pasajero", "AS total_viajes_conductor", "AS roles",
	}
	for _, field := range required {
		if !strings.Contains(profileQuerySQL, field) {
			t.Errorf("profileQuerySQL missing %q", field)
		}
	}
}

func TestDriverStatusDocsQueryFiltersLatestApplication(t *testing.T) {
	for _, frag := range []string{"FROM solicitud_conductor", "ORDER BY s.presentado_at DESC", "d.solicitud_conductor_id"} {
		if !strings.Contains(driverStatusDocsSQL, frag) {
			t.Errorf("driverStatusDocsSQL missing %q", frag)
		}
	}
}
