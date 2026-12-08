# Reporte Tecnico de Optimizacion - Ola P0

- **Commit:** `1439be0183536194f3fe852cd22bf5ce18ccd1e9` (`1439be0`)
- **Mensaje de commit:** `perf: apply P0 optimization wave across backend, android, and dashboard`
- **Autor y fecha:** `glimp-ly <glimp.dev@gmail.com>` — `2026-12-07 23:52:15 -0500`
- **Rama:** `develop`
- **Alcance del diff (`git show --stat 1439be0`):** 47 archivos modificados/creados/eliminados (`+3989` inserciones, `-523` eliminaciones) abarcando Backend Go (`cmd/api`, `internal/shared`, `internal/modules/auth_identity`, `internal/modules/messaging_safety_support`, `internal/modules/active_trip_gps`, `migrations`, `deploy`), Android (`app/build.gradle.kts`, `proguard-rules.pro`, `core/maps`, `core/network`, `data/remote`, `feature/trips`, `res/`) y Dashboard web (`dashboard/`), mas `.gitignore`.

## Impacto medido y verificable del commit `1439be0`

| Dimension | Antes (`1439be0^`) | Despues (`1439be0`) | Evidencia directa en `1439be0` |
|---|---|---|---|
| Consultas SQL en colas admin de identidad y conductores | Patron N+1 por solicitud + firma masiva S3/R2 en listados | Queries batch con `ANY($1)` + `clearDocURLs` en listados + firma `inline` bajo demanda | `auth_identity/admin_review.go`, `20261207000002_p0_performance_indexes.sql` |
| Firma de evidencias en cola admin de reportes | Presign masivo de todas las evidencias y descargos en `GET /admin/reports` | `clearAdminReportDocumentKeys` en listado + endpoint `/admin/reports/{id}/documents` | `messaging_safety_support/admin_reports.go`, `routes.go` |
| Subida de imagenes Android | Lectura completa en RAM (`readUri` + `ByteArray`) sin compresion | `readAndPrepareUri` (`inJustDecodeBounds`, `inSampleSize`, max 1600 px, JPEG calidad 82) + `uploadFile` por streaming desde `cacheDir` | `PresignedFileUploader.kt`, `AuthSessionController.kt`, `MessagingController.kt` |
| Carga inicial del Dashboard de revisores | Descarga simultanea de todas las colas, autoseleccion fila 0 y `img.src` inmediato a R2 | `AbortController`, carga solo del tab activo, cache `docCache` (TTL 120 s) bajo demanda y limpieza de `img.src`/`iframe.src` al cerrar modal | `dashboard/app.js` |
| Retencion de conexiones y polling hacia Neon | `DefaultMaxConnIdleTime = 5m`, `DefaultHealthCheckPeriod = 1m`, scheduler fijo sin `LIMIT` y `/healthz` sin cache | `90s` / `2m`, `LIMIT 100` / `LIMIT 500`, backoff adaptativo hasta `15m` y cache `30s` en `/healthz` | `db/db.go`, `scheduler/scheduler.go`, `cmd/api/main.go` |
| Telemetria GPS y rutas | `getLastLocation` sin lifecycle ni deduplicacion, OSRM `overview=full`, insercion GPS fila a fila y lectura de `ruta_operativa` EWKT hacia Go | `repeatOnLifecycle(STARTED)`, filtro `< 15m` y `< 30s`, OSRM `overview=simplified`, `UNNEST` batch y proyeccion SQL directa en PostGIS | `DeviceLocationHelper.kt`, `LiveNavigationScreen.kt`, `geo/routing.go`, `PublicMapsClient.kt`, `active_trip_gps/` |
| Hardening EC2, HTTP, WebSocket y Nginx | Sin rate limit REST/WS, sin `Gzip`, `IPKeyFunc` vulnerable a spoofing, sin limites de contenedor ni keepalive Nginx | `RateLimiter` (`180/min` REST, `20/min` `/healthz`), `Gzip` con `sync.Pool`, Hub WS (`500` conns / `5` por usuario / `20` msgs cada `10s`), `mem_limit`, `GOMEMLIMIT`, Nginx `worker_processes 1` + `keepalive 16` | `httpx/middleware.go`, `realtime/hub.go`, `cmd/api/main.go`, `deploy/compose.yaml`, `dashboard/nginx*.conf` |
| Peso y renderizado Android | `oneroute_logo_high.jpg` (`37,963` bytes), `okhttp-logging` en todos los builds, R8 desactivado (`optimization.enable = false`), sin cache de bitmaps de marcadores | `drawable-xxhdpi/oneroute_logo_high.webp` (`2,900` bytes, -92.4% en asset), `debugImplementation(libs.okhttp.logging)`, R8 + `isShrinkResources = true`, `LruCache(24)` y overlay diffing (meta reportada en la ola: APK release de ~54.5 MB a 6.0 MB) | `build.gradle.kts`, `proguard-rules.pro`, `src/debug` vs `src/release`, `OneRouteMapView.kt`, `res/drawable-xxhdpi/oneroute_logo_high.webp` |

---

## Tabla indice de optimizaciones

| ID | Area | Optimizacion | Archivos principales en `1439be0` |
|---|---|---|---|
| **P0-0** | Control de versiones / Build | Anclaje de `/release/` y `/android/app/release/` en `.gitignore` para rastrear codigo fuente en `src/release/` | `.gitignore` |
| **P0-1** | Backend Admin + SQL + Storage | Indices parciales/compuestos, queries batch `ANY($1)`, eliminacion de N+1 y presign `inline` bajo demanda | `20261207000002_p0_performance_indexes.sql`, `storage/{presign,s3,mock}.go`, `auth_identity/{admin_review,routes}.go`, `messaging_safety_support/{admin_reports,routes}.go` |
| **P0-2** | Android Uploads | Downsampling/compresion JPEG (max 1600 px, calidad 82) y subida por streaming desde archivos temporales | `PresignedFileUploader.kt`, `AuthSessionController.kt`, `MessagingController.kt` |
| **P0-3** | Dashboard Web | Carga perezosa por pestana con `AbortController`, cache TTL 120 s, documentos bajo demanda y limpieza de modal | `dashboard/app.js` |
| **P0-4** | Backend Neon & Scheduler | Scale-to-zero (`90s` idle / `2m` healthcheck), scheduler por lotes (`LIMIT 100`/`500`) con backoff (`15m`) y `/healthz` cacheado (`30s`) | `shared/db/db.go`, `shared/scheduler/scheduler.go`, `cmd/api/main.go` |
| **P0-5** | GPS + OSRM + PostGIS | Lifecycle `STARTED`, deduplicacion `< 15m`/`< 30s`, `overview=simplified`, `UNNEST` batch y proyeccion PostGIS directa | `shared/geo/routing.go`, `PublicMapsClient.kt`, `active_trip_gps/{repository,service}.go`, `DeviceLocationHelper.kt`, `LiveNavigationScreen.kt` |
| **P0-6** | Hardening EC2 / HTTP / WS / Nginx | `IPKeyFunc` anti-spoofing, `Gzip` con `sync.Pool`, limites WS y zero-marshal en `Hub`, limites de contenedor y Nginx | `httpx/middleware.go`, `realtime/hub.go`, `cmd/api/main.go`, `deploy/compose.yaml`, `dashboard/{nginx-main.conf,nginx.conf,Dockerfile}` |
| **P0-7** | Android Renderizado & APK Release | `LruCache(24)` + `desiredOverlayKey` + cache osmdroid 48 MB, logo WebP (`2,900` B), `okhttp-logging` solo debug y R8 + shrinkResources | `OneRouteMapView.kt`, `app/build.gradle.kts`, `proguard-rules.pro`, `src/{debug,release}/.../NetworkLogging.kt`, `NetworkModule.kt`, `drawable-xxhdpi/oneroute_logo_high.webp` |

---

## P0-0: Anclaje de reglas `release/` en `.gitignore`

### Problema que existia
El patron sin anclar `release/` en la raiz del repositorio ignoraba cualquier directorio llamado `release` a cualquier profundidad, incluyendo `android/app/src/release/`. Al introducir el source set `android/app/src/release/java/com/oneroute/core/network/NetworkLogging.kt` (necesario para P0-7), Git lo habria omitido por completo en los commits.

### Como se manifestaba
Al crear `android/app/src/release/java/com/oneroute/core/network/NetworkLogging.kt`, `git status` no mostraba el archivo como untracked y un `git add` normal fallaba al intentar agregar el stub `release` requerido para compilar el APK de produccion sin `okhttp-logging`.

### Como se soluciono
Se anclaron los directorios de artefactos compilados en `.gitignore` usando rutas relativas a la raiz (`/release/` y `/android/app/release/`), dejando sin ignorar los directorios de codigo fuente `src/release/`.

### Antes y Despues (`.gitignore`)

- **Antes (`1439be0^`, `.gitignore`, hunk `@@ -7,7 +7,8 @@`, linea 10):**
```gitignore
bin/
gen/
out/
release/

# Gradle y caches de build
.gradle/
```

- **Despues (`1439be0`, `.gitignore`, lineas 10-11):**
```gitignore
bin/
gen/
out/
/release/
/android/app/release/

# Gradle y caches de build
.gradle/
```

### Por que mejora la eficiencia y el rendimiento
Garantiza la reproducibilidad exacta de los builds `release` en CI y en otros entornos del equipo al versionar el no-op `attachDebugLogging` en `src/release/`, habilitando la eliminacion real de `okhttp-logging` del APK final (P0-7) mientras sigue excluyendo los artefactos `.apk`/`.aab` generados.

---

## P0-1: Backend Admin N+1, Presign Bajo Demanda y Migracion SQL

