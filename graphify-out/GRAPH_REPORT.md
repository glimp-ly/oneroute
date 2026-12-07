# Graph Report - oneroute  (2026-12-06)

## Corpus Check
- 290 files · ~286,038 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 25 file(s) not represented in the graph (top: .xml 12, (none) 5, .properties 3)

## Summary
- 4526 nodes · 17389 edges · 157 communities (115 shown, 42 thin omitted)
- Extraction: 94% EXTRACTED · 6% INFERRED · 0% AMBIGUOUS · INFERRED: 1055 edges (avg confidence: 0.82)
- Token cost: semantic token counts unavailable

## Graph Freshness
- Built from commit: `19efb7f`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Arranque del backend
- Pantallas de la aplicación
- Componentes y navegación Compose
- Transacciones y repositorios SQL
- Errores y reglas transaccionales
- Contratos entre módulos
- Servicios de mensajería
- Persistencia de viajes
- Pruebas de servicios Go
- Datos de seguimiento Android
- Sesiones y acceso Google
- Servicios de dominio Go
- Cliente Android de identidad
- Estado de la aplicación
- Geometría de rutas
- Seguimiento por WebSocket
- Configuración del servidor
- Contratos HTTP Android
- Cliente Android de rutas
- Servicios y pruebas Postgres
- Reservas y estado Android
- Contratos de mensajería Android
- Validación de identidad
- Respuestas y errores HTTP
- Pruebas de repositorios Android
- Autorización de rutas Go
- Pantallas de acceso
- Datos de chats y avisos
- Diseño funcional histórico
- Estado de pagos Android
- Navegación y menú Android
- Esquema principal Postgres
- Rutas y navegación
- Documentación técnica central
- Mapas y marcadores
- Red y sesión Android
- Cliente Android de pagos
- Publicación de rutas Android
- Controlador de reservas
- Pruebas de sesión Android
- Chat y navegación asistida
- Modelos Android de reservas
- Entorno de despliegue Rocky
- Controlador de identidad Android
- Servicios de billeteras Go
- Reglas del repositorio
- Servidor WebSocket
- Pruebas de mensajería
- Handlers de viaje activo
- Componentes de autenticación
- Pool y errores Postgres
- Subida segura de archivos
- Scheduler y pruebas
- Controlador de mensajería
- Tablas de usuarios
- Tablas de reservas
- Geocodificación y mapas públicos
- Pruebas de navegación
- Dependencias y salud HTTP
- Handlers de viajes
- Contrato REST de Google
- Contratos de reservas y pagos
- Google Credential Manager
- Indicadores de carga
- Servicios locales auxiliares
- Firma y sesión JWT
- Autenticador de tokens Android
- Búsqueda en Lakebase
- Verificación del token Google
- Tablas de viajes
- Handlers de pagos
- Infraestructura compartida Go
- Despliegue en AWS
- Tablas de billeteras
- Enlaces privados firmados
- Contrato REST de mensajería
- Tablas de reportes
- Almacenamiento simulado y URLs
- Sincronización Go Android
- Servicios de plataforma Neon
- Capacidad por tramo
- Cliente S3 de objetos
- División del sistema
- Contrato REST de seguimiento
- Emisión y entrega OTP
- Salas y concurrencia WebSocket
- Controlador Android de rutas
- Logotipos e iconos
- Pruebas de mapas Android
- Pruebas de pagos Android
- Pagos y reembolsos SQL
- Pruebas integradas de reservas
- Pasarela de pagos simulada
- Conexión Go con Neon
- Controlador Android de pagos
- Pruebas de viajes Android
- Envío OTP por SMTP
- Subidas firmadas y pruebas
- Handlers de identidad
- Contrato REST de rutas
- Guía de endpoints Go
- Almacenamiento ramificado Neon
- Acceso S3 desde Go
- Cómputo Lakebase Postgres
- Logs y SDK Neon
- Pruebas integradas de seguimiento
- Guía de pruebas OneRoute
- Actividad principal Android
- URLs públicas de objetos
- Secretos SOPS y age
- Consultas espaciales PostGIS
- Ramas de base Neon
- Transferencia de datos Postgres
- Ubicación del dispositivo
- Consulta de viajes disponibles
- Captura de respuestas HTTP
- Guía de pantallas Android
- Revisión de código
- Prueba instrumental Android
- Salud del almacenamiento
- Proveedores de identidad y OTP
- Reglas de pagos
- Tema visual OneRoute
- Flujo de pruebas TDD
- Verificación de entorno local
- Búsqueda con Drizzle
- Tipografía Android
- Componentes de búsqueda
- Componentes para publicar
- Sonda de salud Compose
- Pruebas de errores HTTP
- Pruebas de correo SMTP
- Migraciones y datos base
- Proyectos reclamables Neon
- Funciones y eventos Neon
- SOS y contactos
- Tablas de soporte
- Rotación de logs Docker
- Ejecución de migraciones
- Registro y conductores
- Wrapper de Gradle
- Flujo OSRM PostGIS
- Indicador de rol
- Respuesta de subida firmada
- Relaciones de MyTripsScreen
- Relaciones de go

## God Nodes (most connected - your core abstractions)
1. `AppState` - 181 edges
2. `MapPgError()` - 156 edges
3. `ApiResult` - 130 edges
4. `DBTX` - 101 edges
5. `ApiResponse` - 92 edges
6. `WriteError()` - 90 edges
7. `StatusPill()` - 88 edges
8. `safeApiCall()` - 87 edges
9. `AppNavigator` - 84 edges
10. `AppCard()` - 77 edges

