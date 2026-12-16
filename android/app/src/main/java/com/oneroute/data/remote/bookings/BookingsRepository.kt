package com.oneroute.data.remote.bookings

import com.oneroute.core.maps.routePoints

import com.google.gson.Gson
import com.oneroute.core.network.ApiResult
import com.oneroute.core.network.safeApiCall
import com.oneroute.data.model.AvailableTrip
import com.oneroute.data.model.Driver
import com.oneroute.data.model.HistoryStatus
import com.oneroute.data.model.HistoryTrip
import com.oneroute.data.model.PaymentKind
import com.oneroute.data.model.RideRequest
import com.oneroute.data.model.RideRequestStatus
import com.oneroute.data.model.ScheduledTrip
import com.oneroute.data.model.TripRole
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlin.math.roundToInt

class BookingsRepository(
    private val api: BookingsApi,
    private val gson: Gson
) {
    suspend fun searchTrips(
        origin: PointRequestDto? = null,
        destination: PointRequestDto? = null,
        seats: Int = 1,
        dateIso: String? = null
    ): ApiResult<List<AvailableTrip>> {
        val res = safeApiCall(gson) {
            api.searchTrips(
                originLat = origin?.lat,
                originLng = origin?.lng,
                destLat = destination?.lat,
                destLng = destination?.lng,
                seats = seats,
                date = dateIso
            )
        }
        return when (res) {
            is ApiResult.Failure -> res
            is ApiResult.Success -> ApiResult.Success(res.data.map { it.toAvailableTrip() }, res.meta)
        }
    }

    suspend fun getTripDetail(tripId: String): ApiResult<TripDetailDto> =
        safeApiCall(gson) { api.getTripDetail(tripId) }

    suspend fun quoteTrip(
        tripId: String,
        pickup: PointRequestDto,
        destination: PointRequestDto,
        seats: Int
    ): ApiResult<QuoteResponseDto> =
        safeApiCall(gson) {
            api.quoteTrip(
                tripId,
                QuoteRequestDto(recogida = pickup, destino = destination, asientos = seats)
            )
        }

    suspend fun createRequest(
        tripId: String,
        pickup: PointRequestDto,
        destination: PointRequestDto,
        seats: Int,
        metodoPago: String = "efectivo"
    ): ApiResult<BookingRequestResultDto> =
        safeApiCall(gson) {
            api.createRequest(
                tripId,
                CreateBookingRequestDto(
                    recogida = pickup,
                    destino = destination,
                    asientos = seats,
                    metodoPago = PaymentKind.fromWire(metodoPago).wireCode
                )
            )
        }

    suspend fun cancelRequest(requestOrHoldId: String): ApiResult<CancelRequestResponseDto> =
        safeApiCall(gson) { api.cancelRequest(requestOrHoldId) }

    suspend fun confirmReservation(reservationId: String): ApiResult<ConfirmReservationResponseDto> =
        safeApiCall(gson) { api.confirmReservation(reservationId) }

    suspend fun getMyBookings(): ApiResult<MyBookingsData> {
        val res = safeApiCall(gson) { api.getMyBookings() }
        return when (res) {
            is ApiResult.Failure -> res
            is ApiResult.Success -> ApiResult.Success(res.data.toDomain(), res.meta)
        }
    }

    suspend fun modifyPickup(
        reservationId: String,
        point: PointRequestDto,
        reason: String
    ): ApiResult<ModifyReservationResponseDto> =
        safeApiCall(gson) {
            api.modifyPickup(reservationId, ModifyPointRequestDto(punto = point, motivo = reason))
        }

    suspend fun modifyDestination(
        reservationId: String,
        point: PointRequestDto,
        reason: String
    ): ApiResult<ModifyReservationResponseDto> =
        safeApiCall(gson) {
            api.modifyDestination(reservationId, ModifyPointRequestDto(punto = point, motivo = reason))
        }

    suspend fun modifySeats(
        reservationId: String,
        seats: Int,
        reason: String
    ): ApiResult<ModifyReservationResponseDto> =
        safeApiCall(gson) {
            api.modifySeats(reservationId, ModifySeatsRequestDto(asientos = seats, motivo = reason))
        }
}

data class MyBookingsData(
    val scheduledTrips: List<ScheduledTrip>,
    val passengerRequests: List<RideRequest>,
    val historyTrips: List<HistoryTrip> = emptyList()
)

