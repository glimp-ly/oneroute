package com.oneroute.core.navigation

import androidx.activity.compose.BackHandler
import androidx.compose.material3.DrawerValue
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.ModalNavigationDrawer
import androidx.compose.material3.rememberDrawerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import com.oneroute.core.components.AppMenuDrawerContent
import com.oneroute.core.components.LocalOpenAppMenu
import com.oneroute.core.components.OperationLoadingModal
import com.oneroute.core.components.SkeletonContentHost
import com.oneroute.core.components.SkeletonVariant
import com.oneroute.data.remote.auth.AuthSessionController
import com.oneroute.data.remote.auth.LocalAuthController
import com.oneroute.data.remote.bookings.BookingsController
import com.oneroute.data.remote.bookings.LocalBookingsController
import com.oneroute.data.remote.messaging.LocalMessagingController
import com.oneroute.data.remote.messaging.MessagingController
import com.oneroute.data.remote.payments.LocalPaymentsController
import com.oneroute.data.remote.payments.PaymentsController
import com.oneroute.data.remote.routes.LocalRoutesController
import com.oneroute.data.remote.routes.RoutesController
import com.oneroute.data.remote.tracking.LocalTrackingController
import com.oneroute.data.remote.tracking.TrackingController
import kotlinx.coroutines.launch
import com.oneroute.feature.auth.ProfileDetailsDialog
import com.oneroute.feature.auth.ForgotPasswordScreen
import com.oneroute.feature.auth.LoginScreen
import com.oneroute.feature.auth.OnboardingScreen
import com.oneroute.feature.auth.OtpNewPasswordScreen
import com.oneroute.feature.auth.RegisterScreen
import com.oneroute.feature.auth.SplashScreen
import com.oneroute.feature.auth.VerifyEmailOtpScreen
import com.oneroute.feature.home.HomeScreen
import com.oneroute.feature.home.SearchTripsScreen
import com.oneroute.feature.home.TripDetailScreen
import com.oneroute.feature.messaging.MessagesInboxScreen
import com.oneroute.feature.messaging.NotificationsScreen
import com.oneroute.feature.messaging.RideChatScreen
import com.oneroute.feature.profile.DocumentVerificationScreen
import com.oneroute.feature.profile.ProfileScreen
import com.oneroute.feature.profile.VehicleRegistrationScreen
import com.oneroute.feature.profile.WalletPaymentsScreen
import com.oneroute.feature.publish.CreateTripScreen
import com.oneroute.feature.publish.MapPointPickerScreen
import com.oneroute.feature.publish.PublishConfirmationScreen
import com.oneroute.feature.publish.PublishPreviewScreen
import com.oneroute.feature.publish.RouteRequestsScreen
import com.oneroute.feature.support.FaqArticleDetailScreen
import com.oneroute.feature.support.HelpCenterScreen
import com.oneroute.feature.support.EmergencyContactsScreen
import com.oneroute.feature.support.SafetyReportsScreen
import com.oneroute.feature.support.SupportTicketChatScreen
import com.oneroute.feature.trips.ActiveTripScreen
import com.oneroute.feature.trips.CancelTripScreen
import com.oneroute.feature.trips.LiveNavigationScreen
import com.oneroute.feature.trips.MeetingPointScreen
import com.oneroute.feature.trips.MyTripsScreen
import com.oneroute.feature.trips.RateUserScreen
import com.oneroute.feature.trips.TripHistoryScreen
import com.oneroute.feature.trips.TripSummaryScreen