## Surprising Connections (you probably didn't know these)
- `pgxpool with pooled DATABASE_URL` --references--> `NewPool()`  [INFERRED]
  .agents/skills/neon-postgres-go/SKILL.md → backend/internal/shared/db/db.go
- `AWS SDK Go S3 client configuration` --references--> `NewS3Storage()`  [INFERRED]
  .agents/skills/neon-storage-s3-go/SKILL.md → backend/internal/shared/storage/s3.go
- `Enlace privado de seguimiento` --semantically_similar_to--> `active_trip_gps`  [INFERRED] [semantically similar]
  graphify-out/converted/RutaCompartida_Documentacion_Avance_f37955a2.md → contexto_OR/03_MODULOS_Y_DIVISION_EQUIPO.md
- `Route.kt y AppNavHost` --references--> `AppNavHost()`  [EXTRACTED]
  .agents/skills/android-screen/SKILL.md → android/app/src/main/java/com/oneroute/core/navigation/AppNavHost.kt
- `AppState y reglas de negocio` --references--> `AppState`  [EXTRACTED]
  .agents/skills/android-screen/SKILL.md → android/app/src/main/java/com/oneroute/core/navigation/AppState.kt

## Import Cycles
- 2-file cycle: `backend/internal/shared/scheduler/scheduler_integration_test.go -> backend/internal/shared/scheduler/scheduler_test.go -> backend/internal/shared/scheduler/scheduler_integration_test.go`
- 2-file cycle: `backend/internal/shared/storage/neon_integration_test.go -> backend/internal/shared/storage/s3_test.go -> backend/internal/shared/storage/neon_integration_test.go`
- 2-file cycle: `backend/internal/shared/auth/auth_integration_test.go -> backend/internal/shared/auth/auth_test.go -> backend/internal/shared/auth/auth_integration_test.go`
- 2-file cycle: `backend/internal/shared/db/db_integration_test.go -> backend/internal/shared/db/db_test.go -> backend/internal/shared/db/db_integration_test.go`
- 2-file cycle: `backend/internal/shared/geo/geo_integration_test.go -> backend/internal/shared/geo/geo_test.go -> backend/internal/shared/geo/geo_integration_test.go`

## Hyperedges (group relationships)
- **Capas para un endpoint Go** — _agents_skills_backend_module_endpoint_skill_dto_con_campos_json, _agents_skills_backend_module_endpoint_skill_repositorio_pgx_con_bloqueo_e_idempotencia, _agents_skills_backend_module_endpoint_skill_servicio_transaccional_y_publicación_websocket, _agents_skills_backend_module_endpoint_skill_handler_y_envelope_http, _agents_skills_backend_module_endpoint_skill_router_chi_y_middlewares_de_autorización [EXTRACTED 1.00]
- **Flujo vertical entre API y Compose** — _agents_skills_fullstack_feature_sync_skill_contrato_de_dto_entre_go_y_kotlin, _agents_skills_fullstack_feature_sync_skill_retrofit__safeapicall_y_apiresult, _agents_skills_fullstack_feature_sync_skill_estados_y_errores_en_compose [EXTRACTED 1.00]

## Communities (157 total, 42 thin omitted)

### Community 0 - "Arranque del backend"
Cohesion: 0.05
Nodes (102): mockOutcomeCtxKey, failingRow, AuthStore, claimsCtxKey, googleChallengeResponse, refreshRequest, stubRow, itoa() (+94 more)

### Community 1 - "Pantallas de la aplicación"
Cohesion: 0.07
Nodes (10): MainTab, BUSCAR, INICIO, MIS_VIAJES, PERFIL, LimaCoordinates, parsedVehicles(), OnboardingSlide (+2 more)

### Community 2 - "Componentes y navegación Compose"
Cohesion: 0.04
Nodes (107): AppTopBar(), AppCard(), AvatarBadge(), CallButton(), DriverMiniCard(), IconBubble(), MapOverlayPill(), RatingLabel() (+99 more)

### Community 3 - "Transacciones y repositorios SQL"
Cohesion: 0.05
Nodes (63): ArrivalResponse, BoardResponse, calificacionParams, cancelacionParams, fakeRepo, gpsInsertParams, GpsPointDTO, NoShowResponse (+55 more)

### Community 4 - "Errores y reglas transaccionales"
Cohesion: 0.04
Nodes (68): CancelReservationRequest, CancelReservationResponse, EarlyFinishRequest, EarlyFinishResponse, ExtendWaitRequest, NoShowRequest, RateRequest, RateResponse (+60 more)

### Community 5 - "Contratos entre módulos"
Cohesion: 0.04
Nodes (22): fakeBooking, fakeNotification, fakeTrip, fakeWallet, validateStopCmd(), TestPortStubsExecuteContracts(), AcceptRequestCmd, AddStopCmd (+14 more)

### Community 6 - "Servicios de mensajería"
Cohesion: 0.04
Nodes (29): insertSOSDestinatariosTx(), IdentityPort, ReservationRoom(), AddTicketMessageReq, ChatMessageDTO, ChatSummaryDTO, CreateIncidentReq, CreateReportReq (+21 more)

### Community 7 - "Persistencia de viajes"
Cohesion: 0.04
Nodes (34): CompleteTripResponse, StartTripResponse, dniStatusResult, docStatus, driverStatusResult, withdrawalIDForClientEvent(), secondsUntil(), ClientMessage (+26 more)

### Community 8 - "Pruebas de servicios Go"
Cohesion: 0.03
Nodes (86): googleClaims, TestCancelReservationRequestValidate(), TestEarlyFinishRequestValidate(), TestExtendWaitRequestValidate(), TestGpsBatchRequestValidate(), TestGpsPointInputValidate(), TestRateRequestValidate(), reservaDePrueba() (+78 more)

