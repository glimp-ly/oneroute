package com.oneroute

import android.content.Intent
import android.graphics.Color
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.compose.runtime.LaunchedEffect
import com.oneroute.core.navigation.AppNavHost
import com.oneroute.core.notifications.NotificationDestination
import com.oneroute.core.notifications.NotificationIntents
import com.oneroute.core.theme.OneRouteTheme

class MainActivity : ComponentActivity() {
    private val viewModel: AppViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (savedInstanceState == null) {
            NotificationIntents.read(intent)?.let(viewModel::enqueueNotification)
        } else if (viewModel.pendingNotification == null) {
            NotificationDestination.parse(
                savedInstanceState.getString("notification_type"),
                savedInstanceState.getString("notification_target"),
                savedInstanceState.getString("notification_recipient")
            )?.let(viewModel::enqueueNotification)
        }
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.light(Color.TRANSPARENT, Color.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.light(Color.TRANSPARENT, Color.TRANSPARENT)
        )
        setContent {
            OneRouteTheme {
                LaunchedEffect(
                    viewModel.pendingNotification,
                    viewModel.navigator.current,
                    viewModel.state.remoteUserId,
                    viewModel.state.isAuthenticated
                ) { viewModel.openPendingNotification() }
                AppNavHost(
                    state = viewModel.state,
                    nav = viewModel.navigator,
                    authController = viewModel.authController,
                    bookingsController = viewModel.bookingsController,
                    routesController = viewModel.routesController,
                    messagingController = viewModel.messagingController,
                    trackingController = viewModel.trackingController,
                    paymentsController = viewModel.paymentsController
                )
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        NotificationIntents.read(intent)?.let(viewModel::enqueueNotification)
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        viewModel.pendingNotification?.let { destination ->
            outState.putString("notification_type", destination.type.wireValue)
            outState.putString("notification_target", destination.targetId)
            outState.putString("notification_recipient", destination.recipientUserId)
        }
    }
}
