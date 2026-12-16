package paymentswallets

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

// Repository owns all payments_wallets SQL access for wallet reads, top-ups and withdrawals.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository returns a PostgreSQL-backed payments_wallets repository.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// GetWallets returns the user's PEN wallets ordered pasajero, ganancias, comisiones.
func (r *Repository) GetWallets(ctx context.Context, userID uuid.UUID) ([]WalletDTO, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT b.id, b.tipo, b.saldo::float8, m.codigo, b.permite_saldo_negativo, b.activa
		FROM billetera b
		JOIN moneda m ON m.id = b.moneda_id
		WHERE b.usuario_id = $1
		  AND m.codigo = 'PEN'
		ORDER BY CASE b.tipo
			WHEN 'pasajero' THEN 1
			WHEN 'ganancias' THEN 2
			WHEN 'comisiones' THEN 3
			ELSE 4
		END
	`, userID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	var wallets []WalletDTO
	for rows.Next() {
		var wallet WalletDTO
		if err := rows.Scan(
			&wallet.ID,
			&wallet.Tipo,
			&wallet.Saldo,
			&wallet.Moneda,
			&wallet.PermiteSaldoNegativo,
			&wallet.Activa,
		); err != nil {
			return nil, db.MapPgError(err)
		}
		wallets = append(wallets, wallet)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	return wallets, nil
}

// GetRetainedCredits lists scheduled refunds that are still held for the 24h rule.
func (r *Repository) GetRetainedCredits(ctx context.Context, userID uuid.UUID) ([]RetainedCreditDTO, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT re.id,
		       re.pago_id,
		       re.reserva_id,
		       re.monto::float8,
		       re.estado,
		       re.motivo,
		       re.disponible_at,
		       re.created_at
		FROM reembolso re
		JOIN reserva res ON res.id = re.reserva_id
		WHERE res.pasajero_id = $1
		  AND re.destino = 'billetera'
		  AND re.estado IN ('pendiente', 'programado')
		  AND (re.disponible_at IS NULL OR re.disponible_at > NOW())
		ORDER BY re.disponible_at ASC NULLS LAST, re.created_at DESC
	`, userID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	var credits []RetainedCreditDTO
	for rows.Next() {
		var credit RetainedCreditDTO
		if err := rows.Scan(
			&credit.ReembolsoID,
			&credit.PagoID,
			&credit.ReservaID,
			&credit.Monto,
			&credit.Estado,
			&credit.Motivo,
			&credit.DisponibleAt,
			&credit.CreatedAt,
		); err != nil {
			return nil, db.MapPgError(err)
		}
		credits = append(credits, credit)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	return credits, nil
}

// GetCommissionSettings reads the active platform commission rate and minimum commission balance.
func (r *Repository) GetCommissionSettings(ctx context.Context) (float64, float64, error) {
	rate, err := readActiveCommissionRate(ctx, r.pool)
	if err != nil {
		return 0, 0, err
	}
	minBal, err := readMinCommissionBalance(ctx, r.pool)
	if err != nil {
		return 0, 0, err
	}
	return rate, minBal, nil
}

// ListMovements returns a paginated, newest-first ledger for one wallet type.
func (r *Repository) ListMovements(ctx context.Context, userID uuid.UUID, walletType string, limit, offset int) ([]WalletMovementDTO, int64, error) {
	var total int64
	if err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM movimiento_billetera m
		JOIN billetera b ON b.id = m.billetera_id
		JOIN moneda mo ON mo.id = b.moneda_id
		WHERE b.usuario_id = $1
		  AND b.tipo = $2
		  AND mo.codigo = 'PEN'
	`, userID, walletType).Scan(&total); err != nil {
		return nil, 0, db.MapPgError(err)
	}

	rows, err := r.pool.Query(ctx, `
		SELECT m.id,
		       m.billetera_id,
		       b.tipo,
		       m.tipo,
		       m.direccion,
		       m.monto::float8,
		       m.saldo_anterior::float8,
		       m.saldo_nuevo::float8,
		       m.referencia_tipo,
		       m.referencia_id,
		       m.descripcion,
		       m.created_at
		FROM movimiento_billetera m
		JOIN billetera b ON b.id = m.billetera_id
		JOIN moneda mo ON mo.id = b.moneda_id
		WHERE b.usuario_id = $1
		  AND b.tipo = $2
		  AND mo.codigo = 'PEN'
		ORDER BY m.created_at DESC, m.id DESC
		LIMIT $3 OFFSET $4
	`, userID, walletType, limit, offset)
	if err != nil {
		return nil, 0, db.MapPgError(err)
	}
	defer rows.Close()

	var movements []WalletMovementDTO
	for rows.Next() {
		var movement WalletMovementDTO
		if err := rows.Scan(
			&movement.ID,
			&movement.BilleteraID,
			&movement.TipoBilletera,
			&movement.Tipo,
			&movement.Direccion,
			&movement.Monto,
			&movement.SaldoAnterior,
			&movement.SaldoNuevo,
			&movement.ReferenciaTipo,
			&movement.ReferenciaID,
			&movement.Descripcion,
			&movement.CreatedAt,
		); err != nil {
			return nil, 0, db.MapPgError(err)
		}
		movements = append(movements, movement)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, db.MapPgError(err)
	}
	return movements, total, nil
}

// CreateRecharge tops up a pasajero or comisiones wallet inside a transaction.
// The client_event_id is idempotent across offline retries.
func (r *Repository) CreateRecharge(ctx context.Context, userID uuid.UUID, req RechargeRequest) (*RechargeDTO, error) {
	var result *RechargeDTO

	err := db.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if req.ClientEventID != nil && *req.ClientEventID == uuid.Nil {
			req.ClientEventID = nil
		}
		if req.ClientEventID != nil {
			existing, err := findRechargeByClientEvent(ctx, tx, *req.ClientEventID)
			if err != nil {
				return err
			}
			if existing != nil {
				if existing.usuarioID != userID {
					return httpx.Conflict("CONFLICT", "El identificador de recarga ya fue utilizado.")
				}
				result = existing.dto
				return nil
			}
		}

		wallet, err := lockWalletByType(ctx, tx, userID, req.Tipo)
		if err != nil {
			return err
		}
		if !wallet.Activa {
			return httpx.Conflict("WALLET_INACTIVE", "La billetera esta inactiva.")
		}

		rechargeID := uuid.New()
		provider := strings.TrimSpace(req.Proveedor)
		if provider == "" {
			provider = "mock"
		}
		externalRef := "MOCK-RECHARGE-" + rechargeID.String()

		if _, err := tx.Exec(ctx, `
			INSERT INTO recarga_billetera (
				id, billetera_id, usuario_id, moneda_id, monto, proveedor,
				referencia_externa, estado, client_event_id
			)
			VALUES ($1, $2, $3, $4, $5::numeric(14,2), $6, $7, 'procesando', $8)
		`,
			rechargeID,
			wallet.ID,
			userID,
			wallet.MonedaID,
			moneyString(req.Monto),
			provider,
			externalRef,
			req.ClientEventID,
		); err != nil {
			return db.MapPgError(err)
		}

		movementID, err := applyWalletMovement(
			ctx,
			tx,
			userID,
			req.Tipo,
			"recarga",
			"entrada",
			req.Monto,
			"recarga",
			rechargeID,
			"Recarga de billetera "+req.Tipo,
		)
		if err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `
			UPDATE recarga_billetera
			SET estado = 'completado',
			    movimiento_billetera_id = $2,
			    completado_at = NOW()
			WHERE id = $1
		`, rechargeID, movementID); err != nil {
			return db.MapPgError(err)
		}

		dto, err := getRechargeByID(ctx, tx, rechargeID)
		if err != nil {
			return err
		}
		result = dto
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

type rechargeLookup struct {
	usuarioID uuid.UUID
	dto       *RechargeDTO
}

func findRechargeByClientEvent(ctx context.Context, q db.DBTX, clientEventID uuid.UUID) (*rechargeLookup, error) {
	var lookup rechargeLookup
	var dto RechargeDTO
	var tipoBilletera string
	var proveedor, referencia string

	err := q.QueryRow(ctx, `
		SELECT rb.usuario_id,
		       rb.id,
		       rb.billetera_id,
		       b.tipo,
		       rb.monto::float8,
		       rb.estado,
		       COALESCE(rb.proveedor, ''),
		       COALESCE(rb.referencia_externa, ''),
		       rb.client_event_id,
		       rb.solicitado_at,
		       rb.completado_at
		FROM recarga_billetera rb
		JOIN billetera b ON b.id = rb.billetera_id
		WHERE rb.client_event_id = $1
		LIMIT 1
	`, clientEventID).Scan(
		&lookup.usuarioID,
		&dto.ID,
		&dto.BilleteraID,
		&tipoBilletera,
		&dto.Monto,
		&dto.Estado,
		&proveedor,
		&referencia,
		&dto.ClientEventID,
		&dto.SolicitadoAt,
		&dto.CompletadoAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	dto.TipoBilletera = tipoBilletera
	dto.Proveedor = proveedor
	dto.ReferenciaExterna = referencia
	lookup.dto = &dto
	return &lookup, nil
}

func getRechargeByID(ctx context.Context, q db.DBTX, rechargeID uuid.UUID) (*RechargeDTO, error) {
	var dto RechargeDTO
	var tipoBilletera, proveedor, referencia string

	err := q.QueryRow(ctx, `
		SELECT rb.id,
		       rb.billetera_id,
		       b.tipo,
		       rb.monto::float8,
		       rb.estado,
		       COALESCE(rb.proveedor, ''),
		       COALESCE(rb.referencia_externa, ''),
		       rb.client_event_id,
		       rb.solicitado_at,
		       rb.completado_at
		FROM recarga_billetera rb
		JOIN billetera b ON b.id = rb.billetera_id
		WHERE rb.id = $1
	`, rechargeID).Scan(
		&dto.ID,
		&dto.BilleteraID,
		&tipoBilletera,
		&dto.Monto,
		&dto.Estado,
		&proveedor,
		&referencia,
		&dto.ClientEventID,
		&dto.SolicitadoAt,
		&dto.CompletadoAt,
	)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	dto.TipoBilletera = tipoBilletera
	dto.Proveedor = proveedor
	dto.ReferenciaExterna = referencia
	return &dto, nil
}

type withdrawalLookup struct {
	usuarioID uuid.UUID
	dto       *WithdrawalDTO
}

func withdrawalIDForClientEvent(clientEventID uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("retiro:"+clientEventID.String()))
}

func findWithdrawalByID(ctx context.Context, q db.DBTX, withdrawalID uuid.UUID) (*withdrawalLookup, error) {
	var lookup withdrawalLookup
	var dto WithdrawalDTO
	var entidad, cuenta, referencia, motivo string

	err := q.QueryRow(ctx, `
		SELECT usuario_id,
		       id,
		       billetera_id,
		       monto::float8,
		       metodo_retiro,
		       COALESCE(entidad_financiera, ''),
		       COALESCE(cuenta_enmascarada, ''),
		       COALESCE(referencia_externa, ''),
		       estado,
		       COALESCE(motivo_rechazo, ''),
		       solicitado_at,
		       procesado_at
		FROM retiro
		WHERE id = $1
		LIMIT 1
	`, withdrawalID).Scan(
		&lookup.usuarioID,
		&dto.ID,
		&dto.BilleteraID,
		&dto.Monto,
		&dto.MetodoRetiro,
		&entidad,
		&cuenta,
		&referencia,
		&dto.Estado,
		&motivo,
		&dto.SolicitadoAt,
		&dto.ProcesadoAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	dto.EntidadFinanciera = entidad
	dto.CuentaEnmascarada = cuenta
	dto.ReferenciaExterna = referencia
	dto.MotivoRechazo = motivo
	lookup.dto = &dto
	return &lookup, nil
}

// PrepareWithdrawal debits the earnings wallet and records a withdrawal in procesando state.
func (r *Repository) PrepareWithdrawal(ctx context.Context, userID uuid.UUID, req WithdrawalRequest) (*WithdrawalDTO, error) {
	dto, _, err := r.prepareWithdrawal(ctx, userID, req)
	return dto, err
}

func (r *Repository) prepareWithdrawal(ctx context.Context, userID uuid.UUID, req WithdrawalRequest) (*WithdrawalDTO, bool, error) {
	var result *WithdrawalDTO
	var existed bool

	err := db.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if req.ClientEventID != nil && *req.ClientEventID == uuid.Nil {
			req.ClientEventID = nil
		}

		wallet, err := lockWalletByType(ctx, tx, userID, WalletTypeEarnings)
		if err != nil {
			return err
		}

		withdrawalID := uuid.New()
		if req.ClientEventID != nil {
			withdrawalID = withdrawalIDForClientEvent(*req.ClientEventID)
			existing, err := findWithdrawalByID(ctx, tx, withdrawalID)
			if err != nil {
				return err
			}
			if existing != nil {
				if existing.usuarioID != userID {
					return httpx.Conflict("CONFLICT", "El identificador de retiro ya fue utilizado.")
				}
				result = existing.dto
				existed = true
				return nil
			}
		}

		if !wallet.Activa {
			return httpx.Conflict("WALLET_INACTIVE", "La billetera de ganancias esta inactiva.")
		}
		if wallet.Saldo+0.005 < roundMoney(req.Monto) {
			return httpx.Conflict("INSUFFICIENT_WALLET_BALANCE", "Saldo insuficiente en la billetera de ganancias.")
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO retiro (
				id, billetera_id, usuario_id, monto, moneda_id,
				metodo_retiro, entidad_financiera, cuenta_enmascarada, estado
			)
			VALUES ($1, $2, $3, $4::numeric(14,2), $5, $6, NULLIF($7, ''), NULLIF($8, ''), 'procesando')
		`,
			withdrawalID,
			wallet.ID,
			userID,
			moneyString(req.Monto),
			wallet.MonedaID,
			req.MetodoRetiro,
			strings.TrimSpace(req.EntidadFinanciera),
			strings.TrimSpace(req.CuentaEnmascarada),
		); err != nil {
			return db.MapPgError(err)
		}

		movementID, err := applyWalletMovement(
			ctx,
			tx,
			userID,
			WalletTypeEarnings,
			"retiro",
			"salida",
			req.Monto,
			"retiro",
			withdrawalID,
			"Solicitud de retiro via "+req.MetodoRetiro,
		)
		if err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `
			UPDATE retiro
			SET movimiento_billetera_id = $2
			WHERE id = $1
		`, withdrawalID, movementID); err != nil {
			return db.MapPgError(err)
		}

		dto, err := getWithdrawalByID(ctx, tx, withdrawalID)
		if err != nil {
			return err
		}
		result = dto
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return result, existed, nil
}

