package messagingsafetysupport

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
)

var _ contracts.ReportQueueDispatcher = (*Service)(nil)

type AdminReportPartyDTO struct {
	UsuarioID uuid.UUID `json:"usuario_id"`
	Nombres   string    `json:"nombres"`
	Apellidos string    `json:"apellidos"`
	Correo    string    `json:"correo"`
	Telefono  string    `json:"telefono"`
}

type AdminReportInvestigationDTO struct {
	ID                   uuid.UUID  `json:"id"`
	Estado               string     `json:"estado"`
	Conclusion           *string    `json:"conclusion,omitempty"`
	ResponsableID        *uuid.UUID `json:"responsable_id,omitempty"`
	ResponsableNombre    *string    `json:"responsable_nombre,omitempty"`
	ResponsableCorreo    *string    `json:"responsable_correo,omitempty"`
	IniciadaAt           time.Time  `json:"iniciada_at"`
	FinalizadaAt         *time.Time `json:"finalizada_at,omitempty"`
	FinalizadaManualment bool       `json:"finalizada_manualmente"`
}

type AdminReportEvidenceDTO struct {
	ID          uuid.UUID `json:"id"`
	Archivo     string    `json:"archivo"`
	TipoArchivo *string   `json:"tipo_archivo,omitempty"`
	Descripcion *string   `json:"descripcion,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type AdminReportDefenseDTO struct {
	ID           uuid.UUID `json:"id"`
	UsuarioID    uuid.UUID `json:"usuario_id"`
	Mensaje      string    `json:"mensaje"`
	PresentadoAt time.Time `json:"presentado_at"`
	Evidencias   []string  `json:"evidencias"`
}

type AdminReportCommunicationDTO struct {
	ID        uuid.UUID `json:"id"`
	AutorID   uuid.UUID `json:"autor_id"`
	Autor     string    `json:"autor"`
	Tipo      string    `json:"tipo"`
	Mensaje   string    `json:"mensaje"`
	CreatedAt time.Time `json:"created_at"`
}

type AdminReportDTO struct {
	ID              uuid.UUID                     `json:"id"`
	ViajeID         uuid.UUID                     `json:"viaje_id"`
	ReservaID       uuid.UUID                     `json:"reserva_id"`
	Estado          string                        `json:"estado"`
	Descripcion     string                        `json:"descripcion"`
	CategoriaNombre string                        `json:"categoria_nombre"`
	EsGrave         bool                          `json:"es_grave"`
	CreatedAt       time.Time                     `json:"created_at"`
	NotificadoAt    *time.Time                    `json:"notificado_at,omitempty"`
	Reportante      AdminReportPartyDTO           `json:"reportante"`
	Reportado       AdminReportPartyDTO           `json:"reportado"`
	Investigacion   *AdminReportInvestigationDTO  `json:"investigacion,omitempty"`
	Evidencias      []AdminReportEvidenceDTO      `json:"evidencias"`
	Descargos       []AdminReportDefenseDTO       `json:"descargos"`
	Comunicaciones  []AdminReportCommunicationDTO `json:"comunicaciones"`
}

type AdminReviewReportReq struct {
	Estado      string `json:"estado"`
	Conclusion  string `json:"conclusion"`
	NotaInterna string `json:"nota_interna"`
}

type AssignReportReq struct {
	RevisorID *uuid.UUID `json:"revisor_id"`
}

type AdminReportDocumentsDTO struct {
	Evidencias []AdminReportEvidenceDTO `json:"evidencias"`
	Descargos  []AdminReportDefenseDTO  `json:"descargos"`
}

type adminReportsReader interface {
	listAdminReports(ctx context.Context, statuses []string, scope string, actor uuid.UUID) ([]AdminReportDTO, error)
	getAdminReportDocuments(ctx context.Context, reporteID, actor uuid.UUID) (*AdminReportDocumentsDTO, error)
}

func normalizeReportStatusFilter(raw string) ([]string, error) {
	clean := strings.ToLower(strings.TrimSpace(raw))
	switch clean {
	case "", "pendiente":
		return []string{"recibido", "en_revision", "esperando_descargo"}, nil
	case "recibido":
		return []string{"recibido"}, nil
	case "en_revision":
		return []string{"en_revision"}, nil
	case "esperando_descargo":
		return []string{"esperando_descargo"}, nil
	case "resuelto":
		return []string{"resuelto"}, nil
	case "archivado":
		return []string{"archivado"}, nil
	case "resueltos":
		return []string{"resuelto", "archivado"}, nil
	case "todos":
		return []string{"recibido", "en_revision", "esperando_descargo", "resuelto", "archivado"}, nil
	default:
		return nil, httpx.BadRequest("Filtro de estado de reclamo invalido.")
	}
}

func normalizeReportScope(raw string) (string, error) {
	clean := strings.ToLower(strings.TrimSpace(raw))
	switch clean {
	case "", "mine":
		return "mine", nil
	case "unassigned", "all":
		return clean, nil
	default:
		return "", httpx.BadRequest("Filtro de alcance invalido.")
	}
}

func validateAdminReviewReportReq(req AdminReviewReportReq) (string, error) {
	estado := strings.ToLower(strings.TrimSpace(req.Estado))
	switch estado {
	case "en_revision", "esperando_descargo", "resuelto", "archivado":
	default:
		return "", httpx.BadRequest("Estado invalido. Valores permitidos: en_revision, esperando_descargo, resuelto, archivado.")
	}
	if (estado == "resuelto" || estado == "archivado") && strings.TrimSpace(req.Conclusion) == "" {
		return "", httpx.BadRequest("La conclusion es obligatoria para resolver o archivar un reclamo.")
	}
	return estado, nil
}

func mapReportToInvestigationState(reportEstado string) string {
	switch reportEstado {
	case "en_revision", "esperando_descargo":
		return "en_proceso"
	case "resuelto":
		return "resuelta"
	case "archivado":
		return "archivada"
	default:
		return "abierta"
	}
}

func (s *Service) DispatchQueuedReports(ctx context.Context) (int, error) {
	if s.repo == nil || s.reviewerQueue == nil {
		return 0, nil
	}
	repo, ok := s.repo.(*Repository)
	if !ok || repo.pool == nil {
		return 0, nil
	}
	reportAssigned, err := repo.dispatchQueuedReports(ctx, s.reviewerQueue)
	if err != nil {
		return reportAssigned, err
	}
	ticketAssigned, err := repo.dispatchQueuedTickets(ctx, s.reviewerQueue)
	if err != nil {
		return reportAssigned + ticketAssigned, err
	}
	return reportAssigned + ticketAssigned, nil
}

func (r *Repository) dispatchQueuedReports(ctx context.Context, queue contracts.ReviewerQueuePort) (int, error) {
	if queue == nil || r.pool == nil {
		return 0, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT i.id, rep.reportante_id, rep.reportado_id
		FROM investigacion i
		JOIN reporte rep ON rep.id = i.reporte_id
		WHERE i.responsable_id IS NULL
		  AND i.estado IN ('abierta', 'en_proceso')
		ORDER BY i.iniciada_at ASC, i.id ASC
		LIMIT 100`)
	if err != nil {
		return 0, db.MapPgError(err)
	}
	type queuedReport struct {
		InvID      uuid.UUID
		ReporterID uuid.UUID
		ReportedID uuid.UUID
	}
	var queued []queuedReport
	for rows.Next() {
		var q queuedReport
		if err := rows.Scan(&q.InvID, &q.ReporterID, &q.ReportedID); err != nil {
			rows.Close()
			return 0, db.MapPgError(err)
		}
		queued = append(queued, q)
	}
	rows.Close()

	assigned := 0
	for _, item := range queued {
		didAssign := false
		if txErr := db.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
			var lockID uuid.UUID
			if err := tx.QueryRow(ctx, `
				SELECT id
				FROM investigacion
				WHERE id = $1 AND responsable_id IS NULL AND estado IN ('abierta', 'en_proceso')
				FOR UPDATE SKIP LOCKED`, item.InvID).Scan(&lockID); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil
				}
				return err
			}
			reviewerID, err := queue.PickAvailableReviewer(ctx, tx, supportStaffRoles, []uuid.UUID{item.ReporterID, item.ReportedID})
			if err != nil || reviewerID == nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE investigacion
				SET responsable_id = $2
				WHERE id = $1`, item.InvID, *reviewerID); err != nil {
				return err
			}
			didAssign = true
			return nil
		}); txErr != nil {
			return assigned, db.MapPgError(txErr)
		}
		if didAssign {
			assigned++
		}
	}
	return assigned, nil
}

func (r *Repository) userHasExactRole(ctx context.Context, runner db.DBTX, userID uuid.UUID, role string) (bool, error) {
	var has bool
	err := runner.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM usuario_rol ur
			JOIN rol r ON r.id = ur.rol_id
			WHERE ur.usuario_id = $1
			  AND ur.activo = TRUE
			  AND r.activo = TRUE
			  AND r.codigo = $2
		)`, userID, role).Scan(&has)
	return has, err
}

