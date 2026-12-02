package searchbookings

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
)

// RegisterRoutes monta las 10 rutas del Modulo 3 directamente sobre el router
// /api/v1 para coexistir sin colisiones con routes_trips y active_trip_gps.
func (h *Handler) RegisterRoutes(r chi.Router, mw *auth.Middleware) {
	optional := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if mw != nil && req.Header.Get("Authorization") != "" {
				mw.RequireAuth(next).ServeHTTP(w, req)
				return
			}
			next.ServeHTTP(w, req)
		})
	}

	r.With(optional).Get("/trips/search", h.handleSearchTrips)
	r.With(optional).Get("/trips/{id}", h.handleTripDetail)

	if mw != nil {
		r.With(mw.RequireAuth).Post("/trips/{id}/quote", h.handleQuoteTrip)
		r.With(
			mw.RequireAuth,
			mw.RequireVerifiedIdentity,
			mw.CheckActiveRestrictions("pasajero"),
		).Post("/trips/{id}/requests", h.handleCreateRequest)
		r.With(mw.RequireAuth, mw.RequireVerifiedIdentity).Delete("/requests/{id}", h.handleCancelRequest)

		r.With(
			mw.RequireAuth,
			mw.RequireVerifiedIdentity,
			mw.CheckActiveRestrictions("pasajero"),
		).Post("/reservations/{id}/confirm", h.handleConfirmReservation)
		r.With(mw.RequireAuth).Get("/reservations/mine", h.handleListMyBookings)
		r.With(
			mw.RequireAuth,
			mw.RequireVerifiedIdentity,
			mw.CheckActiveRestrictions("pasajero"),
		).Post("/reservations/{id}/modify-pickup", h.handleModifyPickup)
		r.With(
			mw.RequireAuth,
			mw.RequireVerifiedIdentity,
			mw.CheckActiveRestrictions("pasajero"),
		).Post("/reservations/{id}/modify-destination", h.handleModifyDestination)
		r.With(
			mw.RequireAuth,
			mw.RequireVerifiedIdentity,
			mw.CheckActiveRestrictions("pasajero"),
		).Post("/reservations/{id}/modify-seats", h.handleModifySeats)
		return
	}

	r.Post("/trips/{id}/quote", h.handleQuoteTrip)
	r.Post("/trips/{id}/requests", h.handleCreateRequest)
	r.Delete("/requests/{id}", h.handleCancelRequest)
	r.Post("/reservations/{id}/confirm", h.handleConfirmReservation)
	r.Get("/reservations/mine", h.handleListMyBookings)
	r.Post("/reservations/{id}/modify-pickup", h.handleModifyPickup)
	r.Post("/reservations/{id}/modify-destination", h.handleModifyDestination)
	r.Post("/reservations/{id}/modify-seats", h.handleModifySeats)
}
