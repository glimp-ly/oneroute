package searchbookings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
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

const (
	claveHoldSegundos    = "reserva.hold_segundos"
	categoriaReserva     = "reserva"
	prioridadAlta        = "alta"
	currencyCodePEN      = "PEN"
	minSegmentDistanceKm = 0.001
)

// Dependencies agrupa los puertos externos usados por search_bookings.
type Dependencies struct {
	Trip         contracts.TripPort
	Wallet       contracts.WalletPort
	Notification contracts.NotificationPort
	Hub          *realtime.Hub
	Logger       *slog.Logger
}

// Service encapsula las reglas de negocio de busqueda espacial y reservas.
type Service struct {
	pool     *pgxpool.Pool
	repo     *Repository
	mu       sync.RWMutex
	trip     contracts.TripPort
	wallet   contracts.WalletPort
	notifier contracts.NotificationPort
	hub      *realtime.Hub
	logger   *slog.Logger
}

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
		pool:     pool,
		repo:     r,
		trip:     d.Trip,
		wallet:   d.Wallet,
		notifier: d.Notification,
		hub:      d.Hub,
		logger:   logger,
	}
}

// SetTripPort permite completar el cableado circular con routes_trips despues de instanciar ambos modulos.
func (s *Service) SetTripPort(tp contracts.TripPort) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trip = tp
}

func (s *Service) tripPort() contracts.TripPort {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.trip
}

// SearchTrips busca viajes compatibles con filtros espaciales PostGIS y disponibilidad de asientos.
func (s *Service) SearchTrips(ctx context.Context, q SearchTripsQuery) ([]SearchTripItem, *httpx.Meta, error) {
	if s.pool == nil {
		return nil, nil, httpx.Internal(errors.New("search_bookings: pool de base de datos no configurado"))
	}

	rows, total, err := s.repo.SearchTrips(ctx, q)
	if err != nil {
		return nil, nil, err
	}

	out := make([]SearchTripItem, 0, len(rows))
	for _, row := range rows {
		unitPrice, estimatedTotal := QuotePrice(
			row.TipoTarifa,
			row.TarifaKm,
			row.PrecioAsientoCompleto,
			row.DistanciaTramoKm,
			row.FraccionRecogida,
			row.FraccionDestino,
			q.Seats,
		)
		out = append(out, SearchTripItem{
			RutaOperativaGeoJSON:  parseOptionalGeoJSON(row.RutaOperativaGeoJSONStr),
			ViajeID:               row.ViajeID.String(),
			Codigo:                row.Codigo,
			Estado:                row.Estado,
			OrigenNombre:          row.OrigenNombre,
			DestinoNombre:         row.DestinoNombre,
			SalidaProgramadaAt:    row.SalidaProgramadaAt.Format(time.RFC3339),
			CapacidadTotal:        row.CapacidadTotal,
			AsientosDisponibles:   row.AsientosDisponibles,
			TipoTarifa:            row.TipoTarifa,
			TarifaKm:              Round2(row.TarifaKm),
			PrecioAsientoCompleto: Round2(row.PrecioAsientoCompleto),
			PrecioUnitarioTramo:   unitPrice,
			PrecioEstimadoTramo:   estimatedTotal,
			DistanciaTramoKm:      Round3(row.DistanciaTramoKm),
			DistanciaTotalKm:      Round3(row.DistanciaTotalKm),
			DesvioRecogidaKm:      Round3(row.DesvioRecogidaKm),
			DesvioDestinoKm:       Round3(row.DesvioDestinoKm),
			DesvioMaximoKm:        Round2(row.DesvioMaximoKm),
			AceptaReservas:        row.AceptaReservas,
			AceptacionAutomatica:  row.AceptacionAutomatica,
			GPSConfiable:          row.GPSConfiable,
			EquipajePermitido:     row.EquipajePermitido,
			Conductor: TripDriverDTO{
				ID:         row.ConductorID.String(),
				Nombre:     row.ConductorNombre,
				Rating:     Round2(row.ConductorRating),
				TotalTrips: row.ConductorViajes,
				Verificado: row.ConductorVerificado,
			},
			Vehiculo: TripVehicleDTO{
				Marca:       row.VehiculoMarca,
				Modelo:      row.VehiculoModelo,
				Anio:        row.VehiculoAnio,
				Color:       row.VehiculoColor,
				Placa:       row.VehiculoPlaca,
				Capacidad:   row.VehiculoCapacidad,
				Comodidades: decodeStringSlice(row.ComodidadesJSON),
			},
		})
	}

	return out, &httpx.Meta{Page: q.Page, Limit: q.Limit, Total: int64(total)}, nil
}

// GetTripDetail devuelve el detalle del viaje, paradas, segmentos y los intentos del pasajero si esta autenticado.
func (s *Service) GetTripDetail(ctx context.Context, viajeID uuid.UUID, viewerID *uuid.UUID) (*TripDetailResponse, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("search_bookings: pool de base de datos no configurado"))
	}

	header, err := s.repo.GetTripDetailHeader(ctx, viajeID)
	if err != nil {
		return nil, err
	}
	stops, err := s.repo.ListTripStops(ctx, viajeID)
	if err != nil {
		return nil, err
	}
	segments, err := s.repo.ListTripSegments(ctx, viajeID)
	if err != nil {
		return nil, err
	}

	attempts := 0
	if viewerID != nil && *viewerID != uuid.Nil {
		attempts, err = s.repo.GetPassengerAttempts(ctx, viajeID, *viewerID)
		if err != nil {
			return nil, err
		}
	}

	occ, err := s.repo.MaxOccupiedSeatsInInterval(ctx, s.pool, viajeID, nil, header.FraccionAvanceRuta, 1.0)
	if err != nil {
		return nil, err
	}
	avail := header.CapacidadTotal - occ
	if avail < 0 {
		avail = 0
	}

	return &TripDetailResponse{
		ViajeID:               header.ViajeID.String(),
		Codigo:                header.Codigo,
		Estado:                header.Estado,
		OrigenNombre:          header.OrigenNombre,
		DestinoNombre:         header.DestinoNombre,
		SalidaProgramadaAt:    header.SalidaProgramadaAt.Format(time.RFC3339),
		CapacidadTotal:        header.CapacidadTotal,
		AsientosDisponibles:   avail,
		TipoTarifa:            header.TipoTarifa,
		TarifaKm:              Round2(header.TarifaKm),
		PrecioAsientoCompleto: Round2(header.PrecioAsientoCompleto),
		DesvioMaximoKm:        Round2(header.DesvioMaximoKm),
		DistanciaOperativaKm:  Round3(header.DistanciaOperativaKm),
		AceptaReservas:        header.AceptaReservas,
		AceptacionAutomatica:  header.AceptacionAutomatica,
		GPSConfiable:          header.GPSConfiable,
		FraccionAvanceRuta:    header.FraccionAvanceRuta,
		EquipajePermitido:     header.EquipajePermitido,
		ReglasAbordo:          decodeStringSlice(header.ReglasAbordoJSON),
		Observaciones:         header.Observaciones,
		IntentosConsumidos:    attempts,
		MaxIntentos:           maxAttemptsPerTrip,
		Conductor: TripDriverDTO{
			ID:         header.ConductorID.String(),
			Nombre:     header.ConductorNombre,
			Rating:     Round2(header.ConductorRating),
			TotalTrips: header.ConductorViajes,
			Verificado: header.ConductorVerificado,
		},
		Vehiculo: TripVehicleDTO{
			Marca:       header.VehiculoMarca,
			Modelo:      header.VehiculoModelo,
			Anio:        header.VehiculoAnio,
			Color:       header.VehiculoColor,
			Placa:       header.VehiculoPlaca,
			Capacidad:   header.VehiculoCapacidad,
			Comodidades: decodeStringSlice(header.ComodidadesJSON),
		},
		Paradas:              stops,
		Segmentos:            segments,
		RutaOperativaGeoJSON: parseOptionalGeoJSON(header.RutaOperativaGeoJSONStr),
	}, nil
}

