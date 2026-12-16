package routestrips

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/realtime"
)

var (
	errInvalidLatitude   = errors.New("la latitud debe estar entre -90 y 90")
	errInvalidLongitude  = errors.New("la longitud debe estar entre -180 y 180")
	errMissingCoordinate = errors.New("faltan las coordenadas del punto")
	errNameTooLong       = errors.New("el nombre no puede superar los 180 caracteres")
)

// Claves de la tabla configuracion que usa el modulo, con su valor de respaldo
// por si el catalogo no esta sembrado.
const (
	claveTarifaReferencial    = "tarifa.referencial_por_km_pen"
	claveDesvioDefault        = "ruta.desvio_maximo_default_km"
	tarifaReferencialFallback = 2.00
	desvioDefaultFallback     = 1.50
)

// Valores del catalogo categoria_notificacion y de movimiento_billetera que
// usa el modulo. 'reserva' cubre solicitudes, confirmaciones y cancelaciones.
const (
	categoriaReserva  = "reserva"
	prioridadAlta     = "alta"
	referenciaReserva = "reserva"
)

// Dependencies agrupa las dependencias opcionales del modulo, para que agregar
// una nueva no cambie la firma del constructor.
type Dependencies struct {
	Routing      geo.RoutingProvider
	Wallet       contracts.WalletPort
	Booking      contracts.BookingPort
	Notification contracts.NotificationPort
	Hub          *realtime.Hub
	Logger       *slog.Logger
}

// Service contiene las reglas de negocio del Modulo 2.
type Service struct {
	routing  geo.RoutingProvider
	pool     *pgxpool.Pool
	repo     *Repository
	wallet   contracts.WalletPort
	booking  contracts.BookingPort
	notifier contracts.NotificationPort
	hub      *realtime.Hub
	logger   *slog.Logger
}

// NewService construye el servicio del modulo. Las dependencias de Dependencies
// pueden venir en cero cuando una prueba no las ejercita.
func NewService(r *Repository, d Dependencies) *Service {
	logger := d.Logger
	if logger == nil {
		logger = slog.Default()
	}

	var pool *pgxpool.Pool
	if r != nil {
		pool = r.pool
	}

	return &Service{
		routing:  d.Routing,
		pool:     pool,
		repo:     r,
		wallet:   d.Wallet,
		booking:  d.Booking,
		notifier: d.Notification,
		hub:      d.Hub,
		logger:   logger,
	}
}

// CreateRoute calcula la polilinea con OSRM y persiste la ruta base junto con
// sus puntos, cuya fraccion y distancia acumulada las calcula PostGIS.
func (s *Service) CreateRoute(ctx context.Context, creatorID uuid.UUID, req CreateRouteRequest) (*CreateRouteResponse, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}
	if s.routing == nil {
		return nil, httpx.Internal(errors.New("routes_trips: proveedor de ruteo no configurado"))
	}

	paradas := make([]geo.Point, 0, len(req.Paradas))
	for _, parada := range req.Paradas {
		paradas = append(paradas, parada.ToGeo())
	}

	route, err := s.routing.ComputeRoute(ctx, req.Origen.ToGeo(), req.Destino.ToGeo(), paradas)
	if err != nil {
		return nil, mapRoutingError(err)
	}
	if len(route.GeoJSON) == 0 {
		return nil, httpx.Internal(errors.New("routes_trips: el proveedor de ruteo no devolvio geometria"))
	}
	geoJSON, err := cloneValidGeoJSON(route.GeoJSON)
	if err != nil {
		return nil, err
	}

	var (
		created *routeRow
		puntos  []RoutePointResponse
	)

	txErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		created, err = s.repo.InsertRoute(ctx, tx, insertRouteParams{
			Nombre:        trimSpace(req.Nombre),
			Descripcion:   req.Descripcion,
			OrigenNombre:  trimSpace(req.Origen.Nombre),
			DestinoNombre: trimSpace(req.Destino.Nombre),
			GeoJSON:       route.GeoJSON,
			DistanciaKm:   route.DistanceKm,
			CreadoPor:     creatorID,
		})
		if err != nil {
			return err
		}

		puntos = make([]RoutePointResponse, 0, len(req.Paradas)+2)
		for orden, punto := range routePointsInOrder(req) {
			row, insertErr := s.repo.InsertRoutePoint(ctx, tx, insertRoutePointParams{
				RutaID: created.ID,
				Orden:  orden,
				Nombre: optionalName(punto.Nombre),
				Lat:    punto.Lat,
				Lng:    punto.Lng,
				Tipo:   punto.Tipo,
			})
			if insertErr != nil {
				return insertErr
			}
			puntos = append(puntos, RoutePointResponse{
				ID:                   row.ID.String(),
				Orden:                row.Orden,
				Nombre:               optionalName(punto.Nombre),
				Tipo:                 row.Tipo,
				FraccionRuta:         row.FraccionRuta,
				DistanciaAcumuladaKm: row.DistanciaAcumuladaKm,
			})
		}
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}

	return &CreateRouteResponse{
		ID:            created.ID.String(),
		Nombre:        trimSpace(req.Nombre),
		OrigenNombre:  trimSpace(req.Origen.Nombre),
		DestinoNombre: trimSpace(req.Destino.Nombre),
		DistanciaKm:   route.DistanceKm,
		DuracionMin:   route.DurationMin,
		Puntos:        puntos,
		GeoJSON:       geoJSON,
		CreatedAt:     created.CreatedAt.Format(time.RFC3339),
	}, nil
}