@Composable
fun AppNavHost(
    state: AppState,
    nav: AppNavigator,
    authController: AuthSessionController? = null,
    bookingsController: BookingsController? = null,
    routesController: RoutesController? = null,
    messagingController: MessagingController? = null,
    trackingController: TrackingController? = null,
    paymentsController: PaymentsController? = null
) {
    val route = nav.current
    val isAuth = route.isAuthRoute()
    val drawerState = rememberDrawerState(DrawerValue.Closed)
    val scope = rememberCoroutineScope()

    LaunchedEffect(isAuth) {
        if (isAuth && drawerState.isOpen) drawerState.close()
    }

    LaunchedEffect(state.isAuthenticated) {
        if (state.isAuthenticated) {
            paymentsController?.syncWalletOverviewOnly()
            bookingsController?.syncMyBookings()
            messagingController?.syncNotifications()
            messagingController?.syncChats()
        } else {
            paymentsController?.resetSession()
            trackingController?.resetSession()
            messagingController?.resetSession()
        }
    }

    BackHandler(enabled = nav.canGoBack) { nav.back() }
    BackHandler(enabled = drawerState.isOpen) { scope.launch { drawerState.close() } }

    val variant = route.skeletonVariant()
    val section = route.dataSection()
    val showSkeleton = section != null && state.shouldShowSkeletonFor(section)
    val screen: @Composable () -> Unit = { RouteContent(route, state, nav) }

    val openAppMenu: (() -> Unit)? = remember(isAuth, scope, drawerState) {
        if (isAuth) null else { { scope.launch { drawerState.open() }; Unit } }
    }

    ModalNavigationDrawer(
        drawerState = drawerState,
        gesturesEnabled = !isAuth,
        drawerContent = {
            if (!isAuth) {
                CompositionLocalProvider(LocalAuthController provides authController) {
                    AppMenuDrawerContent(
                        state = state,
                        nav = nav,
                        onClose = { scope.launch { drawerState.close() } }
                    )
                }
            }
        }
    ) {
        CompositionLocalProvider(
            LocalOpenAppMenu provides openAppMenu,
            LocalAuthController provides authController,
            LocalBookingsController provides bookingsController,
            LocalRoutesController provides routesController,
            LocalMessagingController provides messagingController,
            LocalTrackingController provides trackingController,
            LocalPaymentsController provides paymentsController
        ) {
            if (variant == null || section == null) {
                screen()
            } else {
                SkeletonContentHost(
                    variant = variant,
                    isLoading = showSkeleton,
                    content = screen
                )
            }
            if (!isAuth && state.isAuthenticated && authController != null &&
                (authController.profileSetupRequired || authController.profileEditorOpen)
            ) {
                ProfileDetailsDialog(
                    controller = authController,
                    onLogout = { authController.logout { nav.resetTo(Route.Login) } }
                )
            }
            if (state.isAuthenticated && messagingController?.pendingSosId != null) {
                AlertDialog(
                    onDismissRequest = {},
                    title = { Text("Alerta SOS pendiente") },
                    text = { Text("La alerta se enviará en cinco segundos. Puedes cancelar antes del envío.") },
                    confirmButton = {
                        TextButton(onClick = { messagingController.cancelPendingSos() }) { Text("Cancelar") }
                    }
                )
            }
            state.activeBlockingOperation?.let { op ->
                OperationLoadingModal(operation = op)
            }
        }
    }
}

internal fun Route.isAuthRoute(): Boolean = when (this) {
    Route.Splash, Route.Onboarding, Route.Login, Route.Register, is Route.VerifyEmailOtp, Route.ForgotPassword, is Route.OtpNewPassword -> true
    else -> false
}

@Composable
private fun RouteContent(route: Route, state: AppState, nav: AppNavigator) {
    when (route) {
        Route.Splash -> SplashScreen(nav)
        Route.Onboarding -> OnboardingScreen(state, nav)
        Route.Login -> LoginScreen(state, nav)
        Route.Register -> RegisterScreen(state, nav)
        is Route.VerifyEmailOtp -> VerifyEmailOtpScreen(route.email, state, nav)
        Route.ForgotPassword -> ForgotPasswordScreen(nav)
        is Route.OtpNewPassword -> OtpNewPasswordScreen(route.contact, nav)

        Route.Home -> HomeScreen(state, nav)
        Route.Search -> SearchTripsScreen(state, nav)
        is Route.MyTrips -> MyTripsScreen(route.initialRole, state, nav, focusedTripId = route.focusedTripId)
        Route.Profile -> ProfileScreen(state, nav)
        is Route.ProfileUpdate -> ProfileScreen(state, nav)

        is Route.TripDetail -> TripDetailScreen(route.tripId, state, nav)

        Route.CreateTrip -> {
            if (state.canUseDriverMode) CreateTripScreen(state, nav) else VehicleRegistrationScreen(state, nav)
        }
        Route.MapPointPicker -> {
            if (state.canUseDriverMode) MapPointPickerScreen(state, nav) else VehicleRegistrationScreen(state, nav)
        }
        Route.PublishPreview -> {
            if (state.canUseDriverMode) PublishPreviewScreen(state, nav) else VehicleRegistrationScreen(state, nav)
        }
        is Route.PublishConfirmation -> {
            if (state.canUseDriverMode) PublishConfirmationScreen(route.tripCode, state, nav) else VehicleRegistrationScreen(state, nav)
        }
        Route.RouteRequests -> RouteRequestsScreen(state, nav)

        is Route.MeetingPoint -> MeetingPointScreen(route.tripId, state, nav)
        is Route.ActiveTrip -> ActiveTripScreen(route.tripId, state, nav)
        is Route.LiveNavigation -> LiveNavigationScreen(route.tripId, state, nav)
        is Route.TripSummary -> TripSummaryScreen(route.tripId, state, nav)
        is Route.RateUser -> RateUserScreen(route, state, nav)
        is Route.CancelTrip -> CancelTripScreen(route.tripId, state, nav)
        Route.TripHistory -> TripHistoryScreen(state, nav)

        Route.MessagesInbox -> MessagesInboxScreen(state, nav)
        is Route.RideChat -> RideChatScreen(route.conversationId, state, nav)
        Route.Notifications -> NotificationsScreen(state, nav)

        Route.WalletPayments -> WalletPaymentsScreen(state, nav)
        is Route.RefundMovement -> WalletPaymentsScreen(state, nav, focusedMovementId = route.movementId)
        Route.VehicleRegistration -> VehicleRegistrationScreen(state, nav)
        is Route.DriverApplicationUpdate -> VehicleRegistrationScreen(state, nav, focusedApplicationId = route.applicationId)
        Route.DocumentVerification -> DocumentVerificationScreen(state, nav)
        is Route.IdentityVerificationUpdate -> DocumentVerificationScreen(state, nav, focusedVerificationId = route.verificationId)
        Route.EmergencyContacts -> EmergencyContactsScreen(state, nav)

        Route.HelpCenter -> HelpCenterScreen(state, nav)
        is Route.FaqArticleDetail -> FaqArticleDetailScreen(route.articleId, state, nav)
        is Route.SupportTicketChat -> SupportTicketChatScreen(route.ticketId, state, nav)
        is Route.SafetyReports -> SafetyReportsScreen(route.tripId, route.initialTab, state, nav, focusedReportId = route.focusedReportId)
    }
}

