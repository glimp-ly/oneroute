package routestrips

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

func TestOrderOperationalStops(t *testing.T) {
	orig := geo.Point{Lat: -6.7714, Lng: -79.8409}
	dest := geo.Point{Lat: -6.8370, Lng: -79.9340}
	startExt := geo.Point{Lat: -6.7650, Lng: -79.8350}
	midA := geo.Point{Lat: -6.7900, Lng: -79.8700}
	midB := geo.Point{Lat: -6.8100, Lng: -79.9000}
	endExt := geo.Point{Lat: -6.8450, Lng: -79.9400}

	t.Run("solo origen y destino no genera waypoints", func(t *testing.T) {
		o, d, wps := orderOperationalStops([]operationalStopPoint{
			{Tipo: "origen", Point: orig, Fraccion: 0, Orden: 0},
			{Tipo: "destino", Point: dest, Fraccion: 1, Orden: 1},
		})
		if o != orig || d != dest {
			t.Fatalf("unexpected endpoints: o=%+v d=%+v", o, d)
		}
		if len(wps) != 0 {
			t.Fatalf("expected 0 waypoints, got %d", len(wps))
		}
	})

	t.Run("ordena extension inicio, intermedios y extension fin manteniendo anclas", func(t *testing.T) {
		stops := []operationalStopPoint{
			{Tipo: "origen", Point: orig, Fraccion: 0, Orden: 0},
			{Tipo: "destino", Point: dest, Fraccion: 1, Orden: 1},
			{Tipo: "descenso", Point: endExt, Fraccion: 1.0, DesvioKm: 0.9, Orden: 4},
			{Tipo: "recogida", Point: midB, Fraccion: 0.65, DesvioKm: 0.2, Orden: 3},
			{Tipo: "recogida", Point: startExt, Fraccion: 0.0, DesvioKm: 0.7, Orden: 2},
			{Tipo: "parada_base", Point: midA, Fraccion: 0.35, DesvioKm: 0.0, Orden: 5},
		}

		o, d, wps := orderOperationalStops(stops)
		if o != orig || d != dest {
			t.Fatalf("endpoints mismatch: o=%+v d=%+v", o, d)
		}
		want := []geo.Point{startExt, midA, midB, endExt}
		if len(wps) != len(want) {
			t.Fatalf("got %d waypoints %+v, want %d %+v", len(wps), wps, len(want), want)
		}
		for i := range want {
			if wps[i] != want[i] {
				t.Errorf("waypoint[%d] = %+v, want %+v", i, wps[i], want[i])
			}
		}
	})

	t.Run("deduplica puntos consecutivos menores a 20 metros y cercanos a anclas", func(t *testing.T) {
		nearOrig := geo.Point{Lat: orig.Lat + 0.00005, Lng: orig.Lng + 0.00005}
		nearMid := geo.Point{Lat: midA.Lat + 0.00005, Lng: midA.Lng + 0.00005}
		nearDest := geo.Point{Lat: dest.Lat - 0.00005, Lng: dest.Lng - 0.00005}

		stops := []operationalStopPoint{
			{Tipo: "origen", Point: orig, Fraccion: 0, Orden: 0},
			{Tipo: "recogida", Point: nearOrig, Fraccion: 0.0005, DesvioKm: 0.01, Orden: 1},
			{Tipo: "parada_base", Point: midA, Fraccion: 0.4, Orden: 2},
			{Tipo: "recogida", Point: nearMid, Fraccion: 0.4001, Orden: 3},
			{Tipo: "descenso", Point: nearDest, Fraccion: 0.9995, DesvioKm: 0.01, Orden: 4},
			{Tipo: "destino", Point: dest, Fraccion: 1, Orden: 5},
		}

		_, _, wps := orderOperationalStops(stops)
		if len(wps) != 1 || wps[0] != midA {
			t.Fatalf("expected only [midA], got %+v", wps)
		}
	})
}

