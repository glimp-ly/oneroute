package searchbookings

import (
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
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
)

func TestQuotePrice(t *testing.T) {
	cases := []struct {
		name          string
		tipoTarifa    string
		tarifaKm      float64
		precioAsiento float64
		distKm        float64
		fracInicio    float64
		fracFin       float64
		seats         int
		wantUnit      float64
		wantTotal     float64
	}{
		{
			name:          "por_asiento completo",
			tipoTarifa:    "por_asiento",
			tarifaKm:      2.0,
			precioAsiento: 24.0,
			distKm:        5.8,
			fracInicio:    0.0,
			fracFin:       1.0,
			seats:         1,
			wantUnit:      24.0,
			wantTotal:     24.0,
		},
		{
			name:          "por_asiento mitad de ruta con 2 asientos",
			tipoTarifa:    "por_asiento",
			tarifaKm:      2.0,
			precioAsiento: 24.0,
			distKm:        2.9,
			fracInicio:    0.25,
			fracFin:       0.75,
			seats:         2,
			wantUnit:      12.0,
			wantTotal:     24.0,
		},
		{
			name:          "por_km multiplica distancia por tarifa",
			tipoTarifa:    "por_km",
			tarifaKm:      2.5,
			precioAsiento: 20.0,
			distKm:        4.2,
			fracInicio:    0.1,
			fracFin:       0.6,
			seats:         3,
			wantUnit:      10.5,
			wantTotal:     31.5,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u, tot := QuotePrice(tc.tipoTarifa, tc.tarifaKm, tc.precioAsiento, tc.distKm, tc.fracInicio, tc.fracFin, tc.seats)
			if math.Abs(u-tc.wantUnit) > 0.001 || math.Abs(tot-tc.wantTotal) > 0.001 {
				t.Fatalf("got (%v, %v), want (%v, %v)", u, tot, tc.wantUnit, tc.wantTotal)
			}
		})
	}
}

func TestParseSearchTripsQuery(t *testing.T) {
	t.Run("sin coordenadas aplica defaults", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/trips/search?seats=2", nil)
		q, err := ParseSearchTripsQuery(req)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if q.HasSpatial || q.Seats != 2 || q.Page != 1 || q.Limit != defaultSearchLimit {
			t.Fatalf("unexpected query: %+v", q)
		}
	})

	t.Run("con 4 coordenadas habilita modo espacial", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/trips/search?origin_lat=-12.1191&origin_lng=-77.0290&dest_lat=-12.0942&dest_lng=-77.0365&seats=1&date=2026-12-02", nil)
		q, err := ParseSearchTripsQuery(req)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if !q.HasSpatial || q.Date != "2026-12-02" {
			t.Fatalf("unexpected spatial query: %+v", q)
		}
	})

	t.Run("coordenadas incompletas fallan con validacion", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/trips/search?origin_lat=-12.1191", nil)
		if _, err := ParseSearchTripsQuery(req); err == nil {
			t.Fatal("expected error for partial coordinates")
		}
	})

	t.Run("fecha invalida falla", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/trips/search?date=02-12-2026", nil)
		if _, err := ParseSearchTripsQuery(req); err == nil {
			t.Fatal("expected error for invalid date format")
		}
	})
}

func TestDTOValidations(t *testing.T) {
	if err := (QuoteRequest{
		Recogida: PointInput{Lat: -12.1191, Lng: -77.0290, Nombre: "Miraflores"},
		Destino:  PointInput{Lat: -12.0942, Lng: -77.0365, Nombre: "San Isidro"},
		Asientos: 1,
	}).Validate(); err != nil {
		t.Fatalf("valid QuoteRequest failed: %v", err)
	}

	if err := (ModifySeatsRequest{Asientos: 0}).Validate(); err == nil {
		t.Fatal("expected validation error for 0 seats")
	}
}

