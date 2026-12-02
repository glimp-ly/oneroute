package com.oneroute.data.remote.auth

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import androidx.credentials.CredentialManager
import androidx.credentials.CustomCredential
import androidx.credentials.GetCredentialRequest
import androidx.credentials.exceptions.GetCredentialCancellationException
import androidx.credentials.exceptions.GetCredentialException
import androidx.credentials.exceptions.NoCredentialException
import com.google.android.libraries.identity.googleid.GetSignInWithGoogleOption
import com.google.android.libraries.identity.googleid.GoogleIdTokenCredential
import com.google.android.libraries.identity.googleid.GoogleIdTokenParsingException
import java.security.MessageDigest
import java.util.UUID

sealed class GoogleSignInResult {
    data class Success(val idToken: String) : GoogleSignInResult()
    data object Cancelled : GoogleSignInResult()
    data class Error(val message: String) : GoogleSignInResult()
}

object GoogleSignInHelper {
    suspend fun requestIdToken(
        context: Context,
        webClientId: String
    ): GoogleSignInResult {
        val trimmedClientId = webClientId.trim()
        if (trimmedClientId.isEmpty()) {
            return GoogleSignInResult.Error(
                "Falta configurar GOOGLE_WEB_CLIENT_ID en android/local.properties."
            )
        }
        val activity = context.findActivity()
            ?: return GoogleSignInResult.Error(
                "No se pudo abrir el selector de cuentas de Google en esta pantalla."
            )

        val hashedNonce = sha256Hex(UUID.randomUUID().toString())
        val option = GetSignInWithGoogleOption.Builder(trimmedClientId)
            .setNonce(hashedNonce)
            .build()
        val request = GetCredentialRequest.Builder()
            .addCredentialOption(option)
            .build()

        return try {
            val credentialManager = CredentialManager.create(activity)
            val result = credentialManager.getCredential(
                context = activity,
                request = request
            )
            val credential = result.credential
            if (credential is CustomCredential &&
                credential.type == GoogleIdTokenCredential.TYPE_GOOGLE_ID_TOKEN_CREDENTIAL
            ) {
                val googleIdTokenCredential = GoogleIdTokenCredential.createFrom(credential.data)
                if (googleIdTokenCredential.idToken.isBlank()) {
                    GoogleSignInResult.Error("Google no devolvio un token de identidad valido.")
                } else {
                    GoogleSignInResult.Success(googleIdTokenCredential.idToken)
                }
            } else {
                GoogleSignInResult.Error("Tipo de credencial de Google no compatible.")
            }
        } catch (_: GetCredentialCancellationException) {
            GoogleSignInResult.Cancelled
        } catch (_: NoCredentialException) {
            GoogleSignInResult.Error(
                "No se encontraron cuentas de Google disponibles en este dispositivo."
            )
        } catch (e: GoogleIdTokenParsingException) {
            GoogleSignInResult.Error(
                e.localizedMessage ?: "No se pudo leer el token devuelto por Google."
            )
        } catch (e: GetCredentialException) {
            GoogleSignInResult.Error(
                e.errorMessage?.toString()?.takeIf { it.isNotBlank() }
                    ?: "No se pudo completar el acceso con Google. Verifica tu conexion y la configuracion en Google Cloud."
            )
        }
    }

    private fun sha256Hex(input: String): String {
        val digest = MessageDigest.getInstance("SHA-256").digest(input.toByteArray())
        return digest.joinToString(separator = "") { "%02x".format(it) }
    }
}

private tailrec fun Context.findActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivity()
    else -> null
}
