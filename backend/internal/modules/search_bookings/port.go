package searchbookings

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

// BookingAdapter implementa contracts.BookingPort para que routes_trips,
// active_trip_gps y otros modulos operen sobre solicitudes y reservas sin
// escribir directamente en las tablas de search_bookings.
type BookingAdapter struct {
	svc *Service
}

var _ contracts.BookingPort = (*BookingAdapter)(nil)

func NewBookingAdapter(svc *Service) *BookingAdapter {
	return &BookingAdapter{svc: svc}
}

func (s *Service) Port() contracts.BookingPort {
	return NewBookingAdapter(s)
}

func (a *BookingAdapter) AcceptRequestAndCreateHold(
	ctx context.Context,
	tx pgx.Tx,
	cmd contracts.AcceptRequestCmd,
) (*contracts.HoldReservationResult, error) {
	if a.svc == nil {
		return nil, httpx.Internal(errors.New("search_bookings: service no configurado"))
	}

	var out *contracts.HoldReservationResult
	err := db.WithExistingOrNewTx(ctx, tx, a.svc.pool, func(workTx pgx.Tx) error {
		sol, err := a.svc.repo.LockSolicitudByID(ctx, workTx, cmd.SolicitudID)
		if err != nil {
			return err
		}
		if sol.ViajeID != cmd.ViajeID {
			return httpx.Conflict("REQUEST_MISMATCH", "La solicitud no pertenece al viaje indicado.")
		}
		if sol.Estado != "pendiente" {
			return httpx.Conflict("REQUEST_NOT_PENDING", "La solicitud ya no se encuentra pendiente.")
		}
		if sol.ExpiraAt != nil && !sol.ExpiraAt.After(time.Now().UTC()) {
			return httpx.HoldExpired("")
		}

		// Leer puntos geograficos originales de la solicitud.
		var pickupEWKT, dropoffEWKT, pickupName, dropoffName string
		if err := workTx.QueryRow(ctx, `
			SELECT ST_AsEWKT(punto_recogida), ST_AsEWKT(punto_destino),
			       COALESCE(nombre_recogida, ''), COALESCE(nombre_destino, '')
			FROM solicitud_reserva
			WHERE id = $1`, sol.ID).Scan(&pickupEWKT, &dropoffEWKT, &pickupName, &dropoffName); err != nil {
			return db.MapPgError(err)
		}

		ttl := cmd.HoldTTLSeconds
		if ttl <= 0 {
			ttl = defaultHoldSeconds
		}
		holdExpiraAt := time.Now().UTC().Add(time.Duration(ttl) * time.Second)
		mode := "manual"

		if err := a.svc.repo.UpdateSolicitudEstado(ctx, workTx, sol.ID, "aceptada", sol.IntentosConsumidos, &mode, nil); err != nil {
			return err
		}

		var intentoID *uuid.UUID
		var scannedIntento uuid.UUID
		if qErr := workTx.QueryRow(ctx, `
			WITH target AS (
				SELECT id FROM solicitud_intento
				WHERE solicitud_id = $1
				ORDER BY secuencia DESC
				LIMIT 1
			)
			UPDATE solicitud_intento si
			SET resultado = 'aceptada',
			    modo_aceptacion = 'manual',
			    finalizado_at = NOW()
			FROM target
			WHERE si.id = target.id
			RETURNING si.id`, sol.ID).Scan(&scannedIntento); qErr == nil {
			intentoID = &scannedIntento
		} else if !errors.Is(qErr, pgx.ErrNoRows) {
			return db.MapPgError(qErr)
		}

		distKm := math.Max(Round3(cmd.DistanciaReservadaKm), minSegmentDistanceKm)
		res, err := a.svc.repo.InsertReserva(ctx, workTx, insertReservaParams{
			ViajeID:              cmd.ViajeID,
			PasajeroID:           sol.PasajeroID,
			SolicitudID:          &sol.ID,
			SolicitudIntentoID:   intentoID,
			ParadaRecogidaID:     cmd.ParadaRecogidaID,
			ParadaDestinoID:      cmd.ParadaDestinoID,
			FraccionRecogida:     cmd.FraccionRecogida,
			FraccionDestino:      cmd.FraccionDestino,
			DistanciaReservadaKm: distKm,
			AsientosReservados:   sol.AsientosSolicitados,
			PrecioOriginal:       Round2(cmd.PrecioOriginal),
			PrecioTotal:          Round2(cmd.PrecioTotal),
			MonedaID:             cmd.MonedaID,
			HoldExpiraAt:         holdExpiraAt,
			PickupEWKT:           pickupEWKT,
			DropoffEWKT:          dropoffEWKT,
			NombreRecogida:       pickupName,
			NombreDestino:        dropoffName,
		})
		if err != nil {
			return err
		}

		unitPrice := Round2(cmd.PrecioTotal)
		if sol.AsientosSolicitados > 0 {
			unitPrice = Round2(cmd.PrecioTotal / float64(sol.AsientosSolicitados))
		}
		if err := a.svc.repo.SyncReservaSegmentos(
			ctx, workTx, res.ID, cmd.ViajeID,
			cmd.FraccionRecogida, cmd.FraccionDestino,
			sol.AsientosSolicitados, unitPrice,
		); err != nil {
			return err
		}

		if err := a.svc.repo.InsertReservaEvento(
			ctx, workTx, res.ID, &cmd.DriverID,
			"hold_creado", "", "esperando_pasajero",
			"Conductor acepto la solicitud y genero retencion de 60 s", nil,
		); err != nil {
			return err
		}

		out = &contracts.HoldReservationResult{
			ReservaID:          res.ID,
			Codigo:             res.Codigo,
			SolicitudID:        sol.ID,
			ViajeID:            res.ViajeID,
			PasajeroID:         res.PasajeroID,
			Estado:             res.Estado,
			AsientosReservados: res.AsientosReservados,
			PrecioTotal:        res.PrecioTotal,
			HoldExpiraAt:       holdExpiraAt,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (a *BookingAdapter) RejectRequest(
	ctx context.Context,
	tx pgx.Tx,
	solicitudID, driverID uuid.UUID,
	reason string,
) error {
	if a.svc == nil {
		return httpx.Internal(errors.New("search_bookings: service no configurado"))
	}

	return db.WithExistingOrNewTx(ctx, tx, a.svc.pool, func(workTx pgx.Tx) error {
		sol, err := a.svc.repo.LockSolicitudByID(ctx, workTx, solicitudID)
		if err != nil {
			return err
		}
		var viajeConductor uuid.UUID
		if err := workTx.QueryRow(ctx, `SELECT conductor_id FROM viaje WHERE id = $1`, sol.ViajeID).Scan(&viajeConductor); err != nil {
			return db.MapPgError(err)
		}
		if viajeConductor != driverID {
			return httpx.Forbidden("No puedes rechazar una solicitud de un viaje ajeno.")
		}
		if sol.Estado != "pendiente" {
			return httpx.Conflict("REQUEST_NOT_PENDING", "La solicitud ya fue respondida o cancelada.")
		}

		cleanReason := strings.TrimSpace(reason)
		if cleanReason == "" {
			cleanReason = "Solicitud rechazada por el conductor"
		}
		newAttempts := min(sol.IntentosConsumidos+1, maxAttemptsPerTrip)
		mode := "manual"

		if err := a.svc.repo.UpdateSolicitudEstado(ctx, workTx, sol.ID, "rechazada", newAttempts, &mode, &cleanReason); err != nil {
			return err
		}
		return a.svc.repo.FinishLatestAttempt(ctx, workTx, sol.ID, "rechazada", true, false, &mode, &cleanReason)
	})
}

func (a *BookingAdapter) CancelReservationsByTrip(
	ctx context.Context,
	tx pgx.Tx,
	viajeID, actorID uuid.UUID,
	reason string,
) ([]contracts.CancelledBookingInfo, error) {
	if a.svc == nil {
		return nil, httpx.Internal(errors.New("search_bookings: service no configurado"))
	}

	var out []contracts.CancelledBookingInfo
	err := db.WithExistingOrNewTx(ctx, tx, a.svc.pool, func(workTx pgx.Tx) error {
		if err := a.svc.repo.CancelPendingSolicitudesByTrip(ctx, workTx, viajeID, reason); err != nil {
			return err
		}

		reservas, err := a.svc.repo.ListActiveReservasForTripCancellation(ctx, workTx, viajeID)
		if err != nil {
			return err
		}

		cleanReason := strings.TrimSpace(reason)
		if cleanReason == "" {
			cleanReason = "Viaje cancelado por el conductor"
		}

		out = make([]contracts.CancelledBookingInfo, 0, len(reservas))
		for _, res := range reservas {
			if err := a.svc.repo.UpdateReservaEstado(ctx, workTx, res.ID, "cancelada"); err != nil {
				return err
			}
			if err := a.svc.repo.InsertReservaEvento(
				ctx, workTx, res.ID, &actorID,
				"cancelada_por_viaje", res.Estado, "cancelada",
				cleanReason, nil,
			); err != nil {
				return err
			}
			if a.svc.notifier != nil {
				if err := a.svc.notifier.CloseReservationChat(ctx, workTx, res.ID); err != nil {
					return err
				}
			}

			paid, err := a.svc.repo.FindCompletedDigitalPayment(ctx, workTx, res.ID)
			if err != nil {
				return err
			}
			info := contracts.CancelledBookingInfo{
				ReservaID:   res.ID,
				PasajeroID:  res.PasajeroID,
				PrecioTotal: res.PrecioTotal,
			}
			if paid != nil && paid.DigitalPlusWal > 0 {
				info.PagoID = paid.PagoID
				info.WasPaidDigital = true
				info.PrecioTotal = paid.DigitalPlusWal
			}
			out = append(out, info)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (a *BookingAdapter) CompleteEarlyByPassenger(
	ctx context.Context,
	tx pgx.Tx,
	reservaID, userID uuid.UUID,
	dropoff geo.Point,
	newFrac, newDistKm, newPrice float64,
) error {
	if a.svc == nil {
		return httpx.Internal(errors.New("search_bookings: service no configurado"))
	}

	return db.WithExistingOrNewTx(ctx, tx, a.svc.pool, func(workTx pgx.Tx) error {
		res, err := a.svc.repo.LockReservaByID(ctx, workTx, reservaID)
		if err != nil {
			return err
		}
		if res.PasajeroID != userID {
			return httpx.Forbidden("Solo el pasajero titular puede finalizar anticipadamente.")
		}
		if res.Estado != "en_curso" && res.Estado != "confirmada" {
			return httpx.Conflict("RESERVATION_NOT_ACTIVE", "La reserva no esta activa para finalizar.")
		}
		safePrice := Round2(math.Max(newPrice, 0))
		safeDist := Round3(math.Max(newDistKm, 0))
		diff := Round2(safePrice - res.PrecioTotal)

		if _, err := a.svc.repo.InsertReservaModificacion(
			ctx, workTx, res.ID, userID, "finalizacion_anticipada",
			map[string]any{"fraccion_destino": res.FraccionDestino, "precio": res.PrecioTotal},
			map[string]any{"fraccion_destino": newFrac, "precio": safePrice, "lat": dropoff.Lat, "lng": dropoff.Lng},
			"Finalizacion anticipada confirmada por pasajero", diff,
		); err != nil {
			return err
		}
		if err := a.svc.repo.CompleteEarlyReserva(ctx, workTx, res.ID, dropoff, newFrac, safeDist, safePrice); err != nil {
			return err
		}
		if err := a.svc.repo.InsertReservaEvento(
			ctx, workTx, res.ID, &userID,
			"finalizacion_anticipada", res.Estado, "completada",
			fmt.Sprintf("Recorrido finalizado anticipadamente (%.2f km)", safeDist), nil,
		); err != nil {
			return err
		}
		if a.svc.notifier != nil {
			return a.svc.notifier.CloseReservationChat(ctx, workTx, res.ID)
		}
		return nil
	})
}

func (a *BookingAdapter) MarkReservationNoShow(
	ctx context.Context,
	tx pgx.Tx,
	reservaID, driverID uuid.UUID,
) error {
	if a.svc == nil {
		return httpx.Internal(errors.New("search_bookings: service no configurado"))
	}

	return db.WithExistingOrNewTx(ctx, tx, a.svc.pool, func(workTx pgx.Tx) error {
		res, err := a.svc.repo.LockReservaByID(ctx, workTx, reservaID)
		if err != nil {
			return err
		}
		var conductorID uuid.UUID
		if err := workTx.QueryRow(ctx, `SELECT conductor_id FROM viaje WHERE id = $1`, res.ViajeID).Scan(&conductorID); err != nil {
			return db.MapPgError(err)
		}
		if conductorID != driverID {
			return httpx.Forbidden("Solo el conductor del viaje puede marcar no-show.")
		}
		if res.Estado != "confirmada" {
			return httpx.Conflict("INVALID_RESERVATION_STATE", "Solo una reserva confirmada antes de abordar puede marcarse no-show.")
		}
		if err := a.svc.repo.UpdateReservaEstado(ctx, workTx, res.ID, "no_show"); err != nil {
			return err
		}
		if err := a.svc.repo.InsertReservaEvento(ctx, workTx, res.ID, &driverID, "no_show", res.Estado, "no_show", "Pasajero no se presento dentro del tiempo de espera", nil); err != nil {
			return err
		}
		if a.svc.notifier != nil {
			return a.svc.notifier.CloseReservationChat(ctx, workTx, res.ID)
		}
		return nil
	})
}

func (a *BookingAdapter) MarkReservationBoarded(
	ctx context.Context,
	tx pgx.Tx,
	reservaID, driverID uuid.UUID,
) error {
	if a.svc == nil {
		return httpx.Internal(errors.New("search_bookings: service no configurado"))
	}

	return db.WithExistingOrNewTx(ctx, tx, a.svc.pool, func(workTx pgx.Tx) error {
		res, err := a.svc.repo.LockReservaByID(ctx, workTx, reservaID)
		if err != nil {
			return err
		}
		var conductorID uuid.UUID
		if err := workTx.QueryRow(ctx, `SELECT conductor_id FROM viaje WHERE id = $1`, res.ViajeID).Scan(&conductorID); err != nil {
			return db.MapPgError(err)
		}
		if conductorID != driverID {
			return httpx.Forbidden("Solo el conductor del viaje puede confirmar el abordaje.")
		}
		if res.Estado != "confirmada" {
			return httpx.Conflict("INVALID_RESERVATION_STATE", "Solo una reserva confirmada puede pasar a en_curso.")
		}
		if err := a.svc.repo.MarkReservaBoarded(ctx, workTx, res.ID); err != nil {
			return err
		}
		return a.svc.repo.InsertReservaEvento(ctx, workTx, res.ID, &driverID, "pasajero_abordo", res.Estado, "en_curso", "Pasajero abordo el vehiculo", nil)
	})
}

func (a *BookingAdapter) MarkReservationCompleted(
	ctx context.Context,
	tx pgx.Tx,
	reservaID uuid.UUID,
) error {
	if a.svc == nil {
		return httpx.Internal(errors.New("search_bookings: service no configurado"))
	}

	return db.WithExistingOrNewTx(ctx, tx, a.svc.pool, func(workTx pgx.Tx) error {
		res, err := a.svc.repo.LockReservaByID(ctx, workTx, reservaID)
		if err != nil {
			return err
		}
		if res.Estado != "en_curso" && res.Estado != "confirmada" {
			return httpx.Conflict("INVALID_RESERVATION_STATE", "La reserva no puede completarse en su estado actual.")
		}
		if err := a.svc.repo.MarkReservaCompleted(ctx, workTx, res.ID); err != nil {
			return err
		}
		if err := a.svc.repo.InsertReservaEvento(ctx, workTx, res.ID, nil, "reserva_completada", res.Estado, "completada", "Reserva finalizada al completar el viaje", nil); err != nil {
			return err
		}
		if a.svc.notifier != nil {
			return a.svc.notifier.CloseReservationChat(ctx, workTx, res.ID)
		}
		return nil
	})
}

// CancelReservation cancela una sola reserva. El modulo 4 calcula el reembolso
// y registra reserva_cancelacion; search_bookings, dueno de reserva, aplica el
// cambio de estado y el evento de auditoria dentro de la misma transaccion.
func (a *BookingAdapter) CancelReservation(
	ctx context.Context,
	tx pgx.Tx,
	reservaID, actorID uuid.UUID,
	reason string,
) error {
	if a.svc == nil {
		return httpx.Internal(errors.New("search_bookings: service no configurado"))
	}

	return db.WithExistingOrNewTx(ctx, tx, a.svc.pool, func(workTx pgx.Tx) error {
		res, err := a.svc.repo.LockReservaByID(ctx, workTx, reservaID)
		if err != nil {
			return err
		}
		if res.PasajeroID != actorID {
			var conductorID uuid.UUID
			if err := workTx.QueryRow(ctx, `SELECT conductor_id FROM viaje WHERE id = $1`, res.ViajeID).Scan(&conductorID); err != nil {
				return db.MapPgError(err)
			}
			if conductorID != actorID {
				return httpx.Forbidden("Solo el pasajero o el conductor de la reserva pueden cancelarla.")
			}
		}
		if res.Estado != "confirmada" && res.Estado != "en_curso" {
			return httpx.Conflict("INVALID_RESERVATION_STATE", "La reserva no puede cancelarse en su estado actual.")
		}

		cleanReason := strings.TrimSpace(reason)
		if cleanReason == "" {
			cleanReason = "Cancelacion individual de reserva"
		}
		if err := a.svc.repo.UpdateReservaEstado(ctx, workTx, res.ID, "cancelada"); err != nil {
			return err
		}
		if err := a.svc.repo.InsertReservaEvento(
			ctx, workTx, res.ID, &actorID,
			"cancelada_individual", res.Estado, "cancelada", cleanReason, nil,
		); err != nil {
			return err
		}
		if a.svc.notifier != nil {
			return a.svc.notifier.CloseReservationChat(ctx, workTx, res.ID)
		}
		return nil
	})
}
