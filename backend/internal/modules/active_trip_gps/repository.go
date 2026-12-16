package activegps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
)

// Repository concentra el SQL del Modulo 4. Solo escribe en sus seis tablas
// propias: viaje_ubicacion_gps, enlace_seguimiento, reserva_cancelacion,
// reserva_no_show, historial_no_show y calificacion. Las demas tablas se leen
// unicamente con SELECT; las mutaciones de viaje/reserva/pago/usuario se
// delegan a los puertos de shared/contracts.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository construye el repositorio del modulo sobre el pool compartido.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// gpsInsertParams agrupa los datos de una muestra GPS recibida.
type gpsInsertParams struct {
	ViajeID       uuid.UUID
	ConductorID   uuid.UUID
	ClientEventID uuid.UUID
	Punto         geo.Point
	Precision     *float64
	Velocidad     *float64
	Rumbo         *float64
	Bateria       *int
	Offline       bool
	RegistradoAt  time.Time
}

const insertGPSPointSQL = `
INSERT INTO viaje_ubicacion_gps
	(viaje_id, conductor_id, client_event_id, ubicacion, precision_metros,
	 velocidad_kmh, rumbo, nivel_bateria, es_sincronizacion_offline, registrado_at)
VALUES ($1, $2, $3, ST_GeogFromText($4), $5, $6, $7, $8, $9, $10)
ON CONFLICT (client_event_id) DO NOTHING
RETURNING id`

// InsertGPSPoint guarda una muestra GPS. Devuelve true cuando se inserto una
// fila nueva y false cuando el client_event_id ya existia (idempotencia offline).
func (r *Repository) InsertGPSPoint(ctx context.Context, q db.DBTX, p gpsInsertParams) (bool, error) {
	var id int64
	err := q.QueryRow(ctx, insertGPSPointSQL,
		p.ViajeID, p.ConductorID, p.ClientEventID, geo.PointToEWKT(p.Punto),
		p.Precision, p.Velocidad, p.Rumbo, p.Bateria, p.Offline, p.RegistradoAt,
	).Scan(&id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, db.MapPgError(err)
	}
	return true, nil
}

type tripGPSMeta struct {
	ConductorID        uuid.UUID
	Estado             string
	FraccionAvanceRuta float64
	DesvioMaximoKm     float64
	HasRoute           bool
}

const tripGPSMetaSQL = `
SELECT conductor_id,
       estado,
       fraccion_avance_ruta::double precision,
       desvio_maximo_km::double precision,
       (ruta_operativa IS NOT NULL)
FROM viaje
WHERE id = $1`

