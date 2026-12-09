package com.oneroute.feature.profile

import android.widget.Toast
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ReceiptLong
import androidx.compose.material.icons.rounded.AccountBalance
import androidx.compose.material.icons.rounded.AddCard
import androidx.compose.material.icons.rounded.AirlineSeatReclineNormal
import androidx.compose.material.icons.rounded.ArrowOutward
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.DirectionsCar
import androidx.compose.material.icons.rounded.Groups
import androidx.compose.material.icons.rounded.LocalOffer
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.Payments
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.SwapHoriz
import androidx.compose.material.icons.rounded.Verified
import androidx.compose.material.icons.rounded.Warning
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.PrimaryTabRow
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Tab
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTextField
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.SectionHeader
import com.oneroute.core.components.SelectChip
import com.oneroute.core.components.StatusPill
import com.oneroute.core.components.TonalPillButton
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.CardSurface
import com.oneroute.core.theme.DangerContainer
import com.oneroute.core.theme.DangerRed
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.PrimaryBlueDark
import com.oneroute.core.theme.PrimaryContainer
import com.oneroute.core.theme.SoftContainer
import com.oneroute.core.theme.SuccessContainer
import com.oneroute.core.theme.SuccessGreen
import com.oneroute.core.theme.TextMuted
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary
import com.oneroute.core.theme.WarningAmber
import com.oneroute.core.theme.WarningContainer
import com.oneroute.data.model.PaymentKind
import com.oneroute.data.model.WalletType
import com.oneroute.data.remote.payments.LocalPaymentsController
import com.oneroute.data.remote.payments.RetainedCreditDto
import kotlinx.coroutines.launch
import java.time.Duration
import java.time.Instant
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

private data class WithdrawMethodOption(
    val code: String,
    val label: String,
    val defaultEntity: String,
    val accountLabel: String
)

private val withdrawMethodOptions = listOf(
    WithdrawMethodOption("cci", "CCI", "BCP", "Cuenta CCI (20 digitos)"),
    WithdrawMethodOption("yape", "Yape", "Yape", "Celular Yape (9XXXXXXXX)"),
    WithdrawMethodOption("plin", "Plin", "Plin", "Celular Plin (9XXXXXXXX)"),
    WithdrawMethodOption("transferencia_bancaria", "Banco", "Interbank", "Numero de cuenta")
)

