package routestrips

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

type routeRequestRow struct {
	ID                uuid.UUID
	Codigo            string
	CreadorID         uuid.UUID
	CreadorNombre     string
	OrigenNombre      string
	DestinoNombre     string
	Origen            geo.Point
	Destino           geo.Point
	DistanciaBaseKm   float64
	DistanciaActualKm float64
	DesvioMaximoKm    float64
	SalidaDeseadaAt   *time.Time
	Observaciones     *string
	Estado            string
	TotalEsperando    int
	AsientosEsperando int
	MiOrden           *int
	MiEstado          *string
	MiReservaID       *uuid.UUID
	MiViajeID         *uuid.UUID
	GeoJSONActual     []byte
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

type routeRequestLockRow struct {
	ID              uuid.UUID
	Codigo          string
	CreadorID       uuid.UUID
	OrigenNombre    string
	DestinoNombre   string
	Origen          geo.Point
	Destino         geo.Point
	DistanciaBaseKm float64
	DesvioMaximoKm  float64
	Estado          string
}

type routeRequestPassengerRow struct {
	ID                  uuid.UUID
	SolicitudRutaID     uuid.UUID
	PasajeroID          uuid.UUID
	Nombre              string
	NumeroOrden         int
	EsCreador           bool
	AsientosSolicitados int
	MetodoPago          string
	NombreRecogida      string
	PuntoRecogida       geo.Point
	NombreDestino       string
	PuntoDestino        geo.Point
	PuntoModificacion   *geo.Point
	NombreModificacion  string
	FraccionRuta        float64
	DesvioBaseKm        float64
	Estado              string
	ViajeID             *uuid.UUID
	ReservaID           *uuid.UUID
	CreatedAt           time.Time

	// Campos auxiliares calculados en consulta para seleccion de cola.
	MaxPointDetourKm     float64
	FraccionRecogida     float64
	FraccionDestino      float64
	FraccionModificacion float64
}

type insertRouteRequestParams struct {
	CreadorID         uuid.UUID
	OrigenNombre      string
	DestinoNombre     string
	Origen            geo.Point
	Destino           geo.Point
	RutaBaseEWKT      string
	RutaActualEWKT    string
	DistanciaBaseKm   float64
	DistanciaActualKm float64
	DesvioMaximoKm    float64
	SalidaDeseadaAt   *time.Time
	Observaciones     *string
	AsientosEsperando int
}

const insertRouteRequestSQL = `
INSERT INTO solicitud_ruta (
    creador_id, origen_nombre, destino_nombre,
    origen_ubicacion, destino_ubicacion,
    ruta_base, ruta_actual,
    distancia_base_km, distancia_actual_km,
    desvio_maximo_km, salida_deseada_at, observaciones,
    estado, total_esperando, asientos_esperando
)
VALUES (
    $1, $2, $3,
    ST_SetSRID(ST_MakePoint($4::double precision, $5::double precision), 4326)::geography,
    ST_SetSRID(ST_MakePoint($6::double precision, $7::double precision), 4326)::geography,
    ST_GeogFromText($8),
    ST_GeogFromText($9),
    $10, $11, $12, $13, $14,
    'abierta', 1, $15
)
RETURNING id;`

func (r *Repository) InsertRouteRequest(ctx context.Context, tx pgx.Tx, p insertRouteRequestParams) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, insertRouteRequestSQL,
		p.CreadorID, p.OrigenNombre, p.DestinoNombre,
		p.Origen.Lng, p.Origen.Lat,
		p.Destino.Lng, p.Destino.Lat,
		p.RutaBaseEWKT, p.RutaActualEWKT,
		round3(p.DistanciaBaseKm), round3(p.DistanciaActualKm),
		round2(p.DesvioMaximoKm), p.SalidaDeseadaAt, p.Observaciones,
		p.AsientosEsperando,
	).Scan(&id)
	if err != nil {
		return uuid.Nil, db.MapPgError(err)
	}
	return id, nil
}

type insertRouteRequestPassengerParams struct {
	SolicitudRutaID    uuid.UUID
	PasajeroID         uuid.UUID
	NumeroOrden        int
	EsCreador          bool
	Asientos           int
	MetodoPago         string
	Recogida           geo.Point
	Destino            geo.Point
	NombreRecogida     string
	NombreDestino      string
	Modificacion       *geo.Point
	NombreModificacion string
}