func TestMapPgErrorDeadlockAndDTOJSONFields(t *testing.T) {
	mapped := db.MapPgError(&pgconn.PgError{Code: "40P01"})
	var pgApp *db.PgAppError
	if !errors.As(mapped, &pgApp) {
		t.Fatalf("expected *db.PgAppError, got %T", mapped)
	}
	if pgApp.Status != http.StatusConflict || pgApp.Code != "CONCURRENCY_CONFLICT" {
		t.Fatalf("unexpected mapped deadlock error: %+v", pgApp)
	}

	rawTrip, err := json.Marshal(SearchTripItem{
		ViajeID:             "trip-1",
		PrecioUnitarioTramo: 12.5,
		PrecioEstimadoTramo: 25.0,
	})
	if err != nil {
		t.Fatalf("marshal SearchTripItem failed: %v", err)
	}
	var tripMap map[string]any
	if err := json.Unmarshal(rawTrip, &tripMap); err != nil {
		t.Fatalf("unmarshal SearchTripItem failed: %v", err)
	}
	if tripMap["precio_unitario_tramo"] != 12.5 {
		t.Fatalf("missing or wrong precio_unitario_tramo: %+v", tripMap)
	}

	solID := "sol-1"
	rawRes, err := json.Marshal(ReservationItemDTO{
		ID:          "res-1",
		SolicitudID: &solID,
	})
	if err != nil {
		t.Fatalf("marshal ReservationItemDTO failed: %v", err)
	}
	var resMap map[string]any
	if err := json.Unmarshal(rawRes, &resMap); err != nil {
		t.Fatalf("unmarshal ReservationItemDTO failed: %v", err)
	}
	if resMap["solicitud_id"] != "sol-1" {
		t.Fatalf("missing or wrong solicitud_id: %+v", resMap)
	}
}

func TestIsReservaHoldExpired(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	past := now.Add(-1 * time.Second)
	exact := now
	future := now.Add(30 * time.Second)

	cases := []struct {
		name   string
		estado string
		exp    *time.Time
		want   bool
	}{
		{"expired hold", "esperando_pasajero", &past, true},
		{"boundary exact expiry", "esperando_pasajero", &exact, true},
		{"active hold", "esperando_pasajero", &future, false},
		{"nil hold expiry", "esperando_pasajero", nil, false},
		{"confirmed ignores old hold timestamp", "confirmada", &past, false},
		{"in progress ignores old hold timestamp", "en_curso", &past, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isReservaHoldExpired(tc.estado, tc.exp, now); got != tc.want {
				t.Fatalf("isReservaHoldExpired(%q, %v, %v) = %v, want %v", tc.estado, tc.exp, now, got, tc.want)
			}
		})
	}
}

