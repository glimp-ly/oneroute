// Package activegps implementa el Modulo 4: seguimiento GPS de viajes activos,
// llegada y abordaje, no-show, finalizacion anticipada, cancelaciones, enlaces
// de seguimiento publicos y calificaciones.
package activegps

import (
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

const (
	maxGPSBatchSize        = 500
	maxPrecisionMetros     = 100000.0
	maxVelocidadKmh        = 500.0
	maxRumboGrados         = 360.0
	maxNivelBateria        = 100
	maxMinutosExtension    = 30
	maxEtiquetasCalif      = 5
	maxLongitudEtiqueta    = 30
	maxLongitudComentario  = 1000
	maxLongitudObservacion = 500
	maxLongitudMotivo      = 100
	maxPropinaPEN          = 1000.0
	defaultMinutosVigencia = 1440
	maxMinutosVigencia     = 10080
)

// PointInput es un par de coordenadas WGS84 enviado por la aplicacion.
type PointInput struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// ToGeo convierte el DTO al tipo compartido de geo.
func (p PointInput) ToGeo() geo.Point {
	return geo.Point{Lat: p.Lat, Lng: p.Lng}
}

// Validate comprueba que el punto este dentro de los limites WGS84.
func (p PointInput) Validate(field string) error {
	details := map[string]string{}
	if msg := validarCoordenada(p.Lat, p.Lng); msg != "" {
		details[field] = msg
	}
	if len(details) > 0 {
		return httpx.Validation("Las coordenadas enviadas no son validas.", details)
	}
	return nil
}

// StartTripResponse es la respuesta de POST /trips/{id}/start.
type StartTripResponse struct {
	ViajeID    uuid.UUID `json:"viaje_id"`
	Estado     string    `json:"estado"`
	IniciadoAt time.Time `json:"iniciado_at"`
}

// GpsPointInput es un punto GPS del lote enviado por el conductor.
type GpsPointInput struct {
	ClientEventID           uuid.UUID `json:"client_event_id"`
	Lat                     float64   `json:"lat"`
	Lng                     float64   `json:"lng"`
	PrecisionMetros         *float64  `json:"precision_metros,omitempty"`
	VelocidadKmh            *float64  `json:"velocidad_kmh,omitempty"`
	Rumbo                   *float64  `json:"rumbo,omitempty"`
	NivelBateria            *int      `json:"nivel_bateria,omitempty"`
	EsSincronizacionOffline bool      `json:"es_sincronizacion_offline,omitempty"`
	RegistradoAt            time.Time `json:"registrado_at"`
}

// ToGeo convierte el punto GPS al tipo compartido de geo.
func (p GpsPointInput) ToGeo() geo.Point {
	return geo.Point{Lat: p.Lat, Lng: p.Lng}
}

// Validate comprueba un punto GPS antes de persistirlo.
func (p GpsPointInput) Validate(index int) error {
	details := map[string]string{}
	pref := "puntos[" + itoa(index) + "]"

	if p.ClientEventID == uuid.Nil {
		details[pref+".client_event_id"] = "El identificador de evento del cliente es obligatorio."
	}
	if msg := validarCoordenada(p.Lat, p.Lng); msg != "" {
		details[pref+".ubicacion"] = msg
	}
	if p.RegistradoAt.IsZero() {
		details[pref+".registrado_at"] = "La fecha de registro del punto es obligatoria."
	} else if p.RegistradoAt.After(time.Now().Add(5 * time.Minute)) {
		details[pref+".registrado_at"] = "La fecha de registro no puede estar en el futuro."
	}
	if p.PrecisionMetros != nil && (*p.PrecisionMetros < 0 || *p.PrecisionMetros > maxPrecisionMetros) {
		details[pref+".precision_metros"] = "La precision debe estar entre 0 y 100000 metros."
	}
	if p.VelocidadKmh != nil && (*p.VelocidadKmh < 0 || *p.VelocidadKmh > maxVelocidadKmh) {
		details[pref+".velocidad_kmh"] = "La velocidad debe estar entre 0 y 500 km/h."
	}
	if p.Rumbo != nil && (*p.Rumbo < 0 || *p.Rumbo > maxRumboGrados) {
		details[pref+".rumbo"] = "El rumbo debe estar entre 0 y 360 grados."
	}
	if p.NivelBateria != nil && (*p.NivelBateria < 0 || *p.NivelBateria > maxNivelBateria) {
		details[pref+".nivel_bateria"] = "El nivel de bateria debe estar entre 0 y 100."
	}

	if len(details) > 0 {
		return httpx.Validation("El punto GPS contiene datos invalidos.", details)
	}
	return nil
}

// GpsBatchRequest es el cuerpo de POST /trips/{id}/gps.
type GpsBatchRequest struct {
	Puntos []GpsPointInput `json:"puntos"`
}

// Validate comprueba el lote completo de puntos GPS.
func (r GpsBatchRequest) Validate() error {
	if len(r.Puntos) == 0 {
		return httpx.Validation("El lote debe contener al menos un punto GPS.", map[string]string{"puntos": "Lista vacia."})
	}
	if len(r.Puntos) > maxGPSBatchSize {
		return httpx.Validation("El lote excede el tamano permitido.", map[string]string{"puntos": "Maximo 500 puntos por lote."})
	}
	for i, punto := range r.Puntos {
		if err := punto.Validate(i); err != nil {
			return err
		}
	}
	return nil
}

// GpsPointDTO representa la ultima ubicacion conocida del viaje.
type GpsPointDTO struct {
	Lat            float64   `json:"lat"`
	Lng            float64   `json:"lng"`
	FraccionAvance float64   `json:"fraccion_avance"`
	RegistradoAt   time.Time `json:"registrado_at"`
}

// GpsIngestResponse es la respuesta de POST /trips/{id}/gps.
type GpsIngestResponse struct {
	Recibidos       int         `json:"recibidos"`
	Insertados      int         `json:"insertados"`
	Duplicados      int         `json:"duplicados"`
	UltimaUbicacion GpsPointDTO `json:"ultima_ubicacion"`
	GPSConfiable    bool        `json:"gps_confiable"`
}

// CompleteTripResponse es la respuesta de POST /trips/{id}/complete.
type CompleteTripResponse struct {
	ViajeID             uuid.UUID `json:"viaje_id"`
	Estado              string    `json:"estado"`
	FinalizadoAt        time.Time `json:"finalizado_at"`
	ReservasCompletadas int       `json:"reservas_completadas"`
}

// ArrivalResponse es la respuesta de arrived y extend-wait.
type ArrivalResponse struct {
	ReservaID           uuid.UUID `json:"reserva_id"`
	LlegadaConductorAt  time.Time `json:"llegada_conductor_at"`
	VencimientoEsperaAt time.Time `json:"vencimiento_espera_at"`
	EsperaMinutos       int       `json:"espera_minutos"`
}

// ExtendWaitRequest es el cuerpo de POST /reservations/{id}/extend-wait.
type ExtendWaitRequest struct {
	MinutosExtra int `json:"minutos_extra"`
}

// Validate comprueba que la extension este en el rango permitido.
func (r ExtendWaitRequest) Validate() error {
	if r.MinutosExtra < 1 || r.MinutosExtra > maxMinutosExtension {
		return httpx.Validation("La extension de la espera no es valida.", map[string]string{
			"minutos_extra": "Debe estar entre 1 y 30 minutos.",
		})
	}
	return nil
}

// NoShowRequest es el cuerpo de POST /reservations/{id}/no-show.
type NoShowRequest struct {
	Observaciones string `json:"observaciones,omitempty"`
}

// Validate limita el tamano de las observaciones.
func (r NoShowRequest) Validate() error {
	if len(r.Observaciones) > maxLongitudObservacion {
		return httpx.Validation("Las observaciones son demasiado largas.", map[string]string{
			"observaciones": "Maximo 500 caracteres.",
		})
	}
	return nil
}

// NoShowResponse es la respuesta de POST /reservations/{id}/no-show.
type NoShowResponse struct {
	ReservaID       uuid.UUID `json:"reserva_id"`
	Estado          string    `json:"estado"`
	MarcadoAt       time.Time `json:"marcado_at"`
	SinCobroDigital bool      `json:"sin_cobro_digital"`
}

// BoardResponse es la respuesta de POST /reservations/{id}/board.
type BoardResponse struct {
	ReservaID     uuid.UUID `json:"reserva_id"`
	Estado        string    `json:"estado"`
	RecogidoAt    time.Time `json:"recogido_at"`
	PagoID        uuid.UUID `json:"pago_id"`
	EstadoPago    string    `json:"estado_pago"`
	MetodoPago    string    `json:"metodo_pago,omitempty"`
	ComisionMonto float64   `json:"comision_monto,omitempty"`
	MontoTotal    float64   `json:"monto_total"`
	Moneda        string    `json:"moneda"`
}

// EarlyFinishRequest es el cuerpo de POST /reservations/{id}/early-finish.
type EarlyFinishRequest struct {
	Punto       PointInput `json:"punto"`
	Descripcion string     `json:"descripcion,omitempty"`
}

// Validate comprueba el punto real de descenso.
func (r EarlyFinishRequest) Validate() error {
	if err := r.Punto.Validate("punto"); err != nil {
		return err
	}
	if len(r.Descripcion) > maxLongitudObservacion {
		return httpx.Validation("La descripcion es demasiado larga.", map[string]string{
			"descripcion": "Maximo 500 caracteres.",
		})
	}
	return nil
}

// EarlyFinishResponse es la respuesta de finalizacion anticipada.
type EarlyFinishResponse struct {
	ReservaID       uuid.UUID `json:"reserva_id"`
	Estado          string    `json:"estado"`
	DistanciaRealKm float64   `json:"distancia_real_km"`
	PrecioNuevo     float64   `json:"precio_nuevo"`
	Diferencia      float64   `json:"diferencia"`
	CreditoPasajero float64   `json:"credito_pasajero"`
	Moneda          string    `json:"moneda"`
}

// CancelReservationRequest es el cuerpo de POST /reservations/{id}/cancel.
type CancelReservationRequest struct {
	Motivo string `json:"motivo"`
}

// Validate exige un motivo breve y no vacio.
func (r CancelReservationRequest) Validate() error {
	motivo := strings.TrimSpace(r.Motivo)
	if motivo == "" {
		return httpx.Validation("El motivo de la cancelacion es obligatorio.", map[string]string{"motivo": "Campo requerido."})
	}
	if len(motivo) > maxLongitudMotivo {
		return httpx.Validation("El motivo es demasiado largo.", map[string]string{"motivo": "Maximo 100 caracteres."})
	}
	return nil
}

// CancelReservationResponse es la respuesta de cancelacion individual.
type CancelReservationResponse struct {
	ReservaID            uuid.UUID `json:"reserva_id"`
	Estado               string    `json:"estado"`
	DistanciaConductorKm float64   `json:"distancia_conductor_km"`
	PorcentajeReembolso  float64   `json:"porcentaje_reembolso"`
	ImporteReembolso     float64   `json:"importe_reembolso"`
	Reembolsado          bool      `json:"reembolsado"`
}

// CreateTrackingLinkRequest es el cuerpo de POST /trips/{id}/tracking-links.
type CreateTrackingLinkRequest struct {
	MinutosVigencia int `json:"minutos_vigencia,omitempty"`
}

// Validate comprueba la vigencia opcional del enlace.
func (r CreateTrackingLinkRequest) Validate() error {
	if r.MinutosVigencia < 0 || r.MinutosVigencia > maxMinutosVigencia {
		return httpx.Validation("La vigencia del enlace no es valida.", map[string]string{
			"minutos_vigencia": "Debe estar entre 1 y 10080 minutos.",
		})
	}
	return nil
}

// MinutosVigenciaEfectivos devuelve el valor por defecto cuando no se envia.
func (r CreateTrackingLinkRequest) MinutosVigenciaEfectivos() int {
	if r.MinutosVigencia == 0 {
		return defaultMinutosVigencia
	}
	return r.MinutosVigencia
}

// TrackingLinkResponse es la respuesta de creacion y revocacion de enlaces.
type TrackingLinkResponse struct {
	ID         uuid.UUID  `json:"id"`
	URL        string     `json:"url"`
	Token      string     `json:"token"`
	ExpiraAt   time.Time  `json:"expira_at"`
	Activo     bool       `json:"activo"`
	RevocadoAt *time.Time `json:"revocado_at,omitempty"`
}

// PublicTrackingResponse es la respuesta publica de GET /tracking/{token}.
type PublicTrackingResponse struct {
	ViajeID        uuid.UUID `json:"viaje_id"`
	Codigo         string    `json:"codigo"`
	Estado         string    `json:"estado"`
	Lat            float64   `json:"lat"`
	Lng            float64   `json:"lng"`
	FraccionAvance float64   `json:"fraccion_avance"`
	GPSConfiable   bool      `json:"gps_confiable"`
	ActualizadoAt  time.Time `json:"actualizado_at"`
	Activo         bool      `json:"activo"`
}

// RateRequest es el cuerpo de POST /reservations/{id}/rate.
type RateRequest struct {
	Puntuacion    int      `json:"puntuacion"`
	Etiquetas     []string `json:"etiquetas,omitempty"`
	Comentario    string   `json:"comentario,omitempty"`
	EsAnonima     bool     `json:"es_anonima,omitempty"`
	PropinaMonto  float64  `json:"propina_monto,omitempty"`
	PropinaMetodo string   `json:"propina_metodo,omitempty"`
	ClientEventID string   `json:"client_event_id,omitempty"`
}

// Validate comprueba la puntuacion, las etiquetas, la propina y el idempotency key.
func (r RateRequest) Validate() error {
	details := map[string]string{}
	if r.Puntuacion < 1 || r.Puntuacion > 5 {
		details["puntuacion"] = "La puntuacion debe estar entre 1 y 5."
	}
	if len(r.Etiquetas) > maxEtiquetasCalif {
		details["etiquetas"] = "Maximo 5 etiquetas."
	} else {
		for _, etiqueta := range r.Etiquetas {
			if strings.TrimSpace(etiqueta) == "" || len(etiqueta) > maxLongitudEtiqueta {
				details["etiquetas"] = "Cada etiqueta debe tener entre 1 y 30 caracteres."
				break
			}
		}
	}
	if len(r.Comentario) > maxLongitudComentario {
		details["comentario"] = "Maximo 1000 caracteres."
	}
	if r.PropinaMonto < 0 || r.PropinaMonto > maxPropinaPEN {
		details["propina_monto"] = "La propina debe estar entre 0 y 1000 PEN."
	}
	if r.PropinaMonto > 0 {
		metodo := strings.ToLower(strings.TrimSpace(r.PropinaMetodo))
		switch metodo {
		case "", "digital", "billetera", "efectivo", "mixto":
		default:
			details["propina_metodo"] = "Metodo de propina no permitido."
		}
		if msg := validarUUIDOpcional(r.ClientEventID); msg != "" {
			details["client_event_id"] = msg
		}
	}
	if len(details) > 0 {
		return httpx.Validation("La calificacion contiene datos invalidos.", details)
	}
	return nil
}

// PropinaClientEventID devuelve el UUID del evento de propina, o uno nuevo si no se envio.
func (r RateRequest) PropinaClientEventID() uuid.UUID {
	if strings.TrimSpace(r.ClientEventID) != "" {
		if parsed, err := uuid.Parse(r.ClientEventID); err == nil {
			return parsed
		}
	}
	return uuid.New()
}

// PropinaMetodoEfectivo devuelve el metodo de pago de la propina.
func (r RateRequest) PropinaMetodoEfectivo() string {
	metodo := strings.ToLower(strings.TrimSpace(r.PropinaMetodo))
	if metodo == "" {
		return "digital"
	}
	return metodo
}

// RateResponse es la respuesta de POST /reservations/{id}/rate.
type RateResponse struct {
	CalificacionID uuid.UUID  `json:"calificacion_id"`
	Publicada      bool       `json:"publicada"`
	PublicarAt     *time.Time `json:"publicar_at,omitempty"`
	PropinaPagoID  *uuid.UUID `json:"propina_pago_id,omitempty"`
	Estado         string     `json:"estado"`
}

func validarCoordenada(lat, lng float64) string {
	if math.IsNaN(lat) || math.IsInf(lat, 0) || lat < -90 || lat > 90 {
		return "La latitud debe estar entre -90 y 90."
	}
	if math.IsNaN(lng) || math.IsInf(lng, 0) || lng < -180 || lng > 180 {
		return "La longitud debe estar entre -180 y 180."
	}
	return ""
}

func validarUUIDOpcional(valor string) string {
	trimmed := strings.TrimSpace(valor)
	if trimmed == "" {
		return "El identificador de evento del cliente es obligatorio cuando hay propina."
	}
	if _, err := uuid.Parse(trimmed); err != nil {
		return "El identificador de evento del cliente debe ser un UUID."
	}
	return ""
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	negativo := n < 0
	if negativo {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if negativo {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
