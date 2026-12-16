package routestrips

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/realtime"
)

const detourEpsilonKm = 1e-6

// RouteRequestsRoom solo anuncia cambios. Los datos se consultan con la sesión del usuario.
const RouteRequestsRoom = "route_requests"

func (s *Service) announceQueueChange() {
	if s.hub != nil {
		s.hub.Publish(RouteRequestsRoom, "route_request.changed", struct{}{})
	}
}

type queuedPassengerCandidate struct {
	Row              routeRequestPassengerRow
	MaxPointDetourKm float64
	SkipReason       string
}

// selectCompatiblePassengers recorre la cola en orden estricto (#1..#N),
// verifica tolerancia de desvio y asientos disponibles, y omite a quien no
// encaje para seguir evaluando a los siguientes pasajeros hasta agotar cupos.
func selectCompatiblePassengers(
	candidates []queuedPassengerCandidate,
	driverMaxDetourKm float64,
	availableSeats int,
) (accepted, skipped, remaining []queuedPassengerCandidate) {
	if availableSeats <= 0 || len(candidates) == 0 {
		remaining = append(remaining, candidates...)
		return nil, nil, remaining
	}

	ordered := make([]queuedPassengerCandidate, len(candidates))
	copy(ordered, candidates)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].Row.NumeroOrden < ordered[j].Row.NumeroOrden
	})

	remSeats := availableSeats
	for i, c := range ordered {
		if remSeats <= 0 {
			remaining = append(remaining, ordered[i:]...)
			break
		}
		if c.MaxPointDetourKm > driverMaxDetourKm+detourEpsilonKm {
			c.SkipReason = "detour_exceeded"
			skipped = append(skipped, c)
			remaining = append(remaining, c)
			continue
		}
		if c.Row.AsientosSolicitados > remSeats {
			c.SkipReason = "insufficient_seats"
			skipped = append(skipped, c)
			remaining = append(remaining, c)
			continue
		}
		accepted = append(accepted, c)
		remSeats -= c.Row.AsientosSolicitados
	}
	return accepted, skipped, remaining
}

// La cola y el viaje usan las mismas reglas de orden espacial y deduplicación.
// Solo los pasajeros pendientes pueden modificar el recorrido que queda abierto.
func selectRemainingModificationWaypoints(origin, dest geo.Point, rows []routeRequestPassengerRow) []geo.Point {
	waiting := make([]routeRequestPassengerRow, 0, len(rows))
	for _, row := range rows {
		if row.Estado == routeRequestPassengerEsperando {
			waiting = append(waiting, row)
		}
	}
	return selectAcceptedOperationalWaypoints(origin, dest, waiting)
}

// selectAcceptedOperationalWaypoints extrae los puntos intermedios (recogida,
// modificacion y descenso) de los pasajeros aceptados fuera de origen/destino.
func selectAcceptedOperationalWaypoints(origin, dest geo.Point, accepted []routeRequestPassengerRow) []geo.Point {
	type opCandidate struct {
		point geo.Point
		frac  float64
		orden int
	}

	var raw []opCandidate
	for _, row := range accepted {
		pts := []opCandidate{
			{point: row.PuntoRecogida, frac: row.FraccionRecogida, orden: row.NumeroOrden},
		}
		if row.PuntoModificacion != nil {
			pts = append(pts, opCandidate{
				point: *row.PuntoModificacion,
				frac:  row.FraccionModificacion,
				orden: row.NumeroOrden,
			})
		}
		pts = append(pts, opCandidate{point: row.PuntoDestino, frac: row.FraccionDestino, orden: row.NumeroOrden})
		for _, pt := range pts {
			if geo.HaversineKm(origin, pt.point) < operationalDedupKm ||
				geo.HaversineKm(dest, pt.point) < operationalDedupKm {
				continue
			}
			raw = append(raw, pt)
		}
	}
	if len(raw) == 0 {
		return nil
	}

	sort.SliceStable(raw, func(i, j int) bool {
		if raw[i].frac != raw[j].frac {
			return raw[i].frac < raw[j].frac
		}
		return raw[i].orden < raw[j].orden
	})

	prev := origin
	out := make([]geo.Point, 0, len(raw))
	for _, pt := range raw {
		if geo.HaversineKm(prev, pt.point) < operationalDedupKm {
			continue
		}
		out = append(out, pt.point)
		prev = pt.point
	}
	for len(out) > 0 && geo.HaversineKm(out[len(out)-1], dest) < operationalDedupKm {
		out = out[:len(out)-1]
	}
	return out
}

