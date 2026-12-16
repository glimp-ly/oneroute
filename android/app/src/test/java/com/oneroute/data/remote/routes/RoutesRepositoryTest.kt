package com.oneroute.data.remote.routes

import com.google.gson.JsonParser
import com.oneroute.core.maps.MapLatLng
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

    @Test
    fun createRouteRequest_enviaSnakeCaseYParseaResumen() = runTest {
        server.enqueue(
            created(
                """
                {
                  "id": "sr-1",
                  "codigo": "SR-1001",
                  "creador_id": "pas-1",
                  "creador_nombre": "Sofia Morales",
                  "origen_nombre": "Plaza de Armas",
                  "destino_nombre": "Pimentel",
                  "origen": {"lat": -6.7714, "lng": -79.8409, "nombre": "Plaza de Armas"},
                  "destino": {"lat": -6.8370, "lng": -79.9340, "nombre": "Pimentel"},
                  "distancia_base_km": 12.4,
                  "distancia_actual_km": 13.1,
                  "desvio_maximo_km": 1.5,
                  "observaciones": "Salida temprano",
                  "estado": "abierta",
                  "total_esperando": 1,
                  "asientos_esperando": 2,
                  "mi_orden": 1,
                  "mi_estado": "esperando",
                  "geojson_actual": {"type": "LineString", "coordinates": [[-79.8409, -6.7714], [-79.9340, -6.8370]]},
                  "pasajeros": [
                    {
                      "id": "srp-1",
                      "pasajero_id": "pas-1",
                      "nombre": "Sofia Morales",
                      "numero_orden": 1,
                      "es_creador": true,
                      "asientos_solicitados": 2,
                      "nombre_recogida": "Plaza de Armas",
                      "nombre_destino": "Pimentel",
                      "fraccion_ruta": 0.0,
                      "desvio_base_km": 0.0,
                      "estado": "esperando",
                      "created_at": "2026-12-09T10:00:00Z"
                    }
                  ],
                  "created_at": "2026-12-09T10:00:00Z",
                  "updated_at": "2026-12-09T10:00:00Z"
                }
                """.trimIndent()
            )
        )

        val result = repo.createRouteRequest(
            CreatePassengerRouteRequestDto(
                origen = PointDto(-6.7714, -79.8409, "Plaza de Armas"),
                destino = PointDto(-6.8370, -79.9340, "Pimentel"),
                asientos = 2,
                desvioMaximoKm = 1.5,
                observaciones = "Salida temprano"
            )
        )

        if (result !is ApiResult.Success) fail("se esperaba Success y llego $result")
        result as ApiResult.Success
        assertEquals("sr-1", result.data.id)
        assertEquals("SR-1001", result.data.codigo)
        assertEquals(1, result.data.miOrden)
        assertEquals("esperando", result.data.miEstado)
        assertEquals(1, result.data.pasajeros.size)
        assertTrue(result.data.geojsonActual != null)

        val req = server.takeRequest()
        assertEquals("POST", req.method)
        assertEquals("/api/v1/route-requests", req.path)
        val json = JsonParser.parseString(req.body.readUtf8()).asJsonObject
        val allowed = setOf(
            "origen", "destino", "asientos", "metodo_pago", "desvio_maximo_km",
            "punto_modificacion", "salida_deseada_at", "observaciones"
        )
        assertTrue("campos desconocidos: ${json.keySet() - allowed}", allowed.containsAll(json.keySet()))
        assertEquals(2, json.get("asientos").asInt)
        assertEquals("efectivo", json.get("metodo_pago").asString)
        assertEquals(1.5, json.get("desvio_maximo_km").asDouble, 0.001)
        assertEquals("Salida temprano", json.get("observaciones").asString)
    }

    @Test
    fun joinRouteRequest_enviaPuntoModificacionYParseaCola() = runTest {
        server.enqueue(
            ok(
                """
                {
                  "id": "sr-1",
                  "codigo": "SR-1001",
                  "estado": "abierta",
                  "total_esperando": 2,
                  "asientos_esperando": 3,
                  "mi_orden": 2,
                  "mi_estado": "esperando",
                  "pasajeros": [
                    {"id": "srp-1", "pasajero_id": "pas-1", "nombre": "Sofia", "numero_orden": 1, "es_creador": true, "asientos_solicitados": 2, "desvio_base_km": 0.0, "estado": "esperando"},
                    {"id": "srp-2", "pasajero_id": "pas-2", "nombre": "Carlos", "numero_orden": 2, "es_creador": false, "asientos_solicitados": 1, "nombre_modificacion": "Ovalo Pinzon", "desvio_base_km": 0.8, "estado": "esperando"}
                  ]
                }
                """.trimIndent()
            )
        )

        val result = repo.joinRouteRequest(
            routeRequestId = "sr-1",
            request = JoinRouteRequestDto(
                asientos = 1,
                puntoModificacion = PointDto(-6.7812, -79.8461, "Ovalo Pinzon")
            )
        )

        if (result !is ApiResult.Success) fail("se esperaba Success y llego $result")
        result as ApiResult.Success
        assertEquals(2, result.data.miOrden)
        assertEquals(2, result.data.totalEsperando)
        assertEquals(0.8, result.data.pasajeros[1].desvioBaseKm, 0.001)

        val req = server.takeRequest()
        assertEquals("POST", req.method)
        assertEquals("/api/v1/route-requests/sr-1/join", req.path)
        val json = JsonParser.parseString(req.body.readUtf8()).asJsonObject
        val allowed = setOf("asientos", "metodo_pago", "punto_recogida", "punto_destino", "punto_modificacion")
        assertTrue("campos desconocidos: ${json.keySet() - allowed}", allowed.containsAll(json.keySet()))
        assertEquals(1, json.get("asientos").asInt)
        assertEquals("efectivo", json.get("metodo_pago").asString)
        assertEquals("Ovalo Pinzon", json.getAsJsonObject("punto_modificacion").get("nombre").asString)
    }

    @Test
    fun leaveRouteRequest_usaDeleteYParseaResumen() = runTest {
        server.enqueue(
            ok(
                """
                {
                  "id": "sr-1",
                  "codigo": "SR-1001",
                  "estado": "abierta",
                  "total_esperando": 1,
                  "asientos_esperando": 2,
                  "mi_orden": null,
                  "mi_estado": null,
                  "pasajeros": []
                }
                """.trimIndent()
            )
        )

        val result = repo.leaveRouteRequest("sr-1")

        if (result !is ApiResult.Success) fail("se esperaba Success y llego $result")
        result as ApiResult.Success
        assertEquals(1, result.data.totalEsperando)
        assertEquals(null, result.data.miOrden)

        val req = server.takeRequest()
        assertEquals("DELETE", req.method)
        assertEquals("/api/v1/route-requests/sr-1/leave", req.path)
    }

    @Test
    fun acceptRouteRequest_enviaVehiculoYParseaAceptadosYOmitidos() = runTest {
        server.enqueue(
            ok(
                """
                {
                  "viaje_id": "viaje-99",
                  "codigo_viaje": "VJ-9901",
                  "solicitud_ruta_id": "sr-1",
                  "estado_solicitud_ruta": "abierta",
                  "asientos_tomados": 2,
                  "pasajeros_aceptados": [
                    {"id": "srp-1", "pasajero_id": "pas-1", "nombre": "Sofia", "numero_orden": 1, "asientos_solicitados": 2, "desvio_base_km": 0.0, "estado": "aceptado", "viaje_id": "viaje-99", "reserva_id": "res-1"}
                  ],
                  "pasajeros_omitidos": [
                    {"id": "srp-2", "pasajero_id": "pas-2", "nombre": "Luis", "numero_orden": 2, "asientos_solicitados": 1, "desvio_base_km": 3.2, "estado": "esperando"}
                  ],
                  "pasajeros_restantes": 1,
                  "total_esperando_restante": 1,
                  "geojson_operativa": {"type": "LineString", "coordinates": [[-79.8409, -6.7714], [-79.9340, -6.8370]]}
                }
                """.trimIndent()
            )
        )

        val result = repo.acceptRouteRequest(
            routeRequestId = "sr-1",
            request = AcceptRouteRequestDto(
                vehiculoId = "veh-aprobado",
                capacidadDisponible = 3,
                desvioMaximoKm = 1.5,
                tipoTarifa = "por_km",
                tarifaKm = 2.0,
                observaciones = "Punto de encuentro puntual"
            )
        )

        if (result !is ApiResult.Success) fail("se esperaba Success y llego $result")
        result as ApiResult.Success
        assertEquals("viaje-99", result.data.viajeId)
        assertEquals("VJ-9901", result.data.codigoViaje)
        assertEquals(2, result.data.asientosTomados)
        assertEquals(1, result.data.pasajerosAceptados.size)
        assertEquals(1, result.data.pasajerosOmitidos.size)
        assertEquals(1, result.data.totalEsperandoRestante)
        assertTrue(result.data.geojsonOperativa != null)

        val req = server.takeRequest()
        assertEquals("POST", req.method)
        assertEquals("/api/v1/route-requests/sr-1/accept", req.path)
        val json = JsonParser.parseString(req.body.readUtf8()).asJsonObject
        val allowed = setOf(
            "vehiculo_id", "capacidad_disponible", "desvio_maximo_km",
            "tipo_tarifa", "tarifa_km", "precio_asiento", "salida_programada_at",
            "equipaje_permitido", "observaciones"
        )
        assertTrue("campos desconocidos: ${json.keySet() - allowed}", allowed.containsAll(json.keySet()))
        assertEquals("veh-aprobado", json.get("vehiculo_id").asString)
        assertEquals(3, json.get("capacidad_disponible").asInt)
        assertEquals("por_km", json.get("tipo_tarifa").asString)
        assertEquals(2.0, json.get("tarifa_km").asDouble, 0.001)
    }

    @Test
    fun listRouteRequests_enviaQueryMineYParseaLista() = runTest {
        server.enqueue(
            ok("""[{"id": "sr-1", "codigo": "SR-1001", "origen_nombre": "Plaza de Armas", "destino_nombre": "Pimentel", "estado": "abierta"}]""")
        )

        val result = repo.listRouteRequests(mine = true)

        if (result !is ApiResult.Success) fail("se esperaba Success y llego $result")
        result as ApiResult.Success
        assertEquals(1, result.data.size)
        assertEquals("sr-1", result.data.first().id)

        val req = server.takeRequest()
        assertEquals("GET", req.method)
        assertEquals("/api/v1/route-requests?mine=true", req.path)
    }

    @Test
    fun driverRouteUsesLongitudeFirstAndKeepsTurnsAndEndpoints() = runTest {
        val road = (0..100).map { MapLatLng(-6.77, -79.84 - it * .0001) } +
            (1..90).map { MapLatLng(-6.77 - it * .0001, -79.85) }
        server.enqueue(ok("[]"))
        repo.listRouteRequests(driverPath = road, radiusKm = 1.5)
        val uri = server.takeRequest().requestUrl!!
        val points = uri.queryParameter("driver_path")!!.split(';')
        assertTrue(points.size in 3..80)
        assertEquals("-79.84000,-6.77000", points.first())
        assertTrue("-79.85000,-6.77000" in points)
        assertEquals("-79.85000,-6.77900", points.last())
        assertEquals("1.5", uri.queryParameter("radius_km"))
    }
}
