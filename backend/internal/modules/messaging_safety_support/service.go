package messagingsafetysupport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
	"github.com/glimp-ly/oneroute/backend/internal/shared/realtime"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
)

const (
	safetyPresignUploadTTL   = 10 * time.Minute
	safetyPresignDownloadTTL = 3 * time.Minute
)

var allowedPresignContexts = map[string]struct{}{
	"incidente": {},
	"reporte":   {},
	"descargo":  {},
	"ticket":    {},
	"chat":      {},
}

var criticalNotificationCategories = map[string]struct{}{
	"sos":               {},
	"alerta_sos":        {},
	"seguridad":         {},
	"seguridad_critica": {},
	"emergencia":        {},
	"sancion":           {},
}

type Service struct {
	repo          messagingStore
	identityPort  contracts.IdentityPort
	reviewerQueue contracts.ReviewerQueuePort
	hub           *realtime.Hub
	pushProvider  realtime.PushProvider
	adminNotifier providers.AdminNotifier
	dashboardURL  string
	storage       storage.PresignedStorage
	logger        *slog.Logger
}

func NewService(repo *Repository, identityPort contracts.IdentityPort, hub *realtime.Hub, pushProvider realtime.PushProvider, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	var store messagingStore
	if repo != nil {
		store = repo
	}
	return &Service{
		repo:         store,
		identityPort: identityPort,
		hub:          hub,
		pushProvider: pushProvider,
		logger:       logger,
	}
}

// SetStorage attaches the R2/S3 presigned storage provider to the module service.
func (s *Service) SetStorage(st storage.PresignedStorage) {
	s.storage = st
}

// SetReviewerQueue attaches the reviewer auto-assignment port to the module service and repository.
func (s *Service) SetReviewerQueue(q contracts.ReviewerQueuePort) {
	s.reviewerQueue = q
	if r, ok := s.repo.(*Repository); ok && r != nil {
		r.SetReviewerQueue(q)
	}
}

// SetAdminNotifier attaches the operational admin email notifier for new reports.
func (s *Service) SetAdminNotifier(n providers.AdminNotifier) {
	s.adminNotifier = n
}

// SetDashboardURL configures the base internal dashboard URL used in report alert deep links.
func (s *Service) SetDashboardURL(raw string) {
	s.dashboardURL = strings.TrimRight(strings.TrimSpace(raw), "/")
}

// Ensure Service implements contracts.NotificationPort
var _ contracts.NotificationPort = (*Service)(nil)

func (s *Service) requireRepo() error {
	if s.repo == nil {
		return httpx.Internal(errors.New("messaging_safety_support: repository not configured"))
	}
	return nil
}

func isCriticalNotification(category, priority string) bool {
	if strings.EqualFold(strings.TrimSpace(priority), "critica") {
		return true
	}
	_, ok := criticalNotificationCategories[strings.ToLower(strings.TrimSpace(category))]
	return ok
}