func TestGeoJSONToLineStringEWKT(t *testing.T) {
	raw := json.RawMessage(`{"type":"LineString","coordinates":[[-79.8409,-6.7714],[-79.934,-6.837]]}`)
	ewkt, err := geoJSONToLineStringEWKT(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "SRID=4326;LINESTRING(-79.8409 -6.7714, -79.934 -6.837)"
	if ewkt != want {
		t.Fatalf("ewkt = %q, want %q", ewkt, want)
	}

	if _, err := geoJSONToLineStringEWKT(json.RawMessage(`{"type":"Point","coordinates":[-79.84,-6.77]}`)); err == nil {
		t.Fatal("expected error for non-LineString geometry")
	}
	if _, err := geoJSONToLineStringEWKT(json.RawMessage(`{"type":"LineString","coordinates":[[-79.84,-6.77]]}`)); err == nil {
		t.Fatal("expected error for linestring with fewer than 2 points")
	}
}

func makeCandidate(orden, asientos int, maxDetourKm float64, mod *geo.Point, frac float64) queuedPassengerCandidate {
	return queuedPassengerCandidate{
		Row: routeRequestPassengerRow{
			ID:                  uuid.New(),
			PasajeroID:          uuid.New(),
			NumeroOrden:         orden,
			AsientosSolicitados: asientos,
			PuntoRecogida:       chiclayo.ToGeo(),
			PuntoDestino:        pimentel.ToGeo(),
			PuntoModificacion:   mod,
			FraccionRuta:        frac,
			Estado:              routeRequestPassengerEsperando,
		},
		MaxPointDetourKm: maxDetourKm,
	}
}

func TestSelectCompatiblePassengers(t *testing.T) {
	t.Run("6 en espera con 3 cupos todos compatibles acepta 1..3 y deja 4..6", func(t *testing.T) {
		candidates := []queuedPassengerCandidate{
			makeCandidate(3, 1, 0.5, nil, 0.4),
			makeCandidate(1, 1, 0.2, nil, 0.2),
			makeCandidate(6, 1, 0.3, nil, 0.8),
			makeCandidate(2, 1, 0.4, nil, 0.3),
			makeCandidate(5, 1, 0.1, nil, 0.7),
			makeCandidate(4, 1, 0.3, nil, 0.5),
		}

		accepted, skipped, remaining := selectCompatiblePassengers(candidates, 1.5, 3)
		if len(accepted) != 3 || len(skipped) != 0 || len(remaining) != 3 {
			t.Fatalf("counts mismatch: accepted=%d skipped=%d remaining=%d", len(accepted), len(skipped), len(remaining))
		}
		for i, wantOrder := range []int{1, 2, 3} {
			if accepted[i].Row.NumeroOrden != wantOrder {
				t.Errorf("accepted[%d].NumeroOrden = %d, want %d", i, accepted[i].Row.NumeroOrden, wantOrder)
			}
		}
		for i, wantOrder := range []int{4, 5, 6} {
			if remaining[i].Row.NumeroOrden != wantOrder {
				t.Errorf("remaining[%d].NumeroOrden = %d, want %d", i, remaining[i].Row.NumeroOrden, wantOrder)
			}
		}
	})

	t.Run("pasajero #2 supera desvio maximo se omite y acepta #1, #3, #4 manteniendo #2, #5, #6", func(t *testing.T) {
		mod1 := geo.Point{Lat: -6.78, Lng: -79.85}
		mod2 := geo.Point{Lat: -6.72, Lng: -79.80}
		mod3 := geo.Point{Lat: -6.80, Lng: -79.88}
		mod4 := geo.Point{Lat: -6.82, Lng: -79.91}

		candidates := []queuedPassengerCandidate{
			makeCandidate(1, 1, 0.4, &mod1, 0.2),
			makeCandidate(2, 1, 2.8, &mod2, 0.3),
			makeCandidate(3, 1, 0.6, &mod3, 0.5),
			makeCandidate(4, 1, 1.0, &mod4, 0.7),
			makeCandidate(5, 1, 0.2, nil, 0.8),
			makeCandidate(6, 1, 0.1, nil, 0.9),
		}

		accepted, skipped, remaining := selectCompatiblePassengers(candidates, 1.5, 3)
		if len(accepted) != 3 || len(skipped) != 1 || len(remaining) != 3 {
			t.Fatalf("counts mismatch: accepted=%d skipped=%d remaining=%d", len(accepted), len(skipped), len(remaining))
		}
		for i, wantOrder := range []int{1, 3, 4} {
			if accepted[i].Row.NumeroOrden != wantOrder {
				t.Errorf("accepted[%d].NumeroOrden = %d, want %d", i, accepted[i].Row.NumeroOrden, wantOrder)
			}
		}
		if skipped[0].Row.NumeroOrden != 2 || skipped[0].SkipReason != "detour_exceeded" {
			t.Errorf("unexpected skipped[0]: order=%d reason=%q", skipped[0].Row.NumeroOrden, skipped[0].SkipReason)
		}
		for i, wantOrder := range []int{2, 5, 6} {
			if remaining[i].Row.NumeroOrden != wantOrder {
				t.Errorf("remaining[%d].NumeroOrden = %d, want %d", i, remaining[i].Row.NumeroOrden, wantOrder)
			}
		}

		remRows := make([]routeRequestPassengerRow, 0, len(remaining))
		for _, r := range remaining {
			remRows = append(remRows, r.Row)
		}
		remMods := selectRemainingModificationWaypoints(chiclayo.ToGeo(), pimentel.ToGeo(), remRows)
		if len(remMods) != 1 || remMods[0] != mod2 {
			t.Fatalf("expected only #2 modification point preserved, got %+v", remMods)
		}
	})

	t.Run("omite pasajero con mas asientos que los restantes y toma al siguiente", func(t *testing.T) {
		candidates := []queuedPassengerCandidate{
			makeCandidate(1, 2, 0.3, nil, 0.2),
			makeCandidate(2, 2, 0.3, nil, 0.4),
			makeCandidate(3, 1, 0.3, nil, 0.6),
		}
		accepted, skipped, remaining := selectCompatiblePassengers(candidates, 1.5, 3)
		if len(accepted) != 2 || accepted[0].Row.NumeroOrden != 1 || accepted[1].Row.NumeroOrden != 3 {
			t.Fatalf("unexpected accepted: %+v", accepted)
		}
		if len(skipped) != 1 || skipped[0].Row.NumeroOrden != 2 || skipped[0].SkipReason != "insufficient_seats" {
			t.Fatalf("unexpected skipped: %+v", skipped)
		}
		if len(remaining) != 1 || remaining[0].Row.NumeroOrden != 2 {
			t.Fatalf("unexpected remaining: %+v", remaining)
		}
	})

	t.Run("ningun pasajero compatible devuelve accepted vacio", func(t *testing.T) {
		candidates := []queuedPassengerCandidate{
			makeCandidate(1, 1, 3.2, nil, 0.2),
			makeCandidate(2, 1, 2.1, nil, 0.4),
		}
		accepted, skipped, remaining := selectCompatiblePassengers(candidates, 1.5, 3)
		if len(accepted) != 0 || len(skipped) != 2 || len(remaining) != 2 {
			t.Fatalf("unexpected result: accepted=%d skipped=%d remaining=%d", len(accepted), len(skipped), len(remaining))
		}
	})
}

func TestSelectAcceptedOperationalWaypoints(t *testing.T) {
	orig := chiclayo.ToGeo()
	dest := pimentel.ToGeo()
	pickup2 := geo.Point{Lat: -6.7850, Lng: -79.8600}
	mod2 := geo.Point{Lat: -6.8050, Lng: -79.8900}
	dropoff2 := geo.Point{Lat: -6.8200, Lng: -79.9100}

	accepted := []routeRequestPassengerRow{
		{
			NumeroOrden:      1,
			PuntoRecogida:    orig,
			PuntoDestino:     dest,
			FraccionRecogida: 0.0,
			FraccionDestino:  1.0,
		},
		{
			NumeroOrden:          2,
			PuntoRecogida:        pickup2,
			PuntoDestino:         dropoff2,
			PuntoModificacion:    &mod2,
			FraccionRecogida:     0.25,
			FraccionModificacion: 0.55,
			FraccionDestino:      0.75,
		},
	}

	wps := selectAcceptedOperationalWaypoints(orig, dest, accepted)
	want := []geo.Point{pickup2, mod2, dropoff2}
	if len(wps) != len(want) {
		t.Fatalf("got %d waypoints %+v, want %+v", len(wps), wps, want)
	}
	for i := range want {
		if wps[i] != want[i] {
			t.Errorf("wp[%d] = %+v, want %+v", i, wps[i], want[i])
		}
	}
}

func TestRouteRequestsDTOValidationAndDecoding(t *testing.T) {
	t.Run("CreateRouteRequestDTO defaults y rechazo de campos desconocidos", func(t *testing.T) {
		body := `{"origen":{"lat":-6.7714,"lng":-79.8409,"nombre":"Chiclayo"},"destino":{"lat":-6.8370,"lng":-79.9340,"nombre":"Pimentel"}}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/route-requests", strings.NewReader(body))
		var dto CreateRouteRequestDTO
		if err := httpx.DecodeJSON(req, &dto, httpx.WithDisallowUnknownFields(true)); err != nil {
			t.Fatalf("DecodeJSON failed: %v", err)
		}
		if err := dto.Validate(); err != nil {
			t.Fatalf("Validate failed: %v", err)
		}
		if dto.Asientos != 1 {
			t.Errorf("Asientos = %d, want 1", dto.Asientos)
		}
		if dto.DesvioMaximoKm == nil || *dto.DesvioMaximoKm != 1.5 {
			t.Errorf("DesvioMaximoKm = %v, want 1.5", dto.DesvioMaximoKm)
		}

		unknownReq := httptest.NewRequest(http.MethodPost, "/api/v1/route-requests", strings.NewReader(`{"origen":{"lat":-6.77,"lng":-79.84},"destino":{"lat":-6.83,"lng":-79.93},"extra":1}`))
		var badDTO CreateRouteRequestDTO
		if err := httpx.DecodeJSON(unknownReq, &badDTO, httpx.WithDisallowUnknownFields(true)); err == nil {
			t.Fatal("expected error for unknown JSON field")
		}
	})

	t.Run("CreateRouteRequestDTO rechaza datos invalidos", func(t *testing.T) {
		badDesvio := 12.0
		badFecha := "no-rfc3339"
		cases := []CreateRouteRequestDTO{
			{Origen: chiclayo, Destino: chiclayo, Asientos: 1},
			{Origen: chiclayo, Destino: pimentel, Asientos: 7},
			{Origen: chiclayo, Destino: pimentel, Asientos: 1, DesvioMaximoKm: &badDesvio},
			{Origen: chiclayo, Destino: pimentel, Asientos: 1, SalidaDeseadaAt: &badFecha},
		}
		for i, c := range cases {
			err := c.Validate()
			var appErr *httpx.AppError
			if !errors.As(err, &appErr) || appErr.Status != http.StatusUnprocessableEntity {
				t.Errorf("case %d: expected 422 AppError, got %v", i, err)
			}
		}
	})

	t.Run("JoinRouteRequestDTO defaults y validacion", func(t *testing.T) {
		dto := JoinRouteRequestDTO{}
		if err := dto.Validate(); err != nil {
			t.Fatalf("Validate default failed: %v", err)
		}
		if dto.Asientos != 1 {
			t.Errorf("Asientos = %d, want 1", dto.Asientos)
		}

		samePts := JoinRouteRequestDTO{
			Asientos:      2,
			PuntoRecogida: &chiclayo,
			PuntoDestino:  &chiclayo,
		}
		if err := samePts.Validate(); err == nil {
			t.Fatal("expected validation error when pickup equals dropoff")
		}
	})

	t.Run("AcceptRouteRequestDTO validacion", func(t *testing.T) {
		now := time.Now().UTC()
		valid := AcceptRouteRequestDTO{
			VehiculoID:          uuid.NewString(),
			CapacidadDisponible: 3,
		}
		if err := valid.Validate(now); err != nil {
			t.Fatalf("Validate failed: %v", err)
		}
		if valid.TipoTarifa != tarifaPorKm {
			t.Errorf("TipoTarifa = %q, want %q", valid.TipoTarifa, tarifaPorKm)
		}

		validWithLoc := AcceptRouteRequestDTO{
			VehiculoID:          uuid.NewString(),
			CapacidadDisponible: 2,
			UbicacionConductor:  &chiclayo,
		}
		if err := validWithLoc.Validate(now); err != nil {
			t.Fatalf("Validate with UbicacionConductor failed: %v", err)
		}

		pastSalida := now.Add(-5 * time.Minute).Format(time.RFC3339)
		tooSoonSalida := now.Add(90 * time.Second).Format(time.RFC3339)
		futureSalida := now.Add(15 * time.Minute).Format(time.RFC3339)

		if err := (&AcceptRouteRequestDTO{
			VehiculoID:          uuid.NewString(),
			CapacidadDisponible: 2,
			SalidaProgramadaAt:  &futureSalida,
		}).Validate(now); err != nil {
			t.Fatalf("Validate future salida failed: %v", err)
		}

		for _, tc := range []struct {
			name string
			dto  AcceptRouteRequestDTO
		}{
			{
				name: "por_asiento sin precio",
				dto: AcceptRouteRequestDTO{
					VehiculoID:          uuid.NewString(),
					CapacidadDisponible: 3,
					TipoTarifa:          tarifaPorAsiento,
				},
			},
			{
				name: "salida pasada",
				dto: AcceptRouteRequestDTO{
					VehiculoID:          uuid.NewString(),
					CapacidadDisponible: 2,
					SalidaProgramadaAt:  &pastSalida,
				},
			},
			{
				name: "salida menor a 2 minutos",
				dto: AcceptRouteRequestDTO{
					VehiculoID:          uuid.NewString(),
					CapacidadDisponible: 2,
					SalidaProgramadaAt:  &tooSoonSalida,
				},
			},
			{
				name: "ubicacion conductor latitud NaN",
				dto: AcceptRouteRequestDTO{
					VehiculoID:          uuid.NewString(),
					CapacidadDisponible: 2,
					UbicacionConductor:  &PointDTO{Lat: math.NaN(), Lng: -79.84},
				},
			},
			{
				name: "ubicacion conductor fuera de rango",
				dto: AcceptRouteRequestDTO{
					VehiculoID:          uuid.NewString(),
					CapacidadDisponible: 2,
					UbicacionConductor:  &PointDTO{Lat: -6.77, Lng: 185.0},
				},
			},
		} {
			err := tc.dto.Validate(now)
			var appErr *httpx.AppError
			if !errors.As(err, &appErr) || appErr.Status != http.StatusUnprocessableEntity {
				t.Errorf("%s: expected 422 AppError, got %v", tc.name, err)
			}
		}
	})

	t.Run("ListRouteRequestsQuery validacion y normalizacion", func(t *testing.T) {
		lat := -6.77
		bad := ListRouteRequestsQuery{OriginLat: &lat}
		if err := bad.Validate(); err == nil {
			t.Fatal("expected validation error when origin_lat without origin_lng")
		}

		okQ := ListRouteRequestsQuery{}
		if err := okQ.Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if okQ.RadiusKm != defaultRouteRequestRadiusKm || okQ.Page != 1 || okQ.Limit != defaultLimit {
			t.Fatalf("unexpected defaults: %+v", okQ)
		}
	})
}

type restrictedPassengerAndDriverAuthStore struct{}

func (restrictedPassengerAndDriverAuthStore) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (restrictedPassengerAndDriverAuthStore) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, nil
}

func (restrictedPassengerAndDriverAuthStore) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	if strings.Contains(sql, "usuario_sesion") ||
		strings.Contains(sql, "perfil_conductor") ||
		strings.Contains(sql, "restriccion_preventiva") {
		return boolRow{val: true}
	}
	return boolRow{val: false}
}

func TestRouteRequestRoutesEnforceActiveRestrictions(t *testing.T) {
	mgr, err := auth.NewManager("test-access-secret-at-least-32-bytes", "test-refresh-secret-at-least-32-bytes", 15*time.Minute, time.Hour)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	token, err := mgr.GenerateAccessToken(uuid.New(), uuid.New(), []string{"pasajero", "conductor"}, true, true)
	if err != nil {
		t.Fatalf("GenerateAccessToken: %v", err)
	}

	mw := auth.NewMiddleware(mgr, restrictedPassengerAndDriverAuthStore{})
	h := NewHandler(NewService(nil, Dependencies{Routing: geo.NewMockRoutingProvider()}))
	r := chi.NewRouter()
	r.Route("/api/v1", func(api chi.Router) {
		h.RegisterRoutes(api, mw)
	})

	id := uuid.NewString()
	blocked := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/route-requests"},
		{http.MethodPost, "/api/v1/route-requests/" + id + "/join"},
		{http.MethodPost, "/api/v1/route-requests/" + id + "/accept"},
	}

	for _, tc := range blocked {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`))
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
	}
}

