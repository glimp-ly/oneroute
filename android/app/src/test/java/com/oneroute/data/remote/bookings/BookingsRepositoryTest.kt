package com.oneroute.data.remote.bookings

import com.google.gson.Gson
import com.google.gson.JsonParser
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.network.ApiResult
import com.oneroute.core.network.InMemoryTokenStore
import com.oneroute.core.network.NetworkModule
import com.oneroute.core.network.TokenPair
import com.oneroute.data.model.HistoryStatus
import com.oneroute.data.model.RideRequestStatus
import kotlinx.coroutines.test.runTest
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class BookingsRepositoryTest {
    private lateinit var server: MockWebServer
    private lateinit var repo: BookingsRepository

    @Before
    fun setUp() {
        server = MockWebServer()
        server.start()
        val network = NetworkModule(
            baseUrl = server.url("/api/v1/").toString(),
            wsUrl = "ws://localhost/api/v1/ws",
            tokenStore = InMemoryTokenStore(TokenPair("acc-token", "ref-token")),
            enableLogging = false
        )
        repo = BookingsRepository(
            api = network.createService(),
            gson = network.gson
        )
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    @Test
    fun searchTrips_sendsSpatialQueryParamsAndMapsAvailableTrip() = runTest {
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                  "success": true,
                  "data": [
                    {
                      "viaje_id": "v-1",
                      "codigo": "RTDEV001",
                      "estado": "publicado",
                      "origen_nombre": "Ovalo de Miraflores",
                      "destino_nombre": "Centro Empresarial San Isidro",
                      "salida_programada_at": "2026-12-02T18:30:00-05:00",
                      "capacidad_total": 3,
                      "asientos_disponibles": 2,
                      "tipo_tarifa": "por_asiento",
                      "tarifa_km": 2.0,
                      "precio_asiento_completo": 24.0,
                      "precio_estimado_tramo": 24.0,
                      "distancia_tramo_km": 5.8,
                      "distancia_total_km": 5.8,
                      "desvio_recogida_km": 0.1,
                      "desvio_destino_km": 0.1,
                      "desvio_maximo_km": 1.5,
                      "acepta_reservas": true,
                      "aceptacion_automatica": true,
                      "gps_confiable": true,
                      "equipaje_permitido": "Mediano",
                      "conductor": {
                        "id": "drv-1",
                        "nombre": "Mateo Mendoza",
                        "rating": 4.95,
                        "total_viajes": 142,
                        "verificado": true
                      },
                      "vehiculo": {
                        "marca": "Volkswagen",
                        "modelo": "Jetta",
                        "color": "Azul Marino",
                        "placa": "ABC-782",
                        "capacidad": 4,
                        "comodidades": ["Aire Acondicionado"]
                      }
                    }
                  ],
                  "meta": {"page": 1, "limit": 20, "total": 1}
                }
                """.trimIndent()
            )
        )

        val res = repo.searchTrips(
            origin = LimaPlaceCatalog.defaultOrigin,
            destination = LimaPlaceCatalog.defaultDestination,
            seats = 2,
            dateIso = "2026-12-02"
        )

        assertTrue(res is ApiResult.Success)
        val trips = (res as ApiResult.Success).data
        assertEquals(1, trips.size)
        assertEquals("v-1", trips.first().id)
        assertEquals(24, trips.first().price)
        assertEquals(2, trips.first().seatsLeft)
        assertTrue(trips.first().autoAccept)

        val req = server.takeRequest()
        assertEquals("GET", req.method)
        assertTrue(req.path!!.contains("/api/v1/trips/search"))
        assertTrue(req.path!!.contains("origin_lat=-12.1191"))
        assertTrue(req.path!!.contains("seats=2"))
        assertTrue(req.path!!.contains("date=2026-12-02"))
    }

    @Test
    fun quoteAndCreateRequest_sendSnakeCasePayloadsAndHandleBusinessErrors() = runTest {
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """{"success":true,"data":{"viaje_id":"v-1","fraccion_recogida":0.0,"fraccion_destino":0.8,"desvio_recogida_km":0.1,"desvio_destino_km":0.2,"distancia_tramo_km":4.5,"asientos_disponibles":2,"precio_unitario":18.0,"precio_total":36.0,"moneda":"PEN","aceptacion_automatica":true}}"""
            )
        )
        server.enqueue(
            MockResponse().setResponseCode(409).setBody(
                """{"success":false,"error":{"code":"MAX_ATTEMPTS_REACHED","message":"Alcanzaste 3 intentos."}}"""
            )
        )

        val quote = repo.quoteTrip("v-1", LimaPlaceCatalog.defaultOrigin, LimaPlaceCatalog.defaultDestination, 2)
        assertTrue(quote is ApiResult.Success)
        assertEquals(36.0, (quote as ApiResult.Success).data.precioTotal, 0.001)

        val err = repo.createRequest("v-1", LimaPlaceCatalog.defaultOrigin, LimaPlaceCatalog.defaultDestination, 2)
        assertTrue(err is ApiResult.Failure)
        val failure = (err as ApiResult.Failure).error
        assertEquals(409, failure.httpStatus)
        assertEquals("MAX_ATTEMPTS_REACHED", failure.code)
        assertTrue(failure.message.contains("3 intentos"))
    }

    @Test
    fun confirmModifyAndMyBookings_parseAllModule3Responses() = runTest {
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """{"success":true,"data":{"reserva_id":"res-1","codigo":"RES001","viaje_id":"v-1","estado":"confirmada","asientos_reservados":1,"precio_total":24.0,"pasajero_confirmo_at":"2026-12-02T18:00:00Z","solicitudes_cerradas":1,"retenciones_cerradas":0}}"""
            )
        )
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """{"success":true,"data":{"reserva_id":"res-1","tipo_modificacion":"asientos","nombre_recogida":"Miraflores","nombre_destino":"San Isidro","asientos_reservados":1,"distancia_reservada_km":5.8,"precio_anterior":48.0,"precio_nuevo":24.0,"diferencia_precio":-24.0,"credito_diferido_24h":true,"reembolso_inmediato":false}}"""
            )
        )
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                  "success": true,
                  "data": {
                    "reservas": [
                      {
                        "id": "res-hold",
                        "codigo": "HOLD1",
                        "viaje_id": "v-2",
                        "codigo_viaje": "RT2",
                        "estado": "esperando_pasajero",
                        "estado_viaje": "publicado",
                        "salida_programada_at": "2026-12-02T19:00:00-05:00",
                        "nombre_recogida": "Miraflores",
                        "nombre_destino": "San Isidro",
                        "distancia_reservada_km": 5.8,
                        "asientos_reservados": 1,
                        "precio_total": 20.0,
                        "segundos_restantes": 45,
                        "cambios_recogida_usados": 0,
                        "cambios_destino_usados": 0,
                        "conductor": {"id": "d2", "nombre": "Ana", "rating": 4.9, "total_viajes": 10, "verificado": true},
                        "vehiculo_resumen": "Kia Rio • XYZ-123"
                      }
                    ],
                    "solicitudes_pendientes": [
                      {
                        "id": "sol-1",
                        "viaje_id": "v-3",
                        "codigo_viaje": "RT3",
                        "conductor_nombre": "Luis",
                        "origen_nombre": "Surco",
                        "destino_nombre": "San Isidro",
                        "nombre_recogida": "Higuereta",
                        "nombre_destino": "Rivera Navarrete",
                        "asientos_solicitados": 1,
                        "estado": "pendiente",
                        "intentos_consumidos": 1,
                        "max_intentos": 3,
                        "segundos_restantes": 52
                      }
                    ]
                  }
                }
                """.trimIndent()
            )
        )

        val confirmed = repo.confirmReservation("res-1")
        assertTrue(confirmed is ApiResult.Success)
        assertEquals("confirmada", (confirmed as ApiResult.Success).data.estado)

        val mod = repo.modifySeats("res-1", 1, "Cambio")
        assertTrue(mod is ApiResult.Success)
        assertTrue((mod as ApiResult.Success).data.creditoDiferido24h)

        val mine = repo.getMyBookings()
        assertTrue(mine is ApiResult.Success)
        val data = (mine as ApiResult.Success).data
        assertEquals(2, data.passengerRequests.size)
        assertEquals(RideRequestStatus.ACEPTADA_HOLD, data.passengerRequests[0].status)
        assertEquals(RideRequestStatus.PENDIENTE, data.passengerRequests[1].status)
    }

    @Test
    fun searchTrips_prefersPrecioUnitarioTramoOverEstimatedTotal() = runTest {
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                  "success": true,
                  "data": [
                    {
                      "viaje_id": "v-unit",
                      "codigo": "RTUNIT",
                      "estado": "publicado",
                      "origen_nombre": "Miraflores",
                      "destino_nombre": "San Isidro",
                      "salida_programada_at": "2026-12-02T18:30:00-05:00",
                      "capacidad_total": 3,
                      "asientos_disponibles": 3,
                      "precio_asiento_completo": 20.0,
                      "precio_unitario_tramo": 12.0,
                      "precio_estimado_tramo": 36.0,
                      "distancia_tramo_km": 4.0,
                      "distancia_total_km": 6.0
                    }
                  ]
                }
                """.trimIndent()
            )
        )

        val res = repo.searchTrips(seats = 3)
        assertTrue(res is ApiResult.Success)
        val trip = (res as ApiResult.Success).data.single()
        assertEquals(12, trip.price)
    }

    @Test
    fun getTripDetail_parsesDetailSegmentsAndAttempts() = runTest {
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                  "success": true,
                  "data": {
                    "viaje_id": "v-det",
                    "codigo": "RTDET1",
                    "estado": "publicado",
                    "origen_nombre": "Ovalo de Miraflores",
                    "destino_nombre": "Centro Empresarial San Isidro",
                    "salida_programada_at": "2026-12-02T18:30:00-05:00",
                    "capacidad_total": 4,
                    "asientos_disponibles": 2,
                    "tarifa_km": 2.0,
                    "precio_asiento_completo": 18.0,
                    "distancia_operativa_km": 6.5,
                    "acepta_reservas": true,
                    "aceptacion_automatica": false,
                    "gps_confiable": true,
                    "intentos_consumidos": 2,
                    "max_intentos": 3,
                    "paradas": [
                      {"id": "p1", "orden": 1, "tipo": "origen", "nombre": "Parque Kennedy", "lat": -12.1191, "lng": -77.0290}
                    ],
                    "segmentos": [
                      {"id": "s1", "orden": 1, "fraccion_inicio": 0.0, "fraccion_fin": 1.0, "distancia_km": 6.5, "capacidad": 4, "asientos_ocupados": 2, "asientos_disponibles": 2, "precio_por_asiento": 18.0}
                    ]
                  }
                }
                """.trimIndent()
            )
        )

        val res = repo.getTripDetail("v-det")
        assertTrue(res is ApiResult.Success)
        val detail = (res as ApiResult.Success).data
        assertEquals("v-det", detail.viajeId)
        assertEquals(2, detail.intentosConsumidos)
        assertEquals(1, detail.paradas.size)
        assertEquals(1, detail.segmentos.size)

        val req = server.takeRequest()
        assertEquals("GET", req.method)
        assertTrue(req.path!!.endsWith("/api/v1/trips/v-det"))
    }

    @Test
    fun cancelRequest_sendsDeleteAndParsesResponse() = runTest {
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """{"success":true,"data":{"id":"sol-9","estado":"cancelada","cuenta_para_limite":false,"intentos_consumidos":1}}"""
            )
        )

        val res = repo.cancelRequest("sol-9")
        assertTrue(res is ApiResult.Success)
        val body = (res as ApiResult.Success).data
        assertEquals("sol-9", body.id)
        assertEquals("cancelada", body.estado)
        assertFalse(body.cuentaParaLimite)
        assertEquals(1, body.intentosConsumidos)

        val req = server.takeRequest()
        assertEquals("DELETE", req.method)
        assertTrue(req.path!!.endsWith("/api/v1/requests/sol-9"))
    }

    @Test
    fun modifyPickupAndDestination_sendPointPayloadsAndParseResponses() = runTest {
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """{"success":true,"data":{"reserva_id":"res-1","tipo_modificacion":"recogida","nombre_recogida":"Av. Arequipa cdra. 35","nombre_destino":"San Isidro","asientos_reservados":1,"distancia_reservada_km":4.2,"precio_anterior":18.0,"precio_nuevo":18.0,"diferencia_precio":0.0,"credito_diferido_24h":false,"reembolso_inmediato":false}}"""
            )
        )
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """{"success":true,"data":{"reserva_id":"res-1","tipo_modificacion":"destino","nombre_recogida":"Av. Arequipa cdra. 35","nombre_destino":"Av. Rivera Navarrete","asientos_reservados":1,"distancia_reservada_km":3.0,"precio_anterior":18.0,"precio_nuevo":14.0,"diferencia_precio":-4.0,"credito_diferido_24h":false,"reembolso_inmediato":true}}"""
            )
        )

        val pickupPoint = LimaPlaceCatalog.resolveOrNull("Av. Arequipa cdra. 35")!!
        val pickupRes = repo.modifyPickup("res-1", pickupPoint, "Cambio de recogida")
        assertTrue(pickupRes is ApiResult.Success)
        assertEquals("recogida", (pickupRes as ApiResult.Success).data.tipoModificacion)

        val destPoint = LimaPlaceCatalog.resolveOrNull("Av. Rivera Navarrete")!!
        val destRes = repo.modifyDestination("res-1", destPoint, "Cambio de destino")
        assertTrue(destRes is ApiResult.Success)
        assertTrue((destRes as ApiResult.Success).data.reembolsoInmediato)
        assertEquals(-4.0, destRes.data.diferenciaPrecio, 0.001)

        val reqPickup = server.takeRequest()
        assertEquals("POST", reqPickup.method)
        assertTrue(reqPickup.path!!.endsWith("/api/v1/reservations/res-1/modify-pickup"))
        assertTrue(reqPickup.body.readUtf8().contains("Av. Arequipa cdra. 35"))

        val reqDest = server.takeRequest()
        assertEquals("POST", reqDest.method)
        assertTrue(reqDest.path!!.endsWith("/api/v1/reservations/res-1/modify-destination"))
        assertTrue(reqDest.body.readUtf8().contains("Av. Rivera Navarrete"))
    }

    @Test
    fun myBookings_mapsZeroSeconds_rejectedExpiredRequests_andHistoryTrips() = runTest {
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                  "success": true,
                  "data": {
                    "reservas": [
                      {
                        "id": "res-hold-0",
                        "solicitud_id": "sol-0",
                        "codigo": "HOLD0",
                        "viaje_id": "v-1",
                        "codigo_viaje": "RT1",
                        "estado": "esperando_pasajero",
                        "estado_viaje": "publicado",
                        "salida_programada_at": "2026-12-02T19:00:00-05:00",
                        "nombre_recogida": "Miraflores",
                        "nombre_destino": "San Isidro",
                        "distancia_reservada_km": 5.0,
                        "asientos_reservados": 1,
                        "precio_total": 15.0,
                        "segundos_restantes": 0,
                        "conductor": {"id": "d1", "nombre": "Carlos", "rating": 4.9, "total_viajes": 12, "verificado": true},
                        "vehiculo_resumen": "Toyota Yaris • ABC-111"
                      },
                      {
                        "id": "res-done",
                        "codigo": "DONE1",
                        "viaje_id": "v-2",
                        "codigo_viaje": "RT2",
                        "estado": "completada",
                        "estado_viaje": "completado",
                        "salida_programada_at": "2026-11-28T08:15:00-05:00",
                        "nombre_recogida": "Barranco",
                        "nombre_destino": "San Isidro",
                        "distancia_reservada_km": 6.0,
                        "asientos_reservados": 1,
                        "precio_total": 18.0,
                        "conductor": {"id": "d2", "nombre": "Lucia", "rating": 4.8, "total_viajes": 20, "verificado": true},
                        "vehiculo_resumen": "Kia Rio • XYZ-222"
                      },
                      {
                        "id": "res-cancel",
                        "codigo": "CANC1",
                        "viaje_id": "v-3",
                        "codigo_viaje": "RT3",
                        "estado": "cancelada",
                        "estado_viaje": "publicado",
                        "salida_programada_at": "2026-11-27T09:00:00-05:00",
                        "nombre_recogida": "Surco",
                        "nombre_destino": "Miraflores",
                        "distancia_reservada_km": 4.0,
                        "asientos_reservados": 1,
                        "precio_total": 12.0,
                        "conductor": {"id": "d3", "nombre": "Mario", "rating": 4.7, "total_viajes": 8, "verificado": true},
                        "vehiculo_resumen": "Hyundai Accent • DEF-333"
                      },
                      {
                        "id": "res-noshow",
                        "codigo": "NOSHOW1",
                        "viaje_id": "v-4",
                        "codigo_viaje": "RT4",
                        "estado": "no_show",
                        "estado_viaje": "en_curso",
                        "salida_programada_at": "2026-11-26T10:00:00-05:00",
                        "nombre_recogida": "San Miguel",
                        "nombre_destino": "Centro Civico",
                        "distancia_reservada_km": 5.0,
                        "asientos_reservados": 1,
                        "precio_total": 14.0,
                        "conductor": {"id": "d4", "nombre": "Elena", "rating": 4.9, "total_viajes": 15, "verificado": true},
                        "vehiculo_resumen": "Nissan Versa • GHI-444"
                      },
                      {
                        "id": "res-exp",
                        "codigo": "EXP1",
                        "viaje_id": "v-5",
                        "codigo_viaje": "RT5",
                        "estado": "expirada",
                        "estado_viaje": "publicado",
                        "salida_programada_at": "2026-11-25T11:00:00-05:00",
                        "nombre_recogida": "Larcomar",
                        "nombre_destino": "Jockey Plaza",
                        "distancia_reservada_km": 8.0,
                        "asientos_reservados": 1,
                        "precio_total": 20.0,
                        "conductor": {"id": "d5", "nombre": "Jorge", "rating": 4.6, "total_viajes": 5, "verificado": true},
                        "vehiculo_resumen": "Mazda 3 • JKL-555"
                      }
                    ],
                    "solicitudes_pendientes": [
                      {
                        "id": "sol-rej",
                        "viaje_id": "v-6",
                        "codigo_viaje": "RT6",
                        "conductor_nombre": "Pedro",
                        "origen_nombre": "Miraflores",
                        "destino_nombre": "San Isidro",
                        "nombre_recogida": "Parque Kennedy",
                        "nombre_destino": "Canaval",
                        "asientos_solicitados": 1,
                        "estado": "rechazada",
                        "intentos_consumidos": 2,
                        "max_intentos": 3,
                        "segundos_restantes": 0,
                        "motivo_respuesta": "Desvio muy largo"
                      },
                      {
                        "id": "sol-exp",
                        "viaje_id": "v-7",
                        "codigo_viaje": "RT7",
                        "conductor_nombre": "Sofia",
                        "origen_nombre": "Barranco",
                        "destino_nombre": "Surco",
                        "nombre_recogida": "Plaza Barranco",
                        "nombre_destino": "Ovalo Higuereta",
                        "asientos_solicitados": 1,
                        "estado": "expirada",
                        "intentos_consumidos": 1,
                        "max_intentos": 3,
                        "segundos_restantes": 0,
                        "motivo_respuesta": "Sin respuesta a tiempo"
                      }
                    ]
                  }
                }
                """.trimIndent()
            )
        )

        val res = repo.getMyBookings()
        assertTrue(res is ApiResult.Success)
        val data = (res as ApiResult.Success).data

        assertEquals(0, data.scheduledTrips.size)
        assertEquals(3, data.passengerRequests.size)

        val hold = data.passengerRequests[0]
        assertEquals(RideRequestStatus.ACEPTADA_HOLD, hold.status)
        assertEquals(0, hold.remainingSeconds)

        val rejected = data.passengerRequests[1]
        assertEquals(RideRequestStatus.RECHAZADA, rejected.status)
        assertEquals(0, rejected.remainingSeconds)
        assertEquals("Desvio muy largo", rejected.rejectionReason)
        assertEquals(2, rejected.attemptsUsed)

        val expired = data.passengerRequests[2]
        assertEquals(RideRequestStatus.EXPIRADA, expired.status)
        assertEquals(0, expired.remainingSeconds)
        assertEquals("Sin respuesta a tiempo", expired.rejectionReason)

        assertEquals(4, data.historyTrips.size)
        assertEquals(HistoryStatus.COMPLETED, data.historyTrips[0].status)
        assertEquals(HistoryStatus.CANCELLED, data.historyTrips[1].status)
        assertEquals(HistoryStatus.CANCELLED, data.historyTrips[2].status)
        assertEquals(HistoryStatus.CANCELLED, data.historyTrips[3].status)
        assertTrue(data.historyTrips.none { it.canRate })
    }

    @Test
    fun limaPlaceCatalog_resolveOrNull_handlesKnownEmptyAndUnknownQueries() {
        assertNull(LimaPlaceCatalog.resolveOrNull(""))
        assertNull(LimaPlaceCatalog.resolveOrNull("   "))
        assertNull(LimaPlaceCatalog.resolveOrNull("Calle desconocida 999"))

        val known = LimaPlaceCatalog.resolveOrNull("Ovalo de Miraflores")
        assertNotNull(known)
        assertEquals(-12.1191, known!!.lat, 0.0001)
        assertEquals(-77.0290, known.lng, 0.0001)
        assertEquals("Ovalo de Miraflores", known.nombre)

        val fallbackPoint = LimaPlaceCatalog.resolve("Calle desconocida 999", LimaPlaceCatalog.defaultOrigin)
        assertEquals(LimaPlaceCatalog.defaultOrigin.lat, fallbackPoint.lat, 0.0001)
        assertEquals("Calle desconocida 999", fallbackPoint.nombre)
    }

    @Test
    fun createRequest_serializesMetodoPagoSnakeCase_andMyBookingsMapsPaymentLabels() = runTest {
        val dto = CreateBookingRequestDto(
            recogida = LimaPlaceCatalog.defaultOrigin,
            destino = LimaPlaceCatalog.defaultDestination,
            asientos = 1,
            metodoPago = "yape"
        )
        val dtoJson = JsonParser.parseString(Gson().toJson(dto)).asJsonObject
        assertEquals("yape", dtoJson.get("metodo_pago").asString)

        server.enqueue(
            MockResponse().setResponseCode(201).setBody(
                """{"success":true,"data":{"solicitud_id":"sol-yape","viaje_id":"v-1","estado_solicitud":"pendiente","asientos":1,"precio_total":18.0,"metodo_pago":"yape"}}"""
            )
        )
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                  "success": true,
                  "data": {
                    "reservas": [
                      {
                        "id": "res-conf",
                        "codigo": "CONF1",
                        "viaje_id": "v-1",
                        "codigo_viaje": "RT1",
                        "estado": "confirmada",
                        "estado_viaje": "publicado",
                        "salida_programada_at": "2026-12-02T19:00:00-05:00",
                        "nombre_recogida": "Miraflores",
                        "nombre_destino": "San Isidro",
                        "distancia_reservada_km": 5.0,
                        "asientos_reservados": 1,
                        "precio_total": 18.0,
                        "metodo_pago": "yape",
                        "conductor": {"id": "d1", "nombre": "Carlos", "rating": 4.9, "total_viajes": 12, "verificado": true},
                        "vehiculo_resumen": "Toyota Yaris • ABC-111"
                      },
                      {
                        "id": "res-hold-plin",
                        "codigo": "HOLD2",
                        "viaje_id": "v-2",
                        "codigo_viaje": "RT2",
                        "estado": "esperando_pasajero",
                        "estado_viaje": "publicado",
                        "salida_programada_at": "2026-12-02T19:30:00-05:00",
                        "nombre_recogida": "Barranco",
                        "nombre_destino": "San Isidro",
                        "distancia_reservada_km": 6.0,
                        "asientos_reservados": 1,
                        "precio_total": 20.0,
                        "metodo_pago": "plin",
                        "segundos_restantes": 40,
                        "conductor": {"id": "d2", "nombre": "Ana", "rating": 4.8, "total_viajes": 10, "verificado": true},
                        "vehiculo_resumen": "Kia Rio • XYZ-222"
                      }
                    ],
                    "solicitudes_pendientes": [
                      {
                        "id": "sol-bim",
                        "viaje_id": "v-3",
                        "codigo_viaje": "RT3",
                        "conductor_nombre": "Luis",
                        "origen_nombre": "Surco",
                        "destino_nombre": "San Isidro",
                        "nombre_recogida": "Higuereta",
                        "nombre_destino": "Rivera Navarrete",
                        "asientos_solicitados": 1,
                        "metodo_pago": "bim",
                        "estado": "pendiente",
                        "intentos_consumidos": 0,
                        "max_intentos": 3,
                        "segundos_restantes": 55
                      },
                      {
                        "id": "sol-default",
                        "viaje_id": "v-4",
                        "codigo_viaje": "RT4",
                        "conductor_nombre": "Mario",
                        "origen_nombre": "Magdalena",
                        "destino_nombre": "Miraflores",
                        "nombre_recogida": "Plaza Tupac Amaru",
                        "nombre_destino": "Parque Kennedy",
                        "asientos_solicitados": 1,
                        "estado": "pendiente",
                        "intentos_consumidos": 0,
                        "max_intentos": 3,
                        "segundos_restantes": 50
                      }
                    ]
                  }
                }
                """.trimIndent()
            )
        )

        val createRes = repo.createRequest(
            tripId = "v-1",
            pickup = LimaPlaceCatalog.defaultOrigin,
            destination = LimaPlaceCatalog.defaultDestination,
            seats = 1,
            metodoPago = "Yape"
        )
        assertTrue(createRes is ApiResult.Success)
        assertEquals("yape", (createRes as ApiResult.Success).data.metodoPago)

        val createReq = server.takeRequest()
        assertEquals("POST", createReq.method)
        val createBodyJson = JsonParser.parseString(createReq.body.readUtf8()).asJsonObject
        assertEquals("yape", createBodyJson.get("metodo_pago").asString)

        val myBookingsRes = repo.getMyBookings()
        assertTrue(myBookingsRes is ApiResult.Success)
        val bookings = (myBookingsRes as ApiResult.Success).data
        assertEquals(1, bookings.scheduledTrips.size)
        assertEquals("Yape", bookings.scheduledTrips[0].paymentMethod)

        assertEquals(3, bookings.passengerRequests.size)
        assertEquals("Plin", bookings.passengerRequests[0].paymentMethod)
        assertEquals("Bim", bookings.passengerRequests[1].paymentMethod)
        assertEquals("Efectivo", bookings.passengerRequests[2].paymentMethod)
    }

    @Test
    fun searchTripsAndTripDetail_mapRoadAndDetourFieldsFromDto() = runTest {
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                  "success": true,
                  "data": [
                    {
                      "viaje_id": "v-geo",
                      "codigo": "RTGEO1",
                      "estado": "publicado",
                      "origen_nombre": "Miraflores",
                      "destino_nombre": "San Isidro",
                      "salida_programada_at": "2026-12-02T18:30:00-05:00",
                      "capacidad_total": 4,
                      "asientos_disponibles": 3,
                      "precio_asiento_completo": 15.0,
                      "desvio_recogida_km": 0.35,
                      "desvio_destino_km": 0.42,
                      "desvio_maximo_km": 1.5,
                      "ruta_operativa_geojson": {
                        "type": "LineString",
                        "coordinates": [
                          [-77.0290, -12.1191],
                          [-77.0250, -12.1050],
                          [-77.0220, -12.0950]
                        ]
                      }
                    }
                  ]
                }
                """.trimIndent()
            )
        )
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                  "success": true,
                  "data": {
                    "viaje_id": "v-geo",
                    "codigo": "RTGEO1",
                    "estado": "publicado",
                    "origen_nombre": "Miraflores",
                    "destino_nombre": "San Isidro",
                    "salida_programada_at": "2026-12-02T18:30:00-05:00",
                    "capacidad_total": 4,
                    "asientos_disponibles": 3,
                    "precio_asiento_completo": 15.0,
                    "desvio_maximo_km": 2.2,
                    "distancia_operativa_km": 4.8,
                    "ruta_operativa_geojson": {
                      "type": "LineString",
                      "coordinates": [
                        [-77.0290, -12.1191],
                        [-77.0220, -12.0950]
                      ]
                    }
                  }
                }
                """.trimIndent()
            )
        )

        val searchRes = repo.searchTrips(
            origin = LimaPlaceCatalog.defaultOrigin,
            destination = LimaPlaceCatalog.defaultDestination,
            seats = 1
        )
        assertTrue(searchRes is ApiResult.Success)
        val searchTrip = (searchRes as ApiResult.Success).data.single()
        assertEquals(
            listOf(
                MapLatLng(-12.1191, -77.0290),
                MapLatLng(-12.1050, -77.0250),
                MapLatLng(-12.0950, -77.0220)
            ),
            searchTrip.road
        )
        assertEquals(1.5, searchTrip.maxDetourKm!!, 0.001)
        assertEquals(0.35, searchTrip.pickupDetourKm!!, 0.001)
        assertEquals(0.42, searchTrip.dropoffDetourKm!!, 0.001)

        val detailRes = repo.getTripDetail("v-geo")
        assertTrue(detailRes is ApiResult.Success)
        val mappedDetail = (detailRes as ApiResult.Success).data.toAvailableTrip()
        assertEquals(
            listOf(
                MapLatLng(-12.1191, -77.0290),
                MapLatLng(-12.0950, -77.0220)
            ),
            mappedDetail.road
        )
        assertEquals(2.2, mappedDetail.maxDetourKm!!, 0.001)
        assertNull(mappedDetail.pickupDetourKm)
        assertNull(mappedDetail.dropoffDetourKm)
    }

    @Test
    fun myBookings_mapsImmediateTripDriverAndCoordinates() = runTest {
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                  "success": true,
                  "data": {
                    "reservas": [
                      {
                        "id": "res-imm",
                        "codigo": "IMM1",
                        "viaje_id": "v-imm",
                        "codigo_viaje": "RTIMM",
                        "estado": "confirmada",
                        "estado_viaje": "en_curso",
                        "salida_programada_at": "2026-12-02T19:00:00-05:00",
                        "inicio_real_at": "2026-12-02T18:55:00-05:00",
                        "conductor_lat": -12.1150,
                        "conductor_lng": -77.0310,
                        "recogida_lat": -12.1191,
                        "recogida_lng": -77.0290,
                        "destino_lat": -12.0950,
                        "destino_lng": -77.0220,
                        "nombre_recogida": "Miraflores",
                        "nombre_destino": "San Isidro",
                        "distancia_reservada_km": 4.8,
                        "asientos_reservados": 1,
                        "precio_total": 16.0,
                        "metodo_pago": "yape",
                        "conductor": {"id": "d1", "nombre": "Carlos", "rating": 4.9, "total_viajes": 12, "verificado": true},
                        "vehiculo_resumen": "Toyota Yaris • ABC-111"
                      }
                    ],
                    "solicitudes_pendientes": []
                  }
                }
                """.trimIndent()
            )
        )

        val res = repo.getMyBookings()
        assertTrue(res is ApiResult.Success)
        val trip = (res as ApiResult.Success).data.scheduledTrips.single()
        assertTrue(trip.isImmediate)
        assertEquals("en_curso", trip.tripStatus)
        assertEquals("En curso", trip.status)
        assertEquals("2026-12-02T19:00:00-05:00", trip.departureIso)
        assertEquals(-12.1150, trip.driverLat!!, 0.0001)
        assertEquals(-77.0310, trip.driverLng!!, 0.0001)
        assertEquals(-12.1191, trip.pickupLat!!, 0.0001)
        assertEquals(-77.0290, trip.pickupLng!!, 0.0001)
        assertEquals(-12.0950, trip.dropoffLat!!, 0.0001)
        assertEquals(-77.0220, trip.dropoffLng!!, 0.0001)
    }
}