func TestRepositorySQLFixes(t *testing.T) {
	if !strings.Contains(hasActiveReservaForTripSQL, "(estado <> 'esperando_pasajero' OR hold_expira_at IS NULL OR hold_expira_at > NOW())") {
		t.Errorf("hasActiveReservaForTripSQL must ignore expired holds: %s", hasActiveReservaForTripSQL)
	}
	if !strings.Contains(syncReservaSegmentosInsertSQL, "COALESCE(vs.fraccion_inicio, 0) < $4") ||
		!strings.Contains(syncReservaSegmentosInsertSQL, "COALESCE(vs.fraccion_fin, 1) > $3") {
		t.Errorf("syncReservaSegmentosInsertSQL must use interval overlap: %s", syncReservaSegmentosInsertSQL)
	}

	if strings.Contains(listSearchSpatialSQL, "AT TIME ZONE") {
		t.Errorf("listSearchSpatialSQL must use SARGable range instead of AT TIME ZONE")
	}
	if !strings.Contains(listSearchSpatialSQL, "($6::timestamptz IS NULL OR (v.salida_programada_at >= $6 AND v.salida_programada_at < $7))") {
		t.Errorf("listSearchSpatialSQL missing SARGable timestamptz range predicate")
	}
	if !strings.Contains(listSearchSpatialSQL, "ST_DWithin(v.ruta_operativa, pts.pickup_geog, 50000.0)") ||
		!strings.Contains(listSearchSpatialSQL, "ST_DWithin(v.ruta_operativa, pts.dropoff_geog, 50000.0)") {
		t.Errorf("listSearchSpatialSQL missing constant 50km GIST prefilter")
	}
	if !strings.Contains(listSearchSpatialSQL, "geo_matched AS (") ||
		!strings.Contains(listSearchSpatialSQL, "LEAST(g.p_frac, g.d_frac)") ||
		!strings.Contains(listSearchSpatialSQL, "GREATEST(g.p_frac, g.d_frac)") {
		t.Errorf("listSearchSpatialSQL must reuse projected p_frac/d_frac across geo_matched -> candidates")
	}
	if idx := strings.Index(listSearchSpatialSQL, "candidates AS ("); idx == -1 || strings.Contains(listSearchSpatialSQL[idx:], "ST_LineLocatePoint") {
		t.Errorf("listSearchSpatialSQL must not call ST_LineLocatePoint inside candidates CTE")
	}
	if !strings.Contains(listSearchSpatialSQL, "LIMIT $8 OFFSET $9;") {
		t.Errorf("listSearchSpatialSQL must use LIMIT $8 OFFSET $9")
	}

	if strings.Contains(listSearchOpenSQL, "AT TIME ZONE") {
		t.Errorf("listSearchOpenSQL must use SARGable range instead of AT TIME ZONE")
	}
	if !strings.Contains(listSearchOpenSQL, "($2::timestamptz IS NULL OR (v.salida_programada_at >= $2 AND v.salida_programada_at < $3))") {
		t.Errorf("listSearchOpenSQL missing SARGable timestamptz range predicate")
	}
	if !strings.Contains(listSearchOpenSQL, "ORDER BY c.salida_programada_at ASC, c.id") {
		t.Errorf("listSearchOpenSQL must include deterministic tie-breaker c.id")
	}
	if !strings.Contains(listSearchOpenSQL, "LIMIT $4 OFFSET $5;") {
		t.Errorf("listSearchOpenSQL must use LIMIT $4 OFFSET $5")
	}
	if !strings.Contains(listTripStopsSQL, "r.finalizacion_anticipada = FALSE") {
		t.Errorf("listTripStopsSQL must exclude destination stop of early-finished reservation")
	}
	if !strings.Contains(listTripStopsSQL, "ORDER BY CASE vp.tipo WHEN 'origen' THEN 0 WHEN 'destino' THEN 2 ELSE 1 END, COALESCE(vp.fraccion_ruta, 0) ASC, vp.orden ASC;") {
		t.Errorf("listTripStopsSQL must order stops along polyline")
	}

	if strings.Contains(getTripForQuoteSQL, "FOR UPDATE") {
		t.Errorf("getTripForQuoteSQL must not lock rows with FOR UPDATE")
	}
	if !strings.Contains(lockTripForBookingSQL, "FOR UPDATE OF v") {
		t.Errorf("lockTripForBookingSQL must keep FOR UPDATE OF v")
	}
}

func TestParseLimaDateRange(t *testing.T) {
	start, end, err := parseLimaDateRange("")
	if err != nil || start != nil || end != nil {
		t.Fatalf("empty date got (%v, %v, %v), want (nil, nil, nil)", start, end, err)
	}

	start, end, err = parseLimaDateRange("2026-12-02")
	if err != nil {
		t.Fatalf("parseLimaDateRange failed: %v", err)
	}
	if start == nil || end == nil {
		t.Fatalf("expected non-nil range bounds")
	}
	wantStart := time.Date(2026, 12, 2, 5, 0, 0, 0, time.UTC)
	wantEnd := time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC)
	if !start.Equal(wantStart) || !end.Equal(wantEnd) {
		t.Fatalf("range = [%s, %s), want [%s, %s)", start.UTC(), end.UTC(), wantStart, wantEnd)
	}
	if start.Location().String() != "America/Lima" {
		t.Fatalf("location = %s, want America/Lima", start.Location().String())
	}

	if _, _, err := parseLimaDateRange("02-12-2026"); err == nil {
		t.Fatal("expected error for invalid date format")
	}
}

type quoteRowStub struct {
	scanFn func(dest ...any) error
}

func (r quoteRowStub) Scan(dest ...any) error {
	return r.scanFn(dest...)
}

type quoteQueryRowerStub struct {
	sqls  []string
	calls int
	rows  []func(dest ...any) error
}

