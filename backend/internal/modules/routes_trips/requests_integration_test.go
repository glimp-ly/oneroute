//go:build integration

package routestrips

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

// pasajeroSeedID es el pasajero con DNI aprobado de seed_dev.sql.
const pasajeroSeedID = "10000000-0000-0000-0000-000000000004"

// bookingSpy registra lo que routes_trips le entrega a search_bookings.
type bookingSpy struct {
	contracts.BookingPort
	aceptadas []contracts.AcceptRequestCmd
	rechazos  []string
	err       error
}

func (b *bookingSpy) AcceptRequestAndCreateHold(_ context.Context, _ pgx.Tx, cmd contracts.AcceptRequestCmd) (*contracts.HoldReservationResult, error) {
	b.aceptadas = append(b.aceptadas, cmd)
	if b.err != nil {
		return nil, b.err
	}
	return &contracts.HoldReservationResult{
		ReservaID:          uuid.New(),
		Codigo:             "RESTEST1",
		SolicitudID:        cmd.SolicitudID,
		ViajeID:            cmd.ViajeID,
		PasajeroID:         uuid.MustParse(pasajeroSeedID),
		Estado:             "esperando_pasajero",
		AsientosReservados: 1,
		PrecioTotal:        cmd.PrecioTotal,
		HoldExpiraAt:       time.Now().Add(time.Duration(cmd.HoldTTLSeconds) * time.Second),
	}, nil
}

func (b *bookingSpy) RejectRequest(_ context.Context, _ pgx.Tx, _, _ uuid.UUID, reason string) error {
	b.rechazos = append(b.rechazos, reason)
	return b.err
}

// solicitudDePrueba crea una solicitud pendiente sobre un viaje del conductor.
//
// solicitud_reserva es de search_bookings: aqui se inserta unicamente como
// fixture de prueba, nunca desde el codigo de produccion del modulo, y se
// elimina al terminar. Respeta UNIQUE (viaje_id, pasajero_id).
func solicitudDePrueba(t *testing.T, pool *pgxpool.Pool, viajeID uuid.UUID, segundosVigencia int) uuid.UUID {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	solicitudID := uuid.New()
	_, err := pool.Exec(ctx, `
        INSERT INTO solicitud_reserva (
            id, viaje_id, pasajero_id, punto_recogida, punto_destino,
            nombre_recogida, nombre_destino, asientos_solicitados, estado, expira_at
        )
        SELECT $1, v.id, $2,
               ST_LineInterpolatePoint(v.ruta_operativa::geometry, 0.25)::geography,
               ST_LineInterpolatePoint(v.ruta_operativa::geometry, 0.75)::geography,
               'Recogida de prueba', 'Destino de prueba', 1, 'pendiente',
               NOW() + make_interval(secs => $4::int)
        FROM viaje v WHERE v.id = $3`,
		solicitudID, uuid.MustParse(pasajeroSeedID), viajeID, segundosVigencia)
	if err != nil {
		t.Fatalf("no se pudo crear la solicitud de prueba: %v", err)
	}

	t.Cleanup(func() {
		ctxDel, cancelDel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelDel()
		if _, err := pool.Exec(ctxDel, "DELETE FROM solicitud_reserva WHERE id = $1", solicitudID); err != nil {
			t.Logf("no se pudo limpiar la solicitud %s: %v", solicitudID, err)
		}
	})
	return solicitudID
}

