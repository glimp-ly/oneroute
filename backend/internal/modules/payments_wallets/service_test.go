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
	getWalletsErr  error
	getCreditsErr  error
	getWalletCalls int
	getCreditCalls int
	ensured        bool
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

func (f *fakeWalletStore) CreateRecharge(_ context.Context, _ uuid.UUID, _ RechargeRequest) (*RechargeDTO, error) {
	return nil, nil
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

func TestServiceGetWalletsSkipsEnsureWhenThreeWalletsExist(t *testing.T) {
	userID := uuid.New()
	existing := []WalletDTO{
		{ID: uuid.New(), Tipo: WalletTypePassenger, Moneda: "PEN", Activa: true},
		{ID: uuid.New(), Tipo: WalletTypeEarnings, Moneda: "PEN", Activa: true},
		{ID: uuid.New(), Tipo: WalletTypeCommissions, Moneda: "PEN", PermiteSaldoNegativo: true, Activa: true},
	}
	store := &fakeWalletStore{
		wallets: existing,
		credits: []RetainedCreditDTO{},
	}
	port := &spyWalletPort{store: store}
	svc := &Service{repo: store, port: port, logger: slog.Default()}

	overview, err := svc.GetWallets(context.Background(), userID)
	if err != nil {
		t.Fatalf("GetWallets returned unexpected error: %v", err)
	}
	if port.ensureCalls != 0 {
		t.Fatalf("expected EnsureUserWallets not to be called when 3 wallets exist, got %d calls", port.ensureCalls)
	}
	if store.getWalletCalls != 1 {
		t.Fatalf("expected 1 GetWallets repo query, got %d", store.getWalletCalls)
	}
	if store.getCreditCalls != 1 {
		t.Fatalf("expected 1 GetRetainedCredits repo query, got %d", store.getCreditCalls)
	}
	if len(overview.Billeteras) != 3 {
		t.Fatalf("expected 3 wallets, got %d", len(overview.Billeteras))
	}
}

func TestServiceGetWalletsEnsuresAndRequeriesWhenLessThanThreeWallets(t *testing.T) {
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
				{ID: uuid.New(), Tipo: WalletTypeEarnings, Moneda: "PEN", Activa: true},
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
			if len(overview.Billeteras) != 3 {
				t.Fatalf("expected 3 wallets after ensure, got %d", len(overview.Billeteras))
			}
			if overview.CreditosRetenidos == nil {
				t.Fatal("expected non-nil CreditosRetenidos slice")
			}
		})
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
