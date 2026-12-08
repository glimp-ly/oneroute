package com.oneroute.feature.profile

import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ExitToApp
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowRight
import androidx.compose.material.icons.rounded.AccountBalanceWallet
import androidx.compose.material.icons.rounded.AirlineSeatReclineNormal
import androidx.compose.material.icons.rounded.Badge
import androidx.compose.material.icons.rounded.CalendarMonth
import androidx.compose.material.icons.rounded.Description
import androidx.compose.material.icons.rounded.DirectionsCar
import androidx.compose.material.icons.rounded.Eco
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.Gavel
import androidx.compose.material.icons.rounded.Link
import androidx.compose.material.icons.rounded.PhotoCamera
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.Shield
import androidx.compose.material.icons.rounded.VerifiedUser
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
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
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppBottomBar
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTextField
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.AvatarBadge
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.RatingLabel
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.SectionHeader
import com.oneroute.core.components.StatusPill
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.Route
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.CardSurface
import com.oneroute.core.theme.DangerContainer
import com.oneroute.core.theme.DangerRed
import com.oneroute.core.theme.EcoContainer
import com.oneroute.core.theme.EcoTeal
import com.oneroute.core.theme.OutlineSoft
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
import com.oneroute.data.remote.auth.LocalAuthController
import com.oneroute.data.remote.auth.parsedVehicles
import kotlinx.coroutines.launch

