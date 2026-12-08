package com.oneroute.data.remote.bookings

import androidx.compose.runtime.staticCompositionLocalOf
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.DataSection
import com.oneroute.core.network.ApiResult
import com.oneroute.core.network.RealtimeWebSocketClient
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
    webSocketClient: RealtimeWebSocketClient,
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
        val signature = "${originText.trim()}|${destinationText.trim()}|$seats|$useSpatialFilter|${dateIso.orEmpty()}"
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
        val filterChanged = section == DataSection.SEARCH_TRIPS && lastSearchSignature != null && lastSearchSignature != signature
        lastSearchSignature = signature
        lastSearchCompletedAtMs = 0L
        val shouldForce = forceSkeleton || filterChanged
        searchJob?.cancel()
        activeSearchSignature = signature
        activeSearchSection = section
        searchJob = scope.launch {
            val currentJob = coroutineContext[Job]
            var succeeded = false
            state.beginSectionLoad(section, forceSkeleton = shouldForce)
            state.updateBookingsBusy(true)
            state.updateBookingsError(null)
            try {
                val resolvedOrigin = if (useSpatialFilter) LimaPlaceCatalog.resolveOrNull(originText) else null
                val resolvedDestination = if (useSpatialFilter) LimaPlaceCatalog.resolveOrNull(destinationText) else null
                val applySpatial = useSpatialFilter && resolvedOrigin != null && resolvedDestination != null
                val origin = if (applySpatial) resolvedOrigin else null
                val destination = if (applySpatial) resolvedDestination else null

                when (val res = repository.searchTrips(origin, destination, seats.coerceAtLeast(1), dateIso)) {
                    is ApiResult.Success -> {
                        state.applyRemoteAvailableTrips(res.data)
                        succeeded = true
                        lastSearchCompletedAtMs = System.currentTimeMillis()
                    }
                    is ApiResult.Failure -> {
                        if (applySpatial) {
                            when (val openRes = repository.searchTrips(null, null, seats.coerceAtLeast(1), dateIso)) {
                                is ApiResult.Success -> {
                                    state.applyRemoteAvailableTrips(openRes.data)
                                    succeeded = true
                                    lastSearchCompletedAtMs = System.currentTimeMillis()
                                }
                                is ApiResult.Failure -> {
                                    state.updateBookingsError(openRes.error.message)
                                }
                            }
                        } else {
                            state.updateBookingsError(res.error.message)
                        }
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

    fun loadTripDetail(tripId: String, onLoaded: (TripDetailDto) -> Unit = {}) {
        scope.launch {
            val needSkeleton = state.availableTrip(tripId) == null
            var succeeded = !needSkeleton
            state.beginSectionLoad(DataSection.TRIP_DETAIL, forceSkeleton = needSkeleton)
            try {
                when (val res = repository.getTripDetail(tripId)) {
                    is ApiResult.Success -> {
                        val detail = res.data
                        state.upsertRemoteAvailableTrip(detail.toAvailableTrip())
                        state.setTripAttemptsUsed(tripId, detail.intentosConsumidos)
                        succeeded = true
                        state.finishSectionLoad(DataSection.TRIP_DETAIL, markLoaded = true)
                        onLoaded(detail)
                    }
                    is ApiResult.Failure -> Unit
                }
            } finally {
                state.finishSectionLoad(DataSection.TRIP_DETAIL, markLoaded = succeeded)
            }
        }
    }

    fun quoteTrip(
        tripId: String,
        pickupText: String,
        destinationText: String,
        seats: Int,
        onQuoted: (QuoteResponseDto) -> Unit,
        onError: (String) -> Unit
    ) {
        scope.launch {
            val pickup = LimaPlaceCatalog.resolve(pickupText, LimaPlaceCatalog.defaultOrigin)
            val destination = LimaPlaceCatalog.resolve(destinationText, LimaPlaceCatalog.defaultDestination)
            when (val res = repository.quoteTrip(tripId, pickup, destination, seats)) {
                is ApiResult.Success -> onQuoted(res.data)
                is ApiResult.Failure -> onError(res.error.message)
            }
        }
    }

    fun createRequest(
        tripId: String,
        pickupText: String,
        destinationText: String,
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
                val pickup = LimaPlaceCatalog.resolve(pickupText, LimaPlaceCatalog.defaultOrigin)
                val destination = LimaPlaceCatalog.resolve(destinationText, LimaPlaceCatalog.defaultDestination)
                when (val res = repository.createRequest(tripId, pickup, destination, seats)) {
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
                            paymentMethod = paymentMethodName,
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
        onResult: (Boolean, String) -> Unit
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
                val point = LimaPlaceCatalog.resolve(newPickupText, LimaPlaceCatalog.defaultOrigin)
                when (val res = repository.modifyPickup(reservationId, point, reason)) {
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
        onResult: (Boolean, String) -> Unit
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
                val point = LimaPlaceCatalog.resolve(newDestinationText, LimaPlaceCatalog.defaultDestination)
                when (val res = repository.modifyDestination(reservationId, point, reason)) {
                    is ApiResult.Success -> {
                        syncMyBookingsInternal()
                        val msg = if (res.data.reembolsoInmediato) {
                            "Destino actualizado y diferencia reembolsada a tu billetera"
                        } else {
                            "Destino actualizado"
                        }
                        state.endBlockingOperation()
                        state.updateBookingsBusy(false)
                        onResult(true, msg)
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
                subtitle = "Ajustando tu reserva y saldo",
                badge = "Modificacion"
            )
            try {
                when (val res = repository.modifySeats(reservationId, newSeats, reason)) {
                    is ApiResult.Success -> {
                        syncMyBookingsInternal()
                        val msg = if (res.data.creditoDiferido24h) {
                            "Asientos reducidos. Credito diferido 24 h programado en tu billetera."
                        } else {
                            "Cantidad de asientos actualizada"
                        }
                        state.endBlockingOperation()
                        state.updateBookingsBusy(false)
                        onResult(true, msg)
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
