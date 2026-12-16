package routestrips

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

// Coordenadas reales usadas en las pruebas: Chiclayo centro y Pimentel.
var (
	chiclayo = PointDTO{Lat: -6.7714, Lng: -79.8409, Nombre: "Chiclayo Centro"}
	pimentel = PointDTO{Lat: -6.8370, Lng: -79.9340, Nombre: "Pimentel"}
)

// failingRoutingProvider simula un proveedor de ruteo caido.
type failingRoutingProvider struct{ err error }

func (f failingRoutingProvider) ComputeRoute(context.Context, geo.Point, geo.Point, []geo.Point) (*geo.RouteGeometry, error) {
	return nil, f.err
}

func newServiceWithMock() *Service {
	return NewService(nil, Dependencies{Routing: geo.NewMockRoutingProvider()})
}

func TestPreviewRouteDevuelvePolilineaYMetricas(t *testing.T) {
	svc := newServiceWithMock()

	out, err := svc.PreviewRoute(context.Background(), PreviewRouteRequest{
		Origen:  chiclayo,
		Destino: pimentel,
	})
	if err != nil {
		t.Fatalf("PreviewRoute devolvio error: %v", err)
	}

	if out.DistanciaKm <= 0 {
		t.Errorf("distancia_km = %v, se esperaba un valor mayor que cero", out.DistanciaKm)
	}
	if out.DuracionMin <= 0 {
		t.Errorf("duracion_min = %v, se esperaba un valor mayor que cero", out.DuracionMin)
	}
	if out.GeoJSON == nil {
		t.Error("geojson vino vacio")
	}
}

func TestPreviewRouteRechazaCoordenadasInvalidas(t *testing.T) {
	casos := map[string]PreviewRouteRequest{
		"latitud fuera de rango":  {Origen: PointDTO{Lat: 95, Lng: -79.84}, Destino: pimentel},
		"longitud fuera de rango": {Origen: chiclayo, Destino: PointDTO{Lat: -6.83, Lng: 200}},
		"origen sin coordenadas":  {Origen: PointDTO{}, Destino: pimentel},
		"origen igual al destino": {Origen: chiclayo, Destino: chiclayo},
	}

	for nombre, req := range casos {
		t.Run(nombre, func(t *testing.T) {
			err := req.Validate()
			if err == nil {
				t.Fatal("se esperaba un error de validacion y no hubo ninguno")
			}

			var appErr *httpx.AppError
			if !errors.As(err, &appErr) {
				t.Fatalf("el error no es *httpx.AppError: %T", err)
			}
			if appErr.Status != http.StatusUnprocessableEntity {
				t.Errorf("status = %d, se esperaba 422", appErr.Status)
			}
		})
	}
}

func TestPreviewRouteConProveedorCaidoDevuelve503(t *testing.T) {
	svc := NewService(nil, Dependencies{Routing: failingRoutingProvider{err: errors.New("osrm no responde")}})

	_, err := svc.PreviewRoute(context.Background(), PreviewRouteRequest{
		Origen:  chiclayo,
		Destino: pimentel,
	})
	if err == nil {
		t.Fatal("se esperaba un error y la llamada fue exitosa")
	}

	var appErr *httpx.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("el error no es *httpx.AppError: %T", err)
	}
	if appErr.Status != http.StatusServiceUnavailable {
		t.Errorf("status = %d, se esperaba 503", appErr.Status)
	}
	if appErr.Code != "ROUTING_UNAVAILABLE" {
		t.Errorf("code = %q, se esperaba ROUTING_UNAVAILABLE", appErr.Code)
	}
}

// El orden de coordenadas es el error clasico con PostGIS y OSRM: se verifica
// que la latitud y la longitud no se inviertan en el camino.
func TestPointToEWKTUsaLongitudPrimero(t *testing.T) {
	ewkt := geo.PointToEWKT(chiclayo.ToGeo())

	if !strings.Contains(ewkt, "-79.84") {
		t.Fatalf("EWKT = %q, deberia contener la longitud -79.84 primero", ewkt)
	}
	lngIdx := strings.Index(ewkt, "-79.84")
	latIdx := strings.Index(ewkt, "-6.77")
	if latIdx >= 0 && lngIdx > latIdx {
		t.Errorf("EWKT = %q: la longitud debe ir antes que la latitud", ewkt)
	}
}

