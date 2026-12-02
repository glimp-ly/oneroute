package com.oneroute.core.network

import com.google.gson.Gson
import com.google.gson.JsonElement
import com.google.gson.JsonSyntaxException
import com.google.gson.annotations.SerializedName
import retrofit2.HttpException
import retrofit2.Response
import java.io.IOException

/**
 * Standard JSON response wrapper returned by the Go backend (shared/httpx/envelope.go).
 */
data class ApiResponse<T>(
    @SerializedName("success") val success: Boolean = false,
    @SerializedName("data") val data: T? = null,
    @SerializedName("meta") val meta: ApiMeta? = null,
    @SerializedName("error") val error: ApiErrorBody? = null
)

data class ApiMeta(
    @SerializedName("page") val page: Int = 1,
    @SerializedName("limit") val limit: Int = 20,
    @SerializedName("total") val total: Long = 0L
)

data class ApiErrorBody(
    @SerializedName("code") val code: String = "",
    @SerializedName("message") val message: String = "",
    @SerializedName("details") val details: JsonElement? = null
)

data class ApiError(
    val httpStatus: Int?,
    val code: String,
    val message: String,
    val isNetworkError: Boolean = false
)

sealed interface ApiResult<out T> {
    data class Success<T>(val data: T, val meta: ApiMeta? = null) : ApiResult<T>
    data class Failure(val error: ApiError) : ApiResult<Nothing>
}

object ApiErrorMapper {
    fun parseErrorBody(rawJson: String?, gson: Gson): ApiErrorBody? {
        if (rawJson.isNullOrBlank()) return null
        return try {
            val wrapper = gson.fromJson(rawJson, ApiResponse::class.java)
            wrapper?.error
        } catch (_: JsonSyntaxException) {
            null
        }
    }

    fun userMessage(code: String?, serverMessage: String?, httpStatus: Int?): String {
        val cleanServer = serverMessage?.trim().orEmpty()
        return when (code) {
            "UNAUTHORIZED" -> cleanServer.ifEmpty { "Credenciales o sesion invalidas." }
            "TOKEN_EXPIRED" -> "Tu sesion expiro. Vuelve a iniciar sesion."
            "IDENTITY_NOT_VERIFIED" -> "Debes verificar tu identidad (DNI) antes de continuar."
            "DRIVER_NOT_APPROVED" -> "Tu perfil de conductor o vehiculo aun no esta aprobado."
            "USER_RESTRICTED" -> "Tu cuenta tiene una restriccion o sancion activa."
            "ACTIVE_TRIP_LIMIT" -> "Ya tienes un viaje publicado o en curso."
            "COMMISSION_BALANCE_LOW" -> "Saldo insuficiente en tu billetera de comisiones."
            "INSUFFICIENT_CAPACITY" -> "No hay asientos disponibles en el tramo solicitado."
            "HOLD_EXPIRED" -> "El tiempo de retencion de 60 segundos ha expirado."
            "MAX_ATTEMPTS_REACHED" -> "Alcanzaste el limite maximo de 3 intentos para este viaje."
            "MODIFICATION_LIMIT_REACHED" -> "Ya utilizaste el unico cambio permitido para esta reserva."
            "CALENDAR_DEADLINE_EXPIRED" -> "El plazo de 7 dias calendario ha vencido."
            "RATE_LIMITED" -> "Demasiadas solicitudes. Intente nuevamente mas tarde."
            "SERVICE_UNAVAILABLE" -> "Servicio temporalmente no disponible. Intenta en unos momentos."
            "NETWORK_ERROR" -> "No se pudo conectar con el servidor. Verifica tu conexion."
            "INTERNAL_ERROR" -> "Error interno del servidor. Intenta nuevamente."
            else -> when {
                cleanServer.isNotEmpty() -> cleanServer
                httpStatus == 401 -> "No autorizado. Inicia sesion nuevamente."
                httpStatus == 403 -> "No tienes permisos para realizar esta accion."
                httpStatus == 404 -> "Recurso no encontrado."
                httpStatus != null && httpStatus >= 500 -> "Error interno del servidor. Intenta nuevamente."
                else -> "Ocurrio un error inesperado al comunicarse con el servidor."
            }
        }
    }

    fun fromResponseError(statusCode: Int, rawErrorBody: String?, gson: Gson): ApiError {
        val parsed = parseErrorBody(rawErrorBody, gson)
        val code = parsed?.code?.takeIf { it.isNotBlank() } ?: when (statusCode) {
            401 -> "UNAUTHORIZED"
            403 -> "FORBIDDEN"
            404 -> "NOT_FOUND"
            409 -> "CONFLICT"
            422 -> "VALIDATION_ERROR"
            429 -> "RATE_LIMITED"
            in 500..599 -> "INTERNAL_ERROR"
            else -> "HTTP_ERROR"
        }
        return ApiError(
            httpStatus = statusCode,
            code = code,
            message = userMessage(code, parsed?.message, statusCode)
        )
    }

    fun networkError(): ApiError = ApiError(
        httpStatus = null,
        code = "NETWORK_ERROR",
        message = userMessage("NETWORK_ERROR", null, null),
        isNetworkError = true
    )
}

suspend fun <T> safeApiCall(
    gson: Gson,
    block: suspend () -> Response<ApiResponse<T>>
): ApiResult<T> {
    return try {
        val response = block()
        if (response.isSuccessful) {
            val body = response.body()
            if (body != null && body.success && body.data != null) {
                ApiResult.Success(body.data, body.meta)
            } else {
                val errBody = body?.error
                val code = errBody?.code?.takeIf { it.isNotBlank() } ?: "EMPTY_RESPONSE"
                ApiResult.Failure(
                    ApiError(
                        httpStatus = response.code(),
                        code = code,
                        message = ApiErrorMapper.userMessage(code, errBody?.message, response.code())
                    )
                )
            }
        } else {
            val rawError = response.errorBody()?.string()
            ApiResult.Failure(ApiErrorMapper.fromResponseError(response.code(), rawError, gson))
        }
    } catch (e: HttpException) {
        val rawError = e.response()?.errorBody()?.string()
        ApiResult.Failure(ApiErrorMapper.fromResponseError(e.code(), rawError, gson))
    } catch (_: IOException) {
        ApiResult.Failure(ApiErrorMapper.networkError())
    }
}

suspend fun safeEmptyApiCall(
    gson: Gson,
    block: suspend () -> Response<ApiResponse<JsonElement>>
): ApiResult<Unit> {
    return try {
        val response = block()
        if (response.isSuccessful) {
            val body = response.body()
            if (body == null || body.success) {
                ApiResult.Success(Unit, body?.meta)
            } else {
                val errBody = body.error
                val code = errBody?.code?.takeIf { it.isNotBlank() } ?: "API_ERROR"
                ApiResult.Failure(
                    ApiError(
                        httpStatus = response.code(),
                        code = code,
                        message = ApiErrorMapper.userMessage(code, errBody?.message, response.code())
                    )
                )
            }
        } else {
            val rawError = response.errorBody()?.string()
            ApiResult.Failure(ApiErrorMapper.fromResponseError(response.code(), rawError, gson))
        }
    } catch (e: HttpException) {
        val rawError = e.response()?.errorBody()?.string()
        ApiResult.Failure(ApiErrorMapper.fromResponseError(e.code(), rawError, gson))
    } catch (_: IOException) {
        ApiResult.Failure(ApiErrorMapper.networkError())
    }
}
