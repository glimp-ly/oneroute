package com.oneroute.feature.support

import android.content.Intent
import android.net.Uri
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.AttachFile
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Delete
import androidx.compose.material.icons.rounded.Gavel
import androidx.compose.material.icons.rounded.LocationOn
import androidx.compose.material.icons.automirrored.rounded.OpenInNew
import androidx.compose.material.icons.rounded.Person
import androidx.compose.material.icons.rounded.Phone
import androidx.compose.material.icons.rounded.Report
import androidx.compose.material.icons.rounded.Shield
import androidx.compose.material.icons.rounded.Star
import androidx.compose.material.icons.rounded.Warning
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.PrimaryTabRow
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Tab
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTextField
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.PrimaryPillButton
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
import com.oneroute.data.remote.auth.LocalAuthController
import com.oneroute.data.remote.bookings.LocalBookingsController
import com.oneroute.data.remote.messaging.LocalMessagingController
import com.oneroute.data.remote.messaging.reportReservations
import com.oneroute.data.remote.tracking.DeviceLocationHelper
import com.oneroute.data.repository.MockRepository
import kotlinx.coroutines.launch

@Composable
fun EmergencyContactsScreen(state: AppState, nav: AppNavigator) {
    val context = LocalContext.current
    val authController = LocalAuthController.current
    LaunchedEffect(authController, state.isAuthenticated) {
        if (authController != null && state.isAuthenticated) {
            authController.syncEmergencyContacts()
        }
    }
    var showAddDialog by remember { mutableStateOf(false) }
    var name by remember { mutableStateOf("") }
    var relationship by remember { mutableStateOf("") }
    var phone by remember { mutableStateOf("+51 ") }
    var isPrimary by remember { mutableStateOf(false) }

    if (showAddDialog) {
        AlertDialog(
            onDismissRequest = { showAddDialog = false },
            title = { Text("Agregar Contacto de Emergencia") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    AppTextField(value = name, onValueChange = { name = it }, label = "Nombre completo", leadingIcon = Icons.Rounded.Person)
                    AppTextField(value = relationship, onValueChange = { relationship = it }, label = "Parentesco (ej. Madre, Hermano)")
                    AppTextField(value = phone, onValueChange = { phone = it }, label = "Telefono", leadingIcon = Icons.Rounded.Phone, keyboardType = KeyboardType.Phone)
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                        Text("Marcar como contacto principal", style = MaterialTheme.typography.bodyMedium)
                        Switch(checked = isPrimary, onCheckedChange = { isPrimary = it })
                    }
                }
            },
            confirmButton = {
                TextButton(onClick = {
                    val cleanName = name.trim()
                    val cleanPhone = phone.trim()
                    if (cleanName.isNotEmpty() && cleanPhone.isNotEmpty()) {
                        if (authController != null && state.isAuthenticated) {
                            authController.addEmergencyContact(cleanName, relationship, cleanPhone, isPrimary) { ok, msg ->
                                Toast.makeText(context, msg, Toast.LENGTH_SHORT).show()
                                if (ok) {
                                    name = ""
                                    relationship = ""
                                    phone = "+51 "
                                    isPrimary = false
                                    showAddDialog = false
                                }
                            }
                        } else if (state.addEmergencyContact(cleanName, relationship, cleanPhone, isPrimary)) {
                            name = ""
                            relationship = ""
                            phone = "+51 "
                            isPrimary = false
                            showAddDialog = false
                            Toast.makeText(context, "Contacto agregado", Toast.LENGTH_SHORT).show()
                        }
                    } else {
                        Toast.makeText(context, "Completa nombre y telefono", Toast.LENGTH_SHORT).show()
                    }
                }) { Text("Guardar") }
            },
            dismissButton = { TextButton(onClick = { showAddDialog = false }) { Text("Cancelar") } }
        )
    }

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Contactos de Emergencia",
                showBrandLogo = true,
                onBack = { nav.back() },
                avatarInitials = state.currentUser.initials,
                onAvatarClick = { nav.selectTab(MainTab.PERFIL) }
            )
        },
        floatingActionButton = {
            ExtendedFloatingActionButton(
                onClick = { showAddDialog = true },
                containerColor = PrimaryBlue,
                contentColor = Color.White,
                shape = CircleShape,
                icon = { Icon(Icons.Rounded.Add, contentDescription = null) },
                text = { Text("Agregar contacto") }
            )
        },
        containerColor = CanvasBackground
    ) { padding ->
        ScreenList(padding) {
            item {
                AppCard(container = SoftContainer, corner = 20) {
                    Row(Modifier.padding(14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        IconBubble(Icons.Rounded.Shield, size = 40, container = PrimaryContainer, tint = PrimaryBlueDark)
                        Text(
                            "Al activar el boton SOS durante un viaje activo, la plataforma notificara automaticamente a tus contactos configurados junto con tu ubicacion GPS.",
                            style = MaterialTheme.typography.bodySmall,
                            color = TextSecondary
                        )
                    }
                }
            }

            items(state.emergencyContacts, key = { it.id }) { contact ->
                AppCard(corner = 20) {
                    Row(Modifier.padding(14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        IconBubble(Icons.Rounded.Phone, size = 42, container = if (contact.isPrimary) PrimaryBlue else SoftContainer, tint = if (contact.isPrimary) Color.White else PrimaryBlueDark)
                        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                Text(contact.name, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                if (contact.isPrimary) StatusPill("Principal", container = PrimaryContainer, content = PrimaryBlueDark)
                            }
                            Text("${contact.relationship} • ${contact.phone}", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                        }
                        if (!contact.isPrimary) {
                            IconButton(onClick = {
                                if (authController != null && state.isAuthenticated) {
                                    authController.setPrimaryEmergencyContact(contact.id) { msg ->
                                        Toast.makeText(context, msg, Toast.LENGTH_SHORT).show()
                                    }
                                } else {
                                    state.setPrimaryEmergencyContact(contact.id)
                                }
                            }) {
                                Icon(Icons.Rounded.Star, contentDescription = "Hacer principal", tint = TextMuted)
                            }
                        }
                        IconButton(onClick = {
                            if (authController != null && state.isAuthenticated) {
                                authController.deleteEmergencyContact(contact.id) { msg ->
                                    Toast.makeText(context, msg, Toast.LENGTH_SHORT).show()
                                }
                            } else {
                                state.removeEmergencyContact(contact.id)
                            }
                        }) {
                            Icon(Icons.Rounded.Delete, contentDescription = "Eliminar", tint = DangerRed)
                        }
                    }
                }
            }

            item { Spacer(Modifier.height(64.dp)) }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun SafetyReportsScreen(
    tripId: String?, initialTab: Int, state: AppState, nav: AppNavigator, focusedReportId: String? = null
) {
    val context = LocalContext.current
    val messagingController = LocalMessagingController.current
    val bookingsController = LocalBookingsController.current
    val coroutineScope = rememberCoroutineScope()
    val isBusy = messagingController?.busy == true

    LaunchedEffect(messagingController, state.isAuthenticated) {
        if (messagingController != null && state.isAuthenticated) {
            messagingController.syncReceivedReports()
        }
    }

    val matchedTrip = remember(tripId, state.scheduledTrips) {
        tripId?.let { id ->
            state.scheduledTrip(id) ?: state.scheduledTrips.firstOrNull { it.reservationId == id }
        } ?: state.scheduledTrips.firstOrNull()
    }

    var tabIndex by rememberSaveable(initialTab) { mutableIntStateOf(initialTab.coerceIn(0, 2)) }

    // Tab 0: Incidentes
    var incidentCat by remember { mutableStateOf(MockRepository.incidentCategories.first()) }
    var incidentDesc by remember { mutableStateOf("") }
    var incidentEvidenceUri by remember { mutableStateOf<Uri?>(null) }
    val incidentFilePicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.GetContent()
    ) { uri -> incidentEvidenceUri = uri }

    LaunchedEffect(bookingsController, state.isAuthenticated, tabIndex) {
        if (state.isAuthenticated && tabIndex == 1) bookingsController?.syncMyBookings()
    }
    val reservations = remember(tripId, state.scheduledTrips, state.historyTrips) {
        reportReservations(state.scheduledTrips, state.historyTrips, tripId)
    }
    var selectedReservationId by rememberSaveable(tripId, state.remoteUserId) { mutableStateOf<String?>(null) }
    var reservationMenuOpen by remember { mutableStateOf(false) }
    val reportReservation = reservations.firstOrNull { it.reservationId == selectedReservationId }
        ?: reservations.singleOrNull()
    var reportError by rememberSaveable { mutableStateOf<String?>(null) }
    val selectedReportCats = remember { mutableStateListOf("Incumplimiento") }
    var reportDesc by remember { mutableStateOf("") }
    var reportEvidenceUri by remember { mutableStateOf<Uri?>(null) }
    val reportFilePicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.GetContent()
    ) { uri -> reportEvidenceUri = uri }

    // Tab 2: Descargos
    var defenseCaseId by remember { mutableStateOf<String?>(null) }
    var defenseText by remember { mutableStateOf("") }
    var defenseEvidenceUri by remember { mutableStateOf<Uri?>(null) }
    val defenseFilePicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.GetContent()
    ) { uri -> defenseEvidenceUri = uri }

    if (defenseCaseId != null) {
        AlertDialog(
            onDismissRequest = {
                defenseCaseId = null
                defenseEvidenceUri = null
            },
            title = { Text("Presentar Descargo (Plazo 7 dias)") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    AppTextField(
                        value = defenseText,
                        onValueChange = { defenseText = it },
                        label = "Tu version de los hechos",
                        singleLine = false,
                        minLines = 4
                    )
                    EvidenceAttachmentRow(
                        selectedUri = defenseEvidenceUri,
                        onPick = { defenseFilePicker.launch("*/*") },
                        onClear = { defenseEvidenceUri = null }
                    )
                }
            },
            confirmButton = {
                TextButton(
                    enabled = !isBusy,
                    onClick = {
                        val id = defenseCaseId!!
                        if (messagingController != null) {
                            messagingController.submitDefense(
                                reportId = id,
                                defenseText = defenseText,
                                context = context,
                                evidenceUri = defenseEvidenceUri
                            ) { ok, msg ->
                                if (ok) {
                                    defenseText = ""
                                    defenseEvidenceUri = null
                                    defenseCaseId = null
                                }
                                Toast.makeText(context, msg, Toast.LENGTH_SHORT).show()
                            }
                        } else if (state.submitReportDefense(id, defenseText)) {
                            defenseText = ""
                            defenseEvidenceUri = null
                            defenseCaseId = null
                            Toast.makeText(context, "Descargo registrado", Toast.LENGTH_SHORT).show()
                        }
                    }
                ) { Text(if (isBusy) "Enviando..." else "Enviar descargo") }
            },
            dismissButton = {
                TextButton(onClick = {
                    defenseCaseId = null
                    defenseEvidenceUri = null
                }) { Text("Cancelar") }
            }
        )
    }

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Seguridad, Incidentes y Reportes",
                showBrandLogo = true,
                onBack = { nav.back() },
                avatarInitials = state.currentUser.initials
            )
        },
        containerColor = CanvasBackground
    ) { padding ->
        Column(Modifier.padding(top = padding.calculateTopPadding())) {
            PrimaryTabRow(selectedTabIndex = tabIndex, containerColor = CardSurface, contentColor = PrimaryBlue) {
                Tab(selected = tabIndex == 0, onClick = { tabIndex = 0 }, text = { Text("Incidentes") })
                Tab(selected = tabIndex == 1, onClick = { tabIndex = 1 }, text = { Text("Reportar") })
                Tab(selected = tabIndex == 2, onClick = { tabIndex = 2 }, text = { Text("Descargos (${state.receivedReportCases.size})") })
            }

            ScreenList(
                padding = androidx.compose.foundation.layout.PaddingValues(bottom = padding.calculateBottomPadding()),
                modifier = Modifier.imePadding()
            ) {
                when (tabIndex) {
                    0 -> {
                        item {
                            AppCard(corner = 22) {
                                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                        Icon(Icons.Rounded.Warning, contentDescription = null, tint = WarningAmber)
                                        Text("Reportar Incidente en Viaje", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                                    }
                                    Text("Registra fallas mecanicas, desvios, conflictos o acoso (distinto al boton SOS 105).", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                        MockRepository.incidentCategories.forEach { cat ->
                                            SelectChip(text = cat, selected = incidentCat == cat, onClick = { incidentCat = cat })
                                        }
                                    }
                                    AppTextField(value = incidentDesc, onValueChange = { incidentDesc = it }, label = "Descripcion del incidente", singleLine = false, minLines = 3)
                                    EvidenceAttachmentRow(
                                        selectedUri = incidentEvidenceUri,
                                        onPick = { incidentFilePicker.launch("*/*") },
                                        onClear = { incidentEvidenceUri = null }
                                    )
                                    StatusPill("Se adjuntara tu ubicacion GPS y hora actual", container = SoftContainer, content = PrimaryBlueDark, icon = Icons.Rounded.LocationOn)
                                    PrimaryPillButton(
                                        text = if (isBusy) "Registrando..." else "Registrar incidente",
                                        enabled = !isBusy,
                                        onClick = {
                                            val targetTripId = matchedTrip?.id ?: tripId ?: "st1"
                                            val targetResId = matchedTrip?.reservationId?.takeIf { it.isNotBlank() }
                                            if (messagingController != null) {
                                                coroutineScope.launch {
                                                    val loc = DeviceLocationHelper.getLastLocation(context)
                                                    messagingController.reportIncident(
                                                        viajeId = targetTripId,
                                                        category = incidentCat,
                                                        description = incidentDesc,
                                                        lat = loc?.first,
                                                        lng = loc?.second,
                                                        reservaId = targetResId,
                                                        context = context,
                                                        evidenceUri = incidentEvidenceUri
                                                    ) { ok, msg ->
                                                        if (ok) {
                                                            incidentDesc = ""
                                                            incidentEvidenceUri = null
                                                        }
                                                        Toast.makeText(context, msg, Toast.LENGTH_SHORT).show()
                                                    }
                                                }
                                            } else if (state.reportIncident(targetTripId, incidentCat, incidentDesc)) {
                                                incidentDesc = ""
                                                incidentEvidenceUri = null
                                                Toast.makeText(context, "Incidente registrado correctamente", Toast.LENGTH_SHORT).show()
                                            } else {
                                                Toast.makeText(context, "Describe el incidente", Toast.LENGTH_SHORT).show()
                                            }
                                        }
                                    )
                                }
                            }
                        }
                        if (state.reportedIncidents.isNotEmpty()) {
                            item { SectionHeader("Incidentes enviados", badge = state.reportedIncidents.size.toString()) }
                            items(state.reportedIncidents, key = { it.id }) { inc ->
                                AppCard(container = SoftContainer, corner = 18) {
                                    Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                                            Text(inc.category, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                            StatusPill(inc.status, container = WarningContainer, content = WarningAmber)
                                        }
                                        Text(inc.description, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                        Text("${inc.locationLabel} • ${inc.createdAt}", style = MaterialTheme.typography.labelSmall, color = TextMuted)
                                    }
                                }
                            }
                        }
                    }

                    1 -> {
                        item {
                            AppCard(corner = 22) {
                                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                        Icon(Icons.Rounded.Report, contentDescription = null, tint = DangerRed)
                                        Text("Reportar Usuario (Inmutable)", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                                    }
                                    StatusPill("El reporte original no podra editarse ni eliminarse", container = DangerContainer, content = DangerRed)
                                    when {
                                        !state.isAuthenticated -> Text(
                                            "Inicia sesión para enviar un reclamo formal.",
                                            style = MaterialTheme.typography.bodySmall,
                                            color = TextSecondary
                                        )
                                        reservations.isEmpty() -> {
                                            Text(
                                                "No hay una reserva asociada a este reclamo.",
                                                style = MaterialTheme.typography.bodySmall,
                                                color = TextSecondary
                                            )
                                            TextButton(onClick = { bookingsController?.syncMyBookings() }) {
                                                Text("Actualizar reservas")
                                            }
                                        }
                                        else -> Box {
                                            TextButton(
                                                enabled = !isBusy,
                                                onClick = { reservationMenuOpen = true }
                                            ) {
                                                Text(reportReservation?.label ?: "Seleccionar reserva")
                                            }
                                            DropdownMenu(
                                                expanded = reservationMenuOpen,
                                                onDismissRequest = { reservationMenuOpen = false }
                                            ) {
                                                reservations.forEach { reservation ->
                                                    DropdownMenuItem(
                                                        text = { Text(reservation.label) },
                                                        onClick = {
                                                            selectedReservationId = reservation.reservationId
                                                            reservationMenuOpen = false
                                                            reportError = null
                                                        }
                                                    )
                                                }
                                            }
                                        }
                                    }
                                    reportReservation?.let {
                                        Text(
                                            "Persona reportada: ${it.reportedName}",
                                            style = MaterialTheme.typography.bodySmall,
                                            color = TextSecondary
                                        )
                                    }
                                    Text("Motivos (puedes elegir varios):", style = MaterialTheme.typography.labelMedium, color = TextSecondary)
                                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                        MockRepository.reportCategories.forEach { cat ->
                                            val sel = cat in selectedReportCats
                                            SelectChip(text = cat, selected = sel, onClick = { if (sel) selectedReportCats.remove(cat) else selectedReportCats.add(cat) })
                                        }
                                    }
                                    AppTextField(value = reportDesc, onValueChange = { reportDesc = it }, label = "Detalle de lo ocurrido", singleLine = false, minLines = 3)
                                    EvidenceAttachmentRow(
                                        selectedUri = reportEvidenceUri,
                                        onPick = { reportFilePicker.launch("*/*") },
                                        onClear = { reportEvidenceUri = null }
                                    )
                                    reportError?.let {
                                        Text(it, style = MaterialTheme.typography.bodySmall, color = DangerRed)
                                    }
                                    PrimaryPillButton(
                                        text = if (isBusy) "Enviando reporte..." else "Enviar reporte formal",
                                        enabled = !isBusy && state.isAuthenticated && messagingController != null &&
                                            reportReservation != null && reportDesc.isNotBlank() && selectedReportCats.isNotEmpty(),
                                        onClick = {
                                            val reservation = reportReservation ?: return@PrimaryPillButton
                                            reportError = null
                                            messagingController?.createUserReport(
                                                reservation = reservation,
                                                categories = selectedReportCats.toList(),
                                                description = reportDesc,
                                                context = context,
                                                evidenceUri = reportEvidenceUri
                                            ) { ok, message ->
                                                if (ok) {
                                                    reportDesc = ""
                                                    reportEvidenceUri = null
                                                    Toast.makeText(context, message, Toast.LENGTH_SHORT).show()
                                                } else {
                                                    reportError = message
                                                }
                                            }
                                        }
                                    )
                                }
                            }
                        }
                        if (state.userReports.isNotEmpty()) {
                            item { SectionHeader("Reportes enviados", badge = state.userReports.size.toString()) }
                            items(state.userReports, key = { it.id }) { rep ->
                                AppCard(container = SoftContainer, corner = 18) {
                                    Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                                            Text("Contra: ${rep.reportedUserName}", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                            StatusPill(rep.status, container = PrimaryContainer, content = PrimaryBlueDark)
                                        }
                                        Text("Motivos: ${rep.categories.joinToString(", ")}", style = MaterialTheme.typography.labelMedium, color = PrimaryBlue)
                                        Text(rep.description, style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                        Text("Código: ${rep.id}", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                    }
                                }
                            }
                        }
                    }

                    else -> {
                        item {
                            AppCard(container = SoftContainer, corner = 18) {
                                Row(Modifier.padding(14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                    IconBubble(Icons.Rounded.Gavel, size = 38, container = PrimaryContainer, tint = PrimaryBlueDark)
                                    Text(
                                        "Tienes 7 dias calendario desde la notificacion formal para presentar descargos. No responder no implica culpabilidad.",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = TextSecondary
                                    )
                                }
                            }
                        }
                        if (state.receivedReportCases.isEmpty()) {
                            item {
                                AppCard(container = SoftContainer, corner = 18) {
                                    Column(Modifier.fillMaxWidth().padding(20.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                        Text("No tienes reportes recibidos pendientes", style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                        Text("Tu cuenta no registra notificaciones de descargo.", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                                    }
                                }
                            }
                        } else {
                            items(state.receivedReportCases.sortedByDescending { it.id == focusedReportId }, key = { it.id }) { caseItem ->
                                val evidenceLinks = messagingController?.receivedReportEvidenceUrls?.get(caseItem.id).orEmpty()
                                AppCard(corner = 20) {
                                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                                            Text(caseItem.tripLabel, style = MaterialTheme.typography.titleSmall, color = TextPrimary)
                                        if (caseItem.id == focusedReportId) {
                                            StatusPill("Caso de la notificación", container = PrimaryContainer, content = PrimaryBlue)
                                        }
                                            StatusPill(
                                                if (caseItem.defenseSubmitted) "Descargo enviado" else "${caseItem.remainingCalendarDays} dias restantes",
                                                container = if (caseItem.defenseSubmitted) SuccessContainer else WarningContainer,
                                                content = if (caseItem.defenseSubmitted) SuccessGreen else WarningAmber
                                            )
                                        }
                                        Text("Motivo: ${caseItem.category}", style = MaterialTheme.typography.labelMedium, color = PrimaryBlue)
                                        Text(caseItem.summary, style = MaterialTheme.typography.bodySmall, color = TextSecondary)

                                        if (evidenceLinks.isNotEmpty()) {
                                            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                                Text("Evidencias adjuntas:", style = MaterialTheme.typography.labelMedium, color = TextPrimary)
                                                evidenceLinks.forEachIndexed { idx, link ->
                                                    val isUrl = link.startsWith("http://") || link.startsWith("https://")
                                                    Surface(
                                                        onClick = {
                                                            if (isUrl) {
                                                                runCatching {
                                                                    context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(link)))
                                                                }.onFailure {
                                                                    Toast.makeText(context, "No se pudo abrir la evidencia", Toast.LENGTH_SHORT).show()
                                                                }
                                                            } else {
                                                                Toast.makeText(context, "Archivo registrado: $link", Toast.LENGTH_SHORT).show()
                                                            }
                                                        },
                                                        color = SoftContainer,
                                                        shape = RoundedCornerShape(12.dp),
                                                        modifier = Modifier.fillMaxWidth()
                                                    ) {
                                                        Row(
                                                            Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                                                            verticalAlignment = Alignment.CenterVertically,
                                                            horizontalArrangement = Arrangement.SpaceBetween
                                                        ) {
                                                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                                                Icon(Icons.Rounded.AttachFile, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(16.dp))
                                                                Text("Evidencia #${idx + 1}", style = MaterialTheme.typography.labelMedium, color = PrimaryBlueDark)
                                                            }
                                                            if (isUrl) {
                                                                Icon(Icons.AutoMirrored.Rounded.OpenInNew, contentDescription = "Abrir evidencia", tint = PrimaryBlue, modifier = Modifier.size(16.dp))
                                                            }
                                                        }
                                                    }
                                                }
                                            }
                                        }

                                        if (caseItem.defenseSubmitted && caseItem.defenseText != null) {
                                            Text("Tu descargo: \"${caseItem.defenseText}\"", style = MaterialTheme.typography.bodySmall, color = TextPrimary)
                                        } else if (!caseItem.defenseSubmitted) {
                                            TonalPillButton(
                                                text = "Presentar descargo",
                                                onClick = { defenseCaseId = caseItem.id }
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
    }
}

@Composable
private fun EvidenceAttachmentRow(
    selectedUri: Uri?,
    onPick: () -> Unit,
    onClear: () -> Unit
) {
    if (selectedUri == null) {
        TonalPillButton(
            text = "Adjuntar evidencia (foto o PDF)",
            icon = Icons.Rounded.AttachFile,
            onClick = onPick
        )
    } else {
        Surface(color = SoftContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
            Row(
                Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween
            ) {
                Row(
                    modifier = Modifier.weight(1f),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Icon(Icons.Rounded.AttachFile, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(18.dp))
                    Text(
                        selectedUri.lastPathSegment?.substringAfterLast('/')?.takeIf { it.isNotBlank() } ?: "Archivo seleccionado",
                        style = MaterialTheme.typography.labelMedium,
                        color = TextPrimary,
                        maxLines = 1
                    )
                }
                IconButton(onClick = onClear, modifier = Modifier.size(28.dp)) {
                    Icon(Icons.Rounded.Close, contentDescription = "Quitar adjunto", tint = TextSecondary, modifier = Modifier.size(16.dp))
                }
            }
        }
    }
}
