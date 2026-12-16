package com.oneroute.feature.trips

import android.widget.Toast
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
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowRight
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.DirectionsCar
import androidx.compose.material.icons.rounded.Eco
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.FilterList
import androidx.compose.material.icons.rounded.Groups
import androidx.compose.material.icons.rounded.LocationOn
import androidx.compose.material.icons.rounded.Navigation
import androidx.compose.material.icons.rounded.NotificationsActive
import androidx.compose.material.icons.rounded.Payments
import androidx.compose.material.icons.rounded.Person
import androidx.compose.material.icons.rounded.Route
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.PrimaryTabRow
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Tab
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppBottomBar
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.AvatarBadge
import com.oneroute.core.components.CallButton
import com.oneroute.core.components.DriverMiniCard
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.OutlinedPillButton
import com.oneroute.core.components.PrimaryPillButton
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.SectionHeader
import com.oneroute.core.components.StatusPill
import com.oneroute.core.components.TonalPillButton
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.maps.estimateDriverEtaMinutes
import com.oneroute.core.maps.formatApproxDistance
import com.oneroute.core.maps.formatDepartureBadge
import com.oneroute.core.maps.haversineKm
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.Route
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.CardSurface
import com.oneroute.core.theme.EcoContainer
import com.oneroute.core.theme.EcoTeal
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
import com.oneroute.data.model.RideRequest
import com.oneroute.data.model.RideRequestStatus
import com.oneroute.data.model.ScheduledTrip
import com.oneroute.data.model.TripRole
import com.oneroute.data.remote.bookings.LocalBookingsController
import com.oneroute.data.remote.routes.LocalRoutesController
import java.time.Instant
import java.time.OffsetDateTime
import java.time.temporal.ChronoUnit

