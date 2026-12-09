-- +goose Up
CREATE TABLE solicitud_ruta (
    id UUID PRIMARY KEY DEFAULT GEN_RANDOM_UUID(),
    codigo VARCHAR(20) NOT NULL UNIQUE DEFAULT fn_generar_codigo(),
    creador_id UUID NOT NULL REFERENCES usuario(id),
    origen_nombre VARCHAR(180) NOT NULL,
    destino_nombre VARCHAR(180) NOT NULL,
    origen_ubicacion GEOGRAPHY(POINT, 4326) NOT NULL,
    destino_ubicacion GEOGRAPHY(POINT, 4326) NOT NULL,
    ruta_base GEOGRAPHY(LINESTRING, 4326) NOT NULL,
    ruta_actual GEOGRAPHY(LINESTRING, 4326) NOT NULL,
    distancia_base_km NUMERIC(10,3) NOT NULL,
    distancia_actual_km NUMERIC(10,3) NOT NULL,
    desvio_maximo_km NUMERIC(8,2) NOT NULL DEFAULT 1.50,
    salida_deseada_at TIMESTAMPTZ,
    observaciones TEXT,
    estado VARCHAR(20) NOT NULL DEFAULT 'abierta',
    total_esperando INTEGER NOT NULL DEFAULT 1,
    asientos_esperando INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (distancia_base_km > 0),
    CHECK (distancia_actual_km > 0),
    CHECK (desvio_maximo_km >= 0 AND desvio_maximo_km <= 20),
    CHECK (estado IN ('abierta', 'completada', 'cancelada', 'expirada')),
    CHECK (total_esperando >= 0),
    CHECK (asientos_esperando >= 0)
);

CREATE TABLE solicitud_ruta_pasajero (
    id UUID PRIMARY KEY DEFAULT GEN_RANDOM_UUID(),
    solicitud_ruta_id UUID NOT NULL REFERENCES solicitud_ruta(id) ON DELETE CASCADE,
    pasajero_id UUID NOT NULL REFERENCES usuario(id),
    numero_orden INTEGER NOT NULL,
    es_creador BOOLEAN NOT NULL DEFAULT FALSE,
    asientos_solicitados SMALLINT NOT NULL DEFAULT 1,
    punto_recogida GEOGRAPHY(POINT, 4326) NOT NULL,
    punto_destino GEOGRAPHY(POINT, 4326) NOT NULL,
    nombre_recogida VARCHAR(180),
    nombre_destino VARCHAR(180),
    punto_modificacion GEOGRAPHY(POINT, 4326),
    nombre_modificacion VARCHAR(180),
    fraccion_ruta NUMERIC(8,6) NOT NULL DEFAULT 0.500000,
    desvio_base_km NUMERIC(8,3) NOT NULL DEFAULT 0,
    estado VARCHAR(20) NOT NULL DEFAULT 'esperando',
    viaje_id UUID REFERENCES viaje(id),
    reserva_id UUID REFERENCES reserva(id),
    conductor_id UUID REFERENCES usuario(id),
    aceptado_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (numero_orden > 0),
    CHECK (asientos_solicitados BETWEEN 1 AND 6),
    CHECK (fraccion_ruta BETWEEN 0 AND 1),
    CHECK (desvio_base_km >= 0),
    CHECK (estado IN ('esperando', 'aceptado', 'cancelado'))
);

CREATE UNIQUE INDEX uq_solicitud_ruta_pasajero_activo
ON solicitud_ruta_pasajero(solicitud_ruta_id, pasajero_id)
WHERE estado = 'esperando';

CREATE UNIQUE INDEX uq_solicitud_ruta_orden_esperando
ON solicitud_ruta_pasajero(solicitud_ruta_id, numero_orden)
WHERE estado = 'esperando';

CREATE INDEX idx_solicitud_ruta_estado_created
ON solicitud_ruta(estado, created_at DESC);

CREATE INDEX idx_solicitud_ruta_creador
ON solicitud_ruta(creador_id, created_at DESC);

CREATE INDEX idx_solicitud_ruta_base_gist
ON solicitud_ruta USING GIST(ruta_base);

CREATE INDEX idx_solicitud_ruta_actual_gist
ON solicitud_ruta USING GIST(ruta_actual);

CREATE INDEX idx_solicitud_ruta_pasajero_cola
ON solicitud_ruta_pasajero(solicitud_ruta_id, estado, numero_orden ASC);

CREATE INDEX idx_solicitud_ruta_pasajero_usuario
ON solicitud_ruta_pasajero(pasajero_id, estado, created_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_solicitud_ruta_pasajero_usuario;
DROP INDEX IF EXISTS idx_solicitud_ruta_pasajero_cola;
DROP INDEX IF EXISTS idx_solicitud_ruta_actual_gist;
DROP INDEX IF EXISTS idx_solicitud_ruta_base_gist;
DROP INDEX IF EXISTS idx_solicitud_ruta_creador;
DROP INDEX IF EXISTS idx_solicitud_ruta_estado_created;
DROP INDEX IF EXISTS uq_solicitud_ruta_orden_esperando;
DROP INDEX IF EXISTS uq_solicitud_ruta_pasajero_activo;
DROP TABLE IF EXISTS solicitud_ruta_pasajero;
DROP TABLE IF EXISTS solicitud_ruta;
