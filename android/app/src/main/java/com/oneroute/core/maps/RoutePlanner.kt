package com.oneroute.core.maps

import android.Manifest
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.LocationOn
import androidx.compose.material.icons.rounded.MyLocation
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.oneroute.core.components.AppTextField
import com.oneroute.core.components.PrimaryPillButton
import com.oneroute.core.components.StylizedMapCanvas
import com.oneroute.core.network.ApiResult
import com.oneroute.core.theme.*
import com.oneroute.data.model.RouteStop
import com.oneroute.data.remote.bookings.LocalBookingsController
import com.oneroute.data.remote.routes.LocalRoutesController
import com.oneroute.data.remote.routes.PointDto
import com.oneroute.data.remote.routes.PreviewRouteRequestDto
import com.oneroute.data.remote.tracking.DeviceLocationHelper
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import java.util.Locale

fun RouteStop.dto() = PointDto(point.lat, point.lng, name.take(120))
fun PointDto.stop() = RouteStop(nombre.orEmpty(), MapLatLng(lat, lng))

@Composable
fun TripRoadMap(
    tripId: String,
    authenticated: Boolean,
    modifier: Modifier,
    progress: Float,
    demoOrigin: String,
    demoDestination: String,
    interactive: Boolean = false,
    recenterNonce: Int = 0,
    content: @Composable BoxScope.() -> Unit = {}
) {
    val controller = LocalBookingsController.current
    var retry by remember(tripId) { mutableIntStateOf(0) }
    var road by remember(tripId, authenticated, controller, retry) { mutableStateOf<List<MapLatLng>?>(null) }
    LaunchedEffect(tripId, authenticated, controller, retry) {
        if (authenticated) {
            if (controller == null) road = emptyList()
            else controller.watchRoad(tripId) { road = it }
        }
    }
    val points = road
    if (authenticated && points.isNullOrEmpty()) {
        Box(modifier, contentAlignment = Alignment.Center) {
            if (points == null) CircularProgressIndicator()
            else TextButton(onClick = { retry++ }) { Text("No se pudo cargar el recorrido. Reintentar") }
        }
        return
    }
    StylizedMapCanvas(
        modifier = modifier, progress = progress, geometry = points,
        origin = points?.first() ?: LimaCoordinates.resolve(demoOrigin),
        destination = points?.last() ?: LimaCoordinates.resolve(demoDestination, LimaCoordinates.defaultDestination),
        interactive = interactive, recenterNonce = recenterNonce, content = content
    )
}

@Composable
fun PointField(label: String, stop: RouteStop, road: List<MapLatLng> = emptyList(), onPick: (RouteStop) -> Unit) {
    var picking by remember { mutableStateOf(false) }
    Surface(onClick = { picking = true }, shape = RoundedCornerShape(16.dp), color = SoftContainer) {
        Row(Modifier.fillMaxWidth().padding(12.dp), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(label, style = MaterialTheme.typography.labelMedium, color = TextSecondary)
                Text(stop.name.ifBlank { "Elegir en el mapa" }, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
            }
            Icon(Icons.Rounded.LocationOn, "Elegir en el mapa", tint = PrimaryBlue)
        }
    }
    if (picking) {
        PointPicker(label, stop, road, { picking = false }) {
            onPick(it)
            picking = false
        }
    }
}

