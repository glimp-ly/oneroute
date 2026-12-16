package routestrips

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

// TripAdapter implementa contracts.TripPort: es la ventanilla del Modulo 2
// hacia los demas modulos. Nadie fuera de routes_trips escribe en viaje,
// viaje_parada ni viaje_segmento; lo hacen a traves de este adaptador.
type TripAdapter struct {
	svc *Service
}

var _ contracts.TripPort = (*TripAdapter)(nil)

// NewTripAdapter construye el adaptador sobre el servicio del modulo.
func NewTripAdapter(svc *Service) *TripAdapter {
	return &TripAdapter{svc: svc}
}

// Port devuelve el adaptador del modulo para inyectarlo en otros modulos.
func (s *Service) Port() contracts.TripPort {
	return NewTripAdapter(s)
}

// RebuildOperationalRouteTx usa el bloqueo del viaje de la reserva. La
// notificación devuelta solo debe ejecutarse después del commit.
func (a *TripAdapter) RebuildOperationalRouteTx(ctx context.Context, tx pgx.Tx, viajeID uuid.UUID) (func(), error) {
	if a.svc == nil || tx == nil {
		return nil, httpx.Internal(errors.New("routes_trips: falta la transacción del viaje"))
	}
	return a.svc.rebuildOperationalRouteTx(ctx, tx, viajeID)
}

// RebuildOperationalRoute recalcula el recorrido en una transacción propia.
func (a *TripAdapter) RebuildOperationalRoute(ctx context.Context, viajeID uuid.UUID) error {
	if a.svc == nil {
		return httpx.Internal(errors.New("routes_trips: servicio no configurado"))
	}
	return a.svc.RebuildOperationalRoute(ctx, viajeID)
}

const selectTripSnapshotSQL = `
SELECT v.id, v.conductor_id, v.estado, v.capacidad_total,
       v.acepta_reservas, v.aceptacion_automatica, v.gps_confiable,
       v.fraccion_avance_ruta, v.tipo_tarifa,
       COALESCE(v.precio_asiento_completo, 0), v.tarifa_km,
       v.desvio_maximo_km, COALESCE(v.distancia_operativa_km, 0),
       COALESCE(ST_AsEWKT(v.ruta_operativa), '')
FROM viaje v
WHERE v.id = $1;`

// GetTripForBooking devuelve la foto del viaje que necesitan search_bookings y
// active_trip_gps para cotizar tramos y proyectar puntos sobre la ruta.
func (a *TripAdapter) GetTripForBooking(ctx context.Context, viajeID uuid.UUID) (*contracts.TripSnapshot, error) {
	if a.svc == nil || a.svc.pool == nil {
		return nil, httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}

	var snap contracts.TripSnapshot
	err := a.svc.pool.QueryRow(ctx, selectTripSnapshotSQL, viajeID).Scan(
		&snap.ViajeID, &snap.ConductorID, &snap.Estado, &snap.CapacidadTotal,
		&snap.AceptaReservas, &snap.AceptacionAutomatica, &snap.GPSConfiable,
		&snap.FraccionAvanceRuta, &snap.TipoTarifa,
		&snap.PrecioAsientoCompleto, &snap.TarifaKm,
		&snap.DesvioMaximoKm, &snap.DistanciaOperativaKm, &snap.RutaOperativaEWKT,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.NotFound("El viaje solicitado no existe.")
		}
		return nil, db.MapPgError(err)
	}
	return &snap, nil
}

const updateOperationalRouteSQL = `
UPDATE viaje
SET ruta_operativa         = ST_GeogFromText($2),
    distancia_operativa_km = $3
WHERE id = $1
RETURNING id;`

// UpdateOperationalRoute reemplaza la ruta operativa del viaje, por ejemplo
// cuando una recogida aceptada obliga a desviar el recorrido.
func (a *TripAdapter) UpdateOperationalRoute(ctx context.Context, tx pgx.Tx, viajeID uuid.UUID, newGeoEWKT string, newDistKm float64) error {
	if tx == nil {
		return httpx.Internal(errors.New("routes_trips: UpdateOperationalRoute requiere una transaccion"))
	}
	if newGeoEWKT == "" {
		return httpx.Validation("La geometria de la ruta operativa es obligatoria.", nil)
	}
	if newDistKm <= 0 {
		return httpx.Validation("La distancia operativa debe ser mayor que cero.", nil)
	}

	var id uuid.UUID
	if err := tx.QueryRow(ctx, updateOperationalRouteSQL, viajeID, newGeoEWKT, newDistKm).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("El viaje solicitado no existe.")
		}
		return db.MapPgError(err)
	}
	return nil
}

