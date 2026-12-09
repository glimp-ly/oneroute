package messagingsafetysupport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

const defaultDefenseDeadlineDays = 7

var supportStaffRoles = []string{"admin", "moderador", "soporte"}

type notificationPrefState struct {
	IsCritical   bool
	PushEnabled  bool
	InAppEnabled bool
}

type messagingStore interface {
	CreateNotification(ctx context.Context, tx pgx.Tx, userID uuid.UUID, category, title, message, priority string, data map[string]any) (*NotificationDTO, error)
	GetNotificationEffectivePreference(ctx context.Context, userID uuid.UUID, category string) (notificationPrefState, error)
	GetUserNotifications(ctx context.Context, userID uuid.UUID, limit, offset int) ([]NotificationDTO, error)
	MarkNotificationsRead(ctx context.Context, userID uuid.UUID, notificationID *uuid.UUID) error
	GetNotificationPreferences(ctx context.Context, userID uuid.UUID) ([]NotificationPrefDTO, error)
	UpsertNotificationPreference(ctx context.Context, userID uuid.UUID, category string, pushEnabled, inAppEnabled bool) (*NotificationPrefDTO, error)
	CreateReservationChat(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) error
	CloseReservationChat(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) error
	GetUserChats(ctx context.Context, userID uuid.UUID) ([]ChatSummaryDTO, error)
	GetChatMessages(ctx context.Context, reservaID, userID uuid.UUID, limit, offset int) ([]ChatMessageDTO, error)
	InsertChatMessage(ctx context.Context, reservaID, senderID uuid.UUID, req SendChatMessageReq) (*ChatMessageDTO, error)
	ReportChatMessage(ctx context.Context, msgID, reporterID uuid.UUID, motivo string) error
	CreateSOSAlert(ctx context.Context, userID uuid.UUID, req CreateSOSReq, emergencyContacts []uuid.UUID) (*SOSAlertDTO, bool, error)
	CreateIncident(ctx context.Context, reporterID uuid.UUID, req CreateIncidentReq) (*IncidentDTO, error)
	CreateReport(ctx context.Context, reporterID uuid.UUID, req CreateReportReq) (*ReportDTO, error)
	GetReceivedReports(ctx context.Context, userID uuid.UUID) ([]ReceivedReportDTO, error)
	CreateDefense(ctx context.Context, reporteID, userID uuid.UUID, req PresentDefenseReq) error
	CreateSanctionAppeal(ctx context.Context, sancionID, userID uuid.UUID, motivo string) error
	CreateTicket(ctx context.Context, userID uuid.UUID, req CreateTicketReq) (*TicketDTO, error)
	GetUserTickets(ctx context.Context, userID uuid.UUID) ([]TicketDTO, error)
	AddTicketMessage(ctx context.Context, ticketID, autorID uuid.UUID, req AddTicketMessageReq) (*TicketMessageDTO, error)
	GetTicketMessages(ctx context.Context, ticketID, userID uuid.UUID) ([]TicketMessageDTO, error)
}

var _ messagingStore = (*Repository)(nil)

type Repository struct {
	pool          *pgxpool.Pool
	queryDB       db.DBTX
	reviewerQueue contracts.ReviewerQueuePort
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) runner() db.DBTX {
	if r != nil && r.queryDB != nil {
		return r.queryDB
	}
	if r != nil && r.pool != nil {
		return r.pool
	}
	return nil
}

// SetReviewerQueue attaches the reviewer assignment port for new reports.
func (r *Repository) SetReviewerQueue(q contracts.ReviewerQueuePort) {
	r.reviewerQueue = q
}

var (
	limaLocOnce   sync.Once
	cachedLimaLoc *time.Location
)

func limaLocation() *time.Location {
	limaLocOnce.Do(func() {
		loc, err := time.LoadLocation("America/Lima")
		if err != nil {
			cachedLimaLoc = time.FixedZone("PET", -5*3600)
			return
		}
		cachedLimaLoc = loc
	})
	return cachedLimaLoc
}

func computeDiasRestantes(notificadoAt *time.Time, now time.Time, plazoDias int) int {
	if notificadoAt == nil {
		return 0
	}
	if plazoDias <= 0 {
		plazoDias = defaultDefenseDeadlineDays
	}
	loc := limaLocation()
	startLocal := notificadoAt.In(loc)
	nowLocal := now.In(loc)

	startDay := time.Date(startLocal.Year(), startLocal.Month(), startLocal.Day(), 0, 0, 0, 0, time.UTC)
	today := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, time.UTC)
	deadline := startDay.AddDate(0, 0, plazoDias)

	remaining := int(deadline.Sub(today) / (24 * time.Hour))
	if remaining < 0 {
		return 0
	}
	return remaining
}

