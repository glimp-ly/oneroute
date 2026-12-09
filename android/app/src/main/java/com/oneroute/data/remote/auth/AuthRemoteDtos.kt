package com.oneroute.data.remote.auth

import com.google.gson.JsonElement
import com.google.gson.annotations.SerializedName

data class DeviceDto(
    @SerializedName("identificador") val identificador: String,
    @SerializedName("plataforma") val plataforma: String = "android",
    @SerializedName("modelo") val modelo: String = "",
    @SerializedName("so_version") val soVersion: String = "",
    @SerializedName("app_version") val appVersion: String = "",
    @SerializedName("token_push") val tokenPush: String? = null
)

data class LoginRequestDto(
    @SerializedName("correo") val correo: String,
    @SerializedName("password") val password: String,
    @SerializedName("dispositivo") val dispositivo: DeviceDto? = null
)

data class UserSummaryDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("nombres") val nombres: String = "",
    @SerializedName("apellidos") val apellidos: String = "",
    @SerializedName("correo") val correo: String = "",
    @SerializedName("telefono") val telefono: String = "",
    @SerializedName("identidad_verificada") val identidadVerificada: Boolean = false,
    @SerializedName("driver_approved") val driverApproved: Boolean = false,
    @SerializedName("calificacion_pasajero") val calificacionPasajero: Double = 5.0,
    @SerializedName("calificacion_conductor") val calificacionConductor: Double = 5.0,
    @SerializedName("total_viajes_pasajero") val totalViajesPasajero: Int = 0,
    @SerializedName("total_viajes_conductor") val totalViajesConductor: Int = 0,
    @SerializedName("roles") val roles: List<String> = emptyList()
)

data class LoginResponseDto(
    @SerializedName("access_token") val accessToken: String = "",
    @SerializedName("refresh_token") val refreshToken: String = "",
    @SerializedName("user") val user: UserSummaryDto? = null,
    @SerializedName("roles") val roles: List<String> = emptyList(),
    @SerializedName("is_new_user") val isNewUser: Boolean = false
)

data class ConsentDto(
    @SerializedName("tipo") val tipo: String,
    @SerializedName("version_documento") val versionDocumento: String,
    @SerializedName("aceptado") val aceptado: Boolean
)

data class GoogleChallengeDto(val nonce: String)

data class GoogleLinkRequestDto(@SerializedName("id_token") val idToken: String)

data class GoogleAuthRequestDto(
    @SerializedName("id_token") val idToken: String,
    @SerializedName("dispositivo") val dispositivo: DeviceDto? = null,
    @SerializedName("consentimientos") val consentimientos: List<ConsentDto> = emptyList()
)

data class RegisterRequestDto(
    @SerializedName("nombres") val nombres: String,
    @SerializedName("apellidos") val apellidos: String,
    @SerializedName("correo") val correo: String,
    @SerializedName("telefono") val telefono: String,
    @SerializedName("password") val password: String,
    @SerializedName("consentimientos") val consentimientos: List<ConsentDto>
)

data class IdResponseDto(
    @SerializedName("id") val id: String = ""
)

data class RefreshRequestDto(
    @SerializedName("refresh_token") val refreshToken: String
)

data class SessionTokensDto(
    @SerializedName("access_token") val accessToken: String = "",
    @SerializedName("refresh_token") val refreshToken: String = ""
)

data class OtpSendRequestDto(
    @SerializedName("proposito") val proposito: String,
    @SerializedName("destino") val destino: String
)

data class OtpVerifyRequestDto(
    @SerializedName("proposito") val proposito: String,
    @SerializedName("destino") val destino: String,
    @SerializedName("codigo") val codigo: String,
    @SerializedName("password") val password: String = ""
)

data class MeProfileDto(
    @SerializedName("departamento") val departamento: String? = null,
    @SerializedName("perfil_inicial_pendiente") val perfilInicialPendiente: Boolean = false,
    @SerializedName("id") val id: String = "",
    @SerializedName("nombres") val nombres: String = "",
    @SerializedName("apellidos") val apellidos: String = "",
    @SerializedName("correo") val correo: String = "",
    @SerializedName("telefono") val telefono: String? = null,
    @SerializedName("fecha_nacimiento") val fechaNacimiento: String? = null,
    @SerializedName("foto_perfil") val fotoPerfil: String? = null,
    @SerializedName("correo_verificado") val correoVerificado: Boolean = false,
    @SerializedName("telefono_verificado") val telefonoVerificado: Boolean = false,
    @SerializedName("identidad_verificada") val identidadVerificada: Boolean = false,
    @SerializedName("roles") val roles: List<String> = emptyList(),
    @SerializedName("driver_approved") val driverApproved: Boolean = false,
    @SerializedName("calificacion_pasajero") val calificacionPasajero: Double? = null,
    @SerializedName("calificacion_conductor") val calificacionConductor: Double? = null,
    @SerializedName("total_viajes_pasajero") val totalViajesPasajero: Int? = null,
    @SerializedName("total_viajes_conductor") val totalViajesConductor: Int? = null
)

data class UploadMetadataDto(
    @SerializedName("mime_type") val mimeType: String,
    @SerializedName("content_length") val contentLength: Long
)

