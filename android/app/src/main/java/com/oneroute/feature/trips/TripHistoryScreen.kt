package com.oneroute.feature.trips

import android.widget.Toast
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ReceiptLong
import androidx.compose.material.icons.automirrored.rounded.TrendingUp
import androidx.compose.material.icons.rounded.AccountBalanceWallet
import androidx.compose.material.icons.rounded.Cancel
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.DirectionsCar
import androidx.compose.material.icons.rounded.Eco
import androidx.compose.material.icons.rounded.History
import androidx.compose.material.icons.rounded.Info
import androidx.compose.material.icons.rounded.Park
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Route
import androidx.compose.material.icons.rounded.Star
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.AvatarBadge
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.RatingLabel
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.SelectChip
import com.oneroute.core.components.StatusPill
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.Route
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.DangerContainer
import com.oneroute.core.theme.DangerRed
import com.oneroute.core.theme.EcoTeal
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.PrimaryBlueDark
import com.oneroute.core.theme.PrimaryContainer
import com.oneroute.core.theme.SoftContainer
import com.oneroute.core.theme.StarYellow
import com.oneroute.core.theme.TextMuted
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary
import com.oneroute.core.theme.WarningContainer
import com.oneroute.data.model.HistoryStatus
import com.oneroute.data.model.HistoryTrip
import com.oneroute.data.remote.bookings.LocalBookingsController
import kotlin.math.roundToInt