// CreateTrip publica un viaje del conductor.
//
// Reparto de responsabilidades: Go valida el request y el saldo de comisiones;
// la base valida por trigger que el conductor este aprobado, que el vehiculo sea
// suyo y este aprobado, y que la capacidad no supere la del vehiculo; el indice
// uq_conductor_viaje_activo impide un segundo viaje activo.
func (s *Service) CreateTrip(ctx context.Context, conductorID uuid.UUID, req CreateTripRequest) (*CreateTripResponse, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}

	rutaID := uuid.MustParse(req.RutaID)
	vehiculoID := uuid.MustParse(req.VehiculoID)
	salida, estadoInicial, inicioReal, ubicacionInicial, err := resolveCreateTripSchedule(time.Now().UTC(), req)
	if err != nil {
		return nil, err
	}

	// El saldo de comisiones lo administra payments_wallets: se consulta por su puerto.
	if s.wallet != nil {
		suficiente, err := s.wallet.HasSufficientCommissionBalance(ctx, conductorID)
		if err != nil {
			return nil, httpx.Internal(err)
		}
		if !suficiente {
			return nil, httpx.CommissionBalanceLow(
				"Tu billetera de comisiones no alcanza el saldo minimo para publicar un viaje.")
		}
	}

	// La distancia de la ruta se necesita antes de insertar para poder derivar
	// la tarifa que no envio el conductor (ver resolveFare).
	distanciaKm, err := s.repo.RouteDistanceKm(ctx, rutaID, conductorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.NotFound("La ruta indicada no existe, no te pertenece o no esta activa.")
		}
		return nil, err
	}

	tarifaKm, precioAsiento, err := resolveFare(req, distanciaKm)
	if err != nil {
		return nil, err
	}
	desvio := s.resolveDeviation(ctx, req)

	reglas, err := json.Marshal(defaultSlice(req.ReglasAbordo))
	if err != nil {
		return nil, httpx.Internal(err)
	}

	var (
		trip         *tripRow
		totalParadas int
	)

	txErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		trip, err = s.repo.InsertTrip(ctx, tx, insertTripParams{
			ConductorID:           conductorID,
			VehiculoID:            vehiculoID,
			RutaID:                rutaID,
			SalidaProgramadaAt:    salida,
			CapacidadTotal:        req.CapacidadTotal,
			TipoTarifa:            req.TipoTarifa,
			PrecioAsientoCompleto: precioAsiento,
			TarifaKm:              tarifaKm,
			EquipajePermitido:     req.EquipajePermitido,
			ReglasAbordo:          reglas,
			DesvioMaximoKm:        desvio,
			AceptaReservas:        defaultBool(req.AceptaReservas, true),
			AceptacionAutomatica:  defaultBool(req.AceptacionAutomatica, false),
			Observaciones:         req.Observaciones,
			EstadoInicial:         estadoInicial,
			InicioReal:            inicioReal,
			UbicacionInicial:      ubicacionInicial,
		})
		if err != nil {
			return err
		}
		if trip == nil {
			return httpx.NotFound("La ruta indicada no existe o no esta activa.")
		}

		totalParadas, err = s.repo.CopyRouteStops(ctx, tx, trip.ID, rutaID)
		if err != nil {
			return err
		}

		// Segmento inicial que cubre toda la ruta: sin el, search_bookings no
		// puede calcular la ocupacion por tramos. Al cubrir el recorrido
		// completo, su precio es el del asiento entero.
		_, err = s.repo.InsertInitialSegment(ctx, tx, trip.ID, *precioAsiento)
		return err
	})
	if txErr != nil {
		if errors.Is(txErr, pgx.ErrNoRows) {
			return nil, httpx.NotFound("La ruta indicada no existe o no esta activa.")
		}
		return nil, txErr
	}

	if s.hub != nil {
		s.hub.Publish("trip:"+trip.ID.String(), "trip.status_changed", map[string]any{
			"viaje_id": trip.ID.String(),
			"estado":   trip.Estado,
			"codigo":   trip.Codigo,
		})
	}

	return &CreateTripResponse{
		ID:                    trip.ID.String(),
		Codigo:                trip.Codigo,
		Estado:                trip.Estado,
		RutaID:                req.RutaID,
		VehiculoID:            req.VehiculoID,
		SalidaProgramadaAt:    trip.SalidaProgramadaAt.Format(time.RFC3339),
		InicioRealAt:          formatOptionalTimeRFC3339(trip.InicioRealAt),
		CapacidadTotal:        req.CapacidadTotal,
		TipoTarifa:            req.TipoTarifa,
		PrecioAsientoCompleto: precioAsiento,
		TarifaKm:              tarifaKm,
		DesvioMaximoKm:        desvio,
		DistanciaOperativaKm:  trip.DistanciaOperativaKm,
		AceptaReservas:        defaultBool(req.AceptaReservas, true),
		AceptacionAutomatica:  defaultBool(req.AceptacionAutomatica, false),
		TotalParadas:          totalParadas,
		CreatedAt:             trip.CreatedAt.Format(time.RFC3339),
	}, nil
}

