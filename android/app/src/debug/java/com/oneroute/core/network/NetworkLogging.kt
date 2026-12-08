package com.oneroute.core.network

import okhttp3.OkHttpClient
import okhttp3.logging.HttpLoggingInterceptor

internal fun OkHttpClient.Builder.attachDebugLogging(enabled: Boolean) {
    if (!enabled) return
    val logging = HttpLoggingInterceptor().apply {
        level = HttpLoggingInterceptor.Level.BASIC
        redactHeader("Authorization")
    }
    addInterceptor(logging)
}
