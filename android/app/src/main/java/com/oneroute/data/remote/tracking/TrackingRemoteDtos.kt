package com.oneroute.data.remote.tracking

import com.google.gson.annotations.SerializedName
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.UUID

private val limaZone: ZoneId = ZoneId.of("America/Lima")

/** ISO-8601 con offset de America/Lima, por ejemplo 2026-12-04T15:30:00-05:00. */
fun isoNowInLima(): String =
    OffsetDateTime.now(limaZone).format(DateTimeFormatter.ISO_OFFSET_DATE_TIME)

/** Identificador de idempotencia para reintentos offline (GPS y calificaciones). */
fun newClientEventId(): String = UUID.randomUUID().toString()

/**
 * Punto GPS enviado al backend. client_event_id y registrado_at se generan por
 * defecto en el cliente para que los lotes offline sean idempotentes.
 */
data class GpsPointDto(
    @SerializedName("client_event_id") val clientEventId: String = newClientEventId(),
    @SerializedName("lat") val lat: Double,
    @SerializedName("lng") val lng: Double,
    @SerializedName("precision_metros") val precisionMetros: Double? = null,
    @SerializedName("velocidad_kmh") val velocidadKmh: Double? = null,
    @SerializedName("rumbo") val rumbo: Double? = null,
    @SerializedName("nivel_bateria") val nivelBateria: Int? = null,
    @SerializedName("es_sincronizacion_offline") val esSincronizacionOffline: Boolean? = null,
    @SerializedName("registrado_at") val registradoAt: String = isoNowInLima()
)

data class SendGpsRequestDto(
    @SerializedName("puntos") val puntos: List<GpsPointDto>
)

data class ExtendWaitRequestDto(
    @SerializedName("minutos_extra") val minutosExtra: Int
)

data class NoShowRequestDto(
    @SerializedName("observaciones") val observaciones: String
)

/** Punto simple (solo lat/lng) esperado por early-finish. */
data class EarlyFinishPointDto(
    @SerializedName("lat") val lat: Double,
    @SerializedName("lng") val lng: Double
)

data class EarlyFinishRequestDto(
    @SerializedName("punto") val punto: EarlyFinishPointDto,
    @SerializedName("descripcion") val descripcion: String
)

data class CancelReservationRequestDto(
    @SerializedName("motivo") val motivo: String
)

data class CreateTrackingLinkRequestDto(
    /** Null omite el campo y el backend aplica su vigencia por defecto. */
    @SerializedName("minutos_vigencia") val minutosVigencia: Int? = null
)

data class RateReservationRequestDto(
    @SerializedName("puntuacion") val puntuacion: Int,
    @SerializedName("etiquetas") val etiquetas: List<String> = emptyList(),
    @SerializedName("comentario") val comentario: String? = null,
    @SerializedName("es_anonima") val esAnonima: Boolean = false,
    @SerializedName("propina_monto") val propinaMonto: Double? = null,
    @SerializedName("propina_metodo") val propinaMetodo: String? = null,
    @SerializedName("client_event_id") val clientEventId: String = newClientEventId()
)

data class StartTripResponseDto(
    @SerializedName("viaje_id") val viajeId: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("iniciado_at") val iniciadoAt: String? = null
)

data class LastGpsLocationDto(
    @SerializedName("lat") val lat: Double = 0.0,
    @SerializedName("lng") val lng: Double = 0.0,
    @SerializedName("fraccion_avance") val fraccionAvance: Double = 0.0,
    @SerializedName("registrado_at") val registradoAt: String? = null
)

data class GpsBatchResponseDto(
    @SerializedName("recibidos") val recibidos: Int = 0,
    @SerializedName("insertados") val insertados: Int = 0,
    @SerializedName("duplicados") val duplicados: Int = 0,
    @SerializedName("ultima_ubicacion") val ultimaUbicacion: LastGpsLocationDto? = null,
    @SerializedName("gps_confiable") val gpsConfiable: Boolean = false
)

