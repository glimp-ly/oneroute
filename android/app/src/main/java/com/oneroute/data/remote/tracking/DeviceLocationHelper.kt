package com.oneroute.data.remote.tracking

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.location.Location
import android.location.LocationManager
import android.os.Build
import android.os.CancellationSignal
import android.os.SystemClock
import androidx.core.content.ContextCompat
import androidx.core.location.LocationManagerCompat
import com.google.android.gms.location.CurrentLocationRequest
import com.google.android.gms.location.LocationServices
import com.google.android.gms.location.Priority
import com.google.android.gms.tasks.CancellationTokenSource
import com.google.android.gms.tasks.Task
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull
import kotlin.coroutines.resume

private const val MAX_FIX_AGE_NANOS = 30_000_000_000L
private const val PLATFORM_PROVIDER_TIMEOUT_MS = 2_500L

internal fun platformLocationProviders(
    precise: Boolean,
    sdkInt: Int = Build.VERSION.SDK_INT,
    isProviderEnabled: (String) -> Boolean
): List<String> = buildList {
    if (precise && isProviderEnabled(LocationManager.GPS_PROVIDER)) {
        add(LocationManager.GPS_PROVIDER)
    }
    if (sdkInt >= Build.VERSION_CODES.S && isProviderEnabled(LocationManager.FUSED_PROVIDER)) {
        add(LocationManager.FUSED_PROVIDER)
    }
    if (isProviderEnabled(LocationManager.NETWORK_PROVIDER)) {
        add(LocationManager.NETWORK_PROVIDER)
    }
}

internal suspend fun resolvePlatformLocation(
    providers: List<String>,
    fetchCurrent: suspend (String) -> Pair<Double, Double>?,
    fetchLastKnown: (String) -> Pair<Double, Double>?
): Pair<Double, Double>? {
    for (provider in providers) {
        val current = fetchCurrent(provider)
        if (current != null) return current
        val lastKnown = fetchLastKnown(provider)
        if (lastKnown != null) return lastKnown
    }
    return null
}

internal fun freshCoordinates(lat: Double, lng: Double, measuredAt: Long, now: Long): Pair<Double, Double>? {
    if (measuredAt <= 0 || now - measuredAt !in 0L..MAX_FIX_AGE_NANOS) return null
    if (lat !in -90.0..90.0 || lng !in -180.0..180.0 || (lat == 0.0 && lng == 0.0)) return null
    return lat to lng
}

private fun Location.freshCoordinates() =
    freshCoordinates(latitude, longitude, elapsedRealtimeNanos, SystemClock.elapsedRealtimeNanos())

object DeviceLocationHelper {
    fun hasPreciseLocation(context: Context): Boolean = ContextCompat.checkSelfPermission(
        context, Manifest.permission.ACCESS_FINE_LOCATION
    ) == PackageManager.PERMISSION_GRANTED

    fun hasLocationPermission(context: Context): Boolean = hasPreciseLocation(context) ||
        ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_COARSE_LOCATION) ==
            PackageManager.PERMISSION_GRANTED

    fun isLocationEnabled(context: Context): Boolean =
        context.getSystemService(LocationManager::class.java)?.let { LocationManagerCompat.isLocationEnabled(it) } == true

    // Solo la selección explícita en el mapa pide alta precisión. El seguimiento conserva su consumo habitual.
    @SuppressLint("MissingPermission")
    suspend fun getFreshLocation(context: Context, forPicker: Boolean = false): Pair<Double, Double>? {
        if (!hasLocationPermission(context) || !isLocationEnabled(context)) return null
        val app = context.applicationContext ?: context
        return try {
            val precise = forPicker && hasPreciseLocation(app)
            val request = CurrentLocationRequest.Builder()
                .setPriority(if (precise) Priority.PRIORITY_HIGH_ACCURACY else Priority.PRIORITY_BALANCED_POWER_ACCURACY)
                .setMaxUpdateAgeMillis(if (forPicker) 5_000L else 15_000L)
                .setDurationMillis(if (forPicker) 5_000L else 7_000L)
                .build()
            val client = LocationServices.getFusedLocationProviderClient(app)
            val current = withTimeoutOrNull(if (forPicker) 5_500L else 7_500L) {
                val token = CancellationTokenSource()
                client.getCurrentLocation(request, token.token).awaitLocation(token)?.freshCoordinates()
            }
            current ?: withTimeoutOrNull(1_000L) { client.lastLocation.awaitLocation()?.freshCoordinates() }
                ?: if (forPicker) platformLocation(app, precise) else null
        } catch (_: SecurityException) {
            null
        }
    }

    // Alternativa para dispositivos que no tienen Google Play Services disponible.
    @SuppressLint("MissingPermission")
    private suspend fun platformLocation(context: Context, precise: Boolean): Pair<Double, Double>? {
        val manager = context.getSystemService(LocationManager::class.java) ?: return null
        val providers = platformLocationProviders(precise) { provider ->
            try {
                manager.isProviderEnabled(provider)
            } catch (_: IllegalArgumentException) {
                false
            }
        }
        if (providers.isEmpty()) return null
        return resolvePlatformLocation(
            providers = providers,
            fetchCurrent = { provider ->
                currentLocationFromProvider(context, manager, provider, PLATFORM_PROVIDER_TIMEOUT_MS)
            },
            fetchLastKnown = { provider ->
                lastKnownFromProvider(manager, provider)
            }
        )
    }

    @SuppressLint("MissingPermission")
    private suspend fun currentLocationFromProvider(
        context: Context,
        manager: LocationManager,
        provider: String,
        timeoutMs: Long
    ): Pair<Double, Double>? = withTimeoutOrNull(timeoutMs) {
        suspendCancellableCoroutine { continuation ->
            val signal = CancellationSignal()
            continuation.invokeOnCancellation { signal.cancel() }
            try {
                LocationManagerCompat.getCurrentLocation(
                    manager,
                    provider,
                    signal,
                    ContextCompat.getMainExecutor(context)
                ) { location ->
                    if (continuation.isActive) continuation.resume(location?.freshCoordinates())
                }
            } catch (_: SecurityException) {
                if (continuation.isActive) continuation.resume(null)
            } catch (_: IllegalArgumentException) {
                if (continuation.isActive) continuation.resume(null)
            }
        }
    }

    @SuppressLint("MissingPermission")
    private fun lastKnownFromProvider(manager: LocationManager, provider: String): Pair<Double, Double>? =
        try {
            manager.getLastKnownLocation(provider)?.freshCoordinates()
        } catch (_: SecurityException) {
            null
        } catch (_: IllegalArgumentException) {
            null
        }

    private suspend fun Task<out Location?>.awaitLocation(token: CancellationTokenSource? = null): Location? =
        suspendCancellableCoroutine { continuation ->
            continuation.invokeOnCancellation { token?.cancel() }
            addOnCompleteListener { task ->
                if (continuation.isActive) continuation.resume(if (task.isSuccessful) task.result else null)
            }
        }

    @SuppressLint("MissingPermission")
    suspend fun getLastLocation(context: Context): Pair<Double, Double>? {
        if (!hasLocationPermission(context)) return null
        return try {
            val client = LocationServices.getFusedLocationProviderClient(context.applicationContext)
            client.lastLocation.awaitLocation()?.let { it.latitude to it.longitude }
        } catch (_: SecurityException) {
            null
        }
    }
}
