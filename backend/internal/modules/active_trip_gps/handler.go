package activegps

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

// Handler expone los endpoints HTTP del Modulo 4.
type Handler struct {
	svc *Service
}

// NewHandler construye el handler sobre un servicio ya inicializado.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func parsePathID(r *http.Request, nombre string) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, nombre))
	if err != nil {
		return uuid.Nil, httpx.BadRequest("El identificador de la ruta no es un UUID valido.")
	}
	return id, nil
}

func userFromRequest(r *http.Request) (uuid.UUID, error) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		return uuid.Nil, httpx.Unauthorized("No se pudo identificar al usuario autenticado.")
	}
	return userID, nil
}

func decodeBody(r *http.Request, dst any) error {
	return httpx.DecodeJSON(r, dst, httpx.WithDisallowUnknownFields(true))
}

// handleStartTrip atiende POST /trips/{id}/start.
func (h *Handler) handleStartTrip(w http.ResponseWriter, r *http.Request) {
	viajeID, err := parsePathID(r, "id")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	userID, err := userFromRequest(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.StartTrip(r.Context(), userID, viajeID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleIngestGPS atiende POST /trips/{id}/gps.
func (h *Handler) handleIngestGPS(w http.ResponseWriter, r *http.Request) {
	viajeID, err := parsePathID(r, "id")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	userID, err := userFromRequest(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var req GpsBatchRequest
	if err := decodeBody(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.IngestGPS(r.Context(), userID, viajeID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleCompleteTrip atiende POST /trips/{id}/complete.
func (h *Handler) handleCompleteTrip(w http.ResponseWriter, r *http.Request) {
	viajeID, err := parsePathID(r, "id")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	userID, err := userFromRequest(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.CompleteTrip(r.Context(), userID, viajeID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleMarkArrived atiende POST /reservations/{id}/arrived.
func (h *Handler) handleMarkArrived(w http.ResponseWriter, r *http.Request) {
	reservaID, err := parsePathID(r, "id")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	userID, err := userFromRequest(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.MarkArrived(r.Context(), userID, reservaID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleExtendWait atiende POST /reservations/{id}/extend-wait.
func (h *Handler) handleExtendWait(w http.ResponseWriter, r *http.Request) {
	reservaID, err := parsePathID(r, "id")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	userID, err := userFromRequest(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var req ExtendWaitRequest
	if err := decodeBody(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.ExtendWait(r.Context(), userID, reservaID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleDeclareNoShow atiende POST /reservations/{id}/no-show.
func (h *Handler) handleDeclareNoShow(w http.ResponseWriter, r *http.Request) {
	reservaID, err := parsePathID(r, "id")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	userID, err := userFromRequest(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var req NoShowRequest
	if err := decodeBody(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.DeclareNoShow(r.Context(), userID, reservaID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

func mockPaymentHeader(r *http.Request) string {
	if r == nil || isProductionEnv() {
		return ""
	}
	return r.Header.Get("X-Mock-Payment-Result")
}

// handleBoardPassenger atiende POST /reservations/{id}/board.
func (h *Handler) handleBoardPassenger(w http.ResponseWriter, r *http.Request) {
	reservaID, err := parsePathID(r, "id")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	userID, err := userFromRequest(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	ctx := WithMockPaymentOutcome(r.Context(), mockPaymentHeader(r))
	out, err := h.svc.BoardPassenger(ctx, userID, reservaID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleEarlyFinish atiende POST /reservations/{id}/early-finish.
func (h *Handler) handleEarlyFinish(w http.ResponseWriter, r *http.Request) {
	reservaID, err := parsePathID(r, "id")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	userID, err := userFromRequest(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var req EarlyFinishRequest
	if err := decodeBody(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.EarlyFinish(r.Context(), userID, reservaID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleCancelReservation atiende POST /reservations/{id}/cancel.
func (h *Handler) handleCancelReservation(w http.ResponseWriter, r *http.Request) {
	reservaID, err := parsePathID(r, "id")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	userID, err := userFromRequest(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var req CancelReservationRequest
	if err := decodeBody(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.CancelReservation(r.Context(), userID, reservaID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleCreateTrackingLink atiende POST /trips/{id}/tracking-links.
func (h *Handler) handleCreateTrackingLink(w http.ResponseWriter, r *http.Request) {
	viajeID, err := parsePathID(r, "id")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	userID, err := userFromRequest(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var req CreateTrackingLinkRequest
	if err := decodeBody(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.CreateTrackingLink(r.Context(), userID, viajeID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out, nil)
}

// handleRevokeTrackingLink atiende DELETE /tracking-links/{id}.
func (h *Handler) handleRevokeTrackingLink(w http.ResponseWriter, r *http.Request) {
	linkID, err := parsePathID(r, "id")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	userID, err := userFromRequest(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.RevokeTrackingLink(r.Context(), userID, linkID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handlePublicTracking atiende GET /tracking/{token} sin exigir autenticacion.
func (h *Handler) handlePublicTracking(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	out, err := h.svc.GetPublicTracking(r.Context(), token)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleRateReservation atiende POST /reservations/{id}/rate.
func (h *Handler) handleRateReservation(w http.ResponseWriter, r *http.Request) {
	reservaID, err := parsePathID(r, "id")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	userID, err := userFromRequest(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var req RateRequest
	if err := decodeBody(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		httpx.WriteError(w, err)
		return
	}
	ctx := WithMockPaymentOutcome(r.Context(), mockPaymentHeader(r))
	out, err := h.svc.RateReservation(ctx, userID, reservaID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out, nil)
}