func resolveCreateTripSchedule(now time.Time, req CreateTripRequest) (salida time.Time, estado string, inicioReal bool, ubicacion *geo.Point, err error) {
	if req.UbicacionConductor != nil {
		pt := req.UbicacionConductor.ToGeo()
		ubicacion = &pt
	}
	if req.SalidaInmediata || strings.TrimSpace(req.SalidaProgramadaAt) == "" {
		return now.UTC(), "en_curso", true, ubicacion, nil
	}
	parsed, parseErr := time.Parse(time.RFC3339, strings.TrimSpace(req.SalidaProgramadaAt))
	if parseErr != nil {
		return time.Time{}, "", false, nil, httpx.Validation("La hora de salida no es valida.", nil)
	}
	return parsed, "publicado", false, ubicacion, nil
}

func formatOptionalTimeRFC3339(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(time.RFC3339)
	return &s
}

// resolveFare completa las dos tarifas a partir de la que envio el conductor y
// la distancia real de la ruta, segun la regla de 03_MODULOS_Y_DIVISION_EQUIPO:
//
//	por_asiento: tarifa_km = redondear(precio_asiento_completo / distancia, 2)
//	por_km:      precio_asiento_completo = redondear(tarifa_km * distancia, 2)
//
// Se hace asi porque viaje.tarifa_km es NOT NULL y precio_asiento_completo
// acepta NULL, y se resuelve en el backend sin modificar el esquema SQL.
func resolveFare(req CreateTripRequest, distanciaKm float64) (tarifaKm float64, precioAsiento *float64, err error) {
	if distanciaKm <= 0 {
		return 0, nil, httpx.Conflict("ROUTE_WITHOUT_DISTANCE",
			"La ruta no tiene distancia calculada: vuelve a crearla.")
	}

	switch req.TipoTarifa {
	case tarifaPorAsiento:
		precio := round2(*req.PrecioAsientoCompleto)
		derivada := round2(precio / distanciaKm)
		if derivada <= 0 {
			// Rutas muy largas frente a precios muy bajos redondean a cero, y
			// viaje.tarifa_km tiene CHECK (tarifa_km >= 0) pero el precio por
			// kilometro no puede quedar en cero para cotizar tramos.
			derivada = minTarifaKmPEN
		}
		return derivada, &precio, nil

	case tarifaPorKm:
		tarifa := round2(*req.TarifaKm)
		precio := round2(tarifa * distanciaKm)
		return tarifa, &precio, nil

	default:
		return 0, nil, httpx.Validation("Los datos enviados no son validos.", map[string]string{
			"tipo_tarifa": "Debe ser por_asiento o por_km.",
		})
	}
}

// resolveDeviation toma el desvio del request o el valor por defecto configurado.
func (s *Service) resolveDeviation(ctx context.Context, req CreateTripRequest) float64 {
	if req.DesvioMaximoKm != nil {
		return *req.DesvioMaximoKm
	}
	return s.repo.ConfigFloat(ctx, claveDesvioDefault, desvioDefaultFallback)
}

func defaultBool(v *bool, fallback bool) bool {
	if v == nil {
		return fallback
	}
	return *v
}

