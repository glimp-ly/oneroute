package com.oneroute.feature.publish

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowForward
import androidx.compose.material.icons.rounded.AddCircleOutline
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.CalendarToday
import androidx.compose.material.icons.rounded.LocalGasStation
import androidx.compose.material.icons.rounded.Luggage
import androidx.compose.material.icons.rounded.Payments
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.SwapVert
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTextField
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.CounterStepper
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.PrimaryPillButton
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.SelectChip
import com.oneroute.core.components.StatusPill
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.maps.PointField
import com.oneroute.core.maps.PointPicker
import com.oneroute.core.maps.RoadPreview
import com.oneroute.data.model.RouteStop
import com.oneroute.data.model.TripDraft
import com.oneroute.data.remote.routes.LocalRoutesController
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.Route
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.CardSurface
import com.oneroute.core.theme.DangerContainer
import com.oneroute.core.theme.DangerRed
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.PrimaryBlueDark
import com.oneroute.core.theme.PrimaryContainer
import com.oneroute.core.theme.SoftContainer
import com.oneroute.core.theme.TextMuted
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary
import java.util.Locale
import kotlin.math.roundToInt

private val luggageOptions = listOf(
    "Pequeño (Mochila)",
    "Medio (Mochila / Maletín)",
    "Grande (Maleta)"
)

