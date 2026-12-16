package com.oneroute.feature.trips

import android.content.ClipData
import android.widget.Toast
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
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
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.LinkOff
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.Share
import androidx.compose.material.icons.rounded.Timer
import androidx.compose.material.icons.rounded.Warning
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableIntState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.ClipEntry
import androidx.compose.ui.platform.LocalClipboard
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppTextField
import com.oneroute.core.components.CounterStepper
import com.oneroute.core.components.DangerPillButton
import com.oneroute.core.components.PrimaryPillButton
import com.oneroute.core.components.SelectChip
import com.oneroute.core.components.StatusPill
import com.oneroute.core.components.TonalPillButton
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.maps.PointField
import com.oneroute.core.navigation.AppState
import com.oneroute.core.theme.DangerContainer
import com.oneroute.core.theme.DangerRed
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
import com.oneroute.data.model.RouteStop
import com.oneroute.data.model.ScheduledTrip
import com.oneroute.data.remote.routes.LocalRoutesController
import com.oneroute.data.remote.bookings.LocalBookingsController
import com.oneroute.data.remote.tracking.DeviceLocationHelper
import com.oneroute.data.remote.tracking.LocalTrackingController
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.util.Locale

@Composable
fun IncomingRequestsDialog(
    requests: List<RideRequest>,
    state: AppState,
    onDismiss: () -> Unit
) {
    val context = LocalContext.current
    var rejectTargetId by remember { mutableStateOf<String?>(null) }
    var rejectReason by remember { mutableStateOf("Desvío fuera de ruta operativa") }
    val routes = LocalRoutesController.current
    // Parte del tiempo real que informa el servidor (segundos_restantes); los datos
    // de prueba traen 60 por defecto, asi que sin backend el comportamiento no cambia.
    val serverSeconds = requests.minOfOrNull { it.remainingSeconds } ?: 60
    var isExpired by remember(requests.size) { mutableStateOf(requests.isNotEmpty() && serverSeconds <= 0) }

    if (rejectTargetId != null) {
        AlertDialog(
            onDismissRequest = { rejectTargetId = null },
            title = { Text("Motivo de rechazo") },
            text = {
                AppTextField(
                    value = rejectReason,
                    onValueChange = { rejectReason = it },
                    label = "Explica brevemente al pasajero",
                    singleLine = false,
                    minLines = 2
                )
            },
            confirmButton = {
                TextButton(onClick = {
                    val target = rejectTargetId!!
                    rejectTargetId = null
                    if (state.isAuthenticated && routes != null) {
                        routes.rejectIncoming(target, rejectReason) { _, message ->
                            Toast.makeText(context, message, Toast.LENGTH_SHORT).show()
                        }
                    } else {
                        state.rejectRideRequest(target, rejectReason)
                        Toast.makeText(context, "Solicitud rechazada", Toast.LENGTH_SHORT).show()
                    }
                }) { Text("Confirmar rechazo", color = DangerRed) }
            },
            dismissButton = { TextButton(onClick = { rejectTargetId = null }) { Text("Volver") } }
        )
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                Text("Solicitudes Entrantes", style = MaterialTheme.typography.titleLarge)
                if (requests.isNotEmpty()) {
                    IncomingRequestsCountdownPill(
                        requestCount = requests.size,
                        initialSeconds = serverSeconds,
                        onExpired = { isExpired = true }
                    )
                }
            }
        },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                if (requests.isEmpty()) {
                    Text("No tienes solicitudes pendientes por responder en este momento.", style = MaterialTheme.typography.bodyMedium, color = TextSecondary)
                } else {
                    if (isExpired) {
                        StatusPill("Tiempo límite alcanzado: se marcarán como expiradas", container = DangerContainer, content = DangerRed)
                    }
                    requests.forEach { req ->
                        Surface(color = SoftContainer, shape = RoundedCornerShape(16.dp), modifier = Modifier.fillMaxWidth()) {
                            Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                                    Text(req.passengerName, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                    // Con backend el precio del tramo se calcula al aceptar.
                                    Text(
                                        if (req.estimatedPrice > 0) "S/ ${req.estimatedPrice}.00 PEN" else "Precio al aceptar",
                                        style = MaterialTheme.typography.titleSmall,
                                        color = PrimaryBlue
                                    )
                                }
                                Text(req.tripTitle, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                Text("Recogida: ${req.pickupPoint} → ${req.destinationPoint}", style = MaterialTheme.typography.bodySmall, color = TextMuted)
                                Text("${req.seatsRequested} asiento(s) • ${req.paymentMethod}", style = MaterialTheme.typography.labelMedium, color = PrimaryBlueDark)
                                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    TonalPillButton(
                                        text = "Rechazar",
                                        modifier = Modifier.weight(1f),
                                        onClick = { rejectTargetId = req.id }
                                    )
                                    PrimaryPillButton(
                                        text = "Aceptar",
                                        enabled = !isExpired,
                                        modifier = Modifier.weight(1f),
                                        onClick = {
                                            if (state.isAuthenticated && routes != null) {
                                                routes.acceptIncoming(req.id) { _, message ->
                                                    Toast.makeText(context, message, Toast.LENGTH_SHORT).show()
                                                }
                                            } else {
                                                state.acceptRideRequest(req.id)
                                                Toast.makeText(context, "Aceptada: el pasajero tiene 60 s para confirmar", Toast.LENGTH_SHORT).show()
                                            }
                                        }
                                    )
                                }
                            }
                        }
                    }
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text("Cerrar") } }
    )
}

