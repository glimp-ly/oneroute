package routestrips

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
)

// TestRegisterRoutesResuelveLasRutasMontadas verifica que chi enrute cada
// endpoint del modulo, incluyendo POST /routes sin barra final, que es el
// caso que mas se escapa al montar subrouters.
func TestRegisterRoutesResuelveLasRutasMontadas(t *testing.T) {
	h := NewHandler(NewService(nil, Dependencies{Routing: geo.NewMockRoutingProvider()}))

	r := chi.NewRouter()
	r.Route("/api/v1", func(api chi.Router) {
		h.RegisterRoutes(api, nil)
	})

	cuerpoRuta := `{"nombre":"Chiclayo - Pimentel","origen":{"lat":-6.7714,"lng":-79.8409,"nombre":"Centro"},` +
		`"destino":{"lat":-6.8370,"lng":-79.9340,"nombre":"Pimentel"}}`
	cuerpoPreview := `{"origen":{"lat":-6.7714,"lng":-79.8409},"destino":{"lat":-6.8370,"lng":-79.9340}}`

	casos := []struct {
		nombre string
		metodo string
		ruta   string
		cuerpo string
	}{
		{"preview", http.MethodPost, "/api/v1/routes/preview", cuerpoPreview},
		{"crear ruta sin barra final", http.MethodPost, "/api/v1/routes", cuerpoRuta},
		{"crear ruta con barra final", http.MethodPost, "/api/v1/routes/", cuerpoRuta},
		{"listar mis rutas", http.MethodGet, "/api/v1/routes/mine", ""},
		{"listar solicitudes de ruta", http.MethodGet, "/api/v1/route-requests", ""},
		{"detalle solicitud de ruta", http.MethodGet, "/api/v1/route-requests/" + uuid.NewString(), ""},
		{"crear solicitud de ruta", http.MethodPost, "/api/v1/route-requests", `{}`},
		{"unirse a solicitud de ruta", http.MethodPost, "/api/v1/route-requests/" + uuid.NewString() + "/join", `{}`},
		{"salir de solicitud de ruta", http.MethodDelete, "/api/v1/route-requests/" + uuid.NewString() + "/leave", ""},
		{"aceptar solicitud de ruta", http.MethodPost, "/api/v1/route-requests/" + uuid.NewString() + "/accept", `{}`},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			var body *strings.Reader
			if caso.cuerpo != "" {
				body = strings.NewReader(caso.cuerpo)
			} else {
				body = strings.NewReader("")
			}

			req := httptest.NewRequest(caso.metodo, caso.ruta, body)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			// Sin middleware de autenticacion ni pool, los endpoints con base de
			// datos responden 401 o 500; lo que se valida aqui es que la ruta
			// exista, es decir que nunca devuelva 404 ni 405.
			if rec.Code == http.StatusNotFound || rec.Code == http.StatusMethodNotAllowed {
				t.Errorf("%s %s devolvio %d: la ruta no esta registrada",
					caso.metodo, caso.ruta, rec.Code)
			}
		})
	}
}

type boolRow struct{ val bool }

func (b boolRow) Scan(dest ...any) error {
	if len(dest) > 0 {
		if ptr, ok := dest[0].(*bool); ok {
			*ptr = b.val
		}
	}
	return nil
}

type restrictedDriverAuthStore struct{}

func (restrictedDriverAuthStore) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (restrictedDriverAuthStore) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, nil
}

func (restrictedDriverAuthStore) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	// Active session, approved driver, and active preventive restriction for conductor.
	if strings.Contains(sql, "usuario_sesion") ||
		strings.Contains(sql, "perfil_conductor") ||
		strings.Contains(sql, "restriccion_preventiva") {
		return boolRow{val: true}
	}
	return boolRow{val: false}
}

func TestDriverWriteRoutesEnforceActiveRestrictions(t *testing.T) {
	mgr, err := auth.NewManager("test-access-secret-at-least-32-bytes", "test-refresh-secret-at-least-32-bytes", 15*time.Minute, time.Hour)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	token, err := mgr.GenerateAccessToken(uuid.New(), uuid.New(), []string{"pasajero", "conductor"}, true, true)
	if err != nil {
		t.Fatalf("GenerateAccessToken: %v", err)
	}

	mw := auth.NewMiddleware(mgr, restrictedDriverAuthStore{})
	h := NewHandler(NewService(nil, Dependencies{Routing: geo.NewMockRoutingProvider()}))
	r := chi.NewRouter()
	r.Route("/api/v1", func(api chi.Router) {
		h.RegisterRoutes(api, mw)
	})

	sampleID := uuid.NewString()
	blockedRoutes := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/routes", `{}`},
		{http.MethodPost, "/api/v1/trips", `{}`},
		{http.MethodPatch, "/api/v1/trips/" + sampleID + "/accepting", `{}`},
		{http.MethodPost, "/api/v1/requests/" + sampleID + "/accept", `{}`},
		{http.MethodPost, "/api/v1/route-requests/" + sampleID + "/accept", `{}`},
	}

	for _, tc := range blockedRoutes {
		t.Run("blocked_"+tc.method+"_"+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			var env struct {
				Error *struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &env)
			if rec.Code != http.StatusForbidden || env.Error == nil || env.Error.Code != "USER_RESTRICTED" {
				t.Fatalf("%s %s: status=%d body=%s, want 403 USER_RESTRICTED", tc.method, tc.path, rec.Code, rec.Body.String())
			}
		})
	}
}