func (h *Handler) AdminListReports(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}
	if h.service == nil || h.service.repo == nil {
		writeServiceUnavailable(w, "Servicio de reportes no disponible.")
		return
	}
	repo, ok := h.service.repo.(*Repository)
	if !ok || repo.pool == nil {
		writeServiceUnavailable(w, "Repositorio no disponible.")
		return
	}
	statuses, err := normalizeReportStatusFilter(r.URL.Query().Get("estado"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	scope, err := normalizeReportScope(r.URL.Query().Get("scope"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if scope != "mine" {
		isAdmin, roleErr := repo.userHasExactRole(r.Context(), repo.pool, claims.UserID, "admin")
		if roleErr != nil {
			httpx.WriteError(w, db.MapPgError(roleErr))
			return
		}
		if !isAdmin {
			httpx.WriteError(w, httpx.Forbidden("Solo un administrador puede consultar reclamos fuera de su cola asignada."))
			return
		}
	}
	items, err := h.service.listAdminReports(r.Context(), statuses, scope, claims.UserID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items, nil)
}

func (h *Handler) AdminGetReportDocuments(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}
	if h.service == nil || h.service.repo == nil {
		writeServiceUnavailable(w, "Servicio de reportes no disponible.")
		return
	}
	repo, ok := h.service.repo.(*Repository)
	if !ok || repo.pool == nil {
		writeServiceUnavailable(w, "Repositorio no disponible.")
		return
	}
	reporteID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("invalid report id"))
		return
	}
	out, err := h.service.getAdminReportDocuments(r.Context(), reporteID, claims.UserID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

func (h *Handler) AdminReviewReport(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}
	if h.service == nil || h.service.repo == nil {
		writeServiceUnavailable(w, "Servicio de reportes no disponible.")
		return
	}
	reporteID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("invalid report id"))
		return
	}
	var req AdminReviewReportReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.service.reviewAdminReport(r.Context(), reporteID, claims.UserID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

func (h *Handler) AdminAssignReport(w http.ResponseWriter, r *http.Request) {
	if _, ok := auth.ClaimsFromContext(r.Context()); !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}
	if h.service == nil || h.service.repo == nil {
		writeServiceUnavailable(w, "Servicio de reportes no disponible.")
		return
	}
	repo, ok := h.service.repo.(*Repository)
	if !ok || repo.pool == nil {
		writeServiceUnavailable(w, "Repositorio no disponible.")
		return
	}
	reporteID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("invalid report id"))
		return
	}
	var req AssignReportReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	summary, err := repo.assignReport(r.Context(), reporteID, req.RevisorID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if req.RevisorID != nil && summary != nil {
		h.service.notifyReportAssignedAsync(*summary, *req.RevisorID)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"id": reporteID, "revisor_id": req.RevisorID}, nil)
}