// CreateRouteRequest publica una nueva solicitud de ruta de pasajero con el
// creador en la posicion #1 de la cola.
func (s *Service) CreateRouteRequest(ctx context.Context, creatorID uuid.UUID, req CreateRouteRequestDTO) (*RouteRequestSummaryDTO, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}

	originPt := req.Origen.ToGeo()
	destPt := req.Destino.ToGeo()

	baseRoute, err := s.computeRoadRoute(ctx, originPt, destPt, nil)
	if err != nil {
		return nil, err
	}
	baseGeoJSON, err := cloneValidGeoJSON(baseRoute.GeoJSON)
	if err != nil {
		return nil, err
	}
	baseEWKT, err := geoJSONToLineStringEWKT(baseGeoJSON)
	if err != nil {
		return nil, err
	}
	baseDistKm := math.Max(0.01, round3(baseRoute.DistanceKm))

	var modPt *geo.Point
	var modName string
	if req.PuntoModificacion != nil {
		pt := req.PuntoModificacion.ToGeo()
		modPt = &pt
		modName = trimSpace(req.PuntoModificacion.Nombre)
	}

	var salidaDeseada *time.Time
	if req.SalidaDeseadaAt != nil && trimSpace(*req.SalidaDeseadaAt) != "" {
		parsed, err := time.Parse(time.RFC3339, trimSpace(*req.SalidaDeseadaAt))
		if err != nil {
			return nil, httpx.Validation("La fecha deseada no es valida.", nil)
		}
		salidaDeseada = &parsed
	}

	origenNombre := fallbackPointName(req.Origen.Nombre, "Origen")
	destinoNombre := fallbackPointName(req.Destino.Nombre, "Destino")
	desvioMax := desvioDefaultFallback
	if req.DesvioMaximoKm != nil {
		desvioMax = *req.DesvioMaximoKm
	}

	var solicitudRutaID uuid.UUID
	txErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var txErr error
		solicitudRutaID, txErr = s.repo.InsertRouteRequest(ctx, tx, insertRouteRequestParams{
			CreadorID:         creatorID,
			OrigenNombre:      origenNombre,
			DestinoNombre:     destinoNombre,
			Origen:            originPt,
			Destino:           destPt,
			RutaBaseEWKT:      baseEWKT,
			RutaActualEWKT:    baseEWKT,
			DistanciaBaseKm:   baseDistKm,
			DistanciaActualKm: baseDistKm,
			DesvioMaximoKm:    desvioMax,
			SalidaDeseadaAt:   salidaDeseada,
			Observaciones:     optionalPointerString(req.Observaciones),
			AsientosEsperando: req.Asientos,
		})
		if txErr != nil {
			return txErr
		}

		_, txErr = s.repo.InsertRouteRequestPassenger(ctx, tx, insertRouteRequestPassengerParams{
			SolicitudRutaID:    solicitudRutaID,
			PasajeroID:         creatorID,
			NumeroOrden:        1,
			EsCreador:          true,
			Asientos:           req.Asientos,
			MetodoPago:         req.MetodoPago,
			Recogida:           originPt,
			Destino:            destPt,
			NombreRecogida:     origenNombre,
			NombreDestino:      destinoNombre,
			Modificacion:       modPt,
			NombreModificacion: modName,
		})
		if txErr != nil || modPt == nil {
			return txErr
		}
		return s.recomputeWaitingQueueRoute(ctx, tx, &routeRequestLockRow{
			ID: solicitudRutaID, Origen: originPt, Destino: destPt, DesvioMaximoKm: desvioMax,
		}, routeRequestEstadoAbierta)
	})
	if txErr != nil {
		return nil, txErr
	}

	s.announceQueueChange()
	return s.GetRouteRequest(ctx, creatorID, solicitudRutaID)
}

// ListRouteRequests lista solicitudes de ruta publicadas (abiertas o propias).
func (s *Service) ListRouteRequests(ctx context.Context, viewerID uuid.UUID, q ListRouteRequestsQuery) ([]RouteRequestSummaryDTO, *httpx.Meta, error) {
	if s.pool == nil {
		return nil, nil, httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}
	if err := q.Validate(); err != nil {
		return nil, nil, err
	}

	total, err := s.repo.CountRouteRequests(ctx, viewerID, q)
	if err != nil {
		return nil, nil, err
	}

	rows, err := s.repo.ListRouteRequests(ctx, viewerID, q)
	if err != nil {
		return nil, nil, err
	}

	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	passengersByReq, err := s.repo.ListRouteRequestPassengers(ctx, s.pool, ids)
	if err != nil {
		return nil, nil, err
	}

	out := make([]RouteRequestSummaryDTO, 0, len(rows))
	for _, row := range rows {
		summary, mapErr := mapRouteRequestSummary(row, passengersByReq[row.ID])
		if mapErr != nil {
			return nil, nil, mapErr
		}
		out = append(out, *summary)
	}
	return out, &httpx.Meta{Page: q.Page, Limit: q.Limit, Total: int64(total)}, nil
}

// GetRouteRequest devuelve el detalle y la cola completa de una solicitud de ruta.
func (s *Service) GetRouteRequest(ctx context.Context, viewerID, solicitudRutaID uuid.UUID) (*RouteRequestSummaryDTO, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}

	row, err := s.repo.GetRouteRequestByID(ctx, s.pool, solicitudRutaID, viewerID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.NotFound("La solicitud de ruta no existe.")
		}
		return nil, err
	}

	passengersByReq, err := s.repo.ListRouteRequestPassengers(ctx, s.pool, []uuid.UUID{solicitudRutaID})
	if err != nil {
		return nil, err
	}
	return mapRouteRequestSummary(*row, passengersByReq[solicitudRutaID])
}

