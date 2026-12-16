package routestrips

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

// Claves de configuracion del flujo de solicitudes.
const (
	claveHoldSegundos    = "reserva.hold_segundos"
	holdSegundosFallback = 60
)

// AcceptRequest acepta una solicitud pendiente dentro de los 60 segundos.
//
// Reparto de responsabilidades con search_bookings: aqui se bloquea el viaje,
// se proyectan los puntos sobre la ruta con PostGIS, se valida el desvio y el
// orden, se cotiza el tramo y se agrega la parada de recogida (tablas propias).
// La reserva la crea el modulo 3 por BookingPort, dentro de esta transaccion.
func (s *Service) AcceptRequest(ctx context.Context, conductorID, solicitudID uuid.UUID) (*AcceptRequestResponse, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}
	if s.booking == nil {
		return nil, httpx.Internal(errors.New("routes_trips: BookingPort no configurado"))
	}
	if s.wallet != nil {
		suficiente, err := s.wallet.HasSufficientCommissionBalance(ctx, conductorID)
		if err != nil {
			return nil, err
		}
		if !suficiente {
			return nil, httpx.CommissionBalanceLow(
				"Tu billetera de comisiones no alcanza el saldo minimo para aceptar solicitudes de viaje.")
		}
	}

	holdTTL := int(s.repo.ConfigFloat(ctx, claveHoldSegundos, holdSegundosFallback))
	if holdTTL <= 0 {
		holdTTL = holdSegundosFallback
	}

	var hold *contracts.HoldReservationResult

	txErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		// 1. Bloquear el viaje para serializar las aceptaciones concurrentes
		//    y traer de una sola vez la solicitud ya proyectada sobre la ruta.
		proy, err := s.repo.LockAndProjectRequest(ctx, tx, solicitudID, conductorID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("La solicitud no existe o no pertenece a un viaje tuyo.")
			}
			return err
		}

		// 2. La solicitud debe seguir vigente.
		if proy.Estado != "pendiente" {
			return httpx.Conflict("REQUEST_NOT_PENDING",
				"La solicitud ya fue respondida o cancelada.")
		}
		if proy.Expirada {
			return httpx.HoldExpired("Pasaron los 60 segundos para responder esta solicitud.")
		}
		if !proy.AceptaReservas {
			return httpx.Conflict("TRIP_NOT_ACCEPTING",
				"El viaje tiene las reservas pausadas.")
		}

		// 3. Validar el desvio contra el maximo declarado por el conductor.
		if proy.DesvioRecogidaKm > proy.DesvioMaximoKm || proy.DesvioDestinoKm > proy.DesvioMaximoKm {
			return httpx.Conflict("DEVIATION_EXCEEDED",
				"El punto solicitado queda fuera del desvio maximo del viaje.")
		}

		// 4. Validar el orden: la recogida no puede quedar detras del vehiculo
		//    y el destino debe ir por delante de la recogida.
		if err := geo.ValidateOrderAhead(proy.FraccionAvanceRuta, proy.FraccionRecogida, proy.FraccionDestino); err != nil {
			return httpx.Conflict("INVALID_SEGMENT_ORDER",
				"El tramo solicitado ya fue recorrido o su destino no esta por delante de la recogida.")
		}

		// 5. Cotizar el tramo sobre la ruta operativa.
		distanciaTramo, err := s.repo.SegmentDistanceKm(ctx, tx, proy.ViajeID, proy.FraccionRecogida, proy.FraccionDestino)
		if err != nil {
			return err
		}
		precio := quoteSegment(proy, distanciaTramo)

		// 6. Registrar las paradas operativas (tablas propias del modulo).
		paradaRecogidaID, err := s.repo.AddStopFromRequest(ctx, tx, addStopFromRequestParams{
			ViajeID:              proy.ViajeID,
			Tipo:                 "recogida",
			Nombre:               proy.NombreRecogida,
			SolicitudID:          solicitudID,
			UsarPuntoRecogida:    true,
			FraccionRuta:         proy.FraccionRecogida,
			DistanciaAcumuladaKm: proy.DistanciaHastaRecogidaKm,
			DesvioKm:             proy.DesvioRecogidaKm,
		})
		if err != nil {
			return err
		}

		paradaDestinoID, err := s.repo.AddStopFromRequest(ctx, tx, addStopFromRequestParams{
			ViajeID:              proy.ViajeID,
			Tipo:                 "descenso",
			Nombre:               proy.NombreDestino,
			SolicitudID:          solicitudID,
			UsarPuntoRecogida:    false,
			FraccionRuta:         proy.FraccionDestino,
			DistanciaAcumuladaKm: proy.DistanciaHastaRecogidaKm + distanciaTramo,
			DesvioKm:             proy.DesvioDestinoKm,
		})
		if err != nil {
			return err
		}

		// 7. La reserva la crea su dueno, search_bookings, en esta transaccion.
		//    Si falla por capacidad (trg_validar_capacidad_reserva), revierte todo.
		hold, err = s.booking.AcceptRequestAndCreateHold(ctx, tx, contracts.AcceptRequestCmd{
			SolicitudID:          solicitudID,
			ViajeID:              proy.ViajeID,
			DriverID:             conductorID,
			MonedaID:             proy.MonedaID,
			ParadaRecogidaID:     &paradaRecogidaID,
			ParadaDestinoID:      &paradaDestinoID,
			FraccionRecogida:     proy.FraccionRecogida,
			FraccionDestino:      proy.FraccionDestino,
			DistanciaReservadaKm: round2(distanciaTramo),
			PrecioOriginal:       precio,
			PrecioTotal:          precio,
			HoldTTLSeconds:       holdTTL,
		})
		return err
	})
	if txErr != nil {
		return nil, txErr
	}
	if hold == nil {
		return nil, httpx.Internal(errors.New("routes_trips: el modulo de reservas no devolvio la retencion"))
	}

	// Recalcular la ruta operativa con las nuevas paradas (best-effort; no revierte el hold aceptado).
	_ = s.RebuildOperationalRoute(ctx, hold.ViajeID)

	// 8. Avisar al pasajero que tiene 60 segundos para confirmar.
	if s.hub != nil {
		s.hub.Publish("user:"+hold.PasajeroID.String(), "request.accepted_hold", map[string]any{
			"reserva_id":     hold.ReservaID.String(),
			"viaje_id":       hold.ViajeID.String(),
			"codigo":         hold.Codigo,
			"precio_total":   hold.PrecioTotal,
			"hold_expira_at": hold.HoldExpiraAt.Format(time.RFC3339),
		})
	}

	// Push al pasajero, despues de confirmar: si falla, la reserva se mantiene.
	s.notify(ctx, contracts.NotifyCmd{
		UserID:   hold.PasajeroID,
		Category: categoriaReserva,
		Priority: prioridadAlta,
		Title:    "Tu solicitud fue aceptada",
		Message: fmt.Sprintf("Confirma tu asiento antes de %d segundos. Total: S/ %.2f.",
			holdTTL, hold.PrecioTotal),
		SendPush: true,
		Data: map[string]any{
			"reserva_id":     hold.ReservaID.String(),
			"viaje_id":       hold.ViajeID.String(),
			"hold_expira_at": hold.HoldExpiraAt.Format(time.RFC3339),
		},
	})

	return &AcceptRequestResponse{
		ReservaID:          hold.ReservaID.String(),
		Codigo:             hold.Codigo,
		SolicitudID:        solicitudID.String(),
		ViajeID:            hold.ViajeID.String(),
		PasajeroID:         hold.PasajeroID.String(),
		Estado:             hold.Estado,
		AsientosReservados: hold.AsientosReservados,
		PrecioTotal:        hold.PrecioTotal,
		HoldExpiraAt:       hold.HoldExpiraAt.Format(time.RFC3339),
		SegundosRestantes:  segundosHasta(hold.HoldExpiraAt),
	}, nil
}

