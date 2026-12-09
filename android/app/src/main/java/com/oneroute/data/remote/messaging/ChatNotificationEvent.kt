package com.oneroute.data.remote.messaging

import com.oneroute.core.network.WsEventEnvelope
import com.oneroute.core.notifications.NotificationPayload
import com.oneroute.core.notifications.NotificationType
import com.oneroute.core.notifications.notificationUuid

internal fun WsEventEnvelope.toChatNotification(userId: String?, chatRooms: Set<String>): NotificationPayload? {
    val recipient = notificationUuid(userId) ?: return null
    if (type != "chat.message_new") return null
    val subscribedRoom = room?.takeIf { it in chatRooms && it.startsWith("reservation:") } ?: return null
    val reservationId = notificationUuid(subscribedRoom.removePrefix("reservation:")) ?: return null
    val data = payload?.takeIf { it.isJsonObject }?.asJsonObject ?: return null
    val sender = notificationUuid(data.get("remitente_id")?.takeIf { it.isJsonPrimitive }?.asString) ?: return null
    if (recipient == sender) return null
    val message = notificationUuid(data.get("id")?.takeIf { it.isJsonPrimitive }?.asString) ?: return null
    return NotificationPayload(NotificationType.NEW_MESSAGE, reservationId, message, recipientUserId = recipient)
}
