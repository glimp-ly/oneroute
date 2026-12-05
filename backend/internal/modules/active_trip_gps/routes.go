package activegps

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
)

// soloConductor exige JWT vigente y perfil de conductor aprobado.
func soloConductor(mw *auth.Middleware, next http.HandlerFunc) http.HandlerFunc {
	if mw == nil {
		return next
	}
	return mw.RequireAuth(mw.RequireApprovedDriver(next)).ServeHTTP
}

// soloAutenticado exige unicamente JWT vigente.
func soloAutenticado(mw *auth.Middleware, next http.HandlerFunc) http.HandlerFunc {
	if mw == nil {
		return next
	}
	return mw.RequireAuth(next).ServeHTTP
}

// RegisterRoutes monta los 13 endpoints del Modulo 4 bajo /api/v1.
//
// La ruta publica se registra primero para evitar colisiones con otros
// subrouters. Cuando mw es nil (pruebas de router) se montan sin middlewares,
// siguiendo el patron de los demas modulos.
func (h *Handler) RegisterRoutes(r chi.Router, mw *auth.Middleware) {
	r.Get("/tracking/{token}", h.handlePublicTracking)

	r.Post("/trips/{id}/start", soloConductor(mw, h.handleStartTrip))
	r.Post("/trips/{id}/gps", soloConductor(mw, h.handleIngestGPS))
	r.Post("/trips/{id}/complete", soloConductor(mw, h.handleCompleteTrip))
	r.Post("/trips/{id}/tracking-links", soloAutenticado(mw, h.handleCreateTrackingLink))

	r.Post("/reservations/{id}/arrived", soloConductor(mw, h.handleMarkArrived))
	r.Post("/reservations/{id}/extend-wait", soloConductor(mw, h.handleExtendWait))
	r.Post("/reservations/{id}/no-show", soloConductor(mw, h.handleDeclareNoShow))
	r.Post("/reservations/{id}/board", soloConductor(mw, h.handleBoardPassenger))
	r.Post("/reservations/{id}/early-finish", soloAutenticado(mw, h.handleEarlyFinish))
	r.Post("/reservations/{id}/cancel", soloAutenticado(mw, h.handleCancelReservation))
	r.Post("/reservations/{id}/rate", soloAutenticado(mw, h.handleRateReservation))

	r.Delete("/tracking-links/{id}", soloAutenticado(mw, h.handleRevokeTrackingLink))
}
