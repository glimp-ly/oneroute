package com.oneroute.feature.profile

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.OpenableColumns
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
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
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AttachFile
import androidx.compose.material.icons.rounded.Badge
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.CloudUpload
import androidx.compose.material.icons.rounded.DirectionsCar
import androidx.compose.material.icons.rounded.Folder
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.NotificationsActive
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.Shield
import androidx.compose.material.icons.rounded.VerifiedUser
import androidx.compose.material.icons.rounded.Visibility
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTextField
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.PrimaryPillButton
import com.oneroute.core.components.ScreenList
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
import com.oneroute.data.remote.auth.DocStatusDto
import com.oneroute.data.remote.auth.LocalAuthController
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@Composable
fun DocumentVerificationScreen(state: AppState, nav: AppNavigator, focusedVerificationId: String? = null) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val authController = LocalAuthController.current
    val identityStatus = authController?.identityStatus
    val driverStatus = authController?.driverStatus
    val uploadBusy = authController?.uploadBusy == true

    var dniNumber by rememberSaveable { mutableStateOf("") }
    var selectedUri by remember { mutableStateOf<Uri?>(null) }
    var selectedFileName by rememberSaveable { mutableStateOf<String?>(null) }
    var backUri by remember { mutableStateOf<Uri?>(null) }
    var backFileName by rememberSaveable { mutableStateOf<String?>(null) }

    LaunchedEffect(state.isAuthenticated, authController) {
        if (state.isAuthenticated && authController != null) {
            authController.syncIdentityVerification()
            authController.syncDriverStatus()
        }
    }

    val documentPicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenDocument()
    ) { uri ->
        if (uri != null) {
            selectedUri = uri
            scope.launch {
                val name = resolveDisplayNameIO(context, uri)
                if (selectedUri == uri) {
                    selectedFileName = name
                }
            }
        }
    }
    val backDocumentPicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenDocument()
    ) { uri ->
        if (uri != null) {
            backUri = uri
            scope.launch {
                val name = resolveDisplayNameIO(context, uri)
                if (backUri == uri) {
                    backFileName = name
                }
            }
        }
    }

    val effectiveDniEstado = when {
        state.identityVerified || identityStatus?.estado == "aprobado" -> "aprobado"
        else -> identityStatus?.estado.orEmpty()
    }
    val effectiveDriverEstado = when {
        state.driverApproved || driverStatus?.estado == "aprobado" -> "aprobado"
        else -> driverStatus?.estado.orEmpty()
    }

    val canSubmitDni = state.isAuthenticated &&
        effectiveDniEstado != "aprobado" &&
        effectiveDniEstado != "en_revision" &&
        effectiveDniEstado != "pendiente"

    val allRemoteDocs = remember(identityStatus, driverStatus) {
        buildList {
            identityStatus?.documentos?.let { addAll(it) }
            driverStatus?.documentos?.let { addAll(it) }
        }
    }

    val bannerTitle = when (effectiveDniEstado) {
        "aprobado" -> "Identidad DNI Verificada"
        "en_revision", "pendiente" -> "Verificación en Revisión"
        "rechazado" -> "Verificación Rechazada"
        else -> "Verifica tu Identidad (DNI)"
    }
    val bannerSubtitle = when (effectiveDniEstado) {
        "aprobado" -> "Tu documento nacional de identidad fue validado correctamente."
        "en_revision", "pendiente" -> "Recibimos tu documento DNI y está siendo evaluado por el equipo."
        "rechazado" -> identityStatus?.motivoRechazo?.takeIf { it.isNotBlank() }
            ?: "Tu envío anterior fue observado. Puedes subir un nuevo archivo legible."
        else -> "Ingresa tu DNI de 8 dígitos y adjunta una imagen o PDF legible para validar tu cuenta."
    }
    val dniStatusLabel = formatDocumentStatusLabel(effectiveDniEstado, emptyFallback = "Sin enviar")
    val driverStatusLabel = formatDocumentStatusLabel(effectiveDriverEstado, emptyFallback = "No solicitado")

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Documentos",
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
            if (focusedVerificationId != null) {
                item {
                    AppCard(container = PrimaryContainer) {
                        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            Text("Verificación de DNI", style = MaterialTheme.typography.titleSmall)
                            Text(
                                if (identityStatus?.id == focusedVerificationId) "El estado actualizado aparece a continuación."
                                else "Aquí puedes consultar el estado y los documentos de tu expediente actual.",
                                style = MaterialTheme.typography.bodySmall
                            )
                        }
                    }
                }
            }
            item {
                Box(
                    Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(24.dp))
                        .background(Brush.linearGradient(listOf(PrimaryBlue, PrimaryBlueDark)))
                        .padding(18.dp)
                ) {
                    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        Row(
                            Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically
                        ) {
                            Text(
                                bannerTitle,
                                style = MaterialTheme.typography.headlineSmall,
                                color = Color.White,
                                modifier = Modifier.weight(1f)
                            )
                            StatusPill(
                                text = dniStatusLabel,
                                container = Color.White.copy(alpha = 0.2f),
                                content = Color.White
                            )
                        }
                        Text(
                            bannerSubtitle,
                            style = MaterialTheme.typography.bodySmall,
                            color = Color.White.copy(alpha = 0.9f)
                        )
                    }
                }
            }

            item {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    AppCard(container = SoftContainer, corner = 18, modifier = Modifier.weight(1f)) {
                        Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            IconBubble(Icons.Rounded.VerifiedUser, size = 36, container = PrimaryContainer, tint = PrimaryBlueDark)
                            Column {
                                Text("Estado DNI", style = MaterialTheme.typography.labelSmall, color = TextSecondary)
                                Text(dniStatusLabel, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                            }
                        }
                    }
                    AppCard(container = SoftContainer, corner = 18, modifier = Modifier.weight(1f)) {
                        Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            IconBubble(Icons.Rounded.DirectionsCar, size = 36, container = PrimaryContainer, tint = PrimaryBlueDark)
                            Column {
                                Text("Conductor", style = MaterialTheme.typography.labelSmall, color = TextSecondary)
                                Text(driverStatusLabel, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                            }
                        }
                    }
                }
            }

            if (canSubmitDni && authController != null) {
                item {
                    AppCard(corner = 22) {
                        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp)
                            ) {
                                Icon(Icons.Rounded.Badge, contentDescription = null, tint = PrimaryBlue)
                                Text("Enviar documento DNI", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                            }
                            AppTextField(
                                value = dniNumber,
                                onValueChange = { input ->
                                    dniNumber = input.filter(Char::isDigit).take(8)
                                },
                                label = "Número de DNI (8 dígitos)",
                                leadingIcon = Icons.Rounded.Badge,
                                keyboardType = KeyboardType.Number,
                                supportingText = "Formatos permitidos: JPG, PNG, WebP o PDF (máx. 10 MB)"
                            )
                            Surface(
                                color = SoftContainer,
                                shape = RoundedCornerShape(14.dp),
                                modifier = Modifier.fillMaxWidth()
                            ) {
                                Row(
                                    Modifier.padding(12.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(10.dp)
                                ) {
                                    IconBubble(Icons.Rounded.AttachFile, size = 36, container = PrimaryContainer, tint = PrimaryBlueDark)
                                    Column(Modifier.weight(1f)) {
                                        Text("Archivo adjunto", style = MaterialTheme.typography.labelSmall, color = TextMuted)
                                        Text(
                                            text = selectedFileName ?: "Ningún archivo seleccionado",
                                            style = MaterialTheme.typography.bodyMedium,
                                            color = if (selectedFileName != null) TextPrimary else TextSecondary
                                        )
                                    }
                                }
                            }
                            TonalPillButton(
                                text = if (selectedUri == null) "Seleccionar frente del DNI (imagen o PDF)" else "Frente: ${selectedFileName ?: "archivo"}",
                                icon = Icons.Rounded.AttachFile,
                                enabled = !uploadBusy,
                                onClick = {
                                    documentPicker.launch(arrayOf("image/*", "application/pdf"))
                                }
                            )
                            TonalPillButton(
                                text = if (backUri == null) "Seleccionar reverso del DNI (opcional)" else "Reverso: ${backFileName ?: "archivo"}",
                                icon = Icons.Rounded.AttachFile,
                                enabled = !uploadBusy,
                                onClick = {
                                    backDocumentPicker.launch(arrayOf("image/*", "application/pdf"))
                                }
                            )
                            PrimaryPillButton(
                                text = if (uploadBusy) "Subiendo documento DNI..." else "Subir documento DNI",
                                icon = Icons.Rounded.CloudUpload,
                                enabled = dniNumber.length == 8 && selectedUri != null && !uploadBusy,
                                onClick = {
                                    val uri = selectedUri ?: return@PrimaryPillButton
                                    authController.submitIdentityVerification(
                                        context = context,
                                        dniNumber = dniNumber,
                                        fileUri = uri,
                                        backFileUri = backUri
                                    ) { ok, msg ->
                                        Toast.makeText(context, msg, Toast.LENGTH_LONG).show()
                                        if (ok) {
                                            selectedUri = null
                                            selectedFileName = null
                                            backUri = null
                                            backFileName = null
                                        }
                                    }
                                }
                            )
                        }
                    }
                }
            }

            item {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text("Expediente Digital", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                        Text("Documentos registrados en tu cuenta", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                    }
                    Icon(Icons.Rounded.Folder, contentDescription = null, tint = PrimaryBlue)
                }
            }

            if (allRemoteDocs.isEmpty()) {
                item {
                    AppCard(container = SoftContainer, corner = 20) {
                        Column(
                            Modifier.fillMaxWidth().padding(18.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(6.dp)
                        ) {
                            IconBubble(Icons.Rounded.Folder, size = 44, container = PrimaryContainer, tint = PrimaryBlueDark)
                            Text("Sin documentos cargados", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                            Text(
                                text = if (state.isAuthenticated) {
                                    "Cuando envíes tu DNI o postules como conductor, tus archivos aparecerán aquí."
                                } else {
                                    "Inicia sesión para consultar y cargar tus documentos."
                                },
                                style = MaterialTheme.typography.bodySmall,
                                color = TextSecondary,
                                textAlign = TextAlign.Center
                            )
                        }
                    }
                }
            } else {
                items(allRemoteDocs, key = { it.id.ifBlank { "${it.tipo}-${it.url}" } }) { doc ->
                    RemoteDocumentCard(doc = doc) { url ->
                        openPresignedDocument(context, url)
                    }
                }
            }

            item {
                AppCard(container = SoftContainer, corner = 20) {
                    Row(Modifier.padding(14.dp), verticalAlignment = Alignment.Top, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        IconBubble(Icons.Rounded.Lock, size = 38, container = PrimaryContainer, tint = PrimaryBlueDark)
                        Column {
                            Text("Privacidad y resguardo confidencial", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                            Text(
                                "Tus archivos privados se almacenan con acceso firmado temporal conforme a la Ley de Protección de Datos Personales N.º 29733. Ningún pasajero tiene acceso a tus identificaciones.",
                                style = MaterialTheme.typography.bodySmall,
                                color = TextSecondary
                            )
                        }
                    }
                }
            }

            if (state.isAuthenticated && authController != null) {
                item {
                    TonalPillButton(
                        text = "Actualizar estado de documentos",
                        icon = Icons.Rounded.Refresh,
                        enabled = !uploadBusy,
                        onClick = {
                            authController.syncIdentityVerification()
                            authController.syncDriverStatus()
                            Toast.makeText(context, "Actualizando expediente...", Toast.LENGTH_SHORT).show()
                        }
                    )
                }
            }
        }
    }
}

