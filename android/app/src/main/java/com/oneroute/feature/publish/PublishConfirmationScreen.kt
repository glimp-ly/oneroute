package com.oneroute.feature.publish

import android.widget.Toast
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
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AirlineSeatReclineNormal
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.ConfirmationNumber
import androidx.compose.material.icons.rounded.DirectionsCar
import androidx.compose.material.icons.rounded.Lightbulb
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.Share
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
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
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.PrimaryPillButton
import com.oneroute.core.components.RouteTimeline
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.StatusPill
import com.oneroute.core.components.StylizedQrCode
import com.oneroute.core.components.TonalPillButton
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.maps.RoadPreview
import com.oneroute.core.maps.TripRoadMap
import com.oneroute.core.maps.formatDepartureBadge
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
import com.oneroute.data.model.RouteStop

@Composable
fun PublishConfirmationScreen(tripCode: String, state: AppState, nav: AppNavigator) {
    val context = LocalContext.current
    val trip = state.scheduledTrip(tripCode)
    // tripCode es el id con el que se busca el viaje; al usuario se le muestra el
    // codigo corto que genera el backend cuando existe.
    val displayCode = trip?.tripCode ?: tripCode
    val isImmediate = trip?.isImmediate == true ||
        trip?.status?.contains("curso", ignoreCase = true) == true ||
        trip?.tripStatus?.contains("curso", ignoreCase = true) == true
    val origin = trip?.origin?.takeIf { it.isNotBlank() } ?: "Origen"
    val originDetail = trip?.originDetail?.takeIf { it.isNotBlank() && it != origin } ?: "Punto de partida"
    val destination = trip?.destination?.takeIf { it.isNotBlank() } ?: "Destino"
    val destinationDetail = trip?.destinationDetail?.takeIf { it.isNotBlank() && it != destination } ?: "Punto de llegada"
    val time = if (isImmediate) "Ahora" else trip?.departure?.takeIf { it.isNotBlank() } ?: "--:--"
    val arrival = if (isImmediate) "En curso" else trip?.arrival?.takeIf { it.isNotBlank() } ?: "--:--"
    val price = trip?.price ?: 0
    val departureBadge = when {
        isImmediate -> "Salida inmediata"
        !trip?.departureIso.isNullOrBlank() -> formatDepartureBadge(trip?.departureIso, false, trip?.tripStatus.orEmpty())
        else -> "Hoy a las $time hrs"
    }
    val pickupPt = if (trip?.pickupLat != null && trip.pickupLng != null) MapLatLng(trip.pickupLat, trip.pickupLng) else null
    val dropoffPt = if (trip?.dropoffLat != null && trip.dropoffLng != null) MapLatLng(trip.dropoffLat, trip.dropoffLng) else null

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Publicación Exitosa",
                showBrandLogo = true,
                onClose = { nav.resetTo(Route.Home) },
                onHelp = { nav.navigate(Route.HelpCenter) },
                avatarInitials = state.currentUser.initials
            )
        },
        containerColor = CanvasBackground
    ) { padding ->
        ScreenList(padding, horizontalAlignment = Alignment.CenterHorizontally) {
            item {
                Box(
                    Modifier.size(92.dp).clip(CircleShape).background(PrimaryContainer),
                    contentAlignment = Alignment.Center
                ) {
                    IconBubble(Icons.Rounded.Check, size = 64, container = PrimaryBlue, tint = Color.White)
                }
                Spacer(Modifier.height(14.dp))
                Text("¡Viaje publicado con éxito!", style = MaterialTheme.typography.headlineMedium, color = TextPrimary, textAlign = TextAlign.Center)
                Spacer(Modifier.height(6.dp))
                Text(
                    "Tu ruta ya está visible para miles de pasajeros que viajan hacia $destination hoy.",
                    style = MaterialTheme.typography.bodyMedium,
                    color = TextSecondary,
                    textAlign = TextAlign.Center
                )
            }

            item {
                AppCard(container = SoftContainer, corner = 24) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            StatusPill("ID: #$displayCode", container = PrimaryContainer, content = PrimaryBlueDark, icon = Icons.Rounded.ConfirmationNumber)
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                Icon(Icons.Rounded.Schedule, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(16.dp))
                                Text(departureBadge, style = MaterialTheme.typography.labelLarge, color = PrimaryBlue)
                            }
                        }

                        if (trip != null || (pickupPt != null && dropoffPt != null)) {
                            if (state.isAuthenticated) {
                                TripRoadMap(
                                    tripId = trip?.id ?: tripCode,
                                    authenticated = true,
                                    modifier = Modifier.fillMaxWidth().height(180.dp).clip(RoundedCornerShape(16.dp)),
                                    progress = 0f,
                                    demoOrigin = origin,
                                    demoDestination = destination,
                                    meetingPoint = pickupPt,
                                    destinationPoint = dropoffPt,
                                    interactive = true
                                )
                            } else if (pickupPt != null && dropoffPt != null) {
                                RoadPreview(
                                    origin = RouteStop(origin, pickupPt),
                                    destination = RouteStop(destination, dropoffPt),
                                    mapHeight = 180.dp
                                )
                            } else if (trip != null) {
                                TripRoadMap(
                                    tripId = trip.id,
                                    authenticated = false,
                                    modifier = Modifier.fillMaxWidth().height(180.dp).clip(RoundedCornerShape(16.dp)),
                                    progress = 0f,
                                    demoOrigin = origin,
                                    demoDestination = destination,
                                    interactive = true
                                )
                            }
                        }

                        Surface(color = CardSurface, shape = RoundedCornerShape(18.dp), modifier = Modifier.fillMaxWidth()) {
                            Box(Modifier.padding(14.dp)) {
                                RouteTimeline(
                                    departure = time,
                                    origin = origin,
                                    originDetail = originDetail,
                                    arrival = arrival,
                                    destination = destination,
                                    destinationDetail = destinationDetail
                                )
                            }
                        }

                        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                Text("GANANCIA PROYECTADA", style = MaterialTheme.typography.labelSmall, color = TextMuted)
                                Text("Hasta S/ $price PEN", style = MaterialTheme.typography.headlineSmall, color = PrimaryBlue)
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                    Icon(Icons.Rounded.AirlineSeatReclineNormal, contentDescription = null, tint = TextSecondary, modifier = Modifier.size(16.dp))
                                    Text(trip?.seatInfo ?: "3 asientos disponibles", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                }
                            }
                            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                StylizedQrCode(code = displayCode, modifier = Modifier.size(88.dp).clip(RoundedCornerShape(12.dp)))
                                Text("Pase Conductor", style = MaterialTheme.typography.labelSmall, color = TextSecondary)
                            }
                        }
                    }
                }
            }

            item {
                AppCard(container = SoftContainer, corner = 22) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Icon(Icons.Rounded.Lightbulb, contentDescription = null, tint = PrimaryBlue)
                            Text("Próximos pasos", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                        }
                        NextStepRow(1, "Te notificaremos por push y WhatsApp cuando un pasajero reserve un asiento.")
                        NextStepRow(2, "Podrás revisar las calificaciones y el perfil verificado de cada pasajero antes de aceptar.")
                        NextStepRow(3, "Recuerda llegar 5 minutos antes al punto de encuentro en $origin.")
                    }
                }
            }

            item {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    PrimaryPillButton(
                        text = "Ver en Mis Viajes",
                        icon = Icons.Rounded.DirectionsCar,
                        onClick = { nav.selectTab(MainTab.MIS_VIAJES) }
                    )
                    TonalPillButton(
                        text = "Compartir enlace del viaje",
                        icon = Icons.Rounded.Share,
                        onClick = { Toast.makeText(context, "Enlace del viaje #$displayCode copiado", Toast.LENGTH_SHORT).show() }
                    )
                    TextButton(onClick = { nav.resetTo(Route.Home) }) {
                        Text("Ir al Inicio", style = MaterialTheme.typography.labelLarge, color = PrimaryBlue)
                    }
                }
            }
        }
    }
}

@Composable
private fun NextStepRow(step: Int, text: String) {
    Row(verticalAlignment = Alignment.Top, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        Box(
            Modifier.size(24.dp).clip(CircleShape).background(PrimaryContainer),
            contentAlignment = Alignment.Center
        ) {
            Text(step.toString(), style = MaterialTheme.typography.labelMedium, color = PrimaryBlueDark)
        }
        Text(text, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
    }
}
