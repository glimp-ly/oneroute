package searchbookings

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
)

// Repository encapsula las consultas PostGIS y mutaciones exclusivas del Modulo 3.
type Repository struct {
	pool   *pgxpool.Pool
	reader geo.QueryRower // nil en produccion; usa r.pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) queryRower() geo.QueryRower {
	if r != nil && r.reader != nil {
		return r.reader
	}
	return r.pool
}

var (
	limaLocationOnce sync.Once
	limaLocation     *time.Location
	limaLocationErr  error
)

func getLimaLocation() (*time.Location, error) {
	limaLocationOnce.Do(func() {
		limaLocation, limaLocationErr = time.LoadLocation(limaTimezone)
	})
	return limaLocation, limaLocationErr
}

// parseLimaDateRange convierte una fecha YYYY-MM-DD en el rango SARGable [inicio, fin)
// en zona horaria America/Lima para consultar viaje.salida_programada_at.
func parseLimaDateRange(raw string) (*time.Time, *time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil, nil
	}
	loc, err := getLimaLocation()
	if err != nil {
		return nil, nil, err
	}
	start, err := time.ParseInLocation("2006-01-02", trimmed, loc)
	if err != nil {
		return nil, nil, err
	}
	end := start.AddDate(0, 0, 1)
	return &start, &end, nil
}

type tripSearchRow struct {
	ViajeID                 uuid.UUID
	Codigo                  string
	Estado                  string
	OrigenNombre            string
	DestinoNombre           string
	SalidaProgramadaAt      time.Time
	CapacidadTotal          int
	AsientosDisponibles     int
	TipoTarifa              string
	TarifaKm                float64
	PrecioAsientoCompleto   float64
	DistanciaTotalKm        float64
	DistanciaTramoKm        float64
	FraccionRecogida        float64
	FraccionDestino         float64
	DesvioRecogidaKm        float64
	DesvioDestinoKm         float64
	DesvioMaximoKm          float64
	AceptaReservas          bool
	AceptacionAutomatica    bool
	GPSConfiable            bool
	EquipajePermitido       string
	ConductorID             uuid.UUID
	ConductorNombre         string
	ConductorRating         float64
	ConductorViajes         int
	ConductorVerificado     bool
	VehiculoMarca           string
	VehiculoModelo          string
	VehiculoAnio            *int
	VehiculoColor           string
	VehiculoPlaca           string
	VehiculoCapacidad       int
	ComodidadesJSON         []byte
	RutaOperativaGeoJSONStr string
}

func (r *Repository) SearchTrips(ctx context.Context, q SearchTripsQuery) ([]tripSearchRow, int, error) {
	if q.HasSpatial {
		return r.searchTripsSpatial(ctx, q)
	}
	return r.searchTripsOpen(ctx, q)
}

const listSearchSpatialSQL = `
WITH pts AS (
	SELECT
		ST_SetSRID(ST_MakePoint($1::double precision, $2::double precision), 4326)::geography AS pickup_geog,
		ST_SetSRID(ST_MakePoint($3::double precision, $4::double precision), 4326)::geography AS dropoff_geog
),
geo_matched AS (
	SELECT
		v.id,
		v.codigo,
		v.estado,
		rt.origen_nombre,
		rt.destino_nombre,
		v.salida_programada_at,
		v.capacidad_total,
		v.fraccion_avance_ruta,
		v.tipo_tarifa,
		v.tarifa_km::double precision AS tarifa_km,
		COALESCE(v.precio_asiento_completo, 0)::double precision AS precio_asiento_completo,
		COALESCE(v.distancia_operativa_km, rt.distancia_km)::double precision AS distancia_total_km,
		v.desvio_maximo_km::double precision AS desvio_maximo_km,
		v.acepta_reservas,
		v.aceptacion_automatica,
		v.gps_confiable,
		COALESCE(v.equipaje_permitido, '') AS equipaje_permitido,
		v.conductor_id,
		TRIM(concat_ws(' ', u.nombres, u.apellidos)) AS conductor_nombre,
		COALESCE(pc.calificacion_promedio, 5.0)::double precision AS conductor_rating,
		COALESCE(pc.total_viajes, 0)::int AS conductor_viajes,
		u.identidad_verificada,
		veh.marca,
		veh.modelo,
		veh.anio,
		COALESCE(veh.color, '') AS veh_color,
		veh.placa,
		veh.capacidad_pasajeros::int AS veh_cap,
		veh.comodidades,
		v.ruta_operativa,
		ST_LineLocatePoint(v.ruta_operativa::geometry, pts.pickup_geog::geometry)::double precision AS p_frac,
		ST_LineLocatePoint(v.ruta_operativa::geometry, pts.dropoff_geog::geometry)::double precision AS d_frac,
		(ST_Distance(v.ruta_operativa, pts.pickup_geog) / 1000.0)::double precision AS p_detour_km,
		(ST_Distance(v.ruta_operativa, pts.dropoff_geog) / 1000.0)::double precision AS d_detour_km
	FROM viaje v
	JOIN ruta rt ON rt.id = v.ruta_id
	JOIN usuario u ON u.id = v.conductor_id
	LEFT JOIN perfil_conductor pc ON pc.usuario_id = u.id
	JOIN vehiculo veh ON veh.id = v.vehiculo_id
	CROSS JOIN pts
	WHERE v.estado IN ('publicado', 'en_curso')
	  AND v.acepta_reservas = TRUE
	  AND v.ruta_operativa IS NOT NULL
	  AND ($6::timestamptz IS NULL OR (v.salida_programada_at >= $6 AND v.salida_programada_at < $7))
	  AND ST_DWithin(v.ruta_operativa, pts.pickup_geog, 50000.0)
	  AND ST_DWithin(v.ruta_operativa, pts.dropoff_geog, 50000.0)
	  AND ST_DWithin(v.ruta_operativa, pts.pickup_geog, v.desvio_maximo_km * 1000.0)
	  AND ST_DWithin(v.ruta_operativa, pts.dropoff_geog, v.desvio_maximo_km * 1000.0)
),
candidates AS (
	SELECT
		g.id,
		g.codigo,
		g.estado,
		g.origen_nombre,
		g.destino_nombre,
		g.salida_programada_at,
		g.capacidad_total,
		g.fraccion_avance_ruta,
		g.tipo_tarifa,
		g.tarifa_km,
		g.precio_asiento_completo,
		g.distancia_total_km,
		g.desvio_maximo_km,
		g.acepta_reservas,
		g.aceptacion_automatica,
		g.gps_confiable,
		g.equipaje_permitido,
		g.conductor_id,
		g.conductor_nombre,
		g.conductor_rating,
		g.conductor_viajes,
		g.identidad_verificada,
		g.marca,
		g.modelo,
		g.anio,
		g.veh_color,
		g.placa,
		g.veh_cap,
		g.comodidades,
		g.ruta_operativa,
		g.p_frac,
		g.d_frac,
		g.p_detour_km,
		g.d_detour_km,
		(ST_Length(
			ST_LineSubstring(
				g.ruta_operativa::geometry,
				LEAST(g.p_frac, g.d_frac),
				GREATEST(g.p_frac, g.d_frac)
			)::geography
		) / 1000.0)::double precision AS seg_km
	FROM geo_matched g
	WHERE g.p_frac >= g.fraccion_avance_ruta
	  AND g.d_frac > g.p_frac
),
scored AS (
	SELECT
		c.*,
		(c.capacidad_total - COALESCE((
			SELECT MAX(occ.total_occ)
			FROM (
				SELECT COALESCE(SUM(r2.asientos_reservados), 0)::int AS total_occ
				FROM (
					SELECT c.p_frac AS pt
					UNION
					SELECT r1.fraccion_recogida AS pt
					FROM reserva r1
					WHERE r1.viaje_id = c.id
					  AND r1.estado IN ('esperando_pasajero', 'confirmada', 'en_curso')
					  AND (r1.estado <> 'esperando_pasajero' OR r1.hold_expira_at IS NULL OR r1.hold_expira_at > NOW())
					  AND r1.fraccion_recogida >= c.p_frac
					  AND r1.fraccion_recogida < c.d_frac
				) p
				LEFT JOIN reserva r2
				  ON r2.viaje_id = c.id
				 AND r2.estado IN ('esperando_pasajero', 'confirmada', 'en_curso')
				 AND (r2.estado <> 'esperando_pasajero' OR r2.hold_expira_at IS NULL OR r2.hold_expira_at > NOW())
				 AND r2.fraccion_recogida <= p.pt
				 AND r2.fraccion_destino > p.pt
				GROUP BY p.pt
			) occ
		), 0))::int AS asientos_disponibles
	FROM candidates c
)
SELECT
	s.id,
	s.codigo,
	s.estado,
	s.origen_nombre,
	s.destino_nombre,
	s.salida_programada_at,
	s.capacidad_total,
	s.asientos_disponibles,
	s.tipo_tarifa,
	s.tarifa_km,
	s.precio_asiento_completo,
	s.distancia_total_km,
	s.seg_km,
	s.p_frac,
	s.d_frac,
	s.p_detour_km,
	s.d_detour_km,
	s.desvio_maximo_km,
	s.acepta_reservas,
	s.aceptacion_automatica,
	s.gps_confiable,
	s.equipaje_permitido,
	s.conductor_id,
	s.conductor_nombre,
	s.conductor_rating,
	s.conductor_viajes,
	s.identidad_verificada,
	s.marca,
	s.modelo,
	s.anio,
	s.veh_color,
	s.placa,
	s.veh_cap,
	s.comodidades,
	ST_AsGeoJSON(ST_SimplifyPreserveTopology(s.ruta_operativa::geometry, 0.00005), 6),
	COUNT(*) OVER()::int AS total_count
FROM scored s
WHERE s.asientos_disponibles >= $5
ORDER BY (s.p_detour_km + s.d_detour_km) ASC, s.salida_programada_at ASC, s.id
LIMIT $8 OFFSET $9;`

