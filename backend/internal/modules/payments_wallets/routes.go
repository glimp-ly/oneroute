package paymentswallets

import (
	"github.com/go-chi/chi/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
)

// RegisterRoutes mounts the Módulo 5 endpoints on /api/v1.
func (h *Handler) RegisterRoutes(r chi.Router, mw *auth.Middleware) {
	if mw == nil {
		return
	}
	r.Group(func(api chi.Router) {
		api.Use(mw.RequireAuth)

		api.Get("/wallets", h.handleGetWallets)
		api.Get("/wallets/{tipo}/movements", h.handleListMovements)
		api.With(mw.RequireApprovedDriver).Post("/wallets/recharges", h.handleRecharge)
		api.With(mw.RequireApprovedDriver).Post("/wallets/withdrawals", h.handleWithdraw)

		api.Post("/payments/{id}/retry", h.handleRetryPayment)
		api.Post("/payments/{id}/switch-cash", h.handleSwitchCash)
		api.With(mw.RequireApprovedDriver).Post("/payments/{id}/confirm-cash", h.handleConfirmCash)

		api.Post("/promotions/validate", h.handleValidatePromotion)
	})
}