func TestHandlerPreviewRouteRespondeEnvelope(t *testing.T) {
	h := NewHandler(newServiceWithMock())

	body := `{"origen":{"lat":-6.7714,"lng":-79.8409},"destino":{"lat":-6.8370,"lng":-79.9340}}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/routes/preview", strings.NewReader(body))
	rec := httptest.NewRecorder()

	h.handlePreviewRoute(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, se esperaba 200. Cuerpo: %s", rec.Code, rec.Body.String())
	}

	var envelope struct {
		Success bool `json:"success"`
		Data    struct {
			DistanciaKm float64 `json:"distancia_km"`
			DuracionMin int     `json:"duracion_min"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("no se pudo leer el envelope: %v", err)
	}
	if !envelope.Success {
		t.Error("success = false, se esperaba true")
	}
	if envelope.Data.DistanciaKm <= 0 {
		t.Errorf("distancia_km = %v, se esperaba un valor mayor que cero", envelope.Data.DistanciaKm)
	}
}

func TestHandlerPreviewRouteRechazaJSONInvalido(t *testing.T) {
	h := NewHandler(newServiceWithMock())

	req := httptest.NewRequest(http.MethodPost, "/api/v1/routes/preview", strings.NewReader("{no es json"))
	rec := httptest.NewRecorder()

	h.handlePreviewRoute(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, se esperaba 400. Cuerpo: %s", rec.Code, rec.Body.String())
	}
}

func TestRouteOwnershipSQLChecksCreator(t *testing.T) {
	if !strings.Contains(selectRouteDistanceSQL, "creado_por = $2") {
		t.Errorf("selectRouteDistanceSQL must filter by creado_por: %s", selectRouteDistanceSQL)
	}
	if !strings.Contains(insertTripSQL, "r.creado_por = $1") {
		t.Errorf("insertTripSQL must filter by r.creado_por = $1: %s", insertTripSQL)
	}
}

type spyNotifier struct {
	contracts.NotificationPort
	cmds []contracts.NotifyCmd
}

func (s *spyNotifier) Notify(_ context.Context, cmd contracts.NotifyCmd) error {
	s.cmds = append(s.cmds, cmd)
	return nil
}

type staticRoutingProvider struct {
	geom *geo.RouteGeometry
}

func (s staticRoutingProvider) ComputeRoute(context.Context, geo.Point, geo.Point, []geo.Point) (*geo.RouteGeometry, error) {
	return s.geom, nil
}

