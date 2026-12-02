# OneRoute / RutaCompartida - Reglas Globales para Agentes

Este monorepo contiene la aplicacion movil Android (`android/`), el backend modular en Go (`backend/`) y la documentacion tecnica (`contexto_OR/`).

---

## 1. Regla obligatoria antes de avanzar (Identificacion del modulo)

Antes de crear archivos, editar codigo o proponer una implementacion concreta, verifica si conoces con certeza que modulo esta desarrollando el integrante:

- `backend/internal/shared/` (Core compartido - Lider tecnico)
- `auth_identity` (Modulo 1)
- `routes_trips` (Modulo 2)
- `search_bookings` (Modulo 3)
- `active_trip_gps` (Modulo 4)
- `payments_wallets` (Modulo 5)
- `messaging_safety_support` (Modulo 6)
- Pantalla/feature especifica de `android/` asignada a uno de los 6 modulos

**Si el integrante no indico explicitamente su modulo asignado y no se deduce sin ambiguedad de la solicitud o de la rama Git actual, DETENTE y PREGUNTA primero antes de avanzar en el desarrollo.**

---

## 2. Regla cero emojis en todo el repositorio

- **Nunca uses emojis en ningun archivo del repositorio** (ni en `README.md`, `contexto_OR/`, `AGENTS.md`, `.agents/`, codigo Go/Kotlin, comentarios, logs, mensajes de error, tests ni textos nuevos de UI).
- En Android Compose usa siempre iconografia Vector (`Icons.Rounded.*` o `Icons.AutoMirrored.Rounded.*`).

---

## 3. Infraestructura Neon + Go (Reglas Innegociables)

- **Stack Go puro en `backend/`:** NO introducir artefactos Node.js/TypeScript (`package.json`, `node_modules`, `neon.ts`) ni usar Neon Functions, Better Auth, AI Gateway ni Neon Realtime.
- **Base de datos:** Neon Serverless **PostgreSQL 18** (`oneroute_db`, region `AWS US East 1 - N. Virginia` / `aws-us-east-1`, Project ID `bold-sun-20695701`).
- **Driver obligatorio:** usar exclusivamente `github.com/jackc/pgx/v5/pgxpool`. Prohibido usar `lib/pq`.
- **Cadenas de conexion:**
  - `DATABASE_URL` (pooled, con `-pooler` y `sslmode=require`): solo consultas de aplicacion en runtime.
  - `DATABASE_URL_DIRECT` (directa, sin `-pooler`): solo migraciones de esquema y `pg_dump`.
- **Branching y migraciones:**
  - Las ramas de Neon **NO** se fusionan (merge) hacia `production`.
  - Todo agente, desarrollo local, prueba y seed debe apuntar siempre a la rama **`dev`**; **NUNCA** ejecutar tests, seeds ni SQL ad-hoc contra `production`.
  - Todo cambio de esquema debe escribirse como migracion SQL versionada con **`goose`** (`backend/migrations/*.sql`) y versionarse en Git. Prohibido editar esquemas manualmente por GUI/DBeaver.
- **Object Storage (S3-compatible en Neon):**
  - Separacion estricta de 2 buckets: **Publico** (`public-media`, avatares/fotos publicas) y **Privado** (`private-docs`, documentos personales). Nunca mezclar medios publicos y documentos privados en el mismo bucket.
  - Usar `github.com/aws/aws-sdk-go-v2/service/s3` (con `UsePathStyle = true` para el endpoint de Neon).
- **Seguridad y limites del Free Tier (estricto):**
  - **NUNCA** commitear `.env`, `.env.dev` ni imprimir valores secretos (`DATABASE_URL`, `DATABASE_URL_DIRECT`, passwords, llaves S3, tokens) en logs, diffs, docs ni resumenes.
  - **Secretos compartidos `dev` (`SOPS` + `age`):** `backend/.env.dev.enc` es el archivo cifrado para desarrollo configurado en `.sops.yaml` (solo `dev`, nunca `production`). Los agentes **NUNCA** deben ejecutar `sops -d` hacia stdout ni a archivos en texto plano, **NUNCA** deben leer llaves privadas (`~/.config/sops/age/keys.txt` o `%AppData%\sops\age\keys.txt`) ni imprimir variables descifradas; usar `make run-dev` / `make test-neon` en `backend/` o `sops exec-env`.
  - Respetar el Free Tier de Neon: evitar polling o health checks agresivos en segundo plano que impidan scale-to-zero (`MinConns = 0`, desactivar polling continuo en dev inactivo) y optimizar imagenes publicas (ej. WebP/tamano acotado) para no agotar la cuota compartida de **5 GB/mes de egress**.

---

## 4. Fuente unica de verdad (`contexto_OR/`)

| Documento | Proposito |
|---|---|
| `contexto_OR/00_README_CONTEXTO.md` | Vision general, reglas de negocio e integracion del equipo |
| `contexto_OR/01_ARQUITECTURA_Y_SHARED.md` | Arquitectura Go modular, regla anti-conflictos, 73 tablas y `internal/shared/` |
| `contexto_OR/02_DOCKER_BD_Y_ENTORNO.md` | Base de datos centralizada Neon (PostgreSQL 18 + S3), `SOPS` + `age`, seeds y Docker auxiliar (Mailpit/OSRM) |
| `contexto_OR/03_MODULOS_Y_DIVISION_EQUIPO.md` | Alcance exacto de los 6 modulos, tablas, puertos y pantallas Android |
| `contexto_OR/04_CONTRATO_API_Y_TIEMPO_REAL.md` | Contrato REST (`/api/v1`), codigos de error y WebSocket (`/api/v1/ws`) |
| `contexto_OR/05_INTEGRACIONES_MOCK_Y_PRODUCCION.md` | OSRM, pagos mock, DNI/OTP mock y reemplazo por produccion |
| `contexto_OR/06_GUIA_AGENTES_Y_PRUEBAS.md` | Flujo Git en paralelo, estandares Go, concurrencia y pruebas |