// JoinRouteRequest agrega a un pasajero al final de la cola (#N) y extiende la
// ruta actual si aporta un punto de modificacion.
func (s *Service) JoinRouteRequest(ctx context.Context, pasajeroID, solicitudRutaID uuid.UUID, req JoinRouteRequestDTO) (*RouteRequestSummaryDTO, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}

	var (
		creadorID  uuid.UUID
		nuevoOrden int
	)

	txErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		sr, err := s.repo.LockRouteRequestForUpdate(ctx, tx, solicitudRutaID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("La solicitud de ruta no existe.")
			}
			return err
		}
		if sr.Estado != routeRequestEstadoAbierta {
			return httpx.Conflict("ROUTE_REQUEST_CLOSED", "Esta solicitud de ruta ya no esta abierta.")
		}
		creadorID = sr.CreadorID

		already, err := s.repo.HasActivePassenger(ctx, tx, solicitudRutaID, pasajeroID)
		if err != nil {
			return err
		}
		if already {
			return httpx.Conflict("ALREADY_IN_ROUTE_REQUEST", "Ya participas en esta solicitud de ruta.")
		}

		recogida := sr.Origen
		nombreRecogida := sr.OrigenNombre
		if req.PuntoRecogida != nil {
			recogida = req.PuntoRecogida.ToGeo()
			nombreRecogida = fallbackPointName(req.PuntoRecogida.Nombre, sr.OrigenNombre)
		}

		destino := sr.Destino
		nombreDestino := sr.DestinoNombre
		if req.PuntoDestino != nil {
			destino = req.PuntoDestino.ToGeo()
			nombreDestino = fallbackPointName(req.PuntoDestino.Nombre, sr.DestinoNombre)
		}

		if sameCoordinate(
			PointDTO{Lat: recogida.Lat, Lng: recogida.Lng},
			PointDTO{Lat: destino.Lat, Lng: destino.Lng},
		) {
			return httpx.Validation("Los datos enviados no son validos.", map[string]string{
				"punto_destino": "El destino debe ser distinto del punto de recogida.",
			})
		}

		nuevoOrden, err = s.repo.NextRouteRequestQueueOrder(ctx, tx, solicitudRutaID)
		if err != nil {
			return err
		}

		var modPt *geo.Point
		var modName string
		if req.PuntoModificacion != nil {
			pt := req.PuntoModificacion.ToGeo()
			modPt = &pt
			modName = trimSpace(req.PuntoModificacion.Nombre)
		}

		if _, err := s.repo.InsertRouteRequestPassenger(ctx, tx, insertRouteRequestPassengerParams{
			SolicitudRutaID:    solicitudRutaID,
			PasajeroID:         pasajeroID,
			NumeroOrden:        nuevoOrden,
			EsCreador:          false,
			Asientos:           req.Asientos,
			MetodoPago:         req.MetodoPago,
			Recogida:           recogida,
			Destino:            destino,
			NombreRecogida:     nombreRecogida,
			NombreDestino:      nombreDestino,
			Modificacion:       modPt,
			NombreModificacion: modName,
		}); err != nil {
			return err
		}

		return s.recomputeWaitingQueueRoute(ctx, tx, sr, routeRequestEstadoAbierta)
	})
	if txErr != nil {
		return nil, txErr
	}

	s.announceQueueChange()
	if creadorID != uuid.Nil && creadorID != pasajeroID {
		if s.hub != nil {
			s.hub.Publish(realtime.UserRoom(creadorID), "route_request.passenger_joined", map[string]any{
				"solicitud_ruta_id": solicitudRutaID.String(),
				"pasajero_id":       pasajeroID.String(),
				"numero_orden":      nuevoOrden,
			})
		}
		s.notify(ctx, contracts.NotifyCmd{
			UserID:   creadorID,
			Category: "viaje",
			Priority: "normal",
			Title:    "Nuevo pasajero en tu solicitud de ruta",
			Message:  fmt.Sprintf("Un pasajero se unio en la posicion #%d de la cola.", nuevoOrden),
			SendPush: true,
			Data: map[string]any{
				"solicitud_ruta_id": solicitudRutaID.String(),
				"numero_orden":      nuevoOrden,
			},
		})
	}

	return s.GetRouteRequest(ctx, pasajeroID, solicitudRutaID)
}

// LeaveRouteRequest retira al pasajero de la cola, renumera a los restantes
// como #1..#M y recalcula ruta_actual sin su punto de modificacion.
func (s *Service) LeaveRouteRequest(ctx context.Context, pasajeroID, solicitudRutaID uuid.UUID) (*RouteRequestSummaryDTO, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}

	var remaining []routeRequestPassengerRow
	txErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		sr, err := s.repo.LockRouteRequestForUpdate(ctx, tx, solicitudRutaID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("La solicitud de ruta no existe.")
			}
			return err
		}
		if sr.Estado != routeRequestEstadoAbierta {
			return httpx.Conflict("ROUTE_REQUEST_CLOSED", "Esta solicitud de ruta ya no admite cambios.")
		}

		removed, err := s.repo.MarkRouteRequestPassengerCancelled(ctx, tx, solicitudRutaID, pasajeroID)
		if err != nil {
			return err
		}
		if !removed {
			return httpx.NotFound("No tienes una participacion activa en espera en esta solicitud de ruta.")
		}

		if err := s.repo.RenumberWaitingPassengers(ctx, tx, solicitudRutaID); err != nil {
			return err
		}

		remaining, err = s.repo.LockWaitingPassengersWithDetour(ctx, tx, solicitudRutaID)
		if err != nil {
			return err
		}

		targetState := routeRequestEstadoAbierta
		if len(remaining) == 0 {
			targetState = routeRequestEstadoCancelada
		}
		return s.applyWaitingRouteUpdate(ctx, tx, sr, remaining, targetState)
	})
	if txErr != nil {
		return nil, txErr
	}

	s.announceQueueChange()
	s.publishQueueUpdates(solicitudRutaID, remaining)

	return s.GetRouteRequest(ctx, pasajeroID, solicitudRutaID)
}

