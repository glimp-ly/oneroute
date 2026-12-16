package paymentswallets

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
)

type reservationSnapshot struct {
	ReservaID      uuid.UUID
	ViajeID        uuid.UUID
	PasajeroID     uuid.UUID
	ConductorID    uuid.UUID
	MonedaID       uuid.UUID
	PrecioOriginal float64
	PrecioTotal    float64
	Estado         string
}

func loadLockedReservation(ctx context.Context, q db.DBTX, reservaID uuid.UUID) (*reservationSnapshot, error) {
	return loadReservationSnapshot(ctx, q, reservaID, true)
}

func readReservationSnapshot(ctx context.Context, q db.DBTX, reservaID uuid.UUID) (*reservationSnapshot, error) {
	return loadReservationSnapshot(ctx, q, reservaID, false)
}

func loadReservationSnapshot(ctx context.Context, q db.DBTX, reservaID uuid.UUID, forUpdate bool) (*reservationSnapshot, error) {
	query := `
		SELECT r.id,
		       r.viaje_id,
		       r.pasajero_id,
		       v.conductor_id,
		       r.moneda_id,
		       r.precio_original::float8,
		       r.precio_total::float8,
		       r.estado
		FROM reserva r
		JOIN viaje v ON v.id = r.viaje_id
		WHERE r.id = $1`
	if forUpdate {
		query += "\n\t\tFOR UPDATE OF r"
	}

	var snap reservationSnapshot
	err := q.QueryRow(ctx, query, reservaID).Scan(
		&snap.ReservaID,
		&snap.ViajeID,
		&snap.PasajeroID,
		&snap.ConductorID,
		&snap.MonedaID,
		&snap.PrecioOriginal,
		&snap.PrecioTotal,
		&snap.Estado,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.NotFound("Reserva no encontrada.")
		}
		return nil, db.MapPgError(err)
	}
	return &snap, nil
}

const findInitialPaymentSQL = `
		SELECT id
		FROM pago
		WHERE reserva_id = $1
		  AND tipo_concepto = 'reserva_inicial'
		  AND (
		      estado IN ('pagado', 'reembolsado', 'parcialmente_reembolsado')
		      OR (estado = 'pendiente' AND monto_efectivo > 0 AND EXISTS (
		          SELECT 1 FROM pago_intento pi WHERE pi.pago_id = pago.id
		      ))
		  )
		ORDER BY created_at DESC
		LIMIT 1
	`

func findInitialPaymentID(ctx context.Context, q db.DBTX, reservaID uuid.UUID) (uuid.UUID, error) {
	var pagoID uuid.UUID
	err := q.QueryRow(ctx, findInitialPaymentSQL, reservaID).Scan(&pagoID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, nil
		}
		return uuid.Nil, db.MapPgError(err)
	}
	return pagoID, nil
}

func isProductionEnv() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production")
}

func effectiveSimulatedOutcome(raw string) string {
	if isProductionEnv() {
		return ""
	}
	return normalizeSimulatedOutcome(raw)
}

// findPaymentByClientEvent locates a payment already created for an offline
// client event so replayed boarding requests do not charge twice.
func findPaymentByClientEvent(ctx context.Context, q db.DBTX, clientEventID uuid.UUID) (uuid.UUID, error) {
	var pagoID uuid.UUID
	err := q.QueryRow(ctx, `
		SELECT pago_id
		FROM pago_intento
		WHERE client_event_id = $1
		LIMIT 1
	`, clientEventID).Scan(&pagoID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, nil
		}
		return uuid.Nil, db.MapPgError(err)
	}
	return pagoID, nil
}

func loadPaymentResult(ctx context.Context, q db.DBTX, pagoID uuid.UUID) (*PaymentResultDTO, error) {
	var dto PaymentResultDTO
	var metodoFinal string
	err := q.QueryRow(ctx, `
		SELECT p.id,
		       p.estado,
		       p.metodo_original,
		       COALESCE(p.metodo_final, ''),
		       p.monto_bruto::float8,
		       p.monto_descuento::float8,
		       p.monto_total::float8,
		       p.monto_billetera::float8,
		       p.monto_digital::float8,
		       p.monto_efectivo::float8,
		       COALESCE((
		           SELECT SUM(c.monto_comision)::float8
		           FROM comision_viaje c
		           WHERE c.pago_id = p.id
		       ), 0)
		FROM pago p
		WHERE p.id = $1
	`, pagoID).Scan(
		&dto.PagoID,
		&dto.Estado,
		&dto.MetodoOriginal,
		&metodoFinal,
		&dto.MontoBruto,
		&dto.MontoDescuento,
		&dto.MontoTotal,
		&dto.MontoBilletera,
		&dto.MontoDigital,
		&dto.MontoEfectivo,
		&dto.ComisionMonto,
	)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	dto.MetodoFinal = metodoFinal
	dto.RequiereConfirmacionEfectivo = dto.Estado == "pendiente" && dto.MontoEfectivo > 0.005
	return &dto, nil
}

func nextAttemptNumber(ctx context.Context, q db.DBTX, pagoID uuid.UUID) (int, error) {
	var number int
	if err := q.QueryRow(ctx, `
		SELECT COALESCE(MAX(numero_intento), 0) + 1
		FROM pago_intento
		WHERE pago_id = $1
	`, pagoID).Scan(&number); err != nil {
		return 0, db.MapPgError(err)
	}
	return number, nil
}

func insertPaymentAttempt(
	ctx context.Context,
	q db.DBTX,
	pagoID uuid.UUID,
	number int,
	method string,
	provider string,
	externalRef string,
	clientEventID *uuid.UUID,
	amount float64,
	state string,
	failureReason string,
	authorizedBy *uuid.UUID,
) error {
	_, err := q.Exec(ctx, `
		INSERT INTO pago_intento (
			pago_id, numero_intento, metodo, proveedor, referencia_externa,
			client_event_id, monto, estado, motivo_fallo, finalizado_at, autorizado_por
		)
		VALUES (
			$1, $2, $3, NULLIF($4, ''), NULLIF($5, ''), $6, $7::numeric(12,2), $8,
			NULLIF($9, ''), CASE WHEN $8 IN ('exitoso', 'fallido', 'cancelado') THEN NOW() ELSE NULL END, $10
		)
		ON CONFLICT (client_event_id) DO NOTHING
	`,
		pagoID,
		number,
		method,
		strings.TrimSpace(provider),
		strings.TrimSpace(externalRef),
		clientEventID,
		moneyString(amount),
		state,
		strings.TrimSpace(failureReason),
		authorizedBy,
	)
	if err != nil {
		return db.MapPgError(err)
	}
	return nil
}

func ensureWalletRow(ctx context.Context, q db.DBTX, userID, monedaID uuid.UUID, walletType string, allowNegative bool) error {
	_, err := q.Exec(ctx, `
		INSERT INTO billetera (usuario_id, tipo, moneda_id, saldo, permite_saldo_negativo, activa)
		VALUES ($1, $2, $3, 0, $4, TRUE)
		ON CONFLICT (usuario_id, tipo, moneda_id) DO NOTHING
	`, userID, walletType, monedaID, allowNegative)
	if err != nil {
		return db.MapPgError(err)
	}
	return nil
}

