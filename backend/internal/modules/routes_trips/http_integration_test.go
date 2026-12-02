//go:build integration

package routestrips

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
)

const (
	testAccessSecret  = "secreto_de_pruebas_solo_local_32_caracteres"
	testRefreshSecret = "secreto_refresh_de_pruebas_32_caracteres_ok"
)

// sesionDePrueba crea una sesion activa para el conductor sembrado y devuelve un
// token de acceso valido. La fila se elimina al terminar la prueba.
//
// usuario_sesion pertenece a auth_identity: aqui solo se usa como fixture de
// prueba con UUID propio, nunca desde el codigo de produccion del modulo.
func sesionDePrueba(t *testing.T, pool *pgxpool.Pool, usuarioID uuid.UUID) string {
	t.Helper()

	manager, err := auth.NewManager(testAccessSecret, testRefreshSecret, 15*time.Minute, 30*24*time.Hour)
	if err != nil {
		t.Fatalf("no se pudo crear el gestor de JWT: %v", err)
	}

	sessionID := uuid.New()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err = pool.Exec(ctx, `
        INSERT INTO usuario_sesion (id, usuario_id, refresh_token_hash, expira_at)
        VALUES ($1, $2, $3, NOW() + INTERVAL '1 day')`,
		sessionID, usuarioID, fmt.Sprintf("%x", sessionID[:]))
	if err != nil {
		t.Fatalf("no se pudo crear la sesion de prueba: %v", err)
	}
	t.Cleanup(func() {
		ctxDel, cancelDel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelDel()
		if _, err := pool.Exec(ctxDel, "DELETE FROM usuario_sesion WHERE id = $1", sessionID); err != nil {
			t.Logf("no se pudo limpiar la sesion %s: %v", sessionID, err)
		}
	})

	token, err := manager.GenerateAccessToken(usuarioID, sessionID,
		[]string{"pasajero", "conductor"}, true, true)
	if err != nil {
		t.Fatalf("no se pudo generar el token de acceso: %v", err)
	}
	return token
}

// routerDePrueba monta el modulo con el middleware de autenticacion real.
func routerDePrueba(t *testing.T, pool *pgxpool.Pool) http.Handler {
	t.Helper()

	manager, err := auth.NewManager(testAccessSecret, testRefreshSecret, 15*time.Minute, 30*24*time.Hour)
	if err != nil {
		t.Fatalf("no se pudo crear el gestor de JWT: %v", err)
	}
	mw := auth.NewMiddleware(manager, pool)
	h := NewHandler(NewService(NewRepository(pool), Dependencies{Routing: geo.NewMockRoutingProvider(), Wallet: stubWallet{suficiente: true}}))

	r := chi.NewRouter()
	r.Route("/api/v1", func(api chi.Router) {
		h.RegisterRoutes(api, mw)
	})
	return r
}

// hacer ejecuta una peticion autenticada y devuelve el estado y el envelope.
func hacer(t *testing.T, r http.Handler, token, metodo, ruta, cuerpo string) (int, map[string]any) {
	t.Helper()

	var body *strings.Reader
	if cuerpo == "" {
		body = strings.NewReader("")
	} else {
		body = strings.NewReader(cuerpo)
	}

	req := httptest.NewRequest(metodo, ruta, body)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	var envelope map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("respuesta no es JSON valido: %s", rec.Body.String())
		}
	}
	return rec.Code, envelope
}