type departureSchedule struct {
	SalidaProgramada time.Time
	EstadoInicial    string
	InicioReal       bool
}

func resolveAcceptDepartureSchedule(now time.Time, reqSalida *string, desiredSalida *time.Time) (departureSchedule, error) {
	nowUTC := now.UTC()
	if reqSalida != nil && trimSpace(*reqSalida) != "" {
		parsed, err := time.Parse(time.RFC3339, trimSpace(*reqSalida))
		if err != nil {
			return departureSchedule{}, httpx.Validation("La hora de salida no es valida.", map[string]string{
				"salida_programada_at": "Debe tener formato RFC3339, por ejemplo 2026-12-15T07:30:00-05:00.",
			})
		}
		if !parsed.After(nowUTC.Add(2 * time.Minute)) {
			return departureSchedule{}, httpx.Validation("Los datos enviados no son validos.", map[string]string{
				"salida_programada_at": "La hora de salida debe ser futura (al menos 2 minutos).",
			})
		}
		if parsed.After(nowUTC.Add(maxAnticipacion)) {
			return departureSchedule{}, httpx.Validation("Los datos enviados no son validos.", map[string]string{
				"salida_programada_at": "La salida no puede programarse con mas de 30 dias de anticipacion.",
			})
		}
		return departureSchedule{
			SalidaProgramada: parsed,
			EstadoInicial:    "publicado",
			InicioReal:       false,
		}, nil
	}

	if desiredSalida != nil && desiredSalida.After(nowUTC.Add(2*time.Minute)) {
		return departureSchedule{
			SalidaProgramada: *desiredSalida,
			EstadoInicial:    "publicado",
			InicioReal:       false,
		}, nil
	}

	return departureSchedule{
		SalidaProgramada: nowUTC,
		EstadoInicial:    "en_curso",
		InicioReal:       true,
	}, nil
}

