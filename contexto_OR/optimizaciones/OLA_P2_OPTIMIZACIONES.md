# Ola P2 de Optimizaciones - One Route

- **Commit:** `786566f` (`786566f0d3f4fb48b10f7cee924bdf666a93720e`)
- **Mensaje:** `perf: apply P2 optimization wave across backend, android, and dashboard`
- **Rama:** `develop`
- **Fecha del commit:** `2026-12-08 08:54:13 -0500`
- **Alcance:** 29 archivos modificados (`1800` inserciones, `137` eliminaciones) distribuidos en cliente Android (`android/`), modulos y paquetes compartidos del backend Go (`backend/`), migracion SQL de indices (`backend/migrations/`) y proxy/servidor estatico del panel administrativo (`dashboard/`).
- **Impacto general:**
  - En **Android**, consolida pools de conexiones HTTP y serializacion JSON, acota el crecimiento de caches geoespaciales, garantiza ejecucion en hilo principal y limpieza integral al expirar la sesion, y dota al cliente WebSocket de keepalive y reconexion resiliente con re-suscripcion automatica de salas.
  - En **Backend Go + PostgreSQL 18**, elimina subconsultas correlacionadas y lecturas sin limite en `messaging_safety_support` (M6), agrega los 5 indices faltantes para rutas calientes, convierte `GET /wallets` en lectura pura cuando las 3 billeteras ya existen, aisla clientes WebSocket lentos con expulsion asincrona, evita estampidas y tormentas de refresco contra Google JWKS mediante `singleflight` + cooldown, y suprime el doble `Unmarshal`/`Marshal` de GeoJSON en `routes_trips`.
  - En **Almacenamiento S3/R2 y Dashboard Nginx**, habilita cache inmutable de 1 ano para medios publicos en R2 (`max-age=31536000, immutable`), marca los documentos privados como `private, no-store`, e incorpora cabeceras de seguridad HTTP y cache diferenciada por tipo de recurso en Nginx.

---

## Indice de Optimizaciones (Ola P2)

| ID | Optimizacion | Capa / Modulo | Archivos principales en `786566f` | Pruebas asociadas |
|---|---|---|---|---|
| **P2-1** | Unificacion OkHttp/Gson, Caches LRU acotados, Session Expiry en Main-Thread y WebSocket Resiliente | Android (`core/network`, `core/maps`, `core/navigation`, `AppViewModel`, `tracking`, `messaging`) | `SharedHttpRuntime.kt`, `NetworkModule.kt`, `PresignedFileUploader.kt`, `PublicMapsClient.kt`, `TrackingController.kt`, `MessagingController.kt`, `AppViewModel.kt`, `AppNavHost.kt`, `RealtimeWebSocketClient.kt` | `BoundedLruCacheTest.kt`, `RealtimeWebSocketClientTest.kt`, `TrackingControllerTest.kt` |
| **P2-2** | Limites SQL y `LEFT JOIN LATERAL` en M6, `GET /wallets` Read-Only y Migracion de Indices | Backend Go (`messaging_safety_support`, `payments_wallets`) + PostgreSQL 18 | `20261208000001_p2_performance_indexes.sql`, `messaging_safety_support/repository.go`, `payments_wallets/service.go` | `repository_p2_test.go`, `payments_wallets/service_test.go` |
| **P2-3** | Hub Slow-Client Eviction, Google JWKS `singleflight` + Cooldown 30s y GeoJSON `json.RawMessage` | Backend Go (`shared/realtime`, `auth_identity`, `routes_trips`) | `realtime/hub.go`, `auth_identity/google.go`, `routes_trips/dto.go`, `routes_trips/service.go` | `hub_test.go`, `google_jwks_test.go`, `routes_trips/service_test.go` |
| **P2-4** | `Cache-Control` Inmutable/Privado en S3/R2 y Security Headers + Cache Estaticos en Nginx | Backend Go (`shared/storage`) + Dashboard (`dashboard/`) | `storage/s3.go`, `dashboard/security-headers.inc`, `dashboard/nginx.conf`, `dashboard/Dockerfile` | `s3_test.go` (`TestS3Storage_UploadCacheControl`, `TestS3Storage_GeneratePresignedUploadURL`) |

---

## P2-1: Android Unificacion OkHttp/Gson, Caches LRU, Main-Thread Expiry y WebSocket Resiliente

### Problema que existia

1. **Multiples runtimes HTTP y Gson independientes:** `NetworkModule` (tres clientes: `refreshClient`, `okHttpClient`, y reutilizacion directa de `okHttpClient` para WS), `PresignedFileUploader` (`uploadClient`), `PublicMapsClient` (`defaultHttpClient()`), y `TrackingController` creaban instancias separadas de `OkHttpClient` (con sus propios `ConnectionPool` y `Dispatcher` con hilos daemon) y multiples instancias de `Gson`.
2. **Caches en memoria sin limite en mapas:** `PublicMapsClient` usaba tres `ConcurrentHashMap` sin cota (`routeCache`, `reverseCache`, `searchCache`) que podian crecer indefinidamente durante sesiones largas.
3. **Expiracion de sesion fuera del hilo principal y limpieza parcial:** El callback `onSessionExpired` en `AppViewModel` se ejecutaba desde el hilo del interceptor/OkHttp sin garantizar despacho en `Main`, y ni `onSessionExpired` ni `AppNavHost` limpiaban el estado de `trackingController` y `messagingController`.
4. **Fugas potenciales de `Activity` Context en corrutinas de subida:** `MessagingController` capturaba directamente el parametro `context: Context?` dentro de `scope.launch` al registrar descargos, incidentes, reportes y adjuntos de tickets.
5. **WebSocket sin heartbeat ni reconexion automatica:** `NetworkModule` reutilizaba `okHttpClient` (con `readTimeout = 15s`) para WebSocket, y `RealtimeWebSocketClient` no guardaba suscripciones de salas ni reintentaba conectar tras cierres inesperados (`onClosed` distinto de `1000` o `onFailure`).

### Como se manifestaba

- Mayor consumo de memoria nativa, hilos de `Dispatcher` y handshakes TLS redundantes al subir archivos a R2 o consultar OSRM/Nominatim.
- Retencion ilimitada de rutas y geocodificaciones en RAM dentro de `PublicMapsClient`.
- Riesgo de excepciones de threading en estado Compose al mutar navegacion o estado desde hilos de red cuando expiraba el token JWT, ademas de restos de suscripciones `trip:<id>`, `linkIdsByTrip` o `supportTickets` entre cambios de cuenta.
- Cortes silenciosos de tiempo real por NAT/proxy al no enviar pings periodicos ni re-suscribir salas despues de micro-cortes moviles.

### Como se soluciono

