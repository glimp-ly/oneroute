package messagingsafetysupport

import (
	"github.com/go-chi/chi/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
)

func RegisterRoutes(r chi.Router, h *Handler, authMw *auth.Middleware) {
	r.Group(func(api chi.Router) {
		api.Use(authMw.RequireAuth)

		// Chats
		api.Get("/chats", h.GetChats)
		api.Get("/chats/{reserva_id}/messages", h.GetChatMessages)
		api.Post("/chats/{reserva_id}/messages", h.SendChatMessage)
		api.Post("/chats/messages/{id}/report", h.ReportChatMessage)

		// Notifications
		api.Get("/notifications", h.GetNotifications)
		api.Patch("/notifications/read", h.MarkNotificationsRead)
		api.Get("/notifications/preferences", h.GetNotificationPreferences)
		api.Put("/notifications/preferences", h.UpdateNotificationPreferences)

		// Safety & Emergencies
		api.Post("/safety/presign-upload", h.PresignUpload)
		api.Post("/sos", h.TriggerSOS)
		api.Post("/incidents", h.CreateIncident)

		// Reports & Defense
		api.Post("/reports", h.CreateReport)
		api.Get("/reports/received", h.GetReceivedReports)
		api.Post("/reports/{id}/defense", h.PresentDefense)
		api.Post("/sanctions/{id}/appeal", h.SubmitAppeal)

		// Support Tickets
		api.Get("/support/tickets", h.GetTickets)
		api.Post("/support/tickets", h.CreateTicket)
		api.Get("/support/tickets/{id}/messages", h.GetTicketMessages)
		api.Post("/support/tickets/{id}/messages", h.AddTicketMessage)

		// Reviewer Dashboard - Reports Queue
		api.With(authMw.RequireRoles("admin", "moderador", "soporte")).Get("/admin/reports", h.AdminListReports)
		api.With(authMw.RequireRoles("admin", "moderador", "soporte")).Get("/admin/reports/{id}/documents", h.AdminGetReportDocuments)
		api.With(authMw.RequireRoles("admin", "moderador", "soporte")).Post("/admin/reports/{id}/review", h.AdminReviewReport)
		api.With(authMw.RequireRoles("admin")).Patch("/admin/reports/{id}/assign", h.AdminAssignReport)

		// Reviewer Dashboard - Support Tickets Queue
		api.With(authMw.RequireRoles("admin", "moderador", "soporte")).Get("/admin/tickets", h.AdminListTickets)
		api.With(authMw.RequireRoles("admin", "moderador", "soporte")).Post("/admin/tickets/{id}/review", h.AdminReviewTicket)
		api.With(authMw.RequireRoles("admin")).Patch("/admin/tickets/{id}/assign", h.AdminAssignTicket)
	})
}