func (q *quoteQueryRowerStub) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	q.sqls = append(q.sqls, sql)
	idx := q.calls
	q.calls++
	if idx >= len(q.rows) {
		return quoteRowStub{scanFn: func(_ ...any) error {
			return errors.New("unexpected QueryRow call")
		}}
	}
	return quoteRowStub{scanFn: q.rows[idx]}
}

func TestQuoteTripReadOnlyWithoutTx(t *testing.T) {
	viajeID := uuid.New()
	conductorID := uuid.New()
	monedaID := uuid.New()

	qr := &quoteQueryRowerStub{
		rows: []func(dest ...any) error{
			func(dest ...any) error {
				*(dest[0].(*uuid.UUID)) = viajeID
				*(dest[1].(*uuid.UUID)) = conductorID
				*(dest[2].(*uuid.UUID)) = monedaID
				*(dest[3].(*string)) = "publicado"
				*(dest[4].(*int)) = 4
				*(dest[5].(*bool)) = true
				*(dest[6].(*bool)) = true
				*(dest[7].(*bool)) = true
				*(dest[8].(*float64)) = 0.0
				*(dest[9].(*string)) = "por_km"
				*(dest[10].(*float64)) = 20.0
				*(dest[11].(*float64)) = 2.0
				*(dest[12].(*float64)) = 1.5
				*(dest[13].(*float64)) = 10.0
				*(dest[14].(*string)) = "SRID=4326;LINESTRING(-77.029 -12.119,-77.036 -12.094)"
				return nil
			},
			func(dest ...any) error {
				*(dest[0].(*float64)) = 0.2
				*(dest[1].(*float64)) = 0.1
				return nil
			},
			func(dest ...any) error {
				*(dest[0].(*float64)) = 0.7
				*(dest[1].(*float64)) = 0.2
				return nil
			},
			func(dest ...any) error {
				*(dest[0].(*float64)) = 5.0
				return nil
			},
			func(dest ...any) error {
				*(dest[0].(*int)) = 1
				return nil
			},
		},
	}

	repo := &Repository{reader: qr}
	svc := NewService(repo, Dependencies{})

	resp, err := svc.QuoteTrip(context.Background(), viajeID, QuoteRequest{
		Recogida: PointInput{Lat: -12.1191, Lng: -77.0290},
		Destino:  PointInput{Lat: -12.0942, Lng: -77.0365},
		Asientos: 2,
	})
	if err != nil {
		t.Fatalf("QuoteTrip returned error: %v", err)
	}
	if resp.AsientosDisponibles != 3 || resp.PrecioUnitario != 10.0 || resp.PrecioTotal != 20.0 || resp.Moneda != "PEN" || !resp.AceptacionAuto {
		t.Fatalf("unexpected QuoteResponse: %+v", resp)
	}
	if len(qr.sqls) != 5 {
		t.Fatalf("expected 5 read queries, got %d", len(qr.sqls))
	}
	for i, sql := range qr.sqls {
		if strings.Contains(strings.ToUpper(sql), "FOR UPDATE") {
			t.Fatalf("query %d unexpectedly used FOR UPDATE: %s", i, sql)
		}
	}
}

type directTxStub struct {
	pgx.Tx
	execSQLs   []string
	queryCalls int
	rowScanFn  func(dest ...any) error
}

func (s *directTxStub) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	s.execSQLs = append(s.execSQLs, sql)
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

func (s *directTxStub) QueryRow(_ context.Context, _ string, _ ...any) pgx.Row {
	s.queryCalls++
	return quoteRowStub{scanFn: s.rowScanFn}
}

type directNotifierStub struct {
	contracts.NotificationPort
	createdChats []uuid.UUID
}

func (s *directNotifierStub) CreateReservationChat(_ context.Context, _ pgx.Tx, reservaID uuid.UUID) error {
	s.createdChats = append(s.createdChats, reservaID)
	return nil
}

