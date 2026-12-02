# Guía para Agentes de Código, Flujo Git, Pruebas y Despliegue

Este documento define las reglas operativas para que **6 integrantes** (y asistentes/agentes de IA) programen en paralelo sin romper el trabajo de los demás.

---

## 1. Protocolo obligatorio para Agentes e Integrantes

Antes de implementar una tarea en un módulo:
1. Leer `00_README_CONTEXTO.md`, `01_ARQUITECTURA_Y_SHARED.md`, la sección de tu módulo en `03_MODULOS_Y_DIVISION_EQUIPO.md` y sus endpoints en `04_CONTRATO_API_Y_TIEMPO_REAL.md`.
2. Verificar qué **archivos puedes modificar**:
   - **Permitido libremente:** todo dentro de `backend/internal/modules/<tu_modulo>/`, tus tests `*_test.go`, tu carpeta de red `android/app/src/main/java/com/oneroute/data/remote/<tu_modulo>/`, tus tests JUnit correspondientes y las pantallas asignadas dentro de `android/app/src/main/java/.../feature/<tu_feature>/`.
   - **Con coordinación:** `backend/cmd/api/main.go`, `android/.../AppViewModel.kt`, `android/.../core/navigation/Route.kt`, `AppNavHost.kt` y `AppState.kt`.
   - **Prohibido editar directamente** sin PR aprobado por el líder: `backend/internal/shared/*`, `android/.../core/network/*`, `backend/*.sql`, `backend/migrations/*`, `backend/docker-compose.yml`, `backend/.env.example`, `.sops.yaml`, `backend/.env.dev.enc` y módulos de otros integrantes.
3. **Nunca escribir SQL `INSERT/UPDATE/DELETE` contra tablas de otro módulo.** Si falta un método en `shared/contracts`, pedirlo al líder o proponerlo en un PR separado hacia `shared/contracts`.

---

## 2. Flujo Git para 6 personas en paralelo

- `main`: solo versiones estables listas para demo o despliegue.
- `develop`: rama de integración diaria.
- Ramas de trabajo cortas (1–3 días máximo): `feat/<modulo>-<subtarea>` (ej. `feat/bookings-hold-confirm`, `feat/wallets-settle-cash`).
- **Sincronización diaria:** antes de empezar y antes de abrir PR, ejecutar:
  ```bash
  git fetch origin
  git rebase origin/develop
  ```
- **Reglas de PR:** mínimo 1 revisor (idealmente el líder o quien consume tu contrato), compilación limpia (`go build ./...`) y pruebas en verde (`go test ./...`).

---

## 3. Estándares de código Go (calidad y concurrencia)

1. **Propagar siempre `ctx context.Context`** desde el handler HTTP hasta `pgx` y llamadas externas.
2. **Transacciones críticas con `db.WithTx`:** toda operación que modifique más de una tabla o consulte disponibilidad/saldos debe ejecutarse dentro de `WithTx` y usar `SELECT ... FOR UPDATE` en la fila padre (`viaje`, `reserva`, `billetera`, `solicitud_reserva`).
3. **SQL parametrizado siempre (`$1, $2, ...`):** prohibido concatenar strings en queries.
4. **Idempotencia offline:** todo endpoint que reciba `client_event_id` (GPS, chat, pagos, recargas, SOS, incidentes) debe hacer `ON CONFLICT (client_event_id) DO NOTHING` (o retornar el registro existente si ya fue procesado) para que la cola `WorkManager` de Android pueda reintentar sin duplicar registros.
5. **Manejo de errores:** retornar siempre errores mapeados con `httpx.WriteError(w, err)` que traduzca automáticamente los errores de PostgreSQL/triggers (`db.MapPgError`).

---

## 4. Pruebas mínimas obligatorias (Integración y Concurrencia)

Antes de dar por cerrado un módulo, el repositorio debe contar con pruebas reales contra la BD centralizada **Neon `dev`** (`cd backend && make test-integration` y `make test-neon`). Como `dev` es compartida por los 6 integrantes, toda prueba debe aislar sus datos usando transacciones con `ROLLBACK` o fixtures con UUID único eliminados en `t.Cleanup`:

| Prueba crítica | Módulo(s) | Qué valida |
|---|---|---|
| **Carrera por último asiento en tramos solapados** | `search_bookings` | Lanzar **2 goroutines simultáneas** (`sync.WaitGroup`) confirmando/aceptando reservas en tramos que se cruzan cuando solo queda 1 asiento disponible: exactamente **1 debe triunfar** y **1 debe recibir `409 INSUFFICIENT_CAPACITY`** gracias a `trg_validar_capacidad_reserva` + `FOR UPDATE`. |
| **Hold 60 s y cancelación en cascada** | `search_bookings` + `routes_trips` | Al confirmar una retención, verificar que otras solicitudes activas del pasajero en otros viajes pasen a `cancelada` y liberen cupo; si expira >60 s, debe rechazarse con `HOLD_EXPIRED`. |
| **Cancelación voluntaria sin consumir intento** | `search_bookings` | Cancelar en `pendiente` deja `intentos_consumidos = 0`; 3 rechazos bloquean el 4.º intento. |
| **Pago digital fallido → efectivo + comisiones** | `payments_wallets` | Simular fallo (`X-Mock-Payment-Result: failed`), reintentar o cambiar a efectivo, confirmar recepción y validar que `billetera` (`comisiones`) y `movimiento_billetera` cuadren sin doble abono. |
| **Idempotencia GPS / Chat / SOS** | `active_trip_gps`, `messaging_safety_support` | Enviar 2 veces el mismo `client_event_id` y confirmar que solo existe 1 fila en BD. |
| **Plazo 7 días calendario e inmutabilidad** | `messaging_safety_support` | Intentar editar/borrar `reporte` (debe fallar por trigger) e insertar `descargo` pasado el día 7 en `America/Lima` (debe fallar por `trg_validar_plazo_descargo`). |

---

## 5. Pruebas con teléfonos Android físicos y despliegue en la nube

### 5.1 Conexión desde `android/`
En `android/app/build.gradle.kts` (`buildConfig = true`) ya están configurados `BuildConfig.API_BASE_URL` y `BuildConfig.WS_URL`, junto con `<uses-permission android:name="android.permission.INTERNET" />` en `src/main/AndroidManifest.xml` y `android:usesCleartextTraffic="true"` únicamente en `src/debug/AndroidManifest.xml`:
- Por defecto (emulador Android contra backend local en el host):
  - `API_BASE_URL = http://10.0.2.2:8080/api/v1/`
  - `WS_URL = ws://10.0.2.2:8080/api/v1/ws`
- Para teléfonos físicos en el mismo Wi-Fi (`localLan`) o servidor cloud (`stagingCloud`), sobrescribir sin tocar `build.gradle.kts` usando `android/local.properties` (ignorado en Git) o flags Gradle:
  ```properties
  API_BASE_URL=http://<IP_LAN_PC>:8080/api/v1/
  WS_URL=ws://<IP_LAN_PC>:8080/api/v1/ws
  ```
  (En nube HTTPS usar `https://<TU_APP_EN_LA_NUBE>/api/v1/` y `wss://<TU_APP_EN_LA_NUBE>/api/v1/ws`.)

### 5.2 Checklist de despliegue en nube (a definir proveedor: Railway / Render / Fly.io / VPS)
1. Configurar **`Root Directory = backend`** en el servicio cloud del backend (para no redesplegar por cambios en `android/`).
2. Usar la rama **`production`** de **Neon PostgreSQL 18 con PostGIS** (nunca mezclar `dev` en `production`) aplicando migraciones `goose` con `DATABASE_URL_DIRECT` + `backend/seed_bd.sql` (nunca `seed_dev.sql` en producción).
3. Usar los buckets de **Neon Object Storage** de `production`: `public-media` (público) y `private-docs` (privado con URLs firmadas).
4. Configurar variables de entorno de producción directamente en el panel del hosting o *GitHub Actions Secrets* (`.env.example` como plantilla; **nunca** subir secretos de producción a Git ni a SOPS):
   - `APP_ENV=production`
   - `DATABASE_URL` (pooled `-pooler`) y credenciales S3 de `production`
   - Secretos JWT fuertes (`openssl rand -hex 32`)
   - `SCHEDULER_ENABLED=true`
   - `CORS_ALLOWED_ORIGINS` restringido
   - `ROUTING_PROVIDER=osrm_public` (para MVP; o instancia OSRM propia)
   - `CLOUD_PUBLIC_API_URL=https://...`
5. Verificar endpoint de salud `GET /healthz` (que compruebe `SELECT PostGIS_Version()` en Neon y conectividad con Neon Object Storage) y probar flujo completo con **2 teléfonos físicos** (1 conductor + 1 pasajero) en datos reales antes de la entrega final.
