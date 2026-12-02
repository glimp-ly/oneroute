package com.oneroute.data.remote.messaging

import com.google.gson.Gson
import com.oneroute.core.network.ApiResult
import com.oneroute.core.network.safeApiCall
import com.oneroute.core.network.safeEmptyApiCall
import com.oneroute.data.model.ChatMessage
import com.oneroute.data.model.ChatMessageType
import com.oneroute.data.model.Conversation
import com.oneroute.data.model.NotificationCategory
import com.oneroute.data.model.NotificationItem
import com.oneroute.data.model.NotificationKind
import com.oneroute.data.model.ReceivedReportCase
import java.time.Duration
import java.time.Instant
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import java.util.UUID

class MessagingRepository(
    private val api: MessagingApi,
    private val gson: Gson
) {
    suspend fun fetchChats(): ApiResult<List<Conversation>> {
        return when (val res = safeApiCall(gson) { api.getChats() }) {
            is ApiResult.Success -> ApiResult.Success(res.data.map(::toConversation))
            is ApiResult.Failure -> {
                if (res.error.code == "EMPTY_RESPONSE") ApiResult.Success(emptyList()) else res
            }
        }
    }

    suspend fun fetchChatMessages(reservaId: String, currentUserId: String?): ApiResult<List<ChatMessage>> {
        return when (val res = safeApiCall(gson) { api.getChatMessages(reservaId) }) {
            is ApiResult.Success -> ApiResult.Success(res.data.map { toChatMessage(it, currentUserId) })
            is ApiResult.Failure -> {
                if (res.error.code == "EMPTY_RESPONSE") ApiResult.Success(emptyList()) else res
            }
        }
    }

    suspend fun sendChatMessage(
        reservaId: String,
        text: String,
        currentUserId: String?
    ): ApiResult<ChatMessage> {
        val req = SendChatMessageRequestDto(
            clientEventId = UUID.randomUUID().toString(),
            tipo = "texto",
            contenido = text.trim()
        )
        return when (val res = safeApiCall(gson) { api.sendChatMessage(reservaId, req) }) {
            is ApiResult.Success -> ApiResult.Success(toChatMessage(res.data, currentUserId))
            is ApiResult.Failure -> res
        }
    }

    suspend fun fetchNotifications(): ApiResult<List<NotificationItem>> {
        return when (val res = safeApiCall(gson) { api.getNotifications() }) {
            is ApiResult.Success -> ApiResult.Success(res.data.map(::toNotificationItem))
            is ApiResult.Failure -> {
                if (res.error.code == "EMPTY_RESPONSE") ApiResult.Success(emptyList()) else res
            }
        }
    }

    suspend fun markAllNotificationsRead(): ApiResult<Unit> =
        safeEmptyApiCall(gson) { api.markNotificationsRead(null) }

    suspend fun triggerSos(
        viajeId: String,
        lat: Double,
        lng: Double,
        description: String? = null
    ): ApiResult<SosAlertRemoteDto> = safeApiCall(gson) {
        api.triggerSos(
            CreateSosRequestDto(
                viajeId = viajeId,
                clientEventId = UUID.randomUUID().toString(),
                lat = lat,
                lng = lng,
                descripcion = description,
                llamadaEmergenciaRealizada = false
            )
        )
    }

    suspend fun createIncident(
        viajeId: String,
        description: String,
        lat: Double? = null,
        lng: Double? = null
    ): ApiResult<IncidentRemoteDto> = safeApiCall(gson) {
        api.createIncident(
            CreateIncidentRequestDto(
                viajeId = viajeId,
                clientEventId = UUID.randomUUID().toString(),
                descripcion = description,
                lat = lat,
                lng = lng
            )
        )
    }

    suspend fun fetchReceivedReports(): ApiResult<List<ReceivedReportCase>> {
        return when (val res = safeApiCall(gson) { api.getReceivedReports() }) {
            is ApiResult.Success -> ApiResult.Success(res.data.map(::toReceivedReportCase))
            is ApiResult.Failure -> {
                if (res.error.code == "EMPTY_RESPONSE") ApiResult.Success(emptyList()) else res
            }
        }
    }

    suspend fun presentDefense(reportId: String, message: String): ApiResult<Unit> =
        safeEmptyApiCall(gson) {
            api.presentDefense(reportId, PresentDefenseRequestDto(mensaje = message.trim()))
        }

    private fun toConversation(dto: ChatSummaryDto): Conversation {
        val codeSuffix = dto.reservaId.takeLast(6).uppercase(Locale.ROOT)
        return Conversation(
            id = dto.reservaId,
            name = "Reserva #$codeSuffix",
            roleLabel = if (dto.activo) "Chat activo" else "Viaje finalizado",
            rating = 5.0,
            preview = dto.ultimoMensaje?.ifBlank { "Conversacion iniciada" } ?: "Sin mensajes recientes",
            time = formatLimaHour(dto.ultimoEnviadoAt ?: dto.createdAt),
            unread = 0,
            routeLabel = "Reserva #$codeSuffix",
            active = dto.activo,
            finished = !dto.activo,
            messages = emptyList()
        )
    }

    private fun toChatMessage(dto: ChatMessageDto, currentUserId: String?): ChatMessage {
        val mappedType = when (dto.tipo.lowercase(Locale.ROOT)) {
            "ubicacion" -> ChatMessageType.LOCATION_PIN
            "archivo" -> ChatMessageType.VOICE_NOTE
            else -> ChatMessageType.TEXT
        }
        val extraVal = when {
            dto.lat != null && dto.lng != null -> "${dto.lat}, ${dto.lng}"
            !dto.archivo.isNullOrBlank() -> dto.archivo
            else -> null
        }
        return ChatMessage(
            id = dto.id,
            fromMe = !currentUserId.isNullOrBlank() && dto.remitenteId.equals(currentUserId, ignoreCase = true),
            text = dto.contenido ?: if (mappedType == ChatMessageType.LOCATION_PIN) "Ubicacion compartida" else "",
            time = formatLimaHour(dto.enviadoAt),
            type = mappedType,
            extra = extraVal
        )
    }

    private fun toNotificationItem(dto: NotificationRemoteDto): NotificationItem {
        val lowerCat = dto.categoria.lowercase(Locale.ROOT)
        val cat = when {
            lowerCat.contains("pago") || lowerCat.contains("billetera") -> NotificationCategory.PAYMENTS
            lowerCat.contains("viaje") || lowerCat.contains("reserva") -> NotificationCategory.TRIPS
            else -> NotificationCategory.SYSTEM
        }
        val kind = when (cat) {
            NotificationCategory.PAYMENTS -> NotificationKind.PAYMENT
            NotificationCategory.TRIPS -> NotificationKind.TRIP
            NotificationCategory.SYSTEM -> if (dto.prioridad.equals("critica", true)) NotificationKind.ALERT else NotificationKind.DOCUMENT
        }
        return NotificationItem(
            id = dto.id,
            title = dto.titulo,
            body = dto.mensaje,
            time = formatLimaHour(dto.createdAt),
            group = formatGroupDay(dto.createdAt),
            category = cat,
            kind = kind,
            read = !dto.leidaAt.isNullOrBlank()
        )
    }

    private fun toReceivedReportCase(dto: ReportRemoteDto): ReceivedReportCase {
        val notifiedAt = dto.notificadoAt ?: dto.createdAt
        val remainingDays = computeRemainingCalendarDays(notifiedAt)
        val submitted = dto.estado.lowercase(Locale.ROOT) in setOf("en_revision", "resuelto", "cerrado")
        return ReceivedReportCase(
            id = dto.id,
            tripLabel = "Viaje #${dto.viajeId.takeLast(6).uppercase(Locale.ROOT)}",
            category = dto.estado.replace('_', ' '),
            summary = dto.descripcion,
            notifiedAt = formatGroupDay(notifiedAt),
            remainingCalendarDays = remainingDays,
            defenseSubmitted = submitted,
            defenseText = null
        )
    }
}

