package routestrips

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
)

func TestNearbyRequestFilters(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string
		bad  bool
	}{
		{"trazado de Chiclayo a Pimentel", "-79.84,-6.77;-79.89,-6.80;-79.93,-6.83", false},
		{"un solo punto", "-79.84,-6.77", true},
		{"puntos idénticos", "-79.84,-6.77;-79.84,-6.77", true},
		{"latitud inválida", "-79.84,-6.77;-79.89,-96.80", true},
		{"no finito", "-79.84,-6.77;NaN,-6.80", true},
		{"demasiados puntos", strings.Repeat("-79.84,-6.77;", 80) + "-79.89,-6.80", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/route-requests?radius_km=1.5&driver_path="+url.QueryEscape(tc.path), nil)
			q, err := parseListRouteRequestsQuery(r)
			if err == nil {
				err = q.Validate()
			}
			if (err != nil) != tc.bad {
				t.Fatalf("validación inesperada: %v", err)
			}
			if tc.bad {
				return
			}
			where, order, args := buildListRouteRequestsFilter(uuid.New(), q, []any{uuid.New()})
			if len(args) != 3 || args[1] != "SRID=4326;LINESTRING(-79.84 -6.77, -79.89 -6.8, -79.93 -6.83)" || args[2] != 1500.0 {
				t.Fatalf("orden de coordenadas o radio incorrecto: %v", args)
			}
			if strings.Count(where, "ST_LineLocatePoint") != 2 || strings.Count(where, "ST_DWithin") != 3 || !strings.Contains(where, "ST_DWithin(sr.ruta_actual, ST_GeogFromText($2::text), $3::double precision)") || !strings.Contains(order, "ST_Distance") || strings.Contains(where, "-79.84") {
				t.Fatalf("faltan filtros parametrizados de sentido, prefiltro GIST o distancia: %s / %s", where, order)
			}
		})
	}
}

func TestRequestSearchUsesBothPinsInTravelOrder(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/route-requests?origin_lat=-6.77&origin_lng=-79.84&dest_lat=-6.83&dest_lng=-79.93", nil)
	q, err := parseListRouteRequestsQuery(r)
	if err != nil || q.Validate() != nil {
		t.Fatal("filtro de puntos inválido")
	}
	where, order, _ := buildListRouteRequestsFilter(uuid.New(), q, nil)
	if strings.Count(where, "ST_DWithin") != 2 || strings.Count(where, "ST_LineLocatePoint") != 2 || !strings.Contains(where, " < ") || strings.Count(order, "ST_Distance") != 2 {
		t.Fatalf("faltan filtros para origen y destino: %s / %s", where, order)
	}
}

func TestPreviewAcceptsPassengerStopsWithoutRaisingPublicationLimit(t *testing.T) {
	origin := PointDTO{Lat: -6.77, Lng: -79.84}
	dest := PointDTO{Lat: -6.83, Lng: -79.93}
	preview := PreviewRouteRequest{Origen: origin, Destino: dest}
	for i := 1; i <= 32; i++ {
		preview.Waypoints = append(preview.Waypoints, PointDTO{Lat: -6.77, Lng: -79.84 - float64(i)/1000})
	}
	if err := preview.Validate(); err != nil {
		t.Fatalf("previsualización con hasta 32 puntos: %v", err)
	}
	preview.Waypoints = append(preview.Waypoints, origin)
	if preview.Validate() == nil || maxWaypoints != 8 {
		t.Fatal("límites de previsualización o alta incorrectos")
	}
}

