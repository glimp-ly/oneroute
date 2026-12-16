package routestrips

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

func normalizeAgreedPaymentMethod(raw string) (string, bool) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	if norm == "" {
		return "efectivo", true
	}
	switch norm {
	case "efectivo", "yape", "plin", "bim", "otros":
		return norm, true
	default:
		return "", false
	}
}

const (
	routeRequestEstadoAbierta    = "abierta"
	routeRequestEstadoCompletada = "completada"
	routeRequestEstadoCancelada  = "cancelada"

	routeRequestPassengerEsperando = "esperando"
	routeRequestPassengerAceptado  = "aceptado"
	routeRequestPassengerCancelado = "cancelado"

	defaultRouteRequestRadiusKm = 1.5
	maxRouteRequestRadiusKm     = 50.0
	maxEquipajeLen              = 60
	maxObservacionesLen         = 500
	renumberOffset              = 100000
)

// CreateRouteRequestDTO es el cuerpo de POST /route-requests.
type CreateRouteRequestDTO struct {
	Origen            PointDTO  `json:"origen"`
	Destino           PointDTO  `json:"destino"`
	Asientos          int       `json:"asientos"`
	MetodoPago        string    `json:"metodo_pago,omitempty"`
	DesvioMaximoKm    *float64  `json:"desvio_maximo_km,omitempty"`
	PuntoModificacion *PointDTO `json:"punto_modificacion,omitempty"`
	SalidaDeseadaAt   *string   `json:"salida_deseada_at,omitempty"`
	Observaciones     *string   `json:"observaciones,omitempty"`
}

// Validate normaliza los valores por defecto y valida la publicacion de demanda.
func (r *CreateRouteRequestDTO) Validate() error {
	details := map[string]string{}

	if r.Asientos == 0 {
		r.Asientos = 1
	}
	if r.Asientos < minCapacidad || r.Asientos > maxCapacidad {
		details["asientos"] = "La cantidad de asientos debe estar entre 1 y 6."
	}
	if method, ok := normalizeAgreedPaymentMethod(r.MetodoPago); !ok {
		details["metodo_pago"] = "Metodo de pago invalido. Usa efectivo, yape, plin, bim u otros."
	} else {
		r.MetodoPago = method
	}

	if r.DesvioMaximoKm == nil {
		def := desvioDefaultFallback
		r.DesvioMaximoKm = &def
	} else if *r.DesvioMaximoKm < minDeviationKm || *r.DesvioMaximoKm > maxDeviationKm {
		details["desvio_maximo_km"] = "El desvio maximo debe estar entre 0 y 10 kilometros."
	}

	if err := validateCoordinate(r.Origen); err != nil {
		details["origen"] = err.Error()
	}
	if err := validateCoordinate(r.Destino); err != nil {
		details["destino"] = err.Error()
	}
	if _, ok := details["origen"]; !ok {
		if _, ok := details["destino"]; !ok && sameCoordinate(r.Origen, r.Destino) {
			details["destino"] = "El destino debe ser distinto del origen."
		}
	}

	if r.PuntoModificacion != nil {
		if err := validateCoordinate(*r.PuntoModificacion); err != nil {
			details["punto_modificacion"] = err.Error()
		}
	}

	if r.SalidaDeseadaAt != nil && trimSpace(*r.SalidaDeseadaAt) != "" {
		if _, err := time.Parse(time.RFC3339, trimSpace(*r.SalidaDeseadaAt)); err != nil {
			details["salida_deseada_at"] = "Debe tener formato RFC3339, por ejemplo 2026-12-15T07:30:00-05:00."
		}
	}

	if r.Observaciones != nil && len(trimSpace(*r.Observaciones)) > maxObservacionesLen {
		details["observaciones"] = "Las observaciones no pueden superar los 500 caracteres."
	}

	if len(details) > 0 {
		return httpx.Validation("Los datos enviados no son validos.", details)
	}
	return nil
}

