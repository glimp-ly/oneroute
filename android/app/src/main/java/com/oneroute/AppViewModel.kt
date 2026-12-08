package com.oneroute

import android.app.Application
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
import kotlinx.coroutines.launch

class AppViewModel(application: Application) : AndroidViewModel(application) {
    val state = AppState()
    val navigator = AppNavigator()

    private val tokenStore = SharedPreferencesTokenStore(application)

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
        scope = viewModelScope
    )

    // Modulo 2 (routes_trips)
    val routesController = RoutesController(
        state = state,
        repository = RoutesRepository(
            api = networkModule.createService<RoutesApi>(),
            gson = networkModule.gson
        ),
        scope = viewModelScope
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
        scope = viewModelScope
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

    override fun onCleared() {
        networkModule.webSocketClient.disconnect()
        super.onCleared()
    }
}
