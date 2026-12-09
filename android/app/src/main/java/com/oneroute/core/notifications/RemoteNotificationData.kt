package com.oneroute.core.notifications

/**
 * Converts a backend data message into the same payload used by device events.
 * The sender must use the resource UUID as target_id and a stable event_id for retries.
 */
object RemoteNotificationData {
    fun decode(data: Map<String, String>): NotificationPayload? {
        val destination = NotificationDestination.parse(data["type"], data["target_id"], data["recipient_user_id"])
            ?: return null
        val kind = destination.type
        if (kind.source != NotificationSource.BACKEND) return null
        val eventId = data["event_id"]?.trim()?.takeIf { it.isNotEmpty() && it.length <= 128 } ?: return null
        return NotificationPayload(
            type = kind,
            targetId = destination.targetId,
            eventId = eventId,
            title = data["title"]?.trim()?.takeIf { it.isNotEmpty() } ?: kind.title,
            body = data["body"]?.trim()?.takeIf { it.isNotEmpty() } ?: kind.body,
            recipientUserId = destination.recipientUserId
        )
    }
}