### Community 9 - "Datos de seguimiento Android"
Cohesion: 0.06
Nodes (30): ApiResult, ArrivalResponseDto, BoardResponseDto, CancelReservationRequestDto, CancelReservationResponseDto, CompleteTripResponseDto, CreateTrackingLinkRequestDto, EarlyFinishPointDto (+22 more)

### Community 10 - "Sesiones y acceso Google"
Cohesion: 0.05
Nodes (36): fakeIdentity, consent, Device, googleAuthRequest, loginResponse, otpRequest, registration, Repository (+28 more)

### Community 11 - "Servicios de dominio Go"
Cohesion: 0.03
Nodes (39): CreateTrackingLinkRequest, Dependencies, Hub, PublicTrackingResponse, Service, TrackingLinkResponse, healthResponseEnvelope, walletSpy (+31 more)

### Community 12 - "Cliente Android de identidad"
Cohesion: 0.06
Nodes (42): ApiError, ApiErrorBody, ApiErrorMapper, ApiMeta, Failure, safeApiCall(), safeEmptyApiCall(), Success (+34 more)

### Community 13 - "Estado de la aplicación"
Cohesion: 0.03
Nodes (9): AppState, arrivalAfter(), RemoteGpsSnapshot, PendingWalletCredit, TripIncidentRecord, UserReportRecord, TripRole, DRIVER (+1 more)

### Community 14 - "Geometría de rutas"
Cohesion: 0.04
Nodes (40): GpsBatchRequest, GpsIngestResponse, GpsPointInput, PointInput, noopAuthDB, queryCall, stubDBTX, validarCoordenada() (+32 more)

### Community 15 - "Seguimiento por WebSocket"
Cohesion: 0.06
Nodes (9): RealtimeWebSocketClient, WebSocketListener, WsClientMessage, WsEventEnvelope, GpsWsPayload, RealtimeTrackingSocket, StatusWsPayload, TrackingController (+1 more)

### Community 16 - "Configuración del servidor"
Cohesion: 0.06
Nodes (53): apiEnvelope, doJSONRequest(), TestEndToEndNeonModulesConnected(), buildDependencies(), defaultRoomAuthorizer(), main(), NewRouter(), run() (+45 more)

### Community 17 - "Contratos HTTP Android"
Cohesion: 0.11
Nodes (5): ApiResponse, AuthApi, GoogleChallengeDto, IdResponseDto, TrackingApi

### Community 18 - "Cliente Android de rutas"
Cohesion: 0.10
Nodes (23): RoutesApi, AcceptRequestResponseDto, CancelTripRequestDto, CancelTripResponseDto, CreateRouteRequestDto, CreateRouteResponseDto, CreateTripRequestDto, CreateTripResponseDto (+15 more)

### Community 19 - "Servicios y pruebas Postgres"
Cohesion: 0.15
Nodes (46): estadoDelViaje(), TestAcceptRequestAvisaAlPasajero(), TestCancelTripReembolsaLoDigitalYAvisaATodos(), TestCancelTripRevierteSiFallaUnReembolso(), TestCancelTripSinModuloDePagosNoCancelaSinReembolsar(), TestCancelTripSinModuloDeReservasNoCancelaAMedias(), tresReservasCanceladas(), borrarConductorDePrueba() (+38 more)

### Community 20 - "Reservas y estado Android"
Cohesion: 0.10
Nodes (22): AppViewModel, BookingsApi, BookingRequestResultDto, CancelRequestResponseDto, ConfirmReservationResponseDto, CreateBookingRequestDto, ModifyPointRequestDto, ModifyReservationResponseDto (+14 more)

### Community 21 - "Contratos de mensajería Android"
Cohesion: 0.10
Nodes (20): MessagingApi, AddTicketMessageRequestDto, ChatMessageDto, ChatSummaryDto, CreateIncidentRequestDto, CreateReportRequestDto, CreateSosRequestDto, CreateTicketRequestDto (+12 more)

### Community 22 - "Validación de identidad"
Cohesion: 0.07
Nodes (26): contactFields, contactPatch, decision, document, driverDecision, driverRequest, googleLinkRequest, identityRequest (+18 more)

### Community 23 - "Respuestas y errores HTTP"
Cohesion: 0.20
Nodes (15): livenessHandler(), writeServiceUnavailable(), ParseSearchTripsQuery(), parseUUIDParam(), requireUserID(), ClaimsFromContext(), DecodeJSON(), WithDisallowUnknownFields() (+7 more)

### Community 25 - "Autorización de rutas Go"
Cohesion: 0.09
Nodes (20): soloAutenticado(), soloConductor(), readAction(), Claims, extractBearerToken(), Middleware, normalizeNonEmpty(), normalizeScopesWithTotal() (+12 more)

### Community 26 - "Pantallas de acceso"
Cohesion: 0.09
Nodes (3): SelectableRow(), ChannelOption(), RequirementRow()

### Community 27 - "Datos de chats y avisos"
Cohesion: 0.07
Nodes (23): ChatMessage, ChatMessageType, LOCATION_PIN, TEXT, TRIP_SUMMARY, VOICE_NOTE, Conversation, NotificationCategory (+15 more)

### Community 28 - "Diseño funcional histórico"
Cohesion: 0.05
Nodes (31): Asientos, Calificaciones, Cambios de reserva y finalización anticipada, Cancelaciones, espera y no-show, Cancelación del conductor, Cancelación del pasajero, Centro de soporte, Chat (+23 more)

### Community 29 - "Estado de pagos Android"
Cohesion: 0.06
Nodes (28): DocumentStatus, APPROVED, EXPIRING, VALID, VERIFIED, UserProfile, VehicleInfo, VerificationDocument (+20 more)

