package com.oneroute.data.remote.messaging

import android.content.Context
import android.net.Uri
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.DataSection
import com.oneroute.core.network.ApiResult
import com.oneroute.core.network.PresignedFileUploader
import com.oneroute.data.model.UserReportRecord
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.util.UUID

val LocalMessagingController = staticCompositionLocalOf<MessagingController?> { null }

class MessagingController(
    private val state: AppState,
    private val repository: MessagingRepository,
    private val scope: CoroutineScope
) {
    var supportTickets by mutableStateOf<List<SupportTicketRemoteDto>>(emptyList())
        private set
    private var ticketThreads by mutableStateOf<Map<String, List<TicketMessageRemoteDto>>>(emptyMap())
    private var ticketErrors by mutableStateOf<Map<String, String>>(emptyMap())
    var supportTicketsError by mutableStateOf<String?>(null)
        private set
    private var sessionRevision = 0

    fun ticketMessages(ticketId: String) = ticketThreads[ticketId]
    fun ticketMessagesError(ticketId: String) = ticketErrors[ticketId]
    var busy by mutableStateOf(false)
        private set
    var receivedReportEvidenceUrls by mutableStateOf<Map<String, List<String>>>(emptyMap())
        private set

    fun resetSession() {
        supportTickets = emptyList()
        ticketThreads = emptyMap()
        ticketErrors = emptyMap()
        supportTicketsError = null
        sessionRevision++
        receivedReportEvidenceUrls = emptyMap()
        busy = false
    }

    fun syncChats() {
        if (!state.isAuthenticated) return
        scope.launch {
            var succeeded = false
            state.beginSectionLoad(DataSection.CONVERSATIONS)
            try {
                when (val res = repository.fetchChats()) {
                    is ApiResult.Success -> {
                        state.replaceConversations(res.data)
                        succeeded = true
                    }
                    is ApiResult.Failure -> Unit
                }
            } finally {
                state.finishSectionLoad(DataSection.CONVERSATIONS, markLoaded = succeeded)
            }
        }
    }

    fun syncChatMessages(reservaId: String) {
        if (!state.isAuthenticated || !isValidUuid(reservaId)) return
        scope.launch {
            val needSkeleton = state.conversations.firstOrNull { it.id == reservaId }?.messages.isNullOrEmpty()
            var succeeded = !needSkeleton
            state.beginSectionLoad(DataSection.CHAT_MESSAGES, forceSkeleton = needSkeleton)
            try {
                when (val res = repository.fetchChatMessages(reservaId, state.remoteUserId)) {
                    is ApiResult.Success -> {
                        state.replaceConversationMessages(reservaId, res.data)
                        succeeded = true
                    }
                    is ApiResult.Failure -> Unit
                }
            } finally {
                state.finishSectionLoad(DataSection.CHAT_MESSAGES, markLoaded = succeeded)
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
            var succeeded = false
            state.beginSectionLoad(DataSection.NOTIFICATIONS)
            try {
                when (val res = repository.fetchNotifications()) {
                    is ApiResult.Success -> {
                        state.replaceNotifications(res.data)
                        succeeded = true
                    }
                    is ApiResult.Failure -> Unit
                }
            } finally {
                state.finishSectionLoad(DataSection.NOTIFICATIONS, markLoaded = succeeded)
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
            var succeeded = false
            state.beginSectionLoad(DataSection.SAFETY_REPORTS)
            try {
                when (val res = repository.fetchReceivedReportsRaw()) {
                    is ApiResult.Success -> {
                        state.replaceReceivedReportCases(res.data.map(repository::toReceivedReportCase))
                        receivedReportEvidenceUrls = res.data.associate { dto ->
                            dto.id to dto.evidenciaUrls.ifEmpty { dto.evidencias }
                        }
                        succeeded = true
                    }
                    is ApiResult.Failure -> Unit
                }
            } finally {
                state.finishSectionLoad(DataSection.SAFETY_REPORTS, markLoaded = succeeded)
            }
        }
    }

    fun submitDefense(
        reportId: String,
        defenseText: String,
        context: Context? = null,
        evidenceUri: Uri? = null,
        onResult: (Boolean, String) -> Unit
    ) {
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
        val appContext = context?.applicationContext
        scope.launch {
            busy = true
            state.beginBlockingOperation(
                title = "Enviando tu descargo...",
                subtitle = "Adjuntando evidencia al expediente del reporte",
                badge = "Descargo"
            )
            try {
                val objectKey = uploadOptionalEvidence(appContext, evidenceUri, "descargo").getOrElse { err ->
                    state.endBlockingOperation()
                    busy = false
                    onResult(false, err.message ?: "No se pudo subir la evidencia.")
                    return@launch
                }
                when (val res = repository.presentDefense(reportId, clean, listOfNotNull(objectKey))) {
                    is ApiResult.Success -> {
                        state.submitReportDefense(reportId, clean)
                        state.endBlockingOperation()
                        busy = false
                        onResult(true, "Descargo registrado en servidor")
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        busy = false
                        onResult(false, res.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                busy = false
            }
        }
    }

    fun triggerSos(
        viajeId: String,
        lat: Double,
        lng: Double,
        description: String?,
        reservaId: String? = null,
        onResult: (Boolean, String) -> Unit
    ) {
        if (!state.isAuthenticated || !isValidUuid(viajeId)) {
            onResult(true, "Alerta SOS activada")
            return
        }
        scope.launch {
            busy = true
            state.beginBlockingOperation(
                title = "Activando alerta SOS...",
                subtitle = "Notificando a central y contactos de emergencia",
                badge = "Emergencia SOS"
            )
            try {
                when (
                    val res = repository.triggerSos(
                        viajeId = viajeId,
                        lat = lat,
                        lng = lng,
                        description = description,
                        reservaId = reservaId?.takeIf(::isValidUuid)
                    )
                ) {
                    is ApiResult.Success -> {
                        state.endBlockingOperation()
                        busy = false
                        onResult(true, "Alerta SOS enviada a central y contactos")
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        busy = false
                        onResult(false, res.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                busy = false
            }
        }
    }

    fun reportIncident(
        viajeId: String,
        category: String,
        description: String,
        lat: Double? = null,
        lng: Double? = null,
        reservaId: String? = null,
        context: Context? = null,
        evidenceUri: Uri? = null,
        onResult: (Boolean, String) -> Unit
    ) {
        val clean = description.trim()
        if (clean.isEmpty()) {
            onResult(false, "Describe el incidente antes de enviarlo.")
            return
        }
        if (!state.isAuthenticated || !isValidUuid(viajeId)) {
            val ok = state.reportIncident(viajeId, category, clean)
            onResult(ok, if (ok) "Incidente registrado" else "Describe el incidente")
            return
        }
        val appContext = context?.applicationContext
        scope.launch {
            busy = true
            state.beginBlockingOperation(
                title = "Registrando incidente...",
                subtitle = "Guardando alerta y evidencias de seguridad",
                badge = "Seguridad"
            )
            try {
                val objectKey = uploadOptionalEvidence(appContext, evidenceUri, "incidente").getOrElse { err ->
                    state.endBlockingOperation()
                    busy = false
                    onResult(false, err.message ?: "No se pudo subir la evidencia.")
                    return@launch
                }
                when (
                    val res = repository.createIncident(
                        viajeId = viajeId,
                        description = "[$category] $clean",
                        lat = lat,
                        lng = lng,
                        reservaId = reservaId?.takeIf(::isValidUuid),
                        evidencias = listOfNotNull(objectKey)
                    )
                ) {
                    is ApiResult.Success -> {
                        state.reportIncident(viajeId, category, clean)
                        state.endBlockingOperation()
                        busy = false
                        onResult(true, "Incidente registrado en servidor")
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        busy = false
                        onResult(false, res.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                busy = false
            }
        }
    }

    internal fun createUserReport(
        reservation: ReportReservation,
        categories: List<String>,
        description: String,
        context: Context? = null,
        evidenceUri: Uri? = null,
        onResult: (Boolean, String) -> Unit
    ) {
        if (busy) return
        if (!state.isAuthenticated) {
            onResult(false, "Inicia sesión para enviar un reclamo formal.")
            return
        }
        val cleanDescription = description.trim()
        if (cleanDescription.isEmpty() || categories.isEmpty()) {
            onResult(false, "Selecciona los motivos y describe lo ocurrido.")
            return
        }
        if (!reservation.isValid) {
            onResult(false, "Selecciona una reserva válida para enviar el reclamo.")
            return
        }

        val senderId = state.remoteUserId
        val appContext = context?.applicationContext
        busy = true
        scope.launch {
            state.beginBlockingOperation(
                title = "Enviando reclamo formal...",
                subtitle = "Registrando la evidencia y el reclamo en el servidor",
                badge = "Reclamo"
            )
            try {
                val objectKey = uploadOptionalEvidence(appContext, evidenceUri, "reporte").getOrElse { err ->
                    onResult(false, err.message ?: "No se pudo subir la evidencia.")
                    return@launch
                }
                if (!state.isAuthenticated || state.remoteUserId != senderId) return@launch
                val result = repository.createReport(
                    viajeId = reservation.tripId,
                    reservaId = reservation.reservationId,
                    reportadoId = reservation.reportedUserId,
                    description = "[${categories.joinToString(", ")}] $cleanDescription",
                    categoriaNombre = categories.first(),
                    evidencias = listOfNotNull(objectKey)
                )
                if (!state.isAuthenticated || state.remoteUserId != senderId) return@launch
                when (result) {
                    is ApiResult.Success -> {
                        val confirmed = result.data
                        if (!isReportUuid(confirmed.id) ||
                            !confirmed.viajeId.equals(reservation.tripId, ignoreCase = true) ||
                            !confirmed.reservaId.equals(reservation.reservationId, ignoreCase = true)
                        ) {
                            onResult(false, "La API no confirmó el identificador y la reserva del reclamo.")
                            return@launch
                        }
                        state.recordSentReport(
                            UserReportRecord(
                                id = confirmed.id,
                                tripId = confirmed.viajeId,
                                reportedUserName = reservation.reportedName,
                                categories = categories,
                                description = cleanDescription,
                                createdAt = confirmed.createdAt,
                                status = if (confirmed.estado.equals("recibido", ignoreCase = true)) {
                                    "Recibido"
                                } else {
                                    confirmed.estado
                                }
                            )
                        )
                        onResult(true, "Reclamo registrado en el servidor.")
                    }
                    is ApiResult.Failure -> onResult(false, result.error.message)
                }
            } finally {
                state.endBlockingOperation()
                busy = false
            }
        }
    }

    fun syncTickets() {
        val userId = state.remoteUserId ?: return
        val revision = sessionRevision
        scope.launch {
            var succeeded = false
            state.beginSectionLoad(DataSection.SUPPORT_TICKETS)
            try {
                val result = repository.fetchTickets()
                if (revision != sessionRevision || userId != state.remoteUserId) return@launch
                when (result) {
                    is ApiResult.Success -> {
                        supportTickets = result.data
                        supportTicketsError = null
                        succeeded = true
                    }
                    is ApiResult.Failure -> supportTicketsError = result.error.message
                }
            } finally {
                if (revision == sessionRevision) {
                    state.finishSectionLoad(DataSection.SUPPORT_TICKETS, markLoaded = succeeded)
                }
            }
        }
    }

    fun createSupportTicket(
        categoria: String,
        asunto: String,
        descripcion: String,
        prioridad: String = "normal",
        viajeId: String? = null,
        reservaId: String? = null,
        onResult: (SupportTicketRemoteDto?, String) -> Unit
    ) {
        val cleanSubject = asunto.trim()
        val cleanDesc = descripcion.trim()
        if (cleanSubject.isEmpty() || cleanDesc.isEmpty()) {
            onResult(null, "Completa asunto y descripcion del ticket.")
            return
        }
        if (!state.isAuthenticated) {
            onResult(null, "Inicia sesion para crear un ticket de soporte.")
            return
        }
        scope.launch {
            busy = true
            state.beginBlockingOperation(
                title = "Creando ticket de soporte...",
                subtitle = "Registrando tu consulta en el centro de ayuda",
                badge = "Soporte"
            )
            try {
                when (
                    val res = repository.createTicket(
                        categoria = categoria,
                        asunto = cleanSubject,
                        descripcion = cleanDesc,
                        prioridad = prioridad,
                        viajeId = viajeId?.takeIf(::isValidUuid),
                        reservaId = reservaId?.takeIf(::isValidUuid)
                    )
                ) {
                    is ApiResult.Success -> {
                        val created = res.data
                        supportTickets = listOf(created) + supportTickets.filterNot { it.id == created.id }
                        state.endBlockingOperation()
                        busy = false
                        onResult(created, "Ticket #${created.codigo.ifBlank { created.id.takeLast(6) }} creado")
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        busy = false
                        onResult(null, res.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                busy = false
            }
        }
    }

    fun syncTicketMessages(ticketId: String) {
        val userId = state.remoteUserId ?: return
        if (!isValidUuid(ticketId)) return
        val revision = sessionRevision
        scope.launch {
            val result = repository.fetchTicketMessages(ticketId)
            if (revision != sessionRevision || userId != state.remoteUserId) return@launch
            when (result) {
                is ApiResult.Success -> {
                    val retained = ticketThreads[ticketId].orEmpty()
                    val messages = (result.data.filter { it.ticketId == ticketId } + retained)
                        .distinctBy { it.id }
                    ticketThreads = ticketThreads + (ticketId to messages)
                    ticketErrors = ticketErrors - ticketId
                }
                is ApiResult.Failure -> ticketErrors = ticketErrors + (ticketId to result.error.message)
            }
        }
    }

    fun sendTicketMessage(
        ticketId: String,
        message: String,
        context: Context? = null,
        attachmentUri: Uri? = null,
        onResult: (Boolean, String) -> Unit = { _, _ -> }
    ) {
        val clean = message.trim()
        if (clean.isEmpty() && attachmentUri == null) return
        val userId = state.remoteUserId
        if (userId == null || !isValidUuid(ticketId)) {
            onResult(false, "Abre un ticket de soporte válido con tu sesión iniciada.")
            return
        }
        if (busy) return
        busy = true
        val revision = sessionRevision
        val appContext = context?.applicationContext
        scope.launch {
            try {
                val objectKey = uploadOptionalEvidence(appContext, attachmentUri, "ticket").getOrElse { err ->
                    onResult(false, err.message ?: "No se pudo subir el archivo adjunto.")
                    return@launch
                }
                if (revision != sessionRevision || userId != state.remoteUserId) return@launch
                val payloadText = clean.ifBlank { "Archivo adjunto enviado" }
                val result = repository.addTicketMessage(ticketId, payloadText, listOfNotNull(objectKey))
                if (revision != sessionRevision || userId != state.remoteUserId) return@launch
                when (result) {
                    is ApiResult.Success -> {
                        val messageDto = result.data
                        if (messageDto.ticketId != ticketId || !isValidUuid(messageDto.id)) {
                            onResult(false, "La API no confirmó el mensaje. Actualiza el chat antes de reintentar.")
                            return@launch
                        }
                        val messages = (ticketThreads[ticketId].orEmpty() + messageDto).distinctBy { it.id }
                        ticketThreads = ticketThreads + (ticketId to messages)
                        onResult(true, "Mensaje enviado")
                    }
                    is ApiResult.Failure -> onResult(false, result.error.message)
                }
            } finally {
                if (revision == sessionRevision) busy = false
            }
        }
    }

    private suspend fun uploadOptionalEvidence(
        context: Context?,
        uri: Uri?,
        contexto: String
    ): Result<String?> {
        if (uri == null || context == null) return Result.success(null)
        val appContext = context.applicationContext ?: context
        val localFile = withContext(Dispatchers.IO) {
            PresignedFileUploader.readAndPrepareUri(appContext, uri)
        }.getOrElse { err ->
            return Result.failure(err)
        }
        val presign = repository.presignUpload(
            contexto = contexto,
            mimeType = localFile.mimeType,
            contentLength = localFile.sizeBytes
        )
        val uploadInfo = when (presign) {
            is ApiResult.Success -> presign.data
            is ApiResult.Failure -> return Result.failure(IllegalStateException(presign.error.message))
        }
        if (uploadInfo.url.isBlank() || uploadInfo.objectKey.isBlank()) {
            return Result.failure(IllegalStateException("No se recibio una URL valida para subir la evidencia."))
        }
        PresignedFileUploader.upload(
            url = uploadInfo.url,
            bytes = localFile.bytes,
            mimeType = localFile.mimeType,
            extraHeaders = uploadInfo.headers
        ).getOrElse { err ->
            return Result.failure(err)
        }
        return Result.success(uploadInfo.objectKey)
    }

    private fun isValidUuid(raw: String): Boolean = runCatching {
        UUID.fromString(raw)
        true
    }.getOrDefault(false)
}
