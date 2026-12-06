package paymentswallets

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func floatPointer(value float64) *float64 {
	return &value
}

func floatTimePointer(value time.Time) *time.Time {
	return &value
}

func TestRoundMoney(t *testing.T) {
	cases := []struct {
		name  string
		input float64
		want  float64
	}{
		{name: "redondea hacia abajo", input: 10.004, want: 10.0},
		{name: "redondea hacia arriba", input: 10.005, want: 10.01},
		{name: "mantiene dos decimales", input: 21.5, want: 21.5},
		{name: "monto cero", input: 0, want: 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := roundMoney(tc.input); got != tc.want {
				t.Fatalf("roundMoney(%v) = %v, se esperaba %v", tc.input, got, tc.want)
			}
		})
	}
}

func TestMoneyStringUsesTwoDecimals(t *testing.T) {
	if got := moneyString(7); got != "7.00" {
		t.Fatalf("moneyString(7) = %q, se esperaba %q", got, "7.00")
	}
	if got := moneyString(7.005); got != "7.01" {
		t.Fatalf("moneyString(7.005) = %q, se esperaba %q", got, "7.01")
	}
}

func TestEffectivePaymentMethod(t *testing.T) {
	cases := []struct {
		name                  string
		wallet, digital, cash float64
		want                  string
	}{
		{name: "solo billetera", wallet: 10, want: PaymentMethodWallet},
		{name: "solo digital", digital: 10, want: PaymentMethodDigital},
		{name: "solo efectivo", cash: 10, want: PaymentMethodCash},
		{name: "billetera y digital", wallet: 4, digital: 6, want: PaymentMethodMixed},
		{name: "digital y efectivo", digital: 4, cash: 6, want: PaymentMethodMixed},
		{name: "sin montos cae en mixto", want: PaymentMethodMixed},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := effectivePaymentMethod(tc.wallet, tc.digital, tc.cash); got != tc.want {
				t.Fatalf("effectivePaymentMethod(%v, %v, %v) = %q, se esperaba %q",
					tc.wallet, tc.digital, tc.cash, got, tc.want)
			}
		})
	}
}

func TestCatalogValidators(t *testing.T) {
	if !validWalletType(WalletTypePassenger) || !validWalletType(WalletTypeEarnings) || !validWalletType(WalletTypeCommissions) {
		t.Fatal("las tres billeteras oficiales deben ser validas")
	}
	if validWalletType("ahorros") {
		t.Fatal("una billetera desconocida no debe ser valida")
	}

	for _, method := range []string{PaymentMethodDigital, PaymentMethodCash, PaymentMethodWallet, PaymentMethodMixed} {
		if !validPaymentMethod(method) {
			t.Fatalf("el metodo de pago %q debe ser valido", method)
		}
	}
	if validPaymentMethod("tarjeta_antigua") {
		t.Fatal("un metodo de pago desconocido no debe ser valido")
	}

	for _, method := range []string{WithdrawalMethodBankTransfer, WithdrawalMethodYape, WithdrawalMethodPlin, WithdrawalMethodCCI} {
		if !validWithdrawalMethod(method) {
			t.Fatalf("el metodo de retiro %q debe ser valido", method)
		}
	}
	if validWithdrawalMethod("bitcoin") {
		t.Fatal("un metodo de retiro desconocido no debe ser valido")
	}
}

func TestSplitPaymentCashAndDigitalDoNotTouchWallets(t *testing.T) {
	ctx := context.Background()

	wallet, digital, cash, err := splitPayment(ctx, nil, uuid.Nil, PaymentMethodCash, 25.5)
	if err != nil {
		t.Fatalf("splitPayment efectivo devolvio error: %v", err)
	}
	if wallet != 0 || digital != 0 || cash != 25.5 {
		t.Fatalf("efectivo esperado (0, 0, 25.5), se obtuvo (%v, %v, %v)", wallet, digital, cash)
	}

	wallet, digital, cash, err = splitPayment(ctx, nil, uuid.Nil, PaymentMethodDigital, 25.5)
	if err != nil {
		t.Fatalf("splitPayment digital devolvio error: %v", err)
	}
	if wallet != 0 || digital != 25.5 || cash != 0 {
		t.Fatalf("digital esperado (0, 25.5, 0), se obtuvo (%v, %v, %v)", wallet, digital, cash)
	}

	if _, _, _, err := splitPayment(ctx, nil, uuid.Nil, "tarjeta", 10); err == nil {
		t.Fatal("un metodo de pago desconocido debe devolver error de validacion")
	}
}