private val limaZone = ZoneId.of("America/Lima")
private val hourFmt = DateTimeFormatter.ofPattern("HH:mm")
private val dateFmt = DateTimeFormatter.ofPattern("dd/MM")

private fun formatLimaHour(rawIso: String): String {
    if (rawIso.isBlank()) return "Ahora"
    return try {
        val dt = OffsetDateTime.parse(rawIso).atZoneSameInstant(limaZone)
        "${dt.format(hourFmt)} hrs"
    } catch (_: Exception) {
        "Ahora"
    }
}

private fun formatGroupDay(rawIso: String): String {
    if (rawIso.isBlank()) return "Recientes"
    return try {
        val local = OffsetDateTime.parse(rawIso).atZoneSameInstant(limaZone).toLocalDate()
        val today = java.time.LocalDate.now(limaZone)
        when (local) {
            today -> "Hoy"
            today.minusDays(1) -> "Ayer"
            else -> local.format(dateFmt)
        }
    } catch (_: Exception) {
        "Recientes"
    }
}

private fun computeRemainingCalendarDays(notifiedIso: String): Int {
    return try {
        val start = OffsetDateTime.parse(notifiedIso).toInstant()
        val deadline = start.plus(Duration.ofDays(7))
        val daysLeft = Duration.between(Instant.now(), deadline).toDays().toInt()
        daysLeft.coerceIn(0, 7)
    } catch (_: Exception) {
        7
    }
}