### Problema que existia
1. Los listados administrativos de verificaciones de identidad (`listAdminIdentityRequests`) y solicitudes de conductor (`listAdminDriverRequests`) ejecutaban consultas adicionales dentro de un bucle `for` por cada fila (patron N+1 para `documento_privado`, `documento_conductor`, `verificacion_identidad` y `dniStatus`).
2. Los tres listados administrativos (`GET /admin/identity/requests`, `GET /admin/driver/requests`, `GET /admin/reports`) firmaban masivamente todas las URLs S3/R2 de todos los documentos/evidencias de todas las filas devueltas en la respuesta inicial, y todas con `Content-Disposition: attachment` en lugar de `inline`.
3. Faltaban indices en `documento_privado`, `documento_conductor` y en las tablas consultadas periodicamente por los workers del scheduler.

### Como se manifestaba
- Cada apertura o refresco de pestana en el panel de revisores disparaba decenas de round-trips SQL contra Neon y decenas de firmas criptograficas S3/R2 para registros que el revisor ni siquiera llegaba a abrir.
- En el visor web, al recibir URLs con `Content-Disposition: attachment`, varios navegadores forzaban descarga en lugar de renderizado embebido.
- Los barridos del scheduler (`expira_at`, `hold_expira_at`, `disponible_at`, `publicar_at`, `enlace_seguimiento`) recorrian filas ya cerradas sin indice parcial dedicado.

### Como se soluciono
1. **Migracion SQL (`backend/migrations/20261207000002_p0_performance_indexes.sql`)**: creacion de 7 indices (`2` compuestos para batch de documentos y `5` parciales para workers del scheduler).
2. **Soporte `Content-Disposition: inline` en storage (`presign.go`, `s3.go`, `mock.go`)**: nueva interfaz opcional `InlinePresignedStorage` con `GeneratePresignedInlineURL` y helper unificado `formatContentDisposition(dispositionType, filename)`.
3. **Eliminacion de N+1 y separacion de endpoint `/documents` en `auth_identity` (`admin_review.go`, `routes.go`)**:
   - Consultas batch con `WHERE ... = ANY($1)` (`adminIdentityDocsBatchSQL`, `adminDriverDocsBatchSQL`, `adminDriverLatestIdentityBatchSQL`).
   - En los listados, `clearDocURLs` limpia las claves crudas antes de responder (conservando `id`, `tipo`, `estado` para que la UI sepa cuantos documentos existen sin exponer ni firmar nada).
   - Nuevos endpoints bajo demanda:
     - `GET /admin/identity/requests/{id}/documents` (`getAdminIdentityRequestDocuments`)
     - `GET /admin/driver/requests/{solicitud_id}/documents` (`getAdminDriverRequestDocuments`)
     con control de autorizacion (`authorizeAssignedRequestAccess`: solo el revisor asignado o un `admin`) y firma `inline` via `signOptionalDocs(..., true)`.
4. **Presign bajo demanda en `messaging_safety_support` (`admin_reports.go`, `routes.go`)**:
   - `clearAdminReportDocumentKeys` limpia `Archivo` en evidencias y descargos al listar `/admin/reports`.
   - Nuevo endpoint `GET /admin/reports/{id}/documents` (`AdminGetReportDocuments`) con validacion de asignacion/rol `admin`, consulta batch `WHERE descargo_id = ANY($1)` y firma `inline` via `presignInlineOrDownloadKey`.

### Antes y Despues

#### 1. `backend/migrations/20261207000002_p0_performance_indexes.sql` (nuevo archivo en `1439be0`, lineas 1-35)

- **Antes (`1439be0^`):** no existia el archivo.
- **Despues (`1439be0`, lineas 1-35):**
```sql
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
```

#### 2. `backend/internal/shared/storage/presign.go`, `s3.go` y `mock.go`

- **Antes (`1439be0^`, `presign.go` lineas 156-174; `s3.go` lineas 177-195):**
```go
// presign.go
func formatAttachmentDisposition(filename string) string {
    ...
    return fmt.Sprintf(`attachment; filename="%s"`, safe)
}

// s3.go
func (s *S3Storage) GeneratePresignedDownloadURL(ctx context.Context, key, downloadFilename string, ttl time.Duration) (string, error) {
    ...
    disposition := formatAttachmentDisposition(downloadFilename)
    presigned, err := s.presigner.PresignGetObject(ctx, &s3.GetObjectInput{ ... })
```

- **Despues (`1439be0`, `presign.go` lineas 95-97 y 162-188; `s3.go` lineas 17-21 y 178-215; `mock.go` lineas 19-22 y 176-193):**
```go
// presign.go (lineas 95-97)
type InlinePresignedStorage interface {
	GeneratePresignedInlineURL(ctx context.Context, key, filename string, ttl time.Duration) (string, error)
}
```
```go
// presign.go (lineas 162-188)
func formatContentDisposition(dispositionType, filename string) string {
	clean := strings.TrimSpace(filename)
	if clean == "" {
		return dispositionType
	}
	clean = path.Base(strings.ReplaceAll(clean, "\\", "/"))
    ...
	safe := strings.Trim(b.String(), ".")
	if safe == "" {
		return dispositionType
	}
	return fmt.Sprintf(`%s; filename="%s"`, dispositionType, safe)
}

func formatAttachmentDisposition(filename string) string {
	return formatContentDisposition("attachment", filename)
}

func formatInlineDisposition(filename string) string {
	return formatContentDisposition("inline", filename)
}
```
```go
// s3.go (lineas 178-190)
func (s *S3Storage) GeneratePresignedDownloadURL(ctx context.Context, key, downloadFilename string, ttl time.Duration) (string, error) {
	return s.presignPrivateGetURL(ctx, key, formatAttachmentDisposition(downloadFilename), ttl)
}

func (s *S3Storage) GeneratePresignedInlineURL(ctx context.Context, key, filename string, ttl time.Duration) (string, error) {
	return s.presignPrivateGetURL(ctx, key, formatInlineDisposition(filename), ttl)
}
```
```go
// mock.go (lineas 176-193)
func (m *MockStorage) GeneratePresignedInlineURL(ctx context.Context, key, filename string, ttl time.Duration) (string, error) {
    ...
	q.Set("response-content-disposition", formatInlineDisposition(filename))
	q.Set("mock-sig", "true")
	return buildPublicURL(m.publicURL, m.privateBucket, cleanKey) + "?" + q.Encode(), nil
}
```

#### 3. `backend/internal/modules/auth_identity/admin_review.go` y `routes.go`

- **Antes (`1439be0^`, `admin_review.go`, hunks `@@ -289,47 +367,116 @@`, `@@ -367,6 +514,8 @@`, `@@ -443,6 +591,11 @@`):**
```go
// En listAdminIdentityRequests: bucle N+1 sobre cada item
	for i := range items {
		docRows, err := r.pool.Query(ctx, `
			SELECT id, tipo_documento, estado, archivo_cifrado
			FROM documento_privado
			WHERE verificacion_identidad_id=$1
			ORDER BY created_at, id`, items[i].ID)
        ...
	}

// En listAdminDriverRequests: 3 consultas extras por cada solicitud (docs + dniStatus + numero_documento)
	for i := range items {
		docRows, err := r.pool.Query(ctx, `SELECT id, tipo, estado, archivo_cifrado FROM documento_conductor WHERE solicitud_conductor_id=$1 ...`, items[i].ID)
        ...
		identidad, err := r.dniStatus(ctx, items[i].Solicitante.UsuarioID)
        ...
			r.pool.QueryRow(ctx, `SELECT numero_documento FROM verificacion_identidad WHERE id=$1`, identidad.ID).Scan(&numDoc)
	}

// En Service.listAdminIdentityRequests y Service.listAdminDriverRequests:
	for i := range items {
		s.signOptionalDownloads(ctx, items[i].Documentos)
	}
```

- **Despues (`1439be0`, `admin_review.go` lineas 99-133, 370-478, 536-718; `routes.go` lineas 40-46):**
```go
// admin_review.go (lineas 115-133): consultas batch con ANY($1)
const (
	adminIdentityDocsBatchSQL = `
		SELECT verificacion_identidad_id, id, tipo_documento, estado, archivo_cifrado
		FROM documento_privado
		WHERE verificacion_identidad_id = ANY($1)
		ORDER BY created_at, id`

	adminDriverDocsBatchSQL = `
		SELECT solicitud_conductor_id, id, tipo, estado, archivo_cifrado
		FROM documento_conductor
		WHERE solicitud_conductor_id = ANY($1)
		ORDER BY created_at, id`

	adminDriverLatestIdentityBatchSQL = `
		SELECT DISTINCT ON (usuario_id) id, usuario_id, estado, numero_documento
		FROM verificacion_identidad
		WHERE usuario_id = ANY($1)
		ORDER BY usuario_id, created_at DESC, id DESC`
)
```
```go
// admin_review.go (lineas 370-442): sin firma en listados, inline bajo demanda
func clearDocURLs(docs []docStatus) {
	for i := range docs {
		docs[i].URL = ""
	}
}

func (s *Service) signOptionalDocs(ctx context.Context, docs []docStatus, preferInline bool) {
	var inlineStore storage.InlinePresignedStorage
	if preferInline && s.storage != nil {
		inlineStore, _ = s.storage.(storage.InlinePresignedStorage)
	}
    ...
		if inlineStore != nil {
			signed, err = inlineStore.GeneratePresignedInlineURL(ctx, docs[i].URL, filename, 5*time.Minute)
		} else {
			signed, err = s.storage.GeneratePresignedDownloadURL(ctx, docs[i].URL, filename, 5*time.Minute)
		}
    ...
}
```
```go
// routes.go (lineas 39-47): nuevas rutas bajo demanda
		r.With(m.RequireRoles("admin", "moderador")).Get("/admin/identity/requests", h.listAdminIdentityRequests)
		r.With(m.RequireRoles("admin", "moderador")).Get("/admin/identity/requests/{id}/documents", h.getAdminIdentityRequestDocuments)
        ...
		r.With(m.RequireRoles("admin", "moderador")).Get("/admin/driver/requests", h.listAdminDriverRequests)
		r.With(m.RequireRoles("admin", "moderador")).Get("/admin/driver/requests/{solicitud_id}/documents", h.getAdminDriverRequestDocuments)
```

