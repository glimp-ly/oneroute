package paymentswallets

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type fakeWalletStore struct {
	wallets        []WalletDTO
	afterEnsure    []WalletDTO
	credits        []RetainedCreditDTO
	rate           float64
	minBalance     float64
	getWalletsErr  error
	getCreditsErr  error
	getSettingsErr error
	getWalletCalls int
	getCreditCalls int
	ensured        bool
	lastRecharged  RechargeRequest
}

func (f *fakeWalletStore) GetWallets(_ context.Context, _ uuid.UUID) ([]WalletDTO, error) {
	f.getWalletCalls++
	if f.getWalletsErr != nil {
		return nil, f.getWalletsErr
	}
	if f.ensured && f.afterEnsure != nil {
		return f.afterEnsure, nil
	}
	return f.wallets, nil
}

func (f *fakeWalletStore) GetCommissionSettings(_ context.Context) (float64, float64, error) {
	if f.getSettingsErr != nil {
		return 0, 0, f.getSettingsErr
	}
	rate := f.rate
	if rate <= 0 {
		rate = 5.0
	}
	minBal := f.minBalance
	if minBal <= 0 {
		minBal = 1.0
	}
	return rate, minBal, nil
}

func (f *fakeWalletStore) GetRetainedCredits(_ context.Context, _ uuid.UUID) ([]RetainedCreditDTO, error) {
	f.getCreditCalls++
	if f.getCreditsErr != nil {
		return nil, f.getCreditsErr
	}
	return f.credits, nil
}

func (f *fakeWalletStore) ListMovements(_ context.Context, _ uuid.UUID, _ string, _, _ int) ([]WalletMovementDTO, int64, error) {
	return nil, 0, nil
}

func (f *fakeWalletStore) CreateRecharge(_ context.Context, _ uuid.UUID, req RechargeRequest) (*RechargeDTO, error) {
	f.lastRecharged = req
	return &RechargeDTO{
		ID:            uuid.New(),
		TipoBilletera: req.Tipo,
		Monto:         req.Monto,
		Estado:        "completado",
	}, nil
}

func (f *fakeWalletStore) prepareWithdrawal(_ context.Context, _ uuid.UUID, _ WithdrawalRequest) (*WithdrawalDTO, bool, error) {
	return nil, false, nil
}

func (f *fakeWalletStore) FailWithdrawal(_ context.Context, _, _ uuid.UUID, _ string) error {
	return nil
}

func (f *fakeWalletStore) CompleteWithdrawal(_ context.Context, _, _ uuid.UUID, _ string) error {
	return nil
}

type spyWalletPort struct {
	store       *fakeWalletStore
	ensureCalls int
	ensureErr   error
	lastUserID  uuid.UUID
	lastTx      pgx.Tx
}

func (s *spyWalletPort) EnsureUserWallets(_ context.Context, tx pgx.Tx, userID uuid.UUID) error {
	s.ensureCalls++
	s.lastTx = tx
	s.lastUserID = userID
	if s.ensureErr != nil {
		return s.ensureErr
	}
	if s.store != nil {
		s.store.ensured = true
	}
	return nil
}

func (s *spyWalletPort) RetryPayment(_ context.Context, _, _ uuid.UUID, _ RetryPaymentRequest) (*PaymentResultDTO, error) {
	return nil, nil
}

func (s *spyWalletPort) SwitchPaymentToCash(_ context.Context, _, _ uuid.UUID, _ SwitchCashRequest) (*PaymentResultDTO, error) {
	return nil, nil
}

func (s *spyWalletPort) ConfirmCashPayment(_ context.Context, _, _ uuid.UUID) (*PaymentResultDTO, error) {
	return nil, nil
}

func (s *spyWalletPort) ValidatePromotion(_ context.Context, _ uuid.UUID, _ ValidatePromotionRequest) (*PromotionValidationDTO, error) {
	return nil, nil
}

func TestServiceGetWalletsSkipsEnsureWhenCommissionsWalletExists(t *testing.T) {
	userID := uuid.New()
	existing := []WalletDTO{
		{ID: uuid.New(), Tipo: WalletTypePassenger, Moneda: "PEN", Activa: true},
		{ID: uuid.New(), Tipo: WalletTypeEarnings, Moneda: "PEN", Activa: true},
		{ID: uuid.New(), Tipo: WalletTypeCommissions, Saldo: 25.0, Moneda: "PEN", PermiteSaldoNegativo: true, Activa: true},
	}
	store := &fakeWalletStore{
		wallets:    existing,
		rate:       5.0,
		minBalance: 1.0,
	}
	port := &spyWalletPort{store: store}
	svc := &Service{repo: store, port: port, logger: slog.Default()}

	overview, err := svc.GetWallets(context.Background(), userID)
	if err != nil {
		t.Fatalf("GetWallets returned unexpected error: %v", err)
	}
	if port.ensureCalls != 0 {
		t.Fatalf("expected EnsureUserWallets not to be called when comisiones wallet exists, got %d calls", port.ensureCalls)
	}
	if store.getWalletCalls != 1 {
		t.Fatalf("expected 1 GetWallets repo query, got %d", store.getWalletCalls)
	}
	if len(overview.Billeteras) != 1 || overview.Billeteras[0].Tipo != WalletTypeCommissions {
		t.Fatalf("expected only comisiones wallet, got %+v", overview.Billeteras)
	}
	if overview.PorcentajeComision != 5.0 || overview.SaldoMinimoComisiones != 1.0 {
		t.Fatalf("unexpected commission settings: rate=%v min=%v", overview.PorcentajeComision, overview.SaldoMinimoComisiones)
	}
	if len(overview.CreditosRetenidos) != 0 {
		t.Fatalf("expected no retained credits in direct P2P mode, got %d", len(overview.CreditosRetenidos))
	}
}