const insertRouteRequestPassengerSQL = `
INSERT INTO solicitud_ruta_pasajero (
    solicitud_ruta_id, pasajero_id, numero_orden, es_creador, asientos_solicitados,
    metodo_pago,
    punto_recogida, punto_destino, nombre_recogida, nombre_destino,
    punto_modificacion, nombre_modificacion,
    fraccion_ruta, desvio_base_km, estado
)
SELECT
    sr.id,
    $2,
    $3,
    $4,
    $5,
    $16,
    ST_SetSRID(ST_MakePoint($6::double precision, $7::double precision), 4326)::geography,
    ST_SetSRID(ST_MakePoint($8::double precision, $9::double precision), 4326)::geography,
    $10,
    $11,
    CASE WHEN $12::boolean THEN ST_SetSRID(ST_MakePoint($13::double precision, $14::double precision), 4326)::geography ELSE NULL END,
    $15,
    CASE
        WHEN $12::boolean THEN ST_LineLocatePoint(sr.ruta_base::geometry, ST_SetSRID(ST_MakePoint($13::double precision, $14::double precision), 4326))
        ELSE ST_LineLocatePoint(sr.ruta_base::geometry, ST_SetSRID(ST_MakePoint($6::double precision, $7::double precision), 4326))
    END,
    GREATEST(
        ST_Distance(sr.ruta_base, ST_SetSRID(ST_MakePoint($6::double precision, $7::double precision), 4326)::geography),
        ST_Distance(sr.ruta_base, ST_SetSRID(ST_MakePoint($8::double precision, $9::double precision), 4326)::geography),
        CASE WHEN $12::boolean THEN ST_Distance(sr.ruta_base, ST_SetSRID(ST_MakePoint($13::double precision, $14::double precision), 4326)::geography) ELSE 0 END
    ) / 1000.0,
    'esperando'
FROM solicitud_ruta sr
WHERE sr.id = $1
RETURNING id;`

func (r *Repository) InsertRouteRequestPassenger(ctx context.Context, tx pgx.Tx, p insertRouteRequestPassengerParams) (uuid.UUID, error) {
	var (
		hasMod bool
		modLng float64
		modLat float64
	)
	if p.Modificacion != nil {
		hasMod = true
		modLng = p.Modificacion.Lng
		modLat = p.Modificacion.Lat
	}
	metodoPago, ok := normalizeAgreedPaymentMethod(p.MetodoPago)
	if !ok {
		metodoPago = "efectivo"
	}

	var id uuid.UUID
	err := tx.QueryRow(ctx, insertRouteRequestPassengerSQL,
		p.SolicitudRutaID, p.PasajeroID, p.NumeroOrden, p.EsCreador, p.Asientos,
		p.Recogida.Lng, p.Recogida.Lat,
		p.Destino.Lng, p.Destino.Lat,
		nullableString(p.NombreRecogida), nullableString(p.NombreDestino),
		hasMod, modLng, modLat,
		nullableString(p.NombreModificacion),
		metodoPago,
	).Scan(&id)
	if err != nil {
		return uuid.Nil, db.MapPgError(err)
	}
	return id, nil
}

const lockRouteRequestForUpdateSQL = `
SELECT id, codigo, creador_id, origen_nombre, destino_nombre,
       ST_Y(origen_ubicacion::geometry)::double precision,
       ST_X(origen_ubicacion::geometry)::double precision,
       ST_Y(destino_ubicacion::geometry)::double precision,
       ST_X(destino_ubicacion::geometry)::double precision,
       distancia_base_km::double precision,
       desvio_maximo_km::double precision,
       estado
FROM solicitud_ruta
WHERE id = $1
FOR UPDATE;`

