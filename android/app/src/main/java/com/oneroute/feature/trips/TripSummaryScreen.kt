package com.oneroute.feature.trips

import android.widget.Toast
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.Chat
import androidx.compose.material.icons.automirrored.rounded.TrendingUp
import androidx.compose.material.icons.rounded.AccountBalanceWallet
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.DirectionsCar
import androidx.compose.material.icons.rounded.Eco
import androidx.compose.material.icons.rounded.Home
import androidx.compose.material.icons.rounded.NearMe
import androidx.compose.material.icons.rounded.Park
import androidx.compose.material.icons.rounded.Report
import androidx.compose.material.icons.rounded.Savings
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.Speed
import androidx.compose.material.icons.rounded.Star
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.AvatarBadge
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.PrimaryPillButton
import com.oneroute.core.components.RatingLabel
import com.oneroute.core.components.RouteTimeline
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.StatusPill
import com.oneroute.core.components.TonalPillButton
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.maps.TripRoadMap
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.Route
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.EcoContainer
import com.oneroute.core.theme.EcoTeal
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.PrimaryBlueDark
import com.oneroute.core.theme.PrimaryContainer
import com.oneroute.core.theme.SoftContainer
import com.oneroute.core.theme.SuccessContainer
import com.oneroute.core.theme.SuccessGreen
import com.oneroute.core.theme.TextMuted
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary
import com.oneroute.data.repository.MockRepository
import kotlin.math.roundToInt

