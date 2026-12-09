package authidentity

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var _ contracts.ReviewerQueuePort = (*Repository)(nil)

var reviewerAllowedRoles = map[string]bool{
	"admin":     true,
	"moderador": true,
	"soporte":   true,
}

type reviewerAvailabilityDTO struct {
	UsuarioID          uuid.UUID  `json:"usuario_id"`
	Disponible         bool       `json:"disponible"`
	MaxPendientes      int        `json:"max_pendientes"`
	CargaConductor     int        `json:"carga_conductor"`
	CargaDNI           int        `json:"carga_dni"`
	CargaReportes      int        `json:"carga_reportes"`
	CargaActiva        int        `json:"carga_activa"`
	UltimaAsignacionAt *time.Time `json:"ultima_asignacion_at,omitempty"`
}

type availabilityUpdateReq struct {
	Disponible    *bool `json:"disponible"`
	MaxPendientes *int  `json:"max_pendientes"`
}

type queueDispatchResultDTO struct {
	Conductor int `json:"conductor"`
	DNI       int `json:"dni"`
	Reportes  int `json:"reportes"`
}

type availabilityUpdateRespDTO struct {
	reviewerAvailabilityDTO
	AsignadasAhora *queueDispatchResultDTO `json:"asignadas_ahora,omitempty"`
}

type reviewerListItemDTO struct {
	UsuarioID          uuid.UUID  `json:"usuario_id"`
	Nombres            string     `json:"nombres"`
	Apellidos          string     `json:"apellidos"`
	Correo             string     `json:"correo"`
	Roles              []string   `json:"roles"`
	Disponible         bool       `json:"disponible"`
	MaxPendientes      int        `json:"max_pendientes"`
	CargaConductor     int        `json:"carga_conductor"`
	CargaDNI           int        `json:"carga_dni"`
	CargaReportes      int        `json:"carga_reportes"`
	CargaTotal         int        `json:"carga_total"`
	UltimaAsignacionAt *time.Time `json:"ultima_asignacion_at,omitempty"`
}

type createReviewerReq struct {
	Nombres       string   `json:"nombres"`
	Apellidos     string   `json:"apellidos"`
	Correo        string   `json:"correo"`
	Telefono      string   `json:"telefono"`
	Password      string   `json:"password"`
	Roles         []string `json:"roles"`
	MaxPendientes *int     `json:"max_pendientes"`
}

type assignReviewerReq struct {
	RevisorID *uuid.UUID `json:"revisor_id"`
}

const (
	pickAvailableReviewerSQL = `
		SELECT u.id
		FROM usuario u
		JOIN empleado_revisor er ON er.usuario_id = u.id
		CROSS JOIN LATERAL (
			SELECT
				(SELECT COUNT(*) FROM solicitud_conductor sc WHERE sc.asignado_a = u.id AND sc.estado IN ('pendiente', 'en_revision')) +
				(SELECT COUNT(*) FROM verificacion_identidad vi WHERE vi.asignado_a = u.id AND vi.estado IN ('pendiente', 'en_revision')) +
				(SELECT COUNT(*) FROM investigacion inv WHERE inv.responsable_id = u.id AND inv.estado IN ('abierta', 'en_proceso')) AS carga_activa
		) carga
		WHERE u.estado = 'activo'
		  AND er.disponible = TRUE
		  AND NOT (u.id = ANY($2::uuid[]))
		  AND EXISTS (
		      SELECT 1
		      FROM usuario_rol ur
		      JOIN rol r ON r.id = ur.rol_id
		      WHERE ur.usuario_id = u.id
		        AND ur.activo = TRUE
		        AND r.activo = TRUE
		        AND r.codigo = ANY($1::varchar[])
		  )
		  AND carga.carga_activa < er.max_pendientes
		ORDER BY carga.carga_activa ASC,
		         er.ultima_asignacion_at ASC NULLS FIRST,
		         u.created_at ASC,
		         u.id ASC
		LIMIT 1
		FOR UPDATE OF er SKIP LOCKED`

	reviewerAvailabilitySelectSQL = `
		SELECT er.usuario_id, er.disponible, er.max_pendientes,
		       (SELECT COUNT(*) FROM solicitud_conductor sc WHERE sc.asignado_a = er.usuario_id AND sc.estado IN ('pendiente', 'en_revision')),
		       (SELECT COUNT(*) FROM verificacion_identidad vi WHERE vi.asignado_a = er.usuario_id AND vi.estado IN ('pendiente', 'en_revision')),
		       (SELECT COUNT(*) FROM investigacion inv WHERE inv.responsable_id = er.usuario_id AND inv.estado IN ('abierta', 'en_proceso')),
		       er.ultima_asignacion_at
		FROM empleado_revisor er
		WHERE er.usuario_id = $1`

	reviewerDefaultLoadsSQL = `
		SELECT
		       (SELECT COUNT(*) FROM solicitud_conductor sc WHERE sc.asignado_a = $1 AND sc.estado IN ('pendiente', 'en_revision')),
		       (SELECT COUNT(*) FROM verificacion_identidad vi WHERE vi.asignado_a = $1 AND vi.estado IN ('pendiente', 'en_revision')),
		       (SELECT COUNT(*) FROM investigacion inv WHERE inv.responsable_id = $1 AND inv.estado IN ('abierta', 'en_proceso'))`

	resolveAssignedRecipientSQL = `
		SELECT u.id,
		       TRIM(COALESCE(u.nombres, '') || ' ' || COALESCE(u.apellidos, '')),
		       TRIM(u.correo)
		FROM usuario u
		WHERE u.id = $1
		  AND u.estado = 'activo'
		  AND TRIM(COALESCE(u.correo, '')) <> ''`

	resolveActiveWorkerRecipientsSQL = `
		SELECT u.id,
		       TRIM(COALESCE(u.nombres, '') || ' ' || COALESCE(u.apellidos, '')),
		       TRIM(u.correo)
		FROM usuario u
		LEFT JOIN empleado_revisor er ON er.usuario_id = u.id
		WHERE u.estado = 'activo'
		  AND TRIM(COALESCE(u.correo, '')) <> ''
		  AND NOT (u.id = ANY($2::uuid[]))
		  AND EXISTS (
		      SELECT 1
		      FROM usuario_rol ur
		      JOIN rol r ON r.id = ur.rol_id
		      WHERE ur.usuario_id = u.id
		        AND ur.activo = TRUE
		        AND r.activo = TRUE
		        AND r.codigo = ANY($1::varchar[])
		  )
		ORDER BY COALESCE(er.disponible, FALSE) DESC,
		         er.ultima_asignacion_at ASC NULLS FIRST,
		         u.created_at ASC,
		         u.id ASC
		LIMIT 25`
)