### Community 30 - "Navegación y menú Android"
Cohesion: 0.07
Nodes (5): AppMenuDrawerContent(), DrawerMenuItem(), DrawerSectionTitle(), BrandLogo(), AppBottomBar()

### Community 31 - "Esquema principal Postgres"
Cohesion: 0.08
Nodes (40): auditoria, categoria_incidente, categoria_notificacion, chat_reserva, codigo_verificacion, configuracion, documento_privado, fn_excede_dias_calendario() (+32 more)

### Community 32 - "Rutas y navegación"
Cohesion: 0.05
Nodes (34): ActiveTrip, CancelTrip, CreateTrip, DocumentVerification, EmergencyContacts, FaqArticleDetail, ForgotPassword, HelpCenter (+26 more)

### Community 33 - "Documentación técnica central"
Cohesion: 0.07
Nodes (38): Fuente unica de verdad (contexto_OR/), Límite de tres intentos por viaje, Reglas de negocio innegociables del dominio, Retención de reserva de 60 segundos, RutaCompartida / OneRoute — Contexto Técnico Maestro, Stack tecnológico definitivo, Índice de documentación, Arquitectura Backend Go, shared/ y Regla Anti-Conflictos (+30 more)

### Community 34 - "Mapas y marcadores"
Cohesion: 0.07
Nodes (7): FallbackStylizedMapCanvas(), configureOsmdroid(), createCircleMarkerDrawable(), hasSpread(), OneRouteMapView(), MapListener, OpenStreetMapTileSource

### Community 35 - "Red y sesión Android"
Cohesion: 0.09
Nodes (4): NetworkModule, InMemoryTokenStore, NetworkLayerTest, TestPingApi

### Community 36 - "Cliente Android de pagos"
Cohesion: 0.13
Nodes (15): PaymentsApi, PaymentResultDto, PromotionValidationDto, RechargeDto, RechargeRequestDto, RetainedCreditDto, RetryPaymentRequestDto, SwitchCashRequestDto (+7 more)

### Community 37 - "Publicación de rutas Android"
Cohesion: 0.11
Nodes (13): TripDraft, buildCreateRouteRequest(), buildCreateTripRequest(), departureDateTime(), departureIso(), estadoLegible(), parseSalida(), pickApprovedVehicle() (+5 more)

### Community 38 - "Controlador de reservas"
Cohesion: 0.10
Nodes (4): BookingsController, LimaPlaceCatalog, NamedPlace, BookingsRepositoryTest

### Community 39 - "Pruebas de sesión Android"
Cohesion: 0.11
Nodes (4): SharedPreferencesTokenStore, TokenPair, TokenStore, AuthRepositoryTest

### Community 40 - "Chat y navegación asistida"
Cohesion: 0.07
Nodes (3): DeviceLocationHelper, RideChatScreenPreview(), ImmediateCard()

### Community 41 - "Modelos Android de reservas"
Cohesion: 0.11
Nodes (23): AvailableTrip, Driver, HistoryStatus, AS_DRIVER, CANCELLED, COMPLETED, HistoryTrip, RideRequest (+15 more)

### Community 42 - "Entorno de despliegue Rocky"
Cohesion: 0.06
Nodes (33): environment, ALLOW_STAGING_MOCK_PROVIDERS, APP_BASE_URL, APP_ENV, APP_PORT, CLOUD_PUBLIC_API_URL, CORS_ALLOWED_ORIGINS, DATABASE_URL (+25 more)

### Community 44 - "Servicios de billeteras Go"
Cohesion: 0.09
Nodes (14): paymentFailed(), PromotionValidationDTO, Repository, RetainedCreditDTO, RetryPaymentRequest, Service, SwitchCashRequest, ValidatePromotionRequest (+6 more)

### Community 45 - "Reglas del repositorio"
Cohesion: 0.08
Nodes (27): Infraestructura Neon + Go (Reglas Innegociables), Localizacion (Peru), UI Android y flujo de desarrollo, OneRoute / RutaCompartida - Reglas Globales para Agentes, Regla cero emojis en todo el repositorio, Regla obligatoria antes de avanzar (Identificacion del modulo), Reglas anti-conflictos y propiedad de archivos, Skills modulares disponibles en .agents/skills/, Configuracion del subproyecto Android (+19 more)

### Community 46 - "Servidor WebSocket"
Cohesion: 0.11
Nodes (8): extractToken(), Hub, RoomAuthorizer, newClient(), writeHTTPError(), Client, ClientMessageHandler, TokenValidator

### Community 47 - "Pruebas de mensajería"
Cohesion: 0.12
Nodes (20): NewHandler(), newFakePresignedStorage(), newTestServiceWithFakeStore(), TestChatClosedReturns409Conflict(), TestCreateReportAcceptsCategoriaNombre(), TestEmptySlicesEncodeAsJSONArray(), TestHandleWSMessageRouting(), TestMarkNotificationsReadQueryValidation() (+12 more)

### Community 48 - "Handlers de viaje activo"
Cohesion: 0.23
Nodes (11): Handler, decodeBody(), mockPaymentHeader(), NewHandler(), parsePathID(), userFromRequest(), isProductionEnv(), mockPaymentOutcome() (+3 more)

### Community 50 - "Componentes de autenticación"
Cohesion: 0.16
Nodes (9): ButtonLabel(), DangerPillButton(), OutlinedPillButton(), PillButton(), GoogleAuthButton(), GoogleMarkIcon(), isValidAccountInput(), passwordStrength() (+1 more)

