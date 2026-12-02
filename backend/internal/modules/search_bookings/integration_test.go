//go:build integration

package searchbookings

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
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

type spyWallet struct {
	contracts.WalletPort
	mu            sync.Mutex
	delayedCalls  int
	lastDelayed   float64
	refundCalls   int
}

func (s *spyWallet) ScheduleDelayedCredit(_ context.Context, _ pgx.Tx, _, _, _, _ uuid.UUID, amount float64, _ time.Time, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.delayedCalls++
	s.lastDelayed = amount
	return nil
}

func (s *spyWallet) CreditPassengerRefund(_ context.Context, _ pgx.Tx, _ uuid.UUID, _ string, _ uuid.UUID, _ float64, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refundCalls++
	return nil
}

type spyNotifier struct {
	contracts.NotificationPort
	mu          sync.Mutex
	chatCreated int
	chatClosed  int
	notified    int
}

func (s *spyNotifier) Notify(_ context.Context, _ contracts.NotifyCmd) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notified++
	return nil
}

func (s *spyNotifier) CreateReservationChat(_ context.Context, _ pgx.Tx, _ uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chatCreated++
	return nil
}

func (s *spyNotifier) CloseReservationChat(_ context.Context, _ pgx.Tx, _ uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chatClosed++
	return nil
}

func openDevPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" {
		t.Skip("requiere DATABASE_URL en entorno dev")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := db.NewPool(ctx, os.Getenv("DATABASE_URL"), "America/Lima")
	if err != nil {
		t.Fatalf("no se pudo conectar a Neon dev: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

type bookingFixtures struct {
	driverID     uuid.UUID
	passengerAID uuid.UUID
	passengerBID uuid.UUID
	perfilID     uuid.UUID
	vehiculoID   uuid.UUID
	rutaID       uuid.UUID
	tripAutoID   uuid.UUID
	tripManualID uuid.UUID
}

func createBookingFixtures(t *testing.T, pool *pgxpool.Pool) bookingFixtures {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	fx := bookingFixtures{
		driverID:     uuid.New(),
		passengerAID: uuid.New(),
		passengerBID: uuid.New(),
		perfilID:     uuid.New(),
		vehiculoID:   uuid.New(),
		rutaID:       uuid.New(),
		tripAutoID:   uuid.New(),
		tripManualID: uuid.New(),
	}

	err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		users := []struct {
			id    uuid.UUID
			name  string
			email string
			phone string
		}{
			{fx.driverID, "Conductor Test", fmt.Sprintf("drv-%s@test.pe", fx.driverID.String()[:8]), "+5191" + fmt.Sprintf("%07d", time.Now().UnixNano()%10000000)},
			{fx.passengerAID, "Pasajero A", fmt.Sprintf("pa-%s@test.pe", fx.passengerAID.String()[:8]), "+5192" + fmt.Sprintf("%07d", time.Now().UnixNano()%10000000)},
			{fx.passengerBID, "Pasajero B", fmt.Sprintf("pb-%s@test.pe", fx.passengerBID.String()[:8]), "+5193" + fmt.Sprintf("%07d", time.Now().UnixNano()%10000000)},
		}
		for _, u := range users {
			if _, err := tx.Exec(ctx, `
				INSERT INTO usuario (id, nombres, apellidos, correo, telefono, password_hash, pais_id, estado, correo_verificado, telefono_verificado, identidad_verificada)
				VALUES ($1, $2, 'OneRoute', $3, $4, 'hash', (SELECT id FROM pais WHERE codigo_iso2='PE'), 'activo', TRUE, TRUE, TRUE)`,
				u.id, u.name, u.email, u.phone); err != nil {
				return err
			}
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO perfil_conductor (id, usuario_id, estado, calificacion_promedio, total_viajes, aprobado_at)
			VALUES ($1, $2, 'aprobado', 4.9, 10, NOW())`, fx.perfilID, fx.driverID); err != nil {
			return err
		}

		placa := "T" + fx.vehiculoID.String()[:2] + "-" + fx.vehiculoID.String()[9:12]
		if _, err := tx.Exec(ctx, `
			INSERT INTO vehiculo (id, perfil_conductor_id, placa, marca, modelo, anio, color, capacidad_pasajeros, tipo, estado)
			VALUES ($1, $2, $3, 'Toyota', 'Corolla', 2023, 'Plata', 4, 'sedan', 'aprobado')`,
			fx.vehiculoID, fx.perfilID, placa); err != nil {
			return err
		}

		// Ruta lineal en Lima (Miraflores -> San Isidro por Av. Arequipa)
		if _, err := tx.Exec(ctx, `
			INSERT INTO ruta (id, nombre, origen_nombre, destino_nombre, geometria, distancia_km, creado_por)
			VALUES (
				$1, 'Ruta Test Arequipa', 'Ovalo Miraflores', 'San Isidro',
				ST_GeogFromText('SRID=4326;LINESTRING(-77.0290 -12.1191, -77.0320 -12.1060, -77.0365 -12.0942)'),
				5.80, $2
			)`, fx.rutaID, fx.driverID); err != nil {
			return err
		}

		// Viaje 1: capacidad 1, auto-aceptacion ON, GPS confiable (para carrera de ultimo asiento).
		if _, err := tx.Exec(ctx, `
			INSERT INTO viaje (
				id, codigo, conductor_id, vehiculo_id, ruta_id, moneda_id,
				salida_programada_at, estado, acepta_reservas, aceptacion_automatica, gps_confiable,
				fraccion_avance_ruta, capacidad_total, tipo_tarifa, precio_asiento_completo, tarifa_km,
				desvio_maximo_km, distancia_operativa_km, ruta_operativa
			)
			VALUES (
				$1, $2, $3, $4, $5, (SELECT id FROM moneda WHERE codigo='PEN'),
				NOW() + INTERVAL '3 hours', 'publicado', TRUE, TRUE, TRUE,
				0.0, 1, 'por_asiento', 24.00, 4.14,
				2.00, 5.80, ST_GeogFromText('SRID=4326;LINESTRING(-77.0290 -12.1191, -77.0320 -12.1060, -77.0365 -12.0942)')
			)`, fx.tripAutoID, "TA"+fx.tripAutoID.String()[:6], fx.driverID, fx.vehiculoID, fx.rutaID); err != nil {
			return err
		}

		// Viaje 2: capacidad 3, manual (usando trigger bypass temporal? No: uq_conductor_viaje_activo exige 1 activo por conductor).
		// Para tener 2 viajes publicados simultaneos usamos 'en_curso' NO, tampoco porque uq incluye ('publicado','en_curso').
		// Usaremos un segundo conductor para tripManualID.
		return nil
	})
	if err != nil {
		t.Fatalf("setup fixtures paso 1: %v", err)
	}

	driver2ID := uuid.New()
	perfil2ID := uuid.New()
	vehiculo2ID := uuid.New()
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO usuario (id, nombres, apellidos, correo, telefono, password_hash, pais_id, estado, correo_verificado, telefono_verificado, identidad_verificada)
			VALUES ($1, 'Conductor Dos', 'Test', $2, $3, 'hash', (SELECT id FROM pais WHERE codigo_iso2='PE'), 'activo', TRUE, TRUE, TRUE)`,
			driver2ID, fmt.Sprintf("drv2-%s@test.pe", driver2ID.String()[:8]), "+5194"+fmt.Sprintf("%07d", time.Now().UnixNano()%10000000)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO perfil_conductor (id, usuario_id, estado, calificacion_promedio, total_viajes, aprobado_at)
			VALUES ($1, $2, 'aprobado', 4.8, 5, NOW())`, perfil2ID, driver2ID); err != nil {
			return err
		}
		placa2 := "M" + vehiculo2ID.String()[:2] + "-" + vehiculo2ID.String()[9:12]
		if _, err := tx.Exec(ctx, `
			INSERT INTO vehiculo (id, perfil_conductor_id, placa, marca, modelo, anio, color, capacidad_pasajeros, tipo, estado)
			VALUES ($1, $2, $3, 'Kia', 'Rio', 2022, 'Blanco', 4, 'sedan', 'aprobado')`,
			vehiculo2ID, perfil2ID, placa2); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO viaje (
				id, codigo, conductor_id, vehiculo_id, ruta_id, moneda_id,
				salida_programada_at, estado, acepta_reservas, aceptacion_automatica, gps_confiable,
				fraccion_avance_ruta, capacidad_total, tipo_tarifa, precio_asiento_completo, tarifa_km,
				desvio_maximo_km, distancia_operativa_km, ruta_operativa
			)
			VALUES (
				$1, $2, $3, $4, $5, (SELECT id FROM moneda WHERE codigo='PEN'),
				NOW() + INTERVAL '4 hours', 'publicado', TRUE, FALSE, TRUE,
				0.0, 3, 'por_km', 20.00, 3.50,
				2.00, 5.80, ST_GeogFromText('SRID=4326;LINESTRING(-77.0290 -12.1191, -77.0320 -12.1060, -77.0365 -12.0942)')
			)`, fx.tripManualID, "TM"+fx.tripManualID.String()[:6], driver2ID, vehiculo2ID, fx.rutaID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO viaje_segmento (viaje_id, orden, origen, destino, fraccion_inicio, fraccion_fin, distancia_km, capacidad, precio_por_asiento)
			VALUES (
				$1, 1,
				ST_GeogFromText('SRID=4326;POINT(-77.0290 -12.1191)'),
				ST_GeogFromText('SRID=4326;POINT(-77.0365 -12.0942)'),
				0.0, 1.0, 5.80, 3, 20.00
			)`, fx.tripManualID); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("setup fixtures paso 2: %v", err)
	}

	t.Cleanup(func() {
		c, cancelCleanup := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancelCleanup()
		trips := []uuid.UUID{fx.tripAutoID, fx.tripManualID}
		_, _ = pool.Exec(c, `DELETE FROM pago WHERE reserva_id IN (SELECT id FROM reserva WHERE viaje_id = ANY($1))`, trips)
		_, _ = pool.Exec(c, `DELETE FROM reserva_evento WHERE reserva_id IN (SELECT id FROM reserva WHERE viaje_id = ANY($1))`, trips)
		_, _ = pool.Exec(c, `DELETE FROM reserva_modificacion WHERE reserva_id IN (SELECT id FROM reserva WHERE viaje_id = ANY($1))`, trips)
		_, _ = pool.Exec(c, `DELETE FROM reserva_segmento WHERE reserva_id IN (SELECT id FROM reserva WHERE viaje_id = ANY($1))`, trips)
		_, _ = pool.Exec(c, `DELETE FROM reserva WHERE viaje_id = ANY($1)`, trips)
		_, _ = pool.Exec(c, `DELETE FROM solicitud_reserva WHERE viaje_id = ANY($1)`, trips)
		_, _ = pool.Exec(c, `DELETE FROM viaje WHERE id = ANY($1)`, trips)
		_, _ = pool.Exec(c, `DELETE FROM ruta WHERE id = $1`, fx.rutaID)
		_, _ = pool.Exec(c, `DELETE FROM vehiculo WHERE id = ANY($1)`, []uuid.UUID{fx.vehiculoID, vehiculo2ID})
		_, _ = pool.Exec(c, `DELETE FROM perfil_conductor WHERE id = ANY($1)`, []uuid.UUID{fx.perfilID, perfil2ID})
		_, _ = pool.Exec(c, `DELETE FROM usuario WHERE id = ANY($1)`, []uuid.UUID{fx.driverID, driver2ID, fx.passengerAID, fx.passengerBID})
	})

	return fx
}

func TestSearchBookingsIntegrationLifecycleAndConcurrency(t *testing.T) {
	pool := openDevPool(t)
	fx := createBookingFixtures(t, pool)
	wallet := &spyWallet{}
	notifier := &spyNotifier{}
	svc := NewService(NewRepository(pool), Dependencies{
		Wallet:       wallet,
		Notification: notifier,
	})
	ctx := context.Background()

	// 1. Busqueda espacial PostGIS en Lima y detalle + cotizacion
	searchRes, _, err := svc.SearchTrips(ctx, SearchTripsQuery{
		HasSpatial: true,
		OriginLat:  -12.1191,
		OriginLng:  -77.0290,
		DestLat:    -12.0942,
		DestLng:    -77.0365,
		Seats:      1,
		Page:       1,
		Limit:      20,
	})
	if err != nil {
		t.Fatalf("SearchTrips failed: %v", err)
	}
	if len(searchRes) < 2 {
		t.Fatalf("expected at least 2 seeded test trips, got %d", len(searchRes))
	}

	detail, err := svc.GetTripDetail(ctx, fx.tripManualID, &fx.passengerAID)
	if err != nil {
		t.Fatalf("GetTripDetail failed: %v", err)
	}
	if detail.AsientosDisponibles != 3 {
		t.Fatalf("detail seats = %d, want 3", detail.AsientosDisponibles)
	}

	quote, err := svc.QuoteTrip(ctx, fx.tripManualID, QuoteRequest{
		Recogida: PointInput{Lat: -12.1191, Lng: -77.0290},
		Destino:  PointInput{Lat: -12.1060, Lng: -77.0320},
		Asientos: 2,
	})
	if err != nil {
		t.Fatalf("QuoteTrip failed: %v", err)
	}
	if quote.PrecioTotal <= 0 || quote.Moneda != "PEN" {
		t.Fatalf("unexpected quote: %+v", quote)
	}

	// 2. Carrera concurrente por el ultimo asiento en tripAutoID (capacidad = 1)
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		wins    int
		capErrs int
		winResA *CreateRequestResponse
		winResB *CreateRequestResponse
	)
	raceInputA := CreateRequestInput{
		Recogida: PointInput{Lat: -12.1191, Lng: -77.0290, Nombre: "Miraflores"},
		Destino:  PointInput{Lat: -12.1020, Lng: -77.0335, Nombre: "Arequipa Norte"},
		Asientos: 1,
	}
	raceInputB := CreateRequestInput{
		Recogida: PointInput{Lat: -12.1100, Lng: -77.0310, Nombre: "Arequipa Sur"},
		Destino:  PointInput{Lat: -12.0942, Lng: -77.0365, Nombre: "San Isidro"},
		Asientos: 1,
	}

	wg.Add(2)
	go func() {
		defer wg.Done()
		r, rErr := svc.CreateRequest(ctx, fx.passengerAID, fx.tripAutoID, raceInputA)
		mu.Lock()
		defer mu.Unlock()
		if rErr == nil {
			wins++
			winResA = r
		} else {
			capErrs++
		}
	}()
	go func() {
		defer wg.Done()
		r, rErr := svc.CreateRequest(ctx, fx.passengerBID, fx.tripAutoID, raceInputB)
		mu.Lock()
		defer mu.Unlock()
		if rErr == nil {
			wins++
			winResB = r
		} else {
			capErrs++
		}
	}()
	wg.Wait()

	if wins != 1 || capErrs != 1 {
		t.Fatalf("overlapping last-seat race: wins=%d, errors=%d (want 1/1)", wins, capErrs)
	}

	// Identificar ganador/perdedor para pruebas siguientes
	winnerID := fx.passengerAID
	loserID := fx.passengerBID
	if winResB != nil {
		winnerID = fx.passengerBID
		loserID = fx.passengerAID
	}
	_ = winResA

	// 3. Cancelacion voluntaria sin consumir intento + 3 rechazos bloquean el 4to intento
	reqManual, err := svc.CreateRequest(ctx, loserID, fx.tripManualID, CreateRequestInput{
		Recogida: PointInput{Lat: -12.1191, Lng: -77.0290, Nombre: "Miraflores"},
		Destino:  PointInput{Lat: -12.0942, Lng: -77.0365, Nombre: "San Isidro"},
		Asientos: 1,
	})
	if err != nil {
		t.Fatalf("manual CreateRequest failed: %v", err)
	}
	cancelRes, err := svc.CancelRequest(ctx, loserID, uuid.MustParse(reqManual.SolicitudID))
	if err != nil {
		t.Fatalf("voluntary CancelRequest failed: %v", err)
	}
	if cancelRes.IntentosConsumidos != 0 || cancelRes.CuentaParaLimite {
		t.Fatalf("voluntary cancel consumed attempt: %+v", cancelRes)
	}

	// Buscar el driverID de tripManualID
	var driverManualID uuid.UUID
	_ = pool.QueryRow(ctx, `SELECT conductor_id FROM viaje WHERE id = $1`, fx.tripManualID).Scan(&driverManualID)

	port := svc.Port()
	for i := 0; i < 3; i++ {
		r, rErr := svc.CreateRequest(ctx, loserID, fx.tripManualID, CreateRequestInput{
			Recogida: PointInput{Lat: -12.1191, Lng: -77.0290, Nombre: "Miraflores"},
			Destino:  PointInput{Lat: -12.0942, Lng: -77.0365, Nombre: "San Isidro"},
			Asientos: 1,
		})
		if rErr != nil {
			t.Fatalf("attempt %d create failed: %v", i+1, rErr)
		}
		if err := port.RejectRequest(ctx, nil, uuid.MustParse(r.SolicitudID), driverManualID, "Sin cupo"); err != nil {
			t.Fatalf("attempt %d reject failed: %v", i+1, err)
		}
	}
	if _, err := svc.CreateRequest(ctx, loserID, fx.tripManualID, CreateRequestInput{
		Recogida: PointInput{Lat: -12.1191, Lng: -77.0290, Nombre: "Miraflores"},
		Destino:  PointInput{Lat: -12.0942, Lng: -77.0365, Nombre: "San Isidro"},
		Asientos: 1,
	}); err == nil {
		t.Fatal("4th attempt should fail with MAX_ATTEMPTS_REACHED")
	}

	// 4. Confirmacion en cascada: winner tiene hold en tripAutoID; crea solicitud en tripManualID -> acepta -> confirma -> cancela el hold en tripAutoID
	manualReqWinner, err := svc.CreateRequest(ctx, winnerID, fx.tripManualID, CreateRequestInput{
		Recogida: PointInput{Lat: -12.1191, Lng: -77.0290, Nombre: "Miraflores"},
		Destino:  PointInput{Lat: -12.0942, Lng: -77.0365, Nombre: "San Isidro"},
		Asientos: 2,
	})
	if err != nil {
		t.Fatalf("winner CreateRequest manual failed: %v", err)
	}
	var monedaPEN uuid.UUID
	_ = pool.QueryRow(ctx, `SELECT id FROM moneda WHERE codigo='PEN'`).Scan(&monedaPEN)

	holdManual, err := port.AcceptRequestAndCreateHold(ctx, nil, contracts.AcceptRequestCmd{
		SolicitudID:          uuid.MustParse(manualReqWinner.SolicitudID),
		ViajeID:              fx.tripManualID,
		DriverID:             driverManualID,
		MonedaID:             monedaPEN,
		FraccionRecogida:     0.0,
		FraccionDestino:      1.0,
		DistanciaReservadaKm: 5.80,
		PrecioOriginal:       40.60,
		PrecioTotal:          40.60,
		HoldTTLSeconds:       60,
	})
	if err != nil {
		t.Fatalf("AcceptRequestAndCreateHold failed: %v", err)
	}

	confirmRes, err := svc.ConfirmReservation(ctx, winnerID, holdManual.ReservaID)
	if err != nil {
		t.Fatalf("ConfirmReservation failed: %v", err)
	}
	if confirmRes.RetencionesCerradas != 1 {
		t.Fatalf("expected 1 other hold cancelled in cascade, got %d", confirmRes.RetencionesCerradas)
	}
	if notifier.chatCreated == 0 {
		t.Fatal("expected CreateReservationChat to be invoked on confirm")
	}

	// 5. Modificaciones: 1 cambio recogida OK, 2do falla; 1 cambio destino OK, 2do falla; reduccion asientos con pago digital programa credito 24h
	if _, err := svc.ModifyPickup(ctx, winnerID, holdManual.ReservaID, ModifyPointRequest{
		Punto:  PointInput{Lat: -12.1140, Lng: -77.0305, Nombre: "Av. Arequipa cdra. 42"},
		Motivo: "Mas cerca",
	}); err != nil {
		t.Fatalf("first ModifyPickup failed: %v", err)
	}
	if _, err := svc.ModifyPickup(ctx, winnerID, holdManual.ReservaID, ModifyPointRequest{
		Punto: PointInput{Lat: -12.1100, Lng: -77.0315, Nombre: "Segundo intento"},
	}); err == nil {
		t.Fatal("second ModifyPickup should fail with MODIFICATION_LIMIT_REACHED")
	}

	if _, err := svc.ModifyDestination(ctx, winnerID, holdManual.ReservaID, ModifyPointRequest{
		Punto: PointInput{Lat: -12.0990, Lng: -77.0350, Nombre: "Parque Javier Prado"},
	}); err != nil {
		t.Fatalf("first ModifyDestination failed: %v", err)
	}
	if _, err := svc.ModifyDestination(ctx, winnerID, holdManual.ReservaID, ModifyPointRequest{
		Punto: PointInput{Lat: -12.0950, Lng: -77.0362, Nombre: "Segundo destino"},
	}); err == nil {
		t.Fatal("second ModifyDestination should fail with MODIFICATION_LIMIT_REACHED")
	}

	// Insertar pago digital simulado (solo fixture de prueba) para validar retencion 24h al reducir asientos.
	if _, err := pool.Exec(ctx, `
		INSERT INTO pago (reserva_id, pasajero_id, moneda_id, metodo_original, monto_bruto, monto_descuento, monto_total, monto_digital, estado, confirmado_at)
		VALUES ($1, $2, $3, 'digital', 32.00, 0, 32.00, 32.00, 'pagado', NOW())`,
		holdManual.ReservaID, winnerID, monedaPEN); err != nil {
		t.Fatalf("insert test pago failed: %v", err)
	}

	seatMod, err := svc.ModifySeats(ctx, winnerID, holdManual.ReservaID, ModifySeatsRequest{Asientos: 1, Motivo: "Viajo solo"})
	if err != nil {
		t.Fatalf("ModifySeats reduce failed: %v", err)
	}
	if !seatMod.CreditoDiferido24h || wallet.delayedCalls != 1 {
		t.Fatalf("expected 24h delayed credit scheduled, got mod=%+v walletCalls=%d", seatMod, wallet.delayedCalls)
	}

	// 6. Probar BookingPort de ciclo de vida (Boarded + CompleteEarly)
	if err := port.MarkReservationBoarded(ctx, nil, holdManual.ReservaID, driverManualID); err != nil {
		t.Fatalf("MarkReservationBoarded failed: %v", err)
	}
	if err := port.CompleteEarlyByPassenger(ctx, nil, holdManual.ReservaID, winnerID, geo.Point{Lat: -12.104, Lng: -77.033}, 0.6, 1.5, 5.25); err != nil {
		t.Fatalf("CompleteEarlyByPassenger failed: %v", err)
	}

	myBookings, err := svc.ListMyBookings(ctx, winnerID)
	if err != nil || len(myBookings.Reservas) == 0 {
		t.Fatalf("ListMyBookings failed: err=%v bookings=%+v", err, myBookings)
	}
	if myBookings.Reservas[0].SolicitudID == nil || *myBookings.Reservas[0].SolicitudID == "" {
		t.Fatalf("expected SolicitudID populated in ListMyBookings, got %+v", myBookings.Reservas[0])
	}
}

func TestSearchBookingsIntegrationDisjointHoldExpiredAndPorts(t *testing.T) {
	pool := openDevPool(t)
	ctx := context.Background()

	var monedaPEN uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM moneda WHERE codigo = 'PEN'`).Scan(&monedaPEN); err != nil {
		t.Fatalf("lookup PEN currency failed: %v", err)
	}

	rutaID := uuid.New()
	driverID := uuid.New()
	perfilID := uuid.New()
	vehiculoID := uuid.New()
	passengerAID := uuid.New()
	passengerBID := uuid.New()
	passengerCID := uuid.New()
	driver2ID := uuid.New()
	perfil2ID := uuid.New()
	vehiculo2ID := uuid.New()
	driver3ID := uuid.New()
	perfil3ID := uuid.New()
	vehiculo3ID := uuid.New()

	disjointTripID := uuid.New()
	holdTripID := uuid.New()
	cancelTripID := uuid.New()

	seedDriverAndTrip := func(tx pgx.Tx, dID, pID, vID, tripID uuid.UUID, prefix string, capTotal int, autoAccept bool) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO usuario (id, nombres, apellidos, correo, telefono, password_hash, pais_id, estado, correo_verificado, telefono_verificado, identidad_verificada)
			VALUES ($1, $2, 'Test', $3, $4, 'hash', (SELECT id FROM pais WHERE codigo_iso2='PE'), 'activo', TRUE, TRUE, TRUE)`,
			dID, "Conductor "+prefix, fmt.Sprintf("%s-%s@test.pe", prefix, dID.String()[:8]), "+5195"+fmt.Sprintf("%07d", time.Now().UnixNano()%10000000)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO perfil_conductor (id, usuario_id, estado, calificacion_promedio, total_viajes, aprobado_at)
			VALUES ($1, $2, 'aprobado', 4.9, 10, NOW())`, pID, dID); err != nil {
			return err
		}
		placa := prefix[:1] + vID.String()[:2] + "-" + vID.String()[9:12]
		if _, err := tx.Exec(ctx, `
			INSERT INTO vehiculo (id, perfil_conductor_id, placa, marca, modelo, anio, color, capacidad_pasajeros, tipo, estado)
			VALUES ($1, $2, $3, 'Toyota', 'Yaris', 2023, 'Gris', 4, 'sedan', 'aprobado')`, vID, pID, placa); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO viaje (
				id, codigo, conductor_id, vehiculo_id, ruta_id, moneda_id,
				salida_programada_at, estado, acepta_reservas, aceptacion_automatica, gps_confiable,
				fraccion_avance_ruta, capacidad_total, tipo_tarifa, precio_asiento_completo, tarifa_km,
				desvio_maximo_km, distancia_operativa_km, ruta_operativa
			)
			VALUES (
				$1, $2, $3, $4, $5, $6,
				NOW() + INTERVAL '5 hours', 'publicado', TRUE, $7, TRUE,
				0.0, $8, 'por_asiento', 24.00, 4.00,
				2.00, 5.80, ST_GeogFromText('SRID=4326;LINESTRING(-77.0290 -12.1191, -77.0320 -12.1060, -77.0365 -12.0942)')
			)`, tripID, prefix+tripID.String()[:6], dID, vID, rutaID, monedaPEN, autoAccept, capTotal); err != nil {
			return err
		}
		return nil
	}

	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		passengers := []struct {
			id   uuid.UUID
			name string
			tag  string
		}{
			{passengerAID, "Pasajero Uno", "p1"},
			{passengerBID, "Pasajero Dos", "p2"},
			{passengerCID, "Pasajero Tres", "p3"},
		}
		for i, p := range passengers {
			if _, err := tx.Exec(ctx, `
				INSERT INTO usuario (id, nombres, apellidos, correo, telefono, password_hash, pais_id, estado, correo_verificado, telefono_verificado, identidad_verificada)
				VALUES ($1, $2, 'OneRoute', $3, $4, 'hash', (SELECT id FROM pais WHERE codigo_iso2='PE'), 'activo', TRUE, TRUE, TRUE)`,
				p.id, p.name, fmt.Sprintf("%s-%s@test.pe", p.tag, p.id.String()[:8]), fmt.Sprintf("+5196%d%06d", i, time.Now().UnixNano()%1000000)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO usuario (id, nombres, apellidos, correo, telefono, password_hash, pais_id, estado, correo_verificado, telefono_verificado, identidad_verificada)
			VALUES ($1, 'Conductor Principal', 'Test', $2, $3, 'hash', (SELECT id FROM pais WHERE codigo_iso2='PE'), 'activo', TRUE, TRUE, TRUE)`,
			driverID, fmt.Sprintf("dp-%s@test.pe", driverID.String()[:8]), "+5197"+fmt.Sprintf("%07d", time.Now().UnixNano()%10000000)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO perfil_conductor (id, usuario_id, estado, calificacion_promedio, total_viajes, aprobado_at)
			VALUES ($1, $2, 'aprobado', 4.9, 10, NOW())`, perfilID, driverID); err != nil {
			return err
		}
		placa1 := "D" + vehiculoID.String()[:2] + "-" + vehiculoID.String()[9:12]
		if _, err := tx.Exec(ctx, `
			INSERT INTO vehiculo (id, perfil_conductor_id, placa, marca, modelo, anio, color, capacidad_pasajeros, tipo, estado)
			VALUES ($1, $2, $3, 'Hyundai', 'Accent', 2023, 'Azul', 4, 'sedan', 'aprobado')`, vehiculoID, perfilID, placa1); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO ruta (id, nombre, origen_nombre, destino_nombre, geometria, distancia_km, creado_por)
			VALUES (
				$1, 'Ruta Test Disjunta', 'Ovalo Miraflores', 'San Isidro',
				ST_GeogFromText('SRID=4326;LINESTRING(-77.0290 -12.1191, -77.0320 -12.1060, -77.0365 -12.0942)'),
				5.80, $2
			)`, rutaID, driverID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO viaje (
				id, codigo, conductor_id, vehiculo_id, ruta_id, moneda_id,
				salida_programada_at, estado, acepta_reservas, aceptacion_automatica, gps_confiable,
				fraccion_avance_ruta, capacidad_total, tipo_tarifa, precio_asiento_completo, tarifa_km,
				desvio_maximo_km, distancia_operativa_km, ruta_operativa
			)
			VALUES (
				$1, $2, $3, $4, $5, $6,
				NOW() + INTERVAL '5 hours', 'publicado', TRUE, TRUE, TRUE,
				0.0, 1, 'por_asiento', 24.00, 4.00,
				2.00, 5.80, ST_GeogFromText('SRID=4326;LINESTRING(-77.0290 -12.1191, -77.0320 -12.1060, -77.0365 -12.0942)')
			)`, disjointTripID, "DJ"+disjointTripID.String()[:6], driverID, vehiculoID, rutaID, monedaPEN); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO viaje_segmento (viaje_id, orden, origen, destino, fraccion_inicio, fraccion_fin, distancia_km, capacidad, precio_por_asiento)
			VALUES (
				$1, 1,
				ST_GeogFromText('SRID=4326;POINT(-77.0290 -12.1191)'),
				ST_GeogFromText('SRID=4326;POINT(-77.0365 -12.0942)'),
				0.0, 1.0, 5.80, 1, 24.00
			)`, disjointTripID); err != nil {
			return err
		}

		if err := seedDriverAndTrip(tx, driver2ID, perfil2ID, vehiculo2ID, holdTripID, "HE", 3, true); err != nil {
			return err
		}
		if err := seedDriverAndTrip(tx, driver3ID, perfil3ID, vehiculo3ID, cancelTripID, "CT", 3, false); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("setup edge-case fixtures failed: %v", err)
	}

	t.Cleanup(func() {
		c, cancelCleanup := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancelCleanup()
		trips := []uuid.UUID{disjointTripID, holdTripID, cancelTripID}
		_, _ = pool.Exec(c, `DELETE FROM pago WHERE reserva_id IN (SELECT id FROM reserva WHERE viaje_id = ANY($1))`, trips)
		_, _ = pool.Exec(c, `DELETE FROM reserva_evento WHERE reserva_id IN (SELECT id FROM reserva WHERE viaje_id = ANY($1))`, trips)
		_, _ = pool.Exec(c, `DELETE FROM reserva_modificacion WHERE reserva_id IN (SELECT id FROM reserva WHERE viaje_id = ANY($1))`, trips)
		_, _ = pool.Exec(c, `DELETE FROM reserva_segmento WHERE reserva_id IN (SELECT id FROM reserva WHERE viaje_id = ANY($1))`, trips)
		_, _ = pool.Exec(c, `DELETE FROM reserva WHERE viaje_id = ANY($1)`, trips)
		_, _ = pool.Exec(c, `DELETE FROM solicitud_reserva WHERE viaje_id = ANY($1)`, trips)
		_, _ = pool.Exec(c, `DELETE FROM viaje WHERE id = ANY($1)`, trips)
		_, _ = pool.Exec(c, `DELETE FROM ruta WHERE id = $1`, rutaID)
		_, _ = pool.Exec(c, `DELETE FROM vehiculo WHERE id = ANY($1)`, []uuid.UUID{vehiculoID, vehiculo2ID, vehiculo3ID})
		_, _ = pool.Exec(c, `DELETE FROM perfil_conductor WHERE id = ANY($1)`, []uuid.UUID{perfilID, perfil2ID, perfil3ID})
		_, _ = pool.Exec(c, `DELETE FROM usuario WHERE id = ANY($1)`, []uuid.UUID{driverID, driver2ID, driver3ID, passengerAID, passengerBID, passengerCID})
	})

	wallet := &spyWallet{}
	notifier := &spyNotifier{}
	repo := NewRepository(pool)
	svc := NewService(repo, Dependencies{
		Wallet:       wallet,
		Notification: notifier,
	})
	port := svc.Port()

	// (a) Tramos NO solapados [0.0, ~0.35] y [~0.65, 1.0] en viaje capacidad_total=1 con viaje_segmento [0,1] presente.
	t.Run("tramos_no_solapados_capacidad_1", func(t *testing.T) {
		resA, err := svc.CreateRequest(ctx, passengerAID, disjointTripID, CreateRequestInput{
			Recogida: PointInput{Lat: -12.1191, Lng: -77.0290, Nombre: "Miraflores"},
			Destino:  PointInput{Lat: -12.10993, Lng: -77.03110, Nombre: "Tramo Sur Fin"},
			Asientos: 1,
		})
		if err != nil {
			t.Fatalf("passenger A disjoint CreateRequest failed: %v", err)
		}
		resB, err := svc.CreateRequest(ctx, passengerBID, disjointTripID, CreateRequestInput{
			Recogida: PointInput{Lat: -12.10246, Lng: -77.03335, Nombre: "Tramo Norte Inicio"},
			Destino:  PointInput{Lat: -12.0942, Lng: -77.0365, Nombre: "San Isidro"},
			Asientos: 1,
		})
		if err != nil {
			t.Fatalf("passenger B disjoint CreateRequest failed: %v", err)
		}

		if _, err := svc.ConfirmReservation(ctx, passengerAID, uuid.MustParse(*resA.ReservaID)); err != nil {
			t.Fatalf("confirm A failed: %v", err)
		}
		if _, err := svc.ConfirmReservation(ctx, passengerBID, uuid.MustParse(*resB.ReservaID)); err != nil {
			t.Fatalf("confirm B failed: %v", err)
		}

		segments, err := repo.ListTripSegments(ctx, disjointTripID)
		if err != nil || len(segments) != 1 {
			t.Fatalf("ListTripSegments failed: err=%v len=%d", err, len(segments))
		}
		if segments[0].AsientosOcupados != 1 || segments[0].AsientosDisponibles != 0 {
			t.Fatalf("expected peak occupied=1 available=0 in [0,1], got %+v", segments[0])
		}

		gapQuote, err := svc.QuoteTrip(ctx, disjointTripID, QuoteRequest{
			Recogida: PointInput{Lat: -12.1070, Lng: -77.03177},
			Destino:  PointInput{Lat: -12.1045, Lng: -77.03256},
			Asientos: 1,
		})
		if err != nil {
			t.Fatalf("QuoteTrip in free middle gap failed: %v", err)
		}
		if gapQuote.AsientosDisponibles != 1 {
			t.Fatalf("expected 1 seat available in middle gap, got %d", gapQuote.AsientosDisponibles)
		}

		// Cerrar las reservas del subtest para liberar uq_pasajero_reserva_activa en subtests posteriores.
		if err := port.MarkReservationCompleted(ctx, nil, uuid.MustParse(*resA.ReservaID)); err != nil {
			t.Fatalf("complete disjoint A failed: %v", err)
		}
		if err := port.MarkReservationCompleted(ctx, nil, uuid.MustParse(*resB.ReservaID)); err != nil {
			t.Fatalf("complete disjoint B failed: %v", err)
		}
	})

	// (b) HOLD_EXPIRED persistido tras fallo de ConfirmReservation.
	t.Run("hold_expired_persists_expirada", func(t *testing.T) {
		holdResp, err := svc.CreateRequest(ctx, passengerCID, holdTripID, CreateRequestInput{
			Recogida: PointInput{Lat: -12.1191, Lng: -77.0290, Nombre: "Miraflores"},
			Destino:  PointInput{Lat: -12.0942, Lng: -77.0365, Nombre: "San Isidro"},
			Asientos: 2,
		})
		if err != nil || holdResp.ReservaID == nil {
			t.Fatalf("CreateRequest for hold_expired failed: err=%v resp=%+v", err, holdResp)
		}
		resID := uuid.MustParse(*holdResp.ReservaID)
		if _, err := pool.Exec(ctx, `UPDATE reserva SET hold_expira_at = NOW() - INTERVAL '10 seconds' WHERE id = $1`, resID); err != nil {
			t.Fatalf("force hold_expira_at failed: %v", err)
		}

		occ, err := repo.MaxOccupiedSeatsInInterval(ctx, pool, holdTripID, nil, 0.0, 1.0)
		if err != nil {
			t.Fatalf("MaxOccupiedSeatsInInterval failed: %v", err)
		}
		if occ != 0 {
			t.Fatalf("expired hold should occupy 0 seats, got %d", occ)
		}

		_, confirmErr := svc.ConfirmReservation(ctx, passengerCID, resID)
		var coder httpx.HTTPStatusCoder
		if !errors.As(confirmErr, &coder) || coder.ErrorCode() != "HOLD_EXPIRED" {
			t.Fatalf("expected HOLD_EXPIRED error, got %v", confirmErr)
		}

		var dbEstado string
		if err := pool.QueryRow(ctx, `SELECT estado FROM reserva WHERE id = $1`, resID).Scan(&dbEstado); err != nil {
			t.Fatalf("query reserva estado failed: %v", err)
		}
		if dbEstado != "expirada" {
			t.Fatalf("expected reserva.estado == 'expirada' persisted, got %q", dbEstado)
		}
	})

	// (c) BookingPort: MarkReservationNoShow, MarkReservationCompleted y CancelReservationsByTrip.
	t.Run("booking_port_noshow_completed_cancel_by_trip", func(t *testing.T) {
		// Reusar holdTripID (capacidad 3): crear 2 reservas confirmadas para probar NoShow y Completed.
		req1, err := svc.CreateRequest(ctx, passengerAID, holdTripID, CreateRequestInput{
			Recogida: PointInput{Lat: -12.1191, Lng: -77.0290, Nombre: "Miraflores"},
			Destino:  PointInput{Lat: -12.0942, Lng: -77.0365, Nombre: "San Isidro"},
			Asientos: 1,
		})
		if err != nil {
			t.Fatalf("create req1 failed: %v", err)
		}
		res1ID := uuid.MustParse(*req1.ReservaID)
		if _, err := svc.ConfirmReservation(ctx, passengerAID, res1ID); err != nil {
			t.Fatalf("confirm res1 failed: %v", err)
		}
		if err := port.MarkReservationNoShow(ctx, nil, res1ID, driver2ID); err != nil {
			t.Fatalf("MarkReservationNoShow failed: %v", err)
		}
		var state1 string
		if err := pool.QueryRow(ctx, `SELECT estado FROM reserva WHERE id = $1`, res1ID).Scan(&state1); err != nil {
			t.Fatalf("query res1 estado failed: %v", err)
		}
		if state1 != "no_show" {
			t.Fatalf("expected state no_show, got %q", state1)
		}

		req2, err := svc.CreateRequest(ctx, passengerBID, holdTripID, CreateRequestInput{
			Recogida: PointInput{Lat: -12.1191, Lng: -77.0290, Nombre: "Miraflores"},
			Destino:  PointInput{Lat: -12.0942, Lng: -77.0365, Nombre: "San Isidro"},
			Asientos: 1,
		})
		if err != nil {
			t.Fatalf("create req2 failed: %v", err)
		}
		res2ID := uuid.MustParse(*req2.ReservaID)
		if _, err := svc.ConfirmReservation(ctx, passengerBID, res2ID); err != nil {
			t.Fatalf("confirm res2 failed: %v", err)
		}
		if err := port.MarkReservationCompleted(ctx, nil, res2ID); err != nil {
			t.Fatalf("MarkReservationCompleted failed: %v", err)
		}
		var state2 string
		if err := pool.QueryRow(ctx, `SELECT estado FROM reserva WHERE id = $1`, res2ID).Scan(&state2); err != nil {
			t.Fatalf("query res2 estado failed: %v", err)
		}
		if state2 != "completada" {
			t.Fatalf("expected state completada, got %q", state2)
		}

		// En cancelTripID (manual): pasajero A deja solicitud pendiente; pasajero B obtiene hold + confirmacion + pago digital.
		pendingReq, err := svc.CreateRequest(ctx, passengerAID, cancelTripID, CreateRequestInput{
			Recogida: PointInput{Lat: -12.1191, Lng: -77.0290, Nombre: "Miraflores"},
			Destino:  PointInput{Lat: -12.0942, Lng: -77.0365, Nombre: "San Isidro"},
			Asientos: 1,
		})
		if err != nil {
			t.Fatalf("create pendingReq failed: %v", err)
		}
		reqToAccept, err := svc.CreateRequest(ctx, passengerBID, cancelTripID, CreateRequestInput{
			Recogida: PointInput{Lat: -12.1191, Lng: -77.0290, Nombre: "Miraflores"},
			Destino:  PointInput{Lat: -12.0942, Lng: -77.0365, Nombre: "San Isidro"},
			Asientos: 1,
		})
		if err != nil {
			t.Fatalf("create reqToAccept failed: %v", err)
		}
		holdC, err := port.AcceptRequestAndCreateHold(ctx, nil, contracts.AcceptRequestCmd{
			SolicitudID:          uuid.MustParse(reqToAccept.SolicitudID),
			ViajeID:              cancelTripID,
			DriverID:             driver3ID,
			MonedaID:             monedaPEN,
			FraccionRecogida:     0.0,
			FraccionDestino:      1.0,
			DistanciaReservadaKm: 5.80,
			PrecioOriginal:       24.00,
			PrecioTotal:          24.00,
			HoldTTLSeconds:       60,
		})
		if err != nil {
			t.Fatalf("AcceptRequestAndCreateHold failed: %v", err)
		}
		if _, err := svc.ConfirmReservation(ctx, passengerBID, holdC.ReservaID); err != nil {
			t.Fatalf("confirm holdC failed: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO pago (reserva_id, pasajero_id, moneda_id, metodo_original, monto_bruto, monto_descuento, monto_total, monto_digital, estado, confirmado_at)
			VALUES ($1, $2, $3, 'digital', 24.00, 0, 24.00, 24.00, 'pagado', NOW())`,
			holdC.ReservaID, passengerBID, monedaPEN); err != nil {
			t.Fatalf("insert test pago failed: %v", err)
		}

		cancelled, err := port.CancelReservationsByTrip(ctx, nil, cancelTripID, driver3ID, "Emergencia mecanica")
		if err != nil {
			t.Fatalf("CancelReservationsByTrip failed: %v", err)
		}
		if len(cancelled) != 1 || cancelled[0].ReservaID != holdC.ReservaID || !cancelled[0].WasPaidDigital {
			t.Fatalf("unexpected CancelReservationsByTrip output: %+v", cancelled)
		}

		var solEstado, resEstado string
		if err := pool.QueryRow(ctx, `SELECT estado FROM solicitud_reserva WHERE id = $1`, uuid.MustParse(pendingReq.SolicitudID)).Scan(&solEstado); err != nil {
			t.Fatalf("query pending solicitud estado failed: %v", err)
		}
		if err := pool.QueryRow(ctx, `SELECT estado FROM reserva WHERE id = $1`, holdC.ReservaID).Scan(&resEstado); err != nil {
			t.Fatalf("query cancelled reserva estado failed: %v", err)
		}
		if solEstado != "cancelada" || resEstado != "cancelada" {
			t.Fatalf("expected both cancelada, got solicitud=%q reserva=%q", solEstado, resEstado)
		}
	})
}
