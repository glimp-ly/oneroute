package com.oneroute.data.remote.routes

import androidx.compose.runtime.staticCompositionLocalOf
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.DataSection
import com.oneroute.core.network.ApiResult
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch

/** Controlador del Modulo 2 disponible para las pantallas Compose. Null en previews. */
val LocalRoutesController = staticCompositionLocalOf<RoutesController?> { null }

/**
 * Orquesta los flujos del conductor del Modulo 2 (routes_trips): vista previa de
 * la ruta, publicacion, viajes propios, pausa de reservas, solicitudes entrantes
 * y cancelacion. Llama al backend por RoutesRepository y refleja el resultado en
 * AppState, de donde leen las pantallas.
 */
class RoutesController(
    private val state: AppState,
    private val repository: RoutesRepository,
    private val scope: CoroutineScope
) {
    fun clearError() {
        state.updateRoutesError(null)
    }

    /** Calcula distancia y duracion reales del borrador para la vista previa. */
    fun previewDraftRoute() {
        val draft = state.tripDraft
        if (!draft.hasRouteCoordinates) return
        scope.launch {
            when (val result = repository.previewRoute(draft)) {
                is ApiResult.Success -> state.applyRoutePreview(result.data.distanciaKm, result.data.duracionMin)
                is ApiResult.Failure -> state.updateRoutesError(result.error.message)
            }
        }
    }

    /** Publica el borrador: crea la ruta y luego el viaje sobre ella. */
    fun publishDraft(onPublished: (tripId: String) -> Unit) {
        if (state.routesBusy) return
        scope.launch {
            state.updateRoutesBusy(true)
            state.updateRoutesError(null)
            state.beginBlockingOperation(
                title = "Publicando tu viaje...",
                subtitle = "Registrando ruta, paradas y tarifa en One Route",
                badge = "Publicacion"
            )
            try {
                when (val result = repository.publishTrip(state.tripDraft)) {
                    is ApiResult.Success -> {
                        val published = state.applyPublishedTrip(
                            result.data.toScheduledTrip(state.tripDraft)
                        )
                        state.endBlockingOperation()
                        state.updateRoutesBusy(false)
                        onPublished(published.id)
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        state.updateRoutesBusy(false)
                        state.updateRoutesError(result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                state.updateRoutesBusy(false)
            }
        }
    }

    /** Trae los viajes del conductor y sus solicitudes pendientes. */
    fun refreshDriverTrips() {
        scope.launch {
            var succeeded = false
            state.beginSectionLoad(DataSection.MY_TRIPS)
            try {
                when (val result = repository.listDriverTrips()) {
                    is ApiResult.Success -> {
                        val trips = result.data.map { it.toScheduledTrip() }
                        state.applyDriverTrips(trips)
                        val tripsWithPending = result.data
                            .filter { it.estado == "publicado" || it.estado == "en_curso" }
                            .filter { it.solicitudesPendientes > 0 }
                        val pendingResults = coroutineScope {
                            tripsWithPending.map { trip ->
                                async {
                                    loadPendingRequests(trip.id, "${trip.origenNombre} - ${trip.destinoNombre}")
                                }
                            }.awaitAll()
                        }
                        pendingResults.forEach { (tripId, requests) ->
                            if (requests != null) {
                                state.applyIncomingRequests(tripId, requests)
                            }
                        }
                        succeeded = true
                    }
                    is ApiResult.Failure -> state.updateRoutesError(result.error.message)
                }
            } finally {
                state.finishSectionLoad(DataSection.MY_TRIPS, markLoaded = succeeded)
            }
        }
    }

    private suspend fun loadPendingRequests(
        tripId: String,
        title: String
    ): Pair<String, List<com.oneroute.data.model.RideRequest>?> {
        return when (val result = repository.pendingRequests(tripId)) {
            is ApiResult.Success -> {
                tripId to result.data.map { it.toRideRequest(tripId, title, state.currentUser.name) }
            }
            is ApiResult.Failure -> {
                state.updateRoutesError(result.error.message)
                tripId to null
            }
        }
    }

    fun setAccepting(tripId: String, acceptsBookings: Boolean) {
        scope.launch {
            state.beginBlockingOperation(
                title = "Actualizando reservas del viaje...",
                subtitle = "Guardando disponibilidad en el servidor",
                badge = "Viaje"
            )
            try {
                when (val result = repository.setAccepting(tripId, acceptsBookings)) {
                    is ApiResult.Success -> state.setTripAcceptsBookings(tripId, result.data.aceptaReservas)
                    is ApiResult.Failure -> state.updateRoutesError(result.error.message)
                }
            } finally {
                state.endBlockingOperation()
            }
        }
    }

    fun acceptIncoming(requestId: String, onResult: (ok: Boolean, message: String) -> Unit) {
        scope.launch {
            state.beginBlockingOperation(
                title = "Aceptando solicitud de viaje...",
                subtitle = "Reservando cupo y notificando al pasajero",
                badge = "Aceptacion de viaje"
            )
            try {
                when (val result = repository.acceptRequest(requestId)) {
                    is ApiResult.Success -> {
                        state.acceptRideRequest(requestId)
                        state.endBlockingOperation()
                        onResult(true, "Aceptada: el pasajero tiene ${result.data.segundosRestantes} s para confirmar")
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onResult(false, result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
            }
        }
    }

    fun rejectIncoming(requestId: String, reason: String, onResult: (ok: Boolean, message: String) -> Unit) {
        scope.launch {
            state.beginBlockingOperation(
                title = "Rechazando solicitud...",
                subtitle = "Informando al pasajero sobre tu decision",
                badge = "Solicitud"
            )
            try {
                when (val result = repository.rejectRequest(requestId, reason)) {
                    is ApiResult.Success -> {
                        state.rejectRideRequest(requestId, reason)
                        state.endBlockingOperation()
                        onResult(true, "Solicitud rechazada")
                    }
                    is ApiResult.Failure -> {
                        state.endBlockingOperation()
                        onResult(false, result.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
            }
        }
    }
}
