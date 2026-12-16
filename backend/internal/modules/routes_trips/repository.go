package routestrips

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
)

// Repository concentra el SQL del Modulo 2. Solo escribe en sus tablas propias:
// ruta, ruta_punto, viaje, viaje_parada y viaje_segmento.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository construye el repositorio del modulo sobre el pool compartido.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// insertRouteParams agrupa los datos de la ruta base a persistir.
type insertRouteParams struct {
	Nombre        string
	Descripcion   *string
	OrigenNombre  string
	DestinoNombre string
	GeoJSON       []byte
	DistanciaKm   float64
	CreadoPor     uuid.UUID
}

// routeRow es la fila de ruta recien insertada.
type routeRow struct {
	ID        uuid.UUID
	CreatedAt time.Time
}

// insertRouteSQL convierte el GeoJSON de OSRM en GEOGRAPHY(LINESTRING, 4326).
//
// Nota: PostGIS no expone ST_GeogFromGeoJSON (como indica por error
// contexto_OR/05_INTEGRACIONES_MOCK_Y_PRODUCCION.md); la funcion disponible es
// ST_GeomFromGeoJSON, cuyo resultado se fuerza a SRID 4326 y se convierte a
// geography para que coincida con el tipo de la columna.
const insertRouteSQL = `
INSERT INTO ruta (nombre, descripcion, origen_nombre, destino_nombre, geometria, distancia_km, creado_por)
VALUES ($1, $2, $3, $4, ST_SetSRID(ST_GeomFromGeoJSON($5::text), 4326)::geography, $6, $7)
RETURNING id, created_at;`