func isRemoteURL(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func (s *Service) presignDownloadKey(ctx context.Context, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || s.storage == nil || isRemoteURL(trimmed) {
		return raw
	}
	filename := path.Base(trimmed)
	signed, err := s.storage.GeneratePresignedDownloadURL(ctx, trimmed, filename, safetyPresignDownloadTTL)
	if err != nil {
		s.logger.Warn("messaging_safety_support: failed to presign private download url",
			slog.String("key", trimmed),
			slog.String("error", err.Error()),
		)
		return raw
	}
	return signed
}

func (s *Service) PresignUpload(ctx context.Context, userID uuid.UUID, req PresignUploadReq) (*storage.PresignedUploadResult, error) {
	contexto := strings.ToLower(strings.TrimSpace(req.Contexto))
	if _, ok := allowedPresignContexts[contexto]; !ok {
		return nil, httpx.BadRequest("Contexto de carga invalido. Valores permitidos: incidente, reporte, descargo, ticket, chat.")
	}
	if s.storage == nil {
		return nil, &httpx.AppError{
			Status:  http.StatusServiceUnavailable,
			Code:    "SERVICE_UNAVAILABLE",
			Message: "El servicio de almacenamiento no esta disponible.",
		}
	}

	result, err := s.storage.GeneratePresignedUploadURL(ctx, storage.PresignedUploadRequest{
		Target:        storage.BucketTargetPrivate,
		Prefix:        "safety/" + contexto + "/" + userID.String(),
		ContentType:   req.MimeType,
		ContentLength: req.ContentLength,
		TTL:           safetyPresignUploadTTL,
	})
	if err != nil {
		switch {
		case errors.Is(err, storage.ErrUnsupportedContentType):
			return nil, httpx.BadRequest("Tipo MIME no permitido para carga privada.")
		case errors.Is(err, storage.ErrInvalidContentLength):
			return nil, httpx.BadRequest("El tamano del archivo debe ser mayor a cero.")
		case errors.Is(err, storage.ErrFileTooLarge):
			return nil, httpx.BadRequest("El archivo excede el tamano maximo permitido.")
		case errors.Is(err, storage.ErrInvalidTTL):
			return nil, httpx.BadRequest("Tiempo de expiracion invalido.")
		default:
			return nil, httpx.Internal(err)
		}
	}

	return result, nil
}

// HandleWSMessage processes incoming chat.send frames from the shared realtime Hub.
// Its signature matches realtime.ClientMessageHandler directly.
func (s *Service) HandleWSMessage(ctx context.Context, userID uuid.UUID, msg realtime.ClientMessage) {
	if err := s.handleWSMessage(ctx, userID, msg); err != nil {
		s.logger.Warn("messaging_safety_support: failed to handle websocket chat.send",
			slog.String("user_id", userID.String()),
			slog.String("reserva_id", msg.ReservaID),
			slog.String("error", err.Error()),
		)
	}
}

func (s *Service) handleWSMessage(ctx context.Context, userID uuid.UUID, msg realtime.ClientMessage) error {
	if msg.Type != "chat.send" {
		return nil
	}

	reservaID, err := uuid.Parse(strings.TrimSpace(msg.ReservaID))
	if err != nil || reservaID == uuid.Nil {
		return httpx.BadRequest("reserva_id invalido en chat.send.")
	}

	var clientEventID *uuid.UUID
	if rawEventID := strings.TrimSpace(msg.ClientEventID); rawEventID != "" {
		parsed, errParse := uuid.Parse(rawEventID)
		if errParse != nil || parsed == uuid.Nil {
			return httpx.BadRequest("client_event_id invalido en chat.send.")
		}
		clientEventID = &parsed
	}

	tipo := strings.ToLower(strings.TrimSpace(msg.MsgType))
	if tipo == "" {
		tipo = "texto"
	}

	req := SendChatMessageReq{
		ClientEventID: clientEventID,
		Tipo:          tipo,
	}

	trimmedContent := strings.TrimSpace(msg.Content)
	switch tipo {
	case "texto":
		if trimmedContent == "" {
			return httpx.BadRequest("El contenido del mensaje de texto es obligatorio.")
		}
		req.Contenido = &trimmedContent
	case "imagen", "archivo":
		if trimmedContent == "" {
			return httpx.BadRequest("La referencia del archivo es obligatoria.")
		}
		req.Archivo = &trimmedContent
	case "ubicacion":
		lat := msg.Lat
		lng := msg.Lng
		req.Lat = &lat
		req.Lng = &lng
		if trimmedContent != "" {
			req.Contenido = &trimmedContent
		}
	default:
		return httpx.BadRequest("Tipo de mensaje no soportado.")
	}

	_, err = s.SendChatMessage(ctx, reservaID, userID, req)
	return err
}

func (s *Service) Notify(ctx context.Context, cmd contracts.NotifyCmd) error {
	if err := s.requireRepo(); err != nil {
		return err
	}

	pref, prefErr := s.repo.GetNotificationEffectivePreference(ctx, cmd.UserID, cmd.Category)
	if prefErr != nil {
		s.logger.Warn("messaging_safety_support: failed to load notification preference, defaulting to enabled",
			slog.String("user_id", cmd.UserID.String()),
			slog.String("category", cmd.Category),
			slog.String("error", prefErr.Error()),
		)
		pref = notificationPrefState{
			IsCritical:   false,
			PushEnabled:  true,
			InAppEnabled: true,
		}
	}

	isCritical := pref.IsCritical || isCriticalNotification(cmd.Category, cmd.Priority)
	inAppEnabled := pref.InAppEnabled || isCritical
	pushEnabled := pref.PushEnabled || isCritical

	pushData := cmd.Data
	if inAppEnabled {
		notif, err := s.repo.CreateNotification(ctx, nil, cmd.UserID, cmd.Category, cmd.Title, cmd.Message, cmd.Priority, cmd.Data)
		if err != nil {
			return err
		}

		if _, typed := cmd.Data["notification_type"]; typed && notif != nil {
			pushData = make(map[string]any, len(cmd.Data)+1)
			for key, value := range cmd.Data {
				pushData[key] = value
			}
			pushData["event_id"] = notif.ID.String()
		}
		if s.hub != nil {
			s.hub.Publish(realtime.UserRoom(cmd.UserID), "notification.new", notif)
		}
	}

	if cmd.SendPush && s.pushProvider != nil && pushEnabled {
		if err := s.pushProvider.SendPush(ctx, cmd.UserID, cmd.Title, cmd.Message, cmd.Category, pushData); err != nil {
			s.logger.Warn("no se pudo entregar el aviso al dispositivo", "categoria", cmd.Category)
		}
	}

	return nil
}

func (s *Service) CreateReservationChat(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) error {
	if err := s.requireRepo(); err != nil {
		return err
	}
	return s.repo.CreateReservationChat(ctx, tx, reservaID)
}

func (s *Service) CloseReservationChat(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) error {
	if err := s.requireRepo(); err != nil {
		return err
	}
	return s.repo.CloseReservationChat(ctx, tx, reservaID)
}

func (s *Service) GetUserNotifications(ctx context.Context, userID uuid.UUID, page, limit int) ([]NotificationDTO, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	offset := (page - 1) * limit
	list, err := s.repo.GetUserNotifications(ctx, userID, limit, offset)
	if err != nil {
		return nil, err
	}
	if list == nil {
		return make([]NotificationDTO, 0), nil
	}
	return list, nil
}

func (s *Service) MarkNotificationsRead(ctx context.Context, userID uuid.UUID, notificationID *uuid.UUID) error {
	if err := s.requireRepo(); err != nil {
		return err
	}
	return s.repo.MarkNotificationsRead(ctx, userID, notificationID)
}

func (s *Service) GetNotificationPreferences(ctx context.Context, userID uuid.UUID) ([]NotificationPrefDTO, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	list, err := s.repo.GetNotificationPreferences(ctx, userID)
	if err != nil {
		return nil, err
	}
	if list == nil {
		return make([]NotificationPrefDTO, 0), nil
	}
	return list, nil
}

func (s *Service) UpdateNotificationPreference(ctx context.Context, userID uuid.UUID, req UpdatePreferencesReq) (*NotificationPrefDTO, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	categoria := strings.TrimSpace(req.Categoria)
	if categoria == "" {
		return nil, httpx.BadRequest("La categoria de notificacion es obligatoria.")
	}
	return s.repo.UpsertNotificationPreference(ctx, userID, categoria, req.PushHabilitado, req.InAppHabilitado)
}

func (s *Service) GetUserChats(ctx context.Context, userID uuid.UUID) ([]ChatSummaryDTO, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	list, err := s.repo.GetUserChats(ctx, userID)
	if err != nil {
		return nil, err
	}
	if list == nil {
		return make([]ChatSummaryDTO, 0), nil
	}
	return list, nil
}

func (s *Service) GetChatMessages(ctx context.Context, reservaID, userID uuid.UUID, page, limit int) ([]ChatMessageDTO, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	offset := (page - 1) * limit
	msgs, err := s.repo.GetChatMessages(ctx, reservaID, userID, limit, offset)
	if err != nil {
		return nil, err
	}
	if msgs == nil {
		return make([]ChatMessageDTO, 0), nil
	}
	if s.storage != nil {
		for i := range msgs {
			if msgs[i].Archivo != nil && strings.TrimSpace(*msgs[i].Archivo) != "" {
				signed := s.presignDownloadKey(ctx, *msgs[i].Archivo)
				msgs[i].Archivo = &signed
			}
		}
	}
	return msgs, nil
}

func (s *Service) SendChatMessage(ctx context.Context, reservaID, senderID uuid.UUID, req SendChatMessageReq) (*ChatMessageDTO, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}

	req.Tipo = strings.ToLower(strings.TrimSpace(req.Tipo))
	if req.Tipo == "" {
		req.Tipo = "texto"
	}

	switch req.Tipo {
	case "texto":
		if req.Contenido == nil || strings.TrimSpace(*req.Contenido) == "" {
			return nil, httpx.BadRequest("El contenido es obligatorio para mensajes de texto.")
		}
	case "imagen", "archivo":
		if req.Archivo == nil || strings.TrimSpace(*req.Archivo) == "" {
			return nil, httpx.BadRequest("El archivo es obligatorio para mensajes de tipo imagen o archivo.")
		}
	case "ubicacion":
		if req.Lat == nil || req.Lng == nil {
			return nil, httpx.BadRequest("Las coordenadas lat y lng son obligatorias para mensajes de ubicacion.")
		}
	default:
		return nil, httpx.BadRequest("Tipo de mensaje invalido. Valores permitidos: texto, imagen, ubicacion, archivo.")
	}

	msg, err := s.repo.InsertChatMessage(ctx, reservaID, senderID, req)
	if err != nil {
		return nil, err
	}

	if s.storage != nil && msg.Archivo != nil && strings.TrimSpace(*msg.Archivo) != "" {
		signed := s.presignDownloadKey(ctx, *msg.Archivo)
		msg.Archivo = &signed
	}

	if s.hub != nil {
		s.hub.Publish(realtime.ReservationRoom(reservaID), "chat.message_new", msg)
	}

	return msg, nil
}

