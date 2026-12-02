package com.oneroute.core.network

import com.google.gson.Gson
import com.google.gson.GsonBuilder
import com.oneroute.BuildConfig
import okhttp3.OkHttpClient
import okhttp3.logging.HttpLoggingInterceptor
import retrofit2.Retrofit
import retrofit2.converter.gson.GsonConverterFactory
import java.util.concurrent.TimeUnit

/**
 * Shared HTTP, JSON, Auth, and WebSocket container owned by the lead architect.
 * Each feature module creates its own Retrofit service interface via createService().
 */
class NetworkModule(
    baseUrl: String = BuildConfig.API_BASE_URL,
    wsUrl: String = BuildConfig.WS_URL,
    val tokenStore: TokenStore,
    enableLogging: Boolean = BuildConfig.DEBUG,
    onSessionExpired: () -> Unit = {}
) {
    val normalizedBaseUrl: String = if (baseUrl.endsWith("/")) baseUrl else "$baseUrl/"

    val gson: Gson = GsonBuilder().create()

    private val refreshClient: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(15, TimeUnit.SECONDS)
        .writeTimeout(15, TimeUnit.SECONDS)
        .build()

    val okHttpClient: OkHttpClient = OkHttpClient.Builder().apply {
        connectTimeout(15, TimeUnit.SECONDS)
        readTimeout(15, TimeUnit.SECONDS)
        writeTimeout(15, TimeUnit.SECONDS)
        addInterceptor(AuthInterceptor(tokenStore))
        authenticator(
            TokenAuthenticator(
                tokenStore = tokenStore,
                refreshBaseUrl = normalizedBaseUrl,
                gson = gson,
                refreshClient = refreshClient,
                onSessionExpired = onSessionExpired
            )
        )
        if (enableLogging) {
            val logging = HttpLoggingInterceptor().apply {
                level = HttpLoggingInterceptor.Level.BASIC
                redactHeader("Authorization")
            }
            addInterceptor(logging)
        }
    }.build()

    val retrofit: Retrofit = Retrofit.Builder()
        .baseUrl(normalizedBaseUrl)
        .client(okHttpClient)
        .addConverterFactory(GsonConverterFactory.create(gson))
        .build()

    val webSocketClient: RealtimeWebSocketClient = RealtimeWebSocketClient(
        wsUrl = wsUrl,
        okHttpClient = okHttpClient,
        gson = gson
    )

    inline fun <reified T> createService(): T = retrofit.create(T::class.java)
}
