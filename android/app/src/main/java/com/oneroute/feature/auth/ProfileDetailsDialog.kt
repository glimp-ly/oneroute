package com.oneroute.feature.auth

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppTextField
import com.oneroute.core.theme.DangerRed
import com.oneroute.data.remote.auth.AuthSessionController
import com.oneroute.data.remote.auth.peruvianDepartments

@Composable
fun ProfileDetailsDialog(controller: AuthSessionController, onLogout: () -> Unit) {
    val details = controller.profileDetails
    val required = controller.profileSetupRequired
    val saving = controller.profileSaveBusy
    // Keep typed values while a profile refresh updates the defaults.
    var nameInput by rememberSaveable { mutableStateOf<String?>(null) }
    var surnameInput by rememberSaveable { mutableStateOf<String?>(null) }
    var departmentInput by rememberSaveable { mutableStateOf<String?>(null) }
    var departmentMenuOpen by rememberSaveable { mutableStateOf(false) }
    var error by rememberSaveable { mutableStateOf<String?>(null) }
    val name = nameInput ?: details.name
    val surname = surnameInput ?: details.surname
    val department = departmentInput ?: details.department

    AlertDialog(
        onDismissRequest = { if (!required && !saving) controller.closeProfileEditor() },
        title = { Text(if (required) "Completa tu perfil" else "Actualiza tus datos") },
        text = {
            Column(
                modifier = Modifier.verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(12.dp)
            ) {
                AppTextField(value = name, onValueChange = { nameInput = it }, label = "Nombre")
                AppTextField(value = surname, onValueChange = { surnameInput = it }, label = "Apellido (opcional)")
                Box {
                    OutlinedButton(
                        onClick = { departmentMenuOpen = true },
                        enabled = !saving,
                        modifier = Modifier.fillMaxWidth()
                    ) {
                        Text(department?.let { peruvianDepartments[it] } ?: "Selecciona tu departamento")
                    }
                    DropdownMenu(expanded = departmentMenuOpen, onDismissRequest = { departmentMenuOpen = false }) {
                        peruvianDepartments.forEach { (code, label) ->
                            DropdownMenuItem(text = { Text(label) }, onClick = {
                                departmentInput = code
                                departmentMenuOpen = false
                            })
                        }
                    }
                }
                error?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = DangerRed) }
            }
        },
        confirmButton = {
            TextButton(
                enabled = !saving && name.isNotBlank() && name.trim().length <= 120 &&
                    surname.trim().length <= 120 && department != null,
                onClick = {
                    error = null
                    department?.let { controller.updateProfileDetails(name, surname, it) { message -> error = message } }
                }
            ) { Text(if (saving) "Guardando…" else "Guardar") }
        },
        dismissButton = {
            TextButton(
                enabled = !saving,
                onClick = { if (required) onLogout() else controller.closeProfileEditor() }
            ) { Text(if (required) "Cerrar sesión" else "Cancelar") }
        }
    )
}
