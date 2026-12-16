package com.oneroute.feature.publish

import android.widget.Toast
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AirlineSeatReclineNormal
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.DirectionsCar
import androidx.compose.material.icons.rounded.Eco
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.LocalGasStation
import androidx.compose.material.icons.rounded.Payments
import androidx.compose.material.icons.rounded.RocketLaunch
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.Shield
import androidx.compose.material.icons.rounded.Verified
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.AvatarBadge
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.PrimaryPillButton
import com.oneroute.core.components.RouteTimeline
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.StatusPill
import com.oneroute.core.components.TonalPillButton
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.maps.RoadPreview
import com.oneroute.data.model.RouteStop
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.Route
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.CardSurface
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.PrimaryBlueDark
import com.oneroute.core.theme.PrimaryContainer
import com.oneroute.core.theme.SoftContainer
import com.oneroute.core.theme.TextMuted
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary
import com.oneroute.data.remote.auth.LocalAuthController
import com.oneroute.data.remote.auth.parsedVehicles
import com.oneroute.data.remote.routes.LocalRoutesController
import com.oneroute.data.remote.tracking.DeviceLocationHelper
import com.oneroute.core.theme.DangerRed
import androidx.compose.material.icons.rounded.ErrorOutline
import kotlinx.coroutines.launch
import java.time.LocalTime
import java.util.Locale

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun PublishPreviewScreen(state: AppState, nav: AppNavigator) {
    val context = LocalContext.current
    val coroutineScope = rememberCoroutineScope()
    val draft = state.tripDraft
    val vehicle = state.vehicle
    val authController = LocalAuthController.current
    val driverStatus = authController?.driverStatus
    val primaryRemoteVehicle = remember(driverStatus) {
        driverStatus?.parsedVehicles()?.firstOrNull()
    }
    val routes = LocalRoutesController.current
    // Con backend, el saldo de comisiones lo valida el servidor (COMMISSION_BALANCE_LOW).
    var ready by remember { mutableStateOf(false) }
    var fetchingLocation by remember { mutableStateOf(false) }
    val canPublish = if (routes != null) ready && !state.routesBusy && !fetchingLocation else state.canPublishTrip()
    LaunchedEffect(Unit) { routes?.clearError() }

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Resumen de Publicación",
                showBrandLogo = true,
                onBack = { nav.back() },
                onHelp = { nav.navigate(Route.HelpCenter) },
                avatarInitials = state.currentUser.initials,
                onAvatarClick = { nav.selectTab(MainTab.PERFIL) }
            )
        },
        bottomBar = {
            Surface(color = CardSurface, shadowElevation = 6.dp) {
                Row(
                    Modifier.fillMaxWidth().navigationBarsPadding().padding(horizontal = 16.dp, vertical = 12.dp),
                    horizontalArrangement = Arrangement.spacedBy(10.dp)
                ) {
                    TonalPillButton(
                        text = "Editar",
                        icon = Icons.Rounded.Edit,
                        modifier = Modifier.weight(0.9f),
                        onClick = { nav.back() }
                    )
                    PrimaryPillButton(
                        text = when {
                            state.routesBusy || fetchingLocation -> "Publicando..."
                            routes != null && !ready -> "Verifica la ruta"
                            canPublish -> "Publicar viaje ahora"
                            else -> "Recarga comisiones primero"
                        },
                        trailingIcon = Icons.Rounded.RocketLaunch,
                        enabled = canPublish,
                        modifier = Modifier.weight(1.6f),
                        onClick = {
                            if (routes != null) {
                                val onPublished: (String) -> Unit = { tripId ->
                                    nav.resetTo(Route.Home)
                                    nav.navigate(Route.PublishConfirmation(tripId))
                                }
                                val onError: (String) -> Unit = { msg ->
                                    Toast.makeText(context, msg, Toast.LENGTH_LONG).show()
                                }
                                if (!draft.isScheduled) {
                                    coroutineScope.launch {
                                        fetchingLocation = true
                                        val gps = try {
                                            DeviceLocationHelper.getFreshLocation(context)
                                        } finally {
                                            fetchingLocation = false
                                        }
                                        val immediateLoc = gps?.let { MapLatLng(it.first, it.second) }
                                            ?: if (draft.originLat != null && draft.originLng != null) {
                                                MapLatLng(draft.originLat, draft.originLng)
                                            } else {
                                                null
                                            }
                                        routes.publishFromDraft(
                                            draft,
                                            onError,
                                            onPublished,
                                            immediateLocation = immediateLoc
                                        )
                                    }
                                } else {
                                    routes.publishFromDraft(
                                        draft,
                                        onError,
                                        onPublished,
                                        immediateLocation = null
                                    )
                                }
                            } else {
                                val published = state.publishDraftTrip()
                                if (published != null) {
                                    nav.resetTo(Route.Home)
                                    nav.navigate(Route.PublishConfirmation(published.id))
                                }
                            }
                        }
                    )
                }
            }
        },
        containerColor = CanvasBackground
    ) { padding ->
        ScreenList(padding) {
            state.routesError?.let { mensaje ->
                item { PublishErrorBanner(mensaje) }
            }
            item {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                    StatusPill("Paso final de publicación", container = PrimaryContainer, content = PrimaryBlueDark, icon = Icons.Rounded.CheckCircle)
                    Text("Publicación rápida", style = MaterialTheme.typography.labelMedium, color = TextSecondary)
                }
                Spacer(Modifier.height(6.dp))
                Text(
                    "Revisa las condiciones antes de poner tu ruta a disposición de los pasajeros de la comunidad.",
                    style = MaterialTheme.typography.bodyMedium,
                    color = TextSecondary
                )
            }

            item {
                AppCard(container = SoftContainer, corner = 24) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Column {
                                Text("Tus ganancias estimadas", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                Text("S/ ${draft.earnings}.00 PEN", style = MaterialTheme.typography.headlineMedium, color = PrimaryBlue)
                                Text("Basado en ${draft.seats} asientos a S/ ${draft.pricePerSeat}.00 (definido por ti)", style = MaterialTheme.typography.bodySmall, color = TextMuted)
                            }
                            IconBubble(Icons.Rounded.Payments, size = 48, container = PrimaryBlue, tint = Color.White)
                        }

                        val rateLabel = if (state.commissionRatePercent % 1.0 == 0.0) {
                            state.commissionRatePercent.toInt().toString()
                        } else {
                            String.format(Locale.US, "%.2f", state.commissionRatePercent)
                        }
                        Surface(color = CardSurface, shape = RoundedCornerShape(18.dp), modifier = Modifier.fillMaxWidth()) {
                            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                BreakdownRow(
                                    Icons.Rounded.Schedule,
                                    "Salida",
                                    if (!draft.isScheduled) "Salida inmediata (sale al publicar)" else "${draft.dateLabel} • ${draft.time} hrs"
                                )
                                BreakdownRow(Icons.Rounded.Payments, "Tarifa definida por ti", "${draft.seats} × S/ ${draft.pricePerSeat}.00 PEN")
                                BreakdownRow(Icons.Rounded.Verified, "Comisión de plataforma", "${rateLabel}% (descontado de tu Billetera de Comisiones)")
                                BreakdownRow(Icons.Rounded.LocalGasStation, "Modo de aceptación", if (draft.autoAccept) "Automática (GPS confiable)" else "Manual (60 s)")
                                BreakdownRow(Icons.Rounded.Eco, "Impacto ambiental", "~8.6 kg CO₂ evitados")
                            }
                        }

                        Text(
                            "Los pasajeros te pagan directamente (Efectivo, Yape, Plin, Bim u Otros). La plataforma descuenta ${rateLabel}% de tu Billetera de Comisiones.",
                            style = MaterialTheme.typography.bodySmall,
                            color = TextSecondary
                        )
                    }
                }
            }

            item {
                AppCard(corner = 24) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Text("Itinerario y Recorrido", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                            StatusPill(
                                if (!draft.isScheduled) "Salida inmediata" else draft.dateLabel,
                                container = if (!draft.isScheduled) PrimaryContainer else SoftContainer,
                                content = if (!draft.isScheduled) PrimaryBlueDark else TextSecondary
                            )
                        }
                        if (draft.hasRouteCoordinates) {
                            RoadPreview(
                                RouteStop(draft.origin, MapLatLng(draft.originLat!!, draft.originLng!!)),
                                RouteStop(draft.destination, MapLatLng(draft.destinationLat!!, draft.destinationLng!!)),
                                draft.stops
                            ) { result ->
                                ready = result != null
                                result?.let { state.applyRoutePreview(it.distanceKm, it.durationMin) }
                            }
                        }
                        draft.stops.forEachIndexed { index, stop ->
                            Text("Parada ${index + 1} · ${stop.name}", style = MaterialTheme.typography.bodyMedium, color = TextPrimary)
                        }
                        Text("Desvío permitido por punto: ${draft.maxDetourKm} km", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                        val departureLabel = if (!draft.isScheduled) {
                            "Salida inmediata (sale al publicar)"
                        } else {
                            "${draft.time} hrs"
                        }
                        val arrivalLabel = if (!draft.isScheduled) {
                            draft.durationMin?.let { "$it min aprox." } ?: "Calculando…"
                        } else {
                            draft.durationMin?.let { minutes ->
                                val formatted = runCatching {
                                    LocalTime.parse(draft.time).plusMinutes(minutes.toLong()).toString()
                                }.getOrElse { draft.time }
                                if (formatted.endsWith("hrs")) formatted else "$formatted hrs"
                            } ?: "Calculando…"
                        }
                        RouteTimeline(
                            departure = departureLabel,
                            origin = draft.origin,
                            originDetail = draft.pickupReference.ifBlank { "Punto de partida seleccionado" },
                            arrival = arrivalLabel,
                            destination = draft.destination,
                            destinationDetail = "Destino seleccionado"
                        )
                    }
                }
            }

            item {
                AppCard(corner = 24) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Text("Vehículo & Espacios", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                            StatusPill(
                                if (state.isAuthenticated && !state.driverApproved) "Pendiente" else "Verificado",
                                container = SoftContainer,
                                content = TextPrimary,
                                icon = Icons.Rounded.Shield
                            )
                        }
                        Surface(color = SoftContainer, shape = RoundedCornerShape(16.dp), modifier = Modifier.fillMaxWidth()) {
                            Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                                IconBubble(Icons.Rounded.DirectionsCar, size = 44, container = PrimaryContainer, tint = PrimaryBlueDark)
                                Column {
                                    if (state.isAuthenticated) {
                                        if (primaryRemoteVehicle != null) {
                                            val titleText = listOfNotNull(
                                                primaryRemoteVehicle.marca.takeIf { it.isNotBlank() },
                                                primaryRemoteVehicle.modelo.takeIf { it.isNotBlank() },
                                                primaryRemoteVehicle.anio?.toString()
                                            ).joinToString(" ").ifBlank { "Vehículo registrado" }
                                            val detailText = listOfNotNull(
                                                primaryRemoteVehicle.color?.takeIf { it.isNotBlank() },
                                                primaryRemoteVehicle.placa.takeIf { it.isNotBlank() }?.let { "Placa $it" }
                                            ).joinToString(" • ").ifBlank { "${primaryRemoteVehicle.capacidadPasajeros} plazas autorizadas" }
                                            Text(titleText, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                            Text(detailText, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                        } else {
                                            Text("Registra tu vehículo para publicar", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                            Text("Completa tu perfil de conductor", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                        }
                                    } else {
                                        Text("${vehicle.model} ${vehicle.year}", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                        Text("${vehicle.colorName} • Placa ${vehicle.plate}", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                    }
                                }
                            }
                        }

                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                            Text("Capacidad de viaje", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                            Text("${draft.seats} plazas reservables", style = MaterialTheme.typography.labelMedium, color = PrimaryBlue)
                        }
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            SeatBox("Conductor", "Tú", active = false, modifier = Modifier.weight(1f))
                            SeatBox("Copiloto", if (draft.seats >= 1) "Disponible" else "Cerrado", active = draft.seats >= 1, modifier = Modifier.weight(1f))
                            SeatBox("Atrás Izq.", if (draft.seats >= 2) "Disponible" else "Cerrado", active = draft.seats >= 2, modifier = Modifier.weight(1f))
                            SeatBox("Atrás Der.", if (draft.seats >= 3) "Disponible" else "Cerrado", active = draft.seats >= 3, modifier = Modifier.weight(1f))
                        }

                        Text("Reglas a bordo aceptadas", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            draft.rules.forEach { StatusPill(it, container = SoftContainer, content = TextPrimary) }
                        }
                    }
                }
            }

            item {
                AppCard(container = SoftContainer, corner = 20) {
                    Row(Modifier.padding(14.dp), verticalAlignment = Alignment.Top, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        IconBubble(Icons.Rounded.Shield, size = 40, container = CardSurface, tint = PrimaryBlueDark)
                        Column {
                            Text("Cobertura Total Rímac & OneRoute", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                            Text(
                                "Viaje 100% protegido con póliza de seguro SOAT y cobertura Rímac para ocupantes con monitoreo GPS 24/7.",
                                style = MaterialTheme.typography.bodySmall,
                                color = TextSecondary
                            )
                        }
                    }
                }
            }

            item {
                Row(Modifier.fillMaxWidth().padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    AvatarBadge(state.currentUser.initials, size = 36)
                    Text(
                        "Publicas como ${state.currentUser.firstName} (${state.currentUser.rating}/5 • ${state.currentUser.sharedTrips} viajes). Los pasajeros podrán enviarte solicitudes al instante.",
                        style = MaterialTheme.typography.bodySmall,
                        color = TextSecondary
                    )
                }
            }
        }
    }
}

