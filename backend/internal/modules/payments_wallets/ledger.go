package paymentswallets

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

// walletSnapshot is the locked view of a wallet used to build immutable ledger entries.
type walletSnapshot struct {
	ID                   uuid.UUID
	MonedaID             uuid.UUID
	Saldo                float64
	Activa               bool
	PermiteSaldoNegativo bool
}

func roundMoney(value float64) float64 {
	return math.Round(value*100) / 100
}

func moneyString(value float64) string {
	return fmt.Sprintf("%.2f", roundMoney(value))
}

func lockWalletByType(ctx context.Context, q db.DBTX, userID uuid.UUID, walletType string) (*walletSnapshot, error) {
	var wallet walletSnapshot
	err := q.QueryRow(ctx, `
		SELECT b.id, b.moneda_id, b.saldo::float8, b.activa, b.permite_saldo_negativo
		FROM billetera b
		JOIN moneda m ON m.id = b.moneda_id
		WHERE b.usuario_id = $1
		  AND b.tipo = $2
		  AND m.codigo = 'PEN'
		LIMIT 1
		FOR UPDATE OF b
	`, userID, walletType).Scan(
		&wallet.ID,
		&wallet.MonedaID,
		&wallet.Saldo,
		&wallet.Activa,
		&wallet.PermiteSaldoNegativo,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.NotFound("Billetera no encontrada.")
		}
		return nil, db.MapPgError(err)
	}
	return &wallet, nil
}

func readWalletBalance(ctx context.Context, q db.DBTX, userID uuid.UUID, walletType string) (float64, error) {
	var saldo float64
	err := q.QueryRow(ctx, `
		SELECT b.saldo::float8
		FROM billetera b
		JOIN moneda m ON m.id = b.moneda_id
		WHERE b.usuario_id = $1
		  AND b.tipo = $2
		  AND m.codigo = 'PEN'
		  AND b.activa = TRUE
		LIMIT 1
	`, userID, walletType).Scan(&saldo)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		return 0, db.MapPgError(err)
	}
	return saldo, nil
}

// applyWalletMovement locks the wallet, applies the balance change and appends the
// immutable ledger row required by the triple-wallet rules.
func applyWalletMovement(
	ctx context.Context,
	q db.DBTX,
	userID uuid.UUID,
	walletType string,
	movementType string,
	direction string,
	amount float64,
	refType string,
	refID uuid.UUID,
	description string,
) (uuid.UUID, error) {
	rounded := roundMoney(amount)
	if rounded <= 0 {
		return uuid.Nil, nil
	}

	wallet, err := lockWalletByType(ctx, q, userID, walletType)
	if err != nil {
		return uuid.Nil, err
	}
	if !wallet.Activa {
		return uuid.Nil, httpx.Conflict("WALLET_INACTIVE", "La billetera esta inactiva.")
	}

	signed := rounded
	if direction == "salida" {
		if !wallet.PermiteSaldoNegativo && wallet.Saldo+0.005 < rounded {
			return uuid.Nil, httpx.Conflict("INSUFFICIENT_WALLET_BALANCE", "Saldo insuficiente en la billetera.")
		}
		signed = -rounded
	}

	newBalance := roundMoney(wallet.Saldo + signed)
	if !wallet.PermiteSaldoNegativo && newBalance < 0 {
		return uuid.Nil, httpx.Conflict("INSUFFICIENT_WALLET_BALANCE", "Saldo insuficiente en la billetera.")
	}

	if _, err := q.Exec(ctx, `
		UPDATE billetera
		SET saldo = $2::numeric(14,2),
		    updated_at = NOW()
		WHERE id = $1
	`, wallet.ID, moneyString(newBalance)); err != nil {
		return uuid.Nil, db.MapPgError(err)
	}

	var movementID uuid.UUID
	if err := q.QueryRow(ctx, `
		INSERT INTO movimiento_billetera (
			billetera_id, tipo, direccion, monto, saldo_anterior, saldo_nuevo,
			referencia_tipo, referencia_id, descripcion
		)
		VALUES ($1, $2, $3, $4::numeric(14,2), $5::numeric(14,2), $6::numeric(14,2), $7, $8, $9)
		RETURNING id
	`,
		wallet.ID,
		movementType,
		direction,
		moneyString(rounded),
		moneyString(wallet.Saldo),
		moneyString(newBalance),
		strings.TrimSpace(refType),
		refID,
		strings.TrimSpace(description),
	).Scan(&movementID); err != nil {
		return uuid.Nil, db.MapPgError(err)
	}

	return movementID, nil
}

func hasWalletMovementForReference(ctx context.Context, q db.DBTX, userID uuid.UUID, walletType, refType string, refID uuid.UUID) (bool, error) {
	var exists bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM movimiento_billetera m
			JOIN billetera b ON b.id = m.billetera_id
			WHERE b.usuario_id = $1
			  AND b.tipo = $2
			  AND m.referencia_tipo = $3
			  AND m.referencia_id = $4
		)
	`, userID, walletType, refType, refID).Scan(&exists)
	if err != nil {
		return false, db.MapPgError(err)
	}
	return exists, nil
}

func readActiveCommissionRate(ctx context.Context, q db.DBTX) (float64, error) {
	var rate float64
	err := q.QueryRow(ctx, `
		SELECT porcentaje::float8
		FROM tarifa_comision
		WHERE activo = TRUE
		  AND vigente_desde <= NOW()
		  AND (vigente_hasta IS NULL OR vigente_hasta > NOW())
		ORDER BY vigente_desde DESC
		LIMIT 1
	`).Scan(&rate)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 5.0, nil
		}
		return 0, db.MapPgError(err)
	}
	return rate, nil
}

func validWalletType(walletType string) bool {
	switch walletType {
	case WalletTypePassenger, WalletTypeEarnings, WalletTypeCommissions:
		return true
	default:
		return false
	}
}

func normalizePaymentMethod(method string) string {
	return strings.ToLower(strings.TrimSpace(method))
}

func isDirectP2PMethod(method string) bool {
	switch method {
	case PaymentMethodCash, PaymentMethodYape, PaymentMethodPlin, PaymentMethodBim, PaymentMethodOther:
		return true
	default:
		return false
	}
}

func validPaymentMethod(method string) bool {
	if isDirectP2PMethod(method) {
		return true
	}
	switch method {
	case PaymentMethodDigital, PaymentMethodWallet, PaymentMethodMixed:
		return true
	default:
		return false
	}
}

func validWithdrawalMethod(method string) bool {
	switch method {
	case WithdrawalMethodBankTransfer, WithdrawalMethodYape, WithdrawalMethodPlin, WithdrawalMethodCCI:
		return true
	default:
		return false
	}
}

func effectivePaymentMethod(walletAmount, digitalAmount, cashAmount float64) string {
	hasWallet := walletAmount > 0.005
	hasDigital := digitalAmount > 0.005
	hasCash := cashAmount > 0.005

	switch {
	case hasWallet && !hasDigital && !hasCash:
		return PaymentMethodWallet
	case hasDigital && !hasWallet && !hasCash:
		return PaymentMethodDigital
	case hasCash && !hasWallet && !hasDigital:
		return PaymentMethodCash
	default:
		return PaymentMethodMixed
	}
}