func (r *Repository) ResolveNotificationRecipients(ctx context.Context, assignedReviewerID *uuid.UUID, allowedRoles []string, excludeUserIDs []uuid.UUID) ([]contracts.ReviewerContact, error) {
	if r == nil || r.pool == nil {
		return nil, nil
	}
	return resolveNotificationRecipientsWithRunner(ctx, r.pool, assignedReviewerID, allowedRoles, excludeUserIDs)
}

func resolveNotificationRecipientsWithRunner(ctx context.Context, runner db.DBTX, assignedReviewerID *uuid.UUID, allowedRoles []string, excludeUserIDs []uuid.UUID) ([]contracts.ReviewerContact, error) {
	if runner == nil {
		return nil, nil
	}
	if assignedReviewerID != nil && *assignedReviewerID != uuid.Nil {
		var contact contracts.ReviewerContact
		err := runner.QueryRow(ctx, resolveAssignedRecipientSQL, *assignedReviewerID).Scan(&contact.UserID, &contact.Name, &contact.Email)
		if err == nil {
			return []contracts.ReviewerContact{contact}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	if len(allowedRoles) == 0 {
		return nil, nil
	}
	exclude := excludeUserIDs
	if exclude == nil {
		exclude = []uuid.UUID{}
	}
	rows, err := runner.Query(ctx, resolveActiveWorkerRecipientsSQL, allowedRoles, exclude)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	contacts := make([]contracts.ReviewerContact, 0)
	for rows.Next() {
		var contact contracts.ReviewerContact
		if err := rows.Scan(&contact.UserID, &contact.Name, &contact.Email); err != nil {
			return nil, err
		}
		contacts = append(contacts, contact)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return contacts, nil
}

func (r *Repository) PickAvailableReviewer(ctx context.Context, tx pgx.Tx, allowedRoles []string, excludeUserIDs []uuid.UUID) (*uuid.UUID, error) {
	return pickAvailableReviewerTx(ctx, tx, allowedRoles, excludeUserIDs)
}

func pickAvailableReviewerTx(ctx context.Context, runner db.DBTX, allowedRoles []string, excludeUserIDs []uuid.UUID) (*uuid.UUID, error) {
	if runner == nil || len(allowedRoles) == 0 {
		return nil, nil
	}
	exclude := excludeUserIDs
	if exclude == nil {
		exclude = []uuid.UUID{}
	}
	var reviewerID uuid.UUID
	err := runner.QueryRow(ctx, pickAvailableReviewerSQL, allowedRoles, exclude).Scan(&reviewerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := runner.Exec(ctx, `
		UPDATE empleado_revisor
		SET ultima_asignacion_at = NOW(), updated_at = NOW()
		WHERE usuario_id = $1`, reviewerID); err != nil {
		return nil, err
	}
	return &reviewerID, nil
}

func (r *Repository) userHasRole(ctx context.Context, runner db.DBTX, userID uuid.UUID, role string) (bool, error) {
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

func (r *Repository) getReviewerAvailability(ctx context.Context, userID uuid.UUID) (*reviewerAvailabilityDTO, error) {
	return getReviewerAvailabilityWithRunner(ctx, r.pool, userID)
}

func getReviewerAvailabilityWithRunner(ctx context.Context, runner db.DBTX, userID uuid.UUID) (*reviewerAvailabilityDTO, error) {
	var out reviewerAvailabilityDTO
	err := runner.QueryRow(ctx, reviewerAvailabilitySelectSQL, userID).Scan(
		&out.UsuarioID, &out.Disponible, &out.MaxPendientes,
		&out.CargaConductor, &out.CargaDNI, &out.CargaReportes, &out.UltimaAsignacionAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		out = reviewerAvailabilityDTO{
			UsuarioID:     userID,
			Disponible:    true,
			MaxPendientes: 10,
		}
		if err := runner.QueryRow(ctx, reviewerDefaultLoadsSQL, userID).Scan(
			&out.CargaConductor, &out.CargaDNI, &out.CargaReportes,
		); err != nil {
			return nil, err
		}
		out.CargaActiva = out.CargaConductor + out.CargaDNI + out.CargaReportes
		return &out, nil
	}
	if err != nil {
		return nil, err
	}
	out.CargaActiva = out.CargaConductor + out.CargaDNI + out.CargaReportes
	return &out, nil
}

func (s *Service) dispatchQueuedWork(ctx context.Context) (driverAssigned, dniAssigned, reportAssigned int, err error) {
	if s.repo == nil || s.repo.pool == nil {
		return 0, 0, 0, nil
	}

	type queuedItem struct {
		ID          uuid.UUID
		ApplicantID uuid.UUID
	}

	driverRows, err := s.repo.pool.Query(ctx, `
		SELECT id, usuario_id
		FROM solicitud_conductor
		WHERE estado IN ('pendiente', 'en_revision') AND asignado_a IS NULL
		ORDER BY presentado_at ASC, id ASC
		LIMIT 100`)
	if err != nil {
		return 0, 0, 0, err
	}
	var queuedDrivers []queuedItem
	for driverRows.Next() {
		var q queuedItem
		if err := driverRows.Scan(&q.ID, &q.ApplicantID); err != nil {
			driverRows.Close()
			return 0, 0, 0, err
		}
		queuedDrivers = append(queuedDrivers, q)
	}
	driverRows.Close()

	for _, item := range queuedDrivers {
		assigned := false
		if txErr := db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
			var lockID uuid.UUID
			if err := tx.QueryRow(ctx, `
				SELECT id FROM solicitud_conductor
				WHERE id = $1 AND asignado_a IS NULL AND estado IN ('pendiente', 'en_revision')
				FOR UPDATE SKIP LOCKED`, item.ID).Scan(&lockID); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil
				}
				return err
			}
			reviewerID, err := pickAvailableReviewerTx(ctx, tx, []string{"moderador", "admin"}, []uuid.UUID{item.ApplicantID})
			if err != nil || reviewerID == nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE solicitud_conductor
				SET asignado_a = $2, asignado_at = NOW()
				WHERE id = $1`, item.ID, *reviewerID); err != nil {
				return err
			}
			assigned = true
			return nil
		}); txErr != nil {
			err = txErr
			break
		}
		if assigned {
			driverAssigned++
		}
	}

	dniRows, dErr := s.repo.pool.Query(ctx, `
		SELECT id, usuario_id
		FROM verificacion_identidad
		WHERE estado IN ('pendiente', 'en_revision') AND asignado_a IS NULL
		ORDER BY created_at ASC, id ASC
		LIMIT 100`)
	if dErr != nil && err == nil {
		err = dErr
	}
	if dErr == nil {
		var queuedDNI []queuedItem
		for dniRows.Next() {
			var q queuedItem
			if scanErr := dniRows.Scan(&q.ID, &q.ApplicantID); scanErr != nil {
				dniRows.Close()
				return driverAssigned, dniAssigned, reportAssigned, scanErr
			}
			queuedDNI = append(queuedDNI, q)
		}
		dniRows.Close()

		for _, item := range queuedDNI {
			assigned := false
			if txErr := db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
				var lockID uuid.UUID
				if scanErr := tx.QueryRow(ctx, `
					SELECT id FROM verificacion_identidad
					WHERE id = $1 AND asignado_a IS NULL AND estado IN ('pendiente', 'en_revision')
					FOR UPDATE SKIP LOCKED`, item.ID).Scan(&lockID); scanErr != nil {
					if errors.Is(scanErr, pgx.ErrNoRows) {
						return nil
					}
					return scanErr
				}
				reviewerID, pickErr := pickAvailableReviewerTx(ctx, tx, []string{"moderador", "admin"}, []uuid.UUID{item.ApplicantID})
				if pickErr != nil || reviewerID == nil {
					return pickErr
				}
				if _, execErr := tx.Exec(ctx, `
					UPDATE verificacion_identidad
					SET asignado_a = $2, asignado_at = NOW(), updated_at = NOW()
					WHERE id = $1`, item.ID, *reviewerID); execErr != nil {
					return execErr
				}
				assigned = true
				return nil
			}); txErr != nil {
				if err == nil {
					err = txErr
				}
				break
			}
			if assigned {
				dniAssigned++
			}
		}
	}

	if s.reportDispatcher != nil {
		repCount, repErr := s.reportDispatcher.DispatchQueuedReports(ctx)
		reportAssigned = repCount
		if repErr != nil && err == nil {
			err = repErr
		}
	}

	return driverAssigned, dniAssigned, reportAssigned, err
}

func (h *Handler) getAvailability(w http.ResponseWriter, r *http.Request) {
	if h.service == nil || h.service.repo == nil || h.service.repo.pool == nil {
		httpx.WriteError(w, unavailable())
		return
	}
	actor, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("Token de autorizacion requerido."))
		return
	}
	data, err := h.service.repo.getReviewerAvailability(r.Context(), actor)
	respond(w, data, err)
}

func (h *Handler) updateAvailability(w http.ResponseWriter, r *http.Request) {
	if h.service == nil || h.service.repo == nil || h.service.repo.pool == nil {
		httpx.WriteError(w, unavailable())
		return
	}
	var req availabilityUpdateReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if req.Disponible == nil && req.MaxPendientes == nil {
		httpx.WriteError(w, httpx.BadRequest("Debes indicar disponible o max_pendientes."))
		return
	}
	if req.MaxPendientes != nil && (*req.MaxPendientes < 1 || *req.MaxPendientes > 100) {
		httpx.WriteError(w, httpx.BadRequest("max_pendientes debe estar entre 1 y 100."))
		return
	}
	actor, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("Token de autorizacion requerido."))
		return
	}

	if err := db.WithTx(r.Context(), h.service.repo.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO empleado_revisor (usuario_id, disponible, max_pendientes)
			VALUES ($1, COALESCE($2, TRUE), COALESCE($3::smallint, 10))
			ON CONFLICT (usuario_id) DO UPDATE
			SET disponible = COALESCE($2, empleado_revisor.disponible),
			    max_pendientes = COALESCE($3::smallint, empleado_revisor.max_pendientes),
			    updated_at = NOW()`, actor, req.Disponible, req.MaxPendientes); err != nil {
			return err
		}
		return nil
	}); err != nil {
		httpx.WriteError(w, db.MapPgError(err))
		return
	}

	var dispatched *queueDispatchResultDTO
	if req.Disponible != nil && *req.Disponible {
		drv, dni, rep, _ := h.service.dispatchQueuedWork(r.Context())
		dispatched = &queueDispatchResultDTO{
			Conductor: drv,
			DNI:       dni,
			Reportes:  rep,
		}
	}

	avail, err := h.service.repo.getReviewerAvailability(r.Context(), actor)
	if err != nil {
		httpx.WriteError(w, db.MapPgError(err))
		return
	}
	respond(w, availabilityUpdateRespDTO{
		reviewerAvailabilityDTO: *avail,
		AsignadasAhora:          dispatched,
	}, nil)
}

func (h *Handler) listReviewers(w http.ResponseWriter, r *http.Request) {
	if h.service == nil || h.service.repo == nil || h.service.repo.pool == nil {
		httpx.WriteError(w, unavailable())
		return
	}
	rows, err := h.service.repo.pool.Query(r.Context(), `
		SELECT u.id, u.nombres, u.apellidos, u.correo,
		       COALESCE(er.disponible, TRUE), COALESCE(er.max_pendientes, 10), er.ultima_asignacion_at,
		       ARRAY(
		           SELECT r.codigo
		           FROM usuario_rol ur2
		           JOIN rol r ON r.id = ur2.rol_id
		           WHERE ur2.usuario_id = u.id AND ur2.activo = TRUE AND r.activo = TRUE
		             AND r.codigo IN ('admin', 'moderador', 'soporte')
		           ORDER BY r.codigo
		       ) AS roles,
		       (SELECT COUNT(*) FROM solicitud_conductor sc WHERE sc.asignado_a = u.id AND sc.estado IN ('pendiente', 'en_revision')),
		       (SELECT COUNT(*) FROM verificacion_identidad vi WHERE vi.asignado_a = u.id AND vi.estado IN ('pendiente', 'en_revision')),
		       (SELECT COUNT(*) FROM investigacion inv WHERE inv.responsable_id = u.id AND inv.estado IN ('abierta', 'en_proceso'))
		FROM usuario u
		LEFT JOIN empleado_revisor er ON er.usuario_id = u.id
		WHERE u.estado = 'activo'
		  AND EXISTS (
		      SELECT 1
		      FROM usuario_rol ur
		      JOIN rol r ON r.id = ur.rol_id
		      WHERE ur.usuario_id = u.id AND ur.activo = TRUE AND r.activo = TRUE
		        AND r.codigo IN ('admin', 'moderador', 'soporte')
		  )
		ORDER BY u.nombres, u.apellidos, u.correo`)
	if err != nil {
		httpx.WriteError(w, db.MapPgError(err))
		return
	}
	defer rows.Close()

	list := make([]reviewerListItemDTO, 0)
	for rows.Next() {
		var item reviewerListItemDTO
		if err := rows.Scan(
			&item.UsuarioID, &item.Nombres, &item.Apellidos, &item.Correo,
			&item.Disponible, &item.MaxPendientes, &item.UltimaAsignacionAt,
			&item.Roles,
			&item.CargaConductor, &item.CargaDNI, &item.CargaReportes,
		); err != nil {
			httpx.WriteError(w, db.MapPgError(err))
			return
		}
		if item.Roles == nil {
			item.Roles = make([]string, 0)
		}
		item.CargaTotal = item.CargaConductor + item.CargaDNI + item.CargaReportes
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		httpx.WriteError(w, db.MapPgError(err))
		return
	}
	respond(w, list, nil)
}

func normalizeCreateReviewerReq(req createReviewerReq) (createReviewerReq, int, error) {
	req.Nombres = strings.TrimSpace(req.Nombres)
	req.Apellidos = strings.TrimSpace(req.Apellidos)
	req.Correo = strings.ToLower(strings.TrimSpace(req.Correo))
	req.Telefono = strings.TrimSpace(req.Telefono)

	addr, err := mail.ParseAddress(req.Correo)
	if err != nil || addr.Address != req.Correo || req.Nombres == "" || req.Apellidos == "" || !validPassword(req.Password) {
		return req, 0, httpx.BadRequest("Datos del revisor incompletos o contrasena menor a 8 caracteres.")
	}
	if len(req.Roles) == 0 {
		return req, 0, httpx.BadRequest("Debes asignar al menos un rol interno (admin, moderador o soporte).")
	}
	seen := make(map[string]bool, len(req.Roles))
	cleanRoles := make([]string, 0, len(req.Roles))
	for _, rawRole := range req.Roles {
		role := strings.ToLower(strings.TrimSpace(rawRole))
		if !reviewerAllowedRoles[role] {
			return req, 0, httpx.BadRequest("Rol interno invalido. Permitidos: admin, moderador, soporte.")
		}
		if !seen[role] {
			seen[role] = true
			cleanRoles = append(cleanRoles, role)
		}
	}
	req.Roles = cleanRoles

	maxPending := 10
	if req.MaxPendientes != nil {
		if *req.MaxPendientes < 1 || *req.MaxPendientes > 100 {
			return req, 0, httpx.BadRequest("max_pendientes debe estar entre 1 y 100.")
		}
		maxPending = *req.MaxPendientes
	}
	return req, maxPending, nil
}

func (h *Handler) createReviewer(w http.ResponseWriter, r *http.Request) {
	if h.service == nil || h.service.repo == nil || h.service.repo.pool == nil {
		httpx.WriteError(w, unavailable())
		return
	}
	var req createReviewerReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	cleanReq, maxPending, err := normalizeCreateReviewerReq(req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	hash, err := auth.HashPassword(cleanReq.Password)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	var createdID uuid.UUID
	if err := db.WithTx(r.Context(), h.service.repo.pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM usuario WHERE lower(correo) = $1)`, cleanReq.Correo).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return httpx.Conflict("CONFLICT", "Ya existe una cuenta registrada con ese correo.")
		}
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO usuario (
				nombres, apellidos, correo, telefono, password_hash,
				pais_id, estado, correo_verificado, telefono_verificado, identidad_verificada
			)
			VALUES (
				$1, $2, $3, NULLIF($4, ''), $5,
				(SELECT id FROM pais WHERE codigo_iso2 = 'PE'),
				'activo', TRUE, ($4 <> ''), TRUE
			)
			RETURNING id`, cleanReq.Nombres, cleanReq.Apellidos, cleanReq.Correo, cleanReq.Telefono, hash).Scan(&createdID); err != nil {
			return err
		}
		for _, role := range cleanReq.Roles {
			if err := assignRole(r.Context(), tx, createdID, role); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO empleado_revisor (usuario_id, disponible, max_pendientes)
			VALUES ($1, TRUE, $2)`, createdID, maxPending); err != nil {
			return err
		}
		if h.service.wallet != nil {
			if err := h.service.wallet.EnsureUserWallets(r.Context(), tx, createdID); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		httpx.WriteError(w, err)
		return
	}

	_, _, _, _ = h.service.dispatchQueuedWork(r.Context())

	var out reviewerListItemDTO
	err = h.service.repo.pool.QueryRow(r.Context(), `
		SELECT u.id, u.nombres, u.apellidos, u.correo,
		       er.disponible, er.max_pendientes, er.ultima_asignacion_at,
		       ARRAY(
		           SELECT r.codigo
		           FROM usuario_rol ur
		           JOIN rol r ON r.id = ur.rol_id
		           WHERE ur.usuario_id = u.id AND ur.activo = TRUE AND r.activo = TRUE
		             AND r.codigo IN ('admin', 'moderador', 'soporte')
		           ORDER BY r.codigo
		       ),
		       (SELECT COUNT(*) FROM solicitud_conductor sc WHERE sc.asignado_a = u.id AND sc.estado IN ('pendiente', 'en_revision')),
		       (SELECT COUNT(*) FROM verificacion_identidad vi WHERE vi.asignado_a = u.id AND vi.estado IN ('pendiente', 'en_revision')),
		       (SELECT COUNT(*) FROM investigacion inv WHERE inv.responsable_id = u.id AND inv.estado IN ('abierta', 'en_proceso'))
		FROM usuario u
		JOIN empleado_revisor er ON er.usuario_id = u.id
		WHERE u.id = $1`, createdID).Scan(
		&out.UsuarioID, &out.Nombres, &out.Apellidos, &out.Correo,
		&out.Disponible, &out.MaxPendientes, &out.UltimaAsignacionAt,
		&out.Roles, &out.CargaConductor, &out.CargaDNI, &out.CargaReportes,
	)
	if err != nil {
		httpx.WriteError(w, db.MapPgError(err))
		return
	}
	out.CargaTotal = out.CargaConductor + out.CargaDNI + out.CargaReportes
	httpx.WriteJSON(w, http.StatusCreated, out, nil)
}

func (h *Handler) assignDriverRequest(w http.ResponseWriter, r *http.Request) {
	if h.service == nil || h.service.repo == nil || h.service.repo.pool == nil {
		httpx.WriteError(w, unavailable())
		return
	}
	id, err := uuid.Parse(chi.URLParamFromCtx(r.Context(), "solicitud_id"))
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("Identificador de solicitud invalido."))
		return
	}
	var req assignReviewerReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.service.repo.reassignDriverOrIdentity(r.Context(), "driver", id, req.RevisorID); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if req.RevisorID != nil {
		h.service.notifyDriverReassignedAsync(id, *req.RevisorID)
	}
	respond(w, map[string]any{"id": id, "revisor_id": req.RevisorID}, nil)
}

func (h *Handler) assignIdentityRequest(w http.ResponseWriter, r *http.Request) {
	if h.service == nil || h.service.repo == nil || h.service.repo.pool == nil {
		httpx.WriteError(w, unavailable())
		return
	}
	id, err := uuid.Parse(chi.URLParamFromCtx(r.Context(), "id"))
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("Identificador de verificacion invalido."))
		return
	}
	var req assignReviewerReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.service.repo.reassignDriverOrIdentity(r.Context(), "identity", id, req.RevisorID); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if req.RevisorID != nil {
		h.service.notifyIdentityReassignedAsync(id, *req.RevisorID)
	}
	respond(w, map[string]any{"id": id, "revisor_id": req.RevisorID}, nil)
}

func (s *Service) notifyDriverReassignedAsync(solicitudID, reviewerID uuid.UUID) {
	if s == nil || s.adminNotifier == nil || s.repo == nil || s.repo.pool == nil {
		return
	}
	logger := s.logger
	if logger == nil {
		logger = slog.Default()
	}

	go func() {
		notifyCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		var applicantID uuid.UUID
		var applicantName, applicantEmail, placa, marca, modelo, color, estado string
		err := s.repo.pool.QueryRow(notifyCtx, `
			SELECT u.id,
			       TRIM(COALESCE(u.nombres, '') || ' ' || COALESCE(u.apellidos, '')),
			       COALESCE(u.correo, ''),
			       COALESCE(v.placa, ''),
			       COALESCE(v.marca, ''),
			       COALESCE(v.modelo, ''),
			       COALESCE(v.color, ''),
			       s.estado
			FROM solicitud_conductor s
			JOIN usuario u ON u.id = s.usuario_id
			LEFT JOIN vehiculo v ON v.id = s.vehiculo_id
			WHERE s.id = $1`, solicitudID).Scan(
			&applicantID, &applicantName, &applicantEmail,
			&placa, &marca, &modelo, &color, &estado,
		)
		if err != nil {
			logger.Warn("auth_identity: failed to load driver request details for reassignment alert",
				slog.String("solicitud_id", solicitudID.String()),
				slog.String("error", err.Error()),
			)
			return
		}

		contacts, err := s.repo.ResolveNotificationRecipients(notifyCtx, &reviewerID, []string{"moderador", "admin"}, []uuid.UUID{applicantID})
		if err != nil {
			logger.Warn("auth_identity: failed to resolve recipients for driver reassignment",
				slog.String("solicitud_id", solicitudID.String()),
				slog.String("error", err.Error()),
			)
			return
		}

		shortRef := shortReferenceCode("COND", solicitudID)
		applicantLabel := strings.TrimSpace(applicantName)
		if applicantLabel == "" {
			applicantLabel = applicantID.String()
		}
		applicantEmail = strings.TrimSpace(applicantEmail)
		applicantDesc := applicantLabel
		if applicantEmail != "" {
			applicantDesc = fmt.Sprintf("%s (%s)", applicantLabel, applicantEmail)
		}

		placa = strings.ToUpper(strings.TrimSpace(placa))
		vehicleDesc := joinNonEmpty(marca, modelo, color)
		if placa != "" {
			vehicleDesc = strings.TrimSpace(vehicleDesc + " (" + placa + ")")
		}
		subject := "Solicitud de conductor reasignada " + shortRef
		if placa != "" {
			subject += " - " + placa
		}

		details := []providers.AdminNotificationField{
			{Label: "Solicitud", Value: fmt.Sprintf("%s (%s)", shortRef, solicitudID.String())},
			{Label: "Estado", Value: estado},
			{Label: "Solicitante", Value: applicantLabel},
		}
		if applicantEmail != "" {
			details = append(details, providers.AdminNotificationField{Label: "Correo solicitante", Value: applicantEmail})
		}
		details = append(details,
			providers.AdminNotificationField{Label: "Usuario ID", Value: applicantID.String()},
			providers.AdminNotificationField{Label: "Placa", Value: placa},
			providers.AdminNotificationField{Label: "Vehiculo", Value: joinNonEmpty(marca, modelo)},
			providers.AdminNotificationField{Label: "Color", Value: strings.TrimSpace(color)},
		)

		msg := providers.AdminNotification{
			Recipients:  reviewerContactsToRecipients(contacts),
			EventType:   "reasignacion_conductor",
			Subject:     subject,
			Title:       "Solicitud de conductor reasignada " + shortRef,
			Summary:     fmt.Sprintf("Se te asigno la revision de la solicitud %s de %s para el vehiculo %s.", shortRef, applicantDesc, vehicleDesc),
			ReferenceID: shortRef,
			OccurredAt:  time.Now().UTC(),
			ActionURL:   buildDashboardItemURL(s.dashboardURL, "driver", solicitudID, false),
			ActionLabel: "Revisar solicitud en el panel",
			Details:     details,
		}
		s.sendAdminNotification(notifyCtx, msg, slog.String("solicitud_id", solicitudID.String()), slog.String("revisor_id", reviewerID.String()))
	}()
}

func (s *Service) notifyIdentityReassignedAsync(verificacionID, reviewerID uuid.UUID) {
	if s == nil || s.adminNotifier == nil || s.repo == nil || s.repo.pool == nil {
		return
	}
	logger := s.logger
	if logger == nil {
		logger = slog.Default()
	}

	go func() {
		notifyCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		var applicantID uuid.UUID
		var applicantName, applicantEmail, dni, refProveedor, estado string
		err := s.repo.pool.QueryRow(notifyCtx, `
			SELECT u.id,
			       TRIM(COALESCE(u.nombres, '') || ' ' || COALESCE(u.apellidos, '')),
			       COALESCE(u.correo, ''),
			       COALESCE(vi.numero_documento, ''),
			       COALESCE(vi.referencia_proveedor, ''),
			       vi.estado
			FROM verificacion_identidad vi
			JOIN usuario u ON u.id = vi.usuario_id
			WHERE vi.id = $1`, verificacionID).Scan(
			&applicantID, &applicantName, &applicantEmail,
			&dni, &refProveedor, &estado,
		)
		if err != nil {
			logger.Warn("auth_identity: failed to load identity verification details for reassignment alert",
				slog.String("verificacion_id", verificacionID.String()),
				slog.String("error", err.Error()),
			)
			return
		}

		contacts, err := s.repo.ResolveNotificationRecipients(notifyCtx, &reviewerID, []string{"moderador", "admin"}, []uuid.UUID{applicantID})
		if err != nil {
			logger.Warn("auth_identity: failed to resolve recipients for identity reassignment",
				slog.String("verificacion_id", verificacionID.String()),
				slog.String("error", err.Error()),
			)
			return
		}

		shortRef := shortReferenceCode("DNI", verificacionID)
		applicantLabel := strings.TrimSpace(applicantName)
		if applicantLabel == "" {
			applicantLabel = applicantID.String()
		}
		applicantEmail = strings.TrimSpace(applicantEmail)
		applicantDesc := applicantLabel
		if applicantEmail != "" {
			applicantDesc = fmt.Sprintf("%s (%s)", applicantLabel, applicantEmail)
		}
		dni = strings.TrimSpace(dni)
		refProveedor = strings.TrimSpace(refProveedor)

		details := []providers.AdminNotificationField{
			{Label: "Verificacion", Value: fmt.Sprintf("%s (%s)", shortRef, verificacionID.String())},
			{Label: "Estado", Value: estado},
			{Label: "Solicitante", Value: applicantLabel},
		}
		if applicantEmail != "" {
			details = append(details, providers.AdminNotificationField{Label: "Correo solicitante", Value: applicantEmail})
		}
		details = append(details,
			providers.AdminNotificationField{Label: "Usuario ID", Value: applicantID.String()},
			providers.AdminNotificationField{Label: "DNI", Value: dni},
		)
		if refProveedor != "" {
			details = append(details, providers.AdminNotificationField{Label: "Referencia RENIEC", Value: refProveedor})
		}

		msg := providers.AdminNotification{
			Recipients:  reviewerContactsToRecipients(contacts),
			EventType:   "reasignacion_identidad",
			Subject:     "Verificacion de DNI reasignada " + shortRef,
			Title:       "Verificacion de DNI reasignada " + shortRef,
			Summary:     fmt.Sprintf("Se te asigno la revision de la verificacion de identidad %s de %s (DNI %s).", shortRef, applicantDesc, dni),
			ReferenceID: shortRef,
			OccurredAt:  time.Now().UTC(),
			ActionURL:   buildDashboardItemURL(s.dashboardURL, "identity", verificacionID, false),
			ActionLabel: "Revisar verificacion DNI en el panel",
			Details:     details,
		}
		s.sendAdminNotification(notifyCtx, msg, slog.String("verificacion_id", verificacionID.String()), slog.String("revisor_id", reviewerID.String()))
	}()
}

func (r *Repository) reassignDriverOrIdentity(ctx context.Context, kind string, targetID uuid.UUID, reviewerID *uuid.UUID) error {
	return db.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var applicantID uuid.UUID
		var estado string
		var selectSQL, updateSQL string
		if kind == "driver" {
			selectSQL = `SELECT usuario_id, estado FROM solicitud_conductor WHERE id = $1 FOR UPDATE`
			updateSQL = `UPDATE solicitud_conductor SET asignado_a = $2, asignado_at = CASE WHEN $2::uuid IS NULL THEN NULL ELSE NOW() END WHERE id = $1`
		} else {
			selectSQL = `SELECT usuario_id, estado FROM verificacion_identidad WHERE id = $1 FOR UPDATE`
			updateSQL = `UPDATE verificacion_identidad SET asignado_a = $2, asignado_at = CASE WHEN $2::uuid IS NULL THEN NULL ELSE NOW() END, updated_at = NOW() WHERE id = $1`
		}
		err := tx.QueryRow(ctx, selectSQL, targetID).Scan(&applicantID, &estado)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("Solicitud no encontrada.")
		}
		if err != nil {
			return err
		}
		if estado != "pendiente" && estado != "en_revision" {
			return httpx.Conflict("CONFLICT", "Solo puedes reasignar solicitudes pendientes o en revision.")
		}
		if reviewerID != nil {
			if *reviewerID == applicantID {
				return httpx.BadRequest("El solicitante no puede revisarse a si mismo.")
			}
			var eligible bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1
					FROM usuario u
					JOIN usuario_rol ur ON ur.usuario_id = u.id
					JOIN rol r ON r.id = ur.rol_id
					WHERE u.id = $1
					  AND u.estado = 'activo'
					  AND ur.activo = TRUE
					  AND r.activo = TRUE
					  AND r.codigo IN ('admin', 'moderador')
				)`, *reviewerID).Scan(&eligible); err != nil {
				return err
			}
			if !eligible {
				return httpx.BadRequest("El usuario destino debe estar activo y tener rol admin o moderador.")
			}
		}
		_, err = tx.Exec(ctx, updateSQL, targetID, reviewerID)
		return err
	})
}
