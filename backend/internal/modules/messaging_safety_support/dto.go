package messagingsafetysupport

import (
	"time"

	"github.com/google/uuid"
)

// ChatSummaryDTO represents a user's active or historic reservation chat summary.
type ChatSummaryDTO struct {
	ID            uuid.UUID  `json:"id"`
	ReservaID     uuid.UUID  `json:"reserva_id"`
	Activo        bool       `json:"activo"`
	UltimoMensaje *string    `json:"ultimo_mensaje,omitempty"`
	UltimoEnviado *time.Time `json:"ultimo_enviado_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	CerradoAt     *time.Time `json:"cerrado_at,omitempty"`
}

// ChatMessageDTO represents a chat message in a reservation chat.
type ChatMessageDTO struct {
	ID            uuid.UUID  `json:"id"`
	ChatID        uuid.UUID  `json:"chat_id"`
	RemitenteID   uuid.UUID  `json:"remitente_id"`
	ClientEventID *uuid.UUID `json:"client_event_id,omitempty"`
	Tipo          string     `json:"tipo"`
	Contenido     *string    `json:"contenido,omitempty"`
	Archivo       *string    `json:"archivo,omitempty"`
	Lat           *float64   `json:"lat,omitempty"`
	Lng           *float64   `json:"lng,omitempty"`
	EnviadoAt     time.Time  `json:"enviado_at"`
	LeidoAt       *time.Time `json:"leido_at,omitempty"`
}

// SendChatMessageReq carries the payload for sending a chat message.
type SendChatMessageReq struct {
	ClientEventID *uuid.UUID `json:"client_event_id,omitempty"`
	Tipo          string     `json:"tipo"`
	Contenido     *string    `json:"contenido,omitempty"`
	Archivo       *string    `json:"archivo,omitempty"`
	Lat           *float64   `json:"lat,omitempty"`
	Lng           *float64   `json:"lng,omitempty"`
}

// ReportChatMessageReq carries the payload for reporting an inappropriate chat message.
type ReportChatMessageReq struct {
	Motivo string `json:"motivo"`
}

// NotificationDTO represents an in-app notification.
type NotificationDTO struct {
	ID        uuid.UUID      `json:"id"`
	UsuarioID uuid.UUID      `json:"usuario_id"`
	Categoria string         `json:"categoria"`
	Titulo    string         `json:"titulo"`
	Mensaje   string         `json:"mensaje"`
	Datos     map[string]any `json:"datos,omitempty"`
	Prioridad string         `json:"prioridad"`
	LeidaAt   *time.Time     `json:"leida_at,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

// NotificationPrefDTO represents a user's notification preference for a category.
type NotificationPrefDTO struct {
	ID              uuid.UUID `json:"id"`
	Categoria       string    `json:"categoria"`
	PushHabilitado  bool      `json:"push_habilitado"`
	InAppHabilitado bool      `json:"in_app_habilitado"`
}

// UpdatePreferencesReq carries updated category notification preferences.
type UpdatePreferencesReq struct {
	Categoria       string `json:"categoria"`
	PushHabilitado  bool   `json:"push_habilitado"`
	InAppHabilitado bool   `json:"in_app_habilitado"`
}

// CreateSOSReq carries the payload for raising an SOS alert.
type CreateSOSReq struct {
	ViajeID                 uuid.UUID  `json:"viaje_id"`
	ReservaID               *uuid.UUID `json:"reserva_id,omitempty"`
	ClientEventID           *uuid.UUID `json:"client_event_id,omitempty"`
	Lat                     float64    `json:"lat"`
	Lng                     float64    `json:"lng"`
	Descripcion             *string    `json:"descripcion,omitempty"`
	LlamadaEmergenciaRealiz bool       `json:"llamada_emergencia_realizada"`
}

// SOSAlertDTO represents a created or updated SOS alert.
type SOSAlertDTO struct {
	ID                      uuid.UUID  `json:"id"`
	ViajeID                 uuid.UUID  `json:"viaje_id"`
	ReservaID               *uuid.UUID `json:"reserva_id,omitempty"`
	UsuarioID               uuid.UUID  `json:"usuario_id"`
	ClientEventID           *uuid.UUID `json:"client_event_id,omitempty"`
	Estado                  string     `json:"estado"`
	LlamadaEmergenciaRealiz bool       `json:"llamada_emergencia_realizada"`
	GeneradoAt              time.Time  `json:"generado_at"`
}

// CreateIncidentReq carries the payload for reporting an incident.
type CreateIncidentReq struct {
	ViajeID       uuid.UUID  `json:"viaje_id"`
	ReservaID     *uuid.UUID `json:"reserva_id,omitempty"`
	CategoriaID   *uuid.UUID `json:"categoria_id,omitempty"`
	ClientEventID *uuid.UUID `json:"client_event_id,omitempty"`
	Descripcion   string     `json:"descripcion"`
	Lat           *float64   `json:"lat,omitempty"`
	Lng           *float64   `json:"lng,omitempty"`
	Evidencias    []string   `json:"evidencias,omitempty"`
}

// IncidentDTO represents a reported incident.
type IncidentDTO struct {
	ID            uuid.UUID  `json:"id"`
	ViajeID       uuid.UUID  `json:"viaje_id"`
	ReservaID     *uuid.UUID `json:"reserva_id,omitempty"`
	ReportadoPor  uuid.UUID  `json:"reportado_por"`
	CategoriaID   *uuid.UUID `json:"categoria_id,omitempty"`
	ClientEventID *uuid.UUID `json:"client_event_id,omitempty"`
	Descripcion   string     `json:"descripcion"`
	Estado        string     `json:"estado"`
	Prioridad     string     `json:"prioridad"`
	CreatedAt     time.Time  `json:"created_at"`
}

// CreateReportReq carries the payload for submitting a formal user report.
type CreateReportReq struct {
	ViajeID               uuid.UUID   `json:"viaje_id"`
	ReservaID             uuid.UUID   `json:"reserva_id"`
	ReportadoID           uuid.UUID   `json:"reportado_id"`
	CategoriaPrincipalID  uuid.UUID   `json:"categoria_principal_id,omitempty"`
	CategoriaNombre       string      `json:"categoria_nombre,omitempty"`
	CategoriasAdicionales []uuid.UUID `json:"categorias_adicionales,omitempty"`
	Descripcion           string      `json:"descripcion"`
	Evidencias            []string    `json:"evidencias,omitempty"`
}

// ReportDTO represents a formal user report.
type ReportDTO struct {
	ID                   uuid.UUID  `json:"id"`
	ViajeID              uuid.UUID  `json:"viaje_id"`
	ReservaID            uuid.UUID  `json:"reserva_id"`
	ReportanteID         uuid.UUID  `json:"reportante_id"`
	ReportadoID          uuid.UUID  `json:"reportado_id"`
	CategoriaPrincipalID uuid.UUID  `json:"categoria_principal_id"`
	CategoriaNombre      string     `json:"-"`
	ResponsableID        *uuid.UUID `json:"-"`
	Descripcion          string     `json:"descripcion"`
	Estado               string     `json:"estado"`
	NotificadoAt         *time.Time `json:"notificado_at,omitempty"`
	CreatedAt            time.Time  `json:"created_at"`
}

// ReceivedReportDTO represents a formal user report received by the reported user,
// including remaining calendar days to present a defense and attached evidences.
type ReceivedReportDTO struct {
	ReportDTO
	DiasRestantes int      `json:"dias_restantes"`
	Evidencias    []string `json:"evidencias"`
}

// PresignUploadReq carries the payload for requesting a presigned private R2 upload URL.
type PresignUploadReq struct {
	Contexto      string `json:"contexto"`
	MimeType      string `json:"mime_type"`
	ContentLength int64  `json:"content_length"`
}

// PresentDefenseReq carries the payload for presenting a defense (descargo).
type PresentDefenseReq struct {
	Mensaje    string   `json:"mensaje"`
	Evidencias []string `json:"evidencias,omitempty"`
}

// SubmitAppealReq carries the payload for appealing a sanction.
type SubmitAppealReq struct {
	Motivo string `json:"motivo"`
}

// CreateTicketReq carries the payload for opening a support ticket.
type CreateTicketReq struct {
	ViajeID     *uuid.UUID `json:"viaje_id,omitempty"`
	ReservaID   *uuid.UUID `json:"reserva_id,omitempty"`
	PagoID      *uuid.UUID `json:"pago_id,omitempty"`
	Categoria   string     `json:"categoria"`
	Asunto      string     `json:"asunto"`
	Descripcion string     `json:"descripcion"`
	Prioridad   string     `json:"prioridad,omitempty"`
}

// TicketDTO represents a support ticket.
type TicketDTO struct {
	ID          uuid.UUID  `json:"id"`
	Codigo      string     `json:"codigo"`
	UsuarioID   uuid.UUID  `json:"usuario_id"`
	ViajeID     *uuid.UUID `json:"viaje_id,omitempty"`
	ReservaID   *uuid.UUID `json:"reserva_id,omitempty"`
	PagoID      *uuid.UUID `json:"pago_id,omitempty"`
	Categoria   string     `json:"categoria"`
	Asunto      string     `json:"asunto"`
	Descripcion string     `json:"descripcion"`
	Prioridad   string     `json:"prioridad"`
	Estado      string     `json:"estado"`
	AsignadoA   *uuid.UUID `json:"asignado_a,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// AddTicketMessageReq carries the payload for sending a message in a support ticket.
type AddTicketMessageReq struct {
	Mensaje  string   `json:"mensaje"`
	Adjuntos []string `json:"adjuntos,omitempty"`
}

// TicketMessageDTO represents a message within a support ticket.
type TicketMessageDTO struct {
	ID        uuid.UUID `json:"id"`
	TicketID  uuid.UUID `json:"ticket_id"`
	AutorID   uuid.UUID `json:"autor_id"`
	Mensaje   string    `json:"mensaje"`
	Interno   bool      `json:"interno"`
	Adjuntos  []string  `json:"adjuntos"`
	CreatedAt time.Time `json:"created_at"`
}
