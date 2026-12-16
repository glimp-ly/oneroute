package searchbookings

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

const (
	defaultSearchLimit = 20
	maxSearchLimit     = 50
	defaultHoldSeconds = 60
	maxAttemptsPerTrip = 3
	maxPointNameLength = 180
	delayedCreditHours = 24
	limaTimezone       = "America/Lima"
)

// PointInput representa un punto geografico enviado por el cliente.
type PointInput struct {
	Lat    float64 `json:"lat"`
	Lng    float64 `json:"lng"`
	Nombre string  `json:"nombre"`
}

func (p PointInput) ToGeo() geo.Point {
	return geo.Point{Lat: p.Lat, Lng: p.Lng}
}

func (p PointInput) Validate(prefix string, requireName bool) map[string]string {
	errs := map[string]string{}
	if math.IsNaN(p.Lat) || math.IsInf(p.Lat, 0) || p.Lat < -90 || p.Lat > 90 || p.Lat == 0 {
		errs[prefix+".lat"] = "La latitud debe ser una coordenada WGS84 valida."
	}
	if math.IsNaN(p.Lng) || math.IsInf(p.Lng, 0) || p.Lng < -180 || p.Lng > 180 || p.Lng == 0 {
		errs[prefix+".lng"] = "La longitud debe ser una coordenada WGS84 valida."
	}
	trimmed := strings.TrimSpace(p.Nombre)
	if requireName && trimmed == "" {
		errs[prefix+".nombre"] = "El nombre del punto es obligatorio."
	}
	if len(trimmed) > maxPointNameLength {
		errs[prefix+".nombre"] = fmt.Sprintf("El nombre no puede superar %d caracteres.", maxPointNameLength)
	}
	return errs
}

// SearchTripsQuery agrupa los parametros de GET /trips/search.
type SearchTripsQuery struct {
	HasSpatial bool
	OriginLat  float64
	OriginLng  float64
	DestLat    float64
	DestLng    float64
	Seats      int
	Date       string
	Page       int
	Limit      int
}

// ParseSearchTripsQuery extrae y valida los query params de busqueda.
func ParseSearchTripsQuery(r *http.Request) (SearchTripsQuery, error) {
	q := r.URL.Query()
	out := SearchTripsQuery{
		Seats: 1,
		Page:  1,
		Limit: defaultSearchLimit,
	}

	details := map[string]string{}

	if rawSeats := strings.TrimSpace(q.Get("seats")); rawSeats != "" {
		v, err := strconv.Atoi(rawSeats)
		if err != nil || v <= 0 || v > 10 {
			details["seats"] = "Debe ser un entero positivo entre 1 y 10."
		} else {
			out.Seats = v
		}
	}
	if rawPage := strings.TrimSpace(q.Get("page")); rawPage != "" {
		v, err := strconv.Atoi(rawPage)
		if err != nil || v <= 0 {
			details["page"] = "Debe ser un entero mayor o igual a 1."
		} else {
			out.Page = v
		}
	}
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		v, err := strconv.Atoi(rawLimit)
		if err != nil || v <= 0 || v > maxSearchLimit {
			details["limit"] = fmt.Sprintf("Debe estar entre 1 y %d.", maxSearchLimit)
		} else {
			out.Limit = v
		}
	}

	rawOLat := strings.TrimSpace(q.Get("origin_lat"))
	rawOLng := strings.TrimSpace(q.Get("origin_lng"))
	rawDLat := strings.TrimSpace(q.Get("dest_lat"))
	rawDLng := strings.TrimSpace(q.Get("dest_lng"))
	anyCoord := rawOLat != "" || rawOLng != "" || rawDLat != "" || rawDLng != ""
	allCoords := rawOLat != "" && rawOLng != "" && rawDLat != "" && rawDLng != ""

	if anyCoord && !allCoords {
		details["coordinates"] = "Debes enviar origin_lat, origin_lng, dest_lat y dest_lng juntos."
	} else if allCoords {
		oLat, err1 := strconv.ParseFloat(rawOLat, 64)
		oLng, err2 := strconv.ParseFloat(rawOLng, 64)
		dLat, err3 := strconv.ParseFloat(rawDLat, 64)
		dLng, err4 := strconv.ParseFloat(rawDLng, 64)
		if err1 != nil || oLat < -90 || oLat > 90 || math.IsNaN(oLat) || math.IsInf(oLat, 0) {
			details["origin_lat"] = "Latitud de origen invalida."
		}
		if err2 != nil || oLng < -180 || oLng > 180 || math.IsNaN(oLng) || math.IsInf(oLng, 0) {
			details["origin_lng"] = "Longitud de origen invalida."
		}
		if err3 != nil || dLat < -90 || dLat > 90 || math.IsNaN(dLat) || math.IsInf(dLat, 0) {
			details["dest_lat"] = "Latitud de destino invalida."
		}
		if err4 != nil || dLng < -180 || dLng > 180 || math.IsNaN(dLng) || math.IsInf(dLng, 0) {
			details["dest_lng"] = "Longitud de destino invalida."
		}
		if len(details) == 0 {
			out.HasSpatial = true
			out.OriginLat = oLat
			out.OriginLng = oLng
			out.DestLat = dLat
			out.DestLng = dLng
		}
	}

	if rawDate := strings.TrimSpace(q.Get("date")); rawDate != "" {
		if _, err := time.Parse("2006-01-02", rawDate); err != nil {
			details["date"] = "Formato esperado YYYY-MM-DD."
		} else {
			out.Date = rawDate
		}
	}

	if len(details) > 0 {
		return SearchTripsQuery{}, httpx.Validation("Parametros de busqueda invalidos.", details)
	}
	return out, nil
}

