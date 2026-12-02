package com.oneroute.data.remote.bookings

import com.oneroute.core.network.ApiResponse
import retrofit2.Response
import retrofit2.http.Body
import retrofit2.http.DELETE
import retrofit2.http.GET
import retrofit2.http.POST
import retrofit2.http.Path
import retrofit2.http.Query

interface BookingsApi {
    @GET("trips/search")
    suspend fun searchTrips(
        @Query("origin_lat") originLat: Double? = null,
        @Query("origin_lng") originLng: Double? = null,
        @Query("dest_lat") destLat: Double? = null,
        @Query("dest_lng") destLng: Double? = null,
        @Query("seats") seats: Int? = null,
        @Query("date") date: String? = null,
        @Query("page") page: Int? = null,
        @Query("limit") limit: Int? = null
    ): Response<ApiResponse<List<SearchTripItemDto>>>

    @GET("trips/{id}")
    suspend fun getTripDetail(@Path("id") tripId: String): Response<ApiResponse<TripDetailDto>>

    @POST("trips/{id}/quote")
    suspend fun quoteTrip(
        @Path("id") tripId: String,
        @Body body: QuoteRequestDto
    ): Response<ApiResponse<QuoteResponseDto>>

    @POST("trips/{id}/requests")
    suspend fun createRequest(
        @Path("id") tripId: String,
        @Body body: CreateBookingRequestDto
    ): Response<ApiResponse<BookingRequestResultDto>>

    @DELETE("requests/{id}")
    suspend fun cancelRequest(@Path("id") requestOrHoldId: String): Response<ApiResponse<CancelRequestResponseDto>>

    @POST("reservations/{id}/confirm")
    suspend fun confirmReservation(@Path("id") reservationId: String): Response<ApiResponse<ConfirmReservationResponseDto>>

    @GET("reservations/mine")
    suspend fun getMyBookings(): Response<ApiResponse<MyBookingsResponseDto>>

    @POST("reservations/{id}/modify-pickup")
    suspend fun modifyPickup(
        @Path("id") reservationId: String,
        @Body body: ModifyPointRequestDto
    ): Response<ApiResponse<ModifyReservationResponseDto>>

    @POST("reservations/{id}/modify-destination")
    suspend fun modifyDestination(
        @Path("id") reservationId: String,
        @Body body: ModifyPointRequestDto
    ): Response<ApiResponse<ModifyReservationResponseDto>>

    @POST("reservations/{id}/modify-seats")
    suspend fun modifySeats(
        @Path("id") reservationId: String,
        @Body body: ModifySeatsRequestDto
    ): Response<ApiResponse<ModifyReservationResponseDto>>
}
