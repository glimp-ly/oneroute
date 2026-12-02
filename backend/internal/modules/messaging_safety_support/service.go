package messagingsafetysupport

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/realtime"
)

type Service struct {
	repo         *Repository
	identityPort contracts.IdentityPort
	hub          *realtime.Hub
	pushProvider realtime.PushProvider
	logger       *slog.Logger
}

func NewService(repo *Repository, identityPort contracts.IdentityPort, hub *realtime.Hub, pushProvider realtime.PushProvider, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		repo:         repo,
		identityPort: identityPort,
		hub:          hub,
		pushProvider: pushProvider,
		logger:       logger,
	}
}

// Ensure Service implements contracts.NotificationPort
var _ contracts.NotificationPort = (*Service)(nil)

func (s *Service) Notify(ctx context.Context, cmd contracts.NotifyCmd) error {
	notif, err := s.repo.CreateNotification(ctx, nil, cmd.UserID, cmd.Category, cmd.Title, cmd.Message, cmd.Priority, cmd.Data)
	if err != nil {
		return err
	}

	if s.hub != nil {
		room := fmt.Sprintf("user:%s", cmd.UserID.String())
		s.hub.Publish(room, "notification.new", notif)
	}

	if cmd.SendPush && s.pushProvider != nil {
		_ = s.pushProvider.SendPush(ctx, cmd.UserID, cmd.Title, cmd.Message, cmd.Category, cmd.Data)
	}

	return nil
}

func (s *Service) CreateReservationChat(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) error {
	return s.repo.CreateReservationChat(ctx, tx, reservaID)
}

func (s *Service) CloseReservationChat(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) error {
	return s.repo.CloseReservationChat(ctx, tx, reservaID)
}

func (s *Service) GetUserNotifications(ctx context.Context, userID uuid.UUID, page, limit int) ([]NotificationDTO, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	offset := (page - 1) * limit
	return s.repo.GetUserNotifications(ctx, userID, limit, offset)
}

func (s *Service) MarkNotificationsRead(ctx context.Context, userID uuid.UUID, notificationID *uuid.UUID) error {
	return s.repo.MarkNotificationsRead(ctx, userID, notificationID)
}

func (s *Service) GetNotificationPreferences(ctx context.Context, userID uuid.UUID) ([]NotificationPrefDTO, error) {
	return s.repo.GetNotificationPreferences(ctx, userID)
}

func (s *Service) UpdateNotificationPreference(ctx context.Context, userID uuid.UUID, req UpdatePreferencesReq) (*NotificationPrefDTO, error) {
	return s.repo.UpsertNotificationPreference(ctx, userID, req.Categoria, req.PushHabilitado, req.InAppHabilitado)
}

func (s *Service) GetUserChats(ctx context.Context, userID uuid.UUID) ([]ChatSummaryDTO, error) {
	return s.repo.GetUserChats(ctx, userID)
}

func (s *Service) GetChatMessages(ctx context.Context, reservaID, userID uuid.UUID, page, limit int) ([]ChatMessageDTO, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	offset := (page - 1) * limit
	return s.repo.GetChatMessages(ctx, reservaID, userID, limit, offset)
}

func (s *Service) SendChatMessage(ctx context.Context, reservaID, senderID uuid.UUID, req SendChatMessageReq) (*ChatMessageDTO, error) {
	msg, err := s.repo.InsertChatMessage(ctx, reservaID, senderID, req)
	if err != nil {
		return nil, err
	}

	if s.hub != nil {
		room := fmt.Sprintf("reservation:%s", reservaID.String())
		s.hub.Publish(room, "chat.message_new", msg)
	}

	return msg, nil
}

func (s *Service) ReportChatMessage(ctx context.Context, msgID, reporterID uuid.UUID, req ReportChatMessageReq) error {
	return s.repo.ReportChatMessage(ctx, msgID, reporterID, req.Motivo)
}

func (s *Service) TriggerSOS(ctx context.Context, userID uuid.UUID, req CreateSOSReq) (*SOSAlertDTO, error) {
	sos, err := s.repo.CreateSOSAlert(ctx, userID, req)
	if err != nil {
		return nil, err
	}

	var emergencyContactIDs []uuid.UUID
	if s.identityPort != nil {
		contacts, errContacts := s.identityPort.GetEmergencyContacts(ctx, userID)
		if errContacts == nil {
			for _, c := range contacts {
				emergencyContactIDs = append(emergencyContactIDs, c.ID)
			}
		}
	}

	_ = s.repo.CreateSOSDestinatarios(ctx, sos.ID, emergencyContactIDs)

	if s.hub != nil {
		userRoom := fmt.Sprintf("user:%s", userID.String())
		s.hub.Publish(userRoom, "sos.alert_ack", sos)
		tripRoom := fmt.Sprintf("trip:%s", req.ViajeID.String())
		s.hub.Publish(tripRoom, "sos.alert_triggered", sos)
	}

	return sos, nil
}

func (s *Service) CreateIncident(ctx context.Context, reporterID uuid.UUID, req CreateIncidentReq) (*IncidentDTO, error) {
	return s.repo.CreateIncident(ctx, reporterID, req)
}

func (s *Service) CreateReport(ctx context.Context, reporterID uuid.UUID, req CreateReportReq) (*ReportDTO, error) {
	rep, err := s.repo.CreateReport(ctx, reporterID, req)
	if err != nil {
		return nil, err
	}

	if s.hub != nil {
		room := fmt.Sprintf("user:%s", req.ReportadoID.String())
		s.hub.Publish(room, "report.received", rep)
	}

	return rep, nil
}

func (s *Service) GetReceivedReports(ctx context.Context, userID uuid.UUID) ([]ReportDTO, error) {
	return s.repo.GetReceivedReports(ctx, userID)
}

func (s *Service) PresentDefense(ctx context.Context, reporteID, userID uuid.UUID, req PresentDefenseReq) error {
	return s.repo.CreateDefense(ctx, reporteID, userID, req)
}

func (s *Service) SubmitAppeal(ctx context.Context, sancionID, userID uuid.UUID, req SubmitAppealReq) error {
	return s.repo.CreateSanctionAppeal(ctx, sancionID, userID, req.Motivo)
}

func (s *Service) CreateTicket(ctx context.Context, userID uuid.UUID, req CreateTicketReq) (*TicketDTO, error) {
	return s.repo.CreateTicket(ctx, userID, req)
}

func (s *Service) GetUserTickets(ctx context.Context, userID uuid.UUID) ([]TicketDTO, error) {
	return s.repo.GetUserTickets(ctx, userID)
}

func (s *Service) AddTicketMessage(ctx context.Context, ticketID, autorID uuid.UUID, req AddTicketMessageReq) (*TicketMessageDTO, error) {
	return s.repo.AddTicketMessage(ctx, ticketID, autorID, req)
}

func (s *Service) GetTicketMessages(ctx context.Context, ticketID, userID uuid.UUID) ([]TicketMessageDTO, error) {
	return s.repo.GetTicketMessages(ctx, ticketID, userID)
}
