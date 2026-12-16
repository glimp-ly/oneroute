package activegps

import (
	"context"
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
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/realtime"
)

var (
	idConductorPrueba = uuid.New()
	idPasajeroPrueba  = uuid.New()
	idViajePrueba     = uuid.New()
	idReservaPrueba   = uuid.New()
)

// fakeRepo es un doble en memoria del repositorio. Solo reproduce el
// comportamiento observado por la capa de servicio; no ejecuta SQL.
type fakeRepo struct {
	puntos         map[uuid.UUID]bool
	ultima         GpsPointDTO
	inicio         time.Time
	fin            time.Time
	reserva        *reservationRow
	noShow         *noShowRow
	config         map[string]float64
	distanciaKm    float64
	sinUbicacion   bool
	historial      int
	cancelacion    *cancelacionParams
	calificacion   *calificacionParams
	contraparte    bool
	publicaciones  int
	tracking       *trackingRow
	publicTracking *publicTrackingRow
	pago           *paymentRow
	activas        []uuid.UUID
	enlace         *trackingLinkParams
}

func (f *fakeRepo) InsertGPSPoint(_ context.Context, _ db.DBTX, p gpsInsertParams) (bool, error) {
	if f.puntos == nil {
		f.puntos = make(map[uuid.UUID]bool)
	}
	if f.puntos[p.ClientEventID] {
		return false, nil
	}
	f.puntos[p.ClientEventID] = true
	return true, nil
}

func (f *fakeRepo) LastLocation(_ context.Context, _ db.DBTX, _ uuid.UUID) (GpsPointDTO, error) {
	return f.ultima, nil
}

func (f *fakeRepo) TripTimestamps(_ context.Context, _ db.DBTX, _ uuid.UUID) (time.Time, time.Time, string, error) {
	return f.inicio, f.fin, "en_curso", nil
}

func (f *fakeRepo) GetReservation(_ context.Context, _ db.DBTX, _ uuid.UUID) (*reservationRow, error) {
	return f.reserva, nil
}

func (f *fakeRepo) ActiveReservationsByTrip(_ context.Context, _ db.DBTX, _ uuid.UUID) ([]uuid.UUID, error) {
	return f.activas, nil
}

func (f *fakeRepo) ReservationForPassengerInTrip(_ context.Context, _ db.DBTX, _ uuid.UUID, pasajeroID uuid.UUID) (*reservationRow, error) {
	if f.reserva != nil && f.reserva.PasajeroID == pasajeroID {
		return f.reserva, nil
	}
	return nil, nil
}

func (f *fakeRepo) PaymentForReservation(_ context.Context, _ db.DBTX, _ uuid.UUID) (*paymentRow, error) {
	return f.pago, nil
}

func (f *fakeRepo) ConfigNumber(_ context.Context, _ db.DBTX, clave string, fallback float64) float64 {
	if valor, ok := f.config[clave]; ok {
		return valor
	}
	return fallback
}

func (f *fakeRepo) GetNoShow(_ context.Context, _ db.DBTX, _ uuid.UUID) (*noShowRow, error) {
	return f.noShow, nil
}

func (f *fakeRepo) UpsertNoShowArrival(_ context.Context, _ db.DBTX, _ uuid.UUID, llegada, vencimiento time.Time, marcadoPor uuid.UUID) (*noShowRow, error) {
	fila := &noShowRow{
		ID:                  uuid.New(),
		LlegadaConductorAt:  &llegada,
		VencimientoEsperaAt: &vencimiento,
		MarcadoPor:          marcadoPor,
	}
	f.noShow = fila
	return fila, nil
}

func (f *fakeRepo) ExtendNoShowWait(_ context.Context, _ db.DBTX, _ uuid.UUID, hasta time.Time) (*noShowRow, error) {
	if f.noShow == nil {
		return nil, nil
	}
	f.noShow.ExtensionHastaAt = &hasta
	f.noShow.VencimientoEsperaAt = &hasta
	return f.noShow, nil
}

func (f *fakeRepo) MarkNoShow(_ context.Context, _ db.DBTX, _ uuid.UUID, marcadoPor uuid.UUID, observaciones string) (time.Time, error) {
	if f.noShow == nil || f.noShow.VencimientoEsperaAt == nil || f.noShow.VencimientoEsperaAt.After(time.Now().UTC()) {
		return time.Time{}, nil
	}
	ahora := time.Now().UTC()
	f.noShow.MarcadoAt = ahora
	f.noShow.MarcadoPor = marcadoPor
	f.noShow.Observaciones = &observaciones
	return ahora, nil
}

func (f *fakeRepo) InsertHistorialNoShow(_ context.Context, _ db.DBTX, _, _, _ uuid.UUID) error {
	f.historial++
	return nil
}

func (f *fakeRepo) DistanceToPickupKm(_ context.Context, _ db.DBTX, _, _ uuid.UUID) (float64, bool, error) {
	return f.distanciaKm, !f.sinUbicacion, nil
}

func (f *fakeRepo) InsertCancelacion(_ context.Context, _ db.DBTX, p cancelacionParams) (uuid.UUID, error) {
	copia := p
	f.cancelacion = &copia
	return uuid.New(), nil
}

func (f *fakeRepo) InsertTrackingLink(_ context.Context, _ db.DBTX, p trackingLinkParams) (uuid.UUID, time.Time, error) {
	copia := p
	f.enlace = &copia
	return uuid.New(), p.ExpiraAt, nil
}

func (f *fakeRepo) RevokeTrackingLink(_ context.Context, _ db.DBTX, linkID, _ uuid.UUID) (*trackingRow, error) {
	if f.tracking == nil {
		return nil, nil
	}
	revocado := time.Now().UTC()
	fila := &trackingRow{ID: linkID, ViajeID: idViajePrueba, ExpiraAt: f.tracking.ExpiraAt, Activo: false, RevocadoAt: &revocado}
	return fila, nil
}

func (f *fakeRepo) GetPublicTracking(_ context.Context, _ db.DBTX, _ string) (*publicTrackingRow, error) {
	return f.publicTracking, nil
}

func (f *fakeRepo) InsertCalificacion(_ context.Context, _ db.DBTX, p calificacionParams) (uuid.UUID, error) {
	copia := p
	f.calificacion = &copia
	return uuid.New(), nil
}

func (f *fakeRepo) CounterpartRated(_ context.Context, _ db.DBTX, _, _ uuid.UUID) (bool, error) {
	return f.contraparte, nil
}

func (f *fakeRepo) PublishCounterpartRating(_ context.Context, _ db.DBTX, _, _ uuid.UUID) ([]ratingTarget, error) {
	f.publicaciones++
	if !f.contraparte {
		return nil, nil
	}
	// La contraparte califico al pasajero; la calificacion actual es del pasajero al conductor.
	return []ratingTarget{{EvaluadoID: idPasajeroPrueba, RolEvaluado: "pasajero"}}, nil
}

// fakeTrip implementa TripPort registrando las transiciones y el progreso GPS.
type fakeTrip struct {
	snap            *contracts.TripSnapshot
	transiciones    int
	progresos       int
	rebuilds        int
	rebuildTripID   uuid.UUID
	rebuildErr      error
	ultimoEWKT      string
	ultimaFraccion  float64
	ultimoConfiable bool
}

func (f *fakeTrip) GetTripForBooking(_ context.Context, viajeID uuid.UUID) (*contracts.TripSnapshot, error) {
	copia := *f.snap
	copia.ViajeID = viajeID
	return &copia, nil
}

