package contracts

import (
	"context"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TripPort defines the cross-module operations exposed by routes_trips.
type TripPort interface {
	// GetTripForBooking returns a snapshot of the trip state, pricing, and operational route for booking workflows.
	GetTripForBooking(ctx context.Context, viajeID uuid.UUID) (*TripSnapshot, error)
	// UpdateOperationalRoute updates the trip's operational PostGIS linestring EWKT and distance in kilometers.
	UpdateOperationalRoute(ctx context.Context, tx pgx.Tx, viajeID uuid.UUID, newGeoEWKT string, newDistKm float64) error
	// AddOperationalStop inserts a new operational stop on the trip and returns its generated UUID.
	AddOperationalStop(ctx context.Context, tx pgx.Tx, stop AddStopCmd) (uuid.UUID, error)
	// CancelAllTripBookingsTrigger triggers cancellation of all active reservations associated with a cancelled trip.
	CancelAllTripBookingsTrigger(ctx context.Context, tx pgx.Tx, viajeID, actorID uuid.UUID, reason string) error
	// TransitionTripState changes the trip state for its owning driver, enforcing the allowed origin states inside tx.
	TransitionTripState(ctx context.Context, tx pgx.Tx, viajeID, driverID uuid.UUID, allowedFrom []string, toState string) error
	// UpdateGPSProgress persists the last known position, route fraction, and GPS reliability flag of a trip inside tx.
	UpdateGPSProgress(ctx context.Context, tx pgx.Tx, viajeID uuid.UUID, ubicacionEWKT string, fraccionAvance float64, gpsConfiable bool) error
	// RebuildOperationalRoute recomputes the trip's operational polyline from its active stops so accepted pickups/dropoffs extend or route cleanly through the passenger points.
	RebuildOperationalRoute(ctx context.Context, viajeID uuid.UUID) error
}

// TripSnapshot provides a read-only projection of a trip needed by search_bookings and active_trip_gps.
type TripSnapshot struct {
	ViajeID               uuid.UUID `json:"viaje_id"`
	ConductorID           uuid.UUID `json:"conductor_id"`
	Estado                string    `json:"estado"`
	CapacidadTotal        int       `json:"capacidad_total"`
	AceptaReservas        bool      `json:"acepta_reservas"`
	AceptacionAutomatica  bool      `json:"aceptacion_automatica"`
	GPSConfiable          bool      `json:"gps_confiable"`
	FraccionAvanceRuta    float64   `json:"fraccion_avance_ruta"`
	TipoTarifa            string    `json:"tipo_tarifa"`
	PrecioAsientoCompleto float64   `json:"precio_asiento_completo"`
	TarifaKm              float64   `json:"tarifa_km"`
	DesvioMaximoKm        float64   `json:"desvio_maximo_km"`
	DistanciaOperativaKm  float64   `json:"distancia_operativa_km"`
	RutaOperativaEWKT     string    `json:"ruta_operativa_ewkt"`
}

// AddStopCmd carries the parameters required to insert an operational stop into viaje_parada.
type AddStopCmd struct {
	ViajeID              uuid.UUID `json:"viaje_id"`
	Tipo                 string    `json:"tipo"`
	Nombre               string    `json:"nombre"`
	Ubicacion            geo.Point `json:"ubicacion"`
	FraccionRuta         float64   `json:"fraccion_ruta"`
	DistanciaAcumuladaKm float64   `json:"distancia_acumulada_km"`
	DesvioKm             float64   `json:"desvio_km"`
}

// BookingPort defines the cross-module operations exposed by search_bookings.
type BookingPort interface {
	// AcceptRequestAndCreateHold accepts a pending solicitud_reserva, updates solicitud_intento,
	// creates or updates the held reserva in esperando_pasajero with hold_expira_at, and logs reserva_evento.
	AcceptRequestAndCreateHold(ctx context.Context, tx pgx.Tx, cmd AcceptRequestCmd) (*HoldReservationResult, error)
	// RejectRequest rejects a pending solicitud_reserva with reason, updates solicitud_intento,
	// and increments intentos_consumidos.
	RejectRequest(ctx context.Context, tx pgx.Tx, solicitudID, driverID uuid.UUID, reason string) error
	// CancelReservationsByTrip cancels all active reservations of a trip and returns metadata for refund processing.
	CancelReservationsByTrip(ctx context.Context, tx pgx.Tx, viajeID, actorID uuid.UUID, reason string) ([]CancelledBookingInfo, error)
	// CompleteEarlyByPassenger finalizes a reservation early at the passenger's real dropoff point with recalculated metrics.
	CompleteEarlyByPassenger(ctx context.Context, tx pgx.Tx, reservaID, userID uuid.UUID, dropoff geo.Point, newFrac, newDistKm, newPrice float64) error
	// MarkReservationNoShow marks an unboarded reservation as no_show and releases its reserved segments.
	MarkReservationNoShow(ctx context.Context, tx pgx.Tx, reservaID, driverID uuid.UUID) error
	// MarkReservationBoarded transitions a confirmed reservation to en_curso when the driver confirms pickup.
	MarkReservationBoarded(ctx context.Context, tx pgx.Tx, reservaID, driverID uuid.UUID) error
	// MarkReservationCompleted transitions an active reservation to completada upon trip or segment completion.
	MarkReservationCompleted(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) error
	// CancelReservation cancels a single reservation for its passenger or the trip driver and logs the event.
	CancelReservation(ctx context.Context, tx pgx.Tx, reservaID, actorID uuid.UUID, reason string) error
	// CreateConfirmedReservationFromDemand creates an already-confirmed reservation and chat when a driver accepts queued passengers from a shared route request.
	CreateConfirmedReservationFromDemand(ctx context.Context, tx pgx.Tx, cmd DirectReservationCmd) (*DirectReservationResult, error)
}

// AcceptRequestCmd carries the trip-validated parameters needed by search_bookings
// to accept a pending request and create a 60s hold reservation.
type AcceptRequestCmd struct {
	SolicitudID          uuid.UUID  `json:"solicitud_id"`
	ViajeID              uuid.UUID  `json:"viaje_id"`
	DriverID             uuid.UUID  `json:"driver_id"`
	MonedaID             uuid.UUID  `json:"moneda_id"`
	ParadaRecogidaID     *uuid.UUID `json:"parada_recogida_id"`
	ParadaDestinoID      *uuid.UUID `json:"parada_destino_id"`
	FraccionRecogida     float64    `json:"fraccion_recogida"`
	FraccionDestino      float64    `json:"fraccion_destino"`
	DistanciaReservadaKm float64    `json:"distancia_reservada_km"`
	PrecioOriginal       float64    `json:"precio_original"`
	PrecioTotal          float64    `json:"precio_total"`
	HoldTTLSeconds       int        `json:"hold_ttl_seconds"`
}

// HoldReservationResult returns the held reservation created when a driver accepts a request.
type HoldReservationResult struct {
	ReservaID          uuid.UUID `json:"reserva_id"`
	Codigo             string    `json:"codigo"`
	SolicitudID        uuid.UUID `json:"solicitud_id"`
	ViajeID            uuid.UUID `json:"viaje_id"`
	PasajeroID         uuid.UUID `json:"pasajero_id"`
	Estado             string    `json:"estado"`
	AsientosReservados int       `json:"asientos_reservados"`
	PrecioTotal        float64   `json:"precio_total"`
	MetodoPago         string    `json:"metodo_pago"`
	HoldExpiraAt       time.Time `json:"hold_expira_at"`
}

// DirectReservationCmd carries parameters to confirm a reservation directly from a passenger demand route request.
type DirectReservationCmd struct {
	ViajeID              uuid.UUID  `json:"viaje_id"`
	PasajeroID           uuid.UUID  `json:"pasajero_id"`
	DriverID             uuid.UUID  `json:"driver_id"`
	MonedaID             uuid.UUID  `json:"moneda_id"`
	ParadaRecogidaID     *uuid.UUID `json:"parada_recogida_id"`
	ParadaDestinoID      *uuid.UUID `json:"parada_destino_id"`
	Pickup               geo.Point  `json:"pickup"`
	Dropoff              geo.Point  `json:"dropoff"`
	NombreRecogida       string     `json:"nombre_recogida"`
	NombreDestino        string     `json:"nombre_destino"`
	FraccionRecogida     float64    `json:"fraccion_recogida"`
	FraccionDestino      float64    `json:"fraccion_destino"`
	DistanciaReservadaKm float64    `json:"distancia_reservada_km"`
	AsientosReservados   int        `json:"asientos_reservados"`
	PrecioTotal          float64    `json:"precio_total"`
	MetodoPago           string     `json:"metodo_pago"`
}

// DirectReservationResult returns the confirmed reservation created from a passenger demand pool.
type DirectReservationResult struct {
	ReservaID  uuid.UUID `json:"reserva_id"`
	Codigo     string    `json:"codigo"`
	ViajeID    uuid.UUID `json:"viaje_id"`
	PasajeroID uuid.UUID `json:"pasajero_id"`
	Estado     string    `json:"estado"`
	MetodoPago string    `json:"metodo_pago"`
}

// CancelledBookingInfo describes a reservation cancelled as part of a trip-level cancellation.
type CancelledBookingInfo struct {
	ReservaID      uuid.UUID `json:"reserva_id"`
	PasajeroID     uuid.UUID `json:"pasajero_id"`
	PrecioTotal    float64   `json:"precio_total"`
	PagoID         uuid.UUID `json:"pago_id"`
	WasPaidDigital bool      `json:"was_paid_digital"`
}