@Composable
fun PassengerHoldConfirmationDialog(
    request: RideRequest,
    state: AppState,
    onDismiss: () -> Unit,
    onConfirmed: (ScheduledTrip) -> Unit
) {
    val context = LocalContext.current
    val bookingsController = LocalBookingsController.current
    val secondsState = remember(request.id) { mutableIntStateOf(request.remainingSeconds.coerceIn(1, 60)) }
    var isExpired by remember(request.id) { mutableStateOf(false) }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                Text("Confirma tu reserva", style = MaterialTheme.typography.titleLarge)
                HoldCountdownPill(
                    requestId = request.id,
                    secondsState = secondsState,
                    onExpired = {
                        isExpired = true
                        state.expireRideRequest(request.id)
                    }
                )
            }
        },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                HoldCountdownProgressBar(secondsProvider = { secondsState.intValue })
                Text(
                    if (request.autoAccepted) "Aceptación automática activada. Confirma antes de que expire la retención."
                    else "${request.driverName} aceptó tu solicitud y reservó temporalmente tu asiento.",
                    style = MaterialTheme.typography.bodySmall,
                    color = TextSecondary
                )
                Surface(color = SoftContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(request.tripTitle, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                        Text("Recogida: ${request.pickupPoint}", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                        Text("Destino: ${request.destinationPoint}", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                        Text("${request.seatsRequested} asiento(s) • Total: S/ ${request.estimatedPrice}.00 PEN (${request.paymentMethod})", style = MaterialTheme.typography.labelMedium, color = PrimaryBlue)
                    }
                }
                if (isExpired) {
                    StatusPill("La retención de 60 s expiró (Intento consumido)", container = DangerContainer, content = DangerRed)
                }
            }
        },
        confirmButton = {
            PrimaryPillButton(
                text = if (state.bookingsBusy) "Confirmando..." else "Confirmar reserva ahora",
                icon = Icons.Rounded.CheckCircle,
                enabled = !isExpired && !state.bookingsBusy,
                onClick = {
                    if (bookingsController != null && state.isAuthenticated) {
                        bookingsController.confirmHold(
                            reservationId = request.id,
                            onSuccess = { confirmed ->
                                Toast.makeText(context, "Reserva ${confirmed.codigo} confirmada.", Toast.LENGTH_LONG).show()
                                val match = state.scheduledTrip(confirmed.viajeId)
                                    ?: state.scheduledTrip(confirmed.reservaId)
                                    ?: ScheduledTrip(
                                        id = confirmed.viajeId.ifBlank { confirmed.reservaId },
                                        role = com.oneroute.data.model.TripRole.PASSENGER,
                                        dateTag = "Hoy",
                                        seatInfo = "${confirmed.asientosReservados} asiento(s)",
                                        status = "Confirmada",
                                        departure = "08:00",
                                        arrival = "08:30",
                                        origin = request.pickupPoint,
                                        originDetail = request.pickupPoint,
                                        destination = request.destinationPoint,
                                        destinationDetail = request.destinationPoint,
                                        durationMin = 30,
                                        price = confirmed.precioTotal.toInt(),
                                        boardingCode = confirmed.codigo,
                                        reservationId = confirmed.reservaId,
                                        seatsCount = confirmed.asientosReservados
                                    )
                                onConfirmed(match)
                            },
                            onError = { msg ->
                                Toast.makeText(context, msg, Toast.LENGTH_LONG).show()
                            }
                        )
                    } else {
                        val booked = state.confirmHeldRequest(request.id)
                        if (booked != null) {
                            Toast.makeText(context, "¡Reserva confirmada! Otras solicitudes activas fueron canceladas.", Toast.LENGTH_LONG).show()
                            onConfirmed(booked)
                        } else {
                            Toast.makeText(context, "No se pudo confirmar la reserva", Toast.LENGTH_SHORT).show()
                        }
                    }
                }
            )
        },
        dismissButton = {
            TextButton(onClick = {
                if (bookingsController != null && state.isAuthenticated) {
                    bookingsController.cancelRequest(request.id) { _, msg ->
                        Toast.makeText(context, msg, Toast.LENGTH_SHORT).show()
                        onDismiss()
                    }
                } else {
                    state.cancelPendingRequestByPassenger(request.id)
                    onDismiss()
                }
            }) { Text("Cancelar retención", color = DangerRed) }
        }
    )
}

