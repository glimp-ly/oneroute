package com.oneroute.data.remote.bookings

import com.google.gson.JsonElement
import com.google.gson.annotations.SerializedName

data class PointRequestDto(
    @SerializedName("lat") val lat: Double,
    @SerializedName("lng") val lng: Double,
    @SerializedName("nombre") val nombre: String = ""
)

data class TripDriverDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("nombre") val nombre: String = "",
    @SerializedName("rating") val rating: Double = 5.0,
    @SerializedName("total_viajes") val totalViajes: Int = 0,
    @SerializedName("verificado") val verificado: Boolean = false
)

data class TripVehicleDto(
    @SerializedName("marca") val marca: String = "",
    @SerializedName("modelo") val modelo: String = "",
    @SerializedName("anio") val anio: Int? = null,
    @SerializedName("color") val color: String = "",
    @SerializedName("placa") val placa: String = "",
    @SerializedName("capacidad") val capacidad: Int = 4,
    @SerializedName("comodidades") val comodidades: List<String> = emptyList()
)

data class SearchTripItemDto(
    @SerializedName("ruta_operativa_geojson") val rutaOperativaGeoJson: JsonElement? = null,
    @SerializedName("viaje_id") val viajeId: String = "",
    @SerializedName("codigo") val codigo: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("origen_nombre") val origenNombre: String = "",
    @SerializedName("destino_nombre") val destinoNombre: String = "",
    @SerializedName("salida_programada_at") val salidaProgramadaAt: String = "",
    @SerializedName("capacidad_total") val capacidadTotal: Int = 0,
    @SerializedName("asientos_disponibles") val asientosDisponibles: Int = 0,
    @SerializedName("tipo_tarifa") val tipoTarifa: String = "por_asiento",
    @SerializedName("tarifa_km") val tarifaKm: Double = 0.0,
    @SerializedName("precio_asiento_completo") val precioAsientoCompleto: Double = 0.0,
    @SerializedName("precio_unitario_tramo") val precioUnitarioTramo: Double = 0.0,
    @SerializedName("precio_estimado_tramo") val precioEstimadoTramo: Double = 0.0,
    @SerializedName("distancia_tramo_km") val distanciaTramoKm: Double = 0.0,
    @SerializedName("distancia_total_km") val distanciaTotalKm: Double = 0.0,
    @SerializedName("desvio_recogida_km") val desvioRecogidaKm: Double = 0.0,
    @SerializedName("desvio_destino_km") val desvioDestinoKm: Double = 0.0,
    @SerializedName("desvio_maximo_km") val desvioMaximoKm: Double = 0.0,
    @SerializedName("acepta_reservas") val aceptaReservas: Boolean = true,
    @SerializedName("aceptacion_automatica") val aceptacionAutomatica: Boolean = false,
    @SerializedName("gps_confiable") val gpsConfiable: Boolean = true,
    @SerializedName("equipaje_permitido") val equipajePermitido: String = "",
    @SerializedName("conductor") val conductor: TripDriverDto = TripDriverDto(),
    @SerializedName("vehiculo") val vehiculo: TripVehicleDto = TripVehicleDto()
)

data class TripStopDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("orden") val orden: Int = 0,
    @SerializedName("tipo") val tipo: String = "",
    @SerializedName("nombre") val nombre: String = "",
    @SerializedName("lat") val lat: Double = 0.0,
    @SerializedName("lng") val lng: Double = 0.0,
    @SerializedName("fraccion_ruta") val fraccionRuta: Double = 0.0,
    @SerializedName("distancia_acumulada_km") val distanciaAcumuladaKm: Double = 0.0,
    @SerializedName("desvio_km") val desvioKm: Double = 0.0
)

data class TripSegmentDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("orden") val orden: Int = 0,
    @SerializedName("fraccion_inicio") val fraccionInicio: Double = 0.0,
    @SerializedName("fraccion_fin") val fraccionFin: Double = 1.0,
    @SerializedName("distancia_km") val distanciaKm: Double = 0.0,
    @SerializedName("capacidad") val capacidad: Int = 0,
    @SerializedName("asientos_ocupados") val asientosOcupados: Int = 0,
    @SerializedName("asientos_disponibles") val asientosDisponibles: Int = 0,
    @SerializedName("precio_por_asiento") val precioPorAsiento: Double = 0.0
)

