package com.oneroute.core.network

import android.content.Context
import android.net.Uri
import android.provider.OpenableColumns
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.MediaType.Companion.toMediaTypeOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.util.concurrent.TimeUnit

data class LocalFilePayload(
    val bytes: ByteArray,
    val mimeType: String,
    val sizeBytes: Long,
    val displayName: String
) {
    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is LocalFilePayload) return false
        return bytes.contentEquals(other.bytes) &&
            mimeType == other.mimeType &&
            sizeBytes == other.sizeBytes &&
            displayName == other.displayName
    }

    override fun hashCode(): Int {
        var result = bytes.contentHashCode()
        result = 31 * result + mimeType.hashCode()
        result = 31 * result + sizeBytes.hashCode()
        result = 31 * result + displayName.hashCode()
        return result
    }
}

object PresignedFileUploader {
    // Dedicated client WITHOUT AuthInterceptor so OneRoute Bearer JWT is never sent to R2/S3.
    private val uploadClient: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(20, TimeUnit.SECONDS)
        .readTimeout(60, TimeUnit.SECONDS)
        .writeTimeout(60, TimeUnit.SECONDS)
        .build()

    fun readUri(
        context: Context,
        uri: Uri,
        maxBytes: Long = 10L * 1024L * 1024L
    ): Result<LocalFilePayload> {
        if (maxBytes <= 0L) {
            return Result.failure(IllegalArgumentException("Limite de tamano invalido."))
        }
        return try {
            val resolver = context.contentResolver
            val mimeType = resolver.getType(uri)
                ?.trim()
                ?.takeIf { it.isNotEmpty() }
                ?: "image/jpeg"
            val displayName = resolveDisplayName(context, uri)

            val inputStream = resolver.openInputStream(uri)
                ?: return Result.failure(
                    IllegalArgumentException("No se pudo abrir el archivo seleccionado.")
                )

            val output = ByteArrayOutputStream()
            val buffer = ByteArray(16 * 1024)
            var totalRead = 0L

            inputStream.use { stream ->
                while (true) {
                    val read = stream.read(buffer)
                    if (read == -1) break
                    totalRead += read
                    if (totalRead > maxBytes) {
                        val maxMb = (maxBytes / (1024L * 1024L)).coerceAtLeast(1L)
                        return Result.failure(
                            IllegalArgumentException("El archivo supera el limite maximo de $maxMb MB.")
                        )
                    }
                    output.write(buffer, 0, read)
                }
            }

            val bytes = output.toByteArray()
            if (bytes.isEmpty()) {
                return Result.failure(
                    IllegalArgumentException("El archivo seleccionado esta vacio.")
                )
            }

            Result.success(
                LocalFilePayload(
                    bytes = bytes,
                    mimeType = mimeType,
                    sizeBytes = bytes.size.toLong(),
                    displayName = displayName
                )
            )
        } catch (e: Exception) {
            Result.failure(
                IllegalStateException(
                    "No se pudo leer el archivo seleccionado: ${e.message ?: "error inesperado"}.",
                    e
                )
            )
        }
    }

    suspend fun upload(
        url: String,
        bytes: ByteArray,
        mimeType: String,
        extraHeaders: Map<String, String> = emptyMap()
    ): Result<Unit> = withContext(Dispatchers.IO) {
        if (url.isBlank()) {
            return@withContext Result.failure(
                IllegalArgumentException("La URL de subida presignada esta vacia.")
            )
        }
        if (bytes.isEmpty()) {
            return@withContext Result.failure(
                IllegalArgumentException("No se puede subir un archivo vacio.")
            )
        }

        try {
            val signedContentType = extraHeaders.entries
                .firstOrNull { it.key.trim().equals("Content-Type", ignoreCase = true) }
                ?.value
                ?.trim()
                ?.takeIf { it.isNotEmpty() }
            val effectiveMime = signedContentType ?: mimeType.trim()
            val mediaType = effectiveMime.toMediaTypeOrNull()
                ?: "application/octet-stream".toMediaType()
            val body = bytes.toRequestBody(mediaType)

            val requestBuilder = Request.Builder()
                .url(url)
                .put(body)

            extraHeaders.forEach { (rawKey, value) ->
                val key = rawKey.trim()
                if (
                    key.isNotEmpty() &&
                    !key.equals("Content-Type", ignoreCase = true) &&
                    !key.equals("Authorization", ignoreCase = true)
                ) {
                    requestBuilder.header(key, value)
                }
            }

            uploadClient.newCall(requestBuilder.build()).execute().use { response ->
                if (response.isSuccessful) {
                    Result.success(Unit)
                } else {
                    Result.failure(
                        IllegalStateException(
                            "No se pudo subir el archivo al almacenamiento (HTTP ${response.code})."
                        )
                    )
                }
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: IOException) {
            Result.failure(
                IllegalStateException(
                    "Error de red al subir el archivo. Verifica tu conexion e intenta nuevamente.",
                    e
                )
            )
        } catch (e: Exception) {
            Result.failure(
                IllegalStateException(
                    "Error inesperado al subir el archivo: ${e.message ?: "fallo desconocido"}.",
                    e
                )
            )
        }
    }

    private fun resolveDisplayName(context: Context, uri: Uri): String {
        val queried = runCatching {
            context.contentResolver.query(
                uri,
                arrayOf(OpenableColumns.DISPLAY_NAME),
                null,
                null,
                null
            )?.use { cursor ->
                val idx = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                if (idx >= 0 && cursor.moveToFirst()) {
                    cursor.getString(idx)?.trim()?.takeIf { it.isNotEmpty() }
                } else {
                    null
                }
            }
        }.getOrNull()

        if (!queried.isNullOrBlank()) return queried

        return uri.lastPathSegment
            ?.substringAfterLast('/')
            ?.trim()
            ?.takeIf { it.isNotEmpty() }
            ?: "archivo"
    }
}