func (r *Repository) userHasSupportRole(ctx context.Context, runner db.DBTX, userID uuid.UUID) (bool, error) {
	var allowed bool
	err := runner.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM usuario_rol ur
			INNER JOIN rol r ON r.id = ur.rol_id
			WHERE ur.usuario_id = $1
			  AND ur.activo = TRUE
			  AND r.activo = TRUE
			  AND r.codigo = ANY($2)
		)
	`, userID, supportStaffRoles).Scan(&allowed)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, db.MapPgError(err)
	}
	return allowed, nil
}

func (r *Repository) getDefenseDeadlineDays(ctx context.Context) int {
	var plazo int
	err := r.runner().QueryRow(ctx, `
		SELECT COALESCE((valor #>> '{}')::INTEGER, 7)
		FROM configuracion
		WHERE clave = 'reporte.plazo_descargo_dias'
	`).Scan(&plazo)
	if err != nil || plazo <= 0 {
		return defaultDefenseDeadlineDays
	}
	return plazo
}

func (r *Repository) GetNotificationEffectivePreference(ctx context.Context, userID uuid.UUID, category string) (notificationPrefState, error) {
	state := notificationPrefState{
		IsCritical:   false,
		PushEnabled:  true,
		InAppEnabled: true,
	}

	err := r.pool.QueryRow(ctx, `
		SELECT
			COALESCE(cn.es_critica OR NOT cn.desactivable, FALSE) AS is_critical,
			COALESCE(pn.push_habilitado, TRUE) AS push_enabled,
			COALESCE(pn.in_app_habilitado, TRUE) AS in_app_enabled
		FROM categoria_notificacion cn
		LEFT JOIN preferencia_notificacion pn
			ON pn.categoria = cn.codigo AND pn.usuario_id = $1
		WHERE cn.codigo = $2
	`, userID, category).Scan(&state.IsCritical, &state.PushEnabled, &state.InAppEnabled)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return state, nil
		}
		return state, db.MapPgError(err)
	}
	return state, nil
}

func (r *Repository) CreateNotification(ctx context.Context, tx pgx.Tx, userID uuid.UUID, category, title, message, priority string, data map[string]any) (*NotificationDTO, error) {
	dataBytes, err := json.Marshal(data)
	if err != nil {
		dataBytes = []byte("{}")
	}

	query := `
		INSERT INTO notificacion (usuario_id, categoria, titulo, mensaje, datos, prioridad)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, usuario_id, categoria, titulo, mensaje, datos, prioridad, leida_at, created_at
	`

	var runner db.DBTX = r.pool
	if tx != nil {
		runner = tx
	}

	var n NotificationDTO
	var rawData []byte
	err = runner.QueryRow(ctx, query, userID, category, title, message, dataBytes, priority).Scan(
		&n.ID, &n.UsuarioID, &n.Categoria, &n.Titulo, &n.Mensaje, &rawData, &n.Prioridad, &n.LeidaAt, &n.CreatedAt,
	)
	if err != nil {
		return nil, db.MapPgError(err)
	}

	if len(rawData) > 0 {
		_ = json.Unmarshal(rawData, &n.Datos)
	}

	return &n, nil
}

func (r *Repository) GetUserNotifications(ctx context.Context, userID uuid.UUID, limit, offset int) ([]NotificationDTO, error) {
	query := `
		SELECT id, usuario_id, categoria, titulo, mensaje, datos, prioridad, leida_at, created_at
		FROM notificacion
		WHERE usuario_id = $1
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`

	rows, err := r.pool.Query(ctx, query, userID, limit, offset)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	list := make([]NotificationDTO, 0)
	for rows.Next() {
		var n NotificationDTO
		var rawData []byte
		if err := rows.Scan(&n.ID, &n.UsuarioID, &n.Categoria, &n.Titulo, &n.Mensaje, &rawData, &n.Prioridad, &n.LeidaAt, &n.CreatedAt); err != nil {
			return nil, db.MapPgError(err)
		}
		if len(rawData) > 0 {
			_ = json.Unmarshal(rawData, &n.Datos)
		}
		list = append(list, n)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	return list, nil
}

func (r *Repository) MarkNotificationsRead(ctx context.Context, userID uuid.UUID, notificationID *uuid.UUID) error {
	var query string
	var args []any

	if notificationID != nil {
		query = `UPDATE notificacion SET leida_at = NOW() WHERE id = $1 AND usuario_id = $2 AND leida_at IS NULL`
		args = []any{*notificationID, userID}
	} else {
		query = `UPDATE notificacion SET leida_at = NOW() WHERE usuario_id = $1 AND leida_at IS NULL`
		args = []any{userID}
	}

	_, err := r.pool.Exec(ctx, query, args...)
	return db.MapPgError(err)
}

func (r *Repository) GetNotificationPreferences(ctx context.Context, userID uuid.UUID) ([]NotificationPrefDTO, error) {
	query := `
		SELECT id, categoria, push_habilitado, in_app_habilitado
		FROM preferencia_notificacion
		WHERE usuario_id = $1
	`
	rows, err := r.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	list := make([]NotificationPrefDTO, 0)
	for rows.Next() {
		var p NotificationPrefDTO
		if err := rows.Scan(&p.ID, &p.Categoria, &p.PushHabilitado, &p.InAppHabilitado); err != nil {
			return nil, db.MapPgError(err)
		}
		list = append(list, p)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	return list, nil
}

func (r *Repository) UpsertNotificationPreference(ctx context.Context, userID uuid.UUID, category string, pushEnabled, inAppEnabled bool) (*NotificationPrefDTO, error) {
	query := `
		INSERT INTO preferencia_notificacion (usuario_id, categoria, push_habilitado, in_app_habilitado)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (usuario_id, categoria)
		DO UPDATE SET push_habilitado = EXCLUDED.push_habilitado, in_app_habilitado = EXCLUDED.in_app_habilitado
		RETURNING id, categoria, push_habilitado, in_app_habilitado
	`
	var p NotificationPrefDTO
	err := r.pool.QueryRow(ctx, query, userID, category, pushEnabled, inAppEnabled).Scan(
		&p.ID, &p.Categoria, &p.PushHabilitado, &p.InAppHabilitado,
	)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	return &p, nil
}

func (r *Repository) CreateReservationChat(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) error {
	query := `
		INSERT INTO chat_reserva (reserva_id, activo)
		VALUES ($1, TRUE)
		ON CONFLICT (reserva_id) DO UPDATE SET activo = TRUE
	`
	var runner db.DBTX = r.pool
	if tx != nil {
		runner = tx
	}

	_, err := runner.Exec(ctx, query, reservaID)
	return db.MapPgError(err)
}

func (r *Repository) CloseReservationChat(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) error {
	query := `
		UPDATE chat_reserva
		SET activo = FALSE, cerrado_at = NOW()
		WHERE reserva_id = $1
	`
	var runner db.DBTX = r.pool
	if tx != nil {
		runner = tx
	}

	_, err := runner.Exec(ctx, query, reservaID)
	return db.MapPgError(err)
}

func (r *Repository) GetUserChats(ctx context.Context, userID uuid.UUID) ([]ChatSummaryDTO, error) {
	query := `
		SELECT c.id, c.reserva_id, c.activo, c.created_at, c.cerrado_at,
		       lm.contenido as ultimo_mensaje,
		       lm.enviado_at as ultimo_enviado_at
		FROM chat_reserva c
		JOIN reserva r ON r.id = c.reserva_id
		JOIN viaje v ON v.id = r.viaje_id
		LEFT JOIN LATERAL (
			SELECT m.contenido, m.enviado_at
			FROM mensaje_chat m
			WHERE m.chat_id = c.id
			ORDER BY m.enviado_at DESC
			LIMIT 1
		) lm ON TRUE
		WHERE r.pasajero_id = $1 OR v.conductor_id = $1
		ORDER BY c.created_at DESC
		LIMIT 50
	`
	rows, err := r.runner().Query(ctx, query, userID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	list := make([]ChatSummaryDTO, 0)
	for rows.Next() {
		var s ChatSummaryDTO
		if err := rows.Scan(&s.ID, &s.ReservaID, &s.Activo, &s.CreatedAt, &s.CerradoAt, &s.UltimoMensaje, &s.UltimoEnviado); err != nil {
			return nil, db.MapPgError(err)
		}
		list = append(list, s)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	return list, nil
}

func (r *Repository) GetChatMessages(ctx context.Context, reservaID, userID uuid.UUID, limit, offset int) ([]ChatMessageDTO, error) {
	if limit <= 0 {
		limit = 50
	} else if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}

	var chatID uuid.UUID
	var pasajeroID, conductorID uuid.UUID
	err := r.runner().QueryRow(ctx, `
		SELECT c.id, r.pasajero_id, v.conductor_id
		FROM chat_reserva c
		JOIN reserva r ON r.id = c.reserva_id
		JOIN viaje v ON v.id = r.viaje_id
		WHERE r.id = $1
	`, reservaID).Scan(&chatID, &pasajeroID, &conductorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.NotFound("El chat de la reserva no existe.")
		}
		return nil, db.MapPgError(err)
	}
	if userID != pasajeroID && userID != conductorID {
		return nil, httpx.Forbidden("No tienes permisos para ver los mensajes de este chat.")
	}

	query := `
		SELECT m.id, m.chat_id, m.remitente_id, m.client_event_id, m.tipo, m.contenido, m.archivo,
		       CASE WHEN m.ubicacion IS NOT NULL THEN ST_Y(m.ubicacion::geometry) ELSE NULL END as lat,
		       CASE WHEN m.ubicacion IS NOT NULL THEN ST_X(m.ubicacion::geometry) ELSE NULL END as lng,
		       m.enviado_at, m.leido_at
		FROM mensaje_chat m
		WHERE m.chat_id = $1
		ORDER BY m.enviado_at ASC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.runner().Query(ctx, query, chatID, limit, offset)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	list := make([]ChatMessageDTO, 0)
	for rows.Next() {
		var m ChatMessageDTO
		if err := rows.Scan(&m.ID, &m.ChatID, &m.RemitenteID, &m.ClientEventID, &m.Tipo, &m.Contenido, &m.Archivo, &m.Lat, &m.Lng, &m.EnviadoAt, &m.LeidoAt); err != nil {
			return nil, db.MapPgError(err)
		}
		list = append(list, m)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	return list, nil
}

func (r *Repository) InsertChatMessage(ctx context.Context, reservaID, senderID uuid.UUID, req SendChatMessageReq) (*ChatMessageDTO, error) {
	var chatID uuid.UUID
	var activo bool
	var pasajeroID, conductorID uuid.UUID
	err := r.pool.QueryRow(ctx, `
		SELECT c.id, c.activo, r.pasajero_id, v.conductor_id
		FROM chat_reserva c
		JOIN reserva r ON r.id = c.reserva_id
		JOIN viaje v ON v.id = r.viaje_id
		WHERE r.id = $1
	`, reservaID).Scan(&chatID, &activo, &pasajeroID, &conductorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.NotFound("El chat de la reserva no existe.")
		}
		return nil, db.MapPgError(err)
	}

	if senderID != pasajeroID && senderID != conductorID {
		return nil, httpx.Forbidden("No tienes permisos para enviar mensajes en este chat.")
	}

	if !activo {
		return nil, httpx.Conflict("CHAT_CLOSED", "El chat para esta reserva se encuentra cerrado.")
	}

	if req.ClientEventID != nil {
		var existing ChatMessageDTO
		errEx := r.pool.QueryRow(ctx, `
			SELECT id, chat_id, remitente_id, client_event_id, tipo, contenido, archivo,
			       CASE WHEN ubicacion IS NOT NULL THEN ST_Y(ubicacion::geometry) ELSE NULL END as lat,
			       CASE WHEN ubicacion IS NOT NULL THEN ST_X(ubicacion::geometry) ELSE NULL END as lng,
			       enviado_at, leido_at
			FROM mensaje_chat WHERE client_event_id = $1
		`, *req.ClientEventID).Scan(
			&existing.ID, &existing.ChatID, &existing.RemitenteID, &existing.ClientEventID,
			&existing.Tipo, &existing.Contenido, &existing.Archivo, &existing.Lat, &existing.Lng,
			&existing.EnviadoAt, &existing.LeidoAt,
		)
		if errEx == nil {
			if existing.ChatID != chatID || existing.RemitenteID != senderID {
				return nil, httpx.Conflict("CONFLICT", "El client_event_id ya fue utilizado.")
			}
			return &existing, nil
		}
	}

	var wkt *string
	if req.Lat != nil && req.Lng != nil {
		str := fmt.Sprintf("SRID=4326;POINT(%.8f %.8f)", *req.Lng, *req.Lat)
		wkt = &str
	}

	query := `
		INSERT INTO mensaje_chat (chat_id, remitente_id, client_event_id, tipo, contenido, archivo, ubicacion)
		VALUES ($1, $2, $3, $4, $5, $6, CASE WHEN $7::text IS NOT NULL THEN ST_GeogFromText($7) ELSE NULL END)
		RETURNING id, chat_id, remitente_id, client_event_id, tipo, contenido, archivo,
		          CASE WHEN ubicacion IS NOT NULL THEN ST_Y(ubicacion::geometry) ELSE NULL END as lat,
		          CASE WHEN ubicacion IS NOT NULL THEN ST_X(ubicacion::geometry) ELSE NULL END as lng,
		          enviado_at, leido_at
	`

	var m ChatMessageDTO
	err = r.pool.QueryRow(ctx, query, chatID, senderID, req.ClientEventID, req.Tipo, req.Contenido, req.Archivo, wkt).Scan(
		&m.ID, &m.ChatID, &m.RemitenteID, &m.ClientEventID, &m.Tipo, &m.Contenido, &m.Archivo, &m.Lat, &m.Lng, &m.EnviadoAt, &m.LeidoAt,
	)
	if err != nil {
		return nil, db.MapPgError(err)
	}

	return &m, nil
}

func (r *Repository) ReportChatMessage(ctx context.Context, msgID, reporterID uuid.UUID, motivo string) error {
	var pasajeroID, conductorID uuid.UUID
	err := r.pool.QueryRow(ctx, `
		SELECT r.pasajero_id, v.conductor_id
		FROM mensaje_chat m
		JOIN chat_reserva c ON c.id = m.chat_id
		JOIN reserva r ON r.id = c.reserva_id
		JOIN viaje v ON v.id = r.viaje_id
		WHERE m.id = $1
	`, msgID).Scan(&pasajeroID, &conductorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("El mensaje no existe.")
		}
		return db.MapPgError(err)
	}
	if reporterID != pasajeroID && reporterID != conductorID {
		return httpx.Forbidden("No participas en el chat de este mensaje.")
	}

	query := `
		INSERT INTO mensaje_reporte (mensaje_id, reportado_por, motivo)
		VALUES ($1, $2, $3)
	`
	_, err = r.pool.Exec(ctx, query, msgID, reporterID, motivo)
	return db.MapPgError(err)
}