// TestFlujoHTTPCompletoDelConductor recorre los cuatro endpoints ya implementados
// con un token real: vista previa, crear ruta, listar rutas y publicar viaje.
func TestFlujoHTTPCompletoDelConductor(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	token := sesionDePrueba(t, pool, conductorID)
	r := routerDePrueba(t, pool)
	vehiculoID := vehiculoAprobadoID(t, pool, conductorID)

	// 1. Vista previa de la ruta.
	status, env := hacer(t, r, token, http.MethodPost, "/api/v1/routes/preview",
		`{"origen":{"lat":-6.7714,"lng":-79.8409},"destino":{"lat":-6.8370,"lng":-79.9340}}`)
	if status != http.StatusOK {
		t.Fatalf("preview: status %d, envelope %v", status, env)
	}
	previewData, _ := env["data"].(map[string]any)
	if previewData["distancia_km"].(float64) <= 0 {
		t.Errorf("preview: distancia_km = %v", previewData["distancia_km"])
	}

	// 2. Crear la ruta.
	nombreRuta := "Ruta HTTP " + uuid.NewString()[:8]
	status, env = hacer(t, r, token, http.MethodPost, "/api/v1/routes", fmt.Sprintf(
		`{"nombre":%q,"origen":{"lat":-6.7714,"lng":-79.8409,"nombre":"Chiclayo Centro"},`+
			`"destino":{"lat":-6.8370,"lng":-79.9340,"nombre":"Pimentel"}}`, nombreRuta))
	if status != http.StatusCreated {
		t.Fatalf("crear ruta: status %d, envelope %v", status, env)
	}
	rutaData, _ := env["data"].(map[string]any)
	rutaID, _ := rutaData["id"].(string)
	if rutaID == "" {
		t.Fatal("crear ruta: no devolvio id")
	}
	cleanupRoute(t, pool, rutaID)

	// 3. Listar rutas propias y confirmar que aparece con su meta de paginacion.
	status, env = hacer(t, r, token, http.MethodGet, "/api/v1/routes/mine", "")
	if status != http.StatusOK {
		t.Fatalf("listar rutas: status %d, envelope %v", status, env)
	}
	if env["meta"] == nil {
		t.Error("listar rutas: falta la meta de paginacion")
	}
	encontrada := false
	for _, item := range env["data"].([]any) {
		if ruta, ok := item.(map[string]any); ok && ruta["id"] == rutaID {
			encontrada = true
		}
	}
	if !encontrada {
		t.Errorf("listar rutas: la ruta %s no aparece en el listado", rutaID)
	}

	// 4. Publicar el viaje sobre esa ruta.
	salida := time.Now().Add(4 * time.Hour).Format(time.RFC3339)
	status, env = hacer(t, r, token, http.MethodPost, "/api/v1/trips", fmt.Sprintf(
		`{"ruta_id":%q,"vehiculo_id":%q,"salida_programada_at":%q,"capacidad_total":3,`+
			`"tipo_tarifa":"por_asiento","precio_asiento_completo":8.00,"reglas_abordo":["No fumar"]}`,
		rutaID, vehiculoID.String(), salida))
	if status != http.StatusCreated {
		t.Fatalf("publicar viaje: status %d, envelope %v", status, env)
	}
	viajeData, _ := env["data"].(map[string]any)
	viajeID, _ := viajeData["id"].(string)
	if viajeID == "" {
		t.Fatal("publicar viaje: no devolvio id")
	}
	cleanupTrip(t, pool, viajeID)

	if viajeData["estado"] != "publicado" {
		t.Errorf("publicar viaje: estado = %v", viajeData["estado"])
	}
	if viajeData["tarifa_km"].(float64) <= 0 {
		t.Errorf("publicar viaje: tarifa_km = %v, debio venir de configuracion", viajeData["tarifa_km"])
	}

	t.Logf("flujo HTTP completo: ruta %s, viaje %v (%v)",
		rutaID, viajeData["codigo"], viajeData["estado"])
}

// TestEndpointsRechazanSinToken confirma que los cuatro endpoints exigen autenticacion.
func TestEndpointsRechazanSinToken(t *testing.T) {
	pool := newTestPool(t)
	r := routerDePrueba(t, pool)

	casos := []struct {
		nombre string
		metodo string
		ruta   string
	}{
		{"preview", http.MethodPost, "/api/v1/routes/preview"},
		{"crear ruta", http.MethodPost, "/api/v1/routes"},
		{"listar rutas", http.MethodGet, "/api/v1/routes/mine"},
		{"publicar viaje", http.MethodPost, "/api/v1/trips"},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			status, env := hacer(t, r, "", caso.metodo, caso.ruta, "{}")
			if status != http.StatusUnauthorized {
				t.Errorf("status = %d, se esperaba 401", status)
			}
			errBody, _ := env["error"].(map[string]any)
			if errBody == nil || errBody["code"] != "UNAUTHORIZED" {
				t.Errorf("error = %v, se esperaba code UNAUTHORIZED", env["error"])
			}
		})
	}
}