func TestAcceptRequestCotizaElTramoYDelegaLaReserva(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	spy := &bookingSpy{}
	svc := NewService(NewRepository(pool), Dependencies{
		Routing: geo.NewMockRoutingProvider(), Wallet: stubWallet{suficiente: true}, Booking: spy})

	viaje := viajePublicado(t, svc, pool, conductorID)
	viajeID := uuid.MustParse(viaje.ID)
	solicitudID := solicitudDePrueba(t, pool, viajeID, 60)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	out, err := svc.AcceptRequest(ctx, conductorID, solicitudID)
	if err != nil {
		t.Fatalf("AcceptRequest devolvio error: %v", err)
	}

	if len(spy.aceptadas) != 1 {
		t.Fatalf("AcceptRequestAndCreateHold se llamo %d veces, se esperaba 1", len(spy.aceptadas))
	}
	cmd := spy.aceptadas[0]

	// Las fracciones las calcula PostGIS a partir de los puntos sembrados en
	// 0.25 y 0.75 de la ruta.
	if cmd.FraccionRecogida < 0.2 || cmd.FraccionRecogida > 0.3 {
		t.Errorf("fraccion_recogida = %.4f, se esperaba cerca de 0.25", cmd.FraccionRecogida)
	}
	if cmd.FraccionDestino < 0.7 || cmd.FraccionDestino > 0.8 {
		t.Errorf("fraccion_destino = %.4f, se esperaba cerca de 0.75", cmd.FraccionDestino)
	}
	if cmd.DistanciaReservadaKm <= 0 {
		t.Errorf("distancia_reservada_km = %v, se esperaba mayor que cero", cmd.DistanciaReservadaKm)
	}
	if cmd.PrecioTotal <= 0 {
		t.Errorf("precio_total = %v, se esperaba mayor que cero", cmd.PrecioTotal)
	}
	if cmd.HoldTTLSeconds != 60 {
		t.Errorf("hold_ttl_seconds = %d, se esperaba 60 de configuracion", cmd.HoldTTLSeconds)
	}
	if cmd.ParadaRecogidaID == nil || cmd.ParadaDestinoID == nil {
		t.Fatal("no se entregaron los identificadores de las paradas operativas")
	}
	if cmd.MonedaID == uuid.Nil {
		t.Error("moneda_id vino vacio")
	}

	// Con tarifa por asiento, el tramo de la mitad de la ruta debe costar
	// aproximadamente la mitad del asiento completo.
	esperado := round2(8.00 * (cmd.FraccionDestino - cmd.FraccionRecogida))
	if cmd.PrecioTotal != esperado {
		t.Errorf("precio_total = %.2f, se esperaba %.2f (proporcional al tramo)", cmd.PrecioTotal, esperado)
	}

	// Las dos paradas operativas quedaron registradas en viaje_parada.
	var paradas int
	if err := pool.QueryRow(ctx,
		`SELECT COUNT(*)::int FROM viaje_parada WHERE viaje_id = $1 AND tipo IN ('recogida','descenso')`,
		viajeID).Scan(&paradas); err != nil {
		t.Fatalf("no se pudieron contar las paradas: %v", err)
	}
	if paradas != 2 {
		t.Errorf("paradas operativas = %d, se esperaban 2", paradas)
	}

	if out.Estado != "esperando_pasajero" {
		t.Errorf("estado = %q, se esperaba esperando_pasajero", out.Estado)
	}
	if out.SegundosRestantes <= 0 || out.SegundosRestantes > 60 {
		t.Errorf("segundos_restantes = %d, se esperaba entre 1 y 60", out.SegundosRestantes)
	}

	t.Logf("tramo %.4f-%.4f: %.2f km, S/ %.2f, hold %d s",
		cmd.FraccionRecogida, cmd.FraccionDestino, cmd.DistanciaReservadaKm,
		cmd.PrecioTotal, cmd.HoldTTLSeconds)
}

func TestAcceptRequestRechazaSolicitudVencida(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	spy := &bookingSpy{}
	svc := NewService(NewRepository(pool), Dependencies{
		Routing: geo.NewMockRoutingProvider(), Wallet: stubWallet{suficiente: true}, Booking: spy})

	viaje := viajePublicado(t, svc, pool, conductorID)
	// Vigencia negativa: la solicitud nace ya vencida.
	solicitudID := solicitudDePrueba(t, pool, uuid.MustParse(viaje.ID), -10)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	_, err := svc.AcceptRequest(ctx, conductorID, solicitudID)
	if err == nil {
		t.Fatal("se esperaba HOLD_EXPIRED en una solicitud vencida")
	}

	var appErr *httpx.AppError
	if !errors.As(err, &appErr) || appErr.Code != "HOLD_EXPIRED" {
		t.Errorf("error = %v, se esperaba HOLD_EXPIRED", err)
	}
	if len(spy.aceptadas) != 0 {
		t.Error("no debio llamarse al modulo de reservas con una solicitud vencida")
	}
}

