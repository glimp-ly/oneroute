package com.oneroute.feature.home

import androidx.compose.foundation.background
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
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.AltRoute
import androidx.compose.material.icons.automirrored.rounded.Chat
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowRight
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.DirectionsCar
import androidx.compose.material.icons.rounded.Eco
import androidx.compose.material.icons.rounded.LocationOn
import androidx.compose.material.icons.rounded.NearMe
import androidx.compose.material.icons.rounded.NotificationsActive
import androidx.compose.material.icons.rounded.Person
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Shield
import androidx.compose.material.icons.rounded.SwapVert
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import androidx.compose.ui.text.style.TextOverflow
import com.oneroute.core.components.AppBottomBar
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.PrimaryPillButton
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.SectionHeader
import com.oneroute.core.components.StatusPill
import com.oneroute.core.components.TonalPillButton
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.maps.PointPicker
import com.oneroute.core.maps.RoadPreview
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.DataSection
import com.oneroute.core.navigation.Route
import com.oneroute.feature.publish.suggestedPickupPlaces
import com.oneroute.data.model.RouteStop
import com.oneroute.data.model.TripRole
import com.oneroute.data.remote.auth.LocalAuthController
import com.oneroute.data.remote.auth.parsedVehicles
import com.oneroute.data.remote.bookings.LocalBookingsController
import com.oneroute.data.remote.routes.LocalRoutesController
import java.time.LocalDate
import java.time.ZoneId
import java.util.Locale
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.CardSurface
import com.oneroute.core.theme.DangerRed
import com.oneroute.core.theme.EcoContainer
import com.oneroute.core.theme.EcoTeal
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.PrimaryBlueDark
import com.oneroute.core.theme.PrimaryContainer
import com.oneroute.core.theme.SoftContainer
import com.oneroute.core.theme.TextMuted
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary
import com.oneroute.core.theme.WarningAmber
import com.oneroute.core.theme.WarningContainer

private enum class SearchEndpoint { PICKUP, DROPOFF }

