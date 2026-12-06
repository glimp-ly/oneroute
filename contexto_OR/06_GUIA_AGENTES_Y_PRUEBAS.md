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

El emulador usa `http://10.0.2.2:8080/api/v1/` y `ws://10.0.2.2:8080/api/v1/ws` por defecto. Para un teléfono físico, configura el dominio HTTPS de la demo en `android/local.properties` o mediante propiedades Gradle. La configuración de seguridad de Android limita HTTP a loopback y al host del emulador.

```properties
API_BASE_URL=https://api.ejemplo.pe/api/v1/
WS_URL=wss://api.ejemplo.pe/api/v1/ws
GOOGLE_WEB_CLIENT_ID=<ID del cliente OAuth Web>
```

Configura el mismo `GOOGLE_WEB_CLIENT_ID` en Go y registra en Google Auth Platform el paquete `com.oneroute` con el SHA-1 de cada certificado usado para firmar los APK de prueba o distribución.

### 5.2 Despliegue de OneRoute en AWS

1. Construye la imagen con `docker build -t oneroute-api:<revision> backend`, publícala en ECR y referencia su digest desde ECS. En la tarea Fargate configura el puerto `8080` y envía los logs a CloudWatch.
2. Sirve HTTPS y WSS con un Application Load Balancer y un certificado ACM. Configura el target group de tipo `ip` con `GET /livez`, respuesta esperada `200`, intervalo de 30 segundos y timeout de 5 segundos. Usa `GET /healthz` bajo demanda para diagnosticar Neon y Object Storage. Autoriza tráfico entrante a la tarea desde el grupo de seguridad del balanceador y permite salida a Neon, Google y a los servicios externos que habilites. Configura el timeout de inactividad del ALB en 120 segundos para dar margen a los pings WebSocket. Mantén desactivados los logs de acceso del ALB mientras Android envíe el token WebSocket en la URL.
3. Para la demo privada usa `APP_ENV=staging`, la rama `dev` de Neon y sus buckets `public-media` y `private-docs`. Las cuentas semilla tienen credenciales conocidas por el equipo. Limita el acceso con un ALB interno accesible por VPN, o restringe el puerto 443 del grupo de seguridad del ALB a los CIDR de los participantes. Inyecta `DATABASE_URL` pooled, credenciales S3 y secretos JWT desde AWS Secrets Manager. Reserva `DATABASE_URL_DIRECT` para el proceso de migración. Si la demo incluye registro por correo o recuperación de contraseña, configura [SMTP](05_INTEGRACIONES_MOCK_Y_PRODUCCION.md#31-otpprovider-otp_providermailpit_console). Mantén `SCHEDULER_ENABLED=false` cuando la demo esté inactiva y actívalo para probar los flujos que dependan de los trabajos programados.
4. Mantén una tarea mientras las salas WebSocket vivan en memoria. Usa `desiredCount=1`, `minimumHealthyPercent=0` y `maximumPercent=100` para evitar solapar tareas durante el reemplazo. Habrá un corte. Vuelve a abrir la app y restaura la sesión o inicia sesión nuevamente para restablecer WSS y recargar los datos. Para escalar a más de una tarea habrá que distribuir los eventos WebSocket y coordinar el scheduler.
5. En la tarea de producción declara `APP_ENV=production`, usa la rama `production` y sus propias credenciales. Inyecta dos secretos JWT distintos de al menos 32 caracteres cada uno. Ejecuta [las migraciones versionadas](02_DOCKER_BD_Y_ENTORNO.md#ejecución-de-migraciones-versionadas) probadas en `dev` como job separado, con la conexión directa. El esquema base y los catálogos ya están documentados para los entornos existentes. Cualquier alta de un entorno nuevo debe seguir el proceso de inicialización acordado con el líder técnico. Los datos de `seed_dev.sql` son exclusivos de `dev`.
6. Desde dos teléfonos físicos en la demo privada, usa cuentas de prueba nuevas para verificar alta, inicio de sesión, rotación de sesión y WSS. Prueba publicación y reserva con un conductor aprobado y un pasajero con DNI verificado de los fixtures de Neon `dev`. La verificación externa de DNI sigue pendiente.

[Balanceador y WebSocket](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/load-balancer-listeners.html) · [Atributos y timeout del ALB](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/edit-load-balancer-attributes.html) · [Logs de acceso del ALB](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/load-balancer-access-logs.html) · [Despliegues ECS](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/deployment-type-ecs.html) · [Secretos de ECS](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/secrets-envvar-secrets-manager.html)

### 5.3 Demo privada en Rocky Linux (EC2)

Desde la raíz del clon, con las variables de Neon `dev`, R2, JWT y Google ya cargadas en el entorno del proceso, ejecuta:

```bash
docker compose -f backend/deploy/compose.yaml up -d --build
curl -fsS http://127.0.0.1:8090/livez
```

Compose usa su propio proyecto `oneroute`. El puerto `8090` escucha en loopback en Rocky y se conecta al `8080` del contenedor. Configura el proxy o `cloudflared` en el host para enviar tráfico HTTPS y WebSocket al origen `http://127.0.0.1:8090`. Restringe el acceso a los participantes de la demo antes de publicar la ruta, porque el backend usa las cuentas semilla de Neon `dev`.

Con Cloudflare Tunnel, configura un hostname como `api.tudominio.pe` en una zona administrada en Cloudflare. Si usas una Elastic IP, apunta un registro DNS `A` a esa IP y configura HTTPS para el mismo hostname en el proxy. Después de verificar el hostname, úsalo en `API_BASE_URL` y `WS_URL` al compilar Android. Para generar enlaces de seguimiento compartibles, configura `CLOUD_PUBLIC_API_URL=https://api.oneroute.pe` en el entorno de Compose. [Cloudflare Tunnel](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/) · [Elastic IP](https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/elastic-ip-addresses-eip.html)
