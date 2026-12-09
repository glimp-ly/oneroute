package com.oneroute.data.remote.messaging

import com.oneroute.data.model.HistoryStatus
import com.oneroute.data.model.HistoryTrip
import com.oneroute.data.model.ScheduledTrip
import com.oneroute.data.model.TripRole
import java.util.UUID

internal data class ReportReservation(
    val tripId: String,
    val reservationId: String,
    val reportedUserId: String,
    val reportedName: String,
    val label: String
) {
    val isValid: Boolean
        get() = isReportUuid(tripId) && isReportUuid(reservationId) && isReportUuid(reportedUserId) &&
            !tripId.equals(reservationId, ignoreCase = true) && !tripId.equals(reportedUserId, ignoreCase = true)
}

internal fun isReportUuid(value: String): Boolean = runCatching {
    val uuid = UUID.fromString(value)
    uuid != UUID(0L, 0L) && uuid.toString().equals(value, ignoreCase = true)
}.getOrDefault(false)

internal fun reportReservations(
    scheduledTrips: List<ScheduledTrip>,
    historyTrips: List<HistoryTrip>,
    tripReference: String?
): List<ReportReservation> {
    val scheduled = scheduledTrips.filter { it.role == TripRole.PASSENGER }.mapNotNull { trip ->
        val driver = trip.driver ?: return@mapNotNull null
        ReportReservation(trip.id, trip.reservationId, driver.id, driver.name,
            "${trip.origin} → ${trip.destination} · ${trip.dateTag}")
    }
    val history = historyTrips.filter { it.status != HistoryStatus.AS_DRIVER }.map { trip ->
        ReportReservation(trip.viajeId, trip.reservationId, trip.conductorId, trip.counterpart,
            "${trip.origin} → ${trip.destination} · ${trip.dateLabel}")
    }
    return (scheduled + history).filter { target ->
        target.isValid && (tripReference == null || tripReference == target.tripId ||
            tripReference == target.reservationId)
    }.distinctBy { it.reservationId }
}
