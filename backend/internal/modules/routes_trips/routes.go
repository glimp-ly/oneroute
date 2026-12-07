package routestrips

import (
	"github.com/go-chi/chi/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
)

// RegisterRoutes monta los endpoints del Modulo 2 bajo /api/v1.
//
// Se invoca desde cmd/api/main.go segun el hook dejado por el lider tecnico:
//
//	routesTripsHandler.RegisterRoutes(rest, deps.AuthMiddleware)
func (h *Handler) RegisterRoutes(r chi.Router, mw *auth.Middleware) {
	r.Route("/routes", func(routes chi.Router) {
		if mw != nil {
			routes.Use(mw.RequireAuth)
		}

		// Vista previa: cualquier usuario autenticado puede calcular una ruta.
		routes.Post("/preview", h.handlePreviewRoute)

		// Crear y listar rutas propias exige conductor aprobado.
		if mw != nil {
			routes.With(mw.RequireApprovedDriver, mw.CheckActiveRestrictions("conductor")).Post("/", h.handleCreateRoute)
			routes.With(mw.RequireApprovedDriver).Get("/mine", h.handleListMyRoutes)
		} else {
			routes.Post("/", h.handleCreateRoute)
			routes.Get("/mine", h.handleListMyRoutes)
		}
	})

	// Rutas planas sobre /api/v1 para coexistir con search_bookings y active_trip_gps sin colision de subrouters.
	if mw != nil {
		r.With(mw.RequireAuth, mw.RequireApprovedDriver, mw.CheckActiveRestrictions("conductor")).Post("/trips", h.handleCreateTrip)
		r.With(mw.RequireAuth, mw.RequireApprovedDriver).Get("/trips/mine/driver", h.handleListDriverTrips)
		r.With(mw.RequireAuth, mw.RequireApprovedDriver, mw.CheckActiveRestrictions("conductor")).Patch("/trips/{id}/accepting", h.handleToggleAccepting)
		r.With(mw.RequireAuth, mw.RequireApprovedDriver).Get("/trips/{id}/requests", h.handleListRequests)
		r.With(mw.RequireAuth, mw.RequireApprovedDriver).Post("/trips/{id}/cancel", h.handleCancelTrip)

		r.With(mw.RequireAuth, mw.RequireApprovedDriver, mw.CheckActiveRestrictions("conductor")).Post("/requests/{id}/accept", h.handleAcceptRequest)
		r.With(mw.RequireAuth, mw.RequireApprovedDriver).Post("/requests/{id}/reject", h.handleRejectRequest)
	} else {
		r.Post("/trips", h.handleCreateTrip)
		r.Post("/trips/", h.handleCreateTrip)
		r.Get("/trips/mine/driver", h.handleListDriverTrips)
		r.Patch("/trips/{id}/accepting", h.handleToggleAccepting)
		r.Get("/trips/{id}/requests", h.handleListRequests)
		r.Post("/trips/{id}/cancel", h.handleCancelTrip)

		r.Post("/requests/{id}/accept", h.handleAcceptRequest)
		r.Post("/requests/{id}/reject", h.handleRejectRequest)
	}
}