func TestServiceGetWalletsEnsuresWhenCommissionsWalletMissing(t *testing.T) {
	cases := []struct {
		name    string
		initial []WalletDTO
	}{
		{
			name:    "sin billeteras",
			initial: nil,
		},
		{
			name: "solo billetera pasajero",
			initial: []WalletDTO{
				{ID: uuid.New(), Tipo: WalletTypePassenger, Moneda: "PEN", Activa: true},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			userID := uuid.New()
			created := []WalletDTO{
				{ID: uuid.New(), Tipo: WalletTypePassenger, Moneda: "PEN", Activa: true},
				{ID: uuid.New(), Tipo: WalletTypeCommissions, Moneda: "PEN", PermiteSaldoNegativo: true, Activa: true},
			}
			store := &fakeWalletStore{
				wallets:     tc.initial,
				afterEnsure: created,
			}
			port := &spyWalletPort{store: store}
			svc := &Service{repo: store, port: port, logger: slog.Default()}

			overview, err := svc.GetWallets(context.Background(), userID)
			if err != nil {
				t.Fatalf("GetWallets returned unexpected error: %v", err)
			}
			if port.ensureCalls != 1 {
				t.Fatalf("expected EnsureUserWallets to be called once, got %d", port.ensureCalls)
			}
			if port.lastUserID != userID || port.lastTx != nil {
				t.Fatalf("unexpected EnsureUserWallets args: tx=%v userID=%v", port.lastTx, port.lastUserID)
			}
			if store.getWalletCalls != 2 {
				t.Fatalf("expected GetWallets repo to be queried twice (before and after ensure), got %d", store.getWalletCalls)
			}
			if len(overview.Billeteras) != 1 || overview.Billeteras[0].Tipo != WalletTypeCommissions {
				t.Fatalf("expected 1 comisiones wallet after ensure, got %+v", overview.Billeteras)
			}
			if overview.CreditosRetenidos == nil {
				t.Fatal("expected non-nil CreditosRetenidos slice")
			}
		})
	}
}

func TestServiceCommissionsOnlyValidation(t *testing.T) {
	store := &fakeWalletStore{}
	svc := &Service{repo: store, logger: slog.Default()}
	ctx := context.Background()
	userID := uuid.New()

	if _, _, _, _, err := svc.ListMovements(ctx, userID, WalletTypePassenger, 1, 20); err == nil {
		t.Fatal("ListMovements must reject pasajero wallet")
	}
	if _, _, _, _, err := svc.ListMovements(ctx, userID, WalletTypeCommissions, 1, 20); err != nil {
		t.Fatalf("ListMovements comisiones returned error: %v", err)
	}
	if _, err := svc.Recharge(ctx, userID, RechargeRequest{Tipo: WalletTypePassenger, Monto: 20}); err == nil {
		t.Fatal("Recharge must reject pasajero wallet")
	}
	res, err := svc.Recharge(ctx, userID, RechargeRequest{Monto: 25, Proveedor: "yape"})
	if err != nil {
		t.Fatalf("Recharge with empty tipo defaulted to comisiones returned error: %v", err)
	}
	if res.TipoBilletera != WalletTypeCommissions || store.lastRecharged.Tipo != WalletTypeCommissions {
		t.Fatalf("expected comisiones recharge, got %+v", res)
	}
	if _, err := svc.Withdraw(ctx, userID, WithdrawalRequest{Monto: 10}); err == nil {
		t.Fatal("Withdraw must be disabled under direct P2P model")
	}
}

func TestServiceGetWalletsPropagatesErrors(t *testing.T) {
	t.Run("initial GetWallets error skips EnsureUserWallets", func(t *testing.T) {
		boom := errors.New("db read error")
		store := &fakeWalletStore{getWalletsErr: boom}
		port := &spyWalletPort{store: store}
		svc := &Service{repo: store, port: port, logger: slog.Default()}

		if _, err := svc.GetWallets(context.Background(), uuid.New()); !errors.Is(err, boom) {
			t.Fatalf("expected %v, got %v", boom, err)
		}
		if port.ensureCalls != 0 {
			t.Fatalf("expected 0 EnsureUserWallets calls on read error, got %d", port.ensureCalls)
		}
	})

	t.Run("EnsureUserWallets error aborts before re-query", func(t *testing.T) {
		boom := errors.New("ensure error")
		store := &fakeWalletStore{wallets: []WalletDTO{}}
		port := &spyWalletPort{store: store, ensureErr: boom}
		svc := &Service{repo: store, port: port, logger: slog.Default()}

		if _, err := svc.GetWallets(context.Background(), uuid.New()); !errors.Is(err, boom) {
			t.Fatalf("expected %v, got %v", boom, err)
		}
		if store.getWalletCalls != 1 || store.getCreditCalls != 0 {
			t.Fatalf("unexpected repo calls: wallets=%d credits=%d", store.getWalletCalls, store.getCreditCalls)
		}
	})
}