func parseOptionalGeoJSON(raw string) json.RawMessage {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !json.Valid([]byte(trimmed)) {
		return nil
	}
	return json.RawMessage(trimmed)
}

func (s *Service) quoteQueryRower() geo.QueryRower {
	if s.repo != nil && s.repo.reader != nil {
		return s.repo.reader
	}
	return s.pool
}

// QuoteTrip proyecta recogida y descenso sobre la ruta, verifica desvio, orden, capacidad y cotiza en PEN.
func (s *Service) QuoteTrip(ctx context.Context, viajeID uuid.UUID, req QuoteRequest) (*QuoteResponse, error) {
	qr := s.quoteQueryRower()
	if qr == nil || s.repo == nil {
		return nil, httpx.Internal(errors.New("search_bookings: pool de base de datos no configurado"))
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}

	viaje, err := s.repo.GetTripForQuote(ctx, viajeID)
	if err != nil {
		return nil, err
	}
	if viaje.Estado != "publicado" && viaje.Estado != "en_curso" {
		return nil, httpx.Conflict("TRIP_NOT_BOOKABLE", "El viaje ya no admite reservas.")
	}
	if !viaje.AceptaReservas {
		return nil, httpx.Conflict("TRIP_NOT_ACCEPTING", "El conductor pauso las reservas para este viaje.")
	}
	if viaje.RutaOperativaEWKT == "" {
		return nil, httpx.Conflict("ROUTE_UNAVAILABLE", "El viaje no tiene ruta operativa geografica.")
	}

	pickupProj, dropoffProj, segDistKm, err := projectAndValidateSegment(
		ctx, qr, viaje.RutaOperativaEWKT,
		viaje.FraccionAvanceRuta, viaje.DesvioMaximoKm,
		req.Recogida.ToGeo(), req.Destino.ToGeo(),
	)
	if err != nil {
		return nil, err
	}

	occupied, err := s.repo.MaxOccupiedSeatsInInterval(ctx, qr, viajeID, nil, pickupProj.Fraction, dropoffProj.Fraction)
	if err != nil {
		return nil, err
	}
	available := viaje.CapacidadTotal - occupied
	if available < 0 {
		available = 0
	}
	if available < req.Asientos {
		return nil, httpx.InsufficientCapacity("")
	}

	unitPrice, totalPrice := QuotePrice(
		viaje.TipoTarifa, viaje.TarifaKm, viaje.PrecioAsientoCompleto,
		segDistKm, pickupProj.Fraction, dropoffProj.Fraction, req.Asientos,
	)

	return &QuoteResponse{
		ViajeID:             viajeID.String(),
		FraccionRecogida:    pickupProj.Fraction,
		FraccionDestino:     dropoffProj.Fraction,
		DesvioRecogidaKm:    Round3(pickupProj.DetourKm),
		DesvioDestinoKm:     Round3(dropoffProj.DetourKm),
		DistanciaTramoKm:    Round3(segDistKm),
		AsientosDisponibles: available,
		PrecioUnitario:      unitPrice,
		PrecioTotal:         totalPrice,
		Moneda:              currencyCodePEN,
		AceptacionAuto:      viaje.AceptacionAutomatica && viaje.GPSConfiable,
	}, nil
}