func clearAdminReportDocumentKeys(items []AdminReportDTO) {
	for i := range items {
		for j := range items[i].Evidencias {
			items[i].Evidencias[j].Archivo = ""
		}
		for j := range items[i].Descargos {
			for k := range items[i].Descargos[j].Evidencias {
				items[i].Descargos[j].Evidencias[k] = ""
			}
		}
	}
}

func (s *Service) presignInlineOrDownloadKey(ctx context.Context, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || isRemoteURL(trimmed) {
		return raw
	}
	if s.storage == nil {
		return ""
	}
	if inlineStore, ok := s.storage.(storage.InlinePresignedStorage); ok {
		filename := path.Base(trimmed)
		signed, err := inlineStore.GeneratePresignedInlineURL(ctx, trimmed, filename, safetyPresignDownloadTTL)
		if err == nil && signed != "" {
			return signed
		}
		if s.logger != nil && err != nil {
			s.logger.Warn("messaging_safety_support: failed to presign private inline url",
				slog.String("key", trimmed),
				slog.String("error", err.Error()),
			)
		}
	}
	signed := s.presignDownloadKey(ctx, trimmed)
	if signed == trimmed {
		return ""
	}
	return signed
}

func (s *Service) listAdminReports(ctx context.Context, statuses []string, scope string, actor uuid.UUID) ([]AdminReportDTO, error) {
	repo, ok := s.repo.(*Repository)
	if !ok || repo.pool == nil {
		return nil, httpx.Internal(errors.New("messaging_safety_support: repository not configured"))
	}
	return s.listAdminReportsWithReader(ctx, repo, statuses, scope, actor)
}

func (s *Service) listAdminReportsWithReader(ctx context.Context, reader adminReportsReader, statuses []string, scope string, actor uuid.UUID) ([]AdminReportDTO, error) {
	items, err := reader.listAdminReports(ctx, statuses, scope, actor)
	if err != nil {
		return nil, err
	}
	clearAdminReportDocumentKeys(items)
	return items, nil
}