internal fun SearchTripItemDto.toAvailableTrip(): AvailableTrip {
    val timeInfo = parseLimaTimeInfo(salidaProgramadaAt)
    val duration = ((distanciaTramoKm.takeIf { it > 0 } ?: distanciaTotalKm) * 3.0)
        .roundToInt()
        .coerceAtLeast(15)
    val arrivalTime = addMinutes(timeInfo.hourMin, duration)
    val unitPrice = precioUnitarioTramo.takeIf { it > 0 }
        ?: precioAsientoCompleto.takeIf { it > 0 }
        ?: precioEstimadoTramo

    return AvailableTrip(
        id = viajeId,
        road = rutaOperativaGeoJson.routePoints(),
        maxDetourKm = desvioMaximoKm,
        pickupDetourKm = desvioRecogidaKm,
        dropoffDetourKm = desvioDestinoKm,
        driver = Driver(
            id = conductor.id.ifBlank { viajeId },
            name = conductor.nombre.ifBlank { "Conductor OneRoute" },
            rating = conductor.rating,
            totalTrips = conductor.totalViajes,
            vehicle = "${vehiculo.marca} ${vehiculo.modelo}".trim().ifBlank { "Vehiculo verificado" },
            color = vehiculo.color.ifBlank { "Plata" },
            plate = vehiculo.placa.ifBlank { "PE-000" },
            badge = if (aceptacionAutomatica && gpsConfiable) "Auto-aceptacion" else null,
            verified = conductor.verificado
        ),
        dateTag = timeInfo.dateTag,
        departure = timeInfo.hourMin,
        arrival = arrivalTime,
        origin = origenNombre,
        originDetail = origenNombre,
        destination = destinoNombre,
        destinationDetail = destinoNombre,
        durationMin = duration,
        price = unitPrice.roundToInt().coerceAtLeast(1),
        seatsLeft = asientosDisponibles,
        via = "Codigo $codigo",
        perks = vehiculo.comodidades.ifEmpty { listOfNotNull(equipajePermitido.takeIf { it.isNotBlank() }) },
        autoAccept = aceptacionAutomatica,
        gpsReliable = gpsConfiable,
        distanceKm = if (distanciaTramoKm > 0) distanciaTramoKm else distanciaTotalKm
    )
}

internal fun TripDetailDto.toAvailableTrip(): AvailableTrip {
    val timeInfo = parseLimaTimeInfo(salidaProgramadaAt)
    val duration = (distanciaOperativaKm * 3.0).roundToInt().coerceAtLeast(15)
    val basePrice = if (precioAsientoCompleto > 0) precioAsientoCompleto else (tarifaKm * distanciaOperativaKm)
    return AvailableTrip(
        id = viajeId,
        road = rutaOperativaGeoJson.routePoints(),
        maxDetourKm = desvioMaximoKm,
        driver = Driver(
            id = conductor.id.ifBlank { viajeId },
            name = conductor.nombre.ifBlank { "Conductor OneRoute" },
            rating = conductor.rating,
            totalTrips = conductor.totalViajes,
            vehicle = "${vehiculo.marca} ${vehiculo.modelo}".trim().ifBlank { "Vehiculo verificado" },
            color = vehiculo.color.ifBlank { "Plata" },
            plate = vehiculo.placa.ifBlank { "PE-000" },
            badge = if (aceptacionAutomatica && gpsConfiable) "Auto-aceptacion" else null,
            verified = conductor.verificado
        ),
        dateTag = timeInfo.dateTag,
        departure = timeInfo.hourMin,
        arrival = addMinutes(timeInfo.hourMin, duration),
        origin = origenNombre,
        originDetail = paradas.firstOrNull { it.tipo == "origen" }?.nombre?.takeIf { it.isNotBlank() } ?: origenNombre,
        destination = destinoNombre,
        destinationDetail = paradas.firstOrNull { it.tipo == "destino" }?.nombre?.takeIf { it.isNotBlank() } ?: destinoNombre,
        durationMin = duration,
        price = basePrice.roundToInt().coerceAtLeast(1),
        seatsLeft = asientosDisponibles,
        via = "Codigo $codigo",
        perks = (vehiculo.comodidades + reglasAbordo).distinct(),
        autoAccept = aceptacionAutomatica,
        gpsReliable = gpsConfiable,
        distanceKm = distanciaOperativaKm
    )
}

