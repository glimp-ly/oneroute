package routestrips

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

// Handler expone los endpoints HTTP del Modulo 2.
type Handler struct {
	svc *Service
}

// NewHandler construye el handler sobre un servicio ya inicializado.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// handlePreviewRoute atiende POST /routes/preview.
func (h *Handler) handlePreviewRoute(w http.ResponseWriter, r *http.Request) {
	var req PreviewRouteRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}

	if err := req.Validate(); err != nil {
		httpx.WriteError(w, err)
		return
	}

	out, err := h.svc.PreviewRoute(r.Context(), req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleCreateRoute atiende POST /routes.
func (h *Handler) handleCreateRoute(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("No se pudo identificar al conductor autenticado."))
		return
	}

	var req CreateRouteRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}

	if err := req.Validate(); err != nil {
		httpx.WriteError(w, err)
		return
	}

	out, err := h.svc.CreateRoute(r.Context(), userID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, out, nil)
}

// handleListMyRoutes atiende GET /routes/mine.
func (h *Handler) handleListMyRoutes(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("No se pudo identificar al conductor autenticado."))
		return
	}

	query := ListRoutesQuery{
		Page:  atoiOrZero(r.URL.Query().Get("page")),
		Limit: atoiOrZero(r.URL.Query().Get("limit")),
	}

	out, meta, err := h.svc.ListMyRoutes(r.Context(), userID, query)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out, meta)
}

// handleCreateTrip atiende POST /trips.
func (h *Handler) handleCreateTrip(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("No se pudo identificar al conductor autenticado."))
		return
	}

	var req CreateTripRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}

	if err := req.Validate(time.Now()); err != nil {
		httpx.WriteError(w, err)
		return
	}

	out, err := h.svc.CreateTrip(r.Context(), userID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, out, nil)
}

// handleListDriverTrips atiende GET /trips/mine/driver.
func (h *Handler) handleListDriverTrips(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("No se pudo identificar al conductor autenticado."))
		return
	}

	query := ListDriverTripsQuery{
		Estado: r.URL.Query().Get("estado"),
		Page:   atoiOrZero(r.URL.Query().Get("page")),
		Limit:  atoiOrZero(r.URL.Query().Get("limit")),
	}

	out, meta, err := h.svc.ListDriverTrips(r.Context(), userID, query)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out, meta)
}

// handleToggleAccepting atiende PATCH /trips/{id}/accepting.
func (h *Handler) handleToggleAccepting(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("No se pudo identificar al conductor autenticado."))
		return
	}

	viajeID, err := tripIDFromURL(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	var req ToggleAcceptingRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		httpx.WriteError(w, err)
		return
	}

	out, err := h.svc.ToggleAccepting(r.Context(), userID, viajeID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleListRequests atiende GET /trips/{id}/requests.
func (h *Handler) handleListRequests(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("No se pudo identificar al conductor autenticado."))
		return
	}

	viajeID, err := tripIDFromURL(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	out, err := h.svc.ListPendingRequests(r.Context(), userID, viajeID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleCancelTrip atiende POST /trips/{id}/cancel.
func (h *Handler) handleCancelTrip(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("No se pudo identificar al conductor autenticado."))
		return
	}

	viajeID, err := tripIDFromURL(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	var req CancelTripRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		httpx.WriteError(w, err)
		return
	}

	out, err := h.svc.CancelTrip(r.Context(), userID, viajeID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleAcceptRequest atiende POST /requests/{id}/accept.
func (h *Handler) handleAcceptRequest(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("No se pudo identificar al conductor autenticado."))
		return
	}

	solicitudID, err := uuidFromURL(r, "id", "El identificador de la solicitud no es valido.")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	out, err := h.svc.AcceptRequest(r.Context(), userID, solicitudID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleRejectRequest atiende POST /requests/{id}/reject.
func (h *Handler) handleRejectRequest(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("No se pudo identificar al conductor autenticado."))
		return
	}

	solicitudID, err := uuidFromURL(r, "id", "El identificador de la solicitud no es valido.")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	var req RejectRequestRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		httpx.WriteError(w, err)
		return
	}

	out, err := h.svc.RejectRequest(r.Context(), userID, solicitudID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// uuidFromURL extrae y valida un identificador UUID de la ruta.
func uuidFromURL(r *http.Request, param, mensaje string) (uuid.UUID, error) {
	parsed, err := uuid.Parse(chi.URLParam(r, param))
	if err != nil {
		return uuid.Nil, httpx.Validation("Los datos enviados no son validos.", map[string]string{
			param: mensaje,
		})
	}
	return parsed, nil
}

// tripIDFromURL extrae y valida el identificador del viaje de la ruta.
func tripIDFromURL(r *http.Request) (uuid.UUID, error) {
	return uuidFromURL(r, "id", "El identificador del viaje no es valido.")
}

// atoiOrZero convierte un parametro de consulta a entero; 0 activa el valor por defecto.
func atoiOrZero(raw string) int {
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0
	}
	return n
}
