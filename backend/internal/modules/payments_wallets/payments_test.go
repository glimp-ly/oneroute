package paymentswallets

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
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

func TestCalculateRideAccountingWithPlatformPromotion(t *testing.T) {
	cases := []struct {
		name              string
		gross             float64
		wallet            float64
		digital           float64
		cash              float64
		platformPromo     float64
		rate              float64
		wantCommission    float64
		wantFromNonCash   float64
		wantFromCommWal   float64
		wantEarningsNet   float64
		wantDriverNetGain float64
	}{
		{
			name:              "digital con promocion financiada por plataforma paga completo al conductor",
			gross:             100,
			digital:           80,
			platformPromo:     20,
			rate:              10,
			wantCommission:    10,
			wantFromNonCash:   10,
			wantFromCommWal:   0,
			wantEarningsNet:   90,
			wantDriverNetGain: 90,
		},
		{
			name:              "promocion del 100 por ciento igualmente acredita neto al conductor",
			gross:             20,
			platformPromo:     20,
			rate:              10,
			wantCommission:    2,
			wantFromNonCash:   2,
			wantFromCommWal:   0,
			wantEarningsNet:   18,
			wantDriverNetGain: 18,
		},
		{
			name:              "efectivo con promocion de plataforma equilibra neto del conductor",
			gross:             100,
			cash:              80,
			platformPromo:     20,
			rate:              10,
			wantCommission:    10,
			wantFromNonCash:   2,
			wantFromCommWal:   8,
			wantEarningsNet:   18,
			wantDriverNetGain: 90,
		},
		{
			name:              "efectivo con promocion pequena mantiene neto del conductor",
			gross:             100,
			cash:              95,
			platformPromo:     5,
			rate:              10,
			wantCommission:    10,
			wantFromNonCash:   0.5,
			wantFromCommWal:   9.5,
			wantEarningsNet:   4.5,
			wantDriverNetGain: 90,
		},
		{
			name:              "efectivo puro sin promocion descuenta toda la comision de billetera comisiones",
			gross:             100,
			cash:              100,
			rate:              10,
			wantCommission:    10,
			wantFromNonCash:   0,
			wantFromCommWal:   10,
			wantEarningsNet:   0,
			wantDriverNetGain: 90,
		},
		{
			name:              "mixto billetera y digital sin promocion",
			gross:             50,
			wallet:            20,
			digital:           30,
			rate:              10,
			wantCommission:    5,
			wantFromNonCash:   5,
			wantFromCommWal:   0,
			wantEarningsNet:   45,
			wantDriverNetGain: 45,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := calculateRideAccounting(tc.gross, tc.wallet, tc.digital, tc.cash, tc.platformPromo, tc.rate)
			if got.Commission != tc.wantCommission {
				t.Fatalf("Commission = %v, want %v", got.Commission, tc.wantCommission)
			}
			if got.CommissionFromNonCash != tc.wantFromNonCash {
				t.Fatalf("CommissionFromNonCash = %v, want %v", got.CommissionFromNonCash, tc.wantFromNonCash)
			}
			if got.CommissionFromCommissionsWallet != tc.wantFromCommWal {
				t.Fatalf("CommissionFromCommissionsWallet = %v, want %v", got.CommissionFromCommissionsWallet, tc.wantFromCommWal)
			}
			if got.EarningsNet != tc.wantEarningsNet {
				t.Fatalf("EarningsNet = %v, want %v", got.EarningsNet, tc.wantEarningsNet)
			}
			if roundMoney(got.CommissionFromNonCash+got.CommissionFromCommissionsWallet) != got.Commission {
				t.Fatalf("invariant broken: %v + %v != %v", got.CommissionFromNonCash, got.CommissionFromCommissionsWallet, got.Commission)
			}
			driverNet := roundMoney(tc.cash + got.EarningsNet - got.CommissionFromCommissionsWallet)
			if driverNet != tc.wantDriverNetGain {
				t.Fatalf("driver net gain = %v, want %v", driverNet, tc.wantDriverNetGain)
			}
		})
	}
}

type stubRow struct {
	scanFn func(dest ...any) error
}

func (r stubRow) Scan(dest ...any) error {
	return r.scanFn(dest...)
}

type stubQuerier struct {
	queryRowSQL  string
	queryRowArgs []any
	row          pgx.Row
	execSQL      string
	execArgs     []any
}

func (q *stubQuerier) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	q.queryRowSQL = sql
	q.queryRowArgs = args
	return q.row
}

