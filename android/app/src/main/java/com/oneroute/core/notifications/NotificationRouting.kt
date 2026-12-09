package com.oneroute.core.notifications

import com.oneroute.core.navigation.Route

internal fun NotificationDestination.route(): Route = when (type) {
    NotificationType.TICKET_REPLY -> Route.SupportTicketChat(targetId)
    NotificationType.NEW_MESSAGE -> Route.RideChat(targetId)
    NotificationType.EMERGENCY_PENDING -> Route.ActiveTrip(targetId)
    NotificationType.TRIP_REMINDER, NotificationType.FREQUENT_ROUTE_AVAILABLE -> Route.TripDetail(targetId)
    NotificationType.DEFENSE_REVIEWED -> Route.SafetyReports(initialTab = 2, focusedReportId = targetId)
    NotificationType.DRIVER_APPLICATION_REPLY -> Route.DriverApplicationUpdate(targetId)
    NotificationType.REFUND_ISSUED -> Route.RefundMovement(targetId)
    NotificationType.DNI_VERIFIED -> Route.IdentityVerificationUpdate(targetId)
    NotificationType.PROFILE_UPDATED -> Route.ProfileUpdate(targetId)
    NotificationType.ROUTE_JOINED -> Route.MyTrips(focusedTripId = targetId)
}