#### 4. `backend/internal/modules/messaging_safety_support/admin_reports.go` y `routes.go`

- **Antes (`1439be0^`, `admin_reports.go`, hunk `@@ -351,26 +392,95 @@`):**
```go
func (s *Service) listAdminReports(ctx context.Context, statuses []string, scope string, actor uuid.UUID) ([]AdminReportDTO, error) {
    ...
	for i := range items {
		for j := range items[i].Evidencias {
			items[i].Evidencias[j].Archivo = s.presignDownloadKey(ctx, items[i].Evidencias[j].Archivo)
		}
		for j := range items[i].Descargos {
			for k := range items[i].Descargos[j].Evidencias {
				items[i].Descargos[j].Evidencias[k] = s.presignDownloadKey(ctx, items[i].Descargos[j].Evidencias[k])
			}
		}
	}
	return items, nil
}
```

- **Despues (`1439be0`, `admin_reports.go` lineas 308-334, 395-484, 588-695; `routes.go` lineas 43-45):**
```go
// admin_reports.go (lineas 395-451): listAdminReports limpia claves y getAdminReportDocuments firma inline bajo demanda
func clearAdminReportDocumentKeys(items []AdminReportDTO) {
	for i := range items {
		for j := range items[i].Evidencias {
			items[i].Evidencias[j].Archivo = ""
		}
		for j := range items[i].Descargos {
			for k := range items[i].Descargos[j].Evidencias {
				items[i].Descargos[j].Evidencias[k] = ""
			}
		}
	}
}
```
```go
// routes.go (lineas 43-45)
		api.With(authMw.RequireRoles("admin", "moderador", "soporte")).Get("/admin/reports", h.AdminListReports)
		api.With(authMw.RequireRoles("admin", "moderador", "soporte")).Get("/admin/reports/{id}/documents", h.AdminGetReportDocuments)
```

### Por que mejora la eficiencia y el rendimiento
- En un listado de `N` solicitudes de conductor, las consultas SQL pasan de `1 + 3N` a un maximo constante de `4` queries (`1` principal + `3` batch `ANY($1)`), apoyadas por indices compuestos con el mismo orden de ordenamiento `(..., created_at, id)`.
- Se eliminan por completo las operaciones de firma S3/R2 durante el renderizado de tablas/listas; las firmas `inline` (TTL 5 minutos) se generan unicamente para el caso concreto inspeccionado, reduciendo CPU, latencia de respuesta y riesgo de exposicion de URLs innecesarias.
- Los indices parciales reducen el tamano del B-Tree a solo las filas activas/pendientes que interesan al scheduler.

---

## P0-2: Android Compresion y Streaming de Uploads

### Problema que existia
1. `PresignedFileUploader.readUri` leia los bytes crudos de la galeria/camara directo a un `ByteArrayOutputStream` en memoria sin reescalar ni comprimir imagenes (fotos modernas de 4-10 MB se subian intactas).
2. `AuthSessionController` mantenia simultaneamente en memoria todos los `ByteArray` (`loadedDocs`, `loadedDniDocs`, `loadedDriverDocs`) para DNI (2 archivos) o conductor completo (hasta 5 archivos), y luego los enviaba con `bytes.toRequestBody(mediaType)`.
3. `MessagingController.uploadOptionalEvidence` invocaba `PresignedFileUploader.readUri` sin `Dispatchers.IO` explicito ni compresion previa.

### Como se manifestaba
- Picos altos de uso de heap en Android (riesgo de `OutOfMemoryError` al adjuntar 4-5 fotos de camara en `submitCompleteDriverApplication`).
- Subidas lentas por red movil y mayor consumo de almacenamiento/egress en R2/S3.

### Como se soluciono
1. **`PresignedFileUploader.kt`**:
   - Nuevo metodo suspendido `readAndPrepareUri(..., maxImageDimension = 1600, jpegQuality = 82)` ejecutado en `Dispatchers.IO`.
   - Para MIME comprimibles (`image/jpeg`, `image/png`, `image/webp`), `tryCompressImage` realiza primero una lectura ligera solo de dimensiones (`inJustDecodeBounds = true`), calcula el factor potencia de 2 via `calculateInSampleSize`, decodifica con `inSampleSize`, escala proporcionalmente si `maxSide > 1600`, comprime a `Bitmap.CompressFormat.JPEG` con calidad `82` y recicla inmediatamente `scaled` y `decoded` en `finally`.
   - Para PDFs o fallbacks, `readStreamWithinLimit` lee con buffer de `16 KB` respetando `maxBytes`.
   - Nuevo metodo `uploadFile(url, file, mimeType, extraHeaders)` que usa `file.asRequestBody(mediaType)` para hacer streaming directo desde disco sin cargar el payload entero en memoria de OkHttp.
2. **`AuthSessionController.kt`**:
   - Nuevo helper `prepareTempDoc` que llama `readAndPrepareUri`, valida MIME permitido y escribe el resultado comprimido a un archivo temporal en `appContext.cacheDir` (`File.createTempFile("oneroute_upload_", ".tmp", appContext.cacheDir)`), permitiendo liberar el `ByteArray` de inmediato mientras guarda solo metadata (`PreparedTempDoc`) y la ruta del archivo temporal.
   - `uploadProfilePhoto`, `submitIdentityVerification`, `submitCompleteDriverApplication` y `applyDriver` suben con `PresignedFileUploader.uploadFile` y garantizan la eliminacion de todos los temporales en `finally` mediante `cleanupTempFiles(tempFiles)`.
3. **`MessagingController.kt`**:
   - `uploadOptionalEvidence` usa `withContext(Dispatchers.IO) { PresignedFileUploader.readAndPrepareUri(appContext, uri) }`.

### Antes y Despues

#### 1. `android/app/src/main/java/com/oneroute/core/network/PresignedFileUploader.kt`

- **Antes (`1439be0^`, lineas 59-145):**
```kotlin
fun readUri(context: Context, uri: Uri, maxBytes: Long = 10L * 1024L * 1024L): Result<LocalFilePayload> {
    ...
    val output = ByteArrayOutputStream()
    // copia directa sin downsampling ni compresion
    ...
}

suspend fun upload(url: String, bytes: ByteArray, mimeType: String, extraHeaders: Map<String, String> = emptyMap()): Result<Unit> =
    withContext(Dispatchers.IO) {
        ...
        val body = bytes.toRequestBody(mediaType)
        ...
    }
```

- **Despues (`1439be0`, lineas 85-230 y 289-319):**
```kotlin
    suspend fun readAndPrepareUri(
        context: Context,
        uri: Uri,
        maxBytes: Long = 10L * 1024L * 1024L,
        maxImageDimension: Int = 1600,
        jpegQuality: Int = 82
    ): Result<LocalFilePayload> = withContext(Dispatchers.IO) {
        ...
            if (normalizedMime in IMAGE_COMPRESSIBLE_MIMES) {
                val compressed = tryCompressImage(
                    context = appContext,
                    uri = uri,
                    displayName = displayName,
                    maxBytes = maxBytes,
                    maxImageDimension = maxImageDimension,
                    jpegQuality = jpegQuality
                )
                if (compressed != null) {
                    return@withContext compressed
                }
            }
            readStreamWithinLimit(appContext, uri, rawMimeType, displayName, maxBytes)
        ...
    }
```
```kotlin
    suspend fun uploadFile(
        url: String,
        file: File,
        mimeType: String,
        extraHeaders: Map<String, String> = emptyMap()
    ): Result<Unit> = withContext(Dispatchers.IO) {
        if (!file.exists() || file.length() <= 0L) {
            return@withContext Result.failure(
                IllegalArgumentException("No se puede subir un archivo vacio.")
            )
        }
        val mediaType = resolveUploadMediaType(mimeType, extraHeaders)
        executeUpload(
            url = url,
            body = file.asRequestBody(mediaType),
            extraHeaders = extraHeaders
        )
    }
```

#### 2. `android/app/src/main/java/com/oneroute/data/remote/auth/AuthSessionController.kt` y `MessagingController.kt`

- **Antes (`1439be0^`, `AuthSessionController.kt` hunk `@@ -410,37 +410,80 @@`; `MessagingController.kt` hunk `@@ -510,7 +512,10 @@`):**
```kotlin
// AuthSessionController.kt: acumulacion en memoria
val loadedDocs = mutableListOf<Triple<String, LocalFilePayload, String>>()
// ... upload con PresignedFileUploader.upload(url, file.bytes, ...)

// MessagingController.kt (antes)
val localFile = PresignedFileUploader.readUri(context, uri).getOrElse { err ->
    return Result.failure(err)
}
```

