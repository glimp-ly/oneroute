# Reglas para Agentes en `backend/` (Go + Neon PostgreSQL 18 + S3 + PostGIS)

Consulta primero `AGENTS.md` en la raiz, `contexto_OR/01_ARQUITECTURA_Y_SHARED.md`, `contexto_OR/03_MODULOS_Y_DIVISION_EQUIPO.md` y `contexto_OR/04_CONTRATO_API_Y_TIEMPO_REAL.md`.

## 1. Regla obligatoria antes de avanzar

Antes de escribir o modificar codigo Go o SQL en `backend/`, **si no se indica explicitamente cual de los 6 modulos (o `internal/shared/`) esta desarrollando el integrante, pregunta primero antes de avanzar**.

**Sincronizacion obligatoria con Android por defecto:** salvo que el usuario indique explicitamente **"solo backend"** (o el cambio sea exclusivamente infraestructura interna en `internal/shared/` sin impacto en contratos), al implementar o modificar endpoints en `backend/internal/modules/<modulo>/` debes implementar tambien su consumo correspondiente en `android/` siguiendo `.agents/skills/fullstack-feature-sync/SKILL.md` y `android/AGENTS.md`.

## 2. Reglas de seguridad, cero emojis y cero Node.js

- **Nunca uses emojis** en codigo Go, comentarios, logs estructurados (`slog`), mensajes de error HTTP, scripts SQL ni archivos de prueba.
- **Nunca imprimas secretos** (`DATABASE_URL`, `DATABASE_URL_DIRECT`, passwords, llaves S3, JWT secrets) en logs, tests, diffs ni salidas de terminal, y **nunca commitees `backend/.env` ni `backend/.env.dev`**.
- **Secretos compartidos `dev` (`SOPS` + `age`):** `backend/.env.dev.enc` (cifrado via `.sops.yaml` en la raiz) cubre unicamente entorno `dev`, nunca `production`. Prohibido ejecutar `sops -d` hacia stdout/archivos en texto plano o leer archivos de llaves privadas (`keys.txt`); usa `make run-dev` o `make test-neon`.
- **Solo Go en `backend/`:** prohibido introducir `package.json`, `node_modules`, `neon.ts`, Neon Functions, Better Auth, AI Gateway o Neon Realtime.

## 3. Propiedad de carpetas y tablas (regla anti-conflictos)

| Carpeta en `backend/internal/` | Responsable | Tablas propias de escritura |
|---|---|---|
| `shared/` | Lider tecnico | Configuracion/infraestructura, contratos y `auditoria` |
| `modules/auth_identity/` | Integrante 1 | `rol`, `usuario*`, `dispositivo`, `codigo_verificacion`, `verificacion_identidad`, `documento_privado`, `contacto_emergencia`, `perfil_conductor`, `vehiculo`, `solicitud_conductor`, `documento_conductor`, `consentimiento_usuario` (15) |
| `modules/routes_trips/` | Integrante 2 | `ruta`, `ruta_punto`, `viaje`, `viaje_parada`, `viaje_segmento` (5) |
| `modules/search_bookings/` | Integrante 3 | `solicitud_reserva`, `solicitud_intento`, `reserva`, `reserva_segmento`, `reserva_evento`, `reserva_modificacion` (6) |
| `modules/active_trip_gps/` | Integrante 4 | `viaje_ubicacion_gps`, `enlace_seguimiento`, `reserva_cancelacion`, `reserva_no_show`, `historial_no_show`, `calificacion` (6) |
| `modules/payments_wallets/` | Integrante 5 | `metodo_pago`, `pago`, `pago_intento`, `reembolso`, `billetera`, `movimiento_billetera`, `recarga_billetera`, `retiro`, `tarifa_comision`, `comision_viaje`, `promocion`, `promocion_aplicacion` (12) |
| `modules/messaging_safety_support/` | Integrante 6 | `categoria_*`, `alerta_sos*`, `incidente*`, `reporte*`, `investigacion`, `descargo*`, `restriccion_preventiva`, `sancion`, `apelacion_sancion`, `chat_reserva`, `mensaje_*`, `notificacion`, `preferencia_notificacion`, `ticket_*` (25) |

- **Regla estricta:** prohibido hacer `INSERT`, `UPDATE` o `DELETE` sobre tablas de otro modulo; invoca siempre las interfaces de `internal/shared/contracts`.
- `SELECT` de solo lectura sobre catalogos o vistas `vw_*` esta permitido.

## 4. Estandares Go, Neon Postgres y S3 Object Storage

- Estructura de 4 capas por modulo: `routes.go` -> `handler.go` -> `service.go` -> `repository.go` (+ `dto.go` y `*_test.go`).
- **Postgres (`pgxpool`):** usar exclusivamente `github.com/jackc/pgx/v5/pgxpool` (prohibido `lib/pq`), propagar `ctx context.Context`, `db.WithTx` / `db.WithExistingOrNewTx` + `SELECT ... FOR UPDATE` en mutaciones criticas, y SQL parametrizado (`$1, $2, ...`).
- **Cadenas Neon:** `DATABASE_URL` (pooled `-pooler`, `sslmode=require`) para runtime; `DATABASE_URL_DIRECT` (sin `-pooler`) solo para migraciones `goose` y `pg_dump`. Todo trabajo local apunta a la rama Neon `dev` (nunca `production`). Ver `.agents/skills/neon-postgres-go/SKILL.md`.
- **Storage S3:** usar `github.com/aws/aws-sdk-go-v2/service/s3` (`internal/shared/storage/s3.go`, `UsePathStyle = true`) respetando la separacion `public-media` vs `private-docs`, keys UUID generados en servidor, presigned PUT/GET cortos y `Content-Disposition: attachment` con validacion anti-IDOR. Ver `.agents/skills/neon-storage-s3-go/SKILL.md`.
- **Idempotencia y HTTP:** `ON CONFLICT (client_event_id) DO NOTHING` en eventos offline; responder con `shared/httpx` (`{success, data, meta, error}`) y `httpx.WriteError(w, err)` + `db.MapPgError`.
- **PostGIS (`SRID=4326`):** orden obligatorio **longitud primero, latitud despues** (`POINT(lng lat)`). Respetar todos los triggers de negocio en BD.
- **Migraciones:** escribir cambios de esquema como archivos SQL versionados de **`goose`** en `backend/migrations/` (coordinado con el lider); nunca hacer cambios manuales en GUI/DBeaver.

## 5. Pruebas y verificacion

- Aplica `.agents/skills/tdd-bdd-workflow/SKILL.md` y `.agents/skills/build-tests/SKILL.md`.
- Comandos (via `make` o Docker `golang:1.23`): `go vet ./... && go build ./... && go test -count=1 -race ./...`.
- Ejecucion local e integracion contra Neon `dev` (cargando `backend/.env.dev.enc` en memoria via SOPS o `.env`): `make run-dev` y `make test-neon` (equivalente a `go test -tags=neon_integration -v -count=1 ./internal/shared/storage/...`).
- Para validar Docker local y SQL, usa `.agents/skills/verify-local-env/SKILL.md`.