func TestGeoJSONRawMessageSerializationAndValidation(t *testing.T) {
	rawGeo := []byte(`{"type":"LineString","coordinates":[[-79.8409,-6.7714],[-79.934,-6.837]]}`)
	sourceCopy := bytes.Clone(rawGeo)
	svc := NewService(nil, Dependencies{
		Routing: staticRoutingProvider{
			geom: &geo.RouteGeometry{
				GeoJSON:     sourceCopy,
				DistanceKm:  14.2,
				DurationMin: 22,
			},
		},
	})

	previewOut, err := svc.PreviewRoute(context.Background(), PreviewRouteRequest{
		Origen:  chiclayo,
		Destino: pimentel,
	})
	if err != nil {
		t.Fatalf("PreviewRoute failed: %v", err)
	}
	// Mutating the provider buffer must not alter the cloned response.
	sourceCopy[0] = 'X'

	if string(previewOut.GeoJSON) != string(rawGeo) {
		t.Fatalf("PreviewRoute GeoJSON = %s, want %s", previewOut.GeoJSON, rawGeo)
	}

	previewJSON, err := json.Marshal(previewOut)
	if err != nil {
		t.Fatalf("json.Marshal(PreviewRouteResponse) failed: %v", err)
	}

	clonedForCreate, err := cloneValidGeoJSON(rawGeo)
	if err != nil {
		t.Fatalf("cloneValidGeoJSON failed: %v", err)
	}
	createOut := &CreateRouteResponse{
		ID:            uuid.NewString(),
		Nombre:        "Chiclayo - Pimentel",
		OrigenNombre:  chiclayo.Nombre,
		DestinoNombre: pimentel.Nombre,
		DistanciaKm:   previewOut.DistanciaKm,
		DuracionMin:   previewOut.DuracionMin,
		Puntos:        []RoutePointResponse{},
		GeoJSON:       clonedForCreate,
		CreatedAt:     "2026-12-08T12:00:00Z",
	}
	createJSON, err := json.Marshal(createOut)
	if err != nil {
		t.Fatalf("json.Marshal(CreateRouteResponse) failed: %v", err)
	}

	wantSubstr := `"geojson":` + string(rawGeo)
	if !strings.Contains(string(previewJSON), wantSubstr) {
		t.Fatalf("preview JSON = %s, want substring %s", previewJSON, wantSubstr)
	}
	if !strings.Contains(string(createJSON), wantSubstr) {
		t.Fatalf("create JSON = %s, want substring %s", createJSON, wantSubstr)
	}

	var previewParsed, createParsed map[string]json.RawMessage
	if err := json.Unmarshal(previewJSON, &previewParsed); err != nil {
		t.Fatalf("unmarshal previewJSON: %v", err)
	}
	if err := json.Unmarshal(createJSON, &createParsed); err != nil {
		t.Fatalf("unmarshal createJSON: %v", err)
	}
	if !bytes.Equal(previewParsed["geojson"], createParsed["geojson"]) {
		t.Fatalf("geojson mismatch between PreviewRoute and CreateRoute: %s vs %s", previewParsed["geojson"], createParsed["geojson"])
	}

	badSvc := NewService(nil, Dependencies{
		Routing: staticRoutingProvider{
			geom: &geo.RouteGeometry{
				GeoJSON:     []byte(`{invalid-geojson`),
				DistanceKm:  10,
				DurationMin: 15,
			},
		},
	})
	_, err = badSvc.PreviewRoute(context.Background(), PreviewRouteRequest{
		Origen:  chiclayo,
		Destino: pimentel,
	})
	var appErr *httpx.AppError
	if !errors.As(err, &appErr) || appErr.Status != http.StatusInternalServerError {
		t.Fatalf("expected 500 AppError for invalid geojson, got %v", err)
	}
}

func TestBuildRejectNotificationAndNotifyDelivery(t *testing.T) {
	pasajeroID := uuid.New()
	viajeID := uuid.New()
	solicitudID := uuid.New()

	cmd := buildRejectNotification(pasajeroID, viajeID, solicitudID, "Ruta sin cupo")
	if cmd.UserID != pasajeroID || cmd.Category != categoriaReserva || !cmd.SendPush {
		t.Fatalf("unexpected notification header: %+v", cmd)
	}
	if !strings.Contains(cmd.Message, "Ruta sin cupo") {
		t.Fatalf("expected reason in message, got %q", cmd.Message)
	}
	if cmd.Data["solicitud_id"] != solicitudID.String() || cmd.Data["viaje_id"] != viajeID.String() {
		t.Fatalf("unexpected notification data: %+v", cmd.Data)
	}

	spy := &spyNotifier{}
	svc := NewService(nil, Dependencies{Notification: spy})
	svc.notify(context.Background(), cmd)
	if len(spy.cmds) != 1 || spy.cmds[0].UserID != pasajeroID {
		t.Fatalf("expected 1 notification sent, got %+v", spy.cmds)
	}
}

