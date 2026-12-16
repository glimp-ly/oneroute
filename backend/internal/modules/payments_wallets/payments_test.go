package paymentswallets

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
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

	for _, method := range []string{PaymentMethodCash, PaymentMethodYape, PaymentMethodPlin, PaymentMethodBim, PaymentMethodOther, PaymentMethodDigital, PaymentMethodWallet, PaymentMethodMixed} {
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

	for _, method := range []string{PaymentMethodCash, PaymentMethodYape, PaymentMethodPlin, PaymentMethodBim, PaymentMethodOther} {
		wallet, digital, cash, err := splitPayment(ctx, nil, uuid.Nil, method, 25.5)
		if err != nil {
			t.Fatalf("splitPayment %s devolvio error: %v", method, err)
		}
		if wallet != 0 || digital != 0 || cash != 25.5 {
			t.Fatalf("%s esperado (0, 0, 25.5), se obtuvo (%v, %v, %v)", method, wallet, digital, cash)
		}
	}

	wallet, digital, cash, err := splitPayment(ctx, nil, uuid.Nil, PaymentMethodDigital, 25.5)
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
			name:              "pago directo puro sin promocion descuenta comision 5% de billetera comisiones",
			gross:             100,
			cash:              100,
			rate:              5,
			wantCommission:    5,
			wantFromNonCash:   0,
			wantFromCommWal:   5,
			wantEarningsNet:   0,
			wantDriverNetGain: 95,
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

	t.Run("sin filas retorna uno", func(t *testing.T) {
		q := &stubQuerier{
			row: stubRow{scanFn: func(dest ...any) error {
				return pgx.ErrNoRows
			}},
		}
		got, err := readMinCommissionBalance(context.Background(), q)
		if err != nil {
			t.Fatalf("readMinCommissionBalance devolvio error: %v", err)
		}
		if got != 1.0 {
			t.Fatalf("minRequired = %v, esperado 1.0", got)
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

type paymentGatewaySpy struct {
	inTxPtr        *bool
	chargeCalls    int
	chargeInTxLog  []bool
	chargeStatus   string
	chargeErr      error
	lastChargeReq  providers.ChargeRequest
}

func (g *paymentGatewaySpy) ChargeDigital(_ context.Context, req providers.ChargeRequest) (*providers.ChargeResult, error) {
	g.chargeCalls++
	g.lastChargeReq = req
	if g.inTxPtr != nil {
		g.chargeInTxLog = append(g.chargeInTxLog, *g.inTxPtr)
	}
	if g.chargeErr != nil {
		return nil, g.chargeErr
	}
	status := g.chargeStatus
	if status == "" {
		status = "succeeded"
	}
	return &providers.ChargeResult{
		Status:      status,
		ExternalRef: "mock-ext-ref",
	}, nil
}

func (g *paymentGatewaySpy) RefundDigital(_ context.Context, _ string, _ float64) (*providers.RefundResult, error) {
	return &providers.RefundResult{Status: "succeeded", ExternalRef: "mock-refund"}, nil
}

func (g *paymentGatewaySpy) DisburseWithdrawal(_ context.Context, _ providers.WithdrawalRequest) (*providers.WithdrawalResult, error) {
	return &providers.WithdrawalResult{Status: "succeeded", ExternalRef: "mock-withdraw"}, nil
}

type paymentStubTx struct {
	pgx.Tx
	queryRowFn func(ctx context.Context, sql string, args ...any) pgx.Row
	execFn     func(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func (t *paymentStubTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return t.queryRowFn(ctx, sql, args...)
}

func (t *paymentStubTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return t.execFn(ctx, sql, args...)
}

func (t *paymentStubTx) Query(_ context.Context, _ string, _ ...any) (pgx.Rows, error) {
	return nil, errors.New("unexpected Query call")
}

type paymentStubReadDB struct {
	queryRowFn func(ctx context.Context, sql string, args ...any) pgx.Row
	execFn     func(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func (r *paymentStubReadDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return r.queryRowFn(ctx, sql, args...)
}

func (r *paymentStubReadDB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if r.execFn != nil {
		return r.execFn(ctx, sql, args...)
	}
	return pgconn.NewCommandTag("OK"), nil
}

func (r *paymentStubReadDB) Query(_ context.Context, _ string, _ ...any) (pgx.Rows, error) {
	return nil, errors.New("unexpected Query call")
}

type paymentTestFixture struct {
	pagoID      uuid.UUID
	reservaID   uuid.UUID
	viajeID     uuid.UUID
	pasajeroID  uuid.UUID
	conductorID uuid.UUID
	monedaID    uuid.UUID
	walletID    uuid.UUID
	movementID  uuid.UUID

	resEstado     string
	pagoEstado    string
	montoTotal    float64
	inTx          bool
	txRuns        int
	readSQLs      []string
	txSQLs        []string
	txExecSQLs    []string
}

func newPaymentTestFixture(resEstado, pagoEstado string, montoTotal float64) *paymentTestFixture {
	return &paymentTestFixture{
		pagoID:      uuid.New(),
		reservaID:   uuid.New(),
		viajeID:     uuid.New(),
		pasajeroID:  uuid.New(),
		conductorID: uuid.New(),
		monedaID:    uuid.New(),
		walletID:    uuid.New(),
		movementID:  uuid.New(),
		resEstado:   resEstado,
		pagoEstado:  pagoEstado,
		montoTotal:  montoTotal,
	}
}

func (f *paymentTestFixture) queryRow(isTx bool) func(context.Context, string, ...any) pgx.Row {
	return func(_ context.Context, sql string, _ ...any) pgx.Row {
		if isTx {
			f.txSQLs = append(f.txSQLs, sql)
		} else {
			f.readSQLs = append(f.readSQLs, sql)
		}

		switch {
		case strings.Contains(sql, "SELECT reserva_id FROM pago WHERE id = $1"):
			return stubRow{scanFn: func(dest ...any) error {
				*(dest[0].(*uuid.UUID)) = f.reservaID
				return nil
			}}
		case strings.Contains(sql, "FROM reserva r"):
			return stubRow{scanFn: func(dest ...any) error {
				*(dest[0].(*uuid.UUID)) = f.reservaID
				*(dest[1].(*uuid.UUID)) = f.viajeID
				*(dest[2].(*uuid.UUID)) = f.pasajeroID
				*(dest[3].(*uuid.UUID)) = f.conductorID
				*(dest[4].(*uuid.UUID)) = f.monedaID
				*(dest[5].(*float64)) = f.montoTotal
				*(dest[6].(*float64)) = f.montoTotal
				*(dest[7].(*string)) = f.resEstado
				return nil
			}}
		case strings.Contains(sql, "COALESCE(MAX(numero_intento), 0) + 1"):
			return stubRow{scanFn: func(dest ...any) error {
				*(dest[0].(*int)) = 2
				return nil
			}}
		case sql == findInitialPaymentSQL, strings.Contains(sql, "FROM pago_intento"):
			return stubRow{scanFn: func(_ ...any) error { return pgx.ErrNoRows }}
		case strings.Contains(sql, "FROM pago") && strings.Contains(sql, "metodo_original") && strings.Contains(sql, "tipo_concepto"):
			return stubRow{scanFn: func(dest ...any) error {
				*(dest[0].(*uuid.UUID)) = f.pagoID
				*(dest[1].(*uuid.UUID)) = f.reservaID
				*(dest[2].(*uuid.UUID)) = f.pasajeroID
				*(dest[3].(*uuid.UUID)) = f.monedaID
				*(dest[4].(*string)) = "reserva_inicial"
				*(dest[5].(*string)) = PaymentMethodDigital
				*(dest[6].(*string)) = f.pagoEstado
				*(dest[7].(*float64)) = f.montoTotal
				*(dest[8].(*float64)) = 0
				*(dest[9].(*float64)) = f.montoTotal
				*(dest[10].(*float64)) = 0
				*(dest[11].(*float64)) = f.montoTotal
				*(dest[12].(*float64)) = 0
				return nil
			}}
		case strings.Contains(sql, "FROM pago p") && strings.Contains(sql, "comision_viaje"):
			return stubRow{scanFn: func(dest ...any) error {
				*(dest[0].(*uuid.UUID)) = f.pagoID
				*(dest[1].(*string)) = f.pagoEstado
				*(dest[2].(*string)) = PaymentMethodDigital
				*(dest[3].(*string)) = PaymentMethodDigital
				*(dest[4].(*float64)) = f.montoTotal
				*(dest[5].(*float64)) = 0
				*(dest[6].(*float64)) = f.montoTotal
				*(dest[7].(*float64)) = 0
				*(dest[8].(*float64)) = f.montoTotal
				*(dest[9].(*float64)) = 0
				*(dest[10].(*float64)) = roundMoney(f.montoTotal * 0.10)
				return nil
			}}
		case strings.Contains(sql, "FROM pago p"):
			return stubRow{scanFn: func(_ ...any) error { return pgx.ErrNoRows }}
		case strings.Contains(sql, "SELECT EXISTS (SELECT 1 FROM comision_viaje"):
			return stubRow{scanFn: func(dest ...any) error {
				*(dest[0].(*bool)) = false
				return nil
			}}
		case strings.Contains(sql, "FROM promocion_aplicacion"):
			return stubRow{scanFn: func(dest ...any) error {
				*(dest[0].(*float64)) = 0
				return nil
			}}
		case strings.Contains(sql, "FROM tarifa_comision"):
			return stubRow{scanFn: func(dest ...any) error {
				*(dest[0].(*float64)) = 5.0
				return nil
			}}
		case strings.Contains(sql, "SELECT EXISTS") && strings.Contains(sql, "movimiento_billetera"):
			return stubRow{scanFn: func(dest ...any) error {
				*(dest[0].(*bool)) = false
				return nil
			}}
		case strings.Contains(sql, "FOR UPDATE OF b"):
			return stubRow{scanFn: func(dest ...any) error {
				*(dest[0].(*uuid.UUID)) = f.walletID
				*(dest[1].(*uuid.UUID)) = f.monedaID
				*(dest[2].(*float64)) = 0
				*(dest[3].(*bool)) = true
				*(dest[4].(*bool)) = false
				return nil
			}}
		case strings.Contains(sql, "INSERT INTO movimiento_billetera"):
			return stubRow{scanFn: func(dest ...any) error {
				*(dest[0].(*uuid.UUID)) = f.movementID
				return nil
			}}
		default:
			return stubRow{scanFn: func(_ ...any) error { return pgx.ErrNoRows }}
		}
	}
}

func (f *paymentTestFixture) exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	f.txExecSQLs = append(f.txExecSQLs, sql)
	if strings.Contains(sql, "UPDATE pago") && len(args) >= 2 {
		if st, ok := args[1].(string); ok {
			f.pagoEstado = st
		}
	}
	if strings.Contains(sql, "INSERT INTO pago ") && len(args) >= 13 {
		if st, ok := args[12].(string); ok {
			f.pagoEstado = st
		}
		if id, ok := args[0].(uuid.UUID); ok {
			f.pagoID = id
		}
	}
	return pgconn.NewCommandTag("OK"), nil
}

func (f *paymentTestFixture) paymentDB() paymentDB {
	return paymentDB{
		read: &paymentStubReadDB{
			queryRowFn: f.queryRow(false),
		},
		runTx: func(ctx context.Context, fn func(pgx.Tx) error) error {
			f.txRuns++
			f.inTx = true
			defer func() { f.inTx = false }()
			tx := &paymentStubTx{
				queryRowFn: f.queryRow(true),
				execFn:     f.exec,
			}
			return fn(tx)
		},
	}
}

func TestRetryPaymentChargesDigitalOutsideTx(t *testing.T) {
	fx := newPaymentTestFixture("confirmada", "fallido", 40.0)
	spy := &paymentGatewaySpy{inTxPtr: &fx.inTx, chargeStatus: "succeeded"}
	port := NewPortWithGateway(nil, spy)
	eventID := uuid.New()

	res, err := port.retryPayment(context.Background(), fx.paymentDB(), fx.pagoID, fx.pasajeroID, RetryPaymentRequest{
		ClientEventID: &eventID,
	})
	if err != nil {
		t.Fatalf("retryPayment returned error: %v", err)
	}
	if res == nil || res.Estado != "pagado" {
		t.Fatalf("unexpected retry result: %+v", res)
	}
	if spy.chargeCalls != 1 || len(spy.chargeInTxLog) != 1 || spy.chargeInTxLog[0] {
		t.Fatalf("expected ChargeDigital once outside tx, got calls=%d inTx=%v", spy.chargeCalls, spy.chargeInTxLog)
	}
	if fx.txRuns != 1 {
		t.Fatalf("expected 1 short Phase 3 transaction, got %d", fx.txRuns)
	}
	for i, sql := range fx.readSQLs {
		if strings.Contains(strings.ToUpper(sql), "FOR UPDATE") {
			t.Fatalf("Phase 1 read query %d unexpectedly used FOR UPDATE: %s", i, sql)
		}
	}
	var lockedInTx bool
	for _, sql := range fx.txSQLs {
		if strings.Contains(strings.ToUpper(sql), "FOR UPDATE") {
			lockedInTx = true
			break
		}
	}
	if !lockedInTx {
		t.Fatal("Phase 3 transaction must lock payment/reservation with FOR UPDATE")
	}
}

func TestSettleRidePaymentChargesDigitalOutsideTxWhenTxIsNil(t *testing.T) {
	fx := newPaymentTestFixture("confirmada", "pagado", 50.0)
	spy := &paymentGatewaySpy{inTxPtr: &fx.inTx, chargeStatus: "succeeded"}
	port := NewPortWithGateway(nil, spy)

	res, err := port.settleRidePaymentOutOfTx(context.Background(), fx.paymentDB(), contracts.SettlePaymentCmd{
		ReservaID:      fx.reservaID,
		PasajeroID:     fx.pasajeroID,
		ConductorID:    fx.conductorID,
		MetodoOriginal: PaymentMethodDigital,
		Amount:         50.0,
		Currency:       "PEN",
	}, PaymentMethodDigital)
	if err != nil {
		t.Fatalf("settleRidePaymentOutOfTx returned error: %v", err)
	}
	if res == nil || res.Estado != "pagado" {
		t.Fatalf("unexpected settle result: %+v", res)
	}
	if spy.chargeCalls != 1 || len(spy.chargeInTxLog) != 1 || spy.chargeInTxLog[0] {
		t.Fatalf("expected ChargeDigital once outside tx when tx==nil, got calls=%d inTx=%v", spy.chargeCalls, spy.chargeInTxLog)
	}
	if fx.txRuns != 1 {
		t.Fatalf("expected 1 short Phase 3 transaction, got %d", fx.txRuns)
	}
	for i, sql := range fx.readSQLs {
		if strings.Contains(strings.ToUpper(sql), "FOR UPDATE") {
			t.Fatalf("Phase 1 read query %d unexpectedly used FOR UPDATE: %s", i, sql)
		}
	}
}

func TestSettleRidePaymentPreservesAtomicFlowWhenTxProvided(t *testing.T) {
	fx := newPaymentTestFixture("en_curso", "pagado", 30.0)
	fx.inTx = true
	spy := &paymentGatewaySpy{inTxPtr: &fx.inTx, chargeStatus: "succeeded"}
	port := NewPortWithGateway(nil, spy)
	callerTx := &paymentStubTx{
		queryRowFn: fx.queryRow(true),
		execFn:     fx.exec,
	}

	res, err := port.SettleRidePayment(context.Background(), callerTx, contracts.SettlePaymentCmd{
		ReservaID:      fx.reservaID,
		PasajeroID:     fx.pasajeroID,
		ConductorID:    fx.conductorID,
		MetodoOriginal: PaymentMethodDigital,
		Amount:         30.0,
		Currency:       "PEN",
	})
	if err != nil {
		t.Fatalf("SettleRidePayment with caller tx returned error: %v", err)
	}
	if res == nil || res.Estado != "pagado" {
		t.Fatalf("unexpected settle result: %+v", res)
	}
	if spy.chargeCalls != 1 || len(spy.chargeInTxLog) != 1 || !spy.chargeInTxLog[0] {
		t.Fatalf("expected ChargeDigital inside caller tx when tx!=nil, got calls=%d inTx=%v", spy.chargeCalls, spy.chargeInTxLog)
	}
}

func TestProcessTipPaymentChargesDigitalOutsideTxWhenTxIsNil(t *testing.T) {
	t.Run("exitoso abre tx corta solo despues de ChargeDigital", func(t *testing.T) {
		fx := newPaymentTestFixture("completada", "pagado", 10.0)
		spy := &paymentGatewaySpy{inTxPtr: &fx.inTx, chargeStatus: "succeeded"}
		port := NewPortWithGateway(nil, spy)

		pagoID, err := port.processTipPaymentOutOfTx(context.Background(), fx.paymentDB(), contracts.TipCmd{
			ReservaID:   fx.reservaID,
			EvaluadorID: fx.pasajeroID,
			EvaluadoID:  fx.conductorID,
			Amount:      10.0,
			Metodo:      PaymentMethodDigital,
		}, PaymentMethodDigital, 10.0)
		if err != nil {
			t.Fatalf("processTipPaymentOutOfTx returned error: %v", err)
		}
		if pagoID == uuid.Nil {
			t.Fatal("expected non-nil pagoID")
		}
		if spy.chargeCalls != 1 || len(spy.chargeInTxLog) != 1 || spy.chargeInTxLog[0] {
			t.Fatalf("expected ChargeDigital once outside tx, got calls=%d inTx=%v", spy.chargeCalls, spy.chargeInTxLog)
		}
		if fx.txRuns != 1 {
			t.Fatalf("expected 1 short Phase 3 transaction, got %d", fx.txRuns)
		}
		for i, sql := range fx.readSQLs {
			if strings.Contains(strings.ToUpper(sql), "FOR UPDATE") {
				t.Fatalf("Phase 1 read query %d unexpectedly used FOR UPDATE: %s", i, sql)
			}
		}
	})

	t.Run("fallido no abre transaccion de escritura", func(t *testing.T) {
		fx := newPaymentTestFixture("completada", "fallido", 10.0)
		spy := &paymentGatewaySpy{inTxPtr: &fx.inTx, chargeStatus: "failed"}
		port := NewPortWithGateway(nil, spy)

		_, err := port.processTipPaymentOutOfTx(context.Background(), fx.paymentDB(), contracts.TipCmd{
			ReservaID:   fx.reservaID,
			EvaluadorID: fx.pasajeroID,
			EvaluadoID:  fx.conductorID,
			Amount:      10.0,
			Metodo:      PaymentMethodDigital,
		}, PaymentMethodDigital, 10.0)
		var coder httpx.HTTPStatusCoder
		if !errors.As(err, &coder) || coder.ErrorCode() != "PAYMENT_FAILED" {
			t.Fatalf("expected PAYMENT_FAILED, got %v", err)
		}
		if fx.txRuns != 0 {
			t.Fatalf("expected 0 write transactions when tip charge fails, got %d", fx.txRuns)
		}
	})
}

func TestSettleRidePaymentDirectP2PAppliesImmediateCommission(t *testing.T) {
	for _, method := range []string{PaymentMethodCash, PaymentMethodYape, PaymentMethodPlin, PaymentMethodBim, PaymentMethodOther} {
		t.Run(method, func(t *testing.T) {
			fx := newPaymentTestFixture("en_curso", "pagado", 40.0)
			fx.inTx = true
			spy := &paymentGatewaySpy{inTxPtr: &fx.inTx, chargeStatus: "succeeded"}
			port := NewPortWithGateway(nil, spy)
			callerTx := &paymentStubTx{
				queryRowFn: func(ctx context.Context, sql string, args ...any) pgx.Row {
					if strings.Contains(sql, "FOR UPDATE OF b") {
						return stubRow{scanFn: func(dest ...any) error {
							*(dest[0].(*uuid.UUID)) = fx.walletID
							*(dest[1].(*uuid.UUID)) = fx.monedaID
							*(dest[2].(*float64)) = 50.0
							*(dest[3].(*bool)) = true
							*(dest[4].(*bool)) = true
							return nil
						}}
					}
					if strings.Contains(sql, "FROM pago p") && strings.Contains(sql, "comision_viaje") {
						return stubRow{scanFn: func(dest ...any) error {
							*(dest[0].(*uuid.UUID)) = fx.pagoID
							*(dest[1].(*string)) = "pagado"
							*(dest[2].(*string)) = method
							*(dest[3].(*string)) = method
							*(dest[4].(*float64)) = fx.montoTotal
							*(dest[5].(*float64)) = 0
							*(dest[6].(*float64)) = fx.montoTotal
							*(dest[7].(*float64)) = 0
							*(dest[8].(*float64)) = 0
							*(dest[9].(*float64)) = fx.montoTotal
							*(dest[10].(*float64)) = roundMoney(fx.montoTotal * 0.05)
							return nil
						}}
					}
					return fx.queryRow(true)(ctx, sql, args...)
				},
				execFn: fx.exec,
			}

			res, err := port.SettleRidePayment(context.Background(), callerTx, contracts.SettlePaymentCmd{
				ReservaID:      fx.reservaID,
				PasajeroID:     fx.pasajeroID,
				ConductorID:    fx.conductorID,
				MetodoOriginal: method,
				Amount:         40.0,
				Currency:       "PEN",
			})
			if err != nil {
				t.Fatalf("SettleRidePayment(%s) returned error: %v", method, err)
			}
			if spy.chargeCalls != 0 {
				t.Fatalf("direct P2P must not call digital gateway, got %d calls", spy.chargeCalls)
			}
			if res.Estado != "pagado" || res.MontoEfectivo != 40.0 || res.MontoDigital != 0 {
				t.Fatalf("unexpected direct settlement result: %+v", res)
			}
			if res.ComisionMonto != 2.0 {
				t.Fatalf("expected 5%% commission 2.0 on 40.0, got %v", res.ComisionMonto)
			}
			var foundCommissionInsert bool
			for _, execSQL := range fx.txExecSQLs {
				if strings.Contains(execSQL, "INSERT INTO comision_viaje") {
					foundCommissionInsert = true
					break
				}
			}
			if !foundCommissionInsert {
				t.Fatal("expected immediate INSERT INTO comision_viaje for direct P2P payment")
			}
		})
	}
}