func (f *fakeTrip) UpdateOperationalRoute(context.Context, pgx.Tx, uuid.UUID, string, float64) error {
	return nil
}

func (f *fakeTrip) AddOperationalStop(context.Context, pgx.Tx, contracts.AddStopCmd) (uuid.UUID, error) {
	return uuid.New(), nil
}

func (f *fakeTrip) CancelAllTripBookingsTrigger(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string) error {
	return nil
}

func (f *fakeTrip) TransitionTripState(_ context.Context, _ pgx.Tx, _ uuid.UUID, _ uuid.UUID, _ []string, toState string) error {
	f.transiciones++
	f.snap.Estado = toState
	return nil
}

func (f *fakeTrip) UpdateGPSProgress(_ context.Context, _ pgx.Tx, _ uuid.UUID, ewkt string, fraccion float64, confiable bool) error {
	f.progresos++
	f.ultimoEWKT = ewkt
	f.ultimaFraccion = fraccion
	f.ultimoConfiable = confiable
	return nil
}

func (f *fakeTrip) RebuildOperationalRoute(_ context.Context, viajeID uuid.UUID) error {
	f.rebuilds++
	f.rebuildTripID = viajeID
	return f.rebuildErr
}

// fakeBooking implementa BookingPort con contadores de las transiciones usadas.
type fakeBooking struct {
	completadas   int
	noShows       int
	abordajes     int
	anticipadas   int
	cancelaciones int
}

func (f *fakeBooking) AcceptRequestAndCreateHold(context.Context, pgx.Tx, contracts.AcceptRequestCmd) (*contracts.HoldReservationResult, error) {
	return &contracts.HoldReservationResult{}, nil
}

func (f *fakeBooking) RejectRequest(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string) error {
	return nil
}

func (f *fakeBooking) CancelReservationsByTrip(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string) ([]contracts.CancelledBookingInfo, error) {
	return nil, nil
}

func (f *fakeBooking) CompleteEarlyByPassenger(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, geo.Point, float64, float64, float64) error {
	f.anticipadas++
	return nil
}

func (f *fakeBooking) MarkReservationNoShow(context.Context, pgx.Tx, uuid.UUID, uuid.UUID) error {
	f.noShows++
	return nil
}

func (f *fakeBooking) MarkReservationBoarded(context.Context, pgx.Tx, uuid.UUID, uuid.UUID) error {
	f.abordajes++
	return nil
}

func (f *fakeBooking) MarkReservationCompleted(context.Context, pgx.Tx, uuid.UUID) error {
	f.completadas++
	return nil
}

func (f *fakeBooking) CancelReservation(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string) error {
	f.cancelaciones++
	return nil
}

func (f *fakeBooking) CreateConfirmedReservationFromDemand(_ context.Context, _ pgx.Tx, cmd contracts.DirectReservationCmd) (*contracts.DirectReservationResult, error) {
	return &contracts.DirectReservationResult{
		ReservaID:  uuid.New(),
		Codigo:     "RES-DEM-FAKE",
		ViajeID:    cmd.ViajeID,
		PasajeroID: cmd.PasajeroID,
		Estado:     "confirmada",
	}, nil
}

// fakeWallet implementa WalletPort registrando creditos, liquidaciones y propinas.
type fakeWallet struct {
	creditos  []float64
	tipos     []string
	settleCmd *contracts.SettlePaymentCmd
	tipCmd    *contracts.TipCmd
	pagoID    uuid.UUID
}

func (f *fakeWallet) EnsureUserWallets(context.Context, pgx.Tx, uuid.UUID) error { return nil }

func (f *fakeWallet) HasSufficientCommissionBalance(context.Context, uuid.UUID) (bool, error) {
	return true, nil
}

func (f *fakeWallet) CreditPassengerRefund(_ context.Context, _ pgx.Tx, _ uuid.UUID, refType string, _ uuid.UUID, amount float64, _ string) error {
	f.creditos = append(f.creditos, amount)
	f.tipos = append(f.tipos, refType)
	return nil
}

func (f *fakeWallet) CreditPassengerBalance(context.Context, pgx.Tx, uuid.UUID, string, uuid.UUID, float64, string) error {
	return nil
}

func (f *fakeWallet) ScheduleDelayedCredit(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, uuid.UUID, uuid.UUID, float64, time.Time, string) error {
	return nil
}

func (f *fakeWallet) SettleRidePayment(_ context.Context, _ pgx.Tx, cmd contracts.SettlePaymentCmd) (*contracts.SettlePaymentResult, error) {
	copia := cmd
	f.settleCmd = &copia
	return &contracts.SettlePaymentResult{
		PagoID:     f.pagoID,
		Estado:     "pagado",
		MontoTotal: cmd.Amount,
	}, nil
}

func (f *fakeWallet) ProcessTipPayment(_ context.Context, _ pgx.Tx, cmd contracts.TipCmd) (uuid.UUID, error) {
	copia := cmd
	f.tipCmd = &copia
	return f.pagoID, nil
}

// fakeNotification, fakeIdentity y fakeHub registran las llamadas realizadas.
type fakeNotification struct {
	comandos []contracts.NotifyCmd
}

func (f *fakeNotification) Notify(_ context.Context, cmd contracts.NotifyCmd) error {
	f.comandos = append(f.comandos, cmd)
	return nil
}

func (f *fakeNotification) CreateReservationChat(context.Context, pgx.Tx, uuid.UUID) error {
	return nil
}

func (f *fakeNotification) CloseReservationChat(context.Context, pgx.Tx, uuid.UUID) error { return nil }

type fakeIdentity struct {
	recalculados int
	roles        []string
}

func (f *fakeIdentity) GetUserSummary(context.Context, uuid.UUID) (*contracts.UserSummary, error) {
	return &contracts.UserSummary{}, nil
}

func (f *fakeIdentity) GetEmergencyContacts(context.Context, uuid.UUID) ([]contracts.EmergencyContactDTO, error) {
	return nil, nil
}

func (f *fakeIdentity) RecalculateRatingStats(_ context.Context, _ pgx.Tx, _ uuid.UUID, rol string) error {
	f.recalculados++
	f.roles = append(f.roles, rol)
	return nil
}

type fakeHub struct {
	eventos []string
	salas   []string
}

func (f *fakeHub) Publish(room, event string, _ any) {
	f.salas = append(f.salas, room)
	f.eventos = append(f.eventos, event)
}

func reservaDePrueba(estado string) *reservationRow {
	return &reservationRow{
		ID:                 idReservaPrueba,
		ViajeID:            idViajePrueba,
		ViajeConductorID:   idConductorPrueba,
		ViajeEstado:        "en_curso",
		PasajeroID:         idPasajeroPrueba,
		Estado:             estado,
		AsientosReservados: 1,
		PrecioTotal:        100,
		MonedaCodigo:       "PEN",
		FraccionRecogida:   0.1,
		FraccionDestino:    0.9,
	}
}

