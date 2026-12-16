package activegps

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/realtime"
)

const (
	claveEsperaNoShow    = "reserva.espera_no_show_minutos"
	claveDistanciaLejos  = "cancelacion.distancia_lejos_km"
	clavePorcentajeCerca = "cancelacion.porcentaje_reembolso_cerca"

	esperaNoShowFallback    = 5.0
	distanciaLejosFallback  = 2.0
	porcentajeCercaFallback = 50.0
	cancelacionEnPuntoKm    = 0.05

	precisionGPSConfiableMetros = 50.0
	desvioGPSFallbackKm         = 1.5
	horasPublicacionCiega       = 24

	monedaPEN = "PEN"

	categoriaViaje        = "viaje"
	categoriaReserva      = "reserva"
	categoriaPago         = "pago"
	categoriaCalificacion = "calificacion"
)

// repoOps es la superficie del repositorio que usa la capa de servicio. Permite
// sustituir el repositorio por un doble en pruebas unitarias sin base de datos.
type repoOps interface {
	InsertGPSPoint(ctx context.Context, q db.DBTX, p gpsInsertParams) (bool, error)
	LastLocation(ctx context.Context, q db.DBTX, viajeID uuid.UUID) (GpsPointDTO, error)
	TripTimestamps(ctx context.Context, q db.DBTX, viajeID uuid.UUID) (time.Time, time.Time, string, error)
	GetReservation(ctx context.Context, q db.DBTX, reservaID uuid.UUID) (*reservationRow, error)
	ActiveReservationsByTrip(ctx context.Context, q db.DBTX, viajeID uuid.UUID) ([]uuid.UUID, error)
	ReservationForPassengerInTrip(ctx context.Context, q db.DBTX, viajeID, pasajeroID uuid.UUID) (*reservationRow, error)
	PaymentForReservation(ctx context.Context, q db.DBTX, reservaID uuid.UUID) (*paymentRow, error)
	ConfigNumber(ctx context.Context, q db.DBTX, clave string, fallback float64) float64
	GetNoShow(ctx context.Context, q db.DBTX, reservaID uuid.UUID) (*noShowRow, error)
	UpsertNoShowArrival(ctx context.Context, q db.DBTX, reservaID uuid.UUID, llegada, vencimiento time.Time, marcadoPor uuid.UUID) (*noShowRow, error)
	ExtendNoShowWait(ctx context.Context, q db.DBTX, reservaID uuid.UUID, hasta time.Time) (*noShowRow, error)
	MarkNoShow(ctx context.Context, q db.DBTX, reservaID uuid.UUID, marcadoPor uuid.UUID, observaciones string) (time.Time, error)
	InsertHistorialNoShow(ctx context.Context, q db.DBTX, reservaID, noShowID, usuarioID uuid.UUID) error
	DistanceToPickupKm(ctx context.Context, q db.DBTX, viajeID, reservaID uuid.UUID) (float64, bool, error)
	InsertCancelacion(ctx context.Context, q db.DBTX, p cancelacionParams) (uuid.UUID, error)
	InsertTrackingLink(ctx context.Context, q db.DBTX, p trackingLinkParams) (uuid.UUID, time.Time, error)
	RevokeTrackingLink(ctx context.Context, q db.DBTX, linkID, userID uuid.UUID) (*trackingRow, error)
	GetPublicTracking(ctx context.Context, q db.DBTX, tokenHash string) (*publicTrackingRow, error)
	InsertCalificacion(ctx context.Context, q db.DBTX, p calificacionParams) (uuid.UUID, error)
	CounterpartRated(ctx context.Context, q db.DBTX, reservaID, evaluadorID uuid.UUID) (bool, error)
	PublishCounterpartRating(ctx context.Context, q db.DBTX, reservaID, evaluadorID uuid.UUID) ([]ratingTarget, error)
}

var _ repoOps = (*Repository)(nil)

type gpsFastRepoOps interface {
	TripGPSMeta(ctx context.Context, q db.DBTX, viajeID uuid.UUID) (*tripGPSMeta, error)
	ProjectPointOnTripRoute(ctx context.Context, q db.DBTX, viajeID uuid.UUID, p geo.Point) (geo.Projection, error)
	InsertGPSPointsBatch(ctx context.Context, q db.DBTX, params []gpsInsertParams) (inserted int, duplicates int, err error)
}

var _ gpsFastRepoOps = (*Repository)(nil)

// Hub es el minimo contrato de publicacion usado por el modulo. *realtime.Hub
// lo satisface sin acoplar el servicio a la implementacion concreta.
type Hub interface {
	Publish(room, event string, payload any)
}

// Dependencies agrupa los puertos inter-modulo inyectados por cmd/api/main.go.
type Dependencies struct {
	Booking      contracts.BookingPort
	Wallet       contracts.WalletPort
	Notification contracts.NotificationPort
	Identity     contracts.IdentityPort
	Trip         contracts.TripPort
	Hub          Hub
	Logger       *slog.Logger
	// PublicBaseURL prefija las URLs publicas de seguimiento cuando esta configurada.
	PublicBaseURL string
}

// Service contiene las reglas de negocio del Modulo 4.
type Service struct {
	pool *pgxpool.Pool
	repo repoOps

	booking       contracts.BookingPort
	wallet        contracts.WalletPort
	notification  contracts.NotificationPort
	identity      contracts.IdentityPort
	trip          contracts.TripPort
	hub           Hub
	logger        *slog.Logger
	publicBaseURL string
}

// NewService construye el servicio del modulo. Las dependencias pueden venir
// en cero cuando una prueba unitaria no las ejercita.
func NewService(repo *Repository, deps Dependencies) *Service {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}

	var pool *pgxpool.Pool
	var repoOpsValue repoOps
	if repo != nil {
		pool = repo.pool
		repoOpsValue = repo
	}

	return &Service{
		pool:          pool,
		repo:          repoOpsValue,
		booking:       deps.Booking,
		wallet:        deps.Wallet,
		notification:  deps.Notification,
		identity:      deps.Identity,
		trip:          deps.Trip,
		hub:           deps.Hub,
		logger:        logger,
		publicBaseURL: strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(deps.PublicBaseURL), "/"), "/api/v1"),
	}
}

// withTx ejecuta fn dentro de db.WithTx. Cuando no hay pool (doble de prueba)
// se invoca directamente para permitir repositorios en memoria.
func (s *Service) withTx(ctx context.Context, fn func(pgx.Tx) error) error {
	if s.pool == nil {
		return fn(nil)
	}
	return db.WithTx(ctx, s.pool, fn)
}

