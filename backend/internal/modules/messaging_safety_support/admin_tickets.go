package messagingsafetysupport

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/realtime"
)

type AdminTicketAssigneeDTO struct {
	ID        uuid.UUID `json:"id"`
	Nombres   string    `json:"nombres"`
	Apellidos string    `json:"apellidos"`
	Correo    string    `json:"correo"`
}

type AdminTicketPartyDTO struct {
	UsuarioID uuid.UUID `json:"usuario_id"`
	Nombres   string    `json:"nombres"`
	Apellidos string    `json:"apellidos"`
	Correo    string    `json:"correo"`
	Telefono  string    `json:"telefono"`
}

type AdminTicketMessageDTO struct {
	ID        uuid.UUID `json:"id"`
	AutorID   uuid.UUID `json:"autor_id"`
	Autor     string    `json:"autor"`
	EsStaff   bool      `json:"es_staff"`
	Interno   bool      `json:"interno"`
	Mensaje   string    `json:"mensaje"`
	CreatedAt time.Time `json:"created_at"`
}

type AdminTicketDTO struct {
	ID          uuid.UUID               `json:"id"`
	Codigo      string                  `json:"codigo"`
	ViajeID     *uuid.UUID              `json:"viaje_id,omitempty"`
	ReservaID   *uuid.UUID              `json:"reserva_id,omitempty"`
	PagoID      *uuid.UUID              `json:"pago_id,omitempty"`
	Categoria   string                  `json:"categoria"`
	Asunto      string                  `json:"asunto"`
	Descripcion string                  `json:"descripcion"`
	Prioridad   string                  `json:"prioridad"`
	Estado      string                  `json:"estado"`
	CreatedAt   time.Time               `json:"created_at"`
	UpdatedAt   time.Time               `json:"updated_at"`
	CerradoAt   *time.Time              `json:"cerrado_at,omitempty"`
	AsignadoA   *AdminTicketAssigneeDTO `json:"asignado_a,omitempty"`
	Solicitante AdminTicketPartyDTO     `json:"solicitante"`
	Mensajes    []AdminTicketMessageDTO `json:"mensajes"`
}

type AdminReviewTicketReq struct {
	Estado      string `json:"estado"`
	Respuesta   string `json:"respuesta"`
	NotaInterna string `json:"nota_interna"`
}

type AssignTicketReq struct {
	RevisorID *uuid.UUID `json:"revisor_id"`
}

type assignedTicketSummary struct {
	ID          uuid.UUID
	Codigo      string
	UsuarioID   uuid.UUID
	Categoria   string
	Asunto      string
	Descripcion string
	Prioridad   string
	Estado      string
	CreatedAt   time.Time
}

func normalizeTicketStatusFilter(raw string) ([]string, error) {
	clean := strings.ToLower(strings.TrimSpace(raw))
	switch clean {
	case "", "pendiente":
		return []string{"abierto", "en_proceso", "esperando_usuario"}, nil
	case "abierto":
		return []string{"abierto"}, nil
	case "en_proceso":
		return []string{"en_proceso"}, nil
	case "esperando_usuario":
		return []string{"esperando_usuario"}, nil
	case "resuelto", "aprobado":
		return []string{"resuelto"}, nil
	case "cerrado", "rechazado":
		return []string{"cerrado"}, nil
	case "todos":
		return nil, nil
	default:
		return nil, httpx.BadRequest("Filtro de estado de ticket invalido.")
	}
}

func validateAdminReviewTicketReq(req AdminReviewTicketReq) (string, string, string, error) {
	estado := strings.ToLower(strings.TrimSpace(req.Estado))
	switch estado {
	case "en_proceso", "esperando_usuario", "resuelto", "cerrado":
	default:
		return "", "", "", httpx.BadRequest("Estado invalido. Valores permitidos: en_proceso, esperando_usuario, resuelto, cerrado.")
	}
	respuesta := strings.TrimSpace(req.Respuesta)
	notaInterna := strings.TrimSpace(req.NotaInterna)
	if estado == "esperando_usuario" && respuesta == "" {
		return "", "", "", httpx.BadRequest("La respuesta al usuario es obligatoria cuando el estado es esperando_usuario.")
	}
	return estado, respuesta, notaInterna, nil
}