// addOperationalStopSQL inserta una parada operativa al final del recorrido.
//
// El orden se calcula como el siguiente disponible del viaje, de modo que dos
// modulos que agreguen paradas en paralelo no choquen contra el indice unico
// (viaje_id, orden).
const addOperationalStopSQL = `
INSERT INTO viaje_parada (viaje_id, orden, tipo, nombre, ubicacion,
                          fraccion_ruta, distancia_acumulada_km, desvio_km)
SELECT
    $1,
    COALESCE((SELECT MAX(vp.orden) + 1 FROM viaje_parada vp WHERE vp.viaje_id = $1), 0),
    $2,
    $3,
    ST_SetSRID(ST_MakePoint($4::double precision, $5::double precision), 4326)::geography,
    $6, $7, $8
RETURNING id;`

// AddOperationalStop agrega una parada al viaje (recogida o descenso) y
// devuelve su identificador.
func (a *TripAdapter) AddOperationalStop(ctx context.Context, tx pgx.Tx, stop contracts.AddStopCmd) (uuid.UUID, error) {
	if tx == nil {
		return uuid.Nil, httpx.Internal(errors.New("routes_trips: AddOperationalStop requiere una transaccion"))
	}
	if err := validateStopCmd(stop); err != nil {
		return uuid.Nil, err
	}

	var id uuid.UUID
	// Orden de PostGIS: longitud primero, latitud despues.
	err := tx.QueryRow(ctx, addOperationalStopSQL,
		stop.ViajeID, stop.Tipo, nullableString(stop.Nombre),
		stop.Ubicacion.Lng, stop.Ubicacion.Lat,
		stop.FraccionRuta, stop.DistanciaAcumuladaKm, stop.DesvioKm,
	).Scan(&id)
	if err != nil {
		return uuid.Nil, db.MapPgError(err)
	}
	return id, nil
}

// CancelAllTripBookingsTrigger cancela el viaje y delega la cancelacion de sus
// reservas en search_bookings, que es el dueno de la tabla reserva.
func (a *TripAdapter) CancelAllTripBookingsTrigger(ctx context.Context, tx pgx.Tx, viajeID, actorID uuid.UUID, reason string) error {
	if tx == nil {
		return httpx.Internal(errors.New("routes_trips: CancelAllTripBookingsTrigger requiere una transaccion"))
	}
	if a.svc == nil || a.svc.booking == nil {
		return httpx.Internal(errors.New("routes_trips: BookingPort no configurado"))
	}
	_, err := a.svc.booking.CancelReservationsByTrip(ctx, tx, viajeID, actorID, reason)
	return err
}

// TransitionTripState cambia el estado del viaje dentro de tx, validando que el
// actor sea el conductor y que el estado actual permita la transicion.
func (a *TripAdapter) TransitionTripState(ctx context.Context, tx pgx.Tx, viajeID, driverID uuid.UUID, allowedFrom []string, toState string) error {
	if tx == nil {
		return httpx.Internal(errors.New("routes_trips: TransitionTripState requiere una transaccion"))
	}
	if viajeID == uuid.Nil || driverID == uuid.Nil {
		return httpx.BadRequest("El viaje y el conductor son obligatorios.")
	}
	if toState == "" || len(allowedFrom) == 0 {
		return httpx.Validation("La transicion de estado no es valida.", nil)
	}

	var current string
	err := tx.QueryRow(ctx, `
		SELECT estado FROM viaje WHERE id = $1 AND conductor_id = $2 FOR UPDATE
	`, viajeID, driverID).Scan(&current)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("El viaje no existe o no pertenece al conductor.")
		}
		return db.MapPgError(err)
	}

	allowed := false
	for _, state := range allowedFrom {
		if current == state {
			allowed = true
			break
		}
	}
	if !allowed {
		return httpx.Conflict("TRIP_STATE_CONFLICT", fmt.Sprintf("El viaje esta en estado %s y no permite esta operacion.", current))
	}

	_, err = tx.Exec(ctx, `
		UPDATE viaje
		SET estado = $3::text,
		    inicio_real_at = CASE WHEN $3::text = 'en_curso' THEN COALESCE(inicio_real_at, NOW()) ELSE inicio_real_at END,
		    finalizado_at  = CASE WHEN $3::text = 'completado' THEN COALESCE(finalizado_at, NOW()) ELSE finalizado_at END,
		    updated_at = NOW()
		WHERE id = $1 AND conductor_id = $2
	`, viajeID, driverID, toState)
	if err != nil {
		return db.MapPgError(err)
	}
	return nil
}

