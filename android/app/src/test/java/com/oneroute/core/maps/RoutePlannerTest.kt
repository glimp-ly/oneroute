package com.oneroute.core.maps

import com.google.gson.JsonParser
import com.oneroute.data.model.RouteStop
import com.oneroute.data.model.TripDraft
import com.oneroute.data.remote.routes.RouteRequestPassengerDto
import com.oneroute.data.remote.routes.buildCreateRouteRequest
import com.oneroute.data.remote.routes.buildCreateTripRequest
import com.oneroute.feature.publish.compatibleQueuePositions
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class RoutePlannerTest {
    @Test
    fun respectsLongitudeFirstAndRejectsBrokenLines() {
        fun line(coords: String) = JsonParser.parseString(
            """{"type":"LineString","coordinates":$coords}"""
        ).routePoints()
        val points = line("[[-79.84,-6.77],[-79.89,-6.8],[-79.934,-6.837]]")
        assertEquals(3, points.size)
        assertEquals(MapLatLng(-6.8, -79.89), points[1])
        assertTrue(line("[[-79.84,-6.77],[1,100],[-79.934,-6.837]]").isEmpty())
        assertTrue(line("[[0,0],null]").isEmpty())
        assertTrue(line("[[0,0]]").isEmpty())
    }

    @Test
    fun publishesSelectedStopsAndDetour() {
        val stops = listOf(RouteStop("Primera", MapLatLng(-6.78, -79.85)), RouteStop("Segunda", MapLatLng(-6.8, -79.89)))
        val draft = TripDraft(stops = stops, maxDetourKm = 2.5)
        assertEquals(stops.map { it.dto() }, buildCreateRouteRequest(draft)?.paradas)
        assertEquals(2.5, buildCreateTripRequest(draft, "r", "v", "hora").desvioMaximoKm!!, 0.0001)
    }

    @Test
    fun driverPreviewKeepsFifoSkippingOnlyIncompatibleGroups() {
        val queue = (6 downTo 1).map {
            RouteRequestPassengerDto(numeroOrden = it, estado = "esperando", desvioBaseKm = if (it == 2) 2.0 else 0.5)
        }
        assertEquals(listOf(1, 2, 3), compatibleQueuePositions(queue, 3, 2.0))
        assertEquals(listOf(1, 3, 4), compatibleQueuePositions(queue, 3, 1.5))
        assertEquals(emptyList<Int>(), compatibleQueuePositions(queue, 0, 2.0))
        val groups = queue.map { if (it.numeroOrden == 2) it.copy(asientosSolicitados = 3) else it }
        assertEquals(listOf(1, 3, 4), compatibleQueuePositions(groups, 3, 2.0))
    }
}
