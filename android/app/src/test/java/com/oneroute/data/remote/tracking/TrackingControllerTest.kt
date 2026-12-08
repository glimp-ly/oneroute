package com.oneroute.data.remote.tracking

import com.google.gson.JsonParser
import com.oneroute.core.navigation.AppState
import com.oneroute.core.network.ApiError
import com.oneroute.core.network.ApiResult
import com.oneroute.core.network.WsEventEnvelope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.yield
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Before
import org.junit.Test

private class FakeRepository : TrackingRepositoryContract {
    var gpsResult: ApiResult<GpsBatchResponseDto> = ApiResult.Success(GpsBatchResponseDto())
    var arrivalResult: ApiResult<ArrivalResponseDto> = ApiResult.Success(ArrivalResponseDto())
    var capturedGpsTrip: String? = null
    var capturedRateReservation: String? = null

    override suspend fun startTrip(tripId: String): ApiResult<StartTripResponseDto> =
        ApiResult.Success(StartTripResponseDto(viajeId = tripId, estado = "en_curso"))

    override suspend fun sendGps(
        tripId: String,
        lat: Double,
        lng: Double,
        speedKmh: Double?,
        heading: Double?,
        battery: Int?,
        esSincronizacionOffline: Boolean
    ): ApiResult<GpsBatchResponseDto> {
        capturedGpsTrip = tripId
        return gpsResult
    }

    override suspend fun sendGpsBatch(
        tripId: String,
        puntos: List<GpsPointDto>
    ): ApiResult<GpsBatchResponseDto> = gpsResult

    override suspend fun completeTrip(tripId: String): ApiResult<CompleteTripResponseDto> =
        ApiResult.Success(CompleteTripResponseDto(viajeId = tripId, estado = "completado"))

    override suspend fun markArrived(reservationId: String): ApiResult<ArrivalResponseDto> = arrivalResult

    override suspend fun extendWait(
        reservationId: String,
        minutosExtra: Int
    ): ApiResult<ArrivalResponseDto> = ApiResult.Success(ArrivalResponseDto(esperaMinutos = 5 + minutosExtra))

    override suspend fun declareNoShow(
        reservationId: String,
        observaciones: String
    ): ApiResult<NoShowResponseDto> = ApiResult.Success(NoShowResponseDto())

    override suspend fun boardPassenger(reservationId: String): ApiResult<BoardResponseDto> =
        ApiResult.Success(BoardResponseDto())

    override suspend fun earlyFinish(
        reservationId: String,
        lat: Double,
        lng: Double,
        descripcion: String
    ): ApiResult<EarlyFinishResponseDto> = ApiResult.Success(EarlyFinishResponseDto())

    override suspend fun cancelReservation(
        reservationId: String,
        motivo: String
    ): ApiResult<CancelReservationResponseDto> = ApiResult.Success(CancelReservationResponseDto())

    override suspend fun createTrackingLink(
        tripId: String,
        minutosVigencia: Int?
    ): ApiResult<TrackingLinkResponseDto> = ApiResult.Success(TrackingLinkResponseDto(id = "link-1", url = "/api/v1/tracking/token"))

    override suspend fun revokeTrackingLink(linkId: String): ApiResult<RevokeTrackingLinkResponseDto> =
        ApiResult.Success(RevokeTrackingLinkResponseDto(id = linkId))

    override suspend fun getPublicTracking(token: String): ApiResult<PublicTrackingResponseDto> =
        ApiResult.Success(PublicTrackingResponseDto())

    override suspend fun rateReservation(
        reservationId: String,
        puntuacion: Int,
        etiquetas: List<String>,
        comentario: String?,
        esAnonima: Boolean,
        propinaMonto: Double?
    ): ApiResult<RateReservationResponseDto> {
        capturedRateReservation = reservationId
        return ApiResult.Success(RateReservationResponseDto())
    }
}

private class FakeSocket : TrackingSocket {
    private val _events = MutableSharedFlow<WsEventEnvelope>(extraBufferCapacity = 16)
    override val events: SharedFlow<WsEventEnvelope> = _events
    var subscribed: String? = null
    val unsubscribedRooms = mutableListOf<String>()

    override fun subscribe(room: String): Boolean {
        subscribed = room
        return true
    }

    override fun unsubscribe(room: String): Boolean {
        if (subscribed == room) subscribed = null
        unsubscribedRooms.add(room)
        return true
    }

    fun emit(event: WsEventEnvelope) {
        _events.tryEmit(event)
    }
}