func (r *Repository) searchTripsSpatial(ctx context.Context, q SearchTripsQuery) ([]tripSearchRow, int, error) {
	dateStart, dateEnd, err := parseLimaDateRange(q.Date)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, listSearchSpatialSQL,
		q.OriginLng, q.OriginLat, q.DestLng, q.DestLat, q.Seats, dateStart, dateEnd, q.Limit, q.Offset(),
	)
	if err != nil {
		return nil, 0, db.MapPgError(err)
	}
	defer rows.Close()

	return scanTripSearchRows(rows)
}

const listSearchOpenSQL = `
WITH candidates AS (
	SELECT
		v.id,
		v.codigo,
		v.estado,
		rt.origen_nombre,
		rt.destino_nombre,
		v.salida_programada_at,
		v.capacidad_total,
		(v.capacidad_total - COALESCE((
			SELECT MAX(occ.total_occ)
			FROM (
				SELECT COALESCE(SUM(r2.asientos_reservados), 0)::int AS total_occ
				FROM (
					SELECT v.fraccion_avance_ruta AS pt
					UNION
					SELECT r1.fraccion_recogida AS pt
					FROM reserva r1
					WHERE r1.viaje_id = v.id
					  AND r1.estado IN ('esperando_pasajero', 'confirmada', 'en_curso')
					  AND (r1.estado <> 'esperando_pasajero' OR r1.hold_expira_at IS NULL OR r1.hold_expira_at > NOW())
					  AND r1.fraccion_recogida >= v.fraccion_avance_ruta
				) p
				LEFT JOIN reserva r2
				  ON r2.viaje_id = v.id
				 AND r2.estado IN ('esperando_pasajero', 'confirmada', 'en_curso')
				 AND (r2.estado <> 'esperando_pasajero' OR r2.hold_expira_at IS NULL OR r2.hold_expira_at > NOW())
				 AND r2.fraccion_recogida <= p.pt
				 AND r2.fraccion_destino > p.pt
				GROUP BY p.pt
			) occ
		), 0))::int AS asientos_disponibles,
		v.tipo_tarifa,
		v.tarifa_km::double precision AS tarifa_km,
		COALESCE(v.precio_asiento_completo, 0)::double precision AS precio_asiento_completo,
		COALESCE(v.distancia_operativa_km, rt.distancia_km)::double precision AS dist_total,
		COALESCE(v.distancia_operativa_km, rt.distancia_km)::double precision AS seg_km,
		v.fraccion_avance_ruta::double precision AS p_frac,
		1.0::double precision AS d_frac,
		0.0::double precision AS p_detour_km,
		0.0::double precision AS d_detour_km,
		v.desvio_maximo_km::double precision AS desvio_maximo_km,
		v.acepta_reservas,
		v.aceptacion_automatica,
		v.gps_confiable,
		COALESCE(v.equipaje_permitido, '') AS equipaje_permitido,
		v.conductor_id,
		TRIM(concat_ws(' ', u.nombres, u.apellidos)) AS conductor_nombre,
		COALESCE(pc.calificacion_promedio, 5.0)::double precision AS conductor_rating,
		COALESCE(pc.total_viajes, 0)::int AS conductor_viajes,
		u.identidad_verificada,
		veh.marca,
		veh.modelo,
		veh.anio,
		COALESCE(veh.color, '') AS veh_color,
		veh.placa,
		veh.capacidad_pasajeros::int AS veh_cap,
		veh.comodidades,
		COALESCE(v.ruta_operativa, rt.geometria) AS ruta_operativa
	FROM viaje v
	JOIN ruta rt ON rt.id = v.ruta_id
	JOIN usuario u ON u.id = v.conductor_id
	LEFT JOIN perfil_conductor pc ON pc.usuario_id = u.id
	JOIN vehiculo veh ON veh.id = v.vehiculo_id
	WHERE v.estado IN ('publicado', 'en_curso')
	  AND v.acepta_reservas = TRUE
	  AND ($2::timestamptz IS NULL OR (v.salida_programada_at >= $2 AND v.salida_programada_at < $3))
)
SELECT
	c.id,
	c.codigo,
	c.estado,
	c.origen_nombre,
	c.destino_nombre,
	c.salida_programada_at,
	c.capacidad_total,
	c.asientos_disponibles,
	c.tipo_tarifa,
	c.tarifa_km,
	c.precio_asiento_completo,
	c.dist_total,
	c.seg_km,
	c.p_frac,
	c.d_frac,
	c.p_detour_km,
	c.d_detour_km,
	c.desvio_maximo_km,
	c.acepta_reservas,
	c.aceptacion_automatica,
	c.gps_confiable,
	c.equipaje_permitido,
	c.conductor_id,
	c.conductor_nombre,
	c.conductor_rating,
	c.conductor_viajes,
	c.identidad_verificada,
	c.marca,
	c.modelo,
	c.anio,
	c.veh_color,
	c.placa,
	c.veh_cap,
	c.comodidades,
	ST_AsGeoJSON(ST_SimplifyPreserveTopology(c.ruta_operativa::geometry, 0.00005), 6),
	COUNT(*) OVER()::int AS total_count
FROM candidates c
WHERE c.asientos_disponibles >= $1
ORDER BY c.salida_programada_at ASC, c.id
LIMIT $4 OFFSET $5;`

func (r *Repository) searchTripsOpen(ctx context.Context, q SearchTripsQuery) ([]tripSearchRow, int, error) {
	dateStart, dateEnd, err := parseLimaDateRange(q.Date)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, listSearchOpenSQL, q.Seats, dateStart, dateEnd, q.Limit, q.Offset())
	if err != nil {
		return nil, 0, db.MapPgError(err)
	}
	defer rows.Close()

	return scanTripSearchRows(rows)
}

