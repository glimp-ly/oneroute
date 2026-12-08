# Reporte de Optimizaciones - Ola P3

- **Ola:** P3 (Pulido Compose, Main-Thread I/O, Middleware Backend y Dashboard/Nginx)
- **Commit:** `57a4218` (`57a4218669d8e8e30736f7e14225d9fb2a37d5b7`)
- **Rama:** `develop`
- **Mensaje de commit:** `perf: apply P3 optimization wave across backend, android, and dashboard`
- **Alcance:** 24 archivos modificados (`+756` inserciones, `-196` eliminaciones) repartidos en 3 frentes:
  - **P3-1 (Android):** 15 archivos en `android/app/src/main/java/com/oneroute/` (`core/network`, `feature/auth`, `feature/home`, `feature/messaging`, `feature/profile`, `feature/publish`, `feature/support`, `feature/trips`).
  - **P3-2 (Backend Go):** 6 archivos en `backend/` (`cmd/api/main.go`, `cmd/api/main_test.go`, `internal/shared/httpx/middleware.go`, `internal/shared/httpx/middleware_test.go`, `internal/modules/messaging_safety_support/repository.go`, `internal/modules/messaging_safety_support/repository_p2_test.go`).
  - **P3-3 (Dashboard y Nginx):** 3 archivos en `dashboard/` (`app.js`, `styles.css`, `nginx.conf`).
- **Impacto general:** reduccion de recomposiciones por segundo en pantallas y modales Compose con temporizadores, eliminacion de asignaciones y filtrados redundantes en el ciclo de composicion, traslado de I/O de disco y `ContentResolver` fuera del hilo principal, proteccion temprana contra payloads HTTP sobredimensionados y eliminacion de doble wrapping en el stack HTTP de Go, eliminacion de ruido de logs en probes `/livez` y estaticos Nginx, cacheo de `time.LoadLocation("America/Lima")`, y mejoras de renderizado y scroll en el dashboard web.

---

## Tabla Indice de Optimizaciones

| ID | Frente | Optimizacion | Archivos Principales | Impacto Esperado |
|---|---|---|---|---|
| P3-1A | Android | Aislamiento de timers `delay(1000L)` en sub-composables hoja | `OtpNewPasswordScreen.kt`, `TripDetailScreen.kt`, `TripOperationsModals.kt` | Limita la recomposicion de 1 Hz al nodo hoja del temporizador sin invalidar toda la pantalla o modal |
| P3-1B | Android | Memoizacion con `remember(...)` de `parsedVehicles()` y filtrados/ordenamientos/agrupaciones | `HomeScreen.kt`, `ProfileScreen.kt`, `VehicleRegistrationScreen.kt`, `PublishPreviewScreen.kt`, `SearchTripsScreen.kt`, `TripDetailScreen.kt`, `MessagesInboxScreen.kt`, `NotificationsScreen.kt`, `TripHistoryScreen.kt` | Evita decodificar JSON y recomputar colecciones derivadas en recomposiciones no relacionadas |
| P3-1C | Android | Claves estables (`key = ...`) en `LazyRow` | `SearchTripsScreen.kt`, `MessagesInboxScreen.kt`, `NotificationsScreen.kt`, `RideChatScreen.kt`, `ProfileScreen.kt`, `SupportTicketChatScreen.kt`, `TripHistoryScreen.kt` | Preserva identidad de nodos en listas horizontales ante cambios de estado o conteos |
| P3-1D | Android | Carga lazy thread-safe de `SharedPreferences` y `resolveDisplayNameIO` en `Dispatchers.IO` | `TokenStore.kt`, `DocumentVerificationScreen.kt`, `VehicleRegistrationScreen.kt` | Evita bloquear el hilo principal en arranque/lectura de credenciales y consultas `ContentResolver` |
| P3-2A | Backend | Middleware `LimitRequestBody` con `http.MaxBytesReader` montado en REST `/api/v1` | `middleware.go`, `main.go` | Corta payloads mayores a 1 MiB antes de decodificar o acumular buffers en memoria |
| P3-2B | Backend | Reutilizacion de `*responseRecorder` en `Recoverer` y supresion de log `INFO` en `/livez` (`< 400`) | `middleware.go` | Elimina doble wrapping por request y evita saturar logs con probes exitosos |
| P3-2C | Backend | Cache de `time.LoadLocation("America/Lima")` con `sync.Once` | `repository.go` | Evita parsear tzdata en cada llamada a `limaLocation()` |
| P3-3A | Dashboard | `limaDateFormatter` (`Intl.DateTimeFormat`) compartido y skip temprano de `renderTeam()` oculto | `dashboard/app.js` | Elimina instanciacion repetida de formatters por celda y trabajo DOM en pestana inactiva |
| P3-3B | Dashboard | Contenedor `.table-wrap` con `max-height`, `overflow-y: auto` y `thead th` sticky | `dashboard/styles.css` | Acota la altura de la tabla y mantiene visibles los encabezados al hacer scroll |
| P3-3C | Nginx | `access_log off;` en estaticos (`css\|js\|svg\|png\|webp\|ico`) | `dashboard/nginx.conf` | Reduce I/O de disco y ruido de registros en Nginx para recursos estaticos |

---

## P3-1: Android Pulido Compose y Main-Thread I/O

### P3-1A: Aislamiento de timers `delay(1000L)` en sub-composables hoja

#### Problema que existia
En tres archivos de UI (`OtpNewPasswordScreen.kt`, `TripDetailScreen.kt` y `TripOperationsModals.kt`), los bucles de cuenta regresiva con `LaunchedEffect` y `delay(1000L)` mutaban variables de estado (`secondsLeft`, `remainingSeconds`, `totalSeconds`) declaradas en el cuerpo de composables contenedores de nivel pantalla o `AlertDialog`.

#### Como se manifestaba
Cada segundo (1 Hz), al decrementar el contador entero, el runtime de Compose invalidaba el scope completo de la pantalla o del dialogo padre (incluyendo formularios, botones, listas de solicitudes, barras de progreso, iconos y validaciones de texto), ejecutando recomposiciones innecesarias cada segundo mientras el temporizador estuviera activo.

#### Como se soluciono
Se extrajo cada reloj de cuenta regresiva a un sub-composable privado hoja (`OtpResendCountdownRow`, `PendingRequestCountdownPill`, `IncomingRequestsCountdownPill`, `HoldCountdownPill`, `HoldCountdownProgressBar` y `NoShowWaitCountdownPill`), moviendo alli la lectura frecuente del estado entero y comunicando al padre unicamente las transiciones de estado relevantes (como `onExpired` o `onExpiredChange(Boolean)`). En `HoldCountdownProgressBar` se paso un lambda `secondsProvider: () -> Int` para diferir la lectura de `secondsState.intValue` hasta la fase de dibujo/medicion de `LinearProgressIndicator`.

#### Antes y Despues (archivos y lineas exactas del commit `57a4218`)

**1. `android/app/src/main/java/com/oneroute/feature/auth/OtpNewPasswordScreen.kt`**

Hunks `@@ -83,7 +83,6 @@`, `@@ -91,13 +90,6 @@`, `@@ -166,31 +158,21 @@` y `@@ -297,6 +279,36 @@`:

Antes:
```kotlin
     var otp by rememberSaveable { mutableStateOf("") }
-    var secondsLeft by rememberSaveable { mutableIntStateOf(30) }
     var newPassword by rememberSaveable { mutableStateOf("") }
...
-    LaunchedEffect(secondsLeft) {
-        if (secondsLeft > 0) {
-            delay(1000L)
-            secondsLeft--
-        }
-    }
...
-                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
-                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
-                                Icon(Icons.Rounded.Schedule, contentDescription = null, tint = TextMuted, modifier = Modifier.size(16.dp))
-                                Text("Reenviar en 00:${"%02d".format(secondsLeft)}", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
-                            }
-                            Text(
-                                "Reenviar código",
-                                style = MaterialTheme.typography.labelLarge,
-                                color = if (secondsLeft == 0) PrimaryBlue else TextMuted,
-                                modifier = Modifier.clickable(enabled = secondsLeft == 0) {
-                                    secondsLeft = 30
-                                    if (authController != null) {
-                                        authController.sendRecoveryOtp(
-                                            email = contact,
-                                            onSuccess = {
-                                                Toast.makeText(context, "Código reenviado a $contact", Toast.LENGTH_SHORT).show()
-                                            },
-                                            onError = { msg -> localError = msg }
-                                        )
-                                    } else {
-                                        Toast.makeText(context, "Código reenviado a $contact", Toast.LENGTH_SHORT).show()
-                                    }
-                                }
-                            )
-                        }
```