func (s *Service) ReportChatMessage(ctx context.Context, msgID, reporterID uuid.UUID, req ReportChatMessageReq) error {
	if err := s.requireRepo(); err != nil {
		return err
	}
	motivo := strings.TrimSpace(req.Motivo)
	if motivo == "" {
		return httpx.BadRequest("El motivo del reporte es obligatorio.")
	}
	return s.repo.ReportChatMessage(ctx, msgID, reporterID, motivo)
}

func (s *Service) TriggerSOS(ctx context.Context, userID uuid.UUID, req CreateSOSReq) (*SOSAlertDTO, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	if req.ViajeID == uuid.Nil {
		return nil, httpx.BadRequest("viaje_id es obligatorio.")
	}

	emergencyContactIDs := make([]uuid.UUID, 0)
	if s.identityPort != nil {
		contacts, errContacts := s.identityPort.GetEmergencyContacts(ctx, userID)
		if errContacts != nil {
			s.logger.Warn("messaging_safety_support: failed to load emergency contacts for SOS",
				slog.String("user_id", userID.String()),
				slog.String("error", errContacts.Error()),
			)
		} else {
			for _, c := range contacts {
				emergencyContactIDs = append(emergencyContactIDs, c.ID)
			}
		}
	}

	sos, _, err := s.repo.CreateSOSAlert(ctx, userID, req, emergencyContactIDs)
	if err != nil {
		return nil, err
	}

	if s.hub != nil {
		s.hub.Publish(realtime.UserRoom(userID), "sos.alert_ack", sos)
		s.hub.Publish(realtime.TripRoom(req.ViajeID), "sos.alert_triggered", sos)
	}

	return sos, nil
}

