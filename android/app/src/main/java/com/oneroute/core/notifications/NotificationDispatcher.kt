package com.oneroute.core.notifications

interface NotificationDispatcher {
    /** Returns false if the payload is invalid or the device cannot show notifications. */
    fun dispatch(payload: NotificationPayload): Boolean
    fun dismiss(type: NotificationType, eventId: String)
}