Despues:
```kotlin
+                        OtpResendCountdownRow(
+                            onResend = {
+                                if (authController != null) {
+                                    authController.sendRecoveryOtp(
+                                        email = contact,
+                                        onSuccess = {
+                                            Toast.makeText(context, "Código reenviado a $contact", Toast.LENGTH_SHORT).show()
+                                        },
+                                        onError = { msg -> localError = msg }
+                                    )
+                                } else {
+                                    Toast.makeText(context, "Código reenviado a $contact", Toast.LENGTH_SHORT).show()
+                                }
+                            }
+                        )
...
+@Composable
+private fun OtpResendCountdownRow(onResend: () -> Unit) {
+    var resendGeneration by rememberSaveable { mutableIntStateOf(0) }
+    var secondsLeft by rememberSaveable { mutableIntStateOf(30) }
+
+    LaunchedEffect(resendGeneration) {
+        while (secondsLeft > 0) {
+            delay(1000L)
+            secondsLeft--
+        }
+    }
+
+    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
+        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
+            Icon(Icons.Rounded.Schedule, contentDescription = null, tint = TextMuted, modifier = Modifier.size(16.dp))
+            Text("Reenviar en 00:${"%02d".format(secondsLeft)}", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
+        }
+        Text(
+            "Reenviar código",
+            style = MaterialTheme.typography.labelLarge,
+            color = if (secondsLeft == 0) PrimaryBlue else TextMuted,
+            modifier = Modifier.clickable(enabled = secondsLeft == 0) {
+                secondsLeft = 30
+                resendGeneration++
+                onResend()
+            }
+        )
+    }
+}
```

**2. `android/app/src/main/java/com/oneroute/feature/home/TripDetailScreen.kt`**

Hunks `@@ -209,20 +212,16 @@` y `@@ -487,3 +486,23 @@`:

Antes:
```kotlin
             RideRequestStatus.PENDIENTE -> {
-                var secondsLeft by remember(activeRequest.id) { mutableIntStateOf(activeRequest.remainingSeconds.coerceIn(1, 60)) }
-                LaunchedEffect(activeRequest.id) {
-                    while (secondsLeft > 0) {
-                        delay(1000L)
-                        secondsLeft--
-                    }
-                    state.expireRideRequest(activeRequest.id)
-                }
                 AlertDialog(
                     onDismissRequest = {},
                     title = {
                         Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                             Text("Esperando al conductor", style = MaterialTheme.typography.titleLarge)
-                            StatusPill("${secondsLeft}s", container = WarningContainer, content = WarningAmber, icon = Icons.Rounded.Timer)
+                            PendingRequestCountdownPill(
+                                requestId = activeRequest.id,
+                                initialSeconds = activeRequest.remainingSeconds,
+                                onExpired = { state.expireRideRequest(activeRequest.id) }
+                            )
                         }
                     },
```

Despues (sub-composable hoja agregado al final de `TripDetailScreen.kt`):
```kotlin
+@Composable
+private fun PendingRequestCountdownPill(
+    requestId: String,
+    initialSeconds: Int,
+    onExpired: () -> Unit
+) {
+    val currentOnExpired by rememberUpdatedState(onExpired)
+    var secondsLeft by remember(requestId) { mutableIntStateOf(initialSeconds.coerceIn(1, 60)) }
+
+    LaunchedEffect(requestId) {
+        while (secondsLeft > 0) {
+            delay(1000L)
+            secondsLeft--
+        }
+        currentOnExpired()
+    }
+
+    StatusPill("${secondsLeft}s", container = WarningContainer, content = WarningAmber, icon = Icons.Rounded.Timer)
+}
```

**3. `android/app/src/main/java/com/oneroute/feature/trips/TripOperationsModals.kt`**

Hunks `@@ -87,17 +89,7 @@`, `@@ -136,7 +128,11 @@`, `@@ -145,7 +141,7 @@`, `@@ -171,7 +167,7 @@` (`IncomingRequestsDialog`), `@@ -204,27 +200,27 @@`, `@@ -239,7 +235,7 @@`, `@@ -248,7 +244,7 @@` (`PassengerHoldConfirmationDialog`), `@@ -480,7 +476,8 @@`, `@@ -493,23 +490,17 @@`, `@@ -525,15 +516,19 @@`, `@@ -541,7 +536,7 @@` (`NoShowWaitDialog`) y `@@ -637,3 +632,93 @@`:

Antes:
```kotlin
     val serverSeconds = requests.minOfOrNull { it.remainingSeconds } ?: 60
-    var remainingSeconds by remember(requests.size) { mutableIntStateOf(serverSeconds) }
-
-    LaunchedEffect(requests.size) {
-        if (requests.isNotEmpty()) {
-            remainingSeconds = serverSeconds
-            while (remainingSeconds > 0) {
-                delay(1000L)
-                remainingSeconds--
-            }
-        }
-    }
...
-                    StatusPill("${remainingSeconds}s", container = WarningContainer, content = WarningAmber, icon = Icons.Rounded.Timer)
...
-                    if (remainingSeconds == 0) {
...
-                                        enabled = remainingSeconds > 0,
```
```kotlin
-    var secondsLeft by remember(request.id) { mutableIntStateOf(request.remainingSeconds.coerceIn(1, 60)) }
-
-    LaunchedEffect(request.id) {
-        while (secondsLeft > 0) {
-            delay(1000L)
-            secondsLeft--
-        }
-        state.expireRideRequest(request.id)
-    }
...
-                StatusPill("${secondsLeft}s", container = if (secondsLeft <= 15) DangerContainer else PrimaryContainer, content = if (secondsLeft <= 15) DangerRed else PrimaryBlueDark, icon = Icons.Rounded.Timer)
...
-                LinearProgressIndicator(progress = { secondsLeft / 60f }, modifier = Modifier.fillMaxWidth(), color = PrimaryBlue)
...
-                if (secondsLeft == 0) {
...
-                enabled = secondsLeft > 0 && !state.bookingsBusy,
```
```kotlin
-    var totalSeconds by remember(trip.id) { mutableIntStateOf(5 * 60 + trip.waitExtendedMinutes * 60) }
...
-    LaunchedEffect(trip.id, trip.waitExtendedMinutes) {
-        while (totalSeconds > 0) {
-            delay(1000L)
-            totalSeconds--
-        }
-    }
-
-    val mins = totalSeconds / 60
-    val secs = totalSeconds % 60
-    val formatted = "%02d:%02d".format(mins, secs)
...
-                StatusPill(formatted, container = if (totalSeconds == 0) DangerContainer else PrimaryContainer, content = if (totalSeconds == 0) DangerRed else PrimaryBlueDark, icon = Icons.Rounded.Schedule)
...
-                            totalSeconds += 180
...
-                    TextButton(onClick = { totalSeconds = 0 }) {
...
-                if (totalSeconds == 0) {
...
-                enabled = totalSeconds == 0,
```