func (p *Port) gatewayOrDefault() providers.PaymentGateway {
	if p != nil && p.payments != nil {
		return p.payments
	}
	return providers.NewMockPaymentGateway("success")
}

type paymentDB struct {
	read  db.DBTX
	runTx func(ctx context.Context, fn func(pgx.Tx) error) error
}

func (p *Port) defaultPaymentDB() paymentDB {
	return paymentDB{
		read: p.pool,
		runTx: func(ctx context.Context, fn func(pgx.Tx) error) error {
			return db.WithTx(ctx, p.pool, fn)
		},
	}
}

type prechargedOutcome struct {
	pagoID        uuid.UUID
	digitalAmount float64
	chargeStatus  string
	externalRef   string
	failureReason string
}

func (p *Port) executeDigitalCharge(
	ctx context.Context,
	pagoID, usuarioID uuid.UUID,
	amount float64,
	idempotencyID uuid.UUID,
	simulatedOutcome string,
) (status, externalRef, failureReason string, err error) {
	charge, chargeErr := p.gatewayOrDefault().ChargeDigital(ctx, providers.ChargeRequest{
		PagoID:           pagoID,
		UsuarioID:        usuarioID,
		Amount:           amount,
		Currency:         "PEN",
		IdempotencyID:    idempotencyID,
		SimulatedOutcome: effectiveSimulatedOutcome(simulatedOutcome),
	})
	if chargeErr != nil {
		return "", "", "", httpx.Internal(chargeErr)
	}
	if charge == nil {
		return "", "", "", httpx.Internal(errors.New("payments_wallets: charge result is nil"))
	}
	if charge.Status != "succeeded" && charge.Status != "exitoso" {
		return "failed", charge.ExternalRef, charge.FailureReason, nil
	}
	return "succeeded", charge.ExternalRef, charge.FailureReason, nil
}

func validateSettleReservation(snap *reservationSnapshot, cmd contracts.SettlePaymentCmd) error {
	if cmd.PasajeroID != uuid.Nil && cmd.PasajeroID != snap.PasajeroID {
		return httpx.Forbidden("La reserva no pertenece al pasajero indicado.")
	}
	if cmd.ConductorID != uuid.Nil && cmd.ConductorID != snap.ConductorID {
		return httpx.Forbidden("La reserva no pertenece al conductor indicado.")
	}
	switch snap.Estado {
	case "cancelada", "no_show", "expirada":
		return httpx.Conflict("RESERVATION_NOT_PAYABLE", "La reserva no admite cobros en su estado actual.")
	}
	return nil
}

func findExistingSettlement(ctx context.Context, q db.DBTX, reservaID, clientEventID uuid.UUID) (*contracts.SettlePaymentResult, error) {
	if clientEventID != uuid.Nil {
		existingID, err := findPaymentByClientEvent(ctx, q, clientEventID)
		if err != nil {
			return nil, err
		}
		if existingID != uuid.Nil {
			dto, err := loadPaymentResult(ctx, q, existingID)
			if err != nil {
				return nil, err
			}
			return paymentResultToContract(dto), nil
		}
	}

	existingID, err := findInitialPaymentID(ctx, q, reservaID)
	if err != nil {
		return nil, err
	}
	if existingID != uuid.Nil {
		dto, err := loadPaymentResult(ctx, q, existingID)
		if err != nil {
			return nil, err
		}
		return paymentResultToContract(dto), nil
	}
	return nil, nil
}

func computeSettleAmounts(
	ctx context.Context,
	q db.DBTX,
	snap *reservationSnapshot,
	cmd contracts.SettlePaymentCmd,
	forUpdate bool,
) (gross, discount, total float64, promo *promotionRow, err error) {
	gross = roundMoney(snap.PrecioTotal)
	if gross <= 0 {
		gross = roundMoney(cmd.Amount)
	}
	if gross <= 0 {
		return 0, 0, 0, nil, httpx.Validation("El monto de la reserva no es valido.", nil)
	}

	if code := strings.TrimSpace(cmd.PromoCode); code != "" {
		if forUpdate {
			promo, err = findPromotionForUpdate(ctx, q, code)
		} else {
			promo, err = findPromotionSnapshot(ctx, q, code)
		}
		if err != nil {
			return 0, 0, 0, nil, err
		}
		discount, err = validatePromotionSnapshot(ctx, q, promo, snap.PasajeroID, gross)
		if err != nil {
			return 0, 0, 0, nil, err
		}
	}

	total = roundMoney(gross - discount)
	if total < 0 {
		total = 0
	}
	return gross, discount, total, promo, nil
}

// SettleRidePayment applies promotions, splits wallet/digital/cash, charges the
// gateway and settles commissions according to the triple-wallet rules.
func (p *Port) SettleRidePayment(ctx context.Context, tx pgx.Tx, cmd contracts.SettlePaymentCmd) (*contracts.SettlePaymentResult, error) {
	if p == nil || (p.pool == nil && tx == nil) {
		return nil, fmt.Errorf("payments_wallets: pool is nil")
	}
	if cmd.ReservaID == uuid.Nil {
		return nil, httpx.Validation("El identificador de reserva es obligatorio.", nil)
	}

	method := normalizePaymentMethod(cmd.MetodoOriginal)
	if method == "" {
		method = PaymentMethodCash
	}
	if !validPaymentMethod(method) {
		return nil, httpx.Validation("Metodo de pago invalido.", map[string]string{"metodo_original": cmd.MetodoOriginal})
	}
	if cmd.Currency != "" && !strings.EqualFold(strings.TrimSpace(cmd.Currency), "PEN") {
		return nil, httpx.Validation("La moneda oficial es PEN.", map[string]string{"currency": cmd.Currency})
	}

	if tx != nil {
		return p.settleRidePaymentInTx(ctx, tx, cmd, method, nil)
	}
	return p.settleRidePaymentOutOfTx(ctx, p.defaultPaymentDB(), cmd, method)
}

func (p *Port) settleRidePaymentOutOfTx(
	ctx context.Context,
	pdb paymentDB,
	cmd contracts.SettlePaymentCmd,
	method string,
) (*contracts.SettlePaymentResult, error) {
	snap, err := readReservationSnapshot(ctx, pdb.read, cmd.ReservaID)
	if err != nil {
		return nil, err
	}
	if err := validateSettleReservation(snap, cmd); err != nil {
		return nil, err
	}
	if existing, err := findExistingSettlement(ctx, pdb.read, snap.ReservaID, cmd.ClientEventID); err != nil {
		return nil, err
	} else if existing != nil {
		return existing, nil
	}

	_, _, total, _, err := computeSettleAmounts(ctx, pdb.read, snap, cmd, false)
	if err != nil {
		return nil, err
	}
	_, digitalAmount, _, err := splitPayment(ctx, pdb.read, snap.PasajeroID, method, total)
	if err != nil {
		return nil, err
	}

	precharged := prechargedOutcome{
		pagoID:        uuid.New(),
		digitalAmount: digitalAmount,
		chargeStatus:  "succeeded",
	}
	if digitalAmount > 0 {
		idempotencyID := precharged.pagoID
		if cmd.ClientEventID != uuid.Nil {
			idempotencyID = cmd.ClientEventID
		}
		precharged.chargeStatus, precharged.externalRef, precharged.failureReason, err = p.executeDigitalCharge(
			ctx, precharged.pagoID, snap.PasajeroID, digitalAmount, idempotencyID, cmd.SimulatedOutcome,
		)
		if err != nil {
			return nil, err
		}
	}

	var result *contracts.SettlePaymentResult
	if err := pdb.runTx(ctx, func(tx pgx.Tx) error {
		var txErr error
		result, txErr = p.settleRidePaymentInTx(ctx, tx, cmd, method, &precharged)
		return txErr
	}); err != nil {
		return nil, err
	}
	return result, nil
}

