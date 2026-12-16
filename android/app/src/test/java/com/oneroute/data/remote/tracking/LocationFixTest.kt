package com.oneroute.data.remote.tracking

import android.location.LocationManager
import android.os.Build
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class LocationFixTest {
    private val now = 90_000_000_000L

    @Test
    fun acceptsARecentFixWithoutChangingLatitudeOrLongitude() {
        assertEquals(-6.7714 to -79.8409, freshCoordinates(-6.7714, -79.8409, now - 30_000_000_000L, now))
    }

    @Test
    fun rejectsStaleFutureAndInvalidFixes() {
        assertNull(freshCoordinates(-6.77, -79.84, now - 30_000_000_001L, now))
        assertNull(freshCoordinates(-6.77, -79.84, now + 1, now))
        assertNull(freshCoordinates(0.0, 0.0, now, now))
        assertNull(freshCoordinates(Double.NaN, -79.84, now, now))
        assertNull(freshCoordinates(-6.77, -181.0, now, now))
    }

    @Test
    fun ordersPlatformProvidersWithGpsFusedAndNetworkForPreciseApi31Plus() {
        val providers = platformLocationProviders(
            precise = true,
            sdkInt = Build.VERSION_CODES.S,
            isProviderEnabled = { true }
        )

        assertEquals(
            listOf(
                LocationManager.GPS_PROVIDER,
                LocationManager.FUSED_PROVIDER,
                LocationManager.NETWORK_PROVIDER
            ),
            providers
        )
    }

    @Test
    fun omitsFusedProviderBelowApi31AndOmitsGpsWhenNotPrecise() {
        val preS = platformLocationProviders(
            precise = true,
            sdkInt = Build.VERSION_CODES.R,
            isProviderEnabled = { true }
        )
        assertEquals(listOf(LocationManager.GPS_PROVIDER, LocationManager.NETWORK_PROVIDER), preS)

        val coarse = platformLocationProviders(
            precise = false,
            sdkInt = Build.VERSION_CODES.S,
            isProviderEnabled = { true }
        )
        assertEquals(listOf(LocationManager.FUSED_PROVIDER, LocationManager.NETWORK_PROVIDER), coarse)
    }

    @Test
    fun fallsBackFromGpsToFusedAndNetworkIndoors() = runTest {
        val visited = mutableListOf<String>()
        val providers = listOf(
            LocationManager.GPS_PROVIDER,
            LocationManager.FUSED_PROVIDER,
            LocationManager.NETWORK_PROVIDER
        )

        val result = resolvePlatformLocation(
            providers = providers,
            fetchCurrent = { provider ->
                visited.add("current:$provider")
                if (provider == LocationManager.NETWORK_PROVIDER) -12.1191 to -77.0290 else null
            },
            fetchLastKnown = { provider ->
                visited.add("last:$provider")
                null
            }
        )

        assertEquals(-12.1191 to -77.0290, result)
        assertEquals(
            listOf(
                "current:gps",
                "last:gps",
                "current:fused",
                "last:fused",
                "current:network"
            ),
            visited
        )
    }

    @Test
    fun usesLastKnownFallbackWhenCurrentTimesOutAndShortCircuitsRemainingProviders() = runTest {
        val visited = mutableListOf<String>()
        val providers = listOf(
            LocationManager.GPS_PROVIDER,
            LocationManager.FUSED_PROVIDER,
            LocationManager.NETWORK_PROVIDER
        )

        val result = resolvePlatformLocation(
            providers = providers,
            fetchCurrent = { provider ->
                visited.add("current:$provider")
                null
            },
            fetchLastKnown = { provider ->
                visited.add("last:$provider")
                if (provider == LocationManager.FUSED_PROVIDER) -12.0942 to -77.0365 else null
            }
        )

        assertEquals(-12.0942 to -77.0365, result)
        assertEquals(
            listOf("current:gps", "last:gps", "current:fused", "last:fused"),
            visited
        )
    }
}