Despues:
```kotlin
+    var isExpired by remember(requests.size) { mutableStateOf(requests.isNotEmpty() && serverSeconds <= 0) }
...
+                    IncomingRequestsCountdownPill(
+                        requestCount = requests.size,
+                        initialSeconds = serverSeconds,
+                        onExpired = { isExpired = true }
+                    )
...
+                    if (isExpired) {
...
+                                        enabled = !isExpired,
```
```kotlin
+    val secondsState = remember(request.id) { mutableIntStateOf(request.remainingSeconds.coerceIn(1, 60)) }
+    var isExpired by remember(request.id) { mutableStateOf(false) }
...
+                HoldCountdownPill(
+                    requestId = request.id,
+                    secondsState = secondsState,
+                    onExpired = {
+                        isExpired = true
+                        state.expireRideRequest(request.id)
+                    }
+                )
...
+                HoldCountdownProgressBar(secondsProvider = { secondsState.intValue })
...
+                if (isExpired) {
...
+                enabled = !isExpired && !state.bookingsBusy,
```
```kotlin
+    val totalSecondsState = remember(trip.id) { mutableIntStateOf(5 * 60 + trip.waitExtendedMinutes * 60) }
+    var waitExpired by remember(trip.id) { mutableStateOf(false) }
...
+                NoShowWaitCountdownPill(
+                    tripId = trip.id,
+                    waitExtendedMinutes = trip.waitExtendedMinutes,
+                    totalSecondsState = totalSecondsState,
+                    onExpiredChange = { waitExpired = it }
+                )
...
+                            totalSecondsState.intValue += 180
+                            waitExpired = false
...
+                    TextButton(onClick = {
+                        totalSecondsState.intValue = 0
+                        waitExpired = true
+                    }) {
...
+                if (waitExpired) {
...
+                enabled = waitExpired,
```

Y los 4 sub-composables hoja agregados al final de `TripOperationsModals.kt`:
```kotlin
+@Composable
+private fun IncomingRequestsCountdownPill(
+    requestCount: Int,
+    initialSeconds: Int,
+    onExpired: () -> Unit
+) {
+    val currentOnExpired by rememberUpdatedState(onExpired)
+    var remainingSeconds by remember(requestCount) { mutableIntStateOf(initialSeconds.coerceAtLeast(0)) }
+
+    LaunchedEffect(requestCount) {
+        remainingSeconds = initialSeconds.coerceAtLeast(0)
+        while (remainingSeconds > 0) {
+            delay(1000L)
+            remainingSeconds--
+        }
+        currentOnExpired()
+    }
+
+    StatusPill("${remainingSeconds}s", container = WarningContainer, content = WarningAmber, icon = Icons.Rounded.Timer)
+}
+
+@Composable
+private fun HoldCountdownPill(
+    requestId: String,
+    secondsState: MutableIntState,
+    onExpired: () -> Unit
+) {
+    val currentOnExpired by rememberUpdatedState(onExpired)
+
+    LaunchedEffect(requestId) {
+        while (secondsState.intValue > 0) {
+            delay(1000L)
+            secondsState.intValue--
+        }
+        currentOnExpired()
+    }
+
+    val secondsLeft = secondsState.intValue
+    StatusPill(
+        "${secondsLeft}s",
+        container = if (secondsLeft <= 15) DangerContainer else PrimaryContainer,
+        content = if (secondsLeft <= 15) DangerRed else PrimaryBlueDark,
+        icon = Icons.Rounded.Timer
+    )
+}
+
+@Composable
+private fun HoldCountdownProgressBar(secondsProvider: () -> Int) {
+    LinearProgressIndicator(
+        progress = { secondsProvider() / 60f },
+        modifier = Modifier.fillMaxWidth(),
+        color = PrimaryBlue
+    )
+}
+
+@Composable
+private fun NoShowWaitCountdownPill(
+    tripId: String,
+    waitExtendedMinutes: Int,
+    totalSecondsState: MutableIntState,
+    onExpiredChange: (Boolean) -> Unit
+) {
+    val currentOnExpiredChange by rememberUpdatedState(onExpiredChange)
+    val totalSeconds = totalSecondsState.intValue
+
+    LaunchedEffect(tripId, waitExtendedMinutes, totalSeconds == 0) {
+        if (totalSeconds > 0) {
+            currentOnExpiredChange(false)
+            while (totalSecondsState.intValue > 0) {
+                delay(1000L)
+                totalSecondsState.intValue--
+            }
+            currentOnExpiredChange(true)
+        } else {
+            currentOnExpiredChange(true)
+        }
+    }
+
+    val mins = totalSeconds / 60
+    val secs = totalSeconds % 60
+    val formatted = "%02d:%02d".format(mins, secs)
+
+    StatusPill(
+        formatted,
+        container = if (totalSeconds == 0) DangerContainer else PrimaryContainer,
+        content = if (totalSeconds == 0) DangerRed else PrimaryBlueDark,
+        icon = Icons.Rounded.Schedule
+    )
+}
```

#### Por que mejora la eficiencia y el rendimiento
En Jetpack Compose, las lecturas de `State<T>` se suscriben al scope de recomposicion mas cercano que no sea inline. Al encapsular la lectura del contador dentro de un `@Composable` privado hoja y reemplazar los flags de habilitacion en el padre por booleanos de vencimiento (`isExpired`, `waitExpired`) que cambian una sola vez en todo el ciclo de vida del contador, la recomposicion de cada segundo se acota exclusivamente a la pildora o fila del reloj (y la lectura lambda de `LinearProgressIndicator`), evitando reevaluar el arbol completo del `AlertDialog` o de la pantalla de recuperacion de contraseña. Ademas, en `OtpResendCountdownRow` el bucle `while (secondsLeft > 0)` dentro de `LaunchedEffect(resendGeneration)` evita relanzar una nueva corrutina cada segundo como ocurria con `LaunchedEffect(secondsLeft)`.

---

### P3-1B: Memoizacion con `remember(...)` de `parsedVehicles()` y filtrados/ordenamientos/agrupaciones

#### Problema que existia
Nueve pantallas ejecutaban operaciones de deserializacion (`parsedVehicles()`), concatenacion de listas, filtrados, ordenamientos, mapeos de pines de mapa y agrupaciones (`groupBy`, `count`) directamente en el cuerpo de sus funciones `@Composable` sin `remember(...)`.

#### Como se manifestaba
Cada recomposicion provocada por escritura en campos de texto (como `query`, `newPassword`, `observations`), apertura de modales o cambios en estados no relacionados volvia a parsear los vehiculos del DTO `driverStatus` o a iterar, ordenar y agrupar listas completas de viajes, conversaciones, notificaciones e historial, generando asignaciones temporales y presion de GC en el hilo de UI.

#### Como se soluciono
Se envolvieron los calculos derivados en `remember(key1, ...)` usando exactamente las dependencias reales de cada calculo en las 9 pantallas afectadas.

#### Antes y Despues (archivos y lineas exactas del commit `57a4218`)

**1. `android/app/src/main/java/com/oneroute/feature/home/HomeScreen.kt`** (`@@ -89,7 +90,10 @@`):
```kotlin
-    val primaryRemoteVehicle = authController?.driverStatus?.parsedVehicles()?.firstOrNull()
+    val driverStatus = authController?.driverStatus
+    val primaryRemoteVehicle = remember(driverStatus) {
+        driverStatus?.parsedVehicles()?.firstOrNull()
+    }
```

**2. `android/app/src/main/java/com/oneroute/feature/profile/ProfileScreen.kt`** (`@@ -110,8 +110,12 @@`):
```kotlin
-    val remoteVehicles = driverStatus?.parsedVehicles().orEmpty()
-    val primaryRemoteVehicle = remoteVehicles.firstOrNull()
+    val remoteVehicles = remember(driverStatus) {
+        driverStatus?.parsedVehicles().orEmpty()
+    }
+    val primaryRemoteVehicle = remember(remoteVehicles) {
+        remoteVehicles.firstOrNull()
+    }
```

**3. `android/app/src/main/java/com/oneroute/feature/profile/VehicleRegistrationScreen.kt`** (`@@ -90,8 +93,15 @@` y `@@ -291,7 +316,6 @@`):
```kotlin
-    val remoteVehicles = driverStatus?.parsedVehicles().orEmpty()
-    val primaryVehicle = remoteVehicles.firstOrNull()
+    val remoteVehicles = remember(driverStatus) {
+        driverStatus?.parsedVehicles().orEmpty()
+    }
+    val primaryVehicle = remember(remoteVehicles) {
+        remoteVehicles.firstOrNull()
+    }
+    val expedienteDocs = remember(identityStatus, driverStatus) {
+        identityStatus?.documentos.orEmpty() + driverStatus?.documentos.orEmpty()
+    }
```
(Y se retiro la declaracion inline `val expedienteDocs = (identityStatus?.documentos.orEmpty() + driverStatus?.documentos.orEmpty())` que estaba dentro del `LazyColumn` en la linea 294 antigua).