- **Despues (`1439be0`, `AuthSessionController.kt` lineas 413-453 y 495-520; `MessagingController.kt` lineas 514-518):**
```kotlin
// AuthSessionController.kt (lineas 413-453)
    private data class PreparedTempDoc(
        val tipo: String,
        val tempFile: File,
        val mimeType: String,
        val sizeBytes: Long
    )

    private suspend fun prepareTempDoc(
        appContext: Context,
        tipo: String,
        uri: Uri,
        maxBytes: Long,
        allowedMimes: Set<String>,
        unsupportedMimeMessage: String,
        tempFiles: MutableList<File>
    ): Result<PreparedTempDoc> {
        val payload = PresignedFileUploader.readAndPrepareUri(appContext, uri, maxBytes)
            .getOrElse { err -> return Result.failure(err) }
        val normalizedMime = payload.mimeType.substringBefore(';').trim().lowercase()
        if (normalizedMime !in allowedMimes) {
            return Result.failure(IllegalArgumentException(unsupportedMimeMessage))
        }
        val tempFile = withContext(Dispatchers.IO) {
            val file = File.createTempFile("oneroute_upload_", ".tmp", appContext.cacheDir)
            file.writeBytes(payload.bytes)
            file
        }
        tempFiles.add(tempFile)
        return Result.success(
            PreparedTempDoc(
                tipo = tipo,
                tempFile = tempFile,
                mimeType = normalizedMime,
                sizeBytes = payload.sizeBytes
            )
        )
    }

    private fun cleanupTempFiles(tempFiles: List<File>) {
        tempFiles.forEach { file -> runCatching { file.delete() } }
    }
```
```kotlin
// MessagingController.kt (lineas 514-518)
        val appContext = context.applicationContext ?: context
        val localFile = withContext(Dispatchers.IO) {
            PresignedFileUploader.readAndPrepareUri(appContext, uri)
        }.getOrElse { err ->
            return Result.failure(err)
        }
```

### Por que mejora la eficiencia y el rendimiento
- `inJustDecodeBounds` + `inSampleSize` evita decodificar bitmaps RGBA de 12-48 MP completos en RAM antes de reescalarlos.
- Reescalar a maximo 1600 px y comprimir a JPEG calidad 82 reduce tipicamente el peso de una foto movil de varios megabytes a cientos de kilobytes, disminuyendo latencia de subida, consumo de datos del usuario y almacenamiento/egress de R2/S3.
- Persistir el archivo preparado en `cacheDir` y transmitirlo mediante `file.asRequestBody` evita retener multiples `ByteArray` simultaneos en el heap durante flujos multi-documento.

---

## P0-3: Dashboard Lazy Loading y Documentos Bajo Demanda

### Problema que existia
En `dashboard/app.js`:
1. `loadDashboardData()` consultaba siempre las tres colas (`/admin/reports`, `/admin/driver/requests`, `/admin/identity/requests`) mas `/admin/reviewers` aunque el revisor solo estuviera viendo una pestana.
2. No cancelaba peticiones anteriores en curso al cambiar rapidamente de filtro, scope o pestana (`race conditions` y solicitudes redundantes).
3. `renderQueue()` autoseleccionaba automaticamente `items[0]?.id` al cargar, y `buildDocumentCard()` inyectaba inmediatamente `<img src="doc.url">` en el inspector lateral. Combinado con la firma masiva del backend (P0-1), abrir el dashboard descargaba imagenes privadas desde R2 sin que el revisor hubiera pedido verlas.
4. `closeDocumentModal()` solo limpiaba el DOM (`replaceChildren()`) sin vaciar `img.src` / `iframe.src` primero.

### Como se manifestaba
- Consumo innecesario de ancho de banda y cuota de egress en R2/S3 (5 GB/mes en Free Tier) cada vez que se refrescaba la cola o se filtraba.
- Posibles respuestas tardias sobrescribiendo el estado de una pestana recien seleccionada.

### Como se soluciono
En `dashboard/app.js`:
1. **Carga solo de la pestana activa + `AbortController`**: `loadDashboardData()` aborta `state.loadController` previo, pasa `{ signal }` a `apiRequest`, solicita unicamente la cola correspondiente a `state.activeTab` (`driver`, `identity` o `reports`) y solo pide `/admin/reviewers` si el tab activo es `team` o `state.reviewers` esta vacio. Al cambiar de pestana en los event listeners se dispara `loadDashboardData()`.
2. **Eliminacion de autoseleccion**: `renderQueue()` ya no asigna `items[0]?.id` cuando `selectedId` es nulo; solo limpia `state.selectedId = null` si el elemento previamente seleccionado dejo de existir en la lista actual.
3. **Documentos bajo demanda con cache en memoria (`docCache`)**:
   - Constante `DOC_CACHE_TTL_MS = 120000` (2 minutos) y `state.docCache = new Map()`.
   - `buildOnDemandDocsBox` muestra un resumen de los documentos disponibles y un boton `"Cargar documentos privados (R2)"` / `"Cargar evidencias privadas (R2)"` que llama a `loadItemDocuments(kind, id)` contra `/admin/{driver,identity}/requests/{id}/documents` o `/admin/reports/{id}/documents`.
   - `buildDocumentCard()` reemplazo el thumbnail automatico `<img src>` por botones explicitos `"Previsualizar"` (abre modal) y `"Abrir R2"`.
   - La cache se invalida puntualmente al aprobar/rechazar (`submitDecision`, `submitReportDecision`), reasignar (`buildAdminAssignSection`), cambiar disponibilidad (`availabilityToggleBtn`) o cerrar sesion (`clearSession`).
4. **Limpieza del modal**: `closeDocumentModal()` asigna `about:blank` a `iframe` y `""` a `img` antes de llamar `replaceChildren()`.

### Antes y Despues (`dashboard/app.js`)

- **Antes (`1439be0^`, hunks `@@ -463,8 +528,8 @@`, `@@ -554,35 +619,24 @@`, `@@ -1127,56 +1289,106 @@`, `@@ -1198,6 +1410,9 @@`):**
```javascript
// renderQueue: autoseleccion automatica del primer elemento
  if (!items.some((i) => i.id === state.selectedId)) {
    state.selectedId = items[0]?.id || null;
  }

// buildDocumentCard: descarga automatica de imagen desde R2
    const img = document.createElement("img");
    img.src = doc.url;
    ...

// loadDashboardData: siempre cargaba reports + drivers + identity + reviewers
  const reqs = [
    apiRequest("/admin/summary"),
    apiRequest("/admin/availability"),
    apiRequest(`/admin/reports?estado=...`)
  ];
  if (loadDrivers) {
    reqs.push(apiRequest(`/admin/driver/requests?...`));
    reqs.push(apiRequest(`/admin/identity/requests?...`));
  }
```

- **Despues (`1439be0`, lineas 1-25, 132-180, 528-532, 622-664, 1290-1420):**
```javascript
// lineas 2, 18-24
const DOC_CACHE_TTL_MS = 120000;
...
  loadController: null,
  docCache: new Map(),
  docLoadingKey: null
```
```javascript
// lineas 157-180: carga bajo demanda por caso
async function loadItemDocuments(kind, id) {
  const key = getDocCacheKey(kind, id);
  if (state.docLoadingKey === key) return;
  state.docLoadingKey = key;
  renderInspector();
  showFeedback("");
  try {
    const endpoint =
      kind === "driver"
        ? `/admin/driver/requests/${encodeURIComponent(id)}/documents`
        : kind === "identity"
          ? `/admin/identity/requests/${encodeURIComponent(id)}/documents`
          : `/admin/reports/${encodeURIComponent(id)}/documents`;
    const data = await apiRequest(endpoint);
    setCachedDocs(kind, id, data || {});
  } catch (err) {
    showFeedback(err.message || "No se pudieron cargar los documentos privados.", "error");
  } finally {
    if (state.docLoadingKey === key) {
      state.docLoadingKey = null;
    }
    renderInspector();
  }
}
```
```javascript
// lineas 1290-1334: AbortController + solo tab activo
async function loadDashboardData() {
  if (!state.accessToken) return;
  if (state.loadController) {
    state.loadController.abort();
  }
  const controller = new AbortController();
  state.loadController = controller;
  const { signal } = controller;
  ...
  if (activeTab === "driver" && canInspectIdentityAndDrivers()) {
    activeKind = "driver";
    reqs.push(apiRequest(`/admin/driver/requests?...`, reqOpts));
  } else if (activeTab === "identity" && canInspectIdentityAndDrivers()) {
    activeKind = "identity";
    reqs.push(apiRequest(`/admin/identity/requests?...`, reqOpts));
  } else if (activeTab === "reports") {
    activeKind = "reports";
    reqs.push(apiRequest(`/admin/reports?...`, reqOpts));
  }
  const loadRev = isAdmin() && (activeTab === "team" || state.reviewers.length === 0);
```
```javascript
// lineas 1411-1417: limpieza explicita del modal
function closeDocumentModal() {
  els.docModal.hidden = true;
  for (const el of els.modalDocBody.querySelectorAll("img, iframe")) {
    el.src = el.tagName === "IFRAME" ? "about:blank" : "";
  }
  els.modalDocBody.replaceChildren();
}
```

### Por que mejora la eficiencia y el rendimiento
- Reduce de 5-6 llamadas HTTP iniciales a 3 (o 4 la primera vez para admin) al abrir el dashboard.
- Elimina por completo las descargas accidentales de documentos privados R2 al entrar al panel o recorrer filas de la cola; solo se descarga un documento cuando el revisor hace clic en `"Cargar ... (R2)"` y `"Previsualizar"`, con cache local de 2 minutos para evitar re-firmas repetidas.

---

## P0-4: Neon Scale-to-Zero y Scheduler

### Problema que existia
1. En `backend/internal/shared/db/db.go`, las conexiones inactivas del `pgxpool` permanecian abiertas `5 minutos` (`DefaultMaxConnIdleTime = 5 * time.Minute`) y el healthcheck del pool corria cada `1 minuto` (`DefaultHealthCheckPeriod = 1 * time.Minute`).
2. En `backend/internal/shared/scheduler/scheduler.go`, los 5 workers (`expire_requests_and_holds`, `release_scheduled_credits`, `publish_delayed_ratings`, `deactivate_expired_tracking_links`, `purge_old_gps_points`) consultaban PostgreSQL a intervalo fijo (por ejemplo cada 15-60 s), manteniendo el compute de Neon despierto 24/7 e impidiendo el scale-to-zero en reposo; ademas, sus `SELECT ... FOR UPDATE` y `DELETE` no tenian limite de lote (`LIMIT`).
3. En `backend/cmd/api/main.go`, cada llamada a `/healthz` ejecutaba consultas reales contra PostgreSQL (`PostGIS_Version()`) y Object Storage (`HealthCheck`).