### Community 51 - "Pool y errores Postgres"
Cohesion: 0.10
Nodes (15): BuildPoolConfig(), testDatabaseURL(), TestMapPgErrorLivePostgresIntegration(), TestNewPoolAndTimezoneIntegration(), NewPool(), Ping(), TestBuildPoolConfig(), TestMapPgError() (+7 more)

### Community 53 - "Scheduler y pruebas"
Cohesion: 0.11
Nodes (17): fakeHub, setupIntegrationFixture(), testDatabaseURL(), TestDeactivateExpiredTrackingLinksOnceIntegration(), TestExpireRequestsAndHoldsOnceIntegration(), TestPublishDelayedRatingsOnceIntegration(), TestPurgeOldGPSPointsOnceIntegration(), TestReleaseScheduledCreditsOnceIntegration() (+9 more)

### Community 55 - "Tablas de usuarios"
Cohesion: 0.13
Nodes (21): apelacion_sancion, consentimiento_usuario, dispositivo, fn_validar_plazo_apelacion(), historial_no_show, idx_restriccion_preventiva_activa, idx_sancion_usuario, idx_usuario_estado (+13 more)

### Community 56 - "Tablas de reservas"
Cohesion: 0.10
Nodes (22): calificacion, fn_validar_calificacion(), idx_calificacion_evaluado, idx_reserva_descenso_real_gist, idx_reserva_destino_gist, idx_reserva_pasajero_estado, idx_reserva_recogida_gist, idx_reserva_viaje_estado (+14 more)

### Community 57 - "Geocodificación y mapas públicos"
Cohesion: 0.18
Nodes (8): GeocodedPlace, NominatimAddress, NominatimReverseResponse, NominatimSearchItem, OsrmGeometry, OsrmRouteItem, OsrmRouteResponse, PublicMapsClient

### Community 59 - "Dependencias y salud HTTP"
Cohesion: 0.12
Nodes (19): AppDependencies, appProviders, Dependencies, GoogleTokenVerifier, checkDatabaseHealth(), healthHandler(), TestPreviewRouteContraOSRMReal(), TestOSRMProvider_ComputeRoute() (+11 more)

### Community 60 - "Handlers de viajes"
Cohesion: 0.16
Nodes (12): contactID, atoiOrZero(), tripIDFromURL(), uuidFromURL(), TestAuthMiddlewareGuardsIntegration(), decodeEnvelope(), TestAuthorizationMiddlewares(), TestContextHelpers() (+4 more)

### Community 61 - "Contrato REST de Google"
Cohesion: 0.11
Nodes (20): auth_identity, GET /driver/status, GET /identity/verification, GET / PATCH /me, GET / POST / PATCH / DELETE /me/emergency-contacts, POST /admin/driver/{solicitud_id}/review, POST /admin/identity/{id}/review, POST /auth/google (+12 more)

### Community 62 - "Contratos de reservas y pagos"
Cohesion: 0.10
Nodes (21): DELETE /requests/{id}, Endpoints REST por módulo, GET /reservations/mine, GET /trips/{id}, GET /trips/search, GET /wallets, GET /wallets/{tipo}/movements, payments_wallets (+13 more)

### Community 63 - "Google Credential Manager"
Cohesion: 0.13
Nodes (6): Cancelled, Error, findActivity(), GoogleSignInHelper, GoogleSignInResult, Success

### Community 64 - "Indicadores de carga"
Cohesion: 0.21
Nodes (18): shimmerEffect(), SkeletonBlock(), SkeletonCard(), SkeletonCircle(), SkeletonContentHost(), SkeletonFor(), SkeletonFrame(), SkeletonLine() (+10 more)

### Community 65 - "Servicios locales auxiliares"
Cohesion: 0.10
Nodes (19): container_name, image, networks, ports, restart, networks, rutacompartida_net, command (+11 more)

### Community 66 - "Firma y sesión JWT"
Cohesion: 0.13
Nodes (12): NewHandler(), TestDriverWriteRoutesEnforceActiveRestrictions(), newServiceWithMock(), TestHandlerPreviewRouteRechazaJSONInvalido(), TestHandlerPreviewRouteRespondeEnvelope(), TestPreviewRouteDevuelvePolilineaYMetricas(), newTestManager(), TestAccessTokenSignAndParse() (+4 more)

### Community 67 - "Autenticador de tokens Android"
Cohesion: 0.22
Nodes (6): Autenticación compartida y reintentos offline, AuthInterceptor, isPublicCredentialPath(), RefreshTokenPayload, RefreshTokensBody, TokenAuthenticator

### Community 68 - "Búsqueda en Lakebase"
Cohesion: 0.12
Nodes (3): Full-Text Search with BM25 Ranking, Hybrid Search, Semantic Vector Search

### Community 69 - "Verificación del token Google"
Cohesion: 0.19
Nodes (8): GoogleIdentity, GoogleJWKSIDTokenVerifier, stubGoogleVerifier, audienceMatches(), NewGoogleJWKSIDTokenVerifier(), NewGoogleJWKSIDTokenVerifierWithURL(), parseCacheControlMaxAge(), parseRSAPublicKey()

### Community 70 - "Tablas de viajes"
Cohesion: 0.12
Nodes (17): enlace_seguimiento, idx_ruta_geometria_gist, idx_ruta_punto_ubicacion_gist, idx_viaje_conductor_estado, idx_viaje_parada_ubicacion_gist, idx_viaje_parada_viaje_fraccion, idx_viaje_ruta, idx_viaje_ruta_operativa_gist (+9 more)

### Community 71 - "Handlers de pagos"
Cohesion: 0.21
Nodes (9): decodeOptionalJSON(), NewHandler(), normalizeSimulatedOutcome(), parseIdempotencyHeader(), parseUUIDParam(), requireUserID(), effectiveSimulatedOutcome(), isProductionEnv() (+1 more)

