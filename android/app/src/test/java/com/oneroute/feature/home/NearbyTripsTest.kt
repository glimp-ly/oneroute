package com.oneroute.feature.home

import com.oneroute.core.maps.MapLatLng
import com.oneroute.data.model.AvailableTrip
import com.oneroute.data.model.Driver
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class NearbyTripsTest {
    private val a = MapLatLng(-6.77, -79.84)
    private val b = MapLatLng(-6.77, -79.94)

    // Dada una vía larga sin vértices intermedios, el marcador representa el punto de paso próximo.
    @Test fun markerFallsOnTheClosestSegment() {
        val pin = closestRoadPoint(listOf(a, a, b), MapLatLng(-6.773, -79.865))!!
        assertEquals(-6.77, pin.lat, 0.000001)
        assertEquals(-79.865, pin.lng, 0.000001)
        assertEquals(a, closestRoadPoint(listOf(a, b), MapLatLng(-6.77, -79.81)))
    }

    // Sin geometría no se agrega una posición ficticia.
    @Test fun noRoadHasNoMarker() {
        assertNull(closestRoadPoint(emptyList(), a))
        assertNull(closestRoadPoint(listOf(a), a))
        assertEquals(a, closestRoadPoint(listOf(a, b), null))
    }

    // Con plazas suficientes, el orden de cercanía del servidor prevalece sobre el precio.
    @Test fun proximityDoesNotReorderByPriceAndKeepsSeatLimits() {
        val near = AvailableTrip(
            "a", Driver("d", "Ana", 4.9, 10, "Auto", "Gris", "ABC"), "Hoy", "15:00",
            "16:00", "A", "", "B", "", 60, 10, 2, "", emptyList()
        )
        val cheap = near.copy(id = "b", price = 6)
        val trips = listOf(near.copy(id = "lleno", seatsLeft = 1), near, cheap)
        assertEquals(listOf(near, cheap), trips.searchResults(2, TripOrder.NEARBY))
        assertEquals(listOf(cheap, near), trips.searchResults(2, TripOrder.PRICE))
    }
}
