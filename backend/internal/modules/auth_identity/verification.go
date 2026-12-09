package authidentity

import (
	"context"
	"fmt"
	"log/slog"
	"path"
	"strings"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Service) uploads(ctx context.Context, docs []document) ([]*storage.PresignedUploadResult, error) {
	if len(docs) == 0 || len(docs) > 10 {
		return nil, httpx.BadRequest("Se requieren documentos.")
	}
	results := make([]*storage.PresignedUploadResult, 0, len(docs))
	for _, d := range docs {
		if d.Tipo == "" {
			return nil, httpx.BadRequest("Tipo de documento requerido.")
		}
		result, err := s.sign(ctx, storage.BucketTargetPrivate, d.upload)
		if err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, nil
}

func isValidPeruvianDNI(raw string) (string, bool) {
	clean := strings.TrimSpace(raw)
	if len(clean) != 8 {
		return "", false
	}
	for i := 0; i < len(clean); i++ {
		if clean[i] < '0' || clean[i] > '9' {
			return "", false
		}
	}
	return clean, true
}

func (s *Service) submitDNI(ctx context.Context, p identityRequest) (any, error) {
	if p.Tipo != "" && p.Tipo != "DNI" {
		return nil, httpx.BadRequest("Tipo de documento invalido.")
	}
	cleanDNI, ok := isValidPeruvianDNI(p.Numero)
	if !ok {
		return nil, httpx.BadRequest("Ingresa un numero de DNI valido de 8 digitos.")
	}
	p.Numero = cleanDNI
	user, _ := auth.UserIDFromContext(ctx)
	var result *providers.IdentityVerificationResult
	if s.identity != nil {
		var err error
		result, err = s.identity.Verify(ctx, providers.IdentityVerificationRequest{UserID: user, DocumentType: "DNI", DocumentNumber: cleanDNI, CountryCode: "PE"})
		if err != nil {
			return nil, err
		}
		if result != nil && strings.EqualFold(result.Status, "rechazado") {
			reason := strings.TrimSpace(result.RejectionReason)
			if reason == "" {
				reason = "El DNI no pudo ser verificado."
			}
			return nil, httpx.BadRequest(reason)
		}
	} else {
		result = &providers.IdentityVerificationResult{
			Provider:  "manual_review",
			Reference: "MANUAL-" + uuid.NewString(),
			Status:    "en_revision",
		}
	}
	files, err := s.uploads(ctx, p.Documentos)
	if err != nil {
		return nil, err
	}
	out := applicationResult{Estado: result.Status, Documentos: files}
	var meta verificationMeta
	err = db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		var txErr error
		meta, txErr = saveVerification(ctx, tx, user, p, result, files, &out.ID)
		return txErr
	})
	if err != nil {
		return out, err
	}
	if result.Status == "pendiente" || result.Status == "en_revision" {
		s.notifyIdentityVerificationAsync(out.ID, user, p.Numero, result, meta)
	}
	return out, nil
}

