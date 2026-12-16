// Package paymentswallets implements the shared WalletPort contract backed by
// PostgreSQL 18 so auth_identity, routes_trips, search_bookings, and the
// background scheduler can atomically create and update user wallets.
package paymentswallets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
)

type dbQuerier interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Port implements contracts.WalletPort and scheduler.CreditReleaser.
type Port struct {
	pool     *pgxpool.Pool
	payments providers.PaymentGateway
}

var _ contracts.WalletPort = (*Port)(nil)

// NewPort returns a PostgreSQL-backed WalletPort implementation using the mock payment gateway.
func NewPort(pool *pgxpool.Pool) *Port {
	return &Port{pool: pool, payments: providers.NewMockPaymentGateway("success")}
}

// NewPortWithGateway returns a WalletPort implementation backed by the given payment gateway.
func NewPortWithGateway(pool *pgxpool.Pool, gateway providers.PaymentGateway) *Port {
	port := NewPort(pool)
	port.SetPaymentGateway(gateway)
	return port
}

// SetPaymentGateway replaces the digital payment gateway used by settlement and tips.
func (p *Port) SetPaymentGateway(gateway providers.PaymentGateway) {
	if p == nil || gateway == nil {
		return
	}
	p.payments = gateway
}

func (p *Port) querier(tx pgx.Tx) dbQuerier {
	if tx != nil {
		return tx
	}
	return p.pool
}

