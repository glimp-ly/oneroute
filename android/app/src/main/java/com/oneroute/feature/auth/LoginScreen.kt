package com.oneroute.feature.auth

import android.widget.Toast
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowForward
import androidx.compose.material.icons.rounded.DirectionsCar
import androidx.compose.material.icons.rounded.Email
import androidx.compose.material.icons.rounded.Fingerprint
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.Visibility
import androidx.compose.material.icons.rounded.VisibilityOff
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import com.oneroute.BuildConfig
import com.oneroute.core.components.AppTextField
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.PrimaryPillButton
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.StatusPill
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.Route
import com.oneroute.data.remote.auth.GoogleSignInHelper
import com.oneroute.data.remote.auth.GoogleSignInResult
import com.oneroute.data.remote.auth.LocalAuthController
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.OutlineSoft
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.PrimaryBlueDark
import com.oneroute.core.theme.PrimaryContainer
import com.oneroute.core.theme.SoftContainer
import com.oneroute.core.theme.TextMuted
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary
import kotlinx.coroutines.launch

@Composable
fun LoginScreen(state: AppState, nav: AppNavigator) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val authController = LocalAuthController.current
    var account by rememberSaveable {
        mutableStateOf(
            if (BuildConfig.DEBUG) "pasajero1@rutacompartida.pe" else ""
        )
    }
    var password by rememberSaveable {
        mutableStateOf(
            if (BuildConfig.DEBUG) "Password123!" else ""
        )
    }
    var showPassword by rememberSaveable { mutableStateOf(false) }
    var rememberMe by rememberSaveable { mutableStateOf(true) }
    var googleLaunching by remember { mutableStateOf(false) }

    val isBusy = state.authBusy || googleLaunching
    val canSubmit = isValidAccountInput(account) && password.length >= 6 && !isBusy

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Iniciar Sesión",
                showBrandLogo = true,
                onBack = { nav.back() }
            )
        },
        containerColor = CanvasBackground
    ) { padding ->
        ScreenList(padding, modifier = Modifier.imePadding()) {
            item {
                StatusPill("COMUNIDAD DE VIAJEROS", container = PrimaryContainer, content = PrimaryBlueDark, icon = Icons.Rounded.DirectionsCar)
            }
            item {
                Text("¡Qué bueno verte de nuevo!", style = MaterialTheme.typography.headlineMedium, color = TextPrimary)
                Spacer(Modifier.height(6.dp))
                Text(
                    "Ingresa tus credenciales para continuar tus viajes compartidos y ahorrar en cada trayecto.",
                    style = MaterialTheme.typography.bodyMedium,
                    color = TextSecondary
                )
            }
            item {
                AppTextField(
                    value = account,
                    onValueChange = {
                        account = it
                        authController?.clearError()
                    },
                    label = "Correo electrónico",
                    leadingIcon = Icons.Rounded.Email,
                    keyboardType = KeyboardType.Email
                )
            }
            item {
                AppTextField(
                    value = password,
                    onValueChange = {
                        password = it
                        authController?.clearError()
                    },
                    label = "Contraseña",
                    leadingIcon = Icons.Rounded.Lock,
                    visualTransformation = if (showPassword) VisualTransformation.None else PasswordVisualTransformation(),
                    keyboardType = KeyboardType.Password,
                    trailing = {
                        IconButton(onClick = { showPassword = !showPassword }) {
                            Icon(if (showPassword) Icons.Rounded.VisibilityOff else Icons.Rounded.Visibility, contentDescription = "Mostrar contraseña")
                        }
                    }
                )
            }
            if (!state.authError.isNullOrBlank()) {
                item {
                    AuthErrorBanner(state.authError)
                }
            }
            item {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween
                ) {
                    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.clickable { rememberMe = !rememberMe }) {
                        Checkbox(
                            checked = rememberMe,
                            onCheckedChange = { rememberMe = it },
                            colors = CheckboxDefaults.colors(checkedColor = PrimaryBlue)
                        )
                        Text("Recordarme", style = MaterialTheme.typography.bodyMedium, color = TextPrimary)
                    }
                    Text(
                        "¿Olvidaste tu contraseña?",
                        style = MaterialTheme.typography.labelLarge,
                        color = PrimaryBlue,
                        modifier = Modifier.clickable {
                            authController?.clearError()
                            nav.navigate(Route.ForgotPassword)
                        }.padding(4.dp)
                    )
                }
            }
            item {
                PrimaryPillButton(
                    text = if (state.authBusy) "Ingresando..." else "Ingresar",
                    trailingIcon = Icons.AutoMirrored.Rounded.ArrowForward,
                    enabled = canSubmit,
                    onClick = {
                        if (authController != null) {
                            authController.login(account, password, rememberMe) {
                                nav.resetTo(Route.Home)
                            }
                        } else {
                            nav.resetTo(Route.Home)
                        }
                    }
                )
            }
            item {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.Center) {
                    Surface(
                        onClick = {
                            Toast.makeText(context, "Acceso biométrico disponible próximamente", Toast.LENGTH_SHORT).show()
                        },
                        shape = CircleShape,
                        color = SoftContainer
                    ) {
                        Row(
                            Modifier.padding(horizontal = 18.dp, vertical = 12.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp)
                        ) {
                            Icon(Icons.Rounded.Fingerprint, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(20.dp))
                            Text("Ingreso biométrico", style = MaterialTheme.typography.labelLarge, color = TextPrimary)
                        }
                    }
                }
            }
            item {
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    HorizontalDivider(Modifier.weight(1f), color = OutlineSoft)
                    Text("  O ingresa con  ", style = MaterialTheme.typography.bodySmall, color = TextMuted)
                    HorizontalDivider(Modifier.weight(1f), color = OutlineSoft)
                }
            }
            item {
                GoogleAuthButton(
                    text = if (isBusy) "Conectando con Google..." else "Continuar con Google",
                    enabled = !isBusy,
                    onClick = {
                        if (authController == null) {
                            nav.resetTo(Route.Home)
                            return@GoogleAuthButton
                        }
                        authController.clearError()
                        scope.launch {
                            googleLaunching = true
                            val googleResult = GoogleSignInHelper.requestIdToken(
                                context = context,
                                webClientId = BuildConfig.GOOGLE_WEB_CLIENT_ID
                            )
                            googleLaunching = false
                            when (googleResult) {
                                is GoogleSignInResult.Success -> {
                                    authController.signInWithGoogle(
                                        idToken = googleResult.idToken,
                                        rememberMe = rememberMe
                                    ) {
                                        nav.resetTo(Route.Home)
                                    }
                                }
                                GoogleSignInResult.Cancelled -> Unit
                                is GoogleSignInResult.Error -> authController.reportAuthError(googleResult.message)
                            }
                        }
                    }
                )
            }
            item {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.Center) {
                    Text("¿No tienes una cuenta? ", style = MaterialTheme.typography.bodyMedium, color = TextSecondary)
                    Spacer(Modifier.width(2.dp))
                    Text(
                        "Regístrate aquí",
                        style = MaterialTheme.typography.labelLarge,
                        fontWeight = FontWeight.Bold,
                        color = PrimaryBlue,
                        modifier = Modifier.clickable {
                            authController?.clearError()
                            nav.navigate(Route.Register)
                        }
                    )
                }
            }
        }
    }
}
