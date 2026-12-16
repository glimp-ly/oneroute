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
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Cancel
import androidx.compose.material.icons.rounded.Payments
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.VerifiedUser
import androidx.compose.material.icons.rounded.Warning
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.RadioButtonDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTextField
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.AvatarBadge
import com.oneroute.core.components.DangerPillButton
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.StatusPill
import com.oneroute.core.components.TonalPillButton
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.Route
import com.oneroute.data.model.TripRole
import com.oneroute.data.remote.routes.LocalRoutesController
import com.oneroute.data.remote.tracking.LocalTrackingController
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.CardSurface
import com.oneroute.core.theme.DangerContainer
import com.oneroute.core.theme.DangerRed
import com.oneroute.core.theme.OutlineSoft
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.PrimaryBlueDark
import com.oneroute.core.theme.PrimaryContainer
import com.oneroute.core.theme.SoftContainer
import com.oneroute.core.theme.TextMuted
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary

private val passengerCancelReasons = listOf(
    "Cambio imprevisto de planes o itinerario",
    "Punto de recogida muy lejano o inaccesible",
    "Tiempo de espera excesivo / retraso reportado",
    "Encontré otro medio de transporte",
    "Emergencia personal / de salud",
    "Otro motivo"
)

private val driverCancelReasons = listOf(
    "Emergencia personal o de salud",
    "Falla mecánica o problema con el vehículo",
    "Cambio imprevisto de ruta o horario",
    "Condiciones de tránsito o seguridad en la vía",
    "Otro motivo"
)