func (s *Service) getAdminReportDocuments(ctx context.Context, reporteID, actor uuid.UUID) (*AdminReportDocumentsDTO, error) {
	repo, ok := s.repo.(*Repository)
	if !ok || repo.pool == nil {
		return nil, httpx.Internal(errors.New("messaging_safety_support: repository not configured"))
	}
	return s.getAdminReportDocumentsWithReader(ctx, repo, reporteID, actor)
}

func (s *Service) getAdminReportDocumentsWithReader(ctx context.Context, reader adminReportsReader, reporteID, actor uuid.UUID) (*AdminReportDocumentsDTO, error) {
	out, err := reader.getAdminReportDocuments(ctx, reporteID, actor)
	if err != nil {
		return nil, err
	}
	if out.Evidencias == nil {
		out.Evidencias = make([]AdminReportEvidenceDTO, 0)
	}
	if out.Descargos == nil {
		out.Descargos = make([]AdminReportDefenseDTO, 0)
	}
	for i := range out.Evidencias {
		out.Evidencias[i].Archivo = s.presignInlineOrDownloadKey(ctx, out.Evidencias[i].Archivo)
	}
	for i := range out.Descargos {
		if out.Descargos[i].Evidencias == nil {
			out.Descargos[i].Evidencias = make([]string, 0)
		}
		for j := range out.Descargos[i].Evidencias {
			out.Descargos[i].Evidencias[j] = s.presignInlineOrDownloadKey(ctx, out.Descargos[i].Evidencias[j])
		}
	}
	return out, nil
}

