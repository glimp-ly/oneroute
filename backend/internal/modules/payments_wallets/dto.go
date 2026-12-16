package paymentswallets

import (
	"time"

	"github.com/google/uuid"
)

// Wallet type constants match the CHECK constraint on billetera.tipo.
const (
	WalletTypePassenger   = "pasajero"
	WalletTypeEarnings    = "ganancias"
	WalletTypeCommissions = "comisiones"
)

// Payment method constants match the CHECK constraints on pago, solicitud_reserva, and reserva.
const (
	PaymentMethodCash    = "efectivo"
	PaymentMethodYape    = "yape"
	PaymentMethodPlin    = "plin"
	PaymentMethodBim     = "bim"
	PaymentMethodOther   = "otros"
	PaymentMethodDigital = "digital"
	PaymentMethodWallet  = "billetera"
	PaymentMethodMixed   = "mixto"
)

// Withdrawal method constants match the CHECK constraint on retiro.metodo_retiro.
const (
	WithdrawalMethodBankTransfer = "transferencia_bancaria"
	WithdrawalMethodYape         = "yape"
	WithdrawalMethodPlin         = "plin"
	WithdrawalMethodCCI          = "cci"
)

// WalletDTO represents one of the user's three PEN wallets.
type WalletDTO struct {
	ID                   uuid.UUID `json:"id"`
	Tipo                 string    `json:"tipo"`
	Saldo                float64   `json:"saldo"`
	Moneda               string    `json:"moneda"`
	PermiteSaldoNegativo bool      `json:"permite_saldo_negativo"`
	Activa               bool      `json:"activa"`
}

