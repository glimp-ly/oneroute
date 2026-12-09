package authidentity

import (
	"encoding/json"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
	"github.com/google/uuid"
)

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}
type sessionTokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}
type loginResponse struct {
	sessionTokens
	User      *contracts.UserSummary `json:"user"`
	Roles     []string               `json:"roles"`
	IsNewUser bool                   `json:"is_new_user,omitempty"`
}

type googleAuthRequest struct {
	IDToken         string    `json:"id_token"`
	Dispositivo     *Device   `json:"dispositivo"`
	Consentimientos []consent `json:"consentimientos"`
}

type consent struct {
	Tipo     string `json:"tipo"`
	Version  string `json:"version_documento"`
	Aceptado bool   `json:"aceptado"`
}

type registration struct {
	Nombres         string    `json:"nombres"`
	Apellidos       string    `json:"apellidos"`
	Correo          string    `json:"correo"`
	Telefono        string    `json:"telefono"`
	Password        string    `json:"password"`
	Consentimientos []consent `json:"consentimientos"`
}

type otpRequest struct {
	Proposito string `json:"proposito"`
	Destino   string `json:"destino"`
}

type verifyRequest struct {
	otpRequest
	Codigo   string `json:"codigo"`
	Password string `json:"password"`
}

type vehicle struct {
	Placa     string `json:"placa"`
	Marca     string `json:"marca"`
	Modelo    string `json:"modelo"`
	Anio      *int   `json:"anio"`
	Color     string `json:"color"`
	Capacidad int    `json:"capacidad_pasajeros"`
}

type driverRequest struct {
	Vehiculo   vehicle    `json:"vehiculo"`
	Documentos []document `json:"documentos"`
}

type driverDecision struct {
	Estado        string `json:"estado"`
	Observaciones string `json:"observaciones"`
}

type document struct {
	Tipo string `json:"tipo_documento"`
	upload
}

type identityRequest struct {
	Numero     string     `json:"numero_documento"`
	Tipo       string     `json:"tipo_documento"`
	Documentos []document `json:"documentos"`
}

type applicationResult struct {
	ID         uuid.UUID                        `json:"id"`
	Estado     string                           `json:"estado"`
	Documentos []*storage.PresignedUploadResult `json:"documentos"`
}

type decision struct {
	Estado string `json:"estado"`
	Motivo string `json:"motivo_rechazo"`
}

type docStatus struct {
	ID     uuid.UUID `json:"id"`
	Tipo   string    `json:"tipo"`
	Estado string    `json:"estado"`
	URL    string    `json:"url"`
}

type upload struct {
	Mime string `json:"mime_type"`
	Size int64  `json:"content_length"`
}

type profilePatch struct {
	Nombres      *string `json:"nombres"`
	Apellidos    *string `json:"apellidos"`
	Telefono     *string `json:"telefono"`
	Foto         *upload `json:"foto_perfil"`
	Departamento *string `json:"departamento"`
}

type contactFields struct {
	Nombre     *string `json:"nombre"`
	Telefono   *string `json:"telefono"`
	Parentesco *string `json:"parentesco"`
	Principal  *bool   `json:"es_principal"`
}

type contactPatch struct {
	contactFields
	ID uuid.UUID `json:"id"`
}

type contactID struct {
	ID uuid.UUID `json:"id"`
}

type Device struct {
	Identificador string  `json:"identificador"`
	Plataforma    string  `json:"plataforma"`
	Modelo        string  `json:"modelo"`
	SOVersion     string  `json:"so_version"`
	AppVersion    string  `json:"app_version"`
	TokenPush     *string `json:"token_push"`
}

type driverStatusResult struct {
	ID            uuid.UUID       `json:"id"`
	Estado        string          `json:"estado"`
	Observaciones *string         `json:"observaciones,omitempty"`
	Vehiculos     json.RawMessage `json:"vehiculos"`
	Documentos    []docStatus     `json:"documentos"`
}

type dniStatusResult struct {
	ID         uuid.UUID   `json:"id"`
	Estado     string      `json:"estado"`
	Motivo     *string     `json:"motivo_rechazo"`
	Documentos []docStatus `json:"documentos"`
}