func (r *Repository) LockRouteRequestForUpdate(ctx context.Context, tx pgx.Tx, solicitudRutaID uuid.UUID) (*routeRequestLockRow, error) {
	var out routeRequestLockRow
	err := tx.QueryRow(ctx, lockRouteRequestForUpdateSQL, solicitudRutaID).Scan(
		&out.ID, &out.Codigo, &out.CreadorID, &out.OrigenNombre, &out.DestinoNombre,
		&out.Origen.Lat, &out.Origen.Lng,
		&out.Destino.Lat, &out.Destino.Lng,
		&out.DistanciaBaseKm, &out.DesvioMaximoKm, &out.Estado,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

func (r *Repository) HasActivePassenger(ctx context.Context, tx pgx.Tx, solicitudRutaID, pasajeroID uuid.UUID) (bool, error) {
	var exists bool
	err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM solicitud_ruta_pasajero WHERE solicitud_ruta_id = $1 AND pasajero_id = $2 AND estado IN ('esperando', 'aceptado'))`,
		solicitudRutaID, pasajeroID,
	).Scan(&exists)
	if err != nil {
		return false, db.MapPgError(err)
	}
	return exists, nil
}

func (r *Repository) NextRouteRequestQueueOrder(ctx context.Context, tx pgx.Tx, solicitudRutaID uuid.UUID) (int, error) {
	var next int
	err := tx.QueryRow(ctx,
		`SELECT COALESCE(MAX(numero_orden), 0) + 1 FROM solicitud_ruta_pasajero WHERE solicitud_ruta_id = $1 AND estado = 'esperando'`,
		solicitudRutaID,
	).Scan(&next)
	if err != nil {
		return 0, db.MapPgError(err)
	}
	return next, nil
}

const lockWaitingPassengersWithDetourSQL = `
SELECT sp.id, sp.solicitud_ruta_id, sp.pasajero_id,
       concat_ws(' ', u.nombres, u.apellidos),
       sp.numero_orden, sp.es_creador, sp.asientos_solicitados, COALESCE(sp.metodo_pago, 'efectivo'),
       COALESCE(sp.nombre_recogida, ''),
       ST_Y(sp.punto_recogida::geometry)::double precision,
       ST_X(sp.punto_recogida::geometry)::double precision,
       COALESCE(sp.nombre_destino, ''),
       ST_Y(sp.punto_destino::geometry)::double precision,
       ST_X(sp.punto_destino::geometry)::double precision,
       (sp.punto_modificacion IS NOT NULL),
       COALESCE(ST_Y(sp.punto_modificacion::geometry)::double precision, 0),
       COALESCE(ST_X(sp.punto_modificacion::geometry)::double precision, 0),
       COALESCE(sp.nombre_modificacion, ''),
       sp.fraccion_ruta::double precision,
       sp.desvio_base_km::double precision,
       sp.estado,
       sp.viaje_id,
       sp.reserva_id,
       sp.created_at,
       GREATEST(
           CASE WHEN ST_Equals(sp.punto_recogida::geometry, sr.origen_ubicacion::geometry) THEN 0 ELSE ST_Distance(sr.ruta_base, sp.punto_recogida) / 1000.0 END,
           CASE WHEN ST_Equals(sp.punto_destino::geometry, sr.destino_ubicacion::geometry) THEN 0 ELSE ST_Distance(sr.ruta_base, sp.punto_destino) / 1000.0 END,
           COALESCE(ST_Distance(sr.ruta_base, sp.punto_modificacion) / 1000.0, 0)
       )::double precision,
       ST_LineLocatePoint(sr.ruta_base::geometry, sp.punto_recogida::geometry)::double precision,
       ST_LineLocatePoint(sr.ruta_base::geometry, sp.punto_destino::geometry)::double precision,
       COALESCE(ST_LineLocatePoint(sr.ruta_base::geometry, sp.punto_modificacion::geometry)::double precision, sp.fraccion_ruta::double precision)
FROM solicitud_ruta_pasajero sp
JOIN solicitud_ruta sr ON sr.id = sp.solicitud_ruta_id
JOIN usuario u ON u.id = sp.pasajero_id
WHERE sp.solicitud_ruta_id = $1
  AND sp.estado = 'esperando'
ORDER BY sp.numero_orden ASC
FOR UPDATE OF sp;`

func (r *Repository) LockWaitingPassengersWithDetour(ctx context.Context, tx pgx.Tx, solicitudRutaID uuid.UUID) ([]routeRequestPassengerRow, error) {
	rows, err := tx.Query(ctx, lockWaitingPassengersWithDetourSQL, solicitudRutaID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	var out []routeRequestPassengerRow
	for rows.Next() {
		var (
			row    routeRequestPassengerRow
			hasMod bool
			modLat float64
			modLng float64
		)
		if err := rows.Scan(
			&row.ID, &row.SolicitudRutaID, &row.PasajeroID, &row.Nombre,
			&row.NumeroOrden, &row.EsCreador, &row.AsientosSolicitados, &row.MetodoPago,
			&row.NombreRecogida, &row.PuntoRecogida.Lat, &row.PuntoRecogida.Lng,
			&row.NombreDestino, &row.PuntoDestino.Lat, &row.PuntoDestino.Lng,
			&hasMod, &modLat, &modLng, &row.NombreModificacion,
			&row.FraccionRuta, &row.DesvioBaseKm, &row.Estado,
			&row.ViajeID, &row.ReservaID, &row.CreatedAt,
			&row.MaxPointDetourKm,
			&row.FraccionRecogida, &row.FraccionDestino, &row.FraccionModificacion,
		); err != nil {
			return nil, db.MapPgError(err)
		}
		if hasMod {
			row.PuntoModificacion = &geo.Point{Lat: modLat, Lng: modLng}
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	return out, nil
}

const offsetWaitingOrdersSQL = `
UPDATE solicitud_ruta_pasajero
SET numero_orden = numero_orden + $2
WHERE solicitud_ruta_id = $1
  AND estado = 'esperando';`

const renumberWaitingOrdersCTESQL = `
WITH ranked AS (
    SELECT id, ROW_NUMBER() OVER (ORDER BY numero_orden ASC, created_at ASC, id ASC) AS new_orden
    FROM solicitud_ruta_pasajero
    WHERE solicitud_ruta_id = $1
      AND estado = 'esperando'
)
UPDATE solicitud_ruta_pasajero sp
SET numero_orden = ranked.new_orden,
    updated_at = NOW()
FROM ranked
WHERE sp.id = ranked.id;`

func (r *Repository) RenumberWaitingPassengers(ctx context.Context, tx pgx.Tx, solicitudRutaID uuid.UUID) error {
	if _, err := tx.Exec(ctx, offsetWaitingOrdersSQL, solicitudRutaID, renumberOffset); err != nil {
		return db.MapPgError(err)
	}
	if _, err := tx.Exec(ctx, renumberWaitingOrdersCTESQL, solicitudRutaID); err != nil {
		return db.MapPgError(err)
	}
	return nil
}

const markRouteRequestPassengerAcceptedSQL = `
UPDATE solicitud_ruta_pasajero
SET estado = 'aceptado',
    viaje_id = $2,
    reserva_id = $3,
    conductor_id = $4,
    aceptado_at = NOW(),
    updated_at = NOW()
WHERE id = $1;`

func (r *Repository) MarkRouteRequestPassengerAccepted(ctx context.Context, tx pgx.Tx, rowID, viajeID, reservaID, conductorID uuid.UUID) error {
	_, err := tx.Exec(ctx, markRouteRequestPassengerAcceptedSQL, rowID, viajeID, reservaID, conductorID)
	if err != nil {
		return db.MapPgError(err)
	}
	return nil
}

const markRouteRequestPassengerCancelledSQL = `
UPDATE solicitud_ruta_pasajero
SET estado = 'cancelado',
    updated_at = NOW()
WHERE solicitud_ruta_id = $1
  AND pasajero_id = $2
  AND estado = 'esperando'
RETURNING id;`

func (r *Repository) MarkRouteRequestPassengerCancelled(ctx context.Context, tx pgx.Tx, solicitudRutaID, pasajeroID uuid.UUID) (bool, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, markRouteRequestPassengerCancelledSQL, solicitudRutaID, pasajeroID).Scan(&id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, db.MapPgError(err)
	}
	return true, nil
}

const resetRouteRequestActualToBaseSQL = `
UPDATE solicitud_ruta
SET ruta_actual = ruta_base,
    distancia_actual_km = distancia_base_km,
    estado = $2,
    total_esperando = $3,
    asientos_esperando = $4,
    updated_at = NOW()
WHERE id = $1;`

const updateRouteRequestActualRouteSQL = `
UPDATE solicitud_ruta
SET ruta_actual = ST_GeogFromText($5),
    distancia_actual_km = $6,
    estado = $2,
    total_esperando = $3,
    asientos_esperando = $4,
    updated_at = NOW()
WHERE id = $1;`

func (r *Repository) UpdateRouteRequestStateAndRoute(
	ctx context.Context,
	tx pgx.Tx,
	solicitudRutaID uuid.UUID,
	estado string,
	totalEsperando int,
	asientosEsperando int,
	actualEWKT string,
	actualDistKm float64,
	resetToBase bool,
) error {
	var err error
	if resetToBase {
		_, err = tx.Exec(ctx, resetRouteRequestActualToBaseSQL,
			solicitudRutaID, estado, totalEsperando, asientosEsperando)
	} else {
		_, err = tx.Exec(ctx, updateRouteRequestActualRouteSQL,
			solicitudRutaID, estado, totalEsperando, asientosEsperando,
			actualEWKT, round3(actualDistKm))
	}
	if err != nil {
		return db.MapPgError(err)
	}
	return nil
}

const selectRouteRequestByIDSQL = `
SELECT sr.id, sr.codigo, sr.creador_id, concat_ws(' ', u.nombres, u.apellidos),
       sr.origen_nombre, sr.destino_nombre,
       ST_Y(sr.origen_ubicacion::geometry)::double precision,
       ST_X(sr.origen_ubicacion::geometry)::double precision,
       ST_Y(sr.destino_ubicacion::geometry)::double precision,
       ST_X(sr.destino_ubicacion::geometry)::double precision,
       sr.distancia_base_km::double precision,
       sr.distancia_actual_km::double precision,
       sr.desvio_maximo_km::double precision,
       sr.salida_deseada_at,
       sr.observaciones,
       sr.estado,
       sr.total_esperando,
       sr.asientos_esperando,
       mi.numero_orden,
       mi.estado,
       mi.reserva_id,
       mi.viaje_id,
       ST_AsGeoJSON(sr.ruta_actual)::jsonb,
       sr.created_at,
       sr.updated_at
FROM solicitud_ruta sr
JOIN usuario u ON u.id = sr.creador_id
LEFT JOIN LATERAL (
    SELECT sp.numero_orden, sp.estado, sp.reserva_id, sp.viaje_id
    FROM solicitud_ruta_pasajero sp
    WHERE sp.solicitud_ruta_id = sr.id
      AND sp.pasajero_id = $2
    ORDER BY CASE sp.estado WHEN 'esperando' THEN 0 WHEN 'aceptado' THEN 1 ELSE 2 END, sp.created_at DESC
    LIMIT 1
) mi ON TRUE
WHERE sr.id = $1;`

func (r *Repository) GetRouteRequestByID(ctx context.Context, q db.DBTX, solicitudRutaID, viewerID uuid.UUID) (*routeRequestRow, error) {
	var row routeRequestRow
	err := q.QueryRow(ctx, selectRouteRequestByIDSQL, solicitudRutaID, viewerID).Scan(
		&row.ID, &row.Codigo, &row.CreadorID, &row.CreadorNombre,
		&row.OrigenNombre, &row.DestinoNombre,
		&row.Origen.Lat, &row.Origen.Lng,
		&row.Destino.Lat, &row.Destino.Lng,
		&row.DistanciaBaseKm, &row.DistanciaActualKm, &row.DesvioMaximoKm,
		&row.SalidaDeseadaAt, &row.Observaciones, &row.Estado,
		&row.TotalEsperando, &row.AsientosEsperando,
		&row.MiOrden, &row.MiEstado, &row.MiReservaID, &row.MiViajeID,
		&row.GeoJSONActual, &row.CreatedAt, &row.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		return nil, db.MapPgError(err)
	}
	return &row, nil
}

func buildListRouteRequestsFilter(viewerID uuid.UUID, q ListRouteRequestsQuery, initialArgs []any) (string, string, []any) {
	args := make([]any, len(initialArgs))
	copy(args, initialArgs)
	clauses := make([]string, 0, 4)

	if q.Mine {
		args = append(args, viewerID)
		idx := len(args)
		clauses = append(clauses, fmt.Sprintf(
			`(sr.creador_id = $%d OR EXISTS (SELECT 1 FROM solicitud_ruta_pasajero spf WHERE spf.solicitud_ruta_id = sr.id AND spf.pasajero_id = $%d))`,
			idx, idx,
		))
	} else {
		clauses = append(clauses, `sr.estado = 'abierta' AND sr.total_esperando > 0`)
	}

	// Con un trayecto de conductor se proyectan los extremos de la solicitud
	// sobre él. Un trayecto más largo también puede servir un tramo intermedio.
	line, origin, dest := "sr.ruta_actual", "", ""
	if q.DriverPathEWKT != "" {
		args = append(args, q.DriverPathEWKT)
		line = fmt.Sprintf("ST_GeogFromText($%d::text)", len(args))
		origin, dest = "sr.origen_ubicacion", "sr.destino_ubicacion"
	} else {
		// En una búsqueda por puntos, el recorrido de referencia es la solicitud.
		point := func(lat, lng *float64) string {
			if lat == nil || lng == nil {
				return ""
			}
			args = append(args, *lng, *lat)
			return fmt.Sprintf("ST_SetSRID(ST_MakePoint($%d::double precision, $%d::double precision), 4326)::geography", len(args)-1, len(args))
		}
		origin, dest = point(q.OriginLat, q.OriginLng), point(q.DestLat, q.DestLng)
	}

	order := "sr.created_at DESC, sr.id"
	if origin != "" || dest != "" {
		args = append(args, q.RadiusKm*1000.0)
		radiusIdx := len(args)
		if q.DriverPathEWKT != "" {
			clauses = append(clauses, fmt.Sprintf("ST_DWithin(sr.ruta_actual, %s, $%d::double precision)", line, radiusIdx))
		}
		var distances []string
		for _, point := range []string{origin, dest} {
			if point != "" {
				clauses = append(clauses, fmt.Sprintf("ST_DWithin(%s, %s, $%d::double precision)", line, point, radiusIdx))
				distances = append(distances, fmt.Sprintf("ST_Distance(%s, %s)", line, point))
			}
		}
		if origin != "" && dest != "" {
			clauses = append(clauses, fmt.Sprintf("ST_LineLocatePoint(%[1]s::geometry, %[2]s::geometry) < ST_LineLocatePoint(%[1]s::geometry, %[3]s::geometry)", line, origin, dest))
		}
		order = strings.Join(distances, " + ") + " ASC, " + order
	}
	return strings.Join(clauses, " AND "), order, args
}

func (r *Repository) CountRouteRequests(ctx context.Context, viewerID uuid.UUID, q ListRouteRequestsQuery) (int, error) {
	whereClause, _, args := buildListRouteRequestsFilter(viewerID, q, nil)
	sql := `SELECT COUNT(*)::int FROM solicitud_ruta sr WHERE ` + whereClause + `;`
	var total int
	if err := r.pool.QueryRow(ctx, sql, args...).Scan(&total); err != nil {
		return 0, db.MapPgError(err)
	}
	return total, nil
}

func (r *Repository) ListRouteRequests(ctx context.Context, viewerID uuid.UUID, q ListRouteRequestsQuery) ([]routeRequestRow, error) {
	whereClause, order, args := buildListRouteRequestsFilter(viewerID, q, []any{viewerID})
	limitIdx := len(args) + 1
	offsetIdx := len(args) + 2
	args = append(args, q.Limit, q.Offset())

	sql := fmt.Sprintf(`
SELECT sr.id, sr.codigo, sr.creador_id, concat_ws(' ', u.nombres, u.apellidos),
       sr.origen_nombre, sr.destino_nombre,
       ST_Y(sr.origen_ubicacion::geometry)::double precision,
       ST_X(sr.origen_ubicacion::geometry)::double precision,
       ST_Y(sr.destino_ubicacion::geometry)::double precision,
       ST_X(sr.destino_ubicacion::geometry)::double precision,
       sr.distancia_base_km::double precision,
       sr.distancia_actual_km::double precision,
       sr.desvio_maximo_km::double precision,
       sr.salida_deseada_at,
       sr.observaciones,
       sr.estado,
       sr.total_esperando,
       sr.asientos_esperando,
       mi.numero_orden,
       mi.estado,
       mi.reserva_id,
       mi.viaje_id,
       ST_AsGeoJSON(sr.ruta_actual)::jsonb,
       sr.created_at,
       sr.updated_at
FROM solicitud_ruta sr
JOIN usuario u ON u.id = sr.creador_id
LEFT JOIN LATERAL (
    SELECT sp.numero_orden, sp.estado, sp.reserva_id, sp.viaje_id
    FROM solicitud_ruta_pasajero sp
    WHERE sp.solicitud_ruta_id = sr.id
      AND sp.pasajero_id = $1
    ORDER BY CASE sp.estado WHEN 'esperando' THEN 0 WHEN 'aceptado' THEN 1 ELSE 2 END, sp.created_at DESC
    LIMIT 1
) mi ON TRUE
WHERE %s
ORDER BY %s
LIMIT $%d OFFSET $%d;`, whereClause, order, limitIdx, offsetIdx)

	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	out := make([]routeRequestRow, 0, q.Limit)
	for rows.Next() {
		var row routeRequestRow
		if err := rows.Scan(
			&row.ID, &row.Codigo, &row.CreadorID, &row.CreadorNombre,
			&row.OrigenNombre, &row.DestinoNombre,
			&row.Origen.Lat, &row.Origen.Lng,
			&row.Destino.Lat, &row.Destino.Lng,
			&row.DistanciaBaseKm, &row.DistanciaActualKm, &row.DesvioMaximoKm,
			&row.SalidaDeseadaAt, &row.Observaciones, &row.Estado,
			&row.TotalEsperando, &row.AsientosEsperando,
			&row.MiOrden, &row.MiEstado, &row.MiReservaID, &row.MiViajeID,
			&row.GeoJSONActual, &row.CreatedAt, &row.UpdatedAt,
		); err != nil {
			return nil, db.MapPgError(err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	return out, nil
}

const listRouteRequestPassengersSQL = `
SELECT sp.id, sp.solicitud_ruta_id, sp.pasajero_id,
       concat_ws(' ', u.nombres, u.apellidos),
       sp.numero_orden, sp.es_creador, sp.asientos_solicitados, COALESCE(sp.metodo_pago, 'efectivo'),
       COALESCE(sp.nombre_recogida, ''),
       ST_Y(sp.punto_recogida::geometry)::double precision,
       ST_X(sp.punto_recogida::geometry)::double precision,
       COALESCE(sp.nombre_destino, ''),
       ST_Y(sp.punto_destino::geometry)::double precision,
       ST_X(sp.punto_destino::geometry)::double precision,
       (sp.punto_modificacion IS NOT NULL),
       COALESCE(ST_Y(sp.punto_modificacion::geometry)::double precision, 0),
       COALESCE(ST_X(sp.punto_modificacion::geometry)::double precision, 0),
       COALESCE(sp.nombre_modificacion, ''),
       sp.fraccion_ruta::double precision,
       sp.desvio_base_km::double precision,
       sp.estado,
       sp.viaje_id,
       sp.reserva_id,
       sp.created_at
FROM solicitud_ruta_pasajero sp
JOIN usuario u ON u.id = sp.pasajero_id
WHERE sp.solicitud_ruta_id = ANY($1)
  AND sp.estado = 'esperando'
ORDER BY sp.solicitud_ruta_id,
         sp.numero_orden ASC,
         sp.created_at ASC;`

func (r *Repository) ListRouteRequestPassengers(ctx context.Context, q db.DBTX, ids []uuid.UUID) (map[uuid.UUID][]routeRequestPassengerRow, error) {
	result := make(map[uuid.UUID][]routeRequestPassengerRow, len(ids))
	if len(ids) == 0 {
		return result, nil
	}

	rows, err := q.Query(ctx, listRouteRequestPassengersSQL, ids)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			row    routeRequestPassengerRow
			hasMod bool
			modLat float64
			modLng float64
		)
		if err := rows.Scan(
			&row.ID, &row.SolicitudRutaID, &row.PasajeroID, &row.Nombre,
			&row.NumeroOrden, &row.EsCreador, &row.AsientosSolicitados, &row.MetodoPago,
			&row.NombreRecogida, &row.PuntoRecogida.Lat, &row.PuntoRecogida.Lng,
			&row.NombreDestino, &row.PuntoDestino.Lat, &row.PuntoDestino.Lng,
			&hasMod, &modLat, &modLng, &row.NombreModificacion,
			&row.FraccionRuta, &row.DesvioBaseKm, &row.Estado,
			&row.ViajeID, &row.ReservaID, &row.CreatedAt,
		); err != nil {
			return nil, db.MapPgError(err)
		}
		if hasMod {
			row.PuntoModificacion = &geo.Point{Lat: modLat, Lng: modLng}
		}
		result[row.SolicitudRutaID] = append(result[row.SolicitudRutaID], row)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	return result, nil
}

const verifyDriverVehicleSQL = `
SELECT pc.estado, v.estado, v.capacidad_pasajeros::int
FROM perfil_conductor pc
LEFT JOIN vehiculo v ON v.id = $2 AND v.perfil_conductor_id = pc.id
WHERE pc.usuario_id = $1;`

func (r *Repository) VerifyDriverAndVehicleForTrip(ctx context.Context, tx pgx.Tx, driverID, vehicleID uuid.UUID, requestedCap int) error {
	var (
		driverState string
		vehState    *string
		vehCap      *int
	)
	err := tx.QueryRow(ctx, verifyDriverVehicleSQL, driverID, vehicleID).Scan(&driverState, &vehState, &vehCap)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.DriverNotApproved("No tienes un perfil de conductor aprobado.")
		}
		return db.MapPgError(err)
	}
	if driverState != "aprobado" {
		return httpx.DriverNotApproved("Tu perfil de conductor no esta aprobado para publicar viajes.")
	}
	if vehState == nil || vehCap == nil {
		return httpx.NotFound("El vehiculo seleccionado no existe o no te pertenece.")
	}
	if *vehState != "aprobado" {
		return httpx.DriverNotApproved("El vehiculo seleccionado aun no esta aprobado.")
	}
	if *vehCap < requestedCap {
		return httpx.Validation("Los datos enviados no son validos.", map[string]string{
			"capacidad_disponible": fmt.Sprintf("Supera la capacidad del vehiculo (%d asientos).", *vehCap),
		})
	}

	var hasActiveTrip bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM viaje WHERE conductor_id = $1 AND estado IN ('publicado', 'en_curso'))`,
		driverID,
	).Scan(&hasActiveTrip); err != nil {
		return db.MapPgError(err)
	}
	if hasActiveTrip {
		return httpx.ActiveTripLimit("")
	}
	return nil
}