func TestCreateConfirmedReservationFromDemandValidationAndFlow(t *testing.T) {
	ctx := context.Background()
	validCmd := contracts.DirectReservationCmd{
		ViajeID:              uuid.New(),
		PasajeroID:           uuid.New(),
		DriverID:             uuid.New(),
		MonedaID:             uuid.New(),
		Pickup:               geo.Point{Lat: -12.1191, Lng: -77.0290},
		Dropoff:              geo.Point{Lat: -12.0942, Lng: -77.0365},
		NombreRecogida:       "Miraflores",
		NombreDestino:        "San Isidro",
		FraccionRecogida:     0.2,
		FraccionDestino:      0.7,
		DistanciaReservadaKm: 4.5,
		AsientosReservados:   2,
		PrecioTotal:          18.0,
	}

	t.Run("nil service falla", func(t *testing.T) {
		if _, err := (&BookingAdapter{}).CreateConfirmedReservationFromDemand(ctx, &directTxStub{}, validCmd); err == nil {
			t.Fatal("expected error for nil service")
		}
	})

	svc := NewService(&Repository{}, Dependencies{})
	adapter := NewBookingAdapter(svc)

	guardCases := []struct {
		name string
		mod  func(c *contracts.DirectReservationCmd)
	}{
		{"viaje_id vacio", func(c *contracts.DirectReservationCmd) { c.ViajeID = uuid.Nil }},
		{"pasajero_id vacio", func(c *contracts.DirectReservationCmd) { c.PasajeroID = uuid.Nil }},
		{"moneda_id vacio", func(c *contracts.DirectReservationCmd) { c.MonedaID = uuid.Nil }},
		{"asientos cero", func(c *contracts.DirectReservationCmd) { c.AsientosReservados = 0 }},
		{"fraccion destino menor o igual que recogida", func(c *contracts.DirectReservationCmd) { c.FraccionDestino = c.FraccionRecogida }},
	}

	for _, tc := range guardCases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := validCmd
			tc.mod(&cmd)
			if _, err := adapter.CreateConfirmedReservationFromDemand(ctx, &directTxStub{}, cmd); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}

	t.Run("tx nil sin pool falla", func(t *testing.T) {
		if _, err := adapter.CreateConfirmedReservationFromDemand(ctx, nil, validCmd); err == nil {
			t.Fatal("expected error when tx and pool are both nil")
		}
	})

	t.Run("camino exitoso confirma reserva, segmentos, evento y chat", func(t *testing.T) {
		expectedResID := uuid.New()
		txStub := &directTxStub{
			rowScanFn: func(dest ...any) error {
				*(dest[0].(*uuid.UUID)) = expectedResID
				*(dest[1].(*string)) = "RES-DEMAND-1"
				*(dest[2].(*uuid.UUID)) = validCmd.ViajeID
				*(dest[3].(*uuid.UUID)) = validCmd.PasajeroID
				*(dest[4].(**uuid.UUID)) = nil
				*(dest[5].(**uuid.UUID)) = nil
				*(dest[6].(**uuid.UUID)) = nil
				*(dest[7].(*float64)) = validCmd.FraccionRecogida
				*(dest[8].(*float64)) = validCmd.FraccionDestino
				*(dest[9].(*float64)) = validCmd.DistanciaReservadaKm
				*(dest[10].(*int)) = validCmd.AsientosReservados
				*(dest[11].(*string)) = "esperando_pasajero"
				*(dest[12].(*float64)) = validCmd.PrecioTotal
				*(dest[13].(*float64)) = validCmd.PrecioTotal
				*(dest[14].(*uuid.UUID)) = validCmd.MonedaID
				*(dest[15].(**time.Time)) = nil
				*(dest[16].(**time.Time)) = nil
				*(dest[17].(*string)) = validCmd.NombreRecogida
				*(dest[18].(*string)) = validCmd.NombreDestino
				*(dest[19].(*float64)) = validCmd.Pickup.Lat
				*(dest[20].(*float64)) = validCmd.Pickup.Lng
				*(dest[21].(*float64)) = validCmd.Dropoff.Lat
				*(dest[22].(*float64)) = validCmd.Dropoff.Lng
				*(dest[23].(*string)) = "yape"
				return nil
			},
		}
		notifier := &directNotifierStub{}
		svcWithNotifier := NewService(&Repository{}, Dependencies{Notification: notifier})

		res, err := svcWithNotifier.Port().CreateConfirmedReservationFromDemand(ctx, txStub, validCmd)
		if err != nil {
			t.Fatalf("CreateConfirmedReservationFromDemand failed: %v", err)
		}
		if res.ReservaID != expectedResID || res.Codigo != "RES-DEMAND-1" || res.Estado != "confirmada" {
			t.Fatalf("unexpected DirectReservationResult: %+v", res)
		}
		if txStub.queryCalls != 1 {
			t.Fatalf("expected 1 InsertReserva QueryRow call, got %d", txStub.queryCalls)
		}
		if len(txStub.execSQLs) != 4 {
			t.Fatalf("expected 4 Exec calls (confirm update + delete/insert segments + event), got %d", len(txStub.execSQLs))
		}
		if !strings.Contains(txStub.execSQLs[0], "SET estado = 'confirmada'") || !strings.Contains(txStub.execSQLs[0], "hold_expira_at = NULL") {
			t.Fatalf("unexpected confirm SQL: %s", txStub.execSQLs[0])
		}
		if !strings.Contains(txStub.execSQLs[3], "INSERT INTO reserva_evento") {
			t.Fatalf("expected reserva_evento insert, got: %s", txStub.execSQLs[3])
		}
		if len(notifier.createdChats) != 1 || notifier.createdChats[0] != expectedResID {
			t.Fatalf("expected CreateReservationChat for %s, got %+v", expectedResID, notifier.createdChats)
		}
	})
}

