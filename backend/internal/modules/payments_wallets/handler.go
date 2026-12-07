package paymentswallets

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

// Handler exposes the payments_wallets REST endpoints.
type Handler struct {
	service *Service
}

// NewHandler builds a payments_wallets handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) handleGetWallets(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	overview, err := h.service.GetWallets(r.Context(), userID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, overview, nil)
}

func (h *Handler) handleListMovements(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	walletType := chi.URLParam(r, "tipo")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))

	movements, page, limit, total, err := h.service.ListMovements(r.Context(), userID, walletType, page, limit)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, movements, &httpx.Meta{Page: page, Limit: limit, Total: total})
}

func (h *Handler) handleRecharge(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	var req RechargeRequest
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if req.ClientEventID == nil || *req.ClientEventID == uuid.Nil {
		req.ClientEventID = parseIdempotencyHeader(r)
	}
	dto, err := h.service.Recharge(r.Context(), userID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, dto, nil)
}

func (h *Handler) handleWithdraw(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	var req WithdrawalRequest
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if req.ClientEventID == nil || *req.ClientEventID == uuid.Nil {
		req.ClientEventID = parseIdempotencyHeader(r)
	}
	dto, err := h.service.Withdraw(r.Context(), userID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, dto, nil)
}

func (h *Handler) handleRetryPayment(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	pagoID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}

	var req RetryPaymentRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if req.ClientEventID == nil || *req.ClientEventID == uuid.Nil {
		req.ClientEventID = parseIdempotencyHeader(r)
	}
	if isProductionEnv() {
		req.SimulatedOutcome = ""
	} else if sim := normalizeSimulatedOutcome(r.Header.Get("X-Mock-Payment-Result")); sim != "" {
		req.SimulatedOutcome = sim
	} else {
		req.SimulatedOutcome = normalizeSimulatedOutcome(req.SimulatedOutcome)
	}

	result, err := h.service.RetryPayment(r.Context(), pagoID, userID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result, nil)
}

func (h *Handler) handleSwitchCash(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	pagoID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}

	var req SwitchCashRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}

	result, err := h.service.SwitchToCash(r.Context(), pagoID, userID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result, nil)
}

func (h *Handler) handleConfirmCash(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	pagoID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}

	result, err := h.service.ConfirmCash(r.Context(), pagoID, userID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result, nil)
}

func (h *Handler) handleValidatePromotion(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	var req ValidatePromotionRequest
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	dto, err := h.service.ValidatePromotion(r.Context(), userID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, dto, nil)
}

func requireUserID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok || claims.UserID == uuid.Nil {
		httpx.WriteError(w, httpx.Unauthorized("Autenticacion requerida."))
		return uuid.Nil, false
	}
	return claims.UserID, true
}

func parseUUIDParam(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	raw := strings.TrimSpace(chi.URLParam(r, name))
	id, err := uuid.Parse(raw)
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("Identificador invalido."))
		return uuid.Nil, false
	}
	return id, true
}

func decodeOptionalJSON(r *http.Request, dst any) error {
	if r == nil || r.Body == nil || r.ContentLength == 0 {
		return nil
	}
	err := httpx.DecodeJSON(r, dst, httpx.WithDisallowUnknownFields(true))
	if err == nil {
		return nil
	}
	var appErr *httpx.AppError
	if errors.As(err, &appErr) && appErr.Status == http.StatusBadRequest && strings.Contains(appErr.Message, "obligatorio") {
		return nil
	}
	return err
}

func parseIdempotencyHeader(r *http.Request) *uuid.UUID {
	if r == nil {
		return nil
	}
	raw := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if raw == "" {
		return nil
	}
	parsed, err := uuid.Parse(raw)
	if err != nil || parsed == uuid.Nil {
		return nil
	}
	return &parsed
}

func normalizeSimulatedOutcome(value string) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	switch normalized {
	case "success", "succeeded", "exitoso":
		return "success"
	case "failed", "fallido":
		return "failed"
	default:
		return ""
	}
}