- Se introdujo `SharedHttpRuntime` con `sharedGson`, `sharedConnectionPool = ConnectionPool(5, 5, TimeUnit.MINUTES)`, `sharedDispatcher = Dispatcher()` y `baseOkHttpClient`, derivando todos los clientes especializados (`NetworkModule`, `PresignedFileUploader`, `PublicMapsClient`) con `.newBuilder()`.
- En `NetworkModule`, se creo `wsClient` a partir de `okHttpClient.newBuilder()` con `.pingInterval(25, TimeUnit.SECONDS)` y `.readTimeout(0, TimeUnit.SECONDS)`.
- En `PublicMapsClient`, se reemplazo `ConcurrentHashMap` por `BoundedLruCache<K, V>` sincronizado sobre `LinkedHashMap(..., accessOrder = true)` con capacidades `48` (`routeCache`), `64` (`reverseCache`) y `64` (`searchCache`).
- En `TrackingController`, se inyecto `gson = SharedHttpRuntime.sharedGson` y se agrego `resetSession()` para desuscribir `trip:<id>` y limpiar `subscribedTrips` y `linkIdsByTrip`.
- En `MessagingController`, se agrego `resetSession()` para limpiar `supportTickets`, `activeTicketMessages`, `receivedReportEvidenceUrls` y `busy = false`, y se capturo `context?.applicationContext` antes de lanzar las corrutinas de subida.
- En `AppViewModel`, `onSessionExpired` ahora ejecuta en `viewModelScope.launch(Dispatchers.Main.immediate)` llamando a `paymentsController.resetSession()`, `trackingController.resetSession()`, `messagingController.resetSession()` y `authController.handleSessionExpired`. En `AppNavHost`, cuando el usuario deja de estar autenticado, tambien se invocan `trackingController?.resetSession()` y `messagingController?.resetSession()`.
- En `RealtimeWebSocketClient`, se registro el conjunto sincronizado `subscribedRooms`, manejo de `onOpen` (reseteo de `reconnectAttempt` y re-suscripcion automatica), `onClosing` (respuesta con codigo valido), `onClosed`/`onFailure` (reconexion con backoff exponencial `2s, 4s, 8s, 16s, 30s...` hasta `MAX_RECONNECT_ATTEMPTS = 8` sobre un `ScheduledExecutorService` daemon) y limpieza explicita en `disconnect()`.

### Antes y Despues (archivos y lineas exactas del commit `786566f`)

#### 1. `android/app/src/main/java/com/oneroute/core/network/SharedHttpRuntime.kt` (nuevo archivo, `@@ -0,0 +1,24 @@`)

**Despues:**
```kotlin
package com.oneroute.core.network

import com.google.gson.Gson
import com.google.gson.GsonBuilder
import okhttp3.ConnectionPool
import okhttp3.Dispatcher
import okhttp3.OkHttpClient
import java.util.concurrent.TimeUnit

/**
 * Shared OkHttp runtime (connection pool + dispatcher) and Gson instance across app modules.
 * Clients with distinct interceptors or timeouts derive from baseOkHttpClient.newBuilder().
 */
object SharedHttpRuntime {
    val sharedGson: Gson = GsonBuilder().create()

    private val sharedConnectionPool = ConnectionPool(5, 5, TimeUnit.MINUTES)
    private val sharedDispatcher = Dispatcher()

    val baseOkHttpClient: OkHttpClient = OkHttpClient.Builder()
        .connectionPool(sharedConnectionPool)
        .dispatcher(sharedDispatcher)
        .build()
}
```

#### 2. `android/app/src/main/java/com/oneroute/core/network/NetworkModule.kt` (`@@ -21,15 +20,15 @@`, `@@ -46,6 +45,11 @@`, `@@ -54,7 +58,7 @@`)

**Antes:**
```kotlin
    val gson: Gson = GsonBuilder().create()

    private val refreshClient: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(15, TimeUnit.SECONDS)
        .writeTimeout(15, TimeUnit.SECONDS)
        .build()

    val okHttpClient: OkHttpClient = OkHttpClient.Builder().apply {
```
```kotlin
    val webSocketClient: RealtimeWebSocketClient = RealtimeWebSocketClient(
        wsUrl = wsUrl,
        okHttpClient = okHttpClient,
        gson = gson
    )
```

**Despues:**
```kotlin
    val gson: Gson = SharedHttpRuntime.sharedGson

    private val refreshClient: OkHttpClient = SharedHttpRuntime.baseOkHttpClient.newBuilder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(15, TimeUnit.SECONDS)
        .writeTimeout(15, TimeUnit.SECONDS)
        .build()

    val okHttpClient: OkHttpClient = SharedHttpRuntime.baseOkHttpClient.newBuilder().apply {
```
```kotlin
    private val wsClient: OkHttpClient = okHttpClient.newBuilder()
        .pingInterval(25, TimeUnit.SECONDS)
        .readTimeout(0, TimeUnit.SECONDS)
        .build()

    val retrofit: Retrofit = Retrofit.Builder()
        .baseUrl(normalizedBaseUrl)
        .client(okHttpClient)
        .addConverterFactory(GsonConverterFactory.create(gson))
        .build()

    val webSocketClient: RealtimeWebSocketClient = RealtimeWebSocketClient(
        wsUrl = wsUrl,
        okHttpClient = wsClient,
        gson = gson
    )
```

#### 3. `android/app/src/main/java/com/oneroute/core/network/PresignedFileUploader.kt` (`@@ -50,7 +50,7 @@`)

**Antes:**
```kotlin
    // Dedicated client WITHOUT AuthInterceptor so OneRoute Bearer JWT is never sent to R2/S3.
    private val uploadClient: OkHttpClient = OkHttpClient.Builder()
```

**Despues:**
```kotlin
    // Dedicated client WITHOUT AuthInterceptor so OneRoute Bearer JWT is never sent to R2/S3.
    private val uploadClient: OkHttpClient = SharedHttpRuntime.baseOkHttpClient.newBuilder()
```

#### 4. `android/app/src/main/java/com/oneroute/core/maps/PublicMapsClient.kt` (`@@ -113,18 +113,46 @@`, `@@ -299,7 +327,7 @@`)

**Antes:**
```kotlin
class PublicMapsClient(
    private val client: OkHttpClient = defaultHttpClient(),
    osrmBaseUrl: String = "https://router.project-osrm.org",
    nominatimBaseUrl: String = "https://nominatim.openstreetmap.org",
    private val gson: Gson = Gson()
) {
    private val osrmBase = osrmBaseUrl.trimEnd('/')
    private val nominatimBase = nominatimBaseUrl.trimEnd('/')

    private val routeCache = ConcurrentHashMap<String, RoutePreviewResult>()
    private val reverseCache = ConcurrentHashMap<String, GeocodedPlace>()
    private val searchCache = ConcurrentHashMap<String, GeocodedPlace>()
```
```kotlin
        private fun defaultHttpClient(): OkHttpClient = OkHttpClient.Builder()
```

**Despues:**
```kotlin
class BoundedLruCache<K, V>(private val maxEntries: Int) {
    init {
        require(maxEntries > 0) { "maxEntries must be positive" }
    }

    private val map = object : LinkedHashMap<K, V>(16, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<K, V>?): Boolean {
            return size > maxEntries
        }
    }

    @Synchronized
    operator fun get(key: K): V? = map[key]

    @Synchronized
    operator fun set(key: K, value: V) {
        map[key] = value
    }

    @Synchronized
    fun size(): Int = map.size

    @Synchronized
    fun clear() {
        map.clear()
    }
}

class PublicMapsClient(
    private val client: OkHttpClient = defaultHttpClient(),
    osrmBaseUrl: String = "https://router.project-osrm.org",
    nominatimBaseUrl: String = "https://nominatim.openstreetmap.org",
    private val gson: Gson = SharedHttpRuntime.sharedGson
) {
    private val osrmBase = osrmBaseUrl.trimEnd('/')
    private val nominatimBase = nominatimBaseUrl.trimEnd('/')

    private val routeCache = BoundedLruCache<String, RoutePreviewResult>(48)
    private val reverseCache = BoundedLruCache<String, GeocodedPlace>(64)
    private val searchCache = BoundedLruCache<String, GeocodedPlace>(64)
```
```kotlin
        private fun defaultHttpClient(): OkHttpClient = SharedHttpRuntime.baseOkHttpClient.newBuilder()
```

#### 5. `android/app/src/main/java/com/oneroute/data/remote/tracking/TrackingController.kt` (`@@ -53,9 +54,9 @@`, `@@ -115,6 +116,14 @@`)