func (p *Port) settleRidePaymentInTx(
	ctx context.Context,
	tx pgx.Tx,
	cmd contracts.SettlePaymentCmd,
	method string,
	precharged *prechargedOutcome,
) (*contracts.SettlePaymentResult, error) {
	snap, err := loadLockedReservation(ctx, tx, cmd.ReservaID)
	if err != nil {
		return nil, err
	}
	if err := validateSettleReservation(snap, cmd); err != nil {
		return nil, err
	}
	if existing, err := findExistingSettlement(ctx, tx, snap.ReservaID, cmd.ClientEventID); err != nil {
		return nil, err
	} else if existing != nil {
		return existing, nil
	}

	gross, discount, total, promo, err := computeSettleAmounts(ctx, tx, snap, cmd, true)
	if err != nil {
		return nil, err
	}
	walletAmount, digitalAmount, cashAmount, err := splitPayment(ctx, tx, snap.PasajeroID, method, total)
	if err != nil {
		return nil, err
	}

	pagoID := uuid.New()
	chargeStatus := "succeeded"
	externalRef := ""
	failureReason := ""

	if precharged != nil {
		if math.Abs(digitalAmount-precharged.digitalAmount) > 0.005 {
			return nil, httpx.Conflict("CONCURRENCY_CONFLICT", "El monto digital cambio durante el procesamiento del pago. Intenta nuevamente.")
		}
		pagoID = precharged.pagoID
		chargeStatus = precharged.chargeStatus
		externalRef = precharged.externalRef
		failureReason = precharged.failureReason
	} else if digitalAmount > 0 {
		idempotencyID := pagoID
		if cmd.ClientEventID != uuid.Nil {
			idempotencyID = cmd.ClientEventID
		}
		chargeStatus, externalRef, failureReason, err = p.executeDigitalCharge(
			ctx, pagoID, snap.PasajeroID, digitalAmount, idempotencyID, cmd.SimulatedOutcome,
		)
		if err != nil {
			return nil, err
		}
	}

	estado := "pagado"
	finalMethod := effectivePaymentMethod(walletAmount, digitalAmount, cashAmount)
	if isDirectP2PMethod(method) {
		finalMethod = method
	} else if chargeStatus == "failed" {
		estado = "fallido"
	} else if cashAmount > 0.005 {
		estado = "pendiente"
	}
	if total <= 0 {
		finalMethod = method
	}

	var confirmedAt any
	if estado == "pagado" {
		confirmedAt = time.Now()
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO pago (
			id, reserva_id, pasajero_id, moneda_id, tipo_concepto,
			metodo_original, metodo_final, monto_bruto, monto_descuento, monto_total,
			monto_billetera, monto_digital, monto_efectivo, estado, confirmado_at
		)
		VALUES (
			$1, $2, $3, $4, 'reserva_inicial',
			$5, $6, $7::numeric(12,2), $8::numeric(12,2), $9::numeric(12,2),
			$10::numeric(12,2), $11::numeric(12,2), $12::numeric(12,2), $13, $14
		)
	`,
		pagoID,
		snap.ReservaID,
		snap.PasajeroID,
		snap.MonedaID,
		method,
		finalMethod,
		moneyString(gross),
		moneyString(discount),
		moneyString(total),
		moneyString(walletAmount),
		moneyString(digitalAmount),
		moneyString(cashAmount),
		estado,
		confirmedAt,
	); err != nil {
		return nil, db.MapPgError(err)
	}

	var clientEvent *uuid.UUID
	if cmd.ClientEventID != uuid.Nil {
		eventID := cmd.ClientEventID
		clientEvent = &eventID
	}

	attemptNumber := 1
	if digitalAmount > 0 {
		digitalState := "exitoso"
		if chargeStatus == "failed" {
			digitalState = "fallido"
		}
		if err := insertPaymentAttempt(
			ctx, tx, pagoID, attemptNumber, PaymentMethodDigital, "payment_gateway",
			externalRef, clientEvent, digitalAmount, digitalState, failureReason, nil,
		); err != nil {
			return nil, err
		}
		attemptNumber++
		clientEvent = nil
	}

	if chargeStatus == "failed" {
		dto, err := loadPaymentResult(ctx, tx, pagoID)
		if err != nil {
			return nil, err
		}
		return paymentResultToContract(dto), nil
	}

	if promo != nil {
		if err := recordPromotionApplication(ctx, tx, promo, snap.ReservaID, snap.PasajeroID, discount); err != nil {
			return nil, err
		}
	}

	if walletAmount > 0.005 {
		if _, err := payWithPassengerWallet(ctx, tx, pagoID, snap.PasajeroID, walletAmount); err != nil {
			return nil, err
		}
		if err := insertPaymentAttempt(
			ctx, tx, pagoID, attemptNumber, PaymentMethodWallet, "", "", clientEvent,
			walletAmount, "exitoso", "", nil,
		); err != nil {
			return nil, err
		}
		attemptNumber++
		clientEvent = nil
	}

	if isDirectP2PMethod(method) {
		if total > 0.005 {
			if err := insertPaymentAttempt(
				ctx, tx, pagoID, attemptNumber, method, "directo", "", clientEvent,
				cashAmount, "exitoso", "", nil,
			); err != nil {
				return nil, err
			}
		}
	} else if cashAmount > 0.005 {
		var authorizedBy *uuid.UUID
		if err := insertPaymentAttempt(
			ctx, tx, pagoID, attemptNumber, PaymentMethodCash, "", "", clientEvent,
			cashAmount, "pendiente", "", authorizedBy,
		); err != nil {
			return nil, err
		}
	}

	if estado == "pagado" {
		origenPago := method
		if !isDirectP2PMethod(method) {
			origenPago = effectivePaymentMethod(walletAmount, digitalAmount, cashAmount)
		}
		if err := p.applyRideAccounting(ctx, tx, pagoID, snap, origenPago, gross, walletAmount, digitalAmount, cashAmount); err != nil {
			return nil, err
		}
	}

	dto, err := loadPaymentResult(ctx, tx, pagoID)
	if err != nil {
		return nil, err
	}
	return paymentResultToContract(dto), nil
}

func validateTipReservation(snap *reservationSnapshot, cmd contracts.TipCmd) error {
	if cmd.EvaluadorID != uuid.Nil && cmd.EvaluadorID != snap.PasajeroID {
		return httpx.Forbidden("Solo el pasajero puede enviar una propina al conductor.")
	}
	if cmd.EvaluadoID != uuid.Nil && cmd.EvaluadoID != snap.ConductorID {
		return httpx.Forbidden("La propina solo puede dirigirse al conductor de la reserva.")
	}
	if snap.Estado != "completada" {
		return httpx.Conflict("TIP_NOT_ALLOWED", "La propina solo se permite al finalizar el viaje.")
	}
	return nil
}

func findExistingTipPayment(ctx context.Context, q db.DBTX, clientEventID uuid.UUID) (uuid.UUID, error) {
	if clientEventID == uuid.Nil {
		return uuid.Nil, nil
	}
	var existing uuid.UUID
	err := q.QueryRow(ctx, `
		SELECT p.id
		FROM pago p
		JOIN pago_intento pi ON pi.pago_id = p.id
		WHERE pi.client_event_id = $1
		  AND p.tipo_concepto = 'propina'
		LIMIT 1
	`, clientEventID).Scan(&existing)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, nil
		}
		return uuid.Nil, db.MapPgError(err)
	}
	return existing, nil
}

// ProcessTipPayment charges an optional tip and credits the driver in full.
func (p *Port) ProcessTipPayment(ctx context.Context, tx pgx.Tx, cmd contracts.TipCmd) (uuid.UUID, error) {
	if p == nil || (p.pool == nil && tx == nil) {
		return uuid.Nil, fmt.Errorf("payments_wallets: pool is nil")
	}
	if cmd.ReservaID == uuid.Nil {
		return uuid.Nil, httpx.Validation("El identificador de reserva es obligatorio.", nil)
	}
	amount := roundMoney(cmd.Amount)
	if amount <= 0 {
		return uuid.Nil, httpx.Validation("El monto de la propina debe ser mayor a cero.", nil)
	}
	method := normalizePaymentMethod(cmd.Metodo)
	if method == "" {
		method = PaymentMethodDigital
	}
	if !validPaymentMethod(method) {
		return uuid.Nil, httpx.Validation("Metodo de pago invalido.", map[string]string{"metodo": cmd.Metodo})
	}

	if tx != nil {
		return p.processTipPaymentInTx(ctx, tx, cmd, method, amount, nil)
	}
	return p.processTipPaymentOutOfTx(ctx, p.defaultPaymentDB(), cmd, method, amount)
}

func (p *Port) processTipPaymentOutOfTx(
	ctx context.Context,
	pdb paymentDB,
	cmd contracts.TipCmd,
	method string,
	amount float64,
) (uuid.UUID, error) {
	snap, err := readReservationSnapshot(ctx, pdb.read, cmd.ReservaID)
	if err != nil {
		return uuid.Nil, err
	}
	if err := validateTipReservation(snap, cmd); err != nil {
		return uuid.Nil, err
	}
	if existing, err := findExistingTipPayment(ctx, pdb.read, cmd.ClientEventID); err != nil {
		return uuid.Nil, err
	} else if existing != uuid.Nil {
		return existing, nil
	}

	_, digitalAmount, _, err := splitPayment(ctx, pdb.read, snap.PasajeroID, method, amount)
	if err != nil {
		return uuid.Nil, err
	}

	precharged := prechargedOutcome{
		pagoID:        uuid.New(),
		digitalAmount: digitalAmount,
		chargeStatus:  "succeeded",
	}
	if digitalAmount > 0 {
		idempotencyID := precharged.pagoID
		if cmd.ClientEventID != uuid.Nil {
			idempotencyID = cmd.ClientEventID
		}
		precharged.chargeStatus, precharged.externalRef, precharged.failureReason, err = p.executeDigitalCharge(
			ctx, precharged.pagoID, snap.PasajeroID, digitalAmount, idempotencyID, cmd.SimulatedOutcome,
		)
		if err != nil {
			return uuid.Nil, err
		}
		if precharged.chargeStatus == "failed" {
			return uuid.Nil, paymentFailed("No se pudo procesar la propina. Intenta nuevamente.")
		}
	}

	var pagoID uuid.UUID
	if err := pdb.runTx(ctx, func(tx pgx.Tx) error {
		var txErr error
		pagoID, txErr = p.processTipPaymentInTx(ctx, tx, cmd, method, amount, &precharged)
		return txErr
	}); err != nil {
		return uuid.Nil, err
	}
	return pagoID, nil
}

func (p *Port) processTipPaymentInTx(
	ctx context.Context,
	tx pgx.Tx,
	cmd contracts.TipCmd,
	method string,
	amount float64,
	precharged *prechargedOutcome,
) (uuid.UUID, error) {
	snap, err := loadLockedReservation(ctx, tx, cmd.ReservaID)
	if err != nil {
		return uuid.Nil, err
	}
	if err := validateTipReservation(snap, cmd); err != nil {
		return uuid.Nil, err
	}
	if existing, err := findExistingTipPayment(ctx, tx, cmd.ClientEventID); err != nil {
		return uuid.Nil, err
	} else if existing != uuid.Nil {
		return existing, nil
	}

	walletAmount, digitalAmount, cashAmount, err := splitPayment(ctx, tx, snap.PasajeroID, method, amount)
	if err != nil {
		return uuid.Nil, err
	}

	newPagoID := uuid.New()
	chargeStatus := "succeeded"
	externalRef := ""
	failureReason := ""

	if precharged != nil {
		if math.Abs(digitalAmount-precharged.digitalAmount) > 0.005 {
			return uuid.Nil, httpx.Conflict("CONCURRENCY_CONFLICT", "El monto digital cambio durante el procesamiento de la propina. Intenta nuevamente.")
		}
		newPagoID = precharged.pagoID
		chargeStatus = precharged.chargeStatus
		externalRef = precharged.externalRef
		failureReason = precharged.failureReason
	} else if digitalAmount > 0 {
		idempotencyID := newPagoID
		if cmd.ClientEventID != uuid.Nil {
			idempotencyID = cmd.ClientEventID
		}
		chargeStatus, externalRef, failureReason, err = p.executeDigitalCharge(
			ctx, newPagoID, snap.PasajeroID, digitalAmount, idempotencyID, cmd.SimulatedOutcome,
		)
		if err != nil {
			return uuid.Nil, err
		}
	}

	if chargeStatus == "failed" {
		return uuid.Nil, paymentFailed("No se pudo procesar la propina. Intenta nuevamente.")
	}

	estado := "pagado"
	if cashAmount > 0.005 {
		estado = "pendiente"
	}
	finalMethod := effectivePaymentMethod(walletAmount, digitalAmount, cashAmount)

	var confirmedAt any
	if estado == "pagado" {
		confirmedAt = time.Now()
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO pago (
			id, reserva_id, pasajero_id, moneda_id, tipo_concepto,
			metodo_original, metodo_final, monto_bruto, monto_descuento, monto_total,
			monto_billetera, monto_digital, monto_efectivo, estado, confirmado_at
		)
		VALUES (
			$1, $2, $3, $4, 'propina',
			$5, $6, $7::numeric(12,2), 0, $7::numeric(12,2),
			$8::numeric(12,2), $9::numeric(12,2), $10::numeric(12,2), $11, $12
		)
	`,
		newPagoID,
		snap.ReservaID,
		snap.PasajeroID,
		snap.MonedaID,
		method,
		finalMethod,
		moneyString(amount),
		moneyString(walletAmount),
		moneyString(digitalAmount),
		moneyString(cashAmount),
		estado,
		confirmedAt,
	); err != nil {
		return uuid.Nil, db.MapPgError(err)
	}

	var clientEvent *uuid.UUID
	if cmd.ClientEventID != uuid.Nil {
		eventID := cmd.ClientEventID
		clientEvent = &eventID
	}

	attemptNumber := 1
	if digitalAmount > 0 {
		if err := insertPaymentAttempt(
			ctx, tx, newPagoID, attemptNumber, PaymentMethodDigital, "payment_gateway",
			externalRef, clientEvent, digitalAmount, "exitoso", failureReason, nil,
		); err != nil {
			return uuid.Nil, err
		}
		attemptNumber++
		clientEvent = nil
	}

	if walletAmount > 0.005 {
		if _, err := payWithPassengerWallet(ctx, tx, newPagoID, snap.PasajeroID, walletAmount); err != nil {
			return uuid.Nil, err
		}
		if err := insertPaymentAttempt(
			ctx, tx, newPagoID, attemptNumber, PaymentMethodWallet, "", "", clientEvent,
			walletAmount, "exitoso", "", nil,
		); err != nil {
			return uuid.Nil, err
		}
		attemptNumber++
		clientEvent = nil
	}

	if cashAmount > 0.005 {
		if err := insertPaymentAttempt(
			ctx, tx, newPagoID, attemptNumber, PaymentMethodCash, "", "", clientEvent,
			cashAmount, "pendiente", "", nil,
		); err != nil {
			return uuid.Nil, err
		}
	}

	if estado == "pagado" {
		if err := creditTipToDriver(ctx, tx, newPagoID, snap.ConductorID, snap.MonedaID, amount); err != nil {
			return uuid.Nil, err
		}
	}

	return newPagoID, nil
}

