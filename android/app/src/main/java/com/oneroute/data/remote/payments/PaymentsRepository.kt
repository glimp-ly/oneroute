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
        page: Int = 1,
        limit: Int = 50
    ): ApiResult<List<WalletMovementDto>> {
        return when (val res = safeApiCall(gson) { api.getWalletMovements("comisiones", page, limit) }) {
            is ApiResult.Success -> res
            is ApiResult.Failure -> {
                if (res.error.code == "EMPTY_RESPONSE") ApiResult.Success(emptyList()) else res
            }
        }
    }

    suspend fun rechargeWallet(
        monto: Double,
        proveedor: String? = "yape",
        clientEventId: String? = UUID.randomUUID().toString()
    ): ApiResult<RechargeDto> = safeApiCall(gson) {
        api.rechargeWallet(
            RechargeRequestDto(
                tipo = "comisiones",
                monto = monto,
                proveedor = proveedor?.trim()?.takeIf { it.isNotEmpty() },
                clientEventId = clientEventId
            )
        )
    }

    fun toWalletTransaction(dto: WalletMovementDto): WalletTransaction {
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
            walletType = WalletType.COMISIONES
        )
    }
}

private val limaZone = ZoneId.of("America/Lima")
private val movementDateFmt = DateTimeFormatter.ofPattern("dd/MM HH:mm")

private fun formatMovementTypeLabel(raw: String): String = when (raw.lowercase(Locale.ROOT)) {
    "recarga" -> "Recarga de comisiones"
    "comision", "comision_efectivo", "comision_digital" -> "Comision por viaje"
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
