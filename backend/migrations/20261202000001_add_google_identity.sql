-- +goose Up
CREATE TABLE identidad_google (
    sujeto VARCHAR(255) PRIMARY KEY CHECK (sujeto <> ''),
    usuario_id UUID NOT NULL UNIQUE REFERENCES usuario(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE reto_google (
    hash BYTEA PRIMARY KEY CHECK (octet_length(hash) = 32),
    sesion_id UUID REFERENCES usuario_sesion(id) ON DELETE CASCADE,
    vence_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX idx_reto_google_vencimiento ON reto_google(vence_at);
CREATE INDEX idx_reto_google_sesion ON reto_google(sesion_id);

-- +goose Down
DROP TABLE reto_google;
DROP TABLE identidad_google;