func (s *Service) CreateIncident(ctx context.Context, reporterID uuid.UUID, req CreateIncidentReq) (*IncidentDTO, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	if req.ViajeID == uuid.Nil {
		return nil, httpx.BadRequest("viaje_id es obligatorio.")
	}
	req.Descripcion = strings.TrimSpace(req.Descripcion)
	if req.Descripcion == "" {
		return nil, httpx.BadRequest("La descripcion del incidente es obligatoria.")
	}
	return s.repo.CreateIncident(ctx, reporterID, req)
}

func (s *Service) CreateReport(ctx context.Context, reporterID uuid.UUID, req CreateReportReq) (*ReportDTO, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	req.CategoriaNombre = strings.TrimSpace(req.CategoriaNombre)
	if req.ViajeID == uuid.Nil || req.ReservaID == uuid.Nil || req.ReportadoID == uuid.Nil || (req.CategoriaPrincipalID == uuid.Nil && req.CategoriaNombre == "") {
		return nil, httpx.BadRequest("viaje_id, reserva_id, reportado_id y categoria_principal_id (o categoria_nombre) son obligatorios.")
	}
	if req.ReportadoID == reporterID {
		return nil, httpx.BadRequest("No puedes reportarte a ti mismo.")
	}
	req.Descripcion = strings.TrimSpace(req.Descripcion)
	if req.Descripcion == "" {
		return nil, httpx.BadRequest("La descripcion del reporte es obligatoria.")
	}

	rep, err := s.repo.CreateReport(ctx, reporterID, req)
	if err != nil {
		return nil, err
	}

	if s.hub != nil {
		s.hub.Publish(realtime.UserRoom(req.ReportadoID), "report.received", rep)
	}
	s.notifyReportAdminAsync(rep, req)

	return rep, nil
}

func truncateTextUTF8(s string, maxBytes int) string {
	trimmed := strings.TrimSpace(s)
	if maxBytes <= 0 || len(trimmed) <= maxBytes {
		return trimmed
	}
	limit := maxBytes
	if limit > 3 {
		limit -= 3
	}
	for limit > 0 && !utf8.RuneStart(trimmed[limit]) {
		limit--
	}
	return strings.TrimSpace(trimmed[:limit]) + "..."
}

func formatReportShortRef(id uuid.UUID) string {
	return fmt.Sprintf("#REC-%X", id[:4])
}

func buildDashboardTabURL(baseURL, tab string, itemID uuid.UUID, unassigned bool) string {
	clean := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if clean == "" || itemID == uuid.Nil {
		return ""
	}
	u := fmt.Sprintf("%s/?tab=%s&id=%s", clean, tab, itemID.String())
	if unassigned {
		u += "&scope=unassigned"
	}
	return u
}

