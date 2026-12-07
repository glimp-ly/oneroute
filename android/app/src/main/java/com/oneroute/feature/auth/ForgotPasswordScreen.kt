package com.oneroute.feature.auth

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
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowForward
import androidx.compose.material.icons.automirrored.rounded.Chat
import androidx.compose.material.icons.rounded.AlternateEmail
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.Email
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.Phone
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.RadioButtonDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.oneroute.BuildConfig
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTextField
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.PrimaryPillButton
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.SelectableRow
import com.oneroute.core.components.StatusPill
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.Route
import com.oneroute.data.remote.auth.LocalAuthController
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.PrimaryContainer
import com.oneroute.core.theme.SoftContainer
import com.oneroute.core.theme.TextMuted
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary

@Composable
fun ForgotPasswordScreen(nav: AppNavigator) {
    val context = LocalContext.current
    val authController = LocalAuthController.current
    var channel by rememberSaveable { mutableIntStateOf(0) }
    var email by rememberSaveable {
        mutableStateOf(if (BuildConfig.DEBUG) "sofia.morales@ejemplo.pe" else "")
    }
    var phone by rememberSaveable {
        mutableStateOf(if (BuildConfig.DEBUG) "+51 987 654 321" else "")
    }
    var localError by rememberSaveable { mutableStateOf<String?>(null) }

    val contact = if (channel == 0) email.trim() else phone.trim()
    val valid = if (channel == 0) isValidEmail(email) else phone.count { it.isDigit() } >= 9

    Scaffold(
        topBar = { AppTopBar("Recuperar Contraseña", showBrandLogo = true, onBack = { nav.back() }) },
        containerColor = CanvasBackground
    ) { padding ->
        ScreenList(padding, modifier = Modifier.imePadding(), horizontalAlignment = Alignment.CenterHorizontally) {
            item {
                StatusPill("Seguridad y Cuenta", container = SoftContainer, content = TextSecondary)
            }
            item {
                Box(Modifier.padding(top = 4.dp), contentAlignment = Alignment.Center) {
                    IconBubble(Icons.Rounded.Lock, size = 76, container = PrimaryBlue, tint = androidx.compose.ui.graphics.Color.White)
                }
            }
            item {
                Text("¿Olvidaste tu contraseña?", style = MaterialTheme.typography.headlineMedium, color = TextPrimary, textAlign = TextAlign.Center)
                Spacer(Modifier.height(6.dp))
                Text(
                    "No te preocupes, ingresa tu correo electrónico o teléfono registrado y te enviaremos un código de verificación para restablecerla.",
                    style = MaterialTheme.typography.bodyMedium,
                    color = TextSecondary,
                    textAlign = TextAlign.Center
                )
            }
            item {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    ChannelOption(
                        selected = channel == 0,
                        icon = Icons.Rounded.Email,
                        title = "Enviar por Correo",
                        subtitle = email.ifBlank { "Ingresa tu correo registrado" },
                        onClick = { channel = 0 }
                    )
                    ChannelOption(
                        selected = channel == 1,
                        icon = Icons.AutoMirrored.Rounded.Chat,
                        title = "Enviar por SMS / WhatsApp",
                        subtitle = phone.ifBlank { "Ingresa tu teléfono registrado" },
                        onClick = { channel = 1 }
                    )
                }
            }
            item {
                AppTextField(
                    value = if (channel == 0) email else phone,
                    onValueChange = { if (channel == 0) email = it else phone = it },
                    label = if (channel == 0) "Correo electrónico registrado" else "Teléfono registrado",
                    leadingIcon = if (channel == 0) Icons.Rounded.AlternateEmail else Icons.Rounded.Phone,
                    keyboardType = if (channel == 0) KeyboardType.Email else KeyboardType.Phone,
                    supportingText = "Asegúrate de tener acceso a esta bandeja.",
                    trailing = {
                        if (valid) Icon(Icons.Rounded.CheckCircle, contentDescription = null, tint = PrimaryBlue)
                    }
                )
            }
            item {
                AppCard(container = SoftContainer, corner = 20) {
                    Row(Modifier.padding(14.dp), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.Top) {
                        IconBubble(Icons.Rounded.Schedule, size = 36, container = PrimaryContainer, tint = PrimaryBlue)
                        Column {
                            Text("Vigencia temporal", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                            Text(
                                "Por tu seguridad y la de la comunidad de viajes, el código de 6 dígitos expirará en 10 minutos.",
                                style = MaterialTheme.typography.bodySmall,
                                color = TextSecondary
                            )
                        }
                    }
                }
            }
            if (!localError.isNullOrBlank()) {
                item {
                    AuthErrorBanner(localError)
                }
            }
            item {
                PrimaryPillButton(
                    text = "Enviar código OTP",
                    trailingIcon = Icons.AutoMirrored.Rounded.ArrowForward,
                    enabled = valid,
                    onClick = {
                        localError = null
                        if (channel != 0) {
                            android.widget.Toast.makeText(
                                context,
                                "La recuperación por código se envía al correo registrado.",
                                android.widget.Toast.LENGTH_SHORT
                            ).show()
                            channel = 0
                            return@PrimaryPillButton
                        }
                        if (authController != null) {
                            authController.sendRecoveryOtp(
                                email = email,
                                onSuccess = { nav.navigate(Route.OtpNewPassword(contact)) },
                                onError = { msg -> localError = msg }
                            )
                        } else {
                            nav.navigate(Route.OtpNewPassword(contact))
                        }
                    }
                )
            }
            item {
                Row(horizontalArrangement = Arrangement.Center, modifier = Modifier.fillMaxWidth()) {
                    Text("¿Recordaste tu contraseña? ", style = MaterialTheme.typography.bodyMedium, color = TextSecondary)
                    Text("Iniciar sesión", style = MaterialTheme.typography.labelLarge, color = PrimaryBlue, modifier = Modifier.clickable { nav.back() })
                }
            }
        }
    }
}

@Composable
private fun ChannelOption(
    selected: Boolean,
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    title: String,
    subtitle: String,
    onClick: () -> Unit
) {
    SelectableRow(selected = selected, onClick = onClick) {
        Row(Modifier.fillMaxWidth().padding(14.dp), verticalAlignment = Alignment.CenterVertically) {
            IconBubble(
                icon = icon,
                size = 42,
                container = if (selected) PrimaryBlue else PrimaryContainer,
                tint = if (selected) androidx.compose.ui.graphics.Color.White else TextMuted
            )
            Column(Modifier.weight(1f).padding(horizontal = 12.dp)) {
                Text(title, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                Text(subtitle, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
            }
            RadioButton(
                selected = selected,
                onClick = onClick,
                colors = RadioButtonDefaults.colors(selectedColor = PrimaryBlue, unselectedColor = TextMuted)
            )
        }
    }
}