func (q *stubQuerier) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	q.execSQL = sql
	q.execArgs = args
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func TestInsertDelayedCreditUsesProgramadoStatus(t *testing.T) {
	monedaID := uuid.New()
	q := &stubQuerier{
		row: stubRow{scanFn: func(dest ...any) error {
			*(dest[0].(*uuid.UUID)) = monedaID
			return nil
		}},
	}

	reservaID := uuid.New()
	modID := uuid.New()
	pagoID := uuid.New()
	availableAt := time.Now().UTC().Add(24 * time.Hour)

	if err := insertDelayedCredit(context.Background(), q, reservaID, modID, pagoID, 25.5, availableAt, "Reduccion de asientos"); err != nil {
		t.Fatalf("insertDelayedCredit devolvio error: %v", err)
	}
	if !strings.Contains(q.execSQL, "INSERT INTO reembolso") {
		t.Fatalf("SQL inesperado: %s", q.execSQL)
	}
	if len(q.execArgs) < 6 {
		t.Fatalf("argumentos insuficientes: %v", q.execArgs)
	}
	if estado, ok := q.execArgs[5].(string); !ok || estado != "programado" {
		t.Fatalf("estado esperado 'programado', se obtuvo %#v", q.execArgs[5])
	}
}

func TestReadMinCommissionBalanceConfigKeyPrecedence(t *testing.T) {
	t.Run("prioriza comision.saldo_minimo_publicar_pen", func(t *testing.T) {
		q := &stubQuerier{
			row: stubRow{scanFn: func(dest ...any) error {
				*(dest[0].(*[]byte)) = []byte(`12.50`)
				return nil
			}},
		}
		got, err := readMinCommissionBalance(context.Background(), q)
		if err != nil {
			t.Fatalf("readMinCommissionBalance devolvio error: %v", err)
		}
		if got != 12.50 {
			t.Fatalf("minRequired = %v, esperado 12.50", got)
		}
		if len(q.queryRowArgs) != 2 || q.queryRowArgs[0] != "comision.saldo_minimo_publicar_pen" || q.queryRowArgs[1] != "billetera.saldo_minimo_comisiones_pen" {
			t.Fatalf("claves de configuracion inesperadas: %#v", q.queryRowArgs)
		}
	})

	t.Run("sin filas retorna cero", func(t *testing.T) {
		q := &stubQuerier{
			row: stubRow{scanFn: func(dest ...any) error {
				return pgx.ErrNoRows
			}},
		}
		got, err := readMinCommissionBalance(context.Background(), q)
		if err != nil {
			t.Fatalf("readMinCommissionBalance devolvio error: %v", err)
		}
		if got != 0 {
			t.Fatalf("minRequired = %v, esperado 0", got)
		}
	})
}

func TestFindInitialPaymentSQLIgnoresUnprocessedPendingStub(t *testing.T) {
	if !strings.Contains(findInitialPaymentSQL, "estado IN ('pagado', 'reembolsado', 'parcialmente_reembolsado')") {
		t.Fatalf("findInitialPaymentSQL debe considerar pagos ya liquidados: %s", findInitialPaymentSQL)
	}
	if !strings.Contains(findInitialPaymentSQL, "estado = 'pendiente' AND monto_efectivo > 0") {
		t.Fatalf("findInitialPaymentSQL solo debe considerar pendiente si es efectivo liquidado: %s", findInitialPaymentSQL)
	}
}

func TestEffectiveSimulatedOutcomeGuardInProduction(t *testing.T) {
	t.Run("ignorado en produccion", func(t *testing.T) {
		t.Setenv("APP_ENV", "production")
		if got := effectiveSimulatedOutcome("failed"); got != "" {
			t.Fatalf("se esperaba cadena vacia en produccion, se obtuvo %q", got)
		}
	})

	t.Run("habilitado fuera de produccion", func(t *testing.T) {
		t.Setenv("APP_ENV", "development")
		if got := effectiveSimulatedOutcome("failed"); got != "failed" {
			t.Fatalf("se esperaba 'failed' en desarrollo, se obtuvo %q", got)
		}
	})
}

func TestParseIdempotencyHeaderAndWithdrawalIDDeterminism(t *testing.T) {
	id := uuid.New()
	req := httptest.NewRequest(http.MethodPost, "/wallets/withdrawals", nil)
	req.Header.Set("Idempotency-Key", id.String())
	parsed := parseIdempotencyHeader(req)
	if parsed == nil || *parsed != id {
		t.Fatalf("parseIdempotencyHeader = %v, esperado %v", parsed, id)
	}

	reqBad := httptest.NewRequest(http.MethodPost, "/wallets/withdrawals", nil)
	reqBad.Header.Set("Idempotency-Key", "not-a-uuid")
	if got := parseIdempotencyHeader(reqBad); got != nil {
		t.Fatalf("UUID invalido debia devolver nil, se obtuvo %v", got)
	}

	reqNil := httptest.NewRequest(http.MethodPost, "/wallets/withdrawals", nil)
	reqNil.Header.Set("Idempotency-Key", uuid.Nil.String())
	if got := parseIdempotencyHeader(reqNil); got != nil {
		t.Fatalf("UUID nulo debia devolver nil, se obtuvo %v", got)
	}

	w1 := withdrawalIDForClientEvent(id)
	w2 := withdrawalIDForClientEvent(id)
	w3 := withdrawalIDForClientEvent(uuid.New())
	if w1 != w2 || w1 == w3 || w1 == uuid.Nil {
		t.Fatalf("determinismo de withdrawalIDForClientEvent fallo: w1=%v w2=%v w3=%v", w1, w2, w3)
	}
}