@Composable
fun ModifyReservationDialog(
    trip: ScheduledTrip,
    state: AppState,
    initialTab: Int = 0,
    onDismiss: () -> Unit
) {
    val context = LocalContext.current
    val bookingsController = LocalBookingsController.current
    var mode by remember { mutableIntStateOf(initialTab) }
    var road by remember(trip.id) { mutableStateOf<List<MapLatLng>>(emptyList()) }
    LaunchedEffect(trip.id, bookingsController, state.isAuthenticated) {
        if (state.isAuthenticated && bookingsController != null) {
            bookingsController.watchRoad(trip.id) { road = it }
        }
    }
    val defaultPickupLat = trip.pickupLat ?: road.firstOrNull()?.lat ?: -12.0464
    val defaultPickupLng = trip.pickupLng ?: road.firstOrNull()?.lng ?: -77.0428
    val defaultDropoffLat = trip.dropoffLat ?: road.lastOrNull()?.lat ?: -12.0931
    val defaultDropoffLng = trip.dropoffLng ?: road.lastOrNull()?.lng ?: -77.0465
    var newPickupStop by remember(trip.id) {
        mutableStateOf(
            RouteStop(
                trip.originDetail.ifBlank { trip.origin },
                MapLatLng(defaultPickupLat, defaultPickupLng)
            )
        )
    }
    var newDestStop by remember(trip.id) {
        mutableStateOf(
            RouteStop(
                trip.destinationDetail.ifBlank { trip.destination },
                MapLatLng(defaultDropoffLat, defaultDropoffLng)
            )
        )
    }
    var priceDelta by remember { mutableIntStateOf(-4) }
    var newSeats by remember(trip.id) { mutableIntStateOf(trip.seatsCount) }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Modificar Reserva") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    SelectChip("Recogida", mode == 0, { mode = 0 })
                    SelectChip("Destino", mode == 1, { mode = 1 })
                    SelectChip("Asientos", mode == 2, { mode = 2 })
                }

                when (mode) {
                    0 -> {
                        if (trip.pickupChangesUsed >= 1) {
                            StatusPill("Ya utilizaste el único cambio de recogida permitido", container = DangerContainer, content = DangerRed)
                        } else {
                            Text("Solo se permite 1 cambio de punto de recogida dentro del desvío permitido.", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                            PointField(
                                label = "Nuevo punto de recogida",
                                stop = newPickupStop,
                                road = road,
                                onPick = { newPickupStop = it }
                            )
                        }
                    }
                    1 -> {
                        if (trip.destinationChangesUsed >= 1) {
                            StatusPill("Ya utilizaste el único cambio de destino permitido", container = DangerContainer, content = DangerRed)
                        } else {
                            Text("Solo se permite 1 cambio de destino sobre la ruta operativa. La tarifa se recalcula para pago directo con el conductor.", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                            PointField(
                                label = "Nuevo destino en ruta",
                                stop = newDestStop,
                                road = road,
                                onPick = { newDestStop = it }
                            )
                            if (!state.isAuthenticated) {
                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    SelectChip("-S/ 4 (Más cerca)", priceDelta == -4, { priceDelta = -4 })
                                    SelectChip("+S/ 6 (Más lejos)", priceDelta == 6, { priceDelta = 6 })
                                }
                            }
                        }
                    }
                    else -> {
                        Text("Asientos actuales: ${trip.seatsCount}. Si reduces asientos tras confirmar, requiere aprobación del conductor y la tarifa se recalcula para pago directo.", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Text("Nueva cantidad:", style = MaterialTheme.typography.titleSmall)
                            CounterStepper(value = newSeats, onChange = { newSeats = it }, range = 1..4)
                        }
                    }
                }
            }
        },
        confirmButton = {
            val limitReached = (mode == 0 && trip.pickupChangesUsed >= 1) ||
                (mode == 1 && trip.destinationChangesUsed >= 1)
            TextButton(
                enabled = !state.bookingsBusy && !limitReached,
                onClick = {
                    if (bookingsController != null && state.isAuthenticated) {
                        val onRes: (Boolean, String) -> Unit = { ok, msg ->
                            Toast.makeText(context, msg, Toast.LENGTH_SHORT).show()
                            if (ok) onDismiss()
                        }
                        val targetReservationId = trip.reservationId.ifBlank { trip.id }
                        when (mode) {
                            0 -> bookingsController.modifyPickup(
                                targetReservationId,
                                newPickupStop.name,
                                "Cambio de recogida",
                                onRes,
                                point = newPickupStop.point
                            )
                            1 -> bookingsController.modifyDestination(
                                targetReservationId,
                                newDestStop.name,
                                "Cambio de destino",
                                onRes,
                                point = newDestStop.point
                            )
                            else -> bookingsController.modifySeats(targetReservationId, newSeats, "Cambio de asientos", onRes)
                        }
                    } else {
                        val ok = when (mode) {
                            0 -> state.modifyTripPickup(trip.id, newPickupStop.name)
                            1 -> state.modifyTripDestination(trip.id, newDestStop.name, priceDelta)
                            else -> state.modifyTripSeats(trip.id, newSeats, false)
                        }
                        Toast.makeText(context, if (ok) "Modificación aplicada" else "No se pudo aplicar la modificación", Toast.LENGTH_SHORT).show()
                        if (ok) onDismiss()
                    }
                }
            ) { Text("Aplicar cambio") }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cerrar") } }
    )
}

