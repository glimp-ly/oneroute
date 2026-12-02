---
name: fullstack-feature-sync
description: >-
  Use this skill whenever implementing or modifying backend Go functionality or
  endpoints in OneRoute so the corresponding Android app consumption (models,
  network/repository, state/ViewModel, and Compose UI) is implemented in sync,
  unless the user explicitly asks for backend-only or frontend-only changes.
---

# Full-Stack Sync Workflow: Backend Go + Frontend Android (OneRoute)

Usa este flujo cada vez que implementes o modifiques una funcionalidad o endpoint en `backend/`, salvo que el usuario indique de forma explicita **"solo backend"** o **"solo frontend"**.

## 1. Regla de alcance por defecto (vertical slice)

- **Regla por defecto:** si implementas o cambias un endpoint, evento WebSocket o caso de uso en `backend/internal/modules/<modulo>/`, debes implementar en la **misma tarea** su consumo completo desde `android/` (modelos Kotlin, capa de red/repositorio, estado/ViewModel y pantalla/componente Compose).
- **Unicas excepciones:**
  1. El usuario pide explicitamente **"solo backend"** o **"solo frontend"**.
  2. El cambio vive unicamente en infraestructura interna de `backend/internal/shared/` (por ejemplo `db`, `config`, migraciones o helpers internos) sin crear ni alterar contratos HTTP/WS consumidos por `android/`.
- **Antes de avanzar:** confirma primero a cual de los 6 modulos pertenece la tarea si no esta claro en la solicitud o rama Git (`feat/<modulo>-...`).

---

## 2. Mapa de correspondencia Modulo Go <-> Frontend Android

| Modulo Go (`backend/internal/modules/`) | Feature y pantallas en `android/app/src/main/java/com/oneroute/` | Modelos / estado relacionados |
|---|---|---|
| `auth_identity` | `feature/auth/` (`SplashScreen`, `OnboardingScreen`, `LoginScreen`, `RegisterScreen`, `ForgotPasswordScreen`, `OtpNewPasswordScreen`), `feature/profile/` (`ProfileScreen`, `DocumentVerificationScreen`, `VehicleRegistrationScreen`) y contactos de emergencia (`feature/support/SafetyAndContactsScreens.kt`) | `data/model/AuthModels.kt`, `AppViewModel.kt`, `AppState.kt` |
| `routes_trips` | `feature/publish/` (`CreateTripScreen`, `MapPointPickerScreen`, `PublishPreviewScreen`, `PublishConfirmationScreen`) y `feature/trips/MyTripsScreen.kt` (vista conductor + `IncomingRequestsDialog`) | `data/model/TripModels.kt`, `AppViewModel.kt`, `AppState.kt` |
| `search_bookings` | `feature/home/` (`HomeScreen`, `SearchTripsScreen`, `TripDetailScreen`) y `feature/trips/MyTripsScreen.kt` (vista pasajero + hold 60 s + modificaciones) | `data/model/TripModels.kt`, `AppViewModel.kt`, `AppState.kt` |
| `active_trip_gps` | `feature/trips/` (`MeetingPointScreen`, `ActiveTripScreen`, `LiveNavigationScreen`, `TripHistoryScreen`, `TripSummaryScreen`, `CancelTripScreen`, `RateUserScreen`, `TripOperationsModals.kt`) | `data/model/TripModels.kt`, `AppViewModel.kt`, `AppState.kt` |
| `payments_wallets` | `feature/profile/WalletPaymentsScreen.kt` (3 billeteras: `Pasajero`, `Ganancias`, `Comisiones`; recargas, retiros, reintento/cambio a efectivo) | `AppViewModel.kt`, `AppState.kt` |
| `messaging_safety_support` | `feature/messaging/` (`MessagesInboxScreen`, `RideChatScreen`, `NotificationsScreen`), `feature/support/` (`HelpCenterScreen`, `FaqArticleDetailScreen`, `SupportTicketChatScreen`, `SafetyAndContactsScreens.kt`) y dialogos SOS | `data/model/MessagingModels.kt`, `data/model/SupportModels.kt`, `AppViewModel.kt` |

Consulta siempre [03_MODULOS_Y_DIVISION_EQUIPO.md](../../../contexto_OR/03_MODULOS_Y_DIVISION_EQUIPO.md) y [04_CONTRATO_API_Y_TIEMPO_REAL.md](../../../contexto_OR/04_CONTRATO_API_Y_TIEMPO_REAL.md) como fuente unica de verdad.

---