func (r *Repository) CreateSOSAlert(ctx context.Context, userID uuid.UUID, req CreateSOSReq, emergencyContacts []uuid.UUID) (*SOSAlertDTO, bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, false, db.MapPgError(err)
	}
	defer tx.Rollback(ctx)

	var conductorID uuid.UUID
	var estadoViaje string
	err = tx.QueryRow(ctx, `
		SELECT conductor_id, estado
		FROM viaje
		WHERE id = $1
	`, req.ViajeID).Scan(&conductorID, &estadoViaje)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, httpx.NotFound("El viaje no existe.")
		}
		return nil, false, db.MapPgError(err)
	}

	if conductorID == userID {
		if req.ReservaID != nil {
			var validRes bool
			err = tx.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1 FROM reserva
					WHERE id = $1 AND viaje_id = $2
				)
			`, *req.ReservaID, req.ViajeID).Scan(&validRes)
			if err != nil {
				return nil, false, db.MapPgError(err)
			}
			if !validRes {
				return nil, false, httpx.Forbidden("La reserva indicada no pertenece al viaje.")
			}
		}
	} else {
		var isActivePassenger bool
		if req.ReservaID != nil {
			err = tx.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1 FROM reserva
					WHERE id = $1
					  AND viaje_id = $2
					  AND pasajero_id = $3
					  AND estado IN ('confirmada', 'en_curso')
				)
			`, *req.ReservaID, req.ViajeID, userID).Scan(&isActivePassenger)
		} else {
			err = tx.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1 FROM reserva
					WHERE viaje_id = $1
					  AND pasajero_id = $2
					  AND estado IN ('confirmada', 'en_curso')
				)
			`, req.ViajeID, userID).Scan(&isActivePassenger)
		}
		if err != nil {
			return nil, false, db.MapPgError(err)
		}
		if !isActivePassenger {
			return nil, false, httpx.Forbidden("Solo el conductor o pasajeros con reserva activa pueden activar SOS en este viaje.")
		}
	}

	if estadoViaje != "en_curso" {
		return nil, false, httpx.Conflict("TRIP_NOT_ACTIVE", "Solo se puede activar una alerta SOS en un viaje en curso.")
	}

	if req.ClientEventID != nil {
		var existing SOSAlertDTO
		errEx := tx.QueryRow(ctx, `
			SELECT id, viaje_id, reserva_id, usuario_id, client_event_id, estado, llamada_emergencia_realizada, generado_at
			FROM alerta_sos WHERE client_event_id = $1
		`, *req.ClientEventID).Scan(
			&existing.ID, &existing.ViajeID, &existing.ReservaID, &existing.UsuarioID,
			&existing.ClientEventID, &existing.Estado, &existing.LlamadaEmergenciaRealiz, &existing.GeneradoAt,
		)
		if errEx == nil {
			if existing.UsuarioID != userID {
				return nil, false, httpx.Conflict("CONFLICT", "El client_event_id ya fue utilizado.")
			}
			return &existing, false, nil
		}
		if !errors.Is(errEx, pgx.ErrNoRows) {
			return nil, false, db.MapPgError(errEx)
		}
	}

	pointWKT := fmt.Sprintf("SRID=4326;POINT(%.8f %.8f)", req.Lng, req.Lat)

	query := `
		INSERT INTO alerta_sos (viaje_id, reserva_id, usuario_id, client_event_id, ubicacion, descripcion, llamada_emergencia_realizada)
		VALUES ($1, $2, $3, $4, ST_GeogFromText($5), $6, $7)
		ON CONFLICT (client_event_id) DO NOTHING
		RETURNING id, viaje_id, reserva_id, usuario_id, client_event_id, estado, llamada_emergencia_realizada, generado_at
	`

	var s SOSAlertDTO
	err = tx.QueryRow(ctx, query, req.ViajeID, req.ReservaID, userID, req.ClientEventID, pointWKT, req.Descripcion, req.LlamadaEmergenciaRealiz).Scan(
		&s.ID, &s.ViajeID, &s.ReservaID, &s.UsuarioID, &s.ClientEventID, &s.Estado, &s.LlamadaEmergenciaRealiz, &s.GeneradoAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) && req.ClientEventID != nil {
			var existing SOSAlertDTO
			errEx := tx.QueryRow(ctx, `
				SELECT id, viaje_id, reserva_id, usuario_id, client_event_id, estado, llamada_emergencia_realizada, generado_at
				FROM alerta_sos WHERE client_event_id = $1
			`, *req.ClientEventID).Scan(
				&existing.ID, &existing.ViajeID, &existing.ReservaID, &existing.UsuarioID,
				&existing.ClientEventID, &existing.Estado, &existing.LlamadaEmergenciaRealiz, &existing.GeneradoAt,
			)
			if errEx != nil {
				return nil, false, db.MapPgError(errEx)
			}
			if existing.UsuarioID != userID {
				return nil, false, httpx.Conflict("CONFLICT", "El client_event_id ya fue utilizado.")
			}
			return &existing, false, nil
		}
		return nil, false, db.MapPgError(err)
	}

	if err := insertSOSDestinatariosTx(ctx, tx, s.ID, emergencyContacts); err != nil {
		return nil, false, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, false, db.MapPgError(err)
	}

	return &s, true, nil
}

func insertSOSDestinatariosTx(ctx context.Context, tx pgx.Tx, sosID uuid.UUID, emergencyContacts []uuid.UUID) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO alerta_sos_destinatario (alerta_sos_id, tipo_destinatario, destino, estado_envio, enviado_at)
		VALUES ($1, 'plataforma', 'soporte_plataforma', 'enviado', NOW())
	`, sosID)
	if err != nil {
		return db.MapPgError(err)
	}

	for _, contactID := range emergencyContacts {
		_, err = tx.Exec(ctx, `
			INSERT INTO alerta_sos_destinatario (alerta_sos_id, contacto_emergencia_id, tipo_destinatario, estado_envio, enviado_at)
			VALUES ($1, $2, 'contacto', 'enviado', NOW())
		`, sosID, contactID)
		if err != nil {
			return db.MapPgError(err)
		}
	}

	return nil
}

