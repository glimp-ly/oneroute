package com.oneroute.data.remote.payments

import com.google.gson.Gson
import com.oneroute.core.network.ApiResult
import com.oneroute.core.network.safeApiCall
import com.oneroute.data.model.WalletTransaction
import com.oneroute.data.model.WalletType
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import java.util.UUID
import kotlin.math.abs

class PaymentsRepository(
    private val api: PaymentsApi,
    private val gson: Gson
) {
    suspend fun getWallets(): ApiResult<WalletOverviewDto> =
        safeApiCall(gson) { api.getWallets() }

    suspend fun getMovements(
        tipo: String,
        page: Int = 1,
        limit: Int = 50
    ): ApiResult<List<WalletMovementDto>> {
        return when (val res = safeApiCall(gson) { api.getWalletMovements(tipo, page, limit) }) {
            is ApiResult.Success -> res
            is ApiResult.Failure -> {
                if (res.error.code == "EMPTY_RESPONSE") ApiResult.Success(emptyList()) else res
            }
        }
    }

    suspend fun rechargeWallet(
        tipo: String,
        monto: Double,
        proveedor: String? = "yape_mock",
        clientEventId: String? = UUID.randomUUID().toString()
    ): ApiResult<RechargeDto> = safeApiCall(gson) {
        api.rechargeWallet(
            RechargeRequestDto(
                tipo = tipo.trim().lowercase(Locale.ROOT),
                monto = monto,
                proveedor = proveedor?.trim()?.takeIf { it.isNotEmpty() },
                clientEventId = clientEventId
            )
        )
    }

    suspend fun withdrawEarnings(
        monto: Double,
        metodoRetiro: String,
        entidadFinanciera: String? = null,
        cuentaEnmascarada: String? = null
    ): ApiResult<WithdrawalDto> = safeApiCall(gson) {
        api.withdrawEarnings(
            WithdrawalRequestDto(
                monto = monto,
                metodoRetiro = metodoRetiro.trim().lowercase(Locale.ROOT),
                entidadFinanciera = entidadFinanciera?.trim()?.takeIf { it.isNotEmpty() },
                cuentaEnmascarada = cuentaEnmascarada?.trim()?.takeIf { it.isNotEmpty() }
            )
        )
    }

    suspend fun retryPayment(
        pagoId: String,
        simulatedOutcome: String? = null,
        promoCode: String? = null,
        clientEventId: String? = UUID.randomUUID().toString()
    ): ApiResult<PaymentResultDto> = safeApiCall(gson) {
        api.retryPayment(
            pagoId = pagoId,
            body = RetryPaymentRequestDto(
                simulatedOutcome = simulatedOutcome?.trim()?.takeIf { it.isNotEmpty() },
                promoCode = promoCode?.trim()?.takeIf { it.isNotEmpty() },
                clientEventId = clientEventId
            )
        )
    }

    suspend fun switchToCash(
        pagoId: String,
        motivo: String? = null
    ): ApiResult<PaymentResultDto> = safeApiCall(gson) {
        api.switchPaymentToCash(
            pagoId = pagoId,
            body = SwitchCashRequestDto(motivo = motivo?.trim()?.takeIf { it.isNotEmpty() })
        )
    }

    suspend fun confirmCash(pagoId: String): ApiResult<PaymentResultDto> =
        safeApiCall(gson) { api.confirmCashPayment(pagoId) }

    suspend fun validatePromotion(
        codigo: String,
        monto: Double? = null,
        reservaId: String? = null
    ): ApiResult<PromotionValidationDto> = safeApiCall(gson) {
        api.validatePromotion(
            ValidatePromotionRequestDto(
                codigo = codigo.trim().uppercase(Locale.ROOT),
                reservaId = reservaId?.trim()?.takeIf { it.isNotEmpty() },
                monto = monto?.takeIf { it > 0.0 }
            )
        )
    }

    fun toWalletTransaction(dto: WalletMovementDto): WalletTransaction {
        val walletType = mapWalletType(dto.tipoBilletera)
        val isDebit = dto.direccion.lowercase(Locale.ROOT) in setOf("salida", "debito", "egreso")
        val signedAmount = if (isDebit) -abs(dto.monto) else abs(dto.monto)
        val title = dto.descripcion?.trim()?.takeIf { it.isNotEmpty() }
            ?: formatMovementTypeLabel(dto.tipo)
        val timestamp = formatLimaTimestamp(dto.createdAt)
        val subtitle = buildString {
            append(formatMovementTypeLabel(dto.tipo))
            if (timestamp.isNotEmpty()) {
                append(" - ")
                append(timestamp)
            }
            append(" | Saldo S/ ")
            append(String.format(Locale.US, "%.2f", dto.saldoNuevo))
        }
        val statusLabel = if (isDebit) "Debitado" else "Disponible"
        return WalletTransaction(
            id = dto.id,
            title = title,
            subtitle = subtitle,
            amount = signedAmount,
            statusLabel = statusLabel,
            walletType = walletType
        )
    }
}

private val limaZone = ZoneId.of("America/Lima")
private val movementDateFmt = DateTimeFormatter.ofPattern("dd/MM HH:mm")

private fun mapWalletType(raw: String): WalletType = when (raw.lowercase(Locale.ROOT)) {
    "pasajero" -> WalletType.PASAJERO
    "comisiones" -> WalletType.COMISIONES
    else -> WalletType.GANANCIAS
}

private fun formatMovementTypeLabel(raw: String): String = when (raw.lowercase(Locale.ROOT)) {
    "recarga" -> "Recarga"
    "retiro" -> "Retiro de ganancias"
    "pago_viaje", "pago" -> "Pago de viaje"
    "ganancia_viaje", "ganancia" -> "Ganancia de viaje"
    "comision", "comision_efectivo", "comision_digital" -> "Comision de servicio"
    "reembolso", "credito_retenido" -> "Reembolso"
    "ajuste" -> "Ajuste de saldo"
    else -> raw.replace('_', ' ').replaceFirstChar {
        if (it.isLowerCase()) it.titlecase(Locale.ROOT) else it.toString()
    }.ifBlank { "Movimiento" }
}

private fun formatLimaTimestamp(rawIso: String): String {
    if (rawIso.isBlank()) return ""
    return try {
        OffsetDateTime.parse(rawIso).atZoneSameInstant(limaZone).format(movementDateFmt)
    } catch (_: Exception) {
        ""
    }
}
