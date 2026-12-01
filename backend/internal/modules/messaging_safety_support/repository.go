package messagingsafetysupport

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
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

	var runner db.QueryRunner = r.pool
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

	var list []NotificationDTO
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

	var list []NotificationPrefDTO
	for rows.Next() {
		var p NotificationPrefDTO
		if err := rows.Scan(&p.ID, &p.Categoria, &p.PushHabilitado, &p.InAppHabilitado); err != nil {
			return nil, db.MapPgError(err)
		}
		list = append(list, p)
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
	var runner db.QueryRunner = r.pool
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
	var runner db.QueryRunner = r.pool
	if tx != nil {
		runner = tx
	}

	_, err := runner.Exec(ctx, query, reservaID)
	return db.MapPgError(err)
}

func (r *Repository) GetUserChats(ctx context.Context, userID uuid.UUID) ([]ChatSummaryDTO, error) {
	query := `
		SELECT c.id, c.reserva_id, c.activo, c.created_at, c.cerrado_at,
		       (SELECT m.contenido FROM mensaje_chat m WHERE m.chat_id = c.id ORDER BY m.enviado_at DESC LIMIT 1) as ultimo_mensaje,
		       (SELECT m.enviado_at FROM mensaje_chat m WHERE m.chat_id = c.id ORDER BY m.enviado_at DESC LIMIT 1) as ultimo_enviado_at
		FROM chat_reserva c
		JOIN reserva r ON r.id = c.reserva_id
		JOIN viaje v ON v.id = r.viaje_id
		WHERE r.pasajero_id = $1 OR v.conductor_id = $1
		ORDER BY c.created_at DESC
	`
	rows, err := r.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	var list []ChatSummaryDTO
	for rows.Next() {
		var s ChatSummaryDTO
		if err := rows.Scan(&s.ID, &s.ReservaID, &s.Activo, &s.CreatedAt, &s.CerradoAt, &s.UltimoMensaje, &s.UltimoEnviado); err != nil {
			return nil, db.MapPgError(err)
		}
		list = append(list, s)
	}
	return list, nil
}

func (r *Repository) GetChatMessages(ctx context.Context, reservaID, userID uuid.UUID, limit, offset int) ([]ChatMessageDTO, error) {
	query := `
		SELECT m.id, m.chat_id, m.remitente_id, m.client_event_id, m.tipo, m.contenido, m.archivo,
		       CASE WHEN m.ubicacion IS NOT NULL THEN ST_Y(m.ubicacion::geometry) ELSE NULL END as lat,
		       CASE WHEN m.ubicacion IS NOT NULL THEN ST_X(m.ubicacion::geometry) ELSE NULL END as lng,
		       m.enviado_at, m.leido_at
		FROM mensaje_chat m
		JOIN chat_reserva c ON c.id = m.chat_id
		JOIN reserva r ON r.id = c.reserva_id
		JOIN viaje v ON v.id = r.viaje_id
		WHERE r.id = $1 AND (r.pasajero_id = $2 OR v.conductor_id = $2)
		ORDER BY m.enviado_at ASC
		LIMIT $3 OFFSET $4
	`
	rows, err := r.pool.Query(ctx, query, reservaID, userID, limit, offset)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	var list []ChatMessageDTO
	for rows.Next() {
		var m ChatMessageDTO
		if err := rows.Scan(&m.ID, &m.ChatID, &m.RemitenteID, &m.ClientEventID, &m.Tipo, &m.Contenido, &m.Archivo, &m.Lat, &m.Lng, &m.EnviadoAt, &m.LeidoAt); err != nil {
			return nil, db.MapPgError(err)
		}
		list = append(list, m)
	}
	return list, nil
}