@Composable
private fun BreakdownRow(icon: androidx.compose.ui.graphics.vector.ImageVector, label: String, value: String) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Icon(icon, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(18.dp))
        Text(label, style = MaterialTheme.typography.bodySmall, color = TextSecondary, modifier = Modifier.weight(1f))
        Text(value, style = MaterialTheme.typography.labelLarge, color = TextPrimary)
    }
}

@Composable
private fun SeatBox(label: String, status: String, active: Boolean, modifier: Modifier = Modifier) {
    Surface(
        color = if (active) PrimaryContainer else SoftContainer,
        shape = RoundedCornerShape(14.dp),
        modifier = modifier
    ) {
        Column(Modifier.padding(vertical = 10.dp, horizontal = 4.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Icon(
                Icons.Rounded.AirlineSeatReclineNormal,
                contentDescription = null,
                tint = if (active) PrimaryBlueDark else TextMuted,
                modifier = Modifier.size(18.dp)
            )
            Text(label, style = MaterialTheme.typography.labelSmall, color = TextPrimary)
            Text(status, style = MaterialTheme.typography.labelSmall, color = if (active) PrimaryBlue else TextMuted)
        }
    }
}

/** Aviso de error del backend al publicar, con los colores del tema. */
@Composable
private fun PublishErrorBanner(message: String) {
    Surface(color = CardSurface, shape = RoundedCornerShape(16.dp), modifier = Modifier.fillMaxWidth()) {
        Row(
            Modifier.padding(12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            Icon(Icons.Rounded.ErrorOutline, contentDescription = null, tint = DangerRed, modifier = Modifier.size(20.dp))
            Text(message, style = MaterialTheme.typography.bodyMedium, color = DangerRed)
        }
    }
}