func TestTripDetailResponseRutaOperativaGeoJSON(t *testing.T) {
	rawLine := `{"type":"LineString","coordinates":[[-77.029,-12.119],[-77.036,-12.094]]}`
	parsed := parseOptionalGeoJSON(rawLine)
	if string(parsed) != rawLine {
		t.Fatalf("parseOptionalGeoJSON(valid) = %s, want %s", parsed, rawLine)
	}
	if got := parseOptionalGeoJSON("   "); got != nil {
		t.Fatalf("parseOptionalGeoJSON(blank) = %s, want nil", got)
	}
	if got := parseOptionalGeoJSON("{invalid"); got != nil {
		t.Fatalf("parseOptionalGeoJSON(invalid) = %s, want nil", got)
	}

	withGeo, err := json.Marshal(TripDetailResponse{
		ViajeID:              "trip-1",
		RutaOperativaGeoJSON: parsed,
	})
	if err != nil {
		t.Fatalf("marshal TripDetailResponse with geojson failed: %v", err)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(withGeo, &payload); err != nil {
		t.Fatalf("unmarshal TripDetailResponse failed: %v", err)
	}
	if string(payload["ruta_operativa_geojson"]) != rawLine {
		t.Fatalf("ruta_operativa_geojson = %s, want %s", payload["ruta_operativa_geojson"], rawLine)
	}

	withoutGeo, err := json.Marshal(TripDetailResponse{ViajeID: "trip-2"})
	if err != nil {
		t.Fatalf("marshal TripDetailResponse without geojson failed: %v", err)
	}
	var emptyPayload map[string]json.RawMessage
	if err := json.Unmarshal(withoutGeo, &emptyPayload); err != nil {
		t.Fatalf("unmarshal empty TripDetailResponse failed: %v", err)
	}
	if _, exists := emptyPayload["ruta_operativa_geojson"]; exists {
		t.Fatalf("expected ruta_operativa_geojson to be omitted when nil, got %s", emptyPayload["ruta_operativa_geojson"])
	}
}

func TestNormalizeAgreedPaymentMethod(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string
		ok   bool
	}{
		{"", "efectivo", true},
		{"  YAPE ", "yape", true},
		{"Plin", "plin", true},
		{"bim", "bim", true},
		{"otros", "otros", true},
		{"tarjeta", "", false},
	} {
		got, ok := NormalizeAgreedPaymentMethod(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("NormalizeAgreedPaymentMethod(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

type tripPortStubOnly struct {
	rebuilt int
}

func (s *tripPortStubOnly) GetTripForBooking(context.Context, uuid.UUID) (*contracts.TripSnapshot, error) {
	return nil, nil
}
func (s *tripPortStubOnly) UpdateOperationalRoute(context.Context, pgx.Tx, uuid.UUID, string, float64) error {
	return nil
}
func (s *tripPortStubOnly) AddOperationalStop(context.Context, pgx.Tx, contracts.AddStopCmd) (uuid.UUID, error) {
	return uuid.New(), nil
}
func (s *tripPortStubOnly) CancelAllTripBookingsTrigger(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string) error {
	return nil
}
func (s *tripPortStubOnly) TransitionTripState(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, []string, string) error {
	return nil
}
func (s *tripPortStubOnly) UpdateGPSProgress(context.Context, pgx.Tx, uuid.UUID, string, float64, bool) error {
	return nil
}
func (s *tripPortStubOnly) RebuildOperationalRoute(context.Context, uuid.UUID) error {
	s.rebuilt++
	return nil
}

type tripPortRebuilderOnly struct {
	contracts.TripPort
	called   int
	viajeID  uuid.UUID
	ctxErr   error
	hasDeadl bool
}

func (r *tripPortRebuilderOnly) RebuildOperationalRoute(ctx context.Context, viajeID uuid.UUID) error {
	r.called++
	r.viajeID = viajeID
	r.ctxErr = ctx.Err()
	_, r.hasDeadl = ctx.Deadline()
	return nil
}

type tripPortTxPlanner struct {
	contracts.TripPort
	called  int
	viajeID uuid.UUID
}

func (p *tripPortTxPlanner) RebuildOperationalRouteTx(_ context.Context, _ pgx.Tx, viajeID uuid.UUID) (func(), error) {
	p.called++
	p.viajeID = viajeID
	return func() {}, nil
}

func TestPlanConfirmedRoutePortVariants(t *testing.T) {
	viajeID := uuid.New()

	t.Run("nil TripPort devuelve nil sin error", func(t *testing.T) {
		svc := NewService(nil, Dependencies{})
		pub, err := svc.planConfirmedRoute(context.Background(), nil, viajeID)
		if err != nil || pub != nil {
			t.Fatalf("se esperaba (nil, nil), se obtuvo (%v, %v)", pub != nil, err)
		}
	})

	t.Run("stub estandar de contracts.TripPort no devuelve HTTP 500", func(t *testing.T) {
		stub := &tripPortStubOnly{}
		svc := NewService(nil, Dependencies{Trip: stub})
		pub, err := svc.planConfirmedRoute(context.Background(), nil, viajeID)
		if err != nil {
			t.Fatalf("no se esperaba error con stub estandar, se obtuvo: %v", err)
		}
		if pub != nil {
			pub()
		}
		if stub.rebuilt != 1 {
			t.Fatalf("se esperaba 1 invocacion post-commit a RebuildOperationalRoute, se obtuvo %d", stub.rebuilt)
		}
	})

	t.Run("puerto con RebuildOperationalRoute devuelve callback post-commit sin cancelacion prematura", func(t *testing.T) {
		rebuilder := &tripPortRebuilderOnly{}
		svc := NewService(nil, Dependencies{Trip: rebuilder})
		parentCtx, cancel := context.WithCancel(context.Background())
		pub, err := svc.planConfirmedRoute(parentCtx, nil, viajeID)
		if err != nil || pub == nil {
			t.Fatalf("se esperaba callback no nulo sin error, obtuvo err=%v", err)
		}
		cancel()
		pub()
		if rebuilder.called != 1 || rebuilder.viajeID != viajeID || rebuilder.ctxErr != nil || !rebuilder.hasDeadl {
			t.Fatalf("invocacion post-commit inesperada: %+v", rebuilder)
		}
	})

	t.Run("puerto transaccional invoca RebuildOperationalRouteTx dentro de tx", func(t *testing.T) {
		planner := &tripPortTxPlanner{}
		svc := NewService(nil, Dependencies{Trip: planner})
		pub, err := svc.planConfirmedRoute(context.Background(), nil, viajeID)
		if err != nil || pub == nil || planner.called != 1 || planner.viajeID != viajeID {
			t.Fatalf("invocacion transaccional inesperada: err=%v pub=%v planner=%+v", err, pub != nil, planner)
		}
	})
}

func TestMapReservationItemDTOAndListMyReservationsSQL(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	inicio := now.Add(-10 * time.Minute)
	hold := now.Add(45 * time.Second)
	cLat, cLng := -6.78, -79.85
	rLat, rLng := -6.77, -79.84
	dLat, dLng := -6.83, -79.93
	solID := uuid.NewString()

	dto := mapReservationItemDTO(myReservationRow{
		ID:                 "res-1",
		SolicitudID:        &solID,
		Codigo:             "RES-1",
		ViajeID:            "trip-1",
		CodigoViaje:        "VJ-1",
		Estado:             "confirmada",
		EstadoViaje:        "en_curso",
		SalidaProgramadaAt: now,
		InicioRealAt:       &inicio,
		ConductorLat:       &cLat,
		ConductorLng:       &cLng,
		NombreRecogida:     "Chiclayo",
		NombreDestino:      "Pimentel",
		RecogidaLat:        &rLat,
		RecogidaLng:        &rLng,
		DestinoLat:         &dLat,
		DestinoLng:         &dLng,
		DistanciaKm:        12.4,
		AsientosReservados: 2,
		PrecioTotal:        24.0,
		MetodoPago:         "yape",
		HoldExpiraAt:       &hold,
		ConductorID:        "drv-1",
		ConductorNombre:    "Carlos Perez",
		ConductorRating:    4.9,
		ConductorViajes:    15,
		VehiculoResumen:    "Toyota Yaris • ABC-123",
	})

	if dto.EstadoViaje != "en_curso" {
		t.Fatalf("EstadoViaje = %q, want en_curso", dto.EstadoViaje)
	}
	if dto.InicioRealAt == nil || *dto.InicioRealAt != inicio.Format(time.RFC3339) {
		t.Fatalf("InicioRealAt = %v, want %s", dto.InicioRealAt, inicio.Format(time.RFC3339))
	}
	if dto.ConductorLat == nil || *dto.ConductorLat != cLat || dto.ConductorLng == nil || *dto.ConductorLng != cLng {
		t.Fatalf("unexpected conductor coords: (%v, %v)", dto.ConductorLat, dto.ConductorLng)
	}
	if dto.RecogidaLat == nil || *dto.RecogidaLat != rLat || dto.RecogidaLng == nil || *dto.RecogidaLng != rLng {
		t.Fatalf("unexpected pickup coords: (%v, %v)", dto.RecogidaLat, dto.RecogidaLng)
	}
	if dto.DestinoLat == nil || *dto.DestinoLat != dLat || dto.DestinoLng == nil || *dto.DestinoLng != dLng {
		t.Fatalf("unexpected dropoff coords: (%v, %v)", dto.DestinoLat, dto.DestinoLng)
	}
	if dto.HoldExpiraAt == nil || dto.SegundosRestantes <= 0 {
		t.Fatalf("expected hold fields populated, got exp=%v sec=%d", dto.HoldExpiraAt, dto.SegundosRestantes)
	}

	raw, err := json.Marshal(dto)
	if err != nil {
		t.Fatalf("marshal ReservationItemDTO failed: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal ReservationItemDTO failed: %v", err)
	}
	for _, key := range []string{
		"estado_viaje", "inicio_real_at", "conductor_lat", "conductor_lng",
		"recogida_lat", "recogida_lng", "destino_lat", "destino_lng",
	} {
		if _, ok := payload[key]; !ok {
			t.Errorf("missing JSON key %q: %s", key, raw)
		}
	}

	for _, frag := range []string{
		"v.estado",
		"v.inicio_real_at",
		"ST_Y(v.ultima_ubicacion::geometry)",
		"ST_X(v.ultima_ubicacion::geometry)",
		"ST_Y(res.punto_recogida::geometry)",
		"ST_X(res.punto_recogida::geometry)",
		"ST_Y(res.punto_destino::geometry)",
		"ST_X(res.punto_destino::geometry)",
	} {
		if !strings.Contains(listMyReservationsSQL, frag) {
			t.Errorf("listMyReservationsSQL missing %q", frag)
		}
	}
}