func (r *Repository) CreateIncident(ctx context.Context, reporterID uuid.UUID, req CreateIncidentReq) (*IncidentDTO, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer tx.Rollback(ctx)

	var conductorID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT conductor_id FROM viaje WHERE id = $1`, req.ViajeID).Scan(&conductorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.NotFound("El viaje no existe.")
		}
		return nil, db.MapPgError(err)
	}

	if req.ReservaID != nil {
		var resViajeID, pasajeroID uuid.UUID
		err = tx.QueryRow(ctx, `
			SELECT viaje_id, pasajero_id
			FROM reserva
			WHERE id = $1
		`, *req.ReservaID).Scan(&resViajeID, &pasajeroID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, httpx.NotFound("La reserva no existe.")
			}
			return nil, db.MapPgError(err)
		}
		if resViajeID != req.ViajeID {
			return nil, httpx.BadRequest("La reserva no pertenece al viaje indicado.")
		}
		if reporterID != conductorID && reporterID != pasajeroID {
			return nil, httpx.Forbidden("No participas en esta reserva.")
		}
	} else if reporterID != conductorID {
		var participates bool
		err = tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM reserva
				WHERE viaje_id = $1 AND pasajero_id = $2
			)
		`, req.ViajeID, reporterID).Scan(&participates)
		if err != nil {
			return nil, db.MapPgError(err)
		}
		if !participates {
			return nil, httpx.Forbidden("No participas en este viaje.")
		}
	}

	if req.ClientEventID != nil {
		var existing IncidentDTO
		errEx := tx.QueryRow(ctx, `
			SELECT id, viaje_id, reserva_id, reportado_por, categoria_id, client_event_id, descripcion, estado, prioridad, created_at
			FROM incidente WHERE client_event_id = $1
		`, *req.ClientEventID).Scan(
			&existing.ID, &existing.ViajeID, &existing.ReservaID, &existing.ReportadoPor,
			&existing.CategoriaID, &existing.ClientEventID, &existing.Descripcion, &existing.Estado, &existing.Prioridad, &existing.CreatedAt,
		)
		if errEx == nil {
			if existing.ReportadoPor != reporterID {
				return nil, httpx.Conflict("CONFLICT", "El client_event_id ya fue utilizado.")
			}
			return &existing, nil
		}
		if !errors.Is(errEx, pgx.ErrNoRows) {
			return nil, db.MapPgError(errEx)
		}
	}

	var wkt *string
	if req.Lat != nil && req.Lng != nil {
		str := fmt.Sprintf("SRID=4326;POINT(%.8f %.8f)", *req.Lng, *req.Lat)
		wkt = &str
	}

	query := `
		INSERT INTO incidente (viaje_id, reserva_id, reportado_por, categoria_id, client_event_id, descripcion, ubicacion)
		VALUES ($1, $2, $3, $4, $5, $6, CASE WHEN $7::text IS NOT NULL THEN ST_GeogFromText($7) ELSE NULL END)
		RETURNING id, viaje_id, reserva_id, reportado_por, categoria_id, client_event_id, descripcion, estado, prioridad, created_at
	`

	var inc IncidentDTO
	err = tx.QueryRow(ctx, query, req.ViajeID, req.ReservaID, reporterID, req.CategoriaID, req.ClientEventID, req.Descripcion, wkt).Scan(
		&inc.ID, &inc.ViajeID, &inc.ReservaID, &inc.ReportadoPor, &inc.CategoriaID, &inc.ClientEventID, &inc.Descripcion, &inc.Estado, &inc.Prioridad, &inc.CreatedAt,
	)
	if err != nil {
		return nil, db.MapPgError(err)
	}

	for _, archivo := range req.Evidencias {
		trimmed := strings.TrimSpace(archivo)
		if trimmed == "" {
			continue
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO incidente_evidencia (incidente_id, archivo) VALUES ($1, $2)
		`, inc.ID, trimmed)
		if err != nil {
			return nil, db.MapPgError(err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, db.MapPgError(err)
	}

	return &inc, nil
}

func (r *Repository) CreateReport(ctx context.Context, reporterID uuid.UUID, req CreateReportReq) (*ReportDTO, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer tx.Rollback(ctx)

	var resViajeID, pasajeroID, conductorID uuid.UUID
	err = tx.QueryRow(ctx, `
		SELECT r.viaje_id, r.pasajero_id, v.conductor_id
		FROM reserva r
		JOIN viaje v ON v.id = r.viaje_id
		WHERE r.id = $1
	`, req.ReservaID).Scan(&resViajeID, &pasajeroID, &conductorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.NotFound("La reserva no existe.")
		}
		return nil, db.MapPgError(err)
	}
	if resViajeID != req.ViajeID {
		return nil, httpx.BadRequest("La reserva no pertenece al viaje indicado.")
	}
	if reporterID != pasajeroID && reporterID != conductorID {
		return nil, httpx.Forbidden("No participas en este viaje o reserva.")
	}

	if req.ReportadoID != conductorID && req.ReportadoID != pasajeroID {
		var reportedInTrip bool
		err = tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM reserva
				WHERE viaje_id = $1 AND pasajero_id = $2
			)
		`, req.ViajeID, req.ReportadoID).Scan(&reportedInTrip)
		if err != nil {
			return nil, db.MapPgError(err)
		}
		if !reportedInTrip {
			return nil, httpx.Forbidden("El usuario reportado no participa en este viaje.")
		}
	}

	categoriaNombre := strings.TrimSpace(req.CategoriaNombre)
	categoriaPrincipalID := req.CategoriaPrincipalID
	if categoriaPrincipalID == uuid.Nil {
		err = tx.QueryRow(ctx, `
			SELECT id
			FROM categoria_reporte
			WHERE LOWER(nombre) = LOWER($1) AND activo = TRUE
			LIMIT 1
		`, categoriaNombre).Scan(&categoriaPrincipalID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, httpx.BadRequest("La categoria de reporte indicada no existe.")
			}
			return nil, db.MapPgError(err)
		}
	} else if categoriaNombre == "" {
		if scanErr := tx.QueryRow(ctx, `
			SELECT COALESCE(nombre, '')
			FROM categoria_reporte
			WHERE id = $1
		`, categoriaPrincipalID).Scan(&categoriaNombre); scanErr == nil {
			categoriaNombre = strings.TrimSpace(categoriaNombre)
		}
	}

	query := `
		INSERT INTO reporte (viaje_id, reserva_id, reportante_id, reportado_id, categoria_principal_id, descripcion, notificado_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())
		RETURNING id, viaje_id, reserva_id, reportante_id, reportado_id, categoria_principal_id, descripcion, estado, notificado_at, created_at
	`

	var rep ReportDTO
	err = tx.QueryRow(ctx, query, req.ViajeID, req.ReservaID, reporterID, req.ReportadoID, categoriaPrincipalID, req.Descripcion).Scan(
		&rep.ID, &rep.ViajeID, &rep.ReservaID, &rep.ReportanteID, &rep.ReportadoID, &rep.CategoriaPrincipalID, &rep.Descripcion, &rep.Estado, &rep.NotificadoAt, &rep.CreatedAt,
	)
	if err != nil {
		return nil, db.MapPgError(err)
	}

	for _, catID := range req.CategoriasAdicionales {
		_, err = tx.Exec(ctx, `
			INSERT INTO reporte_categoria (reporte_id, categoria_id) VALUES ($1, $2) ON CONFLICT DO NOTHING
		`, rep.ID, catID)
		if err != nil {
			return nil, db.MapPgError(err)
		}
	}

	for _, archivo := range req.Evidencias {
		trimmed := strings.TrimSpace(archivo)
		if trimmed == "" {
			continue
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO reporte_evidencia (reporte_id, subido_por, archivo) VALUES ($1, $2, $3)
		`, rep.ID, reporterID, trimmed)
		if err != nil {
			return nil, db.MapPgError(err)
		}
	}

	var responsableID *uuid.UUID
	if r.reviewerQueue != nil {
		responsableID, err = r.reviewerQueue.PickAvailableReviewer(ctx, tx, supportStaffRoles, []uuid.UUID{reporterID, req.ReportadoID})
		if err != nil {
			return nil, db.MapPgError(err)
		}
	}
	rep.CategoriaNombre = categoriaNombre
	rep.ResponsableID = responsableID

	_, err = tx.Exec(ctx, `
		INSERT INTO investigacion (reporte_id, responsable_id, estado) VALUES ($1, $2, 'abierta') ON CONFLICT DO NOTHING
	`, rep.ID, responsableID)
	if err != nil {
		return nil, db.MapPgError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, db.MapPgError(err)
	}

	return &rep, nil
}

func (r *Repository) GetReceivedReports(ctx context.Context, userID uuid.UUID) ([]ReceivedReportDTO, error) {
	plazoDias := r.getDefenseDeadlineDays(ctx)
	now := time.Now().UTC()

	query := `
		SELECT id, viaje_id, reserva_id, reportante_id, reportado_id, categoria_principal_id, descripcion, estado, notificado_at, created_at
		FROM reporte
		WHERE reportado_id = $1
		ORDER BY created_at DESC
		LIMIT 100
	`
	rows, err := r.runner().Query(ctx, query, userID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	list := make([]ReceivedReportDTO, 0)
	reportIDs := make([]uuid.UUID, 0)
	idxByID := make(map[uuid.UUID]int)

	for rows.Next() {
		var rep ReportDTO
		if err := rows.Scan(&rep.ID, &rep.ViajeID, &rep.ReservaID, &rep.ReportanteID, &rep.ReportadoID, &rep.CategoriaPrincipalID, &rep.Descripcion, &rep.Estado, &rep.NotificadoAt, &rep.CreatedAt); err != nil {
			return nil, db.MapPgError(err)
		}
		item := ReceivedReportDTO{
			ReportDTO:     rep,
			DiasRestantes: computeDiasRestantes(rep.NotificadoAt, now, plazoDias),
			Evidencias:    make([]string, 0),
		}
		idxByID[rep.ID] = len(list)
		reportIDs = append(reportIDs, rep.ID)
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}

	if len(reportIDs) > 0 {
		evRows, err := r.runner().Query(ctx, `
			SELECT reporte_id, archivo
			FROM reporte_evidencia
			WHERE reporte_id = ANY($1)
			ORDER BY created_at ASC
		`, reportIDs)
		if err != nil {
			return nil, db.MapPgError(err)
		}
		defer evRows.Close()

		for evRows.Next() {
			var repID uuid.UUID
			var archivo string
			if err := evRows.Scan(&repID, &archivo); err != nil {
				return nil, db.MapPgError(err)
			}
			if idx, ok := idxByID[repID]; ok {
				list[idx].Evidencias = append(list[idx].Evidencias, archivo)
			}
		}
		if err := evRows.Err(); err != nil {
			return nil, db.MapPgError(err)
		}
	}

	return list, nil
}

func (r *Repository) CreateDefense(ctx context.Context, reporteID, userID uuid.UUID, req PresentDefenseReq) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return db.MapPgError(err)
	}
	defer tx.Rollback(ctx)

	var reportadoID uuid.UUID
	var notificadoAt *time.Time
	err = tx.QueryRow(ctx, `SELECT reportado_id, notificado_at FROM reporte WHERE id = $1`, reporteID).Scan(&reportadoID, &notificadoAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("El reporte no existe.")
		}
		return db.MapPgError(err)
	}
	if reportadoID != userID {
		return httpx.Forbidden("No tienes permisos para presentar descargos en este reporte.")
	}

	var descargoID uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO descargo (reporte_id, usuario_id, mensaje)
		VALUES ($1, $2, $3)
		RETURNING id
	`, reporteID, userID, req.Mensaje).Scan(&descargoID)
	if err != nil {
		return db.MapPgError(err)
	}

	for _, archivo := range req.Evidencias {
		trimmed := strings.TrimSpace(archivo)
		if trimmed == "" {
			continue
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO descargo_evidencia (descargo_id, archivo) VALUES ($1, $2)
		`, descargoID, trimmed)
		if err != nil {
			return db.MapPgError(err)
		}
	}

	return db.MapPgError(tx.Commit(ctx))
}

func (r *Repository) CreateSanctionAppeal(ctx context.Context, sancionID, userID uuid.UUID, motivo string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return db.MapPgError(err)
	}
	defer tx.Rollback(ctx)

	var ownerID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT usuario_id FROM sancion WHERE id = $1`, sancionID).Scan(&ownerID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("La sancion no existe.")
		}
		return db.MapPgError(err)
	}
	if ownerID != userID {
		return httpx.Forbidden("No tienes permisos para apelar esta sancion.")
	}

	query := `
		INSERT INTO apelacion_sancion (sancion_id, usuario_id, motivo)
		VALUES ($1, $2, $3)
	`
	_, err = tx.Exec(ctx, query, sancionID, userID, motivo)
	if err != nil {
		return db.MapPgError(err)
	}

	return db.MapPgError(tx.Commit(ctx))
}

