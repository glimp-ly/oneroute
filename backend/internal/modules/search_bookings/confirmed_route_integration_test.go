//go:build integration

package searchbookings

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	activegps "github.com/glimp-ly/oneroute/backend/internal/modules/active_trip_gps"
	routes "github.com/glimp-ly/oneroute/backend/internal/modules/routes_trips"
	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
)

func TestConfirmedRouteIncludesOnlyCommittedStops(t *testing.T) {
	pool := openDevPool(t)
	fx := createBookingFixtures(t, pool)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	trip := fx.tripAutoID
	repo := NewRepository(pool)
	planner := routes.NewService(routes.NewRepository(pool), routes.Dependencies{Routing: geo.NewMockRoutingProvider()}).Port()
	svc := NewService(repo, Dependencies{Trip: planner})
	base := []geo.Point{{Lat: -12.1191, Lng: -77.029}, {Lat: -12.106, Lng: -77.032}, {Lat: -12.0942, Lng: -77.0365}}
	err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		for i, role := range []string{"origen", "parada_base", "destino"} {
			if _, err := planner.AddOperationalStop(ctx, tx, contracts.AddStopCmd{
				ViajeID: trip, Tipo: role, Ubicacion: base[i], FraccionRuta: float64(i)/2,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	pickup := PointInput{Lat: -12.115, Lng: -77.026, Nombre: "Recogida"}
	dropoff := PointInput{Lat: -12.098, Lng: -77.038, Nombre: "Descenso"}
	if _, err := svc.QuoteTrip(ctx, trip, QuoteRequest{Recogida: dropoff, Destino: pickup, Asientos: 1}); err == nil {
		t.Fatal("se aceptó el tramo inverso")
	}
	distant := PointInput{Lat: -12.1, Lng: -77.09, Nombre: "Lejos"}
	if _, err := svc.QuoteTrip(ctx, trip, QuoteRequest{Recogida: pickup, Destino: distant, Asientos: 1}); err == nil {
		t.Fatal("se aceptó el tramo fuera del límite")
	}
	hold, err := svc.CreateRequest(ctx, fx.passengerAID, trip, CreateRequestInput{Recogida: pickup, Destino: dropoff, Asientos: 1})
	if err != nil || hold == nil || hold.ReservaID == nil {
		t.Fatalf("no se creó la retención: %v", err)
	}

	assertRoad := func(want []geo.Point) {
		t.Helper()
		detail, err := svc.GetTripDetail(ctx, trip, nil)
		if err != nil {
			t.Fatal(err)
		}
		var line struct{ Coordinates [][2]float64 }
		if err := json.Unmarshal(detail.RutaOperativaGeoJSON, &line); err != nil {
			t.Fatal(err)
		}
		if len(line.Coordinates) != len(want) || len(detail.Paradas) != len(want) {
			t.Fatalf("se esperaban %d paradas y vértices, se obtuvieron %d y %d", len(want), len(detail.Paradas), len(line.Coordinates))
		}
		for i, p := range want {
			if line.Coordinates[i] != [2]float64{p.Lng, p.Lat} {
				t.Fatalf("punto %d fuera de orden: %v", i, line.Coordinates[i])
			}
		}
	}
	// Un hold en esperando_pasajero NO debe alterar viaje.ruta_operativa.
	assertRoad(base)
	reservation := uuid.MustParse(*hold.ReservaID)
	// Sin proveedor, fallan juntos el cambio de reserva y la geometría.
	svc.SetTripPort(routes.NewService(routes.NewRepository(pool), routes.Dependencies{}).Port())
	if _, err := svc.ConfirmReservation(ctx, fx.passengerAID, reservation); err == nil {
		t.Fatal("se confirmó una reserva sin poder recalcular el trayecto")
	}
	assertRoad(base)
	svc.SetTripPort(planner)
	if _, err := svc.ConfirmReservation(ctx, fx.passengerAID, reservation); err != nil {
		t.Fatal(err)
	}
	assertRoad([]geo.Point{base[0], pickup.ToGeo(), base[1], dropoff.ToGeo(), base[2]})

	replacement := PointInput{Lat: -12.113, Lng: -77.027, Nombre: "Nueva recogida"}
	if _, err := svc.ModifyPickup(ctx, fx.passengerAID, reservation, ModifyPointRequest{Punto: replacement, Motivo: "Ajuste de recogida"}); err != nil {
		t.Fatal(err)
	}
	assertRoad([]geo.Point{base[0], replacement.ToGeo(), base[1], dropoff.ToGeo(), base[2]})

	newDest := PointInput{Lat: -12.096, Lng: -77.037, Nombre: "Nuevo destino"}
	if _, err := svc.ModifyDestination(ctx, fx.passengerAID, reservation, ModifyPointRequest{Punto: newDest, Motivo: "Ajuste de destino"}); err != nil {
		t.Fatal(err)
	}
	assertRoad([]geo.Point{base[0], replacement.ToGeo(), base[1], newDest.ToGeo(), base[2]})

	var fracRec, fracDest float64
	if err := pool.QueryRow(ctx, `SELECT fraccion_recogida::double precision, fraccion_destino::double precision FROM reserva WHERE id = $1`, reservation).Scan(&fracRec, &fracDest); err != nil {
		t.Fatal(err)
	}
	if fracRec <= 0 || fracDest <= fracRec || fracDest >= 1 {
		t.Fatalf("fracciones invalidas tras ModifyDestination: pickup=%v dropoff=%v", fracRec, fracDest)
	}

	activeSvc := activegps.NewService(activegps.NewRepository(pool), activegps.Dependencies{
		Booking: svc.Port(),
		Trip:    planner,
		Wallet:  &spyWallet{},
	})
	if _, err := activeSvc.CancelReservation(ctx, fx.passengerAID, reservation, activegps.CancelReservationRequest{Motivo: "Cambio de planes"}); err != nil {
		t.Fatalf("CancelReservation fallo: %v", err)
	}
	assertRoad(base)
}
