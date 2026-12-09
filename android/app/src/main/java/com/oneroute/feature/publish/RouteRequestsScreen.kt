package com.oneroute.feature.publish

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
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.PrimaryTabRow
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Tab
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTextField
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.CounterStepper
import com.oneroute.core.components.DangerPillButton
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.OutlinedPillButton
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
import com.oneroute.data.remote.routes.AcceptRouteRequestDto
import com.oneroute.data.remote.routes.AcceptRouteRequestResultDto
import com.oneroute.data.remote.routes.CreatePassengerRouteRequestDto
import com.oneroute.data.remote.routes.DriverVehicleDto
import com.oneroute.data.remote.routes.JoinRouteRequestDto
import com.oneroute.data.remote.routes.LocalRoutesController
import com.oneroute.data.remote.routes.PointDto
import com.oneroute.data.remote.routes.RouteRequestPassengerDto
import com.oneroute.data.remote.routes.RouteRequestSummaryDto
import java.util.Locale

private val allCatalogPlaces: List<PublishPlace> = suggestedPickupPlaces + frequentDestinations

@Composable
fun RouteRequestsScreen(state: AppState, nav: AppNavigator) {
    val routesController = LocalRoutesController.current
    var selectedTab by rememberSaveable { mutableIntStateOf(0) }
    var showCreateDialog by remember { mutableStateOf(false) }
    var joinTarget by remember { mutableStateOf<RouteRequestSummaryDto?>(null) }
    var acceptTarget by remember { mutableStateOf<RouteRequestSummaryDto?>(null) }

    LaunchedEffect(routesController, state.isAuthenticated) {
        if (routesController != null && state.isAuthenticated) {
            routesController.refreshRouteRequests()
        }
    }

    val openRequests = routesController?.openRouteRequests.orEmpty()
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
                            enabled = !isBusy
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

                    val displayed = if (selectedTab == 0) openRequests else myRequests
                    if (displayed.isEmpty() && !isBusy) {
                        item {
                            EmptyRouteRequestsCard(
                                isMineTab = selectedTab == 1,
                                isDriverMode = state.driverModeEnabled,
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
                target = target,
                vehicles = routesController.driverApprovedVehicles,
                onRefreshVehicles = { routesController.refreshApprovedVehicles() },
                onDismiss = { acceptTarget = null },
                onSubmit = { dto ->
                    acceptTarget = null
                    routesController.acceptRouteRequest(target.id, dto)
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
                if (isMineTab) "Aún no participas en ninguna solicitud" else "No hay rutas solicitadas abiertas",
                style = MaterialTheme.typography.titleSmall,
                color = TextPrimary
            )
            Text(
                when {
                    isMineTab -> "Publica una nueva ruta solicitada o únete a una abierta desde la primera pestaña."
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
        item.pasajeros.sortedBy { it.numeroOrden }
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
                            enabled = !isBusy && item.totalEsperando > 0,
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
                        } else if (!isMineTab) {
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
    onDismiss: () -> Unit,
    onSubmit: (CreatePassengerRouteRequestDto) -> Unit
) {
    var originPlace by remember { mutableStateOf<PublishPlace?>(suggestedPickupPlaces.first()) }
    var customOrigin by remember { mutableStateOf(false) }
    var originName by remember { mutableStateOf(suggestedPickupPlaces.first().name) }
    var originLatText by remember { mutableStateOf(suggestedPickupPlaces.first().lat.toString()) }
    var originLngText by remember { mutableStateOf(suggestedPickupPlaces.first().lng.toString()) }

    var destPlace by remember { mutableStateOf<PublishPlace?>(frequentDestinations.first()) }
    var customDest by remember { mutableStateOf(false) }
    var destName by remember { mutableStateOf(frequentDestinations.first().name) }
    var destLatText by remember { mutableStateOf(frequentDestinations.first().lat.toString()) }
    var destLngText by remember { mutableStateOf(frequentDestinations.first().lng.toString()) }

    var seats by remember { mutableIntStateOf(1) }
    var maxDetourText by remember { mutableStateOf("1.5") }
    var useModPoint by remember { mutableStateOf(false) }
    var modPlace by remember { mutableStateOf<PublishPlace?>(allCatalogPlaces.getOrNull(1)) }
    var customMod by remember { mutableStateOf(false) }
    var modName by remember { mutableStateOf(allCatalogPlaces.getOrNull(1)?.name.orEmpty()) }
    var modLatText by remember { mutableStateOf(allCatalogPlaces.getOrNull(1)?.lat?.toString().orEmpty()) }
    var modLngText by remember { mutableStateOf(allCatalogPlaces.getOrNull(1)?.lng?.toString().orEmpty()) }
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
                Text("Origen", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    allCatalogPlaces.forEach { place ->
                        SelectChip(
                            text = place.name,
                            selected = !customOrigin && originPlace == place,
                            onClick = {
                                customOrigin = false
                                originPlace = place
                                originName = place.name
                                originLatText = place.lat.toString()
                                originLngText = place.lng.toString()
                            }
                        )
                    }
                    SelectChip(
                        text = "Personalizado",
                        selected = customOrigin,
                        onClick = {
                            customOrigin = true
                            originPlace = null
                        }
                    )
                }
                if (customOrigin) {
                    AppTextField(value = originName, onValueChange = { originName = it }, label = "Nombre de origen")
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        AppTextField(
                            value = originLatText,
                            onValueChange = { originLatText = it },
                            label = "Latitud",
                            keyboardType = KeyboardType.Decimal,
                            modifier = Modifier.weight(1f)
                        )
                        AppTextField(
                            value = originLngText,
                            onValueChange = { originLngText = it },
                            label = "Longitud",
                            keyboardType = KeyboardType.Decimal,
                            modifier = Modifier.weight(1f)
                        )
                    }
                }

                Text("Destino", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    (frequentDestinations + suggestedPickupPlaces).forEach { place ->
                        SelectChip(
                            text = place.name,
                            selected = !customDest && destPlace == place,
                            onClick = {
                                customDest = false
                                destPlace = place
                                destName = place.name
                                destLatText = place.lat.toString()
                                destLngText = place.lng.toString()
                            }
                        )
                    }
                    SelectChip(
                        text = "Personalizado",
                        selected = customDest,
                        onClick = {
                            customDest = true
                            destPlace = null
                        }
                    )
                }
                if (customDest) {
                    AppTextField(value = destName, onValueChange = { destName = it }, label = "Nombre de destino")
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        AppTextField(
                            value = destLatText,
                            onValueChange = { destLatText = it },
                            label = "Latitud",
                            keyboardType = KeyboardType.Decimal,
                            modifier = Modifier.weight(1f)
                        )
                        AppTextField(
                            value = destLngText,
                            onValueChange = { destLngText = it },
                            label = "Longitud",
                            keyboardType = KeyboardType.Decimal,
                            modifier = Modifier.weight(1f)
                        )
                    }
                }

                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Text("Asientos", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                    CounterStepper(value = seats, onChange = { seats = it }, range = 1..6)
                }

                AppTextField(
                    value = maxDetourText,
                    onValueChange = { maxDetourText = it },
                    label = "Desvío máximo (km)",
                    placeholder = "1.5",
                    keyboardType = KeyboardType.Decimal
                )

                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Text("Punto de modificación opcional", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                    Switch(checked = useModPoint, onCheckedChange = { useModPoint = it })
                }
                if (useModPoint) {
                    PointPickerSection(
                        selectedPlace = modPlace,
                        isCustom = customMod,
                        name = modName,
                        latText = modLatText,
                        lngText = modLngText,
                        onSelectPlace = { place ->
                            customMod = false
                            modPlace = place
                            modName = place.name
                            modLatText = place.lat.toString()
                            modLngText = place.lng.toString()
                        },
                        onSelectCustom = {
                            customMod = true
                            modPlace = null
                        },
                        onNameChange = { modName = it },
                        onLatChange = { modLatText = it },
                        onLngChange = { modLngText = it }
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
                val oLat = originLatText.trim().toDoubleOrNull()
                val oLng = originLngText.trim().toDoubleOrNull()
                val dLat = destLatText.trim().toDoubleOrNull()
                val dLng = destLngText.trim().toDoubleOrNull()
                val maxDetour = maxDetourText.trim().toDoubleOrNull()

                val modPoint = if (useModPoint) {
                    val mLat = modLatText.trim().toDoubleOrNull()
                    val mLng = modLngText.trim().toDoubleOrNull()
                    if (mLat == null || mLng == null) {
                        validationError = "Ingresa coordenadas válidas para el punto de modificación."
                        return@TextButton
                    }
                    PointDto(lat = mLat, lng = mLng, nombre = modName.trim().ifBlank { null })
                } else null

                if (oLat == null || oLng == null || dLat == null || dLng == null) {
                    validationError = "Ingresa coordenadas válidas para origen y destino."
                    return@TextButton
                }
                if (oLat == dLat && oLng == dLng) {
                    validationError = "El destino debe ser distinto del origen."
                    return@TextButton
                }
                if (maxDetour != null && (maxDetour < 0.0 || maxDetour > 10.0)) {
                    validationError = "El desvío máximo debe estar entre 0 y 10 km."
                    return@TextButton
                }

                onSubmit(
                    CreatePassengerRouteRequestDto(
                        origen = PointDto(lat = oLat, lng = oLng, nombre = originName.trim().ifBlank { null }),
                        destino = PointDto(lat = dLat, lng = dLng, nombre = destName.trim().ifBlank { null }),
                        asientos = seats,
                        desvioMaximoKm = maxDetour ?: 1.5,
                        puntoModificacion = modPoint,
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

@Composable
private fun JoinRouteRequestDialog(
    target: RouteRequestSummaryDto,
    onDismiss: () -> Unit,
    onSubmit: (JoinRouteRequestDto) -> Unit
) {
    var seats by remember { mutableIntStateOf(1) }
    var useModPoint by remember { mutableStateOf(true) }
    var modPlace by remember { mutableStateOf<PublishPlace?>(allCatalogPlaces.firstOrNull()) }
    var customMod by remember { mutableStateOf(false) }
    var modName by remember { mutableStateOf(allCatalogPlaces.firstOrNull()?.name.orEmpty()) }
    var modLatText by remember { mutableStateOf(allCatalogPlaces.firstOrNull()?.lat?.toString().orEmpty()) }
    var modLngText by remember { mutableStateOf(allCatalogPlaces.firstOrNull()?.lng?.toString().orEmpty()) }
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
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Text("Ajustar o extender ruta en parada", style = MaterialTheme.typography.labelLarge, color = TextPrimary, modifier = Modifier.weight(1f))
                    Switch(checked = useModPoint, onCheckedChange = { useModPoint = it })
                }
                if (useModPoint) {
                    PointPickerSection(
                        selectedPlace = modPlace,
                        isCustom = customMod,
                        name = modName,
                        latText = modLatText,
                        lngText = modLngText,
                        onSelectPlace = { place ->
                            customMod = false
                            modPlace = place
                            modName = place.name
                            modLatText = place.lat.toString()
                            modLngText = place.lng.toString()
                        },
                        onSelectCustom = {
                            customMod = true
                            modPlace = null
                        },
                        onNameChange = { modName = it },
                        onLatChange = { modLatText = it },
                        onLngChange = { modLngText = it }
                    )
                }
                validationError?.let { msg ->
                    Text(msg, style = MaterialTheme.typography.bodySmall, color = DangerRed)
                }
            }
        },
        confirmButton = {
            TextButton(onClick = {
                val modPoint = if (useModPoint) {
                    val mLat = modLatText.trim().toDoubleOrNull()
                    val mLng = modLngText.trim().toDoubleOrNull()
                    if (mLat == null || mLng == null) {
                        validationError = "Ingresa coordenadas válidas para el punto de parada."
                        return@TextButton
                    }
                    PointDto(lat = mLat, lng = mLng, nombre = modName.trim().ifBlank { null })
                } else null

                onSubmit(
                    JoinRouteRequestDto(
                        asientos = seats,
                        puntoModificacion = modPoint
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
    onRefreshVehicles: () -> Unit,
    onDismiss: () -> Unit,
    onSubmit: (AcceptRouteRequestDto) -> Unit
) {
    var selectedVehicleId by remember(vehicles) { mutableStateOf(vehicles.firstOrNull()?.id.orEmpty()) }
    val selectedVehicle = vehicles.firstOrNull { it.id == selectedVehicleId } ?: vehicles.firstOrNull()
    val maxSeats = (selectedVehicle?.capacidadPasajeros ?: 4).coerceIn(1, 6)
    var availableSeats by remember(maxSeats) {
        mutableIntStateOf(target.asientosEsperando.coerceIn(1, maxSeats))
    }
    var maxDetourText by remember { mutableStateOf("1.5") }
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
                enabled = selectedVehicle != null,
                onClick = {
                    val vehId = selectedVehicle?.id
                    if (vehId.isNullOrBlank()) {
                        validationError = "Necesitas un vehículo aprobado para aceptar pasajeros."
                        return@TextButton
                    }
                    val detour = maxDetourText.trim().toDoubleOrNull()
                    if (detour == null || detour < 0.0 || detour > 10.0) {
                        validationError = "Ingresa un desvío válido entre 0 y 10 km."
                        return@TextButton
                    }
                    val rateKm = rateKmText.trim().toDoubleOrNull()
                    if (rateKm == null || rateKm <= 0.0 || rateKm > 500.0) {
                        validationError = "Ingresa una tarifa válida mayor a S/ 0.00 PEN."
                        return@TextButton
                    }
                    onSubmit(
                        AcceptRouteRequestDto(
                            vehiculoId = vehId,
                            capacidadDisponible = availableSeats,
                            desvioMaximoKm = detour,
                            tipoTarifa = "por_km",
                            tarifaKm = rateKm,
                            observaciones = notes.trim().ifBlank { null }
                        )
                    )
                }
            ) {
                Text("Crear viaje")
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

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PointPickerSection(
    selectedPlace: PublishPlace?,
    isCustom: Boolean,
    name: String,
    latText: String,
    lngText: String,
    onSelectPlace: (PublishPlace) -> Unit,
    onSelectCustom: () -> Unit,
    onNameChange: (String) -> Unit,
    onLatChange: (String) -> Unit,
    onLngChange: (String) -> Unit
) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            allCatalogPlaces.forEach { place ->
                SelectChip(
                    text = place.name,
                    selected = !isCustom && selectedPlace == place,
                    onClick = { onSelectPlace(place) }
                )
            }
            SelectChip(
                text = "Personalizado",
                selected = isCustom,
                onClick = onSelectCustom
            )
        }
        if (isCustom) {
            AppTextField(value = name, onValueChange = onNameChange, label = "Nombre de parada")
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                AppTextField(
                    value = latText,
                    onValueChange = onLatChange,
                    label = "Latitud",
                    keyboardType = KeyboardType.Decimal,
                    modifier = Modifier.weight(1f)
                )
                AppTextField(
                    value = lngText,
                    onValueChange = onLngChange,
                    label = "Longitud",
                    keyboardType = KeyboardType.Decimal,
                    modifier = Modifier.weight(1f)
                )
            }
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
