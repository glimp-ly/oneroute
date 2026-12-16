package com.oneroute.data.remote.payments

import com.oneroute.core.network.ApiResponse
import retrofit2.Response
import retrofit2.http.Body
import retrofit2.http.GET
import retrofit2.http.POST
import retrofit2.http.Path
import retrofit2.http.Query

interface PaymentsApi {
    @GET("wallets")
    suspend fun getWallets(): Response<ApiResponse<WalletOverviewDto>>

    @GET("wallets/{tipo}/movements")
    suspend fun getWalletMovements(
        @Path("tipo") tipo: String = "comisiones",
        @Query("page") page: Int = 1,
        @Query("limit") limit: Int = 50
    ): Response<ApiResponse<List<WalletMovementDto>>>

    @POST("wallets/recharges")
    suspend fun rechargeWallet(
        @Body body: RechargeRequestDto
    ): Response<ApiResponse<RechargeDto>>
}