@Composable
internal fun RemoteDocumentCard(doc: DocStatusDto, onOpenUrl: (String) -> Unit) {
    val (pillBg, pillFg, statusIcon) = when (doc.estado.lowercase()) {
        "aprobado" -> Triple(SuccessContainer, SuccessGreen, Icons.Rounded.CheckCircle)
        "en_revision", "pendiente" -> Triple(WarningContainer, WarningAmber, Icons.Rounded.Schedule)
        "rechazado" -> Triple(DangerContainer, DangerRed, Icons.Rounded.NotificationsActive)
        else -> Triple(PrimaryContainer, PrimaryBlueDark, Icons.Rounded.VerifiedUser)
    }
    val docIcon = when {
        doc.tipo.lowercase().startsWith("dni") -> Icons.Rounded.Badge
        doc.tipo.lowercase() == "licencia" -> Icons.Rounded.VerifiedUser
        doc.tipo.lowercase() == "soat" -> Icons.Rounded.Shield
        doc.tipo.lowercase() == "tarjeta_propiedad" -> Icons.Rounded.DirectionsCar
        else -> Icons.Rounded.Folder
    }

    AppCard(corner = 22) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                IconBubble(docIcon, size = 40, container = SoftContainer, tint = PrimaryBlueDark)
                Column(Modifier.weight(1f)) {
                    Text(formatDocumentTypeTitle(doc.tipo), style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                    Text("Documento privado en almacenamiento cifrado", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                }
                StatusPill(
                    text = formatDocumentStatusLabel(doc.estado, emptyFallback = "Registrado"),
                    container = pillBg,
                    content = pillFg,
                    icon = statusIcon
                )
            }
            if (doc.url.isNotBlank()) {
                TonalPillButton(
                    text = "Ver copia",
                    icon = Icons.Rounded.Visibility,
                    onClick = { onOpenUrl(doc.url) }
                )
            }
        }
    }
}

