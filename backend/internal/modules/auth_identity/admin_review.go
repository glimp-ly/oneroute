package authidentity

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type adminSummaryDTO struct {
	DNIPendientes             int                      `json:"dni_pendientes"`
	DNIAprobados              int                      `json:"dni_aprobados"`
	ConductorPendientes       int                      `json:"conductor_pendientes"`
	ConductorAprobados        int                      `json:"conductor_aprobados"`
	ConductorRechazados       int                      `json:"conductor_rechazados"`
	TotalUsuarios             int                      `json:"total_usuarios"`
	MisConductoresPendientes  int                      `json:"mis_conductores_pendientes"`
	MisDNIPendientes          int                      `json:"mis_dni_pendientes"`
	MisReportesPendientes     int                      `json:"mis_reportes_pendientes"`
	ColaConductoresSinAsignar int                      `json:"cola_conductores_sin_asignar"`
	ColaDNISinAsignar         int                      `json:"cola_dni_sin_asignar"`
	ColaReportesSinAsignar    int                      `json:"cola_reportes_sin_asignar"`
	ReportesPendientes        int                      `json:"reportes_pendientes"`
	ReportesResueltos         int                      `json:"reportes_resueltos"`
	TicketsPendientes         int                      `json:"tickets_pendientes"`
	MisTicketsPendientes      int                      `json:"mis_tickets_pendientes"`
	ColaTicketsSinAsignar     int                      `json:"cola_tickets_sin_asignar"`
	TicketsResueltos          int                      `json:"tickets_resueltos"`
	MiDisponibilidad          *reviewerAvailabilityDTO `json:"mi_disponibilidad,omitempty"`
}

type adminAssigneeDTO struct {
	UsuarioID  uuid.UUID  `json:"usuario_id"`
	Nombres    string     `json:"nombres"`
	Apellidos  string     `json:"apellidos"`
	Correo     string     `json:"correo"`
	AsignadoAt *time.Time `json:"asignado_at,omitempty"`
}

type adminApplicantDTO struct {
	UsuarioID   uuid.UUID `json:"usuario_id"`
	Nombres     string    `json:"nombres"`
	Apellidos   string    `json:"apellidos"`
	Correo      string    `json:"correo"`
	Telefono    string    `json:"telefono"`
	FotoPerfil  string    `json:"foto_perfil"`
	Verificado  bool      `json:"identidad_verificada"`
	RegistradoA time.Time `json:"registrado_at"`
}

type adminIdentityRequestDTO struct {
	ID                  uuid.UUID         `json:"id"`
	Estado              string            `json:"estado"`
	TipoDocumento       string            `json:"tipo_documento"`
	NumeroDocumento     string            `json:"numero_documento"`
	ReferenciaProveedor *string           `json:"referencia_proveedor,omitempty"`
	MotivoRechazo       *string           `json:"motivo_rechazo,omitempty"`
	CreatedAt           time.Time         `json:"created_at"`
	VerificadoAt        *time.Time        `json:"verificado_at,omitempty"`
	AsignadoA           *adminAssigneeDTO `json:"asignado_a,omitempty"`
	Solicitante         adminApplicantDTO `json:"solicitante"`
	Documentos          []docStatus       `json:"documentos"`
}

type adminVehicleDTO struct {
	ID                 uuid.UUID `json:"id"`
	Placa              string    `json:"placa"`
	Marca              string    `json:"marca"`
	Modelo             string    `json:"modelo"`
	Anio               *int      `json:"anio,omitempty"`
	Color              *string   `json:"color,omitempty"`
	CapacidadPasajeros int       `json:"capacidad_pasajeros"`
	Estado             string    `json:"estado"`
}

type adminDriverIdentitySummaryDTO struct {
	ID                  uuid.UUID   `json:"id"`
	Estado              string      `json:"estado"`
	NumeroDocumento     string      `json:"numero_documento"`
	ReferenciaProveedor *string     `json:"referencia_proveedor,omitempty"`
	Documentos          []docStatus `json:"documentos"`
}