**Antes:**
```kotlin
class TrackingController(
    private val state: AppState,
    private val repository: TrackingRepositoryContract,
    private val webSocketClient: TrackingSocket,
    private val scope: CoroutineScope
) {
    private val gson = Gson()
    private val linkIdsByTrip = mutableMapOf<String, String>()
    private val subscribedTrips = mutableSetOf<String>()
```

**Despues:**
```kotlin
class TrackingController(
    private val state: AppState,
    private val repository: TrackingRepositoryContract,
    private val webSocketClient: TrackingSocket,
    private val scope: CoroutineScope,
    private val gson: Gson = SharedHttpRuntime.sharedGson
) {
    private val linkIdsByTrip = mutableMapOf<String, String>()
    private val subscribedTrips = mutableSetOf<String>()
```
```kotlin
    fun resetSession() {
        subscribedTrips.toList().forEach { tripId ->
            runCatching { webSocketClient.unsubscribe("trip:$tripId") }
        }
        subscribedTrips.clear()
        linkIdsByTrip.clear()
    }
```

#### 6. `android/app/src/main/java/com/oneroute/data/remote/messaging/MessagingController.kt` (`@@ -32,6 +32,13 @@`, `@@ -155,6 +162,7 @@`, `@@ -163,7 +171,7 @@`, `@@ -257,6 +265,7 @@`, `@@ -265,7 +274,7 @@`, `@@ -327,6 +336,7 @@`, `@@ -335,7 +345,7 @@`, `@@ -484,9 +494,10 @@`)

**Antes (fragmentos representativos):**
```kotlin
            try {
                val objectKey = uploadOptionalEvidence(context, evidenceUri, "descargo").getOrElse { err ->
```
```kotlin
            try {
                val objectKey = uploadOptionalEvidence(context, evidenceUri, "incidente").getOrElse { err ->
```
```kotlin
            try {
                val objectKey = uploadOptionalEvidence(context, evidenceUri, "reporte").getOrElse { err ->
```
```kotlin
        scope.launch {
            busy = true
            val objectKey = uploadOptionalEvidence(context, attachmentUri, "ticket").getOrElse { err ->
```

**Despues:**
```kotlin
    fun resetSession() {
        supportTickets = emptyList()
        activeTicketMessages = emptyList()
        receivedReportEvidenceUrls = emptyMap()
        busy = false
    }
```
```kotlin
        val appContext = context?.applicationContext
        scope.launch {
            ...
                val objectKey = uploadOptionalEvidence(appContext, evidenceUri, "descargo").getOrElse { err ->
```
*(El mismo patron `val appContext = context?.applicationContext` antes de `scope.launch` se aplico en `incidente`, `reporte` y `ticket`.)*

#### 7. `android/app/src/main/java/com/oneroute/AppViewModel.kt` (`@@ -37,10 +39,14 @@`, `@@ -105,7 +111,8 @@`) y `AppNavHost.kt` (`@@ -88,6 +88,8 @@`)

**Antes (`AppViewModel.kt`):**
```kotlin
    val networkModule: NetworkModule = NetworkModule(
        tokenStore = tokenStore,
        onSessionExpired = {
            paymentsController.resetSession()
            authController.handleSessionExpired {
                if (navigator.current != Route.Login) {
                    navigator.resetTo(Route.Login)
                }
            }
        }
    )
```
```kotlin
    val trackingController = TrackingController(
        state = state,
        repository = trackingRepository,
        webSocketClient = RealtimeTrackingSocket(networkModule.webSocketClient),
        scope = viewModelScope
    )
```

**Despues (`AppViewModel.kt`):**
```kotlin
    val networkModule: NetworkModule = NetworkModule(
        tokenStore = tokenStore,
        onSessionExpired = {
            viewModelScope.launch(Dispatchers.Main.immediate) {
                paymentsController.resetSession()
                trackingController.resetSession()
                messagingController.resetSession()
                authController.handleSessionExpired {
                    if (navigator.current != Route.Login) {
                        navigator.resetTo(Route.Login)
                    }
                }
            }
        }
    )
```
```kotlin
    val trackingController = TrackingController(
        state = state,
        repository = trackingRepository,
        webSocketClient = RealtimeTrackingSocket(networkModule.webSocketClient),
        scope = viewModelScope,
        gson = networkModule.gson
    )
```

**Antes y Despues (`AppNavHost.kt`):**
```kotlin
// Antes:
        } else {
            paymentsController?.resetSession()
        }

// Despues:
        } else {
            paymentsController?.resetSession()
            trackingController?.resetSession()
            messagingController?.resetSession()
        }
```

#### 8. `android/app/src/main/java/com/oneroute/core/network/RealtimeWebSocketClient.kt` (`@@ -50,10 +56,38 @@`, `@@ -63,6 +97,17 @@`, `@@ -74,31 +119,112 @@`)

**Antes:**
```kotlin
    @Synchronized
    fun connect(accessToken: String) {
        if (accessToken.isBlank()) return
        disconnect()
        val encoded = URLEncoder.encode(accessToken, "UTF-8")
...
                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    if (socket === webSocket) socket = null
                }

                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    if (socket === webSocket) socket = null
                }
            }
        )
    }

    fun subscribe(room: String): Boolean =
        send(WsClientMessage(type = "subscribe", room = room))

    fun unsubscribe(room: String): Boolean =
        send(WsClientMessage(type = "unsubscribe", room = room))

    fun send(message: WsClientMessage): Boolean {
        val active = socket ?: return false
        return active.send(gson.toJson(message))
    }

    @Synchronized
    fun disconnect() {
        socket?.close(1000, "client_disconnect")
        socket = null
    }
```

**Despues:**
```kotlin
    @Volatile
    private var activeToken: String? = null

    @Volatile
    private var manualDisconnect: Boolean = false

    @Volatile
    private var reconnectAttempt: Int = 0

    private val subscribedRooms: MutableSet<String> =
        Collections.synchronizedSet(LinkedHashSet<String>())

    private val reconnectExecutor: ScheduledExecutorService =
        Executors.newSingleThreadScheduledExecutor { runnable ->
            Thread(runnable, "oneroute-ws-reconnect").apply { isDaemon = true }
        }

    private var reconnectFuture: ScheduledFuture<*>? = null

    @Synchronized
    fun connect(accessToken: String) {
        if (accessToken.isBlank()) return
        cancelReconnectLocked()
        socket?.close(1000, "client_reconnect")
        socket = null
        manualDisconnect = false
        reconnectAttempt = 0
        activeToken = accessToken
        openSocketLocked(accessToken)
    }
```
```kotlin
                override fun onOpen(webSocket: WebSocket, response: Response) {
                    val roomsSnapshot = synchronized(this@RealtimeWebSocketClient) {
                        if (socket !== webSocket || manualDisconnect) return
                        reconnectAttempt = 0
                        synchronized(subscribedRooms) { subscribedRooms.toList() }
                    }
                    roomsSnapshot.forEach { room ->
                        sendOnSocket(webSocket, WsClientMessage(type = "subscribe", room = room))
                    }
                }
...
                override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                    val replyCode = if (
                        code in 1000..4999 &&
                        code != 1004 &&
                        code != 1005 &&
                        code != 1006 &&
                        code != 1015
                    ) {
                        code
                    } else {
                        1000
                    }
                    webSocket.close(replyCode, reason)
                }

                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    synchronized(this@RealtimeWebSocketClient) {
                        if (socket !== webSocket) return
                        socket = null
                        if (!manualDisconnect && code != 1000) {
                            scheduleReconnectLocked()
                        }
                    }
                }

                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    synchronized(this@RealtimeWebSocketClient) {
                        if (socket !== webSocket) return
                        socket = null
                        if (!manualDisconnect) {
                            scheduleReconnectLocked()
                        }
                    }
                }
```
```kotlin
    private fun scheduleReconnectLocked() {
        val token = activeToken?.takeIf { it.isNotBlank() } ?: return
        if (reconnectAttempt >= MAX_RECONNECT_ATTEMPTS) return
        val delaySeconds = backoffDelaySeconds(reconnectAttempt)
        reconnectAttempt += 1
        cancelReconnectLocked()
        reconnectFuture = reconnectExecutor.schedule(
            {
                synchronized(this@RealtimeWebSocketClient) {
                    if (manualDisconnect || socket != null) return@schedule
                    val currentToken = activeToken?.takeIf { it.isNotBlank() } ?: return@schedule
                    if (currentToken == token || activeToken != null) {
                        openSocketLocked(currentToken)
                    }
                }
            },
            delaySeconds,
            TimeUnit.SECONDS
        )
    }

    fun subscribe(room: String): Boolean {
        if (room.isBlank()) return false
        subscribedRooms.add(room)
        return send(WsClientMessage(type = "subscribe", room = room))
    }

    fun unsubscribe(room: String): Boolean {
        if (room.isBlank()) return false
        subscribedRooms.remove(room)
        return send(WsClientMessage(type = "unsubscribe", room = room))
    }

    @Synchronized
    fun disconnect() {
        manualDisconnect = true
        activeToken = null
        subscribedRooms.clear()
        cancelReconnectLocked()
        socket?.close(1000, "client_disconnect")
        socket = null
    }

    internal companion object {
        const val MAX_RECONNECT_ATTEMPTS = 8

        fun backoffDelaySeconds(attempt: Int): Long = when (attempt) {
            0 -> 2L
            1 -> 4L
            2 -> 8L
            3 -> 16L
            else -> 30L
        }
    }
```