func (r *Repository) listAdminReports(ctx context.Context, statuses []string, scope string, actor uuid.UUID) ([]AdminReportDTO, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT rep.id, rep.viaje_id, rep.reserva_id, rep.estado, rep.descripcion,
		       cat.nombre, cat.es_grave, rep.created_at, rep.notificado_at,
		       u1.id, u1.nombres, u1.apellidos, u1.correo, COALESCE(u1.telefono, ''),
		       u2.id, u2.nombres, u2.apellidos, u2.correo, COALESCE(u2.telefono, ''),
		       inv.id, inv.estado, inv.conclusion, inv.responsable_id,
		       CASE WHEN resp.id IS NOT NULL THEN trim(resp.nombres || ' ' || resp.apellidos) ELSE NULL END,
		       resp.correo, inv.iniciada_at, inv.finalizada_at, inv.finalizada_manualmente
		FROM reporte rep
		JOIN categoria_reporte cat ON cat.id = rep.categoria_principal_id
		JOIN usuario u1 ON u1.id = rep.reportante_id
		JOIN usuario u2 ON u2.id = rep.reportado_id
		LEFT JOIN investigacion inv ON inv.reporte_id = rep.id
		LEFT JOIN usuario resp ON resp.id = inv.responsable_id
		WHERE rep.estado = ANY($1)
		  AND (
		      $2::text = 'all'
		      OR ($2::text = 'mine' AND inv.responsable_id = $3)
		      OR ($2::text = 'unassigned' AND inv.responsable_id IS NULL)
		  )
		ORDER BY cat.es_grave DESC, rep.created_at DESC, rep.id DESC
		LIMIT 100`, statuses, scope, actor)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	list := make([]AdminReportDTO, 0)
	idxByID := make(map[uuid.UUID]int)
	reportIDs := make([]uuid.UUID, 0)

	for rows.Next() {
		var item AdminReportDTO
		var invID *uuid.UUID
		var invEstado *string
		var invConclusion, invRespNombre, invRespCorreo *string
		var invRespID *uuid.UUID
		var invIniciadaAt, invFinalizadaAt *time.Time
		var invManual *bool

		if err := rows.Scan(
			&item.ID, &item.ViajeID, &item.ReservaID, &item.Estado, &item.Descripcion,
			&item.CategoriaNombre, &item.EsGrave, &item.CreatedAt, &item.NotificadoAt,
			&item.Reportante.UsuarioID, &item.Reportante.Nombres, &item.Reportante.Apellidos, &item.Reportante.Correo, &item.Reportante.Telefono,
			&item.Reportado.UsuarioID, &item.Reportado.Nombres, &item.Reportado.Apellidos, &item.Reportado.Correo, &item.Reportado.Telefono,
			&invID, &invEstado, &invConclusion, &invRespID, &invRespNombre, &invRespCorreo, &invIniciadaAt, &invFinalizadaAt, &invManual,
		); err != nil {
			return nil, db.MapPgError(err)
		}
		if invID != nil && invEstado != nil && invIniciadaAt != nil {
			manual := false
			if invManual != nil {
				manual = *invManual
			}
			item.Investigacion = &AdminReportInvestigationDTO{
				ID:                   *invID,
				Estado:               *invEstado,
				Conclusion:           invConclusion,
				ResponsableID:        invRespID,
				ResponsableNombre:    invRespNombre,
				ResponsableCorreo:    invRespCorreo,
				IniciadaAt:           *invIniciadaAt,
				FinalizadaAt:         invFinalizadaAt,
				FinalizadaManualment: manual,
			}
		}
		item.Evidencias = make([]AdminReportEvidenceDTO, 0)
		item.Descargos = make([]AdminReportDefenseDTO, 0)
		item.Comunicaciones = make([]AdminReportCommunicationDTO, 0)
		idxByID[item.ID] = len(list)
		reportIDs = append(reportIDs, item.ID)
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	if len(reportIDs) == 0 {
		return list, nil
	}

	evRows, err := r.pool.Query(ctx, `
		SELECT reporte_id, id, archivo, tipo_archivo, descripcion, created_at
		FROM reporte_evidencia
		WHERE reporte_id = ANY($1)
		ORDER BY created_at ASC, id ASC`, reportIDs)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	for evRows.Next() {
		var repID uuid.UUID
		var ev AdminReportEvidenceDTO
		if err := evRows.Scan(&repID, &ev.ID, &ev.Archivo, &ev.TipoArchivo, &ev.Descripcion, &ev.CreatedAt); err != nil {
			evRows.Close()
			return nil, db.MapPgError(err)
		}
		if idx, ok := idxByID[repID]; ok {
			list[idx].Evidencias = append(list[idx].Evidencias, ev)
		}
	}
	evErr := evRows.Err()
	evRows.Close()
	if evErr != nil {
		return nil, db.MapPgError(evErr)
	}

	defRows, err := r.pool.Query(ctx, `
		SELECT d.reporte_id, d.id, d.usuario_id, d.mensaje, d.presentado_at
		FROM descargo d
		WHERE d.reporte_id = ANY($1)
		ORDER BY d.presentado_at ASC, d.id ASC`, reportIDs)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	descargoIdx := make(map[uuid.UUID][2]int)
	descargoIDs := make([]uuid.UUID, 0)
	for defRows.Next() {
		var repID uuid.UUID
		var def AdminReportDefenseDTO
		if err := defRows.Scan(&repID, &def.ID, &def.UsuarioID, &def.Mensaje, &def.PresentadoAt); err != nil {
			defRows.Close()
			return nil, db.MapPgError(err)
		}
		def.Evidencias = make([]string, 0)
		if idx, ok := idxByID[repID]; ok {
			descargoIdx[def.ID] = [2]int{idx, len(list[idx].Descargos)}
			list[idx].Descargos = append(list[idx].Descargos, def)
			descargoIDs = append(descargoIDs, def.ID)
		}
	}
	defErr := defRows.Err()
	defRows.Close()
	if defErr != nil {
		return nil, db.MapPgError(defErr)
	}

	if len(descargoIDs) > 0 {
		deRows, err := r.pool.Query(ctx, `
			SELECT descargo_id, archivo
			FROM descargo_evidencia
			WHERE descargo_id = ANY($1)
			ORDER BY created_at ASC, id ASC`, descargoIDs)
		if err != nil {
			return nil, db.MapPgError(err)
		}
		for deRows.Next() {
			var dID uuid.UUID
			var archivo string
			if err := deRows.Scan(&dID, &archivo); err != nil {
				deRows.Close()
				return nil, db.MapPgError(err)
			}
			if pos, ok := descargoIdx[dID]; ok {
				list[pos[0]].Descargos[pos[1]].Evidencias = append(list[pos[0]].Descargos[pos[1]].Evidencias, archivo)
			}
		}
		deErr := deRows.Err()
		deRows.Close()
		if deErr != nil {
			return nil, db.MapPgError(deErr)
		}
	}

	commRows, err := r.pool.Query(ctx, `
		SELECT rc.reporte_id, rc.id, rc.autor_id, trim(u.nombres || ' ' || u.apellidos), rc.tipo, rc.mensaje, rc.created_at
		FROM reporte_comunicacion rc
		JOIN usuario u ON u.id = rc.autor_id
		WHERE rc.reporte_id = ANY($1)
		ORDER BY rc.created_at ASC, rc.id ASC`, reportIDs)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	for commRows.Next() {
		var repID uuid.UUID
		var c AdminReportCommunicationDTO
		if err := commRows.Scan(&repID, &c.ID, &c.AutorID, &c.Autor, &c.Tipo, &c.Mensaje, &c.CreatedAt); err != nil {
			commRows.Close()
			return nil, db.MapPgError(err)
		}
		if idx, ok := idxByID[repID]; ok {
			list[idx].Comunicaciones = append(list[idx].Comunicaciones, c)
		}
	}
	commErr := commRows.Err()
	commRows.Close()
	if commErr != nil {
		return nil, db.MapPgError(commErr)
	}

	return list, nil
}

func (r *Repository) getAdminReportDocuments(ctx context.Context, reporteID, actor uuid.UUID) (*AdminReportDocumentsDTO, error) {
	var foundID uuid.UUID
	var responsableID *uuid.UUID
	err := r.pool.QueryRow(ctx, `
		SELECT rep.id, inv.responsable_id
		FROM reporte rep
		LEFT JOIN investigacion inv ON inv.reporte_id = rep.id
		WHERE rep.id = $1`, reporteID).Scan(&foundID, &responsableID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.NotFound("El reporte no existe.")
	}
	if err != nil {
		return nil, db.MapPgError(err)
	}

	if responsableID == nil || *responsableID != actor {
		isAdmin, roleErr := r.userHasExactRole(ctx, r.pool, actor, "admin")
		if roleErr != nil {
			return nil, db.MapPgError(roleErr)
		}
		if !isAdmin {
			return nil, httpx.Forbidden("Este reclamo esta asignado a otro revisor.")
		}
	}

	evidencias := make([]AdminReportEvidenceDTO, 0)
	evRows, err := r.pool.Query(ctx, `
		SELECT id, archivo, tipo_archivo, descripcion, created_at
		FROM reporte_evidencia
		WHERE reporte_id = $1
		ORDER BY created_at ASC, id ASC`, reporteID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	for evRows.Next() {
		var ev AdminReportEvidenceDTO
		if err := evRows.Scan(&ev.ID, &ev.Archivo, &ev.TipoArchivo, &ev.Descripcion, &ev.CreatedAt); err != nil {
			evRows.Close()
			return nil, db.MapPgError(err)
		}
		evidencias = append(evidencias, ev)
	}
	evErr := evRows.Err()
	evRows.Close()
	if evErr != nil {
		return nil, db.MapPgError(evErr)
	}

	descargos := make([]AdminReportDefenseDTO, 0)
	descargoIdx := make(map[uuid.UUID]int)
	descargoIDs := make([]uuid.UUID, 0)
	defRows, err := r.pool.Query(ctx, `
		SELECT id, usuario_id, mensaje, presentado_at
		FROM descargo
		WHERE reporte_id = $1
		ORDER BY presentado_at ASC, id ASC`, reporteID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	for defRows.Next() {
		var def AdminReportDefenseDTO
		if err := defRows.Scan(&def.ID, &def.UsuarioID, &def.Mensaje, &def.PresentadoAt); err != nil {
			defRows.Close()
			return nil, db.MapPgError(err)
		}
		def.Evidencias = make([]string, 0)
		descargoIdx[def.ID] = len(descargos)
		descargos = append(descargos, def)
		descargoIDs = append(descargoIDs, def.ID)
	}
	defErr := defRows.Err()
	defRows.Close()
	if defErr != nil {
		return nil, db.MapPgError(defErr)
	}

	if len(descargoIDs) > 0 {
		deRows, err := r.pool.Query(ctx, `
			SELECT descargo_id, archivo
			FROM descargo_evidencia
			WHERE descargo_id = ANY($1)
			ORDER BY created_at ASC, id ASC`, descargoIDs)
		if err != nil {
			return nil, db.MapPgError(err)
		}
		for deRows.Next() {
			var dID uuid.UUID
			var archivo string
			if err := deRows.Scan(&dID, &archivo); err != nil {
				deRows.Close()
				return nil, db.MapPgError(err)
			}
			if pos, ok := descargoIdx[dID]; ok {
				descargos[pos].Evidencias = append(descargos[pos].Evidencias, archivo)
			}
		}
		deErr := deRows.Err()
		deRows.Close()
		if deErr != nil {
			return nil, db.MapPgError(deErr)
		}
	}

	return &AdminReportDocumentsDTO{
		Evidencias: evidencias,
		Descargos:  descargos,
	}, nil
}

func (s *Service) reviewAdminReport(ctx context.Context, reporteID, actor uuid.UUID, req AdminReviewReportReq) (map[string]any, error) {
	estado, err := validateAdminReviewReportReq(req)
	if err != nil {
		return nil, err
	}
	repo, ok := s.repo.(*Repository)
	if !ok || repo.pool == nil {
		return nil, httpx.Internal(errors.New("messaging_safety_support: repository not configured"))
	}

	var reportanteID, reportadoID uuid.UUID
	if err := repo.reviewReport(ctx, reporteID, actor, estado, strings.TrimSpace(req.Conclusion), strings.TrimSpace(req.NotaInterna), &reportanteID, &reportadoID); err != nil {
		return nil, err
	}

	if estado == "resuelto" || estado == "archivado" {
		_ = s.Notify(ctx, contracts.NotifyCmd{
			UserID:   reportanteID,
			Category: "sancion",
			Title:    "Actualizacion de tu reclamo",
			Message:  "Tu reporte ha sido revisado y marcado como " + estado + ".",
			Priority: "alta",
			Data:     map[string]any{"reporte_id": reporteID.String(), "estado": estado},
			SendPush: true,
		})
		recipientData := map[string]any{"reporte_id": reporteID.String(), "estado": estado}
		var hasDefense bool
		if err := repo.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM descargo WHERE reporte_id=$1 AND usuario_id=$2)`,
			reporteID, reportadoID).Scan(&hasDefense); err == nil && hasDefense {
			recipientData["notification_type"] = "defense_reviewed"
			recipientData["target_id"] = reporteID.String()
		}
		_ = s.Notify(ctx, contracts.NotifyCmd{
			UserID:   reportadoID,
			Category: "sancion",
			Title:    "Resolucion de reporte",
			Message:  "La revision del reporte asociado a tu viaje finalizo con estado " + estado + ".",
			Priority: "alta",
			Data:     recipientData,
			SendPush: true,
		})
		_, _ = s.DispatchQueuedReports(ctx)
	}

	return map[string]any{
		"id":     reporteID,
		"estado": estado,
	}, nil
}

