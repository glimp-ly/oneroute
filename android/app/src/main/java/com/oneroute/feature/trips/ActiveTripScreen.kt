package com.oneroute.feature.trips

import android.widget.Toast
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.Chat
import androidx.compose.material.icons.rounded.Call
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.DirectionsCar
import androidx.compose.material.icons.rounded.Flag
import androidx.compose.material.icons.rounded.GpsFixed
import androidx.compose.material.icons.rounded.LocationOn
import androidx.compose.material.icons.rounded.Navigation
import androidx.compose.material.icons.rounded.Person
import androidx.compose.material.icons.rounded.Pin
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.QrCode2
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.Shield
import androidx.compose.material.icons.rounded.Traffic
import androidx.compose.material.icons.rounded.Verified
import androidx.compose.material.icons.rounded.Warning
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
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
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.AvatarBadge
import com.oneroute.core.components.DangerPillButton
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.PrimaryPillButton
import com.oneroute.core.components.RatingLabel
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.SectionHeader
import com.oneroute.core.components.StatusPill
import com.oneroute.core.components.TonalPillButton
import com.oneroute.core.maps.LimaCoordinates
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.maps.PublicMapsClient
import com.oneroute.core.maps.TripRoadMap
import com.oneroute.core.maps.estimateDriverEtaMinutes
import com.oneroute.core.maps.formatApproxDistance
import com.oneroute.core.maps.haversineKm
import androidx.compose.material.icons.rounded.MyLocation
import java.util.Locale
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.Route
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.CardSurface
import com.oneroute.core.theme.DangerRed
import com.oneroute.core.theme.OutlineSoft
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.PrimaryBlueDark
import com.oneroute.core.theme.PrimaryContainer
import com.oneroute.core.theme.SoftContainer
import com.oneroute.core.theme.SuccessContainer
import com.oneroute.core.theme.SuccessGreen
import com.oneroute.core.theme.TextMuted
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary
import com.oneroute.core.theme.WarningAmber
import com.oneroute.core.theme.WarningContainer
import com.oneroute.data.model.ScheduledTrip
import com.oneroute.data.model.TripRole
import com.oneroute.data.remote.messaging.LocalMessagingController
import com.oneroute.data.remote.tracking.DeviceLocationHelper
import com.oneroute.data.remote.tracking.LocalTrackingController
import kotlinx.coroutines.launch
import kotlin.math.roundToInt

private data class TripPassenger(
    val name: String,
    val initials: String,
    val rating: Double,
    val trips: Int,
    val seat: String,
    val status: String,
    val destination: String,
    val verified: Boolean
)

private val previewPassengers = listOf(
    TripPassenger("Sofia Morales", "SM", 4.9, 32, "Copiloto", "A bordo (QR Validado)", "Centro Empresarial", true),
    TripPassenger("Diego Valdes", "DV", 4.8, 18, "Trasero Izq.", "A bordo (PIN Validado)", "Plaza Begonias", false),
    TripPassenger("Andrea Ruiz", "AR", 5.0, 45, "Trasero Der.", "Punto proximo", "Espera en vereda", true)
)

