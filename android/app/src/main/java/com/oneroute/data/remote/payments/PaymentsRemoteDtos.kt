package com.oneroute.data.remote.payments

import com.google.gson.annotations.SerializedName

data class WalletDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("tipo") val tipo: String = "",
    @SerializedName("saldo") val saldo: Double = 0.0,
    @SerializedName("moneda") val moneda: String = "PEN",
    @SerializedName("permite_saldo_negativo") val permiteSaldoNegativo: Boolean = false,
    @SerializedName("activa") val activa: Boolean = true
)

data class WalletOverviewDto(
    @SerializedName("billeteras") val billeteras: List<WalletDto> = emptyList(),
    @SerializedName("porcentaje_comision") val porcentajeComision: Double = 5.0,
    @SerializedName("saldo_minimo_comisiones") val saldoMinimoComisiones: Double = 1.0
)

data class WalletMovementDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("billetera_id") val billeteraId: String = "",
    @SerializedName("tipo_billetera") val tipoBilletera: String = "",
    @SerializedName("tipo") val tipo: String = "",
    @SerializedName("direccion") val direccion: String = "",
    @SerializedName("monto") val monto: Double = 0.0,
    @SerializedName("saldo_anterior") val saldoAnterior: Double = 0.0,
    @SerializedName("saldo_nuevo") val saldoNuevo: Double = 0.0,
    @SerializedName("referencia_tipo") val referenciaTipo: String? = null,
    @SerializedName("referencia_id") val referenciaId: String? = null,
    @SerializedName("descripcion") val descripcion: String? = null,
    @SerializedName("created_at") val createdAt: String = ""
)

data class RechargeRequestDto(
    @SerializedName("tipo") val tipo: String = "comisiones",
    @SerializedName("monto") val monto: Double,
    @SerializedName("proveedor") val proveedor: String? = null,
    @SerializedName("client_event_id") val clientEventId: String? = null
)

data class RechargeDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("billetera_id") val billeteraId: String = "",
    @SerializedName("tipo_billetera") val tipoBilletera: String = "",
    @SerializedName("monto") val monto: Double = 0.0,
    @SerializedName("estado") val estado: String = "",
    @SerializedName("proveedor") val proveedor: String? = null,
    @SerializedName("referencia_externa") val referenciaExterna: String? = null,
    @SerializedName("client_event_id") val clientEventId: String? = null,
    @SerializedName("solicitado_at") val solicitadoAt: String = "",
    @SerializedName("completado_at") val completadoAt: String? = null
)