// AcceptRouteRequest permite a un conductor aprobado tomar una solicitud de ruta,
// filtrando pasajeros en orden #1..#N por desvio maximo y capacidad disponible,
// publicando un viaje operativo y creando reservas confirmadas via BookingPort.
func (s *Service) AcceptRouteRequest(ctx context.Context, conductorID, solicitudRutaID uuid.UUID, req AcceptRouteRequestDTO) (*AcceptRouteRequestResultDTO, error) {
	if req.UbicacionConductor != nil {
		if err := validateCoordinate(*req.UbicacionConductor); err != nil {
			return nil, httpx.Validation("Los datos enviados no son validos.", map[string]string{
				"ubicacion_conductor": err.Error(),
			})
		}
	}
	if req.SalidaProgramadaAt != nil && trimSpace(*req.SalidaProgramadaAt) != "" {
		if _, err := resolveAcceptDepartureSchedule(time.Now().UTC(), req.SalidaProgramadaAt, nil); err != nil {
			return nil, err
		}
	}
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}
	if s.booking == nil {
		return nil, httpx.Internal(errors.New("routes_trips: BookingPort no configurado"))
	}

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

	driverMaxDetourKm := s.repo.ConfigFloat(ctx, claveDesvioDefault, desvioDefaultFallback)
	if req.DesvioMaximoKm != nil {
		driverMaxDetourKm = *req.DesvioMaximoKm
	}

	vehiculoID := uuid.MustParse(trimSpace(req.VehiculoID))
	tipoTarifa := trimSpace(req.TipoTarifa)
	if tipoTarifa == "" {
		tipoTarifa = tarifaPorKm
	}
	tarifaKmPtr := req.TarifaKm
	if tipoTarifa == tarifaPorKm && tarifaKmPtr == nil {
		ref := s.repo.ConfigFloat(ctx, claveTarifaReferencial, tarifaReferencialFallback)
		tarifaKmPtr = &ref
	}

	var (
		createdTrip        *tripRow
		opGeoJSON          json.RawMessage
		acceptedDTOs       []RouteRequestPassengerDTO
		skippedDTOs        []RouteRequestPassengerDTO
		remainingRows      []routeRequestPassengerRow
		acceptedPassengers []routeRequestPassengerRow
		asientosTomados    int
		finalReqState      string
	)

	txErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		sr, err := s.repo.LockRouteRequestForUpdate(ctx, tx, solicitudRutaID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("La solicitud de ruta no existe.")
			}
			return err
		}
		if sr.Estado != routeRequestEstadoAbierta {
			return httpx.Conflict("ROUTE_REQUEST_CLOSED", "La solicitud de ruta ya no esta abierta.")
		}

		desiredSalida, err := s.repo.RouteRequestDesiredDeparture(ctx, tx, solicitudRutaID)
		if err != nil {
			return err
		}
		schedule, err := resolveAcceptDepartureSchedule(time.Now().UTC(), req.SalidaProgramadaAt, desiredSalida)
		if err != nil {
			return err
		}

		if err := s.repo.VerifyDriverAndVehicleForTrip(ctx, tx, conductorID, vehiculoID, req.CapacidadDisponible); err != nil {
			return err
		}

		waiting, err := s.repo.LockWaitingPassengersWithDetour(ctx, tx, solicitudRutaID)
		if err != nil {
			return err
		}
		if len(waiting) == 0 {
			return httpx.Conflict("NO_COMPATIBLE_PASSENGERS", "No hay pasajeros en espera en esta solicitud de ruta.")
		}

		if sr.CreadorID == conductorID {
			return httpx.Conflict("DRIVER_IS_PASSENGER", "No puedes aceptar tu propia solicitud de ruta como conductor.")
		}
		for _, w := range waiting {
			if w.PasajeroID == conductorID {
				return httpx.Conflict("DRIVER_IS_PASSENGER", "No puedes aceptar una solicitud de ruta en la que participas como pasajero.")
			}
		}

		candidates := make([]queuedPassengerCandidate, 0, len(waiting))
		for _, w := range waiting {
			candidates = append(candidates, queuedPassengerCandidate{
				Row:              w,
				MaxPointDetourKm: w.MaxPointDetourKm,
			})
		}

		accepted, skipped, remaining := selectCompatiblePassengers(candidates, driverMaxDetourKm, req.CapacidadDisponible)
		if len(accepted) == 0 {
			return httpx.Conflict("NO_COMPATIBLE_PASSENGERS",
				"Ningun pasajero en espera cumple con tu desvio maximo o asientos disponibles.")
		}

		acceptedRows := make([]routeRequestPassengerRow, 0, len(accepted))
		for _, c := range accepted {
			acceptedRows = append(acceptedRows, c.Row)
		}

		opWaypoints := selectAcceptedOperationalWaypoints(sr.Origen, sr.Destino, acceptedRows)
		opRoute, err := s.computeRoadRoute(ctx, sr.Origen, sr.Destino, opWaypoints)
		if err != nil {
			return err
		}
		opGeoJSON, err = cloneValidGeoJSON(opRoute.GeoJSON)
		if err != nil {
			return err
		}

		opDistKm := math.Max(0.01, round2(opRoute.DistanceKm))
		fareReq := CreateTripRequest{
			TipoTarifa:            tipoTarifa,
			TarifaKm:              tarifaKmPtr,
			PrecioAsientoCompleto: req.PrecioAsiento,
		}
		tarifaKm, precioAsiento, err := resolveFare(fareReq, opDistKm)
		if err != nil {
			return err
		}

		routeName := truncateString(fmt.Sprintf("Demanda %s (%s - %s)", sr.Codigo, sr.OrigenNombre, sr.DestinoNombre), 150)
		createdRoute, err := s.repo.InsertRoute(ctx, tx, insertRouteParams{
			Nombre:        routeName,
			OrigenNombre:  sr.OrigenNombre,
			DestinoNombre: sr.DestinoNombre,
			GeoJSON:       opGeoJSON,
			DistanciaKm:   opDistKm,
			CreadoPor:     conductorID,
		})
		if err != nil {
			return err
		}

		routePts := buildAcceptedRoutePoints(sr, opWaypoints)
		for orden, rp := range routePts {
			if _, err := s.repo.InsertRoutePoint(ctx, tx, insertRoutePointParams{
				RutaID: createdRoute.ID,
				Orden:  orden,
				Nombre: optionalName(rp.Nombre),
				Lat:    rp.Lat,
				Lng:    rp.Lng,
				Tipo:   rp.Tipo,
			}); err != nil {
				return err
			}
		}

		var ubicacionInicial *geo.Point
		if req.UbicacionConductor != nil {
			pt := req.UbicacionConductor.ToGeo()
			ubicacionInicial = &pt
		} else if schedule.InicioReal {
			pt := sr.Origen
			ubicacionInicial = &pt
		}

		emptyRules := []byte("[]")
		createdTrip, err = s.repo.InsertTrip(ctx, tx, insertTripParams{
			ConductorID:           conductorID,
			VehiculoID:            vehiculoID,
			RutaID:                createdRoute.ID,
			SalidaProgramadaAt:    schedule.SalidaProgramada,
			CapacidadTotal:        req.CapacidadDisponible,
			TipoTarifa:            tipoTarifa,
			PrecioAsientoCompleto: precioAsiento,
			TarifaKm:              tarifaKm,
			EquipajePermitido:     optionalPointerString(req.EquipajePermitido),
			ReglasAbordo:          emptyRules,
			DesvioMaximoKm:        driverMaxDetourKm,
			AceptaReservas:        true,
			AceptacionAutomatica:  false,
			Observaciones:         optionalPointerString(req.Observaciones),
			EstadoInicial:         schedule.EstadoInicial,
			InicioReal:            schedule.InicioReal,
			UbicacionInicial:      ubicacionInicial,
		})
		if err != nil {
			return err
		}

		if _, err := s.repo.CopyRouteStops(ctx, tx, createdTrip.ID, createdRoute.ID); err != nil {
			return err
		}
		if _, err := s.repo.InsertInitialSegment(ctx, tx, createdTrip.ID, *precioAsiento); err != nil {
			return err
		}

		monedaID, err := s.repo.GetPENCurrencyID(ctx, tx)
		if err != nil {
			return err
		}

		acceptedDTOs = make([]RouteRequestPassengerDTO, 0, len(accepted))
		acceptedPassengers = make([]routeRequestPassengerRow, 0, len(accepted))
		for _, c := range accepted {
			paradaRecID, fRec, err := s.repo.ProjectAndAddTripStop(
				ctx, tx, createdTrip.ID, "recogida", c.Row.NombreRecogida, c.Row.PuntoRecogida)
			if err != nil {
				return err
			}
			paradaDestID, fDest, err := s.repo.ProjectAndAddTripStop(
				ctx, tx, createdTrip.ID, "descenso", c.Row.NombreDestino, c.Row.PuntoDestino)
			if err != nil {
				return err
			}

			fRec, fDest = normalizeSegmentFractions(fRec, fDest)
			segDistKm, err := s.repo.SegmentDistanceKm(ctx, tx, createdTrip.ID, fRec, fDest)
			if err != nil {
				return err
			}
			if segDistKm <= 0 {
				segDistKm = math.Max(0.01, opDistKm*(fDest-fRec))
			}

			var unitPrice float64
			if tipoTarifa == tarifaPorKm {
				unitPrice = tarifaKm * segDistKm
			} else {
				unitPrice = *precioAsiento * (fDest - fRec)
			}
			precioTotal := round2(unitPrice * float64(c.Row.AsientosSolicitados))

			res, err := s.booking.CreateConfirmedReservationFromDemand(ctx, tx, contracts.DirectReservationCmd{
				ViajeID:              createdTrip.ID,
				PasajeroID:           c.Row.PasajeroID,
				DriverID:             conductorID,
				MonedaID:             monedaID,
				ParadaRecogidaID:     &paradaRecID,
				ParadaDestinoID:      &paradaDestID,
				Pickup:               c.Row.PuntoRecogida,
				Dropoff:              c.Row.PuntoDestino,
				NombreRecogida:       c.Row.NombreRecogida,
				NombreDestino:        c.Row.NombreDestino,
				FraccionRecogida:     fRec,
				FraccionDestino:      fDest,
				DistanciaReservadaKm: round2(segDistKm),
				AsientosReservados:   c.Row.AsientosSolicitados,
				PrecioTotal:          precioTotal,
				MetodoPago:           c.Row.MetodoPago,
			})
			if err != nil {
				return err
			}

			if err := s.repo.MarkRouteRequestPassengerAccepted(ctx, tx, c.Row.ID, createdTrip.ID, res.ReservaID, conductorID); err != nil {
				return err
			}

			rowCopy := c.Row
			rowCopy.Estado = routeRequestPassengerAceptado
			rowCopy.ViajeID = &createdTrip.ID
			rowCopy.ReservaID = &res.ReservaID
			acceptedPassengers = append(acceptedPassengers, rowCopy)
			acceptedDTOs = append(acceptedDTOs, mapRouteRequestPassengerDTO(rowCopy))
			asientosTomados += c.Row.AsientosSolicitados
		}

		skippedDTOs = make([]RouteRequestPassengerDTO, 0, len(skipped))
		for _, c := range skipped {
			skippedDTOs = append(skippedDTOs, mapRouteRequestPassengerDTO(c.Row))
		}

		if err := s.repo.RenumberWaitingPassengers(ctx, tx, solicitudRutaID); err != nil {
			return err
		}

		remainingRows = make([]routeRequestPassengerRow, 0, len(remaining))
		for i, c := range remaining {
			rowCopy := c.Row
			rowCopy.NumeroOrden = i + 1
			remainingRows = append(remainingRows, rowCopy)
		}

		finalReqState = routeRequestEstadoAbierta
		if len(remainingRows) == 0 {
			finalReqState = routeRequestEstadoCompletada
		}
		return s.applyWaitingRouteUpdate(ctx, tx, sr, remainingRows, finalReqState)
	})
	if txErr != nil {
		return nil, txErr
	}

	for _, p := range acceptedPassengers {
		if s.hub != nil && p.ReservaID != nil {
			s.hub.Publish(realtime.UserRoom(p.PasajeroID), "route_request.passenger_accepted", map[string]any{
				"solicitud_ruta_id": solicitudRutaID.String(),
				"viaje_id":          createdTrip.ID.String(),
				"codigo_viaje":      createdTrip.Codigo,
				"estado_viaje":      createdTrip.Estado,
				"reserva_id":        p.ReservaID.String(),
				"conductor_id":      conductorID.String(),
			})
		}
		data := map[string]any{
			"solicitud_ruta_id": solicitudRutaID.String(),
			"viaje_id":          createdTrip.ID.String(),
			"codigo_viaje":      createdTrip.Codigo,
		}
		if p.ReservaID != nil {
			data["reserva_id"] = p.ReservaID.String()
		}
		s.notify(ctx, contracts.NotifyCmd{
			UserID:   p.PasajeroID,
			Category: categoriaReserva,
			Priority: prioridadAlta,
			Title:    "Tu solicitud de ruta fue aceptada",
			Message:  fmt.Sprintf("Un conductor tomo tu solicitud y creo el viaje %s con tu reserva confirmada.", createdTrip.Codigo),
			SendPush: true,
			Data:     data,
		})
	}

	s.announceQueueChange()
	s.publishQueueUpdates(solicitudRutaID, remainingRows)

	return &AcceptRouteRequestResultDTO{
		ViajeID:                createdTrip.ID.String(),
		CodigoViaje:            createdTrip.Codigo,
		EstadoViaje:            createdTrip.Estado,
		SalidaProgramadaAt:     createdTrip.SalidaProgramadaAt.Format(time.RFC3339),
		InicioRealAt:           formatOptionalTimeRFC3339(createdTrip.InicioRealAt),
		SolicitudRutaID:        solicitudRutaID.String(),
		EstadoSolicitudRuta:    finalReqState,
		AsientosTomados:        asientosTomados,
		PasajerosAceptados:     acceptedDTOs,
		PasajerosOmitidos:      skippedDTOs,
		PasajerosRestantes:     len(remainingRows),
		TotalEsperandoRestante: len(remainingRows),
		GeoJSONOperativa:       opGeoJSON,
	}, nil
}