**4. `android/app/src/main/java/com/oneroute/feature/publish/PublishPreviewScreen.kt`** (`@@ -79,7 +79,10 @@`):
```kotlin
-    val primaryRemoteVehicle = authController?.driverStatus?.parsedVehicles()?.firstOrNull()
+    val driverStatus = authController?.driverStatus
+    val primaryRemoteVehicle = remember(driverStatus) {
+        driverStatus?.parsedVehicles()?.firstOrNull()
+    }
```

**5. `android/app/src/main/java/com/oneroute/feature/home/SearchTripsScreen.kt`** (`@@ -113,15 +114,17 @@` y `@@ -161,14 +164,18 @@`):
```kotlin
-    val filteredTrips = state.availableTrips
-        .filter { it.seatsLeft >= passengers }
-        .let { list ->
-            when (selectedSort) {
-                0 -> list.sortedBy { it.price }
-                1 -> list.sortedBy { it.departure }
-                else -> list.filter { it.driver.rating >= 4.8 }.sortedByDescending { it.driver.rating }
+    val filteredTrips = remember(state.availableTrips, passengers, selectedSort) {
+        state.availableTrips
+            .filter { it.seatsLeft >= passengers }
+            .let { list ->
+                when (selectedSort) {
+                    0 -> list.sortedBy { it.price }
+                    1 -> list.sortedBy { it.departure }
+                    else -> list.filter { it.driver.rating >= 4.8 }.sortedByDescending { it.driver.rating }
+                }
             }
-        }
+    }
```
Y en el bloque `if (showMapView)`:
```kotlin
-            val selectedTrip = filteredTrips.firstOrNull { it.id == selectedMapTripId } ?: filteredTrips.firstOrNull()
-            val pins = filteredTrips.map { t ->
-                MapPin(
-                    id = t.id,
-                    label = "${t.origin} - S/ ${t.price}",
-                    point = LimaCoordinates.resolve(t.origin),
-                    isSelected = selectedTrip?.id == t.id
-                )
+            val selectedTrip = remember(filteredTrips, selectedMapTripId) {
+                filteredTrips.firstOrNull { it.id == selectedMapTripId } ?: filteredTrips.firstOrNull()
+            }
+            val pins = remember(filteredTrips, selectedTrip?.id) {
+                filteredTrips.map { t ->
+                    MapPin(
+                        id = t.id,
+                        label = "${t.origin} - S/ ${t.price}",
+                        point = LimaCoordinates.resolve(t.origin),
+                        isSelected = selectedTrip?.id == t.id
+                    )
+                }
             }
```

**6. `android/app/src/main/java/com/oneroute/feature/home/TripDetailScreen.kt`** (`@@ -125,14 +126,16 @@`):
```kotlin
-    val activeRequest = activeRequestId?.let { id ->
-        state.rideRequests.firstOrNull { it.id == id } ?: run {
-            val tripRequests = state.rideRequests.filter { it.tripId == tripId && !it.isIncomingForDriver }
-            tripRequests.firstOrNull { it.status == RideRequestStatus.ACEPTADA_HOLD }
-                ?: tripRequests.firstOrNull { it.status == RideRequestStatus.PENDIENTE }
-                ?: tripRequests.firstOrNull {
-                    it.status == RideRequestStatus.RECHAZADA || it.status == RideRequestStatus.EXPIRADA
-                }
+    val activeRequest = remember(activeRequestId, state.rideRequests, tripId) {
+        activeRequestId?.let { id ->
+            state.rideRequests.firstOrNull { it.id == id } ?: run {
+                val tripRequests = state.rideRequests.filter { it.tripId == tripId && !it.isIncomingForDriver }
+                tripRequests.firstOrNull { it.status == RideRequestStatus.ACEPTADA_HOLD }
+                    ?: tripRequests.firstOrNull { it.status == RideRequestStatus.PENDIENTE }
+                    ?: tripRequests.firstOrNull {
+                        it.status == RideRequestStatus.RECHAZADA || it.status == RideRequestStatus.EXPIRADA
+                    }
+            }
         }
     }
```

**7. `android/app/src/main/java/com/oneroute/feature/messaging/MessagesInboxScreen.kt`** (`@@ -94,22 +96,26 @@`):
```kotlin
-    val matching = state.conversations.filter { conv ->
-        val matchesQuery = query.isBlank() || conv.name.contains(query, true) || conv.preview.contains(query, true)
-        val matchesTab = when (filterIndex) {
-            1 -> conv.routeLabel.contains("Hoy", true)
-            2 -> conv.active
-            else -> true
+    val matching = remember(state.conversations, query, filterIndex) {
+        state.conversations.filter { conv ->
+            val matchesQuery = query.isBlank() || conv.name.contains(query, true) || conv.preview.contains(query, true)
+            val matchesTab = when (filterIndex) {
+                1 -> conv.routeLabel.contains("Hoy", true)
+                2 -> conv.active
+                else -> true
+            }
+            matchesQuery && matchesTab
         }
-        matchesQuery && matchesTab
     }
-    val active = matching.filter { it.active }
-    val finished = matching.filter { it.finished }
-    val tabs = listOf(
-        "Todos (${state.conversations.size})",
-        "Viajes de Hoy (${state.conversations.count { it.routeLabel.contains("Hoy", true) }})",
-        "Próximos (${state.conversations.count { it.active }})"
-    )
+    val active = remember(matching) { matching.filter { it.active } }
+    val finished = remember(matching) { matching.filter { it.finished } }
+    val tabs = remember(state.conversations) {
+        listOf(
+            "Todos (${state.conversations.size})",
+            "Viajes de Hoy (${state.conversations.count { it.routeLabel.contains("Hoy", true) }})",
+            "Próximos (${state.conversations.count { it.active }})"
+        )
+    }
```

**8. `android/app/src/main/java/com/oneroute/feature/messaging/NotificationsScreen.kt`** (`@@ -82,20 +84,24 @@`):
```kotlin
-    val tripsCount = all.count { it.category == NotificationCategory.TRIPS }
-    val payCount = all.count { it.category == NotificationCategory.PAYMENTS }
-    val sysCount = all.count { it.category == NotificationCategory.SYSTEM }
-    val chips = listOf("Todos ${all.size}", "Viajes $tripsCount", "Pagos $payCount", "Sistema $sysCount")
+    val chips = remember(all) {
+        val tripsCount = all.count { it.category == NotificationCategory.TRIPS }
+        val payCount = all.count { it.category == NotificationCategory.PAYMENTS }
+        val sysCount = all.count { it.category == NotificationCategory.SYSTEM }
+        listOf("Todos ${all.size}", "Viajes $tripsCount", "Pagos $payCount", "Sistema $sysCount")
+    }
 
-    val filtered = all.filter { n ->
-        when (filterIndex) {
-            1 -> n.category == NotificationCategory.TRIPS
-            2 -> n.category == NotificationCategory.PAYMENTS
-            3 -> n.category == NotificationCategory.SYSTEM
-            else -> true
+    val filtered = remember(all, filterIndex) {
+        all.filter { n ->
+            when (filterIndex) {
+                1 -> n.category == NotificationCategory.TRIPS
+                2 -> n.category == NotificationCategory.PAYMENTS
+                3 -> n.category == NotificationCategory.SYSTEM
+                else -> true
+            }
         }
     }
-    val grouped = filtered.groupBy { it.group }
+    val grouped = remember(filtered) { filtered.groupBy { it.group } }
```