type adminDriverRequestDTO struct {
	ID            uuid.UUID                      `json:"id"`
	Estado        string                         `json:"estado"`
	Observaciones *string                        `json:"observaciones,omitempty"`
	PresentadoAt  time.Time                      `json:"presentado_at"`
	RevisadoAt    *time.Time                     `json:"revisado_at,omitempty"`
	AsignadoA     *adminAssigneeDTO              `json:"asignado_a,omitempty"`
	Solicitante   adminApplicantDTO              `json:"solicitante"`
	Vehiculo      *adminVehicleDTO               `json:"vehiculo,omitempty"`
	Identidad     *adminDriverIdentitySummaryDTO `json:"identidad,omitempty"`
	Documentos    []docStatus                    `json:"documentos"`
}

type adminIdentityDocumentsDTO struct {
	Documentos []docStatus `json:"documentos"`
}

type adminDriverDocumentsDTO struct {
	Documentos          []docStatus `json:"documentos"`
	IdentidadDocumentos []docStatus `json:"identidad_documentos"`
}

type adminReviewReader interface {
	listAdminIdentityRequests(ctx context.Context, statuses []string, scope string, actor uuid.UUID) ([]adminIdentityRequestDTO, error)
	listAdminDriverRequests(ctx context.Context, statuses []string, scope string, actor uuid.UUID) ([]adminDriverRequestDTO, error)
	getAdminIdentityRequestDocuments(ctx context.Context, id, actor uuid.UUID) (*adminIdentityDocumentsDTO, error)
	getAdminDriverRequestDocuments(ctx context.Context, solicitudID, actor uuid.UUID) (*adminDriverDocumentsDTO, error)
}

const (
	adminIdentityDocsBatchSQL = `
		SELECT verificacion_identidad_id, id, tipo_documento, estado, archivo_cifrado
		FROM documento_privado
		WHERE verificacion_identidad_id = ANY($1)
		ORDER BY created_at, id`

	adminDriverDocsBatchSQL = `
		SELECT solicitud_conductor_id, id, tipo, estado, archivo_cifrado
		FROM documento_conductor
		WHERE solicitud_conductor_id = ANY($1)
		ORDER BY created_at, id`

	adminDriverLatestIdentityBatchSQL = `
		SELECT DISTINCT ON (usuario_id) id, usuario_id, estado, numero_documento, referencia_proveedor
		FROM verificacion_identidad
		WHERE usuario_id = ANY($1)
		ORDER BY usuario_id, created_at DESC, id DESC`

	adminSummarySQL = `
		WITH vi_stats AS (
			SELECT
				COUNT(*) FILTER (WHERE estado IN ('pendiente', 'en_revision')) AS dni_pendientes,
				COUNT(*) FILTER (WHERE estado = 'aprobado') AS dni_aprobados,
				COUNT(*) FILTER (WHERE estado IN ('pendiente', 'en_revision') AND asignado_a = $1) AS mis_dni_pendientes,
				COUNT(*) FILTER (WHERE estado IN ('pendiente', 'en_revision') AND asignado_a IS NULL) AS cola_dni_sin_asignar
			FROM verificacion_identidad
		),
		sc_stats AS (
			SELECT
				COUNT(*) FILTER (WHERE estado IN ('pendiente', 'en_revision')) AS conductor_pendientes,
				COUNT(*) FILTER (WHERE estado = 'aprobado') AS conductor_aprobados,
				COUNT(*) FILTER (WHERE estado = 'rechazado') AS conductor_rechazados,
				COUNT(*) FILTER (WHERE estado IN ('pendiente', 'en_revision') AND asignado_a = $1) AS mis_conductores_pendientes,
				COUNT(*) FILTER (WHERE estado IN ('pendiente', 'en_revision') AND asignado_a IS NULL) AS cola_conductores_sin_asignar
			FROM solicitud_conductor
		),
		inv_stats AS (
			SELECT
				COUNT(*) FILTER (WHERE estado IN ('abierta', 'en_proceso') AND responsable_id = $1) AS mis_reportes_pendientes,
				COUNT(*) FILTER (WHERE estado IN ('abierta', 'en_proceso') AND responsable_id IS NULL) AS cola_reportes_sin_asignar
			FROM investigacion
		),
		rep_stats AS (
			SELECT
				COUNT(*) FILTER (WHERE estado IN ('recibido', 'en_revision', 'esperando_descargo')) AS reportes_pendientes,
				COUNT(*) FILTER (WHERE estado IN ('resuelto', 'archivado')) AS reportes_resueltos
			FROM reporte
		),
		ticket_stats AS (
			SELECT
				COUNT(*) FILTER (WHERE estado IN ('abierto', 'en_proceso', 'esperando_usuario')) AS tickets_pendientes,
				COUNT(*) FILTER (WHERE estado IN ('abierto', 'en_proceso', 'esperando_usuario') AND asignado_a = $1) AS mis_tickets_pendientes,
				COUNT(*) FILTER (WHERE estado IN ('abierto', 'en_proceso', 'esperando_usuario') AND asignado_a IS NULL) AS cola_tickets_sin_asignar,
				COUNT(*) FILTER (WHERE estado IN ('resuelto', 'cerrado')) AS tickets_resueltos
			FROM ticket_soporte
		),
		usr_stats AS (
			SELECT
				COUNT(*) FILTER (WHERE estado = 'activo') AS total_usuarios
			FROM usuario
		)
		SELECT
			vi_stats.dni_pendientes,
			vi_stats.dni_aprobados,
			sc_stats.conductor_pendientes,
			sc_stats.conductor_aprobados,
			sc_stats.conductor_rechazados,
			usr_stats.total_usuarios,
			sc_stats.mis_conductores_pendientes,
			vi_stats.mis_dni_pendientes,
			inv_stats.mis_reportes_pendientes,
			sc_stats.cola_conductores_sin_asignar,
			vi_stats.cola_dni_sin_asignar,
			inv_stats.cola_reportes_sin_asignar,
			rep_stats.reportes_pendientes,
			rep_stats.reportes_resueltos,
			ticket_stats.tickets_pendientes,
			ticket_stats.mis_tickets_pendientes,
			ticket_stats.cola_tickets_sin_asignar,
			ticket_stats.tickets_resueltos
		FROM vi_stats, sc_stats, inv_stats, rep_stats, ticket_stats, usr_stats`
)