func (s *Service) recomputeWaitingQueueRoute(ctx context.Context, tx pgx.Tx, sr *routeRequestLockRow, targetState string) error {
	waiting, err := s.repo.LockWaitingPassengersWithDetour(ctx, tx, sr.ID)
	if err != nil {
		return err
	}
	// El alta se serializa con el bloqueo de solicitud_ruta. La última fila es la nueva.
	if len(waiting) == 0 {
		return httpx.Conflict("ROUTE_REQUEST_CLOSED", "La solicitud ya no tiene pasajeros.")
	}
	if err := validateQueueStop(waiting[len(waiting)-1], sr.DesvioMaximoKm); err != nil {
		return err
	}
	return s.applyWaitingRouteUpdate(ctx, tx, sr, waiting, targetState)
}

func validateQueueStop(row routeRequestPassengerRow, maxKm float64) error {
	if row.MaxPointDetourKm > maxKm+detourEpsilonKm {
		return httpx.Validation("El punto supera el desvío permitido para esta ruta.", nil)
	}
	if row.FraccionDestino <= row.FraccionRecogida {
		return httpx.Validation("El descenso debe quedar después de la recogida.", nil)
	}
	if row.PuntoModificacion != nil && (row.FraccionModificacion < row.FraccionRecogida || row.FraccionModificacion > row.FraccionDestino) {
		return httpx.Validation("La parada debe quedar entre la recogida y el descenso.", nil)
	}
	return nil
}