**9. `android/app/src/main/java/com/oneroute/feature/trips/TripHistoryScreen.kt`** (`@@ -95,32 +96,38 @@`):
```kotlin
-    val filters = if (isDriver) {
-        listOf("Como Conductor", "Cancelados")
-    } else {
-        listOf("Todos", "Completados", "Cancelados")
+    val filters = remember(isDriver) {
+        if (isDriver) {
+            listOf("Como Conductor", "Cancelados")
+        } else {
+            listOf("Todos", "Completados", "Cancelados")
+        }
     }
     var selectedFilter by rememberSaveable(isDriver) { mutableIntStateOf(0) }
     var refundDialogText by remember { mutableStateOf<String?>(null) }
 
-    val filtered = state.historyTrips.filter { trip ->
-        if (isDriver) {
-            when (selectedFilter) {
-                0 -> trip.status == HistoryStatus.AS_DRIVER
-                else -> trip.status == HistoryStatus.CANCELLED
-            }
-        } else {
-            trip.status != HistoryStatus.AS_DRIVER && when (selectedFilter) {
-                1 -> trip.status == HistoryStatus.COMPLETED
-                2 -> trip.status == HistoryStatus.CANCELLED
-                else -> true
+    val filtered = remember(state.historyTrips, isDriver, selectedFilter) {
+        state.historyTrips.filter { trip ->
+            if (isDriver) {
+                when (selectedFilter) {
+                    0 -> trip.status == HistoryStatus.AS_DRIVER
+                    else -> trip.status == HistoryStatus.CANCELLED
+                }
+            } else {
+                trip.status != HistoryStatus.AS_DRIVER && when (selectedFilter) {
+                    1 -> trip.status == HistoryStatus.COMPLETED
+                    2 -> trip.status == HistoryStatus.CANCELLED
+                    else -> true
+                }
             }
         }
     }
-    val grouped = filtered.groupBy { it.month }
+    val grouped = remember(filtered) { filtered.groupBy { it.month } }
 
-    val completedTrips = state.historyTrips.filter {
-        if (isDriver) it.status == HistoryStatus.AS_DRIVER else it.status == HistoryStatus.COMPLETED
+    val completedTrips = remember(state.historyTrips, isDriver) {
+        state.historyTrips.filter {
+            if (isDriver) it.status == HistoryStatus.AS_DRIVER else it.status == HistoryStatus.COMPLETED
+        }
     }
```

#### Por que mejora la eficiencia y el rendimiento
Memoizar estos calculos en la tabla de slots de Compose asegura que `parsedVehicles()`, las copias de listas filtradas/ordenadas, los `Map<K, List<V>>` de `groupBy` y los `MapPin` solo se reconstruyan cuando cambian sus entradas reales, reduciendo asignaciones de memoria por frame y tiempo de CPU en el hilo principal durante recomposiciones frecuentes.

---

### P3-1C: Claves estables (`key = ...`) en `LazyRow`

#### Problema que existia
Siete pantallas declaraban `LazyRow` usando `items(lista.indices.toList())`, `items(lista)` sin `key` o multiples `item { ... }` sin identificador estable.

#### Como se manifestaba
Sin `key`, LazyLayout asocia los composables por indice posicional. Al cambiar textos, conteos en pestanas o recomponer el contenedor padre, Compose pierde la asociacion explicita por identidad de elemento o asigna listas temporales como `indices.toList()` en cada recomposicion.

#### Como se soluciono
Se reemplazaron las llamadas sin clave por `itemsIndexed(..., key = ...)` (usando el texto de opcion/filtro o indice de pestana estable), `items(..., key = { it })` para listas de respuestas rapidas unicas, y `item(key = ...)` con claves explicitas en `ProfileScreen.kt`.

#### Antes y Despues (archivos y lineas exactas del commit `57a4218`)

**1. `android/app/src/main/java/com/oneroute/feature/home/SearchTripsScreen.kt`** (`@@ -265,9 +272,9 @@`):
```kotlin
                 LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
-                    items(sortOptions.indices.toList()) { idx ->
+                    itemsIndexed(sortOptions, key = { _, option -> option }) { idx, option ->
                         SelectChip(
-                            text = sortOptions[idx],
+                            text = option,
                             selected = selectedSort == idx,
                             onClick = { selectedSort = idx }
                         )
```

**2. `android/app/src/main/java/com/oneroute/feature/messaging/MessagesInboxScreen.kt`** (`@@ -161,8 +167,8 @@`):
```kotlin
                 LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
-                    items(tabs.indices.toList()) { idx ->
-                        SelectChip(tabs[idx], filterIndex == idx, { filterIndex = idx })
+                    itemsIndexed(tabs, key = { idx, _ -> idx }) { idx, label ->
+                        SelectChip(label, filterIndex == idx, { filterIndex = idx })
                     }
                 }
```

**3. `android/app/src/main/java/com/oneroute/feature/messaging/NotificationsScreen.kt`** (`@@ -143,8 +149,8 @@`):
```kotlin
                 LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
-                    items(chips.indices.toList()) { idx ->
-                        SelectChip(chips[idx], filterIndex == idx, { filterIndex = idx })
+                    itemsIndexed(chips, key = { idx, _ -> idx }) { idx, label ->
+                        SelectChip(label, filterIndex == idx, { filterIndex = idx })
                     }
                 }
```

**4. `android/app/src/main/java/com/oneroute/feature/messaging/RideChatScreen.kt`** (`@@ -137,7 +137,7 @@`):
```kotlin
-                            items(quickReplies) { reply ->
+                            items(quickReplies, key = { it }) { reply ->
```

**5. `android/app/src/main/java/com/oneroute/feature/profile/ProfileScreen.kt`** (`@@ -309,7 +313,7 @@` y `@@ -319,7 +323,7 @@`):
```kotlin
                 LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
-                    item {
+                    item(key = "identity_dni") {
                         TrustBadgeCard(
...
-                    item {
+                    item(key = "driver_profile") {
                         TrustBadgeCard(
```

**6. `android/app/src/main/java/com/oneroute/feature/support/SupportTicketChatScreen.kt`** (`@@ -238,7 +238,7 @@`):
```kotlin
-                        items(supportQuickReplies) { reply ->
+                        items(supportQuickReplies, key = { it }) { reply ->
```

**7. `android/app/src/main/java/com/oneroute/feature/trips/TripHistoryScreen.kt`** (`@@ -153,8 +160,8 @@`):
```kotlin
                 LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
-                    items(filters.indices.toList()) { idx ->
-                        SelectChip(filters[idx], selectedFilter == idx, { selectedFilter = idx })
+                    itemsIndexed(filters, key = { _, label -> label }) { idx, label ->
+                        SelectChip(label, selectedFilter == idx, { selectedFilter = idx })
                     }
                 }
```

#### Por que mejora la eficiencia y el rendimiento
Evita la asignacion de listas `indices.toList()` en cada recomposicion y entrega claves estables al proveedor de contenido de `LazyRow`, permitiendo que el motor de Compose reutilice y omita recomposiciones de chips o tarjetas que no cambiaron. Note que en `MessagesInboxScreen.kt` y `NotificationsScreen.kt` se uso el indice `idx` como clave porque el label incluye un contador dinamico (`Todos (N)`), de modo que al cambiar el conteo el chip conserva su identidad sin recrearse.

---

### P3-1D: Carga lazy thread-safe de `SharedPreferences` y lectura `resolveDisplayNameIO` en `Dispatchers.IO`

#### Problema que existia
1. En `TokenStore.kt`, `SharedPreferencesTokenStore` ejecutaba `context.applicationContext.getSharedPreferences(...)` y `loadFromPrefs()` directamente durante la inicializacion de instancia de la clase (`private val prefs = ...` y `private var cached: TokenPair? = loadFromPrefs()`).
2. En `DocumentVerificationScreen.kt` y `VehicleRegistrationScreen.kt`, al seleccionar archivos mediante `ActivityResultContracts.OpenDocument()`, el callback llamaba sincronamente a `resolveDisplayName(context, uri)` (que consulta `context.contentResolver.query(...)`) sobre el hilo principal.

#### Como se manifestaba
- Instanciar `SharedPreferencesTokenStore` durante la construccion de dependencias disparaba lectura de disco en el constructor antes de necesitar los tokens.
- Consultar `ContentResolver` en el hilo principal al elegir documentos desde almacenamiento externo o proveedores cloud puede provocar frames saltados (jank) o advertencias de StrictMode.