func (r *Repository) InsertChatMessage(ctx context.Context, reservaID, senderID uuid.UUID, req SendChatMessageReq) (*ChatMessageDTO, error) {
	var chatID uuid.UUID
	var activo bool
	err := r.pool.QueryRow(ctx, `
		SELECT c.id, c.activo
		FROM chat_reserva c
		JOIN reserva r ON r.id = c.reserva_id
		JOIN viaje v ON v.id = r.viaje_id
		WHERE r.id = $1 AND (r.pasajero_id = $2 OR v.conductor_id = $2)
	`, reservaID, senderID).Scan(&chatID, &activo)
	if err != nil {
		return nil, db.MapPgError(err)
	}

	if !activo {
		return nil, fmt.Errorf("el chat para la reserva %s esta cerrado", reservaID)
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
	query := `
		INSERT INTO mensaje_reporte (mensaje_id, reportado_por, motivo)
		VALUES ($1, $2, $3)
	`
	_, err := r.pool.Exec(ctx, query, msgID, reporterID, motivo)
	return db.MapPgError(err)
}

func (r *Repository) CreateSOSAlert(ctx context.Context, userID uuid.UUID, req CreateSOSReq) (*SOSAlertDTO, error) {
	if req.ClientEventID != nil {
		var existing SOSAlertDTO
		errEx := r.pool.QueryRow(ctx, `
			SELECT id, viaje_id, reserva_id, usuario_id, client_event_id, estado, llamada_emergencia_realizada, generado_at
			FROM alerta_sos WHERE client_event_id = $1
		`, *req.ClientEventID).Scan(
			&existing.ID, &existing.ViajeID, &existing.ReservaID, &existing.UsuarioID,
			&existing.ClientEventID, &existing.Estado, &existing.LlamadaEmergenciaRealiz, &existing.GeneradoAt,
		)
		if errEx == nil {
			return &existing, nil
		}
	}

	pointWKT := fmt.Sprintf("SRID=4326;POINT(%.8f %.8f)", req.Lng, req.Lat)

	query := `
		INSERT INTO alerta_sos (viaje_id, reserva_id, usuario_id, client_event_id, ubicacion, descripcion, llamada_emergencia_realizada)
		VALUES ($1, $2, $3, $4, ST_GeogFromText($5), $6, $7)
		RETURNING id, viaje_id, reserva_id, usuario_id, client_event_id, estado, llamada_emergencia_realizada, generado_at
	`

	var s SOSAlertDTO
	err := r.pool.QueryRow(ctx, query, req.ViajeID, req.ReservaID, userID, req.ClientEventID, pointWKT, req.Descripcion, req.LlamadaEmergenciaRealiz).Scan(
		&s.ID, &s.ViajeID, &s.ReservaID, &s.UsuarioID, &s.ClientEventID, &s.Estado, &s.LlamadaEmergenciaRealiz, &s.GeneradoAt,
	)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	return &s, nil
}

func (r *Repository) CreateSOSDestinatarios(ctx context.Context, sosID uuid.UUID, emergencyContacts []uuid.UUID) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return db.MapPgError(err)
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `
		INSERT INTO alerta_sos_destinatario (alerta_sos_id, tipo_destinatario, destino, estado_envio)
		VALUES ($1, 'plataforma', 'soporte_plataforma', 'enviado')
	`, sosID)
	if err != nil {
		return db.MapPgError(err)
	}

	for _, contactID := range emergencyContacts {
		_, err = tx.Exec(ctx, `
			INSERT INTO alerta_sos_destinatario (alerta_sos_id, contacto_emergencia_id, tipo_destinatario, estado_envio)
			VALUES ($1, $2, 'contacto', 'enviado')
		`, sosID, contactID)
		if err != nil {
			return db.MapPgError(err)
		}
	}

	return tx.Commit(ctx)
}