### Como se manifestaba
- Consumo continuo de compute-hours en Neon incluso sin trafico real de usuarios ni viajes activos.
- Riesgo de transacciones largas y contencion de locks si llegaban a acumularse miles de filas vencidas o puntos GPS antiguos por purgar.

### Como se soluciono
1. **`backend/internal/shared/db/db.go`**: reduccion de `DefaultMaxConnIdleTime` de `5 * time.Minute` a `90 * time.Second` y ampliacion de `DefaultHealthCheckPeriod` de `1 * time.Minute` a `2 * time.Minute` (manteniendo `DefaultMinConns = 0`).
2. **`backend/internal/shared/scheduler/scheduler.go`**:
   - Nueva constante `DefaultMaxIdleInterval = 15 * time.Minute` y funcion exportada `NextPollInterval(current, base, maxIdle time.Duration, worked bool) time.Duration`.
   - `runWorker` recibe `fn func(context.Context) (bool, error)`: si la iteracion proceso trabajo (`worked == true`) resetea el ticker al intervalo base; si no hubo trabajo (`worked == false`), duplica progresivamente el intervalo hasta `15 minutos` (`ticker.Reset(current)`).
   - Limites por lote agregados: `LIMIT 100` en las 5 consultas `FOR UPDATE ... SKIP LOCKED` (`solicitud_reserva`, `reserva`, `reembolso`, `calificacion`, `enlace_seguimiento`) y `LIMIT 500` en la subconsulta de borrado en `PurgeOldGPSPointsOnce`.
3. **`backend/cmd/api/main.go`**:
   - `healthHandler` implementa cache en memoria protegida por `sync.Mutex` durante `healthCacheTTL = 30 * time.Second` (cacheando tanto respuesta `200 ok` como `503 unhealthy` mientras `ctx.Err() == nil`), evitando golpear Neon y S3 en checks repetidos de monitoreo.

### Antes y Despues

#### 1. `backend/internal/shared/db/db.go`

- **Antes (`1439be0^`, lineas 15-22):**
```go
	DefaultMaxConns          int32         = 10
	DefaultMinConns          int32         = 0
	DefaultMaxConnIdleTime   time.Duration = 5 * time.Minute
	DefaultMaxConnLifetime   time.Duration = 30 * time.Minute
	DefaultHealthCheckPeriod time.Duration = 1 * time.Minute
```

- **Despues (`1439be0`, lineas 15-22):**
```go
	DefaultMaxConns          int32         = 10
	DefaultMinConns          int32         = 0
	DefaultMaxConnIdleTime   time.Duration = 90 * time.Second
	DefaultMaxConnLifetime   time.Duration = 30 * time.Minute
	DefaultHealthCheckPeriod time.Duration = 2 * time.Minute
```

#### 2. `backend/internal/shared/scheduler/scheduler.go`

- **Antes (`1439be0^`, hunks `@@ -197,13 +203,39 @@` y `@@ -661,11 +704,15 @@`):**
```go
func (r *Runner) runWorker(ctx context.Context, name string, interval time.Duration, fn func(context.Context) error) {
    ...
    ticker := time.NewTicker(interval)
    // intervalo estatico en cada tick; queries sin LIMIT
}

// PurgeOldGPSPointsOnce (antes)
		tag, dErr := tx.Exec(ctx, `
			DELETE FROM viaje_ubicacion_gps g
			USING viaje v
			WHERE g.viaje_id = v.id
			  AND v.estado IN ('completado', 'cancelado')
			  AND g.registrado_at < NOW() - make_interval(days => $1)
		`, retentionDays)
```

- **Despues (`1439be0`, lineas 29-31, 208-262 y 705-717):**
```go
	DefaultMaxIdleInterval          = 15 * time.Minute
```
```go
// lineas 208-262
func NextPollInterval(current, base, maxIdle time.Duration, worked bool) time.Duration {
	if base <= 0 {
		base = time.Second
	}
	if maxIdle < base {
		maxIdle = base
	}
	if worked {
		return base
	}
	if current <= 0 {
		current = base
	}
	if current >= maxIdle {
		return maxIdle
	}
	next := current * 2
	if next > maxIdle || next < current {
		return maxIdle
	}
	return next
}
```
```go
// lineas 705-717: purga GPS acotada a 500 filas por iteracion
		tag, dErr := tx.Exec(ctx, `
			DELETE FROM viaje_ubicacion_gps
			WHERE id IN (
				SELECT g.id
				FROM viaje_ubicacion_gps g
				JOIN viaje v ON g.viaje_id = v.id
				WHERE v.estado IN ('completado', 'cancelado')
				  AND g.registrado_at < NOW() - make_interval(days => $1)
				LIMIT 500
			)
		`, retentionDays)
```

#### 3. `backend/cmd/api/main.go`

- **Antes (`1439be0^`, lineas 233-268):**
`healthHandler` ejecutaba `checkDatabaseHealth` y `checkStorageHealth` en el 100% de los requests a `/healthz`.

- **Despues (`1439be0`, lineas 41-44 y 241-307):**
```go
	defaultIdleTimeout       = 60 * time.Second
	defaultMaxHeaderBytes    = 1 << 16
	healthCacheTTL           = 30 * time.Second
```
```go
func healthHandler(deps AppDependencies, timezone string) http.HandlerFunc {
	var (
		mu         sync.Mutex
		cachedAt   time.Time
		cachedCode int
		cachedBody map[string]any
	)

	return func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		mu.Lock()
		if cachedBody != nil && now.Sub(cachedAt) < healthCacheTTL {
			code := cachedCode
			body := cachedBody
			mu.Unlock()
			httpx.WriteJSON(w, code, body, nil)
			return
		}
        ...
```

### Por que mejora la eficiencia y el rendimiento
- En periodos sin actividad, el backoff exponencial lleva los workers de segundos a 15 minutos y el cierre de conexiones ociosas a 90 s permite a Neon entrar en `scale-to-zero` en lugar de mantener el compute encendido continuamente.
- Cuando reaparece actividad (`worked == true`), el worker vuelve de inmediato al intervalo base sin perder capacidad de respuesta.
- Los lotes `LIMIT 100` y `LIMIT 500` acotan la duracion de las transacciones y el consumo de WAL/locks en picos de vencimientos o purgas.
- El cache de 30 s en `/healthz` protege PostgreSQL y R2 frente a probes frecuentes de balanceadores o herramientas de monitoreo.

---

## P0-5: GPS Lifecycle/Deduplicacion + OSRM Simplified + PostGIS Directo

### Problema que existia
1. **Rutas OSRM (`geo/routing.go` y `PublicMapsClient.kt`)**: ambos clientes consultaban OSRM con `overview=full`, descargando cientos o miles de vertices por ruta que luego inflaban la columna `ruta_operativa` en Postgres y el renderizado en mapa.
2. **Ingesta GPS en backend (`active_trip_gps`)**:
   - `IngestGPS` llamaba `requireTripOwner`, que leia la polilinea completa `ST_AsEWKT(v.ruta_operativa)` hacia la memoria de Go en cada muestra GPS, para luego volver a enviarla a Postgres en `geo.ProjectPointOnRoute`.
   - Los puntos de un lote se insertaban secuencialmente en un bucle `for` (`InsertGPSPoint` uno por uno).
3. **Telemetria GPS en Android (`DeviceLocationHelper.kt` y `LiveNavigationScreen.kt`)**:
   - El bucle de envio cada 8 segundos corria dentro de `LaunchedEffect` sin respetar `Lifecycle.State.STARTED` (seguia emitiendo si la pantalla pasaba a segundo plano o pausa de composable).
   - Usaba `getLastLocation` (ubicacion cacheada potencialmente vieja) y enviaba puntos repetidos aunque el conductor estuviera detenido en un semaforo o estacionado.

### Como se manifestaba
- Transferencia innecesaria de megabytes de EWKT entre Neon y el backend Go durante viajes activos.
- Multiples round-trips SQL por cada batch GPS (1 query por cada punto del lote + 1 lectura de polilinea completa + 1 proyeccion).
- En Android, polilineas densas innecesarias desde OSRM y transmision redundante de coordenadas repetidas o obsoletas.

### Como se soluciono
1. **OSRM `overview=simplified`**: cambiado el query param de `overview=full` a `overview=simplified` en `backend/internal/shared/geo/routing.go` y `android/app/src/main/java/com/oneroute/core/maps/PublicMapsClient.kt`.
2. **Backend `active_trip_gps` (`repository.go` y `service.go`)**:
   - Interfaz `gpsFastRepoOps` implementada por `*Repository`:
     - `TripGPSMeta`: lee solo metadatos (`conductor_id`, `estado`, `fraccion_avance_ruta`, `desvio_maximo_km`, `(ruta_operativa IS NOT NULL)`) sin serializar EWKT.
     - `InsertGPSPointsBatch`: inserta todo el slice de puntos en un solo round-trip SQL usando `UNNEST($3::uuid[], $4::text[], ...)` y `ON CONFLICT (client_event_id) DO NOTHING RETURNING id`.
     - `ProjectPointOnTripRoute`: proyecta el ultimo punto directamente en PostGIS (`ST_LineLocatePoint` y `ST_Distance` sobre `v.ruta_operativa` por `v.id = $1`) sin sacar la geometria de la base de datos.
   - Extraida la funcion pura `applyProjectionDetour` para mantener la logica de tolerancia de desvio uniforme entre fast-path y mocks de test.
