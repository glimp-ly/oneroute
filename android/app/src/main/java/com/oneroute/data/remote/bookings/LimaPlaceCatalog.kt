package com.oneroute.data.remote.bookings

/**
 * Resolves known Lima reference points into WGS84 coordinates so spatial
 * search, segment quoting, and pickup/destination edits work seamlessly.
 */
object LimaPlaceCatalog {
    data class NamedPlace(
        val keywords: List<String>,
        val label: String,
        val lat: Double,
        val lng: Double
    )

    val defaultOrigin = PointRequestDto(
        lat = -12.1191,
        lng = -77.0290,
        nombre = "Ovalo de Miraflores"
    )

    val defaultDestination = PointRequestDto(
        lat = -12.0942,
        lng = -77.0365,
        nombre = "Centro Empresarial San Isidro"
    )

    private val places = listOf(
        NamedPlace(listOf("chiclayo"), "Plaza de Armas, Chiclayo", -6.7714, -79.8409),
        NamedPlace(listOf("pimentel"), "Malecón de Pimentel", -6.8370, -79.9340),
        NamedPlace(listOf("miraflores", "ovalo", "kennedy", "mi ubicacion"), "Ovalo de Miraflores", -12.1191, -77.0290),
        NamedPlace(listOf("arequipa", "cdra. 35", "cdra 35", "petit thouars"), "Av. Arequipa cdra. 35", -12.1060, -77.0320),
        NamedPlace(listOf("san isidro", "centro empresarial", "canaval"), "Centro Empresarial San Isidro", -12.0942, -77.0365),
        NamedPlace(listOf("higuereta", "surco", "benavides"), "Ovalo Higuereta", -12.1292, -77.0110),
        NamedPlace(listOf("rivera navarrete", "javier prado"), "Av. Rivera Navarrete", -12.0955, -77.0272),
        NamedPlace(listOf("larcomar", "armendariz"), "Larcomar, Miraflores", -12.1319, -77.0303),
        NamedPlace(listOf("barranco", "bolognesi"), "Plaza Barranco", -12.1490, -77.0218),
        NamedPlace(listOf("san miguel", "marina"), "Plaza San Miguel", -12.0772, -77.0819),
        NamedPlace(listOf("jockey", "monte"), "Jockey Plaza", -12.0858, -76.9762),
        NamedPlace(listOf("centro civico", "lima centro", "real plaza"), "Centro Civico de Lima", -12.0566, -77.0372)
    )

    fun resolveOrNull(query: String): PointRequestDto? {
        val clean = query.trim()
        if (clean.isEmpty()) return null
        val lower = clean.lowercase()
        val matched = places.firstOrNull { place ->
            place.keywords.any { kw -> lower.contains(kw) }
        } ?: return null
        return PointRequestDto(lat = matched.lat, lng = matched.lng, nombre = clean)
    }

    fun resolve(query: String, fallback: PointRequestDto): PointRequestDto {
        val clean = query.trim()
        if (clean.isEmpty()) return fallback
        return resolveOrNull(clean) ?: fallback.copy(nombre = clean)
    }
}
