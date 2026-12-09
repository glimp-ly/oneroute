package com.oneroute.data.remote.messaging

import com.google.gson.Gson
import com.google.gson.JsonParser
import com.oneroute.core.navigation.AppState
import com.oneroute.core.network.ApiResult
import com.oneroute.core.notifications.NotificationDispatcher
import com.oneroute.core.notifications.NotificationPayload
import com.oneroute.core.notifications.NotificationType
import com.oneroute.data.model.NotificationCategory
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.test.runTest
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import retrofit2.Retrofit
import retrofit2.converter.gson.GsonConverterFactory

class MessagingRepositoryTest {
    private lateinit var server: MockWebServer
    private lateinit var repository: MessagingRepository

    @Before
    fun setUp() {
        server = MockWebServer()
        server.start()
        val gson = Gson()
        val retrofit = Retrofit.Builder()
            .baseUrl(server.url("/"))
            .addConverterFactory(GsonConverterFactory.create(gson))
            .build()
        repository = MessagingRepository(
            api = retrofit.create(MessagingApi::class.java),
            gson = gson
        )
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    @Test
    fun reclamoSinSesionNoSeRegistraNiEnvia() = runTest {
        val state = AppState()
        val controller = MessagingController(state, repository, this)
        val result = CompletableDeferred<Boolean>()

        controller.createUserReport(reportReservation(), listOf("Seguridad"), "Detalle del viaje") { ok, _ ->
            result.complete(ok)
        }

        assertFalse(result.await())
        assertTrue(state.userReports.isEmpty())
        assertEquals(0, server.requestCount)
    }

    @Test
    fun reclamoConfirmadoUsaLaReservaRealYElIdentificadorDelServidor() = runTest {
        val target = reportReservation()
        val reportId = "44444444-4444-4444-8444-444444444444"
        server.enqueue(MockResponse().setResponseCode(201).setBody(
            """{"success":true,"data":{"id":"$reportId","estado":"recibido","viaje_id":"${target.tripId}","reserva_id":"${target.reservationId}"}}"""
        ))
        val state = authenticatedState()
        val controller = MessagingController(state, repository, this)
        val result = CompletableDeferred<Boolean>()

        controller.createUserReport(target, listOf("Seguridad"), "Detalle del viaje") { ok, _ ->
            result.complete(ok)
        }

        assertTrue(result.await())
        val request = server.takeRequest()
        val payload = JsonParser.parseString(request.body.readUtf8()).asJsonObject
        assertEquals("/reports", request.path)
        assertEquals(target.tripId, payload["viaje_id"].asString)
        assertEquals(target.reservationId, payload["reserva_id"].asString)
        assertEquals(target.reportedUserId, payload["reportado_id"].asString)
        assertEquals(reportId, state.userReports.single().id)
        assertEquals("Recibido", state.userReports.single().status)
        state.clearAuthSession()
        assertTrue(state.userReports.isEmpty())
    }

    @Test
    fun reclamoSinConfirmacionValidaNoApareceComoEnviado() = runTest {
        server.enqueue(MockResponse().setResponseCode(201).setBody("""{"success":true,"data":{}}"""))
        val state = authenticatedState()
        val controller = MessagingController(state, repository, this)
        val result = CompletableDeferred<Boolean>()

        controller.createUserReport(reportReservation(), listOf("Seguridad"), "Detalle del viaje") { ok, _ ->
            result.complete(ok)
        }

        assertFalse(result.await())
        assertTrue(state.userReports.isEmpty())
    }

    @Test
    fun respuestaDeSoporteConTicketInvalidoNoSimulaElEnvio() = runTest {
        val controller = MessagingController(authenticatedState(), repository, this)
        val result = CompletableDeferred<Boolean>()

        controller.sendTicketMessage("demo-ticket", "Gracias") { ok, _ -> result.complete(ok) }

        assertFalse(result.await())
        assertEquals(0, server.requestCount)
    }

    @Test
    fun notificacionDelAsesorAbreElTicketAlQueRespondio() = runTest {
        val ticketId = "11111111-1111-4111-8111-111111111111"
        server.enqueue(MockResponse().setBody(
            """{"success":true,"data":[{"id":"n-1","categoria":"chat","titulo":"Ticket resuelto","datos":{"ticket_id":"$ticketId","estado":"resuelto"}}]}"""
        ))

        val result = repository.fetchNotifications() as ApiResult.Success
        val notification = result.data.single()
        assertEquals(ticketId, notification.supportTicketId)
        assertEquals("Ver chat de soporte", notification.actionLabel)
    }

    @Test
    fun ticketResueltoConservaLasRespuestasYPermiteContestarEnElMismoChat() = runTest {
        val ticketId = "11111111-1111-4111-8111-111111111111"
        val messageId = "22222222-2222-4222-8222-222222222222"
        server.enqueue(MockResponse().setBody(
            """{"success":true,"data":[{"id":"$ticketId","estado":"resuelto"}]}"""
        ))
        server.enqueue(MockResponse().setBody(
            """{"success":true,"data":[{"id":"$messageId","ticket_id":"$ticketId","mensaje":"Respuesta del asesor","adjuntos":[]}]}"""
        ))
        server.enqueue(MockResponse().setResponseCode(201).setBody(
            """{"success":true,"data":{"id":"33333333-3333-4333-8333-333333333333","ticket_id":"$ticketId","mensaje":"Gracias","adjuntos":[]}}"""
        ))

        assertEquals("resuelto", (repository.fetchTickets() as ApiResult.Success).data.single().estado)
        assertEquals("Respuesta del asesor",
            (repository.fetchTicketMessages(ticketId) as ApiResult.Success).data.single().mensaje)

        val controller = MessagingController(authenticatedState(), repository, this)
        val sent = CompletableDeferred<Boolean>()
        controller.sendTicketMessage(ticketId, "Gracias") { ok, _ -> sent.complete(ok) }
        assertTrue(sent.await())
        assertEquals("Gracias", controller.ticketMessages(ticketId)?.single()?.mensaje)
        assertEquals(null, controller.ticketMessages(messageId))

        assertEquals("/support/tickets", server.takeRequest().path)
        assertEquals("/support/tickets/$ticketId/messages", server.takeRequest().path)
        val reply = server.takeRequest()
        assertEquals("POST", reply.method)
        assertEquals("/support/tickets/$ticketId/messages", reply.path)
    }

    @Test
    fun cancelarSosPendienteNoLlamaAlBackend() = runTest {
        val posted = mutableListOf<NotificationPayload>()
        val notifications = object : NotificationDispatcher {
            override fun dispatch(payload: NotificationPayload): Boolean {
                posted += payload
                return true
            }

            override fun dismiss(type: NotificationType, eventId: String) = Unit
        }
        val controller = MessagingController(authenticatedState(), repository, this, notifications)
        val tripId = "11111111-1111-4111-8111-111111111111"
        val result = CompletableDeferred<Boolean>()

        controller.triggerSos(tripId, -12.1, -77.0, null) { sent, _ -> result.complete(sent) }
        controller.cancelPendingSos()

        assertFalse(result.await())
        assertEquals(0, server.requestCount)
        assertEquals(NotificationType.EMERGENCY_PENDING, posted.single().type)
        assertEquals(tripId, posted.single().destination()?.targetId)
    }

    private fun reportReservation() = ReportReservation(
        tripId = "11111111-1111-4111-8111-111111111111",
        reservationId = "22222222-2222-4222-8222-222222222222",
        reportedUserId = "33333333-3333-4333-8333-333333333333",
        reportedName = "Conductor de prueba",
        label = "Origen → Destino"
    )

    private fun authenticatedState() = AppState().apply {
        applyRemoteProfile("55555555-5555-4555-8555-555555555555", "Usuario de prueba",
            "reporte@example.invalid", "", identityVerified = true)
    }

    @Test
    fun fetchChatsAndMessages_mapsActiveConversationsAndSenderOwnership() = runTest {
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody(
                    """
                    {
                      "success": true,
                      "data": [
                        {
                          "id": "chat-1",
                          "reserva_id": "11111111-1111-1111-1111-111111111111",
                          "activo": true,
                          "ultimo_mensaje": "Llego en 3 min",
                          "ultimo_enviado_at": "2026-12-02T14:00:00-05:00",
                          "created_at": "2026-12-02T13:50:00-05:00"
                        }
                      ]
                    }
                    """.trimIndent()
                )
        )
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody(
                    """
                    {
                      "success": true,
                      "data": [
                        {
                          "id": "msg-1",
                          "chat_id": "chat-1",
                          "remitente_id": "user-me",
                          "tipo": "texto",
                          "contenido": "Estoy en el Parque Kennedy",
                          "enviado_at": "2026-12-02T14:01:00-05:00"
                        }
                      ]
                    }
                    """.trimIndent()
                )
        )

