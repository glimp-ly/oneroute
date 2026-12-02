package com.oneroute

import com.oneroute.core.navigation.AppState
import com.oneroute.data.model.RideRequest
import com.oneroute.data.model.RideRequestStatus
import com.oneroute.data.model.ScheduledTrip
import com.oneroute.data.model.TripDraft
import com.oneroute.data.model.TripRole
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Estado del Modulo 2 (routes_trips) conectado al backend. Archivo propio para no
 * chocar con las pruebas de los demas modulos en AppStateTest.kt.
 */
class RoutesAppStateTest {
    private val state = AppState()

    private fun viajeConductor(id: String, acepta: Boolean = true) = ScheduledTrip(
        id = id,
        role = TripRole.DRIVER,
        dateTag = "02 DIC",
        seatInfo = "0 de 3 asientos ocupados",
        status = "Publicado por ti",
        departure = "18:30",
        arrival = "18:30",
        origin = "Chiclayo",
        originDetail = "Plaza de Armas",
        destination = "Pimentel",
        destinationDetail = "Malecon",
        durationMin = 21,
        price = 24,
        seatsCount = 3,
        acceptsNewBookings = acepta,
        tripCode = "COD-$id"
    )

    private fun solicitudEntrante(id: String, tripId: String) = RideRequest(
        id = id,
        tripId = tripId,
        tripTitle = "Chiclayo - Pimentel",
        passengerName = "Diego",
        driverName = "Mateo",
        pickupPoint = "Ovalo Pinzon",
        destinationPoint = "Pimentel",
        seatsRequested = 1,
        estimatedPrice = 0,
        paymentMethod = "Por definir",
        status = RideRequestStatus.PENDIENTE,
        attemptsUsed = 0,
        isIncomingForDriver = true,
        remainingSeconds = 45
    )

    // Escenario A
    @Test
    fun applyDriverTrips_reemplazaSoloLosViajesDelConductor() {
        val pasajeroAntes = state.scheduledTrips.filter { it.role == TripRole.PASSENGER }

        state.applyDriverTrips(listOf(viajeConductor("api-1"), viajeConductor("api-2")))

        val conductor = state.scheduledTrips.filter { it.role == TripRole.DRIVER }
        assertEquals(listOf("api-1", "api-2"), conductor.map { it.id })
        assertEquals(pasajeroAntes, state.scheduledTrips.filter { it.role == TripRole.PASSENGER })
    }

    // Escenario B
    @Test
    fun applyIncomingRequests_reemplazaSoloLasDeEseViaje() {
        state.applyIncomingRequests("viaje-a", listOf(solicitudEntrante("a1", "viaje-a")))
        state.applyIncomingRequests("viaje-b", listOf(solicitudEntrante("b1", "viaje-b")))
        val pasajeroAntes = state.rideRequests.filter { !it.isIncomingForDriver }

        state.applyIncomingRequests("viaje-a", listOf(solicitudEntrante("a2", "viaje-a")))

        val entrantes = state.rideRequests.filter { it.isIncomingForDriver && it.tripId in setOf("viaje-a", "viaje-b") }
        assertEquals(setOf("a2", "b1"), entrantes.map { it.id }.toSet())
        assertEquals(pasajeroAntes, state.rideRequests.filter { !it.isIncomingForDriver })
    }

    // Escenario C
    @Test
    fun applyPublishedTrip_agregaUnaVezReiniciaElBorradorYNotifica() {
        state.updateDraft { it.copy(seats = 2, pricePerSeat = 12) }
        val notificacionesAntes = state.notifications.size

        state.applyPublishedTrip(viajeConductor("publicado-1"))
        state.applyPublishedTrip(viajeConductor("publicado-1"))

        assertEquals(1, state.scheduledTrips.count { it.id == "publicado-1" })
        assertEquals(TripDraft(), state.tripDraft)
        assertTrue(state.notifications.size > notificacionesAntes)
        assertEquals("COD-publicado-1", state.scheduledTrip("publicado-1")?.tripCode)
    }

    // Escenario D
    @Test
    fun applyRoutePreview_guardaDistanciaYDuracionReales() {
        state.applyRoutePreview(distanceKm = 13.82, durationMin = 18)

        assertEquals(13.82, state.tripDraft.distanceKm, 0.0)
        assertEquals(18, state.tripDraft.durationMin)
    }

    // Escenario E
    @Test
    fun setTripAcceptsBookings_fijaElValorDelBackendSinAlternar() {
        state.applyDriverTrips(listOf(viajeConductor("api-1", acepta = true)))

        state.setTripAcceptsBookings("api-1", accepts = false)
        state.setTripAcceptsBookings("api-1", accepts = false)

        assertFalse(state.scheduledTrip("api-1")!!.acceptsNewBookings)
    }

    @Test
    fun routesBusyYError_seActualizanYSeLimpian() {
        state.updateRoutesBusy(true)
        state.updateRoutesError("Ya tienes un viaje publicado o en curso.")
        assertTrue(state.routesBusy)
        assertEquals("Ya tienes un viaje publicado o en curso.", state.routesError)

        state.updateRoutesBusy(false)
        state.updateRoutesError(null)
        assertFalse(state.routesBusy)
        assertNull(state.routesError)
    }

    // Problema 1: al cargar los viajes reales no deben quedar solicitudes de prueba,
    // cuyo id no existe en el backend.
    @Test
    fun applyDriverTrips_descartaSolicitudesEntrantesAnteriores() {
        state.applyIncomingRequests("viaje-viejo", listOf(solicitudEntrante("vieja-1", "viaje-viejo")))
        val pasajeroAntes = state.rideRequests.filter { !it.isIncomingForDriver }

        state.applyDriverTrips(listOf(viajeConductor("api-1")))

        assertTrue(state.rideRequests.none { it.isIncomingForDriver })
        assertEquals(0, state.incomingPendingRequests.size)
        // Las solicitudes del pasajero (Modulo 3) no se tocan.
        assertEquals(pasajeroAntes, state.rideRequests.filter { !it.isIncomingForDriver })
    }
}