// CompleteWithdrawal marks a withdrawal as paid by the payment provider.
func (r *Repository) CompleteWithdrawal(ctx context.Context, withdrawalID, userID uuid.UUID, externalRef string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE retiro
		SET estado = 'completado',
		    referencia_externa = NULLIF($3, ''),
		    procesado_at = NOW()
		WHERE id = $1
		  AND usuario_id = $2
		  AND estado IN ('pendiente', 'procesando')
	`, withdrawalID, userID, strings.TrimSpace(externalRef))
	if err != nil {
		return db.MapPgError(err)
	}
	return nil
}

// FailWithdrawal reverses the earnings debit when the provider rejects the disbursement.
func (r *Repository) FailWithdrawal(ctx context.Context, withdrawalID, userID uuid.UUID, reason string) error {
	return db.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var estado string
		var monto float64
		err := tx.QueryRow(ctx, `
			SELECT estado, monto::float8
			FROM retiro
			WHERE id = $1 AND usuario_id = $2
			FOR UPDATE
		`, withdrawalID, userID).Scan(&estado, &monto)
		if err != nil {
			return db.MapPgError(err)
		}
		if estado == "completado" || estado == "rechazado" || estado == "cancelado" {
			return nil
		}

		if _, err := applyWalletMovement(
			ctx,
			tx,
			userID,
			WalletTypeEarnings,
			"ajuste",
			"entrada",
			monto,
			"retiro",
			withdrawalID,
			"Reverso de retiro rechazado",
		); err != nil {
			return err
		}

		motivo := strings.TrimSpace(reason)
		if motivo == "" {
			motivo = "Retiro rechazado por el proveedor de pagos."
		}
		if _, err := tx.Exec(ctx, `
			UPDATE retiro
			SET estado = 'rechazado',
			    motivo_rechazo = $3,
			    procesado_at = NOW()
			WHERE id = $1 AND usuario_id = $2
		`, withdrawalID, userID, motivo); err != nil {
			return db.MapPgError(err)
		}
		return nil
	})
}

func getWithdrawalByID(ctx context.Context, q db.DBTX, withdrawalID uuid.UUID) (*WithdrawalDTO, error) {
	var dto WithdrawalDTO
	var entidad, cuenta, referencia, motivo string

	err := q.QueryRow(ctx, `
		SELECT id,
		       billetera_id,
		       monto::float8,
		       metodo_retiro,
		       COALESCE(entidad_financiera, ''),
		       COALESCE(cuenta_enmascarada, ''),
		       COALESCE(referencia_externa, ''),
		       estado,
		       COALESCE(motivo_rechazo, ''),
		       solicitado_at,
		       procesado_at
		FROM retiro
		WHERE id = $1
	`, withdrawalID).Scan(
		&dto.ID,
		&dto.BilleteraID,
		&dto.Monto,
		&dto.MetodoRetiro,
		&entidad,
		&cuenta,
		&referencia,
		&dto.Estado,
		&motivo,
		&dto.SolicitadoAt,
		&dto.ProcesadoAt,
	)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	dto.EntidadFinanciera = entidad
	dto.CuentaEnmascarada = cuenta
	dto.ReferenciaExterna = referencia
	dto.MotivoRechazo = motivo
	return &dto, nil
}

// verifyReservationOwner returns true when userID is the passenger of the reservation.
func (r *Repository) verifyReservationOwner(ctx context.Context, reservaID, userID uuid.UUID) (bool, error) {
	var exists bool
	if err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM reserva WHERE id = $1 AND pasajero_id = $2
		)
	`, reservaID, userID).Scan(&exists); err != nil {
		return false, db.MapPgError(err)
	}
	return exists, nil
}