private val ruleOptions = listOf(
    "Solo mujeres",
    "No fumar",
    "Mascotas bienvenidas",
    "Aire acondicionado",
    "Música a bordo"
)

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun CreateTripScreen(state: AppState, nav: AppNavigator) {
    val draft = state.tripDraft
    val routes = LocalRoutesController.current
    val defaultDraft = remember { TripDraft() }
    val hasCustomOrigin = draft.originLat != null &&
        draft.originLng != null &&
        !(draft.origin == defaultDraft.origin &&
            draft.originLat == defaultDraft.originLat &&
            draft.originLng == defaultDraft.originLng)
    val origin = RouteStop(draft.origin, MapLatLng(draft.originLat ?: -6.7714, draft.originLng ?: -79.8409))
    val destination = RouteStop(draft.destination, MapLatLng(draft.destinationLat ?: -6.837, draft.destinationLng ?: -79.934))
    var road by remember(origin, destination, draft.stops) { mutableStateOf(emptyList<MapLatLng>()) }
    var addStop by remember { mutableStateOf(false) }
    val valid = draft.hasRouteCoordinates && origin.point != destination.point
    val canReview = valid && (road.size >= 2 || !state.isAuthenticated || routes == null)
    if (addStop) {
        val middle = road.getOrNull(road.size / 2) ?: origin.point
        PointPicker("Parada intermedia", RouteStop("", middle), road, { addStop = false }) { stop ->
            state.updateDraft { it.copy(stops = it.stops + stop) }
            addStop = false
        }
    }

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Publicar Ruta",
                showBrandLogo = true,
                onClose = { nav.back() },
                onHelp = { nav.navigate(Route.HelpCenter) },
                avatarInitials = state.currentUser.initials,
                onAvatarClick = { nav.selectTab(MainTab.PERFIL) }
            )
        },
        bottomBar = {
            Surface(color = CardSurface, shadowElevation = 6.dp) {
                Box(Modifier.fillMaxWidth().navigationBarsPadding().padding(horizontal = 16.dp, vertical = 12.dp)) {
                    PrimaryPillButton(
                        text = "Revisar viaje",
                        trailingIcon = Icons.AutoMirrored.Rounded.ArrowForward,
                        enabled = canReview,
                        onClick = { nav.navigate(Route.PublishPreview) }
                    )
                }
            }
        },
        containerColor = CanvasBackground
    ) { padding ->
        ScreenList(padding, modifier = Modifier.imePadding()) {
            item {
                CompositionLocalProvider(
                    LocalRoutesController provides routes.takeIf { state.isAuthenticated }
                ) {
                    RoadPreview(origin, destination, draft.stops) { result ->
                        road = result?.points.orEmpty()
                        result?.let { state.applyRoutePreview(it.distanceKm, it.durationMin) }
                    }
                }
            }

            item {
                AppCard(corner = 24) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        Text("Trayecto del viaje", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                        PointField("Punto de partida", origin, road, locateOnOpen = !hasCustomOrigin) { selected ->
                            state.updateDraft { it.copy(
                                origin = selected.name, originLat = selected.point.lat, originLng = selected.point.lng,
                                pickupPoint = selected.name, pickupReference = ""
                            ) }
                        }
                        PointField("Destino final", destination, road) { selected ->
                            state.updateDraft { it.copy(
                                destination = selected.name, destinationLat = selected.point.lat, destinationLng = selected.point.lng
                            ) }
                        }

                        AppTextField(
                            value = draft.pickupReference,
                            onValueChange = { value -> state.updateDraft { it.copy(pickupReference = value.take(180)) } },
                            label = "Referencia para la recogida (opcional)"
                        )
                        Text("Destinos frecuentes", style = MaterialTheme.typography.labelMedium, color = TextSecondary)
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            frequentDestinations.forEach { place ->
                                SelectChip(
                                    text = place.name,
                                    selected = draft.destinationLat == place.lat && draft.destinationLng == place.lng,
                                    onClick = {
                                        state.updateDraft {
                                            it.copy(
                                                destination = place.draftLabel(),
                                                destinationLat = place.lat,
                                                destinationLng = place.lng
                                            )
                                        }
                                    }
                                )
                            }
                        }
                        draft.stops.forEachIndexed { index, stop ->
                            PointField("Parada ${index + 1}", stop, road) { selected ->
                                state.updateDraft { it.copy(stops = it.stops.toMutableList().apply { set(index, selected) }) }
                            }
                            TextButton(onClick = {
                                state.updateDraft { it.copy(stops = it.stops.filterIndexed { i, _ -> i != index }) }
                            }) { Text("Quitar parada ${index + 1}") }
                        }
                        Text("Desvío máximo por punto: ${draft.maxDetourKm} km", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                        Text("Cada recogida y descenso debe quedar dentro de esta distancia de tu ruta.",
                            style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                        Slider(
                            value = draft.maxDetourKm.toFloat(),
                            onValueChange = { km -> state.updateDraft { it.copy(maxDetourKm = (km * 2).roundToInt() / 2.0) } },
                            valueRange = 0f..10f, steps = 19
                        )

                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Surface(
                                onClick = { addStop = true },
                                enabled = draft.stops.size < 8 && road.isNotEmpty(),
                                color = SoftContainer,
                                shape = CircleShape
                            ) {
                                Row(Modifier.padding(horizontal = 12.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    Icon(Icons.Rounded.AddCircleOutline, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(16.dp))
                                    Text("Añadir parada intermedia", style = MaterialTheme.typography.labelLarge, color = PrimaryBlue)
                                }
                            }
                            Surface(
                                // Al intercambiar, las coordenadas viajan con su texto.
                                onClick = {
                                    state.updateDraft {
                                        it.copy(
                                            stops = it.stops.reversed(),
                                            pickupPoint = it.destination,
                                            pickupReference = "",
                                            origin = it.destination,
                                            destination = it.origin,
                                            originLat = it.destinationLat,
                                            originLng = it.destinationLng,
                                            destinationLat = it.originLat,
                                            destinationLng = it.originLng
                                        )
                                    }
                                },
                                color = PrimaryContainer,
                                shape = CircleShape
                            ) {
                                Icon(Icons.Rounded.SwapVert, contentDescription = "Intercambiar", tint = PrimaryBlueDark, modifier = Modifier.padding(8.dp))
                            }
                        }
                    }
                }
            }

            item {
                AppCard(corner = 24) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Text("Fecha y Horario de Salida", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            SelectChip(
                                text = "Salir ahora",
                                selected = !draft.isScheduled,
                                onClick = { state.updateDraft { it.copy(isScheduled = false) } }
                            )
                            SelectChip(
                                text = "Programar hora",
                                selected = draft.isScheduled,
                                onClick = { state.updateDraft { it.copy(isScheduled = true) } }
                            )
                        }
                        if (!draft.isScheduled) {
                            Surface(color = PrimaryContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                                Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    Icon(Icons.Rounded.Schedule, contentDescription = null, tint = PrimaryBlueDark, modifier = Modifier.size(18.dp))
                                    Text(
                                        "Salida inmediata: tu viaje inicia al momento de publicar usando tu ubicacion actual.",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = PrimaryBlueDark
                                    )
                                }
                            }
                        } else {
                            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                Surface(
                                    onClick = {
                                        state.updateDraft { it.copy(dateLabel = if (it.dateLabel == "Hoy") "Mañana" else "Hoy") }
                                    },
                                    color = SoftContainer,
                                    shape = RoundedCornerShape(16.dp),
                                    modifier = Modifier.weight(1f)
                                ) {
                                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                                            Text("FECHA", style = MaterialTheme.typography.labelSmall, color = TextMuted)
                                            Icon(Icons.Rounded.CalendarToday, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(16.dp))
                                        }
                                        Text(draft.dateLabel, style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                                    }
                                }
                                Surface(color = SoftContainer, shape = RoundedCornerShape(16.dp), modifier = Modifier.weight(1f)) {
                                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                                            Text("HORA EXACTA", style = MaterialTheme.typography.labelSmall, color = TextMuted)
                                            Icon(Icons.Rounded.Schedule, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(16.dp))
                                        }
                                        Text("${draft.time} hrs", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                                    }
                                }
                            }
                            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                SelectChip("En 15 min", false, {
                                    val now = java.time.ZonedDateTime.now(java.time.ZoneId.of("America/Lima"))
                                    val departure = now.plusMinutes(15)
                                    state.updateDraft { it.copy(
                                        dateLabel = if (departure.toLocalDate() == now.toLocalDate()) "Hoy" else "Mañana",
                                        time = departure.format(java.time.format.DateTimeFormatter.ofPattern("HH:mm"))
                                    ) }
                                })
                                SelectChip("19:00 hrs", draft.dateLabel == "Hoy" && draft.time == "19:00", {
                                    state.updateDraft { it.copy(dateLabel = "Hoy", time = "19:00") }
                                })
                                SelectChip("Mañana 07:30", draft.dateLabel == "Mañana" && draft.time == "07:30", {
                                    state.updateDraft { it.copy(dateLabel = "Mañana", time = "07:30") }
                                })
                            }
                        }
                    }
                }
            }

            item {
                AppCard(corner = 24) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Column(Modifier.weight(1f)) {
                                Text("Plazas Disponibles", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                                Text("Espacio cómodo en asientos traseros", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                            }
                            CounterStepper(value = draft.seats, onChange = { s -> state.updateDraft { it.copy(seats = s) } }, range = 1..4)
                        }

                        Surface(
                            onClick = {
                                val next = (luggageOptions.indexOf(draft.luggage) + 1) % luggageOptions.size
                                state.updateDraft { it.copy(luggage = luggageOptions[next]) }
                            },
                            color = SoftContainer,
                            shape = RoundedCornerShape(16.dp),
                            modifier = Modifier.fillMaxWidth()
                        ) {
                            Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically) {
                                Icon(Icons.Rounded.Luggage, contentDescription = null, tint = PrimaryBlueDark)
                                Spacer(Modifier.width(10.dp))
                                Text("Espacio de equipaje", style = MaterialTheme.typography.bodySmall, color = TextSecondary, modifier = Modifier.weight(1f))
                                Text(draft.luggage, style = MaterialTheme.typography.labelLarge, color = PrimaryBlue)
                            }
                        }

                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Column {
                                Text("PRECIO DEFINIDO POR TI", style = MaterialTheme.typography.labelSmall, color = TextMuted)
                                Text("S/ ${draft.pricePerSeat}.00 PEN / asiento", style = MaterialTheme.typography.titleLarge, color = PrimaryBlue)
                            }
                            StatusPill("Referencia S/ 2/km", container = PrimaryContainer, content = PrimaryBlueDark, icon = Icons.Rounded.AutoAwesome)
                        }

                        Slider(
                            value = draft.pricePerSeat.toFloat(),
                            onValueChange = { v -> state.updateDraft { it.copy(pricePerSeat = (v / 2f).roundToInt() * 2) } },
                            valueRange = 10f..80f,
                            steps = 34,
                            colors = SliderDefaults.colors(thumbColor = PrimaryBlue, activeTrackColor = PrimaryBlue)
                        )
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                            Text("S/ 10 (Mín)", style = MaterialTheme.typography.bodySmall, color = TextMuted)
                            Text("Tú decides la tarifa", style = MaterialTheme.typography.labelSmall, color = PrimaryBlue)
                            Text("S/ 80 (Máx)", style = MaterialTheme.typography.bodySmall, color = TextMuted)
                        }

                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Column(Modifier.weight(1f)) {
                                Text("Aceptación automática", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                Text("Pasa directo a retención 60 s si tu GPS es confiable", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                            }
                            Switch(
                                checked = draft.autoAccept,
                                onCheckedChange = { enabled -> state.updateDraft { it.copy(autoAccept = enabled) } }
                            )
                        }

                        val rateLabel = if (state.commissionRatePercent % 1.0 == 0.0) {
                            state.commissionRatePercent.toInt().toString()
                        } else {
                            String.format(Locale.US, "%.2f", state.commissionRatePercent)
                        }
                        val hasCommissionBalance = state.canPublishTrip()
                        Surface(
                            onClick = { nav.navigate(Route.WalletPayments) },
                            color = if (hasCommissionBalance) SoftContainer else DangerContainer,
                            shape = RoundedCornerShape(14.dp),
                            modifier = Modifier.fillMaxWidth()
                        ) {
                            Row(Modifier.padding(10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Icon(
                                    Icons.Rounded.LocalGasStation,
                                    contentDescription = null,
                                    tint = if (hasCommissionBalance) PrimaryBlue else DangerRed,
                                    modifier = Modifier.size(18.dp)
                                )
                                Text(
                                    if (hasCommissionBalance) {
                                        "Billetera de comisiones activa (S/ ${"%.2f".format(Locale.US, state.commissionWalletBalance)} PEN) • Comision ${rateLabel}%. Toca para recargar."
                                    } else {
                                        "Saldo insuficiente en comisiones (Comision ${rateLabel}%). Toca aqui para recargar antes de publicar."
                                    },
                                    style = MaterialTheme.typography.bodySmall,
                                    color = if (hasCommissionBalance) TextSecondary else DangerRed
                                )
                            }
                        }
                    }
                }
            }

            item {
                AppCard(corner = 24) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Text("Preferencias a Bordo", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                        Text("Tus reglas para una ruta agradable", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            ruleOptions.forEach { rule ->
                                val selected = rule in draft.rules
                                SelectChip(
                                    text = rule,
                                    selected = selected,
                                    onClick = {
                                        state.updateDraft {
                                            val updated = if (selected) it.rules - rule else it.rules + rule
                                            it.copy(rules = updated)
                                        }
                                    }
                                )
                            }
                        }
                    }
                }
            }

            item {
                AppCard(container = SoftContainer, corner = 20) {
                    Row(Modifier.padding(14.dp), verticalAlignment = Alignment.CenterVertically) {
                        IconBubble(Icons.Rounded.Payments, size = 40, container = PrimaryContainer, tint = PrimaryBlueDark)
                        Column(Modifier.weight(1f).padding(horizontal = 12.dp)) {
                            val rateLabel = if (state.commissionRatePercent % 1.0 == 0.0) {
                                state.commissionRatePercent.toInt().toString()
                            } else {
                                String.format(Locale.US, "%.2f", state.commissionRatePercent)
                            }
                            Text("Ingreso proyectado (${draft.seats} pasajeros)", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                            Text("S/ ${draft.earnings}.00 PEN", style = MaterialTheme.typography.headlineSmall, color = TextPrimary)
                            Text("Cobro directo al pasajero (comision ${rateLabel}%)", style = MaterialTheme.typography.bodySmall, color = TextMuted)
                        }
                        Text("Definido por ti", style = MaterialTheme.typography.labelSmall, color = PrimaryBlue)
                    }
                }
            }
        }
    }
}