func (r *Repository) reviewReport(ctx context.Context, reporteID, actor uuid.UUID, estado, conclusion, notaInterna string, reportanteOut, reportadoOut *uuid.UUID) error {
	isAdmin, err := r.userHasExactRole(ctx, r.pool, actor, "admin")
	if err != nil {
		return db.MapPgError(err)
	}

	return db.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var currentEstado string
		var invID, responsableID *uuid.UUID
		err := tx.QueryRow(ctx, `
			SELECT r.reportante_id, r.reportado_id, r.estado, i.id, i.responsable_id
			FROM reporte r
			LEFT JOIN investigacion i ON i.reporte_id = r.id
			WHERE r.id = $1
			FOR UPDATE OF r`, reporteID).Scan(reportanteOut, reportadoOut, &currentEstado, &invID, &responsableID)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("El reporte no existe.")
		}
		if err != nil {
			return db.MapPgError(err)
		}
		if currentEstado == "resuelto" || currentEstado == "archivado" {
			return httpx.Conflict("CONFLICT", "El reclamo ya fue cerrado.")
		}
		if !isAdmin && (responsableID == nil || *responsableID != actor) {
			return httpx.Forbidden("Este reclamo esta asignado a otro revisor.")
		}

		// Solo actualiza estado para respetar trg_reporte_inmutable sobre el contenido original.
		if _, err := tx.Exec(ctx, `UPDATE reporte SET estado = $2 WHERE id = $1`, reporteID, estado); err != nil {
			return db.MapPgError(err)
		}

		invEstado := mapReportToInvestigationState(estado)
		isFinal := estado == "resuelto" || estado == "archivado"
		if invID == nil {
			if _, err := tx.Exec(ctx, `
				INSERT INTO investigacion (reporte_id, responsable_id, estado, conclusion, finalizada_at, finalizada_manualmente)
				VALUES (
					$1, $2, $3, NULLIF($4, ''),
					CASE WHEN $5::boolean THEN NOW() ELSE NULL END,
					$5::boolean
				)`, reporteID, actor, invEstado, conclusion, isFinal); err != nil {
				return db.MapPgError(err)
			}
		} else {
			if _, err := tx.Exec(ctx, `
				UPDATE investigacion
				SET estado = $2,
				    responsable_id = COALESCE(responsable_id, $3),
				    conclusion = COALESCE(NULLIF($4, ''), conclusion),
				    finalizada_at = CASE WHEN $5::boolean THEN NOW() ELSE finalizada_at END,
				    finalizada_manualmente = CASE WHEN $5::boolean THEN TRUE ELSE finalizada_manualmente END
				WHERE id = $1`, *invID, invEstado, actor, conclusion, isFinal); err != nil {
				return db.MapPgError(err)
			}
		}

		if notaInterna != "" {
			if _, err := tx.Exec(ctx, `
				INSERT INTO reporte_comunicacion (reporte_id, autor_id, tipo, mensaje)
				VALUES ($1, $2, 'nota_interna', $3)`, reporteID, actor, notaInterna); err != nil {
				return db.MapPgError(err)
			}
		} else if conclusion != "" {
			if _, err := tx.Exec(ctx, `
				INSERT INTO reporte_comunicacion (reporte_id, autor_id, tipo, mensaje)
				VALUES ($1, $2, 'notificacion', $3)`, reporteID, actor, conclusion); err != nil {
				return db.MapPgError(err)
			}
		}
		return nil
	})
}