// CreateRequest registra una solicitud de viaje o crea directamente una retencion de 60s si aplica auto-aceptacion.
func (s *Service) CreateRequest(ctx context.Context, pasajeroID, viajeID uuid.UUID, req CreateRequestInput) (*CreateRequestResponse, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("search_bookings: pool de base de datos no configurado"))
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}

	holdSeconds := s.repo.ConfigInt(ctx, claveHoldSegundos, defaultHoldSeconds)
	now := time.Now().UTC()

	var (
		resp           CreateRequestResponse
		driverID       uuid.UUID
		autoAccept     bool
		maxAttemptsHit bool
		reservaCode    string
		reservaID      uuid.UUID
		solicitudID    uuid.UUID
		expiraAt       time.Time
		totalPrice     float64
		distTramoKm    float64
		pickupName     = strings.TrimSpace(req.Recogida.Nombre)
		dropoffName    = strings.TrimSpace(req.Destino.Nombre)
	)
	metodoPago, _ := NormalizeAgreedPaymentMethod(req.MetodoPago)
	if pickupName == "" {
		pickupName = "Punto de recogida"
	}
	if dropoffName == "" {
		dropoffName = "Punto de descenso"
	}

	txErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		viaje, err := s.repo.LockTripForBooking(ctx, tx, viajeID)
		if err != nil {
			return err
		}
		driverID = viaje.ConductorID
		if viaje.ConductorID == pasajeroID {
			return httpx.Conflict("SELF_BOOKING_NOT_ALLOWED", "No puedes solicitar asientos en tu propio viaje.")
		}
		if viaje.Estado != "publicado" && viaje.Estado != "en_curso" {
			return httpx.Conflict("TRIP_NOT_BOOKABLE", "El viaje ya no admite solicitudes.")
		}
		if !viaje.AceptaReservas {
			return httpx.Conflict("TRIP_NOT_ACCEPTING", "El viaje tiene las reservas pausadas.")
		}
		if viaje.RutaOperativaEWKT == "" {
			return httpx.Conflict("ROUTE_UNAVAILABLE", "El viaje no tiene ruta operativa geografica.")
		}

		hasActiveReserva, err := s.repo.HasActiveReservaForTrip(ctx, tx, viajeID, pasajeroID)
		if err != nil {
			return err
		}
		if hasActiveReserva {
			return httpx.Conflict("RESERVATION_ALREADY_ACTIVE", "Ya tienes una reserva o retencion activa para este viaje.")
		}

		existingSol, err := s.repo.LockSolicitudByTripAndPassenger(ctx, tx, viajeID, pasajeroID)
		if err != nil {
			return err
		}

		attemptsUsed := 0
		if existingSol != nil {
			attemptsUsed = existingSol.IntentosConsumidos
			// Si una solicitud anterior ya vencio y el scheduler aun no la barro, cerrarla aqui primero.
			if existingSol.Estado == "pendiente" {
				if existingSol.ExpiraAt != nil && !existingSol.ExpiraAt.After(now) {
					attemptsUsed = min(attemptsUsed+1, maxAttemptsPerTrip)
					motivo := "Solicitud expirada por tiempo limite"
					if err := s.repo.UpdateSolicitudEstado(ctx, tx, existingSol.ID, "expirada", attemptsUsed, nil, &motivo); err != nil {
						return err
					}
					if err := s.repo.FinishLatestAttempt(ctx, tx, existingSol.ID, "expirada", true, false, nil, &motivo); err != nil {
						return err
					}
				} else {
					return httpx.Conflict("REQUEST_ALREADY_ACTIVE", "Ya tienes una solicitud pendiente para este viaje.")
				}
			}
			if attemptsUsed >= maxAttemptsPerTrip {
				maxAttemptsHit = true
				return nil
			}
		}

		pickupProj, dropoffProj, segDistKm, err := projectAndValidateSegment(
			ctx, tx, viaje.RutaOperativaEWKT,
			viaje.FraccionAvanceRuta, viaje.DesvioMaximoKm,
			req.Recogida.ToGeo(), req.Destino.ToGeo(),
		)
		if err != nil {
			return err
		}
		distTramoKm = math.Max(Round3(segDistKm), minSegmentDistanceKm)

		occupied, err := s.repo.MaxOccupiedSeatsInInterval(ctx, tx, viajeID, nil, pickupProj.Fraction, dropoffProj.Fraction)
		if err != nil {
			return err
		}
		if viaje.CapacidadTotal-occupied < req.Asientos {
			return httpx.InsufficientCapacity("")
		}

		unitPrice, computedTotal := QuotePrice(
			viaje.TipoTarifa, viaje.TarifaKm, viaje.PrecioAsientoCompleto,
			distTramoKm, pickupProj.Fraction, dropoffProj.Fraction, req.Asientos,
		)
		totalPrice = computedTotal

		autoAccept = viaje.AceptacionAutomatica && viaje.GPSConfiable
		expiraAt = now.Add(time.Duration(holdSeconds) * time.Second)

		if autoAccept {
			mode := "automatica"
			solicitudID, err = s.repo.UpsertSolicitudReserva(ctx, tx, upsertSolicitudParams{
				ViajeID:            viajeID,
				PasajeroID:         pasajeroID,
				Pickup:             req.Recogida.ToGeo(),
				Dropoff:            req.Destino.ToGeo(),
				FraccionRecogida:   pickupProj.Fraction,
				FraccionDestino:    dropoffProj.Fraction,
				NombreRecogida:     pickupName,
				NombreDestino:      dropoffName,
				Asientos:           req.Asientos,
				MetodoPago:         metodoPago,
				Estado:             "aceptada",
				IntentosConsumidos: attemptsUsed,
				ModoAceptacion:     &mode,
				ExpiraAt:           &expiraAt,
				MarkResponded:      true,
			})
			if err != nil {
				return err
			}

			intentoID, err := s.repo.InsertSolicitudIntento(ctx, tx, solicitudID, &mode, "aceptada", &expiraAt, true)
			if err != nil {
				return err
			}

			var paradaRecogidaID, paradaDestinoID *uuid.UUID
			if tp := s.tripPort(); tp != nil {
				distUntilPickup, dErr := geo.SegmentDistanceKm(ctx, tx, viaje.RutaOperativaEWKT, 0, pickupProj.Fraction)
				if dErr != nil {
					return dErr
				}
				recID, sErr := tp.AddOperationalStop(ctx, tx, contracts.AddStopCmd{
					ViajeID:              viajeID,
					Tipo:                 "recogida",
					Nombre:               pickupName,
					Ubicacion:            req.Recogida.ToGeo(),
					FraccionRuta:         pickupProj.Fraction,
					DistanciaAcumuladaKm: Round3(distUntilPickup),
					DesvioKm:             Round3(pickupProj.DetourKm),
				})
				if sErr != nil {
					return sErr
				}
				destID, sErr := tp.AddOperationalStop(ctx, tx, contracts.AddStopCmd{
					ViajeID:              viajeID,
					Tipo:                 "descenso",
					Nombre:               dropoffName,
					Ubicacion:            req.Destino.ToGeo(),
					FraccionRuta:         dropoffProj.Fraction,
					DistanciaAcumuladaKm: Round3(distUntilPickup + distTramoKm),
					DesvioKm:             Round3(dropoffProj.DetourKm),
				})
				if sErr != nil {
					return sErr
				}
				paradaRecogidaID = &recID
				paradaDestinoID = &destID
			}

			res, err := s.repo.InsertReserva(ctx, tx, insertReservaParams{
				ViajeID:              viajeID,
				PasajeroID:           pasajeroID,
				SolicitudID:          &solicitudID,
				SolicitudIntentoID:   &intentoID,
				ParadaRecogidaID:     paradaRecogidaID,
				ParadaDestinoID:      paradaDestinoID,
				FraccionRecogida:     pickupProj.Fraction,
				FraccionDestino:      dropoffProj.Fraction,
				DistanciaReservadaKm: distTramoKm,
				AsientosReservados:   req.Asientos,
				PrecioOriginal:       totalPrice,
				PrecioTotal:          totalPrice,
				MonedaID:             viaje.MonedaID,
				HoldExpiraAt:         expiraAt,
				PickupEWKT:           geo.PointToEWKT(req.Recogida.ToGeo()),
				DropoffEWKT:          geo.PointToEWKT(req.Destino.ToGeo()),
				NombreRecogida:       pickupName,
				NombreDestino:        dropoffName,
				MetodoPago:           metodoPago,
			})
			if err != nil {
				return err
			}

			if err := s.repo.SyncReservaSegmentos(ctx, tx, res.ID, viajeID, pickupProj.Fraction, dropoffProj.Fraction, req.Asientos, unitPrice); err != nil {
				return err
			}
			if err := s.repo.InsertReservaEvento(ctx, tx, res.ID, &pasajeroID, "hold_creado_auto", "", "esperando_pasajero", "Retencion de 60 s creada por aceptacion automatica", nil); err != nil {
				return err
			}

			reservaID = res.ID
			reservaCode = res.Codigo
			resIDStr := res.ID.String()
			resState := res.Estado
			resp = CreateRequestResponse{
				SolicitudID:        solicitudID.String(),
				ReservaID:          &resIDStr,
				CodigoReserva:      &reservaCode,
				ViajeID:            viajeID.String(),
				EstadoSolicitud:    "aceptada",
				EstadoReserva:      &resState,
				ModoAceptacion:     mode,
				AutoAceptada:       true,
				Asientos:           req.Asientos,
				DistanciaTramoKm:   distTramoKm,
				PrecioTotal:        totalPrice,
				MetodoPago:         metodoPago,
				IntentosConsumidos: attemptsUsed,
				MaxIntentos:        maxAttemptsPerTrip,
				ExpiraAt:           expiraAt.Format(time.RFC3339),
				SegundosRestantes:  secondsUntil(expiraAt),
			}
			return nil
		}

		mode := "manual"
		solicitudID, err = s.repo.UpsertSolicitudReserva(ctx, tx, upsertSolicitudParams{
			ViajeID:            viajeID,
			PasajeroID:         pasajeroID,
			Pickup:             req.Recogida.ToGeo(),
			Dropoff:            req.Destino.ToGeo(),
			FraccionRecogida:   pickupProj.Fraction,
			FraccionDestino:    dropoffProj.Fraction,
			NombreRecogida:     pickupName,
			NombreDestino:      dropoffName,
			Asientos:           req.Asientos,
			MetodoPago:         metodoPago,
			Estado:             "pendiente",
			IntentosConsumidos: attemptsUsed,
			ModoAceptacion:     nil,
			ExpiraAt:           &expiraAt,
			MarkResponded:      false,
		})
		if err != nil {
			return err
		}
		if _, err := s.repo.InsertSolicitudIntento(ctx, tx, solicitudID, &mode, "pendiente", &expiraAt, false); err != nil {
			return err
		}

		resp = CreateRequestResponse{
			SolicitudID:        solicitudID.String(),
			ViajeID:            viajeID.String(),
			EstadoSolicitud:    "pendiente",
			ModoAceptacion:     mode,
			AutoAceptada:       false,
			Asientos:           req.Asientos,
			DistanciaTramoKm:   distTramoKm,
			PrecioTotal:        totalPrice,
			MetodoPago:         metodoPago,
			IntentosConsumidos: attemptsUsed,
			MaxIntentos:        maxAttemptsPerTrip,
			ExpiraAt:           expiraAt.Format(time.RFC3339),
			SegundosRestantes:  secondsUntil(expiraAt),
		}
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}
	if maxAttemptsHit {
		return nil, httpx.MaxAttemptsReached("")
	}

	if autoAccept {
		if s.hub != nil {
			s.hub.Publish(realtime.UserRoom(pasajeroID), "request.accepted_hold", map[string]any{
				"reserva_id":     reservaID.String(),
				"viaje_id":       viajeID.String(),
				"codigo":         reservaCode,
				"precio_total":   totalPrice,
				"hold_expira_at": expiraAt.Format(time.RFC3339),
			})
		}
	} else {
		if s.hub != nil {
			s.hub.Publish(realtime.UserRoom(driverID), "request.incoming", map[string]any{
				"solicitud_id":    solicitudID.String(),
				"viaje_id":        viajeID.String(),
				"pasajero_id":     pasajeroID.String(),
				"asientos":        req.Asientos,
				"metodo_pago":     metodoPago,
				"nombre_recogida": pickupName,
				"nombre_destino":  dropoffName,
				"precio_estimado": totalPrice,
				"expira_at":       expiraAt.Format(time.RFC3339),
			})
		}
		s.notify(ctx, contracts.NotifyCmd{
			UserID:   driverID,
			Category: categoriaReserva,
			Priority: prioridadAlta,
			Title:    "Nueva solicitud de viaje",
			Message:  fmt.Sprintf("Un pasajero solicito %d asiento(s) desde %s.", req.Asientos, pickupName),
			SendPush: true,
			Data: map[string]any{
				"solicitud_id": solicitudID.String(),
				"viaje_id":     viajeID.String(),
				"expira_at":    expiraAt.Format(time.RFC3339),
			},
		})
	}

	return &resp, nil
}