// InsertRoute guarda la ruta base con la polilinea devuelta por OSRM.
func (r *Repository) InsertRoute(ctx context.Context, tx pgx.Tx, p insertRouteParams) (*routeRow, error) {
	var out routeRow
	err := tx.QueryRow(ctx, insertRouteSQL,
		p.Nombre, p.Descripcion, p.OrigenNombre, p.DestinoNombre,
		string(p.GeoJSON), p.DistanciaKm, p.CreadoPor,
	).Scan(&out.ID, &out.CreatedAt)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

// insertRoutePointParams agrupa un punto de la ruta a persistir.
type insertRoutePointParams struct {
	RutaID uuid.UUID
	Orden  int
	Nombre *string
	Lat    float64
	Lng    float64
	Tipo   string
}

// routePointRow es un punto con su posicion ya calculada por PostGIS.
type routePointRow struct {
	ID                   uuid.UUID
	Orden                int
	Tipo                 string
	FraccionRuta         float64
	DistanciaAcumuladaKm float64
}

// insertRoutePointSQL delega en PostGIS el calculo de la fraccion y la distancia
// acumulada. Importante: en ST_MakePoint va primero la longitud y luego la latitud,
// y la columna GEOGRAPHY se convierte a geometry para poder localizar el punto.
const insertRoutePointSQL = `
INSERT INTO ruta_punto (ruta_id, orden, nombre, ubicacion, tipo, fraccion_ruta, distancia_acumulada_km)
SELECT
    r.id,
    $2,
    $3,
    ST_SetSRID(ST_MakePoint($4::double precision, $5::double precision), 4326)::geography,
    $6,
    ST_LineLocatePoint(
        r.geometria::geometry,
        ST_SetSRID(ST_MakePoint($4::double precision, $5::double precision), 4326)
    ),
    ST_Length(
        ST_LineSubstring(
            r.geometria::geometry,
            0,
            ST_LineLocatePoint(
                r.geometria::geometry,
                ST_SetSRID(ST_MakePoint($4::double precision, $5::double precision), 4326)
            )
        )::geography
    ) / 1000.0
FROM ruta r
WHERE r.id = $1
RETURNING id, orden, tipo, fraccion_ruta, distancia_acumulada_km;`

// InsertRoutePoint guarda un punto de la ruta y devuelve su fraccion calculada.
func (r *Repository) InsertRoutePoint(ctx context.Context, tx pgx.Tx, p insertRoutePointParams) (*routePointRow, error) {
	var out routePointRow
	err := tx.QueryRow(ctx, insertRoutePointSQL,
		p.RutaID, p.Orden, p.Nombre, p.Lng, p.Lat, p.Tipo,
	).Scan(&out.ID, &out.Orden, &out.Tipo, &out.FraccionRuta, &out.DistanciaAcumuladaKm)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

// configFloat lee un parametro numerico de la tabla configuracion.
// configuracion es un catalogo transversal: solo se consulta, nunca se escribe.
const selectConfigFloatSQL = `SELECT (valor #>> '{}')::numeric FROM configuracion WHERE clave = $1;`

// ConfigFloat devuelve un valor numerico de configuracion, o fallback si no existe.
func (r *Repository) ConfigFloat(ctx context.Context, clave string, fallback float64) float64 {
	var valor float64
	if err := r.pool.QueryRow(ctx, selectConfigFloatSQL, clave).Scan(&valor); err != nil {
		return fallback
	}
	return valor
}

// selectRouteDistanceSQL devuelve la distancia de una ruta activa que pertenece al conductor.
const selectRouteDistanceSQL = `
SELECT COALESCE(distancia_km, 0) FROM ruta WHERE id = $1 AND creado_por = $2 AND activa = TRUE;`

// RouteDistanceKm devuelve la distancia de la ruta propia para derivar las tarifas.
func (r *Repository) RouteDistanceKm(ctx context.Context, rutaID, conductorID uuid.UUID) (float64, error) {
	var distancia float64
	if err := r.pool.QueryRow(ctx, selectRouteDistanceSQL, rutaID, conductorID).Scan(&distancia); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
		return 0, db.MapPgError(err)
	}
	return distancia, nil
}

// insertTripParams agrupa los datos del viaje a publicar.
type insertTripParams struct {
	ConductorID           uuid.UUID
	VehiculoID            uuid.UUID
	RutaID                uuid.UUID
	SalidaProgramadaAt    time.Time
	CapacidadTotal        int
	TipoTarifa            string
	PrecioAsientoCompleto *float64
	TarifaKm              float64
	EquipajePermitido     *string
	ReglasAbordo          []byte
	DesvioMaximoKm        float64
	AceptaReservas        bool
	AceptacionAutomatica  bool
	Observaciones         *string
	EstadoInicial         string
	InicioReal            bool
	UbicacionInicial      *geo.Point
}

// tripRow es la fila de viaje recien publicada.
type tripRow struct {
	ID                   uuid.UUID
	Codigo               string
	Estado               string
	DistanciaOperativaKm float64
	SalidaProgramadaAt   time.Time
	InicioRealAt         *time.Time
	CreatedAt            time.Time
}

// insertTripSQL publica el viaje copiando la geometria y la distancia de la ruta
// base en ruta_operativa y distancia_operativa_km.
//
// Ese copiado es obligatorio: la busqueda espacial del modulo search_bookings
// filtra con ST_DWithin(ruta_operativa, ...), de modo que un viaje con
// ruta_operativa nula no aparece en ninguna busqueda.
//
// El codigo del viaje lo genera la propia base (fn_generar_codigo), mientras que
// el estado inicial ('publicado' o 'en_curso'), inicio_real_at y ultima_ubicacion
// permiten publicar viajes programados o iniciados de inmediato.
const insertTripSQL = `
INSERT INTO viaje (
    conductor_id, vehiculo_id, ruta_id, moneda_id, salida_programada_at,
    capacidad_total, tipo_tarifa, precio_asiento_completo, tarifa_km,
    equipaje_permitido, reglas_abordo, desvio_maximo_km,
    acepta_reservas, aceptacion_automatica, observaciones,
    estado, inicio_real_at, ultima_ubicacion, ultima_ubicacion_at,
    ruta_operativa, distancia_operativa_km
)
SELECT
    $1, $2, r.id,
    (SELECT m.id FROM moneda m WHERE m.codigo = 'PEN'),
    $4, $5, $6, $7, $8, $9, $10::jsonb, $11, $12, $13, $14,
    $15,
    CASE WHEN $16 THEN NOW() ELSE NULL END,
    CASE
        WHEN $17::text IS NOT NULL THEN ST_GeogFromText($17::text)
        WHEN $16 THEN ST_StartPoint(r.geometria::geometry)::geography
        ELSE NULL
    END,
    CASE
        WHEN $17::text IS NOT NULL OR $16 THEN NOW()
        ELSE NULL
    END,
    r.geometria, r.distancia_km
FROM ruta r
WHERE r.id = $3 AND r.creado_por = $1 AND r.activa = TRUE
RETURNING id, codigo, estado, COALESCE(distancia_operativa_km, 0), salida_programada_at, inicio_real_at, created_at;`

// InsertTrip publica el viaje. Los errores de los triggers trg_validar_viaje y
// del indice uq_conductor_viaje_activo se traducen con db.MapPgError.
func (r *Repository) InsertTrip(ctx context.Context, tx pgx.Tx, p insertTripParams) (*tripRow, error) {
	estado := p.EstadoInicial
	if estado != "en_curso" {
		estado = "publicado"
	}
	var ubicacionEWKT *string
	if p.UbicacionInicial != nil {
		ewkt := geo.PointToEWKT(*p.UbicacionInicial)
		ubicacionEWKT = &ewkt
	}

	var out tripRow
	err := tx.QueryRow(ctx, insertTripSQL,
		p.ConductorID, p.VehiculoID, p.RutaID, p.SalidaProgramadaAt,
		p.CapacidadTotal, p.TipoTarifa, p.PrecioAsientoCompleto, p.TarifaKm,
		p.EquipajePermitido, string(p.ReglasAbordo), p.DesvioMaximoKm,
		p.AceptaReservas, p.AceptacionAutomatica, p.Observaciones,
		estado, p.InicioReal, ubicacionEWKT,
	).Scan(&out.ID, &out.Codigo, &out.Estado, &out.DistanciaOperativaKm, &out.SalidaProgramadaAt, &out.InicioRealAt, &out.CreatedAt)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

// RouteRequestDesiredDeparture consulta la salida deseada de una solicitud de ruta dentro de la transaccion.
func (r *Repository) RouteRequestDesiredDeparture(ctx context.Context, tx pgx.Tx, solicitudRutaID uuid.UUID) (*time.Time, error) {
	var salidaDeseada *time.Time
	if err := tx.QueryRow(ctx, `SELECT salida_deseada_at FROM solicitud_ruta WHERE id = $1`, solicitudRutaID).Scan(&salidaDeseada); err != nil {
		return nil, db.MapPgError(err)
	}
	return salidaDeseada, nil
}

// copyRouteStopsSQL traslada los puntos de la ruta base a las paradas operativas
// del viaje, traduciendo el tipo al CHECK de viaje_parada.
const copyRouteStopsSQL = `
INSERT INTO viaje_parada (viaje_id, orden, tipo, nombre, ubicacion, fraccion_ruta, distancia_acumulada_km)
SELECT
    $1,
    rp.orden,
    CASE rp.tipo
        WHEN 'origen'  THEN 'origen'
        WHEN 'destino' THEN 'destino'
        ELSE 'parada_base'
    END,
    rp.nombre,
    rp.ubicacion,
    COALESCE(rp.fraccion_ruta, 0),
    COALESCE(rp.distancia_acumulada_km, 0)
FROM ruta_punto rp
WHERE rp.ruta_id = $2
ORDER BY rp.orden;`

// CopyRouteStops crea las paradas base del viaje a partir de la ruta.
func (r *Repository) CopyRouteStops(ctx context.Context, tx pgx.Tx, viajeID, rutaID uuid.UUID) (int, error) {
	tag, err := tx.Exec(ctx, copyRouteStopsSQL, viajeID, rutaID)
	if err != nil {
		return 0, db.MapPgError(err)
	}
	return int(tag.RowsAffected()), nil
}

// insertInitialSegmentSQL crea el segmento que cubre la ruta completa
// (fraccion 0 a 1) con la capacidad total del viaje.
//
// Sin este segmento, search_bookings no tiene contra que calcular la ocupacion
// por tramos. El origen y el destino se toman de los extremos de la polilinea.
const insertInitialSegmentSQL = `
INSERT INTO viaje_segmento (viaje_id, orden, origen, destino, fraccion_inicio, fraccion_fin,
                            distancia_km, capacidad, precio_por_asiento)
SELECT
    v.id,
    0,
    ST_StartPoint(v.ruta_operativa::geometry)::geography,
    ST_EndPoint(v.ruta_operativa::geometry)::geography,
    0,
    1,
    GREATEST(COALESCE(v.distancia_operativa_km, 0), 0.001),
    v.capacidad_total,
    $2
FROM viaje v
WHERE v.id = $1
RETURNING id;`

// InsertInitialSegment crea el segmento inicial del viaje.
func (r *Repository) InsertInitialSegment(ctx context.Context, tx pgx.Tx, viajeID uuid.UUID, precioPorAsiento float64) (uuid.UUID, error) {
	var id uuid.UUID
	if err := tx.QueryRow(ctx, insertInitialSegmentSQL, viajeID, precioPorAsiento).Scan(&id); err != nil {
		return uuid.Nil, db.MapPgError(err)
	}
	return id, nil
}

// driverTripRow es un viaje en el listado del conductor.
type driverTripRow struct {
	ID                    uuid.UUID
	Codigo                string
	Estado                string
	RutaID                uuid.UUID
	RutaNombre            string
	OrigenNombre          string
	DestinoNombre         string
	SalidaProgramadaAt    time.Time
	InicioRealAt          *time.Time
	CapacidadTotal        int
	AsientosOcupados      int
	TipoTarifa            string
	PrecioAsiento         *float64
	TarifaKm              float64
	DistanciaOperativaKm  float64
	AceptaReservas        bool
	AceptacionAutomatica  bool
	GPSConfiable          bool
	SolicitudesPendientes int
	ConductorLat          *float64
	ConductorLng          *float64
	OrigenLat             *float64
	OrigenLng             *float64
	DestinoLat            *float64
	DestinoLng            *float64
	CreatedAt             time.Time
}

// listDriverTripsSQL arma el listado del conductor. Los conteos de reserva y
// solicitud_reserva son SELECT de solo lectura sobre tablas de search_bookings,
// lo cual esta permitido por la regla anti-conflictos.
const listDriverTripsSQL = `
SELECT v.id, v.codigo, v.estado, v.ruta_id, r.nombre, r.origen_nombre, r.destino_nombre,
       v.salida_programada_at, v.inicio_real_at, v.capacidad_total,
       COALESCE((
           SELECT SUM(res.asientos_reservados)::int FROM reserva res
           WHERE res.viaje_id = v.id AND res.estado IN ('confirmada', 'en_curso')
       ), 0),
       v.tipo_tarifa, v.precio_asiento_completo, v.tarifa_km,
       COALESCE(v.distancia_operativa_km, 0),
       v.acepta_reservas, v.aceptacion_automatica, v.gps_confiable,
       COALESCE((
           SELECT COUNT(*)::int FROM solicitud_reserva s
           WHERE s.viaje_id = v.id AND s.estado = 'pendiente' AND s.expira_at > NOW()
       ), 0),
       ST_Y(v.ultima_ubicacion::geometry)::double precision,
       ST_X(v.ultima_ubicacion::geometry)::double precision,
       ST_Y(ST_StartPoint(COALESCE(v.ruta_operativa, r.geometria)::geometry))::double precision,
       ST_X(ST_StartPoint(COALESCE(v.ruta_operativa, r.geometria)::geometry))::double precision,
       ST_Y(ST_EndPoint(COALESCE(v.ruta_operativa, r.geometria)::geometry))::double precision,
       ST_X(ST_EndPoint(COALESCE(v.ruta_operativa, r.geometria)::geometry))::double precision,
       v.created_at
FROM viaje v
JOIN ruta r ON r.id = v.ruta_id
WHERE v.conductor_id = $1
  AND ($2::text IS NULL OR v.estado = $2::text)
ORDER BY v.salida_programada_at DESC
LIMIT $3 OFFSET $4;`

const countDriverTripsSQL = `
SELECT COUNT(*)::int FROM viaje
WHERE conductor_id = $1 AND ($2::text IS NULL OR estado = $2::text);`

// ListDriverTrips devuelve los viajes del conductor, filtrados por estado.
func (r *Repository) ListDriverTrips(ctx context.Context, conductorID uuid.UUID, estado *string, limit, offset int) ([]driverTripRow, error) {
	rows, err := r.pool.Query(ctx, listDriverTripsSQL, conductorID, estado, limit, offset)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	out := make([]driverTripRow, 0, limit)
	for rows.Next() {
		var row driverTripRow
		if err := rows.Scan(
			&row.ID, &row.Codigo, &row.Estado, &row.RutaID, &row.RutaNombre,
			&row.OrigenNombre, &row.DestinoNombre, &row.SalidaProgramadaAt, &row.InicioRealAt,
			&row.CapacidadTotal, &row.AsientosOcupados, &row.TipoTarifa,
			&row.PrecioAsiento, &row.TarifaKm, &row.DistanciaOperativaKm,
			&row.AceptaReservas, &row.AceptacionAutomatica, &row.GPSConfiable,
			&row.SolicitudesPendientes,
			&row.ConductorLat, &row.ConductorLng,
			&row.OrigenLat, &row.OrigenLng,
			&row.DestinoLat, &row.DestinoLng,
			&row.CreatedAt,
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

// CountDriverTrips cuenta los viajes del conductor para la paginacion.
func (r *Repository) CountDriverTrips(ctx context.Context, conductorID uuid.UUID, estado *string) (int, error) {
	var total int
	if err := r.pool.QueryRow(ctx, countDriverTripsSQL, conductorID, estado).Scan(&total); err != nil {
		return 0, db.MapPgError(err)
	}
	return total, nil
}

// toggleAcceptingSQL cambia las banderas de aceptacion sin tocar las reservas
// ya confirmadas. Solo aplica a viajes propios en estado publicado o en_curso.
const toggleAcceptingSQL = `
UPDATE viaje
SET acepta_reservas       = COALESCE($3, acepta_reservas),
    aceptacion_automatica = COALESCE($4, aceptacion_automatica)
WHERE id = $1
  AND conductor_id = $2
  AND estado IN ('publicado', 'en_curso')
RETURNING id, codigo, estado, acepta_reservas, aceptacion_automatica;`

// toggleAcceptingRow es el estado del viaje tras el cambio.
type toggleAcceptingRow struct {
	ID                   uuid.UUID
	Codigo               string
	Estado               string
	AceptaReservas       bool
	AceptacionAutomatica bool
}

// ToggleAccepting activa o pausa la recepcion de reservas del viaje.
func (r *Repository) ToggleAccepting(ctx context.Context, viajeID, conductorID uuid.UUID, acepta, automatica *bool) (*toggleAcceptingRow, error) {
	var out toggleAcceptingRow
	err := r.pool.QueryRow(ctx, toggleAcceptingSQL, viajeID, conductorID, acepta, automatica).
		Scan(&out.ID, &out.Codigo, &out.Estado, &out.AceptaReservas, &out.AceptacionAutomatica)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

// pendingRequestRow es una solicitud pendiente de respuesta del conductor.
type pendingRequestRow struct {
	ID                  uuid.UUID
	PasajeroID          uuid.UUID
	PasajeroNombre      string
	AsientosSolicitados int
	MetodoPago          string
	NombreRecogida      *string
	NombreDestino       *string
	IntentosConsumidos  int
	ExpiraAt            *time.Time
	SegundosRestantes   int
	CreatedAt           time.Time
}

// listPendingRequestsSQL devuelve las solicitudes vigentes de un viaje propio.
//
// segundos_restantes se calcula en el servidor para que la cuenta regresiva de
// 60 segundos de la app no dependa del reloj del telefono.
const listPendingRequestsSQL = `
SELECT s.id, s.pasajero_id, concat_ws(' ', u.nombres, u.apellidos),
       s.asientos_solicitados, COALESCE(s.metodo_pago, 'efectivo'),
       s.nombre_recogida, s.nombre_destino,
       s.intentos_consumidos, s.expira_at,
       GREATEST(COALESCE(EXTRACT(EPOCH FROM (s.expira_at - NOW()))::int, 0), 0),
       s.created_at
FROM solicitud_reserva s
JOIN usuario u ON u.id = s.pasajero_id
WHERE s.viaje_id = $1
  AND EXISTS (SELECT 1 FROM viaje v WHERE v.id = s.viaje_id AND v.conductor_id = $2)
  AND s.estado = 'pendiente'
  AND s.expira_at > NOW()
ORDER BY s.created_at;`

// ListPendingRequests lista las solicitudes pendientes de un viaje del conductor.
func (r *Repository) ListPendingRequests(ctx context.Context, viajeID, conductorID uuid.UUID) ([]pendingRequestRow, error) {
	rows, err := r.pool.Query(ctx, listPendingRequestsSQL, viajeID, conductorID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	out := make([]pendingRequestRow, 0, 4)
	for rows.Next() {
		var row pendingRequestRow
		if err := rows.Scan(
			&row.ID, &row.PasajeroID, &row.PasajeroNombre, &row.AsientosSolicitados, &row.MetodoPago,
			&row.NombreRecogida, &row.NombreDestino, &row.IntentosConsumidos,
			&row.ExpiraAt, &row.SegundosRestantes, &row.CreatedAt,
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

// TripBelongsToDriver indica si el viaje existe y pertenece al conductor.
func (r *Repository) TripBelongsToDriver(ctx context.Context, viajeID, conductorID uuid.UUID) (bool, error) {
	var existe bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM viaje WHERE id = $1 AND conductor_id = $2)`,
		viajeID, conductorID).Scan(&existe)
	if err != nil {
		return false, db.MapPgError(err)
	}
	return existe, nil
}

// cancelTripRow es el viaje tras cancelarlo.
type cancelTripRow struct {
	ID          uuid.UUID
	Codigo      string
	Estado      string
	CanceladoAt time.Time
}

// cancelTripSQL cancela un viaje propio que aun no haya terminado.
const cancelTripSQL = `
UPDATE viaje
SET estado              = 'cancelado',
    cancelado_at        = NOW(),
    cancelado_por       = $2,
    motivo_cancelacion  = $3,
    acepta_reservas     = FALSE
WHERE id = $1
  AND conductor_id = $2
  AND estado IN ('publicado', 'en_curso')
RETURNING id, codigo, estado, cancelado_at;`

// CancelTrip marca el viaje como cancelado y deja de aceptar reservas.
func (r *Repository) CancelTrip(ctx context.Context, tx pgx.Tx, viajeID, conductorID uuid.UUID, motivo string) (*cancelTripRow, error) {
	var out cancelTripRow
	err := tx.QueryRow(ctx, cancelTripSQL, viajeID, conductorID, motivo).
		Scan(&out.ID, &out.Codigo, &out.Estado, &out.CanceladoAt)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// routeListRow es una ruta en el listado del conductor.
type routeListRow struct {
	ID            uuid.UUID
	Nombre        string
	Descripcion   *string
	OrigenNombre  string
	DestinoNombre string
	DistanciaKm   float64
	Activa        bool
	TotalPuntos   int
	CreatedAt     time.Time
}

const listRoutesByCreatorSQL = `
SELECT r.id, r.nombre, r.descripcion, r.origen_nombre, r.destino_nombre,
       COALESCE(r.distancia_km, 0), r.activa,
       (SELECT COUNT(*) FROM ruta_punto rp WHERE rp.ruta_id = r.id)::int,
       r.created_at
FROM ruta r
WHERE r.creado_por = $1 AND r.activa = TRUE
ORDER BY r.created_at DESC
LIMIT $2 OFFSET $3;`

const countRoutesByCreatorSQL = `
SELECT COUNT(*)::int FROM ruta WHERE creado_por = $1 AND activa = TRUE;`

// ListRoutesByCreator devuelve las rutas activas creadas por un conductor.
func (r *Repository) ListRoutesByCreator(ctx context.Context, creatorID uuid.UUID, limit, offset int) ([]routeListRow, error) {
	rows, err := r.pool.Query(ctx, listRoutesByCreatorSQL, creatorID, limit, offset)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	out := make([]routeListRow, 0, limit)
	for rows.Next() {
		var row routeListRow
		if err := rows.Scan(
			&row.ID, &row.Nombre, &row.Descripcion, &row.OrigenNombre, &row.DestinoNombre,
			&row.DistanciaKm, &row.Activa, &row.TotalPuntos, &row.CreatedAt,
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

// CountRoutesByCreator cuenta las rutas activas de un conductor para la paginacion.
func (r *Repository) CountRoutesByCreator(ctx context.Context, creatorID uuid.UUID) (int, error) {
	var total int
	if err := r.pool.QueryRow(ctx, countRoutesByCreatorSQL, creatorID).Scan(&total); err != nil {
		return 0, db.MapPgError(err)
	}
	return total, nil
}

// requestProjection trae la solicitud con sus puntos ya proyectados sobre la
// ruta operativa del viaje, mas los datos de tarifa necesarios para cotizar.
type requestProjection struct {
	SolicitudID              uuid.UUID
	ViajeID                  uuid.UUID
	PasajeroID               uuid.UUID
	MonedaID                 uuid.UUID
	Estado                   string
	Expirada                 bool
	AsientosSolicitados      int
	NombreRecogida           *string
	NombreDestino            *string
	AceptaReservas           bool
	FraccionAvanceRuta       float64
	DesvioMaximoKm           float64
	TipoTarifa               string
	PrecioAsientoCompleto    float64
	TarifaKm                 float64
	FraccionRecogida         float64
	FraccionDestino          float64
	DesvioRecogidaKm         float64
	DesvioDestinoKm          float64
	DistanciaHastaRecogidaKm float64
}

// lockAndProjectRequestSQL bloquea la fila del viaje con FOR UPDATE para
// serializar aceptaciones simultaneas y, en la misma consulta, proyecta los
// puntos de la solicitud sobre la ruta operativa.
//
// Notas de PostGIS: la columna es GEOGRAPHY, por lo que se convierte a geometry
// para ST_LineLocatePoint, y ST_Distance sobre geography devuelve metros.
const lockAndProjectRequestSQL = `
SELECT
    s.id, v.id, s.pasajero_id, v.moneda_id, s.estado,
    (s.expira_at IS NULL OR s.expira_at <= NOW()),
    s.asientos_solicitados, s.nombre_recogida, s.nombre_destino,
    v.acepta_reservas, v.fraccion_avance_ruta, v.desvio_maximo_km,
    v.tipo_tarifa, COALESCE(v.precio_asiento_completo, 0), v.tarifa_km,
    ST_LineLocatePoint(v.ruta_operativa::geometry, s.punto_recogida::geometry),
    ST_LineLocatePoint(v.ruta_operativa::geometry, s.punto_destino::geometry),
    ST_Distance(v.ruta_operativa, s.punto_recogida) / 1000.0,
    ST_Distance(v.ruta_operativa, s.punto_destino) / 1000.0,
    ST_Length(
        ST_LineSubstring(
            v.ruta_operativa::geometry,
            0,
            ST_LineLocatePoint(v.ruta_operativa::geometry, s.punto_recogida::geometry)
        )::geography
    ) / 1000.0
FROM solicitud_reserva s
JOIN viaje v ON v.id = s.viaje_id
WHERE s.id = $1
  AND v.conductor_id = $2
  AND v.ruta_operativa IS NOT NULL
FOR UPDATE OF v;`

// LockAndProjectRequest bloquea el viaje y proyecta la solicitud sobre su ruta.
// Sobre solicitud_reserva solo hace SELECT: la tabla es de search_bookings.
func (r *Repository) LockAndProjectRequest(ctx context.Context, tx pgx.Tx, solicitudID, conductorID uuid.UUID) (*requestProjection, error) {
	var p requestProjection
	err := tx.QueryRow(ctx, lockAndProjectRequestSQL, solicitudID, conductorID).Scan(
		&p.SolicitudID, &p.ViajeID, &p.PasajeroID, &p.MonedaID, &p.Estado,
		&p.Expirada, &p.AsientosSolicitados, &p.NombreRecogida, &p.NombreDestino,
		&p.AceptaReservas, &p.FraccionAvanceRuta, &p.DesvioMaximoKm,
		&p.TipoTarifa, &p.PrecioAsientoCompleto, &p.TarifaKm,
		&p.FraccionRecogida, &p.FraccionDestino,
		&p.DesvioRecogidaKm, &p.DesvioDestinoKm, &p.DistanciaHastaRecogidaKm,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		return nil, db.MapPgError(err)
	}
	return &p, nil
}

const segmentDistanceSQL = `
SELECT ST_Length(ST_LineSubstring(ruta_operativa::geometry, $2, $3)::geography) / 1000.0
FROM viaje WHERE id = $1;`

// SegmentDistanceKm mide el tramo solicitado sobre la ruta operativa.
func (r *Repository) SegmentDistanceKm(ctx context.Context, q db.DBTX, viajeID uuid.UUID, fInicio, fFin float64) (float64, error) {
	var km float64
	if err := q.QueryRow(ctx, segmentDistanceSQL, viajeID, fInicio, fFin).Scan(&km); err != nil {
		return 0, db.MapPgError(err)
	}
	return km, nil
}

// addStopFromRequestParams agrupa una parada operativa derivada de una solicitud.
type addStopFromRequestParams struct {
	ViajeID              uuid.UUID
	Tipo                 string
	Nombre               *string
	SolicitudID          uuid.UUID
	UsarPuntoRecogida    bool
	FraccionRuta         float64
	DistanciaAcumuladaKm float64
	DesvioKm             float64
}

// addStopFromRequestSQL copia el punto desde la solicitud para no transportar
// coordenadas por la aplicacion y evitar errores de orden lat/lng.
const addStopFromRequestSQL = `
INSERT INTO viaje_parada (viaje_id, orden, tipo, nombre, ubicacion,
                          fraccion_ruta, distancia_acumulada_km, desvio_km)
SELECT
    $1,
    COALESCE((SELECT MAX(vp.orden) + 1 FROM viaje_parada vp WHERE vp.viaje_id = $1), 0),
    $2,
    $3,
    CASE WHEN $5 THEN s.punto_recogida ELSE s.punto_destino END,
    $6, $7, $8
FROM solicitud_reserva s
WHERE s.id = $4
RETURNING id;`

// AddStopFromRequest crea la parada de recogida o descenso de una solicitud.
func (r *Repository) AddStopFromRequest(ctx context.Context, tx pgx.Tx, p addStopFromRequestParams) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, addStopFromRequestSQL,
		p.ViajeID, p.Tipo, p.Nombre, p.SolicitudID, p.UsarPuntoRecogida,
		p.FraccionRuta, round3(p.DistanciaAcumuladaKm), round3(p.DesvioKm),
	).Scan(&id)
	if err != nil {
		return uuid.Nil, db.MapPgError(err)
	}
	return id, nil
}

// operationalStopPoint representa una parada activa usada para reconstruir la
// ruta operativa del viaje.
type operationalStopPoint struct {
	Tipo     string
	Point    geo.Point
	Fraccion float64
	DesvioKm float64
	Orden    int
}

const listActiveTripStopsSQL = `
SELECT vp.tipo,
       ST_Y(vp.ubicacion::geometry)::double precision,
       ST_X(vp.ubicacion::geometry)::double precision,
       COALESCE(ST_LineLocatePoint(v.ruta_operativa::geometry, vp.ubicacion::geometry), vp.fraccion_ruta)::double precision,
       vp.desvio_km::double precision,
       vp.orden
FROM viaje_parada vp
JOIN viaje v ON v.id = vp.viaje_id
WHERE vp.viaje_id = $1
  AND vp.estado <> 'omitida'
  AND (
      vp.tipo IN ('origen', 'destino', 'parada_base')
      OR EXISTS (
          SELECT 1 FROM reserva r
          WHERE r.viaje_id = vp.viaje_id
            AND r.estado IN ('confirmada', 'en_curso', 'completada')
            AND (
                r.parada_recogida_id = vp.id
                OR (r.parada_destino_id = vp.id AND r.finalizacion_anticipada = FALSE)
            )
      )
  )
ORDER BY vp.orden ASC;`

// Conserva las anclas y lo ya recorrido. Las retenciones pendientes, las
// reservas canceladas y los puntos reemplazados no alteran el trazado.
func (r *Repository) ListActiveTripStops(ctx context.Context, q db.DBTX, viajeID uuid.UUID) ([]operationalStopPoint, error) {
	rows, err := q.Query(ctx, listActiveTripStopsSQL, viajeID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	var out []operationalStopPoint
	for rows.Next() {
		var stop operationalStopPoint
		if err := rows.Scan(
			&stop.Tipo, &stop.Point.Lat, &stop.Point.Lng,
			&stop.Fraccion, &stop.DesvioKm, &stop.Orden,
		); err != nil {
			return nil, db.MapPgError(err)
		}
		out = append(out, stop)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	return out, nil
}

const updateTripOperationalRouteIfActiveSQL = `
UPDATE viaje
SET ruta_operativa = ST_GeogFromText($2),
    distancia_operativa_km = $3,
    updated_at = NOW()
WHERE id = $1
  AND estado IN ('publicado', 'en_curso')
RETURNING id;`

// UpdateTripOperationalRoute actualiza la geometria operativa del viaje solo si
// continua publicado o en curso.
func (r *Repository) UpdateTripOperationalRoute(ctx context.Context, tx pgx.Tx, viajeID uuid.UUID, geoEWKT string, distKm float64) (bool, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, updateTripOperationalRouteIfActiveSQL, viajeID, geoEWKT, round2(distKm)).Scan(&id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, db.MapPgError(err)
	}
	return true, nil
}