#### Como se soluciono
1. En `SharedPreferencesTokenStore`, `prefs` paso a `by lazy(LazyThreadSafetyMode.SYNCHRONIZED)` sobre `appContext`, `cached` inicia en `null` con bandera `@Volatile private var loaded: Boolean = false`, y `ensureLoaded()` (`@Synchronized`) carga desde `SharedPreferences` bajo demanda en el primer `getTokens()`, `saveTokens()` o `clear()`.
2. En `DocumentVerificationScreen.kt` se agrego `internal suspend fun resolveDisplayNameIO(context: Context, uri: Uri): String = withContext(Dispatchers.IO) { resolveDisplayName(context.applicationContext, uri) }`, y tanto `DocumentVerificationScreen.kt` como `VehicleRegistrationScreen.kt` lanzan `scope.launch { ... }` con verificacion de vigencia del `Uri` seleccionado (`if (selectedUri == uri)`, `if (dniFrontUri == uri)`, etc.) antes de actualizar el nombre en estado UI.

#### Antes y Despues (archivos y lineas exactas del commit `57a4218`)

**1. `android/app/src/main/java/com/oneroute/core/network/TokenStore.kt`** (`@@ -37,15 +37,28 @@` y `@@ -59,10 +72,19 @@`):

Antes:
```kotlin
 class SharedPreferencesTokenStore(context: Context) : TokenStore {
-    private val prefs = context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
+    private val appContext = context.applicationContext
...
     @Volatile
-    private var cached: TokenPair? = loadFromPrefs()
+    private var cached: TokenPair? = null
...
-    override fun getTokens(): TokenPair? = cached
...
     @Synchronized
     override fun saveTokens(tokens: TokenPair, persist: Boolean) {
         cached = tokens
...
     @Synchronized
     override fun clear() {
         cached = null
         prefs.edit().clear().apply()
     }
```

Despues:
```kotlin
 class SharedPreferencesTokenStore(context: Context) : TokenStore {
+    private val appContext = context.applicationContext
+
+    private val prefs by lazy(LazyThreadSafetyMode.SYNCHRONIZED) {
+        appContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
+    }

     @Volatile
+    private var cached: TokenPair? = null

+    @Volatile
+    private var loaded: Boolean = false
+
+    override fun getTokens(): TokenPair? {
+        if (!loaded) {
+            ensureLoaded()
+        }
+        return cached
+    }

     @Synchronized
     override fun saveTokens(tokens: TokenPair, persist: Boolean) {
+        ensureLoaded()
         cached = tokens
         if (persist) {
             prefs.edit()
@@ -59,10 +72,19 @@ class SharedPreferencesTokenStore(context: Context) : TokenStore {

     @Synchronized
     override fun clear() {
+        ensureLoaded()
         cached = null
         prefs.edit().clear().apply()
     }

+    @Synchronized
+    private fun ensureLoaded() {
+        if (!loaded) {
+            cached = loadFromPrefs()
+            loaded = true
+        }
+    }
```

**2. `android/app/src/main/java/com/oneroute/feature/profile/DocumentVerificationScreen.kt`** (`@@ -109,7 +114,12 @@`, `@@ -117,7 +127,12 @@` y `@@ -451,6 +466,11 @@`):

Antes:
```kotlin
         if (uri != null) {
             selectedUri = uri
-            selectedFileName = resolveDisplayName(context, uri)
         }
...
         if (uri != null) {
             backUri = uri
-            backFileName = resolveDisplayName(context, uri)
         }
```

Despues:
```kotlin
         if (uri != null) {
             selectedUri = uri
+            scope.launch {
+                val name = resolveDisplayNameIO(context, uri)
+                if (selectedUri == uri) {
+                    selectedFileName = name
+                }
+            }
         }
...
         if (uri != null) {
             backUri = uri
+            scope.launch {
+                val name = resolveDisplayNameIO(context, uri)
+                if (backUri == uri) {
+                    backFileName = name
+                }
+            }
         }
...
+internal suspend fun resolveDisplayNameIO(context: Context, uri: Uri): String =
+    withContext(Dispatchers.IO) {
+        resolveDisplayName(context.applicationContext, uri)
+    }
```

**3. `android/app/src/main/java/com/oneroute/feature/profile/VehicleRegistrationScreen.kt`** (`@@ -140,31 +150,46 @@`):

Antes:
```kotlin
     val dniFrontPicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
         if (uri != null) {
             dniFrontUri = uri
-            dniFrontName = resolveDisplayName(context, uri)
         }
     }
     val dniBackPicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
         if (uri != null) {
             dniBackUri = uri
-            dniBackName = resolveDisplayName(context, uri)
         }
     }
     val licensePicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
         if (uri != null) {
             licenseUri = uri
-            licenseName = resolveDisplayName(context, uri)
         }
     }
     val soatPicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
         if (uri != null) {
             soatUri = uri
-            soatName = resolveDisplayName(context, uri)
         }
     }
     val propertyCardPicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
         if (uri != null) {
             propertyCardUri = uri
-            propertyCardName = resolveDisplayName(context, uri)
         }
     }
```

Despues:
```kotlin
     val dniFrontPicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
         if (uri != null) {
             dniFrontUri = uri
+            scope.launch {
+                val name = resolveDisplayNameIO(context, uri)
+                if (dniFrontUri == uri) dniFrontName = name
+            }
         }
     }
     val dniBackPicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
         if (uri != null) {
             dniBackUri = uri
+            scope.launch {
+                val name = resolveDisplayNameIO(context, uri)
+                if (dniBackUri == uri) dniBackName = name
+            }
         }
     }
     val licensePicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
         if (uri != null) {
             licenseUri = uri
+            scope.launch {
+                val name = resolveDisplayNameIO(context, uri)
+                if (licenseUri == uri) licenseName = name
+            }
         }
     }
     val soatPicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
         if (uri != null) {
             soatUri = uri
+            scope.launch {
+                val name = resolveDisplayNameIO(context, uri)
+                if (soatUri == uri) soatName = name
+            }
         }
     }
     val propertyCardPicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
         if (uri != null) {
             propertyCardUri = uri
+            scope.launch {
+                val name = resolveDisplayNameIO(context, uri)
+                if (propertyCardUri == uri) propertyCardName = name
+            }
         }
     }
```

#### Por que mejora la eficiencia y el rendimiento
`SharedPreferencesTokenStore` difiere la apertura y lectura del archivo XML de preferencias hasta su primer uso real manteniendo seguridad multihilo mediante doble comprobacion (`@Volatile loaded` + `@Synchronized ensureLoaded()`). Por su parte, mover `ContentResolver.query` a `Dispatchers.IO` libera el hilo principal de Compose durante la seleccion de documentos y evita condiciones de carrera mediante la comprobacion del ultimo `Uri` seleccionado antes de mutar el nombre mostrado.

---

## P3-2: Backend Middleware, Recorder Unificado y Cache de Zona Horaria

### P3-2A: Middleware `LimitRequestBody` con `http.MaxBytesReader` montado en REST `/api/v1`

#### Problema que existia
Aunque `httpx.DecodeJSON` aplica un limite de lectura usando `defaultMaxBodyBytes` (`1 << 20`, 1 MiB) o `WithMaxBytes(...)`, no existia un middleware global en el grupo REST `/api/v1` que envolviera `r.Body` con `http.MaxBytesReader` en la capa de transporte antes de que cualquier handler leyera o procesara el flujo.

#### Como se manifestaba
Un cliente podia enviar cuerpos HTTP arbitrariamente grandes hacia endpoints REST sin que `r.Body` estuviera acotado desde el middleware de entrada, dependiendo de que cada handler recordara limitar la lectura por su cuenta.

#### Como se soluciono
Se implemento `LimitRequestBody(maxBytes int64) func(http.Handler) http.Handler` en `backend/internal/shared/httpx/middleware.go`, usando `http.MaxBytesReader(w, r.Body, maxBytes)` cuando `r.Body != nil` y tomando `defaultMaxBodyBytes` (`1 MiB`) cuando `maxBytes <= 0`. Luego se monto `rest.Use(httpx.LimitRequestBody(0))` dentro del grupo `rest` en `NewRouter` de `backend/cmd/api/main.go`.

#### Antes y Despues (archivos y lineas exactas del commit `57a4218`)