@Composable
fun EarlyFinishDialog(
    trip: ScheduledTrip,
    state: AppState,
    onDismiss: () -> Unit,
    onFinished: () -> Unit
) {
    val context = LocalContext.current
    val trackingController = LocalTrackingController.current
    val bookingsController = LocalBookingsController.current
    var road by remember(trip.id) { mutableStateOf<List<MapLatLng>>(emptyList()) }
    LaunchedEffect(trip.id, bookingsController, state.isAuthenticated) {
        if (state.isAuthenticated && bookingsController != null) {
            bookingsController.watchRoad(trip.id) { road = it }
        }
    }
    val gps = state.gpsSnapshot(trip.id)
    val initialPoint = gps?.let { MapLatLng(it.lat, it.lng) }
        ?: if (trip.dropoffLat != null && trip.dropoffLng != null) MapLatLng(trip.dropoffLat, trip.dropoffLng)
        else if (trip.pickupLat != null && trip.pickupLng != null) MapLatLng(trip.pickupLat, trip.pickupLng)
        else road.lastOrNull()
        ?: MapLatLng(-12.0931, -77.0465)
    var dropoffStop by remember(trip.id) { mutableStateOf(RouteStop("", initialPoint)) }
    var pickedByUser by remember(trip.id) { mutableStateOf(false) }
    LaunchedEffect(trip.id) {
        if (!pickedByUser && DeviceLocationHelper.hasLocationPermission(context)) {
            val loc = DeviceLocationHelper.getLastLocation(context)
            if (loc != null && !pickedByUser) {
                dropoffStop = RouteStop(
                    String.format(Locale.US, "Ubicacion GPS (%.5f, %.5f)", loc.first, loc.second),
                    MapLatLng(loc.first, loc.second)
                )
            }
        }
    }
    val recalculated = (trip.price * 0.7).toInt().coerceAtLeast(5)

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Finalizar Recorrido Anticipado") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text("Se registrará tu descenso real por GPS, se recalculará la tarifa del tramo recorrido y se liberará tu asiento para los siguientes tramos.", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                PointField(
                    label = "Punto de descenso",
                    stop = dropoffStop,
                    road = road,
                    locateOnOpen = true,
                    onPick = {
                        dropoffStop = it
                        pickedByUser = true
                    }
                )
                Surface(color = SoftContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text("Tarifa original: S/ ${trip.price}.00 PEN", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                        Text("Tarifa recalculada: S/ $recalculated.00 PEN", style = MaterialTheme.typography.titleSmall, color = PrimaryBlue)
                        Text("Monto actualizado para pago directo entre pasajero y conductor.", style = MaterialTheme.typography.labelMedium, color = SuccessGreen)
                    }
                }
            }
        },
        confirmButton = {
            PrimaryPillButton(
                text = "Confirmar descenso",
                icon = Icons.Rounded.CheckCircle,
                onClick = {
                    val label = dropoffStop.name.ifBlank {
                        String.format(Locale.US, "%.5f, %.5f", dropoffStop.point.lat, dropoffStop.point.lng)
                    }
                    if (state.isAuthenticated && trackingController != null) {
                        val reservationId = trip.reservationId.ifBlank { trip.id }
                        trackingController.earlyFinish(
                            reservationId = reservationId,
                            lat = dropoffStop.point.lat,
                            lng = dropoffStop.point.lng,
                            description = label,
                            onError = { msg -> Toast.makeText(context, msg, Toast.LENGTH_LONG).show() },
                            onSuccess = {
                                Toast.makeText(context, "Recorrido finalizado anticipadamente", Toast.LENGTH_LONG).show()
                                onFinished()
                            }
                        )
                    } else {
                        state.finishTripEarly(trip.id, label, recalculated)
                        Toast.makeText(context, "Recorrido finalizado anticipadamente", Toast.LENGTH_LONG).show()
                        onFinished()
                    }
                }
            )
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancelar") } }
    )
}