// TripGPSMeta lee los metadatos minimos del viaje para ingestar GPS sin
// serializar ruta_operativa a texto EWKT.
func (r *Repository) TripGPSMeta(ctx context.Context, q db.DBTX, viajeID uuid.UUID) (*tripGPSMeta, error) {
	var out tripGPSMeta
	err := q.QueryRow(ctx, tripGPSMetaSQL, viajeID).Scan(
		&out.ConductorID,
		&out.Estado,
		&out.FraccionAvanceRuta,
		&out.DesvioMaximoKm,
		&out.HasRoute,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

const projectPointOnTripRouteSQL = `
SELECT ST_LineLocatePoint(v.ruta_operativa::geometry, ST_GeogFromText($2)::geometry)::double precision,
       (ST_Distance(v.ruta_operativa, ST_GeogFromText($2)) / 1000.0)::double precision
FROM viaje v
WHERE v.id = $1 AND v.ruta_operativa IS NOT NULL`

// ProjectPointOnTripRoute proyecta un punto GPS directamente en PostGIS sobre
// viaje.ruta_operativa sin leer la polilinea completa hacia Go.
func (r *Repository) ProjectPointOnTripRoute(ctx context.Context, q db.DBTX, viajeID uuid.UUID, p geo.Point) (geo.Projection, error) {
	var proj geo.Projection
	err := q.QueryRow(ctx, projectPointOnTripRouteSQL, viajeID, geo.PointToEWKT(p)).Scan(
		&proj.Fraction,
		&proj.DetourKm,
	)
	if err != nil {
		return geo.Projection{}, db.MapPgError(err)
	}
	return proj, nil
}

const insertGPSPointsBatchSQL = `
INSERT INTO viaje_ubicacion_gps
	(viaje_id, conductor_id, client_event_id, ubicacion, precision_metros,
	 velocidad_kmh, rumbo, nivel_bateria, es_sincronizacion_offline, registrado_at)
SELECT $1, $2, cid, ST_GeogFromText(wkt), prec, vel, rmb, bat, off, reg
FROM UNNEST(
	$3::uuid[],
	$4::text[],
	$5::double precision[],
	$6::double precision[],
	$7::double precision[],
	$8::int[],
	$9::boolean[],
	$10::timestamptz[]
) AS t(cid, wkt, prec, vel, rmb, bat, off, reg)
ON CONFLICT (client_event_id) DO NOTHING
RETURNING id`

// InsertGPSPointsBatch persiste un lote completo de muestras GPS en una sola
// consulta SQL usando UNNEST y manteniendo idempotencia por client_event_id.
func (r *Repository) InsertGPSPointsBatch(ctx context.Context, q db.DBTX, params []gpsInsertParams) (inserted int, duplicates int, err error) {
	if len(params) == 0 {
		return 0, 0, nil
	}

	viajeID := params[0].ViajeID
	conductorID := params[0].ConductorID

	cids := make([]uuid.UUID, len(params))
	wkts := make([]string, len(params))
	precs := make([]*float64, len(params))
	vels := make([]*float64, len(params))
	rmbs := make([]*float64, len(params))
	bats := make([]*int, len(params))
	offs := make([]bool, len(params))
	regs := make([]time.Time, len(params))

	for i, p := range params {
		cids[i] = p.ClientEventID
		wkts[i] = geo.PointToEWKT(p.Punto)
		precs[i] = p.Precision
		vels[i] = p.Velocidad
		rmbs[i] = p.Rumbo
		bats[i] = p.Bateria
		offs[i] = p.Offline
		regs[i] = p.RegistradoAt
	}

	rows, err := q.Query(ctx, insertGPSPointsBatchSQL,
		viajeID, conductorID,
		cids, wkts, precs, vels, rmbs, bats, offs, regs,
	)
	if err != nil {
		return 0, 0, db.MapPgError(err)
	}
	defer rows.Close()

	for rows.Next() {
		var id int64
		if scanErr := rows.Scan(&id); scanErr != nil {
			return 0, 0, db.MapPgError(scanErr)
		}
		inserted++
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return 0, 0, db.MapPgError(rowsErr)
	}

	duplicates = len(params) - inserted
	return inserted, duplicates, nil
}

const lastLocationSQL = `
SELECT COALESCE(ST_Y(v.ultima_ubicacion::geometry), 0)::double precision,
       COALESCE(ST_X(v.ultima_ubicacion::geometry), 0)::double precision,
       v.fraccion_avance_ruta::double precision,
       COALESCE(
           (SELECT MAX(g.registrado_at) FROM viaje_ubicacion_gps g WHERE g.viaje_id = v.id),
           v.ultima_ubicacion_at,
           v.created_at
       )
FROM viaje v
WHERE v.id = $1`

// LastLocation lee la ultima posicion proyectada sobre la ruta del viaje.
func (r *Repository) LastLocation(ctx context.Context, q db.DBTX, viajeID uuid.UUID) (GpsPointDTO, error) {
	var out GpsPointDTO
	err := q.QueryRow(ctx, lastLocationSQL, viajeID).Scan(
		&out.Lat, &out.Lng, &out.FraccionAvance, &out.RegistradoAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return out, nil
		}
		return out, db.MapPgError(err)
	}
	return out, nil
}

const tripTimestampsSQL = `
SELECT COALESCE(inicio_real_at, salida_programada_at),
       COALESCE(finalizado_at, NOW()),
       estado
FROM viaje
WHERE id = $1`

// TripTimestamps obtiene de solo lectura los hitos de inicio y fin del viaje.
func (r *Repository) TripTimestamps(ctx context.Context, q db.DBTX, viajeID uuid.UUID) (time.Time, time.Time, string, error) {
	var inicio, fin time.Time
	var estado string
	err := q.QueryRow(ctx, tripTimestampsSQL, viajeID).Scan(&inicio, &fin, &estado)
	if err != nil {
		return time.Time{}, time.Time{}, "", db.MapPgError(err)
	}
	return inicio, fin, estado, nil
}

// reservationRow es la proyeccion de solo lectura de una reserva y su viaje.
type reservationRow struct {
	ID                   uuid.UUID
	ViajeID              uuid.UUID
	ViajeConductorID     uuid.UUID
	ViajeEstado          string
	PasajeroID           uuid.UUID
	Estado               string
	AsientosReservados   int
	PrecioTotal          float64
	MonedaCodigo         string
	LlegadaConductorAt   *time.Time
	InicioEsperaAt       *time.Time
	ExtensionHastaAt     *time.Time
	VencimientoEsperaAt  *time.Time
	RecogidoAt           *time.Time
	FraccionRecogida     float64
	FraccionDestino      float64
	DistanciaReservadaKm float64
	PickupLat            float64
	PickupLng            float64
	MetodoPago           string
}

const reservationSelectFrom = `
SELECT r.id, r.viaje_id, v.conductor_id, v.estado, r.pasajero_id, r.estado,
       r.asientos_reservados,
       r.precio_total::double precision, m.codigo,
       r.conductor_llego_recogida_at, r.espera_extendida_hasta_at, r.recogido_at,
       r.fraccion_recogida::double precision, r.fraccion_destino::double precision,
       r.distancia_reservada_km::double precision,
       COALESCE(ST_Y(r.punto_recogida::geometry), 0)::double precision,
       COALESCE(ST_X(r.punto_recogida::geometry), 0)::double precision,
       COALESCE(r.metodo_pago, 'efectivo')
FROM reserva r
JOIN viaje v ON v.id = r.viaje_id
JOIN moneda m ON m.id = r.moneda_id
WHERE `

func scanReservation(row pgx.Row) (*reservationRow, error) {
	var out reservationRow
	err := row.Scan(
		&out.ID, &out.ViajeID, &out.ViajeConductorID, &out.ViajeEstado,
		&out.PasajeroID, &out.Estado, &out.AsientosReservados, &out.PrecioTotal, &out.MonedaCodigo,
		&out.LlegadaConductorAt, &out.ExtensionHastaAt, &out.RecogidoAt,
		&out.FraccionRecogida, &out.FraccionDestino, &out.DistanciaReservadaKm,
		&out.PickupLat, &out.PickupLng, &out.MetodoPago,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

// GetReservation lee una reserva con bloqueo de fila cuando se usa dentro de tx.
func (r *Repository) GetReservation(ctx context.Context, q db.DBTX, reservaID uuid.UUID) (*reservationRow, error) {
	return scanReservation(q.QueryRow(ctx, reservationSelectFrom+`r.id = $1 FOR UPDATE OF r`, reservaID))
}

// ActiveReservationsByTrip devuelve las reservas activas de un viaje.
func (r *Repository) ActiveReservationsByTrip(ctx context.Context, q db.DBTX, viajeID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `
SELECT id
FROM reserva
WHERE viaje_id = $1 AND estado IN ('confirmada', 'en_curso')
ORDER BY created_at`, viajeID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	ids := make([]uuid.UUID, 0)
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, db.MapPgError(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	return ids, nil
}

// ReservationForPassengerInTrip devuelve la reserva activa del pasajero en el viaje.
func (r *Repository) ReservationForPassengerInTrip(ctx context.Context, q db.DBTX, viajeID, pasajeroID uuid.UUID) (*reservationRow, error) {
	return scanReservation(q.QueryRow(ctx, reservationSelectFrom+
		`r.viaje_id = $1 AND r.pasajero_id = $2 AND r.estado IN ('confirmada', 'en_curso') ORDER BY r.created_at DESC LIMIT 1 FOR UPDATE OF r`,
		viajeID, pasajeroID))
}

// PaymentForReservation lee el pago inicial de la reserva (solo lectura).
type paymentRow struct {
	ID             uuid.UUID
	MetodoOriginal string
	MontoTotal     float64
	MontoBilletera float64
	MontoDigital   float64
	MontoEfectivo  float64
	Estado         string
	MonedaCodigo   string
}

func (r *Repository) PaymentForReservation(ctx context.Context, q db.DBTX, reservaID uuid.UUID) (*paymentRow, error) {
	var out paymentRow
	err := q.QueryRow(ctx, `
SELECT p.id, p.metodo_original, p.monto_total::double precision,
       p.monto_billetera::double precision, p.monto_digital::double precision,
       p.monto_efectivo::double precision, p.estado, m.codigo
FROM pago p
JOIN moneda m ON m.id = p.moneda_id
WHERE p.reserva_id = $1 AND p.tipo_concepto = 'reserva_inicial'
ORDER BY CASE WHEN p.estado = 'pagado' THEN 0 ELSE 1 END, p.created_at DESC
LIMIT 1`, reservaID).Scan(
		&out.ID, &out.MetodoOriginal, &out.MontoTotal,
		&out.MontoBilletera, &out.MontoDigital, &out.MontoEfectivo,
		&out.Estado, &out.MonedaCodigo,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

// ConfigNumber lee un parametro numerico de configuracion. El valor JSONB puede
// estar almacenado como numero o como cadena; si falta o es invalido se usa el
// valor de respaldo.
func (r *Repository) ConfigNumber(ctx context.Context, q db.DBTX, clave string, fallback float64) float64 {
	var raw []byte
	if err := q.QueryRow(ctx, `SELECT valor FROM configuracion WHERE clave = $1`, clave).Scan(&raw); err != nil {
		return fallback
	}

	var numero float64
	if err := json.Unmarshal(raw, &numero); err == nil {
		return numero
	}
	var texto string
	if err := json.Unmarshal(raw, &texto); err == nil {
		if numero, err := strconv.ParseFloat(strings.TrimSpace(texto), 64); err == nil {
			return numero
		}
	}
	return fallback
}

// noShowRow representa el registro de espera y no-show de una reserva.
type noShowRow struct {
	ID                  uuid.UUID
	LlegadaConductorAt  *time.Time
	InicioEsperaAt      *time.Time
	ExtensionHastaAt    *time.Time
	VencimientoEsperaAt *time.Time
	MarcadoAt           time.Time
	MarcadoPor          uuid.UUID
	Observaciones       *string
}

const noShowSelectColumns = `
	id, llegada_conductor_at, inicio_espera_at, extension_hasta_at,
	vencimiento_espera_at, marcado_at, marcado_por, observaciones`

func scanNoShow(row pgx.Row) (*noShowRow, error) {
	var out noShowRow
	err := row.Scan(
		&out.ID, &out.LlegadaConductorAt, &out.InicioEsperaAt, &out.ExtensionHastaAt,
		&out.VencimientoEsperaAt, &out.MarcadoAt, &out.MarcadoPor, &out.Observaciones,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

func (r *Repository) GetNoShow(ctx context.Context, q db.DBTX, reservaID uuid.UUID) (*noShowRow, error) {
	return scanNoShow(q.QueryRow(ctx,
		`SELECT `+noShowSelectColumns+` FROM reserva_no_show WHERE reserva_id = $1`, reservaID))
}

// UpsertNoShowArrival registra o actualiza la llegada del conductor y calcula
// el vencimiento de la espera inicial.
func (r *Repository) UpsertNoShowArrival(ctx context.Context, q db.DBTX, reservaID uuid.UUID, llegada, vencimiento time.Time, marcadoPor uuid.UUID) (*noShowRow, error) {
	return scanNoShow(q.QueryRow(ctx, `
INSERT INTO reserva_no_show
	(reserva_id, llegada_conductor_at, inicio_espera_at, vencimiento_espera_at, marcado_por)
VALUES ($1, $2, $2, $3, $4)
ON CONFLICT (reserva_id) DO UPDATE SET
	llegada_conductor_at = EXCLUDED.llegada_conductor_at,
	inicio_espera_at = EXCLUDED.inicio_espera_at,
	extension_hasta_at = NULL,
	vencimiento_espera_at = EXCLUDED.vencimiento_espera_at,
	marcado_por = EXCLUDED.marcado_por,
	observaciones = NULL
RETURNING `+noShowSelectColumns, reservaID, llegada, vencimiento, marcadoPor))
}

// ExtendNoShowWait amplia el vencimiento de la espera por acuerdo con el pasajero.
func (r *Repository) ExtendNoShowWait(ctx context.Context, q db.DBTX, reservaID uuid.UUID, hasta time.Time) (*noShowRow, error) {
	return scanNoShow(q.QueryRow(ctx, `
UPDATE reserva_no_show
SET extension_hasta_at = $2, vencimiento_espera_at = $2
WHERE reserva_id = $1
RETURNING `+noShowSelectColumns, reservaID, hasta))
}

// MarkNoShow marca el no-show solo si el plazo de espera ya vencio.
func (r *Repository) MarkNoShow(ctx context.Context, q db.DBTX, reservaID uuid.UUID, marcadoPor uuid.UUID, observaciones string) (time.Time, error) {
	var marcadoAt time.Time
	err := q.QueryRow(ctx, `
UPDATE reserva_no_show
SET marcado_at = NOW(), marcado_por = $2, observaciones = $3
WHERE reserva_id = $1 AND vencimiento_espera_at <= NOW()
RETURNING marcado_at`, reservaID, marcadoPor, observaciones).Scan(&marcadoAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return time.Time{}, nil
		}
		return time.Time{}, db.MapPgError(err)
	}
	return marcadoAt, nil
}

// InsertHistorialNoShow registra el historial del pasajero sin duplicarlo.
func (r *Repository) InsertHistorialNoShow(ctx context.Context, q db.DBTX, reservaID, noShowID, usuarioID uuid.UUID) error {
	_, err := q.Exec(ctx, `
INSERT INTO historial_no_show (reserva_id, reserva_no_show_id, usuario_id)
VALUES ($1, $2, $3)
ON CONFLICT (reserva_id) DO NOTHING`, reservaID, noShowID, usuarioID)
	return db.MapPgError(err)
}

// DistanceToPickupKm calcula con PostGIS la distancia entre la ultima ubicacion
// del conductor y el punto de recogida de la reserva.
func (r *Repository) DistanceToPickupKm(ctx context.Context, q db.DBTX, viajeID, reservaID uuid.UUID) (float64, bool, error) {
	var distancia float64
	var tieneUbicacion bool
	err := q.QueryRow(ctx, `
SELECT COALESCE(ST_Distance(v.ultima_ubicacion, r.punto_recogida) / 1000.0, 0)::double precision,
       (v.ultima_ubicacion IS NOT NULL) AS tiene_ubicacion
FROM viaje v
JOIN reserva r ON r.viaje_id = v.id
WHERE v.id = $1 AND r.id = $2`, viajeID, reservaID).Scan(&distancia, &tieneUbicacion)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, false, nil
		}
		return 0, false, db.MapPgError(err)
	}
	return distancia, tieneUbicacion, nil
}

// cancelacionParams agrupa los datos de la cancelacion individual.
type cancelacionParams struct {
	ReservaID   uuid.UUID
	ActorID     uuid.UUID
	ActorTipo   string
	Motivo      string
	Descripcion string
	DistanciaKm float64
	Porcentaje  float64
	Importe     float64
}

func (r *Repository) InsertCancelacion(ctx context.Context, q db.DBTX, p cancelacionParams) (uuid.UUID, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, `
INSERT INTO reserva_cancelacion
	(reserva_id, actor_id, actor_tipo, motivo, descripcion,
	 distancia_conductor_km, porcentaje_reembolso, importe_reembolso)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id`,
		p.ReservaID, p.ActorID, p.ActorTipo, p.Motivo, p.Descripcion,
		p.DistanciaKm, p.Porcentaje, p.Importe,
	).Scan(&id)
	if err != nil {
		return uuid.Nil, db.MapPgError(err)
	}
	return id, nil
}

// trackingLinkParams agrupa los datos del enlace de seguimiento.
type trackingLinkParams struct {
	ViajeID     uuid.UUID
	ReservaID   *uuid.UUID
	CreadoPor   uuid.UUID
	TokenHash   string
	TipoCreador string
	ExpiraAt    time.Time
}

func (r *Repository) InsertTrackingLink(ctx context.Context, q db.DBTX, p trackingLinkParams) (uuid.UUID, time.Time, error) {
	var id uuid.UUID
	var expiraAt time.Time
	err := q.QueryRow(ctx, `
INSERT INTO enlace_seguimiento
	(viaje_id, reserva_id, creado_por, token_hash, tipo_creador, expira_at)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, expira_at`,
		p.ViajeID, p.ReservaID, p.CreadoPor, p.TokenHash, p.TipoCreador, p.ExpiraAt,
	).Scan(&id, &expiraAt)
	if err != nil {
		return uuid.Nil, time.Time{}, db.MapPgError(err)
	}
	return id, expiraAt, nil
}

// trackingRow es el resultado de revocar un enlace.
type trackingRow struct {
	ID         uuid.UUID
	ViajeID    uuid.UUID
	ExpiraAt   time.Time
	Activo     bool
	RevocadoAt *time.Time
}

// RevokeTrackingLink revoca solo los enlaces creados por el usuario autenticado.
func (r *Repository) RevokeTrackingLink(ctx context.Context, q db.DBTX, linkID, userID uuid.UUID) (*trackingRow, error) {
	var out trackingRow
	err := q.QueryRow(ctx, `
UPDATE enlace_seguimiento
SET activo = FALSE, revocado_at = NOW()
WHERE id = $1 AND creado_por = $2 AND activo = TRUE
RETURNING id, viaje_id, expira_at, activo, revocado_at`, linkID, userID).Scan(
		&out.ID, &out.ViajeID, &out.ExpiraAt, &out.Activo, &out.RevocadoAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

// publicTrackingRow es la proyeccion publica del viaje asociado a un enlace.
type publicTrackingRow struct {
	ViajeID        uuid.UUID
	Codigo         string
	Estado         string
	Lat            float64
	Lng            float64
	FraccionAvance float64
	GPSConfiable   bool
	ActualizadoAt  time.Time
	Activo         bool
}

// GetPublicTracking resuelve un hash de token vigente y no revocado.
func (r *Repository) GetPublicTracking(ctx context.Context, q db.DBTX, tokenHash string) (*publicTrackingRow, error) {
	var out publicTrackingRow
	err := q.QueryRow(ctx, `
SELECT v.id, v.codigo, v.estado,
       COALESCE(ST_Y(v.ultima_ubicacion::geometry), 0)::double precision,
       COALESCE(ST_X(v.ultima_ubicacion::geometry), 0)::double precision,
       v.fraccion_avance_ruta::double precision,
       v.gps_confiable,
       COALESCE(
           (SELECT MAX(g.registrado_at) FROM viaje_ubicacion_gps g WHERE g.viaje_id = v.id),
           v.ultima_ubicacion_at,
           v.created_at
       ),
       e.activo
FROM enlace_seguimiento e
JOIN viaje v ON v.id = e.viaje_id
WHERE e.token_hash = $1 AND e.activo = TRUE AND e.expira_at > NOW()`, tokenHash).Scan(
		&out.ViajeID, &out.Codigo, &out.Estado, &out.Lat, &out.Lng,
		&out.FraccionAvance, &out.GPSConfiable, &out.ActualizadoAt, &out.Activo,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

// calificacionParams agrupa los datos de una calificacion.
type calificacionParams struct {
	ReservaID     uuid.UUID
	EvaluadorID   uuid.UUID
	EvaluadoID    uuid.UUID
	RolEvaluado   string
	Puntuacion    int
	Etiquetas     []byte
	Comentario    string
	EsAnonima     bool
	PropinaMonto  float64
	PropinaPagoID *uuid.UUID
	Publicada     bool
	PublicarAt    *time.Time
}

func (r *Repository) InsertCalificacion(ctx context.Context, q db.DBTX, p calificacionParams) (uuid.UUID, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, `
INSERT INTO calificacion
	(reserva_id, evaluador_id, evaluado_id, rol_evaluado, puntuacion, etiquetas,
	 comentario, es_anonima, propina_monto, propina_pago_id, publicada, publicar_at)
VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9, $10, $11, $12)
RETURNING id`,
		p.ReservaID, p.EvaluadorID, p.EvaluadoID, p.RolEvaluado, p.Puntuacion,
		string(p.Etiquetas), p.Comentario, p.EsAnonima, p.PropinaMonto,
		p.PropinaPagoID, p.Publicada, p.PublicarAt,
	).Scan(&id)
	if err != nil {
		return uuid.Nil, db.MapPgError(err)
	}
	return id, nil
}

// CounterpartRated indica si la contraparte ya emitio su calificacion.
func (r *Repository) CounterpartRated(ctx context.Context, q db.DBTX, reservaID, evaluadorID uuid.UUID) (bool, error) {
	var existe bool
	err := q.QueryRow(ctx, `
SELECT EXISTS (
	SELECT 1 FROM calificacion
	WHERE reserva_id = $1 AND evaluador_id <> $2
)`, reservaID, evaluadorID).Scan(&existe)
	if err != nil {
		return false, db.MapPgError(err)
	}
	return existe, nil
}

// ratingTarget identifica al usuario cuyas estadisticas deben recalcularse.
type ratingTarget struct {
	EvaluadoID  uuid.UUID
	RolEvaluado string
}

// PublishCounterpartRating publica de inmediato la calificacion anterior cuando
// la contraparte acaba de calificar, cumpliendo la regla de publicacion ciega.
// Devuelve los objetivos recien publicados para recalcular sus promedios.
func (r *Repository) PublishCounterpartRating(ctx context.Context, q db.DBTX, reservaID, evaluadorID uuid.UUID) ([]ratingTarget, error) {
	rows, err := q.Query(ctx, `
UPDATE calificacion
SET publicada = TRUE, publicar_at = NULL
WHERE reserva_id = $1 AND evaluador_id <> $2 AND publicada = FALSE
RETURNING evaluado_id, rol_evaluado`, reservaID, evaluadorID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	targets := make([]ratingTarget, 0)
	for rows.Next() {
		var target ratingTarget
		if err := rows.Scan(&target.EvaluadoID, &target.RolEvaluado); err != nil {
			return nil, db.MapPgError(err)
		}
		targets = append(targets, target)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	return targets, nil
}

// formatErr evita propagar errores de SQL sin contexto en los mensajes del modulo.
func formatErr(operacion string, err error) error {
	return fmt.Errorf("active_trip_gps: %s: %w", operacion, err)
}
