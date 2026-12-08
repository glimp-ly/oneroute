package com.oneroute.core.network

import com.google.gson.Gson
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

class RealtimeWebSocketClientTest {
    private lateinit var server: MockWebServer

    @Before
    fun setUp() {
        server = MockWebServer()
        server.start()
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    @Test
    fun backoffDelay_followsExpectedScheduleAndMaxAttempts() {
        assertEquals(8, RealtimeWebSocketClient.MAX_RECONNECT_ATTEMPTS)
        val observed = (0..7).map { RealtimeWebSocketClient.backoffDelaySeconds(it) }
        assertEquals(listOf(2L, 4L, 8L, 16L, 30L, 30L, 30L, 30L), observed)
    }

    @Test
    fun reconnectsAfterUnexpectedCloseAndResubscribesRooms() {
        val firstOpen = CountDownLatch(1)
        val firstSubscribe = CountDownLatch(1)
        val secondOpen = CountDownLatch(1)
        val secondSubscribe = CountDownLatch(1)
        val secondClosed = CountDownLatch(1)
        val serverMessagesAttempt2 = CopyOnWriteArrayList<String>()

        server.enqueue(
            MockResponse().withWebSocketUpgrade(object : WebSocketListener() {
                override fun onOpen(webSocket: WebSocket, response: Response) {
                    firstOpen.countDown()
                }

                override fun onMessage(webSocket: WebSocket, text: String) {
                    if (text.contains("\"subscribe\"") && text.contains("trip:abc")) {
                        firstSubscribe.countDown()
                        // Simulate unexpected server drop (code != 1000)
                        webSocket.close(1011, "server_restart")
                    }
                }
            })
        )
        server.enqueue(
            MockResponse().withWebSocketUpgrade(object : WebSocketListener() {
                override fun onOpen(webSocket: WebSocket, response: Response) {
                    secondOpen.countDown()
                }

                override fun onMessage(webSocket: WebSocket, text: String) {
                    serverMessagesAttempt2.add(text)
                    if (text.contains("\"subscribe\"") && text.contains("trip:abc")) {
                        secondSubscribe.countDown()
                    }
                }

                override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                    webSocket.close(code, reason)
                }

                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    secondClosed.countDown()
                }
            })
        )

        val client = RealtimeWebSocketClient(
            wsUrl = server.url("/api/v1/ws").toString().replace("http://", "ws://"),
            okHttpClient = SharedHttpRuntime.baseOkHttpClient,
            gson = SharedHttpRuntime.sharedGson
        )

        try {
            client.connect("token-1")
            assertTrue("First socket did not open", firstOpen.await(3, TimeUnit.SECONDS))
            client.subscribe("trip:abc")
            assertTrue("Initial subscribe not received", firstSubscribe.await(3, TimeUnit.SECONDS))

            assertTrue("Client did not reconnect after 1011 close", secondOpen.await(6, TimeUnit.SECONDS))
            assertTrue(
                "Client did not re-subscribe to room on reconnect",
                secondSubscribe.await(3, TimeUnit.SECONDS)
            )
            assertTrue(serverMessagesAttempt2.any { it.contains("trip:abc") })
            assertEquals(listOf("trip:abc"), client.subscribedRoomsSnapshot())
        } finally {
            client.disconnect()
            secondClosed.await(2, TimeUnit.SECONDS)
        }
    }

    @Test
    fun manualDisconnect_clearsRoomsAndDoesNotReconnect() {
        val opened = CountDownLatch(1)
        val closedWith1000 = CountDownLatch(1)

        server.enqueue(
            MockResponse().withWebSocketUpgrade(object : WebSocketListener() {
                override fun onOpen(webSocket: WebSocket, response: Response) {
                    opened.countDown()
                }

                override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                    if (code == 1000) {
                        closedWith1000.countDown()
                    }
                    webSocket.close(code, reason)
                }
            })
        )

        val client = RealtimeWebSocketClient(
            wsUrl = server.url("/api/v1/ws").toString().replace("http://", "ws://"),
            okHttpClient = SharedHttpRuntime.baseOkHttpClient,
            gson = Gson()
        )

        client.connect("token-manual")
        assertTrue(opened.await(3, TimeUnit.SECONDS))
        client.subscribe("user:u-1")
        assertEquals(listOf("user:u-1"), client.subscribedRoomsSnapshot())

        client.disconnect()

        assertTrue(closedWith1000.await(3, TimeUnit.SECONDS))
        assertTrue(client.subscribedRoomsSnapshot().isEmpty())
        assertFalse(client.send(WsClientMessage(type = "ping")))
    }
}