@Composable
fun NoShowWaitDialog(
    trip: ScheduledTrip,
    state: AppState,
    onDismiss: () -> Unit,
    onDeclared: () -> Unit
) {
    val context = LocalContext.current
    val trackingController = LocalTrackingController.current
    val totalSecondsState = remember(trip.id) { mutableIntStateOf(5 * 60 + trip.waitExtendedMinutes * 60) }
    var waitExpired by remember(trip.id) { mutableStateOf(false) }
    var observations by remember { mutableStateOf("") }

    val reservationId = trip.reservationId.ifBlank { trip.id }

    LaunchedEffect(trip.id) {
        if (state.isAuthenticated && trackingController != null) {
            trackingController.markArrived(reservationId)
        } else {
            state.markDriverArrived(trip.id)
        }
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                Text("Espera de Abordaje", style = MaterialTheme.typography.titleLarge)
                NoShowWaitCountdownPill(
                    tripId = trip.id,
                    waitExtendedMinutes = trip.waitExtendedMinutes,
                    totalSecondsState = totalSecondsState,
                    onExpiredChange = { waitExpired = it }
                )
            }
        },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text("La espera inicial máxima es de 5 minutos desde la llegada al punto de encuentro. Si el pasajero se comunica, puedes ampliar la espera.", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    TonalPillButton(
                        text = "+3 min espera",
                        modifier = Modifier.weight(1f),
                        onClick = {
                            if (state.isAuthenticated && trackingController != null) {
                                trackingController.extendWait(reservationId, 3)
                            } else {
                                state.extendNoShowWait(trip.id, 3)
                            }
                            totalSecondsState.intValue += 180
                            waitExpired = false
                        }
                    )
                    TextButton(onClick = {
                        totalSecondsState.intValue = 0
                        waitExpired = true
                    }) {
                        Text("Simular vencimiento")
                    }
                }
                AppTextField(value = observations, onValueChange = { observations = it }, label = "Observaciones (opcional)")
                if (waitExpired) {
                    StatusPill("Espera vencida: ya puedes declarar No-Show y liberar el asiento", container = WarningContainer, content = WarningAmber, icon = Icons.Rounded.Warning)
                }
            }
        },
        confirmButton = {
            DangerPillButton(
                text = "Declarar No-Show",
                enabled = waitExpired,
                onClick = {
                    if (state.isAuthenticated && trackingController != null) {
                        trackingController.declareNoShow(
                            reservationId = reservationId,
                            observations = observations,
                            onError = { msg -> Toast.makeText(context, msg, Toast.LENGTH_LONG).show() },
                            onSuccess = {
                                Toast.makeText(context, "No-show registrado y capacidad liberada", Toast.LENGTH_LONG).show()
                                onDeclared()
                            }
                        )
                    } else {
                        state.declareNoShow(trip.id, observations)
                        Toast.makeText(context, "No-show registrado y capacidad liberada", Toast.LENGTH_LONG).show()
                        onDeclared()
                    }
                }
            )
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cerrar") } }
    )
}