func buildReportDashboardURL(baseURL string, reportID uuid.UUID, unassigned bool) string {
	return buildDashboardTabURL(baseURL, "reports", reportID, unassigned)
}

func buildTicketDashboardURL(baseURL string, ticketID uuid.UUID, unassigned bool) string {
	return buildDashboardTabURL(baseURL, "tickets", ticketID, unassigned)
}

func formatUserSummaryName(summary *contracts.UserSummary) string {
	if summary == nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimSpace(summary.Nombres) + " " + strings.TrimSpace(summary.Apellidos))
}

func reviewerContactsToAdminRecipients(contacts []contracts.ReviewerContact) []providers.AdminRecipient {
	if len(contacts) == 0 {
		return nil
	}
	out := make([]providers.AdminRecipient, 0, len(contacts))
	for _, c := range contacts {
		email := strings.TrimSpace(c.Email)
		if email == "" {
			continue
		}
		out = append(out, providers.AdminRecipient{
			Name:  strings.TrimSpace(c.Name),
			Email: email,
		})
	}
	return out
}

type reportAlertInput struct {
	ReportID       uuid.UUID
	ViajeID        uuid.UUID
	ReservaID      uuid.UUID
	ReportanteID   uuid.UUID
	ReportadoID    uuid.UUID
	Estado         string
	Category       string
	Descripcion    string
	OccurredAt     time.Time
	ReviewerID     *uuid.UUID
	ExcludeUserIDs []uuid.UUID
	Unassigned     bool
	EventType      string
	SubjectPrefix  string
	TitlePrefix    string
	AssignmentText string
}

func (s *Service) dispatchReportAlertAsync(in reportAlertInput) {
	if s == nil || s.adminNotifier == nil || in.ReportID == uuid.Nil {
		return
	}
	notifier := s.adminNotifier
	identityPort := s.identityPort
	reviewerQueue := s.reviewerQueue
	dashboardURL := s.dashboardURL
	logger := s.logger
	if logger == nil {
		logger = slog.Default()
	}

	var reviewerIDCopy *uuid.UUID
	if in.ReviewerID != nil {
		id := *in.ReviewerID
		reviewerIDCopy = &id
	}
	excludeCopy := append([]uuid.UUID(nil), in.ExcludeUserIDs...)

	go func() {
		notifyCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		shortRef := formatReportShortRef(in.ReportID)
		reporterName := in.ReportanteID.String()
		reporterAccount := in.ReportanteID.String()
		reportedName := in.ReportadoID.String()

		if identityPort != nil {
			if summary, err := identityPort.GetUserSummary(notifyCtx, in.ReportanteID); err != nil {
				logger.Warn("messaging_safety_support: failed to resolve reporter summary for admin notification",
					slog.String("reporte_id", in.ReportID.String()),
					slog.String("reportante_id", in.ReportanteID.String()),
					slog.String("error", err.Error()),
				)
			} else if summary != nil {
				if name := formatUserSummaryName(summary); name != "" {
					reporterName = name
				}
				if email := strings.TrimSpace(summary.Correo); email != "" {
					reporterAccount = email
				}
			}

			if summary, err := identityPort.GetUserSummary(notifyCtx, in.ReportadoID); err != nil {
				logger.Warn("messaging_safety_support: failed to resolve reported user summary for admin notification",
					slog.String("reporte_id", in.ReportID.String()),
					slog.String("reportado_id", in.ReportadoID.String()),
					slog.String("error", err.Error()),
				)
			} else if summary != nil {
				if name := formatUserSummaryName(summary); name != "" {
					reportedName = name
				}
			}
		}

		var recipients []providers.AdminRecipient
		if reviewerQueue != nil {
			contacts, err := reviewerQueue.ResolveNotificationRecipients(notifyCtx, reviewerIDCopy, supportStaffRoles, excludeCopy)
			if err != nil {
				logger.Warn("messaging_safety_support: failed to resolve worker recipients for report notification",
					slog.String("reporte_id", in.ReportID.String()),
					slog.String("error", err.Error()),
				)
			} else {
				recipients = reviewerContactsToAdminRecipients(contacts)
			}
		}

		category := strings.TrimSpace(in.Category)
		subject := fmt.Sprintf("%s %s", in.SubjectPrefix, shortRef)
		if category != "" {
			subject = fmt.Sprintf("%s %s: %s", in.SubjectPrefix, shortRef, category)
		}
		descPreview := truncateTextUTF8(in.Descripcion, 240)

		msg := providers.AdminNotification{
			Recipients:  recipients,
			EventType:   in.EventType,
			Subject:     subject,
			Title:       fmt.Sprintf("%s %s", in.TitlePrefix, shortRef),
			Summary:     descPreview,
			ReferenceID: shortRef,
			OccurredAt:  in.OccurredAt,
			ActionURL:   buildReportDashboardURL(dashboardURL, in.ReportID, in.Unassigned),
			ActionLabel: "Atender reclamo en el panel",
			Details: []providers.AdminNotificationField{
				{Label: "Reclamo", Value: fmt.Sprintf("%s (%s)", shortRef, in.ReportID.String())},
				{Label: "Estado", Value: in.Estado},
				{Label: "Asignacion", Value: in.AssignmentText},
				{Label: "Categoria / Motivo", Value: category},
				{Label: "Reportante", Value: reporterName},
				{Label: "Cuenta reportante", Value: reporterAccount},
				{Label: "Reportado", Value: reportedName},
				{Label: "Viaje ID", Value: in.ViajeID.String()},
				{Label: "Reserva ID", Value: in.ReservaID.String()},
				{Label: "Descripcion", Value: descPreview},
			},
		}

		if err := notifier.NotifyAdmin(notifyCtx, msg); err != nil {
			if errors.Is(err, providers.ErrNoAdminRecipients) {
				logger.Warn("messaging_safety_support: no worker or fallback recipients available for report notification",
					slog.String("reporte_id", in.ReportID.String()),
					slog.String("reference_id", shortRef),
				)
				return
			}
			logger.Warn("messaging_safety_support: failed to send admin notification for report",
				slog.String("reporte_id", in.ReportID.String()),
				slog.String("reference_id", shortRef),
				slog.String("error", err.Error()),
			)
		}
	}()
}