func (s *Service) applyWaitingRouteUpdate(
	ctx context.Context,
	tx pgx.Tx,
	sr *routeRequestLockRow,
	waiting []routeRequestPassengerRow,
	targetState string,
) error {
	totalEsperando := len(waiting)
	asientosEsperando := 0
	for _, w := range waiting {
		asientosEsperando += w.AsientosSolicitados
	}

	waypoints := selectRemainingModificationWaypoints(sr.Origen, sr.Destino, waiting)
	if len(waiting) == 0 || len(waypoints) == 0 {
		return s.repo.UpdateRouteRequestStateAndRoute(
			ctx, tx, sr.ID, targetState, totalEsperando, asientosEsperando, "", 0, true,
		)
	}

	route, err := s.computeRoadRoute(ctx, sr.Origen, sr.Destino, waypoints)
	if err != nil {
		return err
	}
	geoJSON, err := cloneValidGeoJSON(route.GeoJSON)
	if err != nil {
		return err
	}
	ewkt, err := geoJSONToLineStringEWKT(geoJSON)
	if err != nil {
		return err
	}
	distKm := math.Max(0.01, round3(route.DistanceKm))
	return s.repo.UpdateRouteRequestStateAndRoute(
		ctx, tx, sr.ID, targetState, totalEsperando, asientosEsperando, ewkt, distKm, false,
	)
}

func (s *Service) publishQueueUpdates(solicitudRutaID uuid.UUID, remaining []routeRequestPassengerRow) {
	if s.hub == nil || len(remaining) == 0 {
		return
	}
	total := len(remaining)
	seats := 0
	for _, p := range remaining {
		seats += p.AsientosSolicitados
	}
	for _, p := range remaining {
		s.hub.Publish(realtime.UserRoom(p.PasajeroID), "route_request.queue_updated", map[string]any{
			"solicitud_ruta_id":  solicitudRutaID.String(),
			"nuevo_orden":        p.NumeroOrden,
			"total_esperando":    total,
			"asientos_esperando": seats,
		})
	}
}

func buildAcceptedRoutePoints(sr *routeRequestLockRow, waypoints []geo.Point) []routePointSpec {
	out := make([]routePointSpec, 0, len(waypoints)+2)
	out = append(out, routePointSpec{
		PointDTO: PointDTO{Lat: sr.Origen.Lat, Lng: sr.Origen.Lng, Nombre: sr.OrigenNombre},
		Tipo:     puntoTipoOrigen,
	})
	for i, wp := range waypoints {
		out = append(out, routePointSpec{
			PointDTO: PointDTO{Lat: wp.Lat, Lng: wp.Lng, Nombre: fmt.Sprintf("Parada %d", i+1)},
			Tipo:     puntoTipoParada,
		})
	}
	out = append(out, routePointSpec{
		PointDTO: PointDTO{Lat: sr.Destino.Lat, Lng: sr.Destino.Lng, Nombre: sr.DestinoNombre},
		Tipo:     puntoTipoDestino,
	})
	return out
}