@Composable
fun TrackingLinkDialog(
    trip: ScheduledTrip,
    state: AppState,
    onDismiss: () -> Unit
) {
    val context = LocalContext.current
    val clipboard = LocalClipboard.current
    val scope = rememberCoroutineScope()
    val trackingController = LocalTrackingController.current
    var shareUrl by remember(trip.id, trip.trackingShareUrl) {
        mutableStateOf(trip.trackingShareUrl ?: state.generateTrackingLink(trip.id))
    }

    LaunchedEffect(trip.id, state.isAuthenticated, trackingController) {
        if (trackingController != null && state.isAuthenticated) {
            // La URL local ya mostrada se sustituye por la del backend cuando llega.
            trackingController.createTrackingLink(
                tripId = trip.id,
                onError = { msg -> Toast.makeText(context, msg, Toast.LENGTH_LONG).show() }
            )
        }
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Enlace de Seguimiento Privado") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text("Comparte este enlace temporal con familiares o contactos. No requiere cuenta y expira automáticamente al finalizar el viaje.", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                Surface(color = SoftContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                    Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Icon(Icons.Rounded.Share, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(18.dp))
                        Text(shareUrl, style = MaterialTheme.typography.labelMedium, color = PrimaryBlueDark, modifier = Modifier.weight(1f))
                    }
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    PrimaryPillButton(
                        text = "Copiar enlace",
                        icon = Icons.Rounded.ContentCopy,
                        modifier = Modifier.weight(1f),
                        onClick = {
                            scope.launch {
                                clipboard.setClipEntry(ClipEntry(ClipData.newPlainText("tracking_link", shareUrl)))
                            }
                            Toast.makeText(context, "Enlace copiado", Toast.LENGTH_SHORT).show()
                        }
                    )
                    TonalPillButton(
                        text = "Revocar",
                        icon = Icons.Rounded.LinkOff,
                        modifier = Modifier.weight(0.8f),
                        onClick = {
                            val linkId = if (state.isAuthenticated) trackingController?.linkIdForTrip(trip.id) else null
                            if (trackingController != null && linkId != null) {
                                trackingController.revokeTrackingLink(
                                    linkId = linkId,
                                    onError = { msg -> Toast.makeText(context, msg, Toast.LENGTH_LONG).show() }
                                )
                            } else {
                                state.revokeTrackingLink(trip.id)
                            }
                            Toast.makeText(context, "Enlace revocado", Toast.LENGTH_SHORT).show()
                            onDismiss()
                        }
                    )
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text("Listo") } }
    )
}

