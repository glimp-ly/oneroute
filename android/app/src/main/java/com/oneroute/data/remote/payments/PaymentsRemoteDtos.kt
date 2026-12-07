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

data class RetainedCreditDto(
    @SerializedName("reembolso_id") val reembolsoId: String = "",
    @SerializedName("pago_id") val pagoId: String = "",
    @SerializedName("reserva_id") val reservaId: String = "",
    @SerializedName("monto") val monto: Double = 0.0,
    @SerializedName("estado") val estado: String = "",
    @SerializedName("motivo") val motivo: String = "",
    @SerializedName("disponible_at") val disponibleAt: String? = null,
    @SerializedName("created_at") val createdAt: String = ""
)

data class WalletOverviewDto(
    @SerializedName("billeteras") val billeteras: List<WalletDto> = emptyList(),
    @SerializedName("creditos_retenidos") val creditosRetenidos: List<RetainedCreditDto> = emptyList()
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
    @SerializedName("tipo") val tipo: String,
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

data class WithdrawalRequestDto(
    @SerializedName("monto") val monto: Double,
    @SerializedName("metodo_retiro") val metodoRetiro: String,
    @SerializedName("entidad_financiera") val entidadFinanciera: String? = null,
    @SerializedName("cuenta_enmascarada") val cuentaEnmascarada: String? = null
)

data class WithdrawalDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("billetera_id") val billeteraId: String = "",
    @SerializedName("monto") val monto: Double = 0.0,
    @SerializedName("metodo_retiro") val metodoRetiro: String = "",
    @SerializedName("entidad_financiera") val entidadFinanciera: String? = null,
    @SerializedName("cuenta_enmascarada") val cuentaEnmascarada: String? = null,
    @SerializedName("referencia_externa") val referenciaExterna: String? = null,
    @SerializedName("estado") val estado: String = "",
    @SerializedName("motivo_rechazo") val motivoRechazo: String? = null,
    @SerializedName("solicitado_at") val solicitadoAt: String = "",
    @SerializedName("procesado_at") val procesadoAt: String? = null
)

data class RetryPaymentRequestDto(
    @SerializedName("simulated_outcome") val simulatedOutcome: String? = null,
    @SerializedName("promo_code") val promoCode: String? = null,
    @SerializedName("client_event_id") val clientEventId: String? = null
)

data class SwitchCashRequestDto(
    @SerializedName("motivo") val motivo: String? = null
)

data class PaymentResultDto(
    @SerializedName("pago_id") val pagoId: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("metodo_original") val metodoOriginal: String = "",
    @SerializedName("metodo_final") val metodoFinal: String = "",
    @SerializedName("monto_bruto") val montoBruto: Double = 0.0,
    @SerializedName("monto_descuento") val montoDescuento: Double = 0.0,
    @SerializedName("monto_total") val montoTotal: Double = 0.0,
    @SerializedName("monto_billetera") val montoBilletera: Double = 0.0,
    @SerializedName("monto_digital") val montoDigital: Double = 0.0,
    @SerializedName("monto_efectivo") val montoEfectivo: Double = 0.0,
    @SerializedName("comision_monto") val comisionMonto: Double = 0.0,
    @SerializedName("requiere_confirmacion_efectivo") val requiereConfirmacionEfectivo: Boolean = false
)

data class ValidatePromotionRequestDto(
    @SerializedName("codigo") val codigo: String,
    @SerializedName("reserva_id") val reservaId: String? = null,
    @SerializedName("monto") val monto: Double? = null
)

data class PromotionValidationDto(
    @SerializedName("promocion_id") val promocionId: String = "",
    @SerializedName("codigo") val codigo: String = "",
    @SerializedName("nombre") val nombre: String = "",
    @SerializedName("tipo") val tipo: String = "",
    @SerializedName("valor") val valor: Double = 0.0,
    @SerializedName("descuento") val descuento: Double = 0.0,
    @SerializedName("monto_final") val montoFinal: Double = 0.0,
    @SerializedName("moneda") val moneda: String = "PEN",
    @SerializedName("usos_restantes") val usosRestantes: Int? = null
)
