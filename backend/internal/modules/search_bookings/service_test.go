package searchbookings

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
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