**1. `backend/internal/shared/httpx/middleware.go`** (`@@ -108,6 +108,22 @@`):
```go
+// LimitRequestBody caps the request body size using http.MaxBytesReader,
+// defaulting to defaultMaxBodyBytes when maxBytes <= 0.
+func LimitRequestBody(maxBytes int64) func(http.Handler) http.Handler {
+	if maxBytes <= 0 {
+		maxBytes = defaultMaxBodyBytes
+	}
+	return func(next http.Handler) http.Handler {
+		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
+			if r.Body != nil {
+				r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
+			}
+			next.ServeHTTP(w, r)
+		})
+	}
+}
```

**2. `backend/cmd/api/main.go`** (`@@ -112,6 +112,7 @@`):
```go
 		restLimiter := httpx.NewRateLimiter(180, time.Minute, nil)
 		api.Group(func(rest chi.Router) {
 			rest.Use(restLimiter.Middleware)
+			rest.Use(httpx.LimitRequestBody(0))
 			rest.Use(httpx.Gzip)
 			rest.Use(httpx.Timeout(defaultRESTTimeout))
```

#### Por que mejora la eficiencia y el rendimiento
`http.MaxBytesReader` corta la lectura en el propio `Body` al superar el umbral de 1 MiB y marca la conexion como no reutilizable si el cliente intenta seguir enviando datos, previniendo consumo innecesario de CPU, ancho de banda interno y memoria heap en la capa REST sin imponer sobrecosto a rutas excluidas como `/api/v1/ws`.

---

### P3-2B: Reutilizacion de `*responseRecorder` en `Recoverer` y supresion de log `INFO` en `/livez`

#### Problema que existia
1. En `middleware.go`, tanto `StructuredLogger` como `Recoverer` creaban incondicionalmente una nueva instancia de `&responseRecorder{ResponseWriter: w, status: http.StatusOK}` por cada request. Cuando ambos estaban apilados (`StructuredLogger` -> `Recoverer`), cada solicitud envolvia `w` dos veces.
2. `StructuredLogger` emitia un registro `INFO` (`http_request`) para todas las peticiones a `/livez`, incluidos los checks de liveness exitosos (`200 OK`).

#### Como se manifestaba
- En cada peticion HTTP se asignaba un segundo struct `responseRecorder` en heap y todas las llamadas a `Write`, `WriteHeader`, `Flush` o `Unwrap` atravesaban un nivel extra de indireccion.
- Los health checks periodicos de plataforma hacia `/livez` generaban lineas `INFO` continuas en stdout aun cuando el servicio estaba sano.

#### Como se soluciono
1. En `Recoverer`, se verifica mediante type assertion `rec, ok := w.(*responseRecorder)` si el `ResponseWriter` ya es un `*responseRecorder` (por ejemplo provisto por `StructuredLogger`), creando uno nuevo solo en caso contrario (`!ok`).
2. En `StructuredLogger`, antes de construir los atributos `slog` y escribir el log, se corta temprano con `if r.URL.Path == "/livez" && rec.status < http.StatusBadRequest { return }`, conservando unicamente los logs `WARN` (>=400) y `ERROR` (>=500) en `/livez`.

#### Antes y Despues (archivos y lineas exactas del commit `57a4218`)

**`backend/internal/shared/httpx/middleware.go`** (`@@ -119,6 +135,10 @@` y `@@ -149,7 +169,10 @@`):

Antes:
```go
 			rec := &responseRecorder{ResponseWriter: w, status: http.StatusOK}
 			next.ServeHTTP(rec, r)
 
 			duration := time.Since(start)
...
 func Recoverer(logger *slog.Logger) func(http.Handler) http.Handler {
...
 		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
-			rec := &responseRecorder{ResponseWriter: w, status: http.StatusOK}
+			rec, ok := w.(*responseRecorder)
+			if !ok {
+				rec = &responseRecorder{ResponseWriter: w, status: http.StatusOK}
+			}
```

Despues:
```go
 			rec := &responseRecorder{ResponseWriter: w, status: http.StatusOK}
 			next.ServeHTTP(rec, r)
 
+			if r.URL.Path == "/livez" && rec.status < http.StatusBadRequest {
+				return
+			}
+
 			duration := time.Since(start)
```
```go
+			rec, ok := w.(*responseRecorder)
+			if !ok {
+				rec = &responseRecorder{ResponseWriter: w, status: http.StatusOK}
+			}
```

#### Por que mejora la eficiencia y el rendimiento
Reutilizar `*responseRecorder` elimina una asignacion por solicitud HTTP y mantiene la cadena `Unwrap()` con un solo nivel de envoltura mientras conserva la compatibilidad cuando `Recoverer` se usa de forma aislada. Silenciar los logs `INFO` de `/livez < 400` evita construir el slice de `slog.Attr`, formatear `duration_ms` y serializar JSON en cada probe de vida exitoso.

---

### P3-2C: Cache de `time.LoadLocation("America/Lima")` con `sync.Once`

#### Problema que existia
En `backend/internal/modules/messaging_safety_support/repository.go`, la funcion `limaLocation()` llamaba directamente a `time.LoadLocation("America/Lima")` en cada invocacion.

#### Como se manifestaba
Cada calculo de fecha/plazo en `America/Lima` dentro del repositorio de mensajeria, seguridad y soporte ejecutaba `time.LoadLocation("America/Lima")`, lo cual implica busqueda y lectura/parseo repetido de informacion tzdata en lugar de reutilizar un unico `*time.Location` inmutable.

#### Como se soluciono
Se introdujeron variables de paquete `limaLocOnce sync.Once` y `cachedLimaLoc *time.Location` para cargar `"America/Lima"` una sola vez de forma segura ante concurrencia (con fallback a `time.FixedZone("PET", -5*3600)` en caso de error) y devolver siempre el puntero cacheado.

#### Antes y Despues (archivos y lineas exactas del commit `57a4218`)

**`backend/internal/modules/messaging_safety_support/repository.go`** (`@@ -6,6 +6,7 @@` y `@@ -79,12 +80,21 @@`):

Antes:
```go
 func limaLocation() *time.Location {
-	loc, err := time.LoadLocation("America/Lima")
-	if err != nil {
-		return time.FixedZone("PET", -5*3600)
-	}
-	return loc
+	limaLocOnce.Do(func() {
...
```

Despues:
```go
+var (
+	limaLocOnce   sync.Once
+	cachedLimaLoc *time.Location
+)
+
 func limaLocation() *time.Location {
+	limaLocOnce.Do(func() {
+		loc, err := time.LoadLocation("America/Lima")
+		if err != nil {
+			cachedLimaLoc = time.FixedZone("PET", -5*3600)
+			return
+		}
+		cachedLimaLoc = loc
+	})
+	return cachedLimaLoc
 }
```

#### Por que mejora la eficiencia y el rendimiento
`sync.Once` garantiza inicializacion unica libre de data races bajo goroutines concurrentes y convierte las invocaciones posteriores de `limaLocation()` en una lectura rapida de puntero en memoria, evitando I/O y asignaciones de `tzdata`.

---

## P3-3: Dashboard & Nginx Pulido UI y Disco

### P3-3A: `limaDateFormatter` compartido y skip temprano en `renderTeam()` oculto

#### Problema que existia
1. En `dashboard/app.js`, la funcion `formatDate(iso)` invocaba `d.toLocaleString("es-PE", { timeZone: "America/Lima", ... })` en cada llamada, instanciando internamente opciones de `Intl.DateTimeFormat` para cada fila y campo de fecha renderizado.
2. La funcion `renderTeam()` unicamente validaba `if (!isAdmin()) return;`, por lo que un administrador re-renderizaba toda la tabla DOM del equipo incluso cuando estaba viendo otra pestana y `els.teamPane` permanecia oculto.

#### Como se manifestaba
Al poblar listas de casos o refrescar datos en el panel, se repetian construcciones de formateadores de fecha por celda y manipulaciones innecesarias del `tbody` de equipo mientras el usuario estaba trabajando en la cola o en el inspector.

#### Como se soluciono
1. Se creo una instancia unica a nivel de modulo `limaDateFormatter = new Intl.DateTimeFormat("es-PE", ...)` reutilizada por `formatDate(iso)` mediante `limaDateFormatter.format(d)`.
2. En `renderTeam()`, se amplio la guarda inicial a `if (state.activeTab !== "team" || els.teamPane.hidden || !isAdmin()) return;`.

