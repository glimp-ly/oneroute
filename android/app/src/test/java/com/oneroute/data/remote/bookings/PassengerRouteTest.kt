package com.oneroute.data.remote.bookings

import com.google.gson.JsonParser
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.navigation.AppState
import com.oneroute.data.model.RouteStop
import org.junit.Assert.*
import org.junit.Test

class PassengerRouteTest {
    private val first = RouteStop("Origen", MapLatLng(-6.77, -79.84))
    private val last = RouteStop("Destino", MapLatLng(-6.83, -79.93))
    private val pickup = RouteStop("Recogida", MapLatLng(-6.79, -79.85))
    private val dropoff = RouteStop("Bajada", MapLatLng(-6.82, -79.90))
    private val detail = TripDetailDto(
        viajeId = "trip",
        paradas = listOf(
            TripStopDto(orden = 3, tipo = "destino", lat = last.point.lat, lng = last.point.lng, fraccionRuta = 1.0),
            TripStopDto(orden = 2, tipo = "intermedia", lat = -6.80, lng = -79.88, fraccionRuta = .5),
            TripStopDto(orden = 1, tipo = "origen", lat = first.point.lat, lng = first.point.lng)
        )
    )
    private val quote = QuoteResponseDto(viajeId = "trip", fraccionRecogida = .2, fraccionDestino = .8)

    @Test fun insertsPassengerPointsInTravelOrderKeepingExistingStops() {
        val plan = detail.passengerRoute(quote, pickup, dropoff)!!
        assertEquals(first.point.lng, plan.origen.lng, 0.0)
        assertEquals(listOf(pickup.point.lng, -79.88, dropoff.point.lng), plan.waypoints?.map { it.lng })
        assertEquals(last.point.lng, plan.destino.lng, 0.0)
    }

    @Test fun avoidsDuplicateStopsAndRejectsWrongDirectionOrAnotherTrip() {
        val plan = detail.passengerRoute(quote, first, last)!!
        assertEquals(1, plan.waypoints?.size)
        assertNull(detail.passengerRoute(quote.copy(fraccionDestino = .1), pickup, dropoff))
        assertNull(detail.passengerRoute(quote.copy(viajeId = "other"), pickup, dropoff))
    }

    @Test fun searchRetainsDetoursAfterOpeningDetailAndClearsPinsOnLogout() {
        val state = AppState()
        state.selectSearchPoints(pickup, dropoff)
        val match = SearchTripItemDto(viajeId = "trip", desvioRecogidaKm = .47, desvioDestinoKm = .86).toAvailableTrip()
        state.applyRemoteAvailableTrips(listOf(match))
        state.upsertRemoteAvailableTrip(detail.toAvailableTrip())
        assertEquals(.47, state.availableTrip("trip")!!.pickupDetourKm!!, .001)
        assertEquals(.86, state.availableTrip("trip")!!.dropoffDetourKm!!, .001)
        state.clearAuthSession()
        assertNull(state.searchPickup)
        assertNull(state.searchDropoff)
    }

    @Test fun extendsRouteAtStartAndEndWhenPickupOrDropoffExceedEndpoints() {
        val extendedPickup = RouteStop("Antes del origen", MapLatLng(-6.75, -79.82))
        val extendedDropoff = RouteStop("Despues del destino", MapLatLng(-6.85, -79.95))
        val detailWithBoundaryStops = TripDetailDto(
            viajeId = "trip",
            paradas = listOf(
                TripStopDto(orden = 1, tipo = "origen", lat = first.point.lat, lng = first.point.lng),
                TripStopDto(orden = 2, tipo = "intermedia", lat = -6.78, lng = -79.845, fraccionRuta = 0.0, desvioKm = 0.0),
                TripStopDto(orden = 3, tipo = "intermedia", lat = -6.81, lng = -79.91, fraccionRuta = 1.0, desvioKm = 0.0),
                TripStopDto(orden = 4, tipo = "destino", lat = last.point.lat, lng = last.point.lng, fraccionRuta = 1.0)
            )
        )
        val extensionQuote = QuoteResponseDto(
            viajeId = "trip",
            fraccionRecogida = 0.0,
            fraccionDestino = 1.0,
            desvioRecogidaKm = 0.4,
            desvioDestinoKm = 0.6
        )

        val plan = detailWithBoundaryStops.passengerRoute(extensionQuote, extendedPickup, extendedDropoff)!!
        assertEquals(first.point.lng, plan.origen.lng, 0.0)
        assertEquals(last.point.lng, plan.destino.lng, 0.0)
        assertEquals(
            listOf(extendedPickup.point.lng, -79.845, -79.91, extendedDropoff.point.lng),
            plan.waypoints?.map { it.lng }
        )
    }

    @Test fun handlesMissingGeoJsonAndGeoJsonFallbackWhenStopsMissing() {
        // Sin GeoJSON previo pero con paradas origen/destino: debe armar el recorrido.
        val planFromStopsOnly = detail.copy(rutaOperativaGeoJson = null).passengerRoute(quote, pickup, dropoff)!!
        assertEquals(first.point.lng, planFromStopsOnly.origen.lng, 0.0)
        assertEquals(last.point.lng, planFromStopsOnly.destino.lng, 0.0)

        // Sin GeoJSON ni paradas origen/destino: debe devolver null sin lanzar excepcion.
        val emptyDetail = TripDetailDto(viajeId = "trip", paradas = emptyList(), rutaOperativaGeoJson = null)
        assertNull(emptyDetail.passengerRoute(quote, pickup, dropoff))

        // Sin paradas origen/destino pero con GeoJSON previo: usa extremos del LineString.
        val geoJson = JsonParser.parseString(
            """{"type":"LineString","coordinates":[[-79.84,-6.77],[-79.88,-6.80],[-79.93,-6.83]]}"""
        )
        val detailFromGeoJson = TripDetailDto(viajeId = "trip", paradas = emptyList(), rutaOperativaGeoJson = geoJson)
        val planFromGeoJson = detailFromGeoJson.passengerRoute(quote, pickup, dropoff)!!
        assertEquals(-79.84, planFromGeoJson.origen.lng, 0.0)
        assertEquals(-79.93, planFromGeoJson.destino.lng, 0.0)
        assertEquals(listOf(pickup.point.lng, dropoff.point.lng), planFromGeoJson.waypoints?.map { it.lng })
    }
}
