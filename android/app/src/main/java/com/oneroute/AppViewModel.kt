package com.oneroute

import android.app.Application
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import com.oneroute.core.network.ApiResult
import com.oneroute.core.navigation.isAuthRoute
import com.oneroute.core.notifications.NotificationDestination
import com.oneroute.core.notifications.NotificationType
import com.oneroute.core.notifications.route
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.Route
import com.oneroute.core.network.NetworkModule
import com.oneroute.core.network.SharedPreferencesTokenStore
import com.oneroute.data.remote.auth.AuthApi
import com.oneroute.data.remote.auth.AuthRepository
import com.oneroute.data.remote.auth.AuthSessionController
import com.oneroute.data.remote.routes.RoutesApi
import com.oneroute.data.remote.routes.RoutesController
import com.oneroute.data.remote.routes.RoutesRepository
import com.oneroute.data.remote.bookings.BookingsApi
import com.oneroute.data.remote.bookings.BookingsController
import com.oneroute.data.remote.bookings.BookingsRepository
import com.oneroute.data.remote.messaging.MessagingApi
import com.oneroute.data.remote.messaging.MessagingController
import com.oneroute.data.remote.messaging.MessagingRepository
import com.oneroute.data.remote.payments.PaymentsApi
import com.oneroute.data.remote.payments.PaymentsController
import com.oneroute.data.remote.payments.PaymentsRepository
import com.oneroute.data.remote.tracking.RealtimeTrackingSocket
import com.oneroute.data.remote.tracking.TrackingApi
import com.oneroute.data.remote.tracking.TrackingController
import com.oneroute.data.remote.tracking.TrackingRepository
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.launch

class AppViewModel(application: Application) : AndroidViewModel(application) {
    val state = AppState()
    val navigator = AppNavigator()
    private val notificationDispatcher = (application as? OneRouteApplication)?.notificationDispatcher

    var pendingNotification by mutableStateOf<NotificationDestination?>(null)
        private set

    fun enqueueNotification(destination: NotificationDestination) {
        pendingNotification = destination
    }

    fun openPendingNotification() {
        val destination = pendingNotification ?: return
        val userId = state.remoteUserId ?: return
        if (!state.isAuthenticated || navigator.current.isAuthRoute()) return
        pendingNotification = null
        if (destination.recipientUserId != null && !destination.recipientUserId.equals(userId, ignoreCase = true)) return
        if (destination.type == NotificationType.PROFILE_UPDATED && !destination.targetId.equals(userId, ignoreCase = true)) return
        if (destination.type == NotificationType.ROUTE_JOINED && state.canUseDriverMode) {
            state.toggleDriverMode(enabled = true)
        }
        val target = destination.route()
        if (navigator.current != target) navigator.navigate(target)
    }

    private val pushRegistration = (application as? OneRouteApplication)?.pushRegistration
    private val tokenStore = (application as? OneRouteApplication)?.sessionTokens
        ?: SharedPreferencesTokenStore(application)

    val networkModule: NetworkModule = NetworkModule(
        tokenStore = tokenStore,
        onSessionExpired = {
            viewModelScope.launch(Dispatchers.Main.immediate) {
                paymentsController.resetSession()
                trackingController.resetSession()
                messagingController.resetSession()
                authController.handleSessionExpired {
                    if (navigator.current != Route.Login) {
                        navigator.resetTo(Route.Login)
                    }
                }
            }
        }
    )

    private val authApi = networkModule.createService<AuthApi>()

    val authRepository = AuthRepository(
        api = authApi,
        tokenStore = tokenStore,
        gson = networkModule.gson
    )

    val authController = AuthSessionController(
        state = state,
        repository = authRepository,
        webSocketClient = networkModule.webSocketClient,
        scope = viewModelScope,
        notifications = notificationDispatcher
    )

    // Modulo 2 (routes_trips)
    val routesController = RoutesController(
        state = state,
        repository = RoutesRepository(
            api = networkModule.createService<RoutesApi>(),
            gson = networkModule.gson
        ),
        scope = viewModelScope,
        socket = networkModule.webSocketClient
    )

    // Modulo 3 (search_bookings)
    val bookingsRepository = BookingsRepository(
        api = networkModule.createService<BookingsApi>(),
        gson = networkModule.gson
    )

    val bookingsController = BookingsController(
        state = state,
        repository = bookingsRepository,
        webSocketClient = networkModule.webSocketClient,
        scope = viewModelScope
    )

    val messagingRepository = MessagingRepository(
        api = networkModule.createService<MessagingApi>(),
        gson = networkModule.gson
    )

    val messagingController = MessagingController(
        state = state,
        repository = messagingRepository,
        scope = viewModelScope,
        notifications = notificationDispatcher,
        webSocketClient = networkModule.webSocketClient,
        isChatVisible = { navigator.current == Route.RideChat(it) }
    )

    // Modulo 4 (active_trip_gps)
    val trackingRepository = TrackingRepository(
        api = networkModule.createService<TrackingApi>(),
        gson = networkModule.gson
    )

    val trackingController = TrackingController(
        state = state,
        repository = trackingRepository,
        webSocketClient = RealtimeTrackingSocket(networkModule.webSocketClient),
        scope = viewModelScope,
        gson = networkModule.gson
    )

    // Modulo 5 (payments_wallets)
    val paymentsRepository = PaymentsRepository(
        api = networkModule.createService<PaymentsApi>(),
        gson = networkModule.gson
    )

    val paymentsController = PaymentsController(
        state = state,
        repository = paymentsRepository,
        scope = viewModelScope
    )

    init {
        pushRegistration?.let { push ->
            viewModelScope.launch {
                snapshotFlow { state.remoteUserId.takeIf { state.isAuthenticated } }
                    .combine(push.token) { user, token -> user to token }
                    .collectLatest { (user, token) ->
                        if (user == null) {
                            if (!tokenStore.hasSession()) push.owner = null
                            return@collectLatest
                        }
                        if (!user.equals(push.owner, ignoreCase = true)) push.owner = null
                        if (token == null) {
                            push.requestToken()
                            return@collectLatest
                        }
                        repeat(3) { attempt ->
                            when (val result = authRepository.registerPushDevice(push.deviceId, token)) {
                                is ApiResult.Success -> {
                                    if (state.remoteUserId == user && tokenStore.hasSession()) push.owner = user
                                    return@collectLatest
                                }
                                is ApiResult.Failure -> {
                                    if (result.error.httpStatus in 400..499) return@collectLatest
                                    if (attempt < 2) delay(1_000L shl attempt)
                                }
                            }
                        }
                    }
            }
        }
    }

    override fun onCleared() {
        messagingController.resetSession()
        networkModule.webSocketClient.disconnect()
        super.onCleared()
    }
}
