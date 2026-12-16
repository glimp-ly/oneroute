package com.oneroute.data.remote.routes

import com.oneroute.data.model.RideRequest
import com.oneroute.data.model.RideRequestStatus
import com.oneroute.data.model.ScheduledTrip
import com.oneroute.data.model.TripDraft
import com.oneroute.data.model.TripRole
import java.time.LocalTime
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter
import java.time.format.DateTimeParseException
import kotlin.math.roundToInt

/** Zona horaria oficial del proyecto para fechas de salida y plazos. */
const val LIMA_ZONE = "America/Lima"

private val limaZone: ZoneId = ZoneId.of(LIMA_ZONE)

// Formato explicito: ISO_OFFSET_DATE_TIME omitiria los segundos en algunos casos
// y el backend espera RFC3339 completo (2026-12-02T18:30:00-05:00).
private val rfc3339: DateTimeFormatter = DateTimeFormatter.ofPattern("yyyy-MM-dd'T'HH:mm:ssXXX")
private val horaMinuto: DateTimeFormatter = DateTimeFormatter.ofPattern("HH:mm")
private val mesesCortos = listOf("ENE", "FEB", "MAR", "ABR", "MAY", "JUN", "JUL", "AGO", "SET", "OCT", "NOV", "DIC")

private const val MAX_ROUTE_NAME = 150
private const val MAX_POINT_NAME = 180
private const val MAX_LUGGAGE = 60

/**
 * Convierte la eleccion del borrador ("Hoy" o "Mañana" y "HH:mm") en la fecha
 * RFC3339 con la hora de Lima que exige salida_programada_at.
 */
fun departureIso(dateLabel: String, time: String, now: ZonedDateTime): String =
    departureDateTime(dateLabel, time, now).format(rfc3339)

/** Fecha y hora de salida del borrador en la zona de Lima. */
fun departureDateTime(dateLabel: String, time: String, now: ZonedDateTime): ZonedDateTime {
    val hoyEnLima = now.withZoneSameInstant(limaZone).toLocalDate()
    val dia = if (dateLabel.trim().lowercase().startsWith("ma")) hoyEnLima.plusDays(1) else hoyEnLima
    val hora = LocalTime.parse(time.trim(), horaMinuto)
    return ZonedDateTime.of(dia, hora, limaZone)
}

/** "Chiclayo (Plaza de Armas)" -> "Chiclayo". */
internal fun shortPlaceName(label: String): String = label.substringBefore(" (").trim()

/** "Chiclayo (Plaza de Armas)" -> "Plaza de Armas"; sin parentesis devuelve vacio. */
internal fun placeDetail(label: String): String =
    if (label.contains("(")) label.substringAfter("(").removeSuffix(")").trim() else ""

/**
 * Arma POST /routes desde el borrador. Devuelve null si faltan coordenadas:
 * sin ellas OSRM no puede calcular la ruta y el backend la rechazaria.
 */
fun buildCreateRouteRequest(draft: TripDraft): CreateRouteRequestDto? {
    val origenLat = draft.originLat ?: return null
    val origenLng = draft.originLng ?: return null
    val destinoLat = draft.destinationLat ?: return null
    val destinoLng = draft.destinationLng ?: return null

    val nombre = "${shortPlaceName(draft.origin)} - ${shortPlaceName(draft.destination)}".take(MAX_ROUTE_NAME)
    return CreateRouteRequestDto(
        nombre = nombre,
        origen = PointDto(lat = origenLat, lng = origenLng, nombre = draft.origin.trim().take(MAX_POINT_NAME)),
        destino = PointDto(lat = destinoLat, lng = destinoLng, nombre = draft.destination.trim().take(MAX_POINT_NAME)),
        paradas = draft.stops.takeIf { it.isNotEmpty() }?.map {
            PointDto(it.point.lat, it.point.lng, it.name.take(MAX_POINT_NAME))
        }
    )
}

/**
 * Arma POST /trips con el precio que define el conductor. Se publica por asiento:
 * tarifa_km no se envia porque el backend la deriva de la distancia real de la
 * ruta (regla de 03_MODULOS_Y_DIVISION_EQUIPO.md).
 */
fun buildCreateTripRequest(
    draft: TripDraft,
    rutaId: String,
    vehiculoId: String,
    salidaIso: String? = null,
    ubicacionConductor: PointDto? = null
): CreateTripRequestDto = CreateTripRequestDto(
    rutaId = rutaId,
    vehiculoId = vehiculoId,
    salidaProgramadaAt = if (draft.isScheduled) salidaIso?.takeIf { it.isNotBlank() } else null,
    salidaInmediata = !draft.isScheduled,
    ubicacionConductor = ubicacionConductor,
    capacidadTotal = draft.seats,
    desvioMaximoKm = draft.maxDetourKm,
    tipoTarifa = "por_asiento",
    precioAsientoCompleto = draft.pricePerSeat.toDouble(),
    equipajePermitido = draft.luggage.trim().take(MAX_LUGGAGE).ifBlank { null },
    reglasAbordo = draft.rules.sorted(),
    aceptaReservas = draft.acceptsNewBookings,
    aceptacionAutomatica = draft.autoAccept,
    observaciones = draft.pickupReference.trim().ifEmpty { null }
)