func (r *Repository) isActiveSupportStaff(ctx context.Context, runner db.DBTX, userID uuid.UUID) (bool, error) {
	var eligible bool
	err := runner.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM usuario u
			JOIN usuario_rol ur ON ur.usuario_id = u.id
			JOIN rol r ON r.id = ur.rol_id
			WHERE u.id = $1
			  AND u.estado = 'activo'
			  AND ur.activo = TRUE
			  AND r.activo = TRUE
			  AND r.codigo = ANY($2)
		)`, userID, supportStaffRoles).Scan(&eligible)
	return eligible, err
}

func (r *Repository) dispatchQueuedTickets(ctx context.Context, queue contracts.ReviewerQueuePort) (int, error) {
	if queue == nil || r.pool == nil {
		return 0, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, usuario_id
		FROM ticket_soporte
		WHERE asignado_a IS NULL
		  AND estado IN ('abierto', 'en_proceso', 'esperando_usuario')
		ORDER BY created_at ASC, id ASC
		LIMIT 100`)
	if err != nil {
		return 0, db.MapPgError(err)
	}
	type queuedTicket struct {
		ID     uuid.UUID
		UserID uuid.UUID
	}
	var queued []queuedTicket
	for rows.Next() {
		var q queuedTicket
		if err := rows.Scan(&q.ID, &q.UserID); err != nil {
			rows.Close()
			return 0, db.MapPgError(err)
		}
		queued = append(queued, q)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		rows.Close()
		return 0, db.MapPgError(rowsErr)
	}
	rows.Close()

	assigned := 0
	for _, item := range queued {
		didAssign := false
		if txErr := db.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
			var lockID uuid.UUID
			if err := tx.QueryRow(ctx, `
				SELECT id
				FROM ticket_soporte
				WHERE id = $1
				  AND asignado_a IS NULL
				  AND estado IN ('abierto', 'en_proceso', 'esperando_usuario')
				FOR UPDATE SKIP LOCKED`, item.ID).Scan(&lockID); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil
				}
				return err
			}
			reviewerID, err := queue.PickAvailableReviewer(ctx, tx, supportStaffRoles, []uuid.UUID{item.UserID})
			if err != nil || reviewerID == nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE ticket_soporte
				SET asignado_a = $2, updated_at = NOW()
				WHERE id = $1`, item.ID, *reviewerID); err != nil {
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

func (h *Handler) AdminListTickets(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}
	if h.service == nil || h.service.repo == nil {
		writeServiceUnavailable(w, "Servicio de tickets no disponible.")
		return
	}
	repo, ok := h.service.repo.(*Repository)
	if !ok || repo.pool == nil {
		writeServiceUnavailable(w, "Repositorio no disponible.")
		return
	}
	statuses, err := normalizeTicketStatusFilter(r.URL.Query().Get("estado"))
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
			scope = "mine"
		}
	}
	items, err := h.service.listAdminTickets(r.Context(), statuses, scope, claims.UserID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items, nil)
}

func (h *Handler) AdminReviewTicket(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}
	if h.service == nil || h.service.repo == nil {
		writeServiceUnavailable(w, "Servicio de tickets no disponible.")
		return
	}
	ticketID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("invalid ticket id"))
		return
	}
	var req AdminReviewTicketReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.service.reviewAdminTicket(r.Context(), ticketID, claims.UserID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out, nil)
}

func (h *Handler) AdminAssignTicket(w http.ResponseWriter, r *http.Request) {
	if _, ok := auth.ClaimsFromContext(r.Context()); !ok {
		httpx.WriteError(w, httpx.Unauthorized("missing auth claims"))
		return
	}
	if h.service == nil || h.service.repo == nil {
		writeServiceUnavailable(w, "Servicio de tickets no disponible.")
		return
	}
	repo, ok := h.service.repo.(*Repository)
	if !ok || repo.pool == nil {
		writeServiceUnavailable(w, "Repositorio no disponible.")
		return
	}
	ticketID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("invalid ticket id"))
		return
	}
	var req AssignTicketReq
	if err := httpx.DecodeJSON(r, &req, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	summary, err := repo.assignTicket(r.Context(), ticketID, req.RevisorID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if req.RevisorID != nil && summary != nil {
		h.service.notifyTicketAssignedAsync(*summary, *req.RevisorID)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"id": ticketID, "revisor_id": req.RevisorID}, nil)
}

func (s *Service) listAdminTickets(ctx context.Context, statuses []string, scope string, actor uuid.UUID) ([]AdminTicketDTO, error) {
	repo, ok := s.repo.(*Repository)
	if !ok || repo.pool == nil {
		return nil, httpx.Internal(errors.New("messaging_safety_support: repository not configured"))
	}
	return repo.listAdminTickets(ctx, statuses, scope, actor)
}

func (r *Repository) listAdminTickets(ctx context.Context, statuses []string, scope string, actor uuid.UUID) ([]AdminTicketDTO, error) {
	var statusFilter []string
	if len(statuses) > 0 {
		statusFilter = statuses
	}

	rows, err := r.pool.Query(ctx, `
		SELECT t.id, t.codigo, t.viaje_id, t.reserva_id, t.pago_id,
		       t.categoria, t.asunto, t.descripcion, t.prioridad, t.estado,
		       t.created_at, t.updated_at, t.cerrado_at,
		       u.id, u.nombres, u.apellidos, u.correo, COALESCE(u.telefono, ''),
		       ua.id, ua.nombres, ua.apellidos, ua.correo
		FROM ticket_soporte t
		JOIN usuario u ON u.id = t.usuario_id
		LEFT JOIN usuario ua ON ua.id = t.asignado_a
		WHERE ($1::text[] IS NULL OR t.estado = ANY($1))
		  AND (
		      $2::text = 'all'
		      OR ($2::text = 'mine' AND t.asignado_a = $3)
		      OR ($2::text = 'unassigned' AND t.asignado_a IS NULL)
		  )
		ORDER BY t.updated_at DESC, t.id DESC
		LIMIT 200`, statusFilter, scope, actor)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	list := make([]AdminTicketDTO, 0)
	idxByID := make(map[uuid.UUID]int)
	ticketIDs := make([]uuid.UUID, 0)

	for rows.Next() {
		var item AdminTicketDTO
		var assigneeID *uuid.UUID
		var assigneeNombres, assigneeApellidos, assigneeCorreo *string

		if err := rows.Scan(
			&item.ID, &item.Codigo, &item.ViajeID, &item.ReservaID, &item.PagoID,
			&item.Categoria, &item.Asunto, &item.Descripcion, &item.Prioridad, &item.Estado,
			&item.CreatedAt, &item.UpdatedAt, &item.CerradoAt,
			&item.Solicitante.UsuarioID, &item.Solicitante.Nombres, &item.Solicitante.Apellidos, &item.Solicitante.Correo, &item.Solicitante.Telefono,
			&assigneeID, &assigneeNombres, &assigneeApellidos, &assigneeCorreo,
		); err != nil {
			return nil, db.MapPgError(err)
		}
		if assigneeID != nil {
			assignee := &AdminTicketAssigneeDTO{ID: *assigneeID}
			if assigneeNombres != nil {
				assignee.Nombres = *assigneeNombres
			}
			if assigneeApellidos != nil {
				assignee.Apellidos = *assigneeApellidos
			}
			if assigneeCorreo != nil {
				assignee.Correo = *assigneeCorreo
			}
			item.AsignadoA = assignee
		}
		item.Mensajes = make([]AdminTicketMessageDTO, 0)
		idxByID[item.ID] = len(list)
		ticketIDs = append(ticketIDs, item.ID)
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	if len(ticketIDs) == 0 {
		return list, nil
	}

	msgRows, err := r.pool.Query(ctx, `
		SELECT tm.ticket_id, tm.id, tm.autor_id, trim(mu.nombres || ' ' || mu.apellidos), tm.interno, tm.mensaje, tm.created_at
		FROM ticket_mensaje tm
		JOIN usuario mu ON mu.id = tm.autor_id
		WHERE tm.ticket_id = ANY($1)
		ORDER BY tm.created_at ASC, tm.id ASC`, ticketIDs)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	for msgRows.Next() {
		var ticketID uuid.UUID
		var m AdminTicketMessageDTO
		if err := msgRows.Scan(&ticketID, &m.ID, &m.AutorID, &m.Autor, &m.Interno, &m.Mensaje, &m.CreatedAt); err != nil {
			msgRows.Close()
			return nil, db.MapPgError(err)
		}
		if idx, ok := idxByID[ticketID]; ok {
			m.EsStaff = m.AutorID != list[idx].Solicitante.UsuarioID
			list[idx].Mensajes = append(list[idx].Mensajes, m)
		}
	}
	msgErr := msgRows.Err()
	msgRows.Close()
	if msgErr != nil {
		return nil, db.MapPgError(msgErr)
	}

	return list, nil
}

func (s *Service) reviewAdminTicket(ctx context.Context, ticketID, actor uuid.UUID, req AdminReviewTicketReq) (map[string]any, error) {
	estado, respuesta, notaInterna, err := validateAdminReviewTicketReq(req)
	if err != nil {
		return nil, err
	}
	repo, ok := s.repo.(*Repository)
	if !ok || repo.pool == nil {
		return nil, httpx.Internal(errors.New("messaging_safety_support: repository not configured"))
	}

	ownerID, notif, err := repo.reviewTicket(ctx, ticketID, actor, estado, respuesta, notaInterna)
	if err != nil {
		return nil, err
	}

	if notif != nil && s.hub != nil && ownerID != uuid.Nil {
		s.hub.Publish(realtime.UserRoom(ownerID), "notification.created", notif)
	}
	if notif != nil && respuesta != "" && s.pushProvider != nil && ownerID != uuid.Nil {
		pref, err := s.repo.GetNotificationEffectivePreference(ctx, ownerID, ticketReviewNotificationCategory)
		if err == nil && pref.PushEnabled {
			if err := s.pushProvider.SendPush(ctx, ownerID, notif.Titulo, notif.Mensaje, ticketReviewNotificationCategory, map[string]any{
				"notification_type": "ticket_reply", "target_id": ticketID.String(), "event_id": notif.ID.String(),
			}); err != nil {
				s.logger.Warn("no se pudo enviar el aviso FCM del ticket", "ticket_id", ticketID.String())
			}
		}
	}

	if estado == "resuelto" || estado == "cerrado" {
		_, _ = s.DispatchQueuedReports(ctx)
	}

	return map[string]any{
		"id":     ticketID,
		"estado": estado,
	}, nil
}

// Las respuestas y cambios de estado son avisos del hilo de soporte.
const ticketReviewNotificationCategory = "chat"

const updateTicketReviewStateSQL = `
	UPDATE ticket_soporte
	SET estado = $2::text,
	    asignado_a = COALESCE(asignado_a, $3),
	    updated_at = NOW(),
	    cerrado_at = CASE WHEN $2::text IN ('resuelto', 'cerrado') THEN NOW() ELSE NULL END
	WHERE id = $1`

func (r *Repository) reviewTicket(ctx context.Context, ticketID, actor uuid.UUID, estado, respuesta, notaInterna string) (uuid.UUID, *NotificationDTO, error) {
	isAdmin, err := r.userHasExactRole(ctx, r.pool, actor, "admin")
	if err != nil {
		return uuid.Nil, nil, db.MapPgError(err)
	}

	var ownerID uuid.UUID
	var notif *NotificationDTO

	txErr := db.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var codigo, asunto, currentEstado string
		var asignadoA *uuid.UUID
		err := tx.QueryRow(ctx, `
			SELECT usuario_id, codigo, asunto, estado, asignado_a
			FROM ticket_soporte
			WHERE id = $1
			FOR UPDATE`, ticketID).Scan(&ownerID, &codigo, &asunto, &currentEstado, &asignadoA)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("El ticket de soporte no existe.")
		}
		if err != nil {
			return db.MapPgError(err)
		}
		_ = currentEstado
		if !isAdmin && (asignadoA == nil || *asignadoA != actor) {
			return httpx.Forbidden("Este ticket esta asignado a otro trabajador.")
		}

		if _, err := tx.Exec(ctx, updateTicketReviewStateSQL, ticketID, estado, actor); err != nil {
			return db.MapPgError(err)
		}

		if respuesta != "" {
			if _, err := tx.Exec(ctx, `
				INSERT INTO ticket_mensaje (ticket_id, autor_id, mensaje, interno)
				VALUES ($1, $2, $3, FALSE)`, ticketID, actor, respuesta); err != nil {
				return db.MapPgError(err)
			}
		}
		if notaInterna != "" {
			if _, err := tx.Exec(ctx, `
				INSERT INTO ticket_mensaje (ticket_id, autor_id, mensaje, interno)
				VALUES ($1, $2, $3, TRUE)`, ticketID, actor, notaInterna); err != nil {
				return db.MapPgError(err)
			}
		}

		if respuesta != "" || estado == "resuelto" || estado == "cerrado" {
			shortRef := "#TKT-" + strings.TrimSpace(codigo)
			title := fmt.Sprintf("Actualizacion de tu ticket %s", shortRef)
			switch estado {
			case "resuelto":
				title = fmt.Sprintf("Ticket resuelto %s", shortRef)
			case "cerrado":
				title = fmt.Sprintf("Ticket cerrado %s", shortRef)
			}
			message := fmt.Sprintf("Tu ticket \"%s\" cambio a estado %s.", asunto, estado)
			if respuesta != "" {
				message = truncateTextUTF8(respuesta, 240)
			}
			priority := "normal"
			if estado == "resuelto" || estado == "cerrado" {
				priority = "alta"
			}
			createdNotif, err := r.CreateNotification(ctx, tx, ownerID, ticketReviewNotificationCategory, title, message, priority, map[string]any{
				"ticket_id": ticketID.String(),
				"codigo":    codigo,
				"estado":    estado,
			})
			if err != nil {
				return err
			}
			notif = createdNotif
		}
		return nil
	})
	if txErr != nil {
		return uuid.Nil, nil, txErr
	}
	return ownerID, notif, nil
}

func (r *Repository) assignTicket(ctx context.Context, ticketID uuid.UUID, reviewerID *uuid.UUID) (*assignedTicketSummary, error) {
	var summary assignedTicketSummary
	err := db.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT id, codigo, usuario_id, categoria, asunto, descripcion, prioridad, estado, created_at
			FROM ticket_soporte
			WHERE id = $1
			FOR UPDATE`, ticketID).Scan(
			&summary.ID, &summary.Codigo, &summary.UsuarioID, &summary.Categoria,
			&summary.Asunto, &summary.Descripcion, &summary.Prioridad, &summary.Estado, &summary.CreatedAt,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("El ticket de soporte no existe.")
		}
		if err != nil {
			return db.MapPgError(err)
		}
		if summary.Estado == "resuelto" || summary.Estado == "cerrado" {
			return httpx.Conflict("CONFLICT", "No puedes reasignar un ticket cerrado.")
		}
		if reviewerID != nil {
			if *reviewerID == summary.UsuarioID {
				return httpx.BadRequest("El solicitante del ticket no puede ser su revisor.")
			}
			eligible, err := r.isActiveSupportStaff(ctx, tx, *reviewerID)
			if err != nil {
				return db.MapPgError(err)
			}
			if !eligible {
				return httpx.BadRequest("El revisor destino debe estar activo y tener rol admin, moderador o soporte.")
			}
		}

		if _, err := tx.Exec(ctx, `
			UPDATE ticket_soporte
			SET asignado_a = $2, updated_at = NOW()
			WHERE id = $1`, ticketID, reviewerID); err != nil {
			return db.MapPgError(err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &summary, nil
}
