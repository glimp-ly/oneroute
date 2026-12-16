package com.oneroute.feature.trips

import android.Manifest
import android.location.Location
import android.os.SystemClock
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.VolumeOff
import androidx.compose.material.icons.automirrored.rounded.VolumeUp
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.GpsFixed
import androidx.compose.material.icons.rounded.MyLocation
import androidx.compose.material.icons.rounded.QrCode2
import androidx.compose.material.icons.rounded.Share
import androidx.compose.material.icons.rounded.Shield
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.AvatarBadge
import com.oneroute.core.components.CallButton
import com.oneroute.core.components.DangerPillButton
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.RatingLabel
import com.oneroute.core.components.StatusPill
import com.oneroute.core.components.StylizedQrCode
import com.oneroute.core.components.TonalPillButton
import com.oneroute.core.maps.LimaCoordinates
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.maps.PublicMapsClient
import com.oneroute.core.maps.TripRoadMap
import com.oneroute.core.maps.estimateDriverEtaMinutes
import com.oneroute.core.maps.formatApproxDistance
import com.oneroute.core.maps.haversineKm
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.Route
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.CardSurface
import com.oneroute.core.theme.DangerRed
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.PrimaryBlueDark
import com.oneroute.core.theme.PrimaryContainer
import com.oneroute.core.theme.SoftContainer
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary
import com.oneroute.data.model.ScheduledTrip
import com.oneroute.data.model.TripRole
import com.oneroute.data.remote.messaging.LocalMessagingController
import com.oneroute.data.remote.tracking.DeviceLocationHelper
import com.oneroute.data.remote.tracking.LocalTrackingController
import com.oneroute.data.repository.MockRepository
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlin.math.roundToInt