func TestRouteRequestSQLAndModuleBoundaries(t *testing.T) {
	if !strings.Contains(offsetWaitingOrdersSQL, "numero_orden + $2") {
		t.Errorf("offsetWaitingOrdersSQL must offset orden before renumbering: %s", offsetWaitingOrdersSQL)
	}
	if !strings.Contains(renumberWaitingOrdersCTESQL, "ROW_NUMBER()") {
		t.Errorf("renumberWaitingOrdersCTESQL must use ROW_NUMBER(): %s", renumberWaitingOrdersCTESQL)
	}

	// Verificar que ningun archivo de produccion del modulo escriba en tablas de search_bookings.
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	forbiddenWrite := regexp.MustCompile(`(?i)\b(INSERT\s+INTO|UPDATE|DELETE\s+FROM)\s+(reserva|reserva_segmento|reserva_evento)\b`)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, readErr := os.ReadFile(filepath.Clean(name))
		if readErr != nil {
			t.Fatalf("ReadFile(%s): %v", name, readErr)
		}
		if forbiddenWrite.Match(raw) {
			t.Errorf("%s contains forbidden direct write to search_bookings table", name)
		}
	}
}

// Dada una cola parcialmente atendida, solo deben quedar los puntos de quienes esperan.
func TestWaitingRouteIncludesCustomEndpoints(t *testing.T) {
	pickup := geo.Point{Lat: -6.78, Lng: -79.85}
	stop := geo.Point{Lat: -6.8, Lng: -79.89}
	drop := geo.Point{Lat: -6.82, Lng: -79.91}
	rows := []routeRequestPassengerRow{
		{Estado: "aceptado", PuntoRecogida: geo.Point{Lat: -6.79, Lng: -79.86}},
		{Estado: "esperando", PuntoRecogida: pickup, FraccionRecogida: 0.2, PuntoDestino: drop, FraccionDestino: 0.8, PuntoModificacion: &stop, FraccionModificacion: 0.5},
	}
	got := selectRemainingModificationWaypoints(chiclayo.ToGeo(), pimentel.ToGeo(), rows)
	if len(got) != 3 || got[0] != pickup || got[1] != stop || got[2] != drop {
		t.Fatalf("paradas de la cola: %+v", got)
	}
}

