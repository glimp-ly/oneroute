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
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.oneroute.core.components.AppTextField
import com.oneroute.core.components.PrimaryPillButton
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
import kotlinx.coroutines.Job
import java.time.Duration
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.DateTimeParseException
import java.util.Locale
import kotlin.math.roundToInt

typealias MapMarkerPin = MapPin

private val LIMA_ZONE_ID: ZoneId = ZoneId.of("America/Lima")
private val BADGE_HOUR_FORMATTER: DateTimeFormatter = DateTimeFormatter.ofPattern("HH:mm")
private val BADGE_DATE_HOUR_FORMATTER: DateTimeFormatter = DateTimeFormatter.ofPattern("dd/MM · HH:mm")

fun formatDepartureBadge(
    departureIso: String?,
    isImmediate: Boolean,
    tripStatus: String = "",
    driverEtaMinutes: Int? = null,
    now: OffsetDateTime = OffsetDateTime.now(LIMA_ZONE_ID)
): String {
    if (isImmediate || tripStatus.equals("en_curso", ignoreCase = true)) {
        return if (driverEtaMinutes != null && driverEtaMinutes > 0) {
            "Llega en $driverEtaMinutes min"
        } else {
            "Ahora"
        }
    }
    if (departureIso.isNullOrBlank()) {
        return if (driverEtaMinutes != null && driverEtaMinutes > 0) {
            "Llega en $driverEtaMinutes min"
        } else {
            "Ahora"
        }
    }
    val parsed = try {
        OffsetDateTime.parse(departureIso)
    } catch (_: DateTimeParseException) {
        return "Programado"
    }
    val depLima = parsed.atZoneSameInstant(LIMA_ZONE_ID)
    val nowLima = now.atZoneSameInstant(LIMA_ZONE_ID)
    val diffMinutes = Duration.between(nowLima, depLima).toMinutes()
    if (diffMinutes <= 0) {
        return if (driverEtaMinutes != null && driverEtaMinutes > 0) {
            "Llega en $driverEtaMinutes min"
        } else {
            "Ahora"
        }
    }
    if (diffMinutes < 60) {
        return "En $diffMinutes min"
    }
    val today = nowLima.toLocalDate()
    val depDate = depLima.toLocalDate()
    if (depDate == today) {
        val hours = diffMinutes / 60
        val mins = diffMinutes % 60
        return if (mins == 0L) "En $hours h" else "En $hours h $mins min"
    }
    if (depDate == today.plusDays(1)) {
        return "Mañana · ${depLima.format(BADGE_HOUR_FORMATTER)}"
    }
    return depLima.format(BADGE_DATE_HOUR_FORMATTER)
}

fun estimateDriverEtaMinutes(driverPoint: MapLatLng?, targetPoint: MapLatLng?): Int? {
    if (driverPoint == null || targetPoint == null) return null
    val km = haversineKm(driverPoint, targetPoint)
    if (!km.isFinite()) return null
    return ((km / 25.0) * 60.0).roundToInt().coerceAtLeast(1)
}

fun formatApproxDistance(km: Double): String {
    if (!km.isFinite() || km <= 0.0) return "0 m"
    if (km < 1.0) {
        val meters = (km * 1000.0).roundToInt()
        return if (meters >= 1000) "1.0 km" else "$meters m"
    }
    return String.format(Locale.US, "%.1f km", km)
}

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
    interactive: Boolean = true,
    recenterNonce: Int = 0,
    driverLocation: MapLatLng? = null,
    meetingPoint: MapLatLng? = null,
    destinationPoint: MapLatLng? = null,
    markers: List<MapMarkerPin> = emptyList(),
    centerTarget: MapLatLng? = null,
    content: @Composable BoxScope.() -> Unit = {}
) {
    val controller = LocalBookingsController.current
    var road by remember(tripId, authenticated, controller) { mutableStateOf<List<MapLatLng>?>(null) }
    LaunchedEffect(tripId, authenticated, controller) {
        if (authenticated && tripId.isNotBlank()) {
            if (controller == null) road = emptyList()
            else controller.watchRoad(tripId) { road = it }
        } else {
            road = emptyList()
        }
    }
    val points = road?.takeIf { it.size >= 2 }
    val resolvedOrigin = meetingPoint ?: points?.firstOrNull() ?: driverLocation ?: LimaCoordinates.resolve(demoOrigin)
    val resolvedDestination = destinationPoint ?: points?.lastOrNull() ?: LimaCoordinates.resolve(demoDestination, LimaCoordinates.defaultDestination)
    val resolvedCenter = centerTarget ?: driverLocation ?: meetingPoint ?: points?.firstOrNull() ?: LimaCoordinates.resolve(demoOrigin)
    val hasRouteEndpoints = points != null ||
        (meetingPoint != null && destinationPoint != null) ||
        (driverLocation != null && destinationPoint != null) ||
        (demoOrigin.isNotBlank() && demoDestination.isNotBlank())
    val combinedMarkers = remember(driverLocation, meetingPoint, destinationPoint, markers) {
        buildList {
            driverLocation?.let {
                add(MapMarkerPin(id = "driver", label = "Conductor", point = it, isSelected = true))
            }
            meetingPoint?.let {
                add(MapMarkerPin(id = "meeting", label = "Encuentro", point = it, isSelected = driverLocation == null))
            }
            destinationPoint?.let {
                add(MapMarkerPin(id = "destination", label = "Destino", point = it, isSelected = false))
            }
            addAll(markers)
        }.distinctBy { it.id }
    }
    OneRouteMapView(
        modifier = modifier,
        origin = resolvedOrigin,
        destination = if (hasRouteEndpoints) resolvedDestination else null,
        showRoute = hasRouteEndpoints,
        progress = progress,
        geometry = points,
        interactive = interactive,
        centerTarget = resolvedCenter,
        recenterNonce = recenterNonce,
        markers = combinedMarkers,
        content = content
    )
}