*(En caso de discrepancia sobre base de datos o almacenamiento en nube, prevalece la Seccion 3 de este `AGENTS.md`: Neon PostgreSQL 18 + `goose` + `aws-sdk-go-v2/service/s3`.)*

---

## 5. Reglas anti-conflictos y propiedad de archivos

- **Prohibido escribir en tablas de otro modulo:** ningun modulo puede hacer `INSERT`, `UPDATE` o `DELETE` sobre tablas ajenas; debe invocar su puerto en `backend/internal/shared/contracts`.
- **Edicion libre (segun modulo confirmado):** `backend/internal/modules/<tu_modulo>/`, `android/app/src/main/java/com/oneroute/data/remote/<tu_modulo>/` y `android/app/src/main/java/com/oneroute/feature/<tu_feature>/`.
- **Edicion coordinada con el equipo/lider:** `backend/cmd/api/main.go`, `android/.../AppViewModel.kt`, `android/.../core/navigation/Route.kt`, `AppNavHost.kt` y `AppState.kt`.
- **Prohibido modificar sin PR aprobado por el lider:** `backend/internal/shared/*`, `android/app/src/main/java/com/oneroute/core/network/*`, `backend/*.sql`, `backend/migrations/*`, `backend/docker-compose.yml`, `backend/.env.example`, `.sops.yaml`, `backend/.env.dev.enc` y modulos de otros integrantes.

---

## 6. Localizacion (Peru), UI Android y flujo de desarrollo

- **Sincronizacion Backend <-> Frontend por defecto (`fullstack-feature-sync`):** cuando implementes o modifiques una funcionalidad o endpoint en `backend/internal/modules/<modulo>/`, implementa tambien en la misma tarea su consumo correspondiente en `android/` (modelos/DTOs `snake_case`, cliente HTTP/WS y repositorio, estado en `AppViewModel`/`AppState` y pantalla Compose respetando `android/AGENTS.md`), **a menos que el usuario indique explicitamente "solo backend" o "solo frontend"** (o se trate de infraestructura interna en `backend/internal/shared/` sin cambios de contrato).
- **Moneda oficial:** siempre Soles peruanos (`S/` y `PEN`). Prohibido usar `$` como moneda, `MXN`, `pesos`, `CLABE`, `SPEI`, `CFDI` o `INE`.
- **Terminos locales:** `DNI`, `CCI`, `Yape`, `Plin`, comprobante electronico y zona horaria `America/Lima`.
- **Consistencia visual en Android:** toda pantalla o componente nuevo en `android/` debe respetar el estilo, paleta (`core/theme/Color.kt`), tipografia (`Type.kt`), tema (`OneRouteTheme`) y componentes existentes en `core/components/` (ver `android/AGENTS.md`).
- **Dominio:** tarifa definida por el conductor (referencia `S/ 2.00/km`), reserva en 2 etapas con hold de 60 s y maximo 3 intentos, triple billetera (`pasajero`, `ganancias`, `comisiones`), inmutabilidad en `reporte`, `reporte_evidencia` y `movimiento_billetera`.
- **Flujo Git:** ramas principales `main` y `develop`; trabajo diario en ramas `feat/<modulo>-<subtarea>` a partir de `develop` (nunca sobre `main`).

---

## 7. Skills modulares disponibles en `.agents/skills/`

- `neon-postgres-go`: patrones de `pgxpool` serverless, flujo de migraciones `goose` (`dev` -> `production`), compatibilidad PostgreSQL 18 y reset desde `production`.
- `neon-storage-s3-go`: configuracion `aws-sdk-go-v2/service/s3` contra Neon, presigned PUT con UUID/MIME/tamano, proxy solo para procesamiento y presigned GET privado anti-IDOR/XSS.
- `tdd-bdd-workflow`: desarrollar funcionalidades y correcciones con escenarios BDD (Dado-Cuando-Entonces) y ciclo TDD (Rojo-Verde-Refactorizar).
- `build-tests`: construir y ejecutar pruebas unitarias, de integracion, concurrencia en Go y JUnit en Android.
- `backend-module-endpoint`: crear/actualizar endpoints Go por modulo respetando las 4 capas y contratos.
- `fullstack-feature-sync`: sincronizar por defecto cada funcionalidad/endpoint de `backend/` con su consumo real en `android/` (DTOs, red, estado y Compose), salvo que se pida explicitamente solo backend o solo frontend.
- `postgis-query`: escribir y validar consultas PostGIS (`SRID=4326`, orden `lng lat`, indices GIST).
- `android-screen`: crear/actualizar pantallas Compose manteniendo el sistema visual actual, rutas y estado en `android/`.
- `code-quality-review`: auditar limites de modulo, seguridad, cero emojis, localizacion PEN, estilo visual y pruebas antes de commit/PR.
- `verify-local-env`: verificar conectividad a Neon `dev` (PostgreSQL 18 + S3), Mailpit opcional y build Android/Go.
