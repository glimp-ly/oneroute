-- +goose Up
-- Hot-path indexes and missing foreign-key indexes for messaging_safety_support (M6).
-- Note: reporte(reportado_id, created_at DESC) already exists as idx_reporte_reportado in db_oneroute.sql,
-- and investigacion(responsable_id, estado) WHERE estado IN ('abierta', 'en_proceso')
-- already exists as idx_investigacion_responsable_estado.

CREATE INDEX IF NOT EXISTS idx_mensaje_chat_chat_enviado
ON mensaje_chat (chat_id, enviado_at DESC);

CREATE INDEX IF NOT EXISTS idx_reporte_evidencia_reporte_created
ON reporte_evidencia (reporte_id, created_at ASC);

CREATE INDEX IF NOT EXISTS idx_ticket_soporte_usuario_updated
ON ticket_soporte (usuario_id, updated_at DESC);

CREATE INDEX IF NOT EXISTS idx_ticket_mensaje_ticket_created
ON ticket_mensaje (ticket_id, created_at ASC);

CREATE INDEX IF NOT EXISTS idx_ticket_adjunto_mensaje_id
ON ticket_adjunto (mensaje_id);

-- +goose Down
DROP INDEX IF EXISTS idx_ticket_adjunto_mensaje_id;
DROP INDEX IF EXISTS idx_ticket_mensaje_ticket_created;
DROP INDEX IF EXISTS idx_ticket_soporte_usuario_updated;
DROP INDEX IF EXISTS idx_reporte_evidencia_reporte_created;
DROP INDEX IF EXISTS idx_mensaje_chat_chat_enviado;