@Composable
fun TripHistoryScreen(state: AppState, nav: AppNavigator) {
    val context = LocalContext.current
    val bookingsController = LocalBookingsController.current
    val isDriver = state.driverModeEnabled

    LaunchedEffect(bookingsController, state.isAuthenticated) {
        if (state.isAuthenticated) {
            bookingsController?.syncMyBookings()
        }
    }

    val filters = remember(isDriver) {
        if (isDriver) {
            listOf("Como Conductor", "Cancelados")
        } else {
            listOf("Todos", "Completados", "Cancelados")
        }
    }
    var selectedFilter by rememberSaveable(isDriver) { mutableIntStateOf(0) }
    var cancelNoteDialogText by remember { mutableStateOf<String?>(null) }

    val filtered = remember(state.historyTrips, isDriver, selectedFilter) {
        state.historyTrips.filter { trip ->
            if (isDriver) {
                when (selectedFilter) {
                    0 -> trip.status == HistoryStatus.AS_DRIVER
                    else -> trip.status == HistoryStatus.CANCELLED
                }
            } else {
                trip.status != HistoryStatus.AS_DRIVER && when (selectedFilter) {
                    1 -> trip.status == HistoryStatus.COMPLETED
                    2 -> trip.status == HistoryStatus.CANCELLED
                    else -> true
                }
            }
        }
    }
    val grouped = remember(filtered) { filtered.groupBy { it.month } }

    val completedTrips = remember(state.historyTrips, isDriver) {
        state.historyTrips.filter {
            if (isDriver) it.status == HistoryStatus.AS_DRIVER else it.status == HistoryStatus.COMPLETED
        }
    }
    val totalTripsCount = completedTrips.size
    val totalAmountPen = completedTrips.sumOf { it.amount }
    val estimatedCo2Kg = totalTripsCount * 1.8
    val treesEquiv = if (totalTripsCount > 0) (estimatedCo2Kg / 8.0).roundToInt().coerceAtLeast(1) else 0
    val latestMonthTitle = state.historyTrips.firstOrNull()?.month?.takeIf { it.isNotBlank() }?.let { "Resumen • $it" }
        ?: "Resumen de Viajes"

    cancelNoteDialogText?.let { note ->
        AlertDialog(
            onDismissRequest = { cancelNoteDialogText = null },
            title = { Text("Detalle de cancelación") },
            text = { Text(note) },
            confirmButton = { TextButton(onClick = { cancelNoteDialogText = null }) { Text("Entendido") } }
        )
    }

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Historial de Viajes",
                onBack = { nav.back() },
                onHelp = { nav.navigate(Route.HelpCenter) },
                avatarInitials = state.currentUser.initials,
                onAvatarClick = { nav.selectTab(MainTab.PERFIL) }
            )
        },
        containerColor = CanvasBackground
    ) { padding ->
        ScreenList(padding) {
            item {
                LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    itemsIndexed(filters, key = { _, label -> label }) { idx, label ->
                        SelectChip(label, selectedFilter == idx, { selectedFilter = idx })
                    }
                }
            }

            item {
                AppCard(corner = 24) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                IconBubble(Icons.AutoMirrored.Rounded.TrendingUp, size = 32, container = SoftContainer, tint = PrimaryBlue)
                                Text(latestMonthTitle, style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                            }
                            StatusPill(
                                if (totalTripsCount >= 5) "Nivel Eco Pro" else "Comunidad Activa",
                                container = PrimaryContainer,
                                content = PrimaryBlueDark
                            )
                        }
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            KpiBox(
                                Icons.Rounded.AccountBalanceWallet,
                                "S/ $totalAmountPen",
                                if (isDriver) "PEN generados" else "PEN en viajes",
                                Modifier.weight(1f)
                            )
                            KpiBox(Icons.Rounded.Route, "$totalTripsCount", "Viajes hechos", Modifier.weight(1f))
                            KpiBox(Icons.Rounded.Eco, "%.1f".format(estimatedCo2Kg), "kg CO2 menos", Modifier.weight(1f), eco = true)
                        }
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Text(
                                if (totalTripsCount > 0) "Equivale a plantar $treesEquiv arbol(es) urbano(s)"
                                else "Completa viajes compartidos para calcular tu impacto ambiental",
                                style = MaterialTheme.typography.bodySmall,
                                color = PrimaryBlue
                            )
                            Icon(Icons.Rounded.Park, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(16.dp))
                        }
                    }
                }
            }

            if (grouped.isEmpty()) {
                item {
                    AppCard(container = SoftContainer) {
                        Column(Modifier.fillMaxWidth().padding(24.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            IconBubble(Icons.Rounded.History, size = 44, container = PrimaryContainer, tint = PrimaryBlueDark)
                            Text("Sin viajes en esta categoria", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                        }
                    }
                }
            } else {
                grouped.forEach { (month, list) ->
                    item(key = "hdr-$month") {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Text(month, style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                            Text("${list.size} viajes", style = MaterialTheme.typography.bodySmall, color = TextMuted)
                        }
                    }
                    items(list, key = { it.id }) { trip ->
                        HistoryTripCard(
                            trip = trip,
                            onReceipt = { nav.navigate(Route.TripSummary(trip.reservationId.ifBlank { trip.id })) },
                            onRebook = { nav.selectTab(MainTab.BUSCAR) },
                            onRate = { nav.navigate(Route.RateUser(trip.reservationId.ifBlank { trip.id }, trip.counterpart, trip.counterpartInfo)) },
                            onCancelDetail = { cancelNoteDialogText = trip.refundNote },
                            onRepublish = { nav.navigate(Route.CreateTrip) }
                        )
                    }
                }
            }

            item {
                AppCard(container = SoftContainer, corner = 22) {
                    Column(Modifier.fillMaxWidth().padding(18.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        IconBubble(Icons.Rounded.History, size = 40, container = PrimaryContainer, tint = PrimaryBlueDark)
                        Text("Fin del historial", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                        Text(
                            "Todos tus viajes registrados y comprobantes electronicos en soles (PEN) se muestran en esta seccion.",
                            style = MaterialTheme.typography.bodySmall,
                            color = TextSecondary
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun KpiBox(
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    value: String,
    label: String,
    modifier: Modifier = Modifier,
    eco: Boolean = false
) {
    Surface(color = SoftContainer, shape = RoundedCornerShape(16.dp), modifier = modifier) {
        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Icon(icon, contentDescription = null, tint = if (eco) EcoTeal else PrimaryBlue, modifier = Modifier.size(18.dp))
            Text(value, style = MaterialTheme.typography.titleLarge, color = TextPrimary)
            Text(label, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
        }
    }
}

@Composable
private fun HistoryTripCard(
    trip: HistoryTrip,
    onReceipt: () -> Unit,
    onRebook: () -> Unit,
    onRate: () -> Unit,
    onCancelDetail: () -> Unit,
    onRepublish: () -> Unit
) {
    val (pillBg, pillFg, pillIcon) = when (trip.status) {
        HistoryStatus.COMPLETED -> Triple(PrimaryContainer, PrimaryBlueDark, Icons.Rounded.CheckCircle)
        HistoryStatus.CANCELLED -> Triple(DangerContainer, DangerRed, Icons.Rounded.Cancel)
        HistoryStatus.AS_DRIVER -> Triple(SoftContainer, PrimaryBlueDark, Icons.Rounded.DirectionsCar)
    }

    AppCard(corner = 22) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                StatusPill("${trip.statusLabel} • ${trip.dateLabel}", container = pillBg, content = pillFg, icon = pillIcon)
                Text(
                    text = when (trip.status) {
                        HistoryStatus.AS_DRIVER -> "+S/ ${trip.amount}.00 PEN"
                        else -> "S/ ${trip.amount}.00 PEN"
                    },
                    style = MaterialTheme.typography.titleMedium.copy(
                        textDecoration = if (trip.status == HistoryStatus.CANCELLED) TextDecoration.LineThrough else TextDecoration.None
                    ),
                    color = when (trip.status) {
                        HistoryStatus.AS_DRIVER -> PrimaryBlue
                        HistoryStatus.CANCELLED -> TextMuted
                        HistoryStatus.COMPLETED -> TextPrimary
                    }
                )
            }

            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Row(verticalAlignment = Alignment.Top, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Box(Modifier.padding(top = 5.dp).size(8.dp).clip(CircleShape).background(if (trip.status == HistoryStatus.CANCELLED) TextMuted else PrimaryBlue))
                    Column {
                        Text(trip.origin, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                        Text(trip.originDetail, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                    }
                }
                Row(verticalAlignment = Alignment.Top, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Box(Modifier.padding(top = 5.dp).size(8.dp).clip(CircleShape).background(TextMuted))
                    Column {
                        Text(trip.destination, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                        Text(trip.destinationDetail, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                    }
                }
            }

            if (trip.status == HistoryStatus.CANCELLED && trip.refundNote != null) {
                Surface(color = SoftContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                    Row(Modifier.padding(10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Icon(Icons.Rounded.Info, contentDescription = null, tint = TextSecondary, modifier = Modifier.size(18.dp))
                        Text(trip.refundNote, style = MaterialTheme.typography.bodySmall, color = TextSecondary, modifier = Modifier.weight(1f))
                        OutlinedButton(onClick = onCancelDetail, shape = CircleShape) {
                            Text("Detalle", style = MaterialTheme.typography.labelSmall)
                        }
                    }
                }
            } else {
                Surface(color = SoftContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                    Row(Modifier.padding(10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        AvatarBadge(trip.counterpart.take(2).uppercase(), size = 34)
                        Column(Modifier.weight(1f)) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                Text(trip.counterpart, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                trip.counterpartRating?.let { RatingLabel(it) }
                            }
                            Text(trip.counterpartInfo, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                        }
                    }
                }

                if (trip.canRate) {
                    Surface(color = WarningContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                        Row(Modifier.padding(horizontal = 12.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Icon(Icons.Rounded.Star, contentDescription = null, tint = StarYellow, modifier = Modifier.size(18.dp))
                            Text("Calificar a ${trip.counterpart}", style = MaterialTheme.typography.labelMedium, color = TextPrimary, modifier = Modifier.weight(1f))
                            Button(onClick = onRate, shape = CircleShape, colors = ButtonDefaults.buttonColors(containerColor = PrimaryBlue)) {
                                Text("Calificar", style = MaterialTheme.typography.labelMedium)
                            }
                        }
                    }
                }

                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedButton(onClick = onReceipt, shape = CircleShape, modifier = Modifier.weight(1f)) {
                        Icon(Icons.AutoMirrored.Rounded.ReceiptLong, contentDescription = null, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(4.dp))
                        Text(if (trip.status == HistoryStatus.AS_DRIVER) "Resumen" else "Ver detalle", style = MaterialTheme.typography.labelMedium)
                    }
                    Button(
                        onClick = if (trip.status == HistoryStatus.AS_DRIVER) onRepublish else onRebook,
                        shape = CircleShape,
                        colors = ButtonDefaults.buttonColors(
                            containerColor = if (trip.status == HistoryStatus.AS_DRIVER) PrimaryBlue else PrimaryContainer,
                            contentColor = if (trip.status == HistoryStatus.AS_DRIVER) Color.White else PrimaryBlueDark
                        ),
                        modifier = Modifier.weight(1f)
                    ) {
                        Icon(Icons.Rounded.Refresh, contentDescription = null, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(4.dp))
                        Text(if (trip.status == HistoryStatus.AS_DRIVER) "Publicar igual" else "Volver a reservar", style = MaterialTheme.typography.labelMedium)
                    }
                }
            }
        }
    }
}