// JoinRouteRequestDTO es el cuerpo de POST /route-requests/{id}/join.
type JoinRouteRequestDTO struct {
	Asientos          int       `json:"asientos"`
	MetodoPago        string    `json:"metodo_pago,omitempty"`
	PuntoRecogida     *PointDTO `json:"punto_recogida,omitempty"`
	PuntoDestino      *PointDTO `json:"punto_destino,omitempty"`
	PuntoModificacion *PointDTO `json:"punto_modificacion,omitempty"`
}

// Validate normaliza los valores por defecto y valida la union a una solicitud de ruta.
func (r *JoinRouteRequestDTO) Validate() error {
	details := map[string]string{}

	if r.Asientos == 0 {
		r.Asientos = 1
	}
	if r.Asientos < minCapacidad || r.Asientos > maxCapacidad {
		details["asientos"] = "La cantidad de asientos debe estar entre 1 y 6."
	}
	if method, ok := normalizeAgreedPaymentMethod(r.MetodoPago); !ok {
		details["metodo_pago"] = "Metodo de pago invalido. Usa efectivo, yape, plin, bim u otros."
	} else {
		r.MetodoPago = method
	}

	if r.PuntoRecogida != nil {
		if err := validateCoordinate(*r.PuntoRecogida); err != nil {
			details["punto_recogida"] = err.Error()
		}
	}
	if r.PuntoDestino != nil {
		if err := validateCoordinate(*r.PuntoDestino); err != nil {
			details["punto_destino"] = err.Error()
		}
	}
	if r.PuntoRecogida != nil && r.PuntoDestino != nil {
		if _, ok := details["punto_recogida"]; !ok {
			if _, ok := details["punto_destino"]; !ok && sameCoordinate(*r.PuntoRecogida, *r.PuntoDestino) {
				details["punto_destino"] = "El destino debe ser distinto del punto de recogida."
			}
		}
	}
	if r.PuntoModificacion != nil {
		if err := validateCoordinate(*r.PuntoModificacion); err != nil {
			details["punto_modificacion"] = err.Error()
		}
	}

	if len(details) > 0 {
		return httpx.Validation("Los datos enviados no son validos.", details)
	}
	return nil
}

// AcceptRouteRequestDTO es el cuerpo de POST /route-requests/{id}/accept.
type AcceptRouteRequestDTO struct {
	VehiculoID          string    `json:"vehiculo_id"`
	CapacidadDisponible int       `json:"capacidad_disponible"`
	DesvioMaximoKm      *float64  `json:"desvio_maximo_km,omitempty"`
	TipoTarifa          string    `json:"tipo_tarifa"`
	TarifaKm            *float64  `json:"tarifa_km,omitempty"`
	PrecioAsiento       *float64  `json:"precio_asiento,omitempty"`
	SalidaProgramadaAt  *string   `json:"salida_programada_at,omitempty"`
	UbicacionConductor  *PointDTO `json:"ubicacion_conductor,omitempty"`
	EquipajePermitido   *string   `json:"equipaje_permitido,omitempty"`
	Observaciones       *string   `json:"observaciones,omitempty"`
}