func scanTripSearchRows(rows pgx.Rows) ([]tripSearchRow, int, error) {
	var (
		out   []tripSearchRow
		total int
	)
	for rows.Next() {
		var row tripSearchRow
		if err := rows.Scan(
			&row.ViajeID, &row.Codigo, &row.Estado, &row.OrigenNombre, &row.DestinoNombre,
			&row.SalidaProgramadaAt, &row.CapacidadTotal, &row.AsientosDisponibles,
			&row.TipoTarifa, &row.TarifaKm, &row.PrecioAsientoCompleto,
			&row.DistanciaTotalKm, &row.DistanciaTramoKm,
			&row.FraccionRecogida, &row.FraccionDestino,
			&row.DesvioRecogidaKm, &row.DesvioDestinoKm, &row.DesvioMaximoKm,
			&row.AceptaReservas, &row.AceptacionAutomatica, &row.GPSConfiable,
			&row.EquipajePermitido,
			&row.ConductorID, &row.ConductorNombre, &row.ConductorRating,
			&row.ConductorViajes, &row.ConductorVerificado,
			&row.VehiculoMarca, &row.VehiculoModelo, &row.VehiculoAnio,
			&row.VehiculoColor, &row.VehiculoPlaca, &row.VehiculoCapacidad,
			&row.ComodidadesJSON, &row.RutaOperativaGeoJSONStr, &total,
		); err != nil {
			return nil, 0, db.MapPgError(err)
		}
		if row.AsientosDisponibles < 0 {
			row.AsientosDisponibles = 0
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, db.MapPgError(err)
	}
	return out, total, nil
}

type tripDetailRow struct {
	ViajeID                 uuid.UUID
	Codigo                  string
	Estado                  string
	OrigenNombre            string
	DestinoNombre           string
	SalidaProgramadaAt      time.Time
	CapacidadTotal          int
	TipoTarifa              string
	TarifaKm                float64
	PrecioAsientoCompleto   float64
	DesvioMaximoKm          float64
	DistanciaOperativaKm    float64
	AceptaReservas          bool
	AceptacionAutomatica    bool
	GPSConfiable            bool
	FraccionAvanceRuta      float64
	EquipajePermitido       string
	ReglasAbordoJSON        []byte
	Observaciones           string
	ConductorID             uuid.UUID
	ConductorNombre         string
	ConductorRating         float64
	ConductorViajes         int
	ConductorVerificado     bool
	VehiculoMarca           string
	VehiculoModelo          string
	VehiculoAnio            *int
	VehiculoColor           string
	VehiculoPlaca           string
	VehiculoCapacidad       int
	ComodidadesJSON         []byte
	RutaOperativaGeoJSONStr string
}

func (r *Repository) GetTripDetailHeader(ctx context.Context, viajeID uuid.UUID) (*tripDetailRow, error) {
	const sql = `
		SELECT
			v.id, v.codigo, v.estado, rt.origen_nombre, rt.destino_nombre,
			v.salida_programada_at, v.capacidad_total, v.tipo_tarifa,
			v.tarifa_km::double precision,
			COALESCE(v.precio_asiento_completo, 0)::double precision,
			v.desvio_maximo_km::double precision,
			COALESCE(v.distancia_operativa_km, rt.distancia_km)::double precision,
			v.acepta_reservas, v.aceptacion_automatica, v.gps_confiable,
			v.fraccion_avance_ruta::double precision,
			COALESCE(v.equipaje_permitido, ''), v.reglas_abordo, COALESCE(v.observaciones, ''),
			v.conductor_id, TRIM(concat_ws(' ', u.nombres, u.apellidos)),
			COALESCE(pc.calificacion_promedio, 5.0)::double precision,
			COALESCE(pc.total_viajes, 0)::int, u.identidad_verificada,
			veh.marca, veh.modelo, veh.anio, COALESCE(veh.color, ''),
			veh.placa, veh.capacidad_pasajeros::int, veh.comodidades,
			COALESCE(ST_AsGeoJSON(v.ruta_operativa::geometry), '')
		FROM viaje v
		JOIN ruta rt ON rt.id = v.ruta_id
		JOIN usuario u ON u.id = v.conductor_id
		LEFT JOIN perfil_conductor pc ON pc.usuario_id = u.id
		JOIN vehiculo veh ON veh.id = v.vehiculo_id
		WHERE v.id = $1;`

	var row tripDetailRow
	err := r.pool.QueryRow(ctx, sql, viajeID).Scan(
		&row.ViajeID, &row.Codigo, &row.Estado, &row.OrigenNombre, &row.DestinoNombre,
		&row.SalidaProgramadaAt, &row.CapacidadTotal, &row.TipoTarifa,
		&row.TarifaKm, &row.PrecioAsientoCompleto, &row.DesvioMaximoKm, &row.DistanciaOperativaKm,
		&row.AceptaReservas, &row.AceptacionAutomatica, &row.GPSConfiable, &row.FraccionAvanceRuta,
		&row.EquipajePermitido, &row.ReglasAbordoJSON, &row.Observaciones,
		&row.ConductorID, &row.ConductorNombre, &row.ConductorRating, &row.ConductorViajes,
		&row.ConductorVerificado,
		&row.VehiculoMarca, &row.VehiculoModelo, &row.VehiculoAnio, &row.VehiculoColor,
		&row.VehiculoPlaca, &row.VehiculoCapacidad, &row.ComodidadesJSON,
		&row.RutaOperativaGeoJSONStr,
	)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	return &row, nil
}

const listTripStopsSQL = `
		SELECT
			vp.id::text,
			vp.orden,
			vp.tipo,
			COALESCE(vp.nombre, ''),
			ST_Y(vp.ubicacion::geometry)::double precision AS lat,
			ST_X(vp.ubicacion::geometry)::double precision AS lng,
			COALESCE(ST_LineLocatePoint(v.ruta_operativa::geometry, vp.ubicacion::geometry), vp.fraccion_ruta)::double precision,
			vp.distancia_acumulada_km::double precision,
			vp.desvio_km::double precision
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
		ORDER BY CASE vp.tipo WHEN 'origen' THEN 0 WHEN 'destino' THEN 2 ELSE 1 END, COALESCE(vp.fraccion_ruta, 0) ASC, vp.orden ASC;`

func (r *Repository) ListTripStops(ctx context.Context, viajeID uuid.UUID) ([]TripStopDTO, error) {
	rows, err := r.pool.Query(ctx, listTripStopsSQL, viajeID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	out := []TripStopDTO{}
	for rows.Next() {
		var s TripStopDTO
		if err := rows.Scan(&s.ID, &s.Orden, &s.Tipo, &s.Nombre, &s.Lat, &s.Lng, &s.FraccionRuta, &s.DistanciaAcumuladaKm, &s.DesvioKm); err != nil {
			return nil, db.MapPgError(err)
		}
		out = append(out, s)
	}
	return out, db.MapPgError(rows.Err())
}

func (r *Repository) ListTripSegments(ctx context.Context, viajeID uuid.UUID) ([]TripSegmentDTO, error) {
	const sql = `
		SELECT
			vs.id::text,
			vs.orden,
			COALESCE(vs.fraccion_inicio, 0)::double precision AS f_ini,
			COALESCE(vs.fraccion_fin, 1)::double precision AS f_fin,
			vs.distancia_km::double precision,
			vs.capacidad::int,
			COALESCE((
				SELECT MAX(occ.total_occ)
				FROM (
					SELECT COALESCE(SUM(r2.asientos_reservados), 0)::int AS total_occ
					FROM (
						SELECT COALESCE(vs.fraccion_inicio, 0) AS pt
						UNION
						SELECT r1.fraccion_recogida AS pt
						FROM reserva r1
						WHERE r1.viaje_id = vs.viaje_id
						  AND r1.estado IN ('esperando_pasajero', 'confirmada', 'en_curso')
						  AND (r1.estado <> 'esperando_pasajero' OR r1.hold_expira_at IS NULL OR r1.hold_expira_at > NOW())
						  AND r1.fraccion_recogida >= COALESCE(vs.fraccion_inicio, 0)
						  AND r1.fraccion_recogida < COALESCE(vs.fraccion_fin, 1)
					) p
					LEFT JOIN reserva r2
					  ON r2.viaje_id = vs.viaje_id
					 AND r2.estado IN ('esperando_pasajero', 'confirmada', 'en_curso')
					 AND (r2.estado <> 'esperando_pasajero' OR r2.hold_expira_at IS NULL OR r2.hold_expira_at > NOW())
					 AND r2.fraccion_recogida <= p.pt
					 AND r2.fraccion_destino > p.pt
					GROUP BY p.pt
				) occ
			), 0)::int AS ocupados,
			vs.precio_por_asiento::double precision
		FROM viaje_segmento vs
		WHERE vs.viaje_id = $1
		ORDER BY vs.orden ASC;`

	rows, err := r.pool.Query(ctx, sql, viajeID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	out := []TripSegmentDTO{}
	for rows.Next() {
		var s TripSegmentDTO
		if err := rows.Scan(&s.ID, &s.Orden, &s.FraccionInicio, &s.FraccionFin, &s.DistanciaKm, &s.Capacidad, &s.AsientosOcupados, &s.PrecioPorAsiento); err != nil {
			return nil, db.MapPgError(err)
		}
		s.AsientosDisponibles = s.Capacidad - s.AsientosOcupados
		if s.AsientosDisponibles < 0 {
			s.AsientosDisponibles = 0
		}
		out = append(out, s)
	}
	return out, db.MapPgError(rows.Err())
}

func (r *Repository) GetPassengerAttempts(ctx context.Context, viajeID, pasajeroID uuid.UUID) (int, error) {
	var attempts int
	err := r.pool.QueryRow(ctx, `
		SELECT intentos_consumidos
		FROM solicitud_reserva
		WHERE viaje_id = $1 AND pasajero_id = $2`, viajeID, pasajeroID).Scan(&attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, db.MapPgError(err)
	}
	return attempts, nil
}

type tripBookingLockRow struct {
	ViajeID               uuid.UUID
	ConductorID           uuid.UUID
	MonedaID              uuid.UUID
	Estado                string
	CapacidadTotal        int
	AceptaReservas        bool
	AceptacionAutomatica  bool
	GPSConfiable          bool
	FraccionAvanceRuta    float64
	TipoTarifa            string
	PrecioAsientoCompleto float64
	TarifaKm              float64
	DesvioMaximoKm        float64
	DistanciaOperativaKm  float64
	RutaOperativaEWKT     string
}

const selectTripForBookingSQL = `
		SELECT
			v.id, v.conductor_id, v.moneda_id, v.estado, v.capacidad_total,
			v.acepta_reservas, v.aceptacion_automatica, v.gps_confiable,
			v.fraccion_avance_ruta::double precision, v.tipo_tarifa,
			COALESCE(v.precio_asiento_completo, 0)::double precision,
			v.tarifa_km::double precision,
			v.desvio_maximo_km::double precision,
			COALESCE(v.distancia_operativa_km, rt.distancia_km, 0)::double precision,
			COALESCE(ST_AsEWKT(v.ruta_operativa), ST_AsEWKT(rt.geometria), '')
		FROM viaje v
		JOIN ruta rt ON rt.id = v.ruta_id
		WHERE v.id = $1`

const (
	getTripForQuoteSQL    = selectTripForBookingSQL + `;`
	lockTripForBookingSQL = selectTripForBookingSQL + "\n\t\tFOR UPDATE OF v;"
)

func queryTripBookingRow(ctx context.Context, q geo.QueryRower, sql string, viajeID uuid.UUID) (*tripBookingLockRow, error) {
	var out tripBookingLockRow
	err := q.QueryRow(ctx, sql, viajeID).Scan(
		&out.ViajeID, &out.ConductorID, &out.MonedaID, &out.Estado, &out.CapacidadTotal,
		&out.AceptaReservas, &out.AceptacionAutomatica, &out.GPSConfiable,
		&out.FraccionAvanceRuta, &out.TipoTarifa, &out.PrecioAsientoCompleto,
		&out.TarifaKm, &out.DesvioMaximoKm, &out.DistanciaOperativaKm, &out.RutaOperativaEWKT,
	)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

// GetTripForQuote obtiene los datos operativos del viaje en modo solo lectura para cotizar sin bloqueos.
func (r *Repository) GetTripForQuote(ctx context.Context, viajeID uuid.UUID) (*tripBookingLockRow, error) {
	qr := r.queryRower()
	if qr == nil {
		return nil, errors.New("search_bookings: pool de base de datos no configurado")
	}
	return queryTripBookingRow(ctx, qr, getTripForQuoteSQL, viajeID)
}

func (r *Repository) LockTripForBooking(ctx context.Context, tx pgx.Tx, viajeID uuid.UUID) (*tripBookingLockRow, error) {
	return queryTripBookingRow(ctx, tx, lockTripForBookingSQL, viajeID)
}

// MaxOccupiedSeatsInInterval replica el algoritmo exacto de fn_validar_capacidad_reserva
// para calcular el pico maximo de asientos ocupados en [fStart, fEnd).
func (r *Repository) MaxOccupiedSeatsInInterval(
	ctx context.Context,
	q geo.QueryRower,
	viajeID uuid.UUID,
	excludeReservaID *uuid.UUID,
	fStart, fEnd float64,
) (int, error) {
	const sql = `
		WITH puntos AS (
			SELECT $3::numeric AS pt
			UNION
			SELECT r1.fraccion_recogida AS pt
			FROM reserva r1
			WHERE r1.viaje_id = $1
			  AND ($2::uuid IS NULL OR r1.id IS DISTINCT FROM $2::uuid)
			  AND r1.estado IN ('esperando_pasajero', 'confirmada', 'en_curso')
			  AND (r1.estado <> 'esperando_pasajero' OR r1.hold_expira_at IS NULL OR r1.hold_expira_at > NOW())
			  AND r1.fraccion_recogida >= $3::numeric
			  AND r1.fraccion_recogida < $4::numeric
		)
		SELECT COALESCE(MAX(occ.total_occ), 0)::int
		FROM (
			SELECT COALESCE(SUM(r2.asientos_reservados), 0)::int AS total_occ
			FROM puntos p
			LEFT JOIN reserva r2
			  ON r2.viaje_id = $1
			 AND ($2::uuid IS NULL OR r2.id IS DISTINCT FROM $2::uuid)
			 AND r2.estado IN ('esperando_pasajero', 'confirmada', 'en_curso')
			 AND (r2.estado <> 'esperando_pasajero' OR r2.hold_expira_at IS NULL OR r2.hold_expira_at > NOW())
			 AND r2.fraccion_recogida <= p.pt
			 AND r2.fraccion_destino > p.pt
			GROUP BY p.pt
		) occ;`

	var peak int
	if err := q.QueryRow(ctx, sql, viajeID, excludeReservaID, fStart, fEnd).Scan(&peak); err != nil {
		return 0, db.MapPgError(err)
	}
	return peak, nil
}

const hasActiveReservaForTripSQL = `
		SELECT EXISTS (
			SELECT 1
			FROM reserva
			WHERE viaje_id = $1
			  AND pasajero_id = $2
			  AND estado IN ('esperando_pasajero', 'confirmada', 'en_curso')
			  AND (estado <> 'esperando_pasajero' OR hold_expira_at IS NULL OR hold_expira_at > NOW())
		)`

func (r *Repository) HasActiveReservaForTrip(ctx context.Context, tx pgx.Tx, viajeID, pasajeroID uuid.UUID) (bool, error) {
	var exists bool
	err := tx.QueryRow(ctx, hasActiveReservaForTripSQL, viajeID, pasajeroID).Scan(&exists)
	if err != nil {
		return false, db.MapPgError(err)
	}
	return exists, nil
}

func (r *Repository) GetReservaViajeID(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) (uuid.UUID, error) {
	var viajeID uuid.UUID
	err := tx.QueryRow(ctx, `SELECT viaje_id FROM reserva WHERE id = $1`, reservaID).Scan(&viajeID)
	if err != nil {
		return uuid.Nil, db.MapPgError(err)
	}
	return viajeID, nil
}

type solicitudRow struct {
	ID                  uuid.UUID
	ViajeID             uuid.UUID
	PasajeroID          uuid.UUID
	AsientosSolicitados int
	MetodoPago          string
	Estado              string
	IntentosConsumidos  int
	ExpiraAt            *time.Time
	FraccionRecogida    *float64
	FraccionDestino     *float64
	NombreRecogida      *string
	NombreDestino       *string
}

func (r *Repository) LockSolicitudByTripAndPassenger(ctx context.Context, tx pgx.Tx, viajeID, pasajeroID uuid.UUID) (*solicitudRow, error) {
	const sql = `
		SELECT id, viaje_id, pasajero_id, asientos_solicitados, COALESCE(metodo_pago, 'efectivo'), estado, intentos_consumidos,
		       expira_at, fraccion_recogida::double precision, fraccion_destino::double precision,
		       nombre_recogida, nombre_destino
		FROM solicitud_reserva
		WHERE viaje_id = $1 AND pasajero_id = $2
		FOR UPDATE;`

	var out solicitudRow
	err := tx.QueryRow(ctx, sql, viajeID, pasajeroID).Scan(
		&out.ID, &out.ViajeID, &out.PasajeroID, &out.AsientosSolicitados, &out.MetodoPago,
		&out.Estado, &out.IntentosConsumidos, &out.ExpiraAt,
		&out.FraccionRecogida, &out.FraccionDestino, &out.NombreRecogida, &out.NombreDestino,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

func (r *Repository) LockSolicitudByID(ctx context.Context, tx pgx.Tx, solicitudID uuid.UUID) (*solicitudRow, error) {
	const sql = `
		SELECT id, viaje_id, pasajero_id, asientos_solicitados, COALESCE(metodo_pago, 'efectivo'), estado, intentos_consumidos,
		       expira_at, fraccion_recogida::double precision, fraccion_destino::double precision,
		       nombre_recogida, nombre_destino
		FROM solicitud_reserva
		WHERE id = $1
		FOR UPDATE;`

	var out solicitudRow
	err := tx.QueryRow(ctx, sql, solicitudID).Scan(
		&out.ID, &out.ViajeID, &out.PasajeroID, &out.AsientosSolicitados, &out.MetodoPago,
		&out.Estado, &out.IntentosConsumidos, &out.ExpiraAt,
		&out.FraccionRecogida, &out.FraccionDestino, &out.NombreRecogida, &out.NombreDestino,
	)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

type upsertSolicitudParams struct {
	ViajeID            uuid.UUID
	PasajeroID         uuid.UUID
	Pickup             geo.Point
	Dropoff            geo.Point
	FraccionRecogida   float64
	FraccionDestino    float64
	NombreRecogida     string
	NombreDestino      string
	Asientos           int
	MetodoPago         string
	Estado             string
	IntentosConsumidos int
	ModoAceptacion     *string
	ExpiraAt           *time.Time
	MarkResponded      bool
}

func (r *Repository) UpsertSolicitudReserva(ctx context.Context, tx pgx.Tx, p upsertSolicitudParams) (uuid.UUID, error) {
	metodoPago, ok := NormalizeAgreedPaymentMethod(p.MetodoPago)
	if !ok {
		metodoPago = "efectivo"
	}
	const sql = `
		INSERT INTO solicitud_reserva (
			viaje_id, pasajero_id, punto_recogida, punto_destino,
			fraccion_recogida, fraccion_destino, nombre_recogida, nombre_destino,
			asientos_solicitados, metodo_pago, estado, intentos_consumidos, modo_aceptacion,
			respuesta_at, expira_at, motivo_respuesta
		)
		VALUES (
			$1, $2,
			ST_SetSRID(ST_MakePoint($3::double precision, $4::double precision), 4326)::geography,
			ST_SetSRID(ST_MakePoint($5::double precision, $6::double precision), 4326)::geography,
			$7, $8, NULLIF($9, ''), NULLIF($10, ''),
			$11, $12, $13, $14, $15,
			CASE WHEN $16 THEN NOW() ELSE NULL END,
			$17, NULL
		)
		ON CONFLICT (viaje_id, pasajero_id) DO UPDATE SET
			punto_recogida = EXCLUDED.punto_recogida,
			punto_destino = EXCLUDED.punto_destino,
			fraccion_recogida = EXCLUDED.fraccion_recogida,
			fraccion_destino = EXCLUDED.fraccion_destino,
			nombre_recogida = EXCLUDED.nombre_recogida,
			nombre_destino = EXCLUDED.nombre_destino,
			asientos_solicitados = EXCLUDED.asientos_solicitados,
			metodo_pago = EXCLUDED.metodo_pago,
			estado = EXCLUDED.estado,
			intentos_consumidos = EXCLUDED.intentos_consumidos,
			modo_aceptacion = EXCLUDED.modo_aceptacion,
			respuesta_at = CASE WHEN $16 THEN NOW() ELSE NULL END,
			expira_at = EXCLUDED.expira_at,
			motivo_respuesta = NULL
		RETURNING id;`

	var id uuid.UUID
	err := tx.QueryRow(ctx, sql,
		p.ViajeID, p.PasajeroID,
		p.Pickup.Lng, p.Pickup.Lat,
		p.Dropoff.Lng, p.Dropoff.Lat,
		p.FraccionRecogida, p.FraccionDestino,
		strings.TrimSpace(p.NombreRecogida), strings.TrimSpace(p.NombreDestino),
		p.Asientos, metodoPago, p.Estado, p.IntentosConsumidos, p.ModoAceptacion,
		p.MarkResponded, p.ExpiraAt,
	).Scan(&id)
	if err != nil {
		return uuid.Nil, db.MapPgError(err)
	}
	return id, nil
}

func (r *Repository) InsertSolicitudIntento(
	ctx context.Context,
	tx pgx.Tx,
	solicitudID uuid.UUID,
	modoAceptacion *string,
	resultado string,
	expiraAt *time.Time,
	finished bool,
) (uuid.UUID, error) {
	const sql = `
		INSERT INTO solicitud_intento (
			solicitud_id, secuencia, cuenta_para_limite, modo_aceptacion,
			resultado, expira_at, finalizado_at
		)
		SELECT
			$1,
			COALESCE((SELECT MAX(si.secuencia) + 1 FROM solicitud_intento si WHERE si.solicitud_id = $1), 1),
			TRUE,
			$2,
			$3,
			$4,
			CASE WHEN $5 THEN NOW() ELSE NULL END
		RETURNING id;`

	var id uuid.UUID
	err := tx.QueryRow(ctx, sql, solicitudID, modoAceptacion, resultado, expiraAt, finished).Scan(&id)
	if err != nil {
		return uuid.Nil, db.MapPgError(err)
	}
	return id, nil
}

func (r *Repository) UpdateSolicitudEstado(
	ctx context.Context,
	tx pgx.Tx,
	solicitudID uuid.UUID,
	estado string,
	intentosConsumidos int,
	modoAceptacion *string,
	motivo *string,
) error {
	const sql = `
		UPDATE solicitud_reserva
		SET estado = $2,
		    intentos_consumidos = $3,
		    modo_aceptacion = COALESCE($4, modo_aceptacion),
		    respuesta_at = NOW(),
		    motivo_respuesta = COALESCE($5, motivo_respuesta)
		WHERE id = $1;`

	_, err := tx.Exec(ctx, sql, solicitudID, estado, intentosConsumidos, modoAceptacion, motivo)
	return db.MapPgError(err)
}

func (r *Repository) FinishLatestAttempt(
	ctx context.Context,
	tx pgx.Tx,
	solicitudID uuid.UUID,
	resultado string,
	cuentaParaLimite bool,
	voluntaryCancel bool,
	modoAceptacion *string,
	motivo *string,
) error {
	const sql = `
		WITH target AS (
			SELECT id
			FROM solicitud_intento
			WHERE solicitud_id = $1
			ORDER BY secuencia DESC
			LIMIT 1
		)
		UPDATE solicitud_intento si
		SET resultado = $2,
		    cuenta_para_limite = $3,
		    cancelacion_voluntaria_previa = $4,
		    modo_aceptacion = COALESCE($5, si.modo_aceptacion),
		    motivo = COALESCE($6, si.motivo),
		    finalizado_at = NOW()
		FROM target
		WHERE si.id = target.id;`

	_, err := tx.Exec(ctx, sql, solicitudID, resultado, cuentaParaLimite, voluntaryCancel, modoAceptacion, motivo)
	return db.MapPgError(err)
}

type insertReservaParams struct {
	ViajeID              uuid.UUID
	PasajeroID           uuid.UUID
	SolicitudID          *uuid.UUID
	SolicitudIntentoID   *uuid.UUID
	ParadaRecogidaID     *uuid.UUID
	ParadaDestinoID      *uuid.UUID
	FraccionRecogida     float64
	FraccionDestino      float64
	DistanciaReservadaKm float64
	AsientosReservados   int
	PrecioOriginal       float64
	PrecioTotal          float64
	MonedaID             uuid.UUID
	HoldExpiraAt         time.Time
	PickupEWKT           string
	DropoffEWKT          string
	NombreRecogida       string
	NombreDestino        string
	MetodoPago           string
}

type reservaCoreRow struct {
	ID                   uuid.UUID
	Codigo               string
	ViajeID              uuid.UUID
	PasajeroID           uuid.UUID
	SolicitudID          *uuid.UUID
	ParadaRecogidaID     *uuid.UUID
	ParadaDestinoID      *uuid.UUID
	FraccionRecogida     float64
	FraccionDestino      float64
	DistanciaReservadaKm float64
	AsientosReservados   int
	Estado               string
	PrecioOriginal       float64
	PrecioTotal          float64
	MonedaID             uuid.UUID
	HoldExpiraAt         *time.Time
	PasajeroConfirmoAt   *time.Time
	NombreRecogida       string
	NombreDestino        string
	PickupLat            float64
	PickupLng            float64
	DropoffLat           float64
	DropoffLng           float64
	MetodoPago           string
}

func (r *Repository) InsertReserva(ctx context.Context, tx pgx.Tx, p insertReservaParams) (*reservaCoreRow, error) {
	metodoPago, ok := NormalizeAgreedPaymentMethod(p.MetodoPago)
	if !ok {
		metodoPago = "efectivo"
	}
	const sql = `
		INSERT INTO reserva (
			viaje_id, pasajero_id, solicitud_id, solicitud_intento_id,
			parada_recogida_id, parada_destino_id,
			fraccion_recogida, fraccion_destino, distancia_reservada_km,
			asientos_reservados, estado, precio_original, precio_total, moneda_id,
			conductor_acepto_at, hold_expira_at,
			punto_recogida, punto_destino, nombre_recogida, nombre_destino,
			metodo_pago
		)
		VALUES (
			$1, $2, $3, $4,
			$5, $6,
			$7, $8, $9,
			$10, 'esperando_pasajero', $11, $12, $13,
			NOW(), $14,
			ST_GeogFromText($15), ST_GeogFromText($16),
			NULLIF($17, ''), NULLIF($18, ''),
			$19
		)
		RETURNING
			id, codigo, viaje_id, pasajero_id, solicitud_id,
			parada_recogida_id, parada_destino_id,
			fraccion_recogida::double precision, fraccion_destino::double precision,
			distancia_reservada_km::double precision, asientos_reservados, estado,
			precio_original::double precision, precio_total::double precision,
			moneda_id, hold_expira_at, pasajero_confirmo_at,
			COALESCE(nombre_recogida, ''), COALESCE(nombre_destino, ''),
			ST_Y(punto_recogida::geometry)::double precision,
			ST_X(punto_recogida::geometry)::double precision,
			ST_Y(punto_destino::geometry)::double precision,
			ST_X(punto_destino::geometry)::double precision,
			COALESCE(metodo_pago, 'efectivo');`

	var out reservaCoreRow
	err := tx.QueryRow(ctx, sql,
		p.ViajeID, p.PasajeroID, p.SolicitudID, p.SolicitudIntentoID,
		p.ParadaRecogidaID, p.ParadaDestinoID,
		p.FraccionRecogida, p.FraccionDestino, p.DistanciaReservadaKm,
		p.AsientosReservados, p.PrecioOriginal, p.PrecioTotal, p.MonedaID,
		p.HoldExpiraAt, p.PickupEWKT, p.DropoffEWKT,
		strings.TrimSpace(p.NombreRecogida), strings.TrimSpace(p.NombreDestino),
		metodoPago,
	).Scan(
		&out.ID, &out.Codigo, &out.ViajeID, &out.PasajeroID, &out.SolicitudID,
		&out.ParadaRecogidaID, &out.ParadaDestinoID,
		&out.FraccionRecogida, &out.FraccionDestino,
		&out.DistanciaReservadaKm, &out.AsientosReservados, &out.Estado,
		&out.PrecioOriginal, &out.PrecioTotal,
		&out.MonedaID, &out.HoldExpiraAt, &out.PasajeroConfirmoAt,
		&out.NombreRecogida, &out.NombreDestino,
		&out.PickupLat, &out.PickupLng, &out.DropoffLat, &out.DropoffLng,
		&out.MetodoPago,
	)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

func (r *Repository) LockReservaByID(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) (*reservaCoreRow, error) {
	const sql = `
		SELECT
			id, codigo, viaje_id, pasajero_id, solicitud_id,
			parada_recogida_id, parada_destino_id,
			fraccion_recogida::double precision, fraccion_destino::double precision,
			distancia_reservada_km::double precision, asientos_reservados, estado,
			precio_original::double precision, precio_total::double precision,
			moneda_id, hold_expira_at, pasajero_confirmo_at,
			COALESCE(nombre_recogida, ''), COALESCE(nombre_destino, ''),
			ST_Y(punto_recogida::geometry)::double precision,
			ST_X(punto_recogida::geometry)::double precision,
			ST_Y(punto_destino::geometry)::double precision,
			ST_X(punto_destino::geometry)::double precision,
			COALESCE(metodo_pago, 'efectivo')
		FROM reserva
		WHERE id = $1
		FOR UPDATE;`

	var out reservaCoreRow
	err := tx.QueryRow(ctx, sql, reservaID).Scan(
		&out.ID, &out.Codigo, &out.ViajeID, &out.PasajeroID, &out.SolicitudID,
		&out.ParadaRecogidaID, &out.ParadaDestinoID,
		&out.FraccionRecogida, &out.FraccionDestino,
		&out.DistanciaReservadaKm, &out.AsientosReservados, &out.Estado,
		&out.PrecioOriginal, &out.PrecioTotal,
		&out.MonedaID, &out.HoldExpiraAt, &out.PasajeroConfirmoAt,
		&out.NombreRecogida, &out.NombreDestino,
		&out.PickupLat, &out.PickupLng, &out.DropoffLat, &out.DropoffLng,
		&out.MetodoPago,
	)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

func (r *Repository) LockActiveHoldBySolicitudID(ctx context.Context, tx pgx.Tx, solicitudID uuid.UUID) (*reservaCoreRow, error) {
	const sql = `
		SELECT
			id, codigo, viaje_id, pasajero_id, solicitud_id,
			parada_recogida_id, parada_destino_id,
			fraccion_recogida::double precision, fraccion_destino::double precision,
			distancia_reservada_km::double precision, asientos_reservados, estado,
			precio_original::double precision, precio_total::double precision,
			moneda_id, hold_expira_at, pasajero_confirmo_at,
			COALESCE(nombre_recogida, ''), COALESCE(nombre_destino, ''),
			ST_Y(punto_recogida::geometry)::double precision,
			ST_X(punto_recogida::geometry)::double precision,
			ST_Y(punto_destino::geometry)::double precision,
			ST_X(punto_destino::geometry)::double precision,
			COALESCE(metodo_pago, 'efectivo')
		FROM reserva
		WHERE solicitud_id = $1 AND estado = 'esperando_pasajero'
		FOR UPDATE;`

	var out reservaCoreRow
	err := tx.QueryRow(ctx, sql, solicitudID).Scan(
		&out.ID, &out.Codigo, &out.ViajeID, &out.PasajeroID, &out.SolicitudID,
		&out.ParadaRecogidaID, &out.ParadaDestinoID,
		&out.FraccionRecogida, &out.FraccionDestino,
		&out.DistanciaReservadaKm, &out.AsientosReservados, &out.Estado,
		&out.PrecioOriginal, &out.PrecioTotal,
		&out.MonedaID, &out.HoldExpiraAt, &out.PasajeroConfirmoAt,
		&out.NombreRecogida, &out.NombreDestino,
		&out.PickupLat, &out.PickupLng, &out.DropoffLat, &out.DropoffLng,
		&out.MetodoPago,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

func (r *Repository) ConfirmReservaRow(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) (time.Time, error) {
	var confirmedAt time.Time
	err := tx.QueryRow(ctx, `
		UPDATE reserva
		SET estado = 'confirmada',
		    pasajero_confirmo_at = NOW(),
		    updated_at = NOW()
		WHERE id = $1
		RETURNING pasajero_confirmo_at`, reservaID).Scan(&confirmedAt)
	if err != nil {
		return time.Time{}, db.MapPgError(err)
	}
	return confirmedAt, nil
}

func (r *Repository) UpdateReservaEstado(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID, newEstado string) error {
	_, err := tx.Exec(ctx, `
		UPDATE reserva
		SET estado = $2,
		    updated_at = NOW()
		WHERE id = $1`, reservaID, newEstado)
	return db.MapPgError(err)
}

func (r *Repository) CancelOtherPendingRequests(ctx context.Context, tx pgx.Tx, pasajeroID, keepViajeID uuid.UUID) (int, error) {
	rows, err := tx.Query(ctx, `
		UPDATE solicitud_reserva
		SET estado = 'cancelada',
		    respuesta_at = NOW(),
		    motivo_respuesta = 'Pasajero confirmo otro viaje'
		WHERE pasajero_id = $1
		  AND viaje_id <> $2
		  AND estado = 'pendiente'
		RETURNING id`, pasajeroID, keepViajeID)
	if err != nil {
		return 0, db.MapPgError(err)
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if sErr := rows.Scan(&id); sErr != nil {
			rows.Close()
			return 0, db.MapPgError(sErr)
		}
		ids = append(ids, id)
	}
	if rErr := rows.Err(); rErr != nil {
		rows.Close()
		return 0, db.MapPgError(rErr)
	}
	rows.Close()

	if len(ids) > 0 {
		if _, err := tx.Exec(ctx, `
			UPDATE solicitud_intento
			SET resultado = 'cancelada',
			    cuenta_para_limite = FALSE,
			    cancelacion_voluntaria_previa = TRUE,
			    motivo = 'Pasajero confirmo otro viaje',
			    finalizado_at = NOW()
			WHERE solicitud_id = ANY($1) AND resultado = 'pendiente'`, ids); err != nil {
			return 0, db.MapPgError(err)
		}
	}
	return len(ids), nil
}

func (r *Repository) CancelOtherHeldReservations(ctx context.Context, tx pgx.Tx, pasajeroID, keepReservaID uuid.UUID) (int, error) {
	rows, err := tx.Query(ctx, `
		UPDATE reserva
		SET estado = 'cancelada',
		    updated_at = NOW()
		WHERE pasajero_id = $1
		  AND id <> $2
		  AND estado = 'esperando_pasajero'
		RETURNING id, solicitud_id`, pasajeroID, keepReservaID)
	if err != nil {
		return 0, db.MapPgError(err)
	}
	var ids []uuid.UUID
	var solicitudIDs []uuid.UUID
	for rows.Next() {
		var (
			id    uuid.UUID
			solID *uuid.UUID
		)
		if sErr := rows.Scan(&id, &solID); sErr != nil {
			rows.Close()
			return 0, db.MapPgError(sErr)
		}
		ids = append(ids, id)
		if solID != nil && *solID != uuid.Nil {
			solicitudIDs = append(solicitudIDs, *solID)
		}
	}
	if rErr := rows.Err(); rErr != nil {
		rows.Close()
		return 0, db.MapPgError(rErr)
	}
	rows.Close()

	for _, id := range ids {
		if err := r.InsertReservaEvento(ctx, tx, id, &pasajeroID, "hold_cancelado_cascada", "esperando_pasajero", "cancelada", "Cancelacion automatica al confirmar otra reserva", nil); err != nil {
			return 0, err
		}
	}
	if len(solicitudIDs) > 0 {
		if _, err := tx.Exec(ctx, `
			UPDATE solicitud_reserva
			SET estado = 'cancelada',
			    respuesta_at = NOW(),
			    motivo_respuesta = 'Pasajero confirmo otro viaje'
			WHERE id = ANY($1)`, solicitudIDs); err != nil {
			return 0, db.MapPgError(err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE solicitud_intento
			SET resultado = 'cancelada',
			    cuenta_para_limite = FALSE,
			    cancelacion_voluntaria_previa = TRUE,
			    motivo = 'Pasajero confirmo otro viaje',
			    finalizado_at = NOW()
			WHERE solicitud_id = ANY($1)
			  AND resultado = 'pendiente'`, solicitudIDs); err != nil {
			return 0, db.MapPgError(err)
		}
	}
	return len(ids), nil
}

const syncReservaSegmentosInsertSQL = `
		INSERT INTO reserva_segmento (reserva_id, segmento_id, asientos, precio_unitario)
		SELECT $1, vs.id, $5, $6
		FROM viaje_segmento vs
		WHERE vs.viaje_id = $2
		  AND COALESCE(vs.fraccion_inicio, 0) < $4
		  AND COALESCE(vs.fraccion_fin, 1) > $3`

// SyncReservaSegmentos regenera la asignacion en reserva_segmento para los
// viaje_segmento que se solapan con [fracStart, fracEnd].
func (r *Repository) SyncReservaSegmentos(
	ctx context.Context,
	tx pgx.Tx,
	reservaID, viajeID uuid.UUID,
	fracStart, fracEnd float64,
	seats int,
	unitPrice float64,
) error {
	if _, err := tx.Exec(ctx, `DELETE FROM reserva_segmento WHERE reserva_id = $1`, reservaID); err != nil {
		return db.MapPgError(err)
	}

	_, err := tx.Exec(ctx, syncReservaSegmentosInsertSQL,
		reservaID, viajeID, fracStart, fracEnd, seats, unitPrice)
	return db.MapPgError(err)
}

func (r *Repository) InsertReservaEvento(
	ctx context.Context,
	tx pgx.Tx,
	reservaID uuid.UUID,
	actorID *uuid.UUID,
	tipo, estadoAnterior, estadoNuevo, descripcion string,
	datos any,
) error {
	var datosJSON *string
	if datos != nil {
		raw, err := json.Marshal(datos)
		if err != nil {
			return err
		}
		s := string(raw)
		datosJSON = &s
	}

	_, err := tx.Exec(ctx, `
		INSERT INTO reserva_evento (
			reserva_id, actor_id, tipo, estado_anterior, estado_nuevo, descripcion, datos
		)
		VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, ''), NULLIF($6, ''), $7::jsonb)`,
		reservaID, actorID, tipo, estadoAnterior, estadoNuevo, descripcion, datosJSON)
	return db.MapPgError(err)
}

func (r *Repository) CountApprovedModification(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID, tipo string) (int, error) {
	var count int
	err := tx.QueryRow(ctx, `
		SELECT COUNT(*)::int
		FROM reserva_modificacion
		WHERE reserva_id = $1 AND tipo = $2 AND estado = 'aprobada'`, reservaID, tipo).Scan(&count)
	if err != nil {
		return 0, db.MapPgError(err)
	}
	return count, nil
}

func (r *Repository) InsertReservaModificacion(
	ctx context.Context,
	tx pgx.Tx,
	reservaID, usuarioID uuid.UUID,
	tipo string,
	valorAnterior, valorNuevo any,
	motivo string,
	diferenciaPrecio float64,
) (uuid.UUID, error) {
	prevRaw, err := json.Marshal(valorAnterior)
	if err != nil {
		return uuid.Nil, err
	}
	nextRaw, err := json.Marshal(valorNuevo)
	if err != nil {
		return uuid.Nil, err
	}

	var id uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO reserva_modificacion (
			reserva_id, usuario_id, tipo, valor_anterior, valor_nuevo, motivo,
			estado, requiere_aprobacion_conductor, requiere_aprobacion_pasajero,
			diferencia_precio, aceptado_pasajero_at, aprobado_por, aprobado_at
		)
		VALUES (
			$1, $2, $3, $4::jsonb, $5::jsonb, NULLIF($6, ''),
			'aprobada', FALSE, FALSE,
			$7, NOW(), $2, NOW()
		)
		RETURNING id`,
		reservaID, usuarioID, tipo, string(prevRaw), string(nextRaw),
		strings.TrimSpace(motivo), diferenciaPrecio,
	).Scan(&id)
	if err != nil {
		return uuid.Nil, db.MapPgError(err)
	}
	return id, nil
}

func (r *Repository) UpdateReservaFracciones(
	ctx context.Context,
	tx pgx.Tx,
	reservaID uuid.UUID,
	fracRecogida, fracDestino, distKm float64,
) error {
	_, err := tx.Exec(ctx, `
		UPDATE reserva
		SET fraccion_recogida = $2,
		    fraccion_destino = $3,
		    distancia_reservada_km = $4,
		    updated_at = NOW()
		WHERE id = $1`,
		reservaID, fracRecogida, fracDestino, distKm)
	return db.MapPgError(err)
}

func (r *Repository) UpdateReservaPickup(
	ctx context.Context,
	tx pgx.Tx,
	reservaID uuid.UUID,
	paradaID *uuid.UUID,
	pickup geo.Point,
	nombre string,
	fracRecogida, fracDestino, distKm, precioTotal float64,
) error {
	_, err := tx.Exec(ctx, `
		UPDATE reserva
		SET parada_recogida_id = COALESCE($2, parada_recogida_id),
		    punto_recogida = ST_SetSRID(ST_MakePoint($3::double precision, $4::double precision), 4326)::geography,
		    nombre_recogida = NULLIF($5, ''),
		    fraccion_recogida = $6,
		    fraccion_destino = $7,
		    distancia_reservada_km = $8,
		    precio_total = $9,
		    updated_at = NOW()
		WHERE id = $1`,
		reservaID, paradaID, pickup.Lng, pickup.Lat, strings.TrimSpace(nombre),
		fracRecogida, fracDestino, distKm, precioTotal)
	return db.MapPgError(err)
}

func (r *Repository) UpdateReservaDestination(
	ctx context.Context,
	tx pgx.Tx,
	reservaID uuid.UUID,
	paradaID *uuid.UUID,
	dropoff geo.Point,
	nombre string,
	fracRecogida, fracDestino, distKm, precioTotal float64,
) error {
	_, err := tx.Exec(ctx, `
		UPDATE reserva
		SET parada_destino_id = COALESCE($2, parada_destino_id),
		    punto_destino = ST_SetSRID(ST_MakePoint($3::double precision, $4::double precision), 4326)::geography,
		    nombre_destino = NULLIF($5, ''),
		    fraccion_recogida = $6,
		    fraccion_destino = $7,
		    distancia_reservada_km = $8,
		    precio_total = $9,
		    updated_at = NOW()
		WHERE id = $1`,
		reservaID, paradaID, dropoff.Lng, dropoff.Lat, strings.TrimSpace(nombre),
		fracRecogida, fracDestino, distKm, precioTotal)
	return db.MapPgError(err)
}

func (r *Repository) UpdateReservaSeats(
	ctx context.Context,
	tx pgx.Tx,
	reservaID uuid.UUID,
	newSeats int,
	precioTotal float64,
) error {
	_, err := tx.Exec(ctx, `
		UPDATE reserva
		SET asientos_reservados = $2,
		    precio_total = $3,
		    updated_at = NOW()
		WHERE id = $1`, reservaID, newSeats, precioTotal)
	return db.MapPgError(err)
}

type completedDigitalPayment struct {
	PagoID         uuid.UUID
	DigitalPlusWal float64
}

func (r *Repository) FindCompletedDigitalPayment(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) (*completedDigitalPayment, error) {
	const sql = `
		SELECT id, (monto_digital + monto_billetera)::double precision
		FROM pago
		WHERE reserva_id = $1
		  AND estado = 'pagado'
		  AND (monto_digital + monto_billetera) > 0
		ORDER BY created_at DESC
		LIMIT 1;`

	var out completedDigitalPayment
	err := tx.QueryRow(ctx, sql, reservaID).Scan(&out.PagoID, &out.DigitalPlusWal)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

type myReservationRow struct {
	ID                  string
	SolicitudID         *string
	Codigo              string
	ViajeID             string
	CodigoViaje         string
	Estado              string
	EstadoViaje         string
	SalidaProgramadaAt  time.Time
	InicioRealAt        *time.Time
	ConductorLat        *float64
	ConductorLng        *float64
	NombreRecogida      string
	NombreDestino       string
	RecogidaLat         *float64
	RecogidaLng         *float64
	DestinoLat          *float64
	DestinoLng          *float64
	DistanciaKm         float64
	AsientosReservados  int
	PrecioTotal         float64
	MetodoPago          string
	HoldExpiraAt        *time.Time
	CambiosRecogida     int
	CambiosDestino      int
	ConductorID         string
	ConductorNombre     string
	ConductorRating     float64
	ConductorViajes     int
	ConductorVerificado bool
	VehiculoResumen     string
}

const listMyReservationsSQL = `
		SELECT
			res.id::text,
			res.solicitud_id::text,
			res.codigo,
			res.viaje_id::text,
			v.codigo,
			res.estado,
			v.estado,
			v.salida_programada_at,
			v.inicio_real_at,
			ST_Y(v.ultima_ubicacion::geometry)::double precision,
			ST_X(v.ultima_ubicacion::geometry)::double precision,
			COALESCE(res.nombre_recogida, rt.origen_nombre),
			COALESCE(res.nombre_destino, rt.destino_nombre),
			ST_Y(res.punto_recogida::geometry)::double precision,
			ST_X(res.punto_recogida::geometry)::double precision,
			ST_Y(res.punto_destino::geometry)::double precision,
			ST_X(res.punto_destino::geometry)::double precision,
			res.distancia_reservada_km::double precision,
			res.asientos_reservados::int,
			res.precio_total::double precision,
			COALESCE(res.metodo_pago, 'efectivo'),
			res.hold_expira_at,
			(SELECT COUNT(*)::int FROM reserva_modificacion rm WHERE rm.reserva_id = res.id AND rm.tipo = 'recogida' AND rm.estado = 'aprobada'),
			(SELECT COUNT(*)::int FROM reserva_modificacion rm WHERE rm.reserva_id = res.id AND rm.tipo = 'destino' AND rm.estado = 'aprobada'),
			v.conductor_id::text,
			TRIM(concat_ws(' ', u.nombres, u.apellidos)),
			COALESCE(pc.calificacion_promedio, 5.0)::double precision,
			COALESCE(pc.total_viajes, 0)::int,
			u.identidad_verificada,
			CONCAT(veh.marca, ' ', veh.modelo, ' • ', veh.placa)
		FROM reserva res
		JOIN viaje v ON v.id = res.viaje_id
		JOIN ruta rt ON rt.id = v.ruta_id
		JOIN usuario u ON u.id = v.conductor_id
		LEFT JOIN perfil_conductor pc ON pc.usuario_id = u.id
		JOIN vehiculo veh ON veh.id = v.vehiculo_id
		WHERE res.pasajero_id = $1
		ORDER BY res.created_at DESC
		LIMIT 50;`

func (r *Repository) ListMyReservations(ctx context.Context, pasajeroID uuid.UUID) ([]myReservationRow, error) {
	rows, err := r.pool.Query(ctx, listMyReservationsSQL, pasajeroID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	out := []myReservationRow{}
	for rows.Next() {
		var row myReservationRow
		if err := rows.Scan(
			&row.ID, &row.SolicitudID, &row.Codigo, &row.ViajeID, &row.CodigoViaje,
			&row.Estado, &row.EstadoViaje, &row.SalidaProgramadaAt, &row.InicioRealAt,
			&row.ConductorLat, &row.ConductorLng,
			&row.NombreRecogida, &row.NombreDestino,
			&row.RecogidaLat, &row.RecogidaLng, &row.DestinoLat, &row.DestinoLng,
			&row.DistanciaKm, &row.AsientosReservados, &row.PrecioTotal,
			&row.MetodoPago,
			&row.HoldExpiraAt, &row.CambiosRecogida, &row.CambiosDestino,
			&row.ConductorID, &row.ConductorNombre, &row.ConductorRating,
			&row.ConductorViajes, &row.ConductorVerificado,
			&row.VehiculoResumen,
		); err != nil {
			return nil, db.MapPgError(err)
		}
		out = append(out, row)
	}
	return out, db.MapPgError(rows.Err())
}

func (r *Repository) ListMyPendingRequests(ctx context.Context, pasajeroID uuid.UUID) ([]PendingRequestItemDTO, error) {
	const sql = `
		SELECT
			sr.id::text,
			sr.viaje_id::text,
			v.codigo,
			TRIM(concat_ws(' ', u.nombres, u.apellidos)),
			rt.origen_nombre,
			rt.destino_nombre,
			COALESCE(sr.nombre_recogida, rt.origen_nombre),
			COALESCE(sr.nombre_destino, rt.destino_nombre),
			sr.asientos_solicitados::int,
			COALESCE(sr.metodo_pago, 'efectivo'),
			sr.estado,
			sr.intentos_consumidos::int,
			sr.expira_at,
			sr.motivo_respuesta
		FROM solicitud_reserva sr
		JOIN viaje v ON v.id = sr.viaje_id
		JOIN ruta rt ON rt.id = v.ruta_id
		JOIN usuario u ON u.id = v.conductor_id
		WHERE sr.pasajero_id = $1
		  AND sr.estado IN ('pendiente', 'rechazada', 'expirada')
		ORDER BY sr.created_at DESC
		LIMIT 30;`

	rows, err := r.pool.Query(ctx, sql, pasajeroID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	out := []PendingRequestItemDTO{}
	for rows.Next() {
		var (
			item     PendingRequestItemDTO
			expiraAt *time.Time
		)
		if err := rows.Scan(
			&item.ID, &item.ViajeID, &item.CodigoViaje, &item.ConductorNombre,
			&item.OrigenNombre, &item.DestinoNombre,
			&item.NombreRecogida, &item.NombreDestino,
			&item.Asientos, &item.MetodoPago, &item.Estado, &item.IntentosConsumidos,
			&expiraAt, &item.MotivoRespuesta,
		); err != nil {
			return nil, db.MapPgError(err)
		}
		item.MaxIntentos = maxAttemptsPerTrip
		if expiraAt != nil {
			formatted := expiraAt.Format(time.RFC3339)
			item.ExpiraAt = &formatted
			if item.Estado == "pendiente" {
				item.SegundosRestantes = secondsUntil(*expiraAt)
			}
		}
		out = append(out, item)
	}
	return out, db.MapPgError(rows.Err())
}

func (r *Repository) ConfigInt(ctx context.Context, clave string, fallback int) int {
	if r == nil || r.pool == nil {
		return fallback
	}
	var raw string
	err := r.pool.QueryRow(ctx, `SELECT valor::text FROM configuracion WHERE clave = $1`, clave).Scan(&raw)
	if err != nil {
		return fallback
	}
	var n int
	if err := json.Unmarshal([]byte(raw), &n); err == nil && n > 0 {
		return n
	}
	var s string
	if err := json.Unmarshal([]byte(raw), &s); err == nil {
		if parsed, convErr := strconv.Atoi(strings.TrimSpace(s)); convErr == nil && parsed > 0 {
			return parsed
		}
	}
	return fallback
}

func (r *Repository) ListActiveReservasForTripCancellation(ctx context.Context, tx pgx.Tx, viajeID uuid.UUID) ([]reservaCoreRow, error) {
	const sql = `
		SELECT
			id, codigo, viaje_id, pasajero_id, solicitud_id,
			parada_recogida_id, parada_destino_id,
			fraccion_recogida::double precision, fraccion_destino::double precision,
			distancia_reservada_km::double precision, asientos_reservados, estado,
			precio_original::double precision, precio_total::double precision,
			moneda_id, hold_expira_at, pasajero_confirmo_at,
			COALESCE(nombre_recogida, ''), COALESCE(nombre_destino, ''),
			ST_Y(punto_recogida::geometry)::double precision,
			ST_X(punto_recogida::geometry)::double precision,
			ST_Y(punto_destino::geometry)::double precision,
			ST_X(punto_destino::geometry)::double precision
		FROM reserva
		WHERE viaje_id = $1
		  AND estado IN ('esperando_pasajero', 'confirmada', 'en_curso')
		FOR UPDATE;`

	rows, err := tx.Query(ctx, sql, viajeID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	var out []reservaCoreRow
	for rows.Next() {
		var item reservaCoreRow
		if err := rows.Scan(
			&item.ID, &item.Codigo, &item.ViajeID, &item.PasajeroID, &item.SolicitudID,
			&item.ParadaRecogidaID, &item.ParadaDestinoID,
			&item.FraccionRecogida, &item.FraccionDestino,
			&item.DistanciaReservadaKm, &item.AsientosReservados, &item.Estado,
			&item.PrecioOriginal, &item.PrecioTotal,
			&item.MonedaID, &item.HoldExpiraAt, &item.PasajeroConfirmoAt,
			&item.NombreRecogida, &item.NombreDestino,
			&item.PickupLat, &item.PickupLng, &item.DropoffLat, &item.DropoffLng,
		); err != nil {
			return nil, db.MapPgError(err)
		}
		out = append(out, item)
	}
	return out, db.MapPgError(rows.Err())
}

func (r *Repository) CancelPendingSolicitudesByTrip(ctx context.Context, tx pgx.Tx, viajeID uuid.UUID, reason string) error {
	rows, err := tx.Query(ctx, `
		UPDATE solicitud_reserva
		SET estado = 'cancelada',
		    respuesta_at = NOW(),
		    motivo_respuesta = COALESCE(NULLIF($2, ''), 'Viaje cancelado por el conductor')
		WHERE viaje_id = $1 AND estado = 'pendiente'
		RETURNING id`, viajeID, reason)
	if err != nil {
		return db.MapPgError(err)
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if sErr := rows.Scan(&id); sErr != nil {
			rows.Close()
			return db.MapPgError(sErr)
		}
		ids = append(ids, id)
	}
	if rErr := rows.Err(); rErr != nil {
		rows.Close()
		return db.MapPgError(rErr)
	}
	rows.Close()

	if len(ids) > 0 {
		_, err = tx.Exec(ctx, `
			UPDATE solicitud_intento
			SET resultado = 'cancelada',
			    cuenta_para_limite = FALSE,
			    motivo = COALESCE(NULLIF($2, ''), 'Viaje cancelado por el conductor'),
			    finalizado_at = NOW()
			WHERE solicitud_id = ANY($1) AND resultado = 'pendiente'`, ids, reason)
		return db.MapPgError(err)
	}
	return nil
}

func (r *Repository) CompleteEarlyReserva(
	ctx context.Context,
	tx pgx.Tx,
	reservaID uuid.UUID,
	dropoff geo.Point,
	newFrac, newDistKm, newPrice float64,
) error {
	_, err := tx.Exec(ctx, `
		UPDATE reserva
		SET estado = 'completada',
		    finalizacion_anticipada = TRUE,
		    punto_descenso_real = ST_SetSRID(ST_MakePoint($2::double precision, $3::double precision), 4326)::geography,
		    fraccion_destino = $4,
		    distancia_real_km = $5,
		    precio_total = $6,
		    descendido_at = NOW(),
		    updated_at = NOW()
		WHERE id = $1`,
		reservaID, dropoff.Lng, dropoff.Lat, newFrac, newDistKm, newPrice)
	return db.MapPgError(err)
}

func (r *Repository) MarkReservaBoarded(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) error {
	_, err := tx.Exec(ctx, `
		UPDATE reserva
		SET estado = 'en_curso',
		    recogido_at = NOW(),
		    updated_at = NOW()
		WHERE id = $1`, reservaID)
	return db.MapPgError(err)
}

func (r *Repository) MarkReservaCompleted(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) error {
	_, err := tx.Exec(ctx, `
		UPDATE reserva
		SET estado = 'completada',
		    distancia_real_km = COALESCE(distancia_real_km, distancia_reservada_km),
		    descendido_at = COALESCE(descendido_at, NOW()),
		    updated_at = NOW()
		WHERE id = $1`, reservaID)
	return db.MapPgError(err)
}