func defaultSlice(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// round2 redondea a dos decimales, que es la precision de PEN en la base.
func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// round3 redondea a tres decimales, la precision de las distancias en km.
func round3(v float64) float64 {
	return math.Round(v*1000) / 1000
}

// ListDriverTrips devuelve los viajes del conductor con su ocupacion y el
// numero de solicitudes pendientes.
func (s *Service) ListDriverTrips(ctx context.Context, conductorID uuid.UUID, q ListDriverTripsQuery) ([]DriverTripResponse, *httpx.Meta, error) {
	if s.pool == nil {
		return nil, nil, httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}
	if err := q.Validate(); err != nil {
		return nil, nil, err
	}
	q.Normalize()

	filtro := q.EstadoFiltro()

	total, err := s.repo.CountDriverTrips(ctx, conductorID, filtro)
	if err != nil {
		return nil, nil, err
	}

	rows, err := s.repo.ListDriverTrips(ctx, conductorID, filtro, q.Limit, q.Offset())
	if err != nil {
		return nil, nil, err
	}

	out := make([]DriverTripResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapDriverTripResponse(row))
	}

	return out, &httpx.Meta{Page: q.Page, Limit: q.Limit, Total: int64(total)}, nil
}

func mapDriverTripResponse(row driverTripRow) DriverTripResponse {
	disponibles := row.CapacidadTotal - row.AsientosOcupados
	if disponibles < 0 {
		disponibles = 0
	}
	return DriverTripResponse{
		ID:                    row.ID.String(),
		Codigo:                row.Codigo,
		Estado:                row.Estado,
		RutaID:                row.RutaID.String(),
		RutaNombre:            row.RutaNombre,
		OrigenNombre:          row.OrigenNombre,
		DestinoNombre:         row.DestinoNombre,
		SalidaProgramadaAt:    row.SalidaProgramadaAt.Format(time.RFC3339),
		InicioRealAt:          formatOptionalTimeRFC3339(row.InicioRealAt),
		CapacidadTotal:        row.CapacidadTotal,
		AsientosOcupados:      row.AsientosOcupados,
		AsientosDisponibles:   disponibles,
		TipoTarifa:            row.TipoTarifa,
		PrecioAsientoCompleto: row.PrecioAsiento,
		TarifaKm:              row.TarifaKm,
		DistanciaOperativaKm:  row.DistanciaOperativaKm,
		AceptaReservas:        row.AceptaReservas,
		AceptacionAutomatica:  row.AceptacionAutomatica,
		GPSConfiable:          row.GPSConfiable,
		SolicitudesPendientes: row.SolicitudesPendientes,
		ConductorLat:          row.ConductorLat,
		ConductorLng:          row.ConductorLng,
		OrigenLat:             row.OrigenLat,
		OrigenLng:             row.OrigenLng,
		DestinoLat:            row.DestinoLat,
		DestinoLng:            row.DestinoLng,
		CreatedAt:             row.CreatedAt.Format(time.RFC3339),
	}
}

// ToggleAccepting activa o pausa la recepcion de reservas del viaje.
// No afecta a las reservas ya confirmadas.
func (s *Service) ToggleAccepting(ctx context.Context, conductorID, viajeID uuid.UUID, req ToggleAcceptingRequest) (*ToggleAcceptingResponse, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}

	row, err := s.repo.ToggleAccepting(ctx, viajeID, conductorID, req.AceptaReservas, req.AceptacionAutomatica)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, s.explainMissingTrip(ctx, conductorID, viajeID,
				"El viaje ya no admite cambios: debe estar publicado o en curso.")
		}
		return nil, err
	}

	if s.hub != nil {
		s.hub.Publish("trip:"+row.ID.String(), "trip.status_changed", map[string]any{
			"viaje_id":              row.ID.String(),
			"estado":                row.Estado,
			"acepta_reservas":       row.AceptaReservas,
			"aceptacion_automatica": row.AceptacionAutomatica,
		})
	}

	return &ToggleAcceptingResponse{
		ID:                   row.ID.String(),
		Codigo:               row.Codigo,
		Estado:               row.Estado,
		AceptaReservas:       row.AceptaReservas,
		AceptacionAutomatica: row.AceptacionAutomatica,
	}, nil
}