## 3. Checklist de implementacion sincronizada (Backend -> Android)

### Paso A: Backend Go (`backend/internal/modules/<modulo>/`)
1. Aplica [backend-module-endpoint](../backend-module-endpoint/SKILL.md) y [tdd-bdd-workflow](../tdd-bdd-workflow/SKILL.md):
   - Respeta las 4 capas (`routes.go`, `handler.go`, `service.go`, `repository.go` + `dto.go` en `snake_case`).
   - Responde con el envelope estandar de `shared/httpx` (`{success, data, meta, error}`) y los codigos de error de negocio de `04_CONTRATO_API_Y_TIEMPO_REAL.md`.
   - Agrega pruebas unitarias y de integracion contra Neon `dev` (transacciones con `ROLLBACK` o fixtures con `t.Cleanup`).

### Paso B: Contrato y capa de datos Android (`android/.../core/network/` y `android/.../data/remote/<modulo>/`)
1. **DTOs / Modelos sincronizados:** define DTOs Kotlin con `@SerializedName(...)` en `data/remote/<modulo>/` con los campos JSON `snake_case` exactos de `dto.go` (recuerda que el backend usa `DisallowUnknownFields(true)`).
2. **Consumo real REST / WebSocket usando la base compartida:**
   - Crea tu interfaz `<Modulo>Api` dentro de `data/remote/<modulo>/` e instanciala desde `AppViewModel` con `networkModule.createService<MiModuloApi>()`. No modifiques `core/network/` por modulo.
   - Envuelve las llamadas con `safeApiCall(networkModule.gson) { ... }` o `safeEmptyApiCall(networkModule.gson) { ... }` para parsear `{success, data, meta, error}` y mapear errores de negocio a `ApiResult<T>`.
   - `AuthInterceptor` y `TokenAuthenticator` adjuntan automaticamente `Authorization: Bearer <access_token>` y rotan sesion ante `401` usando `TokenStore`; para reintentos offline (GPS, chat, pagos, recargas, SOS, incidentes) envia `Idempotency-Key` / `client_event_id`.
   - Para tiempo real, suscribe y escucha eventos en `networkModule.webSocketClient` (`user:{id}`, `trip:{id}`, `reservation:{id}`).
   - Si el endpoint gestiona archivos con Neon S3 (`public-media` o `private-docs`), consume la URL prefirmada PUT devuelta por el backend (respetando `Content-Type` y tamano) y usa `public_url` o presigned GET TTL 1-5 min para descarga privada.

### Paso C: Estado y UI Jetpack Compose (`AppViewModel.kt`, `AppState.kt`, `feature/<modulo>/`)
1. Conecta los estados de carga (`SkeletonContentHost`), exito y error en `AppViewModel.kt` / `AppState.kt` (o ViewModel del feature).
2. Muestra mensajes claros en espanol ante errores de negocio del backend (`IDENTITY_NOT_VERIFIED`, `DRIVER_NOT_APPROVED`, `USER_RESTRICTED`, `ACTIVE_TRIP_LIMIT`, `COMMISSION_BALANCE_LOW`, `INSUFFICIENT_CAPACITY`, `HOLD_EXPIRED`, `MAX_ATTEMPTS_REACHED`, `MODIFICATION_LIMIT_REACHED`, `CALENDAR_DEADLINE_EXPIRED`).
3. Aplica [android-screen](../android-screen/SKILL.md) y [android/AGENTS.md](../../../android/AGENTS.md): usa `OneRouteTheme`, tokens de `Color.kt`, `Type.kt`, `core/components/`, moneda `S/` y `PEN`, iconografia `Icons.Rounded.*` y **cero emojis**.

### Paso D: Reglas anti-conflictos en paralelo
- No edites carpetas de otros modulos ni tablas ajenas.
- Si necesitas modificar archivos compartidos (`backend/cmd/api/main.go`, `Route.kt`, `AppNavHost.kt`, `AppState.kt`), realiza cambios minimos y compatibles con los 6 modulos.

---

## 4. Verificacion obligatoria en ambos extremos

Ejecuta siempre despues del ultimo cambio (ambos deben pasar antes de reportar como terminado):

```bash
# 1. Backend Go (compilacion + pruebas unitarias)
cd backend && make build && make test
# (si modificaste SQL, PostGIS, S3 o transacciones, tambien: make test-neon && make test-integration)

# 2. Frontend Android (pruebas JUnit + APK debug)
cd android && ./gradlew testDebugUnitTest assembleDebug --no-daemon
```
