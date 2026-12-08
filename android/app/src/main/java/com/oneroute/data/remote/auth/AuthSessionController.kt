package com.oneroute.data.remote.auth

import android.content.Context
import android.net.Uri
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import com.oneroute.BuildConfig
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.DataSection
import com.oneroute.core.network.ApiResult
import com.oneroute.core.network.LocalFilePayload
import com.oneroute.core.network.PresignedFileUploader
import com.oneroute.core.network.RealtimeWebSocketClient
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

val LocalAuthController = staticCompositionLocalOf<AuthSessionController?> { null }

private const val MAX_PUBLIC_PHOTO_BYTES = 5L * 1024L * 1024L
private const val MAX_PRIVATE_DOC_BYTES = 10L * 1024L * 1024L
private val PUBLIC_ALLOWED_MIMES = setOf("image/jpeg", "image/png", "image/webp")
private val PRIVATE_ALLOWED_MIMES = setOf("image/jpeg", "image/png", "image/webp", "application/pdf")

/**
 * Coordinates auth_identity REST calls with AppState, TokenStore, R2 uploads, and RealtimeWebSocketClient.
 */
class AuthSessionController(
    private val state: AppState,
    private val repository: AuthRepository,
    private val webSocketClient: RealtimeWebSocketClient,
    private val scope: CoroutineScope
) {
    var profilePhotoUrl by mutableStateOf<String?>(null)
        private set
    var identityStatus by mutableStateOf<DniStatusResponseDto?>(null)
        private set
    var driverStatus by mutableStateOf<DriverStatusResponseDto?>(null)
        private set
    var uploadBusy by mutableStateOf(false)
        private set

    fun clearError() {
        state.updateAuthError(null)
    }

    fun reportAuthError(message: String) {
        state.updateAuthError(message)
    }

    suspend fun restoreSessionIfPresent(): Boolean {
        if (!repository.hasStoredSession()) {
            return false
        }
        return when (val result = repository.restoreSession()) {
            is ApiResult.Success -> {
                applyMeProfile(result.data)
                state.finishSectionLoad(DataSection.PROFILE, markLoaded = true)
                repository.currentAccessToken()?.let { token ->
                    webSocketClient.connect(token)
                }
                if (result.data.id.isNotBlank()) {
                    webSocketClient.subscribe("user:${result.data.id}")
                }
                syncEmergencyContacts()
                syncIdentityVerification()
                syncDriverStatus()
                true
            }
            is ApiResult.Failure -> {
                clearLocalState()
                state.clearAuthSession()
                false
            }
        }
    }

    fun login(
        email: String,
        password: String,
        rememberMe: Boolean,
        onSuccess: () -> Unit
    ) {
        if (state.authBusy) return
        scope.launch {
            state.updateAuthBusy(true)
            state.updateAuthError(null)
            state.beginBlockingOperation(
                title = "Iniciando sesion...",
                subtitle = "Verificando credenciales y cargando tu perfil",
                badge = "Acceso"
            )
            try {
                when (val result = repository.login(email, password, rememberMe = rememberMe)) {
                    is ApiResult.Success -> {
                        val data = result.data
                        val user = data.user
                        val fullName = listOfNotNull(user?.nombres, user?.apellidos)
                            .filter { it.isNotBlank() }
                            .joinToString(" ")
                        val totalTrips = (user?.totalViajesPasajero ?: 0) + (user?.totalViajesConductor ?: 0)
                        state.applyLoginSession(
                            userId = user?.id.orEmpty(),
                            fullName = fullName,
                            email = user?.correo ?: email.trim().lowercase(),
                            phone = user?.telefono.orEmpty(),
                            identityVerified = user?.identidadVerificada ?: false,
                            driverApproved = user?.driverApproved ?: false,
                            passengerRating = user?.calificacionPasajero ?: 5.0,
                            driverRating = user?.calificacionConductor ?: 5.0,
                            totalTrips = totalTrips,
                            roles = data.roles.ifEmpty { user?.roles.orEmpty() }
                        )
                        state.finishSectionLoad(DataSection.PROFILE, markLoaded = true)
                        if (data.accessToken.isNotBlank()) {
                            webSocketClient.connect(data.accessToken)
                        }
                        user?.id?.takeIf { it.isNotBlank() }?.let { id ->
                            webSocketClient.subscribe("user:$id")
                        }
                        syncEmergencyContacts()
                        syncProfile()
                        syncIdentityVerification()
                        syncDriverStatus()
                        state.endBlockingOperation()
                        state.updateAuthBusy(false)
                        onSuccess()
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        state.updateAuthBusy(false)
                        state.updateAuthError(result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                state.updateAuthBusy(false)
            }
        }
    }

    suspend fun requestGoogleIdToken(context: Context, linking: Boolean = false): GoogleSignInResult {
        if (BuildConfig.GOOGLE_WEB_CLIENT_ID.isBlank()) {
            return GoogleSignInResult.Error("Falta configurar el inicio de sesión con Google en la app.")
        }
        return when (val challenge = repository.googleChallenge(linking)) {
            is ApiResult.Success -> GoogleSignInHelper.requestIdToken(context, BuildConfig.GOOGLE_WEB_CLIENT_ID, challenge.data.nonce)
            is ApiResult.Failure -> GoogleSignInResult.Error(challenge.error.message)
        }
    }

    suspend fun linkGoogle(context: Context): String? = when (val signIn = requestGoogleIdToken(context, linking = true)) {
        is GoogleSignInResult.Success -> when (val result = repository.linkGoogle(signIn.idToken)) {
            is ApiResult.Success -> "Cuenta de Google vinculada."
            is ApiResult.Failure -> result.error.message
        }
        is GoogleSignInResult.Error -> signIn.message
        GoogleSignInResult.Cancelled -> null
    }

    fun signInWithGoogle(
        idToken: String,
        acceptedTerms: Boolean = false,
        acceptedPromos: Boolean = false,
        rememberMe: Boolean = true,
        onSuccess: () -> Unit
    ) {
        if (state.authBusy) return
        scope.launch {
            state.updateAuthBusy(true)
            state.updateAuthError(null)
            state.beginBlockingOperation(
                title = "Conectando con Google...",
                subtitle = "Validando tu cuenta en One Route",
                badge = "Acceso"
            )
            try {
                when (
                    val result = repository.authenticateWithGoogle(
                        idToken = idToken,
                        acceptedTerms = acceptedTerms,
                        acceptedPromos = acceptedPromos,
                        rememberMe = rememberMe
                    )
                ) {
                    is ApiResult.Success -> {
                        val data = result.data
                        val user = data.user
                        val fullName = listOfNotNull(user?.nombres, user?.apellidos)
                            .filter { it.isNotBlank() }
                            .joinToString(" ")
                        val totalTrips = (user?.totalViajesPasajero ?: 0) + (user?.totalViajesConductor ?: 0)
                        state.applyLoginSession(
                            userId = user?.id.orEmpty(),
                            fullName = fullName,
                            email = user?.correo.orEmpty(),
                            phone = user?.telefono.orEmpty(),
                            identityVerified = user?.identidadVerificada ?: false,
                            driverApproved = user?.driverApproved ?: false,
                            passengerRating = user?.calificacionPasajero ?: 5.0,
                            driverRating = user?.calificacionConductor ?: 5.0,
                            totalTrips = totalTrips,
                            roles = data.roles.ifEmpty { user?.roles.orEmpty().ifEmpty { listOf("pasajero") } }
                        )
                        state.finishSectionLoad(DataSection.PROFILE, markLoaded = true)
                        if (data.accessToken.isNotBlank()) {
                            webSocketClient.connect(data.accessToken)
                        }
                        user?.id?.takeIf { it.isNotBlank() }?.let { id ->
                            webSocketClient.subscribe("user:$id")
                        }
                        syncEmergencyContacts()
                        syncProfile()
                        syncIdentityVerification()
                        syncDriverStatus()
                        state.endBlockingOperation()
                        state.updateAuthBusy(false)
                        onSuccess()
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        state.updateAuthBusy(false)
                        state.updateAuthError(result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                state.updateAuthBusy(false)
            }
        }
    }

    fun register(
        fullName: String,
        email: String,
        phone: String,
        password: String,
        acceptedTerms: Boolean,
        acceptedPromos: Boolean,
        onSuccess: () -> Unit
    ) {
        if (state.authBusy) return
        scope.launch {
            state.updateAuthBusy(true)
            state.updateAuthError(null)
            state.beginBlockingOperation(
                title = "Creando tu cuenta...",
                subtitle = "Registrando usuario y enviando codigo OTP",
                badge = "Registro"
            )
            try {
                when (
                    val result = repository.registerAndLogin(
                        fullName = fullName,
                        email = email,
                        phone = phone,
                        password = password,
                        acceptedTerms = acceptedTerms,
                        acceptedPromos = acceptedPromos
                    )
                ) {
                    is ApiResult.Success -> {
                        val data = result.data
                        val user = data.user
                        val resolvedName = listOfNotNull(user?.nombres, user?.apellidos)
                            .filter { it.isNotBlank() }
                            .joinToString(" ")
                            .ifBlank { fullName.trim() }
                        state.applyLoginSession(
                            userId = user?.id.orEmpty(),
                            fullName = resolvedName,
                            email = user?.correo ?: email.trim().lowercase(),
                            phone = user?.telefono ?: normalizePeruPhone(phone),
                            identityVerified = user?.identidadVerificada ?: false,
                            driverApproved = user?.driverApproved ?: false,
                            passengerRating = user?.calificacionPasajero ?: 5.0,
                            driverRating = user?.calificacionConductor ?: 5.0,
                            totalTrips = 0,
                            roles = data.roles.ifEmpty { listOf("pasajero") }
                        )
                        state.finishSectionLoad(DataSection.PROFILE, markLoaded = true)
                        if (data.accessToken.isNotBlank()) {
                            webSocketClient.connect(data.accessToken)
                        }
                        user?.id?.takeIf { it.isNotBlank() }?.let { id ->
                            webSocketClient.subscribe("user:$id")
                        }
                        syncEmergencyContacts()
                        syncProfile()
                        syncIdentityVerification()
                        syncDriverStatus()
                        state.endBlockingOperation()
                        state.updateAuthBusy(false)
                        onSuccess()
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        state.updateAuthBusy(false)
                        state.updateAuthError(result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                state.updateAuthBusy(false)
            }
        }
    }

    fun sendRecoveryOtp(
        email: String,
        onSuccess: () -> Unit,
        onError: (String) -> Unit
    ) {
        if (state.authBusy) return
        scope.launch {
            state.updateAuthBusy(true)
            state.updateAuthError(null)
            when (val result = repository.sendPasswordRecoveryOtp(email)) {
                is ApiResult.Success -> {
                    state.updateAuthBusy(false)
                    onSuccess()
                }
                is ApiResult.Failure -> {
                    state.updateAuthBusy(false)
                    state.updateAuthError(result.error.message)
                    onError(result.error.message)
                }
            }
        }
    }

    fun verifyRecoveryOtp(
        email: String,
        code: String,
        newPassword: String,
        onSuccess: () -> Unit,
        onError: (String) -> Unit
    ) {
        if (state.authBusy) return
        scope.launch {
            state.updateAuthBusy(true)
            state.updateAuthError(null)
            when (val result = repository.verifyPasswordRecoveryOtp(email, code, newPassword)) {
                is ApiResult.Success -> {
                    state.updateAuthBusy(false)
                    onSuccess()
                }
                is ApiResult.Failure -> {
                    state.updateAuthBusy(false)
                    state.updateAuthError(result.error.message)
                    onError(result.error.message)
                }
            }
        }
    }

    fun updateProfileName(
        fullName: String,
        onResult: (Boolean, String) -> Unit
    ) {
        scope.launch {
            when (val result = repository.updateProfileName(fullName)) {
                is ApiResult.Success -> {
                    applyMeProfile(result.data, fallbackName = fullName.trim())
                    onResult(true, "Perfil actualizado")
                }
                is ApiResult.Failure -> {
                    onResult(false, result.error.message)
                }
            }
        }
    }

    fun syncProfile() {
        scope.launch {
            state.beginSectionLoad(DataSection.PROFILE)
            var ok = false
            try {
                ok = fetchAndApplyProfile()
            } finally {
                state.finishSectionLoad(DataSection.PROFILE, markLoaded = ok)
            }
        }
    }

    fun syncIdentityVerification() {
        scope.launch {
            state.beginSectionLoad(DataSection.DOCUMENTS)
            var ok = false
            try {
                ok = refreshIdentityVerification()
            } finally {
                state.finishSectionLoad(DataSection.DOCUMENTS, markLoaded = ok)
            }
        }
    }

    fun syncDriverStatus() {
        scope.launch {
            state.beginSectionLoad(DataSection.VEHICLE_STATUS)
            var ok = false
            try {
                ok = refreshDriverStatus()
            } finally {
                state.finishSectionLoad(DataSection.VEHICLE_STATUS, markLoaded = ok)
            }
        }
    }

    fun uploadProfilePhoto(
        context: Context,
        uri: Uri,
        onResult: (Boolean, String) -> Unit
    ) {
        if (uploadBusy) return
        scope.launch {
            uploadBusy = true
            state.beginBlockingOperation(
                title = "Actualizando foto de perfil...",
                subtitle = "Subiendo imagen a tu cuenta",
                badge = "Perfil"
            )
            try {
                val payloadResult = withContext(Dispatchers.IO) {
                    PresignedFileUploader.readUri(context, uri, MAX_PUBLIC_PHOTO_BYTES)
                }
                val file = payloadResult.getOrElse { err ->
                    state.endBlockingOperation()
                    onResult(false, err.message ?: "No se pudo leer la imagen seleccionada.")
                    return@launch
                }
                val normalizedMime = file.mimeType.substringBefore(';').trim().lowercase()
                if (normalizedMime !in PUBLIC_ALLOWED_MIMES) {
                    state.endBlockingOperation()
                    onResult(false, "Formato no soportado. Usa JPG, PNG o WebP.")
                    return@launch
                }
                val presignResult = repository.requestProfilePhotoUpload(
                    mimeType = normalizedMime,
                    contentLength = file.sizeBytes
                )
                val presigned = when (presignResult) {
                    is ApiResult.Success -> presignResult.data
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onResult(false, presignResult.error.message)
                        return@launch
                    }
                }
                val uploadResult = PresignedFileUploader.upload(
                    url = presigned.url,
                    bytes = file.bytes,
                    mimeType = normalizedMime,
                    extraHeaders = presigned.headers
                )
                if (uploadResult.isFailure) {
                    state.endBlockingOperation()
                    onResult(
                        false,
                        uploadResult.exceptionOrNull()?.message ?: "No se pudo subir la foto de perfil."
                    )
                    return@launch
                }
                presigned.publicUrl?.takeIf { it.isNotBlank() }?.let { url ->
                    profilePhotoUrl = url
                }
                fetchAndApplyProfile()
                state.endBlockingOperation()
                onResult(true, "Foto de perfil actualizada")
            } finally {
                state.endBlockingOperation()
                uploadBusy = false
            }
        }
    }

    fun submitIdentityVerification(
        context: Context,
        dniNumber: String,
        fileUri: Uri,
        backFileUri: Uri? = null,
        onResult: (Boolean, String) -> Unit
    ) {
        if (uploadBusy) return
        val cleanDni = dniNumber.filter(Char::isDigit)
        if (cleanDni.length != 8) {
            onResult(false, "Ingresa un número de DNI válido de 8 dígitos.")
            return
        }
        scope.launch {
            uploadBusy = true
            state.beginBlockingOperation(
                title = "Enviando documentos DNI...",
                subtitle = "Subiendo fotos cifradas para revision",
                badge = "Identidad"
            )
            try {
                val docInputs = buildList {
                    add((if (backFileUri != null) "dni_frente" else "dni") to fileUri)
                    if (backFileUri != null) {
                        add("dni_reverso" to backFileUri)
                    }
                }
                val loadedDocs = mutableListOf<Triple<String, LocalFilePayload, String>>()
                for ((tipo, uri) in docInputs) {
                    val payloadResult = withContext(Dispatchers.IO) {
                        PresignedFileUploader.readUri(context, uri, MAX_PRIVATE_DOC_BYTES)
                    }
                    val file = payloadResult.getOrElse { err ->
                        state.endBlockingOperation()
                        onResult(false, err.message ?: "No se pudo leer el archivo seleccionado ($tipo).")
                        return@launch
                    }
                    val normalizedMime = file.mimeType.substringBefore(';').trim().lowercase()
                    if (normalizedMime !in PRIVATE_ALLOWED_MIMES) {
                        state.endBlockingOperation()
                        onResult(false, "Formato no soportado en $tipo. Usa JPG, PNG, WebP o PDF.")
                        return@launch
                    }
                    loadedDocs.add(Triple(tipo, file, normalizedMime))
                }
                val submitResult = repository.submitIdentityVerification(
                    dniNumber = cleanDni,
                    docs = loadedDocs.map { (tipo, file, mime) ->
                        IdentityDocumentRequestDto(
                            tipoDocumento = tipo,
                            mimeType = mime,
                            contentLength = file.sizeBytes
                        )
                    }
                )
                val application = when (submitResult) {
                    is ApiResult.Success -> submitResult.data
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onResult(false, submitResult.error.message)
                        return@launch
                    }
                }
                if (application.documentos.size < loadedDocs.size) {
                    state.endBlockingOperation()
                    onResult(false, "El servidor no devolvió las URLs de carga de DNI.")
                    return@launch
                }
                loadedDocs.forEachIndexed { index, (tipo, file, mime) ->
                    val presigned = application.documentos[index]
                    val putResult = PresignedFileUploader.upload(
                        url = presigned.url,
                        bytes = file.bytes,
                        mimeType = mime,
                        extraHeaders = presigned.headers
                    )
                    if (putResult.isFailure) {
                        state.endBlockingOperation()
                        onResult(
                            false,
                            putResult.exceptionOrNull()?.message ?: "No se pudo subir el documento $tipo."
                        )
                        return@launch
                    }
                }
                refreshIdentityVerification()
                fetchAndApplyProfile()
                state.endBlockingOperation()
                onResult(true, "Documento DNI enviado para verificación")
            } finally {
                state.endBlockingOperation()
                uploadBusy = false
            }
        }
    }

    fun submitCompleteDriverApplication(
        context: Context,
        dniNumber: String?,
        dniFrontUri: Uri?,
        dniBackUri: Uri?,
        plate: String,
        brand: String,
        model: String,
        year: Int?,
        color: String?,
        capacity: Int,
        licenseUri: Uri,
        soatUri: Uri,
        propertyCardUri: Uri,
        onResult: (Boolean, String) -> Unit
    ) {
        if (uploadBusy) return
        val cleanPlate = plate.trim().uppercase()
        val cleanBrand = brand.trim()
        val cleanModel = model.trim()
        if (cleanPlate.isBlank() || cleanBrand.isBlank() || cleanModel.isBlank() || capacity !in 1..20) {
            onResult(false, "Completa placa, marca, modelo y capacidad válidos.")
            return
        }
        val currentDniState = identityStatus?.estado.orEmpty()
        val dniAlreadyPresent = state.identityVerified || currentDniState in setOf("aprobado", "pendiente", "en_revision")
        val cleanDni = dniNumber?.filter(Char::isDigit).orEmpty()
        if (!dniAlreadyPresent) {
            if (cleanDni.length != 8) {
                onResult(false, "Ingresa un número de DNI válido de 8 dígitos.")
                return
            }
            if (dniFrontUri == null || dniBackUri == null) {
                onResult(false, "Adjunta ambas fotos de tu DNI (frente y reverso).")
                return
            }
        }
        scope.launch {
            uploadBusy = true
            state.beginBlockingOperation(
                title = "Enviando solicitud de conductor...",
                subtitle = "Subiendo DNI, licencia, SOAT y tarjeta de propiedad",
                badge = "Postulacion"
            )
            try {
                if (!dniAlreadyPresent) {
                    val dniInputs = listOf(
                        "dni_frente" to dniFrontUri!!,
                        "dni_reverso" to dniBackUri!!
                    )
                    val loadedDniDocs = mutableListOf<Triple<String, LocalFilePayload, String>>()
                    for ((tipo, uri) in dniInputs) {
                        val payloadResult = withContext(Dispatchers.IO) {
                            PresignedFileUploader.readUri(context, uri, MAX_PRIVATE_DOC_BYTES)
                        }
                        val file = payloadResult.getOrElse { err ->
                            state.endBlockingOperation()
                            onResult(false, "Error al leer $tipo: ${err.message ?: "archivo inválido"}")
                            return@launch
                        }
                        val mime = file.mimeType.substringBefore(';').trim().lowercase()
                        if (mime !in PRIVATE_ALLOWED_MIMES) {
                            state.endBlockingOperation()
                            onResult(false, "Formato no soportado en $tipo. Usa JPG, PNG, WebP o PDF.")
                            return@launch
                        }
                        loadedDniDocs.add(Triple(tipo, file, mime))
                    }
                    val dniSubmit = repository.submitIdentityVerification(
                        dniNumber = cleanDni,
                        docs = loadedDniDocs.map { (tipo, file, mime) ->
                            IdentityDocumentRequestDto(
                                tipoDocumento = tipo,
                                mimeType = mime,
                                contentLength = file.sizeBytes
                            )
                        }
                    )
                    val dniApp = when (dniSubmit) {
                        is ApiResult.Success -> dniSubmit.data
                        is ApiResult.Failure -> {
                            state.endBlockingOperation()
                            onResult(false, dniSubmit.error.message)
                            return@launch
                        }
                    }
                    if (dniApp.documentos.size < loadedDniDocs.size) {
                        state.endBlockingOperation()
                        onResult(false, "El servidor no devolvió todas las URLs de carga de DNI.")
                        return@launch
                    }
                    loadedDniDocs.forEachIndexed { idx, (tipo, file, mime) ->
                        val presigned = dniApp.documentos[idx]
                        val putRes = PresignedFileUploader.upload(
                            url = presigned.url,
                            bytes = file.bytes,
                            mimeType = mime,
                            extraHeaders = presigned.headers
                        )
                        if (putRes.isFailure) {
                            state.endBlockingOperation()
                            onResult(false, "No se pudo subir $tipo: ${putRes.exceptionOrNull()?.message ?: "error"}")
                            return@launch
                        }
                    }
                }

                val driverInputs = listOf(
                    "licencia" to licenseUri,
                    "soat" to soatUri,
                    "tarjeta_propiedad" to propertyCardUri
                )
                val loadedDriverDocs = mutableListOf<Triple<String, LocalFilePayload, String>>()
                for ((tipo, uri) in driverInputs) {
                    val payloadResult = withContext(Dispatchers.IO) {
                        PresignedFileUploader.readUri(context, uri, MAX_PRIVATE_DOC_BYTES)
                    }
                    val file = payloadResult.getOrElse { err ->
                        state.endBlockingOperation()
                        onResult(false, "Error al leer $tipo: ${err.message ?: "archivo inválido"}")
                        return@launch
                    }
                    val mime = file.mimeType.substringBefore(';').trim().lowercase()
                    if (mime !in PRIVATE_ALLOWED_MIMES) {
                        state.endBlockingOperation()
                        onResult(false, "Formato no soportado en $tipo. Usa JPG, PNG, WebP o PDF.")
                        return@launch
                    }
                    loadedDriverDocs.add(Triple(tipo, file, mime))
                }
                val request = DriverApplyRequestDto(
                    vehiculo = DriverVehicleRequestDto(
                        placa = cleanPlate,
                        marca = cleanBrand,
                        modelo = cleanModel,
                        anio = year,
                        color = color?.trim()?.takeIf { it.isNotEmpty() },
                        capacidadPasajeros = capacity
                    ),
                    documentos = loadedDriverDocs.map { (tipo, file, mime) ->
                        IdentityDocumentRequestDto(
                            tipoDocumento = tipo,
                            mimeType = mime,
                            contentLength = file.sizeBytes
                        )
                    }
                )
                val applyResult = repository.applyDriver(request)
                val application = when (applyResult) {
                    is ApiResult.Success -> applyResult.data
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onResult(false, applyResult.error.message)
                        return@launch
                    }
                }
                if (application.documentos.size < loadedDriverDocs.size) {
                    state.endBlockingOperation()
                    onResult(false, "El servidor no devolvió todas las URLs de carga de conductor.")
                    return@launch
                }
                loadedDriverDocs.forEachIndexed { idx, (tipo, file, mime) ->
                    val presigned = application.documentos[idx]
                    val putRes = PresignedFileUploader.upload(
                        url = presigned.url,
                        bytes = file.bytes,
                        mimeType = mime,
                        extraHeaders = presigned.headers
                    )
                    if (putRes.isFailure) {
                        state.endBlockingOperation()
                        onResult(false, "No se pudo subir $tipo: ${putRes.exceptionOrNull()?.message ?: "error"}")
                        return@launch
                    }
                }
                refreshIdentityVerification()
                refreshDriverStatus()
                fetchAndApplyProfile()
                state.endBlockingOperation()
                onResult(true, "Solicitud de conductor enviada al panel de revisión")
            } finally {
                state.endBlockingOperation()
                uploadBusy = false
            }
        }
    }

    fun applyDriver(
        context: Context,
        plate: String,
        brand: String,
        model: String,
        year: Int?,
        color: String?,
        capacity: Int,
        licenseUri: Uri,
        soatUri: Uri,
        propertyCardUri: Uri,
        onResult: (Boolean, String) -> Unit
    ) {
        if (uploadBusy) return
        val cleanPlate = plate.trim().uppercase()
        val cleanBrand = brand.trim()
        val cleanModel = model.trim()
        if (cleanPlate.isBlank() || cleanBrand.isBlank() || cleanModel.isBlank() || capacity !in 1..20) {
            onResult(false, "Completa placa, marca, modelo y capacidad válidos.")
            return
        }
        scope.launch {
            uploadBusy = true
            state.beginBlockingOperation(
                title = "Enviando solicitud de conductor...",
                subtitle = "Subiendo licencia, SOAT y tarjeta de propiedad",
                badge = "Postulacion"
            )
            try {
                val docInputs = listOf(
                    "licencia" to licenseUri,
                    "soat" to soatUri,
                    "tarjeta_propiedad" to propertyCardUri
                )
                val loadedDocs = mutableListOf<Triple<String, LocalFilePayload, String>>()
                for ((tipo, docUri) in docInputs) {
                    val payloadResult = withContext(Dispatchers.IO) {
                        PresignedFileUploader.readUri(context, docUri, MAX_PRIVATE_DOC_BYTES)
                    }
                    val file = payloadResult.getOrElse { err ->
                        state.endBlockingOperation()
                        onResult(false, "Error al leer $tipo: ${err.message ?: "archivo inválido"}")
                        return@launch
                    }
                    val normalizedMime = file.mimeType.substringBefore(';').trim().lowercase()
                    if (normalizedMime !in PRIVATE_ALLOWED_MIMES) {
                        state.endBlockingOperation()
                        onResult(false, "Formato no soportado en $tipo. Usa JPG, PNG, WebP o PDF.")
                        return@launch
                    }
                    loadedDocs.add(Triple(tipo, file, normalizedMime))
                }
                val request = DriverApplyRequestDto(
                    vehiculo = DriverVehicleRequestDto(
                        placa = cleanPlate,
                        marca = cleanBrand,
                        modelo = cleanModel,
                        anio = year,
                        color = color?.trim()?.takeIf { it.isNotEmpty() },
                        capacidadPasajeros = capacity
                    ),
                    documentos = loadedDocs.map { (tipo, file, mime) ->
                        IdentityDocumentRequestDto(
                            tipoDocumento = tipo,
                            mimeType = mime,
                            contentLength = file.sizeBytes
                        )
                    }
                )
                val applyResult = repository.applyDriver(request)
                val application = when (applyResult) {
                    is ApiResult.Success -> applyResult.data
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onResult(false, applyResult.error.message)
                        return@launch
                    }
                }
                if (application.documentos.size < loadedDocs.size) {
                    state.endBlockingOperation()
                    onResult(false, "El servidor no devolvió todas las URLs de carga.")
                    return@launch
                }
                loadedDocs.forEachIndexed { index, (tipo, file, mime) ->
                    val presigned = application.documentos[index]
                    val putResult = PresignedFileUploader.upload(
                        url = presigned.url,
                        bytes = file.bytes,
                        mimeType = mime,
                        extraHeaders = presigned.headers
                    )
                    if (putResult.isFailure) {
                        state.endBlockingOperation()
                        onResult(
                            false,
                            "No se pudo subir $tipo: ${putResult.exceptionOrNull()?.message ?: "error de carga"}"
                        )
                        return@launch
                    }
                }
                refreshDriverStatus()
                fetchAndApplyProfile()
                state.endBlockingOperation()
                onResult(true, "Solicitud de conductor y documentos enviados")
            } finally {
                state.endBlockingOperation()
                uploadBusy = false
            }
        }
    }

    fun syncEmergencyContacts() {
        scope.launch {
            state.beginSectionLoad(DataSection.EMERGENCY_CONTACTS)
            var ok = false
            try {
                ok = refreshEmergencyContacts()
            } finally {
                state.finishSectionLoad(DataSection.EMERGENCY_CONTACTS, markLoaded = ok)
            }
        }
    }

    fun addEmergencyContact(
        name: String,
        relationship: String,
        phone: String,
        isPrimary: Boolean,
        onResult: (Boolean, String) -> Unit
    ) {
        scope.launch {
            state.beginBlockingOperation(
                title = "Guardando contacto de emergencia...",
                subtitle = "Actualizando tu red de seguridad",
                badge = "Seguridad"
            )
            try {
                when (val result = repository.createEmergencyContact(name, relationship, phone, isPrimary)) {
                    is ApiResult.Success -> {
                        refreshEmergencyContacts()
                        state.endBlockingOperation()
                        onResult(true, "Contacto agregado")
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onResult(false, result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
            }
        }
    }

    fun setPrimaryEmergencyContact(id: String, onError: (String) -> Unit = {}) {
        scope.launch {
            when (val result = repository.setPrimaryEmergencyContact(id)) {
                is ApiResult.Success -> refreshEmergencyContacts()
                is ApiResult.Failure -> onError(result.error.message)
            }
        }
    }

    fun deleteEmergencyContact(id: String, onError: (String) -> Unit = {}) {
        scope.launch {
            state.beginBlockingOperation(
                title = "Guardando contacto de emergencia...",
                subtitle = "Actualizando tu red de seguridad",
                badge = "Seguridad"
            )
            try {
                when (val result = repository.deleteEmergencyContact(id)) {
                    is ApiResult.Success -> refreshEmergencyContacts()
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onError(result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
            }
        }
    }

    fun logout(onFinished: () -> Unit) {
        scope.launch {
            state.updateAuthBusy(true)
            repository.logout()
            webSocketClient.disconnect()
            clearLocalState()
            state.clearAuthSession()
            onFinished()
        }
    }

    fun handleSessionExpired(onExpired: () -> Unit) {
        scope.launch {
            webSocketClient.disconnect()
            clearLocalState()
            state.clearAuthSession()
            onExpired()
        }
    }

    private fun clearLocalState() {
        profilePhotoUrl = null
        identityStatus = null
        driverStatus = null
        uploadBusy = false
    }

    private fun applyMeProfile(me: MeProfileDto, fallbackName: String = "") {
        val fullName = listOf(me.nombres, me.apellidos)
            .filter { it.isNotBlank() }
            .joinToString(" ")
            .ifBlank { fallbackName }
        profilePhotoUrl = me.fotoPerfil?.takeIf { it.isNotBlank() }
        val hasEnrichedFields = me.roles.isNotEmpty() ||
            me.driverApproved ||
            me.calificacionPasajero != null ||
            me.calificacionConductor != null ||
            me.totalViajesPasajero != null ||
            me.totalViajesConductor != null
        if (hasEnrichedFields) {
            val totalTrips = (me.totalViajesPasajero ?: 0) + (me.totalViajesConductor ?: 0)
            state.applyLoginSession(
                userId = me.id,
                fullName = fullName,
                email = me.correo,
                phone = me.telefono.orEmpty(),
                identityVerified = me.identidadVerificada,
                driverApproved = me.driverApproved,
                passengerRating = me.calificacionPasajero ?: 5.0,
                driverRating = me.calificacionConductor ?: 5.0,
                totalTrips = totalTrips,
                roles = me.roles.ifEmpty { state.userRoles }
            )
        } else {
            state.applyRemoteProfile(
                userId = me.id,
                fullName = fullName,
                email = me.correo,
                phone = me.telefono.orEmpty(),
                identityVerified = me.identidadVerificada
            )
        }
    }

    private suspend fun fetchAndApplyProfile(): Boolean {
        if (!repository.hasStoredSession()) return false
        return when (val result = repository.getMe()) {
            is ApiResult.Success -> {
                applyMeProfile(result.data)
                true
            }
            is ApiResult.Failure -> false
        }
    }

    private suspend fun refreshEmergencyContacts(): Boolean {
        if (!repository.hasStoredSession()) return false
        return when (val result = repository.fetchEmergencyContacts()) {
            is ApiResult.Success -> {
                state.replaceEmergencyContacts(result.data)
                true
            }
            is ApiResult.Failure -> false
        }
    }

    private suspend fun refreshIdentityVerification(): Boolean {
        if (!repository.hasStoredSession()) return false
        return when (val result = repository.getIdentityVerification()) {
            is ApiResult.Success -> {
                identityStatus = result.data
                if (result.data.estado == "aprobado" && !state.identityVerified) {
                    fetchAndApplyProfile()
                }
                true
            }
            is ApiResult.Failure -> false
        }
    }

    private suspend fun refreshDriverStatus(): Boolean {
        if (!repository.hasStoredSession()) return false
        return when (val result = repository.getDriverStatus()) {
            is ApiResult.Success -> {
                driverStatus = result.data
                if (result.data.estado == "aprobado" && !state.driverApproved) {
                    fetchAndApplyProfile()
                }
                true
            }
            is ApiResult.Failure -> false
        }
    }
}