### Community 72 - "Infraestructura compartida Go"
Cohesion: 0.12
Nodes (15): Créditos diferidos mediante WalletPort, Descarga privada con autorización y TTL, Especificación técnica de internal/shared/, Proyección sobre una ruta PostGIS, Rotación y revocación de refresh tokens, Scheduler con bloqueo SKIP LOCKED, shared/auth, shared/config (+7 more)

### Community 73 - "Despliegue en AWS"
Cohesion: 0.12
Nodes (17): Atributos y timeout del ALB, Balanceador y WebSocket, Cliente OAuth Web y huella Android, Cloudflare R2 para demo en Rocky, Cloudflare Tunnel, Conexión desde android/, Demo privada en Rocky Linux (EC2), Despliegue de OneRoute en AWS (+9 more)

### Community 74 - "Tablas de billeteras"
Cohesion: 0.18
Nodes (16): billetera, fn_proteger_movimiento_billetera(), fn_validar_recarga_billetera(), fn_validar_retiro_billetera(), idx_movimiento_billetera, idx_recarga_billetera_usuario, moneda, movimiento_billetera (+8 more)

### Community 75 - "Enlaces privados firmados"
Cohesion: 0.18
Nodes (10): Config, ProvidersConfig, formatAttachmentDisposition(), validateDownloadTTL(), AppConfig, DBConfig, JWTConfig, RoutingConfig (+2 more)

### Community 76 - "Contrato REST de mensajería"
Cohesion: 0.12
Nodes (16): GET /chats, GET /chats/{reserva_id}/messages, GET /notifications, GET / POST /support/tickets, GET / POST /support/tickets/{id}/messages, GET / PUT /notifications/preferences, GET /reports/received, messaging_safety_support (+8 more)

### Community 77 - "Tablas de reportes"
Cohesion: 0.17
Nodes (15): categoria_reporte, descargo, descargo_evidencia, fn_proteger_evidencia_reporte(), fn_proteger_reporte_original(), fn_validar_plazo_descargo(), idx_reporte_reportado, reporte (+7 more)

### Community 78 - "Almacenamiento simulado y URLs"
Cohesion: 0.17
Nodes (15): documento_conductor, fn_actualizar_updated_at(), fn_validar_viaje(), idx_documento_conductor_vehiculo, idx_vehiculo_conductor, perfil_conductor, solicitud_conductor, trg_billetera_updated (+7 more)

### Community 79 - "Sincronización Go Android"
Cohesion: 0.17
Nodes (6): MockStorage, generateSafeObjectKey(), buildPublicURL(), sanitizeKey(), MockObject, objectID

### Community 80 - "Servicios de plataforma Neon"
Cohesion: 0.14
Nodes (13): active_trip_gps y operaciones de viaje, auth_identity y autenticación Android, Carga y descarga S3 con URLs prefirmadas, Contrato de DTO entre Go y Kotlin, Estados y errores en Compose, Full-Stack Sync Workflow, messaging_safety_support y ayuda, payments_wallets y tres billeteras (+5 more)

### Community 81 - "Capacidad por tramo"
Cohesion: 0.14
Nodes (3): Neon Auth Guidance, Type-Safe Env Vars with parseEnv, Neon Platform Overview

### Community 82 - "Cliente S3 de objetos"
Cohesion: 0.15
Nodes (11): fn_validar_capacidad_reserva(), fn_validar_capacidad_segmento(), fn_validar_viaje_segmento(), idx_reserva_segmento_reserva, idx_viaje_segmento_destino_gist, idx_viaje_segmento_origen_gist, idx_viaje_segmento_viaje, reserva_segmento (+3 more)

### Community 84 - "Contrato REST de seguimiento"
Cohesion: 0.33
Nodes (14): División del equipo (6 personas en paralelo), BookingPort, IdentityPort, NotificationPort, shared/contracts (puertos entre los 6 módulos), TripPort, WalletPort, active_trip_gps (+6 more)

### Community 85 - "Emisión y entrega OTP"
Cohesion: 0.14
Nodes (14): active_trip_gps, DELETE /tracking-links/{id}, GET /tracking/{token}, POST /reservations/{id}/arrived, POST /reservations/{id}/board, POST /reservations/{id}/cancel, POST /reservations/{id}/early-finish, POST /reservations/{id}/extend-wait (+6 more)

### Community 86 - "Salas y concurrencia WebSocket"
Cohesion: 0.22
Nodes (6): recordOTP, replaceOTP(), buildOTPEmailBody(), OTPMessage, sanitizeHeaderValue(), MailpitConsoleOTPProvider

### Community 87 - "Controlador Android de rutas"
Cohesion: 0.41
Nodes (13): NewHub(), TripRoom(), UserRoom(), TestClientMessageDispatchGPSAndChat(), TestConcurrentPublishersSubscribersAndCleanShutdown(), testLogger(), TestMockPushProviderDeliversNotificationOverWS(), TestRoomSubscriptionAuthAndTripBroadcast() (+5 more)

### Community 89 - "Pruebas de mapas Android"
Cohesion: 0.17
Nodes (12): Logotipo de OneRoute alta resolución, Logotipo de OneRoute baja resolución, Icono OneRoute redondeado hdpi, Icono OneRoute circular hdpi, Icono OneRoute redondeado mdpi, Icono OneRoute circular mdpi, Icono OneRoute redondeado xhdpi, Icono OneRoute circular xhdpi (+4 more)