#### Antes y Despues (archivos y lineas exactas del commit `57a4218`)

**`dashboard/app.js`** (`@@ -1,5 +1,13 @@`, `@@ -358,14 +366,7 @@` y `@@ -1207,7 +1208,7 @@`):

Antes:
```javascript
 function formatDate(iso) {
   if (!iso) return "-";
   const d = new Date(iso);
   if (Number.isNaN(d.getTime())) return iso;
-  return d.toLocaleString("es-PE", {
-    timeZone: "America/Lima",
-    year: "numeric",
-    month: "2-digit",
-    day: "2-digit",
-    hour: "2-digit",
-    minute: "2-digit"
-  });
 }
...
 function renderTeam() {
-  if (!isAdmin()) return;
```

Despues:
```javascript
 const STORAGE_KEY = "oneroute_reviewer_session_v1";
 const DOC_CACHE_TTL_MS = 120000;
+const limaDateFormatter = new Intl.DateTimeFormat("es-PE", {
+  timeZone: "America/Lima",
+  year: "numeric",
+  month: "2-digit",
+  day: "2-digit",
+  hour: "2-digit",
+  minute: "2-digit"
+});
...
+  return limaDateFormatter.format(d);
...
 function renderTeam() {
+  if (state.activeTab !== "team" || els.teamPane.hidden || !isAdmin()) return;
```

#### Por que mejora la eficiencia y el rendimiento
Reutilizar una unica instancia de `Intl.DateTimeFormat` evita reconstruir el objeto ICU/locale en cada celda de fecha, y el retorno temprano en `renderTeam()` evita operaciones `replaceChildren()` y creacion de nodos DOM cuando la pestana `team` no esta visible.

---

### P3-3B: Contenedor `.table-wrap` con altura acotada y cabeceras `thead th` sticky

#### Problema que existia
En `dashboard/styles.css`, `.table-wrap` solo tenia `overflow-x: auto;`, sin altura maxima vertical ni cabeceras fijas.

#### Como se manifestaba
Cuando la cola de revision o tabla de equipo crecia en filas, la tabla se extendia verticalmente forzando el scroll completo de toda la pagina y haciendo desaparecer los encabezados de columna al desplazarse hacia abajo.

#### Como se soluciono
Se agrego `max-height: calc(100vh - 340px);`, `min-height: 220px;` y `overflow-y: auto;` en `.table-wrap`, junto con la regla `.table-wrap thead th` usando `position: sticky; top: 0; z-index: 1; background: var(--surface-subtle);`.

#### Antes y Despues (archivos y lineas exactas del commit `57a4218`)

**`dashboard/styles.css`** (`@@ -456,7 +456,17 @@`):

Antes:
```css
 .table-wrap {
   overflow-x: auto;
 }
```

Despues:
```css
 .table-wrap {
+  max-height: calc(100vh - 340px);
+  min-height: 220px;
   overflow-x: auto;
+  overflow-y: auto;
+}
+
+.table-wrap thead th {
+  position: sticky;
+  top: 0;
+  z-index: 1;
+  background: var(--surface-subtle);
 }
```

#### Por que mejora la eficiencia y el rendimiento
Aisla el scroll de la tabla dentro de su propio contenedor de altura acotada y mantiene los encabezados siempre visibles sin recurrir a listeners `scroll` en JavaScript.

---

### P3-3C: Desactivacion de `access_log` para archivos estaticos en Nginx

#### Problema que existia
En `dashboard/nginx.conf`, el bloque `location ~* \.(?:css|js|svg|png|webp|ico)$` no desactivaba el registro de accesos.

#### Como se manifestaba
Cada carga del dashboard generaba entradas de access log en Nginx para cada archivo estatico (CSS, JS, SVG, imagenes e iconos), incrementando escritura en disco o salida de logs de contenedor sin valor diagnostico equivalente al trafico de API/HTML.

#### Como se soluciono
Se agrego `access_log off;` dentro del bloque de ubicacion de archivos estaticos en `dashboard/nginx.conf`.

#### Antes y Despues (archivos y lineas exactas del commit `57a4218`)

**`dashboard/nginx.conf`** (`@@ -29,6 +29,7 @@`):

Antes:
```nginx
     location ~* \.(?:css|js|svg|png|webp|ico)$ {
         include /etc/nginx/conf.d/security-headers.inc;
         add_header Cache-Control "public, max-age=3600, must-revalidate" always;
         etag on;
```

Despues:
```nginx
     location ~* \.(?:css|js|svg|png|webp|ico)$ {
+        access_log off;
         include /etc/nginx/conf.d/security-headers.inc;
         add_header Cache-Control "public, max-age=3600, must-revalidate" always;
         etag on;
```

#### Por que mejora la eficiencia y el rendimiento
Elimina el trabajo de formateo y escritura de access logs de Nginx por cada recurso estatico servido, reduciendo I/O de disco y ruido de logs en produccion.

---

## Verificacion y Pruebas Ejecutadas

### 1. Nuevos tests unitarios y de integracion agregados en el commit `57a4218`

- **`backend/internal/shared/httpx/middleware_test.go`** (`+231` lineas):
  - `TestLimitRequestBody`: verifica rechazo con HTTP `413` y envelope `PAYLOAD_TOO_LARGE` en `DecodeJSON` cuando supera el limite, aceptacion dentro del limite, valor por defecto de `1 MiB` cuando `maxBytes <= 0` y manejo seguro de `r.Body == nil`.
  - `TestRecoverer_ReusesResponseRecorder`: verifica que `Recoverer` bajo `StructuredLogger` reutiliza el mismo `*responseRecorder` (un solo nivel en `Unwrap()`), responde `500 INTERNAL_ERROR` antes de `WriteHeader`, registra `panic_recovered` y `http_request`, no sobreescribe headers si el panic ocurre despues de `WriteHeader`, y funciona de manera independiente sin `StructuredLogger`.
  - `TestStructuredLogger_LivezSilencesInfoOnly`: verifica que `/livez` `200` no emite logs `INFO`, mientras que `/livez` `400` registra `WARN`, `/livez` `503` registra `ERROR` y rutas normales como `/api/v1/trips` `200` siguen registrando `INFO`.
- **`backend/cmd/api/main_test.go`** (`+38` lineas):
  - `TestREST_LimitRequestBodyAndLivezLogging`: verifica en el router completo `NewRouter(...)` que `POST /api/v1/auth/login` con cuerpo > `1 MiB` responde `413 Request Entity Too Large` y que `GET /livez` responde `200` sin emitir logs `INFO`.
- **`backend/internal/modules/messaging_safety_support/repository_p2_test.go`** (`+26` lineas):
  - `TestLimaLocationCachesPointer`: lanza 16 goroutines concurrentes sobre `limaLocation()` y comprueba que todas obtienen exactamente el mismo puntero `*time.Location` cacheado.

### 2. Resultados de ejecucion observados en el estado actual del repositorio (`57a4218`)

- **Suite completa Backend Go (`backend/`):**
  - Comando: `make test` (ejecuta `go test -v -race ./...` en contenedor `golang:1.23`), codigo de salida `0`.
- **Ejecucion sin cache con detector de data races en los 3 paquetes Backend modificados:**
  - Comando: `go test -race -count=1 ./cmd/api/... ./internal/shared/httpx/... ./internal/modules/messaging_safety_support/...` (en `golang:1.23`), codigo de salida `0`:
    - `ok github.com/glimp-ly/oneroute/backend/cmd/api 1.563s`
    - `ok github.com/glimp-ly/oneroute/backend/internal/shared/httpx 1.147s`
    - `ok github.com/glimp-ly/oneroute/backend/internal/modules/messaging_safety_support 1.028s`
- **Build y pruebas unitarias Android (`android/`):**
  - Comando: `./gradlew testDebugUnitTest --no-daemon --console=plain`, codigo de salida `0`:
    - Tareas clave verificadas: `:app:compileDebugKotlin`, `:app:compileDebugUnitTestKotlin`, `:app:testDebugUnitTest`.
    - Resultado: `BUILD SUCCESSFUL in 10s` (`26 actionable tasks: 1 executed, 25 up-to-date`).
