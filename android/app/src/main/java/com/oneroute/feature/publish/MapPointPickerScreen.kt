package com.oneroute.feature.publish

import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.LocationOn
import androidx.compose.material.icons.rounded.MyLocation
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Shield
import androidx.compose.material.icons.rounded.Traffic
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppTextField
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MapOverlayPill
import com.oneroute.core.components.PrimaryPillButton
import com.oneroute.core.components.SelectChip
import com.oneroute.core.components.StatusPill
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.maps.OneRouteMapView
import com.oneroute.core.maps.PublicMapsClient
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.Route
import com.oneroute.core.theme.CardSurface
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.PrimaryBlueDark
import com.oneroute.core.theme.PrimaryContainer
import com.oneroute.core.theme.SoftContainer
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary
import kotlinx.coroutines.delay
import kotlin.math.abs

private data class SuggestedPickup(val name: String, val address: String, val detail: String, val lat: Double, val lon: Double)

private val suggestedPickups = listOf(
    SuggestedPickup("Parque Kennedy", "Av. José Larco 123", "Miraflores, Lima 15074", -12.1211, -77.0292),
    SuggestedPickup("Óvalo Gutiérrez", "Av. Santa Cruz 850", "Miraflores / San Isidro, Lima", -12.1112, -77.0370),
    SuggestedPickup("Centro Empresarial", "Av. Camino Real 456", "San Isidro, Lima 15073", -12.0968, -77.0365)
)

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun MapPointPickerScreen(state: AppState, nav: AppNavigator) {
    val draft = state.tripDraft
    var selectedPreset by remember { mutableIntStateOf(0) }
    val preset = suggestedPickups[selectedPreset]
    var targetPoint by remember { mutableStateOf(MapLatLng(preset.lat, preset.lon)) }
    var currentCenter by remember { mutableStateOf(MapLatLng(preset.lat, preset.lon)) }
    var recenterNonce by remember { mutableIntStateOf(0) }
    var resolvedDetail by remember { mutableStateOf(preset.detail) }

    LaunchedEffect(currentCenter) {
        delay(600L)
        val place = PublicMapsClient.shared.reverseGeocode(currentCenter)
        if (place != null) {
            resolvedDetail = place.detail
            state.updateDraft { it.copy(pickupPoint = place.shortAddress) }
        }
    }

    val lat = currentCenter.lat
    val lon = currentCenter.lng
    val latHem = if (lat < 0) "S" else "N"
    val lonHem = if (lon < 0) "O" else "E"

    Column(Modifier.fillMaxSize().imePadding()) {
        Box(
            Modifier
                .fillMaxWidth()
                .weight(1f)
        ) {
            OneRouteMapView(
                modifier = Modifier.fillMaxSize(),
                origin = targetPoint,
                destination = null,
                showRoute = false,
                interactive = true,
                pickerMode = true,
                centerTarget = targetPoint,
                recenterNonce = recenterNonce,
                zoomLevel = 16.0,
                onCenterChanged = { moved -> currentCenter = moved }
            )

            Row(
                Modifier
                    .fillMaxWidth()
                    .statusBarsPadding()
                    .padding(horizontal = 14.dp, vertical = 10.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Surface(onClick = { nav.back() }, color = CardSurface, shape = CircleShape, shadowElevation = 3.dp) {
                    Row(Modifier.padding(horizontal = 12.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        Icon(Icons.AutoMirrored.Rounded.ArrowBack, contentDescription = "Volver", tint = TextPrimary, modifier = Modifier.size(18.dp))
                        Text("Fijar punto de recogida", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                    }
                }
                StatusPill("Paso 1 de 2", container = CardSurface, content = PrimaryBlueDark)
            }

            Column(
                Modifier.align(Alignment.Center),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                MapOverlayPill("Mueve el mapa para fijar el punto exacto", container = TextPrimary, content = Color.White)
                IconBubble(Icons.Rounded.LocationOn, size = 48, container = PrimaryBlue, tint = Color.White)
            }

            Column(
                Modifier.align(Alignment.CenterEnd).padding(end = 12.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Surface(color = CardSurface, shape = CircleShape, shadowElevation = 3.dp) {
                    IconButton(onClick = {
                        val resetPt = MapLatLng(preset.lat, preset.lon)
                        targetPoint = resetPt
                        currentCenter = resetPt
                        resolvedDetail = preset.detail
                        state.updateDraft { it.copy(pickupPoint = preset.address) }
                        recenterNonce++
                    }) {
                        Icon(Icons.Rounded.MyLocation, contentDescription = "Centrar", tint = PrimaryBlue)
                    }
                }
                Surface(color = CardSurface, shape = CircleShape, shadowElevation = 3.dp) {
                    IconButton(onClick = {}) {
                        Icon(Icons.Rounded.Traffic, contentDescription = null, tint = PrimaryBlueDark)
                    }
                }
            }

            MapOverlayPill(
                text = "GPS: ${"%.4f".format(abs(lat))}° $latHem, ${"%.4f".format(abs(lon))}° $lonHem",
                modifier = Modifier.align(Alignment.BottomStart).padding(12.dp)
            )
        }

        Surface(
            color = CardSurface,
            shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
            shadowElevation = 10.dp,
            modifier = Modifier.fillMaxWidth()
        ) {
            Column(
                Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .navigationBarsPadding()
                    .padding(18.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp)
            ) {
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    IconBubble(Icons.Rounded.LocationOn, size = 42, container = PrimaryContainer, tint = PrimaryBlue)
                    Column(Modifier.weight(1f)) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            Text("RECOGIDA DE PASAJEROS", style = MaterialTheme.typography.labelSmall, color = PrimaryBlue)
                            StatusPill("OpenStreetMap", container = SoftContainer, content = TextSecondary)
                        }
                        Text(draft.pickupPoint, style = MaterialTheme.typography.titleLarge, color = TextPrimary)
                        Text(resolvedDetail, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                    }
                    IconBubble(Icons.Rounded.Search, size = 38, container = SoftContainer, tint = TextSecondary)
                }

                AppTextField(
                    value = draft.pickupReference,
                    onValueChange = { ref -> state.updateDraft { it.copy(pickupReference = ref) } },
                    label = "Instrucciones o referencia para el pasajero",
                    trailing = {
                        if (draft.pickupReference.isNotEmpty()) {
                            IconButton(onClick = { state.updateDraft { it.copy(pickupReference = "") } }) {
                                Icon(Icons.Rounded.Close, contentDescription = "Limpiar")
                            }
                        }
                    }
                )

                Text("Puntos sugeridos cercanos sin tráfico:", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    suggestedPickups.forEachIndexed { idx, item ->
                        SelectChip(
                            text = item.name,
                            selected = selectedPreset == idx,
                            onClick = {
                                selectedPreset = idx
                                val nextPt = MapLatLng(item.lat, item.lon)
                                targetPoint = nextPt
                                currentCenter = nextPt
                                resolvedDetail = item.detail
                                recenterNonce++
                                state.updateDraft { it.copy(pickupPoint = item.address) }
                            }
                        )
                    }
                }

                Surface(color = SoftContainer, shape = RoundedCornerShape(16.dp), modifier = Modifier.fillMaxWidth()) {
                    Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        Icon(Icons.Rounded.Shield, contentDescription = null, tint = PrimaryBlueDark, modifier = Modifier.size(18.dp))
                        Text(
                            "Zona permitida para ascenso rápido según normativa de tránsito de Lima. Sin fotopapeletas por detención momentánea.",
                            style = MaterialTheme.typography.bodySmall,
                            color = TextSecondary
                        )
                    }
                }

                Spacer(Modifier.height(2.dp))
                PrimaryPillButton(
                    text = "Fijar este punto de recogida",
                    icon = Icons.Rounded.CheckCircle,
                    onClick = { nav.navigate(Route.PublishPreview) }
                )
            }
        }
    }
}