// UpdateGPSProgress guarda la ultima posicion conocida y el avance sobre la ruta
// operativa. El EWKT debe usar el orden PostGIS longitud, latitud.
func (a *TripAdapter) UpdateGPSProgress(ctx context.Context, tx pgx.Tx, viajeID uuid.UUID, ubicacionEWKT string, fraccionAvance float64, gpsConfiable bool) error {
	if tx == nil {
		return httpx.Internal(errors.New("routes_trips: UpdateGPSProgress requiere una transaccion"))
	}
	if viajeID == uuid.Nil {
		return httpx.BadRequest("El identificador del viaje es obligatorio.")
	}
	if ubicacionEWKT == "" {
		return httpx.Validation("La ubicacion del viaje es obligatoria.", nil)
	}
	if math.IsNaN(fraccionAvance) || math.IsInf(fraccionAvance, 0) || fraccionAvance < 0 || fraccionAvance > 1 {
		return httpx.Validation("La fraccion de avance debe estar entre 0 y 1.", nil)
	}

	tag, err := tx.Exec(ctx, `
		UPDATE viaje
		SET ultima_ubicacion = ST_GeogFromText($2),
		    ultima_ubicacion_at = NOW(),
		    fraccion_avance_ruta = $3,
		    gps_confiable = $4,
		    updated_at = NOW()
		WHERE id = $1
	`, viajeID, ubicacionEWKT, fraccionAvance, gpsConfiable)
	if err != nil {
		return db.MapPgError(err)
	}
	if tag.RowsAffected() == 0 {
		return httpx.NotFound("El viaje solicitado no existe.")
	}
	return nil
}

// tiposParadaOperativa son los valores aceptados por el CHECK de viaje_parada.
var tiposParadaOperativa = []string{"origen", "destino", "parada_base", "recogida", "descenso"}

func validateStopCmd(stop contracts.AddStopCmd) error {
	details := map[string]string{}

	if stop.ViajeID == uuid.Nil {
		details["viaje_id"] = "El identificador del viaje es obligatorio."
	}

	tipoValido := false
	for _, tipo := range tiposParadaOperativa {
		if stop.Tipo == tipo {
			tipoValido = true
			break
		}
	}
	if !tipoValido {
		details["tipo"] = "Debe ser origen, destino, parada_base, recogida o descenso."
	}

	if stop.FraccionRuta < 0 || stop.FraccionRuta > 1 {
		details["fraccion_ruta"] = "Debe estar entre 0 y 1."
	}
	if stop.DistanciaAcumuladaKm < 0 {
		details["distancia_acumulada_km"] = "No puede ser negativa."
	}
	if stop.DesvioKm < 0 {
		details["desvio_km"] = "No puede ser negativo."
	}
	if stop.Ubicacion.Lat < -90 || stop.Ubicacion.Lat > 90 {
		details["ubicacion.lat"] = "La latitud debe estar entre -90 y 90."
	}
	if stop.Ubicacion.Lng < -180 || stop.Ubicacion.Lng > 180 {
		details["ubicacion.lng"] = "La longitud debe estar entre -180 y 180."
	}

	if len(details) > 0 {
		return httpx.Validation("Los datos de la parada no son validos.", details)
	}
	return nil
}

func nullableString(s string) *string {
	trimmed := trimSpace(s)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