@OptIn(ExperimentalCoroutinesApi::class)
class TrackingControllerTest {
    private lateinit var controllerScope: CoroutineScope

    @Before
    fun setUp() {
        controllerScope = CoroutineScope(UnconfinedTestDispatcher())
    }

    @After
    fun tearDown() {
        controllerScope.cancel()
    }

    @Test
    fun sendGps_updatesSnapshotWithServerProjection() = runTest(UnconfinedTestDispatcher()) {
        val state = AppState()
        state.applyRemoteProfile("user-1", "Usuario Prueba", "usuario@oneroute.pe", "999888777", true)
        val repository = FakeRepository().apply {
            gpsResult = ApiResult.Success(
                GpsBatchResponseDto(
                    recibidos = 1,
                    insertados = 1,
                    ultimaUbicacion = LastGpsLocationDto(lat = -12.11, lng = -77.03, fraccionAvance = 0.42),
                    gpsConfiable = true
                )
            )
        }
        val controller = TrackingController(state, repository, FakeSocket(), controllerScope)

        controller.sendGps("st1", -12.11, -77.03)

        assertEquals("st1", repository.capturedGpsTrip)
        val snapshot = state.gpsSnapshot("st1")
        assertNotNull(snapshot)
        assertEquals(0.42, snapshot!!.fraccionAvance, 0.0001)
    }

    @Test
    fun tripGpsEvent_updatesTheSameStateAsRest() = runTest(UnconfinedTestDispatcher()) {
        val state = AppState()
        state.applyRemoteProfile("user-1", "Usuario Prueba", "usuario@oneroute.pe", "999888777", true)
        val socket = FakeSocket()
        TrackingController(state, FakeRepository(), socket, controllerScope)

        socket.emit(
            WsEventEnvelope(
                type = "trip.gps_updated",
                room = "trip:st1",
                payload = JsonParser.parseString(
                    """{"viaje_id":"st1","lat":-12.2,"lng":-77.1,"fraccion_avance":0.7,"gps_confiable":true}"""
                )
            )
        )
        yield()
        val snapshot = state.gpsSnapshot("st1")
        assertNotNull(snapshot)
        assertEquals(-12.2, snapshot!!.lat, 0.0001)
        assertEquals(0.7, snapshot.fraccionAvance, 0.0001)
    }

    @Test
    fun failuresAreReportedAndNoSessionBlocksCalls() = runTest(UnconfinedTestDispatcher()) {
        val state = AppState()
        state.applyRemoteProfile("user-1", "Usuario Prueba", "usuario@oneroute.pe", "999888777", true)
        val repository = FakeRepository().apply {
            arrivalResult = ApiResult.Failure(ApiError(httpStatus = 409, code = "ARRIVAL_REQUIRED", message = "Registra la llegada primero."))
        }
        val controller = TrackingController(state, repository, FakeSocket(), controllerScope)
        var error: String? = null

        controller.markArrived("res-1", onError = { error = it })

        assertEquals("Registra la llegada primero.", error)
        assertNull(state.gpsSnapshot("res-1"))
    }

    @Test
    fun rateReservation_forwardsTheRealReservationId() = runTest(UnconfinedTestDispatcher()) {
        val state = AppState()
        state.applyRemoteProfile("user-1", "Usuario Prueba", "usuario@oneroute.pe", "999888777", true)
        val repository = FakeRepository()
        val controller = TrackingController(state, repository, FakeSocket(), controllerScope)

        controller.rateReservation("res-9", 5, listOf("Puntual"), "", false, 0)

        assertEquals("res-9", repository.capturedRateReservation)
        assertFalse(state.scheduledTrips.any { it.id == "res-9" })
    }

    @Test
    fun resetSession_unsubscribesTripsAndClearsTrackingLinks() = runTest(UnconfinedTestDispatcher()) {
        val state = AppState()
        state.applyRemoteProfile("user-1", "Usuario Prueba", "usuario@oneroute.pe", "999888777", true)
        val socket = FakeSocket()
        val controller = TrackingController(state, FakeRepository(), socket, controllerScope)

        controller.createTrackingLink("trip-1")
        controller.subscribeTrip("trip-2")
        assertEquals("link-1", controller.linkIdForTrip("trip-1"))

        controller.resetSession()

        assertEquals(listOf("trip:trip-1", "trip:trip-2"), socket.unsubscribedRooms)
        assertNull(controller.linkIdForTrip("trip-1"))
    }
}
