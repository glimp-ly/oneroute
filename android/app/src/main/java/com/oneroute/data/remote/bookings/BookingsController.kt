package com.oneroute.data.remote.bookings

import androidx.compose.runtime.staticCompositionLocalOf
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.DataSection
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.maps.routePoints
import com.oneroute.core.network.ApiResult
import com.oneroute.core.network.RealtimeWebSocketClient
import com.oneroute.data.model.PaymentKind
import com.oneroute.data.model.RideRequest
import com.oneroute.data.model.RideRequestStatus
import com.oneroute.data.model.TripRole
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlin.math.roundToInt

val LocalBookingsController = staticCompositionLocalOf<BookingsController?> { null }

/**
 * Coordinates search_bookings REST calls and WebSocket real-time booking updates with AppState.
 */
class BookingsController(
    private val state: AppState,
    private val repository: BookingsRepository,
    private val webSocketClient: RealtimeWebSocketClient,
    private val scope: CoroutineScope
) {
    private var searchJob: Job? = null
    private var activeSearchSignature: String? = null
    private var activeSearchSection: DataSection? = null
    private var lastSearchSignature: String? = null
    private var lastSearchCompletedAtMs: Long = 0L

    private companion object {
        const val SEARCH_DEDUP_TTL_MS = 10_000L
    }

    init {
        scope.launch {
            webSocketClient.events.collect { event ->
                when (event.type) {
                    "route_request.passenger_accepted",
                    "request.accepted_hold",
                    "request.rejected",
                    "request.expired",
                    "trip.status_changed" -> {
                        if (state.isAuthenticated) {
                            syncMyBookingsInternal()
                        }
                    }
                }
            }
        }
    }

    fun clearError() {
        state.updateBookingsError(null)
    }

    fun searchTrips(
        originText: String = state.searchOriginQuery,
        destinationText: String = state.searchDestinationQuery,
        seats: Int = state.searchPassengers,
        useSpatialFilter: Boolean = true,
        dateIso: String? = null,
        section: DataSection = DataSection.SEARCH_TRIPS,
        forceSkeleton: Boolean = false
    ) {
        state.updateSearchFilters(originText, destinationText, seats)
        val pickupPin = state.searchPickup
        val dropoffPin = state.searchDropoff
        val signature = "${pickupPin?.point}|${dropoffPin?.point}|${originText.trim()}|${destinationText.trim()}|$seats|$useSpatialFilter|${dateIso.orEmpty()}"
        val nowMs = System.currentTimeMillis()
        val sameSearchInFlight = searchJob?.isActive == true && activeSearchSignature == signature
        val completedRecently = lastSearchSignature == signature &&
            lastSearchCompletedAtMs > 0L &&
            (nowMs - lastSearchCompletedAtMs) < SEARCH_DEDUP_TTL_MS
        if (!forceSkeleton && sameSearchInFlight) {
            if (activeSearchSection != section) {
                state.finishSectionLoad(section, markLoaded = state.availableTrips.isNotEmpty())
            }
            return
        }
        if (!forceSkeleton && completedRecently && state.availableTrips.isNotEmpty()) {
            state.finishSectionLoad(section, markLoaded = true)
            return
        }
        lastSearchSignature = signature
        lastSearchCompletedAtMs = 0L
        if (searchJob?.isActive == true && activeSearchSection != section) {
            activeSearchSection?.let { state.finishSectionLoad(it, markLoaded = false) }
        }
        searchJob?.cancel()
        activeSearchSignature = signature
        activeSearchSection = section
        val userId = state.remoteUserId
        searchJob = scope.launch {
            val currentJob = coroutineContext[Job]
            var succeeded = false
            state.beginSectionLoad(section, forceSkeleton = forceSkeleton)
            state.updateBookingsBusy(true)
            state.updateBookingsError(null)
            try {
                val resolvedOrigin = pickupPin?.let { PointRequestDto(it.point.lat, it.point.lng, it.name) }
                    ?: LimaPlaceCatalog.resolveOrNull(originText)
                val resolvedDestination = dropoffPin?.let { PointRequestDto(it.point.lat, it.point.lng, it.name) }
                    ?: LimaPlaceCatalog.resolveOrNull(destinationText)
                val applySpatial = useSpatialFilter && resolvedOrigin != null && resolvedDestination != null
                val origin = if (applySpatial) resolvedOrigin else null
                val destination = if (applySpatial) resolvedDestination else null

                val res = repository.searchTrips(origin, destination, seats.coerceAtLeast(1), dateIso)
                if (activeSearchSignature != signature || userId != state.remoteUserId ||
                    pickupPin != state.searchPickup || dropoffPin != state.searchDropoff) return@launch
                when (res) {
                    is ApiResult.Success -> {
                        state.applyRemoteAvailableTrips(res.data)
                        succeeded = true
                        lastSearchCompletedAtMs = System.currentTimeMillis()
                    }
                    is ApiResult.Failure -> {
                        state.updateBookingsError(res.error.message)
                        if (applySpatial) state.applyRemoteAvailableTrips(emptyList())
                    }
                }
            } finally {
                if (searchJob === currentJob) {
                    activeSearchSignature = null
                    activeSearchSection = null
                    state.updateBookingsBusy(false)
                    state.finishSectionLoad(section, markLoaded = succeeded)
                }
            }
        }
    }

    suspend fun watchRoad(tripId: String, update: (List<MapLatLng>) -> Unit) = kotlinx.coroutines.coroutineScope {
        var receivedUpdate = false
        launch(start = kotlinx.coroutines.CoroutineStart.UNDISPATCHED) {
            webSocketClient.events.collect { event ->
                if (event.type == "trip.route_updated" && event.room == "trip:$tripId") {
                    val points = event.payload?.takeIf { it.isJsonObject }?.asJsonObject?.get("geojson").routePoints()
                    if (points.isNotEmpty()) {
                        receivedUpdate = true
                        update(points)
                    }
                }
            }
        }
        val result = repository.getTripDetail(tripId)
        if (!receivedUpdate) {
            update(if (result is ApiResult.Success) result.data.rutaOperativaGeoJson.routePoints() else emptyList())
        }
    }

    fun loadTripDetail(
        tripId: String,
        onError: (String) -> Unit = {},
        onLoaded: (TripDetailDto) -> Unit = {}
    ) {
        val userId = state.remoteUserId
        val pickup = state.searchPickup
        val dropoff = state.searchDropoff
        scope.launch {
            val needSkeleton = state.availableTrip(tripId) == null
            var succeeded = !needSkeleton
            state.beginSectionLoad(DataSection.TRIP_DETAIL, forceSkeleton = needSkeleton)
            try {
                when (val res = repository.getTripDetail(tripId)) {
                    is ApiResult.Success -> {
                        if (userId != state.remoteUserId || pickup != state.searchPickup ||
                            dropoff != state.searchDropoff) return@launch
                        val detail = res.data
                        state.upsertRemoteAvailableTrip(detail.toAvailableTrip())
                        state.setTripAttemptsUsed(tripId, detail.intentosConsumidos)
                        succeeded = true
                        state.finishSectionLoad(DataSection.TRIP_DETAIL, markLoaded = true)
                        onLoaded(detail)
                    }
                    is ApiResult.Failure -> onError(res.error.message)
                }
            } finally {
                state.finishSectionLoad(DataSection.TRIP_DETAIL, markLoaded = succeeded)
            }
        }
    }

    suspend fun quoteTrip(
        tripId: String,
        pickup: PointRequestDto,
        destination: PointRequestDto,
        seats: Int
    ) = repository.quoteTrip(tripId, pickup, destination, seats)

    fun createRequest(
        tripId: String,
        pickup: PointRequestDto,
        destination: PointRequestDto,
        seats: Int,
        paymentMethodName: String,
        onSuccess: (RideRequest) -> Unit,
        onError: (String) -> Unit
    ) {
        if (state.bookingsBusy) return
        scope.launch {
            state.updateBookingsBusy(true)
            state.updateBookingsError(null)
            state.beginBlockingOperation(
                title = "Enviando solicitud de viaje...",
                subtitle = "Verificando disponibilidad y notificando al conductor",
                badge = "Solicitud de viaje"
            )
            try {
                val wireMethod = PaymentKind.fromWire(paymentMethodName).wireCode
                when (val res = repository.createRequest(tripId, pickup, destination, seats, wireMethod)) {
                    is ApiResult.Success -> {
                        val dto = res.data
                        val trip = state.availableTrip(tripId)
                        val targetId = dto.reservaId ?: dto.solicitudId
                        val status = if (dto.autoAceptada) RideRequestStatus.ACEPTADA_HOLD else RideRequestStatus.PENDIENTE
                        val mapped = RideRequest(
                            id = targetId,
                            tripId = dto.viajeId,
                            tripTitle = trip?.let { "${it.origin} -> ${it.destination} (${it.departure})" }
                                ?: "${pickup.nombre} -> ${destination.nombre}",
                            passengerName = state.currentUser.name,
                            driverName = trip?.driver?.name ?: "Conductor",
                            pickupPoint = pickup.nombre,
                            destinationPoint = destination.nombre,
                            seatsRequested = dto.asientos,
                            estimatedPrice = dto.precioTotal.roundToInt(),
                            paymentMethod = PaymentKind.labelForWire(dto.metodoPago.ifBlank { wireMethod }),
                            status = status,
                            attemptsUsed = dto.intentosConsumidos,
                            maxAttempts = dto.maxIntentos.coerceAtLeast(3),
                            isIncomingForDriver = false,
                            autoAccepted = dto.autoAceptada,
                            remainingSeconds = dto.segundosRestantes.coerceIn(1, 60)
                        )
                        state.setTripAttemptsUsed(tripId, dto.intentosConsumidos)
                        state.upsertPassengerRequest(mapped)
                        state.endBlockingOperation()
                        state.updateBookingsBusy(false)
                        onSuccess(mapped)
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        state.updateBookingsBusy(false)
                        state.updateBookingsError(res.error.message)
                        onError(res.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                state.updateBookingsBusy(false)
            }
        }
    }

    fun cancelRequest(
        requestOrHoldId: String,
        onResult: (Boolean, String) -> Unit
    ) {
        scope.launch {
            state.beginBlockingOperation(
                title = "Cancelando solicitud...",
                subtitle = "Actualizando el estado de tu solicitud",
                badge = "Solicitud"
            )
            try {
                when (val res = repository.cancelRequest(requestOrHoldId)) {
                    is ApiResult.Success -> {
                        state.removePassengerRequest(requestOrHoldId)
                        syncMyBookingsInternal()
                        state.endBlockingOperation()
                        onResult(true, "Solicitud cancelada")
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onResult(false, res.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
            }
        }
    }

    fun confirmHold(
        reservationId: String,
        onSuccess: (ConfirmReservationResponseDto) -> Unit,
        onError: (String) -> Unit
    ) {
        if (state.bookingsBusy) return
        scope.launch {
            state.updateBookingsBusy(true)
            state.beginBlockingOperation(
                title = "Confirmando tu reserva...",
                subtitle = "Procesando la confirmacion de tu asiento",
                badge = "Reserva"
            )
            try {
                when (val res = repository.confirmReservation(reservationId)) {
                    is ApiResult.Success -> {
                        state.removePassengerRequest(reservationId)
                        syncMyBookingsInternal()
                        state.endBlockingOperation()
                        state.updateBookingsBusy(false)
                        onSuccess(res.data)
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        state.updateBookingsBusy(false)
                        onError(res.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                state.updateBookingsBusy(false)
            }
        }
    }

    fun syncMyBookings() {
        if (!state.isAuthenticated) return
        scope.launch {
            syncMyBookingsInternal()
        }
    }

    fun modifyPickup(
        reservationId: String,
        newPickupText: String,
        reason: String,
        onResult: (Boolean, String) -> Unit,
        point: MapLatLng? = null
    ) {
        if (state.bookingsBusy) return
        scope.launch {
            state.updateBookingsBusy(true)
            state.beginBlockingOperation(
                title = "Actualizando punto de recogida...",
                subtitle = "Recalculando tramo con el servidor",
                badge = "Modificacion"
            )
            try {
                val resolvedPoint = point?.let {
                    PointRequestDto(
                        lat = it.lat,
                        lng = it.lng,
                        nombre = newPickupText.trim().ifBlank { "Punto de recogida" }
                    )
                } ?: LimaPlaceCatalog.resolve(newPickupText, LimaPlaceCatalog.defaultOrigin)
                when (val res = repository.modifyPickup(reservationId, resolvedPoint, reason)) {
                    is ApiResult.Success -> {
                        syncMyBookingsInternal()
                        state.endBlockingOperation()
                        state.updateBookingsBusy(false)
                        onResult(true, "Punto de recogida actualizado")
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        state.updateBookingsBusy(false)
                        onResult(false, res.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                state.updateBookingsBusy(false)
            }
        }
    }

    fun modifyDestination(
        reservationId: String,
        newDestinationText: String,
        reason: String,
        onResult: (Boolean, String) -> Unit,
        point: MapLatLng? = null
    ) {
        if (state.bookingsBusy) return
        scope.launch {
            state.updateBookingsBusy(true)
            state.beginBlockingOperation(
                title = "Actualizando destino...",
                subtitle = "Recalculando tramo y tarifa",
                badge = "Modificacion"
            )
            try {
                val resolvedPoint = point?.let {
                    PointRequestDto(
                        lat = it.lat,
                        lng = it.lng,
                        nombre = newDestinationText.trim().ifBlank { "Destino" }
                    )
                } ?: LimaPlaceCatalog.resolve(newDestinationText, LimaPlaceCatalog.defaultDestination)
                when (val res = repository.modifyDestination(reservationId, resolvedPoint, reason)) {
                    is ApiResult.Success -> {
                        syncMyBookingsInternal()
                        state.endBlockingOperation()
                        state.updateBookingsBusy(false)
                        onResult(true, "Destino y tarifa acordada actualizados")
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        state.updateBookingsBusy(false)
                        onResult(false, res.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                state.updateBookingsBusy(false)
            }
        }
    }

    fun modifySeats(
        reservationId: String,
        newSeats: Int,
        reason: String,
        onResult: (Boolean, String) -> Unit
    ) {
        if (state.bookingsBusy) return
        scope.launch {
            state.updateBookingsBusy(true)
            state.beginBlockingOperation(
                title = "Actualizando asientos...",
                subtitle = "Recalculando tu reserva y tarifa acordada",
                badge = "Modificacion"
            )
            try {
                when (val res = repository.modifySeats(reservationId, newSeats, reason)) {
                    is ApiResult.Success -> {
                        syncMyBookingsInternal()
                        state.endBlockingOperation()
                        state.updateBookingsBusy(false)
                        onResult(true, "Cantidad de asientos y tarifa actualizadas")
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        state.updateBookingsBusy(false)
                        onResult(false, res.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                state.updateBookingsBusy(false)
            }
        }
    }

    private suspend fun syncMyBookingsInternal() {
        var succeeded = false
        state.beginSectionLoad(DataSection.MY_TRIPS)
        try {
            when (val res = repository.getMyBookings()) {
                is ApiResult.Success -> {
                    val driverTrips = state.scheduledTrips.filter { it.role == TripRole.DRIVER }
                    val incomingDriverReqs = state.rideRequests.filter { it.isIncomingForDriver }
                    state.applyRemoteMyBookings(
                        scheduledPassengerTrips = res.data.scheduledTrips,
                        driverTripsToKeep = driverTrips,
                        passengerRequests = res.data.passengerRequests,
                        incomingDriverRequestsToKeep = incomingDriverReqs,
                        historyTrips = res.data.historyTrips
                    )
                    succeeded = true
                }
                is ApiResult.Failure -> Unit
            }
        } finally {
            state.finishSectionLoad(DataSection.MY_TRIPS, markLoaded = succeeded)
        }
    }
}
