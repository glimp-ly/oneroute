-- +goose Up
CREATE TABLE IF NOT EXISTS empleado_revisor (
    usuario_id UUID PRIMARY KEY REFERENCES usuario(id) ON DELETE CASCADE,
    disponible BOOLEAN NOT NULL DEFAULT TRUE,
    max_pendientes SMALLINT NOT NULL DEFAULT 10 CHECK (max_pendientes BETWEEN 1 AND 100),
    ultima_asignacion_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_empleado_revisor_disponible
ON empleado_revisor(disponible, ultima_asignacion_at ASC NULLS FIRST);

ALTER TABLE verificacion_identidad
    ADD COLUMN IF NOT EXISTS asignado_a UUID REFERENCES usuario(id),
    ADD COLUMN IF NOT EXISTS asignado_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_verificacion_identidad_asignado
ON verificacion_identidad(asignado_a, estado)
WHERE estado IN ('pendiente', 'en_revision');

ALTER TABLE solicitud_conductor
    ADD COLUMN IF NOT EXISTS asignado_a UUID REFERENCES usuario(id),
    ADD COLUMN IF NOT EXISTS asignado_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_solicitud_conductor_asignado
ON solicitud_conductor(asignado_a, estado)
WHERE estado IN ('pendiente', 'en_revision');

CREATE INDEX IF NOT EXISTS idx_investigacion_responsable_estado
ON investigacion(responsable_id, estado)
WHERE estado IN ('abierta', 'en_proceso');

INSERT INTO empleado_revisor (usuario_id, disponible, max_pendientes)
SELECT DISTINCT ur.usuario_id, TRUE, 10
FROM usuario_rol ur
JOIN rol r ON r.id = ur.rol_id
JOIN usuario u ON u.id = ur.usuario_id
WHERE ur.activo = TRUE
  AND r.codigo IN ('admin', 'moderador', 'soporte')
  AND u.estado = 'activo'
ON CONFLICT (usuario_id) DO NOTHING;

UPDATE usuario u
SET correo = replace(u.correo, '@rutacompartida.pe', '@oneroute.pe')
WHERE u.correo LIKE '%@rutacompartida.pe'
  AND NOT EXISTS (
      SELECT 1 FROM usuario u2
      WHERE lower(u2.correo) = lower(replace(u.correo, '@rutacompartida.pe', '@oneroute.pe'))
  );

-- +goose Down
DROP INDEX IF EXISTS idx_investigacion_responsable_estado;
DROP INDEX IF EXISTS idx_solicitud_conductor_asignado;
ALTER TABLE solicitud_conductor
    DROP COLUMN IF EXISTS asignado_at,
    DROP COLUMN IF EXISTS asignado_a;
DROP INDEX IF EXISTS idx_verificacion_identidad_asignado;
ALTER TABLE verificacion_identidad
    DROP COLUMN IF EXISTS asignado_at,
    DROP COLUMN IF EXISTS asignado_a;
DROP INDEX IF EXISTS idx_empleado_revisor_disponible;
DROP TABLE IF EXISTS empleado_revisor;
