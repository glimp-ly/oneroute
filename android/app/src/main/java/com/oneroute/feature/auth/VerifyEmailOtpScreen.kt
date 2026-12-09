package com.oneroute.feature.auth

import android.widget.Toast
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowForward
import androidx.compose.material.icons.rounded.Email
import androidx.compose.material.icons.rounded.MarkEmailRead
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.Shield
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.PrimaryPillButton
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.StatusPill
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.Route
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.OutlineSoft
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.PrimaryBlueDark
import com.oneroute.core.theme.PrimaryContainer
import com.oneroute.core.theme.SoftContainer
import com.oneroute.core.theme.TextMuted
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary
import com.oneroute.data.remote.auth.LocalAuthController
import kotlinx.coroutines.delay

@Composable
fun VerifyEmailOtpScreen(email: String, state: AppState, nav: AppNavigator) {
    val context = LocalContext.current
    val authController = LocalAuthController.current
    val targetEmail = email.trim().ifBlank { state.currentUser.email.trim() }
    var otp by rememberSaveable { mutableStateOf("") }
    var localError by rememberSaveable { mutableStateOf<String?>(null) }
    var resendGeneration by rememberSaveable { mutableIntStateOf(0) }
    var secondsLeft by rememberSaveable { mutableIntStateOf(60) }
    val focusRequester = remember { FocusRequester() }

    LaunchedEffect(resendGeneration) {
        while (secondsLeft > 0) {
            delay(1000L)
            secondsLeft--
        }
    }

    val errorMessage = localError ?: state.authError
    val canVerify = otp.length == 6 && !state.authBusy

    Scaffold(
        topBar = { AppTopBar("Verificar correo", showBrandLogo = true) },
        containerColor = CanvasBackground
    ) { padding ->
        ScreenList(
            padding = padding,
            modifier = Modifier.imePadding(),
            horizontalAlignment = Alignment.CenterHorizontally
        ) {
            item {
                StatusPill("Paso final de registro", container = SoftContainer, content = TextSecondary)
            }
            item {
                Box(Modifier.padding(top = 4.dp), contentAlignment = Alignment.Center) {
                    IconBubble(
                        icon = Icons.Rounded.MarkEmailRead,
                        size = 76,
                        container = PrimaryBlue,
                        tint = Color.White
                    )
                }
            }
            item {
                Text(
                    "Confirma tu correo electrónico",
                    style = MaterialTheme.typography.headlineMedium,
                    color = TextPrimary,
                    textAlign = TextAlign.Center
                )
                Spacer(Modifier.height(6.dp))
                Text(
                    "Hemos enviado un código de 6 dígitos a",
                    style = MaterialTheme.typography.bodyMedium,
                    color = TextSecondary,
                    textAlign = TextAlign.Center
                )
                Spacer(Modifier.height(2.dp))
                Text(
                    targetEmail,
                    style = MaterialTheme.typography.titleSmall,
                    color = TextPrimary,
                    textAlign = TextAlign.Center
                )
            }
            item {
                AppCard(container = SoftContainer, corner = 24) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(
                            Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically
                        ) {
                            Text("Código de verificación", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                            StatusPill("Cifrado TLS", container = PrimaryContainer, content = PrimaryBlueDark, icon = Icons.Rounded.Shield)
                        }

                        Box(Modifier.fillMaxWidth().clickable { focusRequester.requestFocus() }) {
                            BasicTextField(
                                value = otp,
                                onValueChange = { value ->
                                    if (value.length <= 6 && value.all(Char::isDigit)) {
                                        otp = value
                                        localError = null
                                        authController?.clearError()
                                    }
                                },
                                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                                modifier = Modifier.size(1.dp).focusRequester(focusRequester)
                            )
                            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                for (i in 0 until 6) {
                                    val ch = otp.getOrNull(i)?.toString() ?: "-"
                                    val active = otp.length == i
                                    Box(
                                        modifier = Modifier
                                            .weight(1f)
                                            .height(54.dp)
                                            .clip(RoundedCornerShape(14.dp))
                                            .background(if (active) Color.White else PrimaryContainer.copy(alpha = 0.7f))
                                            .border(
                                                width = if (active) 2.dp else 1.dp,
                                                color = if (active) PrimaryBlue else OutlineSoft,
                                                shape = RoundedCornerShape(14.dp)
                                            ),
                                        contentAlignment = Alignment.Center
                                    ) {
                                        Text(
                                            text = ch,
                                            style = MaterialTheme.typography.titleLarge,
                                            color = if (otp.getOrNull(i) != null) PrimaryBlueDark else TextMuted
                                        )
                                    }
                                }
                            }
                        }

                        EmailOtpResendCountdownRow(
                            secondsLeft = secondsLeft,
                            enabled = secondsLeft == 0 && !state.authBusy,
                            onResend = {
                                localError = null
                                if (authController != null) {
                                    authController.sendEmailVerificationOtp(
                                        email = targetEmail,
                                        onSuccess = {
                                            secondsLeft = 60
                                            resendGeneration++
                                            Toast.makeText(context, "Código reenviado a $targetEmail", Toast.LENGTH_SHORT).show()
                                        },
                                        onError = { msg -> localError = msg }
                                    )
                                } else {
                                    secondsLeft = 60
                                    resendGeneration++
                                    Toast.makeText(context, "Código reenviado a $targetEmail", Toast.LENGTH_SHORT).show()
                                }
                            }
                        )
                    }
                }
            }
            item {
                AppCard(corner = 24) {
                    Row(
                        Modifier.fillMaxWidth().padding(14.dp),
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                        verticalAlignment = Alignment.Top
                    ) {
                        IconBubble(Icons.Rounded.Email, size = 38, container = SoftContainer, tint = PrimaryBlue)
                        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                            Text("Revisa tu bandeja de entrada", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                            Text(
                                "Si no ves el correo en unos segundos, revisa spam o promociones. El código vence en 10 minutos.",
                                style = MaterialTheme.typography.bodySmall,
                                color = TextSecondary
                            )
                        }
                    }
                }
            }
            if (!errorMessage.isNullOrBlank()) {
                item {
                    AuthErrorBanner(errorMessage)
                }
            }
            item {
                PrimaryPillButton(
                    text = if (state.authBusy) "Verificando..." else "Verificar y continuar",
                    trailingIcon = Icons.AutoMirrored.Rounded.ArrowForward,
                    enabled = canVerify,
                    onClick = {
                        localError = null
                        if (authController != null) {
                            authController.verifyEmailOtp(
                                email = targetEmail,
                                code = otp,
                                onSuccess = {
                                    Toast.makeText(context, "Correo verificado correctamente", Toast.LENGTH_SHORT).show()
                                    nav.resetTo(Route.Home)
                                },
                                onError = { msg -> localError = msg }
                            )
                        } else {
                            Toast.makeText(context, "Correo verificado correctamente", Toast.LENGTH_SHORT).show()
                            nav.resetTo(Route.Home)
                        }
                    }
                )
            }
            item {
                Row(
                    horizontalArrangement = Arrangement.Center,
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.fillMaxWidth().padding(bottom = 8.dp)
                ) {
                    Text("¿Te equivocaste de correo? ", style = MaterialTheme.typography.bodyMedium, color = TextSecondary)
                    Text(
                        text = "Usar otra cuenta",
                        style = MaterialTheme.typography.labelLarge,
                        color = if (state.authBusy) TextMuted else PrimaryBlue,
                        modifier = Modifier.clickable(enabled = !state.authBusy) {
                            if (authController != null) {
                                authController.logout {
                                    nav.resetTo(Route.Login)
                                }
                            } else {
                                nav.resetTo(Route.Login)
                            }
                        }
                    )
                }
            }
        }
    }
}

@Composable
private fun EmailOtpResendCountdownRow(
    secondsLeft: Int,
    enabled: Boolean,
    onResend: () -> Unit
) {
    Row(
        Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            Icon(Icons.Rounded.Schedule, contentDescription = null, tint = TextMuted, modifier = Modifier.size(16.dp))
            Text(
                text = "Reenviar en ${"%02d:%02d".format(secondsLeft / 60, secondsLeft % 60)}",
                style = MaterialTheme.typography.bodySmall,
                color = TextSecondary
            )
        }
        Text(
            text = "Reenviar código",
            style = MaterialTheme.typography.labelLarge,
            color = if (enabled) PrimaryBlue else TextMuted,
            modifier = Modifier.clickable(enabled = enabled, onClick = onResend)
        )
    }
}
