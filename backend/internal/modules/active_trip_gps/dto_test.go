package activegps

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Dado un punto GPS del conductor, Cuando se valida, Entonces se aceptan
// unicamente coordenadas WGS84, metadatos en rango y un client_event_id no nulo.
func TestGpsPointInputValidate(t *testing.T) {
	evento := uuid.New()
	precision := 12.5
	velocidad := 34.0
	rumbo := 180.0
	bateria := 82

	casos := []struct {
		nombre string
		punto  GpsPointInput
		valido bool
	}{
		{
			nombre: "punto completo valido",
			valido: true,
			punto: GpsPointInput{
				ClientEventID:   evento,
				Lat:             -12.0464,
				Lng:             -77.0428,
				PrecisionMetros: &precision,
				VelocidadKmh:    &velocidad,
				Rumbo:           &rumbo,
				NivelBateria:    &bateria,
				RegistradoAt:    time.Now().UTC(),
			},
		},
		{
			nombre: "latitud fuera de rango",
			valido: false,
			punto: GpsPointInput{
				ClientEventID: evento,
				Lat:           91,
				Lng:           -77.0428,
				RegistradoAt:  time.Now().UTC(),
			},
		},
		{
			nombre: "longitud fuera de rango",
			valido: false,
			punto: GpsPointInput{
				ClientEventID: evento,
				Lat:           -12.0464,
				Lng:           181,
				RegistradoAt:  time.Now().UTC(),
			},
		},
		{
			nombre: "client_event_id nulo",
			valido: false,
			punto: GpsPointInput{
				Lat:          -12.0464,
				Lng:          -77.0428,
				RegistradoAt: time.Now().UTC(),
			},
		},
		{
			nombre: "registrado_at en el futuro",
			valido: false,
			punto: GpsPointInput{
				ClientEventID: evento,
				Lat:           -12.0464,
				Lng:           -77.0428,
				RegistradoAt:  time.Now().UTC().Add(time.Hour),
			},
		},
		{
			nombre: "precision negativa",
			valido: false,
			punto: GpsPointInput{
				ClientEventID:   evento,
				Lat:             -12.0464,
				Lng:             -77.0428,
				PrecisionMetros: func() *float64 { v := -1.0; return &v }(),
				RegistradoAt:    time.Now().UTC(),
			},
		},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			err := caso.punto.Validate(0)
			if caso.valido && err != nil {
				t.Fatalf("se esperaba un punto valido y se devolvio: %v", err)
			}
			if !caso.valido && err == nil {
				t.Fatal("se esperaba error de validacion y no se devolvio")
			}
		})
	}
}

// Dado un lote de GPS, Cuando tiene elementos o excede el limite, Entonces la
// validacion rechaza lotes vacios y excesivos pero admite ids repetidos (la
// idempotencia se resuelve en el repositorio).
func TestGpsBatchRequestValidate(t *testing.T) {
	evento := uuid.New()
	punto := GpsPointInput{
		ClientEventID: evento,
		Lat:           -12.0464,
		Lng:           -77.0428,
		RegistradoAt:  time.Now().UTC(),
	}

	casos := []struct {
		nombre string
		lote   GpsBatchRequest
		valido bool
	}{
		{
			nombre: "un punto",
			lote:   GpsBatchRequest{Puntos: []GpsPointInput{punto}},
			valido: true,
		},
		{
			nombre: "lote vacio",
			lote:   GpsBatchRequest{},
			valido: false,
		},
		{
			nombre: "lote excesivo",
			lote:   GpsBatchRequest{Puntos: make([]GpsPointInput, maxGPSBatchSize+1)},
			valido: false,
		},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			err := caso.lote.Validate()
			if caso.valido && err != nil {
				t.Fatalf("se esperaba lote valido y se devolvio: %v", err)
			}
			if !caso.valido && err == nil {
				t.Fatal("se esperaba error de validacion y no se devolvio")
			}
		})
	}
}

