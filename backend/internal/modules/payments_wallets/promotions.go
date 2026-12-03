package paymentswallets

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

// ValidatePromotion checks a coupon against a reservation or explicit amount without consuming it.
func (p *Port) ValidatePromotion(ctx context.Context, userID uuid.UUID, req ValidatePromotionRequest) (*PromotionValidationDTO, error) {
	code := strings.TrimSpace(req.Codigo)
	if code == "" {
		return nil, httpx.Validation("El codigo promocional es obligatorio.", map[string]string{"codigo": "requerido"})
	}

	amount := roundMoney(req.Monto)
	if req.ReservaID != nil {
		reservaAmount, err := reservationAmountForPromotion(ctx, p.pool, *req.ReservaID, userID)
		if err != nil {
			return nil, err
		}
		amount = roundMoney(reservaAmount)
	}
	if amount <= 0 {
		return nil, httpx.Validation("Debes indicar una reserva o un monto valido.", nil)
	}

	promo, err := findPromotionSnapshot(ctx, p.pool, code)
	if err != nil {
		return nil, err
	}
	discount, err := validatePromotionSnapshot(ctx, p.pool, promo, userID, amount)
	if err != nil {
		return nil, err
	}

	var remaining *int
	if promo.UsosMaximos != nil {
		left := *promo.UsosMaximos - promo.UsosActuales
		if left < 0 {
			left = 0
		}
		remaining = &left
	}

	return &PromotionValidationDTO{
		PromocionID:   promo.ID,
		Codigo:        promo.Codigo,
		Nombre:        promo.Nombre,
		Tipo:          promo.Tipo,
		Valor:         promo.Valor,
		Descuento:     discount,
		MontoFinal:    roundMoney(amount - discount),
		Moneda:        promo.Moneda,
		UsosRestantes: remaining,
	}, nil
}

func findPromotionSnapshot(ctx context.Context, q db.DBTX, codigo string) (*promotionRow, error) {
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

func validatePromotionSnapshot(ctx context.Context, q db.DBTX, promo *promotionRow, userID uuid.UUID, amount float64) (float64, error) {
	if promo == nil {
		return 0, promotionInvalid("El codigo promocional no existe.")
	}
	if !promo.Activa {
		return 0, promotionInvalid("La promocion esta inactiva.")
	}

	now := time.Now()
	if now.Before(promo.VigenteDesde) {
		return 0, promotionInvalid("La promocion aun no esta vigente.")
	}
	if promo.VigenteHasta != nil && now.After(*promo.VigenteHasta) {
		return 0, promotionInvalid("La promocion ha expirado.")
	}
	if promo.UsosMaximos != nil && promo.UsosActuales >= *promo.UsosMaximos {
		return 0, promotionInvalid("La promocion alcanzo su limite de usos.")
	}
	if promo.UsosMaximosPorUsuario != nil {
		used, err := countUserPromotionUses(ctx, q, promo.ID, userID)
		if err != nil {
			return 0, err
		}
		if used >= *promo.UsosMaximosPorUsuario {
			return 0, promotionInvalid("Ya utilizaste esta promocion.")
		}
	}

	amount = roundMoney(amount)
	if amount <= 0 {
		return 0, httpx.Validation("El monto para la promocion no es valido.", nil)
	}

	var discount float64
	switch promo.Tipo {
	case "porcentaje":
		discount = roundMoney(amount * promo.Valor / 100)
	case "monto_fijo":
		if promo.Moneda != "" && !strings.EqualFold(promo.Moneda, "PEN") {
			return 0, promotionInvalid("La promocion no esta expresada en soles.")
		}
		discount = roundMoney(promo.Valor)
	default:
		return 0, promotionInvalid("El tipo de promocion no es soportado.")
	}

	if promo.MontoMaximo != nil && discount > *promo.MontoMaximo {
		discount = roundMoney(*promo.MontoMaximo)
	}
	if discount > amount {
		discount = amount
	}
	if discount < 0 {
		discount = 0
	}
	return roundMoney(discount), nil
}