@Composable
fun LiveNavigationScreen(tripId: String, state: AppState, nav: AppNavigator) {
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val trackingController = LocalTrackingController.current
    val messagingController = LocalMessagingController.current
    val coroutineScope = rememberCoroutineScope()

    val trip = state.scheduledTrip(tripId)
        ?: state.scheduledTrips.firstOrNull { it.reservationId == tripId }
    val targetTripId = trip?.id ?: tripId
    val isDriver = (trip?.role == TripRole.DRIVER) || state.driverModeEnabled

    DisposableEffect(targetTripId, trackingController, state.isAuthenticated) {
        if (state.isAuthenticated) trackingController?.subscribeTrip(targetTripId)
        onDispose { trackingController?.unsubscribeTrip(targetTripId) }
    }

    var hasLocationPermission by remember {
        mutableStateOf(DeviceLocationHelper.hasLocationPermission(context))
    }
    val locationPermissionLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestMultiplePermissions()
    ) { grants ->
        hasLocationPermission = grants[Manifest.permission.ACCESS_FINE_LOCATION] == true ||
            grants[Manifest.permission.ACCESS_COARSE_LOCATION] == true
    }

    LaunchedEffect(state.isAuthenticated, hasLocationPermission) {
        if (state.isAuthenticated && !hasLocationPermission) {
            locationPermissionLauncher.launch(
                arrayOf(
                    Manifest.permission.ACCESS_FINE_LOCATION,
                    Manifest.permission.ACCESS_COARSE_LOCATION
                )
            )
        }
    }

    var lastGpsStatus by remember { mutableStateOf<String?>(null) }
    var localDriverLocation by remember { mutableStateOf<MapLatLng?>(null) }

    // Bucle real de telemetria GPS cada 8 segundos para el conductor autenticado.
    LaunchedEffect(targetTripId, isDriver, state.isAuthenticated, hasLocationPermission, trackingController, lifecycleOwner) {
        if (isDriver && DeviceLocationHelper.hasLocationPermission(context)) {
            DeviceLocationHelper.getLastLocation(context)?.let { (lat, lng) ->
                localDriverLocation = MapLatLng(lat, lng)
            }
        }
        if (isDriver && state.isAuthenticated && trackingController != null) {
            var lastSentLat: Double? = null
            var lastSentLng: Double? = null
            var lastSentAtMs = 0L
            val distanceBuffer = FloatArray(1)
            lifecycleOwner.repeatOnLifecycle(Lifecycle.State.STARTED) {
                while (true) {
                    if (DeviceLocationHelper.hasLocationPermission(context)) {
                        val loc = DeviceLocationHelper.getFreshLocation(context)
                        if (loc != null) {
                            localDriverLocation = MapLatLng(loc.first, loc.second)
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
                                trackingController.sendGps(
                                    tripId = targetTripId,
                                    lat = loc.first,
                                    lng = loc.second,
                                    onError = { msg -> lastGpsStatus = msg }
                                )
                                lastSentLat = loc.first
                                lastSentLng = loc.second
                                lastSentAtMs = nowMs
                                lastGpsStatus = "GPS enviado: %.5f, %.5f".format(loc.first, loc.second)
                            }
                        } else {
                            lastGpsStatus = "Esperando ubicacion GPS del dispositivo"
                        }
                    } else {
                        lastGpsStatus = "Otorga permiso de ubicacion para transmitir GPS"
                    }
                    delay(8_000L)
                }
            }
        }
    }

    val driver = trip?.driver ?: if (state.isAuthenticated) null else MockRepository.carlos
    var muted by remember { mutableStateOf(false) }
    var showQr by remember { mutableStateOf(false) }
    var showSos by remember { mutableStateOf(false) }
    var showTracking by remember { mutableStateOf(false) }
    var showEarlyFinish by remember { mutableStateOf(false) }

    val effectiveTrip = trip ?: ScheduledTrip(
        id = targetTripId,
        role = if (isDriver) TripRole.DRIVER else TripRole.PASSENGER,
        dateTag = "HOY",
        seatInfo = "1 asiento",
        status = "En curso",
        departure = "--:--",
        arrival = "--:--",
        origin = "Miraflores",
        originDetail = "Miraflores",
        destination = "San Isidro",
        destinationDetail = "San Isidro",
        durationMin = 42,
        price = 24,
        driver = driver
    )

    val gpsSnapshot = state.gpsSnapshot(targetTripId)
    val driverPt = gpsSnapshot?.let { MapLatLng(it.lat, it.lng) }
        ?: (if (isDriver) localDriverLocation else null)
        ?: if (trip?.driverLat != null && trip.driverLng != null) MapLatLng(trip.driverLat, trip.driverLng) else null
    val pickupPt = if (trip?.pickupLat != null && trip.pickupLng != null) MapLatLng(trip.pickupLat, trip.pickupLng) else null
    val dropoffPt = if (trip?.dropoffLat != null && trip.dropoffLng != null) MapLatLng(trip.dropoffLat, trip.dropoffLng) else null
    val liveProgress = gpsSnapshot?.fraccionAvance?.toFloat()?.coerceIn(0f, 1f) ?: 0f
    val progressPct = (liveProgress * 100).roundToInt().coerceIn(0, 100)
    val totalDurationMin = effectiveTrip.durationMin.coerceAtLeast(1)
    val remainingMin = (totalDurationMin * (1f - liveProgress)).roundToInt().coerceAtLeast(0)
    val boardingCode = trip?.boardingCode?.takeIf { it.isNotBlank() }
        ?: trip?.tripCode?.takeIf { it.isNotBlank() }
        ?: "Sin codigo"

    var navDistKm by remember(driverPt, dropoffPt) { mutableStateOf<Double?>(null) }
    var navEtaMin by remember(driverPt, dropoffPt) { mutableStateOf<Int?>(null) }
    LaunchedEffect(driverPt, dropoffPt) {
        if (driverPt != null && dropoffPt != null) {
            navDistKm = haversineKm(driverPt, dropoffPt)
            navEtaMin = estimateDriverEtaMinutes(driverPt, dropoffPt)
            val res = runCatching { PublicMapsClient.shared.fetchRoute(driverPt, dropoffPt) }.getOrNull()
            if (res != null && res.distanceKm > 0.0) {
                navDistKm = res.distanceKm
                navEtaMin = res.durationMin.coerceAtLeast(1)
            }
        } else {
            navDistKm = null
            navEtaMin = null
        }
    }

    if (showTracking) {
        TrackingLinkDialog(trip = effectiveTrip, state = state, onDismiss = { showTracking = false })
    }

    if (showEarlyFinish) {
        EarlyFinishDialog(
            trip = effectiveTrip,
            state = state,
            onDismiss = { showEarlyFinish = false },
            onFinished = {
                showEarlyFinish = false
                nav.navigate(Route.TripSummary(effectiveTrip.id))
            }
        )
    }

    if (showQr) {
        AlertDialog(
            onDismissRequest = { showQr = false },
            title = { Text("Pase de Abordaje QR") },
            text = {
                Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    StylizedQrCode(code = boardingCode, modifier = Modifier.size(180.dp).clip(RoundedCornerShape(16.dp)))
                    Text("Muestra este codigo ($boardingCode) al conductor", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                }
            },
            confirmButton = { TextButton(onClick = { showQr = false }) { Text("Cerrar") } }
        )
    }

    if (showSos) {
        val contactsText = state.emergencyContacts.joinToString("\n") { "- ${it.name}: ${it.phone}" }
            .ifBlank { "Sin contactos configurados." }
        AlertDialog(
            onDismissRequest = { showSos = false },
            title = { Text("Emergencia SOS 105 / 106") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        "Se enviara tu ubicacion GPS en tiempo real al centro de seguridad y a tus contactos:\n$contactsText",
                        style = MaterialTheme.typography.bodySmall
                    )
                    TextButton(onClick = {
                        showSos = false
                        nav.navigate(Route.EmergencyContacts)
                    }) { Text("Configurar contactos") }
                }
            },
            confirmButton = {
                TextButton(onClick = {
                    showSos = false
                    coroutineScope.launch {
                        val loc = DeviceLocationHelper.getLastLocation(context)
                        val fallback = pickupPt ?: dropoffPt ?: LimaCoordinates.resolve(effectiveTrip.origin)
                        val lat = loc?.first ?: driverPt?.lat ?: fallback.lat
                        val lng = loc?.second ?: driverPt?.lng ?: fallback.lng
                        if (messagingController != null) {
                            messagingController.triggerSos(
                                viajeId = targetTripId,
                                lat = lat,
                                lng = lng,
                                description = "Alerta SOS desde Navegacion En Vivo (${effectiveTrip.origin} -> ${effectiveTrip.destination})",
                                reservaId = trip?.reservationId?.takeIf { it.isNotBlank() }
                            ) { _, msg ->
                                Toast.makeText(context, msg, Toast.LENGTH_LONG).show()
                            }
                        } else {
                            Toast.makeText(context, "Alerta SOS activada", Toast.LENGTH_LONG).show()
                        }
                    }
                }) { Text("Confirmar SOS", color = DangerRed) }
            },
            dismissButton = { TextButton(onClick = { showSos = false }) { Text("Cancelar") } }
        )
    }

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Navegacion En Vivo",
                showBrandLogo = true,
                onBack = { nav.back() },
                avatarInitials = state.currentUser.initials,
                onAvatarClick = { nav.selectTab(MainTab.PERFIL) }
            )
        },
        containerColor = CanvasBackground
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(top = padding.calculateTopPadding())) {
            var recenterNonce by remember { mutableIntStateOf(0) }
            Box(Modifier.fillMaxWidth().weight(1f)) {
                TripRoadMap(
                    modifier = Modifier.fillMaxSize(),
                    progress = liveProgress,
                    tripId = targetTripId,
                    authenticated = state.isAuthenticated,
                    demoOrigin = effectiveTrip.origin,
                    demoDestination = effectiveTrip.destination,
                    driverLocation = driverPt,
                    meetingPoint = pickupPt,
                    destinationPoint = dropoffPt,
                    centerTarget = driverPt ?: pickupPt ?: dropoffPt,
                    interactive = true,
                    recenterNonce = recenterNonce
                )

                Surface(
                    onClick = {
                        if (state.isAuthenticated && !hasLocationPermission) {
                            locationPermissionLauncher.launch(
                                arrayOf(
                                    Manifest.permission.ACCESS_FINE_LOCATION,
                                    Manifest.permission.ACCESS_COARSE_LOCATION
                                )
                            )
                        }
                    },
                    color = CardSurface,
                    shape = RoundedCornerShape(22.dp),
                    shadowElevation = 4.dp,
                    modifier = Modifier.fillMaxWidth().padding(14.dp).align(Alignment.TopCenter)
                ) {
                    Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        IconBubble(Icons.Rounded.GpsFixed, size = 46, container = PrimaryBlue, tint = Color.White)
                        Column(Modifier.weight(1f)) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                Text(
                                    "Hacia ${effectiveTrip.destination}",
                                    style = MaterialTheme.typography.titleMedium,
                                    color = PrimaryBlue
                                )
                                Text(
                                    if (gpsSnapshot != null) "$progressPct%" else if (isDriver) "GPS" else "En vivo",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = TextSecondary
                                )
                            }
                            Text(
                                gpsSnapshot?.let { "Lat %.5f, Lng %.5f".format(it.lat, it.lng) }
                                    ?: lastGpsStatus
                                    ?: "Origen: ${effectiveTrip.origin}",
                                style = MaterialTheme.typography.bodyMedium,
                                color = TextPrimary
                            )
                        }
                        IconButton(onClick = { muted = !muted }) {
                            Icon(if (muted) Icons.AutoMirrored.Rounded.VolumeOff else Icons.AutoMirrored.Rounded.VolumeUp, contentDescription = "Audio", tint = TextSecondary)
                        }
                    }
                }

                Column(
                    Modifier.align(Alignment.CenterEnd).padding(end = 14.dp),
                    horizontalAlignment = Alignment.End,
                    verticalArrangement = Arrangement.spacedBy(10.dp)
                ) {
                    Surface(
                        onClick = { showTracking = true },
                        color = CardSurface,
                        shape = CircleShape,
                        shadowElevation = 3.dp
                    ) {
                        Row(Modifier.padding(horizontal = 14.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            Icon(Icons.Rounded.Share, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(16.dp))
                            Text("Compartir ruta", style = MaterialTheme.typography.labelLarge, color = PrimaryBlue)
                        }
                    }
                    Surface(color = CardSurface, shape = CircleShape, shadowElevation = 3.dp) {
                        IconButton(onClick = {
                            recenterNonce++
                            Toast.makeText(context, "Mapa centrado", Toast.LENGTH_SHORT).show()
                        }) {
                            Icon(Icons.Rounded.MyLocation, contentDescription = "Centrar", tint = TextPrimary)
                        }
                    }
                }
            }

            Surface(
                color = CardSurface,
                shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
                shadowElevation = 10.dp,
                modifier = Modifier.fillMaxWidth()
            ) {
                Column(
                    Modifier.navigationBarsPadding().padding(18.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp)
                ) {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                        Column {
                            val titleText = when {
                                navEtaMin != null && navDistKm != null -> "${navEtaMin} min est. • ${formatApproxDistance(navDistKm!!)}"
                                gpsSnapshot != null -> "$remainingMin min est. • $progressPct%"
                                else -> "${effectiveTrip.origin} -> ${effectiveTrip.destination}"
                            }
                            Text(
                                titleText,
                                style = MaterialTheme.typography.headlineSmall,
                                color = PrimaryBlue
                            )
                            val arrivalText = if (effectiveTrip.isImmediate || effectiveTrip.arrival == "--:--") {
                                "Salida inmediata • ${navEtaMin ?: remainingMin} min restantes"
                            } else {
                                "Llegada estimada: ${effectiveTrip.arrival} hrs"
                            }
                            Text(arrivalText, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                        }
                        StatusPill(
                            if (gpsSnapshot != null) "GPS ACTIVO" else "EN CAMINO",
                            container = PrimaryContainer,
                            content = PrimaryBlueDark
                        )
                    }

                    val counterpartName = driver?.name ?: if (isDriver) state.currentUser.name else "Conductor asignado"
                    val counterpartInitials = driver?.initials ?: state.currentUser.initials
                    val counterpartSub = driver?.let { "${it.vehicle} ${it.color} • ${it.plate}" }
                        ?: "${state.vehicle.model} ${state.vehicle.colorName} • ${state.vehicle.plate}"

                    Surface(color = SoftContainer, shape = RoundedCornerShape(18.dp), modifier = Modifier.fillMaxWidth()) {
                        Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            AvatarBadge(counterpartInitials, size = 44, verified = driver?.verified ?: state.driverApproved)
                            Column(Modifier.weight(1f)) {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    Text(counterpartName, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                    driver?.let { RatingLabel(it.rating) }
                                }
                                Text(counterpartSub, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                            }
                            CallButton(onClick = { Toast.makeText(context, "Contactando a $counterpartName", Toast.LENGTH_SHORT).show() })
                        }
                    }

                    Surface(color = SoftContainer, shape = RoundedCornerShape(18.dp), modifier = Modifier.fillMaxWidth()) {
                        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    Icon(Icons.Rounded.Shield, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(16.dp))
                                    Text("ABORDAJE SEGURO", style = MaterialTheme.typography.labelSmall, color = PrimaryBlueDark)
                                }
                                Text(if (isDriver) "Codigo del viaje" else "Muestra al conductor", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                            }
                            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                                Surface(color = CardSurface, shape = CircleShape, modifier = Modifier.weight(1f)) {
                                    Row(Modifier.padding(horizontal = 14.dp, vertical = 12.dp), horizontalArrangement = Arrangement.Center) {
                                        Text("Codigo: ", style = MaterialTheme.typography.bodyMedium, color = TextSecondary)
                                        Text(boardingCode, style = MaterialTheme.typography.titleMedium, color = PrimaryBlue)
                                    }
                                }
                                Button(
                                    onClick = { showQr = true },
                                    shape = CircleShape,
                                    colors = ButtonDefaults.buttonColors(containerColor = PrimaryBlue),
                                    modifier = Modifier.weight(1f).height(46.dp)
                                ) {
                                    Icon(Icons.Rounded.QrCode2, contentDescription = null, modifier = Modifier.size(18.dp))
                                    Spacer(Modifier.size(6.dp))
                                    Text("Ver QR", style = MaterialTheme.typography.labelLarge)
                                }
                            }
                        }
                    }

                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        TonalPillButton(
                            text = "Finalizar recorrido",
                            icon = Icons.Rounded.CheckCircle,
                            modifier = Modifier.weight(1f),
                            onClick = { showEarlyFinish = true }
                        )
                        DangerPillButton(
                            text = "SOS",
                            modifier = Modifier.weight(0.6f),
                            onClick = { showSos = true }
                        )
                    }
                }
            }
        }
    }
}
