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
import com.oneroute.data.remote.bookings.BookingsApi
import com.oneroute.data.remote.bookings.BookingsController
import com.oneroute.data.remote.bookings.BookingsRepository

class AppViewModel(application: Application) : AndroidViewModel(application) {
    val state = AppState()
    val navigator = AppNavigator()

    private val tokenStore = SharedPreferencesTokenStore(application)

    val networkModule: NetworkModule = NetworkModule(
        tokenStore = tokenStore,
        onSessionExpired = {
            authController.handleSessionExpired {
                if (navigator.current != Route.Login) {
                    navigator.resetTo(Route.Login)
                }
            }
        }
    )

    val authRepository = AuthRepository(
        api = networkModule.createService<AuthApi>(),
        tokenStore = tokenStore,
        gson = networkModule.gson
    )

    val authController = AuthSessionController(
        state = state,
        repository = authRepository,
        webSocketClient = networkModule.webSocketClient,
        scope = viewModelScope
    )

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

    override fun onCleared() {
        networkModule.webSocketClient.disconnect()
        super.onCleared()
    }
}