@Composable
fun HomeScreen(state: AppState, nav: AppNavigator) {
    val authController = LocalAuthController.current
    val bookingsController = LocalBookingsController.current
    val driverStatus = authController?.driverStatus
    val primaryRemoteVehicle = remember(driverStatus) {
        driverStatus?.parsedVehicles()?.firstOrNull()
    }
    val pickup = state.searchPickup
    val dropoff = state.searchDropoff
    val passengers = state.searchPassengers
    val dates = listOf("Todas", "Hoy", "Mañana")
    val selectedDate = state.searchDateIndex
    val hasBoth = pickup != null && dropoff != null
    val samePoint = hasBoth && pickup?.point == dropoff?.point
    val halfSelected = (pickup == null) != (dropoff == null)
    var editing by rememberSaveable { mutableStateOf<SearchEndpoint?>(null) }
    var road by remember(pickup, dropoff) { mutableStateOf(emptyList<MapLatLng>()) }

    LaunchedEffect(bookingsController, state.isAuthenticated, state.driverModeEnabled, pickup, dropoff, passengers, selectedDate) {
        if (bookingsController == null || !state.isAuthenticated || state.driverModeEnabled || samePoint || halfSelected) {
            return@LaunchedEffect
        }
        val today = LocalDate.now(ZoneId.of("America/Lima"))
        bookingsController.searchTrips(
            useSpatialFilter = hasBoth,
            dateIso = when (selectedDate) {
                1 -> today.toString()
                2 -> today.plusDays(1).toString()
                else -> null
            },
            section = DataSection.HOME_TRIPS
        )
    }

    editing?.let { endpoint ->
        val isPickup = endpoint == SearchEndpoint.PICKUP
        val current = if (isPickup) pickup else dropoff
        // La posición inicial solo centra la cámara. No se envía como un punto del pasajero.
        val camera = pickup?.point ?: dropoff?.point ?: suggestedPickupPlaces.first().let { MapLatLng(it.lat, it.lng) }
        PointPicker(
            label = if (isPickup) "Punto de salida" else "Destino",
            initial = current ?: RouteStop("", camera),
            road = road,
            dismiss = { editing = null },
            locateOnOpen = isPickup && current == null
        ) { stop ->
            if (isPickup) state.selectSearchPoints(stop, dropoff) else state.selectSearchPoints(pickup, stop)
            editing = null
        }
    }

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Inicio",
                showBrandLogo = true,
                onNotifications = { nav.navigate(Route.Notifications) },
                unreadNotifications = state.unreadNotifications,
                avatarInitials = state.currentUser.initials,
                onAvatarClick = { nav.selectTab(MainTab.PERFIL) },
                actions = {
                    IconButton(onClick = { nav.navigate(Route.MessagesInbox) }) {
                        BadgedBox(badge = { if (state.unreadMessages > 0) Badge { Text(state.unreadMessages.toString()) } }) {
                            Icon(Icons.AutoMirrored.Rounded.Chat, contentDescription = "Mensajes", tint = TextSecondary)
                        }
                    }
                }
            )
        },
        bottomBar = {
            AppBottomBar(
                MainTab.INICIO,
                onSelect = nav::selectTab,
                tripBadge = state.scheduledTripsForActiveRole.size,
                driverMode = state.driverModeEnabled
            )
        },
        floatingActionButton = {
            if (state.driverModeEnabled) {
                ExtendedFloatingActionButton(
                    onClick = { nav.navigate(Route.CreateTrip) },
                    containerColor = PrimaryBlue,
                    contentColor = Color.White,
                    shape = CircleShape,
                    icon = { Icon(Icons.Rounded.Add, contentDescription = null) },
                    text = { Text("Publicar viaje", style = MaterialTheme.typography.labelLarge) }
                )
            }
        },
        containerColor = CanvasBackground
    ) { padding ->
        ScreenList(padding) {
            item {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("Hola, ${state.currentUser.firstName}", style = MaterialTheme.typography.headlineMedium, color = TextPrimary)
                    Text(
                        if (state.driverModeEnabled) "Gestiona tus rutas y pasajeros de hoy" else "¿A dónde viajas hoy?",
                        style = MaterialTheme.typography.bodyLarge,
                        color = TextSecondary
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        val locationPillLabel = if (state.driverModeEnabled) "Perú" else pickup?.name.orEmpty().take(24).ifBlank { "Perú" }
                        StatusPill(locationPillLabel, container = PrimaryContainer, content = PrimaryBlueDark, icon = Icons.Rounded.NearMe)
                        StatusPill(
                            if (state.driverModeEnabled) "Modo Conductor" else "Modo Pasajero",
                            container = SoftContainer,
                            content = PrimaryBlue
                        )
                    }
                }
            }

            if (state.driverModeEnabled) {
                item {
                    AppCard(container = SoftContainer, corner = 28) {
                        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                                IconBubble(Icons.Rounded.DirectionsCar, size = 44, container = PrimaryContainer, tint = PrimaryBlueDark)
                                Column(Modifier.weight(1f)) {
                                    Text("Panel de Conductor", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                                    val driverVehicleLabel = if (state.isAuthenticated) {
                                        if (primaryRemoteVehicle != null) {
                                            val modelText = listOfNotNull(
                                                primaryRemoteVehicle.marca.takeIf { it.isNotBlank() },
                                                primaryRemoteVehicle.modelo.takeIf { it.isNotBlank() },
                                                primaryRemoteVehicle.anio?.toString()
                                            ).joinToString(" ")
                                            val plateText = primaryRemoteVehicle.placa.takeIf { it.isNotBlank() }
                                            listOfNotNull(modelText.takeIf { it.isNotBlank() }, plateText)
                                                .joinToString(" • ")
                                                .ifBlank { "Vehículo registrado" }
                                        } else {
                                            "Registra tu vehículo para publicar"
                                        }
                                    } else {
                                        "${state.vehicle.model} ${state.vehicle.year} • ${state.vehicle.plate}"
                                    }
                                    Text(
                                        driverVehicleLabel,
                                        style = MaterialTheme.typography.bodySmall,
                                        color = TextSecondary
                                    )
                                }
                            }
                            PrimaryPillButton(
                                text = "Publicar nuevo viaje",
                                icon = Icons.Rounded.Add,
                                onClick = { nav.navigate(Route.CreateTrip) }
                            )
                            TonalPillButton(
                                text = "Ver mis viajes publicados",
                                icon = Icons.Rounded.DirectionsCar,
                                onClick = { nav.selectTab(MainTab.MIS_VIAJES) }
                            )
                            TonalPillButton(
                                text = "Ver rutas solicitadas por pasajeros",
                                icon = Icons.AutoMirrored.Rounded.AltRoute,
                                onClick = { nav.navigate(Route.RouteRequests) }
                            )
                        }
                    }
                }

                if (state.incomingPendingRequests.isNotEmpty()) {
                    item {
                        AppCard(onClick = { nav.selectTab(MainTab.MIS_VIAJES) }, container = WarningContainer, corner = 20) {
                            Row(Modifier.padding(14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                                IconBubble(Icons.Rounded.NotificationsActive, size = 38, container = CardSurface, tint = WarningAmber)
                                Column(Modifier.weight(1f)) {
                                    Text("${state.incomingPendingRequests.size} solicitud(es) de pasajero", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                    Text("Revisa y responde desde Mis Viajes", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                }
                                StatusPill("Revisar", container = PrimaryBlue, content = Color.White)
                            }
                        }
                    }
                }

                state.scheduledTrips.firstOrNull { it.role == TripRole.DRIVER }?.let { nextDriverTrip ->
                    item {
                        SectionHeader(
                            title = "Tu próximo viaje publicado",
                            badge = nextDriverTrip.dateTag,
                            action = "Mis viajes",
                            onAction = { nav.selectTab(MainTab.MIS_VIAJES) }
                        )
                    }
                    item {
                        AppCard(onClick = { nav.navigate(Route.ActiveTrip(nextDriverTrip.id)) }, corner = 22) {
                            Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                                    Text("${nextDriverTrip.origin} a ${nextDriverTrip.destination}", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                                    StatusPill(nextDriverTrip.departure, container = PrimaryContainer, content = PrimaryBlueDark)
                                }
                                Text(nextDriverTrip.seatInfo, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                            }
                        }
                    }
                }
            } else {
                item {
                    AppCard(container = SoftContainer, corner = 28) {
                        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            Box(Modifier.fillMaxWidth()) {
                                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                    SearchPointBox(
                                        label = "PUNTO DE SALIDA",
                                        value = pickup?.name.orEmpty(),
                                        onClick = { editing = SearchEndpoint.PICKUP },
                                        dotColor = PrimaryBlue,
                                        filledDot = false
                                    )
                                    SearchPointBox(
                                        label = "DESTINO",
                                        value = dropoff?.name.orEmpty(),
                                        onClick = { editing = SearchEndpoint.DROPOFF },
                                        dotColor = DangerRed,
                                        filledDot = true
                                    )
                                }
                                Surface(
                                    onClick = { state.selectSearchPoints(dropoff, pickup) },
                                    shape = CircleShape,
                                    color = PrimaryContainer,
                                    shadowElevation = 2.dp,
                                    modifier = Modifier.align(Alignment.CenterEnd).padding(end = 12.dp).size(40.dp)
                                ) {
                                    Box(contentAlignment = Alignment.Center) {
                                        Icon(Icons.Rounded.SwapVert, contentDescription = "Intercambiar", tint = PrimaryBlueDark)
                                    }
                                }
                            }

                            if (pickup != null && dropoff != null && !samePoint) {
                                CompositionLocalProvider(
                                    LocalRoutesController provides LocalRoutesController.current.takeIf { state.isAuthenticated }
                                ) {
                                    RoadPreview(pickup, dropoff, mapHeight = 184.dp) { road = it?.points.orEmpty() }
                                }
                            } else if (halfSelected || samePoint) {
                                Text(
                                    if (samePoint) "Elige un destino distinto de la salida."
                                    else "Selecciona ambos puntos para ver viajes cercanos.",
                                    style = MaterialTheme.typography.bodySmall, color = TextSecondary
                                )
                            }
                            if (pickup != null || dropoff != null) {
                                TextButton(onClick = {
                                    road = emptyList()
                                    state.selectSearchPoints(null, null)
                                }) {
                                    Text("Limpiar puntos")
                                }
                            }

                            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                QuickSelectorCard(
                                    label = "Fecha",
                                    value = dates[selectedDate],
                                    icon = Icons.Rounded.Schedule,
                                    onClick = { state.updateSearchDateIndex((selectedDate + 1) % dates.size) },
                                    modifier = Modifier.weight(1f)
                                )
                                QuickSelectorCard(
                                    label = "Pasajeros",
                                    value = if (passengers == 1) "1 pasajero" else "$passengers pasajeros",
                                    icon = Icons.Rounded.Person,
                                    onClick = {
                                        state.updateSearchFilters(state.searchOriginQuery, state.searchDestinationQuery, passengers % 4 + 1)
                                    },
                                    modifier = Modifier.weight(1f)
                                )
                            }

                            PrimaryPillButton(
                                text = if (hasBoth) "Ver viajes cercanos" else "Buscar viaje",
                                icon = Icons.Rounded.Search,
                                enabled = !samePoint,
                                onClick = {
                                    if (halfSelected) {
                                        editing = if (pickup == null) SearchEndpoint.PICKUP else SearchEndpoint.DROPOFF
                                    } else nav.selectTab(MainTab.BUSCAR)
                                }
                            )
                        }
                    }
                }

                item {
                    AppCard(
                        onClick = { nav.navigate(Route.RouteRequests) },
                        container = SoftContainer,
                        corner = 22
                    ) {
                        Row(
                            Modifier.padding(14.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp)
                        ) {
                            IconBubble(
                                Icons.AutoMirrored.Rounded.AltRoute,
                                size = 42,
                                container = PrimaryContainer,
                                tint = PrimaryBlueDark
                            )
                            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                Text(
                                    "Solicitar o unirse a una ruta",
                                    style = MaterialTheme.typography.titleSmall,
                                    color = TextPrimary
                                )
                                Text(
                                    "Publica tu trayecto o súmate a una cola compartida",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = TextSecondary
                                )
                            }
                            Icon(
                                Icons.AutoMirrored.Rounded.KeyboardArrowRight,
                                contentDescription = null,
                                tint = TextMuted
                            )
                        }
                    }
                }

                if (!halfSelected && !samePoint) {
                    item {
                        SectionHeader(
                            title = if (hasBoth) "Viajes cercanos" else "Viajes disponibles",
                            action = "Ver todos",
                            onAction = { nav.selectTab(MainTab.BUSCAR) }
                        )
                    }
                    when {
                        hasBoth && (bookingsController == null || !state.isAuthenticated) -> item {
                            AppCard(container = SoftContainer, corner = 20) {
                                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                    Text(
                                        "Inicia sesión para buscar viajes reales cercanos a tu ruta",
                                        style = MaterialTheme.typography.titleSmall,
                                        color = TextPrimary
                                    )
                                    Text(
                                        "Ya puedes revisar tu ruta en el mapa. Inicia sesión para consultar disponibilidad real cerca de tus puntos.",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = TextSecondary
                                    )
                                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                        TextButton(onClick = { nav.navigate(Route.Login) }) {
                                            Text("Iniciar sesión")
                                        }
                                        TextButton(onClick = { nav.selectTab(MainTab.BUSCAR) }) {
                                            Text("Ir a Buscar")
                                        }
                                    }
                                }
                            }
                        }
                        state.bookingsBusy -> item { Text("Buscando viajes…", color = TextSecondary) }
                        state.bookingsError != null -> item { Text(state.bookingsError.orEmpty(), color = DangerRed) }
                        state.availableTrips.isEmpty() -> item {
                            Text(
                                if (hasBoth) "No hay viajes compatibles. Puedes solicitar tu ruta."
                                else "No hay viajes disponibles con estos filtros.",
                                style = MaterialTheme.typography.bodyMedium, color = TextSecondary
                            )
                        }
                        else -> state.availableTrips.take(if (hasBoth) 3 else 1).forEach { trip ->
                            item(key = trip.id) {
                                val detourParts = listOfNotNull(
                                    trip.pickupDetourKm?.let { String.format(Locale.US, "Recogida %.0f m", it * 1000) },
                                    trip.dropoffDetourKm?.let { String.format(Locale.US, "Descenso %.0f m", it * 1000) }
                                )
                                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                    if (hasBoth && detourParts.isNotEmpty()) {
                                        Text(
                                            "Distancia a la ruta · ${detourParts.joinToString(" · ")}",
                                            style = MaterialTheme.typography.labelMedium,
                                            color = PrimaryBlueDark
                                        )
                                    }
                                    AvailableTripCard(
                                        trip = trip,
                                        compact = true,
                                        onClick = { nav.navigate(Route.TripDetail(trip.id)) }
                                    )
                                }
                            }
                        }
                    }
                }
            }

            item {
                AppCard(container = SoftContainer, corner = 22) {
                    Row(Modifier.padding(14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        IconBubble(Icons.Rounded.Eco, size = 44, container = EcoContainer, tint = EcoTeal)
                        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Text("TU IMPACTO ECOLÓGICO", style = MaterialTheme.typography.labelSmall, color = PrimaryBlueDark)
                                StatusPill(
                                    if (state.isAuthenticated) "${state.currentUser.sharedTrips} viajes" else "Nivel 2",
                                    container = CardSurface,
                                    content = TextPrimary
                                )
                            }
                            Text(
                                if (state.isAuthenticated) {
                                    if (state.currentUser.sharedTrips > 0) {
                                        "Llevas ${state.currentUser.sharedTrips} viaje(s) compartido(s) reduciendo emisiones con tu comunidad."
                                    } else {
                                        "Comparte tu primer viaje para empezar a reducir emisiones con tu comunidad."
                                    }
                                } else {
                                    "Has ahorrado 14.2 kg de CO₂ este mes compartiendo auto con tu comunidad."
                                },
                                style = MaterialTheme.typography.bodySmall,
                                color = TextSecondary
                            )
                        }
                    }
                }
            }

            item {
                AppCard(onClick = { nav.navigate(Route.DocumentVerification) }, container = CardSurface, corner = 20) {
                    Row(Modifier.padding(14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        IconBubble(Icons.Rounded.Shield, size = 40, container = SoftContainer, tint = TextPrimary)
                        Column(Modifier.weight(1f)) {
                            Text("Comunidad Segura", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                            Text("Perfiles verificados con DNI y reseñas", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                        }
                        Icon(Icons.AutoMirrored.Rounded.KeyboardArrowRight, contentDescription = null, tint = TextMuted)
                    }
                }
            }

            item { Spacer(Modifier.height(64.dp)) }
        }
    }
}