func servicioDePrueba(repo *fakeRepo) (*Service, *fakeTrip, *fakeBooking, *fakeWallet, *fakeNotification, *fakeIdentity, *fakeHub) {
	trip := &fakeTrip{snap: &contracts.TripSnapshot{
		ViajeID:            idViajePrueba,
		ConductorID:        idConductorPrueba,
		Estado:             "en_curso",
		FraccionAvanceRuta: 0.2,
	}}
	booking := &fakeBooking{}
	wallet := &fakeWallet{pagoID: uuid.New()}
	notification := &fakeNotification{}
	identity := &fakeIdentity{}
	hub := &fakeHub{}

	svc := NewService(nil, Dependencies{
		Booking:      booking,
		Wallet:       wallet,
		Notification: notification,
		Identity:     identity,
		Trip:         trip,
		Hub:          hub,
	})
	svc.repo = repo
	return svc, trip, booking, wallet, notification, identity, hub
}

// Dado un lote con un client_event_id repetido, Cuando se ingesta dos veces,
// Entonces solo se inserta una fila y el conteo de duplicados es uno.
func TestIngestGPSIdempotente(t *testing.T) {
	repo := &fakeRepo{
		ultima: GpsPointDTO{Lat: -12.04, Lng: -77.04, FraccionAvance: 0.35, RegistradoAt: time.Now().UTC()},
	}
	svc, trip, _, _, _, _, hub := servicioDePrueba(repo)
	ctx := context.Background()
	evento := uuid.New()
	req := GpsBatchRequest{Puntos: []GpsPointInput{
		{ClientEventID: evento, Lat: -12.04, Lng: -77.04, RegistradoAt: time.Now().UTC()},
		{ClientEventID: evento, Lat: -12.05, Lng: -77.05, RegistradoAt: time.Now().UTC()},
	}}

	respuesta, err := svc.IngestGPS(ctx, idConductorPrueba, idViajePrueba, req)
	if err != nil {
		t.Fatalf("IngestGPS devolvio error: %v", err)
	}
	if respuesta.Recibidos != 2 || respuesta.Insertados != 1 || respuesta.Duplicados != 1 {
		t.Fatalf("conteos incorrectos: recibidos=%d insertados=%d duplicados=%d",
			respuesta.Recibidos, respuesta.Insertados, respuesta.Duplicados)
	}
	if len(repo.puntos) != 1 {
		t.Fatalf("se esperaba una sola muestra persistida y hay %d", len(repo.puntos))
	}
	if trip.progresos != 1 || !trip.ultimoConfiable {
		t.Fatalf("el progreso GPS reliable no se actualizo: progresos=%d", trip.progresos)
	}
	if len(hub.eventos) != 1 || hub.eventos[0] != "trip.gps_updated" {
		t.Fatalf("evento WS inesperado: %v", hub.eventos)
	}
}

// Dado un lote offline sin posicion previa, Cuando se ingesta, Entonces la
// respuesta usa la muestra recibida en lugar de la coordenada (0,0) de la BD.
func TestIngestGPSOfflineSinPosicionPrevia(t *testing.T) {
	repo := &fakeRepo{}
	svc, _, _, _, _, _, _ := servicioDePrueba(repo)
	evento := uuid.New()
	req := GpsBatchRequest{Puntos: []GpsPointInput{{
		ClientEventID:           evento,
		Lat:                     -12.2,
		Lng:                     -77.1,
		RegistradoAt:            time.Now().UTC(),
		EsSincronizacionOffline: true,
	}}}

	respuesta, err := svc.IngestGPS(context.Background(), idConductorPrueba, idViajePrueba, req)
	if err != nil {
		t.Fatalf("IngestGPS devolvio error: %v", err)
	}
	if respuesta.UltimaUbicacion.Lat != -12.2 || respuesta.UltimaUbicacion.Lng != -77.1 {
		t.Fatalf("coordenada de respuesta incorrecta: %+v", respuesta.UltimaUbicacion)
	}
	if respuesta.GPSConfiable {
		t.Fatal("un lote offline no debe marcarse como confiable")
	}
}

// Dada una espera que aun no vence, Cuando el conductor declara no-show,
// Entonces se rechaza la operacion sin liberar la reserva ni cobrar.
func TestNoShowAntesDelVencimiento(t *testing.T) {
	vencimiento := time.Now().UTC().Add(3 * time.Minute)
	repo := &fakeRepo{
		reserva: reservaDePrueba("confirmada"),
		noShow: &noShowRow{
			ID:                  uuid.New(),
			VencimientoEsperaAt: &vencimiento,
		},
	}
	svc, _, booking, wallet, _, _, _ := servicioDePrueba(repo)

	_, err := svc.DeclareNoShow(context.Background(), idConductorPrueba, idReservaPrueba, NoShowRequest{})
	if err == nil {
		t.Fatal("se esperaba rechazo por espera no vencida")
	}
	if booking.noShows != 0 || repo.historial != 0 || len(wallet.creditos) != 0 {
		t.Fatal("el no-show rechazo no debia mutar reserva, historial ni billetera")
	}
}

// Dada una espera vencida, Cuando se declara el no-show, Entonces se registra
// el historial, se libera la reserva y no hay cobro digital.
func TestNoShowDespuesDelVencimiento(t *testing.T) {
	vencimiento := time.Now().UTC().Add(-time.Minute)
	repo := &fakeRepo{
		reserva: reservaDePrueba("confirmada"),
		noShow: &noShowRow{
			ID:                  uuid.New(),
			VencimientoEsperaAt: &vencimiento,
		},
	}
	svc, _, booking, wallet, _, _, _ := servicioDePrueba(repo)

	respuesta, err := svc.DeclareNoShow(context.Background(), idConductorPrueba, idReservaPrueba, NoShowRequest{Observaciones: "No llego"})
	if err != nil {
		t.Fatalf("DeclareNoShow devolvio error: %v", err)
	}
	if !respuesta.SinCobroDigital || respuesta.Estado != "no_show" {
		t.Fatalf("respuesta de no-show incorrecta: %+v", respuesta)
	}
	if booking.noShows != 1 || repo.historial != 1 || len(wallet.creditos) != 0 {
		t.Fatalf("mutaciones incorrectas: noShows=%d historial=%d creditos=%d",
			booking.noShows, repo.historial, len(wallet.creditos))
	}
}

// Dada una cancelacion, Cuando el conductor esta lejos, cerca o en el punto,
// Entonces el reembolso es 100%, el configurado (50%) o 0% respectivamente.
func TestCancelReservationPorDistancia(t *testing.T) {
	casos := []struct {
		nombre       string
		distancia    float64
		sinUbicacion bool
		porcentaje   float64
		importe      float64
		creditos     int
	}{
		{"conductor lejos", 3.0, false, 100, 100, 1},
		{"conductor cerca", 1.0, false, 50, 50, 1},
		{"conductor en el punto", 0.0, false, 0, 0, 0},
		{"sin ubicacion conocida", 0.0, true, 100, 100, 1},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			repo := &fakeRepo{
				reserva:      reservaDePrueba("confirmada"),
				distanciaKm:  caso.distancia,
				sinUbicacion: caso.sinUbicacion,
				pago: &paymentRow{
					ID:             uuid.New(),
					MetodoOriginal: "digital",
					MontoTotal:     100,
					MontoDigital:   100,
					Estado:         "pagado",
					MonedaCodigo:   "PEN",
				},
			}
			svc, _, booking, wallet, _, _, _ := servicioDePrueba(repo)

			respuesta, err := svc.CancelReservation(context.Background(), idPasajeroPrueba, idReservaPrueba,
				CancelReservationRequest{Motivo: "Ya no viajo"})
			if err != nil {
				t.Fatalf("CancelReservation devolvio error: %v", err)
			}
			if respuesta.PorcentajeReembolso != caso.porcentaje || respuesta.ImporteReembolso != caso.importe {
				t.Fatalf("reembolso incorrecto: porcentaje=%v importe=%v", respuesta.PorcentajeReembolso, respuesta.ImporteReembolso)
			}
			if len(wallet.creditos) != caso.creditos {
				t.Fatalf("se esperaban %d creditos y hay %d", caso.creditos, len(wallet.creditos))
			}
			if repo.cancelacion == nil || repo.cancelacion.ActorTipo != "pasajero" {
				t.Fatal("no se registro la cancelacion del pasajero")
			}
			if booking.cancelaciones != 1 {
				t.Fatalf("se esperaba 1 cancelacion en BookingPort y hay %d", booking.cancelaciones)
			}
		})
	}
}

