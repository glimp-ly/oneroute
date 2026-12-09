package routestrips

import (
	"net/http"
	"strconv"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

// handleListRouteRequests atiende GET /route-requests.
func (h *Handler) handleListRouteRequests(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("No se pudo identificar al usuario autenticado."))
		return
	}

	q, err := parseListRouteRequestsQuery(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := q.Validate(); err != nil {
		httpx.WriteError(w, err)
		return
	}

	out, meta, err := h.svc.ListRouteRequests(r.Context(), userID, q)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out, meta)
}

// handleGetRouteRequest atiende GET /route-requests/{id}.
func (h *Handler) handleGetRouteRequest(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("No se pudo identificar al usuario autenticado."))
		return
	}

	solicitudRutaID, err := uuidFromURL(r, "id", "El identificador de la solicitud de ruta no es valido.")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	out, err := h.svc.GetRouteRequest(r.Context(), userID, solicitudRutaID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleCreateRouteRequest atiende POST /route-requests.
func (h *Handler) handleCreateRouteRequest(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("No se pudo identificar al pasajero autenticado."))
		return
	}

	var req CreateRouteRequestDTO
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		httpx.WriteError(w, err)
		return
	}

	out, err := h.svc.CreateRouteRequest(r.Context(), userID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, out, nil)
}

// handleJoinRouteRequest atiende POST /route-requests/{id}/join.
func (h *Handler) handleJoinRouteRequest(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("No se pudo identificar al pasajero autenticado."))
		return
	}

	solicitudRutaID, err := uuidFromURL(r, "id", "El identificador de la solicitud de ruta no es valido.")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	var req JoinRouteRequestDTO
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		httpx.WriteError(w, err)
		return
	}

	out, err := h.svc.JoinRouteRequest(r.Context(), userID, solicitudRutaID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleLeaveRouteRequest atiende DELETE /route-requests/{id}/leave.
func (h *Handler) handleLeaveRouteRequest(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("No se pudo identificar al pasajero autenticado."))
		return
	}

	solicitudRutaID, err := uuidFromURL(r, "id", "El identificador de la solicitud de ruta no es valido.")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	out, err := h.svc.LeaveRouteRequest(r.Context(), userID, solicitudRutaID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

// handleAcceptRouteRequest atiende POST /route-requests/{id}/accept.
func (h *Handler) handleAcceptRouteRequest(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("No se pudo identificar al conductor autenticado."))
		return
	}

	solicitudRutaID, err := uuidFromURL(r, "id", "El identificador de la solicitud de ruta no es valido.")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	var req AcceptRouteRequestDTO
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := req.Validate(time.Now()); err != nil {
		httpx.WriteError(w, err)
		return
	}

	out, err := h.svc.AcceptRouteRequest(r.Context(), userID, solicitudRutaID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

func parseListRouteRequestsQuery(r *http.Request) (ListRouteRequestsQuery, error) {
	values := r.URL.Query()
	q := ListRouteRequestsQuery{
		Page:  atoiOrZero(values.Get("page")),
		Limit: atoiOrZero(values.Get("limit")),
	}
	details := map[string]string{}

	if rawMine := trimSpace(values.Get("mine")); rawMine != "" {
		mine, err := strconv.ParseBool(rawMine)
		if err != nil {
			details["mine"] = "Debe ser true o false."
		} else {
			q.Mine = mine
		}
	}

	q.OriginLat = parseOptionalFloat(values.Get("origin_lat"), "origin_lat", details)
	q.OriginLng = parseOptionalFloat(values.Get("origin_lng"), "origin_lng", details)
	q.DestLat = parseOptionalFloat(values.Get("dest_lat"), "dest_lat", details)
	q.DestLng = parseOptionalFloat(values.Get("dest_lng"), "dest_lng", details)

	if radiusPtr := parseOptionalFloat(values.Get("radius_km"), "radius_km", details); radiusPtr != nil {
		q.RadiusKm = *radiusPtr
	}

	if len(details) > 0 {
		return q, httpx.Validation("Los parametros de consulta no son validos.", details)
	}
	return q, nil
}

func parseOptionalFloat(raw, field string, details map[string]string) *float64 {
	trimmed := trimSpace(raw)
	if trimmed == "" {
		return nil
	}
	val, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		details[field] = "Debe ser un numero valido."
		return nil
	}
	return &val
}
