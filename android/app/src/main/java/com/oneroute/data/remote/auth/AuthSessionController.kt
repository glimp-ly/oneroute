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
import com.oneroute.core.network.PresignedFileUploader
import com.oneroute.core.network.RealtimeWebSocketClient
import com.oneroute.core.notifications.NotificationDispatcher
import com.oneroute.core.notifications.NotificationPayload
import com.oneroute.core.notifications.NotificationType
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File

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
    private val scope: CoroutineScope,
    private val notifications: NotificationDispatcher? = null
) {
    var profileDetails by mutableStateOf(ProfileDetails())
        private set
    var profileSetupRequired by mutableStateOf(false)
        private set
    var profileEditorOpen by mutableStateOf(false)
        private set
    var profileSaveBusy by mutableStateOf(false)
        private set
    private var profileRevision = 0

    fun openProfileEditor() { profileEditorOpen = true }
    fun closeProfileEditor() { profileEditorOpen = false }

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
                        val fullName = listOfNotNull(user?.nombres, user?.apellidos?.let(::displaySurname))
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
                        profileSetupRequired = data.isNewUser
                        profileDetails = ProfileDetails(user?.nombres.orEmpty(), displaySurname(user?.apellidos.orEmpty()))
                        val fullName = listOfNotNull(user?.nombres, user?.apellidos?.let(::displaySurname))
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
                        profileSetupRequired = true
                        profileDetails = ProfileDetails(user?.nombres.orEmpty(), user?.apellidos.orEmpty())
                        val resolvedName = listOfNotNull(user?.nombres, user?.apellidos?.let(::displaySurname))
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

    private fun launchOtpSend(
        defaultErrorMessage: String,
        onSuccess: () -> Unit,
        onError: (String) -> Unit,
        request: suspend () -> ApiResult<Unit>
    ) {
        if (state.authBusy) return
        scope.launch {
            state.updateAuthBusy(true)
            state.updateAuthError(null)
            try {
                when (val result = request()) {
                    is ApiResult.Success -> {
                        state.updateAuthBusy(false)
                        onSuccess()
                    }
                    is ApiResult.Failure -> {
                        val msg = result.error.message.ifBlank { defaultErrorMessage }
                        state.updateAuthBusy(false)
                        state.updateAuthError(msg)
                        onError(msg)
                    }
                }
            } finally {
                state.updateAuthBusy(false)
            }
        }
    }

    fun sendRecoveryOtp(
        email: String,
        onSuccess: () -> Unit,
        onError: (String) -> Unit
    ) = launchOtpSend(
        defaultErrorMessage = "No se pudo enviar el código de recuperación.",
        onSuccess = onSuccess,
        onError = onError
    ) {
        repository.sendPasswordRecoveryOtp(email)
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

    fun sendEmailVerificationOtp(
        email: String,
        onSuccess: () -> Unit,
        onError: (String) -> Unit
    ) = launchOtpSend(
        defaultErrorMessage = "No se pudo reenviar el código de verificación.",
        onSuccess = onSuccess,
        onError = onError
    ) {
        repository.sendEmailVerificationOtp(email)
    }

    fun verifyEmailOtp(
        email: String,
        code: String,
        onSuccess: () -> Unit,
        onError: (String) -> Unit
    ) {
        if (state.authBusy) return
        val cleanCode = code.trim()
        if (cleanCode.length != 6 || !cleanCode.all(Char::isDigit)) {
            val msg = "Ingresa el código numérico de 6 dígitos."
            state.updateAuthError(msg)
            onError(msg)
            return
        }
        scope.launch {
            state.updateAuthBusy(true)
            state.updateAuthError(null)
            state.beginBlockingOperation(
                title = "Verificando correo...",
                subtitle = "Validando el código de 6 dígitos",
                badge = "Verificación"
            )
            try {
                when (val result = repository.verifyEmailOtp(email, cleanCode)) {
                    is ApiResult.Success -> {
                        val refreshed = fetchAndApplyProfile()
                        if (refreshed) {
                            state.finishSectionLoad(DataSection.PROFILE, markLoaded = true)
                        }
                        state.endBlockingOperation()
                        state.updateAuthBusy(false)
                        onSuccess()
                    }
                    is ApiResult.Failure -> {
                        val msg = result.error.message.ifBlank { "No se pudo verificar el código ingresado." }
                        state.endBlockingOperation()
                        state.updateAuthBusy(false)
                        state.updateAuthError(msg)
                        onError(msg)
                    }
                }
            } finally {
                state.endBlockingOperation()
                state.updateAuthBusy(false)
            }
        }
    }

    fun updateProfileDetails(
        name: String,
        surname: String,
        department: String,
        onResult: (String?) -> Unit
    ) {
        val userId = state.remoteUserId ?: return
        if (profileSaveBusy) return
        profileSaveBusy = true
        val revision = ++profileRevision
        scope.launch {
            try {
                val result = repository.updateProfileDetails(name, surname, department)
                if (revision != profileRevision || userId != state.remoteUserId) return@launch
                when (result) {
                    is ApiResult.Success -> {
                        val profile = result.data
                        if (profile.id != userId || profile.departamento != department ||
                            profile.nombres.isBlank() || profile.perfilInicialPendiente
                        ) {
                            onResult("El servidor no confirmó los datos. Vuelve a intentar.")
                            return@launch
                        }
                        profileSetupRequired = false
                        applyMeProfile(profile)
                        closeProfileEditor()
                        notifications?.dispatch(NotificationPayload(
                            type = NotificationType.PROFILE_UPDATED,
                            targetId = userId,
                            recipientUserId = userId
                        ))
                        onResult(null)
                    }
                    is ApiResult.Failure -> onResult(result.error.message)
                }
            } finally {
                if (revision == profileRevision) profileSaveBusy = false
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

    private data class PreparedTempDoc(
        val tipo: String,
        val tempFile: File,
        val mimeType: String,
        val sizeBytes: Long
    )

    private suspend fun prepareTempDoc(
        appContext: Context,
        tipo: String,
        uri: Uri,
        maxBytes: Long,
        allowedMimes: Set<String>,
        unsupportedMimeMessage: String,
        tempFiles: MutableList<File>
    ): Result<PreparedTempDoc> {
        val payload = PresignedFileUploader.readAndPrepareUri(appContext, uri, maxBytes)
            .getOrElse { err -> return Result.failure(err) }
        val normalizedMime = payload.mimeType.substringBefore(';').trim().lowercase()
        if (normalizedMime !in allowedMimes) {
            return Result.failure(IllegalArgumentException(unsupportedMimeMessage))
        }
        val tempFile = withContext(Dispatchers.IO) {
            val file = File.createTempFile("oneroute_upload_", ".tmp", appContext.cacheDir)
            file.writeBytes(payload.bytes)
            file
        }
        tempFiles.add(tempFile)
        return Result.success(
            PreparedTempDoc(
                tipo = tipo,
                tempFile = tempFile,
                mimeType = normalizedMime,
                sizeBytes = payload.sizeBytes
            )
        )
    }

    private fun cleanupTempFiles(tempFiles: List<File>) {
        tempFiles.forEach { file -> runCatching { file.delete() } }
    }

    fun uploadProfilePhoto(
        context: Context,
        uri: Uri,
        onResult: (Boolean, String) -> Unit
    ) {
        if (uploadBusy) return
        val appContext = context.applicationContext ?: context
        scope.launch {
            uploadBusy = true
            val tempFiles = mutableListOf<File>()
            state.beginBlockingOperation(
                title = "Actualizando foto de perfil...",
                subtitle = "Subiendo imagen a tu cuenta",
                badge = "Perfil"
            )
            try {
                val prepared = prepareTempDoc(
                    appContext = appContext,
                    tipo = "foto_perfil",
                    uri = uri,
                    maxBytes = MAX_PUBLIC_PHOTO_BYTES,
                    allowedMimes = PUBLIC_ALLOWED_MIMES,
                    unsupportedMimeMessage = "Formato no soportado. Usa JPG, PNG o WebP.",
                    tempFiles = tempFiles
                ).getOrElse { err ->
                    state.endBlockingOperation()
                    onResult(false, err.message ?: "No se pudo leer la imagen seleccionada.")
                    return@launch
                }
                val presignResult = repository.requestProfilePhotoUpload(
                    mimeType = prepared.mimeType,
                    contentLength = prepared.sizeBytes
                )
                val presigned = when (presignResult) {
                    is ApiResult.Success -> presignResult.data
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onResult(false, presignResult.error.message)
                        return@launch
                    }
                }
                val uploadResult = PresignedFileUploader.uploadFile(
                    url = presigned.url,
                    file = prepared.tempFile,
                    mimeType = prepared.mimeType,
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
                cleanupTempFiles(tempFiles)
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
        val appContext = context.applicationContext ?: context
        scope.launch {
            uploadBusy = true
            val tempFiles = mutableListOf<File>()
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
                val loadedDocs = mutableListOf<PreparedTempDoc>()
                for ((tipo, uri) in docInputs) {
                    val prepared = prepareTempDoc(
                        appContext = appContext,
                        tipo = tipo,
                        uri = uri,
                        maxBytes = MAX_PRIVATE_DOC_BYTES,
                        allowedMimes = PRIVATE_ALLOWED_MIMES,
                        unsupportedMimeMessage = "Formato no soportado en $tipo. Usa JPG, PNG, WebP o PDF.",
                        tempFiles = tempFiles
                    ).getOrElse { err ->
                        state.endBlockingOperation()
                        onResult(false, err.message ?: "No se pudo leer el archivo seleccionado ($tipo).")
                        return@launch
                    }
                    loadedDocs.add(prepared)
                }
                val submitResult = repository.submitIdentityVerification(
                    dniNumber = cleanDni,
                    docs = loadedDocs.map { doc ->
                        IdentityDocumentRequestDto(
                            tipoDocumento = doc.tipo,
                            mimeType = doc.mimeType,
                            contentLength = doc.sizeBytes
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
                loadedDocs.forEachIndexed { index, doc ->
                    val presigned = application.documentos[index]
                    val putResult = PresignedFileUploader.uploadFile(
                        url = presigned.url,
                        file = doc.tempFile,
                        mimeType = doc.mimeType,
                        extraHeaders = presigned.headers
                    )
                    if (putResult.isFailure) {
                        state.endBlockingOperation()
                        onResult(
                            false,
                            putResult.exceptionOrNull()?.message ?: "No se pudo subir el documento ${doc.tipo}."
                        )
                        return@launch
                    }
                }
                refreshIdentityVerification()
                fetchAndApplyProfile()
                state.endBlockingOperation()
                onResult(true, "Documento DNI enviado para verificación")
            } finally {
                cleanupTempFiles(tempFiles)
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
        color: String,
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
        val cleanColor = color.trim()
        if (cleanPlate.isBlank() || cleanBrand.isBlank() || cleanModel.isBlank() || cleanColor.isBlank() || capacity !in 1..20) {
            onResult(false, "Completa placa, marca, modelo, color y capacidad validos.")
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
        val appContext = context.applicationContext ?: context
        scope.launch {
            uploadBusy = true
            val tempFiles = mutableListOf<File>()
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
                    val loadedDniDocs = mutableListOf<PreparedTempDoc>()
                    for ((tipo, uri) in dniInputs) {
                        val prepared = prepareTempDoc(
                            appContext = appContext,
                            tipo = tipo,
                            uri = uri,
                            maxBytes = MAX_PRIVATE_DOC_BYTES,
                            allowedMimes = PRIVATE_ALLOWED_MIMES,
                            unsupportedMimeMessage = "Formato no soportado en $tipo. Usa JPG, PNG, WebP o PDF.",
                            tempFiles = tempFiles
                        ).getOrElse { err ->
                            state.endBlockingOperation()
                            val msg = err.message ?: "archivo inválido"
                            val finalMsg = if (err is IllegalArgumentException && msg.startsWith("Formato no soportado")) {
                                msg
                            } else {
                                "Error al leer $tipo: $msg"
                            }
                            onResult(false, finalMsg)
                            return@launch
                        }
                        loadedDniDocs.add(prepared)
                    }
                    val dniSubmit = repository.submitIdentityVerification(
                        dniNumber = cleanDni,
                        docs = loadedDniDocs.map { doc ->
                            IdentityDocumentRequestDto(
                                tipoDocumento = doc.tipo,
                                mimeType = doc.mimeType,
                                contentLength = doc.sizeBytes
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
                    loadedDniDocs.forEachIndexed { idx, doc ->
                        val presigned = dniApp.documentos[idx]
                        val putRes = PresignedFileUploader.uploadFile(
                            url = presigned.url,
                            file = doc.tempFile,
                            mimeType = doc.mimeType,
                            extraHeaders = presigned.headers
                        )
                        if (putRes.isFailure) {
                            state.endBlockingOperation()
                            onResult(false, "No se pudo subir ${doc.tipo}: ${putRes.exceptionOrNull()?.message ?: "error"}")
                            return@launch
                        }
                    }
                }

                val driverInputs = listOf(
                    "licencia" to licenseUri,
                    "soat" to soatUri,
                    "tarjeta_propiedad" to propertyCardUri
                )
                val loadedDriverDocs = mutableListOf<PreparedTempDoc>()
                for ((tipo, uri) in driverInputs) {
                    val prepared = prepareTempDoc(
                        appContext = appContext,
                        tipo = tipo,
                        uri = uri,
                        maxBytes = MAX_PRIVATE_DOC_BYTES,
                        allowedMimes = PRIVATE_ALLOWED_MIMES,
                        unsupportedMimeMessage = "Formato no soportado en $tipo. Usa JPG, PNG, WebP o PDF.",
                        tempFiles = tempFiles
                    ).getOrElse { err ->
                        state.endBlockingOperation()
                        val msg = err.message ?: "archivo inválido"
                        val finalMsg = if (err is IllegalArgumentException && msg.startsWith("Formato no soportado")) {
                            msg
                        } else {
                            "Error al leer $tipo: $msg"
                        }
                        onResult(false, finalMsg)
                        return@launch
                    }
                    loadedDriverDocs.add(prepared)
                }
                val request = DriverApplyRequestDto(
                    vehiculo = DriverVehicleRequestDto(
                        placa = cleanPlate,
                        marca = cleanBrand,
                        modelo = cleanModel,
                        anio = year,
                        color = cleanColor,
                        capacidadPasajeros = capacity
                    ),
                    documentos = loadedDriverDocs.map { doc ->
                        IdentityDocumentRequestDto(
                            tipoDocumento = doc.tipo,
                            mimeType = doc.mimeType,
                            contentLength = doc.sizeBytes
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
                loadedDriverDocs.forEachIndexed { idx, doc ->
                    val presigned = application.documentos[idx]
                    val putRes = PresignedFileUploader.uploadFile(
                        url = presigned.url,
                        file = doc.tempFile,
                        mimeType = doc.mimeType,
                        extraHeaders = presigned.headers
                    )
                    if (putRes.isFailure) {
                        state.endBlockingOperation()
                        onResult(false, "No se pudo subir ${doc.tipo}: ${putRes.exceptionOrNull()?.message ?: "error"}")
                        return@launch
                    }
                }
                refreshIdentityVerification()
                refreshDriverStatus()
                fetchAndApplyProfile()
                state.endBlockingOperation()
                onResult(true, "Solicitud de conductor enviada al panel de revisión")
            } finally {
                cleanupTempFiles(tempFiles)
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
        color: String,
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
        val cleanColor = color.trim()
        if (cleanPlate.isBlank() || cleanBrand.isBlank() || cleanModel.isBlank() || cleanColor.isBlank() || capacity !in 1..20) {
            onResult(false, "Completa placa, marca, modelo, color y capacidad validos.")
            return
        }
        val appContext = context.applicationContext ?: context
        scope.launch {
            uploadBusy = true
            val tempFiles = mutableListOf<File>()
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
                val loadedDocs = mutableListOf<PreparedTempDoc>()
                for ((tipo, docUri) in docInputs) {
                    val prepared = prepareTempDoc(
                        appContext = appContext,
                        tipo = tipo,
                        uri = docUri,
                        maxBytes = MAX_PRIVATE_DOC_BYTES,
                        allowedMimes = PRIVATE_ALLOWED_MIMES,
                        unsupportedMimeMessage = "Formato no soportado en $tipo. Usa JPG, PNG, WebP o PDF.",
                        tempFiles = tempFiles
                    ).getOrElse { err ->
                        state.endBlockingOperation()
                        val msg = err.message ?: "archivo inválido"
                        val finalMsg = if (err is IllegalArgumentException && msg.startsWith("Formato no soportado")) {
                            msg
                        } else {
                            "Error al leer $tipo: $msg"
                        }
                        onResult(false, finalMsg)
                        return@launch
                    }
                    loadedDocs.add(prepared)
                }
                val request = DriverApplyRequestDto(
                    vehiculo = DriverVehicleRequestDto(
                        placa = cleanPlate,
                        marca = cleanBrand,
                        modelo = cleanModel,
                        anio = year,
                        color = cleanColor,
                        capacidadPasajeros = capacity
                    ),
                    documentos = loadedDocs.map { doc ->
                        IdentityDocumentRequestDto(
                            tipoDocumento = doc.tipo,
                            mimeType = doc.mimeType,
                            contentLength = doc.sizeBytes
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
                loadedDocs.forEachIndexed { index, doc ->
                    val presigned = application.documentos[index]
                    val putResult = PresignedFileUploader.uploadFile(
                        url = presigned.url,
                        file = doc.tempFile,
                        mimeType = doc.mimeType,
                        extraHeaders = presigned.headers
                    )
                    if (putResult.isFailure) {
                        state.endBlockingOperation()
                        onResult(
                            false,
                            "No se pudo subir ${doc.tipo}: ${putResult.exceptionOrNull()?.message ?: "error de carga"}"
                        )
                        return@launch
                    }
                }
                refreshDriverStatus()
                fetchAndApplyProfile()
                state.endBlockingOperation()
                onResult(true, "Solicitud de conductor y documentos enviados")
            } finally {
                cleanupTempFiles(tempFiles)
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
        profileRevision++
        profileDetails = ProfileDetails()
        profileSetupRequired = false
        profileEditorOpen = false
        profileSaveBusy = false
        profilePhotoUrl = null
        identityStatus = null
        driverStatus = null
        uploadBusy = false
    }

    private fun applyMeProfile(me: MeProfileDto) {
        val surname = if (me.departamento.isNullOrBlank()) displaySurname(me.apellidos) else me.apellidos
        profileDetails = ProfileDetails(me.nombres, surname, me.departamento)
        profileSetupRequired = me.perfilInicialPendiente ||
            (profileSetupRequired && me.departamento.isNullOrBlank())
        state.setProfileUpdateNotice(!profileSetupRequired && profileDetails.needsUpdate)
        val fullName = listOf(me.nombres, surname)
            .filter { it.isNotBlank() }
            .joinToString(" ")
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
        val revision = profileRevision
        val userId = state.remoteUserId
        return when (val result = repository.getMe()) {
            is ApiResult.Success -> {
                if (revision != profileRevision || userId != state.remoteUserId || profileSaveBusy) return false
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