@Composable
private fun SearchPointBox(
    label: String,
    value: String,
    onClick: () -> Unit,
    dotColor: Color,
    filledDot: Boolean
) {
    Surface(onClick = onClick, color = CardSurface, shape = RoundedCornerShape(18.dp), modifier = Modifier.fillMaxWidth()) {
        Row(Modifier.padding(horizontal = 14.dp, vertical = 12.dp), verticalAlignment = Alignment.CenterVertically) {
            if (filledDot) {
                Icon(Icons.Rounded.LocationOn, contentDescription = null, tint = dotColor, modifier = Modifier.size(20.dp))
            } else {
                Box(
                    Modifier
                        .size(16.dp)
                        .clip(CircleShape)
                        .background(dotColor)
                        .padding(4.dp)
                        .clip(CircleShape)
                        .background(CardSurface)
                )
            }
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f).padding(end = 36.dp)) {
                Text(label, style = MaterialTheme.typography.labelSmall, color = TextMuted)
                Text(
                    value.ifBlank { "Elegir en el mapa" },
                    style = MaterialTheme.typography.titleSmall,
                    color = if (value.isBlank()) TextSecondary else TextPrimary,
                    maxLines = 1, overflow = TextOverflow.Ellipsis
                )
            }
        }
    }
}

@Composable
private fun QuickSelectorCard(
    label: String,
    value: String,
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    onClick: () -> Unit,
    modifier: Modifier = Modifier
) {
    Surface(onClick = onClick, color = CardSurface, shape = RoundedCornerShape(16.dp), modifier = modifier) {
        Row(Modifier.padding(horizontal = 12.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Icon(icon, contentDescription = null, tint = TextSecondary, modifier = Modifier.size(18.dp))
            Column {
                Text(label, style = MaterialTheme.typography.labelSmall, color = TextMuted)
                Text(value, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
            }
        }
    }
}
