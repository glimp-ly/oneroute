package com.oneroute.data.remote.routes

import com.google.gson.JsonParser
import com.oneroute.core.network.ApiResult
import com.oneroute.core.network.InMemoryTokenStore
import com.oneroute.core.network.NetworkModule
import com.oneroute.data.model.TripDraft
import kotlinx.coroutines.test.runTest
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test
import java.time.ZoneId
import java.time.ZonedDateTime

class RoutesRepositoryTest {
    private lateinit var server: MockWebServer
    private lateinit var repo: RoutesRepository

    private val ahora = ZonedDateTime.of(2026, 12, 2, 10, 0, 0, 0, ZoneId.of(LIMA_ZONE))

    @Before
    fun setUp() {
        server = MockWebServer()
        server.start()
        val network = NetworkModule(
            baseUrl = server.url("/api/v1/").toString(),
            wsUrl = "ws://localhost/api/v1/ws",
            tokenStore = InMemoryTokenStore(),
            enableLogging = false
        )
        repo = RoutesRepository(api = network.createService(), gson = network.gson, now = { ahora })
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    private fun ok(data: String) = MockResponse().setResponseCode(200).setBody(
        """{"success": true, "data": $data, "meta": null, "error": null}"""
    )

    private fun created(data: String) = MockResponse().setResponseCode(201).setBody(
        """{"success": true, "data": $data, "meta": null, "error": null}"""
    )

    private fun error(status: Int, code: String, message: String) = MockResponse().setResponseCode(status).setBody(
        """{"success": false, "data": null, "meta": null, "error": {"code": "$code", "message": "$message"}}"""
    )

    private val driverStatusConVehiculos = """
        {"id": "perfil-1", "estado": "aprobado", "vehiculos": [
          {"id": "veh-pendiente", "placa": "XYZ-111", "marca": "Kia", "modelo": "Rio", "capacidad_pasajeros": 4, "estado": "pendiente"},
          {"id": "veh-aprobado", "placa": "ABC-782", "marca": "Toyota", "modelo": "Yaris", "capacidad_pasajeros": 4, "estado": "aprobado"}
        ]}
    """.trimIndent()

    // Escenario 3: publica en 3 llamadas, en orden y con el JSON que espera Go.
    @Test
    fun publishTrip_usaElVehiculoAprobadoYEnviaElJsonExacto() = runTest {
        server.enqueue(ok(driverStatusConVehiculos))
        server.enqueue(created("""{"id": "ruta-1", "nombre": "Chiclayo - Pimentel", "distancia_km": 15.77, "duracion_min": 21, "puntos": []}"""))
        server.enqueue(created("""{"id": "viaje-1", "codigo": "7DBC9DD1E814", "estado": "publicado", "tarifa_km": 0.51, "capacidad_total": 3}"""))

        val result = repo.publishTrip(TripDraft(seats = 3, pricePerSeat = 8))

        if (result !is ApiResult.Success) fail("se esperaba Success y llego $result")
        result as ApiResult.Success
        assertEquals("7DBC9DD1E814", result.data.trip.codigo)
        assertEquals("ruta-1", result.data.route.id)

        val status = server.takeRequest()
        assertEquals("GET", status.method)
        assertEquals("/api/v1/driver/status", status.path)

        val ruta = server.takeRequest()
        assertEquals("POST", ruta.method)
        assertEquals("/api/v1/routes", ruta.path)
        val rutaJson = JsonParser.parseString(ruta.body.readUtf8()).asJsonObject
        assertEquals(setOf("nombre", "origen", "destino"), rutaJson.keySet())
        assertEquals(setOf("lat", "lng", "nombre"), rutaJson.getAsJsonObject("origen").keySet())

        val viaje = server.takeRequest()
        assertEquals("POST", viaje.method)
        assertEquals("/api/v1/trips", viaje.path)
        val viajeJson = JsonParser.parseString(viaje.body.readUtf8()).asJsonObject
        // Solo campos que existen en CreateTripRequest de dto.go (DisallowUnknownFields).
        val permitidos = setOf(
            "ruta_id", "vehiculo_id", "salida_programada_at", "capacidad_total", "tipo_tarifa",
            "precio_asiento_completo", "tarifa_km", "desvio_maximo_km", "equipaje_permitido",
            "reglas_abordo", "acepta_reservas", "aceptacion_automatica", "observaciones"
        )
        assertTrue("campos desconocidos: ${viajeJson.keySet() - permitidos}", permitidos.containsAll(viajeJson.keySet()))
        assertEquals("ruta-1", viajeJson.get("ruta_id").asString)
        assertEquals("veh-aprobado", viajeJson.get("vehiculo_id").asString)
        assertEquals("2026-12-02T18:30:00-05:00", viajeJson.get("salida_programada_at").asString)
        assertEquals("por_asiento", viajeJson.get("tipo_tarifa").asString)
        assertFalse("tarifa_km la calcula el backend", viajeJson.has("tarifa_km"))
    }

    // Escenario 2: sin coordenadas no se llama al backend.
    @Test
    fun publishTrip_sinCoordenadasNoLlamaAlBackend() = runTest {
        val result = repo.publishTrip(TripDraft(destination = "Escrito a mano", destinationLat = null, destinationLng = null))

        if (result !is ApiResult.Failure) fail("se esperaba Failure y llego $result")
        result as ApiResult.Failure
        assertEquals("ROUTE_POINTS_MISSING", result.error.code)
        assertTrue(result.error.message.contains("destino"))
        assertEquals(0, server.requestCount)
    }

    @Test
    fun publishTrip_sinVehiculoAprobadoNoCreaLaRuta() = runTest {
        server.enqueue(ok("""{"id": "perfil-1", "estado": "aprobado", "vehiculos": []}"""))

        val result = repo.publishTrip(TripDraft())

        if (result !is ApiResult.Failure) fail("se esperaba Failure y llego $result")
        result as ApiResult.Failure
        assertEquals("NO_APPROVED_VEHICLE", result.error.code)
        assertEquals("solo debio consultarse driver/status", 1, server.requestCount)
    }

    // Escenario 4: los errores de negocio llegan con mensaje en espanol.
    @Test
    fun publishTrip_conViajeActivoDevuelveElMensajeDelContrato() = runTest {
        server.enqueue(ok(driverStatusConVehiculos))
        server.enqueue(created("""{"id": "ruta-1", "distancia_km": 15.77}"""))
        server.enqueue(error(409, "ACTIVE_TRIP_LIMIT", "Ya tienes un viaje activo."))

        val result = repo.publishTrip(TripDraft())

        if (result !is ApiResult.Failure) fail("se esperaba Failure y llego $result")
        result as ApiResult.Failure
        assertEquals("ACTIVE_TRIP_LIMIT", result.error.code)
        assertEquals("Ya tienes un viaje publicado o en curso.", result.error.message)
    }

    @Test
    fun previewRoute_enviaOrigenYDestinoDelBorrador() = runTest {
        server.enqueue(ok("""{"distancia_km": 13.82, "duracion_min": 18}"""))

        val result = repo.previewRoute(TripDraft())

        if (result !is ApiResult.Success) fail("se esperaba Success y llego $result")
        result as ApiResult.Success
        assertEquals(13.82, result.data.distanciaKm, 0.0)
        assertEquals(18, result.data.duracionMin)

        val request = server.takeRequest()
        assertEquals("/api/v1/routes/preview", request.path)
        val json = JsonParser.parseString(request.body.readUtf8()).asJsonObject
        assertEquals(setOf("origen", "destino"), json.keySet())
    }

    // Problema 2: una salida que ya paso se avisa con un mensaje claro y sin
    // llamar al backend (que solo responderia un error de validacion generico).
    @Test
    fun publishTrip_conSalidaYaPasadaNoLlamaAlBackend() = runTest {
        // El reloj de la prueba marca las 10:00 en Lima.
        val result = repo.publishTrip(TripDraft(dateLabel = "Hoy", time = "08:00"))

        if (result !is ApiResult.Failure) fail("se esperaba Failure y llego $result")
        result as ApiResult.Failure
        assertEquals("DEPARTURE_IN_PAST", result.error.code)
        assertTrue(result.error.message.contains("hora"))
        assertEquals(0, server.requestCount)
    }
}