        val chatsRes = repository.fetchChats()
        assertTrue(chatsRes is ApiResult.Success)
        val chats = (chatsRes as ApiResult.Success).data
        assertEquals(1, chats.size)
        assertEquals("11111111-1111-1111-1111-111111111111", chats.first().id)

        val msgsRes = repository.fetchChatMessages("11111111-1111-1111-1111-111111111111", "user-me")
        assertTrue(msgsRes is ApiResult.Success)
        val msgs = (msgsRes as ApiResult.Success).data
        assertEquals(1, msgs.size)
        assertTrue(msgs.first().fromMe)
        assertEquals("Estoy en el Parque Kennedy", msgs.first().text)
    }

    @Test
    fun sendChatMessage_sendsClientEventIdAndParsesResponse() = runTest {
        server.enqueue(
            MockResponse()
                .setResponseCode(201)
                .setBody(
                    """
                    {
                      "success": true,
                      "data": {
                        "id": "msg-2",
                        "chat_id": "chat-1",
                        "remitente_id": "user-me",
                        "client_event_id": "evt-1",
                        "tipo": "texto",
                        "contenido": "Listo",
                        "enviado_at": "2026-12-02T14:02:00-05:00"
                      }
                    }
                    """.trimIndent()
                )
        )

        val res = repository.sendChatMessage("11111111-1111-1111-1111-111111111111", "Listo", "user-me")
        assertTrue(res is ApiResult.Success)
        assertEquals("Listo", (res as ApiResult.Success).data.text)

        val recorded = server.takeRequest()
        assertTrue(recorded.body.readUtf8().contains("client_event_id"))
    }

    @Test
    fun fetchAndMarkNotificationsRead_handlesEmptyNullDataAndCategories() = runTest {
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody("""{"success":true,"data":null}""")
        )
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody(
                    """
                    {
                      "success": true,
                      "data": [
                        {
                          "id": "n-1",
                          "usuario_id": "user-me",
                          "categoria": "viajes",
                          "titulo": "Reserva confirmada",
                          "mensaje": "Tu reserva fue confirmada",
                          "prioridad": "alta",
                          "leida_at": null,
                          "created_at": "2026-12-02T14:05:00-05:00"
                        }
                      ]
                    }
                    """.trimIndent()
                )
        )
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody("""{"success":true,"data":{"status":"ok"}}""")
        )

        val emptyRes = repository.fetchNotifications()
        assertTrue(emptyRes is ApiResult.Success)
        assertEquals(0, (emptyRes as ApiResult.Success).data.size)

        val listRes = repository.fetchNotifications()
        assertTrue(listRes is ApiResult.Success)
        val items = (listRes as ApiResult.Success).data
        assertEquals(1, items.size)
        assertEquals(NotificationCategory.TRIPS, items.first().category)
        assertFalse(items.first().read)

        val readRes = repository.markAllNotificationsRead()
        assertTrue(readRes is ApiResult.Success)
    }
}