data class ProfilePatchRequestDto(
    @SerializedName("departamento") val departamento: String? = null,
    @SerializedName("nombres") val nombres: String? = null,
    @SerializedName("apellidos") val apellidos: String? = null,
    @SerializedName("telefono") val telefono: String? = null,
    @SerializedName("foto_perfil") val fotoPerfil: UploadMetadataDto? = null
)

data class PresignedUploadResultDto(
    @SerializedName("url") val url: String = "",
    @SerializedName("method") val method: String = "PUT",
    @SerializedName("bucket") val bucket: String = "",
    @SerializedName("object_key") val objectKey: String = "",
    @SerializedName("public_url") val publicUrl: String? = null,
    @SerializedName("expires_at") val expiresAt: String = "",
    @SerializedName("headers") val headers: Map<String, String> = emptyMap()
)

data class EmergencyContactRemoteDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("nombre") val nombre: String = "",
    @SerializedName("parentesco") val parentesco: String? = null,
    @SerializedName("telefono") val telefono: String = "",
    @SerializedName("es_principal") val esPrincipal: Boolean = false
)

data class CreateEmergencyContactRequestDto(
    @SerializedName("nombre") val nombre: String,
    @SerializedName("telefono") val telefono: String,
    @SerializedName("parentesco") val parentesco: String? = null,
    @SerializedName("es_principal") val esPrincipal: Boolean? = null
)

data class UpdateEmergencyContactRequestDto(
    @SerializedName("id") val id: String,
    @SerializedName("nombre") val nombre: String? = null,
    @SerializedName("telefono") val telefono: String? = null,
    @SerializedName("parentesco") val parentesco: String? = null,
    @SerializedName("es_principal") val esPrincipal: Boolean? = null
)

data class DeleteEmergencyContactRequestDto(
    @SerializedName("id") val id: String
)

data class IdentityDocumentRequestDto(
    @SerializedName("tipo_documento") val tipoDocumento: String,
    @SerializedName("mime_type") val mimeType: String,
    @SerializedName("content_length") val contentLength: Long
)

data class IdentityVerificationRequestDto(
    @SerializedName("numero_documento") val numeroDocumento: String,
    @SerializedName("tipo_documento") val tipoDocumento: String,
    @SerializedName("documentos") val documentos: List<IdentityDocumentRequestDto>
)

data class ApplicationResultDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("documentos") val documentos: List<PresignedUploadResultDto> = emptyList()
)

data class DocStatusDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("tipo") val tipo: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("url") val url: String = ""
)

data class DniStatusResponseDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("motivo_rechazo") val motivoRechazo: String? = null,
    @SerializedName("documentos") val documentos: List<DocStatusDto> = emptyList()
)

data class DriverVehicleRequestDto(
    @SerializedName("placa") val placa: String,
    @SerializedName("marca") val marca: String,
    @SerializedName("modelo") val modelo: String,
    @SerializedName("anio") val anio: Int? = null,
    @SerializedName("color") val color: String,
    @SerializedName("capacidad_pasajeros") val capacidadPasajeros: Int
)

data class DriverApplyRequestDto(
    @SerializedName("vehiculo") val vehiculo: DriverVehicleRequestDto,
    @SerializedName("documentos") val documentos: List<IdentityDocumentRequestDto>
)

data class DriverStatusResponseDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("estado") val estado: String = "",
    @SerializedName("observaciones") val observaciones: String? = null,
    @SerializedName("vehiculos") val vehiculos: JsonElement? = null,
    @SerializedName("documentos") val documentos: List<DocStatusDto> = emptyList()
)

data class RemoteVehicleDto(
    @SerializedName("id") val id: String = "",
    @SerializedName("placa") val placa: String = "",
    @SerializedName("marca") val marca: String = "",
    @SerializedName("modelo") val modelo: String = "",
    @SerializedName("anio") val anio: Int? = null,
    @SerializedName("color") val color: String? = null,
    @SerializedName("capacidad_pasajeros") val capacidadPasajeros: Int = 4,
    @SerializedName("estado") val estado: String = ""
)

fun DriverStatusResponseDto.parsedVehicles(): List<RemoteVehicleDto> {
    val element = vehiculos ?: return emptyList()
    if (!element.isJsonArray) return emptyList()
    return element.asJsonArray.mapNotNull { item ->
        if (!item.isJsonObject) return@mapNotNull null
        val obj = item.asJsonObject
        RemoteVehicleDto(
            id = obj.get("id")?.takeIf { !it.isJsonNull }?.asString.orEmpty(),
            placa = obj.get("placa")?.takeIf { !it.isJsonNull }?.asString.orEmpty(),
            marca = obj.get("marca")?.takeIf { !it.isJsonNull }?.asString.orEmpty(),
            modelo = obj.get("modelo")?.takeIf { !it.isJsonNull }?.asString.orEmpty(),
            anio = runCatching { obj.get("anio")?.takeIf { !it.isJsonNull }?.asInt }.getOrNull(),
            color = obj.get("color")?.takeIf { !it.isJsonNull }?.asString,
            capacidadPasajeros = runCatching {
                obj.get("capacidad_pasajeros")?.takeIf { !it.isJsonNull }?.asInt
            }.getOrNull() ?: 4,
            estado = obj.get("estado")?.takeIf { !it.isJsonNull }?.asString.orEmpty()
        )
    }
}
