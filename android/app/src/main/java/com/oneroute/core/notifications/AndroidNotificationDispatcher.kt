package com.oneroute.core.notifications

import android.Manifest
import android.annotation.SuppressLint
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import com.oneroute.R

class AndroidNotificationDispatcher(context: Context) : NotificationDispatcher {
    private val context = context.applicationContext
    private val manager = NotificationManagerCompat.from(this.context)

    fun createChannels() {
        val channels = NotificationChannelId.entries.map { channel ->
            val importance = when {
                channel.headsUp -> NotificationManager.IMPORTANCE_HIGH
                channel == NotificationChannelId.DNI -> NotificationManager.IMPORTANCE_LOW
                else -> NotificationManager.IMPORTANCE_DEFAULT
            }
            NotificationChannel(channel.id, channel.label, importance)
        }
        manager.createNotificationChannels(channels)
    }

    @SuppressLint("MissingPermission")
    override fun dispatch(payload: NotificationPayload): Boolean {
        val destination = payload.destination() ?: return false
        val eventId = payload.eventId.takeIf { it.isNotBlank() && it.length <= 128 } ?: return false
        if (!manager.areNotificationsEnabled()) return false
        if (Build.VERSION.SDK_INT >= 33 && ContextCompat.checkSelfPermission(
                context, Manifest.permission.POST_NOTIFICATIONS
            ) != PackageManager.PERMISSION_GRANTED
        ) return false
        if (manager.getNotificationChannel(payload.type.channel.id)?.importance == NotificationManager.IMPORTANCE_NONE) {
            return false
        }
        val tag = tag(payload.type, eventId)
        val id = tag.hashCode()
        val tap = PendingIntent.getActivity(
            context, id, NotificationIntents.open(context, destination, eventId), PendingIntent.FLAG_IMMUTABLE
        )
        val body = payload.body.ifBlank { payload.type.body }
        val notification = NotificationCompat.Builder(context, payload.type.channel.id)
            // TODO: replace the temporary vector with the final status-bar icon.
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle(payload.title.ifBlank { payload.type.title })
            .setContentText(body)
            .setStyle(NotificationCompat.BigTextStyle().bigText(body))
            .setContentIntent(tap)
            .setOnlyAlertOnce(true)
            .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
            .setAutoCancel(true)

        if (payload.type == NotificationType.EMERGENCY_PENDING) {
            val cancel = PendingIntent.getBroadcast(
                context, id, NotificationIntents.cancelEmergency(context, eventId), PendingIntent.FLAG_IMMUTABLE
            )
            notification
                .setCategory(NotificationCompat.CATEGORY_ALARM)
                .setTimeoutAfter(EmergencyAlertWindow.TIMEOUT_MS)
                .addAction(0, "Cancelar", cancel)
        }
        return try {
            manager.notify(tag, id, notification.build())
            true
        } catch (_: SecurityException) {
            false
        }
    }

    override fun dismiss(type: NotificationType, eventId: String) {
        val tag = tag(type, eventId)
        manager.cancel(tag, tag.hashCode())
    }

    private fun tag(type: NotificationType, eventId: String) = "${type.wireValue}:$eventId"
}