internal fun MyBookingsResponseDto.toDomain(): MyBookingsData {
    val activeStates = setOf("confirmada", "en_curso")
    val scheduled = reservas
        .filter { it.estado in activeStates }
        .map { r ->
            val timeInfo = parseLimaTimeInfo(r.salidaProgramadaAt)
            val duration = (r.distanciaReservadaKm * 3.0).roundToInt().coerceAtLeast(15)
            ScheduledTrip(
                id = r.viajeId.ifBlank { r.id },
                reservationId = r.id,
                role = TripRole.PASSENGER,
                dateTag = timeInfo.dateTag,
                seatInfo = if (r.asientosReservados == 1) "1 asiento" else "${r.asientosReservados} asientos",
                status = if (r.estado == "en_curso" || r.estadoViaje.equals("en_curso", ignoreCase = true)) "En curso" else "Confirmada",
                departure = timeInfo.hourMin,
                arrival = addMinutes(timeInfo.hourMin, duration),
                origin = r.nombreRecogida,
                originDetail = r.nombreRecogida,
                destination = r.nombreDestino,
                destinationDetail = r.nombreDestino,
                durationMin = duration,
                price = r.precioTotal.roundToInt(),
                driver = Driver(
                    id = r.conductor.id.ifBlank { r.viajeId },
                    name = r.conductor.nombre.ifBlank { "Conductor OneRoute" },
                    rating = r.conductor.rating,
                    totalTrips = r.conductor.totalViajes,
                    vehicle = r.vehiculoResumen.substringBefore(" • ").ifBlank { "Vehiculo" },
                    color = "Plata",
                    plate = r.vehiculoResumen.substringAfter(" • ", "PE-000"),
                    verified = r.conductor.verificado
                ),
                boardingCode = r.codigo,
                paymentMethod = PaymentKind.labelForWire(r.metodoPago),
                seatsCount = r.asientosReservados,
                pickupChangesUsed = r.cambiosRecogidaUsados,
                destinationChangesUsed = r.cambiosDestinoUsados,
                tripCode = r.codigoViaje.takeIf { it.isNotBlank() },
                departureIso = r.salidaProgramadaAt.ifBlank { null },
                isImmediate = (r.estado == "en_curso" || r.estadoViaje.equals("en_curso", ignoreCase = true) || r.inicioRealAt != null),
                tripStatus = r.estadoViaje.ifBlank { r.estado },
                pickupLat = r.recogidaLat,
                pickupLng = r.recogidaLng,
                dropoffLat = r.destinoLat,
                dropoffLng = r.destinoLng,
                driverLat = r.conductorLat,
                driverLng = r.conductorLng
            )
        }

    val holds = reservas
        .filter { it.estado == "esperando_pasajero" }
        .map { r ->
            RideRequest(
                id = r.id,
                tripId = r.viajeId,
                tripTitle = "${r.nombreRecogida} -> ${r.nombreDestino}",
                passengerName = "Tu solicitud",
                driverName = r.conductor.nombre.ifBlank { "Conductor" },
                pickupPoint = r.nombreRecogida,
                destinationPoint = r.nombreDestino,
                seatsRequested = r.asientosReservados,
                estimatedPrice = r.precioTotal.roundToInt(),
                paymentMethod = PaymentKind.labelForWire(r.metodoPago),
                status = RideRequestStatus.ACEPTADA_HOLD,
                attemptsUsed = 0,
                maxAttempts = 3,
                isIncomingForDriver = false,
                autoAccepted = false,
                remainingSeconds = r.segundosRestantes.coerceIn(0, 60)
            )
        }

    val requestStateMap = mapOf(
        "pendiente" to RideRequestStatus.PENDIENTE,
        "rechazada" to RideRequestStatus.RECHAZADA,
        "expirada" to RideRequestStatus.EXPIRADA
    )
    val pending = solicitudesPendientes
        .mapNotNull { s ->
            val mappedStatus = requestStateMap[s.estado.lowercase()] ?: return@mapNotNull null
            RideRequest(
                id = s.id,
                tripId = s.viajeId,
                tripTitle = "${s.origenNombre} -> ${s.destinoNombre}",
                passengerName = "Tu solicitud",
                driverName = s.conductorNombre.ifBlank { "Conductor" },
                pickupPoint = s.nombreRecogida,
                destinationPoint = s.nombreDestino,
                seatsRequested = s.asientosSolicitados,
                estimatedPrice = 0,
                paymentMethod = PaymentKind.labelForWire(s.metodoPago),
                status = mappedStatus,
                attemptsUsed = s.intentosConsumidos,
                maxAttempts = s.maxIntentos.coerceAtLeast(3),
                isIncomingForDriver = false,
                autoAccepted = false,
                remainingSeconds = s.segundosRestantes.coerceIn(0, 60),
                rejectionReason = s.motivoRespuesta
            )
        }

    val terminalStatusLabels = mapOf(
        "completada" to "Completado",
        "cancelada" to "Cancelada",
        "no_show" to "No-show",
        "expirada" to "Expirada"
    )
    val history = reservas
        .mapNotNull { r ->
            val stateKey = r.estado.lowercase()
            val statusLabel = terminalStatusLabels[stateKey] ?: return@mapNotNull null
            val timeInfo = parseLimaTimeInfo(r.salidaProgramadaAt)
            val duration = (r.distanciaReservadaKm * 3.0).roundToInt().coerceAtLeast(15)
            val (monthLabel, dateLabel) = parseLimaMonthAndDate(r.salidaProgramadaAt, timeInfo.dateTag)
            val driverName = r.conductor.nombre.ifBlank { "Conductor OneRoute" }
            val vehicleInfo = r.vehiculoResumen.ifBlank {
                if (r.asientosReservados == 1) "1 asiento" else "${r.asientosReservados} asientos"
            }
            HistoryTrip(
                id = r.id,
                reservationId = r.id,
                month = monthLabel,
                dateLabel = dateLabel,
                status = if (stateKey == "completada") HistoryStatus.COMPLETED else HistoryStatus.CANCELLED,
                statusLabel = statusLabel,
                amount = r.precioTotal.roundToInt(),
                origin = r.nombreRecogida,
                originDetail = "${timeInfo.hourMin} • ${r.nombreRecogida}",
                destination = r.nombreDestino,
                destinationDetail = "${addMinutes(timeInfo.hourMin, duration)} • ${r.nombreDestino}",
                counterpart = driverName,
                counterpartInfo = vehicleInfo,
                counterpartRating = r.conductor.rating.takeIf { it > 0.0 },
                canRate = false,
                refundNote = null,
                viajeId = r.viajeId,
                conductorId = r.conductor.id
            )
        }

    return MyBookingsData(
        scheduledTrips = scheduled,
        passengerRequests = holds + pending,
        historyTrips = history
    )
}

