package com.oneroute.feature.publish

import androidx.compose.ui.draw.clip
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.oneroute.core.maps.*
import com.oneroute.data.model.RouteStop
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.AltRoute
import androidx.compose.material.icons.automirrored.rounded.ArrowForward
import androidx.compose.material.icons.automirrored.rounded.ExitToApp
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.DirectionsCar
import androidx.compose.material.icons.rounded.ErrorOutline
import androidx.compose.material.icons.rounded.Groups
import androidx.compose.material.icons.rounded.LocationOn
import androidx.compose.material.icons.rounded.MyLocation
import androidx.compose.material.icons.rounded.PersonAdd
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Route
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.PrimaryTabRow
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Tab
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.oneroute.data.remote.tracking.DeviceLocationHelper
import kotlinx.coroutines.launch
import java.time.LocalTime
import java.time.ZoneId
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTextField
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.CounterStepper
import com.oneroute.core.components.DangerPillButton
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.PrimaryPillButton
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.SelectChip
import com.oneroute.core.components.SelectableRow
import com.oneroute.core.components.StatusPill
import com.oneroute.core.components.TonalPillButton
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.Route
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.CardSurface
import com.oneroute.core.theme.DangerContainer
import com.oneroute.core.theme.DangerRed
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
import com.oneroute.data.model.PaymentKind
import com.oneroute.data.remote.routes.AcceptRouteRequestDto
import com.oneroute.data.remote.routes.AcceptRouteRequestResultDto
import com.oneroute.data.remote.routes.CreatePassengerRouteRequestDto
import com.oneroute.data.remote.routes.DriverVehicleDto
import com.oneroute.data.remote.routes.JoinRouteRequestDto
import com.oneroute.data.remote.routes.LocalRoutesController
import com.oneroute.data.remote.routes.OpenRouteFilter
import com.oneroute.feature.home.NearbyRoutePicker
import com.oneroute.data.remote.routes.PointDto
import com.oneroute.data.remote.routes.RouteRequestPassengerDto
import com.oneroute.data.remote.routes.RouteRequestSummaryDto
import java.util.Locale