// CancelRequest cancela una solicitud pendiente (sin consumir intento) o una retencion en espera.
// Acepta tanto el UUID de solicitud_reserva como el UUID de una reserva en estado esperando_pasajero.
func (s *Service) CancelRequest(ctx context.Context, pasajeroID, targetID uuid.UUID) (*CancelRequestResponse, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("search_bookings: pool de base de datos no configurado"))
	}

	var (
		resp        CancelRequestResponse
		expiredHold bool
	)
	now := time.Now().UTC()
	txErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		sol, err := s.repo.LockSolicitudByID(ctx, tx, targetID)
		if err == nil {
			if sol.PasajeroID != pasajeroID {
				return httpx.Forbidden("No puedes cancelar una solicitud que no es tuya.")
			}
			motivo := "Cancelacion voluntaria del pasajero"
			switch sol.Estado {
			case "pendiente":
				if sol.ExpiraAt != nil && !sol.ExpiraAt.After(now) {
					attemptsUsed := min(sol.IntentosConsumidos+1, maxAttemptsPerTrip)
					expMotivo := "Solicitud expirada por tiempo limite"
					if err := s.repo.UpdateSolicitudEstado(ctx, tx, sol.ID, "expirada", attemptsUsed, nil, &expMotivo); err != nil {
						return err
					}
					if err := s.repo.FinishLatestAttempt(ctx, tx, sol.ID, "expirada", true, false, nil, &expMotivo); err != nil {
						return err
					}
					expiredHold = true
					return nil
				}
				if err := s.repo.UpdateSolicitudEstado(ctx, tx, sol.ID, "cancelada", sol.IntentosConsumidos, nil, &motivo); err != nil {
					return err
				}
				if err := s.repo.FinishLatestAttempt(ctx, tx, sol.ID, "cancelada", false, true, nil, &motivo); err != nil {
					return err
				}
				resp = CancelRequestResponse{
					ID:                 sol.ID.String(),
					Estado:             "cancelada",
					CuentaParaLimite:   false,
					IntentosConsumidos: sol.IntentosConsumidos,
				}
				return nil

			case "aceptada":
				hold, err := s.repo.LockActiveHoldBySolicitudID(ctx, tx, sol.ID)
				if err != nil {
					return err
				}
				if hold == nil {
					return httpx.Conflict("REQUEST_NOT_CANCELLABLE", "La solicitud ya fue confirmada o finalizada.")
				}
				if err := s.repo.UpdateReservaEstado(ctx, tx, hold.ID, "cancelada"); err != nil {
					return err
				}
				if err := s.repo.UpdateSolicitudEstado(ctx, tx, sol.ID, "cancelada", sol.IntentosConsumidos, nil, &motivo); err != nil {
					return err
				}
				if err := s.repo.InsertReservaEvento(ctx, tx, hold.ID, &pasajeroID, "hold_cancelado_pasajero", "esperando_pasajero", "cancelada", motivo, nil); err != nil {
					return err
				}
				resp = CancelRequestResponse{
					ID:                 hold.ID.String(),
					Estado:             "cancelada",
					CuentaParaLimite:   false,
					IntentosConsumidos: sol.IntentosConsumidos,
				}
				return nil

			default:
				return httpx.Conflict("REQUEST_NOT_CANCELLABLE", "La solicitud ya no se encuentra activa.")
			}
		}
		if !errors.Is(db.MapPgError(err), pgx.ErrNoRows) {
			var pgApp *db.PgAppError
			if !errors.As(err, &pgApp) || pgApp.Code != "NOT_FOUND" {
				return err
			}
		}

		// Intentar interpretar targetID como reserva en esperando_pasajero.
		res, resErr := s.repo.LockReservaByID(ctx, tx, targetID)
		if resErr != nil {
			return resErr
		}
		if res.PasajeroID != pasajeroID {
			return httpx.Forbidden("No puedes cancelar una retencion que no es tuya.")
		}
		if res.Estado != "esperando_pasajero" {
			return httpx.Conflict("HOLD_NOT_CANCELLABLE", "Solo puedes cancelar retenciones antes de confirmarlas por este medio.")
		}
		motivo := "Pasajero cancelo la retencion"
		if err := s.repo.UpdateReservaEstado(ctx, tx, res.ID, "cancelada"); err != nil {
			return err
		}
		if err := s.repo.InsertReservaEvento(ctx, tx, res.ID, &pasajeroID, "hold_cancelado_pasajero", "esperando_pasajero", "cancelada", motivo, nil); err != nil {
			return err
		}
		attempts := 0
		if res.SolicitudID != nil {
			sol2, sErr := s.repo.LockSolicitudByID(ctx, tx, *res.SolicitudID)
			if sErr != nil {
				return sErr
			}
			attempts = sol2.IntentosConsumidos
			if err := s.repo.UpdateSolicitudEstado(ctx, tx, sol2.ID, "cancelada", attempts, nil, &motivo); err != nil {
				return err
			}
		}
		resp = CancelRequestResponse{
			ID:                 res.ID.String(),
			Estado:             "cancelada",
			CuentaParaLimite:   false,
			IntentosConsumidos: attempts,
		}
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}
	if expiredHold {
		return nil, httpx.HoldExpired("")
	}
	return &resp, nil
}

// El adaptador de rutas puede recalcular dentro de la transacción que mantiene
// bloqueado el viaje. Nunca se debe emitir el evento antes de confirmar cambios.
type transactionalRoutePlanner interface {
	RebuildOperationalRouteTx(context.Context, pgx.Tx, uuid.UUID) (func(), error)
}

type operationalRouteRebuilder interface {
	RebuildOperationalRoute(context.Context, uuid.UUID) error
}

func (s *Service) planConfirmedRoute(ctx context.Context, tx pgx.Tx, viajeID uuid.UUID) (func(), error) {
	port := s.tripPort()
	if port == nil {
		return nil, nil
	}
	if planner, ok := port.(transactionalRoutePlanner); ok {
		return planner.RebuildOperationalRouteTx(ctx, tx, viajeID)
	}
	if rebuilder, ok := port.(operationalRouteRebuilder); ok {
		baseCtx := context.Background()
		if ctx != nil {
			baseCtx = context.WithoutCancel(ctx)
		}
		return func() {
			postCtx, cancel := context.WithTimeout(baseCtx, 10*time.Second)
			defer cancel()
			_ = rebuilder.RebuildOperationalRoute(postCtx, viajeID)
		}, nil
	}
	return nil, nil
}