func normalizeSegmentFractions(fRec, fDest float64) (float64, float64) {
	if fRec < 0 {
		fRec = 0
	}
	if fDest > 1 {
		fDest = 1
	}
	if fDest <= fRec {
		if fRec >= 0.999999 {
			fRec = 0.999998
			fDest = 1.0
		} else {
			fDest = math.Min(1.0, fRec+0.000001)
		}
	}
	return fRec, fDest
}

func mapRouteRequestSummary(row routeRequestRow, passengers []routeRequestPassengerRow) (*RouteRequestSummaryDTO, error) {
	geoJSON, err := cloneValidGeoJSON(row.GeoJSONActual)
	if err != nil {
		return nil, err
	}

	var salidaDeseada *string
	if row.SalidaDeseadaAt != nil {
		s := row.SalidaDeseadaAt.Format(time.RFC3339)
		salidaDeseada = &s
	}

	var miReservaID, miViajeID *string
	if row.MiReservaID != nil {
		s := row.MiReservaID.String()
		miReservaID = &s
	}
	if row.MiViajeID != nil {
		s := row.MiViajeID.String()
		miViajeID = &s
	}

	pDTOs := make([]RouteRequestPassengerDTO, 0, len(passengers))
	for _, p := range passengers {
		pDTOs = append(pDTOs, mapRouteRequestPassengerDTO(p))
	}

	return &RouteRequestSummaryDTO{
		ID:                row.ID.String(),
		Codigo:            row.Codigo,
		CreadorID:         row.CreadorID.String(),
		CreadorNombre:     row.CreadorNombre,
		OrigenNombre:      row.OrigenNombre,
		DestinoNombre:     row.DestinoNombre,
		Origen:            PointDTO{Lat: row.Origen.Lat, Lng: row.Origen.Lng, Nombre: row.OrigenNombre},
		Destino:           PointDTO{Lat: row.Destino.Lat, Lng: row.Destino.Lng, Nombre: row.DestinoNombre},
		DistanciaBaseKm:   row.DistanciaBaseKm,
		DistanciaActualKm: row.DistanciaActualKm,
		DesvioMaximoKm:    row.DesvioMaximoKm,
		SalidaDeseadaAt:   salidaDeseada,
		Observaciones:     row.Observaciones,
		Estado:            row.Estado,
		TotalEsperando:    row.TotalEsperando,
		AsientosEsperando: row.AsientosEsperando,
		MiOrden:           row.MiOrden,
		MiEstado:          row.MiEstado,
		MiReservaID:       miReservaID,
		MiViajeID:         miViajeID,
		GeoJSONActual:     geoJSON,
		Pasajeros:         pDTOs,
		CreatedAt:         row.CreatedAt.Format(time.RFC3339),
		UpdatedAt:         row.UpdatedAt.Format(time.RFC3339),
	}, nil
}

func mapRouteRequestPassengerDTO(p routeRequestPassengerRow) RouteRequestPassengerDTO {
	var modPtr *PointDTO
	if p.PuntoModificacion != nil {
		modPtr = &PointDTO{
			Lat:    p.PuntoModificacion.Lat,
			Lng:    p.PuntoModificacion.Lng,
			Nombre: p.NombreModificacion,
		}
	}
	var viajeID, reservaID *string
	if p.ViajeID != nil {
		s := p.ViajeID.String()
		viajeID = &s
	}
	if p.ReservaID != nil {
		s := p.ReservaID.String()
		reservaID = &s
	}

	return RouteRequestPassengerDTO{
		ID:                  p.ID.String(),
		PasajeroID:          p.PasajeroID.String(),
		Nombre:              p.Nombre,
		NumeroOrden:         p.NumeroOrden,
		EsCreador:           p.EsCreador,
		AsientosSolicitados: p.AsientosSolicitados,
		MetodoPago:          p.MetodoPago,
		NombreRecogida:      p.NombreRecogida,
		PuntoRecogida: &PointDTO{
			Lat:    p.PuntoRecogida.Lat,
			Lng:    p.PuntoRecogida.Lng,
			Nombre: p.NombreRecogida,
		},
		NombreDestino: p.NombreDestino,
		PuntoDestino: &PointDTO{
			Lat:    p.PuntoDestino.Lat,
			Lng:    p.PuntoDestino.Lng,
			Nombre: p.NombreDestino,
		},
		PuntoModificacion:  modPtr,
		NombreModificacion: p.NombreModificacion,
		FraccionRuta:       p.FraccionRuta,
		DesvioBaseKm:       p.DesvioBaseKm,
		Estado:             p.Estado,
		ViajeID:            viajeID,
		ReservaID:          reservaID,
		CreatedAt:          p.CreatedAt.Format(time.RFC3339),
	}
}

func fallbackPointName(name, fallback string) string {
	trimmed := trimSpace(name)
	if trimmed == "" {
		return fallback
	}
	return trimmed
}

func optionalPointerString(s *string) *string {
	if s == nil {
		return nil
	}
	trimmed := trimSpace(*s)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func truncateString(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}
