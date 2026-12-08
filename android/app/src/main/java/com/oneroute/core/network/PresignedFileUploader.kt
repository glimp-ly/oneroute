package com.oneroute.core.network

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.provider.OpenableColumns
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.MediaType
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.MediaType.Companion.toMediaTypeOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.RequestBody.Companion.asRequestBody
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlin.math.roundToInt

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
    private val IMAGE_COMPRESSIBLE_MIMES = setOf("image/jpeg", "image/png", "image/webp")

    // Dedicated client WITHOUT AuthInterceptor so OneRoute Bearer JWT is never sent to R2/S3.
    private val uploadClient: OkHttpClient = SharedHttpRuntime.baseOkHttpClient.newBuilder()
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
            readStreamWithinLimit(context, uri, mimeType, displayName, maxBytes)
        } catch (e: Exception) {
            Result.failure(
                IllegalStateException(
                    "No se pudo leer el archivo seleccionado: ${e.message ?: "error inesperado"}.",
                    e
                )
            )
        }
    }

    suspend fun readAndPrepareUri(
        context: Context,
        uri: Uri,
        maxBytes: Long = 10L * 1024L * 1024L,
        maxImageDimension: Int = 1600,
        jpegQuality: Int = 82
    ): Result<LocalFilePayload> = withContext(Dispatchers.IO) {
        if (maxBytes <= 0L) {
            return@withContext Result.failure(IllegalArgumentException("Limite de tamano invalido."))
        }
        try {
            val appContext = context.applicationContext ?: context
            val resolver = appContext.contentResolver
            val rawMimeType = resolver.getType(uri)
                ?.trim()
                ?.takeIf { it.isNotEmpty() }
                ?: "image/jpeg"
            val normalizedMime = rawMimeType.substringBefore(';').trim().lowercase()
            val displayName = resolveDisplayName(appContext, uri)

            if (normalizedMime in IMAGE_COMPRESSIBLE_MIMES) {
                val compressed = tryCompressImage(
                    context = appContext,
                    uri = uri,
                    displayName = displayName,
                    maxBytes = maxBytes,
                    maxImageDimension = maxImageDimension,
                    jpegQuality = jpegQuality
                )
                if (compressed != null) {
                    return@withContext compressed
                }
            }

            readStreamWithinLimit(appContext, uri, rawMimeType, displayName, maxBytes)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            Result.failure(
                IllegalStateException(
                    "No se pudo leer el archivo seleccionado: ${e.message ?: "error inesperado"}.",
                    e
                )
            )
        }
    }

    private fun tryCompressImage(
        context: Context,
        uri: Uri,
        displayName: String,
        maxBytes: Long,
        maxImageDimension: Int,
        jpegQuality: Int
    ): Result<LocalFilePayload>? {
        val resolver = context.contentResolver
        val boundsOptions = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        val openedForBounds = resolver.openInputStream(uri)?.use { stream ->
            BitmapFactory.decodeStream(stream, null, boundsOptions)
            true
        } ?: return Result.failure(
            IllegalArgumentException("No se pudo abrir el archivo seleccionado.")
        )

        if (!openedForBounds || boundsOptions.outWidth <= 0 || boundsOptions.outHeight <= 0) {
            return null
        }

        val sampleSize = calculateInSampleSize(
            width = boundsOptions.outWidth,
            height = boundsOptions.outHeight,
            maxDimension = maxImageDimension
        )
        val decodeOptions = BitmapFactory.Options().apply {
            inSampleSize = sampleSize
        }

        var decoded: Bitmap? = null
        var scaled: Bitmap? = null
        return try {
            decoded = resolver.openInputStream(uri)?.use { stream ->
                BitmapFactory.decodeStream(stream, null, decodeOptions)
            } ?: return null

            val maxSide = maxOf(decoded.width, decoded.height)
            scaled = if (maxImageDimension > 0 && maxSide > maxImageDimension) {
                val scale = maxImageDimension.toFloat() / maxSide.toFloat()
                val targetW = (decoded.width * scale).roundToInt().coerceAtLeast(1)
                val targetH = (decoded.height * scale).roundToInt().coerceAtLeast(1)
                Bitmap.createScaledBitmap(decoded, targetW, targetH, true)
            } else {
                decoded
            }

            val out = ByteArrayOutputStream()
            val ok = scaled.compress(
                Bitmap.CompressFormat.JPEG,
                jpegQuality.coerceIn(1, 100),
                out
            )
            val bytes = out.toByteArray()
            if (!ok || bytes.isEmpty()) {
                return null
            }
            if (bytes.size.toLong() > maxBytes) {
                val maxMb = (maxBytes / (1024L * 1024L)).coerceAtLeast(1L)
                return Result.failure(
                    IllegalArgumentException("El archivo supera el limite maximo de $maxMb MB.")
                )
            }

            Result.success(
                LocalFilePayload(
                    bytes = bytes,
                    mimeType = "image/jpeg",
                    sizeBytes = bytes.size.toLong(),
                    displayName = displayName
                )
            )
        } finally {
            if (scaled != null && scaled !== decoded) {
                scaled.recycle()
            }
            decoded?.recycle()
        }
    }

    private fun calculateInSampleSize(width: Int, height: Int, maxDimension: Int): Int {
        if (maxDimension <= 0) return 1
        var inSampleSize = 1
        val maxOrig = maxOf(width, height)
        while (maxOrig / (inSampleSize * 2) >= maxDimension) {
            inSampleSize *= 2
        }
        return inSampleSize
    }

    private fun readStreamWithinLimit(
        context: Context,
        uri: Uri,
        mimeType: String,
        displayName: String,
        maxBytes: Long
    ): Result<LocalFilePayload> {
        val inputStream = context.contentResolver.openInputStream(uri)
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

        return Result.success(
            LocalFilePayload(
                bytes = bytes,
                mimeType = mimeType,
                sizeBytes = bytes.size.toLong(),
                displayName = displayName
            )
        )
    }

    suspend fun upload(
        url: String,
        bytes: ByteArray,
        mimeType: String,
        extraHeaders: Map<String, String> = emptyMap()
    ): Result<Unit> = withContext(Dispatchers.IO) {
        if (bytes.isEmpty()) {
            return@withContext Result.failure(
                IllegalArgumentException("No se puede subir un archivo vacio.")
            )
        }
        val mediaType = resolveUploadMediaType(mimeType, extraHeaders)
        executeUpload(
            url = url,
            body = bytes.toRequestBody(mediaType),
            extraHeaders = extraHeaders
        )
    }

    suspend fun uploadFile(
        url: String,
        file: File,
        mimeType: String,
        extraHeaders: Map<String, String> = emptyMap()
    ): Result<Unit> = withContext(Dispatchers.IO) {
        if (!file.exists() || file.length() <= 0L) {
            return@withContext Result.failure(
                IllegalArgumentException("No se puede subir un archivo vacio.")
            )
        }
        val mediaType = resolveUploadMediaType(mimeType, extraHeaders)
        executeUpload(
            url = url,
            body = file.asRequestBody(mediaType),
            extraHeaders = extraHeaders
        )
    }

    private fun resolveUploadMediaType(
        mimeType: String,
        extraHeaders: Map<String, String>
    ): MediaType {
        val signedContentType = extraHeaders.entries
            .firstOrNull { it.key.trim().equals("Content-Type", ignoreCase = true) }
            ?.value
            ?.trim()
            ?.takeIf { it.isNotEmpty() }
        val effectiveMime = signedContentType ?: mimeType.trim()
        return effectiveMime.toMediaTypeOrNull() ?: "application/octet-stream".toMediaType()
    }

    private fun executeUpload(
        url: String,
        body: RequestBody,
        extraHeaders: Map<String, String>
    ): Result<Unit> {
        if (url.isBlank()) {
            return Result.failure(
                IllegalArgumentException("La URL de subida presignada esta vacia.")
            )
        }
        return try {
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
