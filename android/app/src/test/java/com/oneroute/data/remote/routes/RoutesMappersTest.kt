package com.oneroute.data.remote.routes

import com.oneroute.data.model.RideRequestStatus
import com.oneroute.data.model.TripDraft
import com.oneroute.data.model.TripRole
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.ZoneId
import java.time.ZonedDateTime

class RoutesMappersTest {

    private val lima = ZoneId.of(LIMA_ZONE)
    private val ahora = ZonedDateTime.of(2026, 12, 2, 10, 0, 0, 0, lima)

    // Escenario 1: la salida se envia en ISO con la hora de Lima.
    @Test
    fun departureIso_hoyYManana_usanLaZonaDeLima() {
        assertEquals("2026-12-02T18:30:00-05:00", departureIso("Hoy", "18:30", ahora))
        assertEquals("2026-12-03T07:30:00-05:00", departureIso("Mañana", "07:30", ahora))
    }

    // Escenario 2: sin coordenadas no se arma la ruta.
    @Test
    fun buildCreateRouteRequest_sinCoordenadasDeDestino_devuelveNull() {
        val draft = TripDraft(destination = "Un lugar escrito a mano", destinationLat = null, destinationLng = null)
        assertNull(buildCreateRouteRequest(draft))
    }

    @Test
    fun buildCreateRouteRequest_usaNombresCortosYCoordenadasSinInvertir() {
        val request = buildCreateRouteRequest(TripDraft())!!

        assertEquals("Chiclayo - Pimentel", request.nombre)
        assertEquals("Chiclayo (Plaza de Armas)", request.origen.nombre)
        assertEquals("Pimentel (Malecón)", request.destino.nombre)
        // Latitud y longitud no deben cruzarse: Chiclayo esta en lat -6.77, lng -79.84.
        assertEquals(-6.7714, request.origen.lat, 0.0)
        assertEquals(-79.8409, request.origen.lng, 0.0)
        assertEquals(-6.8370, request.destino.lat, 0.0)
        assertEquals(-79.9340, request.destino.lng, 0.0)
    }

    @Test
    fun buildCreateTripRequest_publicaPorAsientoConElPrecioDelConductor() {
        val draft = TripDraft(seats = 3, pricePerSeat = 8, rules = setOf("Sin mascotas", "No fumar"), autoAccept = true, isScheduled = true)

        val request = buildCreateTripRequest(draft, "ruta-1", "vehiculo-1", "2026-12-02T18:30:00-05:00")

        assertEquals("ruta-1", request.rutaId)
        assertEquals("vehiculo-1", request.vehiculoId)
        assertEquals("2026-12-02T18:30:00-05:00", request.salidaProgramadaAt)
        assertEquals(3, request.capacidadTotal)
        assertEquals("por_asiento", request.tipoTarifa)
        assertEquals(8.0, request.precioAsientoCompleto!!, 0.0)
        // tarifa_km la deriva el backend de la distancia real: no se envia.
        assertNull(request.tarifaKm)
        assertEquals(listOf("No fumar", "Sin mascotas"), request.reglasAbordo)
        assertEquals(true, request.aceptacionAutomatica)
    }

    // Escenario 3 (parte pura): solo un vehiculo aprobado y con asientos suficientes.
    @Test
    fun pickApprovedVehicle_ignoraPendientesYLosQueNoAlcanzan() {
        val vehiculos = listOf(
            DriverVehicleDto(id = "pendiente", estado = "pendiente", capacidadPasajeros = 4),
            DriverVehicleDto(id = "chico", estado = "aprobado", capacidadPasajeros = 2),
            DriverVehicleDto(id = "bueno", estado = "aprobado", capacidadPasajeros = 4)
        )

        assertEquals("bueno", pickApprovedVehicle(vehiculos, seats = 3)?.id)
        assertNull(pickApprovedVehicle(vehiculos.take(2), seats = 3))
    }

    // Escenario 5: viajes y solicitudes que vienen de la API.
    @Test
    fun driverTrip_seMuestraConHoraDeLimaYOcupacion() {
        val trip = DriverTripDto(
            id = "viaje-1",
            codigo = "7DBC9DD1E814",
            estado = "publicado",
            origenNombre = "Chiclayo (Plaza de Armas)",
            destinoNombre = "Pimentel (Malecon)",
            salidaProgramadaAt = "2026-12-02T23:30:00Z",
            capacidadTotal = 3,
            asientosOcupados = 1,
            precioAsientoCompleto = 8.0,
            aceptaReservas = false,
            aceptacionAutomatica = true
        ).toScheduledTrip()

        assertEquals("viaje-1", trip.id)
        assertEquals(TripRole.DRIVER, trip.role)
        assertEquals("18:30", trip.departure)
        assertEquals("1 de 3 asientos ocupados", trip.seatInfo)
        assertEquals("Chiclayo", trip.origin)
        assertEquals("Pimentel", trip.destination)
        assertEquals(24, trip.price)
        assertFalse(trip.acceptsNewBookings)
        assertTrue(trip.autoAccept)
    }

    @Test
    fun pendingRequest_seMuestraComoSolicitudEntrante() {
        val request = PendingRequestDto(
            id = "solicitud-1",
            pasajeroNombre = "Diego Valdes Torres",
            asientosSolicitados = 2,
            nombreRecogida = "Ovalo Pinzon",
            nombreDestino = "Pimentel",
            intentosConsumidos = 1,
            segundosRestantes = 42
        ).toRideRequest(tripId = "viaje-1", tripTitle = "Chiclayo - Pimentel", driverName = "Mateo")

        assertEquals("solicitud-1", request.id)
        assertTrue(request.isIncomingForDriver)
        assertEquals(RideRequestStatus.PENDIENTE, request.status)
        assertEquals(42, request.remainingSeconds)
        assertEquals(2, request.seatsRequested)
        assertEquals(1, request.attemptsUsed)
        assertEquals("Ovalo Pinzon", request.pickupPoint)
        assertEquals("Efectivo", request.paymentMethod)

        val yapeRequest = PendingRequestDto(
            id = "solicitud-2",
            pasajeroNombre = "Lucia",
            metodoPago = "yape"
        ).toRideRequest(tripId = "viaje-1", tripTitle = "Chiclayo - Pimentel", driverName = "Mateo")
        assertEquals("Yape", yapeRequest.paymentMethod)
    }
}