// Validate comprueba los parametros del conductor al tomar una solicitud de ruta.
func (r *AcceptRouteRequestDTO) Validate(ahora time.Time) error {
	details := map[string]string{}

	if _, err := uuid.Parse(trimSpace(r.VehiculoID)); err != nil {
		details["vehiculo_id"] = "Debe ser un identificador valido."
	}
	if r.CapacidadDisponible < minCapacidad || r.CapacidadDisponible > maxCapacidad {
		details["capacidad_disponible"] = "La capacidad disponible debe estar entre 1 y 6 asientos."
	}
	if r.DesvioMaximoKm != nil && (*r.DesvioMaximoKm < minDeviationKm || *r.DesvioMaximoKm > maxDeviationKm) {
		details["desvio_maximo_km"] = "El desvio maximo debe estar entre 0 y 10 kilometros."
	}

	if trimSpace(r.TipoTarifa) == "" {
		r.TipoTarifa = tarifaPorKm
	}
	switch r.TipoTarifa {
	case tarifaPorKm:
		if r.TarifaKm != nil && (*r.TarifaKm <= 0 || *r.TarifaKm > maxPrecioPEN) {
			details["tarifa_km"] = "La tarifa por kilometro debe ser mayor que cero y hasta S/ 500.00."
		}
	case tarifaPorAsiento:
		if r.PrecioAsiento == nil || *r.PrecioAsiento <= 0 || *r.PrecioAsiento > maxPrecioPEN {
			details["precio_asiento"] = "Con tarifa por asiento el precio debe ser mayor que cero y hasta S/ 500.00."
		}
	default:
		details["tipo_tarifa"] = "Debe ser por_km o por_asiento."
	}

	if r.SalidaProgramadaAt != nil && trimSpace(*r.SalidaProgramadaAt) != "" {
		salida, err := time.Parse(time.RFC3339, trimSpace(*r.SalidaProgramadaAt))
		switch {
		case err != nil:
			details["salida_programada_at"] = "Debe tener formato RFC3339, por ejemplo 2026-12-15T07:30:00-05:00."
		case !salida.After(ahora.Add(2 * time.Minute)):
			details["salida_programada_at"] = "La hora de salida debe ser futura (al menos 2 minutos)."
		case salida.After(ahora.Add(maxAnticipacion)):
			details["salida_programada_at"] = "La salida no puede programarse con mas de 30 dias de anticipacion."
		}
	}

	if r.UbicacionConductor != nil {
		if err := validateCoordinate(*r.UbicacionConductor); err != nil {
			details["ubicacion_conductor"] = err.Error()
		}
	}

	if r.EquipajePermitido != nil && len(trimSpace(*r.EquipajePermitido)) > maxEquipajeLen {
		details["equipaje_permitido"] = "El equipaje permitido no puede superar los 60 caracteres."
	}
	if r.Observaciones != nil && len(trimSpace(*r.Observaciones)) > maxObservacionesLen {
		details["observaciones"] = "Las observaciones no pueden superar los 500 caracteres."
	}

	if len(details) > 0 {
		return httpx.Validation("Los datos enviados no son validos.", details)
	}
	return nil
}

// ListRouteRequestsQuery agrupa los filtros de GET /route-requests.
type ListRouteRequestsQuery struct {
	Mine           bool
	OriginLat      *float64
	OriginLng      *float64
	DestLat        *float64
	DestLng        *float64
	DriverPathEWKT string
	RadiusKm       float64
	Page           int
	Limit          int
}

// Validate comprueba las coordenadas opcionales y normaliza paginacion y radio.
func (q *ListRouteRequestsQuery) Validate() error {
	details := map[string]string{}

	if (q.OriginLat != nil) != (q.OriginLng != nil) {
		details["origin"] = "Envia tanto origin_lat como origin_lng."
	} else if q.OriginLat != nil {
		if err := validateCoordinate(PointDTO{Lat: *q.OriginLat, Lng: *q.OriginLng}); err != nil {
			details["origin"] = err.Error()
		}
	}

	if (q.DestLat != nil) != (q.DestLng != nil) {
		details["dest"] = "Envia tanto dest_lat como dest_lng."
	} else if q.DestLat != nil {
		if err := validateCoordinate(PointDTO{Lat: *q.DestLat, Lng: *q.DestLng}); err != nil {
			details["dest"] = err.Error()
		}
	}

	if q.RadiusKm <= 0 {
		q.RadiusKm = defaultRouteRequestRadiusKm
	} else if q.RadiusKm > maxRouteRequestRadiusKm {
		q.RadiusKm = maxRouteRequestRadiusKm
	}

	if q.Page < 1 {
		q.Page = defaultPage
	}
	if q.Limit < 1 {
		q.Limit = defaultLimit
	}
	if q.Limit > maxLimit {
		q.Limit = maxLimit
	}

	if len(details) > 0 {
		return httpx.Validation("Los datos enviados no son validos.", details)
	}
	return nil
}

// Offset traduce la pagina a desplazamiento SQL.
func (q ListRouteRequestsQuery) Offset() int {
	return (q.Page - 1) * q.Limit
}