3. **Android (`DeviceLocationHelper.kt` y `LiveNavigationScreen.kt`)**:
   - Nuevo `getFreshLocation(context)` que solicita `fusedClient.getCurrentLocation(Priority.PRIORITY_BALANCED_POWER_ACCURACY, cts.token)` y solo recurre a `lastLocation` si su edad (`SystemClock.elapsedRealtimeNanos() - it.elapsedRealtimeNanos`) es `<= 30s` (`MAX_LAST_LOCATION_AGE_NANOS = 30_000_000_000L`).
   - En `LiveNavigationScreen`, el bucle de 8 s se envuelve en `lifecycleOwner.repeatOnLifecycle(Lifecycle.State.STARTED)` y aplica deduplicacion con `Location.distanceBetween`: si la distancia al ultimo punto enviado es `< 15f` metros y pasaron `< 30_000L` ms, omite el envio (`"GPS sin cambios"`).

### Antes y Despues

#### 1. OSRM `overview=simplified` (`geo/routing.go` y `PublicMapsClient.kt`)

- **Antes (`1439be0^`, `routing.go` linea 112; `PublicMapsClient.kt` linea 137):**
```go
// routing.go
"%s/route/v1/driving/%s?overview=full&geometries=geojson&steps=false"
```
```kotlin
// PublicMapsClient.kt
"%s/route/v1/driving/%.6f,%.6f;%.6f,%.6f?overview=full&geometries=geojson"
```

- **Despues (`1439be0`, `routing.go` linea 112; `PublicMapsClient.kt` linea 137):**
```go
// routing.go
"%s/route/v1/driving/%s?overview=simplified&geometries=geojson&steps=false"
```
```kotlin
// PublicMapsClient.kt
"%s/route/v1/driving/%.6f,%.6f;%.6f,%.6f?overview=simplified&geometries=geojson"
```

#### 2. `backend/internal/modules/active_trip_gps/repository.go` y `service.go`

- **Antes (`1439be0^`, `service.go`, hunks `@@ -344,12 +352,47 @@`, `@@ -368,12 +411,13 @@`):**
```go
	snap, err := s.requireTripOwner(ctx, viajeID, userID) // leia ruta_operativa EWKT completa
    ...
	err = s.withTx(ctx, func(tx pgx.Tx) error {
		for _, punto := range req.Puntos {
			nuevo, e := s.repo.InsertGPSPoint(ctx, tx, gpsInsertParams{...})
            ...
		}
		if strings.TrimSpace(snap.RutaOperativaEWKT) != "" && tx != nil {
			proj, e := geo.ProjectPointOnRoute(ctx, tx, snap.RutaOperativaEWKT, mejor.ToGeo())
            ...
		}
```

- **Despues (`1439be0`, `repository.go` lineas 81-165; `service.go` lineas 356-491):**
```go
// repository.go (lineas 81-147)
const tripGPSMetaSQL = `
SELECT conductor_id,
       estado,
       fraccion_avance_ruta::double precision,
       desvio_maximo_km::double precision,
       (ruta_operativa IS NOT NULL)
FROM viaje
WHERE id = $1`

const projectPointOnTripRouteSQL = `
SELECT ST_LineLocatePoint(v.ruta_operativa::geometry, ST_GeogFromText($2)::geometry)::double precision,
       (ST_Distance(v.ruta_operativa, ST_GeogFromText($2)) / 1000.0)::double precision
FROM viaje v
WHERE v.id = $1 AND v.ruta_operativa IS NOT NULL`

const insertGPSPointsBatchSQL = `
INSERT INTO viaje_ubicacion_gps
	(viaje_id, conductor_id, client_event_id, ubicacion, precision_metros,
	 velocidad_kmh, rumbo, nivel_bateria, es_sincronizacion_offline, registrado_at)
SELECT $1, $2, cid, ST_GeogFromText(wkt), prec, vel, rmb, bat, off, reg
FROM UNNEST(
	$3::uuid[],
	$4::text[],
	$5::double precision[],
	$6::double precision[],
	$7::double precision[],
	$8::int[],
	$9::boolean[],
	$10::timestamptz[]
) AS t(cid, wkt, prec, vel, rmb, bat, off, reg)
ON CONFLICT (client_event_id) DO NOTHING
RETURNING id`
```

#### 3. `DeviceLocationHelper.kt` y `LiveNavigationScreen.kt`

- **Antes (`1439be0^`, `LiveNavigationScreen.kt`, hunk `@@ -126,26 +132,48 @@`):**
```kotlin
    LaunchedEffect(targetTripId, isDriver, state.isAuthenticated, hasLocationPermission, trackingController) {
        if (isDriver && state.isAuthenticated && trackingController != null) {
            while (true) {
                if (DeviceLocationHelper.hasLocationPermission(context)) {
                    val loc = DeviceLocationHelper.getLastLocation(context)
                    if (loc != null) {
                        trackingController.sendGps(...)
                    }
                }
                delay(8_000L)
            }
        }
    }
```

- **Despues (`1439be0`, `DeviceLocationHelper.kt` lineas 16 y 31-83; `LiveNavigationScreen.kt` lineas 134-179):**
```kotlin
// DeviceLocationHelper.kt (linea 16)
private const val MAX_LAST_LOCATION_AGE_NANOS = 30_000_000_000L
```
```kotlin
// LiveNavigationScreen.kt (lineas 141-162)
            lifecycleOwner.repeatOnLifecycle(Lifecycle.State.STARTED) {
                while (true) {
                    if (DeviceLocationHelper.hasLocationPermission(context)) {
                        val loc = DeviceLocationHelper.getFreshLocation(context)
                        if (loc != null) {
                            val nowMs = SystemClock.elapsedRealtime()
                            val prevLat = lastSentLat
                            val prevLng = lastSentLng
                            val isDuplicate = if (prevLat != null && prevLng != null) {
                                Location.distanceBetween(prevLat, prevLng, loc.first, loc.second, distanceBuffer)
                                distanceBuffer[0] < 15f && (nowMs - lastSentAtMs) < 30_000L
                            } else {
                                false
                            }
                            if (isDuplicate) {
                                lastGpsStatus = "GPS sin cambios: %.5f, %.5f".format(loc.first, loc.second)
                            } else {
                                trackingController.sendGps(...)
```

### Por que mejora la eficiencia y el rendimiento
- `overview=simplified` reduce drasticamente la cantidad de vertices de la polilinea OSRM en red, BD y mapa sin degradar la precision de ruta operativa.
- `TripGPSMeta` + `ProjectPointOnTripRoute` + `InsertGPSPointsBatch` eliminan la transferencia de polilineas EWKT hacia Go y colapsan `N` inserciones GPS en 1 sola sentencia `UNNEST`.
- En Android, detener la transmision fuera de `STARTED` y filtrar puntos redundantes (`< 15 m` en `< 30 s`) reduce llamadas WS/HTTP, escritura en BD y consumo de bateria del conductor.

---

## P0-6: Hardening EC2, Go HTTP/WS, Nginx y Compose

### Problema que existia
1. `IPKeyFunc` en `httpx/middleware.go` confiaba ciegamente en los headers `X-Forwarded-For` y `X-Real-IP` aunque el cliente se conectara desde una IP publica no confiable (permitiendo evadir el rate limiter falsificando headers).
2. No habia compresion HTTP en respuestas REST de la API Go ni rate limiting montado en `/api/v1` o `/healthz`, y `http.Server` carecia de `IdleTimeout` y `MaxHeaderBytes`.
3. `realtime.Hub` no limitaba conexiones globales, conexiones por usuario ni tasa de mensajes entrantes por cliente WebSocket; ademas `Publish` hacia `json.Marshal(env)` incluso cuando una sala tenia 0 suscriptores, y `readPump` cerraba la conexion antes de que `writePump` enviara mensajes de error pendientes (`RATE_LIMITED`).
4. `compose.yaml` no fijaba cuotas de memoria/CPU (`mem_limit`, `cpus`, `GOMEMLIMIT`) para proteger un host EC2 pequeno.
5. Nginx del dashboard usaba la configuracion por defecto sin `worker_processes 1`, sin `gzip`, sin `upstream keepalive` hacia `api:8080`, ni timeouts/buffers explicitos.

### Como se manifestaba
- Exposicion a agotamiento de memoria/CPU en EC2 por rafagas HTTP/WS, clientes abusivos o respuestas JSON sin comprimir.
- Desperdicio de CPU serializando eventos WebSocket de salas vacias.
- Conexion nueva TCP por cada llamada `/api/` desde Nginx hacia la API Go.

### Como se soluciono
1. **`backend/internal/shared/httpx/middleware.go`**:
   - `IPKeyFunc` verifica `isTrustedProxy(host)` (`netip.ParseAddr` -> `IsLoopback() || IsPrivate()`); solo lee `X-Forwarded-For`/`X-Real-IP` si la conexion proviene de loopback o red privada RFC1918.
   - Nuevo middleware `Gzip` usando `gzipWriterPool` (`sync.Pool` con `gzip.BestSpeed`), omitiendo `HEAD`, upgrades WebSocket, codigos `1xx`/`204`/`304` y respuestas con `Content-Encoding` previo, e implementando `Unwrap`, `Hijack` y `Flush`.
