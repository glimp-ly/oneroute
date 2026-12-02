package com.oneroute.data.remote.messaging

import com.google.gson.annotations.SerializedName

data class ChatSummaryDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("reserva_id") val reservaId: String = "",
    @SerializedName("activo") val activo: Boolean = true,
    @SerializedName("ultimo_mensaje") val ultimoMensaje: String? = null,
    @SerializedName("ultimo_enviado_at") val ultimoEnviadoAt: String? = null,
    @SerializedName("created_at") val createdAt: String = "",
    @SerializedName("cerrado_at") val cerradoAt: String? = null
)

data class ChatMessageDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("chat_id") val chatId: String = "",
    @SerializedName("remitente_id") val remitenteId: String = "",
    @SerializedName("client_event_id") val clientEventId: String? = null,
    @SerializedName("tipo") val tipo: String = "texto",
    @SerializedName("contenido") val contenido: String? = null,
    @SerializedName("archivo") val archivo: String? = null,
    @SerializedName("lat") val lat: Double? = null,
    @SerializedName("lng") val lng: Double? = null,
    @SerializedName("enviado_at") val enviadoAt: String = "",
    @SerializedName("leido_at") val leidoAt: String? = null
)

data class SendChatMessageRequestDto(
    @SerializedName("client_event_id") val clientEventId: String,
    @SerializedName("tipo") val tipo: String = "texto",
    @SerializedName("contenido") val contenido: String? = null,
    @SerializedName("archivo") val archivo: String? = null,
    @SerializedName("lat") val lat: Double? = null,
    @SerializedName("lng") val lng: Double? = null
)

data class NotificationRemoteDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("usuario_id") val usuarioId: String = "",
    @SerializedName("categoria") val categoria: String = "sistema",
    @SerializedName("titulo") val titulo: String = "",
    @SerializedName("mensaje") val mensaje: String = "",
    @SerializedName("prioridad") val prioridad: String = "normal",
    @SerializedName("leida_at") val leidaAt: String? = null,
    @SerializedName("created_at") val createdAt: String = ""
)

data class CreateSosRequestDto(
    @SerializedName("viaje_id") val viajeId: String,
    @SerializedName("reserva_id") val reservaId: String? = null,
    @SerializedName("client_event_id") val clientEventId: String,
    @SerializedName("lat") val lat: Double,
    @SerializedName("lng") val lng: Double,
    @SerializedName("descripcion") val descripcion: String? = null,
    @SerializedName("llamada_emergencia_realizada") val llamadaEmergenciaRealizada: Boolean = false
)

data class SosAlertRemoteDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("viaje_id") val viajeId: String = "",
    @SerializedName("estado") val estado: String = ""
)

data class CreateIncidentRequestDto(
    @SerializedName("viaje_id") val viajeId: String,
    @SerializedName("reserva_id") val reservaId: String? = null,
    @SerializedName("client_event_id") val clientEventId: String,
    @SerializedName("descripcion") val descripcion: String,
    @SerializedName("lat") val lat: Double? = null,
    @SerializedName("lng") val lng: Double? = null
)

data class IncidentRemoteDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("estado") val estado: String = ""
)

data class ReportRemoteDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("viaje_id") val viajeId: String = "",
    @SerializedName("reserva_id") val reservaId: String = "",
    @SerializedName("descripcion") val descripcion: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("notificado_at") val notificadoAt: String? = null,
    @SerializedName("created_at") val createdAt: String = ""
)

data class PresentDefenseRequestDto(
    @SerializedName("mensaje") val mensaje: String,
    @SerializedName("evidencias") val evidencias: List<String> = emptyList()
)

data class TicketRemoteDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("codigo") val codigo: String = "",
    @SerializedName("categoria") val categoria: String = "",
    @SerializedName("asunto") val asunto: String = "",
    @SerializedName("descripcion") val descripcion: String = "",
    @SerializedName("prioridad") val prioridad: String = "normal",
    @SerializedName("estado") val estado: String = ""
)

data class TicketMessageRemoteDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("ticket_id") val ticketId: String = "",
    @SerializedName("autor_id") val autorId: String = "",
    @SerializedName("mensaje") val mensaje: String = "",
    @SerializedName("created_at") val createdAt: String = ""
)

data class AddTicketMessageRequestDto(
    @SerializedName("mensaje") val mensaje: String,
    @SerializedName("adjuntos") val adjuntos: List<String> = emptyList()
)
