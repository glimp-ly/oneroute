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
			routes.With(mw.RequireApprovedDriver).Post("/", h.handleCreateRoute)
			routes.With(mw.RequireApprovedDriver).Get("/mine", h.handleListMyRoutes)
		} else {
			routes.Post("/", h.handleCreateRoute)
			routes.Get("/mine", h.handleListMyRoutes)
		}
	})

	r.Route("/trips", func(trips chi.Router) {
		if mw != nil {
			trips.Use(mw.RequireAuth)
			trips.With(mw.RequireApprovedDriver).Post("/", h.handleCreateTrip)
		} else {
			trips.Post("/", h.handleCreateTrip)
		}

		if mw != nil {
			trips.With(mw.RequireApprovedDriver).Get("/mine/driver", h.handleListDriverTrips)
			trips.With(mw.RequireApprovedDriver).Patch("/{id}/accepting", h.handleToggleAccepting)
			trips.With(mw.RequireApprovedDriver).Get("/{id}/requests", h.handleListRequests)
			trips.With(mw.RequireApprovedDriver).Post("/{id}/cancel", h.handleCancelTrip)
		} else {
			trips.Get("/mine/driver", h.handleListDriverTrips)
			trips.Patch("/{id}/accepting", h.handleToggleAccepting)
			trips.Get("/{id}/requests", h.handleListRequests)
			trips.Post("/{id}/cancel", h.handleCancelTrip)
		}

	})

	r.Route("/requests", func(requests chi.Router) {
		if mw != nil {
			requests.Use(mw.RequireAuth)
			requests.With(mw.RequireApprovedDriver).Post("/{id}/accept", h.handleAcceptRequest)
			requests.With(mw.RequireApprovedDriver).Post("/{id}/reject", h.handleRejectRequest)
		} else {
			requests.Post("/{id}/accept", h.handleAcceptRequest)
			requests.Post("/{id}/reject", h.handleRejectRequest)
		}
	})
}
