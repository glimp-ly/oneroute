package com.oneroute.data.remote.bookings

import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.maps.haversineKm
import com.oneroute.core.maps.routePoints
import com.oneroute.data.model.RouteStop
import com.oneroute.data.remote.routes.PointDto
import com.oneroute.data.remote.routes.PreviewRouteRequestDto

/** Replica el orden de paradas del servidor sin modificar el viaje al consultar el detalle. */
internal fun TripDetailDto.passengerRoute(
    quote: QuoteResponseDto,
    pickup: RouteStop,
    dropoff: RouteStop
): PreviewRouteRequestDto? {
    if (quote.viajeId != viajeId || quote.fraccionRecogida !in 0.0..1.0 ||
        quote.fraccionDestino !in 0.0..1.0 || quote.fraccionRecogida >= quote.fraccionDestino) return null
    val line by lazy { rutaOperativaGeoJson.routePoints() }
    fun TripStopDto.point() = MapLatLng(lat, lng)
    fun MapLatLng.dto() = PointDto(lat, lng)
    val origin = paradas.firstOrNull { it.tipo == "origen" }?.point() ?: line.firstOrNull() ?: return null
    val end = paradas.lastOrNull { it.tipo == "destino" }?.point() ?: line.lastOrNull() ?: return null
    val ordered = paradas.filterNot { it.tipo == "origen" || it.tipo == "destino" }.toMutableList()
    ordered += TripStopDto(orden = Int.MAX_VALUE - 1, lat = pickup.point.lat, lng = pickup.point.lng,
        fraccionRuta = quote.fraccionRecogida, desvioKm = quote.desvioRecogidaKm)
    ordered += TripStopDto(orden = Int.MAX_VALUE, lat = dropoff.point.lat, lng = dropoff.point.lng,
        fraccionRuta = quote.fraccionDestino, desvioKm = quote.desvioDestinoKm)
    ordered.sortWith(compareBy<TripStopDto> {
        when {
            it.fraccionRuta <= .001 && it.desvioKm > .05 -> -1
            it.fraccionRuta >= .999 && it.desvioKm > .05 -> 1
            else -> 0
        }
    }.thenBy { it.fraccionRuta }.thenBy { it.orden })
    val stops = mutableListOf<MapLatLng>()
    for (stop in ordered) {
        if (haversineKm(stops.lastOrNull() ?: origin, stop.point()) >= .02) stops += stop.point()
    }
    while (stops.isNotEmpty() && haversineKm(stops.last(), end) < .02) stops.removeAt(stops.lastIndex)
    return PreviewRouteRequestDto(origin.dto(), end.dto(), stops.map { it.dto() }.ifEmpty { null })
}