func TestCreateTripRequestValidateImmediateAndScheduled(t *testing.T) {
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	tarifa := 2.0
	baseReq := CreateTripRequest{
		RutaID:         uuid.NewString(),
		VehiculoID:     uuid.NewString(),
		CapacidadTotal: 3,
		TipoTarifa:     tarifaPorKm,
		TarifaKm:       &tarifa,
	}

	t.Run("salida inmediata con bandera true y sin hora es valida", func(t *testing.T) {
		req := baseReq
		req.SalidaInmediata = true
		req.UbicacionConductor = &chiclayo
		if err := req.Validate(now); err != nil {
			t.Fatalf("Validate immediate failed: %v", err)
		}
	})

	t.Run("salida sin hora programada es valida como salida inmediata", func(t *testing.T) {
		req := baseReq
		req.SalidaProgramadaAt = "   "
		if err := req.Validate(now); err != nil {
			t.Fatalf("Validate blank salida failed: %v", err)
		}
	})

	t.Run("salida inmediata true ignora hora vacia o pasada", func(t *testing.T) {
		req := baseReq
		req.SalidaInmediata = true
		req.SalidaProgramadaAt = now.Add(-10 * time.Minute).Format(time.RFC3339)
		if err := req.Validate(now); err != nil {
			t.Fatalf("Validate immediate with past timestamp failed: %v", err)
		}
	})

	t.Run("salida programada futura es valida", func(t *testing.T) {
		req := baseReq
		req.SalidaProgramadaAt = now.Add(30 * time.Minute).Format(time.RFC3339)
		if err := req.Validate(now); err != nil {
			t.Fatalf("Validate scheduled failed: %v", err)
		}
	})

	t.Run("salida programada pasada o invalida falla con 422", func(t *testing.T) {
		for _, badSalida := range []string{
			"no-es-rfc3339",
			now.Add(-1 * time.Minute).Format(time.RFC3339),
			now.Add(31 * 24 * time.Hour).Format(time.RFC3339),
		} {
			req := baseReq
			req.SalidaProgramadaAt = badSalida
			err := req.Validate(now)
			var appErr *httpx.AppError
			if !errors.As(err, &appErr) || appErr.Status != http.StatusUnprocessableEntity {
				t.Errorf("salida %q: expected 422 AppError, got %v", badSalida, err)
			}
		}
	})

	t.Run("ubicacion_conductor invalida falla con 422", func(t *testing.T) {
		for _, pt := range []PointDTO{
			{Lat: math.NaN(), Lng: -79.84},
			{Lat: -6.77, Lng: -181},
			{Lat: 0, Lng: 0},
		} {
			req := baseReq
			req.SalidaInmediata = true
			p := pt
			req.UbicacionConductor = &p
			err := req.Validate(now)
			var appErr *httpx.AppError
			if !errors.As(err, &appErr) || appErr.Status != http.StatusUnprocessableEntity {
				t.Errorf("ubicacion %+v: expected 422 AppError, got %v", pt, err)
			}
		}
	})
}