@Composable
fun MyTripsScreen(initialRole: Int, state: AppState, nav: AppNavigator, focusedTripId: String? = null) {
    val context = LocalContext.current
    val bookingsController = LocalBookingsController.current
    val routesController = LocalRoutesController.current
    val isDriver = state.driverModeEnabled
    LaunchedEffect(bookingsController, routesController, state.isAuthenticated, isDriver) {
        if (state.isAuthenticated) {
            bookingsController?.syncMyBookings()
            if (isDriver) {
                routesController?.refreshDriverTrips()
            }
        }
    }
    val selectedRole = state.activeTripRole
    val filteredTrips = state.scheduledTripsForActiveRole.sortedByDescending { it.id == focusedTripId }

    var showIncomingRequests by remember { mutableStateOf(false) }
    var holdDialogRequest by remember { mutableStateOf<RideRequest?>(null) }
    var modifyTripTarget by remember { mutableStateOf<ScheduledTrip?>(null) }

    if (showIncomingRequests) {
        IncomingRequestsDialog(
            requests = state.incomingPendingRequests.filter { focusedTripId == null || it.tripId == focusedTripId },
            state = state,
            onDismiss = { showIncomingRequests = false }
        )
    }

    holdDialogRequest?.let { req ->
        PassengerHoldConfirmationDialog(
            request = req,
            state = state,
            onDismiss = { holdDialogRequest = null },
            onConfirmed = { holdDialogRequest = null }
        )
    }

    modifyTripTarget?.let { trip ->
        ModifyReservationDialog(
            trip = trip,
            state = state,
            onDismiss = { modifyTripTarget = null }
        )
    }

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Mis Viajes",
                subtitle = "ONE ROUTE",
                showBrandLogo = true,
                onNotifications = { nav.navigate(Route.Notifications) },
                unreadNotifications = state.unreadNotifications,
                avatarInitials = state.currentUser.initials,
                onAvatarClick = { nav.selectTab(MainTab.PERFIL) }
            )
        },
        bottomBar = {
            AppBottomBar(
                MainTab.MIS_VIAJES,
                onSelect = nav::selectTab,
                tripBadge = filteredTrips.size,
                driverMode = isDriver
            )
        },
        floatingActionButton = {
            if (isDriver) {
                ExtendedFloatingActionButton(
                    onClick = { nav.navigate(Route.CreateTrip) },
                    containerColor = PrimaryBlue,
                    contentColor = Color.White,
                    shape = CircleShape,
                    icon = { Icon(Icons.Rounded.Add, contentDescription = null) },
                    text = { Text("Publicar Viaje", style = MaterialTheme.typography.labelLarge) }
                )
            }
        },
        containerColor = CanvasBackground
    ) { padding ->
        Column(Modifier.padding(top = padding.calculateTopPadding())) {
            PrimaryTabRow(selectedTabIndex = 0, containerColor = CardSurface, contentColor = PrimaryBlue) {
                Tab(
                    selected = true,
                    onClick = {},
                    text = { Text("Próximos (${filteredTrips.size})", style = MaterialTheme.typography.labelLarge) }
                )
                Tab(
                    selected = false,
                    onClick = { nav.navigate(Route.TripHistory) },
                    text = { Text("Historial (${state.historyTrips.size})", style = MaterialTheme.typography.labelLarge, color = TextSecondary) }
                )
            }

            ScreenList(
                padding = androidx.compose.foundation.layout.PaddingValues(bottom = padding.calculateBottomPadding())
            ) {
                item {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        StatusPill(
                            text = if (isDriver) "Vista: Modo Conductor" else "Vista: Modo Pasajero",
                            container = PrimaryContainer,
                            content = PrimaryBlueDark,
                            icon = if (isDriver) Icons.Rounded.DirectionsCar else Icons.Rounded.Person
                        )
                        Text(
                            text = "Cambia en el menú",
                            style = MaterialTheme.typography.bodySmall,
                            color = TextMuted
                        )
                    }
                }

                if (selectedRole == TripRole.DRIVER && state.incomingPendingRequests.isNotEmpty()) {
                    item {
                        AppCard(onClick = { showIncomingRequests = true }, container = WarningContainer, corner = 20) {
                            Row(Modifier.padding(14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                                IconBubble(Icons.Rounded.NotificationsActive, size = 38, container = CardSurface, tint = WarningAmber)
                                Column(Modifier.weight(1f)) {
                                    Text("${state.incomingPendingRequests.size} solicitud(es) entrante(s)", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                    Text("Tienes 60 segundos para aceptar o rechazar", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                }
                                StatusPill("Responder", container = PrimaryBlue, content = Color.White)
                            }
                        }
                    }
                }

                if (selectedRole == TripRole.PASSENGER && state.passengerActiveRequests.isNotEmpty()) {
                    item {
                        SectionHeader("Solicitudes en curso", badge = state.passengerActiveRequests.size.toString())
                    }
                    items(state.passengerActiveRequests, key = { it.id }) { req ->
                        AppCard(container = PrimaryContainer, corner = 20) {
                            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                                    Text(req.tripTitle, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                    StatusPill(req.status.label, container = CardSurface, content = PrimaryBlueDark)
                                }
                                Text("${req.seatsRequested} asiento(s) • S/ ${req.estimatedPrice}.00 PEN", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    if (req.status == RideRequestStatus.ACEPTADA_HOLD) {
                                        PrimaryPillButton(
                                            text = "Confirmar ahora (60 s)",
                                            modifier = Modifier.weight(1f),
                                            onClick = { holdDialogRequest = req }
                                        )
                                    } else if (!state.isAuthenticated) {
                                        TonalPillButton(
                                            text = "Simular aceptación",
                                            modifier = Modifier.weight(1f),
                                            onClick = { state.acceptRideRequest(req.id) }
                                        )
                                    }
                                    OutlinedPillButton(
                                        text = "Cancelar",
                                        modifier = Modifier.weight(0.7f),
                                        onClick = {
                                            if (bookingsController != null && state.isAuthenticated) {
                                                bookingsController.cancelRequest(req.id) { _, msg ->
                                                    Toast.makeText(context, msg, Toast.LENGTH_SHORT).show()
                                                }
                                            } else {
                                                state.cancelPendingRequestByPassenger(req.id)
                                            }
                                        }
                                    )
                                }
                            }
                        }
                    }
                }

                filteredTrips.firstOrNull()?.let { next ->
                    val gps = state.gpsSnapshot(next.id)
                    val driverPt = gps?.let { MapLatLng(it.lat, it.lng) }
                        ?: if (next.driverLat != null && next.driverLng != null) MapLatLng(next.driverLat, next.driverLng) else null
                    val pickupPt = if (next.pickupLat != null && next.pickupLng != null) MapLatLng(next.pickupLat, next.pickupLng) else null
                    val etaMin = estimateDriverEtaMinutes(driverPt, pickupPt)
                    val isImmediateOrActive = next.isImmediate ||
                        next.status.contains("curso", ignoreCase = true) ||
                        next.tripStatus.contains("curso", ignoreCase = true)
                    val effectiveResId = next.reservationId.ifBlank { next.id }
                    val isBoarded = state.isDriverBoarded(effectiveResId)
                    val isNextDriver = next.role == TripRole.DRIVER

                    val minutesUntilDeparture = next.departureIso?.let { iso ->
                        runCatching {
                            ChronoUnit.MINUTES.between(Instant.now(), OffsetDateTime.parse(iso).toInstant())
                        }.getOrNull()
                    }
                    val isImminent = minutesUntilDeparture != null && minutesUntilDeparture in 0..30

                    val bannerTitle = when {
                        isImmediateOrActive && isNextDriver -> "VIAJE EN CURSO"
                        isImmediateOrActive && !isBoarded -> "CONDUCTOR EN CAMINO"
                        isImmediateOrActive -> "VIAJE EN CURSO"
                        isImminent -> "SALIDA INMINENTE"
                        else -> "VIAJE PROGRAMADO"
                    }
                    val bannerPill = when {
                        isImmediateOrActive && isNextDriver -> "En ruta ahora"
                        isImmediateOrActive -> etaMin?.let { "Llega en $it min" } ?: "Salida ahora"
                        else -> formatDepartureBadge(next.departureIso, next.isImmediate, next.tripStatus, etaMin)
                    }
                    val bannerSubtitle = when {
                        isImmediateOrActive && isNextDriver -> "${next.origin} a ${next.destination} • Toca para abrir navegacion"
                        isImmediateOrActive -> {
                            val locStatus = when {
                                driverPt != null && pickupPt != null -> "Conductor a ${formatApproxDistance(haversineKm(driverPt, pickupPt))}"
                                driverPt != null -> "Ubicacion del conductor activa"
                                else -> "Esperando ubicacion del conductor"
                            }
                            "$locStatus • Hacia ${next.destination}"
                        }
                        else -> "${next.origin} a ${next.destination} • Preparate en punto"
                    }
                    val bannerOnClick: () -> Unit = {
                        when {
                            isImmediateOrActive && isNextDriver -> nav.navigate(Route.LiveNavigation(next.id))
                            isImmediateOrActive && !isBoarded -> nav.navigate(Route.MeetingPoint(next.id))
                            isNextDriver -> nav.navigate(Route.ActiveTrip(next.id))
                            else -> nav.navigate(Route.MeetingPoint(next.id))
                        }
                    }

                    item {
                        AppCard(onClick = bannerOnClick, container = PrimaryContainer, corner = 20) {
                            Row(Modifier.padding(14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                                IconBubble(Icons.Rounded.Schedule, size = 38, container = CardSurface, tint = PrimaryBlue)
                                Column(Modifier.weight(1f)) {
                                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                                        Text(bannerTitle, style = MaterialTheme.typography.labelSmall, color = PrimaryBlueDark)
                                        StatusPill(bannerPill, container = CardSurface, content = PrimaryBlue)
                                    }
                                    Spacer(Modifier.height(2.dp))
                                    Text(bannerSubtitle, style = MaterialTheme.typography.bodySmall, color = TextPrimary)
                                }
                            }
                        }
                    }
                }

                item {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        SectionHeader("Viajes Agendados", badge = filteredTrips.size.toString(), modifier = Modifier.weight(1f))
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                            modifier = Modifier.clip(RoundedCornerShape(8.dp)).clickable {
                                Toast.makeText(context, "Mostrando viajes de ${if (!isDriver) "pasajero" else "conductor"}", Toast.LENGTH_SHORT).show()
                            }.padding(6.dp)
                        ) {
                            Icon(Icons.Rounded.FilterList, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(16.dp))
                            Text("Filtrar", style = MaterialTheme.typography.labelLarge, color = PrimaryBlue)
                        }
                    }
                }

                if (filteredTrips.isEmpty()) {
                    item {
                        AppCard(container = SoftContainer) {
                            Column(Modifier.fillMaxWidth().padding(24.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(12.dp)) {
                                Text("No tienes viajes agendados en este rol", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                                PrimaryPillButton(
                                    text = if (!isDriver) "Buscar viaje" else "Publicar viaje",
                                    onClick = { if (!isDriver) nav.selectTab(MainTab.BUSCAR) else nav.navigate(Route.CreateTrip) }
                                )
                            }
                        }
                    }
                } else {
                    items(filteredTrips, key = { it.id }) { trip ->
                        ScheduledTripCard(
                            trip = trip,
                            onOpenActive = { nav.navigate(Route.ActiveTrip(trip.id)) },
                            onOpenMeeting = { nav.navigate(Route.MeetingPoint(trip.id)) },
                            onModify = { modifyTripTarget = trip },
                            onToggleAccepting = {
                                if (state.isAuthenticated && routesController != null) {
                                    routesController.setAccepting(trip.id, acceptsBookings = !trip.acceptsNewBookings)
                                } else {
                                    state.toggleTripAcceptsBookings(trip.id)
                                }
                            },
                            onOpenIncoming = { showIncomingRequests = true },
                            onOpenChat = {
                                val driverName = trip.driver?.name?.substringBefore(' ')
                                val conv = if (driverName != null) state.conversations.firstOrNull { it.name.contains(driverName) } else null
                                if (conv != null) nav.navigate(Route.RideChat(conv.id))
                                else Toast.makeText(context, "Abriendo chat del viaje", Toast.LENGTH_SHORT).show()
                            }
                        )
                    }
                }

                item {
                    val savedKg = (filteredTrips.size * 3.2).coerceAtLeast(3.2)
                    AppCard(container = SoftContainer, corner = 20) {
                        Row(Modifier.padding(14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                            IconBubble(Icons.Rounded.Eco, size = 40, container = EcoContainer, tint = EcoTeal)
                            Column(Modifier.weight(1f)) {
                                Text("Impacto Positivo", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                Text(
                                    "Con tus viajes compartidos ahorras ${"%.1f".format(savedKg)} kg de CO₂ frente a viajar en auto individual.",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = TextSecondary
                                )
                            }
                        }
                    }
                }

                item { Spacer(Modifier.height(64.dp)) }
            }
        }
    }
}

@Composable
private fun RolePill(
    label: String,
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    selected: Boolean,
    modifier: Modifier = Modifier,
    onClick: () -> Unit
) {
    Surface(
        onClick = onClick,
        shape = CircleShape,
        color = if (selected) CardSurface else Color.Transparent,
        shadowElevation = if (selected) 2.dp else 0.dp,
        modifier = modifier
    ) {
        Row(
            Modifier.padding(vertical = 10.dp),
            horizontalArrangement = Arrangement.Center,
            verticalAlignment = Alignment.CenterVertically
        ) {
            if (selected) {
                Icon(Icons.Rounded.Check, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(16.dp))
                Spacer(Modifier.width(4.dp))
            }
            Icon(icon, contentDescription = null, tint = if (selected) PrimaryBlue else TextSecondary, modifier = Modifier.size(16.dp))
            Spacer(Modifier.width(6.dp))
            Text(label, style = MaterialTheme.typography.labelLarge, color = if (selected) PrimaryBlue else TextSecondary)
        }
    }
}

@Composable
private fun ScheduledTripCard(
    trip: ScheduledTrip,
    onOpenActive: () -> Unit,
    onOpenMeeting: () -> Unit,
    onModify: () -> Unit,
    onToggleAccepting: () -> Unit,
    onOpenIncoming: () -> Unit,
    onOpenChat: () -> Unit
) {
    val context = LocalContext.current
    val isImmediateOrActive = trip.isImmediate ||
        trip.status.contains("curso", ignoreCase = true) ||
        trip.tripStatus.contains("curso", ignoreCase = true)
    val topDateBadge = if (isImmediateOrActive) {
        formatDepartureBadge(trip.departureIso, trip.isImmediate, trip.tripStatus)
    } else {
        trip.dateTag
    }
    AppCard(corner = 24) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    StatusPill(topDateBadge, container = PrimaryContainer, content = PrimaryBlueDark)
                    StatusPill(trip.seatInfo, container = SoftContainer, content = TextSecondary)
                }
                if (trip.role == TripRole.PASSENGER) {
                    StatusPill(trip.status, container = SuccessContainer, content = SuccessGreen, icon = Icons.Rounded.Check)
                }
            }

            if (trip.role == TripRole.DRIVER) {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                    Text(trip.status, style = MaterialTheme.typography.labelSmall, color = TextMuted)
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(if (trip.acceptsNewBookings) "Aceptando reservas" else "Reservas pausadas", style = MaterialTheme.typography.labelSmall, color = TextSecondary)
                        Switch(checked = trip.acceptsNewBookings, onCheckedChange = { onToggleAccepting() })
                    }
                }
            }

            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.Bottom) {
                Box(Modifier.weight(1f)) {
                    ScheduledTripTimeline(
                        departure = if (isImmediateOrActive) "Ahora" else trip.departure,
                        origin = trip.origin,
                        originDetail = trip.originDetail,
                        arrival = if (isImmediateOrActive) "En curso" else trip.arrival,
                        destination = trip.destination,
                        destinationDetail = trip.destinationDetail,
                        duration = if (trip.durationMin > 0) "${trip.durationMin} min" else null
                    )
                }
            }

            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                if (trip.role == TripRole.PASSENGER) {
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        Surface(onClick = onOpenMeeting, color = SoftContainer, shape = CircleShape) {
                            Row(Modifier.padding(horizontal = 10.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                Icon(Icons.Rounded.LocationOn, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(14.dp))
                                Text("Encuentro", style = MaterialTheme.typography.labelMedium, color = PrimaryBlue)
                            }
                        }
                        Surface(onClick = onModify, color = SoftContainer, shape = CircleShape) {
                            Row(Modifier.padding(horizontal = 10.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                Icon(Icons.Rounded.Edit, contentDescription = null, tint = PrimaryBlueDark, modifier = Modifier.size(14.dp))
                                Text("Modificar", style = MaterialTheme.typography.labelMedium, color = PrimaryBlueDark)
                            }
                        }
                    }
                } else {
                    Spacer(Modifier.width(1.dp))
                }
                Column(horizontalAlignment = Alignment.End) {
                    Text("S/ ${trip.price}.00", style = MaterialTheme.typography.titleLarge, color = PrimaryBlue)
                    Text(if (trip.role == TripRole.PASSENGER) "PEN estimado" else "PEN proyectados", style = MaterialTheme.typography.bodySmall, color = TextMuted)
                }
            }

            if (trip.role == TripRole.PASSENGER && trip.driver != null) {
                DriverMiniCard(trip.driver) {
                    CallButton(onClick = { Toast.makeText(context, "Llamando a ${trip.driver.name}", Toast.LENGTH_SHORT).show() })
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        Icon(Icons.Rounded.Payments, contentDescription = null, tint = TextMuted, modifier = Modifier.size(16.dp))
                        val methodLabel = trip.paymentMethod?.takeIf { it.isNotBlank() } ?: "Pago directo"
                        Text("Pago acordado: $methodLabel", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                    }
                    Text("Código abordaje: ${trip.boardingCode}", style = MaterialTheme.typography.labelMedium, color = PrimaryBlue)
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    OutlinedPillButton(
                        text = "Chat",
                        icon = Icons.AutoMirrored.Rounded.Chat,
                        modifier = Modifier.weight(0.9f),
                        onClick = onOpenChat
                    )
                    PrimaryPillButton(
                        text = "Ver viaje activo",
                        icon = Icons.Rounded.Navigation,
                        modifier = Modifier.weight(1.2f),
                        onClick = onOpenActive
                    )
                }
            } else {
                Surface(
                    onClick = onOpenIncoming,
                    color = SoftContainer,
                    shape = RoundedCornerShape(16.dp),
                    modifier = Modifier.fillMaxWidth()
                ) {
                    Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically) {
                        AvatarBadge("AR", size = 34)
                        Spacer(Modifier.width(10.dp))
                        Column(Modifier.weight(1f)) {
                            Text(trip.passengersSummary ?: "Sin reservas aún", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                            Text("Toca para revisar solicitudes entrantes", style = MaterialTheme.typography.bodySmall, color = TextSecondary, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                        Icon(Icons.AutoMirrored.Rounded.KeyboardArrowRight, contentDescription = null, tint = TextMuted)
                    }
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    OutlinedPillButton(
                        text = "Detalle de ruta",
                        icon = Icons.Rounded.Route,
                        modifier = Modifier.weight(1f),
                        onClick = onOpenActive
                    )
                    TonalPillButton(
                        text = "Solicitudes (60 s)",
                        icon = Icons.Rounded.Groups,
                        modifier = Modifier.weight(1f),
                        onClick = onOpenIncoming
                    )
                }
            }
        }
    }
}

@Composable
private fun ScheduledTripTimeline(
    departure: String,
    origin: String,
    originDetail: String,
    arrival: String,
    destination: String,
    destinationDetail: String,
    duration: String? = null
) {
    Row(modifier = Modifier.fillMaxWidth()) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.padding(top = 6.dp)) {
            Box(Modifier.size(12.dp).clip(CircleShape).background(PrimaryBlue))
            Box(Modifier.width(2.dp).height(54.dp).background(OutlineSoft))
            Box(Modifier.size(12.dp).clip(CircleShape).background(PrimaryBlueDark))
        }
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(14.dp)) {
            Column {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(departure, style = MaterialTheme.typography.titleLarge, color = TextPrimary, modifier = Modifier.weight(1f))
                    if (duration != null) StatusPill(duration, container = SoftContainer, content = TextSecondary)
                }
                Text(origin, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                if (originDetail.isNotBlank() && originDetail != origin) {
                    Text(originDetail, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                }
            }
            Column {
                Text(arrival, style = MaterialTheme.typography.titleLarge, color = TextPrimary)
                Text(destination, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                if (destinationDetail.isNotBlank() && destinationDetail != destination) {
                    Text(destinationDetail, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                }
            }
        }
    }
}
