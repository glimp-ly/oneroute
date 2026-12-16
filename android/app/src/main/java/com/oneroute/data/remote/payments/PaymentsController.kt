package com.oneroute.data.remote.payments

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableDoubleStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.DataSection
import com.oneroute.core.network.ApiResult
import com.oneroute.data.model.WalletTransaction
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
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
    var loadedFromBackend by mutableStateOf(false)
        private set

    var remoteCommissionBalance by mutableStateOf<Double?>(null)
        private set
    var commissionRatePercent by mutableDoubleStateOf(5.0)
        private set
    var minCommissionBalance by mutableDoubleStateOf(1.0)
        private set
    var remoteTransactions by mutableStateOf<List<WalletTransaction>>(emptyList())
        private set

    private var syncJob: Job? = null
    private var overviewJob: Job? = null

    fun syncWalletOverviewOnly() {
        if (!state.isAuthenticated || !state.canUseDriverMode) return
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
        if (!state.isAuthenticated || !state.canUseDriverMode) return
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
                        applyOverview(overviewRes.data)
                        loadedFromBackend = true
                    }
                    is ApiResult.Failure -> {
                        errorMessage = overviewRes.error.message
                    }
                }

                val movementsRes = repository.getMovements()
                val movements = (movementsRes as? ApiResult.Success)?.data.orEmpty()
                remoteTransactions = movements
                    .sortedByDescending { it.createdAt }
                    .map(repository::toWalletTransaction)

                state.applyRemoteWallets(
                    commissions = remoteCommissionBalance ?: state.commissionWalletBalance,
                    ratePercent = commissionRatePercent,
                    minBalance = minCommissionBalance,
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
        monto: Double,
        proveedor: String = "yape",
        onResult: (Boolean, String) -> Unit = { _, _ -> }
    ) {
        if (monto <= 0.0) {
            onResult(false, "Ingresa un monto mayor a S/ 0.00 PEN.")
            return
        }
        if (!state.isAuthenticated) {
            val ok = state.rechargeCommissionWallet(monto)
            onResult(ok, if (ok) "Recarga acreditada" else "Monto invalido")
            return
        }
        scope.launch {
            busy = true
            errorMessage = null
            state.beginBlockingOperation(
                title = "Procesando recarga...",
                subtitle = "Acreditando saldo en tu billetera de comisiones",
                badge = "Comisiones"
            )
            try {
                when (val res = repository.rechargeWallet(monto = monto, proveedor = proveedor)) {
                    is ApiResult.Success -> {
                        val dto = res.data
                        syncWallets(force = true)
                        state.endBlockingOperation()
                        onResult(
                            true,
                            "Recarga de S/ ${String.format(Locale.US, "%.2f", dto.monto)} PEN acreditada en comisiones."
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

    fun resetSession() {
        syncJob?.cancel()
        syncJob = null
        overviewJob?.cancel()
        overviewJob = null
        busy = false
        errorMessage = null
        loadedFromBackend = false
        remoteCommissionBalance = null
        commissionRatePercent = 5.0
        minCommissionBalance = 1.0
        remoteTransactions = emptyList()
    }

    private fun applyOverview(overview: WalletOverviewDto) {
        val commissions = overview.billeteras
            .firstOrNull { it.tipo.equals("comisiones", ignoreCase = true) }
            ?.saldo ?: 0.0
        val rate = overview.porcentajeComision.takeIf { it > 0.0 } ?: 5.0
        val minBal = overview.saldoMinimoComisiones.takeIf { it > 0.0 } ?: 1.0

        remoteCommissionBalance = commissions
        commissionRatePercent = rate
        minCommissionBalance = minBal
        state.applyRemoteWallets(
            commissions = commissions,
            ratePercent = rate,
            minBalance = minBal,
            transactions = remoteTransactions
        )
    }
}