/** Primer vehiculo aprobado con asientos suficientes para el viaje. */
fun pickApprovedVehicle(vehicles: List<DriverVehicleDto>, seats: Int): DriverVehicleDto? =
    vehicles.firstOrNull { it.estado == "aprobado" && it.capacidadPasajeros >= seats }

private fun estadoLegible(estado: String): String = when (estado) {
    "publicado" -> "Publicado por ti"
    "en_curso" -> "En curso"
    "completado" -> "Completado"
    "cancelado" -> "Cancelado"
    else -> estado.replaceFirstChar { it.uppercase() }
}

private fun parseSalida(iso: String): ZonedDateTime? = try {
    OffsetDateTime.parse(iso).atZoneSameInstant(limaZone)
} catch (_: DateTimeParseException) {
    null
}

/** Viaje del conductor devuelto por GET /trips/mine/driver, listo para MyTripsScreen. */
fun DriverTripDto.toScheduledTrip(): ScheduledTrip {
    val salida = parseSalida(salidaProgramadaAt)
    val hora = salida?.format(horaMinuto).orEmpty()
    val duration = (distanciaOperativaKm * 3.0).roundToInt().coerceAtLeast(10)
    val llegada = salida?.plusMinutes(duration.toLong())?.format(horaMinuto).orEmpty()
    val etiquetaDia = salida?.let { "%02d %s".format(it.dayOfMonth, mesesCortos[it.monthValue - 1]) }.orEmpty()
    val immediate = (estado == "en_curso" || inicioRealAt != null)

    val precioAsiento = precioAsientoCompleto ?: (tarifaKm * distanciaOperativaKm)
    val proyectado = (precioAsiento * capacidadTotal).roundToInt()

    return ScheduledTrip(
        id = id,
        role = TripRole.DRIVER,
        dateTag = etiquetaDia,
        seatInfo = "$asientosOcupados de $capacidadTotal asientos ocupados",
        status = estadoLegible(estado),
        departure = hora,
        arrival = llegada,
        origin = shortPlaceName(origenNombre),
        originDetail = placeDetail(origenNombre),
        destination = shortPlaceName(destinoNombre),
        destinationDetail = placeDetail(destinoNombre),
        durationMin = duration,
        price = proyectado,
        seatsCount = capacidadTotal,
        acceptsNewBookings = aceptaReservas,
        autoAccept = aceptacionAutomatica,
        tripCode = codigo.ifBlank { null },
        departureIso = salidaProgramadaAt.ifBlank { null },
        isImmediate = immediate,
        tripStatus = estado,
        pickupLat = origenLat,
        pickupLng = origenLng,
        dropoffLat = destinoLat,
        dropoffLng = destinoLng,
        driverLat = conductorLat,
        driverLng = conductorLng
    )
}

/** Resultado de publicar, convertido al viaje que se muestra en la confirmacion. */
fun PublishedTripResult.toScheduledTrip(draft: TripDraft): ScheduledTrip {
    val duration = route.duracionMin.takeIf { it > 0 }
        ?: (trip.distanciaOperativaKm * 3.0).roundToInt().coerceAtLeast(10)
    val salida = parseSalida(trip.salidaProgramadaAt)
    val hora = salida?.format(horaMinuto) ?: draft.time
    val llegada = salida?.plusMinutes(duration.toLong())?.format(horaMinuto) ?: hora
    return ScheduledTrip(
        id = trip.id,
        role = TripRole.DRIVER,
        dateTag = if (!draft.isScheduled) "HOY" else draft.dateLabel.uppercase(),
        seatInfo = "0 de ${trip.capacidadTotal} asientos ocupados",
        status = estadoLegible(trip.estado),
        departure = hora,
        arrival = llegada,
        origin = shortPlaceName(draft.origin),
        originDetail = placeDetail(draft.origin).ifBlank { draft.pickupPoint },
        destination = shortPlaceName(draft.destination),
        destinationDetail = placeDetail(draft.destination),
        durationMin = duration,
        price = draft.earnings,
        seatsCount = trip.capacidadTotal,
        acceptsNewBookings = trip.aceptaReservas,
        autoAccept = trip.aceptacionAutomatica,
        tripCode = trip.codigo.ifBlank { null },
        departureIso = trip.salidaProgramadaAt.ifBlank { null },
        isImmediate = !draft.isScheduled || trip.estado == "en_curso",
        tripStatus = trip.estado,
        pickupLat = draft.originLat,
        pickupLng = draft.originLng,
        dropoffLat = draft.destinationLat,
        dropoffLng = draft.destinationLng
    )
}

/** Solicitud pendiente de GET /trips/{id}/requests, como solicitud entrante. */
fun PendingRequestDto.toRideRequest(tripId: String, tripTitle: String, driverName: String): RideRequest = RideRequest(
    id = id,
    tripId = tripId,
    tripTitle = tripTitle,
    passengerName = pasajeroNombre,
    driverName = driverName,
    pickupPoint = nombreRecogida ?: "Punto de recogida del pasajero",
    destinationPoint = nombreDestino ?: "Destino del pasajero",
    seatsRequested = asientosSolicitados,
    // El precio del tramo lo calcula el backend al aceptar.
    estimatedPrice = 0,
    paymentMethod = com.oneroute.data.model.PaymentKind.labelForWire(metodoPago),
    status = RideRequestStatus.PENDIENTE,
    attemptsUsed = intentosConsumidos,
    isIncomingForDriver = true,
    remainingSeconds = segundosRestantes
)