@Composable
fun RouteRequestsScreen(state: AppState, nav: AppNavigator) {
    val routesController = LocalRoutesController.current
    var selectedTab by rememberSaveable { mutableIntStateOf(0) }
    var showCreateDialog by remember { mutableStateOf(false) }
    var showPassengerRouteFilter by rememberSaveable { mutableStateOf(false) }
    var joinTarget by remember { mutableStateOf<RouteRequestSummaryDto?>(null) }
    var acceptTarget by remember { mutableStateOf<RouteRequestSummaryDto?>(null) }

    val driver = state.driverModeEnabled && state.canUseDriverMode
    var driverPickup by remember { mutableStateOf<RouteStop?>(null) }
    var driverDropoff by remember { mutableStateOf<RouteStop?>(null) }
    var radiusKm by rememberSaveable { mutableStateOf(1.5) }
    val pickup = if (driver) driverPickup else state.searchPickup
    val dropoff = if (driver) driverDropoff else state.searchDropoff
    val pairSelected = pickup != null && dropoff != null
    var driverStop by remember(driverPickup, driverDropoff) { mutableStateOf<RouteStop?>(null) }
    val stop = driverStop.takeIf { driver }
    var road by remember(pickup, dropoff, driver, stop) { mutableStateOf(emptyList<MapLatLng>()) }
    val awaitingRoad = pairSelected && (pickup?.point == dropoff?.point || driver && road.size < 2)
    val filter = when {
        !pairSelected -> OpenRouteFilter()
        driver -> OpenRouteFilter(radiusKm = radiusKm, driverPath = road)
        else -> OpenRouteFilter(pickup?.point, dropoff?.point)
    }
    var highlighted by remember(filter) { mutableStateOf<String?>(null) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val loadRequests = !awaitingRoad || selectedTab == 1
    LaunchedEffect(routesController, state.remoteUserId, state.isAuthenticated, lifecycle, filter, loadRequests) {
        if (routesController != null && state.isAuthenticated && loadRequests) {
            lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { routesController.observeRequests(filter) }
        }
    }

    val openRequests = if (awaitingRoad) emptyList() else routesController?.openRouteRequests.orEmpty()
    val pins = remember(openRequests, highlighted) {
        openRequests.map { request ->
            MapPin(request.id, request.codigo, request.origen.stop().point, request.id == highlighted)
        }
    }
    val myRequests = routesController?.myRouteRequests.orEmpty()
    val isBusy = routesController?.routeRequestsBusy == true
    val errorMsg = routesController?.routeRequestsError
    val acceptResult = routesController?.lastRouteAcceptResult

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Rutas solicitadas",
                subtitle = if (state.driverModeEnabled) "Vista Conductor" else "Vista Pasajero",
                showBrandLogo = true,
                onBack = { nav.back() },
                onNotifications = { nav.navigate(Route.Notifications) },
                unreadNotifications = state.unreadNotifications,
                avatarInitials = state.currentUser.initials,
                onAvatarClick = { nav.selectTab(MainTab.PERFIL) },
                actions = {
                    if (routesController != null && state.isAuthenticated) {
                        IconButton(
                            onClick = { routesController.refreshRouteRequests() },
                            enabled = !isBusy && loadRequests
                        ) {
                            Icon(Icons.Rounded.Refresh, contentDescription = "Actualizar", tint = TextSecondary)
                        }
                    }
                }
            )
        },
        containerColor = CanvasBackground
    ) { padding ->
        Column(Modifier.padding(top = padding.calculateTopPadding())) {
            PrimaryTabRow(
                selectedTabIndex = selectedTab,
                containerColor = CardSurface,
                contentColor = PrimaryBlue
            ) {
                Tab(
                    selected = selectedTab == 0,
                    onClick = { selectedTab = 0 },
                    text = {
                        Text(
                            "Abiertas (${openRequests.size})",
                            style = MaterialTheme.typography.labelLarge
                        )
                    }
                )
                Tab(
                    selected = selectedTab == 1,
                    onClick = { selectedTab = 1 },
                    text = {
                        Text(
                            "Mis solicitudes (${myRequests.size})",
                            style = MaterialTheme.typography.labelLarge,
                            color = if (selectedTab == 1) PrimaryBlue else TextSecondary
                        )
                    }
                )
            }

            if (isBusy) {
                LinearProgressIndicator(
                    modifier = Modifier.fillMaxWidth(),
                    color = PrimaryBlue,
                    trackColor = PrimaryContainer
                )
            }

            ScreenList(
                padding = PaddingValues(bottom = padding.calculateBottomPadding())
            ) {
                if (!state.isAuthenticated || routesController == null) {
                    item {
                        AppCard(container = SoftContainer, corner = 22) {
                            Row(
                                Modifier.padding(16.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp)
                            ) {
                                IconBubble(Icons.AutoMirrored.Rounded.AltRoute, size = 44, container = PrimaryContainer, tint = PrimaryBlueDark)
                                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                    Text("Inicia sesión para usar rutas solicitadas", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                    Text("Aquí podrás publicar rutas como pasajero, unirte a colas activas o aceptar pasajeros como conductor.", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                }
                            }
                        }
                    }
                } else {
                    val showNearbyPicker = selectedTab == 0 && (driver || pickup != null || dropoff != null || showPassengerRouteFilter)
                    if (selectedTab == 0 && !driver) {
                        item(key = "passenger-route-filter") {
                            Row(
                                Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                SelectChip(
                                    text = if (showNearbyPicker) "Ocultar filtro por ruta" else "Filtrar solicitudes por ruta",
                                    selected = showNearbyPicker,
                                    onClick = {
                                        if (showNearbyPicker) {
                                            showPassengerRouteFilter = false
                                            if (pickup != null || dropoff != null) {
                                                road = emptyList()
                                                state.selectSearchPoints(null, null)
                                            }
                                        } else {
                                            showPassengerRouteFilter = true
                                        }
                                    }
                                )
                            }
                        }
                    }
                    if (showNearbyPicker) {
                        item(key = "nearby") {
                            NearbyRoutePicker(
                                pickup = pickup, dropoff = dropoff, road = road, showMap = true,
                                markers = pins, onMarkerClick = { highlighted = it },
                                onChange = { from, to ->
                                    if (from == null || to == null || from.point == to.point) road = emptyList()
                                    if (driver) {
                                        driverPickup = from
                                        driverDropoff = to
                                    } else {
                                        state.selectSearchPoints(from, to)
                                        if (from == null && to == null) showPassengerRouteFilter = false
                                    }
                                },
                                onRoad = { road = it }, stops = listOfNotNull(stop)
                            ) {
                                if (driver && pickup != null && dropoff != null) {
                                    OptionalStop(stop, road, pickup) { driverStop = it }
                                    Text("Distancia máxima a tu recorrido", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                        listOf(0.5, 1.5, 3.0).forEach { km ->
                                            SelectChip("${formatKm(km)} km", radiusKm == km, { radiusKm = km })
                                        }
                                    }
                                }
                            }
                        }
                    }
                    if (!state.driverModeEnabled) {
                        item {
                            AppCard(container = SoftContainer, corner = 22) {
                                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                        IconBubble(Icons.AutoMirrored.Rounded.AltRoute, size = 40, container = PrimaryContainer, tint = PrimaryBlueDark)
                                        Column(Modifier.weight(1f)) {
                                            Text("Publica la ruta que necesitas", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                            Text("Otros pasajeros pueden unirse en cola y un conductor tomará el grupo.", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                        }
                                    }
                                    PrimaryPillButton(
                                        text = "Publicar ruta solicitada",
                                        icon = Icons.Rounded.Add,
                                        enabled = !isBusy,
                                        onClick = { showCreateDialog = true }
                                    )
                                }
                            }
                        }
                    }

                    if (!errorMsg.isNullOrBlank()) {
                        item {
                            AppCard(container = DangerContainer, corner = 18) {
                                Row(
                                    Modifier.padding(14.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(10.dp)
                                ) {
                                    Icon(Icons.Rounded.ErrorOutline, contentDescription = null, tint = DangerRed)
                                    Text(errorMsg, style = MaterialTheme.typography.bodySmall, color = DangerRed, modifier = Modifier.weight(1f))
                                    IconButton(onClick = { routesController.clearRouteRequestsError() }, modifier = Modifier.size(28.dp)) {
                                        Icon(Icons.Rounded.Close, contentDescription = "Cerrar error", tint = DangerRed, modifier = Modifier.size(18.dp))
                                    }
                                }
                            }
                        }
                    }

                    val displayed = when {
                        selectedTab == 1 -> myRequests
                        highlighted == null -> openRequests
                        else -> openRequests.sortedByDescending { it.id == highlighted }
                    }
                    if (displayed.isEmpty() && !isBusy && !(selectedTab == 0 && awaitingRoad) && errorMsg == null) {
                        item {
                            EmptyRouteRequestsCard(
                                isMineTab = selectedTab == 1,
                                isDriverMode = state.driverModeEnabled,
                                filtered = selectedTab == 0 && pairSelected,
                                onPublishClick = { showCreateDialog = true }
                            )
                        }
                    } else {
                        items(displayed.size, key = { idx -> "${selectedTab}_${displayed[idx].id}" }) { idx ->
                            val item = displayed[idx]
                            RouteRequestSummaryCard(
                                item = item,
                                isMineTab = selectedTab == 1,
                                isDriverMode = state.driverModeEnabled && state.canUseDriverMode,
                                isBusy = isBusy,
                                onJoinClick = { joinTarget = item },
                                onLeaveClick = { routesController.leaveRouteRequest(item.id) },
                                onAcceptClick = {
                                    routesController.refreshApprovedVehicles()
                                    acceptTarget = item
                                },
                                onOpenMyTrips = { tripId ->
                                    nav.navigate(
                                        Route.MyTrips(
                                            initialRole = if (state.driverModeEnabled) 1 else 0,
                                            focusedTripId = tripId
                                        )
                                    )
                                }
                            )
                        }
                    }
                }

                item { Spacer(Modifier.height(48.dp)) }
            }
        }
    }

    if (showCreateDialog && routesController != null) {
        CreateRouteRequestDialog(
            initialOrigin = state.searchPickup,
            initialDestination = state.searchDropoff,
            onDismiss = { showCreateDialog = false },
            onSubmit = { dto ->
                showCreateDialog = false
                routesController.createRouteRequest(dto) {
                    selectedTab = 1
                }
            }
        )
    }

    joinTarget?.let { target ->
        if (routesController != null) {
            JoinRouteRequestDialog(
                target = target,
                initialPickup = pickup.takeIf { pairSelected },
                initialDropoff = dropoff.takeIf { pairSelected },
                onDismiss = { joinTarget = null },
                onSubmit = { dto ->
                    joinTarget = null
                    routesController.joinRouteRequest(target.id, dto)
                }
            )
        }
    }

    acceptTarget?.let { target ->
        if (routesController != null) {
            AcceptRouteRequestDialog(
                target = openRequests.firstOrNull { it.id == target.id } ?: target,
                vehicles = routesController.driverApprovedVehicles,
                initialDetourKm = if (pairSelected) radiusKm else 1.5,
                hasInsufficientCommission = state.canUseDriverMode && !state.canPublishTrip(),
                onOpenWallet = {
                    acceptTarget = null
                    nav.navigate(Route.WalletPayments)
                },
                onRefreshVehicles = { routesController.refreshApprovedVehicles() },
                onDismiss = { acceptTarget = null },
                onSubmit = { dto, immediateLocation ->
                    acceptTarget = null
                    routesController.acceptRouteRequest(
                        target.id,
                        dto,
                        scheduledAtIso = if (target.salidaDeseadaAt.isNullOrBlank()) null else target.salidaDeseadaAt,
                        immediateLocation = immediateLocation
                    )
                }
            )
        }
    }

    acceptResult?.let { result ->
        AcceptRouteResultDialog(
            result = result,
            onDismiss = { routesController.clearLastRouteAcceptResult() },
            onGoToMyTrips = {
                val tripId = result.viajeId
                routesController.clearLastRouteAcceptResult()
                nav.navigate(Route.MyTrips(initialRole = 1, focusedTripId = tripId))
            }
        )
    }
}

@Composable
private fun EmptyRouteRequestsCard(
    isMineTab: Boolean,
    isDriverMode: Boolean,
    filtered: Boolean,
    onPublishClick: () -> Unit
) {
    AppCard(container = CardSurface, corner = 22) {
        Column(
            Modifier.padding(20.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
            horizontalAlignment = Alignment.CenterHorizontally
        ) {
            IconBubble(Icons.Rounded.Route, size = 48, container = SoftContainer, tint = PrimaryBlue)
            Text(
                when {
                    isMineTab -> "Aún no participas en ninguna solicitud"
                    filtered -> "No hay solicitudes cercanas"
                    else -> "No hay rutas solicitadas abiertas"
                },
                style = MaterialTheme.typography.titleSmall,
                color = TextPrimary
            )
            Text(
                when {
                    isMineTab -> "Publica una nueva ruta solicitada o únete a una abierta desde la primera pestaña."
                    filtered -> "Prueba con otros puntos o pulsa Ver todas para quitar el filtro."
                    isDriverMode -> "Cuando los pasajeros publiquen rutas cerca de ti, aparecerán aquí para tomarlas."
                    else -> "Sé el primero en publicar tu ruta para que otros pasajeros y conductores te encuentren."
                },
                style = MaterialTheme.typography.bodySmall,
                color = TextSecondary
            )
            if (!isDriverMode && !isMineTab) {
                TonalPillButton(
                    text = "Publicar ruta solicitada",
                    icon = Icons.Rounded.Add,
                    onClick = onPublishClick
                )
            }
        }
    }
}

@Composable
private fun RouteRequestSummaryCard(
    item: RouteRequestSummaryDto,
    isMineTab: Boolean,
    isDriverMode: Boolean,
    isBusy: Boolean,
    onJoinClick: () -> Unit,
    onLeaveClick: () -> Unit,
    onAcceptClick: () -> Unit,
    onOpenMyTrips: (String?) -> Unit
) {
    val orderedQueue = remember(item.pasajeros) {
        item.pasajeros.filter { it.estado == "esperando" }.sortedBy { it.numeroOrden }
    }
    val isWaiting = item.miEstado == "esperando"
    val isAccepted = item.miEstado == "aceptado" || !item.miViajeId.isNullOrBlank()
    val isOpen = item.estado == "abierta"

    AppCard(container = CardSurface, corner = 22) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                    if (item.codigo.isNotBlank()) {
                        StatusPill(item.codigo, container = SoftContainer, content = PrimaryBlueDark)
                    }
                    StatusPill(
                        text = routeStatusLabel(item.estado),
                        container = when (item.estado) {
                            "abierta" -> PrimaryContainer
                            "completada" -> SuccessContainer
                            else -> SoftContainer
                        },
                        content = when (item.estado) {
                            "abierta" -> PrimaryBlueDark
                            "completada" -> SuccessGreen
                            else -> TextSecondary
                        }
                    )
                }
                if (item.geojsonActual != null) {
                    StatusPill(
                        text = "Ruta trazada",
                        container = EcoContainer,
                        content = EcoTeal,
                        icon = Icons.Rounded.Route
                    )
                }
            }

            StatusPill(
                text = if (item.salidaDeseadaAt.isNullOrBlank()) {
                    "Salida inmediata"
                } else {
                    formatDepartureBadge(item.salidaDeseadaAt, isImmediate = false)
                },
                container = if (item.salidaDeseadaAt.isNullOrBlank()) PrimaryContainer else SoftContainer,
                content = if (item.salidaDeseadaAt.isNullOrBlank()) PrimaryBlueDark else TextSecondary,
                icon = Icons.Rounded.Schedule
            )

            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Icon(Icons.Rounded.MyLocation, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(18.dp))
                Text(
                    item.origenNombre.ifBlank { item.origen.nombre ?: "Origen" },
                    style = MaterialTheme.typography.titleSmall,
                    color = TextPrimary,
                    modifier = Modifier.weight(1f, fill = false)
                )
                Icon(Icons.AutoMirrored.Rounded.ArrowForward, contentDescription = null, tint = TextMuted, modifier = Modifier.size(16.dp))
                Icon(Icons.Rounded.LocationOn, contentDescription = null, tint = DangerRed, modifier = Modifier.size(18.dp))
                Text(
                    item.destinoNombre.ifBlank { item.destino.nombre ?: "Destino" },
                    style = MaterialTheme.typography.titleSmall,
                    color = TextPrimary,
                    modifier = Modifier.weight(1f)
                )
            }

            Surface(color = SoftContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                Row(
                    Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    MetricItem(
                        label = "Esperando",
                        value = "${item.totalEsperando} pas. (${item.asientosEsperando} as.)"
                    )
                    MetricItem(
                        label = "Distancia",
                        value = "${formatKm(item.distanciaBaseKm)} / ${formatKm(item.distanciaActualKm)} km"
                    )
                    MetricItem(
                        label = "Desvío máx.",
                        value = "${formatKm(item.desvioMaximoKm)} km"
                    )
                }
            }

            val road = remember(item.geojsonActual) { item.geojsonActual.routePoints() }
            if (road.isNotEmpty() && !isAccepted) {
                val pins = orderedQueue.flatMap { passenger ->
                    listOfNotNull(passenger.puntoRecogida, passenger.puntoModificacion, passenger.puntoDestino)
                        .filter { it.lat != item.origen.lat || it.lng != item.origen.lng }
                        .filter { it.lat != item.destino.lat || it.lng != item.destino.lng }
                        .mapIndexed { index, point ->
                            MapPin("${passenger.id}:$index", point.nombre.orEmpty(), point.stop().point)
                        }
                }
                OneRouteMapView(
                    Modifier.fillMaxWidth().height(206.dp).clip(RoundedCornerShape(16.dp)),
                    origin = road.first(), destination = road.last(), geometry = road, markers = pins, interactive = true
                )
            }
            if (!item.observaciones.isNullOrBlank()) {
                Text(
                    "Nota: ${item.observaciones}",
                    style = MaterialTheme.typography.bodySmall,
                    color = TextSecondary
                )
            }

            if (item.miOrden != null && isWaiting) {
                Surface(color = PrimaryContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                    Row(
                        Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        Icon(Icons.Rounded.Groups, contentDescription = null, tint = PrimaryBlueDark, modifier = Modifier.size(18.dp))
                        Text(
                            "Tu lugar en la cola: #${item.miOrden}",
                            style = MaterialTheme.typography.labelLarge,
                            color = PrimaryBlueDark
                        )
                    }
                }
            } else if (isAccepted) {
                Surface(color = SuccessContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Icon(Icons.Rounded.CheckCircle, contentDescription = null, tint = SuccessGreen, modifier = Modifier.size(18.dp))
                            Text(
                                "Tu solicitud ya fue tomada por un conductor",
                                style = MaterialTheme.typography.labelLarge,
                                color = SuccessGreen
                            )
                        }
                        TonalPillButton(
                            text = "Abrir en Mis Viajes",
                            icon = Icons.Rounded.DirectionsCar,
                            onClick = { onOpenMyTrips(item.miViajeId) }
                        )
                    }
                }
            }

            if (orderedQueue.isNotEmpty()) {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text("Cola ordenada de pasajeros", style = MaterialTheme.typography.labelMedium, color = TextSecondary)
                    orderedQueue.forEach { passenger ->
                        QueuePassengerRow(passenger)
                    }
                }
            }

            if (isOpen) {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (isDriverMode) {
                        PrimaryPillButton(
                            text = "Aceptar pasajeros",
                            icon = Icons.Rounded.DirectionsCar,
                            enabled = !isBusy && !isWaiting && !isAccepted && item.totalEsperando > 0,
                            onClick = onAcceptClick
                        )
                    } else {
                        if (isWaiting) {
                            DangerPillButton(
                                text = "Salir de cola",
                                icon = Icons.AutoMirrored.Rounded.ExitToApp,
                                tonal = true,
                                enabled = !isBusy,
                                onClick = onLeaveClick
                            )
                        } else if (!isMineTab && !isAccepted) {
                            PrimaryPillButton(
                                text = "Unirse y ajustar ruta",
                                icon = Icons.Rounded.PersonAdd,
                                enabled = !isBusy,
                                onClick = onJoinClick
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun MetricItem(label: String, value: String) {
    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Text(label, style = MaterialTheme.typography.labelSmall, color = TextMuted)
        Text(value, style = MaterialTheme.typography.labelMedium, color = TextPrimary)
    }
}

@Composable
private fun QueuePassengerRow(passenger: RouteRequestPassengerDto) {
    val modName = passenger.nombreModificacion.ifBlank { passenger.puntoModificacion?.nombre.orEmpty() }
    Surface(
        color = CanvasBackground,
        shape = RoundedCornerShape(12.dp),
        border = BorderStroke(1.dp, OutlineSoft),
        modifier = Modifier.fillMaxWidth()
    ) {
        Row(
            Modifier.padding(horizontal = 10.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween
        ) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(
                        "#${passenger.numeroOrden} ${passenger.nombre.ifBlank { "Pasajero" }}",
                        style = MaterialTheme.typography.labelLarge,
                        color = TextPrimary
                    )
                    if (passenger.esCreador) {
                        StatusPill("Creador", container = PrimaryContainer, content = PrimaryBlueDark)
                    }
                }
                val detailParts = buildList {
                    add("${passenger.asientosSolicitados} asiento(s)")
                    add(PaymentKind.labelForWire(passenger.metodoPago))
                    if (modName.isNotBlank()) add("Parada: $modName")
                    add("+${formatKm(passenger.desvioBaseKm)} km")
                }
                Text(
                    detailParts.joinToString(" · "),
                    style = MaterialTheme.typography.bodySmall,
                    color = TextSecondary
                )
            }
            StatusPill(
                text = passengerStatusLabel(passenger.estado),
                container = when (passenger.estado) {
                    "aceptado" -> SuccessContainer
                    "cancelado" -> DangerContainer
                    else -> SoftContainer
                },
                content = when (passenger.estado) {
                    "aceptado" -> SuccessGreen
                    "cancelado" -> DangerRed
                    else -> TextSecondary
                }
            )
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun CreateRouteRequestDialog(
    initialOrigin: RouteStop?,
    initialDestination: RouteStop?,
    onDismiss: () -> Unit,
    onSubmit: (CreatePassengerRouteRequestDto) -> Unit
) {
    var origin by remember { mutableStateOf(initialOrigin ?: suggestedPickupPlaces.first().asStop()) }
    var originPicked by remember { mutableStateOf(initialOrigin != null) }
    var destination by remember { mutableStateOf(initialDestination ?: frequentDestinations.first().asStop()) }
    var road by remember { mutableStateOf(emptyList<MapLatLng>()) }
    var modPoint by remember { mutableStateOf<RouteStop?>(null) }
    var seats by remember { mutableIntStateOf(1) }
    var selectedPayment by remember { mutableStateOf(PaymentKind.EFECTIVO) }
    var maxDetourText by remember { mutableStateOf("1.5") }
    var isScheduled by remember { mutableStateOf(false) }
    var dateLabel by remember { mutableStateOf("Hoy") }
    var timeText by remember { mutableStateOf("19:00") }
    var notes by remember { mutableStateOf("") }
    var validationError by remember { mutableStateOf<String?>(null) }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Publicar ruta solicitada", style = MaterialTheme.typography.titleLarge) },
        text = {
            Column(
                Modifier.verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(12.dp)
            ) {
                RoadPreview(origin, destination, listOfNotNull(modPoint)) { road = it?.points.orEmpty() }
                PointField("Origen", origin, road, locateOnOpen = !originPicked) {
                    origin = it
                    originPicked = true
                }
                PointField("Destino", destination, road) { destination = it }
                OptionalStop(modPoint, road, origin) { modPoint = it }
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Text("Asientos", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                    CounterStepper(value = seats, onChange = { seats = it }, range = 1..6)
                }

                Text("Método de pago acordado", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    PaymentKind.entries.forEach { kind ->
                        SelectChip(
                            text = kind.displayLabel,
                            selected = selectedPayment == kind,
                            onClick = { selectedPayment = kind }
                        )
                    }
                }

                AppTextField(
                    value = maxDetourText,
                    onValueChange = { maxDetourText = it },
                    label = "Desvío máximo (km)",
                    placeholder = "1.5",
                    keyboardType = KeyboardType.Decimal
                )

                Text("Horario de salida", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    SelectChip(
                        text = "Salir ahora",
                        selected = !isScheduled,
                        onClick = { isScheduled = false }
                    )
                    SelectChip(
                        text = "Programar hora",
                        selected = isScheduled,
                        onClick = { isScheduled = true }
                    )
                }
                if (!isScheduled) {
                    Surface(color = PrimaryContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                        Row(Modifier.padding(10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Icon(Icons.Rounded.Schedule, contentDescription = null, tint = PrimaryBlueDark, modifier = Modifier.size(16.dp))
                            Text(
                                "Salida inmediata: se activa apenas un conductor acepte la solicitud.",
                                style = MaterialTheme.typography.bodySmall,
                                color = PrimaryBlueDark
                            )
                        }
                    }
                } else {
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        SelectChip("Hoy", dateLabel == "Hoy", { dateLabel = "Hoy" })
                        SelectChip("Mañana", dateLabel == "Mañana", { dateLabel = "Mañana" })
                        SelectChip("En 30 min", false, {
                            val limaZone = ZoneId.of("America/Lima")
                            val now = ZonedDateTime.now(limaZone)
                            val target = now.plusMinutes(30)
                            dateLabel = if (target.toLocalDate() == now.toLocalDate()) "Hoy" else "Mañana"
                            timeText = target.format(DateTimeFormatter.ofPattern("HH:mm"))
                        })
                    }
                    AppTextField(
                        value = timeText,
                        onValueChange = { timeText = it },
                        label = "Hora deseada (HH:mm)",
                        placeholder = "19:00"
                    )
                }

                AppTextField(
                    value = notes,
                    onValueChange = { notes = it },
                    label = "Observaciones (opcional)",
                    singleLine = false,
                    minLines = 2
                )

                validationError?.let { msg ->
                    Text(msg, style = MaterialTheme.typography.bodySmall, color = DangerRed)
                }
            }
        },
        confirmButton = {
            TextButton(onClick = {
                val maxDetour = maxDetourText.trim().replace(',', '.').toDoubleOrNull()
                if (origin.point == destination.point) {
                    validationError = "El destino debe ser distinto del origen."
                    return@TextButton
                }
                if (maxDetour == null || maxDetour !in 0.0..10.0) {
                    validationError = "El desvío máximo debe estar entre 0 y 10 km."
                    return@TextButton
                }
                var salidaDeseadaIso: String? = null
                if (isScheduled) {
                    val limaZone = ZoneId.of("America/Lima")
                    val now = ZonedDateTime.now(limaZone)
                    val parsedTime = runCatching {
                        LocalTime.parse(timeText.trim(), DateTimeFormatter.ofPattern("H:mm"))
                    }.getOrNull()
                    if (parsedTime == null) {
                        validationError = "Ingresa una hora valida en formato HH:mm."
                        return@TextButton
                    }
                    val localDate = if (dateLabel == "Mañana") now.toLocalDate().plusDays(1) else now.toLocalDate()
                    val zdt = ZonedDateTime.of(localDate, parsedTime, limaZone)
                    if (!zdt.isAfter(now)) {
                        validationError = "La hora programada debe ser futura."
                        return@TextButton
                    }
                    salidaDeseadaIso = zdt.format(DateTimeFormatter.ISO_OFFSET_DATE_TIME)
                }

                onSubmit(
                    CreatePassengerRouteRequestDto(
                        origen = origin.dto(),
                        destino = destination.dto(),
                        asientos = seats,
                        metodoPago = selectedPayment.wireCode,
                        desvioMaximoKm = maxDetour,
                        puntoModificacion = modPoint?.dto(),
                        salidaDeseadaAt = salidaDeseadaIso,
                        observaciones = notes.trim().ifBlank { null }
                    )
                )
            }) {
                Text("Publicar")
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text("Cancelar") }
        }
    )
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun JoinRouteRequestDialog(
    target: RouteRequestSummaryDto,
    initialPickup: RouteStop?,
    initialDropoff: RouteStop?,
    onDismiss: () -> Unit,
    onSubmit: (JoinRouteRequestDto) -> Unit
) {
    var seats by remember { mutableIntStateOf(1) }
    var selectedPayment by remember { mutableStateOf(PaymentKind.EFECTIVO) }
    var pickup by remember { mutableStateOf(initialPickup ?: target.origen.stop()) }
    var dropoff by remember { mutableStateOf(initialDropoff ?: target.destino.stop()) }
    var modPoint by remember { mutableStateOf<RouteStop?>(null) }
    val road = remember(target.geojsonActual) { target.geojsonActual.routePoints() }
    var validationError by remember { mutableStateOf<String?>(null) }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Unirse a esta ruta", style = MaterialTheme.typography.titleLarge) },
        text = {
            Column(
                Modifier.verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(12.dp)
            ) {
                Text(
                    "${target.origenNombre} hacia ${target.destinoNombre}",
                    style = MaterialTheme.typography.bodyMedium,
                    color = TextSecondary
                )
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Text("Asientos", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                    CounterStepper(value = seats, onChange = { seats = it }, range = 1..6)
                }
                Text("Método de pago acordado", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    PaymentKind.entries.forEach { kind ->
                        SelectChip(
                            text = kind.displayLabel,
                            selected = selectedPayment == kind,
                            onClick = { selectedPayment = kind }
                        )
                    }
                }
                Text("Tu tramo · Desvío máximo de ${formatKm(target.desvioMaximoKm)} km por punto",
                    style = MaterialTheme.typography.labelMedium, color = TextSecondary)
                RoadPreview(pickup, dropoff, listOfNotNull(modPoint))
                PointField("Recogida", pickup, road) { pickup = it }
                PointField("Descenso", dropoff, road) { dropoff = it }
                OptionalStop(modPoint, road, pickup) { modPoint = it }
                validationError?.let { msg ->
                    Text(msg, style = MaterialTheme.typography.bodySmall, color = DangerRed)
                }
            }
        },
        confirmButton = {
            TextButton(onClick = {
                if (pickup.point == dropoff.point) {
                    validationError = "Elige un descenso diferente de la recogida."
                    return@TextButton
                }
                onSubmit(
                    JoinRouteRequestDto(
                        asientos = seats,
                        metodoPago = selectedPayment.wireCode,
                        puntoRecogida = pickup.dto(),
                        puntoDestino = dropoff.dto(),
                        puntoModificacion = modPoint?.dto()
                    )
                )
            }) {
                Text("Confirmar")
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text("Cancelar") }
        }
    )
}

@Composable
private fun AcceptRouteRequestDialog(
    target: RouteRequestSummaryDto,
    vehicles: List<DriverVehicleDto>,
    initialDetourKm: Double,
    hasInsufficientCommission: Boolean,
    onOpenWallet: () -> Unit,
    onRefreshVehicles: () -> Unit,
    onDismiss: () -> Unit,
    onSubmit: (AcceptRouteRequestDto, MapLatLng?) -> Unit
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var submitting by remember { mutableStateOf(false) }
    val isImmediateRequest = target.salidaDeseadaAt.isNullOrBlank()
    var selectedVehicleId by remember(vehicles) { mutableStateOf(vehicles.firstOrNull()?.id.orEmpty()) }
    val selectedVehicle = vehicles.firstOrNull { it.id == selectedVehicleId } ?: vehicles.firstOrNull()
    val maxSeats = (selectedVehicle?.capacidadPasajeros ?: 4).coerceIn(1, 6)
    var availableSeats by remember(maxSeats) {
        mutableIntStateOf(target.asientosEsperando.coerceIn(1, maxSeats))
    }
    var maxDetourText by remember { mutableStateOf(formatKm(initialDetourKm)) }
    var rateKmText by remember { mutableStateOf("2.00") }
    var notes by remember { mutableStateOf("") }
    var validationError by remember { mutableStateOf<String?>(null) }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Aceptar pasajeros", style = MaterialTheme.typography.titleLarge) },
        text = {
            Column(
                Modifier.verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(12.dp)
            ) {
                Text(
                    "${target.origenNombre} hacia ${target.destinoNombre} (${target.totalEsperando} en cola)",
                    style = MaterialTheme.typography.bodyMedium,
                    color = TextSecondary
                )

                Surface(
                    color = if (isImmediateRequest) PrimaryContainer else SoftContainer,
                    shape = RoundedCornerShape(14.dp),
                    modifier = Modifier.fillMaxWidth()
                ) {
                    Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Icon(Icons.Rounded.Schedule, contentDescription = null, tint = PrimaryBlueDark, modifier = Modifier.size(18.dp))
                        Text(
                            if (isImmediateRequest) {
                                "Salida inmediata: sales ahi mismo al aceptar"
                            } else {
                                "Salida programada: ${formatDepartureBadge(target.salidaDeseadaAt, isImmediate = false)}"
                            },
                            style = MaterialTheme.typography.bodySmall,
                            color = PrimaryBlueDark
                        )
                    }
                }

                if (hasInsufficientCommission) {
                    Surface(color = WarningContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            Text(
                                "Saldo insuficiente en tu Billetera de Comisiones (mínimo S/ 1.00 PEN para cubrir el 5% de comisión).",
                                style = MaterialTheme.typography.bodySmall,
                                color = WarningAmber
                            )
                            TextButton(onClick = onOpenWallet) {
                                Text("Recargar en Billetera de Comisiones")
                            }
                        }
                    }
                }

                Text("Vehículo aprobado", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                if (vehicles.isEmpty()) {
                    Surface(color = WarningContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            Text(
                                "No se encontró un vehículo aprobado cargado.",
                                style = MaterialTheme.typography.bodySmall,
                                color = WarningAmber
                            )
                            TextButton(onClick = onRefreshVehicles) {
                                Text("Reintentar carga de vehículos")
                            }
                        }
                    }
                } else {
                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        vehicles.forEach { vehicle ->
                            SelectableRow(
                                selected = vehicle.id == (selectedVehicle?.id ?: ""),
                                onClick = { selectedVehicleId = vehicle.id }
                            ) {
                                Row(
                                    Modifier.padding(12.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.SpaceBetween
                                ) {
                                    Column(Modifier.weight(1f)) {
                                        Text("${vehicle.marca} ${vehicle.modelo}", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                                        Text("Placa ${vehicle.placa} · ${vehicle.capacidadPasajeros} asientos", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                    }
                                    if (vehicle.id == (selectedVehicle?.id ?: "")) {
                                        Icon(Icons.Rounded.CheckCircle, contentDescription = null, tint = PrimaryBlue)
                                    }
                                }
                            }
                        }
                    }
                }

                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Text("Capacidad disponible", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                    CounterStepper(value = availableSeats, onChange = { availableSeats = it }, range = 1..maxSeats)
                }

                AppTextField(
                    value = maxDetourText,
                    onValueChange = { maxDetourText = it },
                    label = "Tolerancia de desvío (km)",
                    keyboardType = KeyboardType.Decimal
                )

                val tolerance = maxDetourText.trim().replace(',', '.').toDoubleOrNull()
                if (tolerance != null && tolerance in 0.0..10.0) {
                    val positions = compatibleQueuePositions(target.pasajeros, availableSeats, tolerance)
                    Text(
                        if (positions.isEmpty()) "Ningún grupo cabe con estos límites."
                        else "Turnos previstos: " + positions.joinToString { "#$it" } +
                            ". Los demás conservan su orden. Se confirma al crear el viaje.",
                        style = MaterialTheme.typography.bodyMedium, color = PrimaryBlueDark
                    )
                }

                AppTextField(
                    value = rateKmText,
                    onValueChange = { rateKmText = it },
                    label = "Tarifa por km (S/ PEN)",
                    placeholder = "2.00",
                    keyboardType = KeyboardType.Decimal
                )

                AppTextField(
                    value = notes,
                    onValueChange = { notes = it },
                    label = "Observaciones para el viaje (opcional)",
                    singleLine = false,
                    minLines = 2
                )

                validationError?.let { msg ->
                    Text(msg, style = MaterialTheme.typography.bodySmall, color = DangerRed)
                }
            }
        },
        confirmButton = {
            TextButton(
                enabled = selectedVehicle != null && !submitting,
                onClick = {
                    val vehId = selectedVehicle?.id
                    if (vehId.isNullOrBlank()) {
                        validationError = "Necesitas un vehículo aprobado para aceptar pasajeros."
                        return@TextButton
                    }
                    val detour = maxDetourText.trim().replace(',', '.').toDoubleOrNull()
                    if (detour == null || detour !in 0.0..10.0) {
                        validationError = "Ingresa un desvío válido entre 0 y 10 km."
                        return@TextButton
                    }
                    val rateKm = rateKmText.trim().replace(',', '.').toDoubleOrNull()
                    if (rateKm == null || !rateKm.isFinite() || rateKm <= 0.0 || rateKm > 500.0) {
                        validationError = "Ingresa una tarifa válida mayor a S/ 0.00 PEN."
                        return@TextButton
                    }
                    val dto = AcceptRouteRequestDto(
                        vehiculoId = vehId,
                        capacidadDisponible = availableSeats,
                        desvioMaximoKm = detour,
                        tipoTarifa = "por_km",
                        tarifaKm = rateKm,
                        observaciones = notes.trim().ifBlank { null }
                    )
                    if (isImmediateRequest) {
                        submitting = true
                        scope.launch {
                            val gps = try {
                                DeviceLocationHelper.getFreshLocation(context)
                            } finally {
                                submitting = false
                            }
                            val immediateLoc = gps?.let { MapLatLng(it.first, it.second) }
                                ?: MapLatLng(target.origen.lat, target.origen.lng)
                            onSubmit(dto, immediateLoc)
                        }
                    } else {
                        onSubmit(dto, null)
                    }
                }
            ) {
                Text(if (submitting) "Ubicando..." else "Crear viaje")
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text("Cancelar") }
        }
    )
}

@Composable
private fun AcceptRouteResultDialog(
    result: AcceptRouteRequestResultDto,
    onDismiss: () -> Unit,
    onGoToMyTrips: () -> Unit
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Viaje operativo creado", style = MaterialTheme.typography.titleLarge) },
        text = {
            Column(
                Modifier.verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                Surface(color = SuccessContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text("Código de viaje: ${result.codigoViaje}", style = MaterialTheme.typography.labelLarge, color = SuccessGreen)
                        Text("Asientos tomados: ${result.asientosTomados} · Estado solicitud: ${routeStatusLabel(result.estadoSolicitudRuta)}", style = MaterialTheme.typography.bodySmall, color = TextPrimary)
                    }
                }

                val route = remember(result.geojsonOperativa) { result.geojsonOperativa.routePoints() }
                if (route.isNotEmpty()) {
                    OneRouteMapView(
                        Modifier.fillMaxWidth().height(200.dp).clip(RoundedCornerShape(16.dp)),
                        origin = route.first(), destination = route.last(), geometry = route, interactive = true
                    )
                }
                Text("Pasajeros aceptados (${result.pasajerosAceptados.size})", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                if (result.pasajerosAceptados.isEmpty()) {
                    Text("Ningún pasajero aceptado.", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                } else {
                    result.pasajerosAceptados.forEach { p ->
                        Text(
                            "#${p.numeroOrden} ${p.nombre} (${p.asientosSolicitados} as.)",
                            style = MaterialTheme.typography.bodySmall,
                            color = TextPrimary
                        )
                    }
                }

                if (result.pasajerosOmitidos.isNotEmpty()) {
                    Text("Omitidos por desvío o capacidad (${result.pasajerosOmitidos.size})", style = MaterialTheme.typography.labelLarge, color = WarningAmber)
                    result.pasajerosOmitidos.forEach { p ->
                        Text(
                            "#${p.numeroOrden} ${p.nombre} (+${formatKm(p.desvioBaseKm)} km)",
                            style = MaterialTheme.typography.bodySmall,
                            color = TextSecondary
                        )
                    }
                }

                Text(
                    "Pasajeros que siguen esperando en cola: ${result.totalEsperandoRestante}",
                    style = MaterialTheme.typography.bodySmall,
                    color = TextMuted
                )
            }
        },
        confirmButton = {
            TextButton(onClick = onGoToMyTrips) {
                Text("Ir a Mis Viajes")
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text("Cerrar")
            }
        }
    )
}

private fun PublishPlace.asStop() = RouteStop(name, MapLatLng(lat, lng))

@Composable
private fun OptionalStop(stop: RouteStop?, road: List<MapLatLng>, origin: RouteStop, change: (RouteStop?) -> Unit) {
    val middle = road.getOrNull(road.size / 2) ?: origin.point
    PointField("Parada opcional", stop ?: RouteStop("", middle), road, change)
    if (stop != null) TextButton(onClick = { change(null) }) { Text("Quitar parada") }
}

internal fun compatibleQueuePositions(queue: List<RouteRequestPassengerDto>, seats: Int, limit: Double): List<Int> {
    var free = seats
    return queue.sortedBy { it.numeroOrden }.mapNotNull {
        if (it.estado != "esperando" || it.asientosSolicitados !in 1..free || it.desvioBaseKm > limit) null
        else {
            free -= it.asientosSolicitados
            it.numeroOrden
        }
    }
}

private fun routeStatusLabel(estado: String): String = when (estado) {
    "abierta" -> "Abierta"
    "completada" -> "Completada"
    "cancelada" -> "Cancelada"
    else -> estado.replaceFirstChar { it.uppercase() }
}

private fun passengerStatusLabel(estado: String): String = when (estado) {
    "esperando" -> "Esperando"
    "aceptado" -> "Aceptado"
    "cancelado" -> "Cancelado"
    else -> estado.replaceFirstChar { it.uppercase() }
}

private fun formatKm(value: Double): String = String.format(Locale.US, "%.1f", value)
