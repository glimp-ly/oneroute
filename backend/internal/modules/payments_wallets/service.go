package paymentswallets

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
)

type walletStore interface {
	GetWallets(ctx context.Context, userID uuid.UUID) ([]WalletDTO, error)
	GetRetainedCredits(ctx context.Context, userID uuid.UUID) ([]RetainedCreditDTO, error)
	ListMovements(ctx context.Context, userID uuid.UUID, walletType string, limit, offset int) ([]WalletMovementDTO, int64, error)
	CreateRecharge(ctx context.Context, userID uuid.UUID, req RechargeRequest) (*RechargeDTO, error)
	prepareWithdrawal(ctx context.Context, userID uuid.UUID, req WithdrawalRequest) (*WithdrawalDTO, bool, error)
	FailWithdrawal(ctx context.Context, withdrawalID, userID uuid.UUID, reason string) error
	CompleteWithdrawal(ctx context.Context, withdrawalID, userID uuid.UUID, externalRef string) error
}

type walletPort interface {
	EnsureUserWallets(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error
	RetryPayment(ctx context.Context, pagoID, userID uuid.UUID, req RetryPaymentRequest) (*PaymentResultDTO, error)
	SwitchPaymentToCash(ctx context.Context, pagoID, userID uuid.UUID, req SwitchCashRequest) (*PaymentResultDTO, error)
	ConfirmCashPayment(ctx context.Context, pagoID, userID uuid.UUID) (*PaymentResultDTO, error)
	ValidatePromotion(ctx context.Context, userID uuid.UUID, req ValidatePromotionRequest) (*PromotionValidationDTO, error)
}

// Dependencies groups the cross-module ports consumed by payments_wallets.
type Dependencies struct {
	Port         *Port
	Gateway      providers.PaymentGateway
	Notification contracts.NotificationPort
	Logger       *slog.Logger
}

// Service implements the payments_wallets REST use cases for the Android app.
type Service struct {
	repo     walletStore
	rawRepo  *Repository
	port     walletPort
	gateway  providers.PaymentGateway
	notifier contracts.NotificationPort
	logger   *slog.Logger
}

// NewService builds the payments_wallets service.
func NewService(repo *Repository, deps Dependencies) *Service {
	gateway := deps.Gateway
	if gateway == nil {
		gateway = providers.NewMockPaymentGateway("success")
	}
	port := deps.Port
	if port == nil && repo != nil {
		port = NewPort(repo.pool)
	}
	if port != nil {
		port.SetPaymentGateway(gateway)
	}
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	var store walletStore
	if repo != nil {
		store = repo
	}
	var wp walletPort
	if port != nil {
		wp = port
	}
	return &Service{
		repo:     store,
		rawRepo:  repo,
		port:     wp,
		gateway:  gateway,
		notifier: deps.Notification,
		logger:   logger,
	}
}

// GetWallets returns the user's three wallets and the 24h retained credits.
func (s *Service) GetWallets(ctx context.Context, userID uuid.UUID) (*WalletOverviewDTO, error) {
	if s.repo == nil {
		return nil, httpx.Internal(errors.New("payments_wallets: repository no configurado"))
	}

	wallets, err := s.repo.GetWallets(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(wallets) < 3 && s.port != nil {
		if err := s.port.EnsureUserWallets(ctx, nil, userID); err != nil {
			return nil, err
		}
		wallets, err = s.repo.GetWallets(ctx, userID)
		if err != nil {
			return nil, err
		}
	}
	credits, err := s.repo.GetRetainedCredits(ctx, userID)
	if err != nil {
		return nil, err
	}
	if wallets == nil {
		wallets = []WalletDTO{}
	}
	if credits == nil {
		credits = []RetainedCreditDTO{}
	}
	return &WalletOverviewDTO{
		Billeteras:        wallets,
		CreditosRetenidos: credits,
	}, nil
}

// ListMovements returns paginated movements for the requested wallet type.
func (s *Service) ListMovements(ctx context.Context, userID uuid.UUID, walletType string, page, limit int) ([]WalletMovementDTO, int, int, int64, error) {
	walletType = strings.ToLower(strings.TrimSpace(walletType))
	if !validWalletType(walletType) {
		return nil, 0, 0, 0, httpx.Validation("Tipo de billetera invalido.", map[string]string{"tipo": walletType})
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	offset := (page - 1) * limit

	movements, total, err := s.repo.ListMovements(ctx, userID, walletType, limit, offset)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	if movements == nil {
		movements = []WalletMovementDTO{}
	}
	return movements, page, limit, total, nil
}

// Recharge tops up a pasajero or comisiones wallet.
func (s *Service) Recharge(ctx context.Context, userID uuid.UUID, req RechargeRequest) (*RechargeDTO, error) {
	walletType := strings.ToLower(strings.TrimSpace(req.Tipo))
	if walletType != WalletTypePassenger && walletType != WalletTypeCommissions {
		return nil, httpx.Validation(
			"Solo se puede recargar la billetera pasajero o comisiones.",
			map[string]string{"tipo": "pasajero o comisiones"},
		)
	}
	amount := roundMoney(req.Monto)
	if amount <= 0 {
		return nil, httpx.Validation("El monto de la recarga debe ser mayor a cero.", map[string]string{"monto": "mayor a cero"})
	}
	req.Tipo = walletType
	req.Monto = amount

	dto, err := s.repo.CreateRecharge(ctx, userID, req)
	if err != nil {
		return nil, err
	}

	s.notify(ctx, userID, "Recarga completada", "Se acredito tu recarga en la billetera "+walletType+".", map[string]any{
		"pago_categoria": "recarga",
		"recarga_id":     dto.ID.String(),
		"monto":          dto.Monto,
	})
	return dto, nil
}

// Withdraw requests a payout from the earnings wallet.
func (s *Service) Withdraw(ctx context.Context, userID uuid.UUID, req WithdrawalRequest) (*WithdrawalDTO, error) {
	amount := roundMoney(req.Monto)
	if amount <= 0 {
		return nil, httpx.Validation("El monto del retiro debe ser mayor a cero.", map[string]string{"monto": "mayor a cero"})
	}
	method := strings.ToLower(strings.TrimSpace(req.MetodoRetiro))
	if method == "" {
		method = WithdrawalMethodBankTransfer
	}
	if !validWithdrawalMethod(method) {
		return nil, httpx.Validation(
			"Metodo de retiro invalido.",
			map[string]string{"metodo_retiro": "transferencia_bancaria, yape, plin o cci"},
		)
	}
	req.Monto = amount
	req.MetodoRetiro = method

	dto, existed, err := s.repo.prepareWithdrawal(ctx, userID, req)
	if err != nil {
		return nil, err
	}
	if existed {
		return dto, nil
	}

	result, disbursementErr := s.gateway.DisburseWithdrawal(ctx, providers.WithdrawalRequest{
		RetiroID:      dto.ID,
		UsuarioID:     userID,
		Amount:        dto.Monto,
		Currency:      "PEN",
		Method:        dto.MetodoRetiro,
		Bank:          dto.EntidadFinanciera,
		AccountMasked: dto.CuentaEnmascarada,
	})
	if disbursementErr != nil {
		_ = s.repo.FailWithdrawal(ctx, dto.ID, userID, "Error del proveedor de pagos.")
		return nil, httpx.Internal(disbursementErr)
	}
	if result == nil || (result.Status != "succeeded" && result.Status != "exitoso") {
		reason := "El retiro fue rechazado por el proveedor de pagos."
		if result != nil && strings.TrimSpace(result.FailureReason) != "" {
			reason = result.FailureReason
		}
		_ = s.repo.FailWithdrawal(ctx, dto.ID, userID, reason)
		return nil, paymentFailed(reason)
	}

	if err := s.repo.CompleteWithdrawal(ctx, dto.ID, userID, result.ExternalRef); err != nil {
		return nil, err
	}
	completed := dto
	if s.rawRepo != nil {
		var loadErr error
		completed, loadErr = getWithdrawalByID(ctx, s.rawRepo.pool, dto.ID)
		if loadErr != nil {
			return nil, loadErr
		}
	}

	s.notify(ctx, userID, "Retiro procesado", "Tu retiro fue enviado al metodo seleccionado.", map[string]any{
		"pago_categoria": "retiro",
		"retiro_id":      completed.ID.String(),
		"monto":          completed.Monto,
	})
	return completed, nil
}

// RetryPayment retries a failed digital payment.
func (s *Service) RetryPayment(ctx context.Context, pagoID, userID uuid.UUID, req RetryPaymentRequest) (*PaymentResultDTO, error) {
	if s.port == nil {
		return nil, httpx.Internal(errors.New("payments_wallets: port no configurado"))
	}
	result, err := s.port.RetryPayment(ctx, pagoID, userID, req)
	if err != nil {
		return nil, err
	}
	if result != nil && result.Estado == "pagado" {
		s.notify(ctx, userID, "Pago confirmado", "El pago del viaje fue procesado correctamente.", map[string]any{
			"pago_categoria": "pago",
			"pago_id":        result.PagoID.String(),
		})
	}
	return result, nil
}

// SwitchToCash changes a failed payment to cash pending driver confirmation.
func (s *Service) SwitchToCash(ctx context.Context, pagoID, userID uuid.UUID, req SwitchCashRequest) (*PaymentResultDTO, error) {
	if s.port == nil {
		return nil, httpx.Internal(errors.New("payments_wallets: port no configurado"))
	}
	result, err := s.port.SwitchPaymentToCash(ctx, pagoID, userID, req)
	if err != nil {
		return nil, err
	}
	s.notify(ctx, userID, "Pago cambiado a efectivo", "El pago quedo pendiente de confirmacion del conductor.", map[string]any{
		"pago_categoria": "pago",
		"pago_id":        result.PagoID.String(),
	})
	return result, nil
}

// ConfirmCash confirms cash reception from the driver.
func (s *Service) ConfirmCash(ctx context.Context, pagoID, userID uuid.UUID) (*PaymentResultDTO, error) {
	if s.port == nil {
		return nil, httpx.Internal(errors.New("payments_wallets: port no configurado"))
	}
	result, err := s.port.ConfirmCashPayment(ctx, pagoID, userID)
	if err != nil {
		return nil, err
	}
	s.notify(ctx, userID, "Efectivo confirmado", "Se registro la recepcion del pago en efectivo.", map[string]any{
		"pago_categoria": "pago",
		"pago_id":        result.PagoID.String(),
	})
	return result, nil
}

// ValidatePromotion validates a promotional code without consuming it.
func (s *Service) ValidatePromotion(ctx context.Context, userID uuid.UUID, req ValidatePromotionRequest) (*PromotionValidationDTO, error) {
	if s.port == nil {
		return nil, httpx.Internal(errors.New("payments_wallets: port no configurado"))
	}
	return s.port.ValidatePromotion(ctx, userID, req)
}

func (s *Service) notify(ctx context.Context, userID uuid.UUID, title, message string, data map[string]any) {
	if s.notifier == nil {
		return
	}
	if err := s.notifier.Notify(ctx, contracts.NotifyCmd{
		UserID:   userID,
		Category: "pago",
		Title:    title,
		Message:  message,
		Priority: "normal",
		Data:     data,
		SendPush: true,
	}); err != nil {
		s.logger.Warn("payments_wallets: no se pudo enviar la notificacion",
			slog.String("error", err.Error()),
			slog.String("usuario_id", userID.String()),
		)
	}
}