### Por que mejora la eficiencia y el rendimiento

- Compartir `ConnectionPool` y `Dispatcher` evita duplicar hilos y sockets TCP/TLS entre Retrofit, refresh, mapas y subidas presignadas, reduciendo latencia en solicitudes subsecuentes y consumo de memoria.
- Reutilizar `SharedHttpRuntime.sharedGson` evita construir multiples grafos de adaptadores de reflexion Gson.
- `BoundedLruCache` fija un techo estricto de memoria (`48`/`64`/`64` entradas) manteniendo O(1) en hits.
- Despachar `onSessionExpired` con `Dispatchers.Main.immediate` y limpiar `TrackingController` y `MessagingController` previene fugas de estado/suscripciones y errores de concurrencia en UI.
- Usar `applicationContext` al lanzar subidas evita retener referencias a `Activity` si el usuario navega antes de que termine el upload.
- El ping WebSocket cada `25s` con `readTimeout(0)` y el backoff exponencial (`2s` a `30s`, max `8` intentos) mantienen viva la sesion de tiempo real sin saturar el servidor con tormentas de reconexion y recuperan salas transparentemente.

---

## P2-2: Backend Limites SQL en M6, `GET /wallets` Read-Only y Migracion de Indices

### Problema que existia

1. **Subconsultas correlacionadas dobles y consultas sin limite en `messaging_safety_support` (M6):**
   - `GetUserChats` ejecutaba dos subconsultas correlacionadas separadas sobre `mensaje_chat` por cada fila de `chat_reserva` (una para `contenido` y otra para `enviado_at`) y carecia de `LIMIT`.
   - `GetReceivedReports`, `GetUserTickets` y `GetTicketMessages` no tenian clausula `LIMIT`, permitiendo lecturas potencialmente enormes en historiales extensos.
   - `GetChatMessages` aceptaba `limit` y `offset` sin acotar ni sanear techo superior.
2. **Indices faltantes en tablas de M6:** No existian indices compuestos orientados a las clausulas `WHERE`/`ORDER BY` mas frecuentes de chats, reportes, tickets y adjuntos.
3. **Escritura innecesaria en `GET /wallets`:** `payments_wallets.Service.GetWallets` invocaba incondicionalmente `s.port.EnsureUserWallets(ctx, nil, userID)` antes de consultar las billeteras, ejecutando escrituras/transacciones en cada `GET` de solo lectura incluso cuando el usuario ya poseia sus 3 billeteras.

### Como se manifestaba

- Mayor uso de CPU y latencia en PostgreSQL 18 (Neon) al listar chats de usuarios activos por doble escaneo por fila en `mensaje_chat`, y escaneos secuenciales/sorts sobre `reporte_evidencia`, `ticket_soporte`, `ticket_mensaje` y `ticket_adjunto`.
- Contencion de locks y escrituras WAL innecesarias en Neon en cada carga de pantalla de billeteras (`GET /api/v1/wallets`).

### Como se soluciono

- Se agrego la migracion versionada `backend/migrations/20261208000001_p2_performance_indexes.sql` con 5 indices (`idx_mensaje_chat_chat_enviado`, `idx_reporte_evidencia_reporte_created`, `idx_ticket_soporte_usuario_updated`, `idx_ticket_mensaje_ticket_created`, `idx_ticket_adjunto_mensaje_id`) y su correspondiente bloque `-- +goose Down`.
- En `messaging_safety_support/repository.go`:
  - `Repository` incorporo `queryDB db.DBTX` + helper `runner()` para desacoplar consultas de `*pgxpool.Pool` y permitir pruebas unitarias exactas sobre el SQL emitido.
  - `GetUserChats` reemplazo las dos subconsultas correlacionadas por un unico `LEFT JOIN LATERAL (...) lm ON TRUE` y agrego `LIMIT 50`.
  - `GetChatMessages` normaliza `limit` (por defecto `50` si `<= 0`, techo `100` si `> 100`) y `offset` (`>= 0`).
  - `GetReceivedReports` y `GetUserTickets` incorporan `LIMIT 100`, y `GetTicketMessages` incorpora `LIMIT 200`.
- En `payments_wallets/service.go`, se introdujeron las interfaces internas `walletStore` y `walletPort` y se modifico `GetWallets` para consultar primero `s.repo.GetWallets(ctx, userID)`; solo si `len(wallets) < 3 && s.port != nil` ejecuta `EnsureUserWallets` y vuelve a consultar `GetWallets`.

### Antes y Despues (archivos y lineas exactas del commit `786566f`)

#### 1. `backend/migrations/20261208000001_p2_performance_indexes.sql` (nuevo archivo, `@@ -0,0 +1,27 @@`)

**Despues:**
```sql
-- +goose Up
-- Hot-path indexes and missing foreign-key indexes for messaging_safety_support (M6).
-- Note: reporte(reportado_id, created_at DESC) already exists as idx_reporte_reportado in db_oneroute.sql,
-- and investigacion(responsable_id, estado) WHERE estado IN ('abierta', 'en_proceso')
-- already exists as idx_investigacion_responsable_estado.

CREATE INDEX IF NOT EXISTS idx_mensaje_chat_chat_enviado
ON mensaje_chat (chat_id, enviado_at DESC);

CREATE INDEX IF NOT EXISTS idx_reporte_evidencia_reporte_created
ON reporte_evidencia (reporte_id, created_at ASC);

CREATE INDEX IF NOT EXISTS idx_ticket_soporte_usuario_updated
ON ticket_soporte (usuario_id, updated_at DESC);

CREATE INDEX IF NOT EXISTS idx_ticket_mensaje_ticket_created
ON ticket_mensaje (ticket_id, created_at ASC);

CREATE INDEX IF NOT EXISTS idx_ticket_adjunto_mensaje_id
ON ticket_adjunto (mensaje_id);

-- +goose Down
DROP INDEX IF EXISTS idx_ticket_adjunto_mensaje_id;
DROP INDEX IF EXISTS idx_ticket_mensaje_ticket_created;
DROP INDEX IF EXISTS idx_ticket_soporte_usuario_updated;
DROP INDEX IF EXISTS idx_reporte_evidencia_reporte_created;
DROP INDEX IF EXISTS idx_mensaje_chat_chat_enviado;
```