func (r *Repository) CreateIncident(ctx context.Context, reporterID uuid.UUID, req CreateIncidentReq) (*IncidentDTO, error) {
	if req.ClientEventID != nil {
		var existing IncidentDTO
		errEx := r.pool.QueryRow(ctx, `
			SELECT id, viaje_id, reserva_id, reportado_por, categoria_id, client_event_id, descripcion, estado, prioridad, created_at
			FROM incidente WHERE client_event_id = $1
		`, *req.ClientEventID).Scan(
			&existing.ID, &existing.ViajeID, &existing.ReservaID, &existing.ReportadoPor,
			&existing.CategoriaID, &existing.ClientEventID, &existing.Descripcion, &existing.Estado, &existing.Prioridad, &existing.CreatedAt,
		)
		if errEx == nil {
			return &existing, nil
		}
	}

	var wkt *string
	if req.Lat != nil && req.Lng != nil {
		str := fmt.Sprintf("SRID=4326;POINT(%.8f %.8f)", *req.Lng, *req.Lat)
		wkt = &str
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer tx.Rollback(ctx)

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
		_, err = tx.Exec(ctx, `
			INSERT INTO incidente_evidencia (incidente_id, archivo) VALUES ($1, $2)
		`, inc.ID, archivo)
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

	query := `
		INSERT INTO reporte (viaje_id, reserva_id, reportante_id, reportado_id, categoria_principal_id, descripcion)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, viaje_id, reserva_id, reportante_id, reportado_id, categoria_principal_id, descripcion, estado, notificado_at, created_at
	`

	var rep ReportDTO
	err = tx.QueryRow(ctx, query, req.ViajeID, req.ReservaID, reporterID, req.ReportadoID, req.CategoriaPrincipalID, req.Descripcion).Scan(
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
		_, err = tx.Exec(ctx, `
			INSERT INTO reporte_evidencia (reporte_id, subido_por, archivo) VALUES ($1, $2, $3)
		`, rep.ID, reporterID, archivo)
		if err != nil {
			return nil, db.MapPgError(err)
		}
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO investigacion (reporte_id, estado) VALUES ($1, 'abierta') ON CONFLICT DO NOTHING
	`, rep.ID)
	if err != nil {
		return nil, db.MapPgError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, db.MapPgError(err)
	}

	return &rep, nil
}

func (r *Repository) GetReceivedReports(ctx context.Context, userID uuid.UUID) ([]ReportDTO, error) {
	query := `
		SELECT id, viaje_id, reserva_id, reportante_id, reportado_id, categoria_principal_id, descripcion, estado, notificado_at, created_at
		FROM reporte
		WHERE reportado_id = $1
		ORDER BY created_at DESC
	`
	rows, err := r.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	var list []ReportDTO
	for rows.Next() {
		var rep ReportDTO
		if err := rows.Scan(&rep.ID, &rep.ViajeID, &rep.ReservaID, &rep.ReportanteID, &rep.ReportadoID, &rep.CategoriaPrincipalID, &rep.Descripcion, &rep.Estado, &rep.NotificadoAt, &rep.CreatedAt); err != nil {
			return nil, db.MapPgError(err)
		}
		list = append(list, rep)
	}
	return list, nil
}

func (r *Repository) CreateDefense(ctx context.Context, reporteID, userID uuid.UUID, req PresentDefenseReq) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return db.MapPgError(err)
	}
	defer tx.Rollback(ctx)

	var notificadoAt *time.Time
	err = tx.QueryRow(ctx, `SELECT notificado_at FROM reporte WHERE id = $1 AND reportado_id = $2`, reporteID, userID).Scan(&notificadoAt)
	if err != nil {
		return db.MapPgError(err)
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
		_, err = tx.Exec(ctx, `
			INSERT INTO descargo_evidencia (descargo_id, archivo) VALUES ($1, $2)
		`, descargoID, archivo)
		if err != nil {
			return db.MapPgError(err)
		}
	}

	return tx.Commit(ctx)
}

func (r *Repository) CreateSanctionAppeal(ctx context.Context, sancionID, userID uuid.UUID, motivo string) error {
	query := `
		INSERT INTO apelacion_sancion (sancion_id, usuario_id, motivo)
		VALUES ($1, $2, $3)
	`
	_, err := r.pool.Exec(ctx, query, sancionID, userID, motivo)
	return db.MapPgError(err)
}

func (r *Repository) CreateTicket(ctx context.Context, userID uuid.UUID, req CreateTicketReq) (*TicketDTO, error) {
	prioridad := req.Prioridad
	if prioridad == "" {
		prioridad = "normal"
	}

	query := `
		INSERT INTO ticket_soporte (usuario_id, viaje_id, reserva_id, pago_id, categoria, asunto, descripcion, prioridad)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, codigo, usuario_id, viaje_id, reserva_id, pago_id, categoria, asunto, descripcion, prioridad, estado, created_at, updated_at
	`

	var t TicketDTO
	err := r.pool.QueryRow(ctx, query, userID, req.ViajeID, req.ReservaID, req.PagoID, req.Categoria, req.Asunto, req.Descripcion, prioridad).Scan(
		&t.ID, &t.Codigo, &t.UsuarioID, &t.ViajeID, &t.ReservaID, &t.PagoID, &t.Categoria, &t.Asunto, &t.Descripcion, &t.Prioridad, &t.Estado, &t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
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
	`
	rows, err := r.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	var list []TicketDTO
	for rows.Next() {
		var t TicketDTO
		if err := rows.Scan(&t.ID, &t.Codigo, &t.UsuarioID, &t.ViajeID, &t.ReservaID, &t.PagoID, &t.Categoria, &t.Asunto, &t.Descripcion, &t.Prioridad, &t.Estado, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, db.MapPgError(err)
		}
		list = append(list, t)
	}
	return list, nil
}

func (r *Repository) AddTicketMessage(ctx context.Context, ticketID, autorID uuid.UUID, req AddTicketMessageReq) (*TicketMessageDTO, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer tx.Rollback(ctx)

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

	for _, adj := range req.Adjuntos {
		_, err = tx.Exec(ctx, `
			INSERT INTO ticket_adjunto (ticket_id, mensaje_id, archivo) VALUES ($1, $2, $3)
		`, ticketID, msg.ID, adj)
		if err != nil {
			return nil, db.MapPgError(err)
		}
	}

	_, _ = tx.Exec(ctx, `UPDATE ticket_soporte SET updated_at = NOW() WHERE id = $1`, ticketID)

	if err := tx.Commit(ctx); err != nil {
		return nil, db.MapPgError(err)
	}

	return &msg, nil
}

func (r *Repository) GetTicketMessages(ctx context.Context, ticketID, userID uuid.UUID) ([]TicketMessageDTO, error) {
	query := `
		SELECT tm.id, tm.ticket_id, tm.autor_id, tm.mensaje, tm.interno, tm.created_at
		FROM ticket_mensaje tm
		JOIN ticket_soporte ts ON ts.id = tm.ticket_id
		WHERE tm.ticket_id = $1 AND (ts.usuario_id = $2 OR tm.interno = FALSE)
		ORDER BY tm.created_at ASC
	`
	rows, err := r.pool.Query(ctx, query, ticketID, userID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	var list []TicketMessageDTO
	for rows.Next() {
		var tm TicketMessageDTO
		if err := rows.Scan(&tm.ID, &tm.TicketID, &tm.AutorID, &tm.Mensaje, &tm.Interno, &tm.CreatedAt); err != nil {
			return nil, db.MapPgError(err)
		}
		list = append(list, tm)
	}
	return list, nil
}
