package com.oneroute.data.remote.routes

import com.google.gson.Gson
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.network.ApiError
import com.oneroute.core.network.ApiResult
import com.oneroute.core.network.safeApiCall
import com.oneroute.data.model.TripDraft
import java.time.ZoneId
import java.time.ZonedDateTime

/** Resultado de publicar: la ruta creada y el viaje publicado sobre ella. */
data class PublishedTripResult(
    val route: CreateRouteResponseDto,
    val trip: CreateTripResponseDto
)

/**
 * Acceso a los endpoints del Modulo 2 (routes_trips). Toda llamada pasa por
 * safeApiCall para mapear el envelope {success, data, meta, error} y los codigos
 * de negocio a ApiResult con mensajes en espanol.
 */
class RoutesRepository(
    private val api: RoutesApi,
    private val gson: Gson,
    private val now: () -> ZonedDateTime = { ZonedDateTime.now(ZoneId.of(LIMA_ZONE)) }
) {
    suspend fun previewPoints(body: PreviewRouteRequestDto) = safeApiCall(gson) { api.previewRoute(body) }

    /** Distancia y duracion reales de la ruta del borrador, sin guardar nada. */
    suspend fun previewRoute(draft: TripDraft): ApiResult<PreviewRouteResponseDto> {
        val ruta = buildCreateRouteRequest(draft) ?: return missingRoutePoints()
        return safeApiCall(gson) {
            api.previewRoute(
                PreviewRouteRequestDto(
                    origen = ruta.origen.copy(nombre = null),
                    destino = ruta.destino.copy(nombre = null),
                    waypoints = ruta.paradas?.map { it.copy(nombre = null) }
                )
            )
        }
    }

    /**
     * Publica el borrador en tres pasos, en este orden:
     *  1. lee el vehiculo aprobado del conductor (GET driver/status, Modulo 1);
     *  2. crea la ruta con su polilinea OSRM (POST routes);
     *  3. publica el viaje sobre esa ruta (POST trips).
     * Antes de llamar al backend comprueba que haya coordenadas.
     */
    suspend fun publishTrip(
        draft: TripDraft,
        immediateLocation: MapLatLng? = null
    ): ApiResult<PublishedTripResult> {
        val rutaRequest = buildCreateRouteRequest(draft) ?: return missingRoutePoints()

        val ahora = now()
        if (draft.isScheduled) {
            val salida = departureDateTime(draft.dateLabel, draft.time, ahora)
            if (!salida.isAfter(ahora)) {
                return failure(
                    code = "DEPARTURE_IN_PAST",
                    message = "La hora de salida ya pasó. Elige una hora más tarde o publica para mañana."
                )
            }
        }

        val vehiculos = when (val result = safeApiCall(gson) { api.getDriverVehicles() }) {
            is ApiResult.Success -> result.data.vehiculos
            is ApiResult.Failure -> return result
        }
        val vehiculo = pickApprovedVehicle(vehiculos, draft.seats)
            ?: return failure(
                code = "NO_APPROVED_VEHICLE",
                message = "No tienes un vehículo aprobado con al menos ${draft.seats} asientos."
            )

        val ruta = when (val result = safeApiCall(gson) { api.createRoute(rutaRequest) }) {
            is ApiResult.Success -> result.data
            is ApiResult.Failure -> return result
        }

        val salidaIso = if (draft.isScheduled) departureIso(draft.dateLabel, draft.time, ahora) else null
        val ubicacionConductor = immediateLocation?.let { PointDto(it.lat, it.lng, null) }
        return when (val result = safeApiCall(gson) {
            api.createTrip(
                buildCreateTripRequest(
                    draft = draft,
                    rutaId = ruta.id,
                    vehiculoId = vehiculo.id,
                    salidaIso = salidaIso,
                    ubicacionConductor = ubicacionConductor
                )
            )
        }) {
            is ApiResult.Success -> ApiResult.Success(PublishedTripResult(route = ruta, trip = result.data))
            is ApiResult.Failure -> result
        }
    }

    private fun missingRoutePoints(): ApiResult.Failure = failure(
        code = "ROUTE_POINTS_MISSING",
        message = "Elige el punto de recogida y el destino en el mapa."
    )

    private fun failure(code: String, message: String): ApiResult.Failure =
        ApiResult.Failure(ApiError(httpStatus = null, code = code, message = message))

    suspend fun listDriverTrips(estado: String? = null): ApiResult<List<DriverTripDto>> =
        safeApiCall(gson) { api.listDriverTrips(estado = estado) }

    suspend fun setAccepting(tripId: String, acceptsBookings: Boolean): ApiResult<ToggleAcceptingResponseDto> =
        safeApiCall(gson) { api.toggleAccepting(tripId, ToggleAcceptingRequestDto(aceptaReservas = acceptsBookings)) }

    suspend fun pendingRequests(tripId: String): ApiResult<List<PendingRequestDto>> =
        safeApiCall(gson) { api.listPendingRequests(tripId) }

    suspend fun acceptRequest(requestId: String): ApiResult<AcceptRequestResponseDto> =
        safeApiCall(gson) { api.acceptRequest(requestId) }

    suspend fun rejectRequest(requestId: String, reason: String): ApiResult<RejectRequestResponseDto> =
        safeApiCall(gson) { api.rejectRequest(requestId, RejectRequestRequestDto(motivo = reason.trim())) }

    suspend fun cancelTrip(tripId: String, reason: String): ApiResult<CancelTripResponseDto> =
        safeApiCall(gson) { api.cancelTrip(tripId, CancelTripRequestDto(motivo = reason.trim())) }

    // ---------- Solicitudes de ruta publicadas por pasajeros ----------

    suspend fun getDriverVehicles(): ApiResult<DriverVehiclesStatusDto> =
        safeApiCall(gson) { api.getDriverVehicles() }

    suspend fun listRouteRequests(
        mine: Boolean = false,
        originLat: Double? = null,
        originLng: Double? = null,
        destLat: Double? = null,
        destLng: Double? = null,
        radiusKm: Double? = null,
        page: Int? = null,
        limit: Int? = null,
        driverPath: List<MapLatLng> = emptyList()
    ): ApiResult<List<RouteRequestSummaryDto>> = safeApiCall(gson) {
        api.listRouteRequests(
            mine = if (mine) true else null,
            originLat = originLat,
            originLng = originLng,
            destLat = destLat,
            destLng = destLng,
            radiusKm = radiusKm,
            driverPath = encodeDriverPath(driverPath),
            page = page,
            limit = limit
        )
    }

    suspend fun getRouteRequest(routeRequestId: String): ApiResult<RouteRequestSummaryDto> =
        safeApiCall(gson) { api.getRouteRequest(routeRequestId) }

    suspend fun createRouteRequest(request: CreatePassengerRouteRequestDto): ApiResult<RouteRequestSummaryDto> =
        safeApiCall(gson) { api.createRouteRequest(request) }

    suspend fun joinRouteRequest(
        routeRequestId: String,
        request: JoinRouteRequestDto
    ): ApiResult<RouteRequestSummaryDto> =
        safeApiCall(gson) { api.joinRouteRequest(routeRequestId, request) }

    suspend fun leaveRouteRequest(routeRequestId: String): ApiResult<RouteRequestSummaryDto> =
        safeApiCall(gson) { api.leaveRouteRequest(routeRequestId) }

    suspend fun acceptRouteRequest(
        routeRequestId: String,
        request: AcceptRouteRequestDto
    ): ApiResult<AcceptRouteRequestResultDto> =
        safeApiCall(gson) { api.acceptRouteRequest(routeRequestId, request) }
}