func (s *Service) notifyReportAdminAsync(rep *ReportDTO, req CreateReportReq) {
	if s.adminNotifier == nil || rep == nil {
		return
	}

	category := strings.TrimSpace(rep.CategoriaNombre)
	if category == "" {
		category = strings.TrimSpace(req.CategoriaNombre)
	}
	if category == "" && rep.CategoriaPrincipalID != uuid.Nil {
		category = rep.CategoriaPrincipalID.String()
	}

	assignmentLabel := "Sin asignar - en cola"
	if rep.ResponsableID != nil {
		assignmentLabel = "Asignado a trabajador"
	}

	s.dispatchReportAlertAsync(reportAlertInput{
		ReportID:       rep.ID,
		ViajeID:        rep.ViajeID,
		ReservaID:      rep.ReservaID,
		ReportanteID:   rep.ReportanteID,
		ReportadoID:    rep.ReportadoID,
		Estado:         rep.Estado,
		Category:       category,
		Descripcion:    rep.Descripcion,
		OccurredAt:     rep.CreatedAt,
		ReviewerID:     rep.ResponsableID,
		ExcludeUserIDs: []uuid.UUID{rep.ReportanteID, rep.ReportadoID},
		Unassigned:     rep.ResponsableID == nil,
		EventType:      "reporte_incidente",
		SubjectPrefix:  "Nuevo reclamo",
		TitlePrefix:    "Nuevo reclamo",
		AssignmentText: assignmentLabel,
	})
}

func (s *Service) GetReceivedReports(ctx context.Context, userID uuid.UUID) ([]ReceivedReportDTO, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	reports, err := s.repo.GetReceivedReports(ctx, userID)
	if err != nil {
		return nil, err
	}
	if reports == nil {
		return make([]ReceivedReportDTO, 0), nil
	}
	for i := range reports {
		if reports[i].Evidencias == nil {
			reports[i].Evidencias = make([]string, 0)
		}
		if s.storage != nil {
			for j, key := range reports[i].Evidencias {
				reports[i].Evidencias[j] = s.presignDownloadKey(ctx, key)
			}
		}
	}
	return reports, nil
}

func (s *Service) PresentDefense(ctx context.Context, reporteID, userID uuid.UUID, req PresentDefenseReq) error {
	if err := s.requireRepo(); err != nil {
		return err
	}
	req.Mensaje = strings.TrimSpace(req.Mensaje)
	if req.Mensaje == "" {
		return httpx.BadRequest("El mensaje del descargo es obligatorio.")
	}
	return s.repo.CreateDefense(ctx, reporteID, userID, req)
}

func (s *Service) SubmitAppeal(ctx context.Context, sancionID, userID uuid.UUID, req SubmitAppealReq) error {
	if err := s.requireRepo(); err != nil {
		return err
	}
	motivo := strings.TrimSpace(req.Motivo)
	if motivo == "" {
		return httpx.BadRequest("El motivo de apelacion es obligatorio.")
	}
	return s.repo.CreateSanctionAppeal(ctx, sancionID, userID, motivo)
}

