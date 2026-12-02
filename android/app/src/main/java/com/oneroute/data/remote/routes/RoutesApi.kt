package com.oneroute.data.remote.routes

import com.oneroute.core.network.ApiResponse
import retrofit2.Response
import retrofit2.http.Body
import retrofit2.http.GET
import retrofit2.http.PATCH
import retrofit2.http.POST
import retrofit2.http.Path
import retrofit2.http.Query

/**
 * Endpoints del Modulo 2 (routes_trips) bajo /api/v1, segun
 * backend/internal/modules/routes_trips/routes.go.
 */
interface RoutesApi {
    @POST("routes/preview")
    suspend fun previewRoute(@Body body: PreviewRouteRequestDto): Response<ApiResponse<PreviewRouteResponseDto>>

    @POST("routes")
    suspend fun createRoute(@Body body: CreateRouteRequestDto): Response<ApiResponse<CreateRouteResponseDto>>

    @GET("routes/mine")
    suspend fun listMyRoutes(
        @Query("page") page: Int? = null,
        @Query("limit") limit: Int? = null
    ): Response<ApiResponse<List<RouteSummaryDto>>>

    @POST("trips")
    suspend fun createTrip(@Body body: CreateTripRequestDto): Response<ApiResponse<CreateTripResponseDto>>

    @GET("trips/mine/driver")
    suspend fun listDriverTrips(
        @Query("estado") estado: String? = null,
        @Query("page") page: Int? = null,
        @Query("limit") limit: Int? = null
    ): Response<ApiResponse<List<DriverTripDto>>>

    @PATCH("trips/{id}/accepting")
    suspend fun toggleAccepting(
        @Path("id") tripId: String,
        @Body body: ToggleAcceptingRequestDto
    ): Response<ApiResponse<ToggleAcceptingResponseDto>>

    @GET("trips/{id}/requests")
    suspend fun listPendingRequests(@Path("id") tripId: String): Response<ApiResponse<List<PendingRequestDto>>>

    @POST("trips/{id}/cancel")
    suspend fun cancelTrip(
        @Path("id") tripId: String,
        @Body body: CancelTripRequestDto
    ): Response<ApiResponse<CancelTripResponseDto>>

    @POST("requests/{id}/accept")
    suspend fun acceptRequest(@Path("id") requestId: String): Response<ApiResponse<AcceptRequestResponseDto>>

    @POST("requests/{id}/reject")
    suspend fun rejectRequest(
        @Path("id") requestId: String,
        @Body body: RejectRequestRequestDto
    ): Response<ApiResponse<RejectRequestResponseDto>>

    /** Lectura del Modulo 1 para obtener el vehiculo aprobado con el que se publica. */
    @GET("driver/status")
    suspend fun getDriverVehicles(): Response<ApiResponse<DriverVehiclesStatusDto>>
}