func (q SearchTripsQuery) Offset() int {
	return (q.Page - 1) * q.Limit
}

// TripDriverDTO resume datos publicos del conductor.
type TripDriverDTO struct {
	ID         string  `json:"id"`
	Nombre     string  `json:"nombre"`
	Rating     float64 `json:"rating"`
	TotalTrips int     `json:"total_viajes"`
	Verificado bool    `json:"verificado"`
}

// TripVehicleDTO resume datos publicos del vehiculo.
type TripVehicleDTO struct {
	Marca       string   `json:"marca"`
	Modelo      string   `json:"modelo"`
	Anio        *int     `json:"anio,omitempty"`
	Color       string   `json:"color"`
	Placa       string   `json:"placa"`
	Capacidad   int      `json:"capacidad"`
	Comodidades []string `json:"comodidades"`
}

// SearchTripItem representa un resultado de GET /trips/search.
type SearchTripItem struct {
	RutaOperativaGeoJSON  json.RawMessage `json:"ruta_operativa_geojson,omitempty"`
	ViajeID               string          `json:"viaje_id"`
	Codigo                string          `json:"codigo"`
	Estado                string          `json:"estado"`
	OrigenNombre          string          `json:"origen_nombre"`
	DestinoNombre         string          `json:"destino_nombre"`
	SalidaProgramadaAt    string          `json:"salida_programada_at"`
	CapacidadTotal        int             `json:"capacidad_total"`
	AsientosDisponibles   int             `json:"asientos_disponibles"`
	TipoTarifa            string          `json:"tipo_tarifa"`
	TarifaKm              float64         `json:"tarifa_km"`
	PrecioAsientoCompleto float64         `json:"precio_asiento_completo"`
	PrecioUnitarioTramo   float64         `json:"precio_unitario_tramo"`
	PrecioEstimadoTramo   float64         `json:"precio_estimado_tramo"`
	DistanciaTramoKm      float64         `json:"distancia_tramo_km"`
	DistanciaTotalKm      float64         `json:"distancia_total_km"`
	DesvioRecogidaKm      float64         `json:"desvio_recogida_km"`
	DesvioDestinoKm       float64         `json:"desvio_destino_km"`
	DesvioMaximoKm        float64         `json:"desvio_maximo_km"`
	AceptaReservas        bool            `json:"acepta_reservas"`
	AceptacionAutomatica  bool            `json:"aceptacion_automatica"`
	GPSConfiable          bool            `json:"gps_confiable"`
	EquipajePermitido     string          `json:"equipaje_permitido"`
	Conductor             TripDriverDTO   `json:"conductor"`
	Vehiculo              TripVehicleDTO  `json:"vehiculo"`
}