// TestGestionDeViajePorHTTP recorre el listado del conductor, la pausa de
// reservas y el listado de solicitudes pendientes.
func TestGestionDeViajePorHTTP(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	token := sesionDePrueba(t, pool, conductorID)
	r := routerDePrueba(t, pool)
	vehiculoID := vehiculoAprobadoID(t, pool, conductorID)

	svc := NewService(NewRepository(pool), Dependencies{Routing: geo.NewMockRoutingProvider(), Wallet: stubWallet{suficiente: true}})
	ruta := nuevaRutaDePrueba(t, svc, pool, conductorID)

	salida := time.Now().Add(5 * time.Hour).Format(time.RFC3339)
	status, env := hacer(t, r, token, http.MethodPost, "/api/v1/trips", fmt.Sprintf(
		`{"ruta_id":%q,"vehiculo_id":%q,"salida_programada_at":%q,"capacidad_total":4,`+
			`"tipo_tarifa":"por_asiento","precio_asiento_completo":9.50}`,
		ruta.ID, vehiculoID.String(), salida))
	if status != http.StatusCreated {
		t.Fatalf("publicar viaje: status %d, envelope %v", status, env)
	}
	viajeID := env["data"].(map[string]any)["id"].(string)
	cleanupTrip(t, pool, viajeID)

	t.Run("listado del conductor", func(t *testing.T) {
		status, env := hacer(t, r, token, http.MethodGet, "/api/v1/trips/mine/driver?estado=publicado", "")
		if status != http.StatusOK {
			t.Fatalf("status %d, envelope %v", status, env)
		}
		if env["meta"] == nil {
			t.Error("falta la meta de paginacion")
		}
		encontrado := false
		for _, item := range env["data"].([]any) {
			viaje := item.(map[string]any)
			if viaje["id"] == viajeID {
				encontrado = true
				if viaje["capacidad_total"].(float64) != 4 {
					t.Errorf("capacidad_total = %v, se esperaba 4", viaje["capacidad_total"])
				}
				if viaje["asientos_disponibles"].(float64) != 4 {
					t.Errorf("asientos_disponibles = %v, se esperaba 4", viaje["asientos_disponibles"])
				}
				if viaje["acepta_reservas"] != true {
					t.Error("acepta_reservas deberia nacer en true")
				}
			}
		}
		if !encontrado {
			t.Errorf("el viaje %s no aparece en el listado", viajeID)
		}
	})

	t.Run("filtro por estado invalido", func(t *testing.T) {
		status, _ := hacer(t, r, token, http.MethodGet, "/api/v1/trips/mine/driver?estado=inventado", "")
		if status != http.StatusUnprocessableEntity {
			t.Errorf("status = %d, se esperaba 422", status)
		}
	})

	t.Run("pausar reservas", func(t *testing.T) {
		status, env := hacer(t, r, token, http.MethodPatch,
			"/api/v1/trips/"+viajeID+"/accepting", `{"acepta_reservas":false}`)
		if status != http.StatusOK {
			t.Fatalf("status %d, envelope %v", status, env)
		}
		data := env["data"].(map[string]any)
		if data["acepta_reservas"] != false {
			t.Errorf("acepta_reservas = %v, se esperaba false", data["acepta_reservas"])
		}
		if data["aceptacion_automatica"] != false {
			t.Errorf("aceptacion_automatica cambio sin pedirlo: %v", data["aceptacion_automatica"])
		}
	})

	t.Run("cuerpo vacio al pausar", func(t *testing.T) {
		status, _ := hacer(t, r, token, http.MethodPatch,
			"/api/v1/trips/"+viajeID+"/accepting", `{}`)
		if status != http.StatusUnprocessableEntity {
			t.Errorf("status = %d, se esperaba 422", status)
		}
	})

	t.Run("viaje ajeno al pausar", func(t *testing.T) {
		status, _ := hacer(t, r, token, http.MethodPatch,
			"/api/v1/trips/"+uuid.NewString()+"/accepting", `{"acepta_reservas":true}`)
		if status != http.StatusNotFound {
			t.Errorf("status = %d, se esperaba 404", status)
		}
	})

	t.Run("solicitudes pendientes", func(t *testing.T) {
		status, env := hacer(t, r, token, http.MethodGet, "/api/v1/trips/"+viajeID+"/requests", "")
		if status != http.StatusOK {
			t.Fatalf("status %d, envelope %v", status, env)
		}
		if env["data"] == nil {
			t.Error("data vino nula, se esperaba una lista vacia")
		}
	})

	t.Run("solicitudes de viaje ajeno", func(t *testing.T) {
		status, _ := hacer(t, r, token, http.MethodGet, "/api/v1/trips/"+uuid.NewString()+"/requests", "")
		if status != http.StatusNotFound {
			t.Errorf("status = %d, se esperaba 404", status)
		}
	})

	t.Run("id de viaje invalido", func(t *testing.T) {
		status, _ := hacer(t, r, token, http.MethodGet, "/api/v1/trips/no-es-uuid/requests", "")
		if status != http.StatusUnprocessableEntity {
			t.Errorf("status = %d, se esperaba 422", status)
		}
	})
}