@Composable
fun ProfileScreen(state: AppState, nav: AppNavigator) {
    val context = LocalContext.current
    val authController = LocalAuthController.current
    val scope = rememberCoroutineScope()
    val user = state.currentUser
    val vehicle = state.vehicle
    var editDialog by remember { mutableStateOf(false) }
    var editedName by remember(user.name) { mutableStateOf(user.name) }
    var logoutDialog by remember { mutableStateOf(false) }
    var googleLinking by remember { mutableStateOf(false) }

    val identityStatus = authController?.identityStatus
    val driverStatus = authController?.driverStatus
    val uploadBusy = authController?.uploadBusy == true
    val remoteVehicles = remember(driverStatus) {
        driverStatus?.parsedVehicles().orEmpty()
    }
    val primaryRemoteVehicle = remember(remoteVehicles) {
        remoteVehicles.firstOrNull()
    }

    LaunchedEffect(state.isAuthenticated, authController) {
        if (state.isAuthenticated && authController != null) {
            authController.syncIdentityVerification()
            authController.syncDriverStatus()
        }
    }

    val photoPicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.GetContent()
    ) { uri ->
        if (uri != null && authController != null && state.isAuthenticated) {
            authController.uploadProfilePhoto(context, uri) { _, msg ->
                Toast.makeText(context, msg, Toast.LENGTH_SHORT).show()
            }
        }
    }

    val dniEstado = when {
        state.identityVerified || identityStatus?.estado == "aprobado" -> "aprobado"
        else -> identityStatus?.estado.orEmpty()
    }
    val driverEstado = when {
        state.driverApproved || driverStatus?.estado == "aprobado" -> "aprobado"
        else -> driverStatus?.estado.orEmpty()
    }

    val (dniBadgeSubtitle, dniTint, dniBg) = when (dniEstado) {
        "aprobado" -> Triple("Validada oficialmente", SuccessGreen, SuccessContainer)
        "en_revision", "pendiente" -> Triple("En revisión", WarningAmber, WarningContainer)
        "rechazado" -> Triple("Rechazada - Reenviar", DangerRed, DangerContainer)
        else -> Triple("Pendiente de verificación", PrimaryBlueDark, PrimaryContainer)
    }
    val dniShortLabel = when (dniEstado) {
        "aprobado" -> "Verificado"
        "en_revision", "pendiente" -> "En revisión"
        "rechazado" -> "Rechazado"
        else -> "Pendiente"
    }

    val (driverBadgeSubtitle, driverTint, driverBg) = when (driverEstado) {
        "aprobado" -> Triple("Habilitado para conducir", SuccessGreen, SuccessContainer)
        "pendiente", "en_revision" -> Triple("Solicitud en revisión", WarningAmber, WarningContainer)
        "rechazado" -> Triple("Solicitud rechazada", DangerRed, DangerContainer)
        else -> Triple("Postular como conductor", PrimaryBlueDark, PrimaryContainer)
    }
    val driverShortLabel = when (driverEstado) {
        "aprobado" -> "Aprobado"
        "pendiente", "en_revision" -> "En revisión"
        "rechazado" -> "Rechazado"
        else -> "Sin perfil"
    }

    val totalRemoteDocs = (identityStatus?.documentos?.size ?: 0) + (driverStatus?.documentos?.size ?: 0)

    if (editDialog) {
        AlertDialog(
            onDismissRequest = { editDialog = false },
            title = { Text("Editar perfil") },
            text = { AppTextField(value = editedName, onValueChange = { editedName = it }, label = "Nombre completo") },
            confirmButton = {
                TextButton(onClick = {
                    val trimmed = editedName.trim()
                    if (trimmed.length >= 3) {
                        if (authController != null && state.isAuthenticated) {
                            authController.updateProfileName(trimmed) { _, msg ->
                                Toast.makeText(context, msg, Toast.LENGTH_SHORT).show()
                            }
                        } else {
                            state.updateUserName(trimmed)
                        }
                    }
                    editDialog = false
                }) { Text("Guardar") }
            },
            dismissButton = { TextButton(onClick = { editDialog = false }) { Text("Cancelar") } }
        )
    }

    if (logoutDialog) {
        AlertDialog(
            onDismissRequest = { logoutDialog = false },
            title = { Text("Cerrar sesión") },
            text = { Text("¿Deseas cerrar tu sesión en este dispositivo?") },
            confirmButton = {
                TextButton(onClick = {
                    logoutDialog = false
                    if (authController != null) {
                        authController.logout { nav.resetTo(Route.Login) }
                    } else {
                        nav.resetTo(Route.Login)
                    }
                }) { Text("Cerrar sesión", color = DangerRed) }
            },
            dismissButton = { TextButton(onClick = { logoutDialog = false }) { Text("Cancelar") } }
        )
    }

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Perfil y Vehículo",
                showBrandLogo = true,
                onHelp = { nav.navigate(Route.HelpCenter) },
                avatarInitials = user.initials
            )
        },
        bottomBar = {
            AppBottomBar(
                MainTab.PERFIL,
                onSelect = nav::selectTab,
                tripBadge = state.scheduledTripsForActiveRole.size,
                driverMode = state.driverModeEnabled && state.canUseDriverMode
            )
        },
        containerColor = CanvasBackground
    ) { padding ->
        ScreenList(padding, horizontalAlignment = Alignment.CenterHorizontally) {
            item {
                Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    AvatarBadge(
                        initials = user.initials,
                        size = 86,
                        verified = if (state.isAuthenticated) state.identityVerified else true,
                        photoUrl = authController?.profilePhotoUrl,
                        modifier = if (state.isAuthenticated && authController != null && !uploadBusy) {
                            Modifier.clickable { photoPicker.launch("image/*") }
                        } else {
                            Modifier
                        }
                    )
                    Text(user.name, style = MaterialTheme.typography.headlineSmall, color = TextPrimary)
                    StatusPill(user.level, container = PrimaryContainer, content = PrimaryBlueDark)
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        Surface(color = SoftContainer, shape = CircleShape) {
                            RatingLabel(
                                rating = user.rating,
                                suffix = if (state.isAuthenticated) null else "(${user.reviewCount})",
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp)
                            )
                        }
                        if (state.isAuthenticated) {
                            Text(user.email, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                        } else {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                Icon(Icons.Rounded.CalendarMonth, contentDescription = null, tint = TextMuted, modifier = Modifier.size(16.dp))
                                Text("Desde ${user.memberSince}", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                            }
                        }
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Surface(onClick = { editDialog = true }, color = PrimaryContainer, shape = CircleShape) {
                            Row(Modifier.padding(horizontal = 16.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                Icon(Icons.Rounded.Edit, contentDescription = null, tint = PrimaryBlueDark, modifier = Modifier.size(16.dp))
                                Text("Editar perfil", style = MaterialTheme.typography.labelLarge, color = PrimaryBlueDark)
                            }
                        }
                        if (state.isAuthenticated && authController != null) {
                            Surface(
                                onClick = { if (!uploadBusy) photoPicker.launch("image/*") },
                                color = SoftContainer,
                                shape = CircleShape
                            ) {
                                Row(Modifier.padding(horizontal = 16.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    Icon(Icons.Rounded.PhotoCamera, contentDescription = null, tint = PrimaryBlueDark, modifier = Modifier.size(16.dp))
                                    Text(
                                        text = if (uploadBusy) "Subiendo..." else "Cambiar foto",
                                        style = MaterialTheme.typography.labelLarge,
                                        color = PrimaryBlueDark
                                    )
                                }
                            }
                        }
                    }
                }
            }

            item {
                if (state.isAuthenticated) {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        StatTile(Icons.Rounded.DirectionsCar, user.sharedTrips.toString(), "Viajes\ncompartidos", Modifier.weight(1f))
                        StatTile(Icons.Rounded.VerifiedUser, dniShortLabel, "Estado\nDNI", Modifier.weight(1f))
                        StatTile(Icons.Rounded.Badge, driverShortLabel, "Perfil\nConductor", Modifier.weight(1f))
                    }
                } else {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        StatTile(Icons.Rounded.DirectionsCar, user.sharedTrips.toString(), "Viajes\ncompartidos", Modifier.weight(1f))
                        StatTile(Icons.Rounded.Schedule, "${user.punctuality}%", "Índice\npuntual", Modifier.weight(1f))
                        StatTile(Icons.Rounded.Eco, user.co2SavedKg.toString(), "kg CO2\nsalvados", Modifier.weight(1f), eco = true)
                    }
                }
            }

            item {
                SectionHeader("Verificación de Cuenta")
                Spacer(Modifier.height(8.dp))
                LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    item(key = "identity_dni") {
                        TrustBadgeCard(
                            icon = Icons.Rounded.VerifiedUser,
                            title = "Identidad DNI",
                            subtitle = if (state.isAuthenticated) dniBadgeSubtitle else "Verificación DNI",
                            tint = if (state.isAuthenticated) dniTint else PrimaryBlue,
                            bg = if (state.isAuthenticated) dniBg else PrimaryContainer,
                            onClick = { nav.navigate(Route.DocumentVerification) }
                        )
                    }
                    item(key = "driver_profile") {
                        TrustBadgeCard(
                            icon = Icons.Rounded.DirectionsCar,
                            title = "Perfil Conductor",
                            subtitle = if (state.isAuthenticated) driverBadgeSubtitle else "Registro vehicular",
                            tint = if (state.isAuthenticated) driverTint else PrimaryBlue,
                            bg = if (state.isAuthenticated) driverBg else PrimaryContainer,
                            onClick = { nav.navigate(Route.VehicleRegistration) }
                        )
                    }
                }
            }

            if (state.isAuthenticated) {
                item {
                    SectionHeader(
                        if (primaryRemoteVehicle != null) "Mi Vehículo Registrado" else "Vehículo y Conductor"
                    )
                    Spacer(Modifier.height(8.dp))
                    if (primaryRemoteVehicle != null) {
                        val vehicleStatusLabel = when (primaryRemoteVehicle.estado.ifBlank { driverEstado }) {
                            "aprobado" -> "Verificado y Aprobado"
                            "pendiente", "en_revision" -> "Solicitud en revisión"
                            "rechazado" -> "Observado - Reenviar"
                            else -> "Registrado"
                        }
                        val vehicleBadgeColor = when (primaryRemoteVehicle.estado.ifBlank { driverEstado }) {
                            "aprobado" -> SuccessGreen
                            "pendiente", "en_revision" -> WarningAmber
                            "rechazado" -> DangerRed
                            else -> PrimaryBlueDark
                        }
                        val titleText = listOfNotNull(
                            primaryRemoteVehicle.marca.takeIf { it.isNotBlank() },
                            primaryRemoteVehicle.modelo.takeIf { it.isNotBlank() },
                            primaryRemoteVehicle.anio?.toString()
                        ).joinToString(" ")
                        AppCard(onClick = { nav.navigate(Route.VehicleRegistration) }, corner = 24) {
                            Column {
                                VehicleBannerCanvas(badge = vehicleStatusLabel, badgeColor = vehicleBadgeColor)
                                Row(Modifier.fillMaxWidth().padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
                                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                        Text(
                                            text = titleText.ifBlank { "Vehículo registrado" },
                                            style = MaterialTheme.typography.titleLarge,
                                            color = TextPrimary
                                        )
                                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                            if (!primaryRemoteVehicle.color.isNullOrBlank()) {
                                                Text(primaryRemoteVehicle.color, style = MaterialTheme.typography.bodyMedium, color = TextSecondary)
                                            }
                                            if (primaryRemoteVehicle.placa.isNotBlank()) {
                                                StatusPill(primaryRemoteVehicle.placa, container = SoftContainer, content = TextPrimary)
                                            }
                                        }
                                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                            Icon(Icons.Rounded.AirlineSeatReclineNormal, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(16.dp))
                                            Text("${primaryRemoteVehicle.capacidadPasajeros} plazas autorizadas", style = MaterialTheme.typography.labelMedium, color = PrimaryBlue)
                                        }
                                    }
                                    IconBubble(Icons.AutoMirrored.Rounded.KeyboardArrowRight, size = 40, container = SoftContainer, tint = TextPrimary)
                                }
                            }
                        }
                    } else {
                        val driverPending = driverEstado in setOf("pendiente", "en_revision")
                        val driverRejected = driverEstado == "rechazado"
                        AppCard(
                            onClick = { nav.navigate(Route.VehicleRegistration) },
                            container = SoftContainer,
                            corner = 22
                        ) {
                            Row(
                                Modifier.fillMaxWidth().padding(16.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp)
                            ) {
                                IconBubble(
                                    icon = Icons.Rounded.DirectionsCar,
                                    size = 42,
                                    container = PrimaryContainer,
                                    tint = PrimaryBlueDark
                                )
                                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                    Text(
                                        text = when {
                                            driverPending -> "Solicitud de conductor en revisión"
                                            driverRejected -> "Postulación de conductor observada"
                                            else -> "Postular como conductor"
                                        },
                                        style = MaterialTheme.typography.titleSmall,
                                        color = TextPrimary
                                    )
                                    Text(
                                        text = when {
                                            driverPending -> "Un revisor validará tus documentos antes de activar el modo conductor."
                                            driverRejected -> driverStatus?.observaciones?.takeIf { it.isNotBlank() }
                                                ?: "Revisa tus datos, DNI, licencia, SOAT y tarjeta de propiedad."
                                            else -> "Adjunta tu DNI (frente y reverso), placa, licencia, SOAT y tarjeta de propiedad."
                                        },
                                        style = MaterialTheme.typography.bodySmall,
                                        color = TextSecondary
                                    )
                                }
                                Icon(Icons.AutoMirrored.Rounded.KeyboardArrowRight, contentDescription = null, tint = TextMuted)
                            }
                        }
                    }
                }
            } else if (state.driverModeEnabled) {
                item {
                    SectionHeader("Mi Vehículo Registrado")
                    Spacer(Modifier.height(8.dp))
                    AppCard(onClick = { nav.navigate(Route.VehicleRegistration) }, corner = 24) {
                        Column {
                            VehicleBannerCanvas(badge = "Vista previa")
                            Row(Modifier.fillMaxWidth().padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
                                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                    Text("${vehicle.model} ${vehicle.year}", style = MaterialTheme.typography.titleLarge, color = TextPrimary)
                                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                        Text(vehicle.colorName.substringBefore(" Metalizado"), style = MaterialTheme.typography.bodyMedium, color = TextSecondary)
                                        StatusPill(vehicle.plate, container = SoftContainer, content = TextPrimary)
                                    }
                                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                        Icon(Icons.Rounded.AirlineSeatReclineNormal, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(16.dp))
                                        Text("${vehicle.seats} plazas autorizadas", style = MaterialTheme.typography.labelMedium, color = PrimaryBlue)
                                    }
                                }
                                IconBubble(Icons.AutoMirrored.Rounded.KeyboardArrowRight, size = 40, container = SoftContainer, tint = TextPrimary)
                            }
                        }
                    }
                }
            }

            item {
                SectionHeader("Configuración y Seguridad")
                Spacer(Modifier.height(8.dp))
                AppCard(container = SoftContainer, corner = 22) {
                    Column {
                        if (authController != null && state.isAuthenticated) {
                            SettingsRow(
                                icon = Icons.Rounded.Link,
                                title = if (googleLinking) "Vinculando Google..." else "Vincular Google",
                                subtitle = "Usa tu cuenta de Google para iniciar sesión",
                                onClick = {
                                    if (!googleLinking) {
                                        googleLinking = true
                                        scope.launch {
                                            try {
                                                authController.linkGoogle(context)?.let { message ->
                                                    Toast.makeText(context, message, Toast.LENGTH_LONG).show()
                                                }
                                            } finally {
                                                googleLinking = false
                                            }
                                        }
                                    }
                                }
                            )
                            HorizontalDivider(color = OutlineSoft)
                        }
                        val showDriverWallets = state.driverModeEnabled && state.canUseDriverMode
                        SettingsRow(
                            icon = Icons.Rounded.AccountBalanceWallet,
                            title = if (showDriverWallets) "Billeteras de Conductor" else "Billetera y Pagos",
                            subtitle = if (showDriverWallets) {
                                "Ganancias S/ ${"%.0f".format(state.earningsWalletBalance)} • Comisiones S/ ${"%.0f".format(state.commissionWalletBalance)}"
                            } else {
                                "Saldo Pasajero S/ ${"%.0f".format(state.passengerWalletBalance)} PEN"
                            },
                            onClick = { nav.navigate(Route.WalletPayments) }
                        )
                        HorizontalDivider(color = OutlineSoft)
                        SettingsRow(
                            icon = Icons.Rounded.Description,
                            title = "Documentos y Verificación DNI",
                            subtitle = if (state.isAuthenticated) {
                                "DNI: $dniShortLabel • $totalRemoteDocs documento(s)"
                            } else {
                                "${state.documents.size} documento(s)"
                            },
                            subtitleColor = if (state.isAuthenticated) dniTint else SuccessGreen,
                            onClick = { nav.navigate(Route.DocumentVerification) }
                        )
                        HorizontalDivider(color = OutlineSoft)
                        SettingsRow(
                            icon = Icons.Rounded.DirectionsCar,
                            title = "Vehículo y Perfil de Conductor",
                            subtitle = if (state.isAuthenticated) driverBadgeSubtitle else "Gestionar vehículo",
                            subtitleColor = if (state.isAuthenticated) driverTint else TextSecondary,
                            onClick = { nav.navigate(Route.VehicleRegistration) }
                        )
                        HorizontalDivider(color = OutlineSoft)
                        SettingsRow(
                            icon = Icons.Rounded.Shield,
                            title = "Seguridad y Emergencia",
                            subtitle = "${state.emergencyContacts.size} contacto(s) de confianza asignados",
                            onClick = { nav.navigate(Route.EmergencyContacts) }
                        )
                        HorizontalDivider(color = OutlineSoft)
                        SettingsRow(
                            icon = Icons.Rounded.Gavel,
                            title = "Incidentes, Reportes y Descargos",
                            subtitle = "${state.receivedReportCases.size} caso(s) para revisión • Plazo 7 días",
                            onClick = { nav.navigate(Route.SafetyReports(initialTab = 2)) }
                        )
                    }
                }
            }

            item {
                Surface(onClick = { logoutDialog = true }, color = Color.Transparent, shape = CircleShape) {
                    Row(Modifier.padding(horizontal = 16.dp, vertical = 12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Icon(Icons.AutoMirrored.Rounded.ExitToApp, contentDescription = null, tint = DangerRed, modifier = Modifier.size(18.dp))
                        Text("Cerrar sesión en este dispositivo", style = MaterialTheme.typography.labelLarge, color = DangerRed)
                    }
                }
            }
        }
    }
}

