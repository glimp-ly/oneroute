package com.oneroute.core.notifications

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import com.oneroute.OneRouteApplication
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.withTimeoutOrNull
import java.util.concurrent.ConcurrentHashMap

internal object EmergencyAlertWindow {
    const val TIMEOUT_MS = 5_000L

    private val awaiting = ConcurrentHashMap<String, CompletableDeferred<Unit>>()

    fun register(eventId: String) {
        awaiting[eventId] = CompletableDeferred()
    }

    suspend fun waitForCancellation(eventId: String): Boolean {
        val stop = awaiting[eventId] ?: return false
        return withTimeoutOrNull(TIMEOUT_MS) { stop.await(); true } ?: false
    }

    fun cancel(eventId: String) {
        awaiting[eventId]?.complete(Unit)
    }

    fun close(eventId: String) {
        awaiting.remove(eventId)
    }
}

class EmergencyNotificationReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != NotificationIntents.CANCEL_EMERGENCY) return
        val eventId = notificationUuid(intent.getStringExtra(NotificationIntents.EVENT_ID)) ?: return
        EmergencyAlertWindow.cancel(eventId)
        (context.applicationContext as? OneRouteApplication)
            ?.notificationDispatcher?.dismiss(NotificationType.EMERGENCY_PENDING, eventId)
    }
}