// RejectRequest rechaza una solicitud pendiente con un motivo.
// La actualizacion de solicitud_reserva la hace search_bookings por su puerto.
func (s *Service) RejectRequest(ctx context.Context, conductorID, solicitudID uuid.UUID, req RejectRequestRequest) (*RejectRequestResponse, error) {
	if s.pool == nil {
		return nil, httpx.Internal(errors.New("routes_trips: pool de base de datos no configurado"))
	}
	if s.booking == nil {
		return nil, httpx.Internal(errors.New("routes_trips: BookingPort no configurado"))
	}

	var (
		pasajeroID uuid.UUID
		viajeID    uuid.UUID
	)
	motivo := trimSpace(req.Motivo)

	txErr := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		proy, err := s.repo.LockAndProjectRequest(ctx, tx, solicitudID, conductorID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("La solicitud no existe o no pertenece a un viaje tuyo.")
			}
			return err
		}
		if proy.Estado != "pendiente" {
			return httpx.Conflict("REQUEST_NOT_PENDING",
				"La solicitud ya fue respondida o cancelada.")
		}
		if proy.Expirada {
			return httpx.HoldExpired("Pasaron los 60 segundos para responder esta solicitud.")
		}

		pasajeroID = proy.PasajeroID
		viajeID = proy.ViajeID
		return s.booking.RejectRequest(ctx, tx, solicitudID, conductorID, motivo)
	})
	if txErr != nil {
		return nil, txErr
	}

	if s.hub != nil {
		s.hub.Publish("user:"+pasajeroID.String(), "request.rejected", map[string]any{
			"solicitud_id": solicitudID.String(),
			"motivo":       motivo,
		})
	}

	s.notify(ctx, buildRejectNotification(pasajeroID, viajeID, solicitudID, motivo))

	return &RejectRequestResponse{
		SolicitudID: solicitudID.String(),
		Estado:      "rechazada",
		Motivo:      motivo,
	}, nil
}

