package com.oneroute.data.remote.routes

import com.google.gson.JsonElement
import com.google.gson.annotations.SerializedName

/*
 * DTOs del Modulo 2 (routes_trips). Cada campo replica exactamente el nombre
 * JSON en snake_case de backend/internal/modules/routes_trips/dto.go: el backend
 * decodifica con DisallowUnknownFields, asi que un campo de mas se rechaza.
 * Los opcionales van como nullables porque el Gson compartido omite los null.
 */

// ---------- Rutas ----------

data class PointDto(
    @SerializedName("lat") val lat: Double,
    @SerializedName("lng") val lng: Double,
    @SerializedName("nombre") val nombre: String? = null
)

data class PreviewRouteRequestDto(
    @SerializedName("origen") val origen: PointDto,
    @SerializedName("destino") val destino: PointDto,
    @SerializedName("waypoints") val waypoints: List<PointDto>? = null
)

data class PreviewRouteResponseDto(
    @SerializedName("geojson") val geojson: JsonElement? = null,
    @SerializedName("distancia_km") val distanciaKm: Double = 0.0,
    @SerializedName("duracion_min") val duracionMin: Int = 0
)

data class CreateRouteRequestDto(
    @SerializedName("nombre") val nombre: String,
    @SerializedName("descripcion") val descripcion: String? = null,
    @SerializedName("origen") val origen: PointDto,
    @SerializedName("destino") val destino: PointDto,
    @SerializedName("paradas") val paradas: List<PointDto>? = null
)

data class RoutePointDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("orden") val orden: Int = 0,
    @SerializedName("nombre") val nombre: String? = null,
    @SerializedName("tipo") val tipo: String = "",
    @SerializedName("fraccion_ruta") val fraccionRuta: Double = 0.0,
    @SerializedName("distancia_acumulada_km") val distanciaAcumuladaKm: Double = 0.0
)

data class CreateRouteResponseDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("nombre") val nombre: String = "",
    @SerializedName("origen_nombre") val origenNombre: String = "",
    @SerializedName("destino_nombre") val destinoNombre: String = "",
    @SerializedName("distancia_km") val distanciaKm: Double = 0.0,
    @SerializedName("duracion_min") val duracionMin: Int = 0,
    @SerializedName("puntos") val puntos: List<RoutePointDto> = emptyList(),
    @SerializedName("geojson") val geojson: JsonElement? = null,
    @SerializedName("created_at") val createdAt: String = ""
)

data class RouteSummaryDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("nombre") val nombre: String = "",
    @SerializedName("descripcion") val descripcion: String? = null,
    @SerializedName("origen_nombre") val origenNombre: String = "",
    @SerializedName("destino_nombre") val destinoNombre: String = "",
    @SerializedName("distancia_km") val distanciaKm: Double = 0.0,
    @SerializedName("total_puntos") val totalPuntos: Int = 0,
    @SerializedName("created_at") val createdAt: String = ""
)

// ---------- Viajes ----------

data class CreateTripRequestDto(
    @SerializedName("ruta_id") val rutaId: String,
    @SerializedName("vehiculo_id") val vehiculoId: String,
    @SerializedName("salida_programada_at") val salidaProgramadaAt: String? = null,
    @SerializedName("salida_inmediata") val salidaInmediata: Boolean = false,
    @SerializedName("ubicacion_conductor") val ubicacionConductor: PointDto? = null,
    @SerializedName("capacidad_total") val capacidadTotal: Int,
    @SerializedName("tipo_tarifa") val tipoTarifa: String,
    @SerializedName("precio_asiento_completo") val precioAsientoCompleto: Double? = null,
    @SerializedName("tarifa_km") val tarifaKm: Double? = null,
    @SerializedName("desvio_maximo_km") val desvioMaximoKm: Double? = null,
    @SerializedName("equipaje_permitido") val equipajePermitido: String? = null,
    @SerializedName("reglas_abordo") val reglasAbordo: List<String>? = null,
    @SerializedName("acepta_reservas") val aceptaReservas: Boolean? = null,
    @SerializedName("aceptacion_automatica") val aceptacionAutomatica: Boolean? = null,
    @SerializedName("observaciones") val observaciones: String? = null
)

