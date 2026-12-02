package com.oneroute.core.network

import com.google.gson.JsonElement
import kotlinx.coroutines.test.runTest
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import retrofit2.Response
import retrofit2.http.GET
import retrofit2.http.POST
import java.util.concurrent.atomic.AtomicInteger

private interface TestPingApi {
    @GET("me")
    suspend fun getProtected(): Response<ApiResponse<Map<String, String>>>

    @POST("auth/login")
    suspend fun publicLogin(): Response<ApiResponse<Map<String, String>>>
}

class NetworkLayerTest {
    private lateinit var server: MockWebServer

    @Before
    fun setUp() {
        server = MockWebServer()
        server.start()
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    @Test
    fun authInterceptor_attachesBearerOnProtectedRoutes_andSkipsPublicAuthRoutes() = runTest {
        val tokenStore = InMemoryTokenStore(TokenPair("access-123", "refresh-123"))
        val network = NetworkModule(
            baseUrl = server.url("/api/v1/").toString(),
            wsUrl = "ws://localhost/api/v1/ws",
            tokenStore = tokenStore,
            enableLogging = false
        )
        val api = network.createService<TestPingApi>()

        server.enqueue(MockResponse().setResponseCode(200).setBody("""{"success":true,"data":{"ok":"1"},"meta":null,"error":null}"""))
        server.enqueue(MockResponse().setResponseCode(200).setBody("""{"success":true,"data":{"ok":"1"},"meta":null,"error":null}"""))

        val protectedResult = safeApiCall(network.gson) { api.getProtected() }
        val publicResult = safeApiCall(network.gson) { api.publicLogin() }

        assertTrue(protectedResult is ApiResult.Success)
        assertTrue(publicResult is ApiResult.Success)

        val reqProtected = server.takeRequest()
        assertEquals("Bearer access-123", reqProtected.getHeader("Authorization"))

        val reqPublic = server.takeRequest()
        assertNull(reqPublic.getHeader("Authorization"))
    }

    @Test
    fun tokenAuthenticator_rotatesTokensOn401AndRetriesRequestOnce() = runTest {
        val expiredCalls = AtomicInteger(0)
        val tokenStore = InMemoryTokenStore(TokenPair("old-access", "old-refresh"))
        val network = NetworkModule(
            baseUrl = server.url("/api/v1/").toString(),
            wsUrl = "ws://localhost/api/v1/ws",
            tokenStore = tokenStore,
            enableLogging = false,
            onSessionExpired = { expiredCalls.incrementAndGet() }
        )
        val api = network.createService<TestPingApi>()

        // 1) Initial /me -> 401
        server.enqueue(
            MockResponse()
                .setResponseCode(401)
                .setBody("""{"success":false,"data":null,"meta":null,"error":{"code":"TOKEN_EXPIRED","message":"Expirado"}}""")
        )
        // 2) Refresh -> 200 with rotated tokens
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody("""{"success":true,"data":{"access_token":"new-access","refresh_token":"new-refresh"},"meta":null,"error":null}""")
        )
        // 3) Retried /me -> 200
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody("""{"success":true,"data":{"user":"ok"},"meta":{"page":1,"limit":20,"total":1},"error":null}""")
        )

        val result = safeApiCall(network.gson) { api.getProtected() }

        assertTrue(result is ApiResult.Success)
        val success = result as ApiResult.Success
        assertEquals("ok", success.data["user"])
        assertEquals(1L, success.meta?.total)
        assertEquals(0, expiredCalls.get())
        assertEquals("new-access", tokenStore.getTokens()?.accessToken)
        assertEquals("new-refresh", tokenStore.getTokens()?.refreshToken)

        val firstReq = server.takeRequest()
        assertEquals("/api/v1/me", firstReq.path)
        assertEquals("Bearer old-access", firstReq.getHeader("Authorization"))

        val refreshReq = server.takeRequest()
        assertEquals("/api/v1/auth/refresh", refreshReq.path)
        assertTrue(refreshReq.body.readUtf8().contains("old-refresh"))

        val retryReq = server.takeRequest()
        assertEquals("/api/v1/me", retryReq.path)
        assertEquals("Bearer new-access", retryReq.getHeader("Authorization"))
    }

    @Test
    fun tokenAuthenticator_clearsSessionAndTriggersCallbackWhenRefreshFails() = runTest {
        val expiredCalls = AtomicInteger(0)
        val tokenStore = InMemoryTokenStore(TokenPair("old-access", "revoked-refresh"))
        val network = NetworkModule(
            baseUrl = server.url("/api/v1/").toString(),
            wsUrl = "ws://localhost/api/v1/ws",
            tokenStore = tokenStore,
            enableLogging = false,
            onSessionExpired = { expiredCalls.incrementAndGet() }
        )
        val api = network.createService<TestPingApi>()

        server.enqueue(MockResponse().setResponseCode(401).setBody("""{"success":false,"error":{"code":"UNAUTHORIZED","message":"No"}}"""))
        server.enqueue(MockResponse().setResponseCode(401).setBody("""{"success":false,"error":{"code":"UNAUTHORIZED","message":"Sesion invalida"}}"""))

        val result = safeApiCall(network.gson) { api.getProtected() }

        assertTrue(result is ApiResult.Failure)
        assertFalse(tokenStore.hasSession())
        assertEquals(1, expiredCalls.get())
    }

    @Test
    fun apiErrorMapper_parsesContractErrorCodesAndNetworkFailures() = runTest {
        val tokenStore = InMemoryTokenStore()
        val network = NetworkModule(
            baseUrl = server.url("/api/v1/").toString(),
            wsUrl = "ws://localhost/api/v1/ws",
            tokenStore = tokenStore,
            enableLogging = false
        )
        val api = network.createService<TestPingApi>()

        server.enqueue(
            MockResponse()
                .setResponseCode(403)
                .setBody("""{"success":false,"data":null,"meta":null,"error":{"code":"IDENTITY_NOT_VERIFIED","message":"DNI requerido"}}""")
        )

        val forbidden = safeApiCall(network.gson) { api.getProtected() }
        assertTrue(forbidden is ApiResult.Failure)
        val failure = (forbidden as ApiResult.Failure).error
        assertEquals(403, failure.httpStatus)
        assertEquals("IDENTITY_NOT_VERIFIED", failure.code)
        assertTrue(failure.message.contains("DNI"))

        server.shutdown()
        val offline = safeApiCall(network.gson) { api.getProtected() }
        assertTrue(offline is ApiResult.Failure)
        assertEquals("NETWORK_ERROR", (offline as ApiResult.Failure).error.code)
        assertTrue(offline.error.isNetworkError)
    }
}