#### 2. `backend/internal/modules/messaging_safety_support/repository.go` (`@@ -318,15 +329,23 @@`, `@@ -347,9 +366,18 @@`, `@@ -892,8 +920,9 @@`, `@@ -1056,8 +1085,9 @@`, `@@ -1169,8 +1199,9 @@`)

**Antes (`GetUserChats`):**
```go
	query := `
		SELECT c.id, c.reserva_id, c.activo, c.created_at, c.cerrado_at,
		       (SELECT m.contenido FROM mensaje_chat m WHERE m.chat_id = c.id ORDER BY m.enviado_at DESC LIMIT 1) as ultimo_mensaje,
		       (SELECT m.enviado_at FROM mensaje_chat m WHERE m.chat_id = c.id ORDER BY m.enviado_at DESC LIMIT 1) as ultimo_enviado_at
		FROM chat_reserva c
		JOIN reserva r ON r.id = c.reserva_id
		JOIN viaje v ON v.id = r.viaje_id
		WHERE r.pasajero_id = $1 OR v.conductor_id = $1
		ORDER BY c.created_at DESC
	`
	rows, err := r.pool.Query(ctx, query, userID)
```

**Despues (`GetUserChats`):**
```go
	query := `
		SELECT c.id, c.reserva_id, c.activo, c.created_at, c.cerrado_at,
		       lm.contenido as ultimo_mensaje,
		       lm.enviado_at as ultimo_enviado_at
		FROM chat_reserva c
		JOIN reserva r ON r.id = c.reserva_id
		JOIN viaje v ON v.id = r.viaje_id
		LEFT JOIN LATERAL (
			SELECT m.contenido, m.enviado_at
			FROM mensaje_chat m
			WHERE m.chat_id = c.id
			ORDER BY m.enviado_at DESC
			LIMIT 1
		) lm ON TRUE
		WHERE r.pasajero_id = $1 OR v.conductor_id = $1
		ORDER BY c.created_at DESC
		LIMIT 50
	`
	rows, err := r.runner().Query(ctx, query, userID)
```

**Antes y Despues (`GetChatMessages`):**
```go
// Antes:
func (r *Repository) GetChatMessages(ctx context.Context, reservaID, userID uuid.UUID, limit, offset int) ([]ChatMessageDTO, error) {
	var chatID uuid.UUID

// Despues:
func (r *Repository) GetChatMessages(ctx context.Context, reservaID, userID uuid.UUID, limit, offset int) ([]ChatMessageDTO, error) {
	if limit <= 0 {
		limit = 50
	} else if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}

	var chatID uuid.UUID
```

**Limites agregados en `GetReceivedReports`, `GetUserTickets` y `GetTicketMessages`:**
```go
// GetReceivedReports (@@ -892,8 +920,9 @@):
		FROM reporte
		WHERE reportado_id = $1
		ORDER BY created_at DESC
		LIMIT 100

// GetUserTickets (@@ -1056,8 +1085,9 @@):
		FROM ticket_soporte
		WHERE usuario_id = $1
		ORDER BY updated_at DESC
		LIMIT 100

// GetTicketMessages (@@ -1169,8 +1199,9 @@):
		FROM ticket_mensaje tm
		WHERE tm.ticket_id = $1 AND ($2::boolean OR tm.interno = FALSE)
		ORDER BY tm.created_at ASC
		LIMIT 200
```

#### 3. `backend/internal/modules/payments_wallets/service.go` (`@@ -58,16 +87,23 @@`, `@@ -189,9 +225,13 @@`)

**Antes:**
```go
// GetWallets returns the user's three wallets and the 24h retained credits.
func (s *Service) GetWallets(ctx context.Context, userID uuid.UUID) (*WalletOverviewDTO, error) {
	if s.port != nil {
		if err := s.port.EnsureUserWallets(ctx, nil, userID); err != nil {
			return nil, err
		}
	}

	wallets, err := s.repo.GetWallets(ctx, userID)
	if err != nil {
		return nil, err
	}
	credits, err := s.repo.GetRetainedCredits(ctx, userID)
```

**Despues:**
```go
// GetWallets returns the user's three wallets and the 24h retained credits.
func (s *Service) GetWallets(ctx context.Context, userID uuid.UUID) (*WalletOverviewDTO, error) {
	if s.repo == nil {
		return nil, httpx.Internal(errors.New("payments_wallets: repository no configurado"))
	}

	wallets, err := s.repo.GetWallets(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(wallets) < 3 && s.port != nil {
		if err := s.port.EnsureUserWallets(ctx, nil, userID); err != nil {
			return nil, err
		}
		wallets, err = s.repo.GetWallets(ctx, userID)
		if err != nil {
			return nil, err
		}
	}
	credits, err := s.repo.GetRetainedCredits(ctx, userID)
```

### Por que mejora la eficiencia y el rendimiento

- `LEFT JOIN LATERAL` con `idx_mensaje_chat_chat_enviado (chat_id, enviado_at DESC)` resuelve el ultimo mensaje de cada chat en una unica busqueda por indice (`Index Only Scan` / `Limit 1`), en lugar de dos subconsultas por fila.
- Los limites explicitos (`50`, `100`, `200`) y el clamp de paginacion (`50`/`100`) acotan memoria, ancho de banda de egress hacia clientes y tiempo de respuesta aun en cuentas con gran historial.
- Los indices compuestos evitan operaciones de `Sort` en disco/RAM al alinear el orden del indice (`ASC`/`DESC`) con el `ORDER BY` de las consultas reales.
- Evitar `EnsureUserWallets` cuando `len(wallets) == 3` convierte el path comun de `GET /wallets` en consultas estrictamente de solo lectura, eliminando `INSERT ... ON CONFLICT` o transacciones repetidas en Neon.

---

## P2-3: Backend Hub Slow-Client Eviction, Google JWKS Singleflight+Cooldown y `json.RawMessage`

### Problema que existia

1. **Clientes WebSocket lentos sin expulsion en `realtime.Hub`:** Si un cliente dejaba de leer su socket y llenaba el canal `client.send`, `Publish` descartaba mensajes indefinidamente manteniendo la conexion, goroutines y mapa de suscripciones activos.
2. **Estampida de refrescos y ausencia de cooldown en Google JWKS (`auth_identity/google.go`):** Con cache vacia o expirada, `N` logins concurrentes ejecutaban `N` llamadas HTTP simultaneas a `https://www.googleapis.com/oauth2/v3/certs`. Ademas, tokens con un `kid` desconocido disparaban refrescos HTTP repetidos sin pausa.
3. **Doble deserializacion/serializacion de GeoJSON en `routes_trips`:** `PreviewRouteResponse.GeoJSON` y `CreateRouteResponse.GeoJSON` eran de tipo `any`, obligando a `Service.CreateRoute` y `Service.PreviewRoute` a ejecutar `json.Unmarshal(route.GeoJSON, &geoJSON)` hacia `map[string]any`/`any` unicamente para que el encoder HTTP lo volviera a serializar a JSON.

### Como se manifestaba