// ConfirmReservation confirma la retencion de 60s, cancela otras solicitudes/holds y abre el chat privado.
func (s *Service) ConfirmReservation(ctx context.Context, pasajeroID, reservaID uuid.UUID) (*ConfirmReservationResponse, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("search_bookings: pool de base de datos no configurado"))
	}

	var (
		resp         ConfirmReservationResponse
		driverID     uuid.UUID
		viajeID      uuid.UUID
		codigo       string
		holdExpired  bool
		publishRoute func()
	)

	txErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		lockedViajeID, err := s.repo.GetReservaViajeID(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		viaje, err := s.repo.LockTripForBooking(ctx, tx, lockedViajeID)
		if err != nil {
			return err
		}
		res, err := s.repo.LockReservaByID(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		if res.PasajeroID != pasajeroID {
			return httpx.Forbidden("No puedes confirmar una reserva que no te pertenece.")
		}
		if res.Estado != "esperando_pasajero" {
			return httpx.Conflict("HOLD_NOT_ACTIVE", "La retencion ya no esta pendiente de confirmacion.")
		}
		if res.HoldExpiraAt != nil && !res.HoldExpiraAt.After(time.Now().UTC()) {
			if err := s.repo.UpdateReservaEstado(ctx, tx, res.ID, "expirada"); err != nil {
				return err
			}
			if err := s.repo.InsertReservaEvento(ctx, tx, res.ID, &pasajeroID, "hold_expirado", "esperando_pasajero", "expirada", "La retencion expiro antes de confirmar", nil); err != nil {
				return err
			}
			holdExpired = true
			return nil
		}

		if viaje.Estado != "publicado" && viaje.Estado != "en_curso" {
			return httpx.Conflict("TRIP_NOT_BOOKABLE", "El viaje ya no admite reservas.")
		}
		// Otra confirmación o el avance del conductor pueden haber cambiado
		// el recorrido durante los 60 segundos de la retención.
		pickupProj, dropoffProj, segDistKm, err := projectAndValidateSegment(ctx, tx, viaje.RutaOperativaEWKT,
			viaje.FraccionAvanceRuta, viaje.DesvioMaximoKm,
			geo.Point{Lat: res.PickupLat, Lng: res.PickupLng},
			geo.Point{Lat: res.DropoffLat, Lng: res.DropoffLng})
		if err != nil {
			return err
		}
		distKm := math.Max(Round3(segDistKm), minSegmentDistanceKm)
		if pickupProj.Fraction != res.FraccionRecogida || dropoffProj.Fraction != res.FraccionDestino || distKm != res.DistanciaReservadaKm {
			occupied, err := s.repo.MaxOccupiedSeatsInInterval(ctx, tx, viaje.ViajeID, &res.ID, pickupProj.Fraction, dropoffProj.Fraction)
			if err != nil {
				return err
			}
			if occupied+res.AsientosReservados > viaje.CapacidadTotal {
				return httpx.InsufficientCapacity("")
			}
			if err := s.repo.UpdateReservaFracciones(ctx, tx, res.ID, pickupProj.Fraction, dropoffProj.Fraction, distKm); err != nil {
				return err
			}
			unitPrice := Round2(res.PrecioTotal)
			if res.AsientosReservados > 0 {
				unitPrice = Round2(res.PrecioTotal / float64(res.AsientosReservados))
			}
			if err := s.repo.SyncReservaSegmentos(ctx, tx, res.ID, viaje.ViajeID, pickupProj.Fraction, dropoffProj.Fraction, res.AsientosReservados, unitPrice); err != nil {
				return err
			}
		}

		driverID = viaje.ConductorID
		viajeID = viaje.ViajeID
		codigo = res.Codigo

		confirmedAt, err := s.repo.ConfirmReservaRow(ctx, tx, res.ID)
		if err != nil {
			return err
		}
		if err := s.repo.InsertReservaEvento(ctx, tx, res.ID, &pasajeroID, "reserva_confirmada", "esperando_pasajero", "confirmada", "Pasajero confirmo su reserva dentro de la ventana de 60 s", nil); err != nil {
			return err
		}

		reqClosed, err := s.repo.CancelOtherPendingRequests(ctx, tx, pasajeroID, res.ViajeID)
		if err != nil {
			return err
		}
		holdsClosed, err := s.repo.CancelOtherHeldReservations(ctx, tx, pasajeroID, res.ID)
		if err != nil {
			return err
		}

		if s.notifier != nil {
			if err := s.notifier.CreateReservationChat(ctx, tx, res.ID); err != nil {
				return err
			}
		}

		publishRoute, err = s.planConfirmedRoute(ctx, tx, viajeID)
		if err != nil {
			return err
		}
		resp = ConfirmReservationResponse{
			ReservaID:           res.ID.String(),
			Codigo:              res.Codigo,
			ViajeID:             res.ViajeID.String(),
			Estado:              "confirmada",
			AsientosReservados:  res.AsientosReservados,
			PrecioTotal:         Round2(res.PrecioTotal),
			MetodoPago:          res.MetodoPago,
			PasajeroConfirmoAt:  confirmedAt.Format(time.RFC3339),
			SolicitudesCerradas: reqClosed,
			RetencionesCerradas: holdsClosed,
		}
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}
	if holdExpired {
		return nil, httpx.HoldExpired("")
	}

	if publishRoute != nil {
		publishRoute()
	}
	if s.hub != nil {
		s.hub.Publish(realtime.TripRoom(viajeID), "trip.status_changed", map[string]any{
			"viaje_id":   viajeID.String(),
			"reserva_id": reservaID.String(),
			"estado":     "reserva_confirmada",
		})
	}
	s.notify(ctx, contracts.NotifyCmd{
		UserID:   driverID,
		Category: categoriaReserva,
		Priority: prioridadAlta,
		Title:    "Reserva confirmada",
		Message:  fmt.Sprintf("Un pasajero confirmo la reserva %s.", codigo),
		SendPush: true,
		Data: map[string]any{
			"reserva_id": reservaID.String(),
			"viaje_id":   viajeID.String(),
		},
	})

	return &resp, nil
}

// ListMyBookings devuelve las reservas y solicitudes activas/recientes del pasajero.
func (s *Service) ListMyBookings(ctx context.Context, pasajeroID uuid.UUID) (*MyBookingsResponse, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("search_bookings: pool de base de datos no configurado"))
	}
	rows, err := s.repo.ListMyReservations(ctx, pasajeroID)
	if err != nil {
		return nil, err
	}
	reservas := make([]ReservationItemDTO, 0, len(rows))
	for _, row := range rows {
		reservas = append(reservas, mapReservationItemDTO(row))
	}
	solicitudes, err := s.repo.ListMyPendingRequests(ctx, pasajeroID)
	if err != nil {
		return nil, err
	}
	return &MyBookingsResponse{
		Reservas:              reservas,
		SolicitudesPendientes: solicitudes,
	}, nil
}

