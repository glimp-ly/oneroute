package com.oneroute.data.remote.tracking

import androidx.compose.runtime.staticCompositionLocalOf
import com.google.gson.Gson
import com.google.gson.JsonElement
import com.google.gson.annotations.SerializedName
import com.oneroute.BuildConfig
import com.oneroute.core.navigation.AppState
import com.oneroute.core.network.ApiResult
import com.oneroute.core.network.RealtimeWebSocketClient
import com.oneroute.core.network.SharedHttpRuntime
import com.oneroute.core.network.WsEventEnvelope
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.launch

/** Controlador del Modulo 4 disponible para las pantallas Compose. Null en previews. */
val LocalTrackingController = staticCompositionLocalOf<TrackingController?> { null }

/** Superficie WebSocket usada por el controlador, satisfacible por el cliente compartido. */
interface TrackingSocket {
    val events: SharedFlow<WsEventEnvelope>
    fun subscribe(room: String): Boolean
    fun unsubscribe(room: String): Boolean
}

/** Adaptador del cliente WebSocket compartido del equipo. */
class RealtimeTrackingSocket(private val client: RealtimeWebSocketClient) : TrackingSocket {
    override val events: SharedFlow<WsEventEnvelope> get() = client.events
    override fun subscribe(room: String): Boolean = client.subscribe(room)
    override fun unsubscribe(room: String): Boolean = client.unsubscribe(room)
}

private data class GpsWsPayload(
    @SerializedName("viaje_id") val viajeId: String? = null,
    @SerializedName("lat") val lat: Double? = null,
    @SerializedName("lng") val lng: Double? = null,
    @SerializedName("fraccion_avance") val fraccionAvance: Double? = null,
    @SerializedName("fraccion_ruta") val fraccionRuta: Double? = null,
    @SerializedName("gps_confiable") val gpsConfiable: Boolean? = null,
    @SerializedName("registrado_at") val registradoAt: String? = null
)

private data class StatusWsPayload(
    @SerializedName("viaje_id") val viajeId: String? = null,
    @SerializedName("estado") val estado: String? = null
)

/**
 * Orquesta REST y WebSocket del Modulo 4 (active_trip_gps) y refleja el
 * resultado en AppState, de donde leen las pantallas de feature/trips.
 */