data class CreateTripResponseDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("codigo") val codigo: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("ruta_id") val rutaId: String = "",
    @SerializedName("vehiculo_id") val vehiculoId: String = "",
    @SerializedName("salida_programada_at") val salidaProgramadaAt: String = "",
    @SerializedName("capacidad_total") val capacidadTotal: Int = 0,
    @SerializedName("tipo_tarifa") val tipoTarifa: String = "",
    @SerializedName("precio_asiento_completo") val precioAsientoCompleto: Double? = null,
    @SerializedName("tarifa_km") val tarifaKm: Double = 0.0,
    @SerializedName("desvio_maximo_km") val desvioMaximoKm: Double = 0.0,
    @SerializedName("distancia_operativa_km") val distanciaOperativaKm: Double = 0.0,
    @SerializedName("acepta_reservas") val aceptaReservas: Boolean = true,
    @SerializedName("aceptacion_automatica") val aceptacionAutomatica: Boolean = false,
    @SerializedName("total_paradas") val totalParadas: Int = 0,
    @SerializedName("created_at") val createdAt: String = ""
)

data class DriverTripDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("codigo") val codigo: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("ruta_id") val rutaId: String = "",
    @SerializedName("ruta_nombre") val rutaNombre: String = "",
    @SerializedName("origen_nombre") val origenNombre: String = "",
    @SerializedName("destino_nombre") val destinoNombre: String = "",
    @SerializedName("salida_programada_at") val salidaProgramadaAt: String = "",
    @SerializedName("inicio_real_at") val inicioRealAt: String? = null,
    @SerializedName("conductor_lat") val conductorLat: Double? = null,
    @SerializedName("conductor_lng") val conductorLng: Double? = null,
    @SerializedName("origen_lat") val origenLat: Double? = null,
    @SerializedName("origen_lng") val origenLng: Double? = null,
    @SerializedName("destino_lat") val destinoLat: Double? = null,
    @SerializedName("destino_lng") val destinoLng: Double? = null,
    @SerializedName("capacidad_total") val capacidadTotal: Int = 0,
    @SerializedName("asientos_ocupados") val asientosOcupados: Int = 0,
    @SerializedName("asientos_disponibles") val asientosDisponibles: Int = 0,
    @SerializedName("tipo_tarifa") val tipoTarifa: String = "",
    @SerializedName("precio_asiento_completo") val precioAsientoCompleto: Double? = null,
    @SerializedName("tarifa_km") val tarifaKm: Double = 0.0,
    @SerializedName("distancia_operativa_km") val distanciaOperativaKm: Double = 0.0,
    @SerializedName("acepta_reservas") val aceptaReservas: Boolean = true,
    @SerializedName("aceptacion_automatica") val aceptacionAutomatica: Boolean = false,
    @SerializedName("gps_confiable") val gpsConfiable: Boolean = false,
    @SerializedName("solicitudes_pendientes") val solicitudesPendientes: Int = 0,
    @SerializedName("created_at") val createdAt: String = ""
)

data class ToggleAcceptingRequestDto(
    @SerializedName("acepta_reservas") val aceptaReservas: Boolean? = null,
    @SerializedName("aceptacion_automatica") val aceptacionAutomatica: Boolean? = null
)

data class ToggleAcceptingResponseDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("codigo") val codigo: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("acepta_reservas") val aceptaReservas: Boolean = true,
    @SerializedName("aceptacion_automatica") val aceptacionAutomatica: Boolean = false
)

data class CancelTripRequestDto(
    @SerializedName("motivo") val motivo: String
)

data class CancelTripResponseDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("codigo") val codigo: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("motivo_cancelacion") val motivoCancelacion: String = "",
    @SerializedName("cancelado_at") val canceladoAt: String = "",
    @SerializedName("reservas_canceladas") val reservasCanceladas: Int = 0,
    @SerializedName("reembolsos_procesados") val reembolsosProcesados: Int = 0,
    @SerializedName("monto_reembolsado") val montoReembolsado: Double = 0.0
)

// ---------- Solicitudes ----------