func mapReservationItemDTO(row myReservationRow) ReservationItemDTO {
	item := ReservationItemDTO{
		ID:                 row.ID,
		SolicitudID:        row.SolicitudID,
		Codigo:             row.Codigo,
		ViajeID:            row.ViajeID,
		CodigoViaje:        row.CodigoViaje,
		Estado:             row.Estado,
		EstadoViaje:        row.EstadoViaje,
		SalidaProgramadaAt: row.SalidaProgramadaAt.Format(time.RFC3339),
		ConductorLat:       row.ConductorLat,
		ConductorLng:       row.ConductorLng,
		NombreRecogida:     row.NombreRecogida,
		NombreDestino:      row.NombreDestino,
		RecogidaLat:        row.RecogidaLat,
		RecogidaLng:        row.RecogidaLng,
		DestinoLat:         row.DestinoLat,
		DestinoLng:         row.DestinoLng,
		DistanciaKm:        row.DistanciaKm,
		AsientosReservados: row.AsientosReservados,
		PrecioTotal:        row.PrecioTotal,
		MetodoPago:         row.MetodoPago,
		CambiosRecogida:    row.CambiosRecogida,
		CambiosDestino:     row.CambiosDestino,
		Conductor: TripDriverDTO{
			ID:         row.ConductorID,
			Nombre:     row.ConductorNombre,
			Rating:     row.ConductorRating,
			TotalTrips: row.ConductorViajes,
			Verificado: row.ConductorVerificado,
		},
		VehiculoResumen: row.VehiculoResumen,
	}
	if row.InicioRealAt != nil {
		formatted := row.InicioRealAt.Format(time.RFC3339)
		item.InicioRealAt = &formatted
	}
	if row.HoldExpiraAt != nil {
		formatted := row.HoldExpiraAt.Format(time.RFC3339)
		item.HoldExpiraAt = &formatted
		item.SegundosRestantes = secondsUntil(*row.HoldExpiraAt)
	}
	return item
}

// isReservaHoldExpired indica si una reserva en estado esperando_pasajero tiene su retencion vencida.
func isReservaHoldExpired(estado string, holdExpiraAt *time.Time, now time.Time) bool {
	return estado == "esperando_pasajero" && holdExpiraAt != nil && !holdExpiraAt.After(now)
}

// ModifyPickup permite el unico cambio de punto de recogida dentro del desvio maximo.
func (s *Service) ModifyPickup(ctx context.Context, pasajeroID, reservaID uuid.UUID, req ModifyPointRequest) (*ModifyReservationResponse, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("search_bookings: pool de base de datos no configurado"))
	}
	if err := req.Validate("punto"); err != nil {
		return nil, err
	}

	var (
		resp         ModifyReservationResponse
		viajeID      uuid.UUID
		driverID     uuid.UUID
		codigo       string
		holdExpired  bool
		publishRoute func()
	)
	txErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		lockedViajeID, err := s.repo.GetReservaViajeID(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		viaje, err := s.repo.LockTripForBooking(ctx, tx, lockedViajeID)
		if err != nil {
			return err
		}
		res, err := s.repo.LockReservaByID(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		if res.PasajeroID != pasajeroID {
			return httpx.Forbidden("No puedes modificar una reserva que no te pertenece.")
		}
		if res.Estado != "confirmada" && res.Estado != "esperando_pasajero" {
			return httpx.Conflict("RESERVATION_NOT_MODIFIABLE", "La reserva ya no admite cambios de punto.")
		}
		if isReservaHoldExpired(res.Estado, res.HoldExpiraAt, time.Now().UTC()) {
			if err := s.repo.UpdateReservaEstado(ctx, tx, res.ID, "expirada"); err != nil {
				return err
			}
			if err := s.repo.InsertReservaEvento(ctx, tx, res.ID, &pasajeroID, "hold_expirado", "esperando_pasajero", "expirada", "La retencion expiro antes de modificar el punto de recogida", nil); err != nil {
				return err
			}
			holdExpired = true
			return nil
		}
		usedCount, err := s.repo.CountApprovedModification(ctx, tx, res.ID, "recogida")
		if err != nil {
			return err
		}
		if usedCount >= 1 {
			return httpx.ModificationLimitReached("")
		}
		if viaje.RutaOperativaEWKT == "" {
			return httpx.Conflict("ROUTE_UNAVAILABLE", "El viaje no tiene ruta operativa geografica.")
		}

		viajeID = viaje.ViajeID
		driverID = viaje.ConductorID
		codigo = res.Codigo

		newPickup := req.Punto.ToGeo()
		existingDropoff := geo.Point{Lat: res.DropoffLat, Lng: res.DropoffLng}
		pickupProj, dropoffProj, segDistKm, err := projectAndValidateSegment(
			ctx, tx, viaje.RutaOperativaEWKT,
			viaje.FraccionAvanceRuta, viaje.DesvioMaximoKm,
			newPickup, existingDropoff,
		)
		if err != nil {
			return err
		}
		distKm := math.Max(Round3(segDistKm), minSegmentDistanceKm)

		occupied, err := s.repo.MaxOccupiedSeatsInInterval(ctx, tx, viaje.ViajeID, &res.ID, pickupProj.Fraction, dropoffProj.Fraction)
		if err != nil {
			return err
		}
		if occupied+res.AsientosReservados > viaje.CapacidadTotal {
			return httpx.InsufficientCapacity("")
		}

		unitPrice, newTotal := QuotePrice(
			viaje.TipoTarifa, viaje.TarifaKm, viaje.PrecioAsientoCompleto,
			distKm, pickupProj.Fraction, dropoffProj.Fraction, res.AsientosReservados,
		)

		newName := strings.TrimSpace(req.Punto.Nombre)
		if newName == "" {
			newName = res.NombreRecogida
		}

		var paradaID *uuid.UUID
		if tp := s.tripPort(); tp != nil {
			distAcc, dErr := geo.SegmentDistanceKm(ctx, tx, viaje.RutaOperativaEWKT, 0, pickupProj.Fraction)
			if dErr != nil {
				return dErr
			}
			id, sErr := tp.AddOperationalStop(ctx, tx, contracts.AddStopCmd{
				ViajeID:              viaje.ViajeID,
				Tipo:                 "recogida",
				Nombre:               newName,
				Ubicacion:            newPickup,
				FraccionRuta:         pickupProj.Fraction,
				DistanciaAcumuladaKm: Round3(distAcc),
				DesvioKm:             Round3(pickupProj.DetourKm),
			})
			if sErr != nil {
				return sErr
			}
			paradaID = &id
		}

		diff := Round2(newTotal - res.PrecioTotal)
		if _, err := s.repo.InsertReservaModificacion(
			ctx, tx, res.ID, pasajeroID, "recogida",
			map[string]any{"nombre": res.NombreRecogida, "lat": res.PickupLat, "lng": res.PickupLng, "precio": res.PrecioTotal},
			map[string]any{"nombre": newName, "lat": newPickup.Lat, "lng": newPickup.Lng, "precio": newTotal},
			req.Motivo, diff,
		); err != nil {
			return err
		}
		if err := s.repo.UpdateReservaPickup(ctx, tx, res.ID, paradaID, newPickup, newName, pickupProj.Fraction, dropoffProj.Fraction, distKm, newTotal); err != nil {
			return err
		}
		if err := s.repo.SyncReservaSegmentos(ctx, tx, res.ID, viaje.ViajeID, pickupProj.Fraction, dropoffProj.Fraction, res.AsientosReservados, unitPrice); err != nil {
			return err
		}

		if err := s.repo.InsertReservaEvento(ctx, tx, res.ID, &pasajeroID, "recogida_modificada", res.Estado, res.Estado, "Pasajero actualizo punto de recogida", nil); err != nil {
			return err
		}

		if res.Estado == "confirmada" {
			publishRoute, err = s.planConfirmedRoute(ctx, tx, viajeID)
			if err != nil {
				return err
			}
		}
		resp = ModifyReservationResponse{
			ReservaID:            res.ID.String(),
			TipoModificacion:     "recogida",
			NombreRecogida:       newName,
			NombreDestino:        res.NombreDestino,
			AsientosReservados:   res.AsientosReservados,
			DistanciaReservadaKm: distKm,
			PrecioAnterior:       Round2(res.PrecioTotal),
			PrecioNuevo:          newTotal,
			DiferenciaPrecio:     diff,
			ReembolsoInmediato:   false,
		}
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}
	if holdExpired {
		return nil, httpx.HoldExpired("")
	}

	if publishRoute != nil {
		publishRoute()
	}

	s.notifyReservationModified(ctx, viajeID, reservaID, driverID, "recogida_modificada", "recogida", "Punto de recogida modificado", fmt.Sprintf("El pasajero modifico el punto de recogida de la reserva %s.", codigo))
	return &resp, nil
}

