package com.oneroute.data.remote.routes

import com.oneroute.core.maps.MapLatLng
import java.util.Locale
import java.util.PriorityQueue
import kotlin.math.cos

private const val MAX_DRIVER_POINTS = 80

/** Douglas-Peucker con límite de puntos para conservar las curvas al acotar la URL. */
internal fun encodeDriverPath(road: List<MapLatLng>): String? {
    if (road.size < 2) return null
    val scale = cos(Math.toRadians(road.first().lat))
    data class Bend(val from: Int, val to: Int, val index: Int, val error: Double)
    val candidates = PriorityQueue(compareByDescending<Bend> { it.error })
    fun addBend(from: Int, to: Int) {
        val start = road[from]
        val dx = (road[to].lng - start.lng) * scale
        val dy = road[to].lat - start.lat
        val lengthSquared = dx * dx + dy * dy
        var best = -1
        var error = 0.00001 * 0.00001 // Aproximadamente un metro.
        for (i in from + 1 until to) {
            val x = (road[i].lng - start.lng) * scale
            val y = road[i].lat - start.lat
            val t = if (lengthSquared == 0.0) 0.0 else ((x * dx + y * dy) / lengthSquared).coerceIn(0.0, 1.0)
            val ex = x - t * dx
            val ey = y - t * dy
            val distance = ex * ex + ey * ey
            if (distance > error) {
                error = distance
                best = i
            }
        }
        if (best >= 0) candidates.add(Bend(from, to, best, error))
    }
    val indices = sortedSetOf(0, road.lastIndex)
    addBend(0, road.lastIndex)
    while (indices.size < MAX_DRIVER_POINTS && candidates.isNotEmpty()) {
        val bend = candidates.remove()
        indices.add(bend.index)
        addBend(bend.from, bend.index)
        addBend(bend.index, bend.to)
    }
    return indices.joinToString(";") { i ->
        String.format(Locale.US, "%.5f,%.5f", road[i].lng, road[i].lat)
    }
}
