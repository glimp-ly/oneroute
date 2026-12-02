---
name: code-quality-review
description: >-
  Use this skill before committing or opening a pull request to audit OneRoute
  changes for module boundaries, security, localization, Android visual
  consistency, test coverage, and zero emojis.
---

# Pre-Commit and PR Code Quality Review (OneRoute)

Ejecuta esta auditoria sobre `git diff` antes de confirmar un commit o abrir un Pull Request hacia `develop`.

## Steps

1. **Limites de modulo, sincronizacion full-stack y anti-conflictos:**
   - Confirma con `git status -s` y `git diff --name-only` que solo se modificaron archivos del modulo asignado (y que `internal/shared/*`, `backend/*.sql`, `docker-compose.yml` o modulos ajenos no fueron tocados sin aprobacion).
   - Verifica que no haya `INSERT`, `UPDATE` o `DELETE` sobre tablas de otros modulos fuera de `internal/shared/contracts`.
   - **Sincronizacion Backend <-> Android:** si se agregaron o modificaron endpoints en `backend/internal/modules/` sin instruccion explicita de "solo backend", confirma que su consumo en `android/` (DTOs `snake_case`, llamadas HTTP/WS, manejo de errores de negocio y UI Compose) tambien este actualizado y probado.

2. **Cero emojis y localizacion peruana:**
   - Confirma **0 emojis** en todos los archivos tocados (documentacion, Go, Kotlin, SQL, logs y comentarios).
   - Verifica moneda en `S/` y `PEN` y terminos locales (`DNI`, `CCI`, `Yape`, `Plin`, `comprobante electronico`, `America/Lima`); sin `$` de moneda, `MXN`, `INE`, `CLABE`, `SPEI` ni `CFDI`.

3. **Consistencia visual y recursos en Android (`android/`):**
   - Confirma que cualquier vista nueva/modificada usa `OneRouteTheme`, colores de `core/theme/Color.kt`, tipografia de `Type.kt`, `Scaffold(containerColor = CanvasBackground)` y componentes existentes en `core/components/` (con `Icons.Rounded.*` en lugar de emojis).
   - Verifica que ningun archivo en `res/drawable/` o `res/mipmap*/` tenga mayusculas.

4. **Seguridad, Neon + Go y robustez en `backend/`:**
   - Verifica propagacion de `ctx`, driver `pgx/v5/pgxpool` (nunca `lib/pq`), SQL 100% parametrizado (`$1, $2`), transacciones `db.WithTx` + `SELECT ... FOR UPDATE` en lecturas-escrituras criticas, `ON CONFLICT (client_event_id)` en ingesta offline y respuestas via `shared/httpx` (`WriteError`).
   - Confirma cero supuestos de Postgres/MinIO local, cero artefactos Node.js en `backend/`, cero secretos impresos y cero ejecuciones de `sops -d` a stdout o lectura de llaves `keys.txt`.

5. **Validacion final en verde:**
   - Ejecuta las pruebas y builds aplicables despues del ultimo cambio (`./gradlew testDebugUnitTest assembleDebug --no-daemon` en `android/` y/o `go build ./... && go test -race ./...` en `backend/`).
   - No reportes nada como verificado sin haber observado la salida exitosa completa.
