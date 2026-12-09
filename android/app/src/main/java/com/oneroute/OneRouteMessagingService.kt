package com.oneroute

import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import com.oneroute.core.notifications.RemoteNotificationData

class OneRouteMessagingService : FirebaseMessagingService() {
    override fun onMessageReceived(message: RemoteMessage) {
        val app = application as OneRouteApplication
        val payload = RemoteNotificationData.decode(message.data) ?: return
        val owner = app.pushRegistration.owner ?: return
        if (!app.sessionTokens.hasSession() || !owner.equals(payload.recipientUserId, ignoreCase = true)) return
        app.notificationDispatcher.dispatch(payload)
    }

    @Suppress("DEPRECATION", "OVERRIDE_DEPRECATION")
    override fun onNewToken(token: String) {
        (application as OneRouteApplication).pushRegistration.updateToken(token)
    }
}
