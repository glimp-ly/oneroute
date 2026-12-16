package com.oneroute.data.model

import com.oneroute.core.maps.MapLatLng

data class Driver(
    val id: String,
    val name: String,
    val rating: Double,
    val totalTrips: Int,
    val vehicle: String,
    val color: String,
    val plate: String,
    val badge: String? = null,
    val verified: Boolean = true
) {
    val initials: String
        get() = name.split(' ').filter { it.isNotBlank() }.take(2).joinToString("") { it.first().uppercase() }
}

data class AvailableTrip(
    val id: String,
    val driver: Driver,
    val dateTag: String,
    val departure: String,
    val arrival: String,
    val origin: String,
    val originDetail: String,
    val destination: String,
    val destinationDetail: String,
    val durationMin: Int,
    val price: Int,
    val seatsLeft: Int,
    val via: String,
    val perks: List<String>,
    val autoAccept: Boolean = false,
    val gpsReliable: Boolean = true,
    val distanceKm: Double = 14.2,
    val road: List<MapLatLng> = emptyList(),
    val maxDetourKm: Double? = null,
    val pickupDetourKm: Double? = null,
    val dropoffDetourKm: Double? = null
)

enum class TripRole { PASSENGER, DRIVER }

data class ScheduledTrip(
    val id: String,
    val role: TripRole,
    val dateTag: String,
    val seatInfo: String,
    val status: String,
    val departure: String,
    val arrival: String,
    val origin: String,
    val originDetail: String,
    val destination: String,
    val destinationDetail: String,
    val durationMin: Int,
    val price: Int,
    val driver: Driver? = null,
    val boardingCode: String? = null,
    // UUID de reserva del backend (reserva.id). Se usa en los endpoints del Modulo 4;
    // vacio en viajes creados localmente o por el conductor.
    val reservationId: String = "",
    val paymentMethod: String? = null,
    val passengersSummary: String? = null,
    val seatsCount: Int = 1,
    val pickupChangesUsed: Int = 0,
    val destinationChangesUsed: Int = 0,
    val earlyFinished: Boolean = false,
    val driverArrivedAtMillis: Long? = null,
    val waitExtendedMinutes: Int = 0,
    val trackingShareUrl: String? = null,
    val noShowMarked: Boolean = false,
    val acceptsNewBookings: Boolean = true,
    val autoAccept: Boolean = false,
    // Codigo corto del viaje en el backend (viaje.codigo). El id sigue siendo el
    // UUID con el que se llama a la API; este campo es solo para mostrar.
    val tripCode: String? = null,
    val departureIso: String? = null,
    val isImmediate: Boolean = false,
    val tripStatus: String = "",
    val pickupLat: Double? = null,
    val pickupLng: Double? = null,
    val dropoffLat: Double? = null,
    val dropoffLng: Double? = null,
    val driverLat: Double? = null,
    val driverLng: Double? = null
)

enum class HistoryStatus { COMPLETED, CANCELLED, AS_DRIVER }

data class HistoryTrip(
    val id: String,
    val month: String,
    val dateLabel: String,
    val status: HistoryStatus,
    val statusLabel: String,
    val amount: Int,
    val origin: String,
    val originDetail: String,
    val destination: String,
    val destinationDetail: String,
    val counterpart: String,
    val counterpartInfo: String,
    val counterpartRating: Double? = null,
    // UUID de reserva del backend para calificar el viaje desde el historial.
    val reservationId: String = "",
    val canRate: Boolean = false,
    val refundNote: String? = null,
    val viajeId: String = "",
    val conductorId: String = ""
)

data class RouteStop(val name: String, val point: MapLatLng)

data class TripDraft(
    val origin: String = "Chiclayo (Plaza de Armas)",
    val destination: String = "Pimentel (Malecón)",
    val dateLabel: String = "Hoy",
    val time: String = "18:30",
    val seats: Int = 3,
    val pricePerSeat: Int = 8,
    val luggage: String = "Medio (Mochila / Maletín)",
    val rules: Set<String> = setOf("No fumar", "Aire acondicionado"),
    val pickupPoint: String = "Av. Balta y Elías Aguirre",
    val pickupReference: String = "",
    val acceptsNewBookings: Boolean = true,
    val autoAccept: Boolean = false,
    val distanceKm: Double = 14.8,
    // Coordenadas para el Modulo 2 (routes_trips): el backend calcula la ruta con
    // OSRM a partir de ellas. Null significa que el punto aun no fue elegido.
    val originLat: Double? = -6.7714,
    val originLng: Double? = -79.8409,
    val destinationLat: Double? = -6.8370,
    val destinationLng: Double? = -79.9340,
    val durationMin: Int? = null,
    val stops: List<RouteStop> = emptyList(),
    val maxDetourKm: Double = 1.5,
    val isScheduled: Boolean = false
) {
    val earnings: Int get() = seats * pricePerSeat

    val hasRouteCoordinates: Boolean
        get() = originLat != null && originLng != null && destinationLat != null && destinationLng != null
}

enum class RideRequestStatus(val label: String) {
    PENDIENTE("Esperando conductor"),
    ACEPTADA_HOLD("Retención activa (60 s)"),
    CONFIRMADA("Confirmada"),
    RECHAZADA("Rechazada"),
    EXPIRADA("Expirada"),
    CANCELADA("Cancelada")
}

data class RideRequest(
    val id: String,
    val tripId: String,
    val tripTitle: String,
    val passengerName: String,
    val driverName: String,
    val pickupPoint: String,
    val destinationPoint: String,
    val seatsRequested: Int,
    val estimatedPrice: Int,
    val paymentMethod: String,
    val status: RideRequestStatus,
    val attemptsUsed: Int,
    val maxAttempts: Int = 3,
    val isIncomingForDriver: Boolean,
    val autoAccepted: Boolean = false,
    val remainingSeconds: Int = 60,
    val rejectionReason: String? = null
)
