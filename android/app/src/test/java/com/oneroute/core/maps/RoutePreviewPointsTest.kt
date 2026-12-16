package com.oneroute.core.maps

import com.oneroute.data.model.RouteStop
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class RoutePreviewPointsTest {
    private val pickup = RouteStop("Salida", MapLatLng(-6.7714, -79.8409))
    private val middle = RouteStop("Parada", MapLatLng(-6.80, -79.89))
    private val dropoff = RouteStop("Destino", MapLatLng(-6.837, -79.934))

    @Test
    fun skipsIdenticalEndsAndAdjacentDuplicateStops() {
        assertNull(previewRequest(pickup, pickup.copy(name = "Mismo lugar"), emptyList()))
        val request = previewRequest(pickup, dropoff, listOf(pickup, middle, middle, dropoff))
        assertEquals(listOf(middle.dto()), request?.waypoints)
    }

    @Test
    fun keepsTheSequenceOfIntentionalReturns() {
        val detour = RouteStop("Vuelta", MapLatLng(-6.81, -79.90))
        val request = previewRequest(pickup, dropoff, listOf(middle, detour, middle))
        assertEquals(listOf(middle.dto(), detour.dto(), middle.dto()), request?.waypoints)
    }
}
