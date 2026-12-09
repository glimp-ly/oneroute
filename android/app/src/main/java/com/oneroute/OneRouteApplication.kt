package com.oneroute

import android.app.Application
import com.oneroute.core.notifications.AndroidNotificationDispatcher
import com.oneroute.core.notifications.NotificationDispatcher
import com.oneroute.core.notifications.PushRegistration
import com.oneroute.core.network.SharedPreferencesTokenStore

class OneRouteApplication : Application() {
    internal val sessionTokens by lazy { SharedPreferencesTokenStore(this) }
    internal val pushRegistration by lazy { PushRegistration(this) }
    private val androidNotifications by lazy { AndroidNotificationDispatcher(this) }
    val notificationDispatcher: NotificationDispatcher
        get() = androidNotifications

    override fun onCreate() {
        super.onCreate()
        androidNotifications.createChannels()
    }
}