// Si OSRM falla, el sistema debe conservar el recorrido anterior.
func TestOperationalRouteDoesNotInventRoads(t *testing.T) {
	s := NewService(nil, Dependencies{Routing: failingRoutingProvider{err: errors.New("sin servicio")}})
	route, err := s.computeRoadRoute(context.Background(), chiclayo.ToGeo(), pimentel.ToGeo(), nil)
	var appErr *httpx.AppError
	if route != nil || !errors.As(err, &appErr) || appErr.Status != 503 {
		t.Fatalf("se esperaba 503, se obtuvo %v, %v", route, err)
	}
}

func TestQueueStopLimits(t *testing.T) {
	stop := geo.Point{Lat: -6.8, Lng: -79.89}
	row := routeRequestPassengerRow{
		FraccionRecogida: 0.3, FraccionDestino: 0.9,
		PuntoModificacion: &stop, FraccionModificacion: 0.6, MaxPointDetourKm: 1.5,
	}
	if err := validateQueueStop(row, 1.5); err != nil {
		t.Fatal(err)
	}
	if validateQueueStop(row, 1.4) == nil {
		t.Fatal("se aceptó un desvío excesivo")
	}
	row.FraccionModificacion = 0.95
	if validateQueueStop(row, 1.5) == nil {
		t.Fatal("se aceptó una parada posterior al descenso")
	}
	row.PuntoModificacion = nil
	row.FraccionDestino = 0.1
	if validateQueueStop(row, 1.5) == nil {
		t.Fatal("se aceptó un tramo en sentido contrario")
	}
}