func buildRejectNotification(pasajeroID, viajeID, solicitudID uuid.UUID, motivo string) contracts.NotifyCmd {
	message := "El conductor rechazo tu solicitud de reserva. Busca otra salida disponible."
	if motivo != "" {
		message = fmt.Sprintf("El conductor rechazo tu solicitud de reserva. Motivo: %s.", motivo)
	}
	return contracts.NotifyCmd{
		UserID:   pasajeroID,
		Category: categoriaReserva,
		Priority: prioridadAlta,
		Title:    "Solicitud rechazada",
		Message:  message,
		SendPush: true,
		Data: map[string]any{
			"solicitud_id": solicitudID.String(),
			"viaje_id":     viajeID.String(),
			"motivo":       motivo,
		},
	}
}

// quoteSegment calcula el precio del tramo segun el tipo de tarifa del viaje.
//
//	por_km:      tarifa_km * distancia del tramo
//	por_asiento: precio del asiento completo proporcional al tramo recorrido
func quoteSegment(proy *requestProjection, distanciaTramoKm float64) float64 {
	var precioUnitario float64

	if proy.TipoTarifa == tarifaPorKm {
		precioUnitario = proy.TarifaKm * distanciaTramoKm
	} else {
		fraccion := proy.FraccionDestino - proy.FraccionRecogida
		precioUnitario = proy.PrecioAsientoCompleto * fraccion
	}

	return round2(precioUnitario * float64(proy.AsientosSolicitados))
}

// segundosHasta devuelve los segundos que faltan para un instante, nunca negativos.
func segundosHasta(t time.Time) int {
	restante := int(time.Until(t).Seconds())
	if restante < 0 {
		return 0
	}
	return restante
}