// Dada una calificacion, Cuando la contraparte ya califico, Entonces ambas se
// publican de inmediato; en caso contrario se programa para 24 horas.
func TestCalificacionCiega(t *testing.T) {
	casos := []struct {
		nombre             string
		contraparte        bool
		publicada          bool
		publicarProgramado bool
		recalculados       int
		publicaciones      int
	}{
		{"sin contraparte", false, false, true, 0, 0},
		{"con contraparte", true, true, false, 2, 1},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			repo := &fakeRepo{
				reserva:     reservaDePrueba("completada"),
				contraparte: caso.contraparte,
			}
			svc, _, _, _, _, identity, _ := servicioDePrueba(repo)

			respuesta, err := svc.RateReservation(context.Background(), idPasajeroPrueba, idReservaPrueba,
				RateRequest{Puntuacion: 5, Etiquetas: []string{"puntual"}})
			if err != nil {
				t.Fatalf("RateReservation devolvio error: %v", err)
			}
			if respuesta.Publicada != caso.publicada {
				t.Fatalf("publicada: se esperaba %v y se obtuvo %v", caso.publicada, respuesta.Publicada)
			}
			if caso.publicarProgramado {
				if respuesta.PublicarAt == nil || time.Until(*respuesta.PublicarAt) < 23*time.Hour {
					t.Fatal("la publicacion ciega debia programarse a 24 horas")
				}
			} else if respuesta.PublicarAt != nil {
				t.Fatal("la publicacion inmediata no debe tener fecha programada")
			}
			if identity.recalculados != caso.recalculados {
				t.Fatalf("recalculados: se esperaba %d y hay %d", caso.recalculados, identity.recalculados)
			}
			if repo.publicaciones != caso.publicaciones {
				t.Fatalf("publicaciones de contraparte: se esperaba %d y hay %d", caso.publicaciones, repo.publicaciones)
			}
			if repo.calificacion == nil || repo.calificacion.RolEvaluado != "conductor" {
				t.Fatal("el pasajero debia calificar al conductor")
			}
		})
	}
}

// Dada una calificacion con puntuacion fuera de 1..5, Cuando se envia,
// Entonces se rechaza antes de escribir en la tabla de calificaciones.
func TestRateReservationPuntuacionInvalida(t *testing.T) {
	casos := []struct {
		nombre     string
		puntuacion int
	}{
		{"cero", 0},
		{"seis", 6},
		{"negativa", -1},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			repo := &fakeRepo{reserva: reservaDePrueba("completada")}
			svc, _, _, _, _, _, _ := servicioDePrueba(repo)

			_, err := svc.RateReservation(context.Background(), idPasajeroPrueba, idReservaPrueba,
				RateRequest{Puntuacion: caso.puntuacion})
			if err == nil {
				t.Fatal("se esperaba rechazo por puntuacion invalida")
			}
			if repo.calificacion != nil {
				t.Fatal("no se debio insertar ninguna calificacion")
			}
		})
	}
}

// Dado un abordaje con pago digital y header de simulacion, Cuando se confirma,
// Entonces se liquida en PEN con el resultado simulado del contexto.
func TestBoardPassengerLiquidaPago(t *testing.T) {
	repo := &fakeRepo{
		reserva: reservaDePrueba("confirmada"),
		pago: &paymentRow{
			ID:             uuid.New(),
			MetodoOriginal: "digital",
			MontoTotal:     80,
			Estado:         "pendiente",
			MonedaCodigo:   "PEN",
		},
	}
	svc, _, booking, wallet, _, _, _ := servicioDePrueba(repo)
	ctx := WithMockPaymentOutcome(context.Background(), "failed")

	respuesta, err := svc.BoardPassenger(ctx, idConductorPrueba, idReservaPrueba)
	if err != nil {
		t.Fatalf("BoardPassenger devolvio error: %v", err)
	}
	if booking.abordajes != 1 || wallet.settleCmd == nil {
		t.Fatal("el abordaje no liquido el pago")
	}
	if wallet.settleCmd.Amount != 80 || wallet.settleCmd.Currency != monedaPEN {
		t.Fatalf("liquidacion incorrecta: monto=%v moneda=%s", wallet.settleCmd.Amount, wallet.settleCmd.Currency)
	}
	if wallet.settleCmd.SimulatedOutcome != "failed" {
		t.Fatalf("el resultado simulado no llego al puerto: %q", wallet.settleCmd.SimulatedOutcome)
	}
	if respuesta.Moneda != monedaPEN || respuesta.Estado != "en_curso" {
		t.Fatalf("respuesta de abordaje incorrecta: %+v", respuesta)
	}
}

// Dado un viaje publicado, Cuando el conductor lo inicia y luego lo completa,
// Entonces se registran dos transiciones y se completan sus reservas activas.
func TestIniciarYCompletarViaje(t *testing.T) {
	repo := &fakeRepo{
		inicio:  time.Now().UTC(),
		fin:     time.Now().UTC(),
		activas: []uuid.UUID{idReservaPrueba},
	}
	svc, trip, booking, _, _, _, hub := servicioDePrueba(repo)
	trip.snap.Estado = "publicado"
	ctx := context.Background()

	inicio, err := svc.StartTrip(ctx, idConductorPrueba, idViajePrueba)
	if err != nil {
		t.Fatalf("StartTrip devolvio error: %v", err)
	}
	if inicio.Estado != "en_curso" {
		t.Fatalf("estado de inicio incorrecto: %s", inicio.Estado)
	}

	fin, err := svc.CompleteTrip(ctx, idConductorPrueba, idViajePrueba)
	if err != nil {
		t.Fatalf("CompleteTrip devolvio error: %v", err)
	}
	if fin.ReservasCompletadas != 1 || booking.completadas != 1 || trip.transiciones != 2 {
		t.Fatalf("finalizacion incorrecta: reservas=%d transiciones=%d", fin.ReservasCompletadas, trip.transiciones)
	}
	if len(hub.eventos) != 2 {
		t.Fatalf("se esperaban dos eventos de estado y hay %d", len(hub.eventos))
	}
}