@Composable
fun ActiveTripScreen(tripId: String, state: AppState, nav: AppNavigator) {
    val context = LocalContext.current
    val trackingController = LocalTrackingController.current
    val messagingController = LocalMessagingController.current
    val coroutineScope = rememberCoroutineScope()

    val trip = state.scheduledTrip(tripId)
        ?: state.scheduledTrips.firstOrNull { it.reservationId == tripId }
        ?: state.scheduledTrips.firstOrNull()
    val targetTripId = trip?.id ?: tripId
    val effectiveReservationId = trip?.reservationId?.takeIf { it.isNotBlank() } ?: targetTripId
    val isDriver = (trip?.role == TripRole.DRIVER) || state.driverModeEnabled

    DisposableEffect(targetTripId, trackingController, state.isAuthenticated) {
        if (state.isAuthenticated) trackingController?.subscribeTrip(targetTripId)
        onDispose { trackingController?.unsubscribeTrip(targetTripId) }
    }

    val origin = trip?.origin ?: "Miraflores"
    val originDetail = trip?.originDetail ?: origin
    val destination = trip?.destination ?: "San Isidro"
    val destinationDetail = trip?.destinationDetail ?: destination
    val departure = trip?.departure ?: "--:--"
    val arrival = trip?.arrival ?: "--:--"

    val gpsSnapshot = state.gpsSnapshot(targetTripId)
    val remoteStatusRaw = state.remoteTripStatus(targetTripId)
    val normalizedStatus = remoteStatusRaw?.lowercase()
        ?: trip?.status?.lowercase()
        ?: "en_curso"
    val isTripStarted = normalizedStatus.contains("curso") || normalizedStatus.contains("complet")
    val isTripCompleted = normalizedStatus.contains("complet")
    val isBoarded = state.isDriverBoarded(effectiveReservationId)

    val statusBadgeText = when {
        isTripCompleted -> "COMPLETADO"
        isTripStarted -> "EN CURSO"
        normalizedStatus.contains("public") -> "PUBLICADO"
        normalizedStatus.contains("confirm") -> "CONFIRMADO"
        else -> remoteStatusRaw?.replace('_', ' ')?.uppercase() ?: (trip?.status?.uppercase() ?: "PROGRAMADO")
    }

    val progressFraction = when {
        gpsSnapshot != null -> gpsSnapshot.fraccionAvance.toFloat().coerceIn(0f, 1f)
        isTripCompleted -> 1f
        state.isAuthenticated -> if (isTripStarted) 0.1f else 0f
        else -> 0.65f
    }
    val progressPct = (progressFraction * 100).roundToInt().coerceIn(0, 100)
    val totalDurationMin = (trip?.durationMin ?: 45).coerceAtLeast(1)
    val remainingMin = (totalDurationMin * (1f - progressFraction)).roundToInt().coerceAtLeast(0)

    val driverPt = gpsSnapshot?.let { MapLatLng(it.lat, it.lng) }
        ?: if (trip?.driverLat != null && trip.driverLng != null) MapLatLng(trip.driverLat, trip.driverLng) else null
    val pickupPt = if (trip?.pickupLat != null && trip.pickupLng != null) MapLatLng(trip.pickupLat, trip.pickupLng) else null
    val dropoffPt = if (trip?.dropoffLat != null && trip.dropoffLng != null) MapLatLng(trip.dropoffLat, trip.dropoffLng) else null

    val approachingPickup = !isBoarded && !isTripStarted
    val targetPt = if (approachingPickup) (pickupPt ?: dropoffPt) else (dropoffPt ?: pickupPt)
    var liveDistKm by remember(driverPt, targetPt) { mutableStateOf<Double?>(null) }
    var liveEtaMin by remember(driverPt, targetPt) { mutableStateOf<Int?>(null) }
    LaunchedEffect(driverPt, targetPt) {
        if (driverPt != null && targetPt != null) {
            liveDistKm = haversineKm(driverPt, targetPt)
            liveEtaMin = estimateDriverEtaMinutes(driverPt, targetPt)
            val res = runCatching { PublicMapsClient.shared.fetchRoute(driverPt, targetPt) }.getOrNull()
            if (res != null && res.distanceKm > 0.0) {
                liveDistKm = res.distanceKm
                liveEtaMin = res.durationMin.coerceAtLeast(1)
            }
        } else {
            liveDistKm = null
            liveEtaMin = null
        }
    }

    val headlineStatusText = when {
        isTripCompleted -> "Viaje finalizado"
        driverPt != null && targetPt != null && liveDistKm != null -> {
            val eta = liveEtaMin ?: estimateDriverEtaMinutes(driverPt, targetPt) ?: 1
            val targetLabel = if (approachingPickup) "a recogida" else "a destino"
            "$eta min $targetLabel"
        }
        gpsSnapshot != null -> if (remainingMin > 0) "$remainingMin min estimados" else "Llegando a destino"
        state.isAuthenticated && !isTripStarted && trip?.isImmediate != true -> "Listo para iniciar"
        state.isAuthenticated -> "En ruta • Esperando GPS"
        else -> "$remainingMin min restantes"
    }

    val distanceSummaryText = when {
        isTripCompleted -> "Recorrido completado"
        driverPt != null && targetPt != null && liveDistKm != null -> "${formatApproxDistance(liveDistKm!!)} restantes"
        gpsSnapshot != null -> String.format(Locale.US, "GPS: %.4f, %.4f", gpsSnapshot.lat, gpsSnapshot.lng)
        state.isAuthenticated -> if (isTripStarted || trip?.isImmediate == true) "Seguimiento activo" else "Duracion est. $totalDurationMin min"
        else -> "Duracion est. $totalDurationMin min"
    }

    val gpsPillLabel = when {
        gpsSnapshot != null && gpsSnapshot.gpsConfiable -> "GPS Confiable"
        gpsSnapshot != null -> "GPS Activo"
        state.isAuthenticated -> if (isTripStarted) "Esperando GPS" else "Sin iniciar"
        else -> "GPS Activo"
    }

    val boardingCodeDisplay = trip?.boardingCode?.takeIf { it.isNotBlank() }
        ?: trip?.tripCode?.takeIf { it.isNotBlank() }
        ?: "Sin codigo"

    var showSosDialog by remember { mutableStateOf(false) }
    var showTrackingDialog by remember { mutableStateOf(false) }
    var showEarlyFinishDialog by remember { mutableStateOf(false) }
    var showModifyDestDialog by remember { mutableStateOf(false) }

    val effectiveTrip = trip ?: ScheduledTrip(
        id = targetTripId,
        reservationId = effectiveReservationId,
        role = if (isDriver) TripRole.DRIVER else TripRole.PASSENGER,
        dateTag = "HOY",
        seatInfo = "1 asiento",
        status = statusBadgeText,
        departure = departure,
        arrival = arrival,
        origin = origin,
        originDetail = originDetail,
        destination = destination,
        destinationDetail = destinationDetail,
        durationMin = totalDurationMin,
        price = 24
    )

    if (showTrackingDialog) {
        TrackingLinkDialog(trip = effectiveTrip, state = state, onDismiss = { showTrackingDialog = false })
    }

    if (showEarlyFinishDialog) {
        EarlyFinishDialog(
            trip = effectiveTrip,
            state = state,
            onDismiss = { showEarlyFinishDialog = false },
            onFinished = {
                showEarlyFinishDialog = false
                nav.navigate(Route.TripSummary(effectiveTrip.id))
            }
        )
    }

    if (showModifyDestDialog) {
        ModifyReservationDialog(trip = effectiveTrip, state = state, initialTab = 1, onDismiss = { showModifyDestDialog = false })
    }

    if (showSosDialog) {
        val contactsText = state.emergencyContacts.joinToString("\n") { "- ${it.name} (${it.relationship}): ${it.phone}" }
            .ifBlank { "Sin contactos configurados." }
        AlertDialog(
            onDismissRequest = { showSosDialog = false },
            title = { Text("Protocolo de Emergencia SOS") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        "Se registrara tu ubicacion GPS y se enviara alerta a la plataforma y a tus contactos de confianza:",
                        style = MaterialTheme.typography.bodySmall
                    )
                    Text(contactsText, style = MaterialTheme.typography.bodySmall, color = TextPrimary)
                    TextButton(onClick = {
                        showSosDialog = false
                        nav.navigate(Route.EmergencyContacts)
                    }) { Text("Administrar contactos de emergencia") }
                }
            },
            confirmButton = {
                TextButton(onClick = {
                    showSosDialog = false
                    coroutineScope.launch {
                        val loc = DeviceLocationHelper.getLastLocation(context)
                        val fallback = pickupPt ?: dropoffPt ?: LimaCoordinates.resolve(origin)
                        val lat = loc?.first ?: gpsSnapshot?.lat ?: fallback.lat
                        val lng = loc?.second ?: gpsSnapshot?.lng ?: fallback.lng
                        if (messagingController != null) {
                            messagingController.triggerSos(
                                viajeId = targetTripId,
                                lat = lat,
                                lng = lng,
                                description = "Alerta SOS activada en viaje activo ($origin -> $destination)",
                                reservaId = trip?.reservationId?.takeIf { it.isNotBlank() }
                            ) { _, msg ->
                                Toast.makeText(context, msg, Toast.LENGTH_LONG).show()
                            }
                        } else {
                            Toast.makeText(context, "Alerta SOS activada", Toast.LENGTH_LONG).show()
                        }
                    }
                }) { Text("Activar SOS / Emergencia 105", color = DangerRed) }
            },
            dismissButton = {
                TextButton(onClick = { showSosDialog = false }) { Text("Cancelar") }
            }
        )
    }

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Viaje Activo",
                onBack = { nav.back() },
                onHelp = { nav.navigate(Route.HelpCenter) },
                avatarInitials = state.currentUser.initials,
                onAvatarClick = { nav.selectTab(MainTab.PERFIL) }
            )
        },
        containerColor = CanvasBackground
    ) { padding ->
        ScreenList(padding) {
            item {
                AppCard(corner = 24) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            StatusPill(
                                statusBadgeText,
                                container = if (isTripStarted) PrimaryBlue else WarningContainer,
                                content = if (isTripStarted) Color.White else WarningAmber
                            )
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                Icon(Icons.Rounded.Schedule, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(16.dp))
                                Text("Llegada: $arrival hrs", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                            }
                        }

                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.Bottom) {
                            Text(headlineStatusText, style = MaterialTheme.typography.headlineSmall, color = TextPrimary)
                            Text(distanceSummaryText, style = MaterialTheme.typography.bodyMedium, color = TextSecondary)
                        }

                        LinearProgressIndicator(
                            progress = { progressFraction },
                            color = PrimaryBlue,
                            trackColor = OutlineSoft,
                            modifier = Modifier.fillMaxWidth().height(8.dp).clip(CircleShape)
                        )

                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Text("$progressPct% completado", style = MaterialTheme.typography.bodySmall, color = TextMuted)
                            StatusPill(
                                if (gpsSnapshot?.gpsConfiable == true) "Ruta verificada" else if (isTripStarted) "En progreso" else "Pendiente",
                                container = if (isTripStarted) SuccessContainer else SoftContainer,
                                content = if (isTripStarted) SuccessGreen else TextSecondary,
                                icon = Icons.Rounded.Traffic
                            )
                        }

                        var recenterNonce by remember { mutableIntStateOf(0) }
                        TripRoadMap(
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(220.dp)
                                .clip(RoundedCornerShape(18.dp)),
                            progress = progressFraction,
                            tripId = targetTripId,
                            authenticated = state.isAuthenticated,
                            demoOrigin = origin,
                            demoDestination = destination,
                            driverLocation = driverPt,
                            meetingPoint = pickupPt,
                            destinationPoint = dropoffPt,
                            centerTarget = driverPt ?: pickupPt ?: dropoffPt,
                            interactive = true,
                            recenterNonce = recenterNonce
                        ) {
                            Box(Modifier.matchParentSize().padding(10.dp)) {
                                Surface(
                                    onClick = { recenterNonce++ },
                                    color = CardSurface.copy(alpha = 0.92f),
                                    shape = CircleShape,
                                    shadowElevation = 3.dp,
                                    modifier = Modifier.align(Alignment.TopEnd)
                                ) {
                                    Box(Modifier.padding(8.dp), contentAlignment = Alignment.Center) {
                                        Icon(Icons.Rounded.MyLocation, contentDescription = "Centrar mapa", tint = PrimaryBlue, modifier = Modifier.size(18.dp))
                                    }
                                }
                                Surface(
                                    onClick = { nav.navigate(Route.LiveNavigation(targetTripId)) },
                                    color = CardSurface.copy(alpha = 0.92f),
                                    shape = CircleShape,
                                    modifier = Modifier.align(Alignment.BottomStart)
                                ) {
                                    Row(Modifier.padding(horizontal = 10.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                        Icon(Icons.Rounded.Navigation, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(14.dp))
                                        Text("Abrir navegacion en vivo", style = MaterialTheme.typography.labelMedium, color = TextPrimary)
                                    }
                                }
                                StatusPill(
                                    gpsPillLabel,
                                    container = PrimaryBlue,
                                    content = Color.White,
                                    icon = Icons.Rounded.GpsFixed,
                                    modifier = Modifier.align(Alignment.BottomEnd)
                                )
                            }
                        }

                        if (isDriver && !isTripStarted) {
                            PrimaryPillButton(
                                text = "Iniciar viaje",
                                icon = Icons.Rounded.PlayArrow,
                                onClick = {
                                    if (state.isAuthenticated && trackingController != null) {
                                        trackingController.startTrip(
                                            tripId = targetTripId,
                                            onError = { msg -> Toast.makeText(context, msg, Toast.LENGTH_LONG).show() }
                                        )
                                    } else {
                                        state.setRemoteTripStatus(targetTripId, "en_curso")
                                        Toast.makeText(context, "Viaje iniciado", Toast.LENGTH_SHORT).show()
                                    }
                                }
                            )
                        }
                    }
                }
            }

            item {
                AppCard(corner = 24) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Text("Detalles de Ruta", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                            StatusPill("Trayecto Compartido", container = PrimaryContainer, content = PrimaryBlueDark)
                        }
                        Row(Modifier.fillMaxWidth()) {
                            Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.padding(top = 4.dp)) {
                                Box(Modifier.size(12.dp).clip(CircleShape).background(PrimaryBlue))
                                Box(Modifier.width(2.dp).height(44.dp).background(OutlineSoft))
                                Box(Modifier.size(12.dp).clip(CircleShape).background(SuccessGreen))
                            }
                            Spacer(Modifier.width(12.dp))
                            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                                Column {
                                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                                        Text(
                                            if (originDetail != origin) "$origin ($originDetail)" else origin,
                                            style = MaterialTheme.typography.titleSmall,
                                            color = TextPrimary
                                        )
                                        Text(
                                            if (trip?.isImmediate == true) "Ahora" else "$departure hrs",
                                            style = MaterialTheme.typography.bodySmall,
                                            color = TextMuted
                                        )
                                    }
                                    Text(
                                        when {
                                            isTripStarted -> "Punto de partida inicial"
                                            trip?.isImmediate == true -> "Salida inmediata"
                                            else -> "Salida programada"
                                        },
                                        style = MaterialTheme.typography.bodySmall,
                                        color = TextSecondary
                                    )
                                }
                                Column {
                                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                                        Text(
                                            if (destinationDetail != destination) "$destination ($destinationDetail)" else destination,
                                            style = MaterialTheme.typography.titleSmall,
                                            color = TextPrimary
                                        )
                                        StatusPill("Destino", container = SoftContainer, content = PrimaryBlue)
                                    }
                                    Text("Llegada estimada: $arrival hrs", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                }
                            }
                        }
                    }
                }
            }

            if (state.isAuthenticated) {
                if (isDriver) {
                    item {
                        SectionHeader("Abordaje y Pasajeros", badge = trip?.seatInfo ?: "Activo")
                    }
                    item {
                        AppCard(corner = 20) {
                            Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                                    AvatarBadge(state.currentUser.initials, size = 44, verified = state.driverApproved)
                                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                        Text(
                                            trip?.passengersSummary?.takeIf { it.isNotBlank() } ?: "Control de abordaje",
                                            style = MaterialTheme.typography.titleSmall,
                                            color = TextPrimary
                                        )
                                        Text(
                                            trip?.seatInfo ?: "Confirma el abordaje al iniciar el tramo",
                                            style = MaterialTheme.typography.bodySmall,
                                            color = TextSecondary
                                        )
                                    }
                                    if (isBoarded) {
                                        StatusPill("Abordado", container = SuccessContainer, content = SuccessGreen, icon = Icons.Rounded.CheckCircle)
                                    }
                                }
                                if (!isBoarded) {
                                    TonalPillButton(
                                        text = "Confirmar abordaje",
                                        icon = Icons.Rounded.CheckCircle,
                                        onClick = {
                                            if (trackingController != null) {
                                                trackingController.boardPassenger(
                                                    reservationId = effectiveReservationId,
                                                    onError = { msg -> Toast.makeText(context, msg, Toast.LENGTH_LONG).show() }
                                                )
                                            } else {
                                                state.setDriverBoarded(effectiveReservationId)
                                            }
                                        }
                                    )
                                }
                            }
                        }
                    }
                } else {
                    item {
                        SectionHeader("Conductor del Viaje", badge = trip?.seatInfo)
                    }
                    item {
                        val driver = trip?.driver
                        AppCard(corner = 20) {
                            Row(Modifier.padding(14.dp), verticalAlignment = Alignment.CenterVertically) {
                                AvatarBadge(driver?.initials ?: "OR", size = 44, verified = driver?.verified == true)
                                Column(Modifier.weight(1f).padding(horizontal = 12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                        Text(driver?.name ?: "Conductor asignado", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                        if (driver?.verified == true) {
                                            Icon(Icons.Rounded.Verified, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(14.dp))
                                        }
                                    }
                                    if (driver != null) {
                                        RatingLabel(driver.rating, suffix = "• ${driver.totalTrips} viajes")
                                        Text("${driver.vehicle} • ${driver.plate}", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                    } else {
                                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                            Icon(Icons.Rounded.DirectionsCar, contentDescription = null, tint = TextSecondary, modifier = Modifier.size(14.dp))
                                            Text("Vehiculo verificado", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                        }
                                    }
                                }
                                IconButton(
                                    onClick = {
                                        val chatTarget = trip?.reservationId?.takeIf { it.isNotBlank() }
                                            ?: state.conversations.firstOrNull()?.id
                                        if (chatTarget != null) {
                                            nav.navigate(Route.RideChat(chatTarget))
                                        } else {
                                            Toast.makeText(context, "Chat disponible desde Mensajes", Toast.LENGTH_SHORT).show()
                                        }
                                    },
                                    modifier = Modifier.size(36.dp).background(SoftContainer, CircleShape)
                                ) {
                                    Icon(Icons.AutoMirrored.Rounded.Chat, contentDescription = "Chat", tint = PrimaryBlueDark, modifier = Modifier.size(18.dp))
                                }
                            }
                        }
                    }
                }
            } else {
                item {
                    SectionHeader("Pasajeros del Viaje", badge = "${previewPassengers.size} a bordo / esperados")
                }
                items(previewPassengers, key = { it.name }) { p ->
                    AppCard(corner = 20) {
                        Row(Modifier.padding(14.dp), verticalAlignment = Alignment.CenterVertically) {
                            AvatarBadge(p.initials, size = 44, verified = p.verified)
                            Column(Modifier.weight(1f).padding(horizontal = 12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                    Text(p.name, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                    if (p.verified) Icon(Icons.Rounded.Verified, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(14.dp))
                                }
                                RatingLabel(p.rating, suffix = "• ${p.trips} viajes • ${p.seat}")
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    StatusPill(p.status, container = SoftContainer, content = PrimaryBlueDark, icon = if (p.status.contains("QR")) Icons.Rounded.QrCode2 else Icons.Rounded.Pin)
                                    Text(p.destination, style = MaterialTheme.typography.bodySmall, color = TextMuted)
                                }
                            }
                            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                IconButton(
                                    onClick = { Toast.makeText(context, "Llamando a ${p.name}", Toast.LENGTH_SHORT).show() },
                                    modifier = Modifier.size(36.dp).background(SoftContainer, CircleShape)
                                ) { Icon(Icons.Rounded.Call, contentDescription = "Llamar", tint = PrimaryBlueDark, modifier = Modifier.size(18.dp)) }
                                IconButton(
                                    onClick = { Toast.makeText(context, "Abriendo chat con ${p.name}", Toast.LENGTH_SHORT).show() },
                                    modifier = Modifier.size(36.dp).background(SoftContainer, CircleShape)
                                ) { Icon(Icons.AutoMirrored.Rounded.Chat, contentDescription = "Chat", tint = PrimaryBlueDark, modifier = Modifier.size(18.dp)) }
                            }
                        }
                    }
                }
            }

            item {
                Surface(
                    color = SoftContainer,
                    shape = RoundedCornerShape(22.dp),
                    border = BorderStroke(1.dp, OutlineSoft),
                    modifier = Modifier.fillMaxWidth()
                ) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Icon(Icons.Rounded.Shield, contentDescription = null, tint = PrimaryBlue)
                                Text("Seguridad y Asistencia", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                            }
                            StatusPill("24/7 Activo", container = PrimaryBlue, content = Color.White)
                        }
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            Surface(color = CardSurface, shape = RoundedCornerShape(14.dp), modifier = Modifier.weight(1f)) {
                                Column(Modifier.padding(10.dp)) {
                                    Text("Monitoreo Satelital", style = MaterialTheme.typography.labelSmall, color = TextSecondary)
                                    Text(
                                        if (gpsSnapshot != null) "Senal recibida" else "Cabina Protegida",
                                        style = MaterialTheme.typography.titleSmall,
                                        color = TextPrimary
                                    )
                                }
                            }
                            Surface(color = CardSurface, shape = RoundedCornerShape(14.dp), modifier = Modifier.weight(1f)) {
                                Column(Modifier.padding(10.dp)) {
                                    Text("Codigo de Abordaje", style = MaterialTheme.typography.labelSmall, color = TextSecondary)
                                    Text(boardingCodeDisplay, style = MaterialTheme.typography.titleSmall, color = PrimaryBlue)
                                }
                            }
                        }
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Surface(onClick = { showSosDialog = true }, color = CardSurface, shape = CircleShape) {
                                Row(Modifier.padding(horizontal = 10.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                    Icon(Icons.Rounded.Warning, contentDescription = null, tint = DangerRed, modifier = Modifier.size(14.dp))
                                    Text("Boton SOS disponible", style = MaterialTheme.typography.labelMedium, color = DangerRed)
                                }
                            }
                            Text(
                                "Protocolo Seguro >",
                                style = MaterialTheme.typography.labelLarge,
                                color = PrimaryBlue,
                                modifier = Modifier.clickable { nav.navigate(Route.SafetyReports(targetTripId, initialTab = 0)) }
                            )
                        }
                    }
                }
            }

            item {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    PrimaryPillButton(
                        text = "Generar enlace de seguimiento",
                        icon = Icons.Rounded.LocationOn,
                        onClick = { showTrackingDialog = true }
                    )
                    if (!isDriver) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            TonalPillButton(
                                text = "Cambiar destino",
                                modifier = Modifier.weight(1f),
                                onClick = { showModifyDestDialog = true }
                            )
                            TonalPillButton(
                                text = "Finalizar antes",
                                modifier = Modifier.weight(1f),
                                onClick = { showEarlyFinishDialog = true }
                            )
                        }
                    }
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        TonalPillButton(
                            text = "Finalizar viaje",
                            icon = Icons.Rounded.Flag,
                            modifier = Modifier.weight(1f),
                            onClick = {
                                if (state.isAuthenticated && trackingController != null) {
                                    trackingController.completeTrip(
                                        tripId = targetTripId,
                                        onError = { msg -> Toast.makeText(context, msg, Toast.LENGTH_LONG).show() },
                                        onSuccess = { nav.navigate(Route.TripSummary(targetTripId)) }
                                    )
                                } else {
                                    state.completeActiveTrip(targetTripId)
                                    nav.navigate(Route.TripSummary(targetTripId))
                                }
                            }
                        )
                        DangerPillButton(
                            text = "Cancelar",
                            tonal = true,
                            modifier = Modifier.weight(1f),
                            onClick = { nav.navigate(Route.CancelTrip(targetTripId)) }
                        )
                    }
                    TonalPillButton(
                        text = "Reportar incidente o usuario",
                        icon = Icons.Rounded.Warning,
                        onClick = { nav.navigate(Route.SafetyReports(targetTripId, initialTab = 0)) }
                    )
                }
            }
        }
    }
}
