package com.oneroute.feature.profile

import android.net.Uri
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AirlineSeatReclineNormal
import androidx.compose.material.icons.rounded.AttachFile
import androidx.compose.material.icons.rounded.Badge
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.CloudUpload
import androidx.compose.material.icons.rounded.Description
import androidx.compose.material.icons.rounded.DirectionsCar
import androidx.compose.material.icons.rounded.Palette
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.Shield
import androidx.compose.material.icons.rounded.VerifiedUser
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTextField
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.CounterStepper
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.PrimaryPillButton
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.SectionHeader
import com.oneroute.core.components.StatusPill
import com.oneroute.core.components.TonalPillButton
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.theme.CanvasBackground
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
import com.oneroute.data.remote.auth.LocalAuthController
import com.oneroute.data.remote.auth.parsedVehicles
import kotlinx.coroutines.launch

@Composable
fun VehicleRegistrationScreen(state: AppState, nav: AppNavigator, focusedApplicationId: String? = null) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val authController = LocalAuthController.current
    val identityStatus = authController?.identityStatus
    val driverStatus = authController?.driverStatus
    val uploadBusy = authController?.uploadBusy == true

    LaunchedEffect(state.isAuthenticated, authController) {
        if (state.isAuthenticated && authController != null) {
            authController.syncIdentityVerification()
            authController.syncDriverStatus()
        }
    }

    val remoteVehicles = remember(driverStatus) {
        driverStatus?.parsedVehicles().orEmpty()
    }
    val primaryVehicle = remember(remoteVehicles) {
        remoteVehicles.firstOrNull()
    }
    val expedienteDocs = remember(identityStatus, driverStatus) {
        identityStatus?.documentos.orEmpty() + driverStatus?.documentos.orEmpty()
    }
    val driverEstado = when {
        state.driverApproved || driverStatus?.estado == "aprobado" -> "aprobado"
        else -> driverStatus?.estado.orEmpty()
    }
    val activeVehicle = primaryVehicle?.takeIf {
        state.isAuthenticated && driverEstado in setOf("aprobado", "pendiente", "en_revision")
    }

    val dniEstado = when {
        state.identityVerified || identityStatus?.estado == "aprobado" -> "aprobado"
        else -> identityStatus?.estado.orEmpty()
    }
    val dniAlreadySubmitted = state.identityVerified || dniEstado in setOf("aprobado", "pendiente", "en_revision")

    var dniNumber by rememberSaveable { mutableStateOf("") }
    var dniFrontUri by remember { mutableStateOf<Uri?>(null) }
    var dniFrontName by rememberSaveable { mutableStateOf<String?>(null) }
    var dniBackUri by remember { mutableStateOf<Uri?>(null) }
    var dniBackName by rememberSaveable { mutableStateOf<String?>(null) }

    var plate by rememberSaveable { mutableStateOf("") }
    var brand by rememberSaveable { mutableStateOf("") }
    var model by rememberSaveable { mutableStateOf("") }
    var yearText by rememberSaveable { mutableStateOf("") }
    var colorText by rememberSaveable { mutableStateOf("") }
    var capacity by rememberSaveable { mutableIntStateOf(4) }

    var licenseUri by remember { mutableStateOf<Uri?>(null) }
    var licenseName by rememberSaveable { mutableStateOf<String?>(null) }
    var soatUri by remember { mutableStateOf<Uri?>(null) }
    var soatName by rememberSaveable { mutableStateOf<String?>(null) }
    var propertyCardUri by remember { mutableStateOf<Uri?>(null) }
    var propertyCardName by rememberSaveable { mutableStateOf<String?>(null) }

    LaunchedEffect(primaryVehicle?.id, driverEstado) {
        if (driverEstado == "rechazado" && primaryVehicle != null && plate.isBlank()) {
            plate = primaryVehicle.placa
            brand = primaryVehicle.marca
            model = primaryVehicle.modelo
            yearText = primaryVehicle.anio?.toString().orEmpty()
            colorText = primaryVehicle.color.orEmpty()
            capacity = primaryVehicle.capacidadPasajeros.coerceIn(1, 8)
        }
    }

    val dniFrontPicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) {
            dniFrontUri = uri
            scope.launch {
                val name = resolveDisplayNameIO(context, uri)
                if (dniFrontUri == uri) dniFrontName = name
            }
        }
    }
    val dniBackPicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) {
            dniBackUri = uri
            scope.launch {
                val name = resolveDisplayNameIO(context, uri)
                if (dniBackUri == uri) dniBackName = name
            }
        }
    }
    val licensePicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) {
            licenseUri = uri
            scope.launch {
                val name = resolveDisplayNameIO(context, uri)
                if (licenseUri == uri) licenseName = name
            }
        }
    }
    val soatPicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) {
            soatUri = uri
            scope.launch {
                val name = resolveDisplayNameIO(context, uri)
                if (soatUri == uri) soatName = name
            }
        }
    }
    val propertyCardPicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) {
            propertyCardUri = uri
            scope.launch {
                val name = resolveDisplayNameIO(context, uri)
                if (propertyCardUri == uri) propertyCardName = name
            }
        }
    }

    val statusLabel = formatDocumentStatusLabel(driverEstado, emptyFallback = "Sin solicitud")
    val statusBadgeColor = when (driverEstado) {
        "aprobado" -> SuccessGreen
        "pendiente", "en_revision" -> WarningAmber
        "rechazado" -> DangerRed
        else -> PrimaryBlueDark
    }
    val bannerBottomText = if (primaryVehicle != null) {
        listOfNotNull(
            primaryVehicle.marca.takeIf { it.isNotBlank() },
            primaryVehicle.modelo.takeIf { it.isNotBlank() },
            primaryVehicle.color?.takeIf { it.isNotBlank() },
            primaryVehicle.anio?.toString()
        ).joinToString(" • ").ifBlank { "Mi vehículo" }
    } else {
        listOfNotNull(
            brand.trim().takeIf { it.isNotBlank() },
            model.trim().takeIf { it.isNotBlank() },
            colorText.trim().takeIf { it.isNotBlank() },
            yearText.trim().takeIf { it.length == 4 }
        ).joinToString(" • ").ifBlank { "Postulación de conductor" }
    }

    val parsedYear = yearText.trim().toIntOrNull()?.takeIf { it in 1980..2035 }
    val yearValid = yearText.isBlank() || parsedYear != null
    val dniValidForSubmit = dniAlreadySubmitted ||
        (dniNumber.filter(Char::isDigit).length == 8 && dniFrontUri != null && dniBackUri != null)
    val canSubmit = state.isAuthenticated &&
        authController != null &&
        dniValidForSubmit &&
        plate.trim().length >= 5 &&
        brand.trim().isNotEmpty() &&
        model.trim().isNotEmpty() &&
        colorText.trim().isNotEmpty() &&
        yearValid &&
        licenseUri != null &&
        soatUri != null &&
        propertyCardUri != null &&
        !uploadBusy

    val screenTitle = if (state.driverApproved) "Mi Vehículo" else "Postular como Conductor"

    Scaffold(
        topBar = {
            AppTopBar(
                title = screenTitle,
                showBrandLogo = true,
                onBack = { nav.back() },
                onClose = { nav.back() },
                avatarInitials = state.currentUser.initials,
                onAvatarClick = { nav.selectTab(MainTab.PERFIL) }
            )
        },
        containerColor = CanvasBackground
    ) { padding ->
        ScreenList(padding, modifier = Modifier.imePadding()) {
            if (focusedApplicationId != null) {
                item {
                    AppCard(container = PrimaryContainer) {
                        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            Text("Postulación para conducir", style = MaterialTheme.typography.titleSmall)
                            Text(
                                if (driverStatus?.id == focusedApplicationId) "El estado actualizado aparece a continuación."
                                else "Aquí puedes consultar el estado y los documentos de tu expediente actual.",
                                style = MaterialTheme.typography.bodySmall
                            )
                        }
                    }
                }
            }
            item {
                AppCard(corner = 24) {
                    VehicleBannerCanvas(
                        badge = statusLabel,
                        bottomText = bannerBottomText,
                        badgeColor = statusBadgeColor
                    )
                }
            }

            if (activeVehicle != null) {
                item {
                    val isApproved = driverEstado == "aprobado"
                    AppCard(
                        container = if (isApproved) SuccessContainer else WarningContainer,
                        corner = 20
                    ) {
                        Row(
                            Modifier.padding(14.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp)
                        ) {
                            IconBubble(
                                icon = if (isApproved) Icons.Rounded.CheckCircle else Icons.Rounded.Schedule,
                                size = 40,
                                container = CanvasBackground,
                                tint = if (isApproved) SuccessGreen else WarningAmber
                            )
                            Column(Modifier.weight(1f)) {
                                Text(
                                    text = if (isApproved) "Conductor habilitado" else "Solicitud enviada a revisión",
                                    style = MaterialTheme.typography.titleSmall,
                                    color = TextPrimary
                                )
                                Text(
                                    text = if (isApproved) {
                                        "Tu expediente fue aprobado. Ya puedes activar el Modo Conductor desde el menú lateral."
                                    } else {
                                        "Un revisor evaluará tu DNI, placa, licencia, SOAT y tarjeta de propiedad en el panel antes de habilitar las opciones de conductor."
                                    },
                                    style = MaterialTheme.typography.bodySmall,
                                    color = TextSecondary
                                )
                            }
                        }
                    }
                }

                item {
                    SectionHeader(
                        title = "Vehículo Registrado",
                        badge = statusLabel
                    )
                    Spacer(Modifier.height(10.dp))
                    AppCard(corner = 22) {
                        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            VehicleInfoRow("Placa", activeVehicle.placa.ifBlank { "-" })
                            VehicleInfoRow("Marca", activeVehicle.marca.ifBlank { "-" })
                            VehicleInfoRow("Modelo", activeVehicle.modelo.ifBlank { "-" })
                            VehicleInfoRow("Año", activeVehicle.anio?.toString() ?: "No especificado")
                            VehicleInfoRow("Color", activeVehicle.color?.takeIf { it.isNotBlank() } ?: "No especificado")
                            VehicleInfoRow("Capacidad de pasajeros", "${activeVehicle.capacidadPasajeros} plazas")
                            VehicleInfoRow(
                                "Estado del vehículo",
                                formatDocumentStatusLabel(activeVehicle.estado.ifBlank { driverEstado }, emptyFallback = statusLabel)
                            )
                        }
                    }
                }

                if (expedienteDocs.isNotEmpty()) {
                    item {
                        SectionHeader("Documentos de tu Postulación")
                    }
                    items(expedienteDocs, key = { it.id.ifBlank { "${it.tipo}-${it.url}" } }) { doc ->
                        RemoteDocumentCard(doc = doc) { url ->
                            openPresignedDocument(context, url)
                        }
                    }
                }

                if (authController != null) {
                    item {
                        TonalPillButton(
                            text = "Actualizar estado de solicitud",
                            icon = Icons.Rounded.Refresh,
                            enabled = !uploadBusy,
                            onClick = {
                                authController.syncIdentityVerification()
                                authController.syncDriverStatus()
                                authController.syncProfile()
                                Toast.makeText(context, "Actualizando estado de conductor...", Toast.LENGTH_SHORT).show()
                            }
                        )
                    }
                }
            } else {
                item {
                    AppCard(container = SoftContainer, corner = 20) {
                        Row(
                            Modifier.padding(14.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp)
                        ) {
                            IconBubble(Icons.Rounded.VerifiedUser, size = 40, container = PrimaryContainer, tint = PrimaryBlueDark)
                            Column(Modifier.weight(1f)) {
                                Text("Requisitos para ser conductor", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                Text(
                                    "Inicias siempre como pasajero. Para activar las opciones de conductor debes enviar tu DNI (frente y reverso), placa, marca, modelo y color de tu vehículo, además de licencia, SOAT y tarjeta de propiedad para visto bueno del revisor.",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = TextSecondary
                                )
                            }
                        }
                    }
                }

                if (driverEstado == "rechazado") {
                    item {
                        AppCard(container = DangerContainer, corner = 18) {
                            Row(
                                Modifier.padding(14.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp)
                            ) {
                                IconBubble(Icons.Rounded.DirectionsCar, size = 36, container = CanvasBackground, tint = DangerRed)
                                Column(Modifier.weight(1f)) {
                                    Text("Solicitud anterior rechazada", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                    Text(
                                        text = driverStatus?.observaciones?.takeIf { it.isNotBlank() }
                                            ?: "Corrige los datos de tu vehículo y vuelve a adjuntar licencia, SOAT y tarjeta de propiedad.",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = TextSecondary
                                    )
                                }
                            }
                        }
                    }
                }

                item {
                    SectionHeader(
                        title = "1. Identidad del Conductor (DNI)",
                        badge = if (dniAlreadySubmitted) formatDocumentStatusLabel(dniEstado, "Registrado") else "Requerido"
                    )
                    Spacer(Modifier.height(8.dp))
                    if (dniAlreadySubmitted) {
                        AppCard(container = SoftContainer, corner = 18) {
                            Row(
                                Modifier.padding(14.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp)
                            ) {
                                IconBubble(Icons.Rounded.Badge, size = 38, container = PrimaryContainer, tint = PrimaryBlueDark)
                                Column(Modifier.weight(1f)) {
                                    Text("DNI registrado (${formatDocumentStatusLabel(dniEstado, "Registrado")})", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                    Text(
                                        "Tu documento de identidad ya figura en el expediente y será evaluado junto a tu vehículo.",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = TextSecondary
                                    )
                                }
                            }
                        }
                    } else {
                        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            AppTextField(
                                value = dniNumber,
                                onValueChange = { dniNumber = it.filter(Char::isDigit).take(8) },
                                label = "Número de DNI (8 dígitos)",
                                placeholder = "Ej. 72381920",
                                leadingIcon = Icons.Rounded.Badge,
                                keyboardType = KeyboardType.Number
                            )
                            DriverDocPickerRow(
                                title = "Foto DNI - Anverso (Frente)",
                                fileName = dniFrontName,
                                icon = Icons.Rounded.Badge,
                                enabled = !uploadBusy,
                                onPick = { dniFrontPicker.launch(arrayOf("image/*", "application/pdf")) }
                            )
                            DriverDocPickerRow(
                                title = "Foto DNI - Reverso (Atrás)",
                                fileName = dniBackName,
                                icon = Icons.Rounded.Badge,
                                enabled = !uploadBusy,
                                onPick = { dniBackPicker.launch(arrayOf("image/*", "application/pdf")) }
                            )
                        }
                    }
                }

                item {
                    Row(
                        Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Icon(Icons.Rounded.DirectionsCar, contentDescription = null, tint = PrimaryBlue)
                            Text("2. Datos del Vehículo", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                        }
                        StatusPill(statusLabel, container = SoftContainer, content = statusBadgeColor)
                    }
                    Spacer(Modifier.height(10.dp))
                    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        AppTextField(
                            value = plate,
                            onValueChange = { plate = it.uppercase().take(12) },
                            label = "Placa vehicular",
                            placeholder = "Ej. ABC-123",
                            leadingIcon = Icons.Rounded.DirectionsCar
                        )
                        AppTextField(
                            value = brand,
                            onValueChange = { brand = it },
                            label = "Marca",
                            placeholder = "Ej. Toyota",
                            leadingIcon = Icons.Rounded.DirectionsCar
                        )
                        AppTextField(
                            value = model,
                            onValueChange = { model = it },
                            label = "Modelo",
                            placeholder = "Ej. Yaris",
                            leadingIcon = Icons.Rounded.DirectionsCar
                        )
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            AppTextField(
                                value = yearText,
                                onValueChange = { yearText = it.filter(Char::isDigit).take(4) },
                                label = "Año (opcional)",
                                placeholder = "2022",
                                keyboardType = KeyboardType.Number,
                                isError = !yearValid,
                                modifier = Modifier.weight(1f)
                            )
                            AppTextField(
                                value = colorText,
                                onValueChange = { colorText = it },
                                label = "Color",
                                placeholder = "Ej. Blanco",
                                leadingIcon = Icons.Rounded.Palette,
                                modifier = Modifier.weight(1.2f)
                            )
                        }
                        AppCard(container = SoftContainer, corner = 18) {
                            Row(
                                Modifier.fillMaxWidth().padding(14.dp),
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                IconBubble(
                                    Icons.Rounded.AirlineSeatReclineNormal,
                                    size = 38,
                                    container = PrimaryContainer,
                                    tint = PrimaryBlueDark
                                )
                                Column(Modifier.weight(1f).padding(horizontal = 12.dp)) {
                                    Text("Capacidad de pasajeros", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                    Text("Asientos disponibles para viajeros", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                }
                                CounterStepper(value = capacity, onChange = { capacity = it }, range = 1..8)
                            }
                        }
                    }
                }

                item {
                    SectionHeader("3. Documentos Obligatorios de Conductor")
                    Spacer(Modifier.height(8.dp))
                    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        DriverDocPickerRow(
                            title = "Licencia de conducir vigente",
                            fileName = licenseName,
                            icon = Icons.Rounded.VerifiedUser,
                            enabled = !uploadBusy,
                            onPick = { licensePicker.launch(arrayOf("image/*", "application/pdf")) }
                        )
                        DriverDocPickerRow(
                            title = "SOAT vigente",
                            fileName = soatName,
                            icon = Icons.Rounded.Shield,
                            enabled = !uploadBusy,
                            onPick = { soatPicker.launch(arrayOf("image/*", "application/pdf")) }
                        )
                        DriverDocPickerRow(
                            title = "Tarjeta de propiedad (certifica titularidad)",
                            fileName = propertyCardName,
                            icon = Icons.Rounded.Description,
                            enabled = !uploadBusy,
                            onPick = { propertyCardPicker.launch(arrayOf("image/*", "application/pdf")) }
                        )
                    }
                }

                item {
                    PrimaryPillButton(
                        text = if (uploadBusy) "Subiendo documentos y enviando..." else "Enviar solicitud de conductor",
                        icon = Icons.Rounded.CloudUpload,
                        enabled = canSubmit,
                        onClick = {
                            val controller = authController ?: return@PrimaryPillButton
                            val lic = licenseUri ?: return@PrimaryPillButton
                            val soat = soatUri ?: return@PrimaryPillButton
                            val card = propertyCardUri ?: return@PrimaryPillButton
                            controller.submitCompleteDriverApplication(
                                context = context,
                                dniNumber = if (dniAlreadySubmitted) null else dniNumber,
                                dniFrontUri = dniFrontUri,
                                dniBackUri = dniBackUri,
                                plate = plate,
                                brand = brand,
                                model = model,
                                year = parsedYear,
                                color = colorText.trim(),
                                capacity = capacity,
                                licenseUri = lic,
                                soatUri = soat,
                                propertyCardUri = card
                            ) { ok, msg ->
                                Toast.makeText(context, msg, Toast.LENGTH_LONG).show()
                                if (ok) {
                                    dniFrontUri = null
                                    dniFrontName = null
                                    dniBackUri = null
                                    dniBackName = null
                                    licenseUri = null
                                    licenseName = null
                                    soatUri = null
                                    soatName = null
                                    propertyCardUri = null
                                    propertyCardName = null
                                }
                            }
                        }
                    )
                }
            }
        }
    }
}

@Composable
private fun VehicleInfoRow(label: String, value: String) {
    Surface(color = SoftContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
        Row(
            Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 12.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically
        ) {
            Text(label, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
            Text(value, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
        }
    }
}

@Composable
private fun DriverDocPickerRow(
    title: String,
    fileName: String?,
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    enabled: Boolean,
    onPick: () -> Unit
) {
    val attached = !fileName.isNullOrBlank()
    AppCard(container = SoftContainer, corner = 18) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(
                Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                IconBubble(
                    icon = if (attached) Icons.Rounded.CheckCircle else icon,
                    size = 38,
                    container = if (attached) SuccessContainer else PrimaryContainer,
                    tint = if (attached) SuccessGreen else PrimaryBlueDark
                )
                Column(Modifier.weight(1f)) {
                    Text(title, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                    Text(
                        text = fileName ?: "Imagen o PDF (máx. 10 MB)",
                        style = MaterialTheme.typography.bodySmall,
                        color = if (attached) SuccessGreen else TextMuted
                    )
                }
            }
            TonalPillButton(
                text = if (attached) "Cambiar archivo" else "Adjuntar archivo",
                icon = Icons.Rounded.AttachFile,
                enabled = enabled,
                onClick = onPick
            )
        }
    }
}
