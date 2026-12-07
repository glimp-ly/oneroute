package messagingsafetysupport

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func writeServiceUnavailable(w http.ResponseWriter, msg string) {
	if msg == "" {
		msg = "Servicio temporalmente no disponible."
	}
	payload, err := json.Marshal(httpx.Envelope{
		Success: false,
		Data:    nil,
		Meta:    nil,
		Error: &httpx.ErrorBody{
			Code:    "SERVICE_UNAVAILABLE",
			Message: msg,
		},
	})
	if err != nil {
		httpx.WriteError(w, httpx.Internal(err))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write(payload)
}

func (h *Handler) PresignUpload(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	var req PresignUploadReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}

	res, err := h.service.PresignUpload(r.Context(), claims.UserID, req)
	if err != nil {
		var appErr *httpx.AppError
		if errors.As(err, &appErr) && appErr.Status == http.StatusServiceUnavailable {
			writeServiceUnavailable(w, appErr.Message)
			return
		}
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, res, nil)
}

func (h *Handler) GetChats(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	chats, err := h.service.GetUserChats(r.Context(), claims.UserID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, chats, nil)
}

func (h *Handler) GetChatMessages(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	reservaIDRaw := chi.URLParam(r, "reserva_id")
	reservaID, err := uuid.Parse(reservaIDRaw)
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("invalid reserva_id"))
		return
	}

	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))

	msgs, err := h.service.GetChatMessages(r.Context(), reservaID, claims.UserID, page, limit)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, msgs, nil)
}

func (h *Handler) SendChatMessage(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	reservaIDRaw := chi.URLParam(r, "reserva_id")
	reservaID, err := uuid.Parse(reservaIDRaw)
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("invalid reserva_id"))
		return
	}

	var req SendChatMessageReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}

	msg, err := h.service.SendChatMessage(r.Context(), reservaID, claims.UserID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, msg, nil)
}

func (h *Handler) ReportChatMessage(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	msgIDRaw := chi.URLParam(r, "id")
	msgID, err := uuid.Parse(msgIDRaw)
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("invalid message id"))
		return
	}

	var req ReportChatMessageReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}

	if err := h.service.ReportChatMessage(r.Context(), msgID, claims.UserID, req); err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "message reported successfully"}, nil)
}

func (h *Handler) GetNotifications(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))

	notifs, err := h.service.GetUserNotifications(r.Context(), claims.UserID, page, limit)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, notifs, nil)
}

func (h *Handler) MarkNotificationsRead(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	var notifID *uuid.UUID
	if r.URL.Query().Has("id") {
		idRaw := strings.TrimSpace(r.URL.Query().Get("id"))
		parsed, err := uuid.Parse(idRaw)
		if err != nil {
			httpx.WriteError(w, httpx.BadRequest("invalid notification id"))
			return
		}
		notifID = &parsed
	}

	if err := h.service.MarkNotificationsRead(r.Context(), claims.UserID, notifID); err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "notifications marked as read"}, nil)
}

func (h *Handler) GetNotificationPreferences(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	prefs, err := h.service.GetNotificationPreferences(r.Context(), claims.UserID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, prefs, nil)
}

func (h *Handler) UpdateNotificationPreferences(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	var req UpdatePreferencesReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}

	pref, err := h.service.UpdateNotificationPreference(r.Context(), claims.UserID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, pref, nil)
}

func (h *Handler) TriggerSOS(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	var req CreateSOSReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}

	sos, err := h.service.TriggerSOS(r.Context(), claims.UserID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, sos, nil)
}

func (h *Handler) CreateIncident(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	var req CreateIncidentReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}

	inc, err := h.service.CreateIncident(r.Context(), claims.UserID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, inc, nil)
}

func (h *Handler) CreateReport(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	var req CreateReportReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}

	rep, err := h.service.CreateReport(r.Context(), claims.UserID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, rep, nil)
}

func (h *Handler) GetReceivedReports(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	reports, err := h.service.GetReceivedReports(r.Context(), claims.UserID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, reports, nil)
}

func (h *Handler) PresentDefense(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	reporteIDRaw := chi.URLParam(r, "id")
	reporteID, err := uuid.Parse(reporteIDRaw)
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("invalid report id"))
		return
	}

	var req PresentDefenseReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}

	if err := h.service.PresentDefense(r.Context(), reporteID, claims.UserID, req); err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "defense submitted successfully"}, nil)
}

func (h *Handler) SubmitAppeal(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	sancionIDRaw := chi.URLParam(r, "id")
	sancionID, err := uuid.Parse(sancionIDRaw)
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("invalid sanction id"))
		return
	}

	var req SubmitAppealReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}

	if err := h.service.SubmitAppeal(r.Context(), sancionID, claims.UserID, req); err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "appeal submitted successfully"}, nil)
}

func (h *Handler) GetTickets(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	tickets, err := h.service.GetUserTickets(r.Context(), claims.UserID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, tickets, nil)
}

func (h *Handler) CreateTicket(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	var req CreateTicketReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}

	ticket, err := h.service.CreateTicket(r.Context(), claims.UserID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, ticket, nil)
}

func (h *Handler) GetTicketMessages(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	ticketIDRaw := chi.URLParam(r, "id")
	ticketID, err := uuid.Parse(ticketIDRaw)
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("invalid ticket id"))
		return
	}

	msgs, err := h.service.GetTicketMessages(r.Context(), ticketID, claims.UserID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, msgs, nil)
}

func (h *Handler) AddTicketMessage(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}

	ticketIDRaw := chi.URLParam(r, "id")
	ticketID, err := uuid.Parse(ticketIDRaw)
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("invalid ticket id"))
		return
	}

	var req AddTicketMessageReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}

	msg, err := h.service.AddTicketMessage(r.Context(), ticketID, claims.UserID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, msg, nil)
}