internal fun formatDocumentTypeTitle(tipo: String): String = when (tipo.lowercase()) {
    "dni" -> "Documento Nacional de Identidad (DNI)"
    "dni_frente" -> "DNI - Anverso (Frente)"
    "dni_reverso" -> "DNI - Reverso (Atrás)"
    "licencia" -> "Licencia de Conducir"
    "soat" -> "Seguro Obligatorio (SOAT)"
    "tarjeta_propiedad" -> "Tarjeta de Propiedad Vehicular"
    else -> tipo.replace('_', ' ').replaceFirstChar { it.uppercase() }.ifBlank { "Documento" }
}

internal fun formatDocumentStatusLabel(estado: String, emptyFallback: String): String = when (estado.lowercase()) {
    "aprobado" -> "Aprobado"
    "en_revision" -> "En revisión"
    "pendiente" -> "Pendiente"
    "rechazado" -> "Rechazado"
    "no_solicitado" -> "No solicitado"
    else -> emptyFallback
}

internal suspend fun resolveDisplayNameIO(context: Context, uri: Uri): String =
    withContext(Dispatchers.IO) {
        resolveDisplayName(context.applicationContext, uri)
    }

internal fun resolveDisplayName(context: Context, uri: Uri): String {
    val queried = runCatching {
        context.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { cursor ->
            val idx = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
            if (idx >= 0 && cursor.moveToFirst()) cursor.getString(idx) else null
        }
    }.getOrNull()
    return queried?.takeIf { it.isNotBlank() } ?: uri.lastPathSegment?.substringAfterLast('/') ?: "Archivo seleccionado"
}

internal fun openPresignedDocument(context: Context, url: String) {
    runCatching {
        val intent = Intent(Intent.ACTION_VIEW, Uri.parse(url))
        context.startActivity(intent)
    }.onFailure {
        Toast.makeText(context, "No se pudo abrir el documento en el dispositivo.", Toast.LENGTH_SHORT).show()
    }
}
