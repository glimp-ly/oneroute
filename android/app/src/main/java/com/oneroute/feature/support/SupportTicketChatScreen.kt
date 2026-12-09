package com.oneroute.feature.support

import android.content.Intent
import android.net.Uri
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.Send
import androidx.compose.material.icons.rounded.AttachFile
import androidx.compose.material.icons.rounded.CameraAlt
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.CreditCard
import androidx.compose.material.icons.rounded.DoneAll
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.automirrored.rounded.OpenInNew
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.SupportAgent
import androidx.compose.material.icons.rounded.ThumbUp
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextField
import androidx.compose.material3.TextButton
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.AvatarBadge
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.StatusPill
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.Route
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.CardSurface
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.PrimaryBlueDark
import com.oneroute.core.theme.PrimaryContainer
import com.oneroute.core.theme.SoftContainer
import com.oneroute.core.theme.TextMuted
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary
import com.oneroute.data.remote.messaging.LocalMessagingController
import com.oneroute.data.remote.messaging.formatLimaHour

private val supportQuickReplies = listOf("Si, por favor", "Puedo cambiar mi CCI?", "Necesito el comprobante")

private data class TicketDisplayMessage(
    val id: String,
    val fromMe: Boolean,
    val text: String,
    val time: String,
    val attachments: List<String> = emptyList()
)

