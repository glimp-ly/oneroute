package com.oneroute.data.remote.payments

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.DataSection
import com.oneroute.core.network.ApiResult
import com.oneroute.data.model.WalletTransaction
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.launch
import java.util.Locale

val LocalPaymentsController = staticCompositionLocalOf<PaymentsController?> { null }

class PaymentsController(
    private val state: AppState,
    private val repository: PaymentsRepository,
    private val scope: CoroutineScope
) {
    var busy by mutableStateOf(false)
        private set
    var errorMessage by mutableStateOf<String?>(null)
        private set
    var retainedCredits by mutableStateOf<List<RetainedCreditDto>>(emptyList())
        private set
    var lastPromo by mutableStateOf<PromotionValidationDto?>(null)
        private set
    var loadedFromBackend by mutableStateOf(false)
        private set

    // Mirror balances & ledger on the controller because AppState wallet fields are private set.
    var remotePassengerBalance by mutableStateOf<Double?>(null)
        private set
    var remoteEarningsBalance by mutableStateOf<Double?>(null)
        private set
    var remoteCommissionBalance by mutableStateOf<Double?>(null)
        private set
    var remoteTransactions by mutableStateOf<List<WalletTransaction>>(emptyList())
        private set

    private var syncJob: Job? = null
    private var overviewJob: Job? = null

    fun syncWalletOverviewOnly() {
        if (!state.isAuthenticated) return
        if (overviewJob?.isActive == true || syncJob?.isActive == true) return
        overviewJob = scope.launch {
            errorMessage = null
            try {
                when (val overviewRes = repository.getWallets()) {
                    is ApiResult.Success -> {
                        applyOverview(overviewRes.data)
                        loadedFromBackend = true
                    }
                    is ApiResult.Failure -> {
                        errorMessage = overviewRes.error.message
                    }
                }
            } finally {
                overviewJob = null
            }
        }
    }

    fun syncWallets(force: Boolean = false) {
        if (!state.isAuthenticated) return
        if (!force && syncJob?.isActive == true) return
        if (force) {
            syncJob?.cancel()
        }
        overviewJob?.cancel()
        overviewJob = null
        syncJob = scope.launch {
            busy = true
            errorMessage = null
            state.beginSectionLoad(DataSection.WALLET)
            try {
                when (val overviewRes = repository.getWallets()) {
                    is ApiResult.Success -> {
                        val overview = overviewRes.data
                        applyOverview(overview)
                        loadedFromBackend = true
                    }
                    is ApiResult.Failure -> {
                        errorMessage = overviewRes.error.message
                    }
                }

                val pasajeroDeferred = async { repository.getMovements("pasajero") }
                val gananciasDeferred = async { repository.getMovements("ganancias") }
                val comisionesDeferred = async { repository.getMovements("comisiones") }

                val allMovements = buildList {
                    (pasajeroDeferred.await() as? ApiResult.Success)?.data?.let(::addAll)
                    (gananciasDeferred.await() as? ApiResult.Success)?.data?.let(::addAll)
                    (comisionesDeferred.await() as? ApiResult.Success)?.data?.let(::addAll)
                }

                remoteTransactions = allMovements
                    .sortedByDescending { it.createdAt }
                    .map(repository::toWalletTransaction)

                state.applyRemoteWallets(
                    passenger = remotePassengerBalance ?: state.passengerWalletBalance,
                    earnings = remoteEarningsBalance ?: state.earningsWalletBalance,
                    commissions = remoteCommissionBalance ?: state.commissionWalletBalance,
                    transactions = remoteTransactions
                )
            } finally {
                state.finishSectionLoad(DataSection.WALLET, markLoaded = loadedFromBackend)
                busy = false
                syncJob = null
            }
        }
    }

    fun rechargeWallet(
        tipo: String,
        monto: Double,
        onResult: (Boolean, String) -> Unit = { _, _ -> }
    ) {
        if (monto <= 0.0) {
            onResult(false, "Ingresa un monto mayor a S/ 0.00 PEN.")
            return
        }
        val normalizedTipo = tipo.trim().lowercase(Locale.ROOT)
        if (!state.isAuthenticated) {
            val ok = if (normalizedTipo == "comisiones") {
                state.rechargeCommissionWallet(monto)
            } else {
                state.rechargePassengerWallet(monto)
            }
            onResult(ok, if (ok) "Recarga acreditada" else "Monto invalido")
            return
        }
        scope.launch {
            busy = true
            errorMessage = null
            state.beginBlockingOperation(
                title = "Procesando recarga...",
                subtitle = "Acreditando saldo en tu billetera One Route",
                badge = "Billetera"
            )
            try {
                when (val res = repository.rechargeWallet(normalizedTipo, monto)) {
                    is ApiResult.Success -> {
                        val dto = res.data
                        syncWallets(force = true)
                        state.endBlockingOperation()
                        onResult(
                            true,
                            "Recarga de S/ ${String.format(Locale.US, "%.2f", dto.monto)} PEN acreditada."
                        )
                    }
                    is ApiResult.Failure -> {
                        errorMessage = res.error.message
                        state.endBlockingOperation()
                        onResult(false, res.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                busy = false
            }
        }
    }

    fun withdrawEarnings(
        monto: Double,
        metodoRetiro: String,
        entidad: String,
        cuenta: String,
        onResult: (Boolean, String) -> Unit = { _, _ -> }
    ) {
        if (monto <= 0.0) {
            onResult(false, "Ingresa un monto mayor a S/ 0.00 PEN.")
            return
        }
        if (!state.isAuthenticated) {
            val ok = state.withdrawToBank(monto, "Retiro $metodoRetiro")
            onResult(ok, if (ok) "Retiro enviado" else "Monto invalido o saldo insuficiente")
            return
        }
        scope.launch {
            busy = true
            errorMessage = null
            state.beginBlockingOperation(
                title = "Procesando retiro...",
                subtitle = "Validando cuenta y registrando transferencia",
                badge = "Retiro"
            )
            try {
                when (
                    val res = repository.withdrawEarnings(
                        monto = monto,
                        metodoRetiro = metodoRetiro,
                        entidadFinanciera = entidad,
                        cuentaEnmascarada = cuenta
                    )
                ) {
                    is ApiResult.Success -> {
                        val dto = res.data
                        syncWallets(force = true)
                        state.endBlockingOperation()
                        onResult(
                            true,
                            "Retiro por S/ ${String.format(Locale.US, "%.2f", dto.monto)} PEN procesado."
                        )
                    }
                    is ApiResult.Failure -> {
                        errorMessage = res.error.message
                        state.endBlockingOperation()
                        onResult(false, res.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                busy = false
            }
        }
    }

    fun validatePromo(
        codigo: String,
        onResult: (Boolean, String) -> Unit = { _, _ -> },
        monto: Double? = null,
        reservaId: String? = null
    ) {
        val clean = codigo.trim()
        if (clean.isEmpty()) {
            onResult(false, "Ingresa un codigo promocional.")
            return
        }
        if (!state.isAuthenticated) {
            onResult(false, "Inicia sesion para validar codigos promocionales.")
            return
        }
        val effectiveMonto = if (reservaId.isNullOrBlank()) {
            monto?.takeIf { it > 0.0 } ?: 20.0
        } else {
            monto
        }
        scope.launch {
            busy = true
            errorMessage = null
            state.beginBlockingOperation(
                title = "Validando codigo promocional...",
                subtitle = "Verificando vigencia y descuento aplicable",
                badge = "Promocion"
            )
            try {
                when (val res = repository.validatePromotion(clean, effectiveMonto, reservaId)) {
                    is ApiResult.Success -> {
                        lastPromo = res.data
                        val discountLabel = if (res.data.descuento > 0.0) {
                            "Descuento S/ ${String.format(Locale.US, "%.2f", res.data.descuento)} PEN"
                        } else if (res.data.tipo.equals("porcentaje", ignoreCase = true)) {
                            "${String.format(Locale.US, "%.0f", res.data.valor)}% de descuento"
                        } else {
                            "Descuento S/ ${String.format(Locale.US, "%.2f", res.data.valor)} PEN"
                        }
                        state.endBlockingOperation()
                        onResult(true, "Codigo ${res.data.codigo} valido: $discountLabel.")
                    }
                    is ApiResult.Failure -> {
                        lastPromo = null
                        state.endBlockingOperation()
                        onResult(false, res.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                busy = false
            }
        }
    }

    fun retryPayment(
        pagoId: String,
        onResult: (Boolean, String) -> Unit = { _, _ -> }
    ) {
        if (!state.isAuthenticated) {
            onResult(false, "Inicia sesion para reintentar el pago.")
            return
        }
        scope.launch {
            busy = true
            errorMessage = null
            state.beginBlockingOperation(
                title = "Reintentando pago...",
                subtitle = "Verificando transaccion con la pasarela",
                badge = "Pago"
            )
            try {
                when (val res = repository.retryPayment(pagoId)) {
                    is ApiResult.Success -> {
                        syncWallets(force = true)
                        state.endBlockingOperation()
                        onResult(true, "Pago actualizado: ${res.data.estado}.")
                    }
                    is ApiResult.Failure -> {
                        errorMessage = res.error.message
                        state.endBlockingOperation()
                        onResult(false, res.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                busy = false
            }
        }
    }

    fun switchToCash(
        pagoId: String,
        motivo: String = "",
        onResult: (Boolean, String) -> Unit = { _, _ -> }
    ) {
        if (!state.isAuthenticated) {
            onResult(false, "Inicia sesion para cambiar el metodo de pago.")
            return
        }
        scope.launch {
            busy = true
            errorMessage = null
            state.beginBlockingOperation(
                title = "Cambiando metodo de pago...",
                subtitle = "Actualizando reserva a pago en efectivo",
                badge = "Pago"
            )
            try {
                when (val res = repository.switchToCash(pagoId, motivo)) {
                    is ApiResult.Success -> {
                        syncWallets(force = true)
                        state.endBlockingOperation()
                        onResult(true, "Pago cambiado a efectivo. Pendiente de confirmacion del conductor.")
                    }
                    is ApiResult.Failure -> {
                        errorMessage = res.error.message
                        state.endBlockingOperation()
                        onResult(false, res.error.message)
                    }
                }
            } finally {
                state.endBlockingOperation()
                busy = false
            }
        }
    }

    fun confirmCash(
        pagoId: String,
        onResult: (Boolean, String) -> Unit = { _, _ -> }
    ) {
        if (!state.isAuthenticated) {
            onResult(false, "Inicia sesion para confirmar el cobro en efectivo.")
            return
        }
        scope.launch {
            busy = true
            errorMessage = null
            try {
                when (val res = repository.confirmCash(pagoId)) {
                    is ApiResult.Success -> {
                        syncWallets(force = true)
                        onResult(true, "Cobro en efectivo confirmado.")
                    }
                    is ApiResult.Failure -> {
                        errorMessage = res.error.message
                        onResult(false, res.error.message)
                    }
                }
            } finally {
                busy = false
            }
        }
    }

    fun clearPromo() {
        lastPromo = null
    }

    fun resetSession() {
        syncJob?.cancel()
        syncJob = null
        overviewJob?.cancel()
        overviewJob = null
        busy = false
        errorMessage = null
        retainedCredits = emptyList()
        lastPromo = null
        loadedFromBackend = false
        remotePassengerBalance = null
        remoteEarningsBalance = null
        remoteCommissionBalance = null
        remoteTransactions = emptyList()
    }

    private fun applyOverview(overview: WalletOverviewDto) {
        var passenger = 0.0
        var earnings = 0.0
        var commissions = 0.0
        overview.billeteras.forEach { wallet ->
            when (wallet.tipo.lowercase(Locale.ROOT)) {
                "pasajero" -> passenger = wallet.saldo
                "ganancias" -> earnings = wallet.saldo
                "comisiones" -> commissions = wallet.saldo
            }
        }
        remotePassengerBalance = passenger
        remoteEarningsBalance = earnings
        remoteCommissionBalance = commissions
        retainedCredits = overview.creditosRetenidos
        state.applyRemoteWallets(
            passenger = passenger,
            earnings = earnings,
            commissions = commissions,
            transactions = remoteTransactions
        )
    }
}