// withPortTx reutiliza la transaccion del modulo al invocar un puerto.
func (s *Service) withPortTx(ctx context.Context, tx pgx.Tx, fn func(pgx.Tx) error) error {
	if s.pool == nil {
		return fn(tx)
	}
	return db.WithExistingOrNewTx(ctx, tx, s.pool, fn)
}

// readStore devuelve el pool para consultas de solo lectura fuera de tx.
func (s *Service) readStore() db.DBTX {
	if s.pool == nil {
		return nil
	}
	return s.pool
}

type mockOutcomeCtxKey struct{}

func isProductionEnv() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production")
}

// WithMockPaymentOutcome almacena en el contexto el resultado simulado de la
// pasarela leido del header X-Mock-Payment-Result (solo fuera de produccion).
func WithMockPaymentOutcome(ctx context.Context, outcome string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if isProductionEnv() {
		return context.WithValue(ctx, mockOutcomeCtxKey{}, "")
	}
	normalizado := strings.ToLower(strings.TrimSpace(outcome))
	if normalizado != "success" && normalizado != "failed" {
		normalizado = ""
	}
	return context.WithValue(ctx, mockOutcomeCtxKey{}, normalizado)
}

func mockPaymentOutcome(ctx context.Context) string {
	if ctx == nil || isProductionEnv() {
		return ""
	}
	valor, _ := ctx.Value(mockOutcomeCtxKey{}).(string)
	return valor
}

func paidNonCashAmount(pago *paymentRow) float64 {
	if pago == nil || pago.Estado != "pagado" {
		return 0
	}
	paid := roundPEN(pago.MontoBilletera + pago.MontoDigital)
	if paid <= 0 {
		return 0
	}
	return paid
}

func (s *Service) tripSnapshot(ctx context.Context, viajeID uuid.UUID) (*contracts.TripSnapshot, error) {
	if s.trip == nil {
		return nil, httpx.Internal(errors.New("active_trip_gps: TripPort no configurado"))
	}
	snap, err := s.trip.GetTripForBooking(ctx, viajeID)
	if err != nil {
		return nil, err
	}
	if snap == nil {
		return nil, httpx.NotFound("El viaje solicitado no existe.")
	}
	return snap, nil
}

func (s *Service) requireTripOwner(ctx context.Context, viajeID, userID uuid.UUID) (*contracts.TripSnapshot, error) {
	snap, err := s.tripSnapshot(ctx, viajeID)
	if err != nil {
		return nil, err
	}
	if snap.ConductorID != userID {
		return nil, httpx.Forbidden("Solo el conductor del viaje puede realizar esta accion.")
	}
	return snap, nil
}

func (s *Service) requireRepo() error {
	if s.repo == nil {
		return httpx.Internal(errors.New("active_trip_gps: repositorio no configurado"))
	}
	return nil
}

func (s *Service) publish(room, event string, payload any) {
	if s.hub != nil {
		s.hub.Publish(room, event, payload)
	}
}

func (s *Service) publishTrip(viajeID uuid.UUID, event string, payload map[string]any) {
	s.publish(realtime.TripRoom(viajeID), event, payload)
}

func (s *Service) rebuildTripRoute(ctx context.Context, viajeID uuid.UUID) {
	if s.trip == nil || viajeID == uuid.Nil {
		return
	}
	rebuilder, ok := s.trip.(interface {
		RebuildOperationalRoute(context.Context, uuid.UUID) error
	})
	if !ok {
		return
	}
	// routes_trips.RebuildOperationalRoute ya publica trip.route_updated al confirmar.
	if err := rebuilder.RebuildOperationalRoute(ctx, viajeID); err != nil && s.logger != nil {
		s.logger.Warn("active_trip_gps: error al reconstruir ruta operativa",
			"viaje_id", viajeID, "error", err)
	}
}

func (s *Service) notify(ctx context.Context, userID uuid.UUID, categoria, titulo, mensaje string, datos map[string]any) {
	if s.notification == nil || userID == uuid.Nil {
		return
	}
	cmd := contracts.NotifyCmd{
		UserID:   userID,
		Category: categoria,
		Title:    titulo,
		Message:  mensaje,
		Priority: "normal",
		Data:     datos,
		SendPush: true,
	}
	if err := s.notification.Notify(ctx, cmd); err != nil {
		s.logger.Warn("active_trip_gps: no se pudo notificar",
			slog.String("categoria", categoria),
			slog.String("error", err.Error()),
		)
	}
}

func roundPEN(valor float64) float64 {
	return math.Round(valor*100) / 100
}

func roundKm(valor float64) float64 {
	return math.Round(valor*1000) / 1000
}

func clamp(valor, minimo, maximo float64) float64 {
	if valor < minimo {
		return minimo
	}
	if valor > maximo {
		return maximo
	}
	return valor
}

func monedaDe(codigo string) string {
	if strings.EqualFold(strings.TrimSpace(codigo), monedaPEN) || strings.TrimSpace(codigo) == "" {
		return monedaPEN
	}
	return strings.ToUpper(strings.TrimSpace(codigo))
}

// StartTrip cambia el viaje de publicado a en_curso. Dado que el viaje es del
// conductor autenticado, el puerto de routes_trips valida la transicion.
func (s *Service) StartTrip(ctx context.Context, userID, viajeID uuid.UUID) (*StartTripResponse, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	snap, err := s.requireTripOwner(ctx, viajeID, userID)
	if err != nil {
		return nil, err
	}
	if snap.Estado != "publicado" {
		return nil, httpx.Conflict("TRIP_STATE_INVALID", "El viaje debe estar publicado para iniciarse.")
	}

	var iniciadoAt time.Time
	err = s.withTx(ctx, func(tx pgx.Tx) error {
		if e := s.withPortTx(ctx, tx, func(ptx pgx.Tx) error {
			return s.trip.TransitionTripState(ctx, ptx, viajeID, userID, []string{"publicado"}, "en_curso")
		}); e != nil {
			return e
		}
		inicio, _, _, e := s.repo.TripTimestamps(ctx, tx, viajeID)
		if e != nil {
			return e
		}
		iniciadoAt = inicio
		return nil
	})
	if err != nil {
		return nil, err
	}
	if iniciadoAt.IsZero() {
		iniciadoAt = time.Now().UTC()
	}

	s.publishTrip(viajeID, "trip.status_changed", map[string]any{
		"viaje_id": viajeID,
		"estado":   "en_curso",
	})
	s.notify(ctx, userID, categoriaViaje, "Viaje en curso", "Tu viaje ha comenzado.", map[string]any{"viaje_id": viajeID})

	return &StartTripResponse{ViajeID: viajeID, Estado: "en_curso", IniciadoAt: iniciadoAt}, nil
}

