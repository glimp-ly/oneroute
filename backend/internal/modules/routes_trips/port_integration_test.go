//go:build integration

package routestrips

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

// stubBooking simula el puerto de search_bookings mientras ese modulo no existe.
type stubBooking struct {
	contracts.BookingPort
	canceladas []contracts.CancelledBookingInfo
	llamadas   int
	err        error
}

func (s *stubBooking) CancelReservationsByTrip(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string) ([]contracts.CancelledBookingInfo, error) {
	s.llamadas++
	return s.canceladas, s.err
}

// viajePublicado crea una ruta y publica un viaje listo para las pruebas.
func viajePublicado(t *testing.T, svc *Service, pool *pgxpool.Pool, conductorID uuid.UUID) *CreateTripResponse {
	t.Helper()

	ruta := nuevaRutaDePrueba(t, svc, pool, conductorID)
	vehiculoID := vehiculoAprobadoID(t, pool, conductorID)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	viaje, err := svc.CreateTrip(ctx, conductorID, nuevoRequestDeViaje(ruta.ID, vehiculoID.String()))
	if err != nil {
		t.Fatalf("no se pudo publicar el viaje de prueba: %v", err)
	}
	cleanupTrip(t, pool, viaje.ID)
	return viaje
}

func TestTripPortEntregaLaFotoDelViaje(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	svc := NewService(NewRepository(pool), Dependencies{Routing: geo.NewMockRoutingProvider(), Wallet: stubWallet{suficiente: true}})
	viaje := viajePublicado(t, svc, pool, conductorID)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	snap, err := svc.Port().GetTripForBooking(ctx, uuid.MustParse(viaje.ID))
	if err != nil {
		t.Fatalf("GetTripForBooking devolvio error: %v", err)
	}

	if snap.ConductorID != conductorID {
		t.Errorf("conductor_id = %v, se esperaba %v", snap.ConductorID, conductorID)
	}
	if snap.Estado != "publicado" {
		t.Errorf("estado = %q, se esperaba publicado", snap.Estado)
	}
	if snap.CapacidadTotal != 3 {
		t.Errorf("capacidad_total = %d, se esperaba 3", snap.CapacidadTotal)
	}
	if !snap.AceptaReservas {
		t.Error("acepta_reservas deberia nacer en true")
	}
	if snap.GPSConfiable {
		t.Error("gps_confiable deberia nacer en false: lo activa active_trip_gps")
	}
	if snap.DesvioMaximoKm <= 0 {
		t.Errorf("desvio_maximo_km = %v, se esperaba el valor de configuracion", snap.DesvioMaximoKm)
	}

	// La ruta operativa en EWKT es lo que search_bookings necesita para
	// proyectar puntos de recogida sobre el recorrido.
	if snap.RutaOperativaEWKT == "" {
		t.Fatal("ruta_operativa_ewkt vino vacia: search_bookings no podria cotizar tramos")
	}
	if !strings.HasPrefix(snap.RutaOperativaEWKT, "SRID=4326;LINESTRING") {
		t.Errorf("ruta_operativa_ewkt = %.40q, se esperaba SRID=4326;LINESTRING", snap.RutaOperativaEWKT)
	}

	t.Logf("snapshot del viaje: %s, %.2f km, desvio %.2f km",
		snap.Estado, snap.DistanciaOperativaKm, snap.DesvioMaximoKm)
}

func TestTripPortRechazaViajeInexistente(t *testing.T) {
	pool := newTestPool(t)
	svc := NewService(NewRepository(pool), Dependencies{Routing: geo.NewMockRoutingProvider()})

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	_, err := svc.Port().GetTripForBooking(ctx, uuid.New())
	if err == nil {
		t.Fatal("se esperaba un 404 por viaje inexistente")
	}

	var coder httpx.HTTPStatusCoder
	if !errors.As(err, &coder) || coder.HTTPStatus() != http.StatusNotFound {
		t.Errorf("error = %v, se esperaba 404", err)
	}
}

func TestTripPortAgregaParadaOperativa(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	svc := NewService(NewRepository(pool), Dependencies{Routing: geo.NewMockRoutingProvider(), Wallet: stubWallet{suficiente: true}})
	viaje := viajePublicado(t, svc, pool, conductorID)
	viajeID := uuid.MustParse(viaje.ID)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var paradaID uuid.UUID
	err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		paradaID, err = svc.Port().AddOperationalStop(ctx, tx, contracts.AddStopCmd{
			ViajeID:              viajeID,
			Tipo:                 "recogida",
			Nombre:               "Cruce Santa Rosa",
			Ubicacion:            geo.Point{Lat: -6.8020, Lng: -79.8880},
			FraccionRuta:         0.45,
			DistanciaAcumuladaKm: 7.1,
			DesvioKm:             0.3,
		})
		return err
	})
	if err != nil {
		t.Fatalf("AddOperationalStop devolvio error: %v", err)
	}
	if paradaID == uuid.Nil {
		t.Fatal("AddOperationalStop no devolvio identificador")
	}

	// La parada nueva debe quedar despues de las dos paradas base.
	var orden int
	var tipo string
	if err := pool.QueryRow(ctx,
		`SELECT orden, tipo FROM viaje_parada WHERE id = $1`, paradaID).Scan(&orden, &tipo); err != nil {
		t.Fatalf("no se pudo leer la parada creada: %v", err)
	}
	if orden < 2 {
		t.Errorf("orden = %d, se esperaba despues de las paradas base", orden)
	}
	if tipo != "recogida" {
		t.Errorf("tipo = %q, se esperaba recogida", tipo)
	}
}