// Dada una calificacion, Cuando se valida la puntuacion y la propina, Entonces
// solo se admiten valores 1..5 y un client_event_id UUID cuando hay propina.
func TestRateRequestValidate(t *testing.T) {
	clientEvent := uuid.New().String()

	casos := []struct {
		nombre string
		req    RateRequest
		valido bool
	}{
		{
			nombre: "puntuacion cinco sin propina",
			valido: true,
			req:    RateRequest{Puntuacion: 5},
		},
		{
			nombre: "puntuacion uno con propina y evento",
			valido: true,
			req: RateRequest{
				Puntuacion:    1,
				PropinaMonto:  5.5,
				PropinaMetodo: "digital",
				ClientEventID: clientEvent,
			},
		},
		{
			nombre: "puntuacion cero",
			valido: false,
			req:    RateRequest{Puntuacion: 0},
		},
		{
			nombre: "puntuacion seis",
			valido: false,
			req:    RateRequest{Puntuacion: 6},
		},
		{
			nombre: "propina sin client_event_id",
			valido: false,
			req:    RateRequest{Puntuacion: 4, PropinaMonto: 10},
		},
		{
			nombre: "propina negativa",
			valido: false,
			req:    RateRequest{Puntuacion: 4, PropinaMonto: -1, ClientEventID: clientEvent},
		},
		{
			nombre: "demasiadas etiquetas",
			valido: false,
			req:    RateRequest{Puntuacion: 4, Etiquetas: []string{"a", "b", "c", "d", "e", "f"}},
		},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			err := caso.req.Validate()
			if caso.valido && err != nil {
				t.Fatalf("se esperaba calificacion valida y se devolvio: %v", err)
			}
			if !caso.valido && err == nil {
				t.Fatal("se esperaba error de validacion y no se devolvio")
			}
		})
	}
}

// Dada la ampliacion de la espera, Cuando se envian minutos fuera de rango,
// Entonces se rechaza con error de validacion.
func TestExtendWaitRequestValidate(t *testing.T) {
	casos := []struct {
		nombre   string
		minutos  int
		esperado bool
	}{
		{"tres minutos", 3, true},
		{"cero minutos", 0, false},
		{"treinta y un minutos", 31, false},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			err := (ExtendWaitRequest{MinutosExtra: caso.minutos}).Validate()
			if caso.esperado && err != nil {
				t.Fatalf("extension valida rechazada: %v", err)
			}
			if !caso.esperado && err == nil {
				t.Fatal("se esperaba rechazo de la extension")
			}
		})
	}
}

// Dado un enlace de seguimiento, Cuando no se especifica vigencia, Entonces se
// aplican 1440 minutos por defecto y se rechazan valores sobre 10080.
func TestCreateTrackingLinkRequest(t *testing.T) {
	casos := []struct {
		nombre   string
		minutos  int
		esperado int
		valido   bool
	}{
		{"por defecto", 0, defaultMinutosVigencia, true},
		{"una hora", 60, 60, true},
		{"fuera de rango", maxMinutosVigencia + 1, 0, false},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			req := CreateTrackingLinkRequest{MinutosVigencia: caso.minutos}
			err := req.Validate()
			if caso.valido && err != nil {
				t.Fatalf("vigencia valida rechazada: %v", err)
			}
			if !caso.valido && err == nil {
				t.Fatal("se esperaba rechazo de la vigencia")
			}
			if caso.valido && req.MinutosVigenciaEfectivos() != caso.esperado {
				t.Fatalf("minutos efectivos: se esperaba %d y se obtuvo %d", caso.esperado, req.MinutosVigenciaEfectivos())
			}
		})
	}
}

// Dado el descenso real del pasajero, Cuando se valida el punto, Entonces solo
// se admiten coordenadas correctas y una descripcion acotada.
func TestEarlyFinishRequestValidate(t *testing.T) {
	casos := []struct {
		nombre string
		req    EarlyFinishRequest
		valido bool
	}{
		{
			nombre: "punto valido",
			valido: true,
			req:    EarlyFinishRequest{Punto: PointInput{Lat: -12.05, Lng: -77.04}},
		},
		{
			nombre: "punto invalido",
			valido: false,
			req:    EarlyFinishRequest{Punto: PointInput{Lat: -91, Lng: -77.04}},
		},
		{
			nombre: "descripcion larga",
			valido: false,
			req: EarlyFinishRequest{
				Punto:       PointInput{Lat: -12.05, Lng: -77.04},
				Descripcion: strings.Repeat("x", maxLongitudObservacion+1),
			},
		},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			err := caso.req.Validate()
			if caso.valido && err != nil {
				t.Fatalf("solicitud valida rechazada: %v", err)
			}
			if !caso.valido && err == nil {
				t.Fatal("se esperaba rechazo de la solicitud")
			}
		})
	}
}

// Dada una cancelacion, Cuando el conductor o pasajero envia motivo, Entonces
// se exige un texto no vacio de hasta 100 caracteres.
func TestCancelReservationRequestValidate(t *testing.T) {
	casos := []struct {
		nombre string
		motivo string
		valido bool
	}{
		{"motivo valido", "Ya no necesito el viaje", true},
		{"motivo vacio", "   ", false},
		{"motivo largo", strings.Repeat("a", maxLongitudMotivo+1), false},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			err := (CancelReservationRequest{Motivo: caso.motivo}).Validate()
			if caso.valido && err != nil {
				t.Fatalf("motivo valido rechazado: %v", err)
			}
			if !caso.valido && err == nil {
				t.Fatal("se esperaba rechazo del motivo")
			}
		})
	}
}
