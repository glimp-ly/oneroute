package routestrips

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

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
