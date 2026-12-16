package com.oneroute.core.maps

import com.google.gson.Gson
import com.google.gson.JsonElement
import com.google.gson.annotations.SerializedName
import com.oneroute.core.network.SharedHttpRuntime
import com.oneroute.data.remote.bookings.LimaPlaceCatalog
import com.oneroute.data.remote.bookings.PointRequestDto
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import okhttp3.Request
import java.net.URLEncoder
import java.util.Locale
import java.util.concurrent.TimeUnit
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.roundToInt
import kotlin.math.sin
import kotlin.math.sqrt

data class MapLatLng(
    val lat: Double,
    val lng: Double
)

/** GeoJSON usa [longitud, latitud]. Nunca unir tramos a través de un punto corrupto. */
fun JsonElement?.routePoints(): List<MapLatLng> {
    val line = this?.takeIf { it.isJsonObject }?.asJsonObject ?: return emptyList()
    if (line["type"]?.takeIf { it.isJsonPrimitive }?.asString != "LineString") return emptyList()
    val coords = line["coordinates"]?.takeIf { it.isJsonArray }?.asJsonArray ?: return emptyList()
    if (coords.size() < 2) return emptyList()
    return coords.map { value ->
        val pair = value.takeIf { it.isJsonArray }?.asJsonArray ?: return emptyList()
        if (pair.size() < 2) return emptyList()
        fun number(index: Int) = pair[index].takeIf { it.isJsonPrimitive && it.asJsonPrimitive.isNumber }?.asDouble
        val lat = number(1)?.takeIf { it in -90.0..90.0 } ?: return emptyList()
        val lng = number(0)?.takeIf { it in -180.0..180.0 } ?: return emptyList()
        MapLatLng(lat, lng)
    }
}

data class MapPin(
    val id: String,
    val label: String,
    val point: MapLatLng,
    val isSelected: Boolean = false
)

data class RoutePreviewResult(
    val points: List<MapLatLng>,
    val distanceKm: Double,
    val durationMin: Int,
    val fromNetwork: Boolean
)

data class GeocodedPlace(
    val displayName: String,
    val shortAddress: String,
    val detail: String,
    val point: MapLatLng
)

object LimaCoordinates {
    val defaultOrigin = MapLatLng(
        LimaPlaceCatalog.defaultOrigin.lat,
        LimaPlaceCatalog.defaultOrigin.lng
    )
    val defaultDestination = MapLatLng(
        LimaPlaceCatalog.defaultDestination.lat,
        LimaPlaceCatalog.defaultDestination.lng
    )

    fun resolve(query: String, fallback: MapLatLng = defaultOrigin): MapLatLng {
        val dto = LimaPlaceCatalog.resolve(
            query = query,
            fallback = PointRequestDto(
                lat = fallback.lat,
                lng = fallback.lng,
                nombre = query.ifBlank { "Lima" }
            )
        )
        return MapLatLng(dto.lat, dto.lng)
    }
}

fun haversineKm(a: MapLatLng, b: MapLatLng): Double {
    val earthRadiusKm = 6371.0
    val dLat = Math.toRadians(b.lat - a.lat)
    val dLng = Math.toRadians(b.lng - a.lng)
    val lat1 = Math.toRadians(a.lat)
    val lat2 = Math.toRadians(b.lat)
    val sinDLat = sin(dLat / 2.0)
    val sinDLng = sin(dLng / 2.0)
    val h = sinDLat * sinDLat + cos(lat1) * cos(lat2) * sinDLng * sinDLng
    return 2.0 * earthRadiusKm * atan2(sqrt(h), sqrt((1.0 - h).coerceAtLeast(0.0)))
}

fun interpolatePointAlongRoute(points: List<MapLatLng>, progress: Float): MapLatLng {
    if (points.isEmpty()) return LimaCoordinates.defaultOrigin
    if (points.size == 1) return points.first()
    val clamped = progress.coerceIn(0f, 1f)
    if (clamped <= 0f) return points.first()
    if (clamped >= 1f) return points.last()

    val segmentLengths = DoubleArray(points.size - 1)
    var totalLength = 0.0
    for (i in 0 until points.size - 1) {
        val len = haversineKm(points[i], points[i + 1])
        segmentLengths[i] = len
        totalLength += len
    }
    if (totalLength <= 0.0) return points.first()

    val target = totalLength * clamped.toDouble()
    var accumulated = 0.0
    for (i in segmentLengths.indices) {
        val segLen = segmentLengths[i]
        if (accumulated + segLen >= target && segLen > 0.0) {
            val ratio = (target - accumulated) / segLen
            val p1 = points[i]
            val p2 = points[i + 1]
            return MapLatLng(
                lat = p1.lat + (p2.lat - p1.lat) * ratio,
                lng = p1.lng + (p2.lng - p1.lng) * ratio
            )
        }
        accumulated += segLen
    }
    return points.last()
}

