package com.oneroute.data.remote.routes

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.DataSection
import com.oneroute.core.network.ApiResult
import com.oneroute.data.model.TripDraft
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.flow.conflate
import com.oneroute.core.network.RealtimeWebSocketClient

/** La ruta del conductor admite solicitudes de tramos intermedios, no solo viajes de extremo a extremo. */
internal data class OpenRouteFilter(
    val origin: MapLatLng? = null,
    val destination: MapLatLng? = null,
    val radiusKm: Double = 1.5,
    val driverPath: List<MapLatLng> = emptyList()
)

/** Controlador del Modulo 2 disponible para las pantallas Compose. Null en previews. */
val LocalRoutesController = staticCompositionLocalOf<RoutesController?> { null }

/**
 * Orquesta los flujos del conductor del Modulo 2 (routes_trips): vista previa de
 * la ruta, publicacion, viajes propios, pausa de reservas, solicitudes entrantes
 * y cancelacion. Llama al backend por RoutesRepository y refleja el resultado en
 * AppState, de donde leen las pantallas.
 */
class RoutesController(
    private val state: AppState,
    private val repository: RoutesRepository,
    private val scope: CoroutineScope,
    private val socket: RealtimeWebSocketClient? = null
) {
    var openRouteRequests by mutableStateOf<List<RouteRequestSummaryDto>>(emptyList())
        private set
    var myRouteRequests by mutableStateOf<List<RouteRequestSummaryDto>>(emptyList())
        private set
    var routeRequestsBusy by mutableStateOf(false)
        private set
    var routeRequestsError by mutableStateOf<String?>(null)
        private set
    var lastRouteAcceptResult by mutableStateOf<AcceptRouteRequestResultDto?>(null)
        private set
    var driverApprovedVehicles by mutableStateOf<List<DriverVehicleDto>>(emptyList())
        private set

    suspend fun previewPoints(body: PreviewRouteRequestDto) = repository.previewPoints(body)

    // La pantalla mantiene la suscripción solo mientras está visible.
    internal suspend fun observeRequests(filter: OpenRouteFilter) {
        if (requestOwner != state.remoteUserId) {
            requestOwner = state.remoteUserId
            openRouteRequests = emptyList()
            myRouteRequests = emptyList()
            lastRouteAcceptResult = null
            driverApprovedVehicles = emptyList()
        }
        if (requestFilter != filter) {
            openRouteRequests = emptyList()
            requestFilter = filter
        }
        val room = "route_requests"
        socket?.subscribe(room)
        try {
            refreshRouteRequests()
            socket?.events?.filter { it.type == "route_request.changed" }?.conflate()?.collect {
                delay(300)
                while (routeRequestsBusy) delay(100)
                if (state.isAuthenticated) reloadRouteRequests()
            }
        } finally {
            socket?.unsubscribe(room)
        }
    }

    fun clearRouteRequestsError() {
        routeRequestsError = null
    }

    fun clearLastRouteAcceptResult() {
        lastRouteAcceptResult = null
    }

    private var requestOwner: String? = null
    private var requestFilter = OpenRouteFilter()
    private var refreshJob: Job? = null

    fun refreshRouteRequests() {
        refreshJob?.cancel()
        refreshJob = scope.launch(start = kotlinx.coroutines.CoroutineStart.LAZY) {
            routeRequestsBusy = true
            routeRequestsError = null
            try {
                reloadRouteRequests()
                if (state.driverModeEnabled && state.canUseDriverMode && driverApprovedVehicles.isEmpty()) {
                    loadApprovedVehicles()
                }
            } finally {
                if (refreshJob === coroutineContext[Job]) routeRequestsBusy = false
            }
        }
        refreshJob?.start()
    }

    fun refreshApprovedVehicles() {
        scope.launch {
            loadApprovedVehicles()
        }
    }

    private suspend fun loadApprovedVehicles() {
        when (val result = repository.getDriverVehicles()) {
            is ApiResult.Success -> {
                driverApprovedVehicles = result.data.vehiculos.filter { it.estado == "aprobado" }
            }
            is ApiResult.Failure -> {
                // No bloquea la pantalla de pasajeros si no tiene perfil de conductor.
            }
        }
    }

    private var refreshVersion = 0L

    private suspend fun reloadRouteRequests() {
        val version = ++refreshVersion
        val filter = requestFilter
        val userId = state.remoteUserId
        coroutineScope {
            val openDeferred = async {
                repository.listRouteRequests(
                    mine = false,
                    originLat = filter.origin?.lat,
                    originLng = filter.origin?.lng,
                    destLat = filter.destination?.lat,
                    destLng = filter.destination?.lng,
                    radiusKm = filter.radiusKm,
                    driverPath = filter.driverPath
                )
            }
            val mineDeferred = async {
                repository.listRouteRequests(mine = true)
            }
            val openResult = openDeferred.await()
            val mineResult = mineDeferred.await()
            if (version != refreshVersion || userId != state.remoteUserId || !state.isAuthenticated) return@coroutineScope
            when (openResult) {
                is ApiResult.Success -> openRouteRequests = openResult.data
                is ApiResult.Failure -> routeRequestsError = openResult.error.message
            }
            when (mineResult) {
                is ApiResult.Success -> myRouteRequests = mineResult.data
                is ApiResult.Failure -> {
                    if (routeRequestsError == null) {
                        routeRequestsError = mineResult.error.message
                    }
                }
            }
        }
    }

    fun createRouteRequest(
        request: CreatePassengerRouteRequestDto,
        onSuccess: (RouteRequestSummaryDto) -> Unit = {}
    ) {
        if (routeRequestsBusy) return
        scope.launch {
            routeRequestsBusy = true
            routeRequestsError = null
            state.beginBlockingOperation(
                title = "Publicando solicitud de ruta...",
                subtitle = "Calculando ruta inicial y abriendo cola de pasajeros",
                badge = "Ruta solicitada"
            )
            try {
                when (val result = repository.createRouteRequest(request)) {
                    is ApiResult.Success -> {
                        reloadRouteRequests()
                        state.endBlockingOperation()
                        onSuccess(result.data)
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        routeRequestsError = result.error.message
                    }
                }
            } finally {
                state.endBlockingOperation()
                routeRequestsBusy = false
            }
        }
    }

    fun joinRouteRequest(
        routeRequestId: String,
        request: JoinRouteRequestDto,
        onSuccess: (RouteRequestSummaryDto) -> Unit = {}
    ) {
        if (routeRequestsBusy) return
        scope.launch {
            routeRequestsBusy = true
            routeRequestsError = null
            state.beginBlockingOperation(
                title = "Uniéndote a la ruta...",
                subtitle = "Ajustando el recorrido y asignando tu orden en cola",
                badge = "Ruta compartida"
            )
            try {
                when (val result = repository.joinRouteRequest(routeRequestId, request)) {
                    is ApiResult.Success -> {
                        reloadRouteRequests()
                        state.endBlockingOperation()
                        onSuccess(result.data)
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        routeRequestsError = result.error.message
                    }
                }
            } finally {
                state.endBlockingOperation()
                routeRequestsBusy = false
            }
        }
    }

    fun leaveRouteRequest(
        routeRequestId: String,
        onSuccess: () -> Unit = {}
    ) {
        if (routeRequestsBusy) return
        scope.launch {
            routeRequestsBusy = true
            routeRequestsError = null
            state.beginBlockingOperation(
                title = "Saliendo de la cola...",
                subtitle = "Reordenando la solicitud compartida",
                badge = "Ruta solicitada"
            )
            try {
                when (val result = repository.leaveRouteRequest(routeRequestId)) {
                    is ApiResult.Success -> {
                        reloadRouteRequests()
                        state.endBlockingOperation()
                        onSuccess()
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        routeRequestsError = result.error.message
                    }
                }
            } finally {
                state.endBlockingOperation()
                routeRequestsBusy = false
            }
        }
    }

    fun acceptRouteRequest(
        routeRequestId: String,
        request: AcceptRouteRequestDto,
        onSuccess: (AcceptRouteRequestResultDto) -> Unit = {},
        scheduledAtIso: String? = request.salidaProgramadaAt,
        immediateLocation: MapLatLng? = null
    ) {
        if (routeRequestsBusy) return
        val effectiveRequest = request.copy(
            salidaProgramadaAt = scheduledAtIso?.trim()?.takeIf { it.isNotEmpty() },
            ubicacionConductor = immediateLocation?.let { PointDto(it.lat, it.lng, null) }
                ?: request.ubicacionConductor
        )
        scope.launch {
            routeRequestsBusy = true
            routeRequestsError = null
            state.beginBlockingOperation(
                title = "Aceptando pasajeros...",
                subtitle = "Creando viaje operativo y evaluando desvíos por orden",
                badge = "Modo Conductor"
            )
            try {
                when (val result = repository.acceptRouteRequest(routeRequestId, effectiveRequest)) {
                    is ApiResult.Success -> {
                        lastRouteAcceptResult = result.data
                        reloadRouteRequests()
                        refreshDriverTrips()
                        state.endBlockingOperation()
                        onSuccess(result.data)
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        routeRequestsError = result.error.message
                    }
                }
            } finally {
                state.endBlockingOperation()
                routeRequestsBusy = false
            }
        }
    }
    fun clearError() {
        state.updateRoutesError(null)
    }

    /** Publica el borrador: crea la ruta y luego el viaje sobre ella. */
    fun publishDraft(
        immediateLocation: MapLatLng? = null,
        onPublished: (tripId: String) -> Unit
    ) {
        publishFromDraft(
            draft = state.tripDraft,
            onError = {},
            onSuccess = onPublished,
            immediateLocation = immediateLocation
        )
    }

    /** Publica un borrador explicito, soportando salida inmediata con ubicacion actual del conductor. */
    fun publishFromDraft(
        draft: TripDraft,
        onError: (String) -> Unit = {},
        onSuccess: (String) -> Unit = {},
        immediateLocation: MapLatLng? = null
    ) {
        if (state.routesBusy) return
        scope.launch {
            state.updateRoutesBusy(true)
            state.updateRoutesError(null)
            state.beginBlockingOperation(
                title = "Publicando tu viaje...",
                subtitle = "Registrando ruta, paradas y tarifa en One Route",
                badge = "Publicacion"
            )
            try {
                when (val result = repository.publishTrip(draft, immediateLocation)) {
                    is ApiResult.Success -> {
                        val published = state.applyPublishedTrip(
                            result.data.toScheduledTrip(draft)
                        )
                        state.endBlockingOperation()
                        state.updateRoutesBusy(false)
                        onSuccess(published.id)
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        state.updateRoutesBusy(false)
                        state.updateRoutesError(result.error.message)
                        onError(result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                state.updateRoutesBusy(false)
            }
        }
    }

    /** Trae los viajes del conductor y sus solicitudes pendientes. */
    fun refreshDriverTrips() {
        scope.launch {
            var succeeded = false
            state.beginSectionLoad(DataSection.MY_TRIPS)
            try {
                when (val result = repository.listDriverTrips()) {
                    is ApiResult.Success -> {
                        val trips = result.data.map { it.toScheduledTrip() }
                        state.applyDriverTrips(trips)
                        val tripsWithPending = result.data
                            .filter { it.estado == "publicado" || it.estado == "en_curso" }
                            .filter { it.solicitudesPendientes > 0 }
                        val pendingResults = coroutineScope {
                            tripsWithPending.map { trip ->
                                async {
                                    loadPendingRequests(trip.id, "${trip.origenNombre} - ${trip.destinoNombre}")
                                }
                            }.awaitAll()
                        }
                        pendingResults.forEach { (tripId, requests) ->
                            if (requests != null) {
                                state.applyIncomingRequests(tripId, requests)
                            }
                        }
                        succeeded = true
                    }
                    is ApiResult.Failure -> state.updateRoutesError(result.error.message)
                }
            } finally {
                state.finishSectionLoad(DataSection.MY_TRIPS, markLoaded = succeeded)
            }
        }
    }

    private suspend fun loadPendingRequests(
        tripId: String,
        title: String
    ): Pair<String, List<com.oneroute.data.model.RideRequest>?> {
        return when (val result = repository.pendingRequests(tripId)) {
            is ApiResult.Success -> {
                tripId to result.data.map { it.toRideRequest(tripId, title, state.currentUser.name) }
            }
            is ApiResult.Failure -> {
                state.updateRoutesError(result.error.message)
                tripId to null
            }
        }
    }

    fun setAccepting(tripId: String, acceptsBookings: Boolean) {
        scope.launch {
            state.beginBlockingOperation(
                title = "Actualizando reservas del viaje...",
                subtitle = "Guardando disponibilidad en el servidor",
                badge = "Viaje"
            )
            try {
                when (val result = repository.setAccepting(tripId, acceptsBookings)) {
                    is ApiResult.Success -> state.setTripAcceptsBookings(tripId, result.data.aceptaReservas)
                    is ApiResult.Failure -> state.updateRoutesError(result.error.message)
                }
            } finally {
                state.endBlockingOperation()
            }
        }
    }

    fun acceptIncoming(requestId: String, onResult: (ok: Boolean, message: String) -> Unit) {
        scope.launch {
            state.beginBlockingOperation(
                title = "Aceptando solicitud de viaje...",
                subtitle = "Reservando cupo y notificando al pasajero",
                badge = "Aceptacion de viaje"
            )
            try {
                when (val result = repository.acceptRequest(requestId)) {
                    is ApiResult.Success -> {
                        state.acceptRideRequest(requestId)
                        state.endBlockingOperation()
                        onResult(true, "Aceptada: el pasajero tiene ${result.data.segundosRestantes} s para confirmar")
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onResult(false, result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
            }
        }
    }

    fun rejectIncoming(requestId: String, reason: String, onResult: (ok: Boolean, message: String) -> Unit) {
        scope.launch {
            state.beginBlockingOperation(
                title = "Rechazando solicitud...",
                subtitle = "Informando al pasajero sobre tu decision",
                badge = "Solicitud"
            )
            try {
                when (val result = repository.rejectRequest(requestId, reason)) {
                    is ApiResult.Success -> {
                        state.rejectRideRequest(requestId, reason)
                        state.endBlockingOperation()
                        onResult(true, "Solicitud rechazada")
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onResult(false, result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
            }
        }
    }

    /** Cancela un viaje publicado o en curso del conductor autenticado, tenga o no reservas activas. */
    fun cancelTrip(
        tripId: String,
        reason: String,
        onError: (String) -> Unit = {},
        onSuccess: (CancelTripResponseDto) -> Unit = {}
    ) {
        scope.launch {
            state.beginBlockingOperation(
                title = "Cancelando viaje...",
                subtitle = "Cerrando ruta y notificando pasajeros",
                badge = "Cancelacion"
            )
            try {
                when (val result = repository.cancelTrip(tripId, reason)) {
                    is ApiResult.Success -> {
                        state.setRemoteTripStatus(tripId, "cancelado")
                        state.cancelScheduledTrip(tripId, reason)
                        state.endBlockingOperation()
                        onSuccess(result.data)
                        refreshDriverTrips()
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