@Composable
fun SupportTicketChatScreen(ticketId: String, state: AppState, nav: AppNavigator) {
    val context = LocalContext.current
    val messagingController = LocalMessagingController.current
    var draft by rememberSaveable { mutableStateOf("") }
    var pendingAttachmentUri by remember { mutableStateOf<Uri?>(null) }
    val listState = rememberLazyListState()

    val isBusy = messagingController?.busy == true

    val filePicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.GetContent()
    ) { uri -> pendingAttachmentUri = uri }

    val activeTicket = messagingController?.supportTickets?.firstOrNull { it.id == ticketId }
    val thread = messagingController?.ticketMessages(ticketId).takeIf { state.isAuthenticated }
    val threadError = messagingController?.ticketMessagesError(ticketId).takeIf { state.isAuthenticated }
    val canReply = thread != null && state.isAuthenticated && messagingController != null

    LaunchedEffect(ticketId, messagingController, state.remoteUserId) {
        if (state.isAuthenticated && messagingController != null) {
            messagingController.syncTickets()
            messagingController.syncTicketMessages(ticketId)
        }
    }

    val displayCode = activeTicket?.codigo?.takeIf { it.isNotBlank() }
        ?: ticketId.takeLast(6).uppercase()
    val ticketSubject = activeTicket?.asunto?.takeIf { it.isNotBlank() }
        ?: if (state.isAuthenticated) "Consulta de soporte" else "Soporte al usuario"
    val ticketCategory = activeTicket?.categoria?.takeIf { it.isNotBlank() }?.replaceFirstChar { it.uppercase() }
        ?: "Atencion al usuario"
    val ticketStatus = activeTicket?.estado?.takeIf { it.isNotBlank() }?.replace('_', ' ')?.replaceFirstChar { it.uppercase() }
        ?: "Abierto"

    val displayMessages = thread.orEmpty().map { dto ->
        TicketDisplayMessage(
            id = dto.id,
            fromMe = dto.autorId.equals(state.remoteUserId, ignoreCase = true),
            text = dto.mensaje,
            time = formatLimaHour(dto.createdAt),
            attachments = dto.adjuntoUrls.orEmpty().ifEmpty { dto.adjuntos.orEmpty() }
        )
    }

    fun refreshConversation() {
        messagingController?.syncTickets()
        messagingController?.syncTicketMessages(ticketId)
    }

    LaunchedEffect(ticketId, displayMessages.size, threadError) {
        if (displayMessages.isNotEmpty()) {
            val headerItems = if (threadError == null) 1 else 2
            listState.animateScrollToItem(displayMessages.lastIndex + headerItems)
        }
    }

    fun sendTextOrAttachment(text: String, clearDraft: Boolean) {
        val clean = text.trim()
        val uri = pendingAttachmentUri
        if (clean.isEmpty() && uri == null) return
        if (canReply) {
            messagingController.sendTicketMessage(
                ticketId = ticketId,
                message = clean,
                context = context,
                attachmentUri = uri
            ) { ok, msg ->
                if (ok) {
                    if (clearDraft && draft.trim() == clean) draft = ""
                    if (pendingAttachmentUri == uri) pendingAttachmentUri = null
                } else {
                    Toast.makeText(context, msg, Toast.LENGTH_LONG).show()
                }
            }
        }
    }

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Chat de soporte",
                showBrandLogo = true,
                onBack = { nav.back() },
                onHelp = { nav.navigate(Route.HelpCenter) },
                avatarInitials = state.currentUser.initials,
                onAvatarClick = { nav.selectTab(MainTab.PERFIL) }
            )
        },
        bottomBar = {
            if (canReply) Surface(color = CardSurface, shadowElevation = 8.dp) {
                Column(Modifier.fillMaxWidth().navigationBarsPadding().imePadding().padding(top = 8.dp, bottom = 10.dp)) {
                    if (pendingAttachmentUri != null) {
                        Surface(
                            color = SoftContainer,
                            shape = RoundedCornerShape(14.dp),
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 4.dp)
                        ) {
                            Row(
                                Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.SpaceBetween
                            ) {
                                Row(
                                    modifier = Modifier.weight(1f),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(6.dp)
                                ) {
                                    Icon(Icons.Rounded.AttachFile, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(16.dp))
                                    Text(
                                        pendingAttachmentUri?.lastPathSegment?.substringAfterLast('/')?.takeIf { it.isNotBlank() } ?: "Archivo adjunto listo",
                                        style = MaterialTheme.typography.labelMedium,
                                        color = TextPrimary,
                                        maxLines = 1
                                    )
                                }
                                IconButton(onClick = { pendingAttachmentUri = null }, modifier = Modifier.size(28.dp)) {
                                    Icon(Icons.Rounded.Close, contentDescription = "Quitar adjunto", tint = TextSecondary, modifier = Modifier.size(16.dp))
                                }
                            }
                        }
                    }

                    LazyRow(
                        contentPadding = PaddingValues(horizontal = 14.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        items(supportQuickReplies, key = { it }) { reply ->
                            Surface(
                                onClick = { if (!isBusy) sendTextOrAttachment(reply, clearDraft = false) },
                                color = SoftContainer,
                                shape = CircleShape
                            ) {
                                Row(Modifier.padding(horizontal = 12.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    Icon(
                                        if (reply.startsWith("Si")) Icons.Rounded.ThumbUp else Icons.Rounded.CreditCard,
                                        contentDescription = null,
                                        tint = PrimaryBlue,
                                        modifier = Modifier.size(14.dp)
                                    )
                                    Text(reply, style = MaterialTheme.typography.labelMedium, color = TextPrimary)
                                }
                            }
                        }
                    }
                    Spacer(Modifier.height(8.dp))
                    Row(Modifier.fillMaxWidth().padding(horizontal = 10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                        IconButton(onClick = { filePicker.launch("*/*") }) {
                            Icon(Icons.Rounded.AttachFile, contentDescription = "Adjuntar archivo", tint = TextSecondary)
                        }
                        IconButton(onClick = { filePicker.launch("image/*") }) {
                            Icon(Icons.Rounded.CameraAlt, contentDescription = "Adjuntar imagen", tint = TextSecondary)
                        }
                        TextField(
                            value = draft,
                            onValueChange = { draft = it },
                            placeholder = { Text("Escribe un mensaje...", color = TextMuted) },
                            singleLine = true,
                            shape = CircleShape,
                            colors = TextFieldDefaults.colors(
                                focusedContainerColor = SoftContainer,
                                unfocusedContainerColor = SoftContainer,
                                focusedIndicatorColor = Color.Transparent,
                                unfocusedIndicatorColor = Color.Transparent
                            ),
                            modifier = Modifier.weight(1f)
                        )
                        Surface(
                            onClick = { if (!isBusy) sendTextOrAttachment(draft, clearDraft = true) },
                            shape = CircleShape,
                            color = if (isBusy) OutlineSoftColor else PrimaryBlue,
                            modifier = Modifier.size(44.dp)
                        ) {
                            Box(contentAlignment = Alignment.Center) {
                                Icon(Icons.AutoMirrored.Rounded.Send, contentDescription = "Enviar", tint = Color.White, modifier = Modifier.size(20.dp))
                            }
                        }
                    }
                }
            }
        },
        containerColor = CanvasBackground
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(top = padding.calculateTopPadding(), bottom = padding.calculateBottomPadding())) {
            AppCard(corner = 20, modifier = Modifier.padding(horizontal = 14.dp, vertical = 8.dp)) {
                Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        IconBubble(Icons.Rounded.SupportAgent, size = 44, container = PrimaryContainer, tint = PrimaryBlueDark)
                        Column(Modifier.weight(1f)) {
                            Text("Soporte OneRoute", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                            Text("Categoria: $ticketCategory", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                        }
                        StatusPill(ticketStatus, container = PrimaryBlue, content = Color.White)
                    }
                    Surface(color = SoftContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                        Row(Modifier.padding(10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.SpaceBetween) {
                            Column(Modifier.weight(1f)) {
                                Text("Ticket #$displayCode", style = MaterialTheme.typography.labelSmall, color = PrimaryBlue)
                                Text(ticketSubject, style = MaterialTheme.typography.bodySmall, color = TextPrimary)
                                activeTicket?.descripcion?.takeIf { it.isNotBlank() && it != ticketSubject }?.let { desc ->
                                    Text(desc, style = MaterialTheme.typography.labelSmall, color = TextSecondary)
                                }
                            }
                            StatusPill(
                                activeTicket?.prioridad?.replaceFirstChar { it.uppercase() } ?: "Normal",
                                container = CardSurface,
                                content = PrimaryBlueDark,
                                icon = Icons.Rounded.Schedule
                            )
                        }
                    }
                }
            }

            TextButton(
                onClick = ::refreshConversation,
                enabled = state.isAuthenticated && messagingController != null && !isBusy,
                modifier = Modifier.align(Alignment.End).padding(end = 14.dp)
            ) { Text("Actualizar conversación") }

            LazyColumn(
                state = listState,
                modifier = Modifier.weight(1f).fillMaxWidth(),
                contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                item {
                    Surface(color = SoftContainer, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                        Row(Modifier.padding(10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.Center) {
                            Icon(Icons.Rounded.Lock, contentDescription = null, tint = TextSecondary, modifier = Modifier.size(14.dp))
                            Spacer(Modifier.width(6.dp))
                            Text("Conversacion de soporte registrada de forma segura", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                        }
                    }
                }
                val feedback = when {
                    !state.isAuthenticated -> "Inicia sesión para abrir el chat de soporte."
                    messagingController == null -> "El chat de soporte no está disponible."
                    threadError != null -> threadError
                    thread == null -> "Cargando conversación…"
                    displayMessages.isEmpty() -> "Aún no hay mensajes en este ticket."
                    else -> null
                }
                if (feedback != null) {
                    item {
                        AppCard(container = SoftContainer, corner = 18) {
                            Column(Modifier.fillMaxWidth().padding(18.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                Text(feedback, style = MaterialTheme.typography.bodyMedium, color = TextPrimary)
                            }
                        }
                    }
                }
                if (displayMessages.isNotEmpty()) {
                    items(displayMessages, key = { it.id }) { msg ->
                        SupportBubble(
                            msg = msg,
                            onOpenAttachment = { url ->
                                if (url.startsWith("http://") || url.startsWith("https://")) {
                                    runCatching {
                                        context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)))
                                    }.onFailure {
                                        Toast.makeText(context, "No se pudo abrir el adjunto", Toast.LENGTH_SHORT).show()
                                    }
                                } else {
                                    Toast.makeText(context, "Adjunto guardado: $url", Toast.LENGTH_SHORT).show()
                                }
                            }
                        )
                    }
                }
            }
        }
    }
}