// Dado un frame gps.ping del WebSocket, Cuando se delega al servicio, Entonces
// se ingresa una unica muestra con el client_event_id del mensaje.
func TestHandleWSMessageGPSPing(t *testing.T) {
	repo := &fakeRepo{
		ultima: GpsPointDTO{Lat: -12.04, Lng: -77.04, RegistradoAt: time.Now().UTC()},
	}
	svc, trip, _, _, _, _, _ := servicioDePrueba(repo)
	mensaje := realtime.ClientMessage{
		Type:          "gps.ping",
		ViajeID:       idViajePrueba.String(),
		ClientEventID: uuid.New().String(),
		Lat:           -12.04,
		Lng:           -77.04,
		RecordedAt:    time.Now().UTC().Format(time.RFC3339Nano),
	}

	svc.HandleWSMessage(context.Background(), idConductorPrueba, mensaje)
	if len(repo.puntos) != 1 || trip.progresos != 1 {
		t.Fatalf("el ping no se ingreso: puntos=%d progresos=%d", len(repo.puntos), trip.progresos)
	}
}

// Dada una reserva confirmada sin fila previa en pago, Cuando se confirma el
// abordaje, Entonces BoardPassenger invoca SettleRidePayment con el monto de la
// reserva y metodo efectivo por defecto.
func TestBoardPassengerSinPagoPrevio(t *testing.T) {
	reserva := reservaDePrueba("confirmada")
	reserva.PrecioTotal = 45.50
	repo := &fakeRepo{
		reserva: reserva,
		pago:    nil,
	}
	svc, _, booking, wallet, _, _, _ := servicioDePrueba(repo)

	respuesta, err := svc.BoardPassenger(context.Background(), idConductorPrueba, idReservaPrueba)
	if err != nil {
		t.Fatalf("BoardPassenger sin pago previo devolvio error: %v", err)
	}
	if booking.abordajes != 1 {
		t.Fatalf("se esperaba 1 abordaje en BookingPort y hay %d", booking.abordajes)
	}
	if wallet.settleCmd == nil {
		t.Fatal("SettleRidePayment no fue invocado")
	}
	if wallet.settleCmd.Amount != 45.50 || wallet.settleCmd.MetodoOriginal != "efectivo" || wallet.settleCmd.Currency != monedaPEN {
		t.Fatalf("comando de liquidacion inesperado: %+v", wallet.settleCmd)
	}
	if respuesta.MontoTotal != 45.50 || respuesta.Estado != "en_curso" || respuesta.EstadoPago != "pagado" || respuesta.MetodoPago != "efectivo" {
		t.Fatalf("respuesta de abordaje inesperada: %+v", respuesta)
	}
}

func TestRateReservationRechazaPropinaEnApp(t *testing.T) {
	repo := &fakeRepo{reserva: reservaDePrueba("completada")}
	svc, _, _, _, _, _, _ := servicioDePrueba(repo)

	_, err := svc.RateReservation(context.Background(), idPasajeroPrueba, idReservaPrueba, RateRequest{
		Puntuacion:    5,
		PropinaMonto:  10,
		PropinaMetodo: "billetera",
		ClientEventID: uuid.New().String(),
	})
	if err == nil {
		t.Fatal("se esperaba rechazo cuando se intenta enviar propina in-app")
	}
	if repo.calificacion != nil {
		t.Fatal("no se debia guardar calificacion cuando se rechaza la propina in-app")
	}
}

// Dada una reserva cancelada sin pago, con pago no pagado, en efectivo o con
// descuento promocional, Cuando se cancela, Entonces nunca se acredita saldo
// gratuito y el reembolso queda acotado al monto no efectivo realmente pagado.
func TestCancelReservationGuardiaDePago(t *testing.T) {
	casos := []struct {
		nombre        string
		pago          *paymentRow
		esperadoImp   float64
		reembolsado   bool
		creditosCount int
	}{
		{
			nombre:        "sin pago inicial",
			pago:          nil,
			esperadoImp:   0,
			reembolsado:   false,
			creditosCount: 0,
		},
		{
			nombre: "pago pendiente sin cobrar",
			pago: &paymentRow{
				ID:           uuid.New(),
				MontoTotal:   100,
				MontoDigital: 100,
				Estado:       "pendiente",
			},
			esperadoImp:   0,
			reembolsado:   false,
			creditosCount: 0,
		},
		{
			nombre: "pago pagado en efectivo",
			pago: &paymentRow{
				ID:            uuid.New(),
				MontoTotal:    100,
				MontoEfectivo: 100,
				Estado:        "pagado",
			},
			esperadoImp:   0,
			reembolsado:   false,
			creditosCount: 0,
		},
		{
			nombre: "pago mixto con descuento acota reembolso al monto pagado no efectivo",
			pago: &paymentRow{
				ID:             uuid.New(),
				MontoTotal:     60,
				MontoBilletera: 20,
				MontoDigital:   40,
				Estado:         "pagado",
			},
			esperadoImp:   60,
			reembolsado:   true,
			creditosCount: 1,
		},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			repo := &fakeRepo{
				reserva:     reservaDePrueba("confirmada"),
				distanciaKm: 5.0,
				pago:        caso.pago,
			}
			svc, _, _, wallet, _, _, _ := servicioDePrueba(repo)

			resp, err := svc.CancelReservation(context.Background(), idPasajeroPrueba, idReservaPrueba,
				CancelReservationRequest{Motivo: "Cambio de planes"})
			if err != nil {
				t.Fatalf("CancelReservation devolvio error: %v", err)
			}
			if resp.ImporteReembolso != caso.esperadoImp || resp.Reembolsado != caso.reembolsado {
				t.Fatalf("reembolso inesperado: importe=%v reembolsado=%v", resp.ImporteReembolso, resp.Reembolsado)
			}
			if len(wallet.creditos) != caso.creditosCount {
				t.Fatalf("creditos en billetera: se esperaban %d y hay %d", caso.creditosCount, len(wallet.creditos))
			}
			if caso.creditosCount == 1 && wallet.creditos[0] != caso.esperadoImp {
				t.Fatalf("monto acreditado %v, esperado %v", wallet.creditos[0], caso.esperadoImp)
			}
		})
	}
}

