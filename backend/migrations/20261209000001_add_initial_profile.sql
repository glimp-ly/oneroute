-- +goose Up
ALTER TABLE usuario
    ADD COLUMN departamento VARCHAR(2)
        CHECK (departamento ~ '^(0[1-9]|1[0-9]|2[0-5])$'),
    ADD COLUMN perfil_inicial_pendiente BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE usuario
    DROP COLUMN perfil_inicial_pendiente,
    DROP COLUMN departamento;