func reservationAmountForPromotion(ctx context.Context, q db.DBTX, reservaID, userID uuid.UUID) (float64, error) {
	var amount float64
	err := q.QueryRow(ctx, `
		SELECT precio_total::float8
		FROM reserva
		WHERE id = $1 AND pasajero_id = $2
	`, reservaID, userID).Scan(&amount)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, httpx.NotFound("Reserva no encontrada.")
		}
		return 0, db.MapPgError(err)
	}
	return amount, nil
}

// promotionRow is the locked promotion snapshot used by settlement and validation.
type promotionRow struct {
	ID                    uuid.UUID
	Codigo                string
	Nombre                string
	Tipo                  string
	Valor                 float64
	MontoMaximo           *float64
	UsosMaximos           *int
	UsosMaximosPorUsuario *int
	UsosActuales          int
	Activa                bool
	VigenteDesde          time.Time
	VigenteHasta          *time.Time
	Moneda                string
}

func findPromotionForUpdate(ctx context.Context, q db.DBTX, codigo string) (*promotionRow, error) {
	var promo promotionRow
	err := q.QueryRow(ctx, `
		SELECT p.id,
		       p.codigo,
		       p.nombre,
		       p.tipo,
		       p.valor::float8,
		       p.monto_maximo::float8,
		       p.usos_maximos,
		       p.usos_maximos_por_usuario,
		       p.usos_actuales,
		       p.activa,
		       p.vigente_desde,
		       p.vigente_hasta,
		       COALESCE(m.codigo, 'PEN')
		FROM promocion p
		LEFT JOIN moneda m ON m.id = p.moneda_id
		WHERE UPPER(p.codigo) = UPPER($1)
		LIMIT 1
		FOR UPDATE OF p
	`, strings.TrimSpace(codigo)).Scan(
		&promo.ID,
		&promo.Codigo,
		&promo.Nombre,
		&promo.Tipo,
		&promo.Valor,
		&promo.MontoMaximo,
		&promo.UsosMaximos,
		&promo.UsosMaximosPorUsuario,
		&promo.UsosActuales,
		&promo.Activa,
		&promo.VigenteDesde,
		&promo.VigenteHasta,
		&promo.Moneda,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, promotionInvalid("El codigo promocional no existe.")
		}
		return nil, db.MapPgError(err)
	}
	return &promo, nil
}