// ModifyDestination permite el unico cambio de destino dentro del desvio maximo, acreditando si el monto baja en reservas pagadas.
func (s *Service) ModifyDestination(ctx context.Context, pasajeroID, reservaID uuid.UUID, req ModifyPointRequest) (*ModifyReservationResponse, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("search_bookings: pool de base de datos no configurado"))
	}
	if err := req.Validate("punto"); err != nil {
		return nil, err
	}

	var (
		resp         ModifyReservationResponse
		viajeID      uuid.UUID
		driverID     uuid.UUID
		codigo       string
		holdExpired  bool
		publishRoute func()
	)
	txErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		lockedViajeID, err := s.repo.GetReservaViajeID(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		viaje, err := s.repo.LockTripForBooking(ctx, tx, lockedViajeID)
		if err != nil {
			return err
		}
		res, err := s.repo.LockReservaByID(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		if res.PasajeroID != pasajeroID {
			return httpx.Forbidden("No puedes modificar una reserva que no te pertenece.")
		}
		if res.Estado != "confirmada" && res.Estado != "esperando_pasajero" {
			return httpx.Conflict("RESERVATION_NOT_MODIFIABLE", "La reserva ya no admite cambios de destino.")
		}
		if isReservaHoldExpired(res.Estado, res.HoldExpiraAt, time.Now().UTC()) {
			if err := s.repo.UpdateReservaEstado(ctx, tx, res.ID, "expirada"); err != nil {
				return err
			}
			if err := s.repo.InsertReservaEvento(ctx, tx, res.ID, &pasajeroID, "hold_expirado", "esperando_pasajero", "expirada", "La retencion expiro antes de modificar el destino", nil); err != nil {
				return err
			}
			holdExpired = true
			return nil
		}
		usedCount, err := s.repo.CountApprovedModification(ctx, tx, res.ID, "destino")
		if err != nil {
			return err
		}
		if usedCount >= 1 {
			return httpx.ModificationLimitReached("")
		}
		if viaje.RutaOperativaEWKT == "" {
			return httpx.Conflict("ROUTE_UNAVAILABLE", "El viaje no tiene ruta operativa geografica.")
		}

		viajeID = viaje.ViajeID
		driverID = viaje.ConductorID
		codigo = res.Codigo

		existingPickup := geo.Point{Lat: res.PickupLat, Lng: res.PickupLng}
		newDropoff := req.Punto.ToGeo()
		pickupProj, dropoffProj, segDistKm, err := projectAndValidateSegment(
			ctx, tx, viaje.RutaOperativaEWKT,
			viaje.FraccionAvanceRuta, viaje.DesvioMaximoKm,
			existingPickup, newDropoff,
		)
		if err != nil {
			return err
		}
		distKm := math.Max(Round3(segDistKm), minSegmentDistanceKm)

		occupied, err := s.repo.MaxOccupiedSeatsInInterval(ctx, tx, viaje.ViajeID, &res.ID, pickupProj.Fraction, dropoffProj.Fraction)
		if err != nil {
			return err
		}
		if occupied+res.AsientosReservados > viaje.CapacidadTotal {
			return httpx.InsufficientCapacity("")
		}

		unitPrice, newTotal := QuotePrice(
			viaje.TipoTarifa, viaje.TarifaKm, viaje.PrecioAsientoCompleto,
			distKm, pickupProj.Fraction, dropoffProj.Fraction, res.AsientosReservados,
		)

		newName := strings.TrimSpace(req.Punto.Nombre)
		if newName == "" {
			newName = res.NombreDestino
		}

		var paradaID *uuid.UUID
		if tp := s.tripPort(); tp != nil {
			distAcc, dErr := geo.SegmentDistanceKm(ctx, tx, viaje.RutaOperativaEWKT, 0, dropoffProj.Fraction)
			if dErr != nil {
				return dErr
			}
			id, sErr := tp.AddOperationalStop(ctx, tx, contracts.AddStopCmd{
				ViajeID:              viaje.ViajeID,
				Tipo:                 "descenso",
				Nombre:               newName,
				Ubicacion:            newDropoff,
				FraccionRuta:         dropoffProj.Fraction,
				DistanciaAcumuladaKm: Round3(distAcc),
				DesvioKm:             Round3(dropoffProj.DetourKm),
			})
			if sErr != nil {
				return sErr
			}
			paradaID = &id
		}

		diff := Round2(newTotal - res.PrecioTotal)
		if _, err := s.repo.InsertReservaModificacion(
			ctx, tx, res.ID, pasajeroID, "destino",
			map[string]any{"nombre": res.NombreDestino, "lat": res.DropoffLat, "lng": res.DropoffLng, "precio": res.PrecioTotal},
			map[string]any{"nombre": newName, "lat": newDropoff.Lat, "lng": newDropoff.Lng, "precio": newTotal},
			req.Motivo, diff,
		); err != nil {
			return err
		}
		if err := s.repo.UpdateReservaDestination(ctx, tx, res.ID, paradaID, newDropoff, newName, pickupProj.Fraction, dropoffProj.Fraction, distKm, newTotal); err != nil {
			return err
		}
		if err := s.repo.SyncReservaSegmentos(ctx, tx, res.ID, viaje.ViajeID, pickupProj.Fraction, dropoffProj.Fraction, res.AsientosReservados, unitPrice); err != nil {
			return err
		}

		if err := s.repo.InsertReservaEvento(ctx, tx, res.ID, &pasajeroID, "destino_modificado", res.Estado, res.Estado, "Pasajero actualizo punto de destino", nil); err != nil {
			return err
		}

		if res.Estado == "confirmada" {
			publishRoute, err = s.planConfirmedRoute(ctx, tx, viajeID)
			if err != nil {
				return err
			}
		}
		resp = ModifyReservationResponse{
			ReservaID:            res.ID.String(),
			TipoModificacion:     "destino",
			NombreRecogida:       res.NombreRecogida,
			NombreDestino:        newName,
			AsientosReservados:   res.AsientosReservados,
			DistanciaReservadaKm: distKm,
			PrecioAnterior:       Round2(res.PrecioTotal),
			PrecioNuevo:          newTotal,
			DiferenciaPrecio:     diff,
			ReembolsoInmediato:   false,
		}
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}
	if holdExpired {
		return nil, httpx.HoldExpired("")
	}

	if publishRoute != nil {
		publishRoute()
	}

	s.notifyReservationModified(ctx, viajeID, reservaID, driverID, "destino_modificado", "destino", "Destino modificado", fmt.Sprintf("El pasajero modifico el destino de la reserva %s.", codigo))
	return &resp, nil
}

