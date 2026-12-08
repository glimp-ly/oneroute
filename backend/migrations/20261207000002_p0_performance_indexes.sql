-- +goose Up
CREATE INDEX IF NOT EXISTS idx_documento_privado_verificacion_id
ON documento_privado (verificacion_identidad_id, created_at, id);

CREATE INDEX IF NOT EXISTS idx_documento_conductor_solicitud_id
ON documento_conductor (solicitud_conductor_id, created_at, id);

CREATE INDEX IF NOT EXISTS idx_solicitud_reserva_expira_pendiente
ON solicitud_reserva (expira_at)
WHERE estado = 'pendiente' AND expira_at IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_reserva_hold_expira_esperando
ON reserva (hold_expira_at)
WHERE estado = 'esperando_pasajero' AND hold_expira_at IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_reembolso_disponible_programado
ON reembolso (disponible_at)
WHERE estado = 'programado' AND disponible_at IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_calificacion_publicable_pendiente
ON calificacion (publicar_at)
WHERE publicada = FALSE AND publicar_at IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_enlace_seguimiento_expira_activo
ON enlace_seguimiento (expira_at)
WHERE activo = TRUE;

-- +goose Down
DROP INDEX IF EXISTS idx_enlace_seguimiento_expira_activo;
DROP INDEX IF EXISTS idx_calificacion_publicable_pendiente;
DROP INDEX IF EXISTS idx_reembolso_disponible_programado;
DROP INDEX IF EXISTS idx_reserva_hold_expira_esperando;
DROP INDEX IF EXISTS idx_solicitud_reserva_expira_pendiente;
DROP INDEX IF EXISTS idx_documento_conductor_solicitud_id;
DROP INDEX IF EXISTS idx_documento_privado_verificacion_id;