private fun Route.dataSection(): DataSection? = when (this) {
    Route.Home -> DataSection.HOME_TRIPS
    Route.Search -> DataSection.SEARCH_TRIPS
    is Route.TripDetail -> DataSection.TRIP_DETAIL
    is Route.MyTrips, Route.TripHistory -> DataSection.MY_TRIPS
    Route.Profile, is Route.ProfileUpdate -> DataSection.PROFILE
    Route.WalletPayments, is Route.RefundMovement -> DataSection.WALLET
    Route.MessagesInbox -> DataSection.CONVERSATIONS
    is Route.RideChat -> DataSection.CHAT_MESSAGES
    Route.Notifications -> DataSection.NOTIFICATIONS
    Route.HelpCenter -> DataSection.SUPPORT_TICKETS
    is Route.SupportTicketChat -> DataSection.TICKET_MESSAGES
    is Route.SafetyReports -> DataSection.SAFETY_REPORTS
    Route.DocumentVerification, is Route.IdentityVerificationUpdate -> DataSection.DOCUMENTS
    Route.VehicleRegistration, is Route.DriverApplicationUpdate -> DataSection.VEHICLE_STATUS
    Route.EmergencyContacts -> DataSection.EMERGENCY_CONTACTS
    else -> null
}

private fun Route.skeletonVariant(): SkeletonVariant? = when (this) {
    Route.Splash, Route.Onboarding -> null
    Route.Login, Route.Register, is Route.VerifyEmailOtp, Route.ForgotPassword, is Route.OtpNewPassword,
    Route.CreateTrip, is Route.RateUser, is Route.CancelTrip,
    Route.VehicleRegistration, is Route.DriverApplicationUpdate, is Route.FaqArticleDetail -> SkeletonVariant.FORM
    Route.Home -> SkeletonVariant.HOME
    Route.Search -> SkeletonVariant.SEARCH
    is Route.MyTrips -> SkeletonVariant.TRIPS
    Route.Profile, is Route.ProfileUpdate -> SkeletonVariant.PROFILE
    is Route.TripDetail, Route.MapPointPicker, Route.PublishPreview, is Route.PublishConfirmation,
    is Route.MeetingPoint, is Route.ActiveTrip, is Route.LiveNavigation, is Route.TripSummary,
    Route.WalletPayments, is Route.RefundMovement -> SkeletonVariant.DETAIL
    Route.TripHistory, Route.MessagesInbox, Route.Notifications, Route.RouteRequests,
    Route.DocumentVerification, is Route.IdentityVerificationUpdate, Route.EmergencyContacts, Route.HelpCenter,
    is Route.SafetyReports -> SkeletonVariant.LIST
    is Route.RideChat, is Route.SupportTicketChat -> SkeletonVariant.CHAT
}
