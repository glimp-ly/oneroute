package com.oneroute.data.remote.messaging

import com.google.gson.JsonElement
import com.oneroute.core.network.ApiResponse
import retrofit2.Response
import retrofit2.http.Body
import retrofit2.http.GET
import retrofit2.http.PATCH
import retrofit2.http.POST
import retrofit2.http.Path
import retrofit2.http.Query

interface MessagingApi {
    @GET("chats")
    suspend fun getChats(): Response<ApiResponse<List<ChatSummaryDto>>>

    @GET("chats/{reserva_id}/messages")
    suspend fun getChatMessages(
        @Path("reserva_id") reservaId: String,
        @Query("page") page: Int = 1,
        @Query("limit") limit: Int = 50
    ): Response<ApiResponse<List<ChatMessageDto>>>

    @POST("chats/{reserva_id}/messages")
    suspend fun sendChatMessage(
        @Path("reserva_id") reservaId: String,
        @Body body: SendChatMessageRequestDto
    ): Response<ApiResponse<ChatMessageDto>>

    @GET("notifications")
    suspend fun getNotifications(
        @Query("page") page: Int = 1,
        @Query("limit") limit: Int = 50
    ): Response<ApiResponse<List<NotificationRemoteDto>>>

    @PATCH("notifications/read")
    suspend fun markNotificationsRead(
        @Query("id") notificationId: String? = null
    ): Response<ApiResponse<JsonElement>>

    @POST("safety/presign-upload")
    suspend fun presignUpload(
        @Body body: SafetyPresignRequestDto
    ): Response<ApiResponse<PresignedUploadResultDto>>

    @POST("sos")
    suspend fun triggerSos(@Body body: CreateSosRequestDto): Response<ApiResponse<SosAlertRemoteDto>>

    @POST("incidents")
    suspend fun createIncident(@Body body: CreateIncidentRequestDto): Response<ApiResponse<IncidentRemoteDto>>

    @POST("reports")
    suspend fun createReport(@Body body: CreateReportRequestDto): Response<ApiResponse<ReportRemoteDto>>

    @GET("reports/received")
    suspend fun getReceivedReports(): Response<ApiResponse<List<ReportRemoteDto>>>

    @POST("reports/{id}/defense")
    suspend fun presentDefense(
        @Path("id") reportId: String,
        @Body body: PresentDefenseRequestDto
    ): Response<ApiResponse<JsonElement>>

    @GET("support/tickets")
    suspend fun getTickets(): Response<ApiResponse<List<SupportTicketRemoteDto>>>

    @POST("support/tickets")
    suspend fun createTicket(
        @Body body: CreateTicketRequestDto
    ): Response<ApiResponse<SupportTicketRemoteDto>>

    @GET("support/tickets/{id}/messages")
    suspend fun getTicketMessages(@Path("id") ticketId: String): Response<ApiResponse<List<TicketMessageRemoteDto>>>

    @POST("support/tickets/{id}/messages")
    suspend fun addTicketMessage(
        @Path("id") ticketId: String,
        @Body body: AddTicketMessageRequestDto
    ): Response<ApiResponse<TicketMessageRemoteDto>>
}
