package com.oneroute.core.notifications

import android.content.Context
import android.content.Intent
import android.net.Uri
import com.oneroute.MainActivity

internal object NotificationIntents {
    private const val OPEN = "com.oneroute.notification.OPEN"
    const val CANCEL_EMERGENCY = "com.oneroute.notification.CANCEL_EMERGENCY"
    const val EVENT_ID = "event_id"
    private const val TARGET_ID = "target_id"
    private const val TYPE = "type"
    private const val RECIPIENT_ID = "recipient_user_id"

    fun open(context: Context, destination: NotificationDestination, eventId: String): Intent =
        Intent(context, MainActivity::class.java).apply {
            action = OPEN
            flags = Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP
            data = uri("open", destination.type.wireValue, destination.targetId, eventId)
            putExtra(EVENT_ID, eventId)
            putExtra(TYPE, destination.type.wireValue)
            putExtra(TARGET_ID, destination.targetId)
            putExtra(RECIPIENT_ID, destination.recipientUserId)
        }

    fun read(intent: Intent): NotificationDestination? {
        if (intent.action != OPEN) return null
        return NotificationDestination.parse(
            intent.getStringExtra(TYPE), intent.getStringExtra(TARGET_ID), intent.getStringExtra(RECIPIENT_ID)
        )
    }

    fun cancelEmergency(context: Context, eventId: String): Intent =
        Intent(context, EmergencyNotificationReceiver::class.java).apply {
            action = CANCEL_EMERGENCY
            data = uri("cancel", eventId)
            putExtra(EVENT_ID, eventId)
        }

    private fun uri(vararg parts: String): Uri = Uri.Builder().scheme("oneroute").authority("notification")
        .apply { parts.forEach { appendPath(it) } }.build()
}