@Composable
private fun StatTile(
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    value: String,
    label: String,
    modifier: Modifier = Modifier,
    eco: Boolean = false
) {
    AppCard(modifier = modifier, container = SoftContainer, corner = 20) {
        Column(Modifier.fillMaxWidth().padding(14.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(6.dp)) {
            IconBubble(icon, size = 34, container = if (eco) EcoContainer else PrimaryContainer, tint = if (eco) EcoTeal else PrimaryBlue)
            Text(value, style = MaterialTheme.typography.titleMedium, color = TextPrimary)
            Text(label, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
        }
    }
}

@Composable
private fun TrustBadgeCard(
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    title: String,
    subtitle: String,
    tint: Color,
    bg: Color,
    onClick: () -> Unit
) {
    AppCard(onClick = onClick, container = SoftContainer, corner = 18, modifier = Modifier.width(220.dp)) {
        Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            IconBubble(icon, size = 38, container = bg, tint = tint)
            Column {
                Text(title, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                Text(subtitle, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
            }
        }
    }
}

@Composable
internal fun VehicleBannerCanvas(
    badge: String,
    bottomText: String? = null,
    badgeColor: Color = SuccessGreen
) {
    Box(Modifier.fillMaxWidth().height(128.dp)) {
        Canvas(Modifier.fillMaxSize()) {
            drawRect(Brush.linearGradient(listOf(Color(0xFF0F2149), Color(0xFF1E3A8A), Color(0xFF334155))))
            drawRect(Color(0xFF1E293B), Offset(0f, size.height * 0.72f), Size(size.width, size.height * 0.28f))
            drawRoundRect(PrimaryBlueDark, Offset(size.width * 0.18f, size.height * 0.42f), Size(size.width * 0.64f, size.height * 0.3f), CornerRadius(30f))
            drawRoundRect(PrimaryBlue, Offset(size.width * 0.28f, size.height * 0.26f), Size(size.width * 0.42f, size.height * 0.2f), CornerRadius(24f))
            drawCircle(Color(0xFF0F172A), radius = 24f, center = Offset(size.width * 0.31f, size.height * 0.72f))
            drawCircle(Color(0xFF0F172A), radius = 24f, center = Offset(size.width * 0.69f, size.height * 0.72f))
            drawCircle(Color(0xFFCBD5E1), radius = 10f, center = Offset(size.width * 0.31f, size.height * 0.72f))
            drawCircle(Color(0xFFCBD5E1), radius = 10f, center = Offset(size.width * 0.69f, size.height * 0.72f))
        }
        StatusPill(
            badge,
            container = CardSurface,
            content = badgeColor,
            modifier = Modifier.align(Alignment.TopEnd).padding(10.dp)
        )
        if (bottomText != null) {
            Text(
                bottomText,
                style = MaterialTheme.typography.titleLarge,
                color = Color.White,
                modifier = Modifier.align(Alignment.BottomStart).padding(12.dp)
            )
        }
    }
}

@Composable
private fun SettingsRow(
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    title: String,
    subtitle: String,
    subtitleColor: Color = TextSecondary,
    onClick: () -> Unit
) {
    Row(
        Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 14.dp),
        verticalAlignment = Alignment.CenterVertically
    ) {
        IconBubble(icon, size = 38, container = PrimaryContainer, tint = PrimaryBlueDark)
        Column(Modifier.weight(1f).padding(horizontal = 12.dp)) {
            Text(title, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
            Text(subtitle, style = MaterialTheme.typography.bodySmall, color = subtitleColor)
        }
        Icon(Icons.AutoMirrored.Rounded.KeyboardArrowRight, contentDescription = null, tint = TextMuted)
    }
}
