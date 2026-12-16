package com.oneroute.data.remote.tracking

import com.google.gson.Gson
import com.google.gson.JsonParser
import com.google.gson.reflect.TypeToken
import com.oneroute.core.network.ApiResponse
import com.oneroute.core.network.ApiResult
import kotlinx.coroutines.test.runTest
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import retrofit2.Retrofit
import retrofit2.converter.gson.GsonConverterFactory
import java.time.OffsetDateTime
import java.util.UUID

class TrackingRemoteDtosTest {
    private val gson = Gson()

    @Test
    fun gpsPoint_defaultsGenerateUuidAndIsoOffsetTimestamp() {
        val point = GpsPointDto(lat = -12.11, lng = -77.03)

        val parsedUuid = UUID.fromString(point.clientEventId)
        assertEquals(parsedUuid.toString(), point.clientEventId)
        val recordedAt = OffsetDateTime.parse(point.registradoAt)
        assertEquals(-5 * 3600, recordedAt.offset.totalSeconds)

        val json = JsonParser.parseString(gson.toJson(point)).asJsonObject
        assertTrue(json.has("client_event_id"))
        assertTrue(json.has("registrado_at"))
        assertEquals(-12.11, json.get("lat").asDouble, 0.0001)
        assertEquals(-77.03, json.get("lng").asDouble, 0.0001)
        assertFalse(json.has("precision_metros"))
        assertFalse(json.has("velocidad_kmh"))
    }

    @Test
    fun gpsPoints_generateIndependentClientEventIdsForOfflineBatches() {
        val first = GpsPointDto(lat = -12.11, lng = -77.03)
        val second = GpsPointDto(lat = -12.12, lng = -77.04)

        assertNotEquals(first.clientEventId, second.clientEventId)
        assertNotEquals(first.registradoAt.orEmpty(), "")
        val batchJson = JsonParser.parseString(gson.toJson(SendGpsRequestDto(listOf(first, second))))
        val points = batchJson.asJsonObject.getAsJsonArray("puntos")
        assertEquals(2, points.size())
        assertEquals(first.clientEventId, points[0].asJsonObject.get("client_event_id").asString)
        assertEquals(second.clientEventId, points[1].asJsonObject.get("client_event_id").asString)
    }

    @Test
    fun gpsBatchEnvelope_mapsSnakeCaseAndBuildsSnapshot() {
        val raw = """
            {
              "success": true,
              "data": {
                "recibidos": 2,
                "insertados": 1,
                "duplicados": 1,
                "ultima_ubicacion": {
                  "lat": -12.0921,
                  "lng": -77.0289,
                  "fraccion_avance": 0.68,
                  "registrado_at": "2026-12-04T15:10:00-05:00"
                },
                "gps_confiable": true
              }
            }
        """.trimIndent()
        val type = TypeToken.getParameterized(
            ApiResponse::class.java,
            GpsBatchResponseDto::class.java
        ).type

        val envelope = gson.fromJson<ApiResponse<GpsBatchResponseDto>>(raw, type)
        assertTrue(envelope.success)
        val data = envelope.data
        assertNotNull(data)
        assertEquals(2, data!!.recibidos)
        assertEquals(1, data.insertados)
        assertEquals(1, data.duplicados)

        val snapshot = data.toSnapshot()
        assertNotNull(snapshot)
        assertEquals(-12.0921, snapshot!!.lat, 0.0001)
        assertEquals(-77.0289, snapshot.lng, 0.0001)
        assertEquals(0.68, snapshot.fraccionAvance, 0.0001)
        assertTrue(snapshot.gpsConfiable)
        assertEquals("2026-12-04T15:10:00-05:00", snapshot.registradoAt)
    }

    @Test
    fun rateRequest_usesSnakeCaseFieldsAndOmitsTipFields() {
        val request = RateReservationRequestDto(
            puntuacion = 5,
            etiquetas = listOf("Conduccion segura", "Muy puntual"),
            comentario = "Viaje tranquilo",
            esAnonima = true
        )

        UUID.fromString(request.clientEventId)
        val json = JsonParser.parseString(gson.toJson(request)).asJsonObject
        assertEquals(5, json.get("puntuacion").asInt)
        assertEquals(2, json.getAsJsonArray("etiquetas").size())
        assertTrue(json.get("es_anonima").asBoolean)
        assertFalse(json.has("propina_monto"))
        assertFalse(json.has("propina_metodo"))
        assertEquals(request.clientEventId, json.get("client_event_id").asString)
    }

    @Test
    fun trackingRepository_rateReservation_alwaysOmitsTipFieldsInPayload() = runTest {
        val server = MockWebServer()
        server.start()
        try {
            server.enqueue(
                MockResponse().setResponseCode(200).setBody(
                    """{"success":true,"data":{"calificacion_id":"cal-1","publicada":true,"estado":"publicada"}}"""
                )
            )
            val retrofit = Retrofit.Builder()
                .baseUrl(server.url("/api/v1/"))
                .addConverterFactory(GsonConverterFactory.create(gson))
                .build()
            val repo = TrackingRepository(retrofit.create(TrackingApi::class.java), gson)

            val result = repo.rateReservation(
                reservationId = "res-9",
                puntuacion = 5,
                etiquetas = listOf("Puntual"),
                comentario = "Excelente",
                esAnonima = false,
                propinaMonto = 10.0
            )
            assertTrue(result is ApiResult.Success)

            val recorded = server.takeRequest()
            assertEquals("/api/v1/reservations/res-9/rate", recorded.path)
            val bodyJson = JsonParser.parseString(recorded.body.readUtf8()).asJsonObject
            assertEquals(5, bodyJson.get("puntuacion").asInt)
            assertFalse(bodyJson.has("propina_monto"))
            assertFalse(bodyJson.has("propina_metodo"))
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun trackingLinkAndPublicTracking_mapSnakeCaseFields() {
        val link = gson.fromJson(
            """
            {
              "id": "link-1",
              "url": "https://oneroute.pe/seguir/rt-1234",
              "token": "token-secreto",
              "expira_at": "2026-12-04T16:00:00-05:00",
              "activo": true
            }
            """.trimIndent(),
            TrackingLinkResponseDto::class.java
        )
        assertEquals("link-1", link.id)
        assertEquals("https://oneroute.pe/seguir/rt-1234", link.url)
        assertTrue(link.activo)

        val public = gson.fromJson(
            """
            {
              "viaje_id": "trip-1",
              "codigo": "RT8492",
              "estado": "en_curso",
              "lat": -12.09,
              "lng": -77.03,
              "fraccion_avance": 0.5,
              "gps_confiable": false,
              "actualizado_at": "2026-12-04T15:12:00-05:00",
              "activo": true
            }
            """.trimIndent(),
            PublicTrackingResponseDto::class.java
        )
        assertEquals("trip-1", public.viajeId)
        assertEquals("RT8492", public.codigo)
        assertEquals(0.5, public.fraccionAvance, 0.0001)
        assertFalse(public.gpsConfiable)
    }
}