// RouteRequestPassengerDTO describe un pasajero dentro de la cola de una solicitud de ruta.
type RouteRequestPassengerDTO struct {
	ID                  string    `json:"id"`
	PasajeroID          string    `json:"pasajero_id"`
	Nombre              string    `json:"nombre"`
	NumeroOrden         int       `json:"numero_orden"`
	EsCreador           bool      `json:"es_creador"`
	AsientosSolicitados int       `json:"asientos_solicitados"`
	MetodoPago          string    `json:"metodo_pago"`
	NombreRecogida      string    `json:"nombre_recogida"`
	PuntoRecogida       *PointDTO `json:"punto_recogida,omitempty"`
	NombreDestino       string    `json:"nombre_destino"`
	PuntoDestino        *PointDTO `json:"punto_destino,omitempty"`
	PuntoModificacion   *PointDTO `json:"punto_modificacion,omitempty"`
	NombreModificacion  string    `json:"nombre_modificacion,omitempty"`
	FraccionRuta        float64   `json:"fraccion_ruta"`
	DesvioBaseKm        float64   `json:"desvio_base_km"`
	Estado              string    `json:"estado"`
	ViajeID             *string   `json:"viaje_id,omitempty"`
	ReservaID           *string   `json:"reserva_id,omitempty"`
	CreatedAt           string    `json:"created_at"`
}

// RouteRequestSummaryDTO es la vista detallada/resumen de una solicitud de ruta.
type RouteRequestSummaryDTO struct {
	ID                string                     `json:"id"`
	Codigo            string                     `json:"codigo"`
	CreadorID         string                     `json:"creador_id"`
	CreadorNombre     string                     `json:"creador_nombre"`
	OrigenNombre      string                     `json:"origen_nombre"`
	DestinoNombre     string                     `json:"destino_nombre"`
	Origen            PointDTO                   `json:"origen"`
	Destino           PointDTO                   `json:"destino"`
	DistanciaBaseKm   float64                    `json:"distancia_base_km"`
	DistanciaActualKm float64                    `json:"distancia_actual_km"`
	DesvioMaximoKm    float64                    `json:"desvio_maximo_km"`
	SalidaDeseadaAt   *string                    `json:"salida_deseada_at,omitempty"`
	Observaciones     *string                    `json:"observaciones,omitempty"`
	Estado            string                     `json:"estado"`
	TotalEsperando    int                        `json:"total_esperando"`
	AsientosEsperando int                        `json:"asientos_esperando"`
	MiOrden           *int                       `json:"mi_orden,omitempty"`
	MiEstado          *string                    `json:"mi_estado,omitempty"`
	MiReservaID       *string                    `json:"mi_reserva_id,omitempty"`
	MiViajeID         *string                    `json:"mi_viaje_id,omitempty"`
	GeoJSONActual     json.RawMessage            `json:"geojson_actual"`
	Pasajeros         []RouteRequestPassengerDTO `json:"pasajeros"`
	CreatedAt         string                     `json:"created_at"`
	UpdatedAt         string                     `json:"updated_at"`
}

// AcceptRouteRequestResultDTO es la respuesta de POST /route-requests/{id}/accept.
type AcceptRouteRequestResultDTO struct {
	ViajeID                string                     `json:"viaje_id"`
	CodigoViaje            string                     `json:"codigo_viaje"`
	EstadoViaje            string                     `json:"estado_viaje"`
	SalidaProgramadaAt     string                     `json:"salida_programada_at"`
	InicioRealAt           *string                    `json:"inicio_real_at,omitempty"`
	SolicitudRutaID        string                     `json:"solicitud_ruta_id"`
	EstadoSolicitudRuta    string                     `json:"estado_solicitud_ruta"`
	AsientosTomados        int                        `json:"asientos_tomados"`
	PasajerosAceptados     []RouteRequestPassengerDTO `json:"pasajeros_aceptados"`
	PasajerosOmitidos      []RouteRequestPassengerDTO `json:"pasajeros_omitidos"`
	PasajerosRestantes     int                        `json:"pasajeros_restantes"`
	TotalEsperandoRestante int                        `json:"total_esperando_restante"`
	GeoJSONOperativa       json.RawMessage            `json:"geojson_operativa"`
}