func validateRetryablePayment(
	ctx context.Context,
	q db.DBTX,
	payment *lockedPayment,
	snap *reservationSnapshot,
	pagoID, userID uuid.UUID,
	clientEventID *uuid.UUID,
) (float64, *PaymentResultDTO, error) {
	if userID != payment.PasajeroID && userID != snap.ConductorID {
		return 0, nil, httpx.Forbidden("No tienes permisos sobre este pago.")
	}
	if payment.TipoConcepto != "reserva_inicial" {
		return 0, nil, httpx.Conflict("PAYMENT_NOT_RETRYABLE", "Solo se pueden reintentar pagos de reserva.")
	}
	if payment.Estado == "pagado" {
		res, err := loadPaymentResult(ctx, q, pagoID)
		return 0, res, err
	}
	if payment.Estado != "fallido" {
		return 0, nil, httpx.Conflict("PAYMENT_NOT_RETRYABLE", "El pago no admite reintentos en su estado actual.")
	}
	if payment.MontoEfectivo > 0.005 {
		return 0, nil, httpx.Conflict("PAYMENT_NOT_RETRYABLE", "El pago fue cambiado a efectivo. Confirma la recepcion en efectivo.")
	}

	digitalAmount := roundMoney(payment.MontoDigital)
	if digitalAmount <= 0 {
		digitalAmount = roundMoney(payment.MontoTotal - payment.MontoBilletera - payment.MontoEfectivo)
	}
	if digitalAmount <= 0 {
		return 0, nil, httpx.Conflict("PAYMENT_NOT_RETRYABLE", "El pago no tiene un monto digital pendiente.")
	}

	if clientEventID != nil {
		var existingPago uuid.UUID
		err := q.QueryRow(ctx, `
			SELECT pago_id FROM pago_intento WHERE client_event_id = $1
		`, *clientEventID).Scan(&existingPago)
		if err == nil {
			if existingPago != pagoID {
				return 0, nil, httpx.Conflict("CONFLICT", "El identificador de reintento ya fue utilizado.")
			}
			res, err := loadPaymentResult(ctx, q, pagoID)
			return 0, res, err
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, nil, db.MapPgError(err)
		}
	}

	return digitalAmount, nil, nil
}

