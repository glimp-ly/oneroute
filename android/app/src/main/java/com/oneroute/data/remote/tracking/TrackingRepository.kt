package com.oneroute.data.remote.tracking

import com.google.gson.Gson
import com.oneroute.core.network.ApiError
import com.oneroute.core.network.ApiResult
import com.oneroute.core.network.safeApiCall

/** Superficie consumida por TrackingController; permite dobles en pruebas JUnit. */
interface TrackingRepositoryContract {
    suspend fun startTrip(tripId: String): ApiResult<StartTripResponseDto>
    suspend fun sendGps(
        tripId: String,
        lat: Double,
        lng: Double,
        speedKmh: Double?,
        heading: Double?,
        battery: Int?,
        esSincronizacionOffline: Boolean
    ): ApiResult<GpsBatchResponseDto>
    suspend fun sendGpsBatch(tripId: String, puntos: List<GpsPointDto>): ApiResult<GpsBatchResponseDto>
    suspend fun completeTrip(tripId: String): ApiResult<CompleteTripResponseDto>
    suspend fun markArrived(reservationId: String): ApiResult<ArrivalResponseDto>
    suspend fun extendWait(reservationId: String, minutosExtra: Int): ApiResult<ArrivalResponseDto>
    suspend fun declareNoShow(reservationId: String, observaciones: String): ApiResult<NoShowResponseDto>
    suspend fun boardPassenger(reservationId: String): ApiResult<BoardResponseDto>
    suspend fun earlyFinish(
        reservationId: String,
        lat: Double,
        lng: Double,
        descripcion: String
    ): ApiResult<EarlyFinishResponseDto>
    suspend fun cancelReservation(reservationId: String, motivo: String): ApiResult<CancelReservationResponseDto>
    suspend fun createTrackingLink(tripId: String, minutosVigencia: Int?): ApiResult<TrackingLinkResponseDto>
    suspend fun revokeTrackingLink(linkId: String): ApiResult<RevokeTrackingLinkResponseDto>
    suspend fun getPublicTracking(token: String): ApiResult<PublicTrackingResponseDto>
    suspend fun rateReservation(
        reservationId: String,
        puntuacion: Int,
        etiquetas: List<String>,
        comentario: String?,
        esAnonima: Boolean,
        propinaMonto: Double?
    ): ApiResult<RateReservationResponseDto>
}

/**
 * Repositorio del Modulo 4 (active_trip_gps). Cada llamada se envuelve en
 * safeApiCall para interpretar el envelope {success, data, meta, error} y
 * devolver ApiResult con mensajes de error en espanol.
 */
class TrackingRepository(
    private val api: TrackingApi,
    private val gson: Gson
) : TrackingRepositoryContract {
    override suspend fun startTrip(tripId: String): ApiResult<StartTripResponseDto> =
        safeApiCall(gson) { api.startTrip(tripId) }

    override suspend fun sendGps(
        tripId: String,
        lat: Double,
        lng: Double,
        speedKmh: Double?,
        heading: Double?,
        battery: Int?,
        esSincronizacionOffline: Boolean
    ): ApiResult<GpsBatchResponseDto> {
        val punto = GpsPointDto(
            lat = lat,
            lng = lng,
            velocidadKmh = speedKmh,
            rumbo = heading,
            nivelBateria = battery,
            esSincronizacionOffline = esSincronizacionOffline
        )
        return sendGpsBatch(tripId, listOf(punto))
    }

    /** Lote offline: cada punto conserva su client_event_id para idempotencia. */
    override suspend fun sendGpsBatch(
        tripId: String,
        puntos: List<GpsPointDto>
    ): ApiResult<GpsBatchResponseDto> {
        if (puntos.isEmpty()) {
            return ApiResult.Failure(
                ApiError(
                    httpStatus = null,
                    code = "EMPTY_GPS_BATCH",
                    message = "No hay puntos GPS para enviar."
                )
            )
        }
        val idempotencyKey = puntos.first().clientEventId
        return safeApiCall(gson) { api.sendGps(tripId, idempotencyKey, SendGpsRequestDto(puntos)) }
    }

    override suspend fun completeTrip(tripId: String): ApiResult<CompleteTripResponseDto> =
        safeApiCall(gson) { api.completeTrip(tripId) }

    override suspend fun markArrived(reservationId: String): ApiResult<ArrivalResponseDto> =
        safeApiCall(gson) { api.markArrived(reservationId) }

    override suspend fun extendWait(
        reservationId: String,
        minutosExtra: Int
    ): ApiResult<ArrivalResponseDto> =
        safeApiCall(gson) { api.extendWait(reservationId, ExtendWaitRequestDto(minutosExtra)) }

    override suspend fun declareNoShow(
        reservationId: String,
        observaciones: String
    ): ApiResult<NoShowResponseDto> =
        safeApiCall(gson) { api.declareNoShow(reservationId, NoShowRequestDto(observaciones)) }

    override suspend fun boardPassenger(reservationId: String): ApiResult<BoardResponseDto> =
        safeApiCall(gson) { api.boardPassenger(reservationId) }

    override suspend fun earlyFinish(
        reservationId: String,
        lat: Double,
        lng: Double,
        descripcion: String
    ): ApiResult<EarlyFinishResponseDto> =
        safeApiCall(gson) {
            api.earlyFinish(
                reservationId,
                EarlyFinishRequestDto(EarlyFinishPointDto(lat, lng), descripcion)
            )
        }

    override suspend fun cancelReservation(
        reservationId: String,
        motivo: String
    ): ApiResult<CancelReservationResponseDto> =
        safeApiCall(gson) { api.cancelReservation(reservationId, CancelReservationRequestDto(motivo)) }

    override suspend fun createTrackingLink(
        tripId: String,
        minutosVigencia: Int?
    ): ApiResult<TrackingLinkResponseDto> =
        safeApiCall(gson) {
            api.createTrackingLink(tripId, CreateTrackingLinkRequestDto(minutosVigencia))
        }

    override suspend fun revokeTrackingLink(linkId: String): ApiResult<RevokeTrackingLinkResponseDto> =
        safeApiCall(gson) { api.revokeTrackingLink(linkId) }

    override suspend fun getPublicTracking(token: String): ApiResult<PublicTrackingResponseDto> =
        safeApiCall(gson) { api.getPublicTracking(token) }

    override suspend fun rateReservation(
        reservationId: String,
        puntuacion: Int,
        etiquetas: List<String>,
        comentario: String?,
        esAnonima: Boolean,
        propinaMonto: Double?
    ): ApiResult<RateReservationResponseDto> {
        val body = RateReservationRequestDto(
            puntuacion = puntuacion,
            etiquetas = etiquetas,
            comentario = comentario,
            esAnonima = esAnonima,
            propinaMonto = propinaMonto?.takeIf { it > 0.0 },
            propinaMetodo = if (propinaMonto != null && propinaMonto > 0.0) "billetera" else null
        )
        return safeApiCall(gson) { api.rateReservation(reservationId, body.clientEventId, body) }
    }
}
