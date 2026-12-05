package com.oneroute.core.network

import com.google.gson.Gson
import com.google.gson.annotations.SerializedName
import okhttp3.Authenticator
import okhttp3.Interceptor
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import okhttp3.Route

private val PUBLIC_AUTH_SUFFIXES = listOf("/auth/login", "/auth/register", "/auth/refresh")

private fun isPublicCredentialPath(encodedPath: String): Boolean =
    PUBLIC_AUTH_SUFFIXES.any { encodedPath.endsWith(it) }

/**
 * Attaches Accept JSON and Authorization Bearer header when a session token exists.
 */
class AuthInterceptor(
    private val tokenStore: TokenStore
) : Interceptor {
    override fun intercept(chain: Interceptor.Chain): Response {
        val original = chain.request()
        val builder = original.newBuilder()
            .header("Accept", "application/json")

        val path = original.url.encodedPath
        val skipAuth = original.header("No-Auth") != null
        if (!isPublicCredentialPath(path) && !skipAuth && original.header("Authorization") == null) {
            tokenStore.getTokens()?.accessToken?.takeIf { it.isNotBlank() }?.let { token ->
                builder.header("Authorization", "Bearer $token")
            }
        }
        return chain.proceed(builder.build())
    }
}

private data class RefreshTokenPayload(
    @SerializedName("refresh_token") val refreshToken: String
)

private data class RefreshTokensBody(
    @SerializedName("access_token") val accessToken: String = "",
    @SerializedName("refresh_token") val refreshToken: String = ""
)

/**
 * Performs single-flight refresh token rotation on 401 responses and retries the failed request once.
 */
class TokenAuthenticator(
    private val tokenStore: TokenStore,
    private val refreshBaseUrl: String,
    private val gson: Gson,
    private val refreshClient: OkHttpClient,
    private val onSessionExpired: () -> Unit = {}
) : Authenticator {

    override fun authenticate(route: Route?, response: Response): Request? {
        if (responseCount(response) >= 2) {
            return null
        }
        val path = response.request.url.encodedPath
        if (isPublicCredentialPath(path) || response.request.header("No-Auth") != null) {
            return null
        }

        val failedToken = response.request.header("Authorization")?.removePrefix("Bearer ")?.trim()
        synchronized(this) {
            val currentTokens = tokenStore.getTokens()
            if (currentTokens == null) {
                onSessionExpired()
                return null
            }
            // Another request already rotated the tokens while this thread waited.
            if (!failedToken.isNullOrBlank() && currentTokens.accessToken != failedToken) {
                return response.request.newBuilder()
                    .header("Authorization", "Bearer ${currentTokens.accessToken}")
                    .build()
            }

            val rotated = executeRefresh(currentTokens.refreshToken)
            if (rotated == null) {
                tokenStore.clear()
                onSessionExpired()
                return null
            }

            tokenStore.saveTokens(rotated, persist = true)
            return response.request.newBuilder()
                .header("Authorization", "Bearer ${rotated.accessToken}")
                .build()
        }
    }

    private fun executeRefresh(refreshToken: String): TokenPair? {
        val base = if (refreshBaseUrl.endsWith("/")) refreshBaseUrl else "$refreshBaseUrl/"
        val jsonBody = gson.toJson(RefreshTokenPayload(refreshToken))
        val request = Request.Builder()
            .url("${base}auth/refresh")
            .header("Accept", "application/json")
            .post(jsonBody.toRequestBody("application/json; charset=utf-8".toMediaType()))
            .build()

        return try {
            refreshClient.newCall(request).execute().use { resp ->
                if (!resp.isSuccessful) return null
                val raw = resp.body?.string() ?: return null
                val type = com.google.gson.reflect.TypeToken.getParameterized(
                    ApiResponse::class.java,
                    RefreshTokensBody::class.java
                ).type
                val envelope = gson.fromJson<ApiResponse<RefreshTokensBody>>(raw, type)
                val data = envelope?.data
                if (envelope?.success == true && data != null && data.accessToken.isNotBlank() && data.refreshToken.isNotBlank()) {
                    TokenPair(data.accessToken, data.refreshToken)
                } else {
                    null
                }
            }
        } catch (_: Exception) {
            null
        }
    }

    private fun responseCount(response: Response): Int {
        var count = 1
        var prior = response.priorResponse
        while (prior != null) {
            count++
            prior = prior.priorResponse
        }
        return count
    }
}