// ListPendingRequests devuelve las solicitudes vigentes de un viaje del conductor.
func (s *Service) ListPendingRequests(ctx context.Context, conductorID, viajeID uuid.UUID) ([]PendingRequestResponse, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}

	propio, err := s.repo.TripBelongsToDriver(ctx, viajeID, conductorID)
	if err != nil {
		return nil, err
	}
	if !propio {
		return nil, httpx.NotFound("El viaje no existe o no te pertenece.")
	}

	rows, err := s.repo.ListPendingRequests(ctx, viajeID, conductorID)
	if err != nil {
		return nil, err
	}

	out := make([]PendingRequestResponse, 0, len(rows))
	for _, row := range rows {
		var expira *string
		if row.ExpiraAt != nil {
			formateada := row.ExpiraAt.Format(time.RFC3339)
			expira = &formateada
		}
		out = append(out, PendingRequestResponse{
			ID:                  row.ID.String(),
			PasajeroID:          row.PasajeroID.String(),
			PasajeroNombre:      row.PasajeroNombre,
			AsientosSolicitados: row.AsientosSolicitados,
			MetodoPago:          row.MetodoPago,
			NombreRecogida:      row.NombreRecogida,
			NombreDestino:       row.NombreDestino,
			IntentosConsumidos:  row.IntentosConsumidos,
			ExpiraAt:            expira,
			SegundosRestantes:   row.SegundosRestantes,
			CreatedAt:           row.CreatedAt.Format(time.RFC3339),
		})
	}
	return out, nil
}

// CancelTrip cancela el viaje completo del conductor en una sola transaccion:
//
//  1. marca el viaje como cancelado (tabla propia);
//  2. pide a search_bookings que cancele las reservas activas (BookingPort);
//  3. reembolsa el 100 % de lo pagado en digital (WalletPort), como exige
//     03_MODULOS: "cancela viaje y llama a CancelReservationsByTrip +
//     reembolso digital al 100 %".
//
// Si cualquier paso falla, se revierte todo: nunca queda un viaje cancelado con
// reservas activas, ni una reserva pagada cancelada sin su reembolso.
func (s *Service) CancelTrip(ctx context.Context, conductorID, viajeID uuid.UUID, req CancelTripRequest) (*CancelTripResponse, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}
	// Sin el modulo de reservas no hay forma de cancelar las reservas del
	// viaje: se falla antes de tocar la base en vez de cancelar a medias.
	if s.booking == nil {
		return nil, httpx.Internal(errors.New("routes_trips: BookingPort no configurado"))
	}

	var (
		cancelado *cancelTripRow
		afectadas []contracts.CancelledBookingInfo
		resumen   refundSummary
	)

	txErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		cancelado, err = s.repo.CancelTrip(ctx, tx, viajeID, conductorID, req.Motivo)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return s.explainMissingTrip(ctx, conductorID, viajeID,
					"El viaje ya esta completado o cancelado.")
			}
			return err
		}

		// Las reservas las cancela su dueno, search_bookings, por el puerto.
		afectadas, err = s.booking.CancelReservationsByTrip(ctx, tx, viajeID, conductorID, req.Motivo)
		if err != nil {
			return err
		}

		// Reembolso dentro de la misma transaccion: si falla, se revierte todo.
		resumen, err = s.refundDigitalPayments(ctx, tx, cancelado.Codigo, afectadas)
		return err
	})
	if txErr != nil {
		return nil, txErr
	}

	if s.hub != nil {
		s.hub.Publish("trip:"+cancelado.ID.String(), "trip.status_changed", map[string]any{
			"viaje_id": cancelado.ID.String(),
			"estado":   cancelado.Estado,
			"motivo":   req.Motivo,
		})
	}

	// Los avisos van despues de confirmar: NotificationPort no recibe la
	// transaccion y un push caido no debe deshacer una cancelacion ya aplicada.
	for _, reserva := range afectadas {
		s.notify(ctx, contracts.NotifyCmd{
			UserID:   reserva.PasajeroID,
			Category: categoriaReserva,
			Priority: prioridadAlta,
			Title:    "Tu viaje fue cancelado",
			Message:  mensajeCancelacion(cancelado.Codigo, reserva),
			SendPush: true,
			Data: map[string]any{
				"viaje_id":   cancelado.ID.String(),
				"reserva_id": reserva.ReservaID.String(),
				"motivo":     req.Motivo,
			},
		})
	}

	return &CancelTripResponse{
		ID:                   cancelado.ID.String(),
		Codigo:               cancelado.Codigo,
		Estado:               cancelado.Estado,
		MotivoCancelacion:    req.Motivo,
		CanceladoAt:          cancelado.CanceladoAt.Format(time.RFC3339),
		ReservasCanceladas:   len(afectadas),
		ReembolsosProcesados: resumen.cantidad,
		MontoReembolsado:     resumen.monto,
	}, nil
}

// refundSummary resume los reembolsos aplicados en una cancelacion.
type refundSummary struct {
	cantidad int
	monto    float64
}