private data class LimaTimeInfo(val dateTag: String, val hourMin: String)

private val limaZone = ZoneId.of("America/Lima")
private val limaLocale = Locale.forLanguageTag("es-PE")
private val hourFormatter = DateTimeFormatter.ofPattern("HH:mm")
private val dateFormatter = DateTimeFormatter.ofPattern("dd/MM")
private val monthFormatter = DateTimeFormatter.ofPattern("MMMM yyyy", limaLocale)
private val historyDateFormatter = DateTimeFormatter.ofPattern("dd MMM", limaLocale)

private fun parseLimaMonthAndDate(rawIso: String, fallbackDateTag: String): Pair<String, String> {
    if (rawIso.isBlank()) return "Historial" to fallbackDateTag
    return try {
        val dt = OffsetDateTime.parse(rawIso).atZoneSameInstant(limaZone)
        val month = dt.format(monthFormatter).replaceFirstChar { it.uppercase(limaLocale) }
        val dayLabel = dt.format(historyDateFormatter)
        month to dayLabel
    } catch (_: Exception) {
        "Historial" to fallbackDateTag
    }
}

private fun parseLimaTimeInfo(rawIso: String): LimaTimeInfo {
    if (rawIso.isBlank()) return LimaTimeInfo("Hoy", "08:00")
    return try {
        val dt = OffsetDateTime.parse(rawIso).atZoneSameInstant(limaZone)
        val today = LocalDate.now(limaZone)
        val tag = when (dt.toLocalDate()) {
            today -> "Hoy"
            today.plusDays(1) -> "Manana"
            else -> dt.format(dateFormatter)
        }
        LimaTimeInfo(tag, dt.format(hourFormatter))
    } catch (_: Exception) {
        LimaTimeInfo("Hoy", "08:00")
    }
}

private fun addMinutes(hourMin: String, minutes: Int): String {
    return try {
        val (h, m) = hourMin.split(":").map { it.toInt() }
        val total = (h * 60 + m + minutes) % (24 * 60)
        "%02d:%02d".format(total / 60, total % 60)
    } catch (_: Exception) {
        hourMin
    }
}