func (p *Port) EnsureUserWallets(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	if p == nil || p.pool == nil && tx == nil {
		return fmt.Errorf("payments_wallets: pool is nil")
	}
	q := p.querier(tx)

	var monedaID uuid.UUID
	if err := q.QueryRow(ctx, `SELECT id FROM moneda WHERE codigo = 'PEN' AND activo = TRUE LIMIT 1`).Scan(&monedaID); err != nil {
		return db.MapPgError(err)
	}

	if _, err := q.Exec(ctx, `
		INSERT INTO billetera (usuario_id, tipo, moneda_id, saldo, permite_saldo_negativo, activa)
		VALUES ($1, 'pasajero', $2, 0, FALSE, TRUE)
		ON CONFLICT (usuario_id, tipo, moneda_id) DO NOTHING
	`, userID, monedaID); err != nil {
		return db.MapPgError(err)
	}

	var isDriver bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM usuario_rol ur
			JOIN rol r ON r.id = ur.rol_id
			WHERE ur.usuario_id = $1 AND ur.activo = TRUE AND r.codigo = 'conductor'
		) OR EXISTS (
			SELECT 1
			FROM perfil_conductor pc
			WHERE pc.usuario_id = $1 AND pc.estado = 'aprobado'
		)
	`, userID).Scan(&isDriver)
	if err != nil {
		return db.MapPgError(err)
	}
	if !isDriver {
		return nil
	}

	if _, err := q.Exec(ctx, `
		INSERT INTO billetera (usuario_id, tipo, moneda_id, saldo, permite_saldo_negativo, activa)
		VALUES
			($1, 'ganancias', $2, 0, FALSE, TRUE),
			($1, 'comisiones', $2, 0, TRUE, TRUE)
		ON CONFLICT (usuario_id, tipo, moneda_id) DO NOTHING
	`, userID, monedaID); err != nil {
		return db.MapPgError(err)
	}
	return nil
}

const (
	cfgKeyMinCommissionPublish  = "comision.saldo_minimo_publicar_pen"
	cfgKeyMinCommissionFallback = "billetera.saldo_minimo_comisiones_pen"
	delayedCreditInitialState   = "programado"
)

func readMinCommissionBalance(ctx context.Context, q dbQuerier) (float64, error) {
	var rawCfg []byte
	cfgErr := q.QueryRow(ctx, `
		SELECT valor
		FROM configuracion
		WHERE clave IN ($1, $2)
		ORDER BY CASE clave
			WHEN $1 THEN 1
			ELSE 2
		END
		LIMIT 1
	`, cfgKeyMinCommissionPublish, cfgKeyMinCommissionFallback).Scan(&rawCfg)
	if cfgErr == nil {
		return parseConfigFloat(rawCfg, 1.0), nil
	}
	if errors.Is(cfgErr, pgx.ErrNoRows) {
		return 1.0, nil
	}
	return 1.0, db.MapPgError(cfgErr)
}

func (p *Port) HasSufficientCommissionBalance(ctx context.Context, userID uuid.UUID) (bool, error) {
	if p == nil || p.pool == nil {
		return false, fmt.Errorf("payments_wallets: pool is nil")
	}

	minRequired, cfgErr := readMinCommissionBalance(ctx, p.pool)
	if cfgErr != nil {
		return false, cfgErr
	}

	var saldo float64
	err := p.pool.QueryRow(ctx, `
		SELECT b.saldo::double precision
		FROM billetera b
		JOIN moneda m ON m.id = b.moneda_id
		WHERE b.usuario_id = $1 AND b.tipo = 'comisiones' AND m.codigo = 'PEN' AND b.activa = TRUE
		LIMIT 1
	`, userID).Scan(&saldo)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, db.MapPgError(err)
	}
	if minRequired <= 0 {
		return saldo > 0, nil
	}
	return saldo >= minRequired, nil
}

func (p *Port) CreditPassengerRefund(
	ctx context.Context,
	tx pgx.Tx,
	userID uuid.UUID,
	refType string,
	refID uuid.UUID,
	amount float64,
	desc string,
) error {
	return p.creditPassenger(ctx, tx, userID, refType, refID, amount, desc)
}

func (p *Port) CreditPassengerBalance(
	ctx context.Context,
	tx pgx.Tx,
	userID uuid.UUID,
	refType string,
	refID uuid.UUID,
	amount float64,
	desc string,
) error {
	return p.creditPassenger(ctx, tx, userID, refType, refID, amount, desc)
}

func (p *Port) creditPassenger(
	ctx context.Context,
	tx pgx.Tx,
	userID uuid.UUID,
	refType string,
	refID uuid.UUID,
	amount float64,
	desc string,
) error {
	rounded := math.Round(amount*100) / 100
	if rounded <= 0 {
		return nil
	}
	if err := p.EnsureUserWallets(ctx, tx, userID); err != nil {
		return err
	}

	q := p.querier(tx)
	tag, err := q.Exec(ctx, `
		WITH locked AS (
			SELECT b.id, b.saldo
			FROM billetera b
			JOIN moneda m ON m.id = b.moneda_id
			WHERE b.usuario_id = $1 AND b.tipo = 'pasajero' AND m.codigo = 'PEN' AND b.activa = TRUE
			LIMIT 1
			FOR UPDATE OF b
		),
		upd AS (
			UPDATE billetera b
			SET saldo = locked.saldo + $2::numeric(14,2),
			    updated_at = NOW()
			FROM locked
			WHERE b.id = locked.id
			RETURNING b.id, locked.saldo AS saldo_anterior, b.saldo AS saldo_nuevo
		)
		INSERT INTO movimiento_billetera (
			billetera_id, tipo, direccion, monto, saldo_anterior, saldo_nuevo,
			referencia_tipo, referencia_id, descripcion
		)
		SELECT
			upd.id, 'reembolso', 'entrada', $2::numeric(14,2), upd.saldo_anterior, upd.saldo_nuevo,
			NULLIF($3, ''), $4, NULLIF($5, '')
		FROM upd
	`, userID, fmt.Sprintf("%.2f", rounded), strings.TrimSpace(refType), refID, strings.TrimSpace(desc))
	if err != nil {
		return db.MapPgError(err)
	}
	if tag.RowsAffected() == 0 {
		return httpx.NotFound("Billetera de pasajero no encontrada.")
	}
	return nil
}

func insertDelayedCredit(
	ctx context.Context,
	q dbQuerier,
	reservaID, modID, pagoID uuid.UUID,
	amount float64,
	availableAt time.Time,
	reason string,
) error {
	rounded := math.Round(amount*100) / 100
	if rounded <= 0 {
		return nil
	}

	var monedaID uuid.UUID
	if err := q.QueryRow(ctx, `SELECT id FROM moneda WHERE codigo = 'PEN' AND activo = TRUE LIMIT 1`).Scan(&monedaID); err != nil {
		return db.MapPgError(err)
	}

	var modPtr *uuid.UUID
	if modID != uuid.Nil {
		modPtr = &modID
	}
	motivo := strings.TrimSpace(reason)
	if motivo == "" {
		motivo = "Credito programado por ajuste de reserva"
	}

	_, err := q.Exec(ctx, `
		INSERT INTO reembolso (
			pago_id, reserva_id, reserva_modificacion_id, moneda_id,
			monto, destino, estado, motivo, disponible_at
		)
		VALUES ($1, $2, $3, $4, $5::numeric(12,2), 'billetera', $6, $7, $8)
	`, pagoID, reservaID, modPtr, monedaID, fmt.Sprintf("%.2f", rounded), delayedCreditInitialState, motivo, availableAt)
	return db.MapPgError(err)
}

func (p *Port) ScheduleDelayedCredit(
	ctx context.Context,
	tx pgx.Tx,
	reservaID, modID, pagoID, userID uuid.UUID,
	amount float64,
	availableAt time.Time,
	reason string,
) error {
	_ = userID
	return insertDelayedCredit(ctx, p.querier(tx), reservaID, modID, pagoID, amount, availableAt, reason)
}

func parseConfigFloat(raw []byte, fallback float64) float64 {
	var num float64
	if err := json.Unmarshal(raw, &num); err == nil {
		return num
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		if v, errParse := strconv.ParseFloat(strings.TrimSpace(str), 64); errParse == nil {
			return v
		}
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err == nil {
		for _, k := range []string{"monto", "valor", "minimo"} {
			if val, ok := obj[k]; ok {
				switch v := val.(type) {
				case float64:
					return v
				case string:
					if parsed, errParse := strconv.ParseFloat(strings.TrimSpace(v), 64); errParse == nil {
						return parsed
					}
				}
			}
		}
	}
	return fallback
}
