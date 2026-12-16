package com.oneroute.feature.profile

import android.widget.Toast
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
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
import androidx.compose.material.icons.rounded.AddCard
import androidx.compose.material.icons.rounded.ArrowOutward
import androidx.compose.material.icons.rounded.Payments
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Verified
import androidx.compose.material.icons.rounded.Warning
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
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
import com.oneroute.core.theme.SuccessGreen
import com.oneroute.core.theme.TextMuted
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary
import com.oneroute.data.model.WalletType
import com.oneroute.data.remote.payments.LocalPaymentsController
import kotlinx.coroutines.launch
import java.util.Locale

private val rechargeAmountPresets = listOf("10", "20", "50", "100")
private val rechargeChannels = listOf("Yape", "Plin", "Tarjeta")

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun WalletPaymentsScreen(state: AppState, nav: AppNavigator) {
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

    var showRechargeDialog by remember { mutableStateOf(false) }
    var rechargeAmount by remember { mutableStateOf("20") }
    var selectedChannel by remember { mutableStateOf("Yape") }

    val commissionBalance = if (useBackend) {
        paymentsController.remoteCommissionBalance ?: state.commissionWalletBalance
    } else {
        state.commissionWalletBalance
    }
    val ratePercent = if (useBackend && paymentsController.loadedFromBackend) {
        paymentsController.commissionRatePercent
    } else {
        state.commissionRatePercent
    }
    val minBalance = if (useBackend && paymentsController.loadedFromBackend) {
        paymentsController.minCommissionBalance
    } else {
        state.minCommissionBalance
    }
    val rateLabel = formatRatePercent(ratePercent)

    val transactions = (if (useBackend && paymentsController.loadedFromBackend) {
        paymentsController.remoteTransactions
    } else {
        state.walletTransactions
    }).filter { it.walletType == WalletType.COMISIONES }

    val isBusy = paymentsController?.busy == true
    val lowCommissionAlert = (!useBackend || paymentsController.loadedFromBackend) && !state.canPublishTrip()

    if (showRechargeDialog) {
        AlertDialog(
            onDismissRequest = { if (!isBusy) showRechargeDialog = false },
            title = { Text("Recargar comisiones") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text(
                        "Acredita saldo en PEN para cubrir la comision del $rateLabel% por cada viaje publicado.",
                        style = MaterialTheme.typography.bodySmall,
                        color = TextSecondary
                    )
                    Text("Montos rapidos", style = MaterialTheme.typography.labelMedium, color = TextPrimary)
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp)
                    ) {
                        rechargeAmountPresets.forEach { preset ->
                            SelectChip(
                                text = "S/ $preset",
                                selected = rechargeAmount.trim() == preset,
                                onClick = { rechargeAmount = preset }
                            )
                        }
                    }
                    AppTextField(
                        value = rechargeAmount,
                        onValueChange = { rechargeAmount = it },
                        label = "Monto a recargar (PEN)",
                        keyboardType = KeyboardType.Number
                    )
                    Text("Canal de recarga", style = MaterialTheme.typography.labelMedium, color = TextPrimary)
                    Row(
                        Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(6.dp)
                    ) {
                        rechargeChannels.forEach { channel ->
                            SelectChip(
                                text = channel,
                                selected = selectedChannel == channel,
                                onClick = { selectedChannel = channel }
                            )
                        }
                    }
                }
            },
            confirmButton = {
                TextButton(
                    enabled = !isBusy,
                    onClick = {
                        val amount = rechargeAmount.toDoubleOrNull() ?: 0.0
                        if (useBackend) {
                            paymentsController.rechargeWallet(
                                monto = amount,
                                proveedor = selectedChannel.lowercase(Locale.ROOT)
                            ) { ok, message ->
                                Toast.makeText(context, message, Toast.LENGTH_SHORT).show()
                                if (ok) {
                                    showRechargeDialog = false
                                }
                            }
                        } else {
                            if (state.rechargeCommissionWallet(amount)) {
                                showRechargeDialog = false
                                Toast.makeText(
                                    context,
                                    "Recarga de S/ ${formatPen(amount)} PEN acreditada via $selectedChannel",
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
                TextButton(enabled = !isBusy, onClick = { showRechargeDialog = false }) { Text("Cancelar") }
            }
        )
    }

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Billetera de Comisiones",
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
                                TextButton(onClick = { paymentsController.syncWallets(force = true) }) {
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
                                    "BILLETERA DE COMISIONES (CONDUCTOR)",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = Color.White.copy(alpha = 0.85f)
                                )
                                if (useBackend) {
                                    Surface(
                                        onClick = { paymentsController.syncWallets(force = true) },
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
                                                contentDescription = "Actualizar saldo",
                                                tint = Color.White,
                                                modifier = Modifier.size(14.dp)
                                            )
                                            Text("Actualizar", style = MaterialTheme.typography.labelSmall, color = Color.White)
                                        }
                                    }
                                }
                            }

                            Text(
                                "S/ ${formatPen(commissionBalance)} PEN",
                                style = MaterialTheme.typography.headlineLarge,
                                color = Color.White
                            )

                            Text(
                                "Los pasajeros te pagan directamente (Efectivo, Yape, Plin, Bim u Otros) y OneRoute descuenta $rateLabel% por viaje de este saldo para publicar rutas y aceptar solicitudes.",
                                style = MaterialTheme.typography.bodySmall,
                                color = Color.White.copy(alpha = 0.9f)
                            )

                            StatusPill(
                                "Saldo minimo para operar: S/ ${formatPen(minBalance)} PEN",
                                container = Color.White.copy(alpha = 0.16f),
                                content = Color.White
                            )

                            Button(
                                onClick = { showRechargeDialog = true },
                                enabled = !isBusy,
                                shape = CircleShape,
                                colors = ButtonDefaults.buttonColors(
                                    containerColor = CardSurface,
                                    contentColor = PrimaryBlueDark
                                ),
                                modifier = Modifier.fillMaxWidth().height(48.dp)
                            ) {
                                Icon(Icons.Rounded.AddCard, contentDescription = null, modifier = Modifier.size(18.dp))
                                Text("  Recargar comisiones", style = MaterialTheme.typography.labelLarge)
                            }

                            Button(
                                onClick = { scope.launch { listState.animateScrollToItem(3) } },
                                shape = CircleShape,
                                colors = ButtonDefaults.buttonColors(
                                    containerColor = Color.White.copy(alpha = 0.16f),
                                    contentColor = Color.White
                                ),
                                modifier = Modifier.fillMaxWidth().height(44.dp)
                            ) {
                                Icon(Icons.AutoMirrored.Rounded.ReceiptLong, contentDescription = null, modifier = Modifier.size(18.dp))
                                Text("  Ver movimientos de comisiones", style = MaterialTheme.typography.labelLarge)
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
                                    "Saldo insuficiente en tu Billetera de Comisiones: recarga al menos S/ ${formatPen(minBalance)} PEN para publicar rutas o aceptar viajes.",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = DangerRed
                                )
                            }
                        }
                    }
                }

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
                                    IconBubble(Icons.Rounded.Payments, size = 36, container = PrimaryContainer, tint = PrimaryBlueDark)
                                    Column {
                                        Text("Cobro directo y comision $rateLabel%", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                                        Text("Modelo conductor-pasajero en PEN", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                    }
                                }
                                StatusPill(
                                    "Comision $rateLabel%",
                                    container = PrimaryContainer,
                                    content = PrimaryBlueDark,
                                    icon = Icons.Rounded.Verified
                                )
                            }

                            Surface(color = CardSurface, shape = RoundedCornerShape(16.dp), modifier = Modifier.fillMaxWidth()) {
                                Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                    Text(
                                        "Pago directo P2P: cada pasajero te abona el monto completo del tramo por Efectivo, Yape, Plin, Bim u Otros.",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = TextSecondary
                                    )
                                    Text(
                                        "Descuento de plataforma: OneRoute debita el $rateLabel% desde tu Billetera de Comisiones al confirmar el viaje.",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = TextSecondary
                                    )
                                }
                            }
                        }
                    }
                }

                item {
                    SectionHeader("Movimientos de comisiones", badge = transactions.size.toString())
                }

                if (transactions.isEmpty()) {
                    item {
                        AppCard(container = SoftContainer, corner = 18) {
                            Column(
                                Modifier.padding(18.dp).fillMaxWidth(),
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(6.dp)
                            ) {
                                IconBubble(Icons.AutoMirrored.Rounded.ReceiptLong, size = 40, container = CardSurface, tint = TextMuted)
                                Text(
                                    "Aun no tienes recargas ni cobros de comision registrados.",
                                    style = MaterialTheme.typography.titleSmall,
                                    color = TextPrimary
                                )
                                Text(
                                    "Tus recargas y descuentos del $rateLabel% por viaje apareceran aqui.",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = TextSecondary
                                )
                            }
                        }
                    }
                } else {
                    items(transactions, key = { it.id }) { tx ->
                        AppCard(container = SoftContainer, corner = 18) {
                            Row(
                                Modifier.padding(14.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp)
                            ) {
                                val icon = if (tx.amount >= 0) Icons.Rounded.AddCard else Icons.Rounded.ArrowOutward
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

private fun formatPen(amount: Double): String = String.format(Locale.US, "%.2f", amount)

private fun formatRatePercent(rate: Double): String =
    if (rate % 1.0 == 0.0) rate.toInt().toString() else String.format(Locale.US, "%.2f", rate)