class TrackingController(
    private val state: AppState,
    private val repository: TrackingRepositoryContract,
    private val webSocketClient: TrackingSocket,
    private val scope: CoroutineScope,
    private val gson: Gson = SharedHttpRuntime.sharedGson
) {
    private val linkIdsByTrip = mutableMapOf<String, String>()
    private val subscribedTrips = mutableSetOf<String>()

    init {
        scope.launch {
            webSocketClient.events.collect { event ->
                when (event.type) {
                    "trip.gps_updated" -> handleGpsEvent(event.payload, event.room)
                    "trip.status_changed" -> handleStatusEvent(event.payload, event.room)
                }
            }
        }
    }

    private inline fun <reified T> parsePayload(payload: JsonElement?): T? =
        payload?.let { runCatching { gson.fromJson(it, T::class.java) }.getOrNull() }

    private fun tripIdFrom(room: String?, payloadId: String?): String? =
        payloadId?.takeIf { it.isNotBlank() }
            ?: room?.removePrefix("trip:")?.takeIf { it.isNotBlank() }

    private fun handleGpsEvent(payload: JsonElement?, room: String?) {
        val data = parsePayload<GpsWsPayload>(payload) ?: return
        val tripId = tripIdFrom(room, data.viajeId) ?: return
        val lat = data.lat ?: return
        val lng = data.lng ?: return
        val fraction = data.fraccionAvance ?: data.fraccionRuta ?: 0.0
        state.updateGpsSnapshot(
            tripId = tripId,
            lat = lat,
            lng = lng,
            fraction = fraction,
            reliable = data.gpsConfiable ?: false,
            registradoAt = data.registradoAt
        )
    }

    private fun handleStatusEvent(payload: JsonElement?, room: String?) {
        val data = parsePayload<StatusWsPayload>(payload) ?: return
        val tripId = tripIdFrom(room, data.viajeId) ?: return
        state.setRemoteTripStatus(tripId, data.estado.orEmpty())
    }

    private fun requireAuth(onError: (String) -> Unit): Boolean {
        if (state.isAuthenticated) return true
        onError("Inicia sesion para continuar.")
        return false
    }

    fun subscribeTrip(tripId: String) {
        if (!state.isAuthenticated || tripId.isBlank() || !subscribedTrips.add(tripId)) return
        webSocketClient.subscribe("trip:$tripId")
    }

    fun unsubscribeTrip(tripId: String) {
        if (!subscribedTrips.remove(tripId)) return
        webSocketClient.unsubscribe("trip:$tripId")
    }

    fun resetSession() {
        subscribedTrips.toList().forEach { tripId ->
            runCatching { webSocketClient.unsubscribe("trip:$tripId") }
        }
        subscribedTrips.clear()
        linkIdsByTrip.clear()
    }

    /** Id del enlace remoto, necesario para revocarlo en el backend. */
    fun linkIdForTrip(tripId: String): String? = linkIdsByTrip[tripId]

    /** El mock de AppState se indexa por viaje; las llamadas REST usan reserva. */
    private fun tripIdForReservation(reservationId: String): String =
        state.scheduledTrips.firstOrNull { it.reservationId == reservationId }?.id ?: reservationId

    /** El backend devuelve una ruta relativa cuando no hay dominio publico configurado. */
    private fun absoluteTrackingUrl(url: String): String {
        if (url.isBlank() || url.startsWith("http://") || url.startsWith("https://")) return url
        val base = BuildConfig.API_BASE_URL.trimEnd('/')
        return if (url.startsWith("/api/v1/")) base + url.removePrefix("/api/v1") else base + url
    }

    fun startTrip(tripId: String, onError: (String) -> Unit = {}) {
        if (!requireAuth(onError)) return
        scope.launch {
            state.beginBlockingOperation(
                title = "Iniciando viaje...",
                subtitle = "Activando seguimiento y notificando pasajeros",
                badge = "Viaje en curso"
            )
            try {
                when (val result = repository.startTrip(tripId)) {
                    is ApiResult.Success -> {
                        state.setRemoteTripStatus(tripId, result.data.estado)
                        subscribeTrip(tripId)
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onError(result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
            }
        }
    }

    fun sendGps(
        tripId: String,
        lat: Double,
        lng: Double,
        speedKmh: Double? = null,
        heading: Double? = null,
        battery: Int? = null,
        onError: (String) -> Unit = {}
    ) {
        if (!requireAuth(onError)) return
        scope.launch {
            when (val result = repository.sendGps(tripId, lat, lng, speedKmh, heading, battery, false)) {
                is ApiResult.Success -> result.data.toSnapshot()?.let { snapshot ->
                    state.updateGpsSnapshot(
                        tripId = tripId,
                        lat = snapshot.lat,
                        lng = snapshot.lng,
                        fraction = snapshot.fraccionAvance,
                        reliable = snapshot.gpsConfiable,
                        registradoAt = snapshot.registradoAt
                    )
                }
                is ApiResult.Failure -> onError(result.error.message)
            }
        }
    }

    fun completeTrip(
        tripId: String,
        onError: (String) -> Unit = {},
        onSuccess: () -> Unit = {}
    ) {
        if (!requireAuth(onError)) return
        scope.launch {
            state.beginBlockingOperation(
                title = "Finalizando viaje...",
                subtitle = "Cerrando ruta y liquidando comprobantes",
                badge = "Fin de viaje"
            )
            try {
                when (val result = repository.completeTrip(tripId)) {
                    is ApiResult.Success -> {
                        state.setRemoteTripStatus(tripId, result.data.estado)
                        state.completeActiveTrip(tripId)
                        unsubscribeTrip(tripId)
                        state.endBlockingOperation()
                        onSuccess()
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onError(result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
            }
        }
    }

    fun markArrived(reservationId: String, onError: (String) -> Unit = {}) {
        if (!requireAuth(onError)) return
        scope.launch {
            when (val result = repository.markArrived(reservationId)) {
                is ApiResult.Success -> state.markDriverArrived(tripIdForReservation(reservationId))
                is ApiResult.Failure -> onError(result.error.message)
            }
        }
    }

    fun extendWait(reservationId: String, minutes: Int, onError: (String) -> Unit = {}) {
        if (!requireAuth(onError)) return
        scope.launch {
            when (val result = repository.extendWait(reservationId, minutes)) {
                is ApiResult.Success -> state.extendNoShowWait(tripIdForReservation(reservationId), minutes)
                is ApiResult.Failure -> onError(result.error.message)
            }
        }
    }

    fun declareNoShow(
        reservationId: String,
        observations: String,
        onError: (String) -> Unit = {},
        onSuccess: () -> Unit = {}
    ) {
        if (!requireAuth(onError)) return
        scope.launch {
            state.beginBlockingOperation(
                title = "Registrando ausencia...",
                subtitle = "Actualizando estado de la reserva",
                badge = "No-show"
            )
            try {
                when (val result = repository.declareNoShow(reservationId, observations)) {
                    is ApiResult.Success -> {
                        state.declareNoShow(tripIdForReservation(reservationId), observations)
                        state.endBlockingOperation()
                        onSuccess()
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onError(result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
            }
        }
    }

    fun boardPassenger(reservationId: String, onError: (String) -> Unit = {}) {
        if (!requireAuth(onError)) return
        scope.launch {
            when (val result = repository.boardPassenger(reservationId)) {
                is ApiResult.Success -> state.setDriverBoarded(reservationId)
                is ApiResult.Failure -> onError(result.error.message)
            }
        }
    }

    fun earlyFinish(
        reservationId: String,
        lat: Double,
        lng: Double,
        description: String,
        onError: (String) -> Unit = {},
        onSuccess: () -> Unit = {}
    ) {
        if (!requireAuth(onError)) return
        scope.launch {
            state.beginBlockingOperation(
                title = "Finalizando tramo anticipado...",
                subtitle = "Recalculando tarifa por distancia recorrida",
                badge = "Viaje"
            )
            try {
                when (val result = repository.earlyFinish(reservationId, lat, lng, description)) {
                    is ApiResult.Success -> {
                        state.finishTripEarly(
                            tripId = tripIdForReservation(reservationId),
                            dropoffPoint = description,
                            recalculatedPrice = result.data.precioNuevo.toInt()
                        )
                        state.endBlockingOperation()
                        onSuccess()
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onError(result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
            }
        }
    }

    fun cancelReservation(
        reservationId: String,
        reason: String,
        onError: (String) -> Unit = {},
        onSuccess: () -> Unit = {}
    ) {
        if (!requireAuth(onError)) return
        scope.launch {
            state.beginBlockingOperation(
                title = "Cancelando reserva...",
                subtitle = "Aplicando politica de cancelacion y reembolso",
                badge = "Cancelacion"
            )
            try {
                when (val result = repository.cancelReservation(reservationId, reason)) {
                    is ApiResult.Success -> {
                        state.cancelScheduledTrip(tripIdForReservation(reservationId), reason)
                        state.endBlockingOperation()
                        onSuccess()
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onError(result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
            }
        }
    }

    fun createTrackingLink(tripId: String, onError: (String) -> Unit = {}) {
        if (!requireAuth(onError)) return
        scope.launch {
            when (val result = repository.createTrackingLink(tripId, null)) {
                is ApiResult.Success -> {
                    linkIdsByTrip[tripId] = result.data.id
                    state.setRemoteTrackingUrl(tripId, absoluteTrackingUrl(result.data.url))
                    subscribeTrip(tripId)
                }
                is ApiResult.Failure -> onError(result.error.message)
            }
        }
    }

    fun revokeTrackingLink(linkId: String, onError: (String) -> Unit = {}) {
        if (!requireAuth(onError)) return
        val tripId = linkIdsByTrip.entries.firstOrNull { it.value == linkId }?.key
        scope.launch {
            when (val result = repository.revokeTrackingLink(linkId)) {
                is ApiResult.Success -> if (tripId != null) {
                    state.revokeTrackingLink(tripId)
                    linkIdsByTrip.remove(tripId)
                }
                is ApiResult.Failure -> onError(result.error.message)
            }
        }
    }

    /** Consulta publica: no exige sesion y tambien actualiza la ultima posicion conocida. */
    fun getPublicTracking(token: String, onError: (String) -> Unit = {}) {
        if (token.isBlank()) {
            onError("El enlace de seguimiento no es valido.")
            return
        }
        scope.launch {
            when (val result = repository.getPublicTracking(token)) {
                is ApiResult.Success -> {
                    val data = result.data
                    state.updateGpsSnapshot(
                        tripId = data.viajeId,
                        lat = data.lat,
                        lng = data.lng,
                        fraction = data.fraccionAvance,
                        reliable = data.gpsConfiable,
                        registradoAt = data.actualizadoAt
                    )
                }
                is ApiResult.Failure -> onError(result.error.message)
            }
        }
    }

    fun rateReservation(
        reservationId: String,
        stars: Int,
        tags: List<String>,
        comment: String,
        anonymous: Boolean,
        tipAmount: Int,
        onError: (String) -> Unit = {},
        onSuccess: () -> Unit = {}
    ) {
        if (!requireAuth(onError)) return
        scope.launch {
            state.beginBlockingOperation(
                title = "Enviando calificacion...",
                subtitle = "Guardando tu evaluacion del viaje",
                badge = "Calificacion"
            )
            try {
                when (
                    val result = repository.rateReservation(
                        reservationId = reservationId,
                        puntuacion = stars,
                        etiquetas = tags,
                        comentario = comment.ifBlank { null },
                        esAnonima = anonymous,
                        propinaMonto = if (tipAmount > 0) tipAmount.toDouble() else null
                    )
                ) {
                    is ApiResult.Success -> {
                        state.submitRating(
                            tripId = reservationId,
                            stars = stars,
                            tags = tags.toSet(),
                            tip = tipAmount,
                            comment = comment,
                            anonymous = anonymous
                        )
                        state.endBlockingOperation()
                        onSuccess()
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onError(result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
            }
        }
    }
}