### Community 92 - "Pruebas integradas de reservas"
Cohesion: 0.20
Nodes (12): comision_viaje, idx_comision_viaje_conductor, idx_pago_estado, idx_pago_reserva, metodo_pago, pago, pago_intento, reembolso (+4 more)

### Community 93 - "Pasarela de pagos simulada"
Cohesion: 0.21
Nodes (10): NewHandler(), createBookingFixtures(), openDevPool(), TestSearchBookingsIntegrationDisjointHoldExpiredAndPorts(), TestSearchBookingsIntegrationLifecycleAndConcurrency(), NewRepository(), TestRegisterRoutesEnforcesAuthOnProtectedEndpoints(), TestRegisterRoutesMountsAllModule3Endpoints() (+2 more)

### Community 94 - "Conexión Go con Neon"
Cohesion: 0.24
Nodes (6): ChargeRequest, ChargeResult, MockPaymentGateway, RefundResult, WithdrawalRequest, WithdrawalResult

### Community 98 - "Subidas firmadas y pruebas"
Cohesion: 0.22
Nodes (5): smtpOTPProvider, isSMTPAddress(), newSMTPOTPProvider(), serveSMTPTestPeer(), TestSMTPOTPRequiresTLSBeforeAuthenticating()

### Community 99 - "Handlers de identidad"
Cohesion: 0.27
Nodes (6): applicationResult, BucketTarget, PresignedUploadRequest, PresignedUploadResult, validateUploadRequest(), fakePresignedStorage

### Community 100 - "Contrato REST de rutas"
Cohesion: 0.36
Nodes (4): Handler, decode(), jsonAction(), respond()

### Community 101 - "Guía de endpoints Go"
Cohesion: 0.18
Nodes (11): GET /routes/mine, GET /trips/{id}/requests, GET /trips/mine/driver, PATCH /trips/{id}/accepting, POST /requests/{id}/accept, POST /requests/{id}/reject, POST /routes, POST /routes/preview (+3 more)

### Community 102 - "Almacenamiento ramificado Neon"
Cohesion: 0.20
Nodes (9): Arquitectura de cuatro capas Go, Backend Module Endpoint Workflow, DTO con campos JSON, Handler y envelope HTTP, Propiedad de tablas por módulo, Pruebas de endpoints en Go, Repositorio pgx con bloqueo e idempotencia, Router chi y middlewares de autorización (+1 more)

### Community 107 - "Guía de pruebas OneRoute"
Cohesion: 0.36
Nodes (8): integrationRepo(), requireSeed(), rollbackTx(), TestIntegrationCalificacionCiega(), TestIntegrationEnlaceSeguimiento(), TestIntegrationIdempotenciaLoteGPS(), TestIntegrationNoShowAntesDelVencimiento(), NewRepository()

### Community 108 - "Actividad principal Android"
Cohesion: 0.22
Nodes (8): Build and Run Tests Guide, Concurrencia de la última plaza, Conversión de pago digital a efectivo, Hold de sesenta segundos y cancelación en cascada, Idempotencia de eventos offline, Inmutabilidad de reportes y plazo de descargo, Límite de tres intentos, Pruebas de estado Android con JUnit

### Community 110 - "Secretos SOPS y age"
Cohesion: 0.22
Nodes (4): spyDownloadStorage, PresignedStorage, buildObjectPublicURL(), TestBuildObjectPublicURL()

### Community 111 - "Consultas espaciales PostGIS"
Cohesion: 0.22
Nodes (9): Alcance y principio de seguridad, Configuración inicial y cifrado (Líder técnico), Flujo diario del equipo (en memoria, sin .env en disco), Generación de llaves por integrante (una sola vez), Gestión de secretos en equipo (SOPS + age), Instalación de herramientas (age y sops), Reglas anti-filtración (equipo y agentes de IA), Salida de un integrante y rotación obligatoria (+1 more)

### Community 112 - "Ramas de base Neon"
Cohesion: 0.25
Nodes (7): EXPLAIN en Neon dev, GEOGRAPHY SRID 4326, Orden longitud latitud, PostGIS Spatial Query Guide, ST_Length y distancia de subtramo, ST_LineLocatePoint y fracciones de ruta, Validación de capacidad y restricciones SQL

### Community 116 - "Consulta de viajes disponibles"
Cohesion: 0.25
Nodes (7): build, ports, restart, context, name, services, api

### Community 117 - "Captura de respuestas HTTP"
Cohesion: 0.46
Nodes (3): scanTripSearchRows(), SearchTripsQuery, tripSearchRow

### Community 119 - "Revisión de código"
Cohesion: 0.29
Nodes (6): Android Compose Screen Workflow, AppState y reglas de negocio, AppTopBar y AppMenuDrawerContent, Compilación y JUnit de Android, Localización peruana, Scaffold y componentes Compose compartidos

### Community 120 - "Prueba instrumental Android"
Cohesion: 0.29
Nodes (7): Auditoría de localización peruana, Auditoría de límites por módulo, Auditoría de sincronización Backend y Android, Pre-Commit and PR Code Quality Review, Revisión de secretos SOPS, Revisión de seguridad y robustez Go, Verificación de builds y pruebas

### Community 122 - "Proveedores de identidad y OTP"
Cohesion: 0.33
Nodes (3): storageHealthSpy, checkStorageHealth(), StorageProvider

### Community 123 - "Reglas de pagos"
Cohesion: 0.29
Nodes (7): Credenciales SMTP de Amazon SES, IdentityProvider (IDENTITY_PROVIDER=mock), OTPProvider (OTP_PROVIDER=mailpit_console), Restricciones del sandbox, SMTP con STARTTLS y Amazon SES, Verificación de identidad con proveedor KYC, Verificación DNI y Envío de OTP Mock