/** Ultima posicion confirmada por el servidor, lista para reflejarse en AppState. */
data class GpsSnapshot(
    val lat: Double,
    val lng: Double,
    val fraccionAvance: Double,
    val gpsConfiable: Boolean,
    val registradoAt: String? = null
)

fun GpsBatchResponseDto.toSnapshot(): GpsSnapshot? = ultimaUbicacion?.let {
    GpsSnapshot(
        lat = it.lat,
        lng = it.lng,
        fraccionAvance = it.fraccionAvance,
        gpsConfiable = gpsConfiable,
        registradoAt = it.registradoAt
    )
}

data class CompleteTripResponseDto(
    @SerializedName("viaje_id") val viajeId: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("finalizado_at") val finalizadoAt: String? = null,
    @SerializedName("reservas_completadas") val reservasCompletadas: Int = 0
)

data class ArrivalResponseDto(
    @SerializedName("reserva_id") val reservaId: String = "",
    @SerializedName("llegada_conductor_at") val llegadaConductorAt: String? = null,
    @SerializedName("vencimiento_espera_at") val vencimientoEsperaAt: String? = null,
    @SerializedName("espera_minutos") val esperaMinutos: Int = 5
)

data class NoShowResponseDto(
    @SerializedName("reserva_id") val reservaId: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("marcado_at") val marcadoAt: String? = null,
    @SerializedName("sin_cobro_digital") val sinCobroDigital: Boolean = true
)

data class BoardResponseDto(
    @SerializedName("reserva_id") val reservaId: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("recogido_at") val recogidoAt: String? = null,
    @SerializedName("pago_id") val pagoId: String? = null,
    @SerializedName("estado_pago") val estadoPago: String = "",
    @SerializedName("monto_total") val montoTotal: Double = 0.0,
    @SerializedName("moneda") val moneda: String = "PEN"
)

data class EarlyFinishResponseDto(
    @SerializedName("reserva_id") val reservaId: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("distancia_real_km") val distanciaRealKm: Double = 0.0,
    @SerializedName("precio_nuevo") val precioNuevo: Double = 0.0,
    @SerializedName("diferencia") val diferencia: Double = 0.0,
    @SerializedName("credito_pasajero") val creditoPasajero: Double = 0.0,
    @SerializedName("moneda") val moneda: String = "PEN"
)

data class CancelReservationResponseDto(
    @SerializedName("reserva_id") val reservaId: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("distancia_conductor_km") val distanciaConductorKm: Double = 0.0,
    @SerializedName("porcentaje_reembolso") val porcentajeReembolso: Double = 0.0,
    @SerializedName("importe_reembolso") val importeReembolso: Double = 0.0,
    @SerializedName("reembolsado") val reembolsado: Boolean = false
)

data class TrackingLinkResponseDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("url") val url: String = "",
    @SerializedName("token") val token: String = "",
    @SerializedName("expira_at") val expiraAt: String? = null,
    @SerializedName("activo") val activo: Boolean = true
)

data class RevokeTrackingLinkResponseDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("url") val url: String = "",
    @SerializedName("token") val token: String = "",
    @SerializedName("expira_at") val expiraAt: String? = null,
    @SerializedName("revocado_at") val revocadoAt: String? = null,
    @SerializedName("activo") val activo: Boolean = false
)

data class PublicTrackingResponseDto(
    @SerializedName("viaje_id") val viajeId: String = "",
    @SerializedName("codigo") val codigo: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("lat") val lat: Double = 0.0,
    @SerializedName("lng") val lng: Double = 0.0,
    @SerializedName("fraccion_avance") val fraccionAvance: Double = 0.0,
    @SerializedName("gps_confiable") val gpsConfiable: Boolean = false,
    @SerializedName("actualizado_at") val actualizadoAt: String? = null,
    @SerializedName("activo") val activo: Boolean = true
)

data class RateReservationResponseDto(
    @SerializedName("calificacion_id") val calificacionId: String = "",
    @SerializedName("publicada") val publicada: Boolean = false,
    @SerializedName("publicar_at") val publicarAt: String? = null,
    @SerializedName("propina_pago_id") val propinaPagoId: String? = null,
    @SerializedName("estado") val estado: String = ""
)