type assignedReportSummary struct {
	ID              uuid.UUID
	ViajeID         uuid.UUID
	ReservaID       uuid.UUID
	ReportanteID    uuid.UUID
	ReportadoID     uuid.UUID
	CategoriaNombre string
	Descripcion     string
	Estado          string
	CreatedAt       time.Time
}

func (s *Service) notifyReportAssignedAsync(summary assignedReportSummary, reviewerID uuid.UUID) {
	if s == nil || s.adminNotifier == nil || reviewerID == uuid.Nil {
		return
	}
	occurredAt := summary.CreatedAt
	if occurredAt.IsZero() {
		occurredAt = time.Now().UTC()
	}
	s.dispatchReportAlertAsync(reportAlertInput{
		ReportID:       summary.ID,
		ViajeID:        summary.ViajeID,
		ReservaID:      summary.ReservaID,
		ReportanteID:   summary.ReportanteID,
		ReportadoID:    summary.ReportadoID,
		Estado:         summary.Estado,
		Category:       summary.CategoriaNombre,
		Descripcion:    summary.Descripcion,
		OccurredAt:     occurredAt,
		ReviewerID:     &reviewerID,
		ExcludeUserIDs: nil,
		Unassigned:     false,
		EventType:      "reporte_asignado",
		SubjectPrefix:  "Reclamo asignado",
		TitlePrefix:    "Reclamo asignado",
		AssignmentText: "Asignado a trabajador",
	})
}