@Composable
fun WalletPaymentsScreen(state: AppState, nav: AppNavigator, focusedMovementId: String? = null) {
    val context = LocalContext.current
    val listState = rememberLazyListState()
    val scope = rememberCoroutineScope()
    val paymentsController = LocalPaymentsController.current
    val useBackend = state.isAuthenticated && paymentsController != null

    LaunchedEffect(paymentsController, state.isAuthenticated) {
        if (state.isAuthenticated) {
            paymentsController?.syncWallets()
        }
    }

    val availableWallets = if (state.driverModeEnabled) {
        listOf(WalletType.GANANCIAS, WalletType.COMISIONES, WalletType.PASAJERO)
    } else {
        listOf(WalletType.PASAJERO)
    }
    var selectedWalletTab by remember(state.driverModeEnabled, focusedMovementId) {
        mutableIntStateOf(if (focusedMovementId == null) 0 else availableWallets.indexOf(WalletType.PASAJERO))
    }
    var withdrawDialog by remember { mutableStateOf(false) }
    var withdrawAmount by remember { mutableStateOf("50") }
    var withdrawMethodCode by remember { mutableStateOf("cci") }
    var withdrawEntity by remember { mutableStateOf("BCP") }
    var withdrawAccount by remember { mutableStateOf("") }
    var rechargeTarget by remember { mutableStateOf<WalletType?>(null) }
    var rechargeAmount by remember { mutableStateOf("50") }
    var promoCodeInput by remember { mutableStateOf("") }
    var promoReferenceAmount by remember { mutableStateOf("20") }

    val passengerBalance = if (useBackend) {
        paymentsController.remotePassengerBalance ?: 0.0
    } else {
        state.passengerWalletBalance
    }
    val earningsBalance = if (useBackend) {
        paymentsController.remoteEarningsBalance ?: 0.0
    } else {
        state.earningsWalletBalance
    }
    val commissionBalance = if (useBackend) {
        paymentsController.remoteCommissionBalance ?: 0.0
    } else {
        state.commissionWalletBalance
    }

    val activeWallet = availableWallets.getOrElse(selectedWalletTab) { availableWallets.first() }
    val activeBalance = when (activeWallet) {
        WalletType.PASAJERO -> passengerBalance
        WalletType.GANANCIAS -> earningsBalance
        WalletType.COMISIONES -> commissionBalance
    }
    val filteredTxs = (if (useBackend) {
        paymentsController.remoteTransactions.filter { it.walletType == activeWallet }
    } else {
        state.walletTransactions.filter { it.walletType == activeWallet }
    }).sortedByDescending { it.id == focusedMovementId }
    val isBusy = paymentsController?.busy == true
    val lowCommissionAlert = if (useBackend) {
        state.driverModeEnabled && paymentsController.loadedFromBackend && commissionBalance <= 0.0
    } else {
        !state.canPublishTrip()
    }

    if (withdrawDialog) {
        val currentOption = withdrawMethodOptions.firstOrNull { it.code == withdrawMethodCode }
            ?: withdrawMethodOptions.first()
        AlertDialog(
            onDismissRequest = { if (!isBusy) withdrawDialog = false },
            title = { Text("Retirar de Billetera Ganancias") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        "Disponible: S/ ${formatPen(earningsBalance)} PEN",
                        style = MaterialTheme.typography.bodySmall,
                        color = TextSecondary
                    )
                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            withdrawMethodOptions.take(2).forEach { opt ->
                                SelectChip(
                                    text = opt.label,
                                    selected = withdrawMethodCode == opt.code,
                                    onClick = {
                                        withdrawMethodCode = opt.code
                                        withdrawEntity = opt.defaultEntity
                                    }
                                )
                            }
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            withdrawMethodOptions.drop(2).forEach { opt ->
                                SelectChip(
                                    text = opt.label,
                                    selected = withdrawMethodCode == opt.code,
                                    onClick = {
                                        withdrawMethodCode = opt.code
                                        withdrawEntity = opt.defaultEntity
                                    }
                                )
                            }
                        }
                    }
                    AppTextField(
                        value = withdrawEntity,
                        onValueChange = { withdrawEntity = it },
                        label = "Entidad financiera (BCP, Interbank, Yape, Plin)"
                    )
                    AppTextField(
                        value = withdrawAccount,
                        onValueChange = { withdrawAccount = it },
                        label = currentOption.accountLabel
                    )
                    AppTextField(
                        value = withdrawAmount,
                        onValueChange = { withdrawAmount = it },
                        label = "Monto a retirar (PEN)",
                        keyboardType = KeyboardType.Number
                    )
                }
            },
            confirmButton = {
                TextButton(
                    enabled = !isBusy,
                    onClick = {
                        val amount = withdrawAmount.toDoubleOrNull() ?: 0.0
                        if (useBackend) {
                            paymentsController.withdrawEarnings(
                                monto = amount,
                                metodoRetiro = withdrawMethodCode,
                                entidad = withdrawEntity,
                                cuenta = withdrawAccount
                            ) { ok, message ->
                                Toast.makeText(context, message, Toast.LENGTH_SHORT).show()
                                if (ok) {
                                    withdrawDialog = false
                                }
                            }
                        } else {
                            if (state.withdrawToBank(amount, "Retiro ${currentOption.label}")) {
                                withdrawDialog = false
                                Toast.makeText(
                                    context,
                                    "Retiro por S/ ${formatPen(amount)} PEN enviado",
                                    Toast.LENGTH_SHORT
                                ).show()
                            } else {
                                Toast.makeText(context, "Monto invalido o saldo insuficiente", Toast.LENGTH_SHORT).show()
                            }
                        }
                    }
                ) { Text("Confirmar retiro") }
            },
            dismissButton = {
                TextButton(enabled = !isBusy, onClick = { withdrawDialog = false }) { Text("Cancelar") }
            }
        )
    }

    if (rechargeTarget != null) {
        val target = rechargeTarget!!
        AlertDialog(
            onDismissRequest = { if (!isBusy) rechargeTarget = null },
            title = { Text("Recargar ${target.label}") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        if (target == WalletType.COMISIONES) {
                            "Cubre las comisiones de tus viajes cobrados en efectivo."
                        } else {
                            "Usa este saldo interno en PEN para pagar total o parcialmente tus reservas."
                        },
                        style = MaterialTheme.typography.bodySmall,
                        color = TextSecondary
                    )
                    AppTextField(
                        value = rechargeAmount,
                        onValueChange = { rechargeAmount = it },
                        label = "Monto a recargar (PEN)",
                        keyboardType = KeyboardType.Number
                    )
                }
            },
            confirmButton = {
                TextButton(
                    enabled = !isBusy,
                    onClick = {
                        val amount = rechargeAmount.toDoubleOrNull() ?: 0.0
                        val tipoBackend = if (target == WalletType.COMISIONES) "comisiones" else "pasajero"
                        if (useBackend) {
                            paymentsController.rechargeWallet(tipoBackend, amount) { ok, message ->
                                Toast.makeText(context, message, Toast.LENGTH_SHORT).show()
                                if (ok) {
                                    rechargeTarget = null
                                }
                            }
                        } else {
                            val ok = if (target == WalletType.COMISIONES) {
                                state.rechargeCommissionWallet(amount)
                            } else {
                                state.rechargePassengerWallet(amount)
                            }
                            if (ok) {
                                rechargeTarget = null
                                Toast.makeText(
                                    context,
                                    "Recarga de S/ ${formatPen(amount)} PEN acreditada",
                                    Toast.LENGTH_SHORT
                                ).show()
                            } else {
                                Toast.makeText(context, "Ingresa un monto valido", Toast.LENGTH_SHORT).show()
                            }
                        }
                    }
                ) { Text("Recargar ahora") }
            },
            dismissButton = {
                TextButton(enabled = !isBusy, onClick = { rechargeTarget = null }) { Text("Cancelar") }
            }
        )
    }

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Billeteras y Pagos",
                showBrandLogo = true,
                onBack = { nav.back() },
                onClose = { nav.back() },
                avatarInitials = state.currentUser.initials,
                onAvatarClick = { nav.selectTab(MainTab.PERFIL) }
            )
        },
        containerColor = CanvasBackground
    ) { padding ->
        Column(Modifier.padding(top = padding.calculateTopPadding())) {
            if (availableWallets.size > 1) {
                PrimaryTabRow(
                    selectedTabIndex = selectedWalletTab,
                    containerColor = CardSurface,
                    contentColor = PrimaryBlue
                ) {
                    availableWallets.forEachIndexed { idx, wallet ->
                        val title = when (wallet) {
                            WalletType.PASAJERO -> "Pasajero"
                            WalletType.GANANCIAS -> "Ganancias"
                            WalletType.COMISIONES -> "Comisiones"
                        }
                        Tab(
                            selected = selectedWalletTab == idx,
                            onClick = { selectedWalletTab = idx },
                            text = { Text(title) }
                        )
                    }
                }
            }

            if (isBusy) {
                LinearProgressIndicator(
                    modifier = Modifier.fillMaxWidth(),
                    color = PrimaryBlue,
                    trackColor = PrimaryContainer
                )
            }

            ScreenList(
                padding = PaddingValues(bottom = padding.calculateBottomPadding()),
                listState = listState
            ) {
                if (focusedMovementId != null) {
                    val movement = paymentsController?.remoteTransactions?.firstOrNull { it.id == focusedMovementId }
                    item {
                        AppCard(container = PrimaryContainer) {
                            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                Text("Reembolso", style = MaterialTheme.typography.titleSmall)
                                Text(
                                    movement?.let { "${it.statusLabel} · ${it.title}" }
                                        ?: "Consulta este reembolso en los movimientos de tu billetera de pasajero.",
                                    style = MaterialTheme.typography.bodySmall
                                )
                            }
                        }
                    }
                }
                if (useBackend && !paymentsController.errorMessage.isNullOrBlank()) {
                    item {
                        AppCard(container = DangerContainer, corner = 18) {
                            Row(
                                Modifier.padding(14.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp)
                            ) {
                                Icon(Icons.Rounded.Warning, contentDescription = null, tint = DangerRed)
                                Text(
                                    paymentsController.errorMessage.orEmpty(),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = DangerRed,
                                    modifier = Modifier.weight(1f)
                                )
                                TextButton(onClick = { paymentsController.syncWallets() }) {
                                    Text("Reintentar", color = DangerRed)
                                }
                            }
                        }
                    }
                }

                item {
                    Box(
                        Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(26.dp))
                            .background(Brush.linearGradient(listOf(PrimaryBlue, PrimaryBlueDark)))
                            .padding(18.dp)
                    ) {
                        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                            Row(
                                Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Text(
                                    activeWallet.label.uppercase(Locale.ROOT),
                                    style = MaterialTheme.typography.labelSmall,
                                    color = Color.White.copy(alpha = 0.8f)
                                )
                                if (useBackend) {
                                    Surface(
                                        onClick = { paymentsController.syncWallets() },
                                        color = Color.White.copy(alpha = 0.16f),
                                        shape = CircleShape
                                    ) {
                                        Row(
                                            Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(4.dp)
                                        ) {
                                            Icon(
                                                Icons.Rounded.Refresh,
                                                contentDescription = "Actualizar saldos",
                                                tint = Color.White,
                                                modifier = Modifier.size(14.dp)
                                            )
                                            Text("Actualizar", style = MaterialTheme.typography.labelSmall, color = Color.White)
                                        }
                                    }
                                }
                            }
                            Text(
                                "S/ ${formatPen(activeBalance)} PEN",
                                style = MaterialTheme.typography.headlineLarge,
                                color = Color.White
                            )
                            val subtitle = when (activeWallet) {
                                WalletType.PASAJERO -> "Credito interno para viajes futuros (no retirable)"
                                WalletType.GANANCIAS -> "Neto de cobros digitales (retiro por CCI, Yape, Plin o banco)"
                                WalletType.COMISIONES -> "Saldo para cubrir comisiones de viajes en efectivo"
                            }
                            StatusPill(subtitle, container = Color.White.copy(alpha = 0.16f), content = Color.White)

                            when (activeWallet) {
                                WalletType.GANANCIAS -> {
                                    Button(
                                        onClick = { withdrawDialog = true },
                                        enabled = !isBusy,
                                        shape = CircleShape,
                                        colors = ButtonDefaults.buttonColors(
                                            containerColor = CardSurface,
                                            contentColor = PrimaryBlueDark
                                        ),
                                        modifier = Modifier.fillMaxWidth().height(48.dp)
                                    ) {
                                        Icon(Icons.Rounded.SwapHoriz, contentDescription = null, modifier = Modifier.size(18.dp))
                                        Text("  Retirar fondos (CCI / Yape / Plin)", style = MaterialTheme.typography.labelLarge)
                                    }
                                }
                                WalletType.COMISIONES, WalletType.PASAJERO -> {
                                    Button(
                                        onClick = { rechargeTarget = activeWallet },
                                        enabled = !isBusy,
                                        shape = CircleShape,
                                        colors = ButtonDefaults.buttonColors(
                                            containerColor = CardSurface,
                                            contentColor = PrimaryBlueDark
                                        ),
                                        modifier = Modifier.fillMaxWidth().height(48.dp)
                                    ) {
                                        Icon(Icons.Rounded.AddCard, contentDescription = null, modifier = Modifier.size(18.dp))
                                        Text("  Recargar ${activeWallet.label}", style = MaterialTheme.typography.labelLarge)
                                    }
                                }
                            }

                            Button(
                                onClick = { scope.launch { listState.animateScrollToItem(5) } },
                                shape = CircleShape,
                                colors = ButtonDefaults.buttonColors(
                                    containerColor = Color.White.copy(alpha = 0.16f),
                                    contentColor = Color.White
                                ),
                                modifier = Modifier.fillMaxWidth().height(44.dp)
                            ) {
                                Icon(Icons.AutoMirrored.Rounded.ReceiptLong, contentDescription = null, modifier = Modifier.size(18.dp))
                                Text("  Ver movimientos de ${activeWallet.label}", style = MaterialTheme.typography.labelLarge)
                            }
                        }
                    }
                }

                if (lowCommissionAlert) {
                    item {
                        AppCard(container = DangerContainer, corner = 18) {
                            Row(
                                Modifier.padding(14.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp)
                            ) {
                                Icon(Icons.Rounded.Warning, contentDescription = null, tint = DangerRed)
                                Text(
                                    "Saldo insuficiente en Billetera de Comisiones: recarga para poder publicar nuevos viajes.",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = DangerRed
                                )
                            }
                        }
                    }
                }

                if (useBackend) {
                    val credits = paymentsController.retainedCredits
                    if (credits.isNotEmpty()) {
                        item {
                            SectionHeader("Creditos retenidos (24 h)", badge = credits.size.toString())
                        }
                        items(credits, key = { it.reembolsoId }) { credit ->
                            RetainedCreditCard(credit)
                        }
                    }
                } else if (state.pendingCredits.isNotEmpty()) {
                    item {
                        SectionHeader("Creditos retenidos (24 h)", badge = state.pendingCredits.size.toString())
                    }
                    items(state.pendingCredits, key = { it.id }) { credit ->
                        AppCard(container = WarningContainer, corner = 18) {
                            Row(
                                Modifier.padding(14.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp)
                            ) {
                                IconBubble(Icons.Rounded.Schedule, size = 36, container = CardSurface, tint = WarningAmber)
                                Column(Modifier.weight(1f)) {
                                    Text(credit.description, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                    Text(
                                        "Se acredita a Saldo Pasajero en ${credit.availableInHours} h",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = TextSecondary
                                    )
                                }
                                Text("+S/ ${formatPen(credit.amount)}", style = MaterialTheme.typography.titleSmall, color = WarningAmber)
                            }
                        }
                    }
                }

                // Promo Code Validation Card (POST /api/v1/promotions/validate)
                item {
                    AppCard(container = SoftContainer, corner = 22) {
                        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            Row(
                                Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                                ) {
                                    IconBubble(Icons.Rounded.LocalOffer, size = 36, container = PrimaryContainer, tint = PrimaryBlueDark)
                                    Column {
                                        Text("Codigo promocional", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                                        Text("Aplica descuentos en S/ PEN a tu proximo viaje", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                    }
                                }
                            }
                            Row(
                                Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(8.dp)
                            ) {
                                Box(Modifier.weight(1.4f)) {
                                    AppTextField(
                                        value = promoCodeInput,
                                        onValueChange = { promoCodeInput = it.uppercase(Locale.ROOT) },
                                        label = "Codigo promo"
                                    )
                                }
                                Box(Modifier.weight(1f)) {
                                    AppTextField(
                                        value = promoReferenceAmount,
                                        onValueChange = { promoReferenceAmount = it },
                                        label = "Tarifa ref. (PEN)",
                                        keyboardType = KeyboardType.Number
                                    )
                                }
                            }
                            TonalPillButton(
                                text = if (isBusy) "Validando codigo..." else "Validar codigo promocional",
                                icon = Icons.Rounded.LocalOffer,
                                onClick = {
                                    if (!isBusy) {
                                        val refAmount = promoReferenceAmount.toDoubleOrNull() ?: 20.0
                                        if (paymentsController != null) {
                                            paymentsController.validatePromo(
                                                codigo = promoCodeInput,
                                                onResult = { _, msg ->
                                                    Toast.makeText(context, msg, Toast.LENGTH_SHORT).show()
                                                },
                                                monto = refAmount
                                            )
                                        } else {
                                            Toast.makeText(
                                                context,
                                                "Inicia sesion para validar codigos promocionales.",
                                                Toast.LENGTH_SHORT
                                            ).show()
                                        }
                                    }
                                }
                            )
                            val promo = paymentsController?.lastPromo
                            if (promo != null) {
                                Surface(
                                    color = SuccessContainer,
                                    shape = RoundedCornerShape(14.dp),
                                    modifier = Modifier.fillMaxWidth()
                                ) {
                                    Row(
                                        Modifier.padding(12.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(10.dp)
                                    ) {
                                        Icon(Icons.Rounded.Verified, contentDescription = null, tint = SuccessGreen)
                                        Column(Modifier.weight(1f)) {
                                            Text(
                                                "${promo.codigo} - ${promo.nombre.ifBlank { "Promocion valida" }}",
                                                style = MaterialTheme.typography.titleSmall,
                                                color = TextPrimary
                                            )
                                            val remainingInfo = promo.usosRestantes?.let { " | Usos restantes: $it" }.orEmpty()
                                            Text(
                                                "Descuento: S/ ${formatPen(promo.descuento)} PEN | Total estimado: S/ ${formatPen(promo.montoFinal)} PEN$remainingInfo",
                                                style = MaterialTheme.typography.bodySmall,
                                                color = TextSecondary
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                if (state.driverModeEnabled || !useBackend) {
                    item {
                        AppCard(container = SoftContainer, corner = 22) {
                            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                Row(
                                    Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                    verticalAlignment = Alignment.CenterVertically
                                ) {
                                    Text("Canales de Retiro (Ganancias)", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                                    StatusPill(
                                        if (state.driverApproved || !useBackend) "Habilitado" else "Solo conductores",
                                        container = PrimaryContainer,
                                        content = PrimaryBlueDark,
                                        icon = Icons.Rounded.Verified
                                    )
                                }
                                Surface(color = CardSurface, shape = RoundedCornerShape(16.dp), modifier = Modifier.fillMaxWidth()) {
                                    Row(
                                        Modifier.padding(12.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(12.dp)
                                    ) {
                                        IconBubble(Icons.Rounded.AccountBalance, size = 40, container = PrimaryContainer, tint = PrimaryBlueDark)
                                        Column(Modifier.weight(1f)) {
                                            Text(
                                                "CCI Interbancario, Yape, Plin y Transferencia",
                                                style = MaterialTheme.typography.titleSmall,
                                                color = TextPrimary
                                            )
                                            Text(
                                                "Indica tu entidad y cuenta destino al confirmar cada retiro en PEN.",
                                                style = MaterialTheme.typography.bodySmall,
                                                color = TextSecondary
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                item {
                    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text("Metodos de Pago (Digital, Billetera, Efectivo, Mixto)", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                        Text("El cobro digital se ejecuta recien al confirmar tu abordaje", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                    }
                    Spacer(Modifier.height(10.dp))
                    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        state.paymentMethods.forEach { method ->
                            val selected = method.id == state.selectedPaymentId
                            AppCard(onClick = { state.selectPayment(method.id) }, container = SoftContainer, corner = 18) {
                                Row(
                                    Modifier.padding(14.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp)
                                ) {
                                    Surface(color = CardSurface, shape = RoundedCornerShape(10.dp)) {
                                        val tag = when (method.kind) {
                                            PaymentKind.MASTERCARD -> "MC"
                                            PaymentKind.VISA -> "VISA"
                                            PaymentKind.GOOGLE_PAY -> "G Pay"
                                            PaymentKind.CASH -> "S/"
                                            PaymentKind.WALLET -> "SALDO"
                                            PaymentKind.MIXED -> "MIXTO"
                                        }
                                        Text(
                                            tag,
                                            style = MaterialTheme.typography.labelLarge,
                                            color = PrimaryBlueDark,
                                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 8.dp)
                                        )
                                    }
                                    Column(Modifier.weight(1f)) {
                                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                            Text(method.name, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                            if (selected) StatusPill("Predeterminada", container = PrimaryContainer, content = PrimaryBlueDark)
                                        }
                                        Text(method.detail, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                    }
                                    if (selected) {
                                        Icon(Icons.Rounded.CheckCircle, contentDescription = "Seleccionada", tint = PrimaryBlue)
                                    } else {
                                        Icon(Icons.Rounded.MoreVert, contentDescription = null, tint = TextMuted)
                                    }
                                }
                            }
                        }
                    }
                }

                item {
                    SectionHeader("Movimientos (${activeWallet.label})", badge = filteredTxs.size.toString())
                }

                if (filteredTxs.isEmpty()) {
                    item {
                        AppCard(container = SoftContainer, corner = 18) {
                            Column(
                                Modifier.padding(18.dp).fillMaxWidth(),
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(6.dp)
                            ) {
                                IconBubble(Icons.AutoMirrored.Rounded.ReceiptLong, size = 40, container = CardSurface, tint = TextMuted)
                                Text(
                                    "Aun no tienes movimientos en ${activeWallet.label}",
                                    style = MaterialTheme.typography.titleSmall,
                                    color = TextPrimary
                                )
                                Text(
                                    "Tus recargas, cobros, reembolsos y retiros en PEN apareceran aqui.",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = TextSecondary
                                )
                            }
                        }
                    }
                } else {
                    items(filteredTxs, key = { it.id }) { tx ->
                        AppCard(container = SoftContainer, corner = 18) {
                            Row(
                                Modifier.padding(14.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp)
                            ) {
                                val icon = when {
                                    tx.amount < 0 && tx.title.contains("Retiro", ignoreCase = true) -> Icons.Rounded.ArrowOutward
                                    tx.amount < 0 -> Icons.Rounded.AirlineSeatReclineNormal
                                    tx.walletType == WalletType.COMISIONES -> Icons.Rounded.Payments
                                    tx.subtitle.contains("pasajeros", ignoreCase = true) -> Icons.Rounded.Groups
                                    else -> Icons.Rounded.DirectionsCar
                                }
                                IconBubble(icon, size = 40, container = CardSurface, tint = PrimaryBlueDark)
                                Column(Modifier.weight(1f)) {
                                    Text(tx.title, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                    Text(tx.subtitle, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                }
                                Column(horizontalAlignment = Alignment.End) {
                                    val formatted = if (tx.amount >= 0) {
                                        "+ S/ ${formatPen(tx.amount)}"
                                    } else {
                                        "- S/ ${formatPen(-tx.amount)}"
                                    }
                                    Text(
                                        formatted,
                                        style = MaterialTheme.typography.titleSmall,
                                        color = if (tx.amount >= 0) PrimaryBlue else TextPrimary
                                    )
                                    Text(
                                        tx.statusLabel,
                                        style = MaterialTheme.typography.labelSmall,
                                        color = if (tx.statusLabel == "Exitoso" || tx.statusLabel == "Disponible") {
                                            SuccessGreen
                                        } else {
                                            TextMuted
                                        }
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun RetainedCreditCard(credit: RetainedCreditDto) {
    AppCard(container = WarningContainer, corner = 18) {
        Row(
            Modifier.padding(14.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            IconBubble(Icons.Rounded.Schedule, size = 36, container = CardSurface, tint = WarningAmber)
            Column(Modifier.weight(1f)) {
                Text(
                    credit.motivo.ifBlank { "Credito retenido en revision" },
                    style = MaterialTheme.typography.titleSmall,
                    color = TextPrimary
                )
                Text(
                    formatRetainedAvailability(credit.disponibleAt, credit.estado),
                    style = MaterialTheme.typography.bodySmall,
                    color = TextSecondary
                )
            }
            Text(
                "+S/ ${formatPen(credit.monto)}",
                style = MaterialTheme.typography.titleSmall,
                color = WarningAmber
            )
        }
    }
}

private val limaZone = ZoneId.of("America/Lima")
private val availabilityFmt = DateTimeFormatter.ofPattern("dd/MM HH:mm")

private fun formatPen(amount: Double): String = String.format(Locale.US, "%.2f", amount)

private fun formatRetainedAvailability(disponibleAt: String?, estado: String): String {
    if (disponibleAt.isNullOrBlank()) {
        return "Estado: ${estado.replace('_', ' ')} (regla 24 h)"
    }
    return try {
        val target = OffsetDateTime.parse(disponibleAt)
        val hoursLeft = Duration.between(Instant.now(), target.toInstant()).toHours()
        val limaLabel = target.atZoneSameInstant(limaZone).format(availabilityFmt)
        if (hoursLeft > 0) {
            "Disponible en ~$hoursLeft h ($limaLabel hrs)"
        } else {
            "Disponible desde $limaLabel hrs"
        }
    } catch (_: Exception) {
        "Disponible pronto (regla 24 h)"
    }
}