func (r *Repository) CreateTicket(ctx context.Context, userID uuid.UUID, req CreateTicketReq) (*TicketDTO, error) {
	prioridad := strings.TrimSpace(req.Prioridad)
	if prioridad == "" {
		prioridad = "normal"
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer tx.Rollback(ctx)

	var responsableID *uuid.UUID
	if r.reviewerQueue != nil {
		responsableID, err = r.reviewerQueue.PickAvailableReviewer(ctx, tx, supportStaffRoles, []uuid.UUID{userID})
		if err != nil {
			return nil, db.MapPgError(err)
		}
	}

	query := `
		INSERT INTO ticket_soporte (usuario_id, viaje_id, reserva_id, pago_id, categoria, asunto, descripcion, prioridad, asignado_a)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, codigo, usuario_id, viaje_id, reserva_id, pago_id, categoria, asunto, descripcion, prioridad, estado, asignado_a, created_at, updated_at
	`

	var t TicketDTO
	err = tx.QueryRow(ctx, query, userID, req.ViajeID, req.ReservaID, req.PagoID, req.Categoria, req.Asunto, req.Descripcion, prioridad, responsableID).Scan(
		&t.ID, &t.Codigo, &t.UsuarioID, &t.ViajeID, &t.ReservaID, &t.PagoID, &t.Categoria, &t.Asunto, &t.Descripcion, &t.Prioridad, &t.Estado, &t.AsignadoA, &t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return nil, db.MapPgError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, db.MapPgError(err)
	}
	return &t, nil
}

func (r *Repository) GetUserTickets(ctx context.Context, userID uuid.UUID) ([]TicketDTO, error) {
	query := `
		SELECT id, codigo, usuario_id, viaje_id, reserva_id, pago_id, categoria, asunto, descripcion, prioridad, estado, created_at, updated_at
		FROM ticket_soporte
		WHERE usuario_id = $1
		ORDER BY updated_at DESC
		LIMIT 100
	`
	rows, err := r.runner().Query(ctx, query, userID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	list := make([]TicketDTO, 0)
	for rows.Next() {
		var t TicketDTO
		if err := rows.Scan(&t.ID, &t.Codigo, &t.UsuarioID, &t.ViajeID, &t.ReservaID, &t.PagoID, &t.Categoria, &t.Asunto, &t.Descripcion, &t.Prioridad, &t.Estado, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, db.MapPgError(err)
		}
		list = append(list, t)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	return list, nil
}

func (r *Repository) AddTicketMessage(ctx context.Context, ticketID, autorID uuid.UUID, req AddTicketMessageReq) (*TicketMessageDTO, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer tx.Rollback(ctx)

	var ownerID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT usuario_id FROM ticket_soporte WHERE id = $1`, ticketID).Scan(&ownerID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.NotFound("El ticket de soporte no existe.")
		}
		return nil, db.MapPgError(err)
	}

	if ownerID != autorID {
		isStaff, errRole := r.userHasSupportRole(ctx, tx, autorID)
		if errRole != nil {
			return nil, errRole
		}
		if !isStaff {
			return nil, httpx.Forbidden("No tienes permisos para enviar mensajes en este ticket.")
		}
	}

	query := `
		INSERT INTO ticket_mensaje (ticket_id, autor_id, mensaje, interno)
		VALUES ($1, $2, $3, FALSE)
		RETURNING id, ticket_id, autor_id, mensaje, interno, created_at
	`

	var msg TicketMessageDTO
	err = tx.QueryRow(ctx, query, ticketID, autorID, req.Mensaje).Scan(
		&msg.ID, &msg.TicketID, &msg.AutorID, &msg.Mensaje, &msg.Interno, &msg.CreatedAt,
	)
	if err != nil {
		return nil, db.MapPgError(err)
	}

	msg.Adjuntos = make([]string, 0, len(req.Adjuntos))
	for _, adj := range req.Adjuntos {
		trimmed := strings.TrimSpace(adj)
		if trimmed == "" {
			continue
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO ticket_adjunto (ticket_id, mensaje_id, archivo) VALUES ($1, $2, $3)
		`, ticketID, msg.ID, trimmed)
		if err != nil {
			return nil, db.MapPgError(err)
		}
		msg.Adjuntos = append(msg.Adjuntos, trimmed)
	}

	if _, err = tx.Exec(ctx, `UPDATE ticket_soporte SET updated_at = NOW() WHERE id = $1`, ticketID); err != nil {
		return nil, db.MapPgError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, db.MapPgError(err)
	}

	return &msg, nil
}

func (r *Repository) GetTicketMessages(ctx context.Context, ticketID, userID uuid.UUID) ([]TicketMessageDTO, error) {
	var ownerID uuid.UUID
	err := r.runner().QueryRow(ctx, `SELECT usuario_id FROM ticket_soporte WHERE id = $1`, ticketID).Scan(&ownerID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.NotFound("El ticket de soporte no existe.")
		}
		return nil, db.MapPgError(err)
	}

	isStaff := false
	if ownerID != userID {
		isStaff, err = r.userHasSupportRole(ctx, r.runner(), userID)
		if err != nil {
			return nil, err
		}
		if !isStaff {
			return nil, httpx.Forbidden("No tienes permisos para ver los mensajes de este ticket.")
		}
	}

	query := `
		SELECT tm.id, tm.ticket_id, tm.autor_id, tm.mensaje, tm.interno, tm.created_at
		FROM ticket_mensaje tm
		WHERE tm.ticket_id = $1 AND ($2::boolean OR tm.interno = FALSE)
		ORDER BY tm.created_at ASC
		LIMIT 200
	`
	rows, err := r.runner().Query(ctx, query, ticketID, isStaff)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	list := make([]TicketMessageDTO, 0)
	msgIDs := make([]uuid.UUID, 0)
	idxByID := make(map[uuid.UUID]int)

	for rows.Next() {
		var tm TicketMessageDTO
		if err := rows.Scan(&tm.ID, &tm.TicketID, &tm.AutorID, &tm.Mensaje, &tm.Interno, &tm.CreatedAt); err != nil {
			return nil, db.MapPgError(err)
		}
		tm.Adjuntos = make([]string, 0)
		idxByID[tm.ID] = len(list)
		msgIDs = append(msgIDs, tm.ID)
		list = append(list, tm)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}

	if len(msgIDs) > 0 {
		attRows, err := r.runner().Query(ctx, `
			SELECT mensaje_id, archivo
			FROM ticket_adjunto
			WHERE ticket_id = $1 AND mensaje_id = ANY($2)
			ORDER BY created_at ASC
		`, ticketID, msgIDs)
		if err != nil {
			return nil, db.MapPgError(err)
		}
		defer attRows.Close()

		for attRows.Next() {
			var msgID uuid.UUID
			var archivo string
			if err := attRows.Scan(&msgID, &archivo); err != nil {
				return nil, db.MapPgError(err)
			}
			if idx, ok := idxByID[msgID]; ok {
				list[idx].Adjuntos = append(list[idx].Adjuntos, archivo)
			}
		}
		if err := attRows.Err(); err != nil {
			return nil, db.MapPgError(err)
		}
	}

	return list, nil
}