// refundDigitalPayments reembolsa el 100 % de las reservas pagadas en digital.
// Las pagadas en efectivo no tienen nada que devolver por la billetera.
func (s *Service) refundDigitalPayments(ctx context.Context, tx pgx.Tx, codigoViaje string, reservas []contracts.CancelledBookingInfo) (refundSummary, error) {
	var resumen refundSummary

	for _, reserva := range reservas {
		if !reserva.WasPaidDigital || reserva.PrecioTotal <= 0 {
			continue
		}
		// Nunca se cancela una reserva pagada sin poder devolver el dinero.
		if s.wallet == nil {
			return refundSummary{}, httpx.Internal(errors.New("routes_trips: WalletPort no configurado para reembolsar"))
		}

		err := s.wallet.CreditPassengerRefund(ctx, tx,
			reserva.PasajeroID, referenciaReserva, reserva.ReservaID,
			reserva.PrecioTotal,
			"Reembolso por cancelacion del viaje "+codigoViaje)
		if err != nil {
			return refundSummary{}, err
		}

		resumen.cantidad++
		resumen.monto = round2(resumen.monto + reserva.PrecioTotal)
	}
	return resumen, nil
}

// mensajeCancelacion arma el texto del aviso segun si hubo reembolso.
func mensajeCancelacion(codigoViaje string, reserva contracts.CancelledBookingInfo) string {
	if reserva.WasPaidDigital && reserva.PrecioTotal > 0 {
		return fmt.Sprintf("El conductor cancelo el viaje %s. Te devolvimos S/ %.2f a tu billetera.",
			codigoViaje, reserva.PrecioTotal)
	}
	return fmt.Sprintf("El conductor cancelo el viaje %s. Busca otra salida disponible.", codigoViaje)
}

// notify envia un aviso sin propagar el error: la operacion principal ya se
// confirmo y un fallo del proveedor de push no debe revertirla.
func (s *Service) notify(ctx context.Context, cmd contracts.NotifyCmd) {
	if s.notifier == nil {
		return
	}
	if err := s.notifier.Notify(ctx, cmd); err != nil {
		s.logger.WarnContext(ctx, "no se pudo enviar la notificacion",
			"usuario_id", cmd.UserID.String(),
			"categoria", cmd.Category,
			"error", err.Error())
	}
}

// explainMissingTrip distingue entre un viaje inexistente o ajeno (404) y uno
// propio en un estado que no admite la operacion (409).
func (s *Service) explainMissingTrip(ctx context.Context, conductorID, viajeID uuid.UUID, mensajeConflicto string) error {
	propio, err := s.repo.TripBelongsToDriver(ctx, viajeID, conductorID)
	if err != nil {
		return err
	}
	if !propio {
		return httpx.NotFound("El viaje no existe o no te pertenece.")
	}
	return httpx.Conflict("TRIP_NOT_EDITABLE", mensajeConflicto)
}

// ListMyRoutes devuelve las rutas frecuentes del conductor, paginadas.
func (s *Service) ListMyRoutes(ctx context.Context, creatorID uuid.UUID, q ListRoutesQuery) ([]RouteSummaryResponse, *httpx.Meta, error) {
	if s.pool == nil {
		return nil, nil, httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}
	q.Normalize()

	total, err := s.repo.CountRoutesByCreator(ctx, creatorID)
	if err != nil {
		return nil, nil, err
	}

	rows, err := s.repo.ListRoutesByCreator(ctx, creatorID, q.Limit, q.Offset())
	if err != nil {
		return nil, nil, err
	}

	out := make([]RouteSummaryResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, RouteSummaryResponse{
			ID:            row.ID.String(),
			Nombre:        row.Nombre,
			Descripcion:   row.Descripcion,
			OrigenNombre:  row.OrigenNombre,
			DestinoNombre: row.DestinoNombre,
			DistanciaKm:   row.DistanciaKm,
			TotalPuntos:   row.TotalPuntos,
			CreatedAt:     row.CreatedAt.Format(time.RFC3339),
		})
	}

	return out, &httpx.Meta{Page: q.Page, Limit: q.Limit, Total: int64(total)}, nil
}

// routePointSpec es un punto de la ruta con el tipo que exige el CHECK de ruta_punto.
type routePointSpec struct {
	PointDTO
	Tipo string
}

// routePointsInOrder ordena origen, paradas intermedias y destino.
func routePointsInOrder(req CreateRouteRequest) []routePointSpec {
	out := make([]routePointSpec, 0, len(req.Paradas)+2)
	out = append(out, routePointSpec{PointDTO: req.Origen, Tipo: puntoTipoOrigen})
	for _, parada := range req.Paradas {
		out = append(out, routePointSpec{PointDTO: parada, Tipo: puntoTipoParada})
	}
	out = append(out, routePointSpec{PointDTO: req.Destino, Tipo: puntoTipoDestino})
	return out
}