func TestAcceptRequestRechazaViajeConReservasPausadas(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	spy := &bookingSpy{}
	svc := NewService(NewRepository(pool), Dependencies{
		Routing: geo.NewMockRoutingProvider(), Wallet: stubWallet{suficiente: true}, Booking: spy})

	viaje := viajePublicado(t, svc, pool, conductorID)
	viajeID := uuid.MustParse(viaje.ID)
	solicitudID := solicitudDePrueba(t, pool, viajeID, 60)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if _, err := svc.ToggleAccepting(ctx, conductorID, viajeID, ToggleAcceptingRequest{
		AceptaReservas: boolPtr(false),
	}); err != nil {
		t.Fatalf("no se pudo pausar las reservas: %v", err)
	}

	_, err := svc.AcceptRequest(ctx, conductorID, solicitudID)
	if err == nil {
		t.Fatal("se esperaba el rechazo por reservas pausadas")
	}
	var appErr *httpx.AppError
	if !errors.As(err, &appErr) || appErr.Code != "TRIP_NOT_ACCEPTING" {
		t.Errorf("error = %v, se esperaba TRIP_NOT_ACCEPTING", err)
	}
}

func TestAcceptRequestRevierteLasParadasSiFallaElModuloDeReservas(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	spy := &bookingSpy{err: errors.New("sin asientos en el tramo")}
	svc := NewService(NewRepository(pool), Dependencies{
		Routing: geo.NewMockRoutingProvider(), Wallet: stubWallet{suficiente: true}, Booking: spy})

	viaje := viajePublicado(t, svc, pool, conductorID)
	viajeID := uuid.MustParse(viaje.ID)
	solicitudID := solicitudDePrueba(t, pool, viajeID, 60)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if _, err := svc.AcceptRequest(ctx, conductorID, solicitudID); err == nil {
		t.Fatal("se esperaba el error propagado desde search_bookings")
	}

	// Las paradas operativas se insertaron antes de llamar al puerto: la
	// transaccion debe haberlas revertido.
	var paradas int
	if err := pool.QueryRow(ctx,
		`SELECT COUNT(*)::int FROM viaje_parada WHERE viaje_id = $1 AND tipo IN ('recogida','descenso')`,
		viajeID).Scan(&paradas); err != nil {
		t.Fatalf("no se pudieron contar las paradas: %v", err)
	}
	if paradas != 0 {
		t.Errorf("quedaron %d paradas huerfanas: la transaccion no se revirtio", paradas)
	}
}

func TestRejectRequestDelegaElRechazo(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	spy := &bookingSpy{}
	svc := NewService(NewRepository(pool), Dependencies{
		Routing: geo.NewMockRoutingProvider(), Wallet: stubWallet{suficiente: true}, Booking: spy})

	viaje := viajePublicado(t, svc, pool, conductorID)
	solicitudID := solicitudDePrueba(t, pool, uuid.MustParse(viaje.ID), 60)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	motivo := "Voy lleno y el desvio me retrasa demasiado"
	out, err := svc.RejectRequest(ctx, conductorID, solicitudID, RejectRequestRequest{Motivo: motivo})
	if err != nil {
		t.Fatalf("RejectRequest devolvio error: %v", err)
	}

	if out.Estado != "rechazada" {
		t.Errorf("estado = %q, se esperaba rechazada", out.Estado)
	}
	if len(spy.rechazos) != 1 || spy.rechazos[0] != motivo {
		t.Errorf("motivos entregados = %v, se esperaba [%q]", spy.rechazos, motivo)
	}
}

func TestAcceptRequestDeOtroConductorDa404(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	spy := &bookingSpy{}
	svc := NewService(NewRepository(pool), Dependencies{
		Routing: geo.NewMockRoutingProvider(), Wallet: stubWallet{suficiente: true}, Booking: spy})

	viaje := viajePublicado(t, svc, pool, conductorID)
	solicitudID := solicitudDePrueba(t, pool, uuid.MustParse(viaje.ID), 60)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Otro usuario intenta aceptar la solicitud de un viaje ajeno.
	_, err := svc.AcceptRequest(ctx, uuid.MustParse(pasajeroSeedID), solicitudID)
	if err == nil {
		t.Fatal("un conductor ajeno no debio poder aceptar la solicitud")
	}
	var coder httpx.HTTPStatusCoder
	if !errors.As(err, &coder) || coder.HTTPStatus() != http.StatusNotFound {
		t.Errorf("error = %v, se esperaba 404", err)
	}
}

func boolPtr(v bool) *bool { return &v }