class BoundedLruCache<K, V>(private val maxEntries: Int) {
    init {
        require(maxEntries > 0) { "maxEntries must be positive" }
    }

    private val map = object : LinkedHashMap<K, V>(16, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<K, V>?): Boolean {
            return size > maxEntries
        }
    }

    @Synchronized
    operator fun get(key: K): V? = map[key]

    @Synchronized
    operator fun set(key: K, value: V) {
        map[key] = value
    }

    @Synchronized
    fun size(): Int = map.size

    @Synchronized
    fun clear() {
        map.clear()
    }
}

class PublicMapsClient(
    private val client: OkHttpClient = defaultHttpClient(),
    osrmBaseUrl: String = "https://router.project-osrm.org",
    nominatimBaseUrl: String = "https://nominatim.openstreetmap.org",
    private val gson: Gson = SharedHttpRuntime.sharedGson
) {
    private val osrmBase = osrmBaseUrl.trimEnd('/')
    private val nominatimBase = nominatimBaseUrl.trimEnd('/')

    private val routeCache = BoundedLruCache<String, RoutePreviewResult>(48)
    private val reverseCache = BoundedLruCache<String, GeocodedPlace>(64)
    private val searchCache = BoundedLruCache<String, GeocodedPlace>(64)

    suspend fun fetchRoute(origin: MapLatLng, destination: MapLatLng): RoutePreviewResult {
        val key = "${coordKey(origin)}->${coordKey(destination)}"
        routeCache[key]?.let { return it }

        val networkResult = withContext(Dispatchers.IO) {
            runCatching {
                val url = String.format(
                    Locale.US,
                    "%s/route/v1/driving/%.6f,%.6f;%.6f,%.6f?overview=full&geometries=geojson",
                    osrmBase,
                    origin.lng,
                    origin.lat,
                    destination.lng,
                    destination.lat
                )
                val request = Request.Builder().url(url).get().build()
                client.newCall(request).execute().use { response ->
                    if (!response.isSuccessful) return@runCatching null
                    val body = response.body?.string() ?: return@runCatching null
                    val parsed = gson.fromJson(body, OsrmRouteResponse::class.java)
                    val firstRoute = parsed?.routes?.firstOrNull() ?: return@runCatching null
                    val coords = firstRoute.geometry?.coordinates.orEmpty()
                        .mapNotNull { pair ->
                            if (pair.size >= 2) MapLatLng(lat = pair[1], lng = pair[0]) else null
                        }
                    if (coords.size < 2) return@runCatching null
                    val distanceKm = ((firstRoute.distanceMeters / 1000.0) * 10.0).roundToInt() / 10.0
                    val durationMin = (firstRoute.durationSeconds / 60.0).roundToInt().coerceAtLeast(1)
                    RoutePreviewResult(
                        points = coords,
                        distanceKm = distanceKm.coerceAtLeast(0.1),
                        durationMin = durationMin,
                        fromNetwork = true
                    )
                }
            }.getOrNull()
        }

        if (networkResult != null) {
            routeCache[key] = networkResult
            return networkResult
        }

        return haversineFallback(origin, destination)
    }

    suspend fun reverseGeocode(point: MapLatLng): GeocodedPlace? {
        val key = coordKey(point)
        reverseCache[key]?.let { return it }

        val place = withContext(Dispatchers.IO) {
            runCatching {
                val url = String.format(
                    Locale.US,
                    "%s/reverse?format=jsonv2&lat=%.6f&lon=%.6f&accept-language=es",
                    nominatimBase,
                    point.lat,
                    point.lng
                )
                val request = Request.Builder().url(url).get().build()
                client.newCall(request).execute().use { response ->
                    if (!response.isSuccessful) return@runCatching null
                    val body = response.body?.string() ?: return@runCatching null
                    val parsed = gson.fromJson(body, NominatimReverseResponse::class.java) ?: return@runCatching null
                    toGeocodedPlace(
                        displayName = parsed.displayName,
                        name = parsed.name,
                        address = parsed.address,
                        fallbackPoint = point
                    )
                }
            }.getOrNull()
        }

        if (place != null) {
            reverseCache[key] = place
        }
        return place
    }

    suspend fun searchPlace(query: String): GeocodedPlace? {
        val clean = query.trim()
        if (clean.isEmpty()) return null
        val key = clean.lowercase(Locale.ROOT)
        searchCache[key]?.let { return it }

        val place = withContext(Dispatchers.IO) {
            runCatching {
                val encoded = URLEncoder.encode(clean, "UTF-8")
                val url = "$nominatimBase/search?format=jsonv2&q=$encoded&countrycodes=pe&limit=1&addressdetails=1&accept-language=es"
                val request = Request.Builder().url(url).get().build()
                client.newCall(request).execute().use { response ->
                    if (!response.isSuccessful) return@runCatching null
                    val body = response.body?.string() ?: return@runCatching null
                    val items = gson.fromJson(body, Array<NominatimSearchItem>::class.java) ?: return@runCatching null
                    val first = items.firstOrNull() ?: return@runCatching null
                    val lat = first.lat?.toDoubleOrNull() ?: return@runCatching null
                    val lon = first.lon?.toDoubleOrNull() ?: return@runCatching null
                    toGeocodedPlace(
                        displayName = first.displayName,
                        name = first.name,
                        address = first.address,
                        fallbackPoint = MapLatLng(lat, lon)
                    )
                }
            }.getOrNull()
        }

        if (place != null) {
            searchCache[key] = place
        }
        return place
    }

    private fun haversineFallback(origin: MapLatLng, destination: MapLatLng): RoutePreviewResult {
        val straightKm = haversineKm(origin, destination)
        val estimatedKm = (((straightKm * 1.25).coerceAtLeast(0.5)) * 10.0).roundToInt() / 10.0
        val estimatedMin = ((estimatedKm / 24.0) * 60.0).roundToInt().coerceAtLeast(3)
        val midpoint = MapLatLng(
            lat = (origin.lat + destination.lat) / 2.0,
            lng = (origin.lng + destination.lng) / 2.0
        )
        return RoutePreviewResult(
            points = listOf(origin, midpoint, destination),
            distanceKm = estimatedKm,
            durationMin = estimatedMin,
            fromNetwork = false
        )
    }

    private fun toGeocodedPlace(
        displayName: String?,
        name: String?,
        address: NominatimAddress?,
        fallbackPoint: MapLatLng
    ): GeocodedPlace? {
        val full = displayName?.trim().orEmpty()
        if (full.isEmpty() && name.isNullOrBlank()) return null

        val road = address?.road?.trim().orEmpty()
        val house = address?.houseNumber?.trim().orEmpty()
        val shortAddress = when {
            road.isNotEmpty() && house.isNotEmpty() -> "$road $house"
            road.isNotEmpty() -> road
            !name.isNullOrBlank() -> name.trim()
            else -> full.substringBefore(',').trim()
        }

        val district = listOfNotNull(
            address?.neighbourhood?.takeIf { it.isNotBlank() },
            address?.suburb?.takeIf { it.isNotBlank() },
            address?.cityDistrict?.takeIf { it.isNotBlank() },
            address?.city?.takeIf { it.isNotBlank() } ?: address?.state?.takeIf { it.isNotBlank() }
        ).distinct().take(2).joinToString(", ")

        val detail = district.ifBlank {
            full.split(',').drop(1).take(2).joinToString(", ") { it.trim() }.ifBlank { "Lima, Peru" }
        }

        return GeocodedPlace(
            displayName = full.ifBlank { shortAddress },
            shortAddress = shortAddress,
            detail = detail,
            point = fallbackPoint
        )
    }

    private fun coordKey(point: MapLatLng): String =
        String.format(Locale.US, "%.6f,%.6f", point.lat, point.lng)

    companion object {
        val shared: PublicMapsClient by lazy { PublicMapsClient() }

        private fun defaultHttpClient(): OkHttpClient = SharedHttpRuntime.baseOkHttpClient.newBuilder()
            .connectTimeout(6, TimeUnit.SECONDS)
            .readTimeout(6, TimeUnit.SECONDS)
            .addInterceptor { chain ->
                val req = chain.request().newBuilder()
                    .header("User-Agent", "OneRouteAndroid/1.0 (https://oneroute.pe)")
                    .build()
                chain.proceed(req)
            }
            .build()
    }
}

private data class OsrmRouteResponse(
    val routes: List<OsrmRouteItem>?
)

private data class OsrmRouteItem(
    val geometry: OsrmGeometry?,
    @SerializedName("distance") val distanceMeters: Double,
    @SerializedName("duration") val durationSeconds: Double
)

private data class OsrmGeometry(
    val coordinates: List<List<Double>>?
)

private data class NominatimReverseResponse(
    @SerializedName("display_name") val displayName: String?,
    val name: String?,
    val address: NominatimAddress?
)

private data class NominatimSearchItem(
    val lat: String?,
    val lon: String?,
    @SerializedName("display_name") val displayName: String?,
    val name: String?,
    val address: NominatimAddress?
)

private data class NominatimAddress(
    val road: String?,
    @SerializedName("house_number") val houseNumber: String?,
    val neighbourhood: String?,
    val suburb: String?,
    @SerializedName("city_district") val cityDistrict: String?,
    val city: String?,
    val state: String?
)