data class TripDetailDto(
    @SerializedName("viaje_id") val viajeId: String = "",
    @SerializedName("codigo") val codigo: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("origen_nombre") val origenNombre: String = "",
    @SerializedName("destino_nombre") val destinoNombre: String = "",
    @SerializedName("salida_programada_at") val salidaProgramadaAt: String = "",
    @SerializedName("capacidad_total") val capacidadTotal: Int = 0,
    @SerializedName("asientos_disponibles") val asientosDisponibles: Int = 0,
    @SerializedName("tipo_tarifa") val tipoTarifa: String = "por_asiento",
    @SerializedName("tarifa_km") val tarifaKm: Double = 0.0,
    @SerializedName("precio_asiento_completo") val precioAsientoCompleto: Double = 0.0,
    @SerializedName("desvio_maximo_km") val desvioMaximoKm: Double = 0.0,
    @SerializedName("distancia_operativa_km") val distanciaOperativaKm: Double = 0.0,
    @SerializedName("acepta_reservas") val aceptaReservas: Boolean = true,
    @SerializedName("aceptacion_automatica") val aceptacionAutomatica: Boolean = false,
    @SerializedName("gps_confiable") val gpsConfiable: Boolean = true,
    @SerializedName("fraccion_avance_ruta") val fraccionAvanceRuta: Double = 0.0,
    @SerializedName("equipaje_permitido") val equipajePermitido: String = "",
    @SerializedName("reglas_abordo") val reglasAbordo: List<String> = emptyList(),
    @SerializedName("observaciones") val observaciones: String = "",
    @SerializedName("intentos_consumidos") val intentosConsumidos: Int = 0,
    @SerializedName("max_intentos") val maxIntentos: Int = 3,
    @SerializedName("conductor") val conductor: TripDriverDto = TripDriverDto(),
    @SerializedName("vehiculo") val vehiculo: TripVehicleDto = TripVehicleDto(),
    @SerializedName("paradas") val paradas: List<TripStopDto> = emptyList(),
    @SerializedName("segmentos") val segmentos: List<TripSegmentDto> = emptyList(),
    @SerializedName("ruta_operativa_geojson") val rutaOperativaGeoJson: JsonElement? = null
)

data class QuoteRequestDto(
    @SerializedName("recogida") val recogida: PointRequestDto,
    @SerializedName("destino") val destino: PointRequestDto,
    @SerializedName("asientos") val asientos: Int
)

data class QuoteResponseDto(
    @SerializedName("viaje_id") val viajeId: String = "",
    @SerializedName("fraccion_recogida") val fraccionRecogida: Double = 0.0,
    @SerializedName("fraccion_destino") val fraccionDestino: Double = 1.0,
    @SerializedName("desvio_recogida_km") val desvioRecogidaKm: Double = 0.0,
    @SerializedName("desvio_destino_km") val desvioDestinoKm: Double = 0.0,
    @SerializedName("distancia_tramo_km") val distanciaTramoKm: Double = 0.0,
    @SerializedName("asientos_disponibles") val asientosDisponibles: Int = 0,
    @SerializedName("precio_unitario") val precioUnitario: Double = 0.0,
    @SerializedName("precio_total") val precioTotal: Double = 0.0,
    @SerializedName("moneda") val moneda: String = "PEN",
    @SerializedName("aceptacion_automatica") val aceptacionAutomatica: Boolean = false
)

data class CreateBookingRequestDto(
    @SerializedName("recogida") val recogida: PointRequestDto,
    @SerializedName("destino") val destino: PointRequestDto,
    @SerializedName("asientos") val asientos: Int,
    @SerializedName("metodo_pago") val metodoPago: String = "efectivo"
)

data class BookingRequestResultDto(
    @SerializedName("solicitud_id") val solicitudId: String = "",
    @SerializedName("reserva_id") val reservaId: String? = null,
    @SerializedName("codigo_reserva") val codigoReserva: String? = null,
    @SerializedName("viaje_id") val viajeId: String = "",
    @SerializedName("estado_solicitud") val estadoSolicitud: String = "",
    @SerializedName("estado_reserva") val estadoReserva: String? = null,
    @SerializedName("modo_aceptacion") val modoAceptacion: String = "manual",
    @SerializedName("auto_aceptada") val autoAceptada: Boolean = false,
    @SerializedName("asientos") val asientos: Int = 1,
    @SerializedName("distancia_tramo_km") val distanciaTramoKm: Double = 0.0,
    @SerializedName("precio_total") val precioTotal: Double = 0.0,
    @SerializedName("metodo_pago") val metodoPago: String = "efectivo",
    @SerializedName("intentos_consumidos") val intentosConsumidos: Int = 0,
    @SerializedName("max_intentos") val maxIntentos: Int = 3,
    @SerializedName("expira_at") val expiraAt: String = "",
    @SerializedName("segundos_restantes") val segundosRestantes: Int = 60
)

data class CancelRequestResponseDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("cuenta_para_limite") val cuentaParaLimite: Boolean = false,
    @SerializedName("intentos_consumidos") val intentosConsumidos: Int = 0
)

