package com.oneroute.feature.publish

/**
 * Lugar con coordenadas para armar la ruta del Modulo 2 sin un geocodificador.
 *
 * Las coordenadas son aproximadas al punto de referencia: el backend envia
 * origen y destino a OSRM, que los ajusta a la via transitable mas cercana.
 * En PostGIS y OSRM la longitud va primero; aqui se guardan con nombre para
 * evitar confundir el orden.
 */
data class PublishPlace(
    val name: String,
    val address: String,
    val detail: String,
    val lat: Double,
    val lng: Double
)

/** Puntos de recogida sugeridos en el selector de mapa (origen del viaje). */
val suggestedPickupPlaces: List<PublishPlace> = listOf(
    PublishPlace(
        name = "Plaza de Armas",
        address = "Av. Balta y Elías Aguirre",
        detail = "Cercado de Chiclayo, Lambayeque",
        lat = -6.7714,
        lng = -79.8409
    ),
    PublishPlace(
        name = "Paseo Las Musas",
        address = "Av. Francisco Cabrera",
        detail = "Cercado de Chiclayo, Lambayeque",
        lat = -6.7629,
        lng = -79.8386
    ),
    PublishPlace(
        name = "Óvalo Pinzón",
        address = "Av. Grau y Av. Pinzón",
        detail = "Cercado de Chiclayo, Lambayeque",
        lat = -6.7812,
        lng = -79.8461
    )
)

/** Destinos frecuentes que el conductor puede elegir al crear el viaje. */
val frequentDestinations: List<PublishPlace> = listOf(
    PublishPlace(
        name = "Pimentel",
        address = "Malecón de Pimentel",
        detail = "Pimentel, Chiclayo",
        lat = -6.8370,
        lng = -79.9340
    ),
    PublishPlace(
        name = "Lambayeque",
        address = "Plaza de Armas de Lambayeque",
        detail = "Lambayeque",
        lat = -6.7017,
        lng = -79.9061
    ),
    PublishPlace(
        name = "La Victoria",
        address = "Av. Grau, La Victoria",
        detail = "La Victoria, Chiclayo",
        lat = -6.7896,
        lng = -79.8406
    ),
    PublishPlace(
        name = "José Leonardo Ortiz",
        address = "Av. Venezuela, JLO",
        detail = "José Leonardo Ortiz, Chiclayo",
        lat = -6.7553,
        lng = -79.8358
    )
)

/** Texto que muestra un destino en el campo de destino del borrador. */
fun PublishPlace.draftLabel(): String = "$name ($address)"