// IngestGPS persiste un lote de puntos con idempotencia por client_event_id,
// proyecta la mejor muestra sobre la ruta y publica el evento de seguimiento.
func (s *Service) IngestGPS(ctx context.Context, userID, viajeID uuid.UUID, req GpsBatchRequest) (*GpsIngestResponse, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}

	fastRepo, useFastPath := s.repo.(gpsFastRepoOps)
	if _, isRealRepo := s.repo.(*Repository); isRealRepo && s.pool == nil {
		useFastPath = false
	}

	var (
		fraccionInicial float64
		desvioMaximoKm  float64
		hasRoute        bool
		rutaEWKT        string
	)
	if useFastPath {
		meta, metaErr := fastRepo.TripGPSMeta(ctx, s.readStore(), viajeID)
		if metaErr != nil {
			return nil, metaErr
		}
		if meta == nil {
			return nil, httpx.NotFound("El viaje solicitado no existe.")
		}
		if meta.ConductorID != userID {
			return nil, httpx.Forbidden("Solo el conductor del viaje puede realizar esta accion.")
		}
		if meta.Estado != "en_curso" {
			return nil, httpx.Conflict("TRIP_STATE_INVALID", "El viaje debe estar en curso para recibir GPS.")
		}
		fraccionInicial = meta.FraccionAvanceRuta
		desvioMaximoKm = meta.DesvioMaximoKm
		hasRoute = meta.HasRoute
	} else {
		snap, snapErr := s.requireTripOwner(ctx, viajeID, userID)
		if snapErr != nil {
			return nil, snapErr
		}
		if snap.Estado != "en_curso" {
			return nil, httpx.Conflict("TRIP_STATE_INVALID", "El viaje debe estar en curso para recibir GPS.")
		}
		fraccionInicial = snap.FraccionAvanceRuta
		desvioMaximoKm = snap.DesvioMaximoKm
		rutaEWKT = strings.TrimSpace(snap.RutaOperativaEWKT)
		hasRoute = rutaEWKT != ""
	}

	mejor := req.Puntos[len(req.Puntos)-1]
	precisionOK := true
	for i := len(req.Puntos) - 1; i >= 0; i-- {
		punto := req.Puntos[i]
		ok := punto.PrecisionMetros == nil || *punto.PrecisionMetros <= precisionGPSConfiableMetros
		if ok && !punto.EsSincronizacionOffline {
			mejor = punto
			precisionOK = true
			break
		}
		precisionOK = false
	}

	insertados := 0
	duplicados := 0
	confiable := precisionOK
	fraccion := fraccionInicial
	var ultima GpsPointDTO

	err := s.withTx(ctx, func(tx pgx.Tx) error {
		batch := make([]gpsInsertParams, len(req.Puntos))
		for i, punto := range req.Puntos {
			batch[i] = gpsInsertParams{
				ViajeID:       viajeID,
				ConductorID:   userID,
				ClientEventID: punto.ClientEventID,
				Punto:         punto.ToGeo(),
				Precision:     punto.PrecisionMetros,
				Velocidad:     punto.VelocidadKmh,
				Rumbo:         punto.Rumbo,
				Bateria:       punto.NivelBateria,
				Offline:       punto.EsSincronizacionOffline,
				RegistradoAt:  punto.RegistradoAt,
			}
		}

		if useFastPath {
			var e error
			insertados, duplicados, e = fastRepo.InsertGPSPointsBatch(ctx, tx, batch)
			if e != nil {
				return e
			}
			if confiable && hasRoute {
				proj, e := fastRepo.ProjectPointOnTripRoute(ctx, tx, viajeID, mejor.ToGeo())
				if e != nil {
					confiable = false
				} else {
					fraccion, confiable = applyProjectionDetour(proj, desvioMaximoKm, fraccion)
				}
			}
		} else {
			for _, params := range batch {
				nuevo, e := s.repo.InsertGPSPoint(ctx, tx, params)
				if e != nil {
					return e
				}
				if nuevo {
					insertados++
				} else {
					duplicados++
				}
			}

			if hasRoute && tx != nil {
				proj, e := geo.ProjectPointOnRoute(ctx, tx, rutaEWKT, mejor.ToGeo())
				if e != nil {
					confiable = false
				} else {
					fraccion, confiable = applyProjectionDetour(proj, desvioMaximoKm, fraccion)
				}
			}
		}

		if confiable {
			if s.trip == nil {
				return httpx.Internal(errors.New("active_trip_gps: TripPort no configurado"))
			}
			if e := s.withPortTx(ctx, tx, func(ptx pgx.Tx) error {
				return s.trip.UpdateGPSProgress(ctx, ptx, viajeID, geo.PointToEWKT(mejor.ToGeo()), fraccion, true)
			}); e != nil {
				return e
			}
		}

		var e error
		ultima, e = s.repo.LastLocation(ctx, tx, viajeID)
		if e != nil {
			return e
		}
		if ultima.RegistradoAt.IsZero() {
			ultima.RegistradoAt = mejor.RegistradoAt
		}
		// Sin posicion previa y con un lote no confiable, la BD devuelve (0,0).
		// Devolver la muestra recibida evita publicar una coordenada falsa.
		if ultima.Lat == 0 && ultima.Lng == 0 {
			ultima.Lat = mejor.Lat
			ultima.Lng = mejor.Lng
			ultima.FraccionAvance = fraccionInicial
			ultima.RegistradoAt = mejor.RegistradoAt
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	s.publishTrip(viajeID, "trip.gps_updated", map[string]any{
		"viaje_id":        viajeID,
		"lat":             ultima.Lat,
		"lng":             ultima.Lng,
		"fraccion_avance": ultima.FraccionAvance,
		"gps_confiable":   confiable,
		"insertados":      insertados,
		"duplicados":      duplicados,
	})

	return &GpsIngestResponse{
		Recibidos:       len(req.Puntos),
		Insertados:      insertados,
		Duplicados:      duplicados,
		UltimaUbicacion: ultima,
		GPSConfiable:    confiable,
	}, nil
}

func applyProjectionDetour(proj geo.Projection, desvioMaximoKm, fallbackFrac float64) (float64, bool) {
	limite := desvioMaximoKm
	if limite <= 0 {
		limite = desvioGPSFallbackKm
	}
	if proj.DetourKm <= limite {
		return clamp(proj.Fraction, 0, 1), true
	}
	return fallbackFrac, false
}

// CompleteTrip completa el viaje y todas sus reservas activas dentro de una
// transaccion, delegando el estado de reserva al puerto de search_bookings.
func (s *Service) CompleteTrip(ctx context.Context, userID, viajeID uuid.UUID) (*CompleteTripResponse, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	if _, err := s.requireTripOwner(ctx, viajeID, userID); err != nil {
		return nil, err
	}

	var (
		ids          []uuid.UUID
		finalizadoAt time.Time
	)

	err := s.withTx(ctx, func(tx pgx.Tx) error {
		activas, e := s.repo.ActiveReservationsByTrip(ctx, tx, viajeID)
		if e != nil {
			return e
		}
		ids = activas

		if s.booking == nil {
			return httpx.Internal(errors.New("active_trip_gps: BookingPort no configurado"))
		}
		for _, reservaID := range activas {
			id := reservaID
			if e := s.withPortTx(ctx, tx, func(ptx pgx.Tx) error {
				return s.booking.MarkReservationCompleted(ctx, ptx, id)
			}); e != nil {
				return e
			}
		}

		if e := s.withPortTx(ctx, tx, func(ptx pgx.Tx) error {
			return s.trip.TransitionTripState(ctx, ptx, viajeID, userID, []string{"en_curso"}, "completado")
		}); e != nil {
			return e
		}
		_, fin, _, e := s.repo.TripTimestamps(ctx, tx, viajeID)
		if e != nil {
			return e
		}
		finalizadoAt = fin
		return nil
	})
	if err != nil {
		return nil, err
	}
	if finalizadoAt.IsZero() {
		finalizadoAt = time.Now().UTC()
	}

	s.publishTrip(viajeID, "trip.status_changed", map[string]any{
		"viaje_id": viajeID,
		"estado":   "completado",
	})

	return &CompleteTripResponse{
		ViajeID:             viajeID,
		Estado:              "completado",
		FinalizadoAt:        finalizadoAt,
		ReservasCompletadas: len(ids),
	}, nil
}

// MarkArrived registra la llegada del conductor y el inicio de la espera.
func (s *Service) MarkArrived(ctx context.Context, userID, reservaID uuid.UUID) (*ArrivalResponse, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}

	var respuesta *ArrivalResponse
	var pasajeroID uuid.UUID
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		reserva, err := s.repo.GetReservation(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		if reserva == nil {
			return httpx.NotFound("La reserva no existe.")
		}
		pasajeroID = reserva.PasajeroID
		if reserva.ViajeConductorID != userID {
			return httpx.Forbidden("Solo el conductor del viaje puede registrar la llegada.")
		}
		if reserva.Estado != "confirmada" {
			return httpx.Conflict("RESERVATION_STATE_INVALID", "La reserva debe estar confirmada.")
		}

		minutos := s.repo.ConfigNumber(ctx, tx, claveEsperaNoShow, esperaNoShowFallback)
		llegada := time.Now().UTC()
		vencimiento := llegada.Add(time.Duration(math.Round(minutos)) * time.Minute)
		fila, err := s.repo.UpsertNoShowArrival(ctx, tx, reservaID, llegada, vencimiento, userID)
		if err != nil {
			return err
		}
		respuesta = arrivalResponse(reservaID, fila, llegada, vencimiento)
		return nil
	})
	if err != nil {
		return nil, err
	}

	// La notificacion se envia fuera de la transaccion confirmada.
	s.notify(ctx, pasajeroID, categoriaReserva,
		"El conductor ha llegado", "El conductor ha llegado al punto de recogida.",
		map[string]any{"reserva_id": reservaID})
	return respuesta, nil
}