func TestTripPortRechazaParadaInvalida(t *testing.T) {
	pool := newTestPool(t)
	svc := NewService(NewRepository(pool), Dependencies{Routing: geo.NewMockRoutingProvider()})

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	casos := []struct {
		nombre string
		cmd    contracts.AddStopCmd
	}{
		{"tipo invalido", contracts.AddStopCmd{ViajeID: uuid.New(), Tipo: "inventado", FraccionRuta: 0.5}},
		{"fraccion fuera de rango", contracts.AddStopCmd{ViajeID: uuid.New(), Tipo: "recogida", FraccionRuta: 1.5}},
		{"latitud invalida", contracts.AddStopCmd{ViajeID: uuid.New(), Tipo: "recogida", FraccionRuta: 0.5, Ubicacion: geo.Point{Lat: 95}}},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
				_, err := svc.Port().AddOperationalStop(ctx, tx, caso.cmd)
				return err
			})
			if err == nil {
				t.Fatal("se esperaba un error de validacion")
			}
			var appErr *httpx.AppError
			if !errors.As(err, &appErr) || appErr.Status != http.StatusUnprocessableEntity {
				t.Errorf("error = %v, se esperaba 422", err)
			}
		})
	}
}

func TestCancelTripCancelaViajeYDelegaLasReservas(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	booking := &stubBooking{canceladas: []contracts.CancelledBookingInfo{
		{ReservaID: uuid.New(), PasajeroID: uuid.New(), PrecioTotal: 16.00, WasPaidDigital: true},
	}}
	svc := NewService(NewRepository(pool), Dependencies{
		Routing: geo.NewMockRoutingProvider(), Wallet: stubWallet{suficiente: true}, Booking: booking})

	viaje := viajePublicado(t, svc, pool, conductorID)
	viajeID := uuid.MustParse(viaje.ID)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	out, err := svc.CancelTrip(ctx, conductorID, viajeID, CancelTripRequest{
		Motivo: "Se averio el vehiculo camino al punto de recogida",
	})
	if err != nil {
		t.Fatalf("CancelTrip devolvio error: %v", err)
	}

	if out.Estado != "cancelado" {
		t.Errorf("estado = %q, se esperaba cancelado", out.Estado)
	}
	if out.ReservasCanceladas != 1 {
		t.Errorf("reservas_canceladas = %d, se esperaba 1", out.ReservasCanceladas)
	}
	if booking.llamadas != 1 {
		t.Errorf("CancelReservationsByTrip se llamo %d veces, se esperaba 1", booking.llamadas)
	}

	// Un viaje cancelado deja de aceptar reservas y libera el cupo de viaje activo.
	var estado string
	var acepta bool
	if err := pool.QueryRow(ctx,
		`SELECT estado, acepta_reservas FROM viaje WHERE id = $1`, viajeID).Scan(&estado, &acepta); err != nil {
		t.Fatalf("no se pudo leer el viaje cancelado: %v", err)
	}
	if estado != "cancelado" || acepta {
		t.Errorf("en base: estado = %q, acepta_reservas = %v", estado, acepta)
	}

	// Cancelar dos veces debe fallar con 409, no volver a cancelar.
	_, err = svc.CancelTrip(ctx, conductorID, viajeID, CancelTripRequest{
		Motivo: "Intento repetido de cancelacion del mismo viaje",
	})
	if err == nil {
		t.Fatal("la segunda cancelacion no debio prosperar")
	}
	var coder httpx.HTTPStatusCoder
	if !errors.As(err, &coder) || coder.HTTPStatus() != http.StatusConflict {
		t.Errorf("segunda cancelacion: error = %v, se esperaba 409", err)
	}
}

func TestCancelTripRevierteTodoSiFallaElModuloDeReservas(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	booking := &stubBooking{err: errors.New("search_bookings no disponible")}
	svc := NewService(NewRepository(pool), Dependencies{
		Routing: geo.NewMockRoutingProvider(), Wallet: stubWallet{suficiente: true}, Booking: booking})

	viaje := viajePublicado(t, svc, pool, conductorID)
	viajeID := uuid.MustParse(viaje.ID)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	_, err := svc.CancelTrip(ctx, conductorID, viajeID, CancelTripRequest{
		Motivo: "Cancelacion que debe revertirse por completo",
	})
	if err == nil {
		t.Fatal("se esperaba el error propagado desde search_bookings")
	}

	// La transaccion debio revertirse: el viaje sigue publicado.
	var estado string
	if err := pool.QueryRow(ctx, `SELECT estado FROM viaje WHERE id = $1`, viajeID).Scan(&estado); err != nil {
		t.Fatalf("no se pudo leer el viaje: %v", err)
	}
	if estado != "publicado" {
		t.Errorf("estado = %q: la transaccion no se revirtio", estado)
	}
}