func (s *Service) notifyIdentityVerificationAsync(verificacionID, applicantID uuid.UUID, dniNumero string, result *providers.IdentityVerificationResult, meta verificationMeta) {
	if s.adminNotifier == nil {
		return
	}
	logger := s.logger
	if logger == nil {
		logger = slog.Default()
	}

	shortRef := shortReferenceCode("DNI", verificacionID)
	applicantLabel := strings.TrimSpace(meta.ApplicantName)
	if applicantLabel == "" {
		applicantLabel = applicantID.String()
	}
	applicantEmail := strings.TrimSpace(meta.ApplicantEmail)
	applicantDesc := applicantLabel
	if applicantEmail != "" {
		applicantDesc = fmt.Sprintf("%s (%s)", applicantLabel, applicantEmail)
	}

	estadoLabel := "Pendiente"
	if result != nil && result.Status == "en_revision" {
		estadoLabel = "En revision"
	}
	assignmentLabel := "Sin asignar - en cola"
	if meta.ReviewerID != nil {
		assignmentLabel = "Asignado a revisor"
	}
	refProveedor := ""
	if result != nil {
		refProveedor = strings.TrimSpace(result.Reference)
	}
	occurredAt := meta.CreatedAt.UTC()
	if occurredAt.IsZero() {
		occurredAt = time.Now().UTC()
	}

	summary := fmt.Sprintf("El usuario %s envio una verificacion de DNI (%s) para revision manual.", applicantDesc, dniNumero)
	if refProveedor != "" {
		summary = fmt.Sprintf("El usuario %s envio una verificacion de DNI (%s, referencia %s) para revision manual.", applicantDesc, dniNumero, refProveedor)
	}

	details := []providers.AdminNotificationField{
		{Label: "Verificacion", Value: fmt.Sprintf("%s (%s)", shortRef, verificacionID.String())},
		{Label: "Estado", Value: estadoLabel},
		{Label: "Asignacion", Value: assignmentLabel},
		{Label: "Solicitante", Value: applicantLabel},
	}
	if applicantEmail != "" {
		details = append(details, providers.AdminNotificationField{Label: "Correo solicitante", Value: applicantEmail})
	}
	details = append(details,
		providers.AdminNotificationField{Label: "Usuario ID", Value: applicantID.String()},
		providers.AdminNotificationField{Label: "DNI", Value: dniNumero},
	)
	if refProveedor != "" {
		details = append(details, providers.AdminNotificationField{Label: "Referencia RENIEC", Value: refProveedor})
	}

	msg := providers.AdminNotification{
		EventType:   "verificacion_identidad",
		Subject:     "Nueva verificacion de DNI " + shortRef,
		Title:       "Nueva verificacion de DNI " + shortRef,
		Summary:     summary,
		ReferenceID: shortRef,
		OccurredAt:  occurredAt,
		ActionURL:   buildDashboardItemURL(s.dashboardURL, "identity", verificacionID, meta.ReviewerID == nil),
		ActionLabel: "Revisar verificacion DNI en el panel",
		Details:     details,
	}

	go func() {
		notifyCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if s.repo != nil && s.repo.pool != nil {
			contacts, err := s.repo.ResolveNotificationRecipients(notifyCtx, meta.ReviewerID, []string{"moderador", "admin"}, []uuid.UUID{applicantID})
			if err != nil {
				logger.Warn("auth_identity: failed to resolve recipients for identity verification",
					slog.String("verificacion_id", verificacionID.String()),
					slog.String("error", err.Error()),
				)
			} else {
				msg.Recipients = reviewerContactsToRecipients(contacts)
			}
		}
		s.sendAdminNotification(notifyCtx, msg, slog.String("verificacion_id", verificacionID.String()))
	}()
}

func (p decision) validate() error {
	if p.Estado != "aprobado" && p.Estado != "rechazado" {
		return httpx.BadRequest("Decision invalida.")
	}
	return nil
}

func (s *Service) reviewDNI(ctx context.Context, p decision) (any, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	id, err := uuid.Parse(chi.URLParamFromCtx(ctx, "id"))
	if err != nil {
		return nil, httpx.BadRequest("Identificador invalido.")
	}
	actor, _ := auth.UserIDFromContext(ctx)
	isAdmin, err := s.repo.userHasRole(ctx, s.repo.pool, actor, "admin")
	if err != nil {
		return nil, err
	}
	var user uuid.UUID
	err = db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		if err := setVerificationDecision(ctx, tx, id, actor, isAdmin, p); err != nil {
			return err
		}
		if p.Estado != "aprobado" || s.pushNotifier == nil {
			return nil
		}
		return tx.QueryRow(ctx, `SELECT usuario_id FROM verificacion_identidad WHERE id=$1`, id).Scan(&user)
	})
	if err != nil {
		return nil, err
	}
	if user != uuid.Nil {
		s.notifyReview(ctx, user, id, "dni_verified", "Tu DNI fue verificado", "Consulta el estado de tu identidad en el perfil.")
	}
	_, _, _, _ = s.dispatchQueuedWork(ctx)
	return nil, nil
}

func downloadFilenameForDoc(id uuid.UUID, objectKey string) string {
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(strings.TrimSpace(objectKey), "\\", "/")))
	if ext == "." {
		ext = ""
	}
	return id.String() + ext
}

func (s *Service) signDownloads(ctx context.Context, docs []docStatus) error {
	for i := range docs {
		if s.storage == nil {
			return unavailable()
		}
		filename := downloadFilenameForDoc(docs[i].ID, docs[i].URL)
		url, err := s.storage.GeneratePresignedDownloadURL(ctx, docs[i].URL, filename, 3*time.Minute)
		if err != nil {
			return err
		}
		docs[i].URL = url
	}
	return nil
}

func (s *Service) dniStatus(ctx context.Context) (any, error) {
	user, _ := auth.UserIDFromContext(ctx)
	status, err := s.repo.dniStatus(ctx, user)
	if err != nil || status == nil {
		return nil, err
	}
	err = s.signDownloads(ctx, status.Documentos)
	return status, err
}