- Acumulacion de conexiones WebSocket zombis o clientes bloqueados con perdida continua de tramas en salas de tracking/chat.
- Picos de latencia y riesgo de throttling por parte de Google OAuth2 JWKS durante rafagas de inicio de sesion o trafico con tokens invalidos/rotados.
- Asignaciones innecesarias de memoria en heap y trabajo extra del garbage collector de Go al parsear polilineas GeoJSON largas en `CreateRoute` y `PreviewRoute`.

### Como se soluciono

- **`backend/internal/shared/realtime/hub.go`:**
  - Se agrego `defaultMaxDroppedMessages = 16`, la opcion `HubOptions.MaxDroppedMessages`, el contador atomico `Client.droppedMsgs atomic.Int32` (que se reinicia a `0` en `trySend` cuando un envio tiene exito) y la expulsion asincrona (`go h.unregisterClient(client)`) cuando `dropped == h.maxDroppedMessages`.
- **`backend/internal/modules/auth_identity/google.go`:**
  - Se agrego `sf singleflight.Group`, `lastRefreshAt time.Time`, `refreshCooldown time.Duration` (por defecto `defaultGoogleRefreshCooldown = 30 * time.Second`) y `nowFn func() time.Time` (con `now()`, `setRefreshCooldown`, `setNowFn` para determinismo en pruebas).
  - `refreshKeys` valida `ctx.Err()`, coalesca peticiones bajo `v.sf.Do("jwks", ...)` y, si la cache aun es valida (`len(v.keys) > 0 && !now.After(v.expiresAt)`) y se encuentra dentro del cooldown (`now.Sub(v.lastRefreshAt) < v.refreshCooldown`), retorna sin emitir una peticion HTTP.
- **`backend/internal/modules/routes_trips/dto.go` y `service.go`:**
  - Se cambio el campo `GeoJSON` de `any` a `json.RawMessage` en `PreviewRouteResponse` y `CreateRouteResponse`.
  - Se reemplazo `json.Unmarshal(route.GeoJSON, &geoJSON)` por el helper `cloneValidGeoJSON(raw []byte)`, que valida la sintaxis JSON con `json.Valid(raw)` y devuelve `json.RawMessage(bytes.Clone(raw))`.

### Antes y Despues (archivos y lineas exactas del commit `786566f`)

#### 1. `backend/internal/shared/realtime/hub.go` (`@@ -24,6 +25,7 @@`, `@@ -89,9 +92,10 @@`, `@@ -126,6 +130,7 @@`, `@@ -572,6 +583,18 @@`)

**Antes:**
```go
	defaultMaxInboundMsgsPerWindow = 20
	defaultInboundRateWindow       = 10 * time.Second
	defaultMaxInboundViolations    = 3
)
```
```go
	send   chan []byte
	sendMu sync.RWMutex
	closed bool
```
```go
	select {
	case c.send <- data:
		return true
	default:
		return false
	}
```
```go
	for _, client := range targets {
		if !client.trySend(data) {
			h.logger.Warn("websocket client send buffer full, dropping message",
```

**Despues:**
```go
	defaultMaxInboundMsgsPerWindow = 20
	defaultInboundRateWindow       = 10 * time.Second
	defaultMaxInboundViolations    = 3
	defaultMaxDroppedMessages      = 16
)
```
```go
	send        chan []byte
	sendMu      sync.RWMutex
	closed      bool
	droppedMsgs atomic.Int32
```
```go
	select {
	case c.send <- data:
		c.droppedMsgs.Store(0)
		return true
	default:
		return false
	}
```
```go
	for _, client := range targets {
		if !client.trySend(data) {
			dropped := client.droppedMsgs.Add(1)
			if dropped >= h.maxDroppedMessages {
				if dropped == h.maxDroppedMessages {
					h.logger.Warn("evicting slow websocket client",
						slog.String("user_id", client.userID.String()),
						slog.String("room", room),
						slog.Int("dropped_messages", int(dropped)),
					)
					go h.unregisterClient(client)
				}
				continue
			}
			h.logger.Warn("websocket client send buffer full, dropping message",
```

#### 2. `backend/internal/modules/auth_identity/google.go` (`@@ -22,12 +22,14 @@`, `@@ -54,9 +56,13 @@`, `@@ -171,9 +201,10 @@`, `@@ -195,69 +226,86 @@`)

**Antes:**
```go
const (
	defaultGoogleJWKSURL  = "https://www.googleapis.com/oauth2/v3/certs"
	defaultGoogleCacheTTL = time.Hour
	maxGoogleJWKSBytes    = 1 << 20
)
```
```go
	mu        sync.RWMutex
	keys      map[string]*rsa.PublicKey
	expiresAt time.Time
```
```go
func (v *GoogleJWKSIDTokenVerifier) refreshKeys(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.jwksURL, nil)
	if err != nil {
		return err
	}
	resp, err := v.httpClient.Do(req)
...
```

**Despues:**
```go
const (
	defaultGoogleJWKSURL        = "https://www.googleapis.com/oauth2/v3/certs"
	defaultGoogleCacheTTL       = time.Hour
	defaultGoogleRefreshCooldown = 30 * time.Second
	maxGoogleJWKSBytes          = 1 << 20
)
```
```go
	sf              singleflight.Group
	mu              sync.RWMutex
	keys            map[string]*rsa.PublicKey
	expiresAt       time.Time
	lastRefreshAt   time.Time
	refreshCooldown time.Duration
	nowFn           func() time.Time
```
```go
func (v *GoogleJWKSIDTokenVerifier) refreshKeys(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err, _ := v.sf.Do("jwks", func() (any, error) {
		now := v.now()
		v.mu.RLock()
		cacheValid := len(v.keys) > 0 && !now.After(v.expiresAt)
		withinCooldown := !v.lastRefreshAt.IsZero() && v.refreshCooldown > 0 && now.Sub(v.lastRefreshAt) < v.refreshCooldown
		v.mu.RUnlock()
		if cacheValid && withinCooldown {
			return nil, nil
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.jwksURL, nil)
        ...
		fetchedAt := v.now()
		v.mu.Lock()
		v.keys = parsed
		v.expiresAt = fetchedAt.Add(ttl)
		v.lastRefreshAt = fetchedAt
		v.mu.Unlock()
		return nil, nil
	})
	return err
}
```

#### 3. `backend/internal/modules/routes_trips/dto.go` (`@@ -109,9 +110,9 @@`, `@@ -186,7 +187,7 @@`) y `service.go` (`@@ -115,6 +116,10 @@`, `@@ -163,11 +168,6 @@`, `@@ -744,10 +744,11 @@`, `@@ -758,6 +759,13 @@`)

**Antes (`dto.go`):**
```go
type PreviewRouteResponse struct {
	GeoJSON     any     `json:"geojson"`
	DistanciaKm float64 `json:"distancia_km"`
	DuracionMin int     `json:"duracion_min"`
}
...
type CreateRouteResponse struct {
...
	GeoJSON       any                  `json:"geojson"`
	CreatedAt     string               `json:"created_at"`
}
```

**Despues (`dto.go`):**
```go
type PreviewRouteResponse struct {
	GeoJSON     json.RawMessage `json:"geojson"`
	DistanciaKm float64         `json:"distancia_km"`
	DuracionMin int             `json:"duracion_min"`
}
...
type CreateRouteResponse struct {
...
	GeoJSON       json.RawMessage      `json:"geojson"`
	CreatedAt     string               `json:"created_at"`
}
```