// RetainedCreditDTO represents a refund or balance credit held for the 24h rule.
type RetainedCreditDTO struct {
	ReembolsoID  uuid.UUID  `json:"reembolso_id"`
	PagoID       uuid.UUID  `json:"pago_id"`
	ReservaID    uuid.UUID  `json:"reserva_id"`
	Monto        float64    `json:"monto"`
	Estado       string     `json:"estado"`
	Motivo       string     `json:"motivo"`
	DisponibleAt *time.Time `json:"disponible_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

// WalletOverviewDTO is the payload returned by GET /wallets.
type WalletOverviewDTO struct {
	Billeteras            []WalletDTO         `json:"billeteras"`
	CreditosRetenidos     []RetainedCreditDTO `json:"creditos_retenidos"`
	PorcentajeComision    float64             `json:"porcentaje_comision"`
	SaldoMinimoComisiones float64             `json:"saldo_minimo_comisiones"`
}

// WalletMovementDTO represents one immutable ledger entry.
type WalletMovementDTO struct {
	ID             uuid.UUID  `json:"id"`
	BilleteraID    uuid.UUID  `json:"billetera_id"`
	TipoBilletera  string     `json:"tipo_billetera"`
	Tipo           string     `json:"tipo"`
	Direccion      string     `json:"direccion"`
	Monto          float64    `json:"monto"`
	SaldoAnterior  float64    `json:"saldo_anterior"`
	SaldoNuevo     float64    `json:"saldo_nuevo"`
	ReferenciaTipo *string    `json:"referencia_tipo,omitempty"`
	ReferenciaID   *uuid.UUID `json:"referencia_id,omitempty"`
	Descripcion    *string    `json:"descripcion,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

// RechargeRequest carries the payload for POST /wallets/recharges.
type RechargeRequest struct {
	Tipo          string     `json:"tipo"`
	Monto         float64    `json:"monto"`
	Proveedor     string     `json:"proveedor,omitempty"`
	ClientEventID *uuid.UUID `json:"client_event_id,omitempty"`
}

// RechargeDTO describes a wallet top-up.
type RechargeDTO struct {
	ID                uuid.UUID  `json:"id"`
	BilleteraID       uuid.UUID  `json:"billetera_id"`
	TipoBilletera     string     `json:"tipo_billetera"`
	Monto             float64    `json:"monto"`
	Estado            string     `json:"estado"`
	Proveedor         string     `json:"proveedor,omitempty"`
	ReferenciaExterna string     `json:"referencia_externa,omitempty"`
	ClientEventID     *uuid.UUID `json:"client_event_id,omitempty"`
	SolicitadoAt      time.Time  `json:"solicitado_at"`
	CompletadoAt      *time.Time `json:"completado_at,omitempty"`
}

// WithdrawalRequest carries the payload for POST /wallets/withdrawals.
type WithdrawalRequest struct {
	Monto             float64    `json:"monto"`
	MetodoRetiro      string     `json:"metodo_retiro"`
	EntidadFinanciera string     `json:"entidad_financiera,omitempty"`
	CuentaEnmascarada string     `json:"cuenta_enmascarada,omitempty"`
	ClientEventID     *uuid.UUID `json:"client_event_id,omitempty"`
}

// WithdrawalDTO describes a withdrawal request from the earnings wallet.
type WithdrawalDTO struct {
	ID                uuid.UUID  `json:"id"`
	BilleteraID       uuid.UUID  `json:"billetera_id"`
	Monto             float64    `json:"monto"`
	MetodoRetiro      string     `json:"metodo_retiro"`
	EntidadFinanciera string     `json:"entidad_financiera,omitempty"`
	CuentaEnmascarada string     `json:"cuenta_enmascarada,omitempty"`
	ReferenciaExterna string     `json:"referencia_externa,omitempty"`
	Estado            string     `json:"estado"`
	MotivoRechazo     string     `json:"motivo_rechazo,omitempty"`
	SolicitadoAt      time.Time  `json:"solicitado_at"`
	ProcesadoAt       *time.Time `json:"procesado_at,omitempty"`
}

// RetryPaymentRequest carries the optional body for POST /payments/{id}/retry.
type RetryPaymentRequest struct {
	SimulatedOutcome string     `json:"simulated_outcome,omitempty"`
	PromoCode        string     `json:"promo_code,omitempty"`
	ClientEventID    *uuid.UUID `json:"client_event_id,omitempty"`
}

// SwitchCashRequest carries the optional body for POST /payments/{id}/switch-cash.
type SwitchCashRequest struct {
	Motivo string `json:"motivo,omitempty"`
}

// PaymentResultDTO is the response for settlement, retry and cash confirmation.
type PaymentResultDTO struct {
	PagoID                       uuid.UUID `json:"pago_id"`
	Estado                       string    `json:"estado"`
	MetodoOriginal               string    `json:"metodo_original"`
	MetodoFinal                  string    `json:"metodo_final"`
	MontoBruto                   float64   `json:"monto_bruto"`
	MontoDescuento               float64   `json:"monto_descuento"`
	MontoTotal                   float64   `json:"monto_total"`
	MontoBilletera               float64   `json:"monto_billetera"`
	MontoDigital                 float64   `json:"monto_digital"`
	MontoEfectivo                float64   `json:"monto_efectivo"`
	ComisionMonto                float64   `json:"comision_monto"`
	RequiereConfirmacionEfectivo bool      `json:"requiere_confirmacion_efectivo"`
}

// ValidatePromotionRequest carries the payload for POST /promotions/validate.
type ValidatePromotionRequest struct {
	Codigo    string     `json:"codigo"`
	ReservaID *uuid.UUID `json:"reserva_id,omitempty"`
	Monto     float64    `json:"monto,omitempty"`
}

// PromotionValidationDTO describes a validated promotion discount.
type PromotionValidationDTO struct {
	PromocionID   uuid.UUID `json:"promocion_id"`
	Codigo        string    `json:"codigo"`
	Nombre        string    `json:"nombre"`
	Tipo          string    `json:"tipo"`
	Valor         float64   `json:"valor"`
	Descuento     float64   `json:"descuento"`
	MontoFinal    float64   `json:"monto_final"`
	Moneda        string    `json:"moneda"`
	UsosRestantes *int      `json:"usos_restantes,omitempty"`
}
