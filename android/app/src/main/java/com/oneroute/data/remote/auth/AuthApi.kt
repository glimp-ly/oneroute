package com.oneroute.data.remote.auth

import com.google.gson.JsonElement
import com.oneroute.core.network.ApiResponse
import retrofit2.Response
import retrofit2.http.Body
import retrofit2.http.GET
import retrofit2.http.HTTP
import retrofit2.http.PATCH
import retrofit2.http.POST

interface AuthApi {
    @POST("auth/register")
    suspend fun register(@Body body: RegisterRequestDto): Response<ApiResponse<IdResponseDto>>

    @POST("auth/login")
    suspend fun login(@Body body: LoginRequestDto): Response<ApiResponse<LoginResponseDto>>

    @POST("auth/google")
    suspend fun loginWithGoogle(@Body body: GoogleAuthRequestDto): Response<ApiResponse<LoginResponseDto>>

    @POST("auth/google/challenge")
    suspend fun googleSignInChallenge(): Response<ApiResponse<GoogleChallengeDto>>

    @POST("me/google/challenge")
    suspend fun googleLinkChallenge(): Response<ApiResponse<GoogleChallengeDto>>

    @POST("me/google")
    suspend fun linkGoogle(@Body body: GoogleLinkRequestDto): Response<ApiResponse<JsonElement>>

    @POST("auth/refresh")
    suspend fun refresh(@Body body: RefreshRequestDto): Response<ApiResponse<SessionTokensDto>>

    @POST("auth/logout")
    suspend fun logout(): Response<ApiResponse<JsonElement>>

    @POST("auth/otp/send")
    suspend fun sendOtp(@Body body: OtpSendRequestDto): Response<ApiResponse<JsonElement>>

    @POST("auth/otp/verify")
    suspend fun verifyOtp(@Body body: OtpVerifyRequestDto): Response<ApiResponse<JsonElement>>

    @GET("me")
    suspend fun getMe(): Response<ApiResponse<MeProfileDto>>

    @PATCH("me")
    suspend fun patchMe(@Body body: ProfilePatchRequestDto): Response<ApiResponse<JsonElement>>

    @PATCH("me")
    suspend fun patchMePhoto(@Body body: ProfilePatchRequestDto): Response<ApiResponse<PresignedUploadResultDto>>

    @POST("me/device")
    suspend fun registerDevice(@Body body: DeviceDto): Response<ApiResponse<JsonElement>>

    @GET("me/emergency-contacts")
    suspend fun getEmergencyContacts(): Response<ApiResponse<List<EmergencyContactRemoteDto>>>

    @POST("me/emergency-contacts")
    suspend fun addEmergencyContact(@Body body: CreateEmergencyContactRequestDto): Response<ApiResponse<IdResponseDto>>

    @PATCH("me/emergency-contacts")
    suspend fun updateEmergencyContact(@Body body: UpdateEmergencyContactRequestDto): Response<ApiResponse<IdResponseDto>>

    @HTTP(method = "DELETE", path = "me/emergency-contacts", hasBody = true)
    suspend fun deleteEmergencyContact(@Body body: DeleteEmergencyContactRequestDto): Response<ApiResponse<JsonElement>>

    @GET("identity/verification")
    suspend fun getIdentityVerification(): Response<ApiResponse<DniStatusResponseDto>>

    @POST("identity/verification")
    suspend fun submitIdentityVerification(@Body body: IdentityVerificationRequestDto): Response<ApiResponse<ApplicationResultDto>>

    @GET("driver/status")
    suspend fun getDriverStatus(): Response<ApiResponse<DriverStatusResponseDto>>

    @POST("driver/apply")
    suspend fun applyDriver(@Body body: DriverApplyRequestDto): Response<ApiResponse<ApplicationResultDto>>
}
