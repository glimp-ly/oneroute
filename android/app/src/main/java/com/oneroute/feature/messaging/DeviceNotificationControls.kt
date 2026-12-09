package com.oneroute.feature.messaging

import android.Manifest
import android.content.Intent
import android.os.Build
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.core.app.NotificationManagerCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.oneroute.BuildConfig
import com.oneroute.OneRouteApplication
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTextField
import com.oneroute.core.notifications.NotificationPayload
import com.oneroute.core.notifications.NotificationType
import com.oneroute.core.notifications.notificationUuid
import com.oneroute.core.theme.SoftContainer
import com.oneroute.core.theme.TextSecondary
import java.util.UUID

@Composable
internal fun DeviceNotificationControls(userId: String?) {
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val app = context.applicationContext as? OneRouteApplication
    val manager = remember(context) { NotificationManagerCompat.from(context) }
    var allowed by remember(manager) { mutableStateOf(manager.areNotificationsEnabled()) }
    var requested by rememberSaveable { mutableStateOf(false) }
    var settingsVisible by rememberSaveable { mutableStateOf(false) }
    val request = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        allowed = granted && manager.areNotificationsEnabled()
        settingsVisible = !allowed
    }
    DisposableEffect(lifecycleOwner, manager) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) allowed = manager.areNotificationsEnabled()
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    var debugOpen by rememberSaveable { mutableStateOf(false) }
    if (!allowed || BuildConfig.DEBUG) {
        AppCard(container = SoftContainer) {
            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                if (!allowed) {
                    Text("Notificaciones del dispositivo", style = MaterialTheme.typography.titleSmall)
                    Text(
                        "Actívalas para ver avisos de mensajes, viajes y seguridad fuera de la app.",
                        style = MaterialTheme.typography.bodySmall,
                        color = TextSecondary
                    )
                    TextButton(onClick = {
                        if (Build.VERSION.SDK_INT >= 33 && !requested) {
                            requested = true
                            request.launch(Manifest.permission.POST_NOTIFICATIONS)
                        } else {
                            val intent = Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                                .putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)
                            runCatching { context.startActivity(intent) }.onFailure { settingsVisible = true }
                        }
                    }) { Text(if (requested || Build.VERSION.SDK_INT < 33) "Abrir ajustes" else "Activar notificaciones") }
                    if (settingsVisible) {
                        Text("Puedes seguir consultando tus avisos aquí.", style = MaterialTheme.typography.bodySmall)
                    }
                }
                if (BuildConfig.DEBUG && app != null) {
                    TextButton(onClick = { debugOpen = true }) { Text("Probar notificaciones") }
                }
            }
        }
    }

    if (BuildConfig.DEBUG && app != null && debugOpen) {
        var destinationId by rememberSaveable { mutableStateOf("") }
        var feedback by rememberSaveable { mutableStateOf<String?>(null) }
        AlertDialog(
            onDismissRequest = { debugOpen = false },
            title = { Text("Probar notificaciones") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    AppTextField(destinationId, { destinationId = it }, label = "UUID de un registro real (opcional)")
                    feedback?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
                    LazyColumn(Modifier.heightIn(max = 320.dp)) {
                        items(NotificationType.entries, key = { it.wireValue }) { type ->
                            TextButton(onClick = {
                                val target = when {
                                    destinationId.isNotBlank() -> notificationUuid(destinationId.trim())
                                    type == NotificationType.PROFILE_UPDATED -> notificationUuid(userId)
                                    else -> UUID.randomUUID().toString()
                                }
                                feedback = when {
                                    target == null -> "Ingresa un UUID válido o inicia sesión para probar el perfil."
                                    app.notificationDispatcher.dispatch(NotificationPayload(
                                        type = type,
                                        targetId = target,
                                        title = "Prueba · ${type.title}",
                                        recipientUserId = notificationUuid(userId)
                                    )) -> "Notificación de prueba enviada al sistema."
                                    else -> "Activa las notificaciones del dispositivo para probar el canal."
                                }
                            }) { Text(type.title) }
                        }
                    }
                }
            },
            confirmButton = { TextButton(onClick = { debugOpen = false }) { Text("Cerrar") } }
        )
    }
}
