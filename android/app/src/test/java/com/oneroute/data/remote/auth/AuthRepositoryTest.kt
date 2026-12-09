package com.oneroute.data.remote.auth

import com.oneroute.core.navigation.AppState
import com.oneroute.core.network.ApiResult
import com.oneroute.core.network.InMemoryTokenStore
import com.oneroute.core.network.NetworkModule
import com.oneroute.core.network.TokenPair
import kotlinx.coroutines.test.runTest
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class AuthRepositoryTest {
    private lateinit var server: MockWebServer
    private lateinit var tokenStore: InMemoryTokenStore
    private lateinit var repo: AuthRepository

    @Before
    fun setUp() {
        server = MockWebServer()
        server.start()
        tokenStore = InMemoryTokenStore()
        val network = NetworkModule(
            baseUrl = server.url("/api/v1/").toString(),
            wsUrl = "ws://localhost/api/v1/ws",
            tokenStore = tokenStore,
            enableLogging = false
        )
        repo = AuthRepository(
            api = network.createService(),
            tokenStore = tokenStore,
            gson = network.gson
        )
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    @Test
    fun login_sendsSnakeCaseBodyAndPersistsTokens() = runTest {
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                  "success": true,
                  "data": {
                    "access_token": "jwt-access",
                    "refresh_token": "opaque-refresh",
                    "roles": ["pasajero", "conductor"],
                    "user": {
                      "id": "11111111-1111-1111-1111-111111111111",
                      "nombres": "Sofia",
                      "apellidos": "Morales",
                      "correo": "sofia@oneroute.pe",
                      "telefono": "+51987654321",
                      "identidad_verificada": true,
                      "driver_approved": true,
                      "calificacion_pasajero": 4.9,
                      "calificacion_conductor": 4.95,
                      "total_viajes_pasajero": 12,
                      "total_viajes_conductor": 20,
                      "roles": ["pasajero", "conductor"]
                    }
                  }
                }
                """.trimIndent()
            )
        )

        val result = repo.login("  SOFIA@ONEROUTE.PE ", "Password123!", rememberMe = true)
        assertTrue(result is ApiResult.Success)
        val login = (result as ApiResult.Success).data
        assertEquals("jwt-access", tokenStore.getTokens()?.accessToken)
        assertEquals("opaque-refresh", tokenStore.getTokens()?.refreshToken)
        assertTrue(login.user?.identidadVerificada == true)

        val req = server.takeRequest()
        assertEquals("/api/v1/auth/login", req.path)
        val body = req.body.readUtf8()
        assertTrue(body.contains(""""correo":"sofia@oneroute.pe""""))
        assertTrue(body.contains(""""password":"Password123!""""))
    }

    @Test
    fun registerAndLogin_registersWithConsentsAndPeruPhoneThenLogsIn() = runTest {
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """{"success":true,"data":{"id":"22222222-2222-2222-2222-222222222222"}}"""
            )
        )
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """{"success":true,"data":{"access_token":"a1","refresh_token":"r1","roles":["pasajero"],"user":{"id":"22222222-2222-2222-2222-222222222222","nombres":"Luis","apellidos":"Gomez","correo":"luis@oneroute.pe"}}}"""
            )
        )

        val result = repo.registerAndLogin(
            fullName = "Luis Alberto Gomez Perez",
            email = "Luis@OneRoute.pe",
            phone = "987 654 321",
            password = "Password123!",
            acceptedTerms = true,
            acceptedPromos = false
        )

        assertTrue(result is ApiResult.Success)
        assertEquals("a1", tokenStore.getTokens()?.accessToken)

        val regReq = server.takeRequest()
        assertEquals("/api/v1/auth/register", regReq.path)
        val regBody = regReq.body.readUtf8()
        assertTrue(regBody.contains(""""nombres":"Luis Alberto""""))
        assertTrue(regBody.contains(""""apellidos":"Gomez Perez""""))
        assertTrue(regBody.contains(""""telefono":"+51987654321""""))
        assertTrue(regBody.contains(""""consentimientos":"""))

        val loginReq = server.takeRequest()
        assertEquals("/api/v1/auth/login", loginReq.path)
    }

    @Test
    fun otpRecovery_sendsExpectedPropositoAndFields() = runTest {
        server.enqueue(MockResponse().setResponseCode(200).setBody("""{"success":true,"data":null}"""))
        server.enqueue(MockResponse().setResponseCode(200).setBody("""{"success":true,"data":null}"""))

        val send = repo.sendPasswordRecoveryOtp("User@OneRoute.pe")
        val verify = repo.verifyPasswordRecoveryOtp("User@OneRoute.pe", "123456", "NewPass123!")

        assertTrue(send is ApiResult.Success)
        assertTrue(verify is ApiResult.Success)

        val req1 = server.takeRequest()
        assertEquals("/api/v1/auth/otp/send", req1.path)
        val body1 = req1.body.readUtf8()
        assertTrue(body1.contains(""""proposito":"recuperar_password""""))
        assertTrue(body1.contains(""""destino":"user@oneroute.pe""""))

        val req2 = server.takeRequest()
        assertEquals("/api/v1/auth/otp/verify", req2.path)
        val body2 = req2.body.readUtf8()
        assertTrue(body2.contains(""""codigo":"123456""""))
        assertTrue(body2.contains(""""password":"NewPass123!""""))
    }

    @Test
    fun otpEmailVerification_sendsExpectedPropositoAndFields() = runTest {
        server.enqueue(MockResponse().setResponseCode(200).setBody("""{"success":true,"data":null}"""))
        server.enqueue(MockResponse().setResponseCode(200).setBody("""{"success":true,"data":null}"""))

        val send = repo.sendEmailVerificationOtp("  User@OneRoute.pe ")
        val verify = repo.verifyEmailOtp("  User@OneRoute.pe ", " 654321 ")

        assertTrue(send is ApiResult.Success)
        assertTrue(verify is ApiResult.Success)

        val req1 = server.takeRequest()
        assertEquals("POST", req1.method)
        assertEquals("/api/v1/auth/otp/send", req1.path)
        val body1 = req1.body.readUtf8()
        assertTrue(body1.contains(""""proposito":"verificar_correo""""))
        assertTrue(body1.contains(""""destino":"user@oneroute.pe""""))

        val req2 = server.takeRequest()
        assertEquals("POST", req2.method)
        assertEquals("/api/v1/auth/otp/verify", req2.path)
        val body2 = req2.body.readUtf8()
        assertTrue(body2.contains(""""proposito":"verificar_correo""""))
        assertTrue(body2.contains(""""destino":"user@oneroute.pe""""))
        assertTrue(body2.contains(""""codigo":"654321""""))
    }

    @Test
    fun emergencyContacts_fetchAndDeleteUseContractPaths() = runTest {
        tokenStore.saveTokens(com.oneroute.core.network.TokenPair("acc", "ref"))
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """{"success":true,"data":[{"id":"ec-1","nombre":"Maria","parentesco":"Madre","telefono":"+51999888777","es_principal":true}]}"""
            )
        )
        server.enqueue(MockResponse().setResponseCode(200).setBody("""{"success":true,"data":null}"""))

        val listRes = repo.fetchEmergencyContacts()
        assertTrue(listRes is ApiResult.Success)
        val contacts = (listRes as ApiResult.Success).data
        assertEquals(1, contacts.size)
        assertEquals("Maria", contacts.first().name)
        assertTrue(contacts.first().isPrimary)

        val delRes = repo.deleteEmergencyContact("ec-1")
        assertTrue(delRes is ApiResult.Success)

        server.takeRequest()
        val delReq = server.takeRequest()
        assertEquals("DELETE", delReq.method)
        assertEquals("/api/v1/me/emergency-contacts", delReq.path)
        assertTrue(delReq.body.readUtf8().contains(""""id":"ec-1""""))
    }

    @Test
    fun logout_clearsLocalTokensEvenWhenServerFails() = runTest {
        tokenStore.saveTokens(com.oneroute.core.network.TokenPair("acc", "ref"))
        server.enqueue(MockResponse().setResponseCode(500).setBody("""{"success":false,"error":{"code":"INTERNAL_ERROR"}}"""))

        repo.logout()
        assertFalse(tokenStore.hasSession())
    }

    @Test
    fun authenticateWithGoogle_sendsSnakeCasePayloadAndPersistsTokens() = runTest {
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                  "success": true,
                  "data": {
                    "access_token": "google-jwt-access",
                    "refresh_token": "google-opaque-refresh",
                    "is_new_user": true,
                    "roles": ["pasajero"],
                    "user": {
                      "id": "33333333-3333-3333-3333-333333333333",
                      "nombres": "Camila",
                      "apellidos": "Vargas",
                      "correo": "camila@gmail.com",
                      "telefono": "",
                      "roles": ["pasajero"]
                    }
                  }
                }
                """.trimIndent()
            )
        )

        val result = repo.authenticateWithGoogle(
            idToken = "  google-id-token-123  ",
            acceptedTerms = true,
            acceptedPromos = false,
            rememberMe = true
        )

        assertTrue(result is ApiResult.Success)
        val data = (result as ApiResult.Success).data
        assertTrue(data.isNewUser)
        assertEquals("google-jwt-access", tokenStore.getTokens()?.accessToken)
        assertEquals("google-opaque-refresh", tokenStore.getTokens()?.refreshToken)

        val req = server.takeRequest()
        assertEquals("/api/v1/auth/google", req.path)
        val body = req.body.readUtf8()
        assertTrue(body.contains(""""id_token":"google-id-token-123""""))
        assertTrue(body.contains(""""consentimientos":"""))
    }

    @Test
    fun googleLinkUsesSeparateChallengeAndPreservesSession() = runTest {
        tokenStore.saveTokens(TokenPair("one-route-access", "one-route-refresh"), persist = true)
        server.enqueue(MockResponse().setBody("""{"success":true,"data":{"nonce":"public-challenge"}}"""))
        server.enqueue(MockResponse().setBody("""{"success":true,"data":{"nonce":"link-challenge"}}"""))
        server.enqueue(MockResponse().setBody("""{"success":true}"""))

        assertEquals("public-challenge", (repo.googleChallenge(false) as ApiResult.Success).data.nonce)
        assertEquals("link-challenge", (repo.googleChallenge(true) as ApiResult.Success).data.nonce)
        assertTrue(repo.linkGoogle("google-token") is ApiResult.Success)
        assertEquals("/api/v1/auth/google/challenge", server.takeRequest().path)
        assertEquals("/api/v1/me/google/challenge", server.takeRequest().path)
        val link = server.takeRequest()
        assertEquals("/api/v1/me/google", link.path)
        assertEquals("""{"id_token":"google-token"}""", link.body.readUtf8())
        assertEquals("one-route-access", tokenStore.getTokens()?.accessToken)
    }

    @Test
    fun googleLoginDoesNotAssumeTermsWereAccepted() = runTest {
        server.enqueue(MockResponse().setResponseCode(409).setBody(
            """{"success":false,"error":{"code":"GOOGLE_CONSENT_REQUIRED"}}"""
        ))
        assertTrue(repo.authenticateWithGoogle("google-token") is ApiResult.Failure)
        assertTrue(server.takeRequest().body.readUtf8().contains("\"consentimientos\":[]"))
    }

    @Test
    fun splitFullName_handlesSingleTwoAndMultipleWords() {
        assertEquals("Ana" to "", splitFullName("Ana"))
        assertEquals("Ana" to "Perez", splitFullName("Ana Perez"))
        assertEquals("Ana Maria" to "Perez Diaz", splitFullName("Ana Maria Perez Diaz"))
    }

    @Test
    fun updateProfileDetailsSavesDepartmentAndAllowsEmptySurname() = runTest {
        server.enqueue(MockResponse().setResponseCode(200).setBody("""{"success":true}"""))
        server.enqueue(MockResponse().setBody(
            """{"success":true,"data":{"id":"123","nombres":"Glimp","apellidos":"","departamento":"15","perfil_inicial_pendiente":false}}"""
        ))

        val result = repo.updateProfileDetails(" Glimp ", "", "15") as ApiResult.Success
        val patch = server.takeRequest()
        assertEquals("PATCH", patch.method)
        assertEquals("/api/v1/me", patch.path)
        val body = com.google.gson.JsonParser.parseString(patch.body.readUtf8()).asJsonObject
        assertEquals("Glimp", body["nombres"].asString)
        assertEquals("", body["apellidos"].asString)
        assertEquals("15", body["departamento"].asString)
        assertEquals("GET", server.takeRequest().method)
        assertFalse(result.data.perfilInicialPendiente)
        assertFalse(ProfileDetails(result.data.nombres, result.data.apellidos, result.data.departamento).needsUpdate)
    }

    @Test
    fun existingAccountNoticeSurvivesNotificationRefreshUntilProfileIsComplete() {
        val state = AppState()
        assertTrue(ProfileDetails("Glimp", displaySurname("OneRoute")).needsUpdate)
        assertEquals("", displaySurname("OneRoute"))
        state.setProfileUpdateNotice(true)
        val notice = state.notifications.single { it.actionLabel == "Actualizar datos" }
        state.markNotificationRead(notice.id)
        state.replaceNotifications(emptyList())
        state.setProfileUpdateNotice(true)
        assertTrue(state.notifications.single().read)
        state.setProfileUpdateNotice(false)
        assertTrue(state.notifications.isEmpty())
    }

    @Test
    fun requestProfilePhotoUpload_patchesMeAndReturnsPresignedUrl() = runTest {
        tokenStore.saveTokens(TokenPair("acc", "ref"))
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                  "success": true,
                  "data": {
                    "url": "https://r2.oneroute.pe/public-media/avatars/u1.webp?sig=abc",
                    "method": "PUT",
                    "bucket": "public-media",
                    "object_key": "avatars/u1.webp",
                    "public_url": "https://cdn.oneroute.pe/avatars/u1.webp",
                    "expires_at": "2026-12-07T02:00:00Z",
                    "headers": {
                      "Content-Type": "image/webp"
                    }
                  }
                }
                """.trimIndent()
            )
        )

        val result = repo.requestProfilePhotoUpload(mimeType = "image/webp", contentLength = 42000L)
        assertTrue(result is ApiResult.Success)
        val data = (result as ApiResult.Success).data
        assertEquals("https://r2.oneroute.pe/public-media/avatars/u1.webp?sig=abc", data.url)
        assertEquals("public-media", data.bucket)
        assertEquals("avatars/u1.webp", data.objectKey)
        assertEquals("https://cdn.oneroute.pe/avatars/u1.webp", data.publicUrl)
        assertEquals("image/webp", data.headers["Content-Type"])

        val req = server.takeRequest()
        assertEquals("PATCH", req.method)
        assertEquals("/api/v1/me", req.path)
        val body = req.body.readUtf8()
        assertTrue(body.contains(""""foto_perfil":"""))
        assertTrue(body.contains(""""mime_type":"image/webp""""))
        assertTrue(body.contains(""""content_length":42000"""))
    }

    @Test
    fun getIdentityVerification_parsesStatusAndDocuments() = runTest {
        tokenStore.saveTokens(TokenPair("acc", "ref"))
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                  "success": true,
                  "data": {
                    "id": "ver-101",
                    "estado": "en_revision",
                    "motivo_rechazo": null,
                    "documentos": [
                      {
                        "id": "doc-1",
                        "tipo": "dni",
                        "estado": "pendiente",
                        "url": "https://r2.oneroute.pe/private-docs/kyc/dni.jpg?sig=1"
                      }
                    ]
                  }
                }
                """.trimIndent()
            )
        )

        val result = repo.getIdentityVerification()
        assertTrue(result is ApiResult.Success)
        val data = (result as ApiResult.Success).data
        assertEquals("ver-101", data.id)
        assertEquals("en_revision", data.estado)
        assertEquals(1, data.documentos.size)
        assertEquals("dni", data.documentos.first().tipo)

        val req = server.takeRequest()
        assertEquals("GET", req.method)
        assertEquals("/api/v1/identity/verification", req.path)
    }

    @Test
    fun submitIdentityVerification_postsDniPayloadAndReturnsPresignedUploads() = runTest {
        tokenStore.saveTokens(TokenPair("acc", "ref"))
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                  "success": true,
                  "data": {
                    "id": "app-201",
                    "estado": "pendiente",
                    "documentos": [
                      {
                        "url": "https://r2.oneroute.pe/private-docs/kyc/dni.jpg?sig=put1",
                        "method": "PUT",
                        "bucket": "private-docs",
                        "object_key": "kyc/dni.jpg",
                        "headers": {
                          "Content-Type": "image/jpeg"
                        }
                      }
                    ]
                  }
                }
                """.trimIndent()
            )
        )

        val result = repo.submitIdentityVerification(
            dniNumber = " 71234567 ",
            docs = listOf(
                IdentityDocumentRequestDto(
                    tipoDocumento = "dni",
                    mimeType = "image/jpeg",
                    contentLength = 123456L
                )
            )
        )
        assertTrue(result is ApiResult.Success)
        val data = (result as ApiResult.Success).data
        assertEquals("app-201", data.id)
        assertEquals("pendiente", data.estado)
        assertEquals(1, data.documentos.size)
        assertEquals("private-docs", data.documentos.first().bucket)

        val req = server.takeRequest()
        assertEquals("POST", req.method)
        assertEquals("/api/v1/identity/verification", req.path)
        val body = req.body.readUtf8()
        assertTrue(body.contains(""""numero_documento":"71234567""""))
        assertTrue(body.contains(""""tipo_documento":"DNI""""))
        assertTrue(body.contains(""""tipo_documento":"dni""""))
        assertTrue(body.contains(""""mime_type":"image/jpeg""""))
        assertTrue(body.contains(""""content_length":123456"""))
    }

    @Test
    fun getDriverStatus_parsesVehiclesAndDocuments() = runTest {
        tokenStore.saveTokens(TokenPair("acc", "ref"))
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                  "success": true,
                  "data": {
                    "id": "drv-301",
                    "estado": "aprobado",
                    "vehiculos": [
                      {
                        "id": "veh-1",
                        "placa": "ABC-123",
                        "marca": "Toyota",
                        "modelo": "Yaris",
                        "anio": 2022,
                        "color": "Plata",
                        "capacidad_pasajeros": 4,
                        "estado": "aprobado"
                      }
                    ],
                    "documentos": [
                      {
                        "id": "doc-soat",
                        "tipo": "soat",
                        "estado": "aprobado",
                        "url": "https://r2.oneroute.pe/private-docs/driver/soat.pdf?sig=2"
                      }
                    ]
                  }
                }
                """.trimIndent()
            )
        )

        val result = repo.getDriverStatus()
        assertTrue(result is ApiResult.Success)
        val data = (result as ApiResult.Success).data
        assertEquals("drv-301", data.id)
        assertEquals("aprobado", data.estado)
        val vehicles = data.parsedVehicles()
        assertEquals(1, vehicles.size)
        assertEquals("ABC-123", vehicles.first().placa)
        assertEquals("Toyota", vehicles.first().marca)
        assertEquals("Yaris", vehicles.first().modelo)
        assertEquals(2022, vehicles.first().anio)
        assertEquals(4, vehicles.first().capacidadPasajeros)
        assertEquals(1, data.documentos.size)

        val req = server.takeRequest()
        assertEquals("GET", req.method)
        assertEquals("/api/v1/driver/status", req.path)
    }

    @Test
    fun applyDriver_postsVehicleAndThreeDocumentsReturningPresignedUrls() = runTest {
        tokenStore.saveTokens(TokenPair("acc", "ref"))
        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                  "success": true,
                  "data": {
                    "id": "drv-app-401",
                    "estado": "pendiente",
                    "documentos": [
                      {"url": "https://r2.oneroute.pe/private-docs/lic.jpg", "method": "PUT", "object_key": "driver/lic.jpg"},
                      {"url": "https://r2.oneroute.pe/private-docs/soat.pdf", "method": "PUT", "object_key": "driver/soat.pdf"},
                      {"url": "https://r2.oneroute.pe/private-docs/tp.jpg", "method": "PUT", "object_key": "driver/tp.jpg"}
                    ]
                  }
                }
                """.trimIndent()
            )
        )

        val request = DriverApplyRequestDto(
            vehiculo = DriverVehicleRequestDto(
                placa = "XYZ-987",
                marca = "Hyundai",
                modelo = "Accent",
                anio = 2021,
                color = "Blanco",
                capacidadPasajeros = 4
            ),
            documentos = listOf(
                IdentityDocumentRequestDto("licencia", "image/jpeg", 54000L),
                IdentityDocumentRequestDto("soat", "application/pdf", 88000L),
                IdentityDocumentRequestDto("tarjeta_propiedad", "image/png", 61000L)
            )
        )

        val result = repo.applyDriver(request)
        assertTrue(result is ApiResult.Success)
        val data = (result as ApiResult.Success).data
        assertEquals("drv-app-401", data.id)
        assertEquals("pendiente", data.estado)
        assertEquals(3, data.documentos.size)

        val req = server.takeRequest()
        assertEquals("POST", req.method)
        assertEquals("/api/v1/driver/apply", req.path)
        val body = req.body.readUtf8()
        assertTrue(body.contains(""""placa":"XYZ-987""""))
        assertTrue(body.contains(""""marca":"Hyundai""""))
        assertTrue(body.contains(""""modelo":"Accent""""))
        assertTrue(body.contains(""""color":"Blanco""""))
        assertTrue(body.contains(""""capacidad_pasajeros":4"""))
        assertTrue(body.contains(""""tipo_documento":"licencia""""))
        assertTrue(body.contains(""""tipo_documento":"soat""""))
        assertTrue(body.contains(""""tipo_documento":"tarjeta_propiedad""""))
    }
}
