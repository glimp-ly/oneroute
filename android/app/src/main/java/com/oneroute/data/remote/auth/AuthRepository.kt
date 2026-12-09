package com.oneroute.data.remote.auth

import com.google.gson.Gson
import com.oneroute.core.network.ApiError
import com.oneroute.core.network.ApiResult
import com.oneroute.core.network.TokenPair
import com.oneroute.core.network.TokenStore
import com.oneroute.core.network.safeApiCall
import com.oneroute.core.network.safeEmptyApiCall
import com.oneroute.data.model.EmergencyContact

class AuthRepository(
    private val api: AuthApi,
    private val tokenStore: TokenStore,
    private val gson: Gson
) {
    fun hasStoredSession(): Boolean = tokenStore.hasSession()

    fun currentAccessToken(): String? = tokenStore.getTokens()?.accessToken

    suspend fun login(
        email: String,
        password: String,
        rememberMe: Boolean = true,
        device: DeviceDto? = null
    ): ApiResult<LoginResponseDto> {
        val result = safeApiCall(gson) {
            api.login(
                LoginRequestDto(
                    correo = email.trim().lowercase(),
                    password = password,
                    dispositivo = device
                )
            )
        }
        if (result is ApiResult.Success) {
            val data = result.data
            if (data.accessToken.isNotBlank() && data.refreshToken.isNotBlank()) {
                tokenStore.saveTokens(
                    TokenPair(data.accessToken, data.refreshToken),
                    persist = rememberMe
                )
            }
        }
        return result
    }

    suspend fun registerAndLogin(
        fullName: String,
        email: String,
        phone: String,
        password: String,
        acceptedTerms: Boolean,
        acceptedPromos: Boolean
    ): ApiResult<LoginResponseDto> {
        val (nombres, apellidos) = splitFullName(fullName)
        val cleanEmail = email.trim().lowercase()
        val consents = buildList {
            add(ConsentDto("terminos_condiciones", "1.0", acceptedTerms))
            add(ConsentDto("politica_privacidad", "1.0", acceptedTerms))
            add(ConsentDto("comunicaciones_comerciales", "1.0", acceptedPromos))
        }
        val registerResult = safeApiCall(gson) {
            api.register(
                RegisterRequestDto(
                    nombres = nombres,
                    apellidos = apellidos,
                    correo = cleanEmail,
                    telefono = normalizePeruPhone(phone),
                    password = password,
                    consentimientos = consents
                )
            )
        }
        return when (registerResult) {
            is ApiResult.Failure -> registerResult
            is ApiResult.Success -> login(cleanEmail, password, rememberMe = true)
        }
    }

    suspend fun googleChallenge(linking: Boolean): ApiResult<GoogleChallengeDto> = safeApiCall(gson) {
        if (linking) api.googleLinkChallenge() else api.googleSignInChallenge()
    }

    suspend fun linkGoogle(idToken: String): ApiResult<Unit> = safeEmptyApiCall(gson) {
        api.linkGoogle(GoogleLinkRequestDto(idToken.trim()))
    }

    suspend fun authenticateWithGoogle(
        idToken: String,
        acceptedTerms: Boolean = false,
        acceptedPromos: Boolean = false,
        rememberMe: Boolean = true,
        device: DeviceDto? = null
    ): ApiResult<LoginResponseDto> {
        val consents = if (acceptedTerms) buildList {
            add(ConsentDto("terminos_condiciones", "1.0", true))
            add(ConsentDto("politica_privacidad", "1.0", true))
            add(ConsentDto("comunicaciones_comerciales", "1.0", acceptedPromos))
        } else emptyList()
        val result = safeApiCall(gson) {
            api.loginWithGoogle(
                GoogleAuthRequestDto(
                    idToken = idToken.trim(),
                    dispositivo = device,
                    consentimientos = consents
                )
            )
        }
        if (result is ApiResult.Success) {
            val data = result.data
            if (data.accessToken.isNotBlank() && data.refreshToken.isNotBlank()) {
                tokenStore.saveTokens(
                    TokenPair(data.accessToken, data.refreshToken),
                    persist = rememberMe
                )
            }
        }
        return result
    }

    suspend fun restoreSession(): ApiResult<MeProfileDto> {
        if (!tokenStore.hasSession()) {
            return ApiResult.Failure(
                ApiError(
                    httpStatus = 401,
                    code = "UNAUTHORIZED",
                    message = "No existe sesion activa guardada."
                )
            )
        }
        val result = safeApiCall(gson) { api.getMe() }
        if (result is ApiResult.Failure && result.error.httpStatus == 401) {
            tokenStore.clear()
        }
        return result
    }

    suspend fun getMe(): ApiResult<MeProfileDto> =
        safeApiCall(gson) { api.getMe() }

    suspend fun updateProfileDetails(
        name: String,
        surname: String,
        department: String
    ): ApiResult<MeProfileDto> {
        val patchResult = safeEmptyApiCall(gson) {
            api.patchMe(ProfilePatchRequestDto(
                nombres = name.trim(),
                apellidos = surname.trim(),
                departamento = department
            ))
        }
        return when (patchResult) {
            is ApiResult.Failure -> patchResult
            is ApiResult.Success -> getMe()
        }
    }

    suspend fun requestProfilePhotoUpload(
        mimeType: String,
        contentLength: Long
    ): ApiResult<PresignedUploadResultDto> {
        val result = safeApiCall(gson) {
            api.patchMePhoto(
                ProfilePatchRequestDto(
                    fotoPerfil = UploadMetadataDto(
                        mimeType = mimeType,
                        contentLength = contentLength
                    )
                )
            )
        }
        return when (result) {
            is ApiResult.Failure -> result
            is ApiResult.Success -> {
                if (result.data.url.isBlank()) {
                    ApiResult.Failure(
                        ApiError(
                            httpStatus = 200,
                            code = "INVALID_UPLOAD_URL",
                            message = "No se recibio una URL de carga valida."
                        )
                    )
                } else {
                    result
                }
            }
        }
    }

    suspend fun getIdentityVerification(): ApiResult<DniStatusResponseDto> {
        return when (val result = safeApiCall(gson) { api.getIdentityVerification() }) {
            is ApiResult.Success -> result
            is ApiResult.Failure -> {
                if (result.error.httpStatus == 200 && result.error.code == "EMPTY_RESPONSE") {
                    ApiResult.Success(DniStatusResponseDto())
                } else {
                    result
                }
            }
        }
    }

    suspend fun submitIdentityVerification(
        dniNumber: String,
        docs: List<IdentityDocumentRequestDto>
    ): ApiResult<ApplicationResultDto> =
        safeApiCall(gson) {
            api.submitIdentityVerification(
                IdentityVerificationRequestDto(
                    numeroDocumento = dniNumber.trim(),
                    tipoDocumento = "DNI",
                    documentos = docs
                )
            )
        }

    suspend fun getDriverStatus(): ApiResult<DriverStatusResponseDto> {
        return when (val result = safeApiCall(gson) { api.getDriverStatus() }) {
            is ApiResult.Success -> result
            is ApiResult.Failure -> {
                if (result.error.httpStatus == 200 && result.error.code == "EMPTY_RESPONSE") {
                    ApiResult.Success(DriverStatusResponseDto())
                } else {
                    result
                }
            }
        }
    }

    suspend fun applyDriver(request: DriverApplyRequestDto): ApiResult<ApplicationResultDto> =
        safeApiCall(gson) { api.applyDriver(request) }

    suspend fun registerPushDevice(deviceId: String, token: String): ApiResult<Unit> =
        safeEmptyApiCall(gson) {
            api.registerDevice(DeviceDto(identificador = deviceId, tokenPush = token))
        }

    suspend fun logout(): ApiResult<Unit> {
        return try {
            if (tokenStore.hasSession()) {
                safeEmptyApiCall(gson) { api.logout() }
            } else {
                ApiResult.Success(Unit)
            }
        } finally {
            tokenStore.clear()
        }
    }

    private suspend fun sendEmailOtp(purpose: String, email: String): ApiResult<Unit> =
        safeEmptyApiCall(gson) {
            api.sendOtp(
                OtpSendRequestDto(
                    proposito = purpose,
                    destino = email.trim().lowercase()
                )
            )
        }

    private suspend fun verifyEmailOtpCode(
        purpose: String,
        email: String,
        code: String,
        newPassword: String = ""
    ): ApiResult<Unit> =
        safeEmptyApiCall(gson) {
            api.verifyOtp(
                OtpVerifyRequestDto(
                    proposito = purpose,
                    destino = email.trim().lowercase(),
                    codigo = code.trim(),
                    password = newPassword
                )
            )
        }

    suspend fun sendPasswordRecoveryOtp(email: String): ApiResult<Unit> =
        sendEmailOtp(purpose = "recuperar_password", email = email)

    suspend fun verifyPasswordRecoveryOtp(
        email: String,
        code: String,
        newPassword: String
    ): ApiResult<Unit> =
        verifyEmailOtpCode(
            purpose = "recuperar_password",
            email = email,
            code = code,
            newPassword = newPassword
        )

    suspend fun sendEmailVerificationOtp(email: String): ApiResult<Unit> =
        sendEmailOtp(purpose = "verificar_correo", email = email)

    suspend fun verifyEmailOtp(email: String, code: String): ApiResult<Unit> =
        verifyEmailOtpCode(
            purpose = "verificar_correo",
            email = email,
            code = code
        )

    suspend fun fetchEmergencyContacts(): ApiResult<List<EmergencyContact>> {
        val result = safeApiCall(gson) { api.getEmergencyContacts() }
        return when (result) {
            is ApiResult.Failure -> result
            is ApiResult.Success -> ApiResult.Success(
                result.data.map { it.toDomain() },
                result.meta
            )
        }
    }

    suspend fun createEmergencyContact(
        name: String,
        relationship: String,
        phone: String,
        isPrimary: Boolean
    ): ApiResult<String> {
        val result = safeApiCall(gson) {
            api.addEmergencyContact(
                CreateEmergencyContactRequestDto(
                    nombre = name.trim(),
                    telefono = normalizePeruPhone(phone),
                    parentesco = relationship.trim().ifBlank { "Contacto" },
                    esPrincipal = isPrimary
                )
            )
        }
        return when (result) {
            is ApiResult.Failure -> result
            is ApiResult.Success -> ApiResult.Success(result.data.id, result.meta)
        }
    }

    suspend fun setPrimaryEmergencyContact(id: String): ApiResult<Unit> =
        when (
            val result = safeApiCall(gson) {
                api.updateEmergencyContact(
                    UpdateEmergencyContactRequestDto(
                        id = id,
                        esPrincipal = true
                    )
                )
            }
        ) {
            is ApiResult.Failure -> result
            is ApiResult.Success -> ApiResult.Success(Unit, result.meta)
        }

    suspend fun deleteEmergencyContact(id: String): ApiResult<Unit> =
        safeEmptyApiCall(gson) {
            api.deleteEmergencyContact(DeleteEmergencyContactRequestDto(id = id))
        }
}

internal fun splitFullName(fullName: String): Pair<String, String> {
    val parts = fullName.trim().split(Regex("\\s+")).filter { it.isNotBlank() }
    return when (parts.size) {
        0 -> "" to ""
        1 -> parts[0] to ""
        2 -> parts[0] to parts[1]
        else -> parts.take(2).joinToString(" ") to parts.drop(2).joinToString(" ")
    }
}

internal fun normalizePeruPhone(rawPhone: String): String {
    val compact = rawPhone.trim().replace(Regex("\\s+"), "")
    if (compact.isEmpty()) return ""
    if (compact.startsWith("+")) return compact
    val digits = compact.filter(Char::isDigit)
    return if (digits.length == 9 && digits.startsWith("9")) {
        "+51$digits"
    } else if (digits.startsWith("51") && digits.length >= 11) {
        "+$digits"
    } else {
        compact
    }
}

private fun EmergencyContactRemoteDto.toDomain(): EmergencyContact =
    EmergencyContact(
        id = id,
        name = nombre,
        relationship = parentesco?.takeIf { it.isNotBlank() } ?: "Contacto",
        phone = telefono,
        isPrimary = esPrincipal
    )