func normalizeAdminStatusFilter(raw string) ([]string, error) {
	clean := strings.ToLower(strings.TrimSpace(raw))
	switch clean {
	case "", "pendiente":
		return []string{"pendiente", "en_revision"}, nil
	case "en_revision":
		return []string{"en_revision"}, nil
	case "aprobado":
		return []string{"aprobado"}, nil
	case "rechazado":
		return []string{"rechazado"}, nil
	case "todos":
		return []string{"pendiente", "en_revision", "aprobado", "rechazado"}, nil
	default:
		return nil, httpx.BadRequest("Filtro de estado invalido.")
	}
}

func normalizeAdminScope(raw string) (string, error) {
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

func (h *Handler) requireDNIForDriverApply(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			httpx.WriteError(w, httpx.Unauthorized("Token de autorizacion requerido."))
			return
		}
		if h.service == nil || h.service.repo == nil || h.service.repo.pool == nil {
			httpx.WriteError(w, unavailable())
			return
		}
		allowed, err := h.service.repo.hasSubmittedOrVerifiedDNI(r.Context(), userID)
		if err != nil {
			httpx.WriteError(w, httpx.Internal(err))
			return
		}
		if !allowed {
			httpx.WriteError(w, httpx.IdentityNotVerified(""))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (r *Repository) hasSubmittedOrVerifiedDNI(ctx context.Context, userID uuid.UUID) (bool, error) {
	var allowed bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM usuario u
			WHERE u.id=$1 AND (
				u.identidad_verificada=true
				OR EXISTS(
					SELECT 1 FROM verificacion_identidad vi
					WHERE vi.usuario_id=u.id AND vi.estado IN ('pendiente','en_revision','aprobado')
				)
			)
		)`, userID).Scan(&allowed)
	return allowed, err
}

func (h *Handler) adminSummary(w http.ResponseWriter, r *http.Request) {
	if h.service == nil || h.service.repo == nil || h.service.repo.pool == nil {
		httpx.WriteError(w, unavailable())
		return
	}
	actor, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("Token de autorizacion requerido."))
		return
	}
	data, err := h.service.repo.getAdminSummary(r.Context(), actor)
	respond(w, data, err)
}

func (h *Handler) listAdminIdentityRequests(w http.ResponseWriter, r *http.Request) {
	if h.service == nil || h.service.repo == nil || h.service.repo.pool == nil {
		httpx.WriteError(w, unavailable())
		return
	}
	statuses, err := normalizeAdminStatusFilter(r.URL.Query().Get("estado"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	scope, err := normalizeAdminScope(r.URL.Query().Get("scope"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	actor, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("Token de autorizacion requerido."))
		return
	}
	if scope != "mine" {
		isAdmin, roleErr := h.service.repo.userHasRole(r.Context(), h.service.repo.pool, actor, "admin")
		if roleErr != nil {
			httpx.WriteError(w, roleErr)
			return
		}
		if !isAdmin {
			httpx.WriteError(w, httpx.Forbidden("Solo un administrador puede consultar solicitudes fuera de su cola asignada."))
			return
		}
	}
	data, err := h.service.listAdminIdentityRequests(r.Context(), statuses, scope, actor)
	respond(w, data, err)
}

func (h *Handler) listAdminDriverRequests(w http.ResponseWriter, r *http.Request) {
	if h.service == nil || h.service.repo == nil || h.service.repo.pool == nil {
		httpx.WriteError(w, unavailable())
		return
	}
	statuses, err := normalizeAdminStatusFilter(r.URL.Query().Get("estado"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	scope, err := normalizeAdminScope(r.URL.Query().Get("scope"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	actor, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("Token de autorizacion requerido."))
		return
	}
	if scope != "mine" {
		isAdmin, roleErr := h.service.repo.userHasRole(r.Context(), h.service.repo.pool, actor, "admin")
		if roleErr != nil {
			httpx.WriteError(w, roleErr)
			return
		}
		if !isAdmin {
			httpx.WriteError(w, httpx.Forbidden("Solo un administrador puede consultar solicitudes fuera de su cola asignada."))
			return
		}
	}
	data, err := h.service.listAdminDriverRequests(r.Context(), statuses, scope, actor)
	respond(w, data, err)
}

func (h *Handler) getAdminIdentityRequestDocuments(w http.ResponseWriter, r *http.Request) {
	if h.service == nil || h.service.repo == nil || h.service.repo.pool == nil {
		httpx.WriteError(w, unavailable())
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("Identificador de verificacion invalido."))
		return
	}
	actor, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("Token de autorizacion requerido."))
		return
	}
	data, err := h.service.getAdminIdentityRequestDocuments(r.Context(), id, actor)
	respond(w, data, err)
}

func (h *Handler) getAdminDriverRequestDocuments(w http.ResponseWriter, r *http.Request) {
	if h.service == nil || h.service.repo == nil || h.service.repo.pool == nil {
		httpx.WriteError(w, unavailable())
		return
	}
	solicitudID, err := uuid.Parse(chi.URLParam(r, "solicitud_id"))
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("Identificador de solicitud invalido."))
		return
	}
	actor, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("Token de autorizacion requerido."))
		return
	}
	data, err := h.service.getAdminDriverRequestDocuments(r.Context(), solicitudID, actor)
	respond(w, data, err)
}

func (r *Repository) getAdminSummary(ctx context.Context, actor uuid.UUID) (*adminSummaryDTO, error) {
	var out adminSummaryDTO
	err := r.pool.QueryRow(ctx, adminSummarySQL, actor).Scan(
		&out.DNIPendientes,
		&out.DNIAprobados,
		&out.ConductorPendientes,
		&out.ConductorAprobados,
		&out.ConductorRechazados,
		&out.TotalUsuarios,
		&out.MisConductoresPendientes,
		&out.MisDNIPendientes,
		&out.MisReportesPendientes,
		&out.ColaConductoresSinAsignar,
		&out.ColaDNISinAsignar,
		&out.ColaReportesSinAsignar,
		&out.ReportesPendientes,
		&out.ReportesResueltos,
		&out.TicketsPendientes,
		&out.MisTicketsPendientes,
		&out.ColaTicketsSinAsignar,
		&out.TicketsResueltos,
	)
	if err != nil {
		return nil, err
	}
	avail, availErr := r.getReviewerAvailability(ctx, actor)
	if availErr == nil {
		out.MiDisponibilidad = avail
	}
	return &out, nil
}

func clearDocURLs(docs []docStatus) {
	for i := range docs {
		docs[i].URL = ""
	}
}

func (s *Service) signOptionalDocs(ctx context.Context, docs []docStatus, preferInline bool) {
	var inlineStore storage.InlinePresignedStorage
	if preferInline && s.storage != nil {
		inlineStore, _ = s.storage.(storage.InlinePresignedStorage)
	}
	for i := range docs {
		if docs[i].URL == "" || strings.HasPrefix(docs[i].URL, "http://") || strings.HasPrefix(docs[i].URL, "https://") {
			continue
		}
		if s.storage == nil {
			docs[i].URL = ""
			continue
		}
		filename := downloadFilenameForDoc(docs[i].ID, docs[i].URL)
		var (
			signed string
			err    error
		)
		if inlineStore != nil {
			signed, err = inlineStore.GeneratePresignedInlineURL(ctx, docs[i].URL, filename, 5*time.Minute)
		} else {
			signed, err = s.storage.GeneratePresignedDownloadURL(ctx, docs[i].URL, filename, 5*time.Minute)
		}
		if err == nil && signed != "" {
			docs[i].URL = signed
		} else {
			docs[i].URL = ""
		}
	}
}

func (s *Service) signOptionalDownloads(ctx context.Context, docs []docStatus) {
	s.signOptionalDocs(ctx, docs, false)
}

func (s *Service) listAdminIdentityRequests(ctx context.Context, statuses []string, scope string, actor uuid.UUID) ([]adminIdentityRequestDTO, error) {
	return s.listAdminIdentityRequestsWithReader(ctx, s.repo, statuses, scope, actor)
}

func (s *Service) listAdminIdentityRequestsWithReader(ctx context.Context, reader adminReviewReader, statuses []string, scope string, actor uuid.UUID) ([]adminIdentityRequestDTO, error) {
	items, err := reader.listAdminIdentityRequests(ctx, statuses, scope, actor)
	if err != nil {
		return nil, err
	}
	for i := range items {
		clearDocURLs(items[i].Documentos)
	}
	return items, nil
}

func (s *Service) listAdminDriverRequests(ctx context.Context, statuses []string, scope string, actor uuid.UUID) ([]adminDriverRequestDTO, error) {
	return s.listAdminDriverRequestsWithReader(ctx, s.repo, statuses, scope, actor)
}

func (s *Service) listAdminDriverRequestsWithReader(ctx context.Context, reader adminReviewReader, statuses []string, scope string, actor uuid.UUID) ([]adminDriverRequestDTO, error) {
	items, err := reader.listAdminDriverRequests(ctx, statuses, scope, actor)
	if err != nil {
		return nil, err
	}
	for i := range items {
		clearDocURLs(items[i].Documentos)
		if items[i].Identidad != nil {
			clearDocURLs(items[i].Identidad.Documentos)
		}
	}
	return items, nil
}

func (s *Service) getAdminIdentityRequestDocuments(ctx context.Context, id, actor uuid.UUID) (*adminIdentityDocumentsDTO, error) {
	return s.getAdminIdentityRequestDocumentsWithReader(ctx, s.repo, id, actor)
}

func (s *Service) getAdminIdentityRequestDocumentsWithReader(ctx context.Context, reader adminReviewReader, id, actor uuid.UUID) (*adminIdentityDocumentsDTO, error) {
	out, err := reader.getAdminIdentityRequestDocuments(ctx, id, actor)
	if err != nil {
		return nil, err
	}
	if out.Documentos == nil {
		out.Documentos = make([]docStatus, 0)
	}
	s.signOptionalDocs(ctx, out.Documentos, true)
	return out, nil
}

func (s *Service) getAdminDriverRequestDocuments(ctx context.Context, solicitudID, actor uuid.UUID) (*adminDriverDocumentsDTO, error) {
	return s.getAdminDriverRequestDocumentsWithReader(ctx, s.repo, solicitudID, actor)
}

func (s *Service) getAdminDriverRequestDocumentsWithReader(ctx context.Context, reader adminReviewReader, solicitudID, actor uuid.UUID) (*adminDriverDocumentsDTO, error) {
	out, err := reader.getAdminDriverRequestDocuments(ctx, solicitudID, actor)
	if err != nil {
		return nil, err
	}
	if out.Documentos == nil {
		out.Documentos = make([]docStatus, 0)
	}
	if out.IdentidadDocumentos == nil {
		out.IdentidadDocumentos = make([]docStatus, 0)
	}
	s.signOptionalDocs(ctx, out.Documentos, true)
	s.signOptionalDocs(ctx, out.IdentidadDocumentos, true)
	return out, nil
}

func buildAssignee(id *uuid.UUID, nombres, apellidos, correo *string, asignadoAt *time.Time) *adminAssigneeDTO {
	if id == nil {
		return nil
	}
	return &adminAssigneeDTO{
		UsuarioID:  *id,
		Nombres:    ptrString(nombres),
		Apellidos:  ptrString(apellidos),
		Correo:     ptrString(correo),
		AsignadoAt: asignadoAt,
	}
}

func (r *Repository) listAdminIdentityRequests(ctx context.Context, statuses []string, scope string, actor uuid.UUID) ([]adminIdentityRequestDTO, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT vi.id, vi.estado, vi.tipo_documento, vi.numero_documento, vi.referencia_proveedor, vi.motivo_rechazo,
		       vi.created_at, vi.verificado_at,
		       a.id, a.nombres, a.apellidos, a.correo, vi.asignado_at,
		       u.id, u.nombres, u.apellidos, u.correo, COALESCE(u.telefono,''), COALESCE(u.foto_perfil,''),
		       u.identidad_verificada, u.created_at
		FROM verificacion_identidad vi
		JOIN usuario u ON u.id = vi.usuario_id
		LEFT JOIN usuario a ON a.id = vi.asignado_a
		WHERE vi.estado = ANY($1)
		  AND (
		      $2::text = 'all'
		      OR ($2::text = 'mine' AND vi.asignado_a = $3)
		      OR ($2::text = 'unassigned' AND vi.asignado_a IS NULL)
		  )
		ORDER BY vi.created_at DESC, vi.id DESC
		LIMIT 100`, statuses, scope, actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]adminIdentityRequestDTO, 0)
	idxByID := make(map[uuid.UUID]int)
	ids := make([]uuid.UUID, 0)
	for rows.Next() {
		var item adminIdentityRequestDTO
		var aID *uuid.UUID
		var aNombres, aApellidos, aCorreo *string
		var aAt *time.Time
		if err := rows.Scan(
			&item.ID, &item.Estado, &item.TipoDocumento, &item.NumeroDocumento, &item.ReferenciaProveedor, &item.MotivoRechazo,
			&item.CreatedAt, &item.VerificadoAt,
			&aID, &aNombres, &aApellidos, &aCorreo, &aAt,
			&item.Solicitante.UsuarioID, &item.Solicitante.Nombres, &item.Solicitante.Apellidos,
			&item.Solicitante.Correo, &item.Solicitante.Telefono, &item.Solicitante.FotoPerfil,
			&item.Solicitante.Verificado, &item.Solicitante.RegistradoA,
		); err != nil {
			return nil, err
		}
		item.AsignadoA = buildAssignee(aID, aNombres, aApellidos, aCorreo, aAt)
		item.Documentos = make([]docStatus, 0)
		idxByID[item.ID] = len(items)
		ids = append(ids, item.ID)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return items, nil
	}

	docRows, err := r.pool.Query(ctx, adminIdentityDocsBatchSQL, ids)
	if err != nil {
		return nil, err
	}
	defer docRows.Close()

	for docRows.Next() {
		var verifID uuid.UUID
		var d docStatus
		if err := docRows.Scan(&verifID, &d.ID, &d.Tipo, &d.Estado, &d.URL); err != nil {
			return nil, err
		}
		if idx, ok := idxByID[verifID]; ok {
			items[idx].Documentos = append(items[idx].Documentos, d)
		}
	}
	if err := docRows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func (r *Repository) listAdminDriverRequests(ctx context.Context, statuses []string, scope string, actor uuid.UUID) ([]adminDriverRequestDTO, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT s.id, s.estado, s.observaciones, s.presentado_at, s.revisado_at,
		       a.id, a.nombres, a.apellidos, a.correo, s.asignado_at,
		       u.id, u.nombres, u.apellidos, u.correo, COALESCE(u.telefono,''), COALESCE(u.foto_perfil,''),
		       u.identidad_verificada, u.created_at,
		       v.id, v.placa, v.marca, v.modelo, v.anio, v.color, v.capacidad_pasajeros, v.estado
		FROM solicitud_conductor s
		JOIN usuario u ON u.id = s.usuario_id
		LEFT JOIN usuario a ON a.id = s.asignado_a
		LEFT JOIN vehiculo v ON v.id = s.vehiculo_id
		WHERE s.estado = ANY($1)
		  AND (
		      $2::text = 'all'
		      OR ($2::text = 'mine' AND s.asignado_a = $3)
		      OR ($2::text = 'unassigned' AND s.asignado_a IS NULL)
		  )
		ORDER BY s.presentado_at DESC, s.id DESC
		LIMIT 100`, statuses, scope, actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]adminDriverRequestDTO, 0)
	idxBySolicitudID := make(map[uuid.UUID]int)
	solicitudIDs := make([]uuid.UUID, 0)
	indicesByUserID := make(map[uuid.UUID][]int)
	userIDs := make([]uuid.UUID, 0)

	for rows.Next() {
		var item adminDriverRequestDTO
		var aID *uuid.UUID
		var aNombres, aApellidos, aCorreo *string
		var aAt *time.Time
		var vID *uuid.UUID
		var placa, marca, modelo, vEstado *string
		var anio *int
		var color *string
		var capacidad *int
		if err := rows.Scan(
			&item.ID, &item.Estado, &item.Observaciones, &item.PresentadoAt, &item.RevisadoAt,
			&aID, &aNombres, &aApellidos, &aCorreo, &aAt,
			&item.Solicitante.UsuarioID, &item.Solicitante.Nombres, &item.Solicitante.Apellidos,
			&item.Solicitante.Correo, &item.Solicitante.Telefono, &item.Solicitante.FotoPerfil,
			&item.Solicitante.Verificado, &item.Solicitante.RegistradoA,
			&vID, &placa, &marca, &modelo, &anio, &color, &capacidad, &vEstado,
		); err != nil {
			return nil, err
		}
		item.AsignadoA = buildAssignee(aID, aNombres, aApellidos, aCorreo, aAt)
		if vID != nil {
			item.Vehiculo = &adminVehicleDTO{
				ID:                 *vID,
				Placa:              ptrString(placa),
				Marca:              ptrString(marca),
				Modelo:             ptrString(modelo),
				Anio:               anio,
				Color:              color,
				CapacidadPasajeros: ptrInt(capacidad),
				Estado:             ptrString(vEstado),
			}
		}
		item.Documentos = make([]docStatus, 0)
		idx := len(items)
		idxBySolicitudID[item.ID] = idx
		solicitudIDs = append(solicitudIDs, item.ID)
		if _, seen := indicesByUserID[item.Solicitante.UsuarioID]; !seen {
			userIDs = append(userIDs, item.Solicitante.UsuarioID)
		}
		indicesByUserID[item.Solicitante.UsuarioID] = append(indicesByUserID[item.Solicitante.UsuarioID], idx)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(solicitudIDs) == 0 {
		return items, nil
	}

	docRows, err := r.pool.Query(ctx, adminDriverDocsBatchSQL, solicitudIDs)
	if err != nil {
		return nil, err
	}
	for docRows.Next() {
		var solID uuid.UUID
		var d docStatus
		if err := docRows.Scan(&solID, &d.ID, &d.Tipo, &d.Estado, &d.URL); err != nil {
			docRows.Close()
			return nil, err
		}
		if idx, ok := idxBySolicitudID[solID]; ok {
			items[idx].Documentos = append(items[idx].Documentos, d)
		}
	}
	docErr := docRows.Err()
	docRows.Close()
	if docErr != nil {
		return nil, docErr
	}

	idRows, err := r.pool.Query(ctx, adminDriverLatestIdentityBatchSQL, userIDs)
	if err != nil {
		return nil, err
	}
	verifIDs := make([]uuid.UUID, 0)
	indicesByVerifID := make(map[uuid.UUID][]int)
	for idRows.Next() {
		var viID, userID uuid.UUID
		var estado, numDoc string
		var refProveedor *string
		if err := idRows.Scan(&viID, &userID, &estado, &numDoc, &refProveedor); err != nil {
			idRows.Close()
			return nil, err
		}
		verifIDs = append(verifIDs, viID)
		for _, idx := range indicesByUserID[userID] {
			items[idx].Identidad = &adminDriverIdentitySummaryDTO{
				ID:                  viID,
				Estado:              estado,
				NumeroDocumento:     numDoc,
				ReferenciaProveedor: refProveedor,
				Documentos:          make([]docStatus, 0),
			}
			indicesByVerifID[viID] = append(indicesByVerifID[viID], idx)
		}
	}
	idErr := idRows.Err()
	idRows.Close()
	if idErr != nil {
		return nil, idErr
	}

	if len(verifIDs) > 0 {
		privRows, err := r.pool.Query(ctx, adminIdentityDocsBatchSQL, verifIDs)
		if err != nil {
			return nil, err
		}
		for privRows.Next() {
			var viID uuid.UUID
			var d docStatus
			if err := privRows.Scan(&viID, &d.ID, &d.Tipo, &d.Estado, &d.URL); err != nil {
				privRows.Close()
				return nil, err
			}
			for _, idx := range indicesByVerifID[viID] {
				if items[idx].Identidad != nil {
					items[idx].Identidad.Documentos = append(items[idx].Identidad.Documentos, d)
				}
			}
		}
		privErr := privRows.Err()
		privRows.Close()
		if privErr != nil {
			return nil, privErr
		}
	}

	return items, nil
}

func (r *Repository) authorizeAssignedRequestAccess(ctx context.Context, asignadoA *uuid.UUID, actor uuid.UUID) error {
	if asignadoA != nil && *asignadoA == actor {
		return nil
	}
	isAdmin, err := r.userHasRole(ctx, r.pool, actor, "admin")
	if err != nil {
		return err
	}
	if !isAdmin {
		return httpx.Forbidden("Esta solicitud esta asignada a otro revisor.")
	}
	return nil
}

func (r *Repository) getAdminIdentityRequestDocuments(ctx context.Context, id, actor uuid.UUID) (*adminIdentityDocumentsDTO, error) {
	var asignadoA *uuid.UUID
	err := r.pool.QueryRow(ctx, `
		SELECT asignado_a
		FROM verificacion_identidad
		WHERE id = $1`, id).Scan(&asignadoA)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.NotFound("Solicitud de verificacion no encontrada.")
	}
	if err != nil {
		return nil, err
	}
	if err := r.authorizeAssignedRequestAccess(ctx, asignadoA, actor); err != nil {
		return nil, err
	}

	rows, err := r.pool.Query(ctx, `
		SELECT id, tipo_documento, estado, archivo_cifrado
		FROM documento_privado
		WHERE verificacion_identidad_id = $1
		ORDER BY created_at, id`, id)
	if err != nil {
		return nil, err
	}
	docs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[docStatus])
	if err != nil {
		return nil, err
	}
	if docs == nil {
		docs = make([]docStatus, 0)
	}
	return &adminIdentityDocumentsDTO{Documentos: docs}, nil
}

func (r *Repository) getAdminDriverRequestDocuments(ctx context.Context, solicitudID, actor uuid.UUID) (*adminDriverDocumentsDTO, error) {
	var userID uuid.UUID
	var asignadoA *uuid.UUID
	err := r.pool.QueryRow(ctx, `
		SELECT usuario_id, asignado_a
		FROM solicitud_conductor
		WHERE id = $1`, solicitudID).Scan(&userID, &asignadoA)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.NotFound("Solicitud de conductor no encontrada.")
	}
	if err != nil {
		return nil, err
	}
	if err := r.authorizeAssignedRequestAccess(ctx, asignadoA, actor); err != nil {
		return nil, err
	}

	driverRows, err := r.pool.Query(ctx, `
		SELECT id, tipo, estado, archivo_cifrado
		FROM documento_conductor
		WHERE solicitud_conductor_id = $1
		ORDER BY created_at, id`, solicitudID)
	if err != nil {
		return nil, err
	}
	driverDocs, err := pgx.CollectRows(driverRows, pgx.RowToStructByPos[docStatus])
	if err != nil {
		return nil, err
	}
	if driverDocs == nil {
		driverDocs = make([]docStatus, 0)
	}

	identidadDocs := make([]docStatus, 0)
	var verifID uuid.UUID
	verifErr := r.pool.QueryRow(ctx, `
		SELECT id
		FROM verificacion_identidad
		WHERE usuario_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT 1`, userID).Scan(&verifID)
	if verifErr != nil && !errors.Is(verifErr, pgx.ErrNoRows) {
		return nil, verifErr
	}
	if verifErr == nil {
		privRows, err := r.pool.Query(ctx, `
			SELECT id, tipo_documento, estado, archivo_cifrado
			FROM documento_privado
			WHERE verificacion_identidad_id = $1
			ORDER BY created_at, id`, verifID)
		if err != nil {
			return nil, err
		}
		identidadDocs, err = pgx.CollectRows(privRows, pgx.RowToStructByPos[docStatus])
		if err != nil {
			return nil, err
		}
		if identidadDocs == nil {
			identidadDocs = make([]docStatus, 0)
		}
	}

	return &adminDriverDocumentsDTO{
		Documentos:          driverDocs,
		IdentidadDocumentos: identidadDocs,
	}, nil
}

func ptrString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func ptrInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}