data class PendingRequestDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("pasajero_id") val pasajeroId: String = "",
    @SerializedName("pasajero_nombre") val pasajeroNombre: String = "",
    @SerializedName("asientos_solicitados") val asientosSolicitados: Int = 1,
    @SerializedName("metodo_pago") val metodoPago: String = "efectivo",
    @SerializedName("nombre_recogida") val nombreRecogida: String? = null,
    @SerializedName("nombre_destino") val nombreDestino: String? = null,
    @SerializedName("intentos_consumidos") val intentosConsumidos: Int = 0,
    @SerializedName("expira_at") val expiraAt: String? = null,
    @SerializedName("segundos_restantes") val segundosRestantes: Int = 0,
    @SerializedName("created_at") val createdAt: String = ""
)

data class AcceptRequestResponseDto(
    @SerializedName("reserva_id") val reservaId: String = "",
    @SerializedName("codigo") val codigo: String = "",
    @SerializedName("solicitud_id") val solicitudId: String = "",
    @SerializedName("viaje_id") val viajeId: String = "",
    @SerializedName("pasajero_id") val pasajeroId: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("asientos_reservados") val asientosReservados: Int = 0,
    @SerializedName("precio_total") val precioTotal: Double = 0.0,
    @SerializedName("hold_expira_at") val holdExpiraAt: String = "",
    @SerializedName("segundos_restantes") val segundosRestantes: Int = 0
)

data class RejectRequestRequestDto(
    @SerializedName("motivo") val motivo: String
)

data class RejectRequestResponseDto(
    @SerializedName("solicitud_id") val solicitudId: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("motivo") val motivo: String = ""
)

// ---------- Vehiculo del conductor (lectura de GET driver/status, Modulo 1) ----------

/*
 * Solo se leen los campos que necesita la publicacion. Es una respuesta (no un
 * request), asi que los campos que el backend agregue despues se ignoran.
 */
data class DriverVehiclesStatusDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("vehiculos") val vehiculos: List<DriverVehicleDto> = emptyList()
)

data class DriverVehicleDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("placa") val placa: String = "",
    @SerializedName("marca") val marca: String = "",
    @SerializedName("modelo") val modelo: String = "",
    @SerializedName("anio") val anio: Int? = null,
    @SerializedName("color") val color: String? = null,
    @SerializedName("capacidad_pasajeros") val capacidadPasajeros: Int = 0,
    @SerializedName("estado") val estado: String = ""
)

// ---------- Solicitudes de ruta publicadas por pasajeros (route_requests_dto.go) ----------

data class CreatePassengerRouteRequestDto(
    @SerializedName("origen") val origen: PointDto,
    @SerializedName("destino") val destino: PointDto,
    @SerializedName("asientos") val asientos: Int = 1,
    @SerializedName("metodo_pago") val metodoPago: String = "efectivo",
    @SerializedName("desvio_maximo_km") val desvioMaximoKm: Double? = null,
    @SerializedName("punto_modificacion") val puntoModificacion: PointDto? = null,
    @SerializedName("salida_deseada_at") val salidaDeseadaAt: String? = null,
    @SerializedName("observaciones") val observaciones: String? = null
)

data class JoinRouteRequestDto(
    @SerializedName("asientos") val asientos: Int = 1,
    @SerializedName("metodo_pago") val metodoPago: String = "efectivo",
    @SerializedName("punto_recogida") val puntoRecogida: PointDto? = null,
    @SerializedName("punto_destino") val puntoDestino: PointDto? = null,
    @SerializedName("punto_modificacion") val puntoModificacion: PointDto? = null
)

data class AcceptRouteRequestDto(
    @SerializedName("vehiculo_id") val vehiculoId: String,
    @SerializedName("capacidad_disponible") val capacidadDisponible: Int,
    @SerializedName("desvio_maximo_km") val desvioMaximoKm: Double? = null,
    @SerializedName("tipo_tarifa") val tipoTarifa: String = "por_km",
    @SerializedName("tarifa_km") val tarifaKm: Double? = null,
    @SerializedName("precio_asiento") val precioAsiento: Double? = null,
    @SerializedName("salida_programada_at") val salidaProgramadaAt: String? = null,
    @SerializedName("ubicacion_conductor") val ubicacionConductor: PointDto? = null,
    @SerializedName("observaciones") val observaciones: String? = null
)