@Composable
fun CancelTripScreen(tripId: String, state: AppState, nav: AppNavigator) {
    val context = LocalContext.current
    val trackingController = LocalTrackingController.current
    val routesController = LocalRoutesController.current
    val trip = state.scheduledTrip(tripId)
        ?: state.scheduledTrips.firstOrNull { it.reservationId == tripId }
        ?: state.scheduledTrips.firstOrNull()
    val targetTripId = trip?.id ?: tripId
    val isDriver = (trip?.role == TripRole.DRIVER) ||
        (trip?.reservationId.isNullOrBlank() && state.driverModeEnabled)
    val cancelReasons = if (isDriver) driverCancelReasons else passengerCancelReasons
    val holderName = if (isDriver) state.currentUser.name else (trip?.driver?.name ?: "Conductor OneRoute")
    val price = trip?.price ?: 0
    val dateLabel = trip?.dateTag?.takeIf { it.isNotBlank() } ?: "Hoy"
    val timeLabel = when {
        trip?.isImmediate == true -> "Salida inmediata"
        !trip?.departure.isNullOrBlank() -> "${trip?.departure} hrs"
        else -> "Por confirmar"
    }
    val originText = buildString {
        append(trip?.origin?.ifBlank { "Origen del viaje" } ?: "Origen del viaje")
        val detail = trip?.originDetail.orEmpty().trim()
        if (detail.isNotBlank() && detail != trip?.origin) {
            append(" ($detail)")
        }
    }
    val destText = buildString {
        append(trip?.destination?.ifBlank { "Destino del viaje" } ?: "Destino del viaje")
        val detail = trip?.destinationDetail.orEmpty().trim()
        if (detail.isNotBlank() && detail != trip?.destination) {
            append(" ($detail)")
        }
    }
    var reasonIndex by rememberSaveable(isDriver) { mutableIntStateOf(0) }
    var comments by rememberSaveable { mutableStateOf("") }
    var showConfirm by remember { mutableStateOf(false) }

    val selectedReason = cancelReasons.getOrElse(reasonIndex) { cancelReasons.first() }
    val commentRequired = reasonIndex == cancelReasons.lastIndex
    val trimmedComments = comments.trim()
    val effectiveReason = if (trimmedComments.isNotEmpty()) {
        "$selectedReason: $trimmedComments"
    } else {
        selectedReason
    }
    val canConfirm = (!commentRequired || trimmedComments.length >= 4) && effectiveReason.length >= 10

    if (showConfirm) {
        AlertDialog(
            onDismissRequest = { showConfirm = false },
            title = { Text(if (isDriver) "¿Cancelar viaje completo?" else "¿Confirmar cancelación?") },
            text = {
                Text(
                    if (isDriver) {
                        "Se cancelará el viaje hacia ${trip?.destination?.ifBlank { "tu destino" } ?: "tu destino"} y se notificará a los pasajeros con reserva activa."
                    } else {
                        "Se cancelará tu lugar en la ruta hacia ${trip?.destination?.ifBlank { "tu destino" } ?: "tu destino"}. Esta cancelación no genera cargos dentro de la app."
                    }
                )
            },
            confirmButton = {
                TextButton(onClick = {
                    showConfirm = false
                    if (isDriver) {
                        if (state.isAuthenticated && routesController != null) {
                            routesController.cancelTrip(
                                tripId = targetTripId,
                                reason = effectiveReason,
                                onError = { msg -> Toast.makeText(context, msg, Toast.LENGTH_LONG).show() },
                                onSuccess = { res ->
                                    val msg = if (res.reservasCanceladas > 0) {
                                        "Viaje cancelado. Se notificó a ${res.reservasCanceladas} pasajero(s)."
                                    } else {
                                        "Viaje cancelado correctamente."
                                    }
                                    Toast.makeText(context, msg, Toast.LENGTH_LONG).show()
                                    nav.selectTab(MainTab.MIS_VIAJES)
                                }
                            )
                        } else {
                            state.cancelScheduledTrip(targetTripId, effectiveReason)
                            Toast.makeText(context, "Viaje cancelado correctamente.", Toast.LENGTH_LONG).show()
                            nav.selectTab(MainTab.MIS_VIAJES)
                        }
                    } else {
                        val reservationId = trip?.reservationId?.takeIf { it.isNotBlank() } ?: targetTripId
                        if (state.isAuthenticated && trackingController != null) {
                            trackingController.cancelReservation(
                                reservationId = reservationId,
                                reason = effectiveReason,
                                onError = { msg -> Toast.makeText(context, msg, Toast.LENGTH_LONG).show() },
                                onSuccess = {
                                    Toast.makeText(context, "Reserva cancelada correctamente.", Toast.LENGTH_LONG).show()
                                    nav.selectTab(MainTab.MIS_VIAJES)
                                }
                            )
                        } else {
                            state.cancelScheduledTrip(targetTripId, effectiveReason)
                            Toast.makeText(context, "Reserva cancelada correctamente.", Toast.LENGTH_LONG).show()
                            nav.selectTab(MainTab.MIS_VIAJES)
                        }
                    }
                }) { Text("Sí, cancelar", color = DangerRed) }
            },
            dismissButton = { TextButton(onClick = { showConfirm = false }) { Text("Volver") } }
        )
    }

    Scaffold(
        topBar = {
            AppTopBar(
                title = if (isDriver) "Cancelar Viaje" else "Cancelar Reserva",
                onBack = { nav.back() },
                onHelp = { nav.navigate(Route.HelpCenter) },
                avatarInitials = state.currentUser.initials
            )
        },
        containerColor = CanvasBackground
    ) { padding ->
        ScreenList(padding, modifier = Modifier.imePadding()) {
            item {
                AppCard(container = DangerContainer, corner = 22) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        Row(verticalAlignment = Alignment.Top, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                            IconBubble(Icons.Rounded.Warning, size = 38, container = DangerRed.copy(alpha = 0.14f), tint = DangerRed)
                            Column {
                                Text("¿Seguro que deseas cancelar este viaje?", style = MaterialTheme.typography.titleMedium, color = DangerRed)
                                Spacer(Modifier.height(4.dp))
                                Text(
                                    if (isDriver) {
                                        "Si tienes una emergencia o imprevisto, puedes cancelar este viaje aunque aún no tenga reservas o ya tenga pasajeros confirmados."
                                    } else {
                                        "Si cancelas con más de 1 hora de anticipación, liberas tu asiento sin penalizaciones en tu historial. Los conductores y pasajeros dependen de tu compromiso."
                                    },
                                    style = MaterialTheme.typography.bodySmall,
                                    color = DangerRed
                                )
                            }
                        }
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            Icon(Icons.Rounded.VerifiedUser, contentDescription = null, tint = DangerRed, modifier = Modifier.size(16.dp))
                            Text(
                                if (isDriver) "Se avisará de inmediato a los pasajeros afectados" else "0 penalizaciones pendientes en tu perfil",
                                style = MaterialTheme.typography.labelMedium,
                                color = DangerRed
                            )
                        }
                    }
                }
            }

            item {
                AppCard(container = SoftContainer, corner = 24) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Text(if (isDriver) "RESUMEN DEL VIAJE" else "RESUMEN DE LA RESERVA", style = MaterialTheme.typography.labelSmall, color = TextMuted)
                            StatusPill(if (isDriver) (trip?.seatInfo ?: "Viaje activo") else "Sin cargo en app", container = PrimaryContainer, content = PrimaryBlueDark)
                        }
                        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                            AvatarBadge(holderName.split(' ').filter { it.isNotBlank() }.take(2).joinToString("") { it.take(1) }.ifBlank { "OR" }, size = 40, verified = true)
                            Column(Modifier.weight(1f).padding(horizontal = 10.dp)) {
                                Text(holderName, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                    Icon(Icons.Rounded.Schedule, contentDescription = null, tint = TextMuted, modifier = Modifier.size(14.dp))
                                    Text("$dateLabel · $timeLabel", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                }
                            }
                            if (price > 0) {
                                Text("S/ $price.00 PEN", style = MaterialTheme.typography.titleMedium, color = PrimaryBlue)
                            }
                        }
                        Surface(color = CardSurface, shape = RoundedCornerShape(16.dp), modifier = Modifier.fillMaxWidth()) {
                            Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    Box(Modifier.size(8.dp).clip(CircleShape).background(PrimaryBlue))
                                    Text(originText, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                }
                                Box(Modifier.padding(start = 3.dp).width(2.dp).height(14.dp).background(OutlineSoft))
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    Box(Modifier.size(8.dp).clip(CircleShape).background(DangerRed))
                                    Text(destText, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                }
                            }
                        }
                    }
                }
            }

            item {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                    Text("Motivo de cancelación", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                    Text("Requerido", style = MaterialTheme.typography.bodySmall, color = TextMuted)
                }
                Spacer(Modifier.height(8.dp))
                AppCard(corner = 20) {
                    Column(Modifier.padding(vertical = 6.dp)) {
                        cancelReasons.forEachIndexed { idx, reason ->
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable { reasonIndex = idx }
                                    .padding(horizontal = 16.dp, vertical = 10.dp),
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Text(reason, style = MaterialTheme.typography.bodyMedium, color = TextPrimary, modifier = Modifier.weight(1f))
                                RadioButton(
                                    selected = reasonIndex == idx,
                                    onClick = { reasonIndex = idx },
                                    colors = RadioButtonDefaults.colors(selectedColor = PrimaryBlue, unselectedColor = TextMuted)
                                )
                            }
                        }
                    }
                }
            }

            item {
                AppTextField(
                    value = comments,
                    onValueChange = { comments = it },
                    label = if (commentRequired) "Describe el motivo (requerido)" else "Comentarios adicionales (opcional)",
                    placeholder = "Cuéntanos más detalles para mejorar el servicio...",
                    singleLine = false,
                    minLines = 3
                )
            }

            item {
                AppCard(container = SoftContainer, corner = 20) {
                    Row(Modifier.padding(14.dp), verticalAlignment = Alignment.Top, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        IconBubble(Icons.Rounded.Payments, size = 38, container = PrimaryContainer, tint = PrimaryBlue)
                        Column {
                            Text("Pago directo y cancelación", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                            Text(
                                if (isDriver) {
                                    "Los pasajeros con reserva confirmada recibirán una notificación automática si cancelas este viaje."
                                } else {
                                    "Los viajes se pagan directamente al conductor (S/ $price.00 PEN acordados). Cancelar no implica cobros ni retenciones digitales al pasajero."
                                },
                                style = MaterialTheme.typography.bodySmall,
                                color = TextSecondary
                            )
                        }
                    }
                }
            }

            item {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    DangerPillButton(
                        text = if (isDriver) "Confirmar cancelación del viaje" else "Confirmar cancelación",
                        icon = Icons.Rounded.Cancel,
                        enabled = canConfirm,
                        onClick = { showConfirm = true }
                    )
                    TonalPillButton(
                        text = if (isDriver) "Mantener mi viaje" else "Mantener mi reserva",
                        onClick = { nav.back() }
                    )
                }
            }
        }
    }
}