func TestSplitPaymentZeroTotal(t *testing.T) {
	wallet, digital, cash, err := splitPayment(context.Background(), nil, uuid.Nil, PaymentMethodMixed, 0)
	if err != nil {
		t.Fatalf("splitPayment con total cero devolvio error: %v", err)
	}
	if wallet != 0 || digital != 0 || cash != 0 {
		t.Fatalf("total cero esperado (0, 0, 0), se obtuvo (%v, %v, %v)", wallet, digital, cash)
	}
}

func TestValidatePromotionSnapshotPercentageWithCap(t *testing.T) {
	now := time.Now()
	promo := &promotionRow{
		Tipo:         "porcentaje",
		Valor:        20,
		MontoMaximo:  floatPointer(10),
		Activa:       true,
		VigenteDesde: now.Add(-time.Hour),
		Moneda:       "PEN",
	}

	discount, err := validatePromotionSnapshot(context.Background(), nil, promo, uuid.Nil, 80)
	if err != nil {
		t.Fatalf("la promocion valida devolvio error: %v", err)
	}
	if discount != 10 {
		t.Fatalf("descuento esperado 10.00 con tope, se obtuvo %v", discount)
	}
}

func TestValidatePromotionSnapshotFixedAmountNeverExceedsTotal(t *testing.T) {
	now := time.Now()
	promo := &promotionRow{
		Tipo:         "monto_fijo",
		Valor:        15,
		Activa:       true,
		VigenteDesde: now.Add(-time.Hour),
		Moneda:       "PEN",
	}

	discount, err := validatePromotionSnapshot(context.Background(), nil, promo, uuid.Nil, 8)
	if err != nil {
		t.Fatalf("la promocion valida devolvio error: %v", err)
	}
	if discount != 8 {
		t.Fatalf("el descuento no debe superar el monto, se obtuvo %v", discount)
	}
}

func TestValidatePromotionSnapshotRejections(t *testing.T) {
	now := time.Now()

	inactive := &promotionRow{
		Tipo:         "porcentaje",
		Valor:        10,
		Activa:       false,
		VigenteDesde: now.Add(-time.Hour),
	}
	if _, err := validatePromotionSnapshot(context.Background(), nil, inactive, uuid.Nil, 50); err == nil {
		t.Fatal("una promocion inactiva debe ser rechazada")
	}

	expired := &promotionRow{
		Tipo:         "porcentaje",
		Valor:        10,
		Activa:       true,
		VigenteDesde: now.Add(-2 * time.Hour),
		VigenteHasta: floatTimePointer(now.Add(-time.Hour)),
	}
	if _, err := validatePromotionSnapshot(context.Background(), nil, expired, uuid.Nil, 50); err == nil {
		t.Fatal("una promocion expirada debe ser rechazada")
	}

	future := &promotionRow{
		Tipo:         "porcentaje",
		Valor:        10,
		Activa:       true,
		VigenteDesde: now.Add(time.Hour),
	}
	if _, err := validatePromotionSnapshot(context.Background(), nil, future, uuid.Nil, 50); err == nil {
		t.Fatal("una promocion no vigente debe ser rechazada")
	}

	foreignCurrency := &promotionRow{
		Tipo:         "monto_fijo",
		Valor:        10,
		Activa:       true,
		VigenteDesde: now.Add(-time.Hour),
		Moneda:       "USD",
	}
	if _, err := validatePromotionSnapshot(context.Background(), nil, foreignCurrency, uuid.Nil, 50); err == nil {
		t.Fatal("una promocion fuera de PEN debe ser rechazada")
	}
}

func TestPaymentErrorsUseContractCodes(t *testing.T) {
	if code := paymentFailed("rechazado").ErrorCode(); code != "PAYMENT_FAILED" {
		t.Fatalf("codigo esperado PAYMENT_FAILED, se obtuvo %q", code)
	}
	if code := promotionInvalid("invalida").ErrorCode(); code != "PROMOTION_INVALID" {
		t.Fatalf("codigo esperado PROMOTION_INVALID, se obtuvo %q", code)
	}
}