// ExtendWait amplia el plazo de espera previo al no-show.
func (s *Service) ExtendWait(ctx context.Context, userID, reservaID uuid.UUID, req ExtendWaitRequest) (*ArrivalResponse, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}

	var respuesta *ArrivalResponse
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		reserva, err := s.repo.GetReservation(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		if reserva == nil {
			return httpx.NotFound("La reserva no existe.")
		}
		if reserva.ViajeConductorID != userID {
			return httpx.Forbidden("Solo el conductor del viaje puede ampliar la espera.")
		}
		fila, err := s.repo.GetNoShow(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		if fila == nil {
			return httpx.Conflict("ARRIVAL_REQUIRED", "Debe registrar la llegada antes de ampliar la espera.")
		}
		base := time.Now().UTC()
		if fila.VencimientoEsperaAt != nil {
			base = *fila.VencimientoEsperaAt
		}
		if fila.ExtensionHastaAt != nil && fila.ExtensionHastaAt.After(base) {
			base = *fila.ExtensionHastaAt
		}
		hasta := base.Add(time.Duration(req.MinutosExtra) * time.Minute)
		actualizada, err := s.repo.ExtendNoShowWait(ctx, tx, reservaID, hasta)
		if err != nil {
			return err
		}
		respuesta = arrivalResponse(reservaID, actualizada, base, hasta)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return respuesta, nil
}

func arrivalResponse(reservaID uuid.UUID, fila *noShowRow, llegadaPorDefecto, vencimientoPorDefecto time.Time) *ArrivalResponse {
	llegada := llegadaPorDefecto
	if fila != nil && fila.LlegadaConductorAt != nil {
		llegada = *fila.LlegadaConductorAt
	}
	vencimiento := vencimientoPorDefecto
	if fila != nil && fila.VencimientoEsperaAt != nil {
		vencimiento = *fila.VencimientoEsperaAt
	}
	minutos := int(math.Round(vencimiento.Sub(llegada).Minutes()))
	if minutos < 0 {
		minutos = 0
	}
	return &ArrivalResponse{
		ReservaID:           reservaID,
		LlegadaConductorAt:  llegada,
		VencimientoEsperaAt: vencimiento,
		EsperaMinutos:       minutos,
	}
}

// DeclareNoShow marca el no-show solo despues del vencimiento de la espera,
// registra el historial y libera la reserva sin cobro digital.
func (s *Service) DeclareNoShow(ctx context.Context, userID, reservaID uuid.UUID, req NoShowRequest) (*NoShowResponse, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	if s.booking == nil {
		return nil, httpx.Internal(errors.New("active_trip_gps: BookingPort no configurado"))
	}

	var marcadoAt time.Time
	var pasajeroID, viajeID uuid.UUID
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		reserva, err := s.repo.GetReservation(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		if reserva == nil {
			return httpx.NotFound("La reserva no existe.")
		}
		pasajeroID = reserva.PasajeroID
		viajeID = reserva.ViajeID
		if reserva.ViajeConductorID != userID {
			return httpx.Forbidden("Solo el conductor del viaje puede declarar el no-show.")
		}
		if reserva.Estado != "confirmada" {
			return httpx.Conflict("RESERVATION_STATE_INVALID", "La reserva debe estar confirmada.")
		}
		fila, err := s.repo.GetNoShow(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		if fila == nil {
			return httpx.Conflict("ARRIVAL_REQUIRED", "Debe registrar la llegada antes de declarar el no-show.")
		}
		if fila.VencimientoEsperaAt == nil || fila.VencimientoEsperaAt.After(time.Now().UTC()) {
			return httpx.Conflict("WAIT_NOT_EXPIRED", "La espera acordada aun no ha vencido.")
		}

		marcadoAt, err = s.repo.MarkNoShow(ctx, tx, reservaID, userID, req.Observaciones)
		if err != nil {
			return err
		}
		if marcadoAt.IsZero() {
			return httpx.Conflict("WAIT_NOT_EXPIRED", "La espera acordada aun no ha vencido.")
		}
		if err := s.repo.InsertHistorialNoShow(ctx, tx, reservaID, fila.ID, reserva.PasajeroID); err != nil {
			return err
		}
		return s.withPortTx(ctx, tx, func(ptx pgx.Tx) error {
			return s.booking.MarkReservationNoShow(ctx, ptx, reservaID, userID)
		})
	})
	if err != nil {
		return nil, err
	}

	s.rebuildTripRoute(ctx, viajeID)
	s.notify(ctx, pasajeroID, categoriaReserva,
		"Reserva marcada como no show", "La reserva se cerro por no show sin cobro digital.",
		map[string]any{"reserva_id": reservaID})
	return &NoShowResponse{
		ReservaID:       reservaID,
		Estado:          "no_show",
		MarcadoAt:       marcadoAt,
		SinCobroDigital: true,
	}, nil
}

// BoardPassenger confirma el abordaje y liquida el pago original del viaje.
func (s *Service) BoardPassenger(ctx context.Context, userID, reservaID uuid.UUID) (*BoardResponse, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	if s.booking == nil || s.wallet == nil {
		return nil, httpx.Internal(errors.New("active_trip_gps: puertos de reserva o pago no configurados"))
	}

	var respuesta *BoardResponse
	var pasajeroID, viajeID uuid.UUID
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		reserva, err := s.repo.GetReservation(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		if reserva == nil {
			return httpx.NotFound("La reserva no existe.")
		}
		pasajeroID = reserva.PasajeroID
		viajeID = reserva.ViajeID
		if reserva.ViajeConductorID != userID {
			return httpx.Forbidden("Solo el conductor del viaje puede confirmar el abordaje.")
		}
		if reserva.Estado != "confirmada" {
			return httpx.Conflict("RESERVATION_STATE_INVALID", "La reserva debe estar confirmada para abordar.")
		}

		if err := s.withPortTx(ctx, tx, func(ptx pgx.Tx) error {
			return s.booking.MarkReservationBoarded(ctx, ptx, reservaID, userID)
		}); err != nil {
			return err
		}

		pago, err := s.repo.PaymentForReservation(ctx, tx, reservaID)
		if err != nil {
			return err
		}

		metodoOriginal := strings.TrimSpace(reserva.MetodoPago)
		if metodoOriginal == "" {
			metodoOriginal = "efectivo"
		}
		montoBase := reserva.PrecioTotal
		if pago != nil {
			if strings.TrimSpace(pago.MetodoOriginal) != "" {
				metodoOriginal = pago.MetodoOriginal
			}
			if pago.MontoTotal > 0 {
				montoBase = pago.MontoTotal
			}
		}

		cmd := contracts.SettlePaymentCmd{
			ReservaID:      reservaID,
			PasajeroID:     reserva.PasajeroID,
			ConductorID:    userID,
			ViajeID:        reserva.ViajeID,
			MetodoOriginal: metodoOriginal,
			Amount:         montoBase,
			Currency:       monedaPEN,
			// Determinista: un reintento del mismo abordaje no debe generar un cobro nuevo.
			ClientEventID:    uuid.NewSHA1(uuid.NameSpaceOID, []byte("settle:"+reservaID.String())),
			SimulatedOutcome: mockPaymentOutcome(ctx),
		}
		var resultado *contracts.SettlePaymentResult
		if err := s.withPortTx(ctx, tx, func(ptx pgx.Tx) error {
			resultado, err = s.wallet.SettleRidePayment(ctx, ptx, cmd)
			return err
		}); err != nil {
			return err
		}
		if resultado == nil {
			return httpx.Internal(errors.New("active_trip_gps: el puerto de pagos no devolvio resultado"))
		}

		actualizada, err := s.repo.GetReservation(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		recogido := time.Now().UTC()
		if actualizada != nil && actualizada.RecogidoAt != nil {
			recogido = *actualizada.RecogidoAt
		}
		monto := resultado.MontoTotal
		if monto <= 0 {
			monto = montoBase
		}
		respuesta = &BoardResponse{
			ReservaID:     reservaID,
			Estado:        "en_curso",
			RecogidoAt:    recogido,
			PagoID:        resultado.PagoID,
			EstadoPago:    resultado.Estado,
			MetodoPago:    metodoOriginal,
			ComisionMonto: resultado.ComisionMonto,
			MontoTotal:    monto,
			Moneda:        monedaPEN,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	s.notify(ctx, pasajeroID, categoriaPago,
		"Abordaje confirmado", "Tu viaje inicio. Acuerda el pago directamente con el conductor.",
		map[string]any{"reserva_id": reservaID, "pago_id": respuesta.PagoID})
	s.publishTrip(viajeID, "trip.status_changed", map[string]any{
		"viaje_id":   viajeID,
		"reserva_id": respuesta.ReservaID,
		"estado":     "en_curso",
	})
	return respuesta, nil
}

// EarlyFinish registra el descenso real del pasajero, recalcula la tarifa y
// acredita la diferencia a su billetera cuando corresponde.
func (s *Service) EarlyFinish(ctx context.Context, userID, reservaID uuid.UUID, req EarlyFinishRequest) (*EarlyFinishResponse, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	if s.booking == nil {
		return nil, httpx.Internal(errors.New("active_trip_gps: BookingPort no configurado"))
	}

	punto := req.Punto.ToGeo()
	var respuesta *EarlyFinishResponse
	var conductorID, viajeID uuid.UUID
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		reserva, err := s.repo.GetReservation(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		if reserva == nil {
			return httpx.NotFound("La reserva no existe.")
		}
		conductorID = reserva.ViajeConductorID
		viajeID = reserva.ViajeID
		if reserva.PasajeroID != userID {
			return httpx.Forbidden("Solo el pasajero de la reserva puede finalizar el recorrido.")
		}
		if reserva.Estado != "en_curso" && reserva.Estado != "confirmada" {
			return httpx.Conflict("RESERVATION_STATE_INVALID", "La reserva no esta en curso.")
		}

		viaje, err := s.tripSnapshot(ctx, reserva.ViajeID)
		if err != nil {
			return err
		}

		nuevaFraccion := reserva.FraccionRecogida
		nuevaDistancia := geo.HaversineKm(geo.Point{Lat: reserva.PickupLat, Lng: reserva.PickupLng}, punto)
		if strings.TrimSpace(viaje.RutaOperativaEWKT) != "" && tx != nil {
			proj, e := geo.ProjectPointOnRoute(ctx, tx, viaje.RutaOperativaEWKT, punto)
			if e == nil {
				nuevaFraccion = clamp(proj.Fraction, reserva.FraccionRecogida, reserva.FraccionDestino)
				distancia, e := geo.SegmentDistanceKm(ctx, tx, viaje.RutaOperativaEWKT, reserva.FraccionRecogida, nuevaFraccion)
				if e == nil {
					nuevaDistancia = distancia
				}
			}
		} else if reserva.DistanciaReservadaKm > 0 {
			rango := reserva.FraccionDestino - reserva.FraccionRecogida
			nuevaFraccion = clamp(
				reserva.FraccionRecogida+nuevaDistancia/reserva.DistanciaReservadaKm*rango,
				reserva.FraccionRecogida, reserva.FraccionDestino,
			)
		}
		nuevaDistancia = roundKm(nuevaDistancia)

		asientos := reserva.AsientosReservados
		if asientos < 1 {
			asientos = 1
		}

		precioNuevo := reserva.PrecioTotal
		switch viaje.TipoTarifa {
		case "por_km":
			precioNuevo = viaje.TarifaKm * nuevaDistancia * float64(asientos)
		case "por_asiento":
			if viaje.PrecioAsientoCompleto > 0 {
				rango := reserva.FraccionDestino - reserva.FraccionRecogida
				if rango <= 0 {
					rango = 1
				}
				precioNuevo = viaje.PrecioAsientoCompleto * ((nuevaFraccion - reserva.FraccionRecogida) / rango) * float64(asientos)
			}
		}
		precioNuevo = roundPEN(clamp(precioNuevo, 0, reserva.PrecioTotal))
		diferencia := roundPEN(reserva.PrecioTotal - precioNuevo)
		credito := 0.0
		if diferencia > 0 && s.wallet != nil {
			pago, err := s.repo.PaymentForReservation(ctx, tx, reservaID)
			if err != nil {
				return err
			}
			paidNonCash := paidNonCashAmount(pago)
			if paidNonCash > 0 {
				credito = roundPEN(math.Min(diferencia, paidNonCash))
			}
			if credito > 0 {
				if err := s.withPortTx(ctx, tx, func(ptx pgx.Tx) error {
					return s.wallet.CreditPassengerRefund(ctx, ptx, reserva.PasajeroID,
						"finalizacion_anticipada", reservaID, credito,
						"Credito por finalizacion anticipada del recorrido.")
				}); err != nil {
					return err
				}
			}
		}

		if err := s.withPortTx(ctx, tx, func(ptx pgx.Tx) error {
			return s.booking.CompleteEarlyByPassenger(ctx, ptx, reservaID, userID,
				punto, nuevaFraccion, nuevaDistancia, precioNuevo)
		}); err != nil {
			return err
		}

		respuesta = &EarlyFinishResponse{
			ReservaID:       reservaID,
			Estado:          "completada",
			DistanciaRealKm: nuevaDistancia,
			PrecioNuevo:     precioNuevo,
			Diferencia:      diferencia,
			CreditoPasajero: credito,
			Moneda:          monedaDe(reserva.MonedaCodigo),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	s.rebuildTripRoute(ctx, viajeID)
	s.notify(ctx, conductorID, categoriaReserva,
		"Recorrido finalizado", "El pasajero finalizo el recorrido de forma anticipada.",
		map[string]any{"reserva_id": reservaID})
	return respuesta, nil
}

// CancelReservation aplica la regla de reembolso segun la distancia entre el
// conductor y el punto de recogida, y registra la cancelacion individual.
func (s *Service) CancelReservation(ctx context.Context, userID, reservaID uuid.UUID, req CancelReservationRequest) (*CancelReservationResponse, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	if s.booking == nil {
		return nil, httpx.Internal(errors.New("active_trip_gps: BookingPort no configurado"))
	}

	var respuesta *CancelReservationResponse
	var pasajeroID, conductorID, viajeID uuid.UUID
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		reserva, err := s.repo.GetReservation(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		if reserva == nil {
			return httpx.NotFound("La reserva no existe.")
		}
		pasajeroID = reserva.PasajeroID
		conductorID = reserva.ViajeConductorID
		viajeID = reserva.ViajeID

		actorTipo := ""
		switch {
		case reserva.PasajeroID == userID:
			actorTipo = "pasajero"
		case reserva.ViajeConductorID == userID:
			actorTipo = "conductor"
		default:
			return httpx.Forbidden("Solo el pasajero o el conductor de la reserva pueden cancelarla.")
		}
		if reserva.Estado != "confirmada" && reserva.Estado != "en_curso" {
			return httpx.Conflict("RESERVATION_STATE_INVALID", "La reserva no puede cancelarse en su estado actual.")
		}

		distanciaLejos := s.repo.ConfigNumber(ctx, tx, claveDistanciaLejos, distanciaLejosFallback)
		porcentajeCerca := s.repo.ConfigNumber(ctx, tx, clavePorcentajeCerca, porcentajeCercaFallback)
		distancia, tieneUbicacion, err := s.repo.DistanceToPickupKm(ctx, tx, reserva.ViajeID, reservaID)
		if err != nil {
			return err
		}

		porcentaje := 0.0
		switch {
		case !tieneUbicacion:
			// Sin posicion conocida no se puede afirmar que el conductor este en el punto;
			// se aplica la devolucion total para no perjudicar al pasajero.
			porcentaje = 100
		case distancia >= distanciaLejos:
			porcentaje = 100
		case distancia <= cancelacionEnPuntoKm:
			porcentaje = 0
		default:
			porcentaje = porcentajeCerca
		}
		importeCalculado := roundPEN(reserva.PrecioTotal * porcentaje / 100)
		pago, err := s.repo.PaymentForReservation(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		paidNonCash := paidNonCashAmount(pago)
		importe := 0.0
		if importeCalculado > 0 && paidNonCash > 0 {
			importe = roundPEN(math.Min(importeCalculado, paidNonCash))
		}

		if _, err := s.repo.InsertCancelacion(ctx, tx, cancelacionParams{
			ReservaID:   reservaID,
			ActorID:     userID,
			ActorTipo:   actorTipo,
			Motivo:      strings.TrimSpace(req.Motivo),
			DistanciaKm: roundKm(distancia),
			Porcentaje:  porcentaje,
			Importe:     importe,
		}); err != nil {
			return err
		}

		if err := s.withPortTx(ctx, tx, func(ptx pgx.Tx) error {
			return s.booking.CancelReservation(ctx, ptx, reservaID, userID, strings.TrimSpace(req.Motivo))
		}); err != nil {
			return err
		}

		reembolsado := importe > 0
		if reembolsado {
			if s.wallet == nil {
				return httpx.Internal(errors.New("active_trip_gps: WalletPort no configurado"))
			}
			if err := s.withPortTx(ctx, tx, func(ptx pgx.Tx) error {
				return s.wallet.CreditPassengerRefund(ctx, ptx, reserva.PasajeroID,
					"cancelacion_reserva", reservaID, importe,
					"Reembolso por cancelacion de reserva.")
			}); err != nil {
				return err
			}
		}

		respuesta = &CancelReservationResponse{
			ReservaID:            reservaID,
			Estado:               "cancelada",
			DistanciaConductorKm: roundKm(distancia),
			PorcentajeReembolso:  porcentaje,
			ImporteReembolso:     importe,
			Reembolsado:          reembolsado,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	s.rebuildTripRoute(ctx, viajeID)
	destino := conductorID
	if userID == destino {
		destino = pasajeroID
	}
	s.notify(ctx, destino, categoriaReserva, "Reserva cancelada",
		"Una reserva fue cancelada y se calculo su reembolso.",
		map[string]any{"reserva_id": reservaID})
	return respuesta, nil
}

// CreateTrackingLink genera un token opaco, guarda solo su hash SHA-256 y
// devuelve el token en claro una unica vez.
func (s *Service) CreateTrackingLink(ctx context.Context, userID, viajeID uuid.UUID, req CreateTrackingLinkRequest) (*TrackingLinkResponse, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	snap, err := s.tripSnapshot(ctx, viajeID)
	if err != nil {
		return nil, err
	}

	tipoCreador := "conductor"
	var reservaID *uuid.UUID
	if snap.ConductorID != userID {
		reserva, err := s.repo.ReservationForPassengerInTrip(ctx, s.readStore(), viajeID, userID)
		if err != nil {
			return nil, err
		}
		if reserva == nil {
			return nil, httpx.Forbidden("Solo el conductor o un pasajero con reserva activa puede crear el enlace.")
		}
		tipoCreador = "pasajero"
		reservaID = &reserva.ID
	}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, httpx.Internal(errors.New("active_trip_gps: no se pudo generar el token de seguimiento"))
	}
	token := hex.EncodeToString(buf)
	sum := sha256.Sum256([]byte(token))
	tokenHash := hex.EncodeToString(sum[:])

	expiraAt := time.Now().UTC().Add(time.Duration(req.MinutosVigenciaEfectivos()) * time.Minute)
	var id uuid.UUID
	err = s.withTx(ctx, func(tx pgx.Tx) error {
		creado, expira, e := s.repo.InsertTrackingLink(ctx, tx, trackingLinkParams{
			ViajeID:     viajeID,
			ReservaID:   reservaID,
			CreadoPor:   userID,
			TokenHash:   tokenHash,
			TipoCreador: tipoCreador,
			ExpiraAt:    expiraAt,
		})
		if e != nil {
			return e
		}
		id = creado
		expiraAt = expira
		return nil
	})
	if err != nil {
		return nil, err
	}

	url := "/api/v1/tracking/" + token
	if s.publicBaseURL != "" {
		url = s.publicBaseURL + url
	}

	return &TrackingLinkResponse{
		ID:       id,
		URL:      url,
		Token:    token,
		ExpiraAt: expiraAt,
		Activo:   true,
	}, nil
}

// RevokeTrackingLink desactiva un enlace propio. El token nunca se devuelve.
func (s *Service) RevokeTrackingLink(ctx context.Context, userID, linkID uuid.UUID) (*TrackingLinkResponse, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}

	var fila *trackingRow
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		enlace, err := s.repo.RevokeTrackingLink(ctx, tx, linkID, userID)
		if err != nil {
			return err
		}
		if enlace == nil {
			return httpx.NotFound("El enlace no existe, ya fue revocado o no pertenece al usuario.")
		}
		fila = enlace
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &TrackingLinkResponse{
		ID:         fila.ID,
		URL:        "",
		Token:      "",
		ExpiraAt:   fila.ExpiraAt,
		Activo:     fila.Activo,
		RevocadoAt: fila.RevocadoAt,
	}, nil
}

// GetPublicTracking resuelve un token sin exigir autenticacion.
func (s *Service) GetPublicTracking(ctx context.Context, token string) (*PublicTrackingResponse, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(token) == "" {
		return nil, httpx.NotFound("El enlace de seguimiento no es valido.")
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	tokenHash := hex.EncodeToString(sum[:])

	fila, err := s.repo.GetPublicTracking(ctx, s.readStore(), tokenHash)
	if err != nil {
		return nil, err
	}
	if fila == nil {
		return nil, httpx.NotFound("El enlace de seguimiento no existe, expiro o fue revocado.")
	}
	return &PublicTrackingResponse{
		ViajeID:        fila.ViajeID,
		Codigo:         fila.Codigo,
		Estado:         fila.Estado,
		Lat:            fila.Lat,
		Lng:            fila.Lng,
		FraccionAvance: fila.FraccionAvance,
		GPSConfiable:   fila.GPSConfiable,
		ActualizadoAt:  fila.ActualizadoAt,
		Activo:         fila.Activo,
	}, nil
}

// RateReservation aplica la publicacion ciega de 24 horas, o inmediata si la
// contraparte ya califico, y procesa la propina opcional.
func (s *Service) RateReservation(ctx context.Context, userID, reservaID uuid.UUID, req RateRequest) (*RateResponse, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	if req.PropinaMonto > 0 {
		return nil, httpx.Validation("Las propinas se entregan directamente al conductor fuera de la app.", map[string]string{"propina_monto": "0"})
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}

	var respuesta *RateResponse
	var evaluadoNotificar uuid.UUID
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		reserva, err := s.repo.GetReservation(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		if reserva == nil {
			return httpx.NotFound("La reserva no existe.")
		}
		if reserva.Estado != "completada" && reserva.Estado != "en_curso" {
			return httpx.Conflict("RATING_NOT_ALLOWED", "La reserva debe estar completada para calificar.")
		}
		if req.PropinaMonto > 0 && reserva.Estado != "completada" {
			return httpx.Conflict("TIP_NOT_ALLOWED", "La propina solo se permite cuando la reserva esta completada.")
		}

		rolEvaluado := ""
		evaluadoID := uuid.Nil
		switch {
		case reserva.PasajeroID == userID:
			rolEvaluado = "conductor"
			evaluadoID = reserva.ViajeConductorID
		case reserva.ViajeConductorID == userID:
			rolEvaluado = "pasajero"
			evaluadoID = reserva.PasajeroID
		default:
			return httpx.Forbidden("Solo el pasajero o el conductor de la reserva pueden calificar.")
		}
		evaluadoNotificar = evaluadoID

		contraparte, err := s.repo.CounterpartRated(ctx, tx, reservaID, userID)
		if err != nil {
			return err
		}

		var propinaPagoID *uuid.UUID
		if req.PropinaMonto > 0 {
			if s.wallet == nil {
				return httpx.Internal(errors.New("active_trip_gps: WalletPort no configurado"))
			}
			var pagoID uuid.UUID
			cmd := contracts.TipCmd{
				ReservaID:        reservaID,
				EvaluadorID:      userID,
				EvaluadoID:       evaluadoID,
				Amount:           roundPEN(req.PropinaMonto),
				Metodo:           req.PropinaMetodoEfectivo(),
				ClientEventID:    req.PropinaClientEventID(),
				SimulatedOutcome: mockPaymentOutcome(ctx),
			}
			if err := s.withPortTx(ctx, tx, func(ptx pgx.Tx) error {
				pagoID, err = s.wallet.ProcessTipPayment(ctx, ptx, cmd)
				return err
			}); err != nil {
				return err
			}
			propinaPagoID = &pagoID
		}

		etiquetas, err := json.Marshal(req.Etiquetas)
		if err != nil {
			etiquetas = []byte("[]")
		}
		if req.Etiquetas == nil {
			etiquetas = []byte("[]")
		}

		publicada := contraparte
		var publicarAt *time.Time
		targets := make([]ratingTarget, 0)
		if contraparte {
			publicados, err := s.repo.PublishCounterpartRating(ctx, tx, reservaID, userID)
			if err != nil {
				return err
			}
			targets = append(targets, publicados...)
		} else {
			publicacion := time.Now().UTC().Add(horasPublicacionCiega * time.Hour)
			publicarAt = &publicacion
		}

		id, err := s.repo.InsertCalificacion(ctx, tx, calificacionParams{
			ReservaID:     reservaID,
			EvaluadorID:   userID,
			EvaluadoID:    evaluadoID,
			RolEvaluado:   rolEvaluado,
			Puntuacion:    req.Puntuacion,
			Etiquetas:     etiquetas,
			Comentario:    req.Comentario,
			EsAnonima:     req.EsAnonima,
			PropinaMonto:  roundPEN(req.PropinaMonto),
			PropinaPagoID: propinaPagoID,
			Publicada:     publicada,
			PublicarAt:    publicarAt,
		})
		if err != nil {
			return err
		}

		if publicada && s.identity != nil {
			targets = append(targets, ratingTarget{EvaluadoID: evaluadoID, RolEvaluado: rolEvaluado})
			recalculados := make(map[ratingTarget]struct{}, len(targets))
			for _, target := range targets {
				if target.EvaluadoID == uuid.Nil {
					continue
				}
				if _, ok := recalculados[target]; ok {
					continue
				}
				recalculados[target] = struct{}{}
				if err := s.withPortTx(ctx, tx, func(ptx pgx.Tx) error {
					return s.identity.RecalculateRatingStats(ctx, ptx, target.EvaluadoID, target.RolEvaluado)
				}); err != nil {
					return err
				}
			}
		}

		estado := "programada"
		if publicada {
			estado = "publicada"
		}
		respuesta = &RateResponse{
			CalificacionID: id,
			Publicada:      publicada,
			PublicarAt:     publicarAt,
			PropinaPagoID:  propinaPagoID,
			Estado:         estado,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	s.notify(ctx, evaluadoNotificar, categoriaCalificacion,
		"Calificacion registrada", "Tu calificacion fue registrada correctamente.",
		map[string]any{"reserva_id": reservaID})
	return respuesta, nil
}

// HandleWSMessage procesa los frames gps.ping recibidos por el Hub. La firma no
// permite devolver error, por lo que cualquier fallo se registra con slog.
func (s *Service) HandleWSMessage(ctx context.Context, userID uuid.UUID, msg realtime.ClientMessage) {
	if msg.Type != "gps.ping" {
		return
	}
	viajeID, err := uuid.Parse(msg.ViajeID)
	if err != nil || viajeID == uuid.Nil {
		s.logger.Warn("active_trip_gps: gps.ping con viaje_id invalido",
			slog.String("user_id", userID.String()))
		return
	}

	clientEventID, err := uuid.Parse(msg.ClientEventID)
	if err != nil || clientEventID == uuid.Nil {
		s.logger.Warn("active_trip_gps: gps.ping con client_event_id invalido",
			slog.String("user_id", userID.String()))
		return
	}
	registradoAt, err := time.Parse(time.RFC3339Nano, msg.RecordedAt)
	if err != nil {
		registradoAt = time.Now().UTC()
	}

	punto := GpsPointInput{
		ClientEventID: clientEventID,
		Lat:           msg.Lat,
		Lng:           msg.Lng,
		RegistradoAt:  registradoAt,
	}
	if msg.SpeedKmh > 0 {
		velocidad := msg.SpeedKmh
		punto.VelocidadKmh = &velocidad
	}
	if msg.Heading > 0 {
		rumbo := msg.Heading
		punto.Rumbo = &rumbo
	}
	if msg.Battery > 0 {
		bateria := msg.Battery
		punto.NivelBateria = &bateria
	}

	req := GpsBatchRequest{Puntos: []GpsPointInput{punto}}
	if _, err := s.IngestGPS(ctx, userID, viajeID, req); err != nil {
		s.logger.Error("active_trip_gps: no se pudo ingestarse gps.ping",
			slog.String("user_id", userID.String()),
			slog.String("viaje_id", viajeID.String()),
			slog.String("error", err.Error()),
		)
	}
}
