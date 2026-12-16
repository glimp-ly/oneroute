package com.oneroute.core.maps

import android.annotation.SuppressLint
import android.content.Context
import android.os.SystemClock
import android.view.MotionEvent
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.ui.Alignment
import androidx.compose.ui.unit.dp
import com.oneroute.BuildConfig
import com.oneroute.core.theme.CardSurface
import com.oneroute.core.theme.TextPrimary
import kotlinx.coroutines.delay
import org.osmdroid.tileprovider.tilesource.TileSourceFactory
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.drawable.BitmapDrawable
import android.util.LruCache
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.oneroute.core.components.FallbackStylizedMapCanvas
import com.oneroute.core.theme.DangerRed
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.PrimaryBlueDark
import org.osmdroid.config.Configuration
import org.osmdroid.events.MapListener
import org.osmdroid.events.ScrollEvent
import org.osmdroid.events.ZoomEvent
import org.osmdroid.tileprovider.tilesource.XYTileSource
import org.osmdroid.util.BoundingBox
import org.osmdroid.util.GeoPoint
import org.osmdroid.views.CustomZoomButtonsController
import org.osmdroid.views.MapView
import org.osmdroid.views.overlay.Marker
import org.osmdroid.views.overlay.Polyline
import java.io.File
import kotlin.math.abs
import kotlin.math.roundToInt

@Volatile
private var osmdroidConfigured = false
private val markerBitmapCache = LruCache<String, Bitmap>(24)

private fun configureOsmdroid(context: Context) {
    if (osmdroidConfigured) return
    synchronized(Configuration.getInstance()) {
        if (osmdroidConfigured) return
        val appContext = context.applicationContext
        val cfg = Configuration.getInstance()
        cfg.userAgentValue = "OneRouteAndroid/${BuildConfig.VERSION_NAME} (${appContext.packageName})"
        val baseDir = File(appContext.cacheDir, "osmdroid")
        val tileDir = File(baseDir, "tiles")
        if (!tileDir.exists()) {
            tileDir.mkdirs()
        }
        val legacyCartoDir = File(tileDir, "CartoVoyager")
        if (legacyCartoDir.exists()) {
            Thread {
                runCatching { legacyCartoDir.deleteRecursively() }
            }.start()
        }
        cfg.osmdroidBasePath = baseDir
        cfg.osmdroidTileCache = tileDir
        cfg.tileFileSystemCacheMaxBytes = 128L * 1024L * 1024L
        cfg.tileFileSystemCacheTrimBytes = 96L * 1024L * 1024L
        osmdroidConfigured = true
    }
}

private val roadTiles by lazy {
    val base = BuildConfig.MAP_TILES_URL
    if (base.isBlank()) TileSourceFactory.MAPNIK
    else XYTileSource("OneRoute-${base.hashCode()}", 0, 19, 256, ".png", arrayOf("$base/"), "© OpenStreetMap contributors")
}

private fun createCircleMarkerDrawable(
    context: Context,
    fillColor: Int,
    radiusDp: Float,
    withHalo: Boolean = false
): BitmapDrawable {
    val density = context.resources.displayMetrics.density
    val cacheKey = "$fillColor:$radiusDp:$withHalo:$density"
    val cached = markerBitmapCache.get(cacheKey)
    if (cached != null) {
        return BitmapDrawable(context.resources, cached)
    }

    val outerRadiusPx = if (withHalo) (radiusDp + 6f) * density else (radiusDp + 2f) * density
    val innerRadiusPx = radiusDp * density
    val sizePx = (outerRadiusPx * 2f).toInt().coerceAtLeast(8)
    val bitmap = Bitmap.createBitmap(sizePx, sizePx, Bitmap.Config.ARGB_8888)
    val canvas = Canvas(bitmap)
    val cx = sizePx / 2f
    val cy = sizePx / 2f

    val paint = Paint(Paint.ANTI_ALIAS_FLAG)
    if (withHalo) {
        paint.color = (fillColor and 0x00FFFFFF) or (0x38 shl 24)
        canvas.drawCircle(cx, cy, outerRadiusPx, paint)
    }

    paint.color = android.graphics.Color.WHITE
    canvas.drawCircle(cx, cy, innerRadiusPx + 2f * density, paint)

    paint.color = fillColor
    canvas.drawCircle(cx, cy, innerRadiusPx, paint)

    paint.color = android.graphics.Color.WHITE
    canvas.drawCircle(cx, cy, innerRadiusPx * 0.36f, paint)

    markerBitmapCache.put(cacheKey, bitmap)
    return BitmapDrawable(context.resources, bitmap)
}

