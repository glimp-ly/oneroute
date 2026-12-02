package com.oneroute.data.remote.messaging

import androidx.compose.runtime.staticCompositionLocalOf
import com.oneroute.core.navigation.AppState
import com.oneroute.core.network.ApiResult
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import java.util.UUID

val LocalMessagingController = staticCompositionLocalOf<MessagingController?> { null }

class MessagingController(
    private val state: AppState,
    private val repository: MessagingRepository,
    private val scope: CoroutineScope
) {
    fun syncChats() {
        if (!state.isAuthenticated) return
        scope.launch {
            when (val res = repository.fetchChats()) {
                is ApiResult.Success -> state.replaceConversations(res.data)
                is ApiResult.Failure -> Unit
            }
        }
    }

    fun syncChatMessages(reservaId: String) {
        if (!state.isAuthenticated || !isValidUuid(reservaId)) return
        scope.launch {
            when (val res = repository.fetchChatMessages(reservaId, state.remoteUserId)) {
                is ApiResult.Success -> state.replaceConversationMessages(reservaId, res.data)
                is ApiResult.Failure -> Unit
            }
        }
    }

    fun sendChatMessage(reservaId: String, text: String, onError: (String) -> Unit = {}) {
        val clean = text.trim()
        if (clean.isEmpty()) return
        if (!state.isAuthenticated || !isValidUuid(reservaId)) {
            state.sendRideMessage(reservaId, clean)
            return
        }
        scope.launch {
            when (val res = repository.sendChatMessage(reservaId, clean, state.remoteUserId)) {
                is ApiResult.Success -> {
                    val existing = state.conversations.firstOrNull { it.id == reservaId }?.messages.orEmpty()
                    state.replaceConversationMessages(reservaId, existing + res.data)
                }
                is ApiResult.Failure -> onError(res.error.message)
            }
        }
    }

    fun syncNotifications() {
        if (!state.isAuthenticated) return
        scope.launch {
            when (val res = repository.fetchNotifications()) {
                is ApiResult.Success -> state.replaceNotifications(res.data)
                is ApiResult.Failure -> Unit
            }
        }
    }

    fun markAllNotificationsRead() {
        state.markAllNotificationsRead()
        if (!state.isAuthenticated) return
        scope.launch {
            repository.markAllNotificationsRead()
        }
    }

    fun syncReceivedReports() {
        if (!state.isAuthenticated) return
        scope.launch {
            when (val res = repository.fetchReceivedReports()) {
                is ApiResult.Success -> state.replaceReceivedReportCases(res.data)
                is ApiResult.Failure -> Unit
            }
        }
    }

    fun submitDefense(reportId: String, defenseText: String, onResult: (Boolean, String) -> Unit) {
        val clean = defenseText.trim()
        if (clean.isEmpty()) {
            onResult(false, "Ingresa tu descargo antes de enviar.")
            return
        }
        if (!state.isAuthenticated || !isValidUuid(reportId)) {
            val ok = state.submitReportDefense(reportId, clean)
            onResult(ok, if (ok) "Descargo registrado" else "No se pudo registrar el descargo")
            return
        }
        scope.launch {
            when (val res = repository.presentDefense(reportId, clean)) {
                is ApiResult.Success -> {
                    state.submitReportDefense(reportId, clean)
                    onResult(true, "Descargo registrado en servidor")
                }
                is ApiResult.Failure -> onResult(false, res.error.message)
            }
        }
    }

    fun triggerSos(viajeId: String, lat: Double, lng: Double, description: String?, onResult: (Boolean, String) -> Unit) {
        if (!state.isAuthenticated || !isValidUuid(viajeId)) {
            onResult(true, "Alerta SOS activada")
            return
        }
        scope.launch {
            when (val res = repository.triggerSos(viajeId, lat, lng, description)) {
                is ApiResult.Success -> onResult(true, "Alerta SOS enviada a central y contactos")
                is ApiResult.Failure -> onResult(false, res.error.message)
            }
        }
    }

    fun reportIncident(viajeId: String, category: String, description: String, onResult: (Boolean, String) -> Unit) {
        val clean = description.trim()
        if (!state.isAuthenticated || !isValidUuid(viajeId)) {
            val ok = state.reportIncident(viajeId, category, clean)
            onResult(ok, if (ok) "Incidente registrado" else "Describe el incidente")
            return
        }
        scope.launch {
            when (val res = repository.createIncident(viajeId, "[$category] $clean")) {
                is ApiResult.Success -> {
                    state.reportIncident(viajeId, category, clean)
                    onResult(true, "Incidente registrado en servidor")
                }
                is ApiResult.Failure -> onResult(false, res.error.message)
            }
        }
    }

    private fun isValidUuid(raw: String): Boolean = runCatching {
        UUID.fromString(raw)
        true
    }.getOrDefault(false)
}
