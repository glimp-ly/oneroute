package com.oneroute.feature.home

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppCard
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.maps.MapPin
import com.oneroute.core.maps.OneRouteMapView
import com.oneroute.core.maps.PointField
import com.oneroute.core.maps.RoadPreview
import com.oneroute.core.theme.TextSecondary
import com.oneroute.data.model.RouteStop
import com.oneroute.feature.publish.suggestedPickupPlaces
import kotlin.math.cos

/** Acerca el marcador al tramo buscado, incluso si la vía simplificada tiene segmentos largos. */
internal fun closestRoadPoint(road: List<MapLatLng>, pickup: MapLatLng?): MapLatLng? {
    if (road.size < 2) return null
    if (pickup == null) return road.first()
    val scale = cos(Math.toRadians(pickup.lat))
    var closest = road.first()
    var best = Double.POSITIVE_INFINITY
    for (i in 1..road.lastIndex) {
        val a = road[i - 1]
        val b = road[i]
        val dx = (b.lng - a.lng) * scale
        val dy = b.lat - a.lat
        val length2 = dx * dx + dy * dy
        if (length2 == 0.0) continue
        val x = (pickup.lng - a.lng) * scale
        val y = pickup.lat - a.lat
        val t = ((x * dx + y * dy) / length2).coerceIn(0.0, 1.0)
        val distance2 = (x - t * dx) * (x - t * dx) + (y - t * dy) * (y - t * dy)
        if (distance2 < best) {
            best = distance2
            closest = MapLatLng(a.lat + dy * t, a.lng + (b.lng - a.lng) * t)
        }
    }
    return closest
}

/** Los puntos confirmados gobiernan el filtro. El centro inicial solo orienta el mapa. */
@Composable
internal fun NearbyRoutePicker(
    pickup: RouteStop?,
    dropoff: RouteStop?,
    road: List<MapLatLng>,
    showMap: Boolean,
    markers: List<MapPin>,
    onMarkerClick: (String) -> Unit,
    onChange: (RouteStop?, RouteStop?) -> Unit,
    onRoad: (List<MapLatLng>) -> Unit,
    authenticated: Boolean = true,
    stops: List<RouteStop> = emptyList(),
    options: @Composable () -> Unit = {}
) {
    val center = pickup?.point ?: dropoff?.point ?: markers.firstOrNull()?.point
        ?: suggestedPickupPlaces.first().let { MapLatLng(it.lat, it.lng) }
    AppCard(corner = 22) {
        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            PointField("Punto de partida", pickup ?: RouteStop("", center), road, locateOnOpen = pickup == null) {
                onChange(it, dropoff)
            }
            PointField("Destino", dropoff ?: RouteStop("", center), road) { onChange(pickup, it) }
            if (pickup != null || dropoff != null) {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                    TextButton(onClick = { onChange(dropoff, pickup) }) { Text("Intercambiar") }
                    TextButton(onClick = { onChange(null, null) }) { Text("Ver todas") }
                }
            }
            options()
            if (showMap && pickup != null && dropoff != null && authenticated) {
                RoadPreview(
                    origin = pickup, destination = dropoff, stops = stops, markers = markers,
                    onMarkerClick = onMarkerClick, mapHeight = 275.dp
                ) { result -> result?.let { onRoad(it.points) } }
            } else if (showMap) {
                val preview = pickup != null && dropoff != null && pickup.point != dropoff.point
                val empty = markers.isEmpty() && pickup == null && dropoff == null
                OneRouteMapView(
                    modifier = Modifier.fillMaxWidth().height(275.dp).clip(RoundedCornerShape(18.dp)),
                    origin = center,
                    destination = dropoff?.point,
                    geometry = if (preview) null else emptyList(),
                    showRoute = preview,
                    interactive = true,
                    pickerMode = empty,
                    markers = if (preview || pickup == null && dropoff == null) markers else emptyList(),
                    onMarkerClick = onMarkerClick,
                    onRouteResolved = { if (it.fromNetwork) onRoad(it.points) }
                )
            }
            if (pickup == null || dropoff == null) {
                Text(
                    "Elige ambos puntos para buscar rutas cercanas en el mismo sentido.",
                    style = MaterialTheme.typography.bodySmall, color = TextSecondary
                )
            }
        }
    }
}