data class RouteRequestPassengerDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("pasajero_id") val pasajeroId: String = "",
    @SerializedName("nombre") val nombre: String = "",
    @SerializedName("numero_orden") val numeroOrden: Int = 0,
    @SerializedName("es_creador") val esCreador: Boolean = false,
    @SerializedName("asientos_solicitados") val asientosSolicitados: Int = 1,
    @SerializedName("metodo_pago") val metodoPago: String = "efectivo",
    @SerializedName("nombre_recogida") val nombreRecogida: String = "",
    @SerializedName("punto_recogida") val puntoRecogida: PointDto? = null,
    @SerializedName("nombre_destino") val nombreDestino: String = "",
    @SerializedName("punto_destino") val puntoDestino: PointDto? = null,
    @SerializedName("punto_modificacion") val puntoModificacion: PointDto? = null,
    @SerializedName("nombre_modificacion") val nombreModificacion: String = "",
    @SerializedName("fraccion_ruta") val fraccionRuta: Double = 0.0,
    @SerializedName("desvio_base_km") val desvioBaseKm: Double = 0.0,
    @SerializedName("estado") val estado: String = "",
    @SerializedName("viaje_id") val viajeId: String? = null,
    @SerializedName("reserva_id") val reservaId: String? = null,
    @SerializedName("created_at") val createdAt: String = ""
)

data class RouteRequestSummaryDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("codigo") val codigo: String = "",
    @SerializedName("creador_id") val creadorId: String = "",
    @SerializedName("creador_nombre") val creadorNombre: String = "",
    @SerializedName("origen_nombre") val origenNombre: String = "",
    @SerializedName("destino_nombre") val destinoNombre: String = "",
    @SerializedName("origen") val origen: PointDto = PointDto(0.0, 0.0),
    @SerializedName("destino") val destino: PointDto = PointDto(0.0, 0.0),
    @SerializedName("distancia_base_km") val distanciaBaseKm: Double = 0.0,
    @SerializedName("distancia_actual_km") val distanciaActualKm: Double = 0.0,
    @SerializedName("desvio_maximo_km") val desvioMaximoKm: Double = 0.0,
    @SerializedName("salida_deseada_at") val salidaDeseadaAt: String? = null,
    @SerializedName("observaciones") val observaciones: String? = null,
    @SerializedName("estado") val estado: String = "",
    @SerializedName("total_esperando") val totalEsperando: Int = 0,
    @SerializedName("asientos_esperando") val asientosEsperando: Int = 0,
    @SerializedName("mi_orden") val miOrden: Int? = null,
    @SerializedName("mi_estado") val miEstado: String? = null,
    @SerializedName("mi_reserva_id") val miReservaId: String? = null,
    @SerializedName("mi_viaje_id") val miViajeId: String? = null,
    @SerializedName("geojson_actual") val geojsonActual: JsonElement? = null,
    @SerializedName("pasajeros") val pasajeros: List<RouteRequestPassengerDto> = emptyList(),
    @SerializedName("created_at") val createdAt: String = "",
    @SerializedName("updated_at") val updatedAt: String = ""
)

data class AcceptRouteRequestResultDto(
    @SerializedName("viaje_id") val viajeId: String = "",
    @SerializedName("codigo_viaje") val codigoViaje: String = "",
    @SerializedName("solicitud_ruta_id") val solicitudRutaId: String = "",
    @SerializedName("estado_solicitud_ruta") val estadoSolicitudRuta: String = "",
    @SerializedName("asientos_tomados") val asientosTomados: Int = 0,
    @SerializedName("pasajeros_aceptados") val pasajerosAceptados: List<RouteRequestPassengerDto> = emptyList(),
    @SerializedName("pasajeros_omitidos") val pasajerosOmitidos: List<RouteRequestPassengerDto> = emptyList(),
    @SerializedName("pasajeros_restantes") val pasajerosRestantes: Int = 0,
    @SerializedName("total_esperando_restante") val totalEsperandoRestante: Int = 0,
    @SerializedName("geojson_operativa") val geojsonOperativa: JsonElement? = null
)