func optionalName(name string) *string {
	trimmed := trimSpace(name)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// PreviewRoute calcula la polilinea, la distancia y la duracion de un recorrido
// sin persistir nada. Es la vista previa que ve el conductor antes de publicar.
func (s *Service) PreviewRoute(ctx context.Context, req PreviewRouteRequest) (*PreviewRouteResponse, error) {
	if s.routing == nil {
		return nil, httpx.Internal(errors.New("routes_trips: proveedor de ruteo no configurado"))
	}

	waypoints := make([]geo.Point, 0, len(req.Waypoints))
	for _, wp := range req.Waypoints {
		waypoints = append(waypoints, wp.ToGeo())
	}

	route, err := s.routing.ComputeRoute(ctx, req.Origen.ToGeo(), req.Destino.ToGeo(), waypoints)
	if err != nil {
		return nil, mapRoutingError(err)
	}

	var geoJSON json.RawMessage
	if len(route.GeoJSON) > 0 {
		geoJSON, err = cloneValidGeoJSON(route.GeoJSON)
		if err != nil {
			return nil, err
		}
	}

	return &PreviewRouteResponse{
		GeoJSON:     geoJSON,
		DistanciaKm: route.DistanceKm,
		DuracionMin: route.DurationMin,
	}, nil
}

func cloneValidGeoJSON(raw []byte) (json.RawMessage, error) {
	if !json.Valid(raw) {
		return nil, httpx.Internal(errors.New("routes_trips: geometria geojson invalida"))
	}
	return json.RawMessage(bytes.Clone(raw)), nil
}

// mapRoutingError traduce los fallos del proveedor de ruteo al contrato de error
// de la API: coordenadas invalidas son culpa del cliente, el resto es del servicio.
func mapRoutingError(err error) error {
	if errors.Is(err, geo.ErrInvalidCoordinate) {
		return httpx.Validation("Las coordenadas enviadas no son validas.", nil)
	}

	message := "No se pudo calcular la ruta en este momento. Intenta nuevamente."
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		message = "El servicio de rutas tardo demasiado en responder. Intenta nuevamente."
	}

	return &httpx.AppError{
		Status:  http.StatusServiceUnavailable,
		Code:    "ROUTING_UNAVAILABLE",
		Message: message,
		Cause:   err,
	}
}

const operationalDedupKm = 0.02

// RebuildOperationalRoute serializa el recálculo con la confirmación de otras reservas.
func (s *Service) RebuildOperationalRoute(ctx context.Context, viajeID uuid.UUID) error {
	if s.pool == nil {
		return httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}
	if viajeID == uuid.Nil {
		return httpx.BadRequest("El identificador del viaje es obligatorio.")
	}
	var publish func()
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT id FROM viaje WHERE id = $1 FOR UPDATE", viajeID); err != nil {
			return db.MapPgError(err)
		}
		var err error
		publish, err = s.rebuildOperationalRouteTx(ctx, tx, viajeID)
		return err
	})
	if err == nil && publish != nil {
		publish()
	}
	return err
}

func (s *Service) rebuildOperationalRouteTx(ctx context.Context, tx pgx.Tx, viajeID uuid.UUID) (func(), error) {
	stops, err := s.repo.ListActiveTripStops(ctx, tx, viajeID)
	if err != nil {
		return nil, err
	}
	if len(stops) < 2 {
		return nil, httpx.Conflict("ROUTE_UNAVAILABLE", "No se encontraron los extremos del viaje.")
	}

	origin, dest, waypoints := orderOperationalStops(stops)
	route, err := s.computeRoadRoute(ctx, origin, dest, waypoints)
	if err != nil {
		return nil, err
	}
	geoJSON, err := cloneValidGeoJSON(route.GeoJSON)
	if err != nil {
		return nil, err
	}
	ewkt, err := geoJSONToLineStringEWKT(geoJSON)
	if err != nil {
		return nil, err
	}

	distKm := math.Max(0.01, round2(route.DistanceKm))
	updated, err := s.repo.UpdateTripOperationalRoute(ctx, tx, viajeID, ewkt, distKm)
	if err != nil {
		return nil, err
	}
	if !updated {
		return nil, httpx.Conflict("TRIP_NOT_BOOKABLE", "El viaje ya no admite reservas.")
	}
	if s.hub == nil {
		return nil, nil
	}
	return func() {
		s.hub.Publish(realtime.TripRoom(viajeID), "trip.route_updated", map[string]any{
			"viaje_id":               viajeID.String(),
			"distancia_operativa_km": distKm,
			"geojson":                geoJSON,
		})
	}, nil
}