func countUserPromotionUses(ctx context.Context, q db.DBTX, promotionID, userID uuid.UUID) (int, error) {
	var count int
	err := q.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM promocion_aplicacion
		WHERE promocion_id = $1 AND usuario_id = $2
	`, promotionID, userID).Scan(&count)
	if err != nil {
		return 0, db.MapPgError(err)
	}
	return count, nil
}

// recordPromotionApplication consumes one promotion use once the payment is accepted.
func recordPromotionApplication(ctx context.Context, q db.DBTX, promo *promotionRow, reservaID, userID uuid.UUID, discount float64) error {
	rounded := roundMoney(discount)
	if rounded <= 0 {
		return nil
	}

	// The promotion is consumed exactly once per reservation, even if a failed
	// digital charge is retried several times.
	var alreadyApplied bool
	if err := q.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM promocion_aplicacion
			WHERE promocion_id = $1 AND reserva_id = $2
		)
	`, promo.ID, reservaID).Scan(&alreadyApplied); err != nil {
		return db.MapPgError(err)
	}
	if alreadyApplied {
		return nil
	}

	tag, err := q.Exec(ctx, `
		UPDATE promocion
		SET usos_actuales = usos_actuales + 1
		WHERE id = $1
		  AND activa = TRUE
		  AND (usos_maximos IS NULL OR usos_actuales < usos_maximos)
	`, promo.ID)
	if err != nil {
		return db.MapPgError(err)
	}
	if tag.RowsAffected() == 0 {
		return promotionInvalid("La promocion ya alcanzo su limite de usos.")
	}

	if _, err := q.Exec(ctx, `
		INSERT INTO promocion_aplicacion (
			promocion_id, reserva_id, usuario_id,
			descuento_total, aporte_plataforma, aporte_conductor
		)
		VALUES ($1, $2, $3, $4::numeric(12,2), $4::numeric(12,2), 0)
		ON CONFLICT (promocion_id, reserva_id) DO NOTHING
	`, promo.ID, reservaID, userID, moneyString(rounded)); err != nil {
		return db.MapPgError(err)
	}
	return nil
}

// promotionInvalid returns the contract error used for unusable coupons.
func promotionInvalid(message string) *httpx.AppError {
	return &httpx.AppError{
		Status:  422,
		Code:    "PROMOTION_INVALID",
		Message: message,
	}
}

// paymentFailed returns the contract error used when the gateway rejects a charge.
func paymentFailed(message string) *httpx.AppError {
	return &httpx.AppError{
		Status:  409,
		Code:    "PAYMENT_FAILED",
		Message: message,
	}
}