// Dada una reserva de multiples asientos que finaliza anticipadamente, Cuando
// se recalcula la tarifa, Entonces multiplica por asientos_reservados y solo
// acredita la diferencia si existe un pago no efectivo en estado pagado.
func TestEarlyFinishMultiAsientoYGuardiaDePago(t *testing.T) {
	// Dos puntos separados aproximadamente 5.56 km (0.05 grados de latitud).
	pickupLat, pickupLng := -12.0000, -77.0000
	earlyLat, earlyLng := -12.0500, -77.0000
	distReal := roundKm(geo.HaversineKm(geo.Point{Lat: pickupLat, Lng: pickupLng}, geo.Point{Lat: earlyLat, Lng: earlyLng}))
	distReservada := roundKm(distReal * 2)

	t.Run("por_asiento multiplica por asientos y acredita diferencia pagada", func(t *testing.T) {
		reserva := reservaDePrueba("en_curso")
		reserva.AsientosReservados = 2
		reserva.PrecioTotal = 80
		reserva.FraccionRecogida = 0
		reserva.FraccionDestino = 1
		reserva.DistanciaReservadaKm = distReservada
		reserva.PickupLat = pickupLat
		reserva.PickupLng = pickupLng

		repo := &fakeRepo{
			reserva: reserva,
			pago: &paymentRow{
				ID:           uuid.New(),
				MontoTotal:   80,
				MontoDigital: 80,
				Estado:       "pagado",
			},
		}
		svc, trip, _, wallet, _, _, _ := servicioDePrueba(repo)
		trip.snap.TipoTarifa = "por_asiento"
		trip.snap.PrecioAsientoCompleto = 40

		resp, err := svc.EarlyFinish(context.Background(), idPasajeroPrueba, idReservaPrueba, EarlyFinishRequest{
			Punto: PointInput{Lat: earlyLat, Lng: earlyLng},
		})
		if err != nil {
			t.Fatalf("EarlyFinish devolvio error: %v", err)
		}
		if math.Abs(resp.PrecioNuevo-40.0) > 0.05 {
			t.Fatalf("precio_nuevo esperado ~40.00 para 2 asientos al 50%%, se obtuvo %v", resp.PrecioNuevo)
		}
		if math.Abs(resp.CreditoPasajero-resp.Diferencia) > 0.01 || len(wallet.creditos) != 1 {
			t.Fatalf("credito esperado igual a diferencia (%v), se obtuvo credito=%v count=%d", resp.Diferencia, resp.CreditoPasajero, len(wallet.creditos))
		}
	})

	t.Run("por_km multiplica por asientos y acota credito al monto pagado no efectivo", func(t *testing.T) {
		reserva := reservaDePrueba("en_curso")
		reserva.AsientosReservados = 3
		reserva.PrecioTotal = 60
		reserva.FraccionRecogida = 0
		reserva.FraccionDestino = 1
		reserva.DistanciaReservadaKm = distReservada
		reserva.PickupLat = pickupLat
		reserva.PickupLng = pickupLng

		repo := &fakeRepo{
			reserva: reserva,
			pago: &paymentRow{
				ID:             uuid.New(),
				MontoTotal:     15,
				MontoBilletera: 5,
				MontoDigital:   10,
				Estado:         "pagado",
			},
		}
		svc, trip, _, wallet, _, _, _ := servicioDePrueba(repo)
		trip.snap.TipoTarifa = "por_km"
		trip.snap.TarifaKm = 2.0

		resp, err := svc.EarlyFinish(context.Background(), idPasajeroPrueba, idReservaPrueba, EarlyFinishRequest{
			Punto: PointInput{Lat: earlyLat, Lng: earlyLng},
		})
		if err != nil {
			t.Fatalf("EarlyFinish devolvio error: %v", err)
		}
		esperadoPrecio := roundPEN(2.0 * distReal * 3)
		if resp.PrecioNuevo != esperadoPrecio {
			t.Fatalf("precio_nuevo esperado %v para 3 asientos, se obtuvo %v", esperadoPrecio, resp.PrecioNuevo)
		}
		if resp.CreditoPasajero != 15 || len(wallet.creditos) != 1 || wallet.creditos[0] != 15 {
			t.Fatalf("credito debia acotarse a 15 PEN pagados, se obtuvo %v (%v)", resp.CreditoPasajero, wallet.creditos)
		}
	})

	t.Run("sin pago o en efectivo no acredita saldo", func(t *testing.T) {
		for _, caso := range []struct {
			nombre string
			pago   *paymentRow
		}{
			{"sin pago", nil},
			{"efectivo", &paymentRow{ID: uuid.New(), MontoTotal: 80, MontoEfectivo: 80, Estado: "pagado"}},
		} {
			t.Run(caso.nombre, func(t *testing.T) {
				reserva := reservaDePrueba("en_curso")
				reserva.AsientosReservados = 2
				reserva.PrecioTotal = 80
				reserva.FraccionRecogida = 0
				reserva.FraccionDestino = 1
				reserva.DistanciaReservadaKm = distReservada
				reserva.PickupLat = pickupLat
				reserva.PickupLng = pickupLng

				repo := &fakeRepo{reserva: reserva, pago: caso.pago}
				svc, trip, _, wallet, _, _, _ := servicioDePrueba(repo)
				trip.snap.TipoTarifa = "por_asiento"
				trip.snap.PrecioAsientoCompleto = 40

				resp, err := svc.EarlyFinish(context.Background(), idPasajeroPrueba, idReservaPrueba, EarlyFinishRequest{
					Punto: PointInput{Lat: earlyLat, Lng: earlyLng},
				})
				if err != nil {
					t.Fatalf("EarlyFinish devolvio error: %v", err)
				}
				if resp.CreditoPasajero != 0 || len(wallet.creditos) != 0 {
					t.Fatalf("no debia acreditarse saldo sin pago no efectivo: credito=%v creditos=%v", resp.CreditoPasajero, wallet.creditos)
				}
			})
		}
	})
}

// Dada una reserva con intento de propina in-app, Cuando se envia calificacion,
// Entonces se rechaza porque las propinas son directas al conductor fuera de la app.
func TestRateReservationPropinaRequiereCompletada(t *testing.T) {
	for _, estado := range []string{"en_curso", "completada"} {
		repo := &fakeRepo{reserva: reservaDePrueba(estado)}
		svc, _, _, wallet, _, _, _ := servicioDePrueba(repo)

		_, err := svc.RateReservation(context.Background(), idPasajeroPrueba, idReservaPrueba, RateRequest{
			Puntuacion:    5,
			PropinaMonto:  10,
			PropinaMetodo: "digital",
			ClientEventID: uuid.New().String(),
		})
		if err == nil {
			t.Fatalf("se esperaba rechazo 422 al enviar propina in-app en estado %s", estado)
		}
		var appErr *httpx.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusUnprocessableEntity || appErr.Code != "VALIDATION_ERROR" {
			t.Fatalf("error inesperado: %v", err)
		}
		if wallet.tipCmd != nil || repo.calificacion != nil {
			t.Fatal("no debia procesarse propina ni insertar calificacion")
		}
	}
}

// Cuando APP_ENV=production, los overrides de X-Mock-Payment-Result se ignoran.
func TestMockPaymentOutcomeIgnoradoEnProduccion(t *testing.T) {
	t.Setenv("APP_ENV", "production")

	ctx := WithMockPaymentOutcome(context.Background(), "failed")
	if got := mockPaymentOutcome(ctx); got != "" {
		t.Fatalf("se esperaba resultado simulado vacio en produccion, se obtuvo %q", got)
	}

	req := httptest.NewRequest(http.MethodPost, "/reservations/test/board", nil)
	req.Header.Set("X-Mock-Payment-Result", "failed")
	if got := mockPaymentHeader(req); got != "" {
		t.Fatalf("el header mock debia ignorarse en produccion, se obtuvo %q", got)
	}
}

type fastFakeRepo struct {
	*fakeRepo
	meta       *tripGPSMeta
	projection geo.Projection
	projErr    error
	metaCalls  int
	batchCalls int
	projCalls  int
}

func (f *fastFakeRepo) TripGPSMeta(_ context.Context, _ db.DBTX, _ uuid.UUID) (*tripGPSMeta, error) {
	f.metaCalls++
	return f.meta, nil
}

func (f *fastFakeRepo) ProjectPointOnTripRoute(_ context.Context, _ db.DBTX, _ uuid.UUID, _ geo.Point) (geo.Projection, error) {
	f.projCalls++
	if f.projErr != nil {
		return geo.Projection{}, f.projErr
	}
	return f.projection, nil
}

func (f *fastFakeRepo) InsertGPSPointsBatch(_ context.Context, _ db.DBTX, params []gpsInsertParams) (int, int, error) {
	f.batchCalls++
	if f.puntos == nil {
		f.puntos = make(map[uuid.UUID]bool)
	}
	inserted := 0
	for _, p := range params {
		if !f.puntos[p.ClientEventID] {
			f.puntos[p.ClientEventID] = true
			inserted++
		}
	}
	return inserted, len(params) - inserted, nil
}

