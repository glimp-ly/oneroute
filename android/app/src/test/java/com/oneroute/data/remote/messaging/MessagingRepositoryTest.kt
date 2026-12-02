package com.oneroute.data.remote.messaging

import com.google.gson.Gson
import com.oneroute.core.network.ApiResult
import com.oneroute.data.model.NotificationCategory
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