data class ConfirmReservationResponseDto(
    @SerializedName("reserva_id") val reservaId: String = "",
    @SerializedName("codigo") val codigo: String = "",
    @SerializedName("viaje_id") val viajeId: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("asientos_reservados") val asientosReservados: Int = 1,
    @SerializedName("precio_total") val precioTotal: Double = 0.0,
    @SerializedName("metodo_pago") val metodoPago: String = "efectivo",
    @SerializedName("pasajero_confirmo_at") val pasajeroConfirmoAt: String = "",
    @SerializedName("solicitudes_cerradas") val solicitudesCerradas: Int = 0,
    @SerializedName("retenciones_cerradas") val retencionesCerradas: Int = 0
)

data class ReservationItemDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("solicitud_id") val solicitudId: String? = null,
    @SerializedName("codigo") val codigo: String = "",
    @SerializedName("viaje_id") val viajeId: String = "",
    @SerializedName("codigo_viaje") val codigoViaje: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("estado_viaje") val estadoViaje: String = "",
    @SerializedName("salida_programada_at") val salidaProgramadaAt: String = "",
    @SerializedName("inicio_real_at") val inicioRealAt: String? = null,
    @SerializedName("conductor_lat") val conductorLat: Double? = null,
    @SerializedName("conductor_lng") val conductorLng: Double? = null,
    @SerializedName("recogida_lat") val recogidaLat: Double? = null,
    @SerializedName("recogida_lng") val recogidaLng: Double? = null,
    @SerializedName("destino_lat") val destinoLat: Double? = null,
    @SerializedName("destino_lng") val destinoLng: Double? = null,
    @SerializedName("nombre_recogida") val nombreRecogida: String = "",
    @SerializedName("nombre_destino") val nombreDestino: String = "",
    @SerializedName("distancia_reservada_km") val distanciaReservadaKm: Double = 0.0,
    @SerializedName("asientos_reservados") val asientosReservados: Int = 1,
    @SerializedName("precio_total") val precioTotal: Double = 0.0,
    @SerializedName("metodo_pago") val metodoPago: String = "efectivo",
    @SerializedName("hold_expira_at") val holdExpiraAt: String? = null,
    @SerializedName("segundos_restantes") val segundosRestantes: Int = 0,
    @SerializedName("cambios_recogida_usados") val cambiosRecogidaUsados: Int = 0,
    @SerializedName("cambios_destino_usados") val cambiosDestinoUsados: Int = 0,
    @SerializedName("conductor") val conductor: TripDriverDto = TripDriverDto(),
    @SerializedName("vehiculo_resumen") val vehiculoResumen: String = ""
)

typealias MyReservationDto = ReservationItemDto

data class PendingRequestItemDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("viaje_id") val viajeId: String = "",
    @SerializedName("codigo_viaje") val codigoViaje: String = "",
    @SerializedName("conductor_nombre") val conductorNombre: String = "",
    @SerializedName("origen_nombre") val origenNombre: String = "",
    @SerializedName("destino_nombre") val destinoNombre: String = "",
    @SerializedName("nombre_recogida") val nombreRecogida: String = "",
    @SerializedName("nombre_destino") val nombreDestino: String = "",
    @SerializedName("asientos_solicitados") val asientosSolicitados: Int = 1,
    @SerializedName("metodo_pago") val metodoPago: String = "efectivo",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("intentos_consumidos") val intentosConsumidos: Int = 0,
    @SerializedName("max_intentos") val maxIntentos: Int = 3,
    @SerializedName("expira_at") val expiraAt: String? = null,
    @SerializedName("segundos_restantes") val segundosRestantes: Int = 0,
    @SerializedName("motivo_respuesta") val motivoRespuesta: String? = null
)

data class MyBookingsResponseDto(
    @SerializedName("reservas") val reservas: List<ReservationItemDto> = emptyList(),
    @SerializedName("solicitudes_pendientes") val solicitudesPendientes: List<PendingRequestItemDto> = emptyList()
)

data class ModifyPointRequestDto(
    @SerializedName("punto") val punto: PointRequestDto,
    @SerializedName("motivo") val motivo: String = ""
)

data class ModifySeatsRequestDto(
    @SerializedName("asientos") val asientos: Int,
    @SerializedName("motivo") val motivo: String = ""
)

data class ModifyReservationResponseDto(
    @SerializedName("reserva_id") val reservaId: String = "",
    @SerializedName("tipo_modificacion") val tipoModificacion: String = "",
    @SerializedName("nombre_recogida") val nombreRecogida: String = "",
    @SerializedName("nombre_destino") val nombreDestino: String = "",
    @SerializedName("asientos_reservados") val asientosReservados: Int = 1,
    @SerializedName("distancia_reservada_km") val distanciaReservadaKm: Double = 0.0,
    @SerializedName("precio_anterior") val precioAnterior: Double = 0.0,
    @SerializedName("precio_nuevo") val precioNuevo: Double = 0.0,
    @SerializedName("diferencia_precio") val diferenciaPrecio: Double = 0.0,
    @SerializedName("credito_diferido_24h") val creditoDiferido24h: Boolean = false,
    @SerializedName("reembolso_inmediato") val reembolsoInmediato: Boolean = false
)