@Composable
fun PointField(label: String, stop: RouteStop, road: List<MapLatLng> = emptyList(), onPick: (RouteStop) -> Unit) {
    PointField(label, stop, road, locateOnOpen = false, onPick = onPick)
}

@Composable
fun PointField(
    label: String,
    stop: RouteStop,
    road: List<MapLatLng>,
    locateOnOpen: Boolean,
    onPick: (RouteStop) -> Unit
) {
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
        PointPicker(label, stop, road, { picking = false }, locateOnOpen = locateOnOpen) {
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
    locateOnOpen: Boolean = false,
    confirm: (RouteStop) -> Unit
) {
    var target by remember { mutableStateOf(initial.point) }
    var center by remember { mutableStateOf(target) }
    var query by remember { mutableStateOf("") }
    var name by remember { mutableStateOf(initial.name) }
    var pointSelected by remember { mutableStateOf(initial.name.isNotBlank() || road.isNotEmpty()) }
    var locateJob by remember { mutableStateOf<Job?>(null) }
    var searchJob by remember { mutableStateOf<Job?>(null) }
    var reverseJob by remember { mutableStateOf<Job?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var nonce by remember { mutableIntStateOf(0) }
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val busy = locateJob != null || searchJob != null
    fun move(point: MapLatLng, address: String, newNotice: String? = null) {
        reverseJob?.cancel()
        target = point
        center = point
        name = address
        pointSelected = true
        nonce++
        error = null
        notice = newNotice
    }
    fun launchTracked(
        assign: (Job?) -> Unit,
        current: () -> Job?,
        block: suspend () -> Unit
    ) {
        locateJob?.cancel()
        searchJob?.cancel()
        reverseJob?.cancel()
        error = null
        notice = null
        lateinit var job: Job
        job = scope.launch(start = kotlinx.coroutines.CoroutineStart.LAZY) {
            try {
                block()
            } finally {
                if (current() === job) assign(null)
            }
        }
        assign(job)
        job.start()
    }
    fun locate() {
        if (!DeviceLocationHelper.isLocationEnabled(context)) {
            error = "Activa la ubicación del dispositivo o elige el punto en el mapa."
            return
        }
        launchTracked({ locateJob = it }, { locateJob }) {
            val gps = DeviceLocationHelper.getFreshLocation(context, forPicker = true)
            if (gps != null) {
                val locationNotice = if (DeviceLocationHelper.hasPreciseLocation(context)) {
                    "Ubicación actual. Ajusta el pin si es necesario."
                } else {
                    "Ubicación aproximada. Ajusta el pin antes de confirmar."
                }
                move(MapLatLng(gps.first, gps.second), "", locationNotice)
                query = ""
            } else error = "No se obtuvo una ubicación reciente. Reintenta o mueve el mapa."
        }
    }
    val permissions = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        if (DeviceLocationHelper.hasLocationPermission(context)) locate()
        else error = "Sin permiso de ubicación. Busca una dirección o mueve el mapa."
    }
    LaunchedEffect(Unit) {
        if (locateOnOpen && DeviceLocationHelper.hasLocationPermission(context)) locate()
    }
    LaunchedEffect(center, nonce, busy, pointSelected) {
        if (!pointSelected || busy || name.isNotBlank()) return@LaunchedEffect
        val point = center
        val job = coroutineContext[Job]
        reverseJob = job
        try {
            delay(1100)
            val resolved = PublicMapsClient.shared.reverseGeocode(point)
            if (center == point && name.isBlank()) name = resolved?.shortAddress.orEmpty()
        } finally {
            if (reverseJob === job) reverseJob = null
        }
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
                    AppTextField(query, {
                        locateJob?.cancel()
                        searchJob?.cancel()
                        query = it
                        error = null
                    }, label = "Dirección o lugar en Perú", modifier = Modifier.weight(1f))
                    IconButton(enabled = !busy && query.isNotBlank(), onClick = {
                        keyboard?.hide()
                        val input = query.trim()
                        launchTracked({ searchJob = it }, { searchJob }) {
                            val place = PublicMapsClient.shared.searchPlace(input)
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
                notice?.let { Text(it, Modifier.padding(horizontal = 16.dp), color = PrimaryBlueDark, style = MaterialTheme.typography.bodySmall) }
                OneRouteMapView(
                    modifier = Modifier.fillMaxWidth().weight(1f).padding(vertical = 8.dp),
                    origin = target, destination = null, geometry = road, interactive = true,
                    pickerMode = true, centerTarget = target, recenterNonce = nonce, zoomLevel = 16.0,
                    onCenterChanged = { point ->
                        if (haversineKm(point, center) > 0.002) {
                            reverseJob?.cancel()
                            center = point
                            pointSelected = true
                            name = ""
                            notice = null
                            error = null
                        }
                    }
                ) {
                    Icon(Icons.Rounded.LocationOn, null, tint = DangerRed,
                        modifier = Modifier.align(Alignment.Center).size(42.dp).offset(y = (-20).dp))
                }
                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    val text = name.ifBlank { String.format(Locale.US, "%.5f, %.5f", center.lat, center.lng) }
                    Text("Mueve el mapa hasta situar el pin en tu punto.", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                    Text(if (pointSelected) text else "Busca una dirección o usa Mi ubicación", style = MaterialTheme.typography.titleMedium, color = TextPrimary, maxLines = 2)
                    PrimaryPillButton("Confirmar punto", enabled = !busy && pointSelected, onClick = { confirm(RouteStop(text, center)) })
                }
            }
        }
    }
}

internal fun previewRequest(origin: RouteStop, destination: RouteStop, stops: List<RouteStop>): PreviewRouteRequestDto? {
    if (origin.point == destination.point) return null
    val waypoints = mutableListOf<RouteStop>()
    for (stop in stops) {
        if (stop.point != (waypoints.lastOrNull() ?: origin).point) waypoints.add(stop)
    }
    if (waypoints.lastOrNull()?.point == destination.point) waypoints.removeAt(waypoints.lastIndex)
    return PreviewRouteRequestDto(origin.dto(), destination.dto(), waypoints.map { it.dto() }.ifEmpty { null })
}

/** El mapa se dibuja de inmediato. El trazado llega del mismo motor que valida la publicación. */
@Composable
fun RoadPreview(
    origin: RouteStop,
    destination: RouteStop,
    stops: List<RouteStop> = emptyList(),
    markers: List<MapPin> = emptyList(),
    onMarkerClick: ((String) -> Unit)? = null,
    mapHeight: Dp = 228.dp,
    onResult: (RoutePreviewResult?) -> Unit = {}
) {
    val controller = LocalRoutesController.current
    val request = remember(origin, destination, stops) {
        previewRequest(origin, destination, stops)
    }
    var reload by remember { mutableIntStateOf(0) }
    var result by remember(request, reload) { mutableStateOf<RoutePreviewResult?>(null) }
    var error by remember(request, reload) { mutableStateOf<String?>(null) }
    val currentCallback by rememberUpdatedState(onResult)
    LaunchedEffect(request, controller, reload) {
        currentCallback(null)
        if (request == null) return@LaunchedEffect
        delay(300)
        if (controller == null) {
            val fallback = PublicMapsClient.shared.fetchRoute(origin.point, destination.point)
            if (fallback.points.size < 2) {
                error = "No se encontró una vía transitable."
            } else {
                result = fallback
                currentCallback(fallback)
            }
            return@LaunchedEffect
        }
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
    val pins = remember(request, markers) {
        (markers + request?.waypoints.orEmpty().mapIndexed { i, stop ->
            MapPin("waypoint:$i", stop.nombre.orEmpty(), MapLatLng(stop.lat, stop.lng))
        }).distinctBy { it.id }
    }
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        OneRouteMapView(
            Modifier.fillMaxWidth().height(mapHeight).clip(RoundedCornerShape(18.dp)),
            origin = origin.point, destination = destination.point, geometry = result?.points.orEmpty(),
            markers = pins, onMarkerClick = onMarkerClick,
            interactive = true
        )
        when {
            request == null -> Text("Selecciona dos puntos diferentes.", style = MaterialTheme.typography.bodySmall, color = DangerRed)
            error != null -> TextButton(onClick = { reload++ }) { Text("${error.orEmpty()} Reintentar") }
            result != null -> result?.let {
                Text(String.format(Locale.US, "%.1f km · %d min aprox.", it.distanceKm, it.durationMin),
                    style = MaterialTheme.typography.titleSmall, color = PrimaryBlueDark)
            }
            else -> Text("Calculando el recorrido…", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
        }
    }
}
