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

    @Synchronized
    fun connect(accessToken: String) {
        if (accessToken.isBlank()) return
        disconnect()
        val encoded = URLEncoder.encode(accessToken, "UTF-8")
        val separator = if (wsUrl.contains("?")) "&" else "?"
        val request = Request.Builder()
            .url("$wsUrl${separator}token=$encoded")
            .build()

        socket = okHttpClient.newWebSocket(
            request,
            object : WebSocketListener() {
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

                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    if (socket === webSocket) socket = null
                }

                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    if (socket === webSocket) socket = null
                }
            }
        )
    }

    fun subscribe(room: String): Boolean =
        send(WsClientMessage(type = "subscribe", room = room))

    fun unsubscribe(room: String): Boolean =
        send(WsClientMessage(type = "unsubscribe", room = room))

    fun send(message: WsClientMessage): Boolean {
        val active = socket ?: return false
        return active.send(gson.toJson(message))
    }

    @Synchronized
    fun disconnect() {
        socket?.close(1000, "client_disconnect")
        socket = null
    }
}