func TestResolveAcceptDepartureSchedule(t *testing.T) {
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)

	t.Run("sin salida programada ni deseada inicia de inmediato en curso", func(t *testing.T) {
		got, err := resolveAcceptDepartureSchedule(now, nil, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.EstadoInicial != "en_curso" || !got.InicioReal || !got.SalidaProgramada.Equal(now) {
			t.Fatalf("unexpected schedule: %+v", got)
		}
	})

	t.Run("con salida deseada vencida o menor a 2 min inicia en curso", func(t *testing.T) {
		soon := now.Add(90 * time.Second)
		got, err := resolveAcceptDepartureSchedule(now, nil, &soon)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.EstadoInicial != "en_curso" || !got.InicioReal || !got.SalidaProgramada.Equal(now) {
			t.Fatalf("unexpected schedule for soon desired time: %+v", got)
		}

		past := now.Add(-10 * time.Minute)
		gotPast, err := resolveAcceptDepartureSchedule(now, nil, &past)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if gotPast.EstadoInicial != "en_curso" || !gotPast.InicioReal {
			t.Fatalf("unexpected schedule for past desired time: %+v", gotPast)
		}
	})

	t.Run("con salida deseada futura publica viaje programado", func(t *testing.T) {
		desired := now.Add(20 * time.Minute)
		blank := "   "
		got, err := resolveAcceptDepartureSchedule(now, &blank, &desired)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.EstadoInicial != "publicado" || got.InicioReal || !got.SalidaProgramada.Equal(desired) {
			t.Fatalf("unexpected schedule for future desired time: %+v", got)
		}
	})

	t.Run("salida explicita futura del conductor prevalece sobre deseada", func(t *testing.T) {
		desired := now.Add(20 * time.Minute)
		explicitTime := now.Add(45 * time.Minute)
		explicitStr := explicitTime.Format(time.RFC3339)
		got, err := resolveAcceptDepartureSchedule(now, &explicitStr, &desired)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.EstadoInicial != "publicado" || got.InicioReal || !got.SalidaProgramada.Equal(explicitTime) {
			t.Fatalf("unexpected schedule for explicit future time: %+v", got)
		}
	})

	t.Run("salida explicita pasada o no futura falla con 422", func(t *testing.T) {
		past := now.Add(-2 * time.Minute).Format(time.RFC3339)
		_, err := resolveAcceptDepartureSchedule(now, &past, nil)
		var appErr *httpx.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 Validation error, got %v", err)
		}
	})

	t.Run("AcceptRouteRequestResultDTO serializa estado_viaje, salida_programada_at e inicio_real_at", func(t *testing.T) {
		inicio := now.Format(time.RFC3339)
		raw, err := json.Marshal(AcceptRouteRequestResultDTO{
			ViajeID:             uuid.NewString(),
			CodigoViaje:         "VJ-100",
			EstadoViaje:         "en_curso",
			SalidaProgramadaAt:  inicio,
			InicioRealAt:        &inicio,
			SolicitudRutaID:     uuid.NewString(),
			EstadoSolicitudRuta: "completada",
			GeoJSONOperativa:    json.RawMessage(`{"type":"LineString","coordinates":[[-79.84,-6.77],[-79.93,-6.83]]}`),
		})
		if err != nil {
			t.Fatalf("marshal failed: %v", err)
		}
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if payload["estado_viaje"] != "en_curso" || payload["salida_programada_at"] != inicio || payload["inicio_real_at"] != inicio {
			t.Fatalf("unexpected serialized payload: %+v", payload)
		}
	})
}