@SuppressLint("ClickableViewAccessibility")
@Composable
fun OneRouteMapView(
    modifier: Modifier = Modifier,
    origin: MapLatLng = LimaCoordinates.defaultOrigin,
    destination: MapLatLng? = LimaCoordinates.defaultDestination,
    showRoute: Boolean = true,
    progress: Float = 0f,
    // null permite resolver una ruta simple. Una lista suministrada siempre es autoritativa.
    geometry: List<MapLatLng>? = null,
    interactive: Boolean = false,
    pickerMode: Boolean = false,
    centerTarget: MapLatLng? = null,
    recenterNonce: Int = 0,
    zoomLevel: Double = 14.2,
    markers: List<MapPin> = emptyList(),
    onCenterChanged: ((MapLatLng) -> Unit)? = null,
    onMarkerClick: ((String) -> Unit)? = null,
    onRouteResolved: ((RoutePreviewResult) -> Unit)? = null,
    content: @Composable BoxScope.() -> Unit = {}
) {
    if (LocalInspectionMode.current) {
        FallbackStylizedMapCanvas(
            modifier = modifier,
            showRoute = showRoute,
            progress = progress,
            content = content
        )
        return
    }

    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val currentOnCenterChanged by rememberUpdatedState(onCenterChanged)
    val currentOnMarkerClick by rememberUpdatedState(onMarkerClick)
    val currentOnRouteResolved by rememberUpdatedState(onRouteResolved)

    var resolvedRoute by remember(origin, destination, showRoute, pickerMode, geometry) {
        mutableStateOf<RoutePreviewResult?>(null)
    }

    LaunchedEffect(origin, destination, showRoute, pickerMode, geometry) {
        if (geometry == null && showRoute && destination != null && !pickerMode) {
            val result = PublicMapsClient.shared.fetchRoute(origin, destination)
            resolvedRoute = result
            currentOnRouteResolved?.invoke(result)
        } else {
            resolvedRoute = null
        }
    }

    val mapView = remember {
        configureOsmdroid(context)
        MapView(context).apply {
            setTileSource(roadTiles)
            // Evitar ampliar una tesela de 256 px hasta 3 o 4 veces en pantallas densas.
            tilesScaleFactor = resources.displayMetrics.density.coerceIn(1f, 1.6f)
            zoomController.setVisibility(CustomZoomButtonsController.Visibility.NEVER)
            minZoomLevel = 4.0
            maxZoomLevel = 19.0
            val initialPoint = centerTarget ?: origin
            controller.setCenter(GeoPoint(initialPoint.lat, initialPoint.lng))
            controller.setZoom(zoomLevel)
        }
    }

    DisposableEffect(lifecycleOwner, mapView) {
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_RESUME -> mapView.onResume()
                Lifecycle.Event.ON_PAUSE -> mapView.onPause()
                else -> Unit
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
            mapView.onDetach()
        }
    }

    var suppressProgrammaticCamera by remember { mutableStateOf(false) }
    var suppressCenterEventsUntilElapsedMs by remember { mutableLongStateOf(0L) }

    DisposableEffect(mapView, pickerMode) {
        if (!pickerMode) {
            onDispose { }
        } else {
            val listener = object : MapListener {
                private fun notifyCenterIfUserAction() {
                    if (suppressProgrammaticCamera) return
                    if (SystemClock.uptimeMillis() < suppressCenterEventsUntilElapsedMs) return
                    val center = mapView.mapCenter
                    currentOnCenterChanged?.invoke(MapLatLng(center.latitude, center.longitude))
                }

                override fun onScroll(event: ScrollEvent?): Boolean {
                    notifyCenterIfUserAction()
                    return false
                }

                override fun onZoom(event: ZoomEvent?): Boolean {
                    notifyCenterIfUserAction()
                    return false
                }
            }
            mapView.addMapListener(listener)
            onDispose {
                mapView.removeMapListener(listener)
            }
        }
    }

    var lastCameraKey by remember { mutableStateOf("") }
    var lastOverlayKey by remember { mutableStateOf("") }
    var lastRecenterNonce by remember { mutableStateOf(-1) }

    val routePoints = when {
        !showRoute -> emptyList()
        geometry != null -> geometry
        else -> resolvedRoute?.takeIf { it.fromNetwork }?.points.orEmpty()
    }
    var loading by remember { mutableStateOf(true) }
    var retry by remember { mutableStateOf(0) }
    var timedOut by remember { mutableStateOf(false) }
    DisposableEffect(mapView) {
        val tiles = mapView.mapOverlay.tileStates
        val observe = Runnable {
            val pending = tiles.total == 0 || tiles.notFound > 0 || tiles.scaled > 0
            if (loading != pending) loading = pending
        }
        tiles.runAfters.add(observe)
        onDispose { tiles.runAfters.remove(observe) }
    }
    LaunchedEffect(loading, retry) {
        timedOut = false
        if (loading) {
            delay(9000)
            timedOut = true
        }
    }

    val primaryBlueInt = PrimaryBlue.toArgb()
    val primaryBlueDarkInt = PrimaryBlueDark.toArgb()
    val dangerRedInt = DangerRed.toArgb()

    Box(modifier = modifier.clipToBounds()) {
        AndroidView(
            factory = { mapView },
            modifier = Modifier.fillMaxSize().clipToBounds(),
            update = { view ->
                view.setMultiTouchControls(interactive)
                if (interactive) {
                    view.setOnTouchListener { v, event ->
                        when (event.actionMasked) {
                            MotionEvent.ACTION_DOWN,
                            MotionEvent.ACTION_POINTER_DOWN,
                            MotionEvent.ACTION_MOVE -> suppressCenterEventsUntilElapsedMs = 0L
                        }
                        v.parent?.requestDisallowInterceptTouchEvent(
                            event.actionMasked != MotionEvent.ACTION_UP && event.actionMasked != MotionEvent.ACTION_CANCEL
                        )
                        false
                    }
                } else {
                    view.setOnTouchListener { _, _ -> true }
                }

                val quantizedProgress = (progress.coerceIn(0f, 1f) / 0.005f).roundToInt()
                val desiredOverlayKey = when {
                    markers.isNotEmpty() -> {
                        val markerSig = markers.joinToString(";") {
                            "${it.id}:${it.label}:${it.point.lat},${it.point.lng}:${it.isSelected}"
                        }
                        "markers:$markerSig:${routePoints.hashCode()}"
                    }
                    routePoints.size >= 2 -> {
                        "route:${routePoints.size}:${routePoints.first().lat},${routePoints.first().lng}:${routePoints.last().lat},${routePoints.last().lng}:${routePoints.hashCode()}:p=$quantizedProgress"
                    }
                    !pickerMode -> {
                        val singlePoint = centerTarget ?: origin
                        "single:${singlePoint.lat},${singlePoint.lng}"
                    }
                    else -> "picker"
                }

                if (desiredOverlayKey != lastOverlayKey) {
                    lastOverlayKey = desiredOverlayKey
                    view.overlays.clear()

                    if (routePoints.size >= 2) {
                        val geoPoints = routePoints.map { GeoPoint(it.lat, it.lng) }
                        fun drawLine(color: Int, widthDp: Float) {
                            view.overlays.add(Polyline(view).apply {
                                setPoints(geoPoints)
                                outlinePaint.apply {
                                    isAntiAlias = true
                                    this.color = color
                                    strokeWidth = widthDp * context.resources.displayMetrics.density
                                    strokeCap = Paint.Cap.ROUND
                                    strokeJoin = Paint.Join.ROUND
                                }
                            })
                        }
                        drawLine(android.graphics.Color.WHITE, 7f)
                        drawLine(primaryBlueInt, 4.5f)

                        val startMarker = Marker(view).apply {
                            position = geoPoints.first()
                            setAnchor(Marker.ANCHOR_CENTER, Marker.ANCHOR_CENTER)
                            infoWindow = null
                            icon = createCircleMarkerDrawable(context, primaryBlueInt, radiusDp = 6.5f)
                        }
                        view.overlays.add(startMarker)

                        val endMarker = Marker(view).apply {
                            position = geoPoints.last()
                            setAnchor(Marker.ANCHOR_CENTER, Marker.ANCHOR_CENTER)
                            infoWindow = null
                            icon = createCircleMarkerDrawable(context, dangerRedInt, radiusDp = 6.5f)
                        }
                        view.overlays.add(endMarker)

                        if (progress in 0.01f..0.99f) {
                            val activePos = interpolatePointAlongRoute(routePoints, progress)
                            val activeMarker = Marker(view).apply {
                                position = GeoPoint(activePos.lat, activePos.lng)
                                setAnchor(Marker.ANCHOR_CENTER, Marker.ANCHOR_CENTER)
                                infoWindow = null
                                icon = createCircleMarkerDrawable(
                                    context = context,
                                    fillColor = primaryBlueDarkInt,
                                    radiusDp = 7.5f,
                                    withHalo = true
                                )
                            }
                            view.overlays.add(activeMarker)
                        }
                    } else if (!pickerMode && markers.isEmpty()) {
                        val singlePoint = centerTarget ?: origin
                        val marker = Marker(view).apply {
                            position = GeoPoint(singlePoint.lat, singlePoint.lng)
                            setAnchor(Marker.ANCHOR_CENTER, Marker.ANCHOR_CENTER)
                            infoWindow = null
                            icon = createCircleMarkerDrawable(
                                context = context,
                                fillColor = primaryBlueInt,
                                radiusDp = 8f,
                                withHalo = true
                            )
                        }
                        view.overlays.add(marker)
                    }
                    markers.forEach { pin ->
                        val marker = Marker(view).apply {
                            position = GeoPoint(pin.point.lat, pin.point.lng)
                            title = pin.label
                            setAnchor(Marker.ANCHOR_CENTER, Marker.ANCHOR_CENTER)
                            infoWindow = null
                            icon = createCircleMarkerDrawable(
                                context = context,
                                fillColor = if (pin.isSelected) primaryBlueDarkInt else primaryBlueInt,
                                radiusDp = if (pin.isSelected) 9f else 7f,
                                withHalo = pin.isSelected
                            )
                            setOnMarkerClickListener { _, _ ->
                                currentOnMarkerClick?.invoke(pin.id)
                                true
                            }
                        }
                        view.overlays.add(marker)
                    }
                    view.invalidate()
                }

                val markerPoints = markers.map { it.point }
                val desiredCameraKey = when {
                    pickerMode -> "picker:${centerTarget?.lat},${centerTarget?.lng}"
                    routePoints.size >= 2 -> "route:${routePoints.hashCode()}:${markerPoints.hashCode()}"
                    markers.isNotEmpty() -> "markers:${markerPoints.hashCode()}"
                    else -> "single:${(centerTarget ?: origin).lat},${(centerTarget ?: origin).lng}"
                }

                val shouldMoveCamera = desiredCameraKey != lastCameraKey || recenterNonce != lastRecenterNonce
                if (shouldMoveCamera) {
                    lastCameraKey = desiredCameraKey
                    lastRecenterNonce = recenterNonce
                    suppressCenterEventsUntilElapsedMs = SystemClock.uptimeMillis() + 350L
                    view.post {
                        if (lastCameraKey != desiredCameraKey || lastRecenterNonce != recenterNonce) return@post
                        val geoToFit = when {
                            pickerMode -> emptyList()
                            routePoints.size >= 2 -> (routePoints + markerPoints).map { GeoPoint(it.lat, it.lng) }
                            markers.isNotEmpty() -> markers.map { GeoPoint(it.point.lat, it.point.lng) }
                            else -> emptyList()
                        }

                        suppressProgrammaticCamera = true
                        suppressCenterEventsUntilElapsedMs = SystemClock.uptimeMillis() + 250L
                        try {
                            if (geoToFit.size >= 2 && hasSpread(geoToFit) && view.width > 0 && view.height > 0) {
                                val box = BoundingBox.fromGeoPointsSafe(geoToFit)
                                view.zoomToBoundingBox(box, false, (32 * context.resources.displayMetrics.density).roundToInt().coerceAtMost(view.height / 4))
                            } else {
                                val target = when {
                                    pickerMode -> centerTarget ?: origin
                                    markers.size == 1 -> markers.first().point
                                    else -> centerTarget ?: origin
                                }
                                view.controller.setCenter(GeoPoint(target.lat, target.lng))
                                view.controller.setZoom(zoomLevel)
                            }
                        } finally {
                            suppressProgrammaticCamera = false
                        }
                    }
                }
            }
        )
        content()
        if (loading && !timedOut) LinearProgressIndicator(Modifier.align(Alignment.TopCenter))
        if (loading && timedOut) {
            TextButton(
                modifier = Modifier.align(Alignment.Center).background(CardSurface),
                onClick = { retry++; mapView.invalidate() }
            ) { Text("Reintentar carga del mapa") }
        }
        Text(
            "© OpenStreetMap contributors",
            modifier = Modifier.align(Alignment.BottomEnd).background(CardSurface.copy(alpha = 0.9f))
                .padding(horizontal = 5.dp, vertical = 1.dp),
            style = MaterialTheme.typography.labelSmall,
            color = TextPrimary
        )
    }
}

private fun hasSpread(points: List<GeoPoint>): Boolean {
    if (points.size < 2) return false
    var minLat = points[0].latitude
    var maxLat = points[0].latitude
    var minLng = points[0].longitude
    var maxLng = points[0].longitude
    for (p in points) {
        if (p.latitude < minLat) minLat = p.latitude
        if (p.latitude > maxLat) maxLat = p.latitude
        if (p.longitude < minLng) minLng = p.longitude
        if (p.longitude > maxLng) maxLng = p.longitude
    }
    return abs(maxLat - minLat) > 0.0005 || abs(maxLng - minLng) > 0.0005
}
