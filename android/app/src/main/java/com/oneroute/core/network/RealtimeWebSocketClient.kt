package com.oneroute.core.network

import com.google.gson.Gson
import com.google.gson.JsonElement
import com.google.gson.annotations.SerializedName
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.asSharedFlow
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import java.net.URLEncoder
import java.util.Collections
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledExecutorService
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit

data class WsEventEnvelope(
    @SerializedName("type") val type: String = "",
    @SerializedName("room") val room: String? = null,
    @SerializedName("payload") val payload: JsonElement? = null,
    @SerializedName("timestamp") val timestamp: String? = null
)

data class WsClientMessage(
    @SerializedName("type") val type: String,
    @SerializedName("room") val room: String? = null,
    @SerializedName("viaje_id") val viajeId: String? = null,
    @SerializedName("reserva_id") val reservaId: String? = null,
    @SerializedName("client_event_id") val clientEventId: String? = null,
    @SerializedName("msg_type") val msgType: String? = null,
    @SerializedName("content") val content: String? = null,
    @SerializedName("recorded_at") val recordedAt: String? = null,
    @SerializedName("lat") val lat: Double? = null,
    @SerializedName("lng") val lng: Double? = null,
    @SerializedName("speed_kmh") val speedKmh: Double? = null,
    @SerializedName("heading") val heading: Double? = null,
    @SerializedName("battery") val battery: Int? = null
)

/**
 * Shared OkHttp WebSocket client aligned with backend/internal/shared/realtime/hub.go.
 * Supports room re-subscription and exponential-backoff reconnection on unexpected drops.
 */
class RealtimeWebSocketClient(
    private val wsUrl: String,
    private val okHttpClient: OkHttpClient,
    private val gson: Gson
) {
    private val _events = MutableSharedFlow<WsEventEnvelope>(extraBufferCapacity = 64)
    val events: SharedFlow<WsEventEnvelope> = _events.asSharedFlow()

    @Volatile
    private var socket: WebSocket? = null

    @Volatile
    private var activeToken: String? = null

    @Volatile
    private var manualDisconnect: Boolean = false

    @Volatile
    private var reconnectAttempt: Int = 0

    private val subscribedRooms: MutableSet<String> =
        Collections.synchronizedSet(LinkedHashSet<String>())

    private val reconnectExecutor: ScheduledExecutorService =
        Executors.newSingleThreadScheduledExecutor { runnable ->
            Thread(runnable, "oneroute-ws-reconnect").apply { isDaemon = true }
        }

    private var reconnectFuture: ScheduledFuture<*>? = null

    @Synchronized
    fun connect(accessToken: String) {
        if (accessToken.isBlank()) return
        cancelReconnectLocked()
        socket?.close(1000, "client_reconnect")
        socket = null
        manualDisconnect = false
        reconnectAttempt = 0
        activeToken = accessToken
        openSocketLocked(accessToken)
    }

    private fun openSocketLocked(accessToken: String) {
        val encoded = URLEncoder.encode(accessToken, "UTF-8")
        val separator = if (wsUrl.contains("?")) "&" else "?"
        val request = Request.Builder()
            .url("$wsUrl${separator}token=$encoded")
            .build()

        socket = okHttpClient.newWebSocket(
            request,
            object : WebSocketListener() {
                override fun onOpen(webSocket: WebSocket, response: Response) {
                    val roomsSnapshot = synchronized(this@RealtimeWebSocketClient) {
                        if (socket !== webSocket || manualDisconnect) return
                        reconnectAttempt = 0
                        synchronized(subscribedRooms) { subscribedRooms.toList() }
                    }
                    roomsSnapshot.forEach { room ->
                        sendOnSocket(webSocket, WsClientMessage(type = "subscribe", room = room))
                    }
                }

                override fun onMessage(webSocket: WebSocket, text: String) {
                    val event = try {
                        gson.fromJson(text, WsEventEnvelope::class.java)
                    } catch (_: Exception) {
                        null
                    }
                    if (event != null && event.type.isNotBlank()) {
                        _events.tryEmit(event)
                    }
                }

                override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                    val replyCode = if (
                        code in 1000..4999 &&
                        code != 1004 &&
                        code != 1005 &&
                        code != 1006 &&
                        code != 1015
                    ) {
                        code
                    } else {
                        1000
                    }
                    webSocket.close(replyCode, reason)
                }

                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    synchronized(this@RealtimeWebSocketClient) {
                        if (socket !== webSocket) return
                        socket = null
                        if (!manualDisconnect && code != 1000) {
                            scheduleReconnectLocked()
                        }
                    }
                }

                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    synchronized(this@RealtimeWebSocketClient) {
                        if (socket !== webSocket) return
                        socket = null
                        if (!manualDisconnect) {
                            scheduleReconnectLocked()
                        }
                    }
                }
            }
        )
    }

    private fun scheduleReconnectLocked() {
        val token = activeToken?.takeIf { it.isNotBlank() } ?: return
        if (reconnectAttempt >= MAX_RECONNECT_ATTEMPTS) return
        val delaySeconds = backoffDelaySeconds(reconnectAttempt)
        reconnectAttempt += 1
        cancelReconnectLocked()
        reconnectFuture = reconnectExecutor.schedule(
            {
                synchronized(this@RealtimeWebSocketClient) {
                    if (manualDisconnect || socket != null) return@schedule
                    val currentToken = activeToken?.takeIf { it.isNotBlank() } ?: return@schedule
                    if (currentToken == token || activeToken != null) {
                        openSocketLocked(currentToken)
                    }
                }
            },
            delaySeconds,
            TimeUnit.SECONDS
        )
    }

    private fun cancelReconnectLocked() {
        reconnectFuture?.cancel(false)
        reconnectFuture = null
    }

    fun subscribe(room: String): Boolean {
        if (room.isBlank()) return false
        subscribedRooms.add(room)
        return send(WsClientMessage(type = "subscribe", room = room))
    }

    fun unsubscribe(room: String): Boolean {
        if (room.isBlank()) return false
        subscribedRooms.remove(room)
        return send(WsClientMessage(type = "unsubscribe", room = room))
    }

    fun send(message: WsClientMessage): Boolean {
        val active = socket ?: return false
        return sendOnSocket(active, message)
    }

    private fun sendOnSocket(target: WebSocket, message: WsClientMessage): Boolean =
        target.send(gson.toJson(message))

    @Synchronized
    fun disconnect() {
        manualDisconnect = true
        activeToken = null
        subscribedRooms.clear()
        cancelReconnectLocked()
        socket?.close(1000, "client_disconnect")
        socket = null
    }

    internal fun subscribedRoomsSnapshot(): List<String> =
        synchronized(subscribedRooms) { subscribedRooms.toList() }

    internal companion object {
        const val MAX_RECONNECT_ATTEMPTS = 8

        fun backoffDelaySeconds(attempt: Int): Long = when (attempt) {
            0 -> 2L
            1 -> 4L
            2 -> 8L
            3 -> 16L
            else -> 30L
        }
    }
}