2. **`backend/internal/shared/realtime/hub.go`**:
   - Limites por defecto (`HubOptions` y `NewHubWithOptions`): `defaultMaxConnections = 500`, `defaultMaxConnectionsPerUser = 5`, `defaultMaxInboundMsgsPerWindow = 20` cada `defaultInboundRateWindow = 10s`, desconectando tras `defaultMaxInboundViolations = 3`.
   - `canAcceptConnection` rechaza en `ServeWS` con HTTP `429` antes de hacer upgrade WebSocket.
   - `Publish` obtiene `targets` primero y retorna inmediatamente si `len(targets) == 0` antes de ejecutar `json.Marshal(env)`.
   - `readPump` ya no llama `c.conn.Close()` directamente al salir; deja que `unregisterClient` cierre `c.send` para que `writePump` drene frames pendientes (como `RATE_LIMITED`) antes de cerrar el socket.
3. **`backend/cmd/api/main.go`**:
   - `healthLimiter := httpx.NewRateLimiter(20, time.Minute, nil)` en `/healthz`.
   - `restLimiter := httpx.NewRateLimiter(180, time.Minute, nil)` y `httpx.Gzip` en el grupo REST `/api/v1`.
   - En `http.Server`: `IdleTimeout: defaultIdleTimeout` (`60s`) y `MaxHeaderBytes: defaultMaxHeaderBytes` (`1 << 16`, 64 KiB).
4. **`backend/deploy/compose.yaml`**:
   - Servicio `api`: `mem_limit: 512m`, `cpus: 0.75`, `GOMEMLIMIT: "400MiB"`.
   - Servicio `dashboard`: `mem_limit: 96m`, `cpus: 0.25`.
5. **Nginx del dashboard (`dashboard/nginx-main.conf`, `dashboard/nginx.conf`, `dashboard/Dockerfile`)**:
   - `nginx-main.conf`: `worker_processes 1`, `worker_connections 512`, `server_tokens off`, `gzip on` (`gzip_comp_level 5`, `gzip_min_length 512`).
   - `nginx.conf`: `upstream api_backend { server api:8080; keepalive 16; }`, `proxy_set_header Connection ""`, timeouts (`5s`/`20s`/`20s`), buffers (`8k`, `8 16k`) y `Cache-Control "no-store"`.
   - `Dockerfile`: `COPY nginx-main.conf /etc/nginx/nginx.conf`.

### Antes y Despues

#### 1. `backend/internal/shared/httpx/middleware.go`

- **Antes (`1439be0^`, hunks `@@ -265,30 +268,209 @@`):**
```go
func IPKeyFunc(r *http.Request) string {
	if r == nil {
		return "unknown"
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
        ... // confiaba en XFF/X-Real-IP sin validar proxy
	}
    ...
}
```

- **Despues (`1439be0`, lineas 273-341):**
```go
func IPKeyFunc(r *http.Request) string {
	if r == nil {
		return "unknown"
	}
	host := remoteHost(r.RemoteAddr)
	if isTrustedProxy(host) {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first, _, _ := strings.Cut(xff, ",")
			if ip := strings.TrimSpace(first); ip != "" {
				return ip
			}
		}
		if xrip := strings.TrimSpace(r.Header.Get("X-Real-IP")); xrip != "" {
			return xrip
		}
	}
	if host != "" {
		return host
	}
	return "unknown"
}

func isTrustedProxy(host string) bool {
	if host == "" {
		return false
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate()
}

var gzipWriterPool = sync.Pool{
	New: func() any {
		gw, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return gw
	},
}
```

#### 2. `backend/internal/shared/realtime/hub.go`

- **Antes (`1439be0^`, hunks `@@ -182,8 +195,8 @@` y `@@ -437,21 +537,6 @@`):**
```go
// readPump cerraba el socket directamente, descartando frames pendientes en c.send
	defer func() {
		c.hub.wg.Done()
		c.hub.unregisterClient(c)
		_ = c.conn.Close()
	}()

// Publish serializaba EventEnvelope antes de comprobar si habia suscriptores en la sala
func (h *Hub) Publish(room string, event string, payload any) {
    ...
    data, err := json.Marshal(env)
    ...
    h.mu.RLock()
```

- **Despues (`1439be0`, lineas 16-36, 195-245 y 536-584):**
```go
	defaultMaxConnections          = 500
	defaultMaxConnectionsPerUser   = 5
	defaultMaxInboundMsgsPerWindow = 20
	defaultInboundRateWindow       = 10 * time.Second
	defaultMaxInboundViolations    = 3
```
```go
// Publish en lineas 536-572: primero obtiene targets bajo RLock; si esta vacio, retorna sin hacer json.Marshal
	h.mu.RLock()
	if h.closed {
		h.mu.RUnlock()
		return
	}
	subs := h.rooms[room]
	if len(subs) == 0 {
		h.mu.RUnlock()
		return
	}
	targets := make([]*Client, 0, len(subs))
	for client := range subs {
		targets = append(targets, client)
	}
	h.mu.RUnlock()

	env := EventEnvelope{ ... }
	data, err := json.Marshal(env)
```

#### 3. `backend/cmd/api/main.go`, `backend/deploy/compose.yaml` y `dashboard/nginx*.conf`

- **Antes (`1439be0^`, `main.go` lineas 85, 107, 468; `compose.yaml` lineas 5-15 y 56-65; `nginx.conf` lineas 1-20):**
`NewRouter` sin `healthLimiter`, `restLimiter` ni `Gzip`; `compose.yaml` sin `mem_limit`, `cpus` ni `GOMEMLIMIT`; `nginx.conf` con `proxy_pass http://api:8080/api/;` sin `upstream keepalive`.

- **Despues (`1439be0`, `main.go` lineas 89-90, 112-115, 507-508; `compose.yaml` lineas 8-14, 62-63; `nginx.conf` lineas 1-27):**
```go
// main.go
	healthLimiter := httpx.NewRateLimiter(20, time.Minute, nil)
	r.With(healthLimiter.Middleware, httpx.Timeout(defaultRESTTimeout)).Get("/healthz", healthHandler(deps, timezone))
    ...
	restLimiter := httpx.NewRateLimiter(180, time.Minute, nil)
	api.Group(func(rest chi.Router) {
		rest.Use(restLimiter.Middleware)
		rest.Use(httpx.Gzip)
		rest.Use(httpx.Timeout(defaultRESTTimeout))
```
```yaml
# compose.yaml (api & dashboard)
    mem_limit: 512m
    cpus: 0.75
    environment:
      GOMEMLIMIT: "400MiB"
...
    mem_limit: 96m
    cpus: 0.25
```
```nginx
# dashboard/nginx.conf
upstream api_backend {
    server api:8080;
    keepalive 16;
}
```

### Por que mejora la eficiencia y el rendimiento
- `Gzip` (`BestSpeed` + `sync.Pool`) y gzip en Nginx reducen sustancialmente el tamano de respuestas JSON y assets estaticos sin presion excesiva de GC.
- `GOMEMLIMIT=400MiB` dentro de un contenedor de `512m` evita OOM kills del kernel en EC2 al orientar al GC de Go antes del techo del cgroup.
- Zero-marshal en `Hub.Publish` elimina allocaciones y CPU en eventos publicados a viajes/reservas sin clientes conectados.
- `upstream keepalive 16` reutiliza conexiones HTTP/1.1 entre Nginx y Go evitando handshakes TCP repetidos.

---

## P0-7: Android Mapas, Logo WebP, `okhttp-logging` solo debug y R8

### Problema que existia
1. **`OneRouteMapView.kt`**:
   - En cada recomposicion de Compose (por ejemplo al cambiar `progress` del viaje), ejecutaba `view.overlays.clear()` y recreaba todos los `Polyline` y `Marker`, generando nuevos `Bitmap` en cada frame (`createCircleMarkerDrawable`) y llamando `view.invalidate()` siempre.
   - No configuraba tope en disco para la cache de tiles de osmdroid ni borraba el directorio legado `CartoVoyager` en un hilo separado.
2. **Peso y dependencias del APK release**:
   - `android/app/build.gradle.kts` tenia `optimization { enable = false }` en `release` (sin R8 ni `isShrinkResources`), manteniendo codigo muerto y recursos sin reducir.
   - `libs.okhttp.logging` estaba declarado como `implementation(...)`, incluyendose tambien en el APK de release.
   - El logo `android/app/src/main/res/drawable/oneroute_logo_high.jpg` pesaba `37,963` bytes en la carpeta generica `drawable/`.

### Como se manifestaba
- Recomposiciones frecuentes en mapas con animacion/progreso creaban presion de GC por bitmaps repetidos y parpadeos de overlays.
- El APK release generado alcanzaba ~54.5 MB segun la medicion de la ola P0 y empaquetaba el interceptor de logging HTTP en produccion.

### Como se soluciono
1. **`OneRouteMapView.kt`**:
   - `markerBitmapCache = LruCache<String, Bitmap>(24)` reutiliza bitmaps de marcadores circulares por clave `"$fillColor:$radiusDp:$withHalo:$density"`.
   - Limpieza de `legacyCartoDir` movida a hilo secundario (`Thread { runCatching { legacyCartoDir.deleteRecursively() } }.start()`).
   - Limites de cache osmdroid en disco: `tileFileSystemCacheMaxBytes = 48L * 1024L * 1024L` y `tileFileSystemCacheTrimBytes = 32L * 1024L * 1024L`.
   - Overlay diffing mediante `desiredOverlayKey` + `lastOverlayKey` (cuantizando progreso a pasos de `0.005f` con `quantizedProgress`), reconstruyendo `view.overlays` e invocando `view.invalidate()` solo cuando cambia la firma.
