-- +goose Up
INSERT INTO metodo_pago (codigo, nombre, es_combinado, activo)
VALUES
    ('efectivo', 'Efectivo', FALSE, TRUE),
    ('yape', 'Yape', FALSE, TRUE),
    ('plin', 'Plin', FALSE, TRUE),
    ('bim', 'Bim', FALSE, TRUE),
    ('otros', 'Otros', FALSE, TRUE)
ON CONFLICT (codigo) DO UPDATE
SET nombre = EXCLUDED.nombre,
    es_combinado = EXCLUDED.es_combinado,
    activo = TRUE;

ALTER TABLE solicitud_reserva
    ADD COLUMN IF NOT EXISTS metodo_pago VARCHAR(30) NOT NULL DEFAULT 'efectivo';
ALTER TABLE solicitud_reserva
    DROP CONSTRAINT IF EXISTS solicitud_reserva_metodo_pago_check;
ALTER TABLE solicitud_reserva
    ADD CONSTRAINT solicitud_reserva_metodo_pago_check
    CHECK (metodo_pago IN ('efectivo', 'yape', 'plin', 'bim', 'otros'));

ALTER TABLE reserva
    ADD COLUMN IF NOT EXISTS metodo_pago VARCHAR(30) NOT NULL DEFAULT 'efectivo';
ALTER TABLE reserva
    DROP CONSTRAINT IF EXISTS reserva_metodo_pago_check;
ALTER TABLE reserva
    ADD CONSTRAINT reserva_metodo_pago_check
    CHECK (metodo_pago IN ('efectivo', 'yape', 'plin', 'bim', 'otros'));

ALTER TABLE solicitud_ruta_pasajero
    ADD COLUMN IF NOT EXISTS metodo_pago VARCHAR(30) NOT NULL DEFAULT 'efectivo';
ALTER TABLE solicitud_ruta_pasajero
    DROP CONSTRAINT IF EXISTS solicitud_ruta_pasajero_metodo_pago_check;
ALTER TABLE solicitud_ruta_pasajero
    ADD CONSTRAINT solicitud_ruta_pasajero_metodo_pago_check
    CHECK (metodo_pago IN ('efectivo', 'yape', 'plin', 'bim', 'otros'));

ALTER TABLE pago
    DROP CONSTRAINT IF EXISTS pago_metodo_original_check;
ALTER TABLE pago
    ADD CONSTRAINT pago_metodo_original_check
    CHECK (metodo_original IN ('efectivo', 'yape', 'plin', 'bim', 'otros', 'digital', 'billetera', 'mixto'));

ALTER TABLE pago
    DROP CONSTRAINT IF EXISTS pago_metodo_final_check;
ALTER TABLE pago
    ADD CONSTRAINT pago_metodo_final_check
    CHECK (metodo_final IS NULL OR metodo_final IN ('efectivo', 'yape', 'plin', 'bim', 'otros', 'digital', 'billetera', 'mixto'));

ALTER TABLE pago_intento
    DROP CONSTRAINT IF EXISTS pago_intento_metodo_check;
ALTER TABLE pago_intento
    ADD CONSTRAINT pago_intento_metodo_check
    CHECK (metodo IN ('efectivo', 'yape', 'plin', 'bim', 'otros', 'digital', 'billetera'));

ALTER TABLE comision_viaje
    DROP CONSTRAINT IF EXISTS comision_viaje_origen_pago_check;
ALTER TABLE comision_viaje
    ADD CONSTRAINT comision_viaje_origen_pago_check
    CHECK (origen_pago IN ('efectivo', 'yape', 'plin', 'bim', 'otros', 'digital', 'billetera', 'mixto'));

UPDATE tarifa_comision
SET activo = FALSE,
    vigente_hasta = NOW()
WHERE activo = TRUE AND porcentaje <> 5.00;

INSERT INTO tarifa_comision (porcentaje, vigente_desde, activo)
SELECT 5.00, NOW(), TRUE
WHERE NOT EXISTS (
    SELECT 1
    FROM tarifa_comision
    WHERE activo = TRUE AND porcentaje = 5.00
);

INSERT INTO configuracion (clave, valor, descripcion)
VALUES (
    'comision.saldo_minimo_publicar_pen',
    '1.00'::jsonb,
    'Saldo minimo en billetera de comisiones para publicar rutas o aceptar viajes'
)
ON CONFLICT (clave) DO UPDATE
SET valor = EXCLUDED.valor,
    descripcion = EXCLUDED.descripcion,
    updated_at = NOW();

-- +goose Down
UPDATE configuracion
SET valor = '0.00'::jsonb,
    descripcion = 'Saldo minimo en billetera de comisiones para publicar viajes',
    updated_at = NOW()
WHERE clave = 'comision.saldo_minimo_publicar_pen';

UPDATE tarifa_comision
SET activo = FALSE,
    vigente_hasta = NOW()
WHERE activo = TRUE AND porcentaje = 5.00;

INSERT INTO tarifa_comision (porcentaje, vigente_desde, activo)
SELECT 10.00, NOW(), TRUE
WHERE NOT EXISTS (
    SELECT 1
    FROM tarifa_comision
    WHERE activo = TRUE AND porcentaje = 10.00
);

ALTER TABLE comision_viaje
    DROP CONSTRAINT IF EXISTS comision_viaje_origen_pago_check;
ALTER TABLE comision_viaje
    ADD CONSTRAINT comision_viaje_origen_pago_check
    CHECK (origen_pago IN ('digital', 'efectivo', 'billetera', 'mixto'));

ALTER TABLE pago_intento
    DROP CONSTRAINT IF EXISTS pago_intento_metodo_check;
ALTER TABLE pago_intento
    ADD CONSTRAINT pago_intento_metodo_check
    CHECK (metodo IN ('digital', 'efectivo', 'billetera'));

ALTER TABLE pago
    DROP CONSTRAINT IF EXISTS pago_metodo_final_check;
ALTER TABLE pago
    ADD CONSTRAINT pago_metodo_final_check
    CHECK (metodo_final IS NULL OR metodo_final IN ('digital', 'efectivo', 'billetera', 'mixto'));

ALTER TABLE pago
    DROP CONSTRAINT IF EXISTS pago_metodo_original_check;
ALTER TABLE pago
    ADD CONSTRAINT pago_metodo_original_check
    CHECK (metodo_original IN ('digital', 'efectivo', 'billetera', 'mixto'));

ALTER TABLE solicitud_ruta_pasajero
    DROP CONSTRAINT IF EXISTS solicitud_ruta_pasajero_metodo_pago_check;
ALTER TABLE solicitud_ruta_pasajero
    DROP COLUMN IF EXISTS metodo_pago;

ALTER TABLE reserva
    DROP CONSTRAINT IF EXISTS reserva_metodo_pago_check;
ALTER TABLE reserva
    DROP COLUMN IF EXISTS metodo_pago;

ALTER TABLE solicitud_reserva
    DROP CONSTRAINT IF EXISTS solicitud_reserva_metodo_pago_check;
ALTER TABLE solicitud_reserva
    DROP COLUMN IF EXISTS metodo_pago;
