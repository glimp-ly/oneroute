package com.oneroute.data.remote.auth

import android.content.Context
import androidx.compose.runtime.staticCompositionLocalOf
import com.oneroute.BuildConfig
import com.oneroute.core.navigation.AppState
import com.oneroute.core.network.ApiResult
import com.oneroute.core.network.RealtimeWebSocketClient
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch

val LocalAuthController = staticCompositionLocalOf<AuthSessionController?> { null }

/**
 * Coordinates auth_identity REST calls with AppState, TokenStore, and RealtimeWebSocketClient.
 */
class AuthSessionController(
    private val state: AppState,
    private val repository: AuthRepository,
    private val webSocketClient: RealtimeWebSocketClient,
    private val scope: CoroutineScope
) {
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
                val me = result.data
                val fullName = listOf(me.nombres, me.apellidos)
                    .filter { it.isNotBlank() }
                    .joinToString(" ")
                state.applyRemoteProfile(
                    userId = me.id,
                    fullName = fullName,
                    email = me.correo,
                    phone = me.telefono.orEmpty(),
                    identityVerified = me.identidadVerificada
                )
                repository.currentAccessToken()?.let { token ->
                    webSocketClient.connect(token)
                }
                if (me.id.isNotBlank()) {
                    webSocketClient.subscribe("user:${me.id}")
                }
                refreshEmergencyContacts()
                true
            }
            is ApiResult.Failure -> {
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
                    if (data.accessToken.isNotBlank()) {
                        webSocketClient.connect(data.accessToken)
                    }
                    user?.id?.takeIf { it.isNotBlank() }?.let { id ->
                        webSocketClient.subscribe("user:$id")
                    }
                    refreshEmergencyContacts()
                    state.updateAuthBusy(false)
                    onSuccess()
                }
                is ApiResult.Failure -> {
                    state.updateAuthBusy(false)
                    state.updateAuthError(result.error.message)
                }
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
                    if (data.accessToken.isNotBlank()) {
                        webSocketClient.connect(data.accessToken)
                    }
                    user?.id?.takeIf { it.isNotBlank() }?.let { id ->
                        webSocketClient.subscribe("user:$id")
                    }
                    refreshEmergencyContacts()
                    state.updateAuthBusy(false)
                    onSuccess()
                }
                is ApiResult.Failure -> {
                    state.updateAuthBusy(false)
                    state.updateAuthError(result.error.message)
                }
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
                    if (data.accessToken.isNotBlank()) {
                        webSocketClient.connect(data.accessToken)
                    }
                    user?.id?.takeIf { it.isNotBlank() }?.let { id ->
                        webSocketClient.subscribe("user:$id")
                    }
                    state.updateAuthBusy(false)
                    onSuccess()
                }
                is ApiResult.Failure -> {
                    state.updateAuthBusy(false)
                    state.updateAuthError(result.error.message)
                }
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
                    val me = result.data
                    val resolvedName = listOf(me.nombres, me.apellidos)
                        .filter { it.isNotBlank() }
                        .joinToString(" ")
                        .ifBlank { fullName.trim() }
                    state.applyRemoteProfile(
                        userId = me.id,
                        fullName = resolvedName,
                        email = me.correo,
                        phone = me.telefono.orEmpty(),
                        identityVerified = me.identidadVerificada
                    )
                    onResult(true, "Perfil actualizado")
                }
                is ApiResult.Failure -> {
                    onResult(false, result.error.message)
                }
            }
        }
    }

    fun syncEmergencyContacts() {
        scope.launch {
            refreshEmergencyContacts()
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
            when (val result = repository.createEmergencyContact(name, relationship, phone, isPrimary)) {
                is ApiResult.Success -> {
                    refreshEmergencyContacts()
                    onResult(true, "Contacto agregado")
                }
                is ApiResult.Failure -> onResult(false, result.error.message)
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
            when (val result = repository.deleteEmergencyContact(id)) {
                is ApiResult.Success -> refreshEmergencyContacts()
                is ApiResult.Failure -> onError(result.error.message)
            }
        }
    }

    fun logout(onFinished: () -> Unit) {
        scope.launch {
            state.updateAuthBusy(true)
            repository.logout()
            webSocketClient.disconnect()
            state.clearAuthSession()
            onFinished()
        }
    }

    fun handleSessionExpired(onExpired: () -> Unit) {
        scope.launch {
            webSocketClient.disconnect()
            state.clearAuthSession()
            onExpired()
        }
    }

    private suspend fun refreshEmergencyContacts() {
        if (!repository.hasStoredSession()) return
        when (val result = repository.fetchEmergencyContacts()) {
            is ApiResult.Success -> state.replaceEmergencyContacts(result.data)
            is ApiResult.Failure -> Unit
        }
    }
}