**Antes (`service.go`):**
```go
// En CreateRoute:
	var geoJSON any
	if err := json.Unmarshal(route.GeoJSON, &geoJSON); err != nil {
		return nil, httpx.Internal(err)
	}

// En PreviewRoute:
	var geoJSON any
	if len(route.GeoJSON) > 0 {
		if err := json.Unmarshal(route.GeoJSON, &geoJSON); err != nil {
			return nil, httpx.Internal(err)
		}
	}
```

**Despues (`service.go`):**
```go
// En CreateRoute:
	if len(route.GeoJSON) == 0 {
		return nil, httpx.Internal(errors.New("routes_trips: el proveedor de ruteo no devolvio geometria"))
	}
	geoJSON, err := cloneValidGeoJSON(route.GeoJSON)
	if err != nil {
		return nil, err
	}

// En PreviewRoute:
	var geoJSON json.RawMessage
	if len(route.GeoJSON) > 0 {
		geoJSON, err = cloneValidGeoJSON(route.GeoJSON)
		if err != nil {
			return nil, err
		}
	}

func cloneValidGeoJSON(raw []byte) (json.RawMessage, error) {
	if !json.Valid(raw) {
		return nil, httpx.Internal(errors.New("routes_trips: geometria geojson invalida"))
	}
	return json.RawMessage(bytes.Clone(raw)), nil
}
```

### Por que mejora la eficiencia y el rendimiento

- La expulsion asincrona tras `16` descartes consecutivos protege la latencia de `Hub.Publish` (sin bloquear bajo mutex mientras se cierra el cliente lento) y libera recursos de clientes desconectados sin cierre limpio.
- `singleflight` reduce de `N` a `1` las peticiones salientes hacia Google JWKS bajo concurrencia, mientras el cooldown de `30s` mitiga abusos con `kid` inexistentes.
- `json.Valid` + `bytes.Clone` + `json.RawMessage` valida el GeoJSON con costo O(n) lineal sin construir mapas/slices intermedios de reflexion y aisla la memoria respecto al buffer del proveedor de ruteo.

---

## P2-4: R2 Cache-Control Inmutable y Nginx Security Headers + Cache Estaticos

### Problema que existia

1. **Objetos S3/R2 sin directiva `Cache-Control` explicita:** Ni las URLs prefirmadas de subida (`GeneratePresignedUploadURL`) ni las subidas directas del backend (`putObject`) enviaban `Cache-Control`, dejando los objetos publicos (con clave UUID inmutable) sin cache larga en CDN/clientes y los documentos privados sin politica `no-store`.
2. **Nginx del dashboard sin politica de cache diferenciada ni cabeceras de seguridad:** `dashboard/nginx.conf` solo definia `Cache-Control "no-store"` en `/api/`, sin cache para assets estaticos (`css`, `js`, `svg`, `png`, `webp`, `ico`), sin `no-cache` para `/` (`index.html`), y sin cabeceras defensivas (`CSP`, `X-Frame-Options`, `nosniff`, `Referrer-Policy`, `Permissions-Policy`).

### Como se manifestaba

- Descargas repetidas de avatares e imagenes publicas desde Cloudflare R2 / Neon Object Storage consumiendo cuota mensual de egress y ancho de banda movil.
- Riesgo de cacheo inconsistente de `index.html` frente a bundles estaticos en el panel y exposicion a clickjacking / MIME sniffing / scripts no autorizados.

### Como se soluciono

- **`backend/internal/shared/storage/s3.go`:**
  - Se definieron las constantes `publicMediaCacheControl = "public, max-age=31536000, immutable"` y `privateDocsCacheControl = "private, no-store"`.
  - En `GeneratePresignedUploadURL`, cuando `req.Target == BucketTargetPublic`, se firma `CacheControl` en `s3.PutObjectInput` y se retorna `headers["Cache-Control"] = publicMediaCacheControl` para que el cliente envie la cabecera exacta firmada por SigV4. El bucket privado omite `Cache-Control` en presigned PUT para mantener compatibilidad sin exigir cabecera extra al cliente movil, pero si aplica `privateDocsCacheControl` en `putObject`.
  - En `putObject`, se asigna `publicMediaCacheControl` cuando `bucket == s.publicBucket` y `privateDocsCacheControl` cuando `bucket == s.privateBucket`.
- **`dashboard/security-headers.inc`, `dashboard/nginx.conf` y `dashboard/Dockerfile`:**
  - Se extrajo `security-headers.inc` con `X-Frame-Options`, `X-Content-Type-Options`, `Referrer-Policy`, `Permissions-Policy` y `Content-Security-Policy`, copiado en `Dockerfile` hacia `/etc/nginx/conf.d/security-headers.inc`.
  - Se incluyo en `/api/` (manteniendo `no-store`), en un nuevo bloque `location ~* \.(?:css|js|svg|png|webp|ico)$` con `Cache-Control "public, max-age=3600, must-revalidate" always` y `etag on`, y en `location /` con `Cache-Control "no-cache" always`. *(Incluir `security-headers.inc` en cada bloque evita que la directiva `add_header` de nivel bloque anule las cabeceras heredadas en Nginx.)*

### Antes y Despues (archivos y lineas exactas del commit `786566f`)

#### 1. `backend/internal/shared/storage/s3.go` (`@@ -14,6 +14,11 @@`, `@@ -143,9 +148,15 @@`, `@@ -153,15 +164,12 @@`, `@@ -242,11 +250,20 @@`)

**Antes:**
```go
	bucket := s.privateBucket
	var pubURL string
	if req.Target == BucketTargetPublic {
		bucket = s.publicBucket
		pubURL = buildObjectPublicURL(s.publicURL, s.publicBucket, objectKey, s.includeBucketInPublicURL)
	}

	presigned, err := s.presigner.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(bucket),
		Key:           aws.String(objectKey),
		ContentType:   aws.String(mimeType),
		ContentLength: aws.Int64(req.ContentLength),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return nil, fmt.Errorf("storage: presign put %s/%s: %w", bucket, objectKey, err)
	}

	headers := map[string]string{
		"Content-Type": mimeType,
	}
```
```go
	input := &s3.PutObjectInput{
		Bucket:      aws.String(bucket),
		Key:         aws.String(cleanKey),
		Body:        r,
		ContentType: aws.String(ct),
	}
```

**Despues:**
```go
const (
	publicMediaCacheControl = "public, max-age=31536000, immutable"
	privateDocsCacheControl = "private, no-store"
)
```
```go
	bucket := s.privateBucket
	var pubURL string
	var cacheControl *string
	headers := map[string]string{
		"Content-Type": mimeType,
	}
	if req.Target == BucketTargetPublic {
		bucket = s.publicBucket
		pubURL = buildObjectPublicURL(s.publicURL, s.publicBucket, objectKey, s.includeBucketInPublicURL)
		cacheControl = aws.String(publicMediaCacheControl)
		headers["Cache-Control"] = publicMediaCacheControl
	}

	presigned, err := s.presigner.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(bucket),
		Key:           aws.String(objectKey),
		ContentType:   aws.String(mimeType),
		ContentLength: aws.Int64(req.ContentLength),
		CacheControl:  cacheControl,
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return nil, fmt.Errorf("storage: presign put %s/%s: %w", bucket, objectKey, err)
	}
```
```go
	var cacheControl *string
	switch bucket {
	case s.publicBucket:
		cacheControl = aws.String(publicMediaCacheControl)
	case s.privateBucket:
		cacheControl = aws.String(privateDocsCacheControl)
	}

	input := &s3.PutObjectInput{
		Bucket:       aws.String(bucket),
		Key:          aws.String(cleanKey),
		Body:         r,
		ContentType:  aws.String(ct),
		CacheControl: cacheControl,
	}
```