2. **Separacion debug/release de logging + R8 (`build.gradle.kts`, `proguard-rules.pro`, `NetworkModule.kt`, `NetworkLogging.kt`)**:
   - En `build.gradle.kts`: `isMinifyEnabled = true`, `isShrinkResources = true`, `proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")` y cambio de `implementation(libs.okhttp.logging)` a `debugImplementation(libs.okhttp.logging)`.
   - `NetworkModule.kt` delega en `attachDebugLogging(enableLogging)`: implementado con `HttpLoggingInterceptor` en `src/debug/java/com/oneroute/core/network/NetworkLogging.kt` y como no-op (`= Unit`) en `src/release/java/com/oneroute/core/network/NetworkLogging.kt`.
   - Creado `android/app/proguard-rules.pro` con reglas para Gson (`@SerializedName`, `TypeToken`, DTOs en `com.oneroute.data.remote.**`, `core.network.**`, `core.maps.**`), Retrofit, OkHttp/Okio, AndroidX Credentials/Google ID y osmdroid.
3. **Optimizacion de recurso logo**:
   - Eliminado `res/drawable/oneroute_logo_high.jpg` (`37,963` bytes) y reemplazado por `res/drawable-xxhdpi/oneroute_logo_high.webp` (`2,900` bytes).

### Antes y Despues

#### 1. `android/app/src/main/java/com/oneroute/core/maps/OneRouteMapView.kt`

- **Antes (`1439be0^`, hunks `@@ -60,10 +63,14 @@`, `@@ -85,6 +92,12 @@`, `@@ -240,84 +255,106 @@`):**
```kotlin
        if (legacyCartoDir.exists()) {
            legacyCartoDir.deleteRecursively()
        }
        ...
        // En createCircleMarkerDrawable: creaba Bitmap.createBitmap(...) en cada llamada sin cache
        // En AndroidView update: view.overlays.clear() + reconstruccion + view.invalidate() en cada recomposicion
```

- **Despues (`1439be0`, lineas 50, 64-72, 95-99, 231, 258-281):**
```kotlin
private val markerBitmapCache = LruCache<String, Bitmap>(24)
...
        if (legacyCartoDir.exists()) {
            Thread {
                runCatching { legacyCartoDir.deleteRecursively() }
            }.start()
        }
        cfg.osmdroidBasePath = baseDir
        cfg.osmdroidTileCache = tileDir
        cfg.tileFileSystemCacheMaxBytes = 48L * 1024L * 1024L
        cfg.tileFileSystemCacheTrimBytes = 32L * 1024L * 1024L
```
```kotlin
// lineas 258-280: overlay diffing
                val quantizedProgress = (progress.coerceIn(0f, 1f) / 0.005f).roundToInt()
                val desiredOverlayKey = when {
                    markers.isNotEmpty() -> {
                        val markerSig = markers.joinToString(";") {
                            "${it.id}:${it.label}:${it.point.lat},${it.point.lng}:${it.isSelected}"
                        }
                        "markers:$markerSig"
                    }
                    routePoints.size >= 2 -> {
                        "route:${routePoints.size}:${routePoints.first().lat},${routePoints.first().lng}:${routePoints.last().lat},${routePoints.last().lng}:${routePoints.hashCode()}:p=$quantizedProgress"
                    }
                    !pickerMode -> {
                        val singlePoint = centerTarget ?: origin
                        "single:${singlePoint.lat},${singlePoint.lng}"
                    }
                    else -> "picker"
                }

                if (desiredOverlayKey != lastOverlayKey) {
                    lastOverlayKey = desiredOverlayKey
                    view.overlays.clear()
                    ...
                    view.invalidate()
                }
```

#### 2. `android/app/build.gradle.kts`, `NetworkModule.kt`, `NetworkLogging.kt` y `proguard-rules.pro`

- **Antes (`1439be0^`, `build.gradle.kts` lineas 79-81 y 105; `NetworkModule.kt` lineas 47-53):**
```kotlin
// build.gradle.kts
        release {
            ...
            optimization {
                enable = false
            }
        }
...
    implementation(libs.okhttp.logging)
```
```kotlin
// NetworkModule.kt
        if (enableLogging) {
            val logging = HttpLoggingInterceptor().apply {
                level = HttpLoggingInterceptor.Level.BASIC
                redactHeader("Authorization")
            }
            addInterceptor(logging)
        }
```

- **Despues (`1439be0`, `build.gradle.kts` lineas 79-84 y 108; `NetworkModule.kt` linea 46; `src/debug` y `src/release`):**
```kotlin
// build.gradle.kts (lineas 79-84 y 108)
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro"
            )
...
    debugImplementation(libs.okhttp.logging)
```
```kotlin
// src/debug/java/com/oneroute/core/network/NetworkLogging.kt (lineas 1-13)
internal fun OkHttpClient.Builder.attachDebugLogging(enabled: Boolean) {
    if (!enabled) return
    val logging = HttpLoggingInterceptor().apply {
        level = HttpLoggingInterceptor.Level.BASIC
        redactHeader("Authorization")
    }
    addInterceptor(logging)
}

// src/release/java/com/oneroute/core/network/NetworkLogging.kt (lineas 1-5)
internal fun OkHttpClient.Builder.attachDebugLogging(enabled: Boolean) = Unit
```

#### 3. Logo WebP

- **Antes (`1439be0^`):** `android/app/src/main/res/drawable/oneroute_logo_high.jpg` (`37,963` bytes).
- **Despues (`1439be0`):** `android/app/src/main/res/drawable-xxhdpi/oneroute_logo_high.webp` (`2,900` bytes).

### Por que mejora la eficiencia y el rendimiento
- `LruCache(24)` + `desiredOverlayKey` evitan recrear bitmaps y reconstruir `view.overlays` en recomposiciones sin cambios reales de estado del mapa; el limite de 48 MB en osmdroid impide crecimiento ilimitado de cache en el dispositivo.
- Mover `okhttp-logging` a `debugImplementation` junto con R8 (`isMinifyEnabled = true` + `isShrinkResources = true`) y convertir el logo a WebP reduce drasticamente el tamano del APK release (reportado en la Ola P0 de ~54.5 MB a 6.0 MB) y elimina codigo innecesario en tiempo de arranque.

---

## Verificacion y pruebas en la Ola P0

En el propio commit `1439be0` se anadieron y actualizaron 11 archivos de prueba Go (`+1566` lineas, `-4` lineas) cubriendo cada frente de la ola:

| Archivo de test en `1439be0` | Funciones de prueba agregadas o actualizadas | Que verifica |
|---|---|---|
| `backend/internal/shared/storage/storage_test.go` | `TestMockStorage_GeneratePresignedInlineURL` | URL firmada con `response-content-disposition=inline` en `MockStorage` |
| `backend/internal/shared/storage/s3_test.go` | `TestS3Storage_GeneratePresignedInlineURL` | Firma `inline` y `TTL` en `S3Storage` |
| `backend/internal/modules/auth_identity/admin_review_test.go` | `TestAdminBatchQueriesUseAnyArray`, `TestListAdminIdentityRequestsClearsURLsWithoutSigning`, `TestListAdminDriverRequestsClearsURLsWithoutSigning`, `TestGetAdminDocumentsSignsOnDemandWithInlineAndFallback`, `TestAdminDocumentRoutesEnforceRolesAndValidateUUID` (y actualizacion en `TestAdminDashboardRoutesRequireAuth`) | Uso de `ANY($1)`, ausencia de firma en listados, firma `inline` bajo demanda en `/documents`, roles y UUID |
| `backend/internal/modules/auth_identity/routes_test.go` | Actualizacion de `TestProtectedRoutesRequireSession` | Cobertura de las nuevas rutas protegidas |
| `backend/internal/modules/messaging_safety_support/admin_reports_test.go` | `TestListAdminReportsClearsKeysWithoutPresigning`, `TestGetAdminReportDocumentsSignsOnDemandWithInlineAndFallback`, `TestAdminGetReportDocumentsRouteEnforcesRoles` (y `TestAdminReportsRoutesRequireAuth`) | Limpieza de claves en `/admin/reports`, firma bajo demanda en `/admin/reports/{id}/documents` y control de roles |
| `backend/internal/shared/scheduler/scheduler_test.go` | `TestAdaptivePollIntervalBackoff` | Calculo de `NextPollInterval` (duplicacion hasta `maxIdle` y reseteo al haber trabajo) |
| `backend/internal/shared/geo/geo_test.go` | `TestOSRMProvider_ComputeRoute` (actualizada) | Verificacion de `overview=simplified` en la peticion a OSRM |
| `backend/internal/modules/active_trip_gps/service_test.go` | `TestIngestGPSFastPathBatchYProyeccionSQL`, `TestRepositoryBatchAndDirectProjectionSQL` | Fast-path de `IngestGPS` con `UNNEST`, `TripGPSMeta` y `ProjectPointOnTripRoute` |
| `backend/internal/shared/httpx/middleware_test.go` | `TestIPKeyFunc_TrustedProxyVsSpoof`, `TestGzipMiddleware` | Validacion anti-spoofing de `IPKeyFunc` y compresion/omitidos de `Gzip` |
| `backend/internal/shared/realtime/hub_test.go` | `TestHubLimitsDefaultsAndPublishZeroMarshal`, `TestHubConnectionLimitsRejectWith429`, `TestHubInboundRateLimitAndDisconnect` | Limites por defecto (`500`/`5`/`20` en `10s`), zero-marshal con 0 suscriptores, rechazo `429` y desconexion por abuso |
| `backend/cmd/api/main_test.go` | `TestHealthz_CacheAndRateLimit_AndRESTGzip` | Cache `30s` y rate limit `20/min` en `/healthz`, y `Gzip` en REST `/api/v1` |

**Nota de verificacion en esta sesion:** este reporte fue generado inspeccionando directamente el historial de Git (`git show --stat 1439be0`, `git show 1439be0 -- <ruta>` y `git show 1439be0:<ruta>`) sobre la rama `develop`. En este entorno no se encuentra instalado el binario `go` en el `PATH` del sistema (`go: command not found`), por lo que no se re-ejecuto `go test` ni la compilacion Gradle durante la redaccion de este documento.