### Community 124 - "Tema visual OneRoute"
Cohesion: 0.38
Nodes (4): Billeteras y comisión, Métodos y momento del cobro, Pagos, saldos y comisiones, Saldo del pasajero y promociones

### Community 126 - "Verificación de entorno local"
Cohesion: 0.33
Nodes (6): Escenarios BDD Dado Cuando Entonces, Implementación TDD Verde, Pruebas Go table-driven y JUnit4, Refactor y verificación de regresiones, Reglas de negocio y casos límite, TDD + BDD Development Workflow

### Community 127 - "Búsqueda con Drizzle"
Cohesion: 0.33
Nodes (6): Build y pruebas Go en Neon dev, Docker auxiliar con Mailpit y OSRM, Inspección de extensiones y esquema con SOPS, Verificación de APK y pruebas Android, Verificación de PostGIS y buckets en Neon dev, Verify Development Environment

### Community 131 - "Sonda de salud Compose"
Cohesion: 0.33
Nodes (3): BreakdownRow(), PublishErrorBanner(), SeatBox()

### Community 132 - "Pruebas de errores HTTP"
Cohesion: 0.33
Nodes (6): healthcheck, interval, retries, start_period, test, timeout

### Community 133 - "Pruebas de correo SMTP"
Cohesion: 0.33
Nodes (3): WithMaxBytes(), TestDecodeJSON(), DecodeOption

### Community 135 - "Proyectos reclamables Neon"
Cohesion: 0.33
Nodes (6): Ejecución de migraciones versionadas, Esquema inicial, seeds y migraciones (goose), Esquema y catálogos base de Neon, Goose con conexión directa validada, Goose v3.29.0, Verificación rápida de conectividad contra Neon (dev)

### Community 138 - "Tablas de soporte"
Cohesion: 0.40
Nodes (5): alerta_sos, alerta_sos_destinatario, contacto_emergencia, idx_alerta_sos_ubicacion_gist, uq_contacto_emergencia_principal

### Community 139 - "Rotación de logs Docker"
Cohesion: 0.50
Nodes (5): idx_ticket_usuario, ticket_adjunto, ticket_mensaje, ticket_soporte, trg_ticket_updated

### Community 140 - "Ejecución de migraciones"
Cohesion: 0.40
Nodes (5): logging, driver, options, max-file, max-size

### Community 141 - "Registro y conductores"
Cohesion: 0.50
Nodes (4): fail(), GOOSE_DBSTRING, GOOSE_DRIVER, migrate.sh script

### Community 142 - "Wrapper de Gradle"
Cohesion: 0.40
Nodes (3): Habilitación del conductor, Registro y verificación, Usuarios, identidad y conductores

### Community 143 - "Flujo OSRM PostGIS"
Cohesion: 0.40
Nodes (4): creation_rules, key_groups, path_regex, age

### Community 145 - "Indicador de rol"
Cohesion: 0.50
Nodes (4): Flujo técnico OSRM + PostGIS, ¿Por qué OSRM?, Proyección de geometría OSRM mediante PostGIS, Ruteo y Polilíneas: OSRM + PostGIS (Elegido para MVP)

## Knowledge Gaps
- **270 isolated node(s):** `INICIO`, `BUSCAR`, `MIS_VIAJES`, `PERFIL`, `HOME` (+265 more)
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 847 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **42 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Backend Module Endpoint Workflow` connect `Almacenamiento ramificado Neon` to `Servicios de plataforma Neon`, `Revisión de código`?**
  _High betweenness centrality (0.328) - this node is a cross-community bridge._
- **What connects `INICIO`, `BUSCAR`, `MIS_VIAJES` to the rest of the system?**
  _270 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `Arranque del backend` be split into smaller, more focused modules?**
  _Cohesion score 0.05307791322783372 - nodes in this community are weakly interconnected._
- **Why does `Full-Stack Sync Workflow` connect `Servicios de plataforma Neon` to `Verificación de entorno local`, `Autenticador de tokens Android`, `Almacenamiento ramificado Neon`, `Revisión de código`?**
  _High betweenness centrality (0.237) - this node is a cross-community bridge._
- **Should `Pantallas de la aplicación` be split into smaller, more focused modules?**
  _Cohesion score 0.06679586563307494 - nodes in this community are weakly interconnected._
- **Why does `WithTx()` connect `Errores y reglas transaccionales` to `Arranque del backend`, `Transacciones y repositorios SQL`, `Almacenamiento ramificado Neon`, `Sesiones y acceso Google`, `Servicios de dominio Go`, `Configuración del servidor`, `Servicios y pruebas Postgres`, `Validación de identidad`, `Prueba instrumental Android`, `Pasarela de pagos simulada`?**
  _High betweenness centrality (0.226) - this node is a cross-community bridge._
- **Should `Componentes y navegación Compose` be split into smaller, more focused modules?**
  _Cohesion score 0.04167393199651264 - nodes in this community are weakly interconnected._
## Alcance y verificación

- Revisión local de OneRoute: `19efb7f`.
- Graphify excluyó `backend/.env.dev.enc`. La fuente Word se extrajo en texto convertido.
- El entorno de colaboración no expuso el recuento de tokens de los subagentes. Los ceros son valores técnicos de la herramienta y el costo semántico no se pudo medir.
- Diagnóstico bruto de aristas: 3502 con un extremo sin nodo, 0 sin un extremo definido, 99 autorreferencias y 1189 combinadas en la representación no dirigida.
- El repositorio comparte el informe, el HTML y el JSON. La caché y la copia de texto convertida de `backend/RutaCompartida_Documentacion_Avance.docx` se conservan localmente.
