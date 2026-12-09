package authidentity

import (
	"context"
	"net/http"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

type Handler struct{ service *Service }

func NewHandler(s *Service) *Handler { return &Handler{service: s} }

func respond(w http.ResponseWriter, data any, err error) {
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, data, nil)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := httpx.DecodeJSON(r, v, httpx.WithDisallowUnknownFields(true)); err != nil {
		httpx.WriteError(w, err)
		return false
	}
	return true
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if !decode(w, r, &req) {
		return
	}
	if req.RefreshToken == "" {
		httpx.WriteError(w, httpx.Unauthorized("Se requiere refresh_token."))
		return
	}
	data, err := h.service.refresh(r.Context(), req.RefreshToken)
	respond(w, data, err)
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	c, _ := auth.ClaimsFromContext(r.Context())
	respond(w, nil, h.service.repo.logout(r.Context(), c.UserID, c.SessionID))
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.UserIDFromContext(r.Context())
	data, err := h.service.repo.profile(r.Context(), id)
	respond(w, data, err)
}

func (h *Handler) contacts(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.UserIDFromContext(r.Context())
	data, err := h.service.repo.GetEmergencyContacts(r.Context(), id)
	respond(w, data, err)
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Correo      string  `json:"correo"`
		Password    string  `json:"password"`
		Dispositivo *Device `json:"dispositivo"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Correo == "" || req.Password == "" {
		httpx.WriteError(w, httpx.BadRequest("Correo y password son obligatorios."))
		return
	}
	data, err := h.service.login(r.Context(), req.Correo, req.Password, req.Dispositivo)
	respond(w, data, err)
}

func (h *Handler) googleAuth(w http.ResponseWriter, r *http.Request) {
	var req googleAuthRequest
	if !decode(w, r, &req) {
		return
	}
	data, err := h.service.googleAuth(r.Context(), req)
	respond(w, data, err)
}

func (h *Handler) device(w http.ResponseWriter, r *http.Request) {
	var d Device
	if !decode(w, r, &d) {
		return
	}
	if err := d.validate(); err != nil {
		httpx.WriteError(w, err)
		return
	}
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthorized("Inicia sesión para registrar el dispositivo."))
		return
	}
	err := h.service.repo.registerSessionDevice(r.Context(), claims.UserID, claims.SessionID, d)
	respond(w, nil, err)
}

func jsonAction[T any](action func(context.Context, T) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req T
		if !decode(w, r, &req) {
			return
		}
		data, err := action(r.Context(), req)
		respond(w, data, err)
	}
}

func readAction(action func(context.Context) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { data, err := action(r.Context()); respond(w, data, err) }
}