func (s *Service) CreateTicket(ctx context.Context, userID uuid.UUID, req CreateTicketReq) (*TicketDTO, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	req.Categoria = strings.TrimSpace(req.Categoria)
	req.Asunto = strings.TrimSpace(req.Asunto)
	req.Descripcion = strings.TrimSpace(req.Descripcion)
	if req.Categoria == "" || req.Asunto == "" || req.Descripcion == "" {
		return nil, httpx.BadRequest("categoria, asunto y descripcion son obligatorios.")
	}
	t, err := s.repo.CreateTicket(ctx, userID, req)
	if err != nil {
		return nil, err
	}
	s.notifyTicketAdminAsync(t)
	return t, nil
}

type ticketAlertInput struct {
	TicketID       uuid.UUID
	Codigo         string
	UsuarioID      uuid.UUID
	Categoria      string
	Asunto         string
	Descripcion    string
	Prioridad      string
	Estado         string
	OccurredAt     time.Time
	AssigneeID     *uuid.UUID
	ExcludeUserIDs []uuid.UUID
	Unassigned     bool
	EventType      string
	SubjectPrefix  string
	TitlePrefix    string
	AssignmentText string
}

func (s *Service) dispatchTicketAlertAsync(in ticketAlertInput) {
	if s == nil || s.adminNotifier == nil || in.TicketID == uuid.Nil {
		return
	}
	notifier := s.adminNotifier
	identityPort := s.identityPort
	reviewerQueue := s.reviewerQueue
	dashboardURL := s.dashboardURL
	logger := s.logger
	if logger == nil {
		logger = slog.Default()
	}

	var assigneeIDCopy *uuid.UUID
	if in.AssigneeID != nil {
		id := *in.AssigneeID
		assigneeIDCopy = &id
	}
	excludeCopy := append([]uuid.UUID(nil), in.ExcludeUserIDs...)

	go func() {
		notifyCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		shortRef := "#TKT-" + strings.TrimSpace(in.Codigo)
		requesterName := in.UsuarioID.String()
		requesterAccount := in.UsuarioID.String()

		if identityPort != nil {
			if summary, err := identityPort.GetUserSummary(notifyCtx, in.UsuarioID); err != nil {
				logger.Warn("messaging_safety_support: failed to resolve ticket requester summary for admin notification",
					slog.String("ticket_id", in.TicketID.String()),
					slog.String("usuario_id", in.UsuarioID.String()),
					slog.String("error", err.Error()),
				)
			} else if summary != nil {
				if name := formatUserSummaryName(summary); name != "" {
					requesterName = name
				}
				if email := strings.TrimSpace(summary.Correo); email != "" {
					requesterAccount = email
				}
			}
		}

		var recipients []providers.AdminRecipient
		if reviewerQueue != nil {
			contacts, err := reviewerQueue.ResolveNotificationRecipients(notifyCtx, assigneeIDCopy, supportStaffRoles, excludeCopy)
			if err != nil {
				logger.Warn("messaging_safety_support: failed to resolve worker recipients for ticket notification",
					slog.String("ticket_id", in.TicketID.String()),
					slog.String("error", err.Error()),
				)
			} else {
				recipients = reviewerContactsToAdminRecipients(contacts)
			}
		}

		descPreview := truncateTextUTF8(in.Descripcion, 240)
		occurredAt := in.OccurredAt
		if occurredAt.IsZero() {
			occurredAt = time.Now().UTC()
		}

		msg := providers.AdminNotification{
			Recipients:  recipients,
			EventType:   in.EventType,
			Subject:     fmt.Sprintf("%s %s: %s", in.SubjectPrefix, shortRef, in.Asunto),
			Title:       fmt.Sprintf("%s %s", in.TitlePrefix, shortRef),
			Summary:     descPreview,
			ReferenceID: shortRef,
			OccurredAt:  occurredAt,
			ActionURL:   buildTicketDashboardURL(dashboardURL, in.TicketID, in.Unassigned),
			ActionLabel: "Atender ticket en el panel",
			Details: []providers.AdminNotificationField{
				{Label: "Ticket", Value: shortRef},
				{Label: "Estado", Value: in.Estado},
				{Label: "Asignacion", Value: in.AssignmentText},
				{Label: "Categoria", Value: in.Categoria},
				{Label: "Prioridad", Value: in.Prioridad},
				{Label: "Solicitante", Value: requesterName},
				{Label: "Cuenta solicitante", Value: requesterAccount},
				{Label: "Asunto", Value: in.Asunto},
				{Label: "Descripcion", Value: descPreview},
			},
		}

		if err := notifier.NotifyAdmin(notifyCtx, msg); err != nil {
			if errors.Is(err, providers.ErrNoAdminRecipients) {
				logger.Warn("messaging_safety_support: no worker or fallback recipients available for ticket notification",
					slog.String("ticket_id", in.TicketID.String()),
					slog.String("reference_id", shortRef),
				)
				return
			}
			logger.Warn("messaging_safety_support: failed to send admin notification for ticket",
				slog.String("ticket_id", in.TicketID.String()),
				slog.String("reference_id", shortRef),
				slog.String("error", err.Error()),
			)
		}
	}()
}