private val OutlineSoftColor = TextMuted

@Composable
private fun SupportBubble(
    msg: TicketDisplayMessage,
    onOpenAttachment: (String) -> Unit
) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = if (msg.fromMe) Arrangement.End else Arrangement.Start,
        verticalAlignment = Alignment.Bottom
    ) {
        if (!msg.fromMe) {
            AvatarBadge("OR", size = 28, container = SoftContainer, content = PrimaryBlueDark)
            Spacer(Modifier.width(8.dp))
        }
        Column(horizontalAlignment = if (msg.fromMe) Alignment.End else Alignment.Start) {
            Surface(
                color = if (msg.fromMe) PrimaryBlue else SoftContainer,
                shape = RoundedCornerShape(
                    topStart = 18.dp,
                    topEnd = 18.dp,
                    bottomStart = if (msg.fromMe) 18.dp else 4.dp,
                    bottomEnd = if (msg.fromMe) 4.dp else 18.dp
                ),
                modifier = Modifier.widthIn(max = 280.dp)
            ) {
                Column(Modifier.padding(horizontal = 14.dp, vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(
                        msg.text,
                        style = MaterialTheme.typography.bodyMedium,
                        color = if (msg.fromMe) Color.White else TextPrimary
                    )
                    msg.attachments.forEachIndexed { idx, link ->
                        val isUrl = link.startsWith("http://") || link.startsWith("https://")
                        Surface(
                            onClick = { onOpenAttachment(link) },
                            color = if (msg.fromMe) PrimaryBlueDark else CardSurface,
                            shape = RoundedCornerShape(10.dp)
                        ) {
                            Row(
                                Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(6.dp)
                            ) {
                                Icon(
                                    if (isUrl) Icons.AutoMirrored.Rounded.OpenInNew else Icons.Rounded.AttachFile,
                                    contentDescription = null,
                                    tint = if (msg.fromMe) Color.White else PrimaryBlue,
                                    modifier = Modifier.size(14.dp)
                                )
                                Text(
                                    "Adjunto #${idx + 1}",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = if (msg.fromMe) Color.White else PrimaryBlueDark
                                )
                            }
                        }
                    }
                }
            }
            Spacer(Modifier.height(3.dp))
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(msg.time, style = MaterialTheme.typography.labelSmall, color = TextMuted)
                if (msg.fromMe) Icon(Icons.Rounded.DoneAll, contentDescription = null, tint = PrimaryBlue, modifier = Modifier.size(14.dp))
            }
        }
    }
}