// TripStopDTO describe una parada operativa del viaje.
type TripStopDTO struct {
	ID                   string  `json:"id"`
	Orden                int     `json:"orden"`
	Tipo                 string  `json:"tipo"`
	Nombre               string  `json:"nombre"`
	Lat                  float64 `json:"lat"`
	Lng                  float64 `json:"lng"`
	FraccionRuta         float64 `json:"fraccion_ruta"`
	DistanciaAcumuladaKm float64 `json:"distancia_acumulada_km"`
	DesvioKm             float64 `json:"desvio_km"`
}

// TripSegmentDTO describe un segmento del viaje y su ocupacion actual.
type TripSegmentDTO struct {
	ID                  string  `json:"id"`
	Orden               int     `json:"orden"`
	FraccionInicio      float64 `json:"fraccion_inicio"`
	FraccionFin         float64 `json:"fraccion_fin"`
	DistanciaKm         float64 `json:"distancia_km"`
	Capacidad           int     `json:"capacidad"`
	AsientosOcupados    int     `json:"asientos_ocupados"`
	AsientosDisponibles int     `json:"asientos_disponibles"`
	PrecioPorAsiento    float64 `json:"precio_por_asiento"`
}

// TripDetailResponse representa GET /trips/{id}.
type TripDetailResponse struct {
	ViajeID               string           `json:"viaje_id"`
	Codigo                string           `json:"codigo"`
	Estado                string           `json:"estado"`
	OrigenNombre          string           `json:"origen_nombre"`
	DestinoNombre         string           `json:"destino_nombre"`
	SalidaProgramadaAt    string           `json:"salida_programada_at"`
	CapacidadTotal        int              `json:"capacidad_total"`
	AsientosDisponibles   int              `json:"asientos_disponibles"`
	TipoTarifa            string           `json:"tipo_tarifa"`
	TarifaKm              float64          `json:"tarifa_km"`
	PrecioAsientoCompleto float64          `json:"precio_asiento_completo"`
	DesvioMaximoKm        float64          `json:"desvio_maximo_km"`
	DistanciaOperativaKm  float64          `json:"distancia_operativa_km"`
	AceptaReservas        bool             `json:"acepta_reservas"`
	AceptacionAutomatica  bool             `json:"aceptacion_automatica"`
	GPSConfiable          bool             `json:"gps_confiable"`
	FraccionAvanceRuta    float64          `json:"fraccion_avance_ruta"`
	EquipajePermitido     string           `json:"equipaje_permitido"`
	ReglasAbordo          []string         `json:"reglas_abordo"`
	Observaciones         string           `json:"observaciones"`
	IntentosConsumidos    int              `json:"intentos_consumidos"`
	MaxIntentos           int              `json:"max_intentos"`
	Conductor             TripDriverDTO    `json:"conductor"`
	Vehiculo              TripVehicleDTO   `json:"vehiculo"`
	Paradas               []TripStopDTO    `json:"paradas"`
	Segmentos             []TripSegmentDTO `json:"segmentos"`
	RutaOperativaGeoJSON  json.RawMessage  `json:"ruta_operativa_geojson,omitempty"`
}

// QuoteRequest es el payload de POST /trips/{id}/quote.
type QuoteRequest struct {
	Recogida PointInput `json:"recogida"`
	Destino  PointInput `json:"destino"`
	Asientos int        `json:"asientos"`
}

func (r QuoteRequest) Validate() error {
	errs := map[string]string{}
	for k, v := range r.Recogida.Validate("recogida", false) {
		errs[k] = v
	}
	for k, v := range r.Destino.Validate("destino", false) {
		errs[k] = v
	}
	if r.Asientos <= 0 || r.Asientos > 10 {
		errs["asientos"] = "La cantidad de asientos debe estar entre 1 y 10."
	}
	if len(errs) > 0 {
		return httpx.Validation("Datos de cotizacion invalidos.", errs)
	}
	return nil
}

// QuoteResponse es la respuesta de POST /trips/{id}/quote.
type QuoteResponse struct {
	ViajeID             string  `json:"viaje_id"`
	FraccionRecogida    float64 `json:"fraccion_recogida"`
	FraccionDestino     float64 `json:"fraccion_destino"`
	DesvioRecogidaKm    float64 `json:"desvio_recogida_km"`
	DesvioDestinoKm     float64 `json:"desvio_destino_km"`
	DistanciaTramoKm    float64 `json:"distancia_tramo_km"`
	AsientosDisponibles int     `json:"asientos_disponibles"`
	PrecioUnitario      float64 `json:"precio_unitario"`
	PrecioTotal         float64 `json:"precio_total"`
	Moneda              string  `json:"moneda"`
	AceptacionAuto      bool    `json:"aceptacion_automatica"`
}