// ModifySeats permite aumentar asientos (validando capacidad) o reducirlos (programando credito 24h si ya pago).
func (s *Service) ModifySeats(ctx context.Context, pasajeroID, reservaID uuid.UUID, req ModifySeatsRequest) (*ModifyReservationResponse, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("search_bookings: pool de base de datos no configurado"))
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}

	var (
		resp        ModifyReservationResponse
		viajeID     uuid.UUID
		driverID    uuid.UUID
		codigo      string
		holdExpired bool
	)
	txErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		lockedViajeID, err := s.repo.GetReservaViajeID(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		viaje, err := s.repo.LockTripForBooking(ctx, tx, lockedViajeID)
		if err != nil {
			return err
		}
		res, err := s.repo.LockReservaByID(ctx, tx, reservaID)
		if err != nil {
			return err
		}
		if res.PasajeroID != pasajeroID {
			return httpx.Forbidden("No puedes modificar una reserva que no te pertenece.")
		}
		if res.Estado != "confirmada" && res.Estado != "esperando_pasajero" {
			return httpx.Conflict("RESERVATION_NOT_MODIFIABLE", "La reserva ya no admite cambios de asientos.")
		}
		if isReservaHoldExpired(res.Estado, res.HoldExpiraAt, time.Now().UTC()) {
			if err := s.repo.UpdateReservaEstado(ctx, tx, res.ID, "expirada"); err != nil {
				return err
			}
			if err := s.repo.InsertReservaEvento(ctx, tx, res.ID, &pasajeroID, "hold_expirado", "esperando_pasajero", "expirada", "La retencion expiro antes de modificar asientos", nil); err != nil {
				return err
			}
			holdExpired = true
			return nil
		}
		if req.Asientos == res.AsientosReservados {
			return httpx.BadRequest("La cantidad de asientos solicitada es igual a la actual.")
		}

		viajeID = viaje.ViajeID
		driverID = viaje.ConductorID
		codigo = res.Codigo

		unitPrice, newTotal := QuotePrice(
			viaje.TipoTarifa, viaje.TarifaKm, viaje.PrecioAsientoCompleto,
			res.DistanciaReservadaKm, res.FraccionRecogida, res.FraccionDestino, req.Asientos,
		)
		if res.AsientosReservados > 0 && res.PrecioTotal > 0 {
			perSeat := Round2(res.PrecioTotal / float64(res.AsientosReservados))
			newTotal = Round2(perSeat * float64(req.Asientos))
			unitPrice = perSeat
		}
		diff := Round2(newTotal - res.PrecioTotal)

		if _, err := s.repo.InsertReservaModificacion(
			ctx, tx, res.ID, pasajeroID, "asientos",
			map[string]any{"asientos": res.AsientosReservados, "precio": res.PrecioTotal},
			map[string]any{"asientos": req.Asientos, "precio": newTotal},
			req.Motivo, diff,
		); err != nil {
			return err
		}

		// El trigger trg_validar_capacidad_reserva valida concurrencia en UPDATE OF asientos_reservados.
		if err := s.repo.UpdateReservaSeats(ctx, tx, res.ID, req.Asientos, newTotal); err != nil {
			return err
		}
		if err := s.repo.SyncReservaSegmentos(ctx, tx, res.ID, viaje.ViajeID, res.FraccionRecogida, res.FraccionDestino, req.Asientos, unitPrice); err != nil {
			return err
		}

		if err := s.repo.InsertReservaEvento(ctx, tx, res.ID, &pasajeroID, "asientos_modificados", res.Estado, res.Estado, fmt.Sprintf("Asientos actualizados de %d a %d", res.AsientosReservados, req.Asientos), nil); err != nil {
			return err
		}

		resp = ModifyReservationResponse{
			ReservaID:            res.ID.String(),
			TipoModificacion:     "asientos",
			NombreRecogida:       res.NombreRecogida,
			NombreDestino:        res.NombreDestino,
			AsientosReservados:   req.Asientos,
			DistanciaReservadaKm: res.DistanciaReservadaKm,
			PrecioAnterior:       Round2(res.PrecioTotal),
			PrecioNuevo:          newTotal,
			DiferenciaPrecio:     diff,
			CreditoDiferido24h:   false,
		}
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}
	if holdExpired {
		return nil, httpx.HoldExpired("")
	}

	s.notifyReservationModified(ctx, viajeID, reservaID, driverID, "asientos_modificados", "asientos", "Asientos modificados", fmt.Sprintf("El pasajero modifico los asientos de la reserva %s a %d.", codigo, req.Asientos))
	return &resp, nil
}

func (s *Service) notifyReservationModified(ctx context.Context, viajeID, reservaID, driverID uuid.UUID, estadoEvento, tipoModificacion, title, message string) {
	if s.hub != nil {
		s.hub.Publish(realtime.TripRoom(viajeID), "trip.status_changed", map[string]any{
			"viaje_id":          viajeID.String(),
			"reserva_id":        reservaID.String(),
			"estado":            estadoEvento,
			"tipo_modificacion": tipoModificacion,
		})
	}
	s.notify(ctx, contracts.NotifyCmd{
		UserID:   driverID,
		Category: categoriaReserva,
		Priority: prioridadAlta,
		Title:    title,
		Message:  message,
		SendPush: true,
		Data: map[string]any{
			"reserva_id":        reservaID.String(),
			"viaje_id":          viajeID.String(),
			"tipo_modificacion": tipoModificacion,
		},
	})
}

func projectAndValidateSegment(
	ctx context.Context,
	q geo.QueryRower,
	routeEWKT string,
	vehicleFrac, maxDetourKm float64,
	pickup, dropoff geo.Point,
) (geo.Projection, geo.Projection, float64, error) {
	pickupProj, err := geo.ProjectPointOnRoute(ctx, q, routeEWKT, pickup)
	if err != nil {
		return geo.Projection{}, geo.Projection{}, 0, err
	}
	dropoffProj, err := geo.ProjectPointOnRoute(ctx, q, routeEWKT, dropoff)
	if err != nil {
		return geo.Projection{}, geo.Projection{}, 0, err
	}
	if pickupProj.DetourKm > maxDetourKm || dropoffProj.DetourKm > maxDetourKm {
		return geo.Projection{}, geo.Projection{}, 0, httpx.Conflict(
			"DEVIATION_EXCEEDED",
			"El punto seleccionado supera el desvio maximo permitido por el conductor.",
		)
	}
	if err := geo.ValidateOrderAhead(vehicleFrac, pickupProj.Fraction, dropoffProj.Fraction); err != nil {
		return geo.Projection{}, geo.Projection{}, 0, httpx.Conflict(
			"INVALID_SEGMENT_ORDER",
			"La recogida debe quedar adelante del vehiculo y antes del destino.",
		)
	}
	segDistKm, err := geo.SegmentDistanceKm(ctx, q, routeEWKT, pickupProj.Fraction, dropoffProj.Fraction)
	if err != nil {
		return geo.Projection{}, geo.Projection{}, 0, err
	}
	return pickupProj, dropoffProj, segDistKm, nil
}

// QuotePrice calcula el precio por asiento y total para un tramo segun el tipo de tarifa del viaje.
func QuotePrice(
	tipoTarifa string,
	tarifaKm, precioAsiento, distKm, fracInicio, fracFin float64,
	seats int,
) (unitPrice float64, totalPrice float64) {
	if seats <= 0 {
		seats = 1
	}
	if tipoTarifa == "por_km" || precioAsiento <= 0 {
		unitPrice = Round2(tarifaKm * math.Max(distKm, 0))
	} else {
		span := fracFin - fracInicio
		if span < 0 {
			span = 0
		}
		if span > 1 {
			span = 1
		}
		unitPrice = Round2(precioAsiento * span)
	}
	totalPrice = Round2(unitPrice * float64(seats))
	return unitPrice, totalPrice
}

func (s *Service) notify(ctx context.Context, cmd contracts.NotifyCmd) {
	if s.notifier == nil {
		return
	}
	if err := s.notifier.Notify(ctx, cmd); err != nil {
		s.logger.WarnContext(ctx, "search_bookings notify failed",
			slog.String("usuario_id", cmd.UserID.String()),
			slog.String("error", err.Error()),
		)
	}
}

func decodeStringSlice(raw []byte) []string {
	if len(raw) == 0 {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func secondsUntil(t time.Time) int {
	rem := int(math.Ceil(time.Until(t).Seconds()))
	if rem < 0 {
		return 0
	}
	return rem
}

func Round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func Round3(v float64) float64 {
	return math.Round(v*1000) / 1000
}
