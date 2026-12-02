package searchbookings

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

// Handler expone los endpoints HTTP del Modulo 3.
type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) handleSearchTrips(w http.ResponseWriter, r *http.Request) {
	q, err := ParseSearchTripsQuery(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	items, meta, err := h.service.SearchTrips(r.Context(), q)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items, meta)
}

func (h *Handler) handleTripDetail(w http.ResponseWriter, r *http.Request) {
	viajeID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var viewerID *uuid.UUID
	if uid, exists := auth.UserIDFromContext(r.Context()); exists && uid != uuid.Nil {
		viewerID = &uid
	}
	detail, err := h.service.GetTripDetail(r.Context(), viajeID, viewerID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, detail, nil)
}

func (h *Handler) handleQuoteTrip(w http.ResponseWriter, r *http.Request) {
	viajeID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req QuoteRequest
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	resp, err := h.service.QuoteTrip(r.Context(), viajeID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp, nil)
}

func (h *Handler) handleCreateRequest(w http.ResponseWriter, r *http.Request) {
	viajeID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	var req CreateRequestInput
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	resp, err := h.service.CreateRequest(r.Context(), userID, viajeID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, resp, nil)
}

func (h *Handler) handleCancelRequest(w http.ResponseWriter, r *http.Request) {
	targetID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	resp, err := h.service.CancelRequest(r.Context(), userID, targetID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp, nil)
}

func (h *Handler) handleConfirmReservation(w http.ResponseWriter, r *http.Request) {
	reservaID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	resp, err := h.service.ConfirmReservation(r.Context(), userID, reservaID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp, nil)
}

func (h *Handler) handleListMyBookings(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	resp, err := h.service.ListMyBookings(r.Context(), userID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp, nil)
}

func (h *Handler) handleModifyPickup(w http.ResponseWriter, r *http.Request) {
	reservaID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	var req ModifyPointRequest
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	resp, err := h.service.ModifyPickup(r.Context(), userID, reservaID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp, nil)
}

func (h *Handler) handleModifyDestination(w http.ResponseWriter, r *http.Request) {
	reservaID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	var req ModifyPointRequest
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	resp, err := h.service.ModifyDestination(r.Context(), userID, reservaID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp, nil)
}

func (h *Handler) handleModifySeats(w http.ResponseWriter, r *http.Request) {
	reservaID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	var req ModifySeatsRequest
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	resp, err := h.service.ModifySeats(r.Context(), userID, reservaID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp, nil)
}

func parseUUIDParam(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	raw := chi.URLParam(r, name)
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		httpx.WriteError(w, httpx.BadRequest("Identificador invalido en la ruta."))
		return uuid.Nil, false
	}
	return id, true
}

func requireUserID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, ok := auth.UserIDFromContext(r.Context())
	if !ok || id == uuid.Nil {
		httpx.WriteError(w, httpx.Unauthorized("Sesion requerida."))
		return uuid.Nil, false
	}
	return id, true
}