func checkPassengerWalletBalance(ctx context.Context, q db.DBTX, pasajeroID uuid.UUID, required float64) error {
	if required <= 0.005 {
		return nil
	}
	balance, err := readWalletBalance(ctx, q, pasajeroID, WalletTypePassenger)
	if err != nil {
		return err
	}
	if balance+0.005 < required {
		return httpx.Conflict("INSUFFICIENT_WALLET_BALANCE", "Saldo insuficiente en la billetera del pasajero.")
	}
	return nil
}

// RetryPayment retries a failed digital charge for a reservation payment.
func (p *Port) RetryPayment(ctx context.Context, pagoID, userID uuid.UUID, req RetryPaymentRequest) (*PaymentResultDTO, error) {
	if p == nil || p.pool == nil {
		return nil, fmt.Errorf("payments_wallets: pool is nil")
	}
	return p.retryPayment(ctx, p.defaultPaymentDB(), pagoID, userID, req)
}

func (p *Port) retryPayment(ctx context.Context, pdb paymentDB, pagoID, userID uuid.UUID, req RetryPaymentRequest) (*PaymentResultDTO, error) {
	if req.ClientEventID != nil && *req.ClientEventID == uuid.Nil {
		req.ClientEventID = nil
	}

	// Phase 1: read-only validation without FOR UPDATE locks.
	payment, snap, err := readPaymentAction(ctx, pdb.read, pagoID)
	if err != nil {
		return nil, err
	}
	digitalAmount, existingResult, err := validateRetryablePayment(ctx, pdb.read, payment, snap, pagoID, userID, req.ClientEventID)
	if err != nil || existingResult != nil {
		return existingResult, err
	}
	if err := checkPassengerWalletBalance(ctx, pdb.read, payment.PasajeroID, payment.MontoBilletera); err != nil {
		return nil, err
	}
	if _, err := nextAttemptNumber(ctx, pdb.read, pagoID); err != nil {
		return nil, err
	}

	// Phase 2: external gateway charge outside any database transaction.
	idempotencyID := uuid.New()
	if req.ClientEventID != nil {
		idempotencyID = *req.ClientEventID
	}
	chargeStatus, externalRef, failureReason, err := p.executeDigitalCharge(
		ctx, pagoID, payment.PasajeroID, digitalAmount, idempotencyID, req.SimulatedOutcome,
	)
	if err != nil {
		return nil, err
	}

	// Phase 3: short transaction with FOR UPDATE lock to verify state and persist.
	var result *PaymentResultDTO
	err = pdb.runTx(ctx, func(tx pgx.Tx) error {
		payment, snap, err := lockPaymentAction(ctx, tx, pagoID)
		if err != nil {
			return err
		}
		txDigitalAmount, existingResult, err := validateRetryablePayment(ctx, tx, payment, snap, pagoID, userID, req.ClientEventID)
		if err != nil {
			return err
		}
		if existingResult != nil {
			result = existingResult
			return nil
		}
		if math.Abs(txDigitalAmount-digitalAmount) > 0.005 {
			return httpx.Conflict("CONCURRENCY_CONFLICT", "El monto digital del pago cambio durante el reintento.")
		}

		attemptNumber, err := nextAttemptNumber(ctx, tx, pagoID)
		if err != nil {
			return err
		}

		if chargeStatus == "failed" {
			if err := insertPaymentAttempt(
				ctx, tx, pagoID, attemptNumber, PaymentMethodDigital, "payment_gateway",
				externalRef, req.ClientEventID, digitalAmount, "fallido", failureReason, nil,
			); err != nil {
				return err
			}
			result, err = loadPaymentResult(ctx, tx, pagoID)
			return err
		}

		if err := checkPassengerWalletBalance(ctx, tx, payment.PasajeroID, payment.MontoBilletera); err != nil {
			return err
		}

		if err := insertPaymentAttempt(
			ctx, tx, pagoID, attemptNumber, PaymentMethodDigital, "payment_gateway",
			externalRef, req.ClientEventID, digitalAmount, "exitoso", "", nil,
		); err != nil {
			return err
		}

		if strings.TrimSpace(req.PromoCode) != "" && payment.MontoDescuento > 0.005 {
			promo, err := findPromotionForUpdate(ctx, tx, req.PromoCode)
			if err != nil {
				return err
			}
			discount, err := validatePromotionSnapshot(ctx, tx, promo, payment.PasajeroID, payment.MontoBruto)
			if err != nil {
				return err
			}
			if math.Abs(roundMoney(discount)-roundMoney(payment.MontoDescuento)) > 0.01 {
				return promotionInvalid("El descuento promocional no coincide con el pago original.")
			}
			if err := recordPromotionApplication(ctx, tx, promo, payment.ReservaID, payment.PasajeroID, discount); err != nil {
				return err
			}
		}

		newState := "pagado"
		if payment.MontoEfectivo > 0.005 {
			newState = "pendiente"
		}
		finalMethod := effectivePaymentMethod(payment.MontoBilletera, digitalAmount, payment.MontoEfectivo)
		if _, err := tx.Exec(ctx, `
			UPDATE pago
			SET estado = $2::text,
			    metodo_final = $3,
			    monto_digital = $4::numeric(12,2),
			    confirmado_at = CASE WHEN $2::text = 'pagado' THEN NOW() ELSE NULL END,
			    updated_at = NOW()
			WHERE id = $1
		`, pagoID, newState, finalMethod, moneyString(digitalAmount)); err != nil {
			return db.MapPgError(err)
		}

		if payment.MontoBilletera > 0.005 {
			if _, err := payWithPassengerWallet(ctx, tx, pagoID, payment.PasajeroID, payment.MontoBilletera); err != nil {
				return err
			}
			walletAttempt, err := nextAttemptNumber(ctx, tx, pagoID)
			if err != nil {
				return err
			}
			if err := insertPaymentAttempt(
				ctx, tx, pagoID, walletAttempt, PaymentMethodWallet, "", "", nil,
				payment.MontoBilletera, "exitoso", "", nil,
			); err != nil {
				return err
			}
		}

		if newState == "pagado" {
			if err := p.applyRideAccounting(
				ctx, tx, pagoID, snap, effectivePaymentMethod(payment.MontoBilletera, digitalAmount, payment.MontoEfectivo), payment.MontoBruto,
				payment.MontoBilletera, digitalAmount, payment.MontoEfectivo,
			); err != nil {
				return err
			}
		}

		result, err = loadPaymentResult(ctx, tx, pagoID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// SwitchPaymentToCash moves a failed digital payment to cash pending driver confirmation.
func (p *Port) SwitchPaymentToCash(ctx context.Context, pagoID, userID uuid.UUID, _ SwitchCashRequest) (*PaymentResultDTO, error) {
	var result *PaymentResultDTO

	err := db.WithTx(ctx, p.pool, func(tx pgx.Tx) error {
		payment, snap, err := lockPaymentAction(ctx, tx, pagoID)
		if err != nil {
			return err
		}
		if userID != payment.PasajeroID && userID != snap.ConductorID {
			return httpx.Forbidden("No tienes permisos sobre este pago.")
		}
		if payment.TipoConcepto != "reserva_inicial" {
			return httpx.Conflict("PAYMENT_NOT_RETRYABLE", "Solo se pueden cambiar a efectivo pagos de reserva.")
		}
		if payment.Estado != "fallido" {
			return httpx.Conflict("PAYMENT_NOT_RETRYABLE", "Solo un pago fallido puede cambiarse a efectivo.")
		}

		var authorizedBy *uuid.UUID
		if userID == snap.ConductorID {
			driverID := snap.ConductorID
			authorizedBy = &driverID
		}

		if _, err := tx.Exec(ctx, `
			UPDATE pago
			SET metodo_final = 'efectivo',
			    monto_billetera = 0,
			    monto_digital = 0,
			    monto_efectivo = monto_total,
			    estado = 'pendiente',
			    confirmado_at = NULL,
			    updated_at = NOW()
			WHERE id = $1
		`, pagoID); err != nil {
			return db.MapPgError(err)
		}

		attemptNumber, err := nextAttemptNumber(ctx, tx, pagoID)
		if err != nil {
			return err
		}
		if err := insertPaymentAttempt(
			ctx, tx, pagoID, attemptNumber, PaymentMethodCash, "", "", nil,
			payment.MontoTotal, "pendiente", "", authorizedBy,
		); err != nil {
			return err
		}

		result, err = loadPaymentResult(ctx, tx, pagoID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ConfirmCashPayment lets the driver confirm cash reception and settle commissions.
func (p *Port) ConfirmCashPayment(ctx context.Context, pagoID, userID uuid.UUID) (*PaymentResultDTO, error) {
	var result *PaymentResultDTO

	err := db.WithTx(ctx, p.pool, func(tx pgx.Tx) error {
		payment, snap, err := lockPaymentAction(ctx, tx, pagoID)
		if err != nil {
			return err
		}
		if userID != snap.ConductorID {
			return httpx.Forbidden("Solo el conductor de la reserva puede confirmar el efectivo.")
		}
		if payment.Estado != "pendiente" || payment.MontoEfectivo <= 0.005 {
			return httpx.Conflict("PAYMENT_NOT_RETRYABLE", "El pago no tiene un monto en efectivo pendiente.")
		}

		driverID := snap.ConductorID
		tag, err := tx.Exec(ctx, `
			UPDATE pago_intento
			SET estado = 'exitoso',
			    autorizado_por = $2,
			    finalizado_at = NOW()
			WHERE pago_id = $1
			  AND metodo = 'efectivo'
			  AND estado = 'pendiente'
		`, pagoID, driverID)
		if err != nil {
			return db.MapPgError(err)
		}
		if tag.RowsAffected() == 0 {
			attemptNumber, err := nextAttemptNumber(ctx, tx, pagoID)
			if err != nil {
				return err
			}
			if err := insertPaymentAttempt(
				ctx, tx, pagoID, attemptNumber, PaymentMethodCash, "", "", nil,
				payment.MontoEfectivo, "exitoso", "", &driverID,
			); err != nil {
				return err
			}
		}

		if _, err := tx.Exec(ctx, `
			UPDATE pago
			SET estado = 'pagado',
			    metodo_final = CASE
			        WHEN monto_billetera > 0 OR monto_digital > 0 THEN 'mixto'
			        ELSE 'efectivo'
			    END,
			    confirmado_at = NOW(),
			    updated_at = NOW()
			WHERE id = $1
		`, pagoID); err != nil {
			return db.MapPgError(err)
		}

		switch payment.TipoConcepto {
		case "reserva_inicial":
			if err := p.applyRideAccounting(
				ctx, tx, pagoID, snap, effectivePaymentMethod(payment.MontoBilletera, payment.MontoDigital, payment.MontoEfectivo), payment.MontoBruto,
				payment.MontoBilletera, payment.MontoDigital, payment.MontoEfectivo,
			); err != nil {
				return err
			}
		case "propina":
			if err := creditTipToDriver(
				ctx, tx, pagoID, snap.ConductorID, snap.MonedaID, payment.MontoTotal,
			); err != nil {
				return err
			}
		}

		result, err = loadPaymentResult(ctx, tx, pagoID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

type lockedPayment struct {
	PagoID         uuid.UUID
	ReservaID      uuid.UUID
	PasajeroID     uuid.UUID
	MonedaID       uuid.UUID
	TipoConcepto   string
	MetodoOriginal string
	Estado         string
	MontoBruto     float64
	MontoDescuento float64
	MontoTotal     float64
	MontoBilletera float64
	MontoDigital   float64
	MontoEfectivo  float64
}

func lockPaymentAction(ctx context.Context, q db.DBTX, pagoID uuid.UUID) (*lockedPayment, *reservationSnapshot, error) {
	return loadPaymentActionSnapshot(ctx, q, pagoID, true)
}

func readPaymentAction(ctx context.Context, q db.DBTX, pagoID uuid.UUID) (*lockedPayment, *reservationSnapshot, error) {
	return loadPaymentActionSnapshot(ctx, q, pagoID, false)
}

func loadPaymentActionSnapshot(ctx context.Context, q db.DBTX, pagoID uuid.UUID, forUpdate bool) (*lockedPayment, *reservationSnapshot, error) {
	var reservaID uuid.UUID
	if err := q.QueryRow(ctx, `
		SELECT reserva_id FROM pago WHERE id = $1
	`, pagoID).Scan(&reservaID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, httpx.NotFound("Pago no encontrado.")
		}
		return nil, nil, db.MapPgError(err)
	}

	// Reserva first, then pago: the same order used by settlement avoids deadlocks.
	snap, err := loadReservationSnapshot(ctx, q, reservaID, forUpdate)
	if err != nil {
		return nil, nil, err
	}

	query := `
		SELECT id,
		       reserva_id,
		       pasajero_id,
		       moneda_id,
		       tipo_concepto,
		       metodo_original,
		       estado,
		       monto_bruto::float8,
		       monto_descuento::float8,
		       monto_total::float8,
		       monto_billetera::float8,
		       monto_digital::float8,
		       monto_efectivo::float8
		FROM pago
		WHERE id = $1`
	if forUpdate {
		query += "\n\t\tFOR UPDATE"
	}

	var payment lockedPayment
	err = q.QueryRow(ctx, query, pagoID).Scan(
		&payment.PagoID,
		&payment.ReservaID,
		&payment.PasajeroID,
		&payment.MonedaID,
		&payment.TipoConcepto,
		&payment.MetodoOriginal,
		&payment.Estado,
		&payment.MontoBruto,
		&payment.MontoDescuento,
		&payment.MontoTotal,
		&payment.MontoBilletera,
		&payment.MontoDigital,
		&payment.MontoEfectivo,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, httpx.NotFound("Pago no encontrado.")
		}
		return nil, nil, db.MapPgError(err)
	}

	return &payment, snap, nil
}

func splitPayment(ctx context.Context, q db.DBTX, pasajeroID uuid.UUID, method string, total float64) (walletAmount, digitalAmount, cashAmount float64, err error) {
	total = roundMoney(total)
	if total <= 0 {
		return 0, 0, 0, nil
	}

	if isDirectP2PMethod(method) {
		return 0, 0, total, nil
	}

	switch method {
	case PaymentMethodDigital:
		return 0, total, 0, nil
	case PaymentMethodWallet:
		balance, balanceErr := readWalletBalance(ctx, q, pasajeroID, WalletTypePassenger)
		if balanceErr != nil {
			return 0, 0, 0, balanceErr
		}
		if balance+0.005 < total {
			return 0, 0, 0, httpx.Conflict("INSUFFICIENT_WALLET_BALANCE", "Saldo insuficiente en la billetera del pasajero.")
		}
		return total, 0, 0, nil
	case PaymentMethodMixed:
		balance, balanceErr := readWalletBalance(ctx, q, pasajeroID, WalletTypePassenger)
		if balanceErr != nil {
			return 0, 0, 0, balanceErr
		}
		walletAmount = roundMoney(math.Min(balance, total))
		if walletAmount < 0 {
			walletAmount = 0
		}
		return walletAmount, roundMoney(total - walletAmount), 0, nil
	default:
		return 0, 0, 0, httpx.Validation("Metodo de pago invalido.", map[string]string{"metodo": method})
	}
}

func payWithPassengerWallet(ctx context.Context, q db.DBTX, pagoID, pasajeroID uuid.UUID, amount float64) (uuid.UUID, error) {
	exists, err := hasWalletMovementForReference(ctx, q, pasajeroID, WalletTypePassenger, "pago", pagoID)
	if err != nil {
		return uuid.Nil, err
	}
	if exists {
		return uuid.Nil, nil
	}
	return applyWalletMovement(
		ctx, q, pasajeroID, WalletTypePassenger,
		"pago_viaje", "salida", amount,
		"pago", pagoID, "Pago de reserva con saldo de billetera",
	)
}

func creditTipToDriver(ctx context.Context, q db.DBTX, pagoID, driverID, monedaID uuid.UUID, amount float64) error {
	if err := ensureWalletRow(ctx, q, driverID, monedaID, WalletTypeEarnings, false); err != nil {
		return err
	}
	exists, err := hasWalletMovementForReference(ctx, q, driverID, WalletTypeEarnings, "pago", pagoID)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	_, err = applyWalletMovement(
		ctx, q, driverID, WalletTypeEarnings,
		"propina", "entrada", amount,
		"pago", pagoID, "Propina recibida",
	)
	return err
}

type rideAccountingBreakdown struct {
	Base                            float64
	Commission                      float64
	CommissionFromNonCash           float64
	CommissionFromCommissionsWallet float64
	EarningsNet                     float64
}

// calculateRideAccounting computes driver net earnings and commission split.
// Platform-funded promotions (platformPromo) are absorbed by the platform so
// the driver receives gross - commission minus any cash already collected.
func calculateRideAccounting(gross, walletAmount, digitalAmount, cashAmount, platformPromo, rate float64) rideAccountingBreakdown {
	base := roundMoney(gross)
	if base < 0 {
		base = 0
	}
	commission := roundMoney(base * rate / 100)
	if commission < 0 {
		commission = 0
	}

	nonCash := roundMoney(walletAmount + digitalAmount)
	promoSubsidy := roundMoney(platformPromo)
	if promoSubsidy < 0 {
		promoSubsidy = 0
	}
	platformFunds := roundMoney(nonCash + promoSubsidy)
	totalSettlement := roundMoney(platformFunds + cashAmount)

	cashCommission := 0.0
	if cashAmount > 0.005 && totalSettlement > 0 {
		cashCommission = roundMoney(commission * cashAmount / totalSettlement)
	}
	commissionFromNonCash := roundMoney(commission - cashCommission)
	if commissionFromNonCash > platformFunds {
		commissionFromNonCash = platformFunds
	}
	if commissionFromNonCash < 0 {
		commissionFromNonCash = 0
	}
	commissionFromCommissionsWallet := roundMoney(commission - commissionFromNonCash)
	earningsNet := roundMoney(platformFunds - commissionFromNonCash)
	if earningsNet < 0 {
		earningsNet = 0
	}

	return rideAccountingBreakdown{
		Base:                            base,
		Commission:                      commission,
		CommissionFromNonCash:           commissionFromNonCash,
		CommissionFromCommissionsWallet: commissionFromCommissionsWallet,
		EarningsNet:                     earningsNet,
	}
}

// applyRideAccounting writes comision_viaje and moves the net earnings or the cash
// commission exactly once per payment.
func (p *Port) applyRideAccounting(
	ctx context.Context,
	q db.DBTX,
	pagoID uuid.UUID,
	snap *reservationSnapshot,
	origenPago string,
	gross, walletAmount, digitalAmount, cashAmount float64,
) error {
	if strings.TrimSpace(origenPago) == "" {
		origenPago = effectivePaymentMethod(walletAmount, digitalAmount, cashAmount)
	}
	var alreadyExists bool
	if err := q.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM comision_viaje WHERE pago_id = $1)
	`, pagoID).Scan(&alreadyExists); err != nil {
		return db.MapPgError(err)
	}
	if alreadyExists {
		return nil
	}

	var platformPromo float64
	if err := q.QueryRow(ctx, `
		SELECT COALESCE(SUM(aporte_plataforma), 0)::float8
		FROM promocion_aplicacion
		WHERE reserva_id = $1
	`, snap.ReservaID).Scan(&platformPromo); err != nil {
		return db.MapPgError(err)
	}

	totalSettlement := roundMoney(walletAmount + digitalAmount + cashAmount + platformPromo)
	if totalSettlement <= 0 {
		_, err := q.Exec(ctx, `
			INSERT INTO comision_viaje (
				id, viaje_id, reserva_id, pago_id, conductor_id,
				porcentaje, monto_base, monto_comision,
				monto_descontado_digital, monto_descontado_billetera_comision,
				origen_pago, estado
			)
			VALUES ($1, $2, $3, $4, $5, 0, 0, 0, 0, 0, $6, 'pagada')
		`, uuid.New(), snap.ViajeID, snap.ReservaID, pagoID, snap.ConductorID,
			origenPago)
		return db.MapPgError(err)
	}

	rate, err := readActiveCommissionRate(ctx, q)
	if err != nil {
		return err
	}
	breakdown := calculateRideAccounting(gross, walletAmount, digitalAmount, cashAmount, platformPromo, rate)
	base := breakdown.Base
	commission := breakdown.Commission
	commissionFromNonCash := breakdown.CommissionFromNonCash
	commissionFromCommissionsWallet := breakdown.CommissionFromCommissionsWallet
	earningsNet := breakdown.EarningsNet

	var earningsMovementID *uuid.UUID
	if earningsNet > 0.005 {
		if err := ensureWalletRow(ctx, q, snap.ConductorID, snap.MonedaID, WalletTypeEarnings, false); err != nil {
			return err
		}
		movementID, err := applyWalletMovement(
			ctx, q, snap.ConductorID, WalletTypeEarnings,
			"ganancia_viaje", "entrada", earningsNet,
			"pago", pagoID, "Ganancia neta de viaje",
		)
		if err != nil {
			return err
		}
		if movementID != uuid.Nil {
			earningsMovementID = &movementID
		}
	}

	var commissionMovementID *uuid.UUID
	if commissionFromCommissionsWallet > 0.005 {
		if err := ensureWalletRow(ctx, q, snap.ConductorID, snap.MonedaID, WalletTypeCommissions, true); err != nil {
			return err
		}
		movementDesc := fmt.Sprintf("Comision de viaje (%s%%) - pago acordado: %s", formatCommissionPercent(rate), origenPago)
		movementID, err := applyWalletMovement(
			ctx, q, snap.ConductorID, WalletTypeCommissions,
			"comision", "salida", commissionFromCommissionsWallet,
			"pago", pagoID, movementDesc,
		)
		if err != nil {
			return err
		}
		if movementID != uuid.Nil {
			commissionMovementID = &movementID
		}
	}

	linkedMovement := commissionMovementID
	if linkedMovement == nil {
		linkedMovement = earningsMovementID
	}

	_, err = q.Exec(ctx, `
		INSERT INTO comision_viaje (
			id, viaje_id, reserva_id, pago_id, conductor_id,
			porcentaje, monto_base, monto_comision,
			monto_descontado_digital, monto_descontado_billetera_comision,
			origen_pago, estado, movimiento_billetera_id
		)
		VALUES ($1, $2, $3, $4, $5, $6::numeric(5,2), $7::numeric(12,2), $8::numeric(12,2), $9::numeric(12,2), $10::numeric(12,2), $11, 'pagada', $12)
	`,
		uuid.New(),
		snap.ViajeID,
		snap.ReservaID,
		pagoID,
		snap.ConductorID,
		fmt.Sprintf("%.2f", roundMoney(rate)),
		moneyString(base),
		moneyString(commission),
		moneyString(commissionFromNonCash),
		moneyString(commissionFromCommissionsWallet),
		origenPago,
		linkedMovement,
	)
	return db.MapPgError(err)
}

func formatCommissionPercent(rate float64) string {
	rounded := roundMoney(rate)
	if math.Abs(rounded-math.Round(rounded)) < 0.005 {
		return fmt.Sprintf("%.0f", rounded)
	}
	return fmt.Sprintf("%.2f", rounded)
}

func paymentResultToContract(dto *PaymentResultDTO) *contracts.SettlePaymentResult {
	if dto == nil {
		return nil
	}
	return &contracts.SettlePaymentResult{
		PagoID:         dto.PagoID,
		Estado:         dto.Estado,
		MontoTotal:     dto.MontoTotal,
		MontoBilletera: dto.MontoBilletera,
		MontoDigital:   dto.MontoDigital,
		MontoEfectivo:  dto.MontoEfectivo,
		ComisionMonto:  dto.ComisionMonto,
	}
}
