package com.oneroute.core.network

import com.google.gson.Gson
import com.google.gson.GsonBuilder
import okhttp3.ConnectionPool
import okhttp3.Dispatcher
import okhttp3.OkHttpClient
import java.util.concurrent.TimeUnit

/**
 * Shared OkHttp runtime (connection pool + dispatcher) and Gson instance across app modules.
 * Clients with distinct interceptors or timeouts derive from baseOkHttpClient.newBuilder().
 */
object SharedHttpRuntime {
    val sharedGson: Gson = GsonBuilder().create()

    private val sharedConnectionPool = ConnectionPool(5, 5, TimeUnit.MINUTES)
    private val sharedDispatcher = Dispatcher()

    val baseOkHttpClient: OkHttpClient = OkHttpClient.Builder()
        .connectionPool(sharedConnectionPool)
        .dispatcher(sharedDispatcher)
        .build()
}