func TestResolveCreateTripScheduleAndDriverTripMapping(t *testing.T) {
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)

	t.Run("resolveCreateTripSchedule inmediata vs programada", func(t *testing.T) {
		salida, estado, inicioReal, ubicacion, err := resolveCreateTripSchedule(now, CreateTripRequest{
			SalidaInmediata:    true,
			UbicacionConductor: &chiclayo,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if estado != "en_curso" || !inicioReal || !salida.Equal(now) || ubicacion == nil || ubicacion.Lat != chiclayo.Lat {
			t.Fatalf("unexpected immediate schedule: salida=%v estado=%q inicioReal=%v ubic=%+v", salida, estado, inicioReal, ubicacion)
		}

		future := now.Add(2 * time.Hour)
		salida2, estado2, inicioReal2, ubicacion2, err2 := resolveCreateTripSchedule(now, CreateTripRequest{
			SalidaProgramadaAt: future.Format(time.RFC3339),
		})
		if err2 != nil {
			t.Fatalf("unexpected error: %v", err2)
		}
		if estado2 != "publicado" || inicioReal2 || !salida2.Equal(future) || ubicacion2 != nil {
			t.Fatalf("unexpected scheduled result: salida=%v estado=%q inicioReal=%v ubic=%+v", salida2, estado2, inicioReal2, ubicacion2)
		}
	})

	t.Run("mapDriverTripResponse incluye inicio_real_at y coordenadas", func(t *testing.T) {
		tripID := uuid.New()
		rutaID := uuid.New()
		inicio := now.Add(5 * time.Minute)
		cLat, cLng := -6.78, -79.85
		oLat, oLng := -6.77, -79.84
		dLat, dLng := -6.83, -79.93

		dto := mapDriverTripResponse(driverTripRow{
			ID:                   tripID,
			Codigo:               "VJ-200",
			Estado:               "en_curso",
			RutaID:               rutaID,
			RutaNombre:           "Chiclayo - Pimentel",
			OrigenNombre:         "Chiclayo",
			DestinoNombre:        "Pimentel",
			SalidaProgramadaAt:   now,
			InicioRealAt:         &inicio,
			CapacidadTotal:       4,
			AsientosOcupados:     1,
			TipoTarifa:           tarifaPorKm,
			TarifaKm:             2.0,
			DistanciaOperativaKm: 12.5,
			ConductorLat:         &cLat,
			ConductorLng:         &cLng,
			OrigenLat:            &oLat,
			OrigenLng:            &oLng,
			DestinoLat:           &dLat,
			DestinoLng:           &dLng,
			CreatedAt:            now,
		})

		if dto.InicioRealAt == nil || *dto.InicioRealAt != inicio.Format(time.RFC3339) {
			t.Fatalf("InicioRealAt = %v, want %s", dto.InicioRealAt, inicio.Format(time.RFC3339))
		}
		if dto.AsientosDisponibles != 3 {
			t.Fatalf("AsientosDisponibles = %d, want 3", dto.AsientosDisponibles)
		}
		if dto.ConductorLat == nil || *dto.ConductorLat != cLat || dto.ConductorLng == nil || *dto.ConductorLng != cLng {
			t.Fatalf("unexpected conductor coords: (%v, %v)", dto.ConductorLat, dto.ConductorLng)
		}
		if dto.OrigenLat == nil || *dto.OrigenLat != oLat || dto.OrigenLng == nil || *dto.OrigenLng != oLng {
			t.Fatalf("unexpected origen coords: (%v, %v)", dto.OrigenLat, dto.OrigenLng)
		}
		if dto.DestinoLat == nil || *dto.DestinoLat != dLat || dto.DestinoLng == nil || *dto.DestinoLng != dLng {
			t.Fatalf("unexpected destino coords: (%v, %v)", dto.DestinoLat, dto.DestinoLng)
		}

		raw, err := json.Marshal(dto)
		if err != nil {
			t.Fatalf("marshal failed: %v", err)
		}
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		for _, key := range []string{"inicio_real_at", "conductor_lat", "conductor_lng", "origen_lat", "origen_lng", "destino_lat", "destino_lng"} {
			if _, ok := payload[key]; !ok {
				t.Errorf("missing JSON key %q in DriverTripResponse: %s", key, raw)
			}
		}
	})

	t.Run("SQL de insertTrip y listDriverTrips incluye columnas nuevas", func(t *testing.T) {
		for _, frag := range []string{"estado", "inicio_real_at", "ultima_ubicacion", "ultima_ubicacion_at", "ST_StartPoint(r.geometria::geometry)"} {
			if !strings.Contains(insertTripSQL, frag) {
				t.Errorf("insertTripSQL missing %q", frag)
			}
		}
		for _, frag := range []string{"v.inicio_real_at", "ST_Y(v.ultima_ubicacion::geometry)", "ST_X(v.ultima_ubicacion::geometry)", "ST_StartPoint(COALESCE(v.ruta_operativa, r.geometria)::geometry)", "ST_EndPoint(COALESCE(v.ruta_operativa, r.geometria)::geometry)"} {
			if !strings.Contains(listDriverTripsSQL, frag) {
				t.Errorf("listDriverTripsSQL missing %q", frag)
			}
		}
	})
}