func (r *Repository) assignReport(ctx context.Context, reporteID uuid.UUID, reviewerID *uuid.UUID) (*assignedReportSummary, error) {
	var summary assignedReportSummary
	err := db.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var categoriaID uuid.UUID
		err := tx.QueryRow(ctx, `
			SELECT id, viaje_id, reserva_id, reportante_id, reportado_id, categoria_principal_id, descripcion, estado, created_at
			FROM reporte
			WHERE id = $1
			FOR UPDATE`, reporteID).Scan(
			&summary.ID, &summary.ViajeID, &summary.ReservaID, &summary.ReportanteID, &summary.ReportadoID,
			&categoriaID, &summary.Descripcion, &summary.Estado, &summary.CreatedAt,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("El reporte no existe.")
		}
		if err != nil {
			return db.MapPgError(err)
		}
		if summary.Estado == "resuelto" || summary.Estado == "archivado" {
			return httpx.Conflict("CONFLICT", "No puedes reasignar un reclamo cerrado.")
		}
		if categoriaID != uuid.Nil {
			_ = tx.QueryRow(ctx, `
				SELECT COALESCE(nombre, '')
				FROM categoria_reporte
				WHERE id = $1`, categoriaID).Scan(&summary.CategoriaNombre)
			summary.CategoriaNombre = strings.TrimSpace(summary.CategoriaNombre)
			if summary.CategoriaNombre == "" {
				summary.CategoriaNombre = categoriaID.String()
			}
		}
		if reviewerID != nil {
			if *reviewerID == summary.ReportanteID || *reviewerID == summary.ReportadoID {
				return httpx.BadRequest("Un involucrado en el reclamo no puede ser su revisor.")
			}
			eligible, err := r.isActiveSupportStaff(ctx, tx, *reviewerID)
			if err != nil {
				return db.MapPgError(err)
			}
			if !eligible {
				return httpx.BadRequest("El revisor destino debe estar activo y tener rol admin, moderador o soporte.")
			}
		}

		res, err := tx.Exec(ctx, `
			UPDATE investigacion
			SET responsable_id = $2
			WHERE reporte_id = $1`, reporteID, reviewerID)
		if err != nil {
			return db.MapPgError(err)
		}
		if res.RowsAffected() == 0 {
			if _, err := tx.Exec(ctx, `
				INSERT INTO investigacion (reporte_id, responsable_id, estado)
				VALUES ($1, $2, 'abierta')`, reporteID, reviewerID); err != nil {
				return db.MapPgError(err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &summary, nil
}