// NormalizeAgreedPaymentMethod validates and normalizes the passenger's chosen P2P payment method.
// Empty input defaults to "efectivo".
func NormalizeAgreedPaymentMethod(raw string) (string, bool) {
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

// CreateRequestInput es el payload de POST /trips/{id}/requests.
type CreateRequestInput struct {
	Recogida   PointInput `json:"recogida"`
	Destino    PointInput `json:"destino"`
	Asientos   int        `json:"asientos"`
	MetodoPago string     `json:"metodo_pago,omitempty"`
}

func (r CreateRequestInput) Validate() error {
	errs := map[string]string{}
	for k, v := range r.Recogida.Validate("recogida", false) {
		errs[k] = v
	}
	for k, v := range r.Destino.Validate("destino", false) {
		errs[k] = v
	}
	if r.Asientos <= 0 || r.Asientos > 10 {
		errs["asientos"] = "La cantidad de asientos debe estar entre 1 y 10."
	}
	if _, ok := NormalizeAgreedPaymentMethod(r.MetodoPago); !ok {
		errs["metodo_pago"] = "Metodo de pago invalido. Usa efectivo, yape, plin, bim u otros."
	}
	if len(errs) > 0 {
		return httpx.Validation("Datos de solicitud invalidos.", errs)
	}
	return nil
}

// CreateRequestResponse es la respuesta de POST /trips/{id}/requests.
type CreateRequestResponse struct {
	SolicitudID        string  `json:"solicitud_id"`
	ReservaID          *string `json:"reserva_id,omitempty"`
	CodigoReserva      *string `json:"codigo_reserva,omitempty"`
	ViajeID            string  `json:"viaje_id"`
	EstadoSolicitud    string  `json:"estado_solicitud"`
	EstadoReserva      *string `json:"estado_reserva,omitempty"`
	ModoAceptacion     string  `json:"modo_aceptacion"`
	AutoAceptada       bool    `json:"auto_aceptada"`
	Asientos           int     `json:"asientos"`
	DistanciaTramoKm   float64 `json:"distancia_tramo_km"`
	PrecioTotal        float64 `json:"precio_total"`
	MetodoPago         string  `json:"metodo_pago"`
	IntentosConsumidos int     `json:"intentos_consumidos"`
	MaxIntentos        int     `json:"max_intentos"`
	ExpiraAt           string  `json:"expira_at"`
	SegundosRestantes  int     `json:"segundos_restantes"`
}

// CancelRequestResponse es la respuesta de DELETE /requests/{id}.
type CancelRequestResponse struct {
	ID                 string `json:"id"`
	Estado             string `json:"estado"`
	CuentaParaLimite   bool   `json:"cuenta_para_limite"`
	IntentosConsumidos int    `json:"intentos_consumidos"`
}

// ConfirmReservationResponse es la respuesta de POST /reservations/{id}/confirm.
type ConfirmReservationResponse struct {
	ReservaID           string  `json:"reserva_id"`
	Codigo              string  `json:"codigo"`
	ViajeID             string  `json:"viaje_id"`
	Estado              string  `json:"estado"`
	AsientosReservados  int     `json:"asientos_reservados"`
	PrecioTotal         float64 `json:"precio_total"`
	MetodoPago          string  `json:"metodo_pago"`
	PasajeroConfirmoAt  string  `json:"pasajero_confirmo_at"`
	SolicitudesCerradas int     `json:"solicitudes_cerradas"`
	RetencionesCerradas int     `json:"retenciones_cerradas"`
}

// ReservationItemDTO describe una reserva en GET /reservations/mine.
type ReservationItemDTO struct {
	ID                 string        `json:"id"`
	SolicitudID        *string       `json:"solicitud_id,omitempty"`
	Codigo             string        `json:"codigo"`
	ViajeID            string        `json:"viaje_id"`
	CodigoViaje        string        `json:"codigo_viaje"`
	Estado             string        `json:"estado"`
	EstadoViaje        string        `json:"estado_viaje"`
	SalidaProgramadaAt string        `json:"salida_programada_at"`
	InicioRealAt       *string       `json:"inicio_real_at,omitempty"`
	ConductorLat       *float64      `json:"conductor_lat,omitempty"`
	ConductorLng       *float64      `json:"conductor_lng,omitempty"`
	NombreRecogida     string        `json:"nombre_recogida"`
	NombreDestino      string        `json:"nombre_destino"`
	RecogidaLat        *float64      `json:"recogida_lat,omitempty"`
	RecogidaLng        *float64      `json:"recogida_lng,omitempty"`
	DestinoLat         *float64      `json:"destino_lat,omitempty"`
	DestinoLng         *float64      `json:"destino_lng,omitempty"`
	DistanciaKm        float64       `json:"distancia_reservada_km"`
	AsientosReservados int           `json:"asientos_reservados"`
	PrecioTotal        float64       `json:"precio_total"`
	MetodoPago         string        `json:"metodo_pago"`
	HoldExpiraAt       *string       `json:"hold_expira_at,omitempty"`
	SegundosRestantes  int           `json:"segundos_restantes"`
	CambiosRecogida    int           `json:"cambios_recogida_usados"`
	CambiosDestino     int           `json:"cambios_destino_usados"`
	Conductor          TripDriverDTO `json:"conductor"`
	VehiculoResumen    string        `json:"vehiculo_resumen"`
}

// PendingRequestItemDTO describe una solicitud activa/reciente del pasajero en GET /reservations/mine.
type PendingRequestItemDTO struct {
	ID                 string  `json:"id"`
	ViajeID            string  `json:"viaje_id"`
	CodigoViaje        string  `json:"codigo_viaje"`
	ConductorNombre    string  `json:"conductor_nombre"`
	OrigenNombre       string  `json:"origen_nombre"`
	DestinoNombre      string  `json:"destino_nombre"`
	NombreRecogida     string  `json:"nombre_recogida"`
	NombreDestino      string  `json:"nombre_destino"`
	Asientos           int     `json:"asientos_solicitados"`
	MetodoPago         string  `json:"metodo_pago"`
	Estado             string  `json:"estado"`
	IntentosConsumidos int     `json:"intentos_consumidos"`
	MaxIntentos        int     `json:"max_intentos"`
	ExpiraAt           *string `json:"expira_at,omitempty"`
	SegundosRestantes  int     `json:"segundos_restantes"`
	MotivoRespuesta    *string `json:"motivo_respuesta,omitempty"`
}

// MyBookingsResponse representa GET /reservations/mine.
type MyBookingsResponse struct {
	Reservas              []ReservationItemDTO    `json:"reservas"`
	SolicitudesPendientes []PendingRequestItemDTO `json:"solicitudes_pendientes"`
}

// ModifyPointRequest es el payload de modify-pickup y modify-destination.
type ModifyPointRequest struct {
	Punto  PointInput `json:"punto"`
	Motivo string     `json:"motivo"`
}

func (r ModifyPointRequest) Validate(field string) error {
	errs := r.Punto.Validate(field, false)
	if len(errs) > 0 {
		return httpx.Validation("Datos de modificacion invalidos.", errs)
	}
	return nil
}

// ModifySeatsRequest es el payload de modify-seats.
type ModifySeatsRequest struct {
	Asientos int    `json:"asientos"`
	Motivo   string `json:"motivo"`
}

func (r ModifySeatsRequest) Validate() error {
	if r.Asientos <= 0 || r.Asientos > 10 {
		return httpx.Validation("Datos de modificacion invalidos.", map[string]string{
			"asientos": "La cantidad de asientos debe estar entre 1 y 10.",
		})
	}
	return nil
}

// ModifyReservationResponse es la respuesta de los endpoints modify-*.
type ModifyReservationResponse struct {
	ReservaID            string  `json:"reserva_id"`
	TipoModificacion     string  `json:"tipo_modificacion"`
	NombreRecogida       string  `json:"nombre_recogida"`
	NombreDestino        string  `json:"nombre_destino"`
	AsientosReservados   int     `json:"asientos_reservados"`
	DistanciaReservadaKm float64 `json:"distancia_reservada_km"`
	PrecioAnterior       float64 `json:"precio_anterior"`
	PrecioNuevo          float64 `json:"precio_nuevo"`
	DiferenciaPrecio     float64 `json:"diferencia_precio"`
	CreditoDiferido24h   bool    `json:"credito_diferido_24h"`
	ReembolsoInmediato   bool    `json:"reembolso_inmediato"`
}
