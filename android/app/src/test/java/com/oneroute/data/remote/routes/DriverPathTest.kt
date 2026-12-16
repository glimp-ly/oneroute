package com.oneroute.data.remote.routes

import com.oneroute.core.maps.MapLatLng
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

class DriverPathTest {

    @Test
    fun returnsNullWhenRoadHasFewerThanTwoPoints() {
        assertNull(encodeDriverPath(emptyList()))
        assertNull(encodeDriverPath(listOf(MapLatLng(-6.7714, -79.8409))))
    }

    @Test
    fun simplifiesCollinearAndDuplicatePointsToEndpoints() {
        val collinear = listOf(
            MapLatLng(-6.7700, -79.8400),
            MapLatLng(-6.7700, -79.8500),
            MapLatLng(-6.7700, -79.8600),
            MapLatLng(-6.7700, -79.8700)
        )
        assertEquals("-79.84000,-6.77000;-79.87000,-6.77000", encodeDriverPath(collinear))

        val withDuplicates = listOf(
            MapLatLng(-6.7700, -79.8400),
            MapLatLng(-6.7700, -79.8400),
            MapLatLng(-6.7900, -79.8700),
            MapLatLng(-6.7900, -79.8700)
        )
        assertEquals("-79.84000,-6.77000;-79.87000,-6.79000", encodeDriverPath(withDuplicates))

        val allIdentical = listOf(
            MapLatLng(-6.7700, -79.8400),
            MapLatLng(-6.7700, -79.8400),
            MapLatLng(-6.7700, -79.8400)
        )
        assertEquals("-79.84000,-6.77000;-79.84000,-6.77000", encodeDriverPath(allIdentical))
    }

    @Test
    fun capsEncodedPathAtEightyPointsWhilePreservingEndpoints() {
        val denseCurve = (0 until 200).map { idx ->
            val latOffset = if (idx % 2 == 0) 0.0 else 0.01
            MapLatLng(-6.7700 + latOffset, -79.8400 - idx * 0.001)
        }

        val encoded = encodeDriverPath(denseCurve)
        assertNotNull(encoded)
        val parts = encoded!!.split(";")
        assertEquals(80, parts.size)
        assertEquals("-79.84000,-6.77000", parts.first())
        assertEquals("-80.03900,-6.76000", parts.last())
    }
}