@Composable
private fun IncomingRequestsCountdownPill(
    requestCount: Int,
    initialSeconds: Int,
    onExpired: () -> Unit
) {
    val currentOnExpired by rememberUpdatedState(onExpired)
    var remainingSeconds by remember(requestCount) { mutableIntStateOf(initialSeconds.coerceAtLeast(0)) }

    LaunchedEffect(requestCount) {
        remainingSeconds = initialSeconds.coerceAtLeast(0)
        while (remainingSeconds > 0) {
            delay(1000L)
            remainingSeconds--
        }
        currentOnExpired()
    }

    StatusPill("${remainingSeconds}s", container = WarningContainer, content = WarningAmber, icon = Icons.Rounded.Timer)
}

@Composable
private fun HoldCountdownPill(
    requestId: String,
    secondsState: MutableIntState,
    onExpired: () -> Unit
) {
    val currentOnExpired by rememberUpdatedState(onExpired)

    LaunchedEffect(requestId) {
        while (secondsState.intValue > 0) {
            delay(1000L)
            secondsState.intValue--
        }
        currentOnExpired()
    }

    val secondsLeft = secondsState.intValue
    StatusPill(
        "${secondsLeft}s",
        container = if (secondsLeft <= 15) DangerContainer else PrimaryContainer,
        content = if (secondsLeft <= 15) DangerRed else PrimaryBlueDark,
        icon = Icons.Rounded.Timer
    )
}

@Composable
private fun HoldCountdownProgressBar(secondsProvider: () -> Int) {
    LinearProgressIndicator(
        progress = { secondsProvider() / 60f },
        modifier = Modifier.fillMaxWidth(),
        color = PrimaryBlue
    )
}

@Composable
private fun NoShowWaitCountdownPill(
    tripId: String,
    waitExtendedMinutes: Int,
    totalSecondsState: MutableIntState,
    onExpiredChange: (Boolean) -> Unit
) {
    val currentOnExpiredChange by rememberUpdatedState(onExpiredChange)
    val totalSeconds = totalSecondsState.intValue

    LaunchedEffect(tripId, waitExtendedMinutes, totalSeconds == 0) {
        if (totalSeconds > 0) {
            currentOnExpiredChange(false)
            while (totalSecondsState.intValue > 0) {
                delay(1000L)
                totalSecondsState.intValue--
            }
            currentOnExpiredChange(true)
        } else {
            currentOnExpiredChange(true)
        }
    }

    val mins = totalSeconds / 60
    val secs = totalSeconds % 60
    val formatted = "%02d:%02d".format(mins, secs)

    StatusPill(
        formatted,
        container = if (totalSeconds == 0) DangerContainer else PrimaryContainer,
        content = if (totalSeconds == 0) DangerRed else PrimaryBlueDark,
        icon = Icons.Rounded.Schedule
    )
}
