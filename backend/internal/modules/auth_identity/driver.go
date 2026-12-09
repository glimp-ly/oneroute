package authidentity

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (p driverRequest) validate() error {
	v := p.Vehiculo
	if strings.TrimSpace(v.Placa) == "" || strings.TrimSpace(v.Marca) == "" || strings.TrimSpace(v.Modelo) == "" || strings.TrimSpace(v.Color) == "" || v.Capacidad < 1 || v.Capacidad > 20 {
		return httpx.BadRequest("Placa, marca, modelo, color y capacidad del vehiculo son obligatorios.")
	}
	required := map[string]bool{"licencia": true, "soat": true, "tarjeta_propiedad": true}
	for _, d := range p.Documentos {
		if !required[d.Tipo] {
			return httpx.BadRequest("Documento invalido o duplicado.")
		}
		delete(required, d.Tipo)
	}
	if len(required) != 0 {
		return httpx.BadRequest("Se requieren licencia, SOAT y tarjeta de propiedad.")
	}
	return nil
}

func (s *Service) apply(ctx context.Context, p driverRequest) (any, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	files, err := s.uploads(ctx, p.Documentos)
	if err != nil {
		return nil, err
	}
	user, _ := auth.UserIDFromContext(ctx)
	out := applicationResult{Estado: "pendiente", Documentos: files}
	var meta driverApplicationMeta
	err = db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		var txErr error
		meta, txErr = createDriverApplication(ctx, tx, user, p, files, &out.ID)
		return txErr
	})
	if err != nil {
		return out, err
	}
	s.notifyDriverApplicationAsync(out.ID, user, p, meta)
	return out, nil
}

func joinNonEmpty(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return strings.Join(out, " ")
}

func (s *Service) notifyDriverApplicationAsync(solicitudID, applicantID uuid.UUID, p driverRequest, meta driverApplicationMeta) {
	if s.adminNotifier == nil {
		return
	}
	logger := s.logger
	if logger == nil {
		logger = slog.Default()
	}

	shortRef := shortReferenceCode("COND", solicitudID)
	placa := strings.ToUpper(strings.TrimSpace(p.Vehiculo.Placa))
	marca := strings.TrimSpace(p.Vehiculo.Marca)
	modelo := strings.TrimSpace(p.Vehiculo.Modelo)
	color := strings.TrimSpace(p.Vehiculo.Color)

	applicantLabel := strings.TrimSpace(meta.ApplicantName)
	if applicantLabel == "" {
		applicantLabel = applicantID.String()
	}
	applicantEmail := strings.TrimSpace(meta.ApplicantEmail)
	applicantDesc := applicantLabel
	if applicantEmail != "" {
		applicantDesc = fmt.Sprintf("%s (%s)", applicantLabel, applicantEmail)
	}

	assignmentLabel := "Sin asignar - en cola"
	if meta.ReviewerID != nil {
		assignmentLabel = "Asignado a revisor"
	}

	details := []providers.AdminNotificationField{
		{Label: "Solicitud", Value: fmt.Sprintf("%s (%s)", shortRef, solicitudID.String())},
		{Label: "Estado", Value: "Pendiente"},
		{Label: "Asignacion", Value: assignmentLabel},
		{Label: "Solicitante", Value: applicantLabel},
	}
	if applicantEmail != "" {
		details = append(details, providers.AdminNotificationField{Label: "Correo solicitante", Value: applicantEmail})
	}
	details = append(details,
		providers.AdminNotificationField{Label: "Usuario ID", Value: applicantID.String()},
		providers.AdminNotificationField{Label: "Placa", Value: placa},
		providers.AdminNotificationField{Label: "Vehiculo", Value: joinNonEmpty(marca, modelo)},
		providers.AdminNotificationField{Label: "Color", Value: color},
	)

	subject := "Nueva solicitud de conductor " + shortRef
	if placa != "" {
		subject += " - " + placa
	}
	vehicleSummary := joinNonEmpty(marca, modelo, color)
	if placa != "" {
		vehicleSummary = strings.TrimSpace(vehicleSummary + " (" + placa + ")")
	}

	msg := providers.AdminNotification{
		EventType:   "solicitud_conductor",
		Subject:     subject,
		Title:       "Nueva solicitud de conductor " + shortRef,
		Summary:     fmt.Sprintf("El usuario %s envio una solicitud para registrarse como conductor con el vehiculo %s.", applicantDesc, vehicleSummary),
		ReferenceID: shortRef,
		OccurredAt:  time.Now().UTC(),
		ActionURL:   buildDashboardItemURL(s.dashboardURL, "driver", solicitudID, meta.ReviewerID == nil),
		ActionLabel: "Revisar solicitud en el panel",
		Details:     details,
	}

	go func() {
		notifyCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if s.repo != nil && s.repo.pool != nil {
			contacts, err := s.repo.ResolveNotificationRecipients(notifyCtx, meta.ReviewerID, []string{"moderador", "admin"}, []uuid.UUID{applicantID})
			if err != nil {
				logger.Warn("auth_identity: failed to resolve recipients for driver application",
					slog.String("solicitud_id", solicitudID.String()),
					slog.String("error", err.Error()),
				)
			} else {
				msg.Recipients = reviewerContactsToRecipients(contacts)
			}
		} else if email := strings.TrimSpace(meta.ReviewerEmail); email != "" {
			msg.ToEmail = email
			msg.Recipients = []providers.AdminRecipient{{Email: email}}
		}
		s.sendAdminNotification(notifyCtx, msg, slog.String("solicitud_id", solicitudID.String()))
	}()
}

func (s *Service) reviewDriver(ctx context.Context, p driverDecision) (any, error) {
	if err := (decision{Estado: p.Estado}).validate(); err != nil {
		return nil, err
	}
	id, err := uuid.Parse(chi.URLParamFromCtx(ctx, "solicitud_id"))
	if err != nil {
		return nil, httpx.BadRequest("Solicitud invalida.")
	}
	actor, _ := auth.UserIDFromContext(ctx)
	isAdmin, err := s.repo.userHasRole(ctx, s.repo.pool, actor, "admin")
	if err != nil {
		return nil, err
	}
	var recipient uuid.UUID
	err = db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		user, err := setDriverDecision(ctx, tx, id, actor, isAdmin, p)
		if err != nil {
			return err
		}
		recipient = user
		if p.Estado == "aprobado" {
			if s.wallet == nil {
				return unavailable()
			}
			if err = assignRole(ctx, tx, user, "conductor"); err != nil {
				return err
			}
			return s.wallet.EnsureUserWallets(ctx, tx, user)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.notifyReview(ctx, recipient, id, "driver_application_reply", "Hay una respuesta a tu postulación", "Revisa el estado de tu postulación para conducir.")
	_, _, _, _ = s.dispatchQueuedWork(ctx)
	return nil, nil
}

func (s *Service) driverStatus(ctx context.Context) (any, error) {
	user, _ := auth.UserIDFromContext(ctx)
	status, err := s.repo.driverStatus(ctx, user)
	if err != nil || status == nil {
		return nil, err
	}
	err = s.signDownloads(ctx, status.Documentos)
	return status, err
}
