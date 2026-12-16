package com.oneroute.core.maps

import kotlinx.coroutines.test.runTest
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class PublicMapsClientTest {
    private lateinit var server: MockWebServer
    private lateinit var client: PublicMapsClient

    @Before
    fun setUp() {
        server = MockWebServer()
        server.start()
        val baseUrl = server.url("/").toString().trimEnd('/')
        val okHttp = OkHttpClient.Builder()
            .addInterceptor { chain ->
                val req = chain.request().newBuilder()
                    .header("User-Agent", "OneRouteAndroid/1.0 (https://oneroute.pe)")
                    .build()
                chain.proceed(req)
            }
            .build()
        client = PublicMapsClient(
            client = okHttp,
            osrmBaseUrl = baseUrl,
            nominatimBaseUrl = baseUrl
        )
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    @Test
    fun fetchRoute_parsesOsrmGeoJsonDistanceAndDuration() = runTest {
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody(
                    """
                    {
                      "code": "Ok",
                      "routes": [
                        {
                          "distance": 4250.0,
                          "duration": 720.0,
                          "geometry": {
                            "type": "LineString",
                            "coordinates": [
                              [-77.0290, -12.1191],
                              [-77.0320, -12.1060],
                              [-77.0365, -12.0942]
                            ]
                          }
                        }
                      ]
                    }
                    """.trimIndent()
                )
        )

        val origin = MapLatLng(-12.1191, -77.0290)
        val destination = MapLatLng(-12.0942, -77.0365)
        val result = client.fetchRoute(origin, destination)

        assertTrue(result.fromNetwork)
        assertEquals(4.3, result.distanceKm, 0.05)
        assertEquals(12, result.durationMin)
        assertEquals(3, result.points.size)
        assertEquals(-12.1191, result.points.first().lat, 0.0001)
        assertEquals(-77.0290, result.points.first().lng, 0.0001)

        val recorded = server.takeRequest()
        assertEquals("full", recorded.requestUrl?.queryParameter("overview"))
        assertEquals("OneRouteAndroid/1.0 (https://oneroute.pe)", recorded.getHeader("User-Agent"))
        assertTrue(recorded.path.orEmpty().contains("/route/v1/driving/-77.029000,-12.119100;-77.036500,-12.094200"))
    }

    @Test
    fun fetchRoute_fallsBackToHaversineOnHttpError() = runTest {
        server.enqueue(MockResponse().setResponseCode(503))

        val origin = MapLatLng(-12.1191, -77.0290)
        val destination = MapLatLng(-12.0942, -77.0365)
        val result = client.fetchRoute(origin, destination)

        assertFalse(result.fromNetwork)
        assertEquals(3, result.points.size)
        assertTrue(result.distanceKm > 2.5)
        assertTrue(result.durationMin >= 3)
    }

    @Test
    fun reverseGeocode_parsesNominatimLimaAddress() = runTest {
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody(
                    """
                    {
                      "name": "Parque Kennedy",
                      "display_name": "Avenida Jose Larco 450, Miraflores, Lima, Peru",
                      "address": {
                        "road": "Av. Jose Larco",
                        "house_number": "450",
                        "suburb": "Miraflores",
                        "city": "Lima"
                      }
                    }
                    """.trimIndent()
                )
        )

        val place = client.reverseGeocode(MapLatLng(-12.1211, -77.0292))

        assertNotNull(place)
        assertEquals("Av. Jose Larco 450", place!!.shortAddress)
        assertEquals("Miraflores, Lima", place.detail)
    }

    @Test
    fun searchPlace_parsesNominatimSearchResult() = runTest {
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody(
                    """
                    [
                      {
                        "lat": "-12.0942",
                        "lon": "-77.0365",
                        "name": "Centro Empresarial",
                        "display_name": "Av. Camino Real 456, San Isidro, Lima, Peru",
                        "address": {
                          "road": "Av. Camino Real",
                          "house_number": "456",
                          "city_district": "San Isidro",
                          "city": "Lima"
                        }
                      }
                    ]
                    """.trimIndent()
                )
        )

        val place = client.searchPlace("Centro Empresarial San Isidro")

        assertNotNull(place)
        assertEquals("Av. Camino Real 456", place!!.shortAddress)
        assertEquals(-12.0942, place.point.lat, 0.0001)
        assertEquals(-77.0365, place.point.lng, 0.0001)

        val recorded = server.takeRequest()
        assertTrue(recorded.path.orEmpty().contains("countrycodes=pe"))
    }

    @Test
    fun interpolatePointAlongRoute_returnsEndpointsAndMidpoint() {
        val points = listOf(
            MapLatLng(-12.1200, -77.0300),
            MapLatLng(-12.1000, -77.0300),
            MapLatLng(-12.1000, -77.0500)
        )

        val start = interpolatePointAlongRoute(points, 0f)
        val end = interpolatePointAlongRoute(points, 1f)
        val mid = interpolatePointAlongRoute(points, 0.5f)

        assertEquals(-12.1200, start.lat, 0.0001)
        assertEquals(-77.0300, start.lng, 0.0001)
        assertEquals(-12.1000, end.lat, 0.0001)
        assertEquals(-77.0500, end.lng, 0.0001)
        assertTrue(mid.lat > -12.1200 && mid.lat <= -12.1000)
    }
}