func TestDriverPathFilterPrefilterAndMineEdgeCases(t *testing.T) {
	viewerID := uuid.New()
	q := ListRouteRequestsQuery{
		Mine:           true,
		RadiusKm:       2.5,
		DriverPathEWKT: "SRID=4326;LINESTRING(-77.03 -12.12, -77.04 -12.09)",
	}
	where, order, args := buildListRouteRequestsFilter(viewerID, q, []any{viewerID})
	if len(args) != 4 {
		t.Fatalf("se esperaban 4 parametros, se obtuvieron %d: %v", len(args), args)
	}
	if !strings.Contains(where, "sr.creador_id = $2") ||
		!strings.Contains(where, "ST_DWithin(sr.ruta_actual, ST_GeogFromText($3::text), $4::double precision)") ||
		!strings.Contains(where, "ST_DWithin(ST_GeogFromText($3::text), sr.origen_ubicacion, $4::double precision)") ||
		!strings.Contains(where, "ST_DWithin(ST_GeogFromText($3::text), sr.destino_ubicacion, $4::double precision)") {
		t.Fatalf("clausula where inesperada para mine + driver_path: %s", where)
	}
	if !strings.Contains(order, "ST_Distance(ST_GeogFromText($3::text), sr.origen_ubicacion)") {
		t.Fatalf("orden inesperado para driver_path: %s", order)
	}

	// Solo punto de origen sin destino no debe exigir ST_LineLocatePoint ni prefiltro driver_path.
	lat, lng := -12.12, -77.03
	pointOnly := ListRouteRequestsQuery{
		RadiusKm:  1.0,
		OriginLat: &lat,
		OriginLng: &lng,
	}
	wherePts, _, argsPts := buildListRouteRequestsFilter(viewerID, pointOnly, nil)
	if strings.Contains(wherePts, "ST_LineLocatePoint") || strings.Count(wherePts, "ST_DWithin") != 1 || len(argsPts) != 3 {
		t.Fatalf("filtro inesperado para solo origen: where=%s args=%v", wherePts, argsPts)
	}
}

func TestOrderOperationalStopsDeterminismAndDeduplication(t *testing.T) {
	origin := geo.Point{Lat: -12.1191, Lng: -77.0290}
	dest := geo.Point{Lat: -12.0942, Lng: -77.0365}
	startExt := geo.Point{Lat: -12.1250, Lng: -77.0270}
	midA := geo.Point{Lat: -12.1120, Lng: -77.0310}
	midDup := geo.Point{Lat: -12.11205, Lng: -77.03105}
	midB := geo.Point{Lat: -12.1020, Lng: -77.0340}
	endExt := geo.Point{Lat: -12.0880, Lng: -77.0390}

	stops := []operationalStopPoint{
		{Tipo: paradaTipoDestino, Point: dest, Fraccion: 1, Orden: 99},
		{Tipo: "descenso", Point: endExt, Fraccion: 1, DesvioKm: 0.4, Orden: 5},
		{Tipo: "recogida", Point: midB, Fraccion: 0.7, DesvioKm: 0.1, Orden: 4},
		{Tipo: "recogida", Point: midDup, Fraccion: 0.31, DesvioKm: 0.1, Orden: 3},
		{Tipo: paradaTipoBase, Point: midA, Fraccion: 0.3, DesvioKm: 0, Orden: 2},
		{Tipo: "recogida", Point: startExt, Fraccion: 0, DesvioKm: 0.4, Orden: 1},
		{Tipo: paradaTipoOrigen, Point: origin, Fraccion: 0, Orden: 0},
	}

	gotOrigin, gotDest, waypoints := orderOperationalStops(stops)
	if gotOrigin != origin || gotDest != dest {
		t.Fatalf("extremos inesperados: origin=%+v dest=%+v", gotOrigin, gotDest)
	}
	want := []geo.Point{startExt, midA, midB, endExt}
	if len(waypoints) != len(want) {
		t.Fatalf("se esperaban %d waypoints tras deduplicar, se obtuvieron %d: %+v", len(want), len(waypoints), waypoints)
	}
	for i := range want {
		if waypoints[i] != want[i] {
			t.Fatalf("waypoint[%d] = %+v, se esperaba %+v", i, waypoints[i], want[i])
		}
	}

	// Caso limite con un solo punto o lista vacia.
	o1, d1, w1 := orderOperationalStops([]operationalStopPoint{{Tipo: paradaTipoOrigen, Point: origin}})
	if o1 != origin || d1 != origin || len(w1) != 0 {
		t.Fatalf("caso 1 parada inesperado: o=%+v d=%+v w=%+v", o1, d1, w1)
	}
	o0, d0, w0 := orderOperationalStops(nil)
	if o0 != (geo.Point{}) || d0 != (geo.Point{}) || len(w0) != 0 {
		t.Fatalf("caso 0 paradas inesperado: o=%+v d=%+v w=%+v", o0, d0, w0)
	}
}
