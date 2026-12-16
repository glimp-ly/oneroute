// Package routes_trips implementa el Modulo 2: rutas base, polilineas OSRM y
// gestion de viajes del conductor (publicar, pausar reservas, aceptar o
// rechazar solicitudes y cancelar).
package routestrips

import (
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

func trimSpace(s string) string { return strings.TrimSpace(s) }

const (
	maxWaypoints        = 8
	maxPreviewWaypoints = 32
	minDeviationKm      = 0.0
	maxDeviationKm      = 10.0
	maxPointNameLength  = 180

	defaultPage  = 1
	defaultLimit = 20
	maxLimit     = 50

	minCapacidad    = 1
	maxCapacidad    = 6
	maxPrecioPEN    = 500.0
	maxReglasAbordo = 10
	minTarifaKmPEN  = 0.01
	minMotivoLen    = 10
	maxMotivoLen    = 500
	maxAnticipacion = 30 * 24 * time.Hour
)

// Tipos de tarifa aceptados por el CHECK de viaje.
const (
	tarifaPorAsiento = "por_asiento"
	tarifaPorKm      = "por_km"
)

// estadosViaje son los estados aceptados por el CHECK de viaje.
var estadosViaje = []string{"publicado", "en_curso", "completado", "cancelado"}

// Tipos de parada aceptados por el CHECK de viaje_parada.
const (
	paradaTipoOrigen  = "origen"
	paradaTipoDestino = "destino"
	paradaTipoBase    = "parada_base"
)

// Tipos de punto de ruta aceptados por el CHECK de ruta_punto.
const (
	puntoTipoOrigen  = "origen"
	puntoTipoDestino = "destino"
	puntoTipoParada  = "parada"
)

// PointDTO es un par de coordenadas con nombre opcional, tal como lo envia la app.
type PointDTO struct {
	Lat    float64 `json:"lat"`
	Lng    float64 `json:"lng"`
	Nombre string  `json:"nombre,omitempty"`
}

// ToGeo convierte el DTO al tipo compartido de geo.
func (p PointDTO) ToGeo() geo.Point {
	return geo.Point{Lat: p.Lat, Lng: p.Lng}
}

// PreviewRouteRequest es el cuerpo de POST /routes/preview.
type PreviewRouteRequest struct {
	Origen    PointDTO   `json:"origen"`
	Destino   PointDTO   `json:"destino"`
	Waypoints []PointDTO `json:"waypoints,omitempty"`
}

// Validate comprueba el request antes de llamar al proveedor de ruteo.
func (r PreviewRouteRequest) Validate() error {
	details := map[string]string{}

	if err := validateCoordinate(r.Origen); err != nil {
		details["origen"] = err.Error()
	}
	if err := validateCoordinate(r.Destino); err != nil {
		details["destino"] = err.Error()
	}
	if len(r.Waypoints) > maxPreviewWaypoints {
		details["waypoints"] = "No se permiten más de 32 puntos intermedios."
	}
	for i, wp := range r.Waypoints {
		if err := validateCoordinate(wp); err != nil {
			details["waypoints"] = err.Error()
			_ = i
			break
		}
	}
	if len(details) == 0 && sameCoordinate(r.Origen, r.Destino) {
		details["destino"] = "El destino debe ser distinto del origen."
	}

	if len(details) > 0 {
		return httpx.Validation("Los datos enviados no son validos.", details)
	}
	return nil
}

// PreviewRouteResponse es la respuesta de POST /routes/preview.
type PreviewRouteResponse struct {
	GeoJSON     json.RawMessage `json:"geojson"`
	DistanciaKm float64         `json:"distancia_km"`
	DuracionMin int             `json:"duracion_min"`
}

// CreateRouteRequest es el cuerpo de POST /routes.
type CreateRouteRequest struct {
	Nombre      string     `json:"nombre"`
	Descripcion *string    `json:"descripcion,omitempty"`
	Origen      PointDTO   `json:"origen"`
	Destino     PointDTO   `json:"destino"`
	Paradas     []PointDTO `json:"paradas,omitempty"`
}

// Validate comprueba el request de creacion de ruta.
func (r CreateRouteRequest) Validate() error {
	details := map[string]string{}

	switch nombre := trimSpace(r.Nombre); {
	case nombre == "":
		details["nombre"] = "El nombre de la ruta es obligatorio."
	case len(nombre) > 150:
		details["nombre"] = "El nombre no puede superar los 150 caracteres."
	}

	if err := validateCoordinate(r.Origen); err != nil {
		details["origen"] = err.Error()
	}
	if err := validateCoordinate(r.Destino); err != nil {
		details["destino"] = err.Error()
	}
	if trimSpace(r.Origen.Nombre) == "" {
		details["origen.nombre"] = "El nombre del punto de origen es obligatorio."
	}
	if trimSpace(r.Destino.Nombre) == "" {
		details["destino.nombre"] = "El nombre del punto de destino es obligatorio."
	}
	if len(r.Paradas) > maxWaypoints {
		details["paradas"] = "No se permiten mas de 8 paradas."
	}
	for _, parada := range r.Paradas {
		if err := validateCoordinate(parada); err != nil {
			details["paradas"] = err.Error()
			break
		}
	}
	if _, ok := details["origen"]; !ok {
		if _, ok := details["destino"]; !ok && sameCoordinate(r.Origen, r.Destino) {
			details["destino"] = "El destino debe ser distinto del origen."
		}
	}

	if len(details) > 0 {
		return httpx.Validation("Los datos enviados no son validos.", details)
	}
	return nil
}

// RoutePointResponse es un punto de la ruta con su posicion calculada por PostGIS.
type RoutePointResponse struct {
	ID                   string  `json:"id"`
	Orden                int     `json:"orden"`
	Nombre               *string `json:"nombre,omitempty"`
	Tipo                 string  `json:"tipo"`
	FraccionRuta         float64 `json:"fraccion_ruta"`
	DistanciaAcumuladaKm float64 `json:"distancia_acumulada_km"`
}

// CreateRouteResponse es la respuesta de POST /routes.
type CreateRouteResponse struct {
	ID            string               `json:"id"`
	Nombre        string               `json:"nombre"`
	OrigenNombre  string               `json:"origen_nombre"`
	DestinoNombre string               `json:"destino_nombre"`
	DistanciaKm   float64              `json:"distancia_km"`
	DuracionMin   int                  `json:"duracion_min"`
	Puntos        []RoutePointResponse `json:"puntos"`
	GeoJSON       json.RawMessage      `json:"geojson"`
	CreatedAt     string               `json:"created_at"`
}

// RouteSummaryResponse es una ruta en el listado del conductor.
type RouteSummaryResponse struct {
	ID            string  `json:"id"`
	Nombre        string  `json:"nombre"`
	Descripcion   *string `json:"descripcion,omitempty"`
	OrigenNombre  string  `json:"origen_nombre"`
	DestinoNombre string  `json:"destino_nombre"`
	DistanciaKm   float64 `json:"distancia_km"`
	TotalPuntos   int     `json:"total_puntos"`
	CreatedAt     string  `json:"created_at"`
}

// CreateTripRequest es el cuerpo de POST /trips.
//
// tarifa_km no es obligatorio cuando la tarifa es por asiento: se completa con
// la referencia tarifa.referencial_por_km_pen de la tabla configuracion, porque
// la columna viaje.tarifa_km es NOT NULL.
type CreateTripRequest struct {
	RutaID                string    `json:"ruta_id"`
	VehiculoID            string    `json:"vehiculo_id"`
	SalidaProgramadaAt    string    `json:"salida_programada_at"`
	SalidaInmediata       bool      `json:"salida_inmediata,omitempty"`
	UbicacionConductor    *PointDTO `json:"ubicacion_conductor,omitempty"`
	CapacidadTotal        int       `json:"capacidad_total"`
	TipoTarifa            string    `json:"tipo_tarifa"`
	PrecioAsientoCompleto *float64  `json:"precio_asiento_completo,omitempty"`
	TarifaKm              *float64  `json:"tarifa_km,omitempty"`
	DesvioMaximoKm        *float64  `json:"desvio_maximo_km,omitempty"`
	EquipajePermitido     *string   `json:"equipaje_permitido,omitempty"`
	ReglasAbordo          []string  `json:"reglas_abordo,omitempty"`
	AceptaReservas        *bool     `json:"acepta_reservas,omitempty"`
	AceptacionAutomatica  *bool     `json:"aceptacion_automatica,omitempty"`
	Observaciones         *string   `json:"observaciones,omitempty"`
}

// Validate comprueba el request de publicacion de viaje antes de tocar la base.
// Las reglas que ya valida la base (conductor aprobado, vehiculo propio y
// aprobado, capacidad del vehiculo y un solo viaje activo) no se repiten aqui.
func (r CreateTripRequest) Validate(ahora time.Time) error {
	details := map[string]string{}

	if _, err := uuid.Parse(r.RutaID); err != nil {
		details["ruta_id"] = "Debe ser un identificador valido."
	}
	if _, err := uuid.Parse(r.VehiculoID); err != nil {
		details["vehiculo_id"] = "Debe ser un identificador valido."
	}

	if !r.SalidaInmediata && strings.TrimSpace(r.SalidaProgramadaAt) != "" {
		salida, err := time.Parse(time.RFC3339, strings.TrimSpace(r.SalidaProgramadaAt))
		switch {
		case err != nil:
			details["salida_programada_at"] = "Debe tener formato RFC3339, por ejemplo 2026-12-15T07:30:00-05:00."
		case !salida.After(ahora):
			details["salida_programada_at"] = "La hora de salida debe ser futura."
		case salida.After(ahora.Add(maxAnticipacion)):
			details["salida_programada_at"] = "La salida no puede programarse con mas de 30 dias de anticipacion."
		}
	}

	if r.UbicacionConductor != nil {
		if err := validateCoordinate(*r.UbicacionConductor); err != nil {
			details["ubicacion_conductor"] = err.Error()
		}
	}

	if r.CapacidadTotal < minCapacidad || r.CapacidadTotal > maxCapacidad {
		details["capacidad_total"] = "La capacidad debe estar entre 1 y 6 asientos."
	}

	switch r.TipoTarifa {
	case tarifaPorAsiento:
		if r.PrecioAsientoCompleto == nil || *r.PrecioAsientoCompleto <= 0 {
			details["precio_asiento_completo"] = "Con tarifa por asiento el precio debe ser mayor que cero."
		}
	case tarifaPorKm:
		if r.TarifaKm == nil || *r.TarifaKm <= 0 {
			details["tarifa_km"] = "Con tarifa por kilometro la tarifa debe ser mayor que cero."
		}
	default:
		details["tipo_tarifa"] = "Debe ser por_asiento o por_km."
	}

	if r.PrecioAsientoCompleto != nil && *r.PrecioAsientoCompleto > maxPrecioPEN {
		details["precio_asiento_completo"] = "El precio por asiento no puede superar S/ 500.00."
	}
	if r.TarifaKm != nil && *r.TarifaKm > maxPrecioPEN {
		details["tarifa_km"] = "La tarifa por kilometro no puede superar S/ 500.00."
	}
	if r.DesvioMaximoKm != nil && (*r.DesvioMaximoKm < minDeviationKm || *r.DesvioMaximoKm > maxDeviationKm) {
		details["desvio_maximo_km"] = "El desvio maximo debe estar entre 0 y 10 kilometros."
	}
	if len(r.ReglasAbordo) > maxReglasAbordo {
		details["reglas_abordo"] = "No se permiten mas de 10 reglas a bordo."
	}

	if len(details) > 0 {
		return httpx.Validation("Los datos enviados no son validos.", details)
	}
	return nil
}

// CreateTripResponse es la respuesta de POST /trips.
type CreateTripResponse struct {
	ID                    string   `json:"id"`
	Codigo                string   `json:"codigo"`
	Estado                string   `json:"estado"`
	RutaID                string   `json:"ruta_id"`
	VehiculoID            string   `json:"vehiculo_id"`
	SalidaProgramadaAt    string   `json:"salida_programada_at"`
	InicioRealAt          *string  `json:"inicio_real_at,omitempty"`
	CapacidadTotal        int      `json:"capacidad_total"`
	TipoTarifa            string   `json:"tipo_tarifa"`
	PrecioAsientoCompleto *float64 `json:"precio_asiento_completo,omitempty"`
	TarifaKm              float64  `json:"tarifa_km"`
	DesvioMaximoKm        float64  `json:"desvio_maximo_km"`
	DistanciaOperativaKm  float64  `json:"distancia_operativa_km"`
	AceptaReservas        bool     `json:"acepta_reservas"`
	AceptacionAutomatica  bool     `json:"aceptacion_automatica"`
	TotalParadas          int      `json:"total_paradas"`
	CreatedAt             string   `json:"created_at"`
}

// DriverTripResponse es un viaje en el listado del conductor.
type DriverTripResponse struct {
	ID                    string   `json:"id"`
	Codigo                string   `json:"codigo"`
	Estado                string   `json:"estado"`
	RutaID                string   `json:"ruta_id"`
	RutaNombre            string   `json:"ruta_nombre"`
	OrigenNombre          string   `json:"origen_nombre"`
	DestinoNombre         string   `json:"destino_nombre"`
	SalidaProgramadaAt    string   `json:"salida_programada_at"`
	InicioRealAt          *string  `json:"inicio_real_at,omitempty"`
	CapacidadTotal        int      `json:"capacidad_total"`
	AsientosOcupados      int      `json:"asientos_ocupados"`
	AsientosDisponibles   int      `json:"asientos_disponibles"`
	TipoTarifa            string   `json:"tipo_tarifa"`
	PrecioAsientoCompleto *float64 `json:"precio_asiento_completo,omitempty"`
	TarifaKm              float64  `json:"tarifa_km"`
	DistanciaOperativaKm  float64  `json:"distancia_operativa_km"`
	AceptaReservas        bool     `json:"acepta_reservas"`
	AceptacionAutomatica  bool     `json:"aceptacion_automatica"`
	GPSConfiable          bool     `json:"gps_confiable"`
	SolicitudesPendientes int      `json:"solicitudes_pendientes"`
	ConductorLat          *float64 `json:"conductor_lat,omitempty"`
	ConductorLng          *float64 `json:"conductor_lng,omitempty"`
	OrigenLat             *float64 `json:"origen_lat,omitempty"`
	OrigenLng             *float64 `json:"origen_lng,omitempty"`
	DestinoLat            *float64 `json:"destino_lat,omitempty"`
	DestinoLng            *float64 `json:"destino_lng,omitempty"`
	CreatedAt             string   `json:"created_at"`
}

// ListDriverTripsQuery son los filtros de GET /trips/mine/driver.
type ListDriverTripsQuery struct {
	Estado string
	Page   int
	Limit  int
}

// Normalize aplica los valores por defecto y los topes de paginacion.
func (q *ListDriverTripsQuery) Normalize() {
	if q.Page < 1 {
		q.Page = defaultPage
	}
	if q.Limit < 1 {
		q.Limit = defaultLimit
	}
	if q.Limit > maxLimit {
		q.Limit = maxLimit
	}
}

// Offset traduce la pagina a un desplazamiento SQL.
func (q ListDriverTripsQuery) Offset() int {
	return (q.Page - 1) * q.Limit
}

// Validate comprueba que el estado pedido sea uno de los del CHECK de viaje.
func (q ListDriverTripsQuery) Validate() error {
	if q.Estado == "" {
		return nil
	}
	for _, estado := range estadosViaje {
		if q.Estado == estado {
			return nil
		}
	}
	return httpx.Validation("Los datos enviados no son validos.", map[string]string{
		"estado": "Debe ser publicado, en_curso, completado o cancelado.",
	})
}

// EstadoFiltro devuelve el estado como puntero para el SQL, o nil si no se filtra.
func (q ListDriverTripsQuery) EstadoFiltro() *string {
	if q.Estado == "" {
		return nil
	}
	estado := q.Estado
	return &estado
}

// ToggleAcceptingRequest es el cuerpo de PATCH /trips/{id}/accepting.
type ToggleAcceptingRequest struct {
	AceptaReservas       *bool `json:"acepta_reservas,omitempty"`
	AceptacionAutomatica *bool `json:"aceptacion_automatica,omitempty"`
}

// Validate exige que al menos una bandera venga en el cuerpo.
func (r ToggleAcceptingRequest) Validate() error {
	if r.AceptaReservas == nil && r.AceptacionAutomatica == nil {
		return httpx.Validation("Los datos enviados no son validos.", map[string]string{
			"acepta_reservas": "Envia acepta_reservas o aceptacion_automatica.",
		})
	}
	return nil
}

// ToggleAcceptingResponse es la respuesta de PATCH /trips/{id}/accepting.
type ToggleAcceptingResponse struct {
	ID                   string `json:"id"`
	Codigo               string `json:"codigo"`
	Estado               string `json:"estado"`
	AceptaReservas       bool   `json:"acepta_reservas"`
	AceptacionAutomatica bool   `json:"aceptacion_automatica"`
}

// PendingRequestResponse es una solicitud pendiente de respuesta del conductor.
type PendingRequestResponse struct {
	ID                  string  `json:"id"`
	PasajeroID          string  `json:"pasajero_id"`
	PasajeroNombre      string  `json:"pasajero_nombre"`
	AsientosSolicitados int     `json:"asientos_solicitados"`
	MetodoPago          string  `json:"metodo_pago"`
	NombreRecogida      *string `json:"nombre_recogida,omitempty"`
	NombreDestino       *string `json:"nombre_destino,omitempty"`
	IntentosConsumidos  int     `json:"intentos_consumidos"`
	ExpiraAt            *string `json:"expira_at,omitempty"`
	SegundosRestantes   int     `json:"segundos_restantes"`
	CreatedAt           string  `json:"created_at"`
}

// CancelTripRequest es el cuerpo de POST /trips/{id}/cancel.
type CancelTripRequest struct {
	Motivo string `json:"motivo"`
}

// Validate exige un motivo util para el pasajero afectado.
func (r CancelTripRequest) Validate() error {
	motivo := trimSpace(r.Motivo)
	switch {
	case motivo == "":
		return httpx.Validation("Los datos enviados no son validos.", map[string]string{
			"motivo": "El motivo de cancelacion es obligatorio.",
		})
	case len(motivo) < minMotivoLen:
		return httpx.Validation("Los datos enviados no son validos.", map[string]string{
			"motivo": "El motivo debe tener al menos 10 caracteres.",
		})
	case len(motivo) > maxMotivoLen:
		return httpx.Validation("Los datos enviados no son validos.", map[string]string{
			"motivo": "El motivo no puede superar los 500 caracteres.",
		})
	}
	return nil
}

// CancelTripResponse es la respuesta de POST /trips/{id}/cancel.
type CancelTripResponse struct {
	ID                   string  `json:"id"`
	Codigo               string  `json:"codigo"`
	Estado               string  `json:"estado"`
	MotivoCancelacion    string  `json:"motivo_cancelacion"`
	CanceladoAt          string  `json:"cancelado_at"`
	ReservasCanceladas   int     `json:"reservas_canceladas"`
	ReembolsosProcesados int     `json:"reembolsos_procesados"`
	MontoReembolsado     float64 `json:"monto_reembolsado"`
}

// AcceptRequestResponse es la respuesta de POST /requests/{id}/accept.
type AcceptRequestResponse struct {
	ReservaID          string  `json:"reserva_id"`
	Codigo             string  `json:"codigo"`
	SolicitudID        string  `json:"solicitud_id"`
	ViajeID            string  `json:"viaje_id"`
	PasajeroID         string  `json:"pasajero_id"`
	Estado             string  `json:"estado"`
	AsientosReservados int     `json:"asientos_reservados"`
	PrecioTotal        float64 `json:"precio_total"`
	HoldExpiraAt       string  `json:"hold_expira_at"`
	SegundosRestantes  int     `json:"segundos_restantes"`
}

// RejectRequestRequest es el cuerpo de POST /requests/{id}/reject.
type RejectRequestRequest struct {
	Motivo string `json:"motivo"`
}

// Validate exige un motivo breve pero util para el pasajero.
func (r RejectRequestRequest) Validate() error {
	motivo := trimSpace(r.Motivo)
	switch {
	case motivo == "":
		return httpx.Validation("Los datos enviados no son validos.", map[string]string{
			"motivo": "El motivo del rechazo es obligatorio.",
		})
	case len(motivo) > maxMotivoLen:
		return httpx.Validation("Los datos enviados no son validos.", map[string]string{
			"motivo": "El motivo no puede superar los 500 caracteres.",
		})
	}
	return nil
}

// RejectRequestResponse es la respuesta de POST /requests/{id}/reject.
type RejectRequestResponse struct {
	SolicitudID string `json:"solicitud_id"`
	Estado      string `json:"estado"`
	Motivo      string `json:"motivo"`
}

// ListRoutesQuery son los parametros de paginacion de GET /routes/mine.
type ListRoutesQuery struct {
	Page  int
	Limit int
}

// Normalize aplica los valores por defecto y los topes de paginacion.
func (q *ListRoutesQuery) Normalize() {
	if q.Page < 1 {
		q.Page = defaultPage
	}
	if q.Limit < 1 {
		q.Limit = defaultLimit
	}
	if q.Limit > maxLimit {
		q.Limit = maxLimit
	}
}

// Offset traduce la pagina a un desplazamiento SQL.
func (q ListRoutesQuery) Offset() int {
	return (q.Page - 1) * q.Limit
}

func validateCoordinate(p PointDTO) error {
	switch {
	case math.IsNaN(p.Lat) || math.IsInf(p.Lat, 0) || p.Lat < -90 || p.Lat > 90:
		return errInvalidLatitude
	case math.IsNaN(p.Lng) || math.IsInf(p.Lng, 0) || p.Lng < -180 || p.Lng > 180:
		return errInvalidLongitude
	case p.Lat == 0 && p.Lng == 0:
		return errMissingCoordinate
	case len(p.Nombre) > maxPointNameLength:
		return errNameTooLong
	default:
		return nil
	}
}

// sameCoordinate detecta origen y destino identicos con tolerancia de ~1 metro.
func sameCoordinate(a, b PointDTO) bool {
	const tolerance = 0.00001
	return absFloat(a.Lat-b.Lat) < tolerance && absFloat(a.Lng-b.Lng) < tolerance
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