func (r *Repository) GetPENCurrencyID(ctx context.Context, q db.DBTX) (uuid.UUID, error) {
	var id uuid.UUID
	if err := q.QueryRow(ctx, `SELECT id FROM moneda WHERE codigo = 'PEN'`).Scan(&id); err != nil {
		return uuid.Nil, db.MapPgError(err)
	}
	return id, nil
}

const projectAndAddTripStopSQL = `
INSERT INTO viaje_parada (viaje_id, orden, tipo, nombre, ubicacion,
                          fraccion_ruta, distancia_acumulada_km, desvio_km)
SELECT
    v.id,
    COALESCE((SELECT MAX(vp.orden) + 1 FROM viaje_parada vp WHERE vp.viaje_id = v.id), 0),
    $2,
    $3,
    ST_SetSRID(ST_MakePoint($4::double precision, $5::double precision), 4326)::geography,
    ST_LineLocatePoint(v.ruta_operativa::geometry, ST_SetSRID(ST_MakePoint($4::double precision, $5::double precision), 4326)),
    ST_Length(
        ST_LineSubstring(
            v.ruta_operativa::geometry,
            0,
            ST_LineLocatePoint(v.ruta_operativa::geometry, ST_SetSRID(ST_MakePoint($4::double precision, $5::double precision), 4326))
        )::geography
    ) / 1000.0,
    ST_Distance(v.ruta_operativa, ST_SetSRID(ST_MakePoint($4::double precision, $5::double precision), 4326)::geography) / 1000.0
FROM viaje v
WHERE v.id = $1
RETURNING id, fraccion_ruta::double precision;`

func (r *Repository) ProjectAndAddTripStop(ctx context.Context, tx pgx.Tx, viajeID uuid.UUID, tipo string, nombre string, pt geo.Point) (uuid.UUID, float64, error) {
	var (
		id   uuid.UUID
		frac float64
	)
	err := tx.QueryRow(ctx, projectAndAddTripStopSQL,
		viajeID, tipo, nullableString(nombre), pt.Lng, pt.Lat,
	).Scan(&id, &frac)
	if err != nil {
		return uuid.Nil, 0, db.MapPgError(err)
	}
	return id, frac, nil
}
