package authidentity

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/google/uuid"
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
	ID              uuid.UUID         `json:"id"`
	Estado          string            `json:"estado"`
	TipoDocumento   string            `json:"tipo_documento"`
	NumeroDocumento string            `json:"numero_documento"`
	MotivoRechazo   *string           `json:"motivo_rechazo,omitempty"`
	CreatedAt       time.Time         `json:"created_at"`
	VerificadoAt    *time.Time        `json:"verificado_at,omitempty"`
	AsignadoA       *adminAssigneeDTO `json:"asignado_a,omitempty"`
	Solicitante     adminApplicantDTO `json:"solicitante"`
	Documentos      []docStatus       `json:"documentos"`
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
	ID              uuid.UUID   `json:"id"`
	Estado          string      `json:"estado"`
	NumeroDocumento string      `json:"numero_documento"`
	Documentos      []docStatus `json:"documentos"`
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

func (r *Repository) getAdminSummary(ctx context.Context, actor uuid.UUID) (*adminSummaryDTO, error) {
	var out adminSummaryDTO
	err := r.pool.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*) FROM verificacion_identidad WHERE estado IN ('pendiente','en_revision')),
			(SELECT COUNT(*) FROM verificacion_identidad WHERE estado='aprobado'),
			(SELECT COUNT(*) FROM solicitud_conductor WHERE estado IN ('pendiente','en_revision')),
			(SELECT COUNT(*) FROM solicitud_conductor WHERE estado='aprobado'),
			(SELECT COUNT(*) FROM solicitud_conductor WHERE estado='rechazado'),
			(SELECT COUNT(*) FROM usuario WHERE estado='activo'),
			(SELECT COUNT(*) FROM solicitud_conductor WHERE estado IN ('pendiente','en_revision') AND asignado_a=$1),
			(SELECT COUNT(*) FROM verificacion_identidad WHERE estado IN ('pendiente','en_revision') AND asignado_a=$1),
			(SELECT COUNT(*) FROM investigacion WHERE estado IN ('abierta','en_proceso') AND responsable_id=$1),
			(SELECT COUNT(*) FROM solicitud_conductor WHERE estado IN ('pendiente','en_revision') AND asignado_a IS NULL),
			(SELECT COUNT(*) FROM verificacion_identidad WHERE estado IN ('pendiente','en_revision') AND asignado_a IS NULL),
			(SELECT COUNT(*) FROM investigacion WHERE estado IN ('abierta','en_proceso') AND responsable_id IS NULL),
			(SELECT COUNT(*) FROM reporte WHERE estado IN ('recibido','en_revision','esperando_descargo')),
			(SELECT COUNT(*) FROM reporte WHERE estado IN ('resuelto','archivado'))`, actor).Scan(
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

func (s *Service) signOptionalDownloads(ctx context.Context, docs []docStatus) {
	if s.storage == nil {
		return
	}
	for i := range docs {
		if docs[i].URL == "" || strings.HasPrefix(docs[i].URL, "http://") || strings.HasPrefix(docs[i].URL, "https://") {
			continue
		}
		filename := downloadFilenameForDoc(docs[i].ID, docs[i].URL)
		signed, err := s.storage.GeneratePresignedDownloadURL(ctx, docs[i].URL, filename, 5*time.Minute)
		if err == nil && signed != "" {
			docs[i].URL = signed
		}
	}
}

func (s *Service) listAdminIdentityRequests(ctx context.Context, statuses []string, scope string, actor uuid.UUID) ([]adminIdentityRequestDTO, error) {
	items, err := s.repo.listAdminIdentityRequests(ctx, statuses, scope, actor)
	if err != nil {
		return nil, err
	}
	for i := range items {
		s.signOptionalDownloads(ctx, items[i].Documentos)
	}
	return items, nil
}

func (s *Service) listAdminDriverRequests(ctx context.Context, statuses []string, scope string, actor uuid.UUID) ([]adminDriverRequestDTO, error) {
	items, err := s.repo.listAdminDriverRequests(ctx, statuses, scope, actor)
	if err != nil {
		return nil, err
	}
	for i := range items {
		s.signOptionalDownloads(ctx, items[i].Documentos)
		if items[i].Identidad != nil {
			s.signOptionalDownloads(ctx, items[i].Identidad.Documentos)
		}
	}
	return items, nil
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
		SELECT vi.id, vi.estado, vi.tipo_documento, vi.numero_documento, vi.motivo_rechazo,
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
	for rows.Next() {
		var item adminIdentityRequestDTO
		var aID *uuid.UUID
		var aNombres, aApellidos, aCorreo *string
		var aAt *time.Time
		if err := rows.Scan(
			&item.ID, &item.Estado, &item.TipoDocumento, &item.NumeroDocumento, &item.MotivoRechazo,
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
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range items {
		docRows, err := r.pool.Query(ctx, `
			SELECT id, tipo_documento, estado, archivo_cifrado
			FROM documento_privado
			WHERE verificacion_identidad_id=$1
			ORDER BY created_at, id`, items[i].ID)
		if err != nil {
			return nil, err
		}
		docs := make([]docStatus, 0)
		for docRows.Next() {
			var d docStatus
			if err := docRows.Scan(&d.ID, &d.Tipo, &d.Estado, &d.URL); err != nil {
				docRows.Close()
				return nil, err
			}
			docs = append(docs, d)
		}
		docErr := docRows.Err()
		docRows.Close()
		if docErr != nil {
			return nil, docErr
		}
		items[i].Documentos = docs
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
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range items {
		docRows, err := r.pool.Query(ctx, `
			SELECT id, tipo, estado, archivo_cifrado
			FROM documento_conductor
			WHERE solicitud_conductor_id=$1
			ORDER BY created_at, id`, items[i].ID)
		if err != nil {
			return nil, err
		}
		docs := make([]docStatus, 0)
		for docRows.Next() {
			var d docStatus
			if err := docRows.Scan(&d.ID, &d.Tipo, &d.Estado, &d.URL); err != nil {
				docRows.Close()
				return nil, err
			}
			docs = append(docs, d)
		}
		docErr := docRows.Err()
		docRows.Close()
		if docErr != nil {
			return nil, docErr
		}
		items[i].Documentos = docs

		identidad, err := r.dniStatus(ctx, items[i].Solicitante.UsuarioID)
		if err != nil {
			return nil, err
		}
		if identidad != nil {
			var numDoc string
			if err := r.pool.QueryRow(ctx, `SELECT numero_documento FROM verificacion_identidad WHERE id=$1`, identidad.ID).Scan(&numDoc); err != nil {
				return nil, err
			}
			idDocs := identidad.Documentos
			if idDocs == nil {
				idDocs = make([]docStatus, 0)
			}
			items[i].Identidad = &adminDriverIdentitySummaryDTO{
				ID:              identidad.ID,
				Estado:          identidad.Estado,
				NumeroDocumento: numDoc,
				Documentos:      idDocs,
			}
		}
	}
	return items, nil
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
