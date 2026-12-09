package com.oneroute.core.notifications

import android.content.Context
import com.google.firebase.FirebaseApp
import com.google.firebase.messaging.FirebaseMessaging
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import java.util.UUID

internal class PushRegistration(context: Context) {
    private val appContext = context.applicationContext
    private val preferences = context.getSharedPreferences("oneroute_push_registration", Context.MODE_PRIVATE)
    private val currentToken = MutableStateFlow<String?>(null)
    val token = currentToken.asStateFlow()

    val deviceId: String = preferences.getString("installation", null) ?: UUID.randomUUID().toString().also {
        preferences.edit().putString("installation", it).apply()
    }

    var owner: String?
        get() = preferences.getString("owner", null)
        set(value) {
            preferences.edit().putString("owner", value).apply()
        }

    fun updateToken(token: String) {
        if (token.isNotBlank()) currentToken.value = token
    }

    @Suppress("DEPRECATION")
    fun requestToken() {
        if (FirebaseApp.getApps(appContext).isEmpty()) return
        FirebaseMessaging.getInstance().token.addOnSuccessListener(::updateToken)
    }
}