#### 2. `dashboard/security-headers.inc` (nuevo archivo, `@@ -0,0 +1,5 @@`), `dashboard/Dockerfile` (`@@ -2,6 +2,7 @@`) y `dashboard/nginx.conf` (`@@ -25,9 +25,19 @@`)

**Despues (`dashboard/security-headers.inc`):**
```nginx
add_header X-Frame-Options "SAMEORIGIN" always;
add_header X-Content-Type-Options "nosniff" always;
add_header Referrer-Policy "strict-origin-when-cross-origin" always;
add_header Permissions-Policy "geolocation=(), microphone=(), camera=()" always;
add_header Content-Security-Policy "default-src 'self'; img-src 'self' https: data: blob:; frame-src 'self' https:; connect-src 'self' https: http://localhost:8080; style-src 'self' 'unsafe-inline'; script-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'self';" always;
```

**Despues (`dashboard/Dockerfile`):**
```dockerfile
COPY nginx-main.conf /etc/nginx/nginx.conf
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY security-headers.inc /etc/nginx/conf.d/security-headers.inc
COPY index.html styles.css app.js /usr/share/nginx/html/
```

**Antes (`dashboard/nginx.conf`):**
```nginx
        add_header Cache-Control "no-store" always;
    }

    location / {
        try_files $uri $uri/ /index.html;
    }
```

**Despues (`dashboard/nginx.conf`):**
```nginx
        add_header Cache-Control "no-store" always;
        include /etc/nginx/conf.d/security-headers.inc;
    }

    location ~* \.(?:css|js|svg|png|webp|ico)$ {
        include /etc/nginx/conf.d/security-headers.inc;
        add_header Cache-Control "public, max-age=3600, must-revalidate" always;
        etag on;
        try_files $uri =404;
    }

    location / {
        include /etc/nginx/conf.d/security-headers.inc;
        add_header Cache-Control "no-cache" always;
        try_files $uri $uri/ /index.html;
    }
```

### Por que mejora la eficiencia y el rendimiento

- Los objetos publicos en R2/S3 utilizan claves UUID unicas; marcarlos como `public, max-age=31536000, immutable` permite cacheo agresivo en edge/navegadores/clientes sin revalidaciones y ahorra egresos repetidos de almacenamiento.
- Marcar documentos privados subidos desde el backend como `private, no-store` impide almacenamiento en caches intermedios compartidos.
- En el dashboard, `no-cache` en `/` asegura que `index.html` se revalide siempre para recoger referencias nuevas, mientras los assets estaticos aprovechan `max-age=3600, must-revalidate` y `etag on` (respuestas `304 Not Modified`), y `security-headers.inc` garantiza uniformidad de cabeceras de seguridad en todas las rutas.

---

## Verificacion y Pruebas Ejecutadas en la Ola P2

### Nuevos Unit Tests Agregados en `786566f`

#### Android (`android/app/src/test/`)
1. `android/app/src/test/java/com/oneroute/core/maps/BoundedLruCacheTest.kt`:
   - `evictsLeastRecentlyUsedEntryWhenCapacityExceeded`
   - `overwritingExistingKeyKeepsSizeBounded`
   - `rejectsNonPositiveMaxEntries`
   - `concurrentReadsAndWritesRemainBounded`
2. `android/app/src/test/java/com/oneroute/core/network/RealtimeWebSocketClientTest.kt`:
   - `backoffDelay_followsExpectedScheduleAndMaxAttempts`
   - `reconnectsAfterUnexpectedCloseAndResubscribesRooms`
   - `manualDisconnect_clearsRoomsAndDoesNotReconnect`
3. `android/app/src/test/java/com/oneroute/data/remote/tracking/TrackingControllerTest.kt`:
   - `resetSession_unsubscribesTripsAndClearsTrackingLinks`

#### Backend Go (`backend/internal/`)
1. `backend/internal/modules/messaging_safety_support/repository_p2_test.go`:
   - `TestRepositoryGetUserChatsUsesLateralAndLimit50`
   - `TestRepositoryGetReceivedReportsUsesLimit100`
   - `TestRepositoryGetUserTicketsUsesLimit100`
   - `TestRepositoryGetTicketMessagesUsesLimit200`
   - `TestRepositoryGetChatMessagesEnforcesLimitCeiling`
2. `backend/internal/modules/payments_wallets/service_test.go`:
   - `TestServiceGetWalletsSkipsEnsureWhenThreeWalletsExist`
   - `TestServiceGetWalletsEnsuresAndRequeriesWhenLessThanThreeWallets`
   - `TestServiceGetWalletsPropagatesErrors`
3. `backend/internal/shared/realtime/hub_test.go`:
   - `TestHubEvictsSlowClientAfterMaxDroppedMessages`
4. `backend/internal/modules/auth_identity/google_jwks_test.go`:
   - `TestGoogleJWKSConcurrentSingleflightCoalescesRequests`
   - `TestGoogleJWKSUnknownKidRespectsRefreshCooldown`
5. `backend/internal/modules/routes_trips/service_test.go`:
   - `TestGeoJSONRawMessageSerializationAndValidation`
6. `backend/internal/shared/storage/s3_test.go`:
   - `TestS3Storage_UploadCacheControl` (y aserciones nuevas de `Cache-Control` / `X-Amz-SignedHeaders` en `TestS3Storage_GeneratePresignedUploadURL`)

### Resultados Observados de Ejecucion

1. **Android Gradle Unit Tests** (`./gradlew testDebugUnitTest --tests "com.oneroute.core.maps.BoundedLruCacheTest" --tests "com.oneroute.core.network.RealtimeWebSocketClientTest" --tests "com.oneroute.data.remote.tracking.TrackingControllerTest"`):
   - Resultado: `BUILD SUCCESSFUL`
   - `BoundedLruCacheTest`: `4` tests, `0` fallos, `0` errores, `0` saltados (`0.007s`)
   - `RealtimeWebSocketClientTest`: `3` tests, `0` fallos, `0` errores, `0` saltados (`2.274s`)
   - `TrackingControllerTest`: `5` tests (incluyendo `resetSession_unsubscribesTripsAndClearsTrackingLinks` y 4 tests previos), `0` fallos, `0` errores, `0` saltados (`0.126s`)

2. **Backend Go Unit Tests con Race Detector** (`golang:1.23` con `go test -v -race` sobre los 6 paquetes modificados):
   - `github.com/glimp-ly/oneroute/backend/internal/modules/auth_identity`: `PASS` (`2.317s`) — incluye `TestGoogleJWKSConcurrentSingleflightCoalescesRequests` (`0.26s`) y `TestGoogleJWKSUnknownKidRespectsRefreshCooldown` (`0.28s`).
   - `github.com/glimp-ly/oneroute/backend/internal/modules/messaging_safety_support`: `PASS` (`1.028s`) — incluye los 5 tests de `repository_p2_test.go`.
   - `github.com/glimp-ly/oneroute/backend/internal/modules/payments_wallets`: `PASS` (`1.011s`) — incluye los 3 tests de `service_test.go`.
   - `github.com/glimp-ly/oneroute/backend/internal/modules/routes_trips`: `PASS` (`1.009s`) — incluye `TestGeoJSONRawMessageSerializationAndValidation`.
   - `github.com/glimp-ly/oneroute/backend/internal/shared/realtime`: `PASS` (`1.073s`) — incluye `TestHubEvictsSlowClientAfterMaxDroppedMessages` (`0.01s`).
   - `github.com/glimp-ly/oneroute/backend/internal/shared/storage`: `PASS` (`1.022s`) — incluye `TestS3Storage_UploadCacheControl` y las nuevas validaciones de `TestS3Storage_GeneratePresignedUploadURL`.