@Composable
fun PointPicker(
    label: String,
    initial: RouteStop,
    road: List<MapLatLng>,
    dismiss: () -> Unit,
    confirm: (RouteStop) -> Unit
) {
    var target by remember { mutableStateOf(initial.point) }
    var center by remember { mutableStateOf(target) }
    var query by remember { mutableStateOf("") }
    var name by remember { mutableStateOf(initial.name) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var nonce by remember { mutableIntStateOf(0) }
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    fun move(point: MapLatLng, address: String) {
        target = point
        center = point
        name = address
        nonce++
        error = null
    }
    fun locate() {
        busy = true
        scope.launch {
            val gps = withTimeoutOrNull(8000) { DeviceLocationHelper.getFreshLocation(context) }
            busy = false
            if (gps != null) move(MapLatLng(gps.first, gps.second), "Mi ubicación")
            else error = "No se obtuvo la ubicación. Puedes mover el mapa."
        }
    }
    val permissions = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        if (it.values.any { allowed -> allowed }) locate() else error = "Elige el punto moviendo el mapa."
    }
    LaunchedEffect(center) {
        if (haversineKm(center, target) < 0.01 && name.isNotBlank()) return@LaunchedEffect
        name = ""
        delay(1100)
        name = PublicMapsClient.shared.reverseGeocode(center)?.shortAddress.orEmpty()
    }
    Dialog(onDismissRequest = dismiss, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        val keyboard = LocalSoftwareKeyboardController.current
        Surface(Modifier.fillMaxSize(), color = CardSurface) {
            Column(Modifier.safeDrawingPadding().imePadding()) {
                Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text(label, Modifier.weight(1f), style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                    TextButton(onClick = dismiss) { Text("Cancelar") }
                }
                Row(Modifier.padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                    AppTextField(query, { query = it }, label = "Dirección o lugar en Perú", modifier = Modifier.weight(1f))
                    IconButton(enabled = !busy && query.isNotBlank(), onClick = {
                        keyboard?.hide()
                        busy = true
                        scope.launch {
                            val place = PublicMapsClient.shared.searchPlace(query)
                            busy = false
                            if (place != null) move(place.point, place.shortAddress)
                            else error = "No encontramos el lugar. Añade el distrito o mueve el mapa."
                        }
                    }) { Icon(Icons.Rounded.Search, "Buscar", tint = PrimaryBlue) }
                    IconButton(enabled = !busy, onClick = {
                        keyboard?.hide()
                        if (DeviceLocationHelper.hasLocationPermission(context)) locate()
                        else permissions.launch(arrayOf(Manifest.permission.ACCESS_COARSE_LOCATION, Manifest.permission.ACCESS_FINE_LOCATION))
                    }) { Icon(Icons.Rounded.MyLocation, "Mi ubicación", tint = PrimaryBlue) }
                }
                if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
                error?.let { Text(it, Modifier.padding(horizontal = 16.dp), color = DangerRed, style = MaterialTheme.typography.bodySmall) }
                OneRouteMapView(
                    modifier = Modifier.fillMaxWidth().weight(1f).padding(vertical = 8.dp),
                    origin = target, destination = null, geometry = road, interactive = true,
                    pickerMode = true, centerTarget = target, recenterNonce = nonce, zoomLevel = 16.0,
                    onCenterChanged = { point ->
                        if (haversineKm(point, center) > 0.002) {
                            center = point
                            name = ""
                        }
                    }
                ) {
                    Icon(Icons.Rounded.LocationOn, null, tint = DangerRed,
                        modifier = Modifier.align(Alignment.Center).size(42.dp).offset(y = (-20).dp))
                }
                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    val text = name.ifBlank { String.format(Locale.US, "%.5f, %.5f", center.lat, center.lng) }
                    Text("Mueve el mapa hasta situar el pin en tu punto.", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                    Text(text, style = MaterialTheme.typography.titleMedium, color = TextPrimary, maxLines = 2)
                    PrimaryPillButton("Confirmar punto", enabled = !busy, onClick = { confirm(RouteStop(text, center)) })
                }
            }
        }
    }
}

/** El mapa se dibuja de inmediato. El trazado llega del mismo motor que valida la publicación. */
@Composable
fun RoadPreview(
    origin: RouteStop,
    destination: RouteStop,
    stops: List<RouteStop> = emptyList(),
    onResult: (RoutePreviewResult?) -> Unit = {}
) {
    val controller = LocalRoutesController.current
    val request = remember(origin, destination, stops) {
        PreviewRouteRequestDto(origin.dto(), destination.dto(), stops.map { it.dto() }.ifEmpty { null })
    }
    var reload by remember { mutableIntStateOf(0) }
    var result by remember(request, reload) { mutableStateOf<RoutePreviewResult?>(null) }
    var error by remember(request, reload) { mutableStateOf<String?>(null) }
    val currentCallback by rememberUpdatedState(onResult)
    LaunchedEffect(request, controller, reload) {
        currentCallback(null)
        if (controller == null) {
            error = "Vista previa no disponible"
            return@LaunchedEffect
        }
        delay(300)
        when (val response = controller.previewPoints(request)) {
            is ApiResult.Success -> {
                val dto = response.data
                val points = dto.geojson.routePoints()
                if (points.size < 2 || dto.distanciaKm <= 0) error = "No se encontró una vía transitable."
                else {
                    result = RoutePreviewResult(points, dto.distanciaKm, dto.duracionMin, true)
                    currentCallback(result)
                }
            }
            is ApiResult.Failure -> error = response.error.message
        }
    }
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        OneRouteMapView(
            Modifier.fillMaxWidth().height(228.dp).clip(RoundedCornerShape(18.dp)),
            origin = origin.point, destination = destination.point, geometry = result?.points.orEmpty(),
            markers = stops.mapIndexed { i, stop -> MapPin("$i", stop.name, stop.point) },
            interactive = true
        )
        when {
            error != null -> TextButton(onClick = { reload++ }) { Text("${error.orEmpty()} Reintentar") }
            result != null -> result?.let {
                Text(String.format(Locale.US, "%.1f km · %d min aprox.", it.distanceKm, it.durationMin),
                    style = MaterialTheme.typography.titleSmall, color = PrimaryBlueDark)
            }
            else -> Text("Calculando el recorrido…", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
        }
    }
}