// Si el motor falla, no sobrescribir la geometría vial con una línea simulada.
func (s *Service) computeRoadRoute(ctx context.Context, origin, dest geo.Point, waypoints []geo.Point) (*geo.RouteGeometry, error) {
	if s.routing == nil {
		return nil, mapRoutingError(errors.New("sin proveedor de rutas"))
	}
	route, err := s.routing.ComputeRoute(ctx, origin, dest, waypoints)
	if err != nil {
		return nil, mapRoutingError(err)
	}
	if route == nil || len(route.GeoJSON) == 0 || route.DistanceKm <= 0 {
		return nil, mapRoutingError(errors.New("ruta sin geometría o distancia válida"))
	}
	return route, nil
}

// orderOperationalStops ordena de forma determinista el origen, el destino y
// los puntos intermedios/extensiones de una ruta operativa, deduplicando puntos
// consecutivos separados por menos de 20 metros.
func orderOperationalStops(stops []operationalStopPoint) (origin, dest geo.Point, waypoints []geo.Point) {
	if len(stops) < 2 {
		if len(stops) == 1 {
			return stops[0].Point, stops[0].Point, nil
		}
		return geo.Point{}, geo.Point{}, nil
	}

	originIdx := -1
	for i, st := range stops {
		if st.Tipo == paradaTipoOrigen {
			originIdx = i
			break
		}
	}
	if originIdx < 0 {
		originIdx = 0
	}

	destIdx := -1
	for i := len(stops) - 1; i >= 0; i-- {
		if stops[i].Tipo == paradaTipoDestino {
			destIdx = i
			break
		}
	}
	if destIdx < 0 {
		destIdx = len(stops) - 1
	}
	if destIdx == originIdx {
		if originIdx != len(stops)-1 {
			destIdx = len(stops) - 1
		} else {
			destIdx = 0
		}
	}

	origin = stops[originIdx].Point
	dest = stops[destIdx].Point

	var startExt, middle, endExt []operationalStopPoint
	for i, st := range stops {
		if i == originIdx || i == destIdx {
			continue
		}
		switch {
		case st.Fraccion <= 0.001 && st.DesvioKm > 0.05:
			startExt = append(startExt, st)
		case st.Fraccion >= 0.999 && st.DesvioKm > 0.05:
			endExt = append(endExt, st)
		default:
			middle = append(middle, st)
		}
	}

	byFractionThenOrder := func(list []operationalStopPoint) func(i, j int) bool {
		return func(i, j int) bool {
			if list[i].Fraccion != list[j].Fraccion {
				return list[i].Fraccion < list[j].Fraccion
			}
			return list[i].Orden < list[j].Orden
		}
	}
	sort.SliceStable(startExt, byFractionThenOrder(startExt))
	sort.SliceStable(middle, byFractionThenOrder(middle))
	sort.SliceStable(endExt, byFractionThenOrder(endExt))

	combined := make([]operationalStopPoint, 0, len(startExt)+len(middle)+len(endExt))
	combined = append(combined, startExt...)
	combined = append(combined, middle...)
	combined = append(combined, endExt...)

	prev := origin
	waypoints = make([]geo.Point, 0, len(combined))
	for _, st := range combined {
		if geo.HaversineKm(prev, st.Point) < operationalDedupKm {
			continue
		}
		waypoints = append(waypoints, st.Point)
		prev = st.Point
	}
	for len(waypoints) > 0 && geo.HaversineKm(waypoints[len(waypoints)-1], dest) < operationalDedupKm {
		waypoints = waypoints[:len(waypoints)-1]
	}
	return origin, dest, waypoints
}

// geoJSONToLineStringEWKT convierte un GeoJSON LineString a EWKT SRID=4326
// validando el orden [lng, lat] y convirtiendolo mediante geo.PointsToLineStringEWKT.
func geoJSONToLineStringEWKT(raw json.RawMessage) (string, error) {
	var gj struct {
		Type        string      `json:"type"`
		Coordinates [][]float64 `json:"coordinates"`
	}
	if err := json.Unmarshal(raw, &gj); err != nil {
		return "", httpx.Internal(fmt.Errorf("routes_trips: decodificar geojson: %w", err))
	}
	if !strings.EqualFold(gj.Type, "LineString") {
		return "", httpx.Internal(fmt.Errorf("routes_trips: se esperaba GeoJSON LineString, recibido %q", gj.Type))
	}
	pts := make([]geo.Point, 0, len(gj.Coordinates))
	for i, pair := range gj.Coordinates {
		if len(pair) < 2 {
			return "", httpx.Internal(fmt.Errorf("routes_trips: par de coordenadas invalido en indice %d", i))
		}
		pts = append(pts, geo.Point{Lat: pair[1], Lng: pair[0]})
	}
	ewkt, err := geo.PointsToLineStringEWKT(pts)
	if err != nil {
		return "", httpx.Internal(err)
	}
	return ewkt, nil
}
