package authidentity

import (
	"net/http"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/go-chi/chi/v5"
)

func (h *Handler) RegisterRoutes(r chi.Router, m *auth.Middleware) {
	r.Post("/auth/register", jsonAction(h.service.register))
	optional := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" {
				m.RequireAuth(next).ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	r.With(optional).Post("/auth/otp/send", jsonAction(h.service.sendOTP))
	r.With(optional).Post("/auth/otp/verify", jsonAction(h.service.verifyOTP))
	r.Post("/auth/refresh", h.refresh)
	r.Post("/auth/login", h.login)
	r.Post("/auth/google/challenge", readAction(h.service.googleChallenge))
	r.Post("/auth/google", h.googleAuth)
	r.Group(func(r chi.Router) {
		r.Use(m.RequireAuth)
		r.Post("/auth/logout", h.logout)
		r.Post("/me/google/challenge", readAction(h.service.googleChallenge))
		r.Post("/me/google", jsonAction(h.service.googleLink))
		r.Post("/identity/verification", jsonAction(h.service.submitDNI))
		r.Get("/identity/verification", readAction(h.service.dniStatus))
		r.With(m.RequireRoles("admin", "moderador", "soporte")).Get("/admin/summary", h.adminSummary)
		r.With(m.RequireRoles("admin", "moderador", "soporte")).Get("/admin/availability", h.getAvailability)
		r.With(m.RequireRoles("admin", "moderador", "soporte")).Patch("/admin/availability", h.updateAvailability)
		r.With(m.RequireRoles("admin", "moderador", "soporte")).Get("/admin/reviewers", h.listReviewers)
		r.With(m.RequireRoles("admin")).Post("/admin/reviewers", h.createReviewer)
		r.With(m.RequireRoles("admin", "moderador")).Get("/admin/identity/requests", h.listAdminIdentityRequests)
		r.With(m.RequireRoles("admin", "moderador")).Get("/admin/identity/requests/{id}/documents", h.getAdminIdentityRequestDocuments)
		r.With(m.RequireRoles("admin", "moderador")).Post("/admin/identity/{id}/review", jsonAction(h.service.reviewDNI))
		r.With(m.RequireRoles("admin")).Patch("/admin/identity/{id}/assign", h.assignIdentityRequest)
		r.With(h.requireDNIForDriverApply).Post("/driver/apply", jsonAction(h.service.apply))
		r.Get("/driver/status", readAction(h.service.driverStatus))
		r.With(m.RequireRoles("admin", "moderador")).Get("/admin/driver/requests", h.listAdminDriverRequests)
		r.With(m.RequireRoles("admin", "moderador")).Get("/admin/driver/requests/{solicitud_id}/documents", h.getAdminDriverRequestDocuments)
		r.With(m.RequireRoles("admin", "moderador")).Post("/admin/driver/{solicitud_id}/review", jsonAction(h.service.reviewDriver))
		r.With(m.RequireRoles("admin")).Patch("/admin/driver/{solicitud_id}/assign", h.assignDriverRequest)
		r.Get("/me", h.me)
		r.Patch("/me", jsonAction(h.service.patchProfile))
		r.Post("/me/emergency-contacts", jsonAction(h.service.addContact))
		r.Patch("/me/emergency-contacts", jsonAction(h.service.patchContact))
		r.Delete("/me/emergency-contacts", jsonAction(h.service.deleteContact))
		r.Post("/me/device", h.device)
		r.Get("/me/emergency-contacts", h.contacts)
	})
}