type failingTripGet struct {
	*fakeTrip
}

func (f *failingTripGet) GetTripForBooking(_ context.Context, _ uuid.UUID) (*contracts.TripSnapshot, error) {
	return nil, errors.New("GetTripForBooking no debe llamarse en ruta rapida GPS")
}

func TestIngestGPSFastPathBatchYProyeccionSQL(t *testing.T) {
	t.Run("usa TripGPSMeta, InsertGPSPointsBatch y ProjectPointOnTripRoute sin GetTripForBooking", func(t *testing.T) {
		repo := &fastFakeRepo{
			fakeRepo: &fakeRepo{
				ultima: GpsPointDTO{Lat: -12.06, Lng: -77.04, FraccionAvance: 0.42, RegistradoAt: time.Now().UTC()},
			},
			meta: &tripGPSMeta{
				ConductorID:        idConductorPrueba,
				Estado:             "en_curso",
				FraccionAvanceRuta: 0.1,
				DesvioMaximoKm:     1.5,
				HasRoute:           true,
			},
			projection: geo.Projection{Fraction: 0.42, DetourKm: 0.12},
		}
		trip := &failingTripGet{fakeTrip: &fakeTrip{snap: &contracts.TripSnapshot{ViajeID: idViajePrueba}}}
		svc := NewService(nil, Dependencies{Trip: trip, Hub: &fakeHub{}})
		svc.repo = repo

		dupID := uuid.New()
		resp, err := svc.IngestGPS(context.Background(), idConductorPrueba, idViajePrueba, GpsBatchRequest{
			Puntos: []GpsPointInput{
				{ClientEventID: dupID, Lat: -12.05, Lng: -77.04, RegistradoAt: time.Now().UTC()},
				{ClientEventID: dupID, Lat: -12.06, Lng: -77.04, RegistradoAt: time.Now().UTC()},
			},
		})
		if err != nil {
			t.Fatalf("IngestGPS devolvio error: %v", err)
		}
		if repo.metaCalls != 1 || repo.batchCalls != 1 || repo.projCalls != 1 {
			t.Fatalf("llamadas esperadas (1,1,1), obtenidas (%d,%d,%d)", repo.metaCalls, repo.batchCalls, repo.projCalls)
		}
		if resp.Insertados != 1 || resp.Duplicados != 1 || !resp.GPSConfiable {
			t.Fatalf("respuesta inesperada: %+v", resp)
		}
		if trip.progresos != 1 || trip.ultimaFraccion != 0.42 {
			t.Fatalf("progreso esperado 0.42 (1 llamada), obtenido %v (%d llamadas)", trip.ultimaFraccion, trip.progresos)
		}
	})

	t.Run("desvio mayor a desvio_maximo_km marca gps no confiable y omite UpdateGPSProgress", func(t *testing.T) {
		repo := &fastFakeRepo{
			fakeRepo: &fakeRepo{
				ultima: GpsPointDTO{Lat: -12.06, Lng: -77.04, FraccionAvance: 0.1, RegistradoAt: time.Now().UTC()},
			},
			meta: &tripGPSMeta{
				ConductorID:        idConductorPrueba,
				Estado:             "en_curso",
				FraccionAvanceRuta: 0.1,
				DesvioMaximoKm:     0.5,
				HasRoute:           true,
			},
			projection: geo.Projection{Fraction: 0.9, DetourKm: 2.0},
		}
		trip := &failingTripGet{fakeTrip: &fakeTrip{snap: &contracts.TripSnapshot{ViajeID: idViajePrueba}}}
		svc := NewService(nil, Dependencies{Trip: trip, Hub: &fakeHub{}})
		svc.repo = repo

		resp, err := svc.IngestGPS(context.Background(), idConductorPrueba, idViajePrueba, GpsBatchRequest{
			Puntos: []GpsPointInput{
				{ClientEventID: uuid.New(), Lat: -12.06, Lng: -77.04, RegistradoAt: time.Now().UTC()},
			},
		})
		if err != nil {
			t.Fatalf("IngestGPS devolvio error: %v", err)
		}
		if resp.GPSConfiable || trip.progresos != 0 {
			t.Fatalf("esperaba gps_confiable=false y 0 progresos, obtenido confiable=%v progresos=%d", resp.GPSConfiable, trip.progresos)
		}
	})
}

type sqlSpyRow struct {
	scanFn func(dest ...any) error
}

func (r sqlSpyRow) Scan(dest ...any) error {
	return r.scanFn(dest...)
}

type sqlSpyRows struct {
	pgx.Rows
	ids []int64
	idx int
}

func (r *sqlSpyRows) Next() bool {
	if r.idx >= len(r.ids) {
		return false
	}
	r.idx++
	return true
}

func (r *sqlSpyRows) Scan(dest ...any) error {
	*(dest[0].(*int64)) = r.ids[r.idx-1]
	return nil
}

func (r *sqlSpyRows) Err() error { return nil }
func (r *sqlSpyRows) Close()     {}

type sqlSpyDB struct {
	lastSQL  string
	lastArgs []any
	row      pgx.Row
	rows     pgx.Rows
}

func (s *sqlSpyDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (s *sqlSpyDB) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	s.lastSQL = sql
	s.lastArgs = args
	return s.rows, nil
}

func (s *sqlSpyDB) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	s.lastSQL = sql
	s.lastArgs = args
	return s.row
}

func TestRepositoryBatchAndDirectProjectionSQL(t *testing.T) {
	repo := NewRepository(nil)
	ctx := context.Background()

	t.Run("TripGPSMeta omite ST_AsEWKT", func(t *testing.T) {
		spy := &sqlSpyDB{
			row: sqlSpyRow{scanFn: func(dest ...any) error {
				*(dest[0].(*uuid.UUID)) = idConductorPrueba
				*(dest[1].(*string)) = "en_curso"
				*(dest[2].(*float64)) = 0.25
				*(dest[3].(*float64)) = 1.5
				*(dest[4].(*bool)) = true
				return nil
			}},
		}
		meta, err := repo.TripGPSMeta(ctx, spy, idViajePrueba)
		if err != nil {
			t.Fatalf("TripGPSMeta error: %v", err)
		}
		if strings.Contains(spy.lastSQL, "ST_AsEWKT") {
			t.Fatalf("TripGPSMeta no debe usar ST_AsEWKT: %s", spy.lastSQL)
		}
		if !meta.HasRoute || meta.ConductorID != idConductorPrueba || meta.DesvioMaximoKm != 1.5 {
			t.Fatalf("meta inesperado: %+v", meta)
		}
	})

	t.Run("ProjectPointOnTripRoute consulta viaje.ruta_operativa directamente", func(t *testing.T) {
		spy := &sqlSpyDB{
			row: sqlSpyRow{scanFn: func(dest ...any) error {
				*(dest[0].(*float64)) = 0.6
				*(dest[1].(*float64)) = 0.2
				return nil
			}},
		}
		proj, err := repo.ProjectPointOnTripRoute(ctx, spy, idViajePrueba, geo.Point{Lat: -12.1, Lng: -77.03})
		if err != nil {
			t.Fatalf("ProjectPointOnTripRoute error: %v", err)
		}
		if !strings.Contains(spy.lastSQL, "v.ruta_operativa") || !strings.Contains(spy.lastSQL, "ST_LineLocatePoint") {
			t.Fatalf("SQL inesperado: %s", spy.lastSQL)
		}
		if proj.Fraction != 0.6 || proj.DetourKm != 0.2 {
			t.Fatalf("proyeccion inesperada: %+v", proj)
		}
	})

	t.Run("InsertGPSPointsBatch usa UNNEST y cuenta duplicados", func(t *testing.T) {
		spy := &sqlSpyDB{rows: &sqlSpyRows{ids: []int64{101, 102}}}
		now := time.Now().UTC()
		ins, dup, err := repo.InsertGPSPointsBatch(ctx, spy, []gpsInsertParams{
			{ViajeID: idViajePrueba, ConductorID: idConductorPrueba, ClientEventID: uuid.New(), Punto: geo.Point{Lat: -12.1, Lng: -77.03}, RegistradoAt: now},
			{ViajeID: idViajePrueba, ConductorID: idConductorPrueba, ClientEventID: uuid.New(), Punto: geo.Point{Lat: -12.2, Lng: -77.04}, RegistradoAt: now},
			{ViajeID: idViajePrueba, ConductorID: idConductorPrueba, ClientEventID: uuid.New(), Punto: geo.Point{Lat: -12.3, Lng: -77.05}, RegistradoAt: now},
		})
		if err != nil {
			t.Fatalf("InsertGPSPointsBatch error: %v", err)
		}
		if !strings.Contains(spy.lastSQL, "UNNEST") || !strings.Contains(spy.lastSQL, "ON CONFLICT (client_event_id) DO NOTHING") {
			t.Fatalf("SQL batch inesperado: %s", spy.lastSQL)
		}
		if ins != 2 || dup != 1 {
			t.Fatalf("conteos esperados (2, 1), obtenidos (%d, %d)", ins, dup)
		}
	})
}

