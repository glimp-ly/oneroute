package com.oneroute.core.notifications

import java.util.UUID

enum class NotificationPriority { LOW, MEDIUM, HIGH }
enum class NotificationSource { DEVICE, BACKEND }

enum class NotificationChannelId(val id: String, val label: String, val headsUp: Boolean) {
    UPDATES("important_updates_v1", "Actualizaciones importantes", true),
    CHAT("chat_messages_v1", "Mensajes de viaje", true),
    SOS("emergency_alerts_v1", "Alertas de emergencia", true),
    TRIPS("trip_alerts_v1", "Alertas de viaje", true),
    ROUTE_JOINS("route_joins_v1", "Pasajeros que se unen a tu ruta", true),
    DNI("identity_status_v1", "Verificación de identidad", false),
    PROFILE("profile_confirmation_v1", "Confirmaciones de perfil", false)
}

enum class NotificationType(
    val wireValue: String,
    val channel: NotificationChannelId,
    val priority: NotificationPriority,
    val title: String,
    val body: String,
    val source: NotificationSource = NotificationSource.BACKEND
) {
    TICKET_REPLY("ticket_reply", NotificationChannelId.UPDATES, NotificationPriority.HIGH,
        "Soporte respondió a tu ticket", "Abre la conversación para leer la respuesta y continuar con tu consulta."),
    DRIVER_APPLICATION_REPLY("driver_application_reply", NotificationChannelId.UPDATES, NotificationPriority.HIGH,
        "Hay una respuesta a tu postulación", "Consulta el estado de tu postulación para conducir y revisa si hay algún paso pendiente."),
    REFUND_ISSUED("refund_issued", NotificationChannelId.UPDATES, NotificationPriority.HIGH,
        "Tu reembolso fue procesado", "Revisa el detalle del reembolso en los movimientos de tu billetera."),
    DNI_VERIFIED("dni_verified", NotificationChannelId.DNI, NotificationPriority.LOW,
        "Tu DNI fue verificado", "Puedes consultar el estado de tu identidad en tu perfil."),
    EMERGENCY_PENDING("emergency_pending", NotificationChannelId.SOS, NotificationPriority.HIGH,
        "Avisaremos a tus contactos de emergencia", "Tu alerta se enviará en unos segundos. Puedes cancelar antes de que salga.", NotificationSource.DEVICE),
    NEW_MESSAGE("new_message", NotificationChannelId.CHAT, NotificationPriority.MEDIUM,
        "Tienes un mensaje de viaje", "Abre el chat para leer el mensaje y responder.", NotificationSource.DEVICE),
    PROFILE_UPDATED("profile_updated", NotificationChannelId.PROFILE, NotificationPriority.HIGH,
        "Gracias por actualizar tus datos", "Guardamos los cambios de tu perfil. Puedes revisarlos cuando quieras.", NotificationSource.DEVICE),
    DEFENSE_REVIEWED("defense_reviewed", NotificationChannelId.UPDATES, NotificationPriority.HIGH,
        "Tu descargo fue revisado", "Abre tu caso para consultar su estado."),
    TRIP_REMINDER("trip_reminder", NotificationChannelId.TRIPS, NotificationPriority.HIGH,
        "Se acerca la salida de tu viaje", "Revisa la hora, el punto de encuentro y los detalles del recorrido."),
    ROUTE_JOINED("route_joined", NotificationChannelId.ROUTE_JOINS, NotificationPriority.LOW,
        "Hay nuevos pasajeros en tu ruta", "Consulta las solicitudes y los asientos disponibles en Mis viajes."),
    FREQUENT_ROUTE_AVAILABLE("frequent_route_available", NotificationChannelId.TRIPS, NotificationPriority.HIGH,
        "Hay un viaje en una de tus rutas frecuentes", "Mira el recorrido, la hora de salida y los asientos disponibles.");

    companion object {
        fun fromWireValue(value: String?): NotificationType? = entries.firstOrNull { it.wireValue == value }
    }
}

/** Shared by device events and future remote transports. targetId identifies the resource, not the message. */
data class NotificationPayload(
    val type: NotificationType,
    val targetId: String,
    val eventId: String = UUID.randomUUID().toString(),
    val title: String = type.title,
    val body: String = type.body,
    val recipientUserId: String? = null,
    val extras: Map<String, String> = emptyMap()
) {
    fun destination(): NotificationDestination? =
        NotificationDestination.parse(type.wireValue, targetId, recipientUserId)
}

data class NotificationDestination(
    val type: NotificationType,
    val targetId: String,
    val recipientUserId: String?
) {
    companion object {
        fun parse(type: String?, target: String?, recipient: String?): NotificationDestination? {
            val notificationType = NotificationType.fromWireValue(type) ?: return null
            val targetId = notificationUuid(target) ?: return null
            val userId = if (recipient == null) null else notificationUuid(recipient) ?: return null
            return NotificationDestination(notificationType, targetId, userId)
        }
    }
}

internal fun notificationUuid(value: String?): String? {
    if (value == null || value.length != 36) return null
    val uuid = runCatching { UUID.fromString(value) }.getOrNull() ?: return null
    val normalized = uuid.toString()
    return normalized.takeIf {
        it.equals(value, ignoreCase = true) && (uuid.leastSignificantBits != 0L || uuid.mostSignificantBits != 0L)
    }
}