@Composable
fun TripSummaryScreen(tripId: String, state: AppState, nav: AppNavigator) {
    val context = LocalContext.current
    val historyItem = state.historyTrips.firstOrNull {
        it.id == "ht-done-$tripId" || it.id == tripId || it.reservationId == tripId
    }
    val scheduledItem = state.scheduledTrip(tripId)
        ?: state.scheduledTrips.firstOrNull { it.reservationId == tripId }
    val reservationId = historyItem?.reservationId?.ifBlank { null }
        ?: scheduledItem?.reservationId?.ifBlank { null }
        ?: tripId

    val fallbackDriver = if (state.isAuthenticated) null else MockRepository.carlos
    val driver = scheduledItem?.driver ?: fallbackDriver
    val counterpartName = driver?.name ?: historyItem?.counterpart?.takeIf { it.isNotBlank() } ?: "Conductor OneRoute"
    val counterpartInitials = driver?.initials
        ?: counterpartName.split(' ').filter { it.isNotBlank() }.take(2).joinToString("") { it.first().uppercase() }.ifBlank { "OR" }
    val counterpartRating = driver?.rating ?: historyItem?.counterpartRating
    val counterpartTripsCount = driver?.totalTrips
    val vehicleLabel = driver?.let { "${it.vehicle} • ${it.color}" }
        ?: historyItem?.counterpartInfo?.takeIf { it.isNotBlank() }
        ?: "Vehiculo compartido"
    val vehiclePlate = driver?.plate?.takeIf { it.isNotBlank() } ?: "Verificado"

    val origin = historyItem?.origin ?: scheduledItem?.origin ?: "Origen"
    val originDetail = historyItem?.originDetail ?: scheduledItem?.originDetail ?: origin
    val destination = historyItem?.destination ?: scheduledItem?.destination ?: "Destino"
    val destinationDetail = historyItem?.destinationDetail ?: scheduledItem?.destinationDetail ?: destination
    val isImmediate = scheduledItem?.isImmediate == true
    val departure = if (isImmediate) "Ahora" else (scheduledItem?.departure ?: "--:--")
    val arrival = if (isImmediate) "Finalizado" else (scheduledItem?.arrival ?: "--:--")
    val dateLabel = historyItem?.dateLabel?.takeIf { it.isNotBlank() }
        ?: scheduledItem?.dateTag?.takeIf { it.isNotBlank() }
        ?: "Completado"
    val mapTripId = historyItem?.viajeId?.takeIf { it.isNotBlank() }
        ?: scheduledItem?.id
        ?: tripId
    val pickupPt = if (scheduledItem?.pickupLat != null && scheduledItem.pickupLng != null) {
        MapLatLng(scheduledItem.pickupLat, scheduledItem.pickupLng)
    } else {
        null
    }
    val dropoffPt = if (scheduledItem?.dropoffLat != null && scheduledItem.dropoffLng != null) {
        MapLatLng(scheduledItem.dropoffLat, scheduledItem.dropoffLng)
    } else {
        null
    }

    val price = historyItem?.amount ?: scheduledItem?.price ?: 0
    val durationMin = (scheduledItem?.durationMin ?: 30).coerceAtLeast(1)
    val estDistanceKm = (durationMin / 3.0).coerceAtLeast(1.0)
    val estCo2Kg = estDistanceKm * 0.12
    val estTaxiRef = (price * 2.2).roundToInt().coerceAtLeast(price)
    val estSavingsPen = (estTaxiRef - price).coerceAtLeast(0)
    val paymentLabel = scheduledItem?.paymentMethod?.takeIf { it.isNotBlank() } ?: "Pago directo con el conductor"

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Viaje Finalizado",
                onBack = { nav.back() },
                onClose = { nav.resetTo(Route.Home) },
                avatarInitials = state.currentUser.initials
            )
        },
        containerColor = CanvasBackground
    ) { padding ->
        ScreenList(padding, horizontalAlignment = Alignment.CenterHorizontally) {
            item {
                Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Box(Modifier.size(84.dp).clip(CircleShape).background(SoftContainer), contentAlignment = Alignment.Center) {
                        Box(Modifier.size(62.dp).clip(CircleShape).background(PrimaryContainer), contentAlignment = Alignment.Center) {
                            IconBubble(Icons.Rounded.Check, size = 44, container = PrimaryBlue, tint = Color.White)
                        }
                    }
                    Text("Has llegado a tu destino", style = MaterialTheme.typography.headlineMedium, color = TextPrimary, textAlign = TextAlign.Center)
                    Text("Viaje completado • $dateLabel", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                    StatusPill("$origin a $destination", container = PrimaryContainer, content = PrimaryBlueDark, icon = Icons.Rounded.NearMe)
                }
            }

            item {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                    Text("Impacto del viaje compartido", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                        Icon(Icons.AutoMirrored.Rounded.TrendingUp, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(16.dp))
                        Text("Resumen", style = MaterialTheme.typography.labelMedium, color = PrimaryBlue)
                    }
                }
            }

            item {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        MetricCard(Icons.Rounded.Savings, "S/ $estSavingsPen.00", "Ahorro est. vs. Taxi", "PEN", Modifier.weight(1f))
                        MetricCard(Icons.Rounded.Eco, "%.1f kg".format(estCo2Kg), "CO2 evitado est.", "Huella", Modifier.weight(1f), eco = true)
                    }
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        MetricCard(Icons.Rounded.Speed, "%.1f km".format(estDistanceKm), "Distancia est.", null, Modifier.weight(1f))
                        MetricCard(Icons.Rounded.Schedule, "$durationMin min", "Tiempo a bordo", null, Modifier.weight(1f))
                    }
                }
            }

            item {
                AppCard(container = PrimaryContainer, corner = 20) {
                    Row(Modifier.padding(14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        IconBubble(Icons.Rounded.Park, size = 40, container = CanvasBackground, tint = PrimaryBlue)
                        Text(
                            "Gracias por compartir tu viaje en OneRoute y contribuir a reducir la congestion vehicular.",
                            style = MaterialTheme.typography.bodySmall,
                            color = PrimaryBlueDark
                        )
                    }
                }
            }

            item {
                AppCard(corner = 24) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                            AvatarBadge(counterpartInitials, size = 48, verified = driver?.verified == true)
                            Column(Modifier.weight(1f).padding(horizontal = 12.dp)) {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    Text(counterpartName, style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                                    driver?.badge?.let { StatusPill(it, container = SoftContainer, content = PrimaryBlueDark) }
                                }
                                if (counterpartRating != null) {
                                    val suffix = counterpartTripsCount?.let { "• $it viajes completados" } ?: ""
                                    RatingLabel(counterpartRating, suffix = suffix)
                                }
                            }
                            IconButton(
                                onClick = {
                                    val conv = state.conversations.firstOrNull {
                                        it.id == reservationId || it.name.contains(counterpartName.substringBefore(' '))
                                    }
                                    if (conv != null) nav.navigate(Route.RideChat(conv.id))
                                    else Toast.makeText(context, "Conversacion disponible en Mensajes", Toast.LENGTH_SHORT).show()
                                },
                                modifier = Modifier.size(38.dp).background(SoftContainer, CircleShape)
                            ) {
                                Icon(Icons.AutoMirrored.Rounded.Chat, contentDescription = "Chat", tint = PrimaryBlueDark, modifier = Modifier.size(18.dp))
                            }
                        }

                        Surface(color = SoftContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                            Row(Modifier.padding(12.dp), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    Icon(Icons.Rounded.DirectionsCar, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(18.dp))
                                    Text(vehicleLabel, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                }
                                StatusPill(vehiclePlate, container = PrimaryContainer, content = PrimaryBlueDark)
                            }
                        }

                        RouteTimeline(
                            departure = departure,
                            origin = origin,
                            originDetail = if (originDetail != origin) originDetail else "Punto de partida",
                            arrival = arrival,
                            destination = destination,
                            destinationDetail = if (destinationDetail != destination) destinationDetail else "Punto de llegada"
                        )
                    }
                }
            }

            if (scheduledItem != null || !historyItem?.viajeId.isNullOrBlank() || (pickupPt != null && dropoffPt != null)) {
                item {
                    AppCard(corner = 24) {
                        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Text("Recorrido realizado", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                            TripRoadMap(
                                tripId = mapTripId,
                                authenticated = state.isAuthenticated && mapTripId.isNotBlank(),
                                modifier = Modifier.fillMaxWidth().height(180.dp).clip(RoundedCornerShape(16.dp)),
                                progress = 1f,
                                demoOrigin = origin,
                                demoDestination = destination,
                                meetingPoint = pickupPt,
                                destinationPoint = dropoffPt,
                                interactive = true
                            )
                        }
                    }
                }
            }

            item {
                AppCard(corner = 24) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Text("TOTAL REGISTRADO", style = MaterialTheme.typography.labelSmall, color = TextMuted)
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Text("S/ $price.00 PEN", style = MaterialTheme.typography.headlineSmall, color = PrimaryBlue)
                            StatusPill(
                                historyItem?.statusLabel ?: "Completado",
                                container = SuccessContainer,
                                content = SuccessGreen,
                                icon = Icons.Rounded.Check
                            )
                        }
                        Surface(color = SoftContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                            Row(Modifier.padding(12.dp), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                    Icon(Icons.Rounded.AccountBalanceWallet, contentDescription = null, tint = TextSecondary)
                                    Column {
                                        Text("Metodo de pago", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                        Text(paymentLabel, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                    }
                                }
                                Text("PEN", style = MaterialTheme.typography.bodySmall, color = TextMuted)
                            }
                        }
                    }
                }
            }

            item {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    PrimaryPillButton(
                        text = "Calificar a $counterpartName",
                        icon = Icons.Rounded.Star,
                        onClick = { nav.navigate(Route.RateUser(reservationId, counterpartName, "$vehicleLabel • $vehiclePlate")) }
                    )
                    TonalPillButton(
                        text = "Reportar usuario / incidente",
                        icon = Icons.Rounded.Report,
                        onClick = { nav.navigate(Route.SafetyReports(tripId, initialTab = 1)) }
                    )
                    TonalPillButton(
                        text = "Volver al Inicio",
                        icon = Icons.Rounded.Home,
                        onClick = { nav.resetTo(Route.Home) }
                    )
                }
            }
        }
    }
}

@Composable
private fun MetricCard(
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    value: String,
    label: String,
    badge: String?,
    modifier: Modifier = Modifier,
    eco: Boolean = false
) {
    AppCard(modifier = modifier, container = SoftContainer, corner = 20) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                IconBubble(icon, size = 34, container = if (eco) EcoContainer else PrimaryContainer, tint = if (eco) EcoTeal else PrimaryBlue)
                if (badge != null) StatusPill(badge, container = if (eco) EcoContainer else PrimaryContainer, content = if (eco) EcoTeal else PrimaryBlueDark)
            }
            Text(value, style = MaterialTheme.typography.headlineSmall, color = TextPrimary)
            Text(label, style = MaterialTheme.typography.bodySmall, color = TextMuted)
        }
    }
}