type tripPortNilRebuild struct {
	snap *contracts.TripSnapshot
}

func (t *tripPortNilRebuild) GetTripForBooking(_ context.Context, viajeID uuid.UUID) (*contracts.TripSnapshot, error) {
	cp := *t.snap
	cp.ViajeID = viajeID
	return &cp, nil
}
func (t *tripPortNilRebuild) UpdateOperationalRoute(context.Context, pgx.Tx, uuid.UUID, string, float64) error {
	return nil
}
func (t *tripPortNilRebuild) AddOperationalStop(context.Context, pgx.Tx, contracts.AddStopCmd) (uuid.UUID, error) {
	return uuid.New(), nil
}
func (t *tripPortNilRebuild) CancelAllTripBookingsTrigger(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string) error {
	return nil
}
func (t *tripPortNilRebuild) TransitionTripState(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, []string, string) error {
	return nil
}
func (t *tripPortNilRebuild) UpdateGPSProgress(context.Context, pgx.Tx, uuid.UUID, string, float64, bool) error {
	return nil
}
func (t *tripPortNilRebuild) RebuildOperationalRoute(context.Context, uuid.UUID) error {
	return nil
}

func TestRebuildTripRouteEnNoShowEarlyFinishYCancelacion(t *testing.T) {
	t.Run("invoca RebuildOperationalRoute tras commit en NoShow, EarlyFinish y CancelReservation", func(t *testing.T) {
		vencimiento := time.Now().UTC().Add(-time.Minute)
		repoNoShow := &fakeRepo{
			reserva: reservaDePrueba("confirmada"),
			noShow:  &noShowRow{ID: uuid.New(), VencimientoEsperaAt: &vencimiento},
		}
		svc, trip, _, _, _, _, _ := servicioDePrueba(repoNoShow)
		if _, err := svc.DeclareNoShow(context.Background(), idConductorPrueba, idReservaPrueba, NoShowRequest{}); err != nil {
			t.Fatalf("DeclareNoShow error: %v", err)
		}
		if trip.rebuilds != 1 || trip.rebuildTripID != idViajePrueba {
			t.Fatalf("DeclareNoShow esperaba rebuild=1 en %s, obtuvo %d (%s)", idViajePrueba, trip.rebuilds, trip.rebuildTripID)
		}

		repoEarly := &fakeRepo{reserva: reservaDePrueba("en_curso")}
		svcEarly, tripEarly, _, _, _, _, _ := servicioDePrueba(repoEarly)
		if _, err := svcEarly.EarlyFinish(context.Background(), idPasajeroPrueba, idReservaPrueba, EarlyFinishRequest{
			Punto: PointInput{Lat: -12.11, Lng: -77.03},
		}); err != nil {
			t.Fatalf("EarlyFinish error: %v", err)
		}
		if tripEarly.rebuilds != 1 || tripEarly.rebuildTripID != idViajePrueba {
			t.Fatalf("EarlyFinish esperaba rebuild=1 en %s, obtuvo %d (%s)", idViajePrueba, tripEarly.rebuilds, tripEarly.rebuildTripID)
		}

		repoCancel := &fakeRepo{reserva: reservaDePrueba("confirmada")}
		svcCancel, tripCancel, _, _, _, _, _ := servicioDePrueba(repoCancel)
		if _, err := svcCancel.CancelReservation(context.Background(), idPasajeroPrueba, idReservaPrueba, CancelReservationRequest{Motivo: "Cambio"}); err != nil {
			t.Fatalf("CancelReservation error: %v", err)
		}
		if tripCancel.rebuilds != 1 || tripCancel.rebuildTripID != idViajePrueba {
			t.Fatalf("CancelReservation esperaba rebuild=1 en %s, obtuvo %d (%s)", idViajePrueba, tripCancel.rebuilds, tripCancel.rebuildTripID)
		}
	})

	t.Run("error en RebuildOperationalRoute no revierte operacion ni falla respuesta", func(t *testing.T) {
		repo := &fakeRepo{reserva: reservaDePrueba("confirmada")}
		svc, trip, booking, _, _, _, _ := servicioDePrueba(repo)
		trip.rebuildErr = errors.New("routing caido")

		resp, err := svc.CancelReservation(context.Background(), idPasajeroPrueba, idReservaPrueba, CancelReservationRequest{Motivo: "Cambio"})
		if err != nil {
			t.Fatalf("CancelReservation no debia fallar si falla RebuildOperationalRoute: %v", err)
		}
		if resp.Estado != "cancelada" || booking.cancelaciones != 1 || trip.rebuilds != 1 {
			t.Fatalf("estado inesperado: resp=%+v cancelaciones=%d rebuilds=%d", resp, booking.cancelaciones, trip.rebuilds)
		}
	})

	t.Run("TripPort estandar y trip nil no fallan", func(t *testing.T) {
		repo := &fakeRepo{reserva: reservaDePrueba("confirmada")}
		svc := NewService(nil, Dependencies{
			Booking: &fakeBooking{},
			Trip:    &tripPortNilRebuild{snap: &contracts.TripSnapshot{ViajeID: idViajePrueba, ConductorID: idConductorPrueba, Estado: "en_curso"}},
		})
		svc.repo = repo
		if _, err := svc.CancelReservation(context.Background(), idPasajeroPrueba, idReservaPrueba, CancelReservationRequest{Motivo: "Cambio"}); err != nil {
			t.Fatalf("CancelReservation con stub estandar fallo: %v", err)
		}
		svc.rebuildTripRoute(context.Background(), idViajePrueba)
		svcNil := NewService(nil, Dependencies{Booking: &fakeBooking{}})
		svcNil.rebuildTripRoute(context.Background(), idViajePrueba)
	})
}
