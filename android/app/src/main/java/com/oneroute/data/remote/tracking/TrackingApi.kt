package com.oneroute.data.remote.tracking

import com.oneroute.core.network.ApiResponse
import retrofit2.Response
import retrofit2.http.Body
import retrofit2.http.DELETE
import retrofit2.http.GET
import retrofit2.http.Header
import retrofit2.http.Headers
import retrofit2.http.POST
import retrofit2.http.Path

/**
 * Contrato REST del Modulo 4 (active_trip_gps) segun contexto_OR/04.
 * Las rutas son relativas a BuildConfig.API_BASE_URL (.../api/v1/).
 */
interface TrackingApi {
    @POST("trips/{tripId}/start")
    suspend fun startTrip(
        @Path("tripId") tripId: String
    ): Response<ApiResponse<StartTripResponseDto>>

    @POST("trips/{tripId}/gps")
    suspend fun sendGps(
        @Path("tripId") tripId: String,
        @Header("Idempotency-Key") idempotencyKey: String,
        @Body body: SendGpsRequestDto
    ): Response<ApiResponse<GpsBatchResponseDto>>

    @POST("trips/{tripId}/complete")
    suspend fun completeTrip(
        @Path("tripId") tripId: String
    ): Response<ApiResponse<CompleteTripResponseDto>>

    @POST("reservations/{reservationId}/arrived")
    suspend fun markArrived(
        @Path("reservationId") reservationId: String
    ): Response<ApiResponse<ArrivalResponseDto>>

    @POST("reservations/{reservationId}/extend-wait")
    suspend fun extendWait(
        @Path("reservationId") reservationId: String,
        @Body body: ExtendWaitRequestDto
    ): Response<ApiResponse<ArrivalResponseDto>>

    @POST("reservations/{reservationId}/no-show")
    suspend fun declareNoShow(
        @Path("reservationId") reservationId: String,
        @Body body: NoShowRequestDto
    ): Response<ApiResponse<NoShowResponseDto>>

    @POST("reservations/{reservationId}/board")
    suspend fun boardPassenger(
        @Path("reservationId") reservationId: String
    ): Response<ApiResponse<BoardResponseDto>>

    @POST("reservations/{reservationId}/early-finish")
    suspend fun earlyFinish(
        @Path("reservationId") reservationId: String,
        @Body body: EarlyFinishRequestDto
    ): Response<ApiResponse<EarlyFinishResponseDto>>

    @POST("reservations/{reservationId}/cancel")
    suspend fun cancelReservation(
        @Path("reservationId") reservationId: String,
        @Body body: CancelReservationRequestDto
    ): Response<ApiResponse<CancelReservationResponseDto>>

    @POST("trips/{tripId}/tracking-links")
    suspend fun createTrackingLink(
        @Path("tripId") tripId: String,
        @Body body: CreateTrackingLinkRequestDto
    ): Response<ApiResponse<TrackingLinkResponseDto>>

    @DELETE("tracking-links/{linkId}")
    suspend fun revokeTrackingLink(
        @Path("linkId") linkId: String
    ): Response<ApiResponse<RevokeTrackingLinkResponseDto>>

    /**
     * Endpoint publico: no requiere cuenta. La cabecera No-Auth evita que
     * AuthInterceptor adjunte un Bearer innecesario a esta ruta.
     */
    @Headers("No-Auth: true")
    @GET("tracking/{token}")
    suspend fun getPublicTracking(
        @Path("token") token: String
    ): Response<ApiResponse<PublicTrackingResponseDto>>

    @POST("reservations/{reservationId}/rate")
    suspend fun rateReservation(
        @Path("reservationId") reservationId: String,
        @Header("Idempotency-Key") idempotencyKey: String,
        @Body body: RateReservationRequestDto
    ): Response<ApiResponse<RateReservationResponseDto>>
}