func (s *Service) notifyTicketAdminAsync(t *TicketDTO) {
	if s == nil || s.adminNotifier == nil || t == nil {
		return
	}
	assignmentText := "Sin asignar - en cola"
	if t.AsignadoA != nil {
		assignmentText = "Asignado a trabajador"
	}
	s.dispatchTicketAlertAsync(ticketAlertInput{
		TicketID:       t.ID,
		Codigo:         t.Codigo,
		UsuarioID:      t.UsuarioID,
		Categoria:      t.Categoria,
		Asunto:         t.Asunto,
		Descripcion:    t.Descripcion,
		Prioridad:      t.Prioridad,
		Estado:         t.Estado,
		OccurredAt:     t.CreatedAt,
		AssigneeID:     t.AsignadoA,
		ExcludeUserIDs: []uuid.UUID{t.UsuarioID},
		Unassigned:     t.AsignadoA == nil,
		EventType:      "ticket_soporte",
		SubjectPrefix:  "Nuevo ticket de soporte",
		TitlePrefix:    "Nuevo ticket de soporte",
		AssignmentText: assignmentText,
	})
}

func (s *Service) notifyTicketAssignedAsync(summary assignedTicketSummary, assigneeID uuid.UUID) {
	if s == nil || s.adminNotifier == nil || summary.ID == uuid.Nil || assigneeID == uuid.Nil {
		return
	}
	s.dispatchTicketAlertAsync(ticketAlertInput{
		TicketID:       summary.ID,
		Codigo:         summary.Codigo,
		UsuarioID:      summary.UsuarioID,
		Categoria:      summary.Categoria,
		Asunto:         summary.Asunto,
		Descripcion:    summary.Descripcion,
		Prioridad:      summary.Prioridad,
		Estado:         summary.Estado,
		OccurredAt:     summary.CreatedAt,
		AssigneeID:     &assigneeID,
		ExcludeUserIDs: nil,
		Unassigned:     false,
		EventType:      "ticket_asignado",
		SubjectPrefix:  "Ticket asignado",
		TitlePrefix:    "Ticket asignado",
		AssignmentText: "Asignado a trabajador",
	})
}

func (s *Service) GetUserTickets(ctx context.Context, userID uuid.UUID) ([]TicketDTO, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	tickets, err := s.repo.GetUserTickets(ctx, userID)
	if err != nil {
		return nil, err
	}
	if tickets == nil {
		return make([]TicketDTO, 0), nil
	}
	return tickets, nil
}

func (s *Service) AddTicketMessage(ctx context.Context, ticketID, autorID uuid.UUID, req AddTicketMessageReq) (*TicketMessageDTO, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	req.Mensaje = strings.TrimSpace(req.Mensaje)
	if req.Mensaje == "" {
		return nil, httpx.BadRequest("El mensaje del ticket es obligatorio.")
	}
	msg, err := s.repo.AddTicketMessage(ctx, ticketID, autorID, req)
	if err != nil {
		return nil, err
	}
	if msg.Adjuntos == nil {
		msg.Adjuntos = make([]string, 0)
	}
	if s.storage != nil {
		for i, key := range msg.Adjuntos {
			msg.Adjuntos[i] = s.presignDownloadKey(ctx, key)
		}
	}
	return msg, nil
}

func (s *Service) GetTicketMessages(ctx context.Context, ticketID, userID uuid.UUID) ([]TicketMessageDTO, error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	msgs, err := s.repo.GetTicketMessages(ctx, ticketID, userID)
	if err != nil {
		return nil, err
	}
	if msgs == nil {
		return make([]TicketMessageDTO, 0), nil
	}
	for i := range msgs {
		if msgs[i].Adjuntos == nil {
			msgs[i].Adjuntos = make([]string, 0)
		}
		if s.storage != nil {
			for j, key := range msgs[i].Adjuntos {
				msgs[i].Adjuntos[j] = s.presignDownloadKey(ctx, key)
			}
		}
	}
	return msgs, nil
}
