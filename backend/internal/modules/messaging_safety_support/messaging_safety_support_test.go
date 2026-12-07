package messagingsafetysupport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/realtime"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
)

type mockIdentityPort struct {
	contacts []contracts.EmergencyContactDTO
}

func (m *mockIdentityPort) GetUserSummary(ctx context.Context, userID uuid.UUID) (*contracts.UserSummary, error) {
	return &contracts.UserSummary{
		ID:        userID,
		Nombres:   "Test",
		Apellidos: "User",
	}, nil
}

func (m *mockIdentityPort) GetEmergencyContacts(ctx context.Context, userID uuid.UUID) ([]contracts.EmergencyContactDTO, error) {
	if len(m.contacts) > 0 {
		return m.contacts, nil
	}
	return []contracts.EmergencyContactDTO{
		{
			ID:          uuid.New(),
			Nombre:      "Contacto Emergencia",
			Telefono:    "+51987654321",
			EsPrincipal: true,
		},
	}, nil
}

func (m *mockIdentityPort) RecalculateRatingStats(ctx context.Context, tx pgx.Tx, userID uuid.UUID, rol string) error {
	return nil
}

type fakePresignedStorage struct {
	*storage.MockStorage
	mu           sync.Mutex
	uploadReqs   []storage.PresignedUploadRequest
	downloadKeys []string
	downloadTTLs []time.Duration
}

func newFakePresignedStorage() *fakePresignedStorage {
	return &fakePresignedStorage{
		MockStorage: storage.NewMockStorage(),
	}
}

func (f *fakePresignedStorage) GeneratePresignedUploadURL(ctx context.Context, req storage.PresignedUploadRequest) (*storage.PresignedUploadResult, error) {
	f.mu.Lock()
	f.uploadReqs = append(f.uploadReqs, req)
	f.mu.Unlock()

	if req.Target != storage.BucketTargetPrivate && req.Target != storage.BucketTargetPublic {
		return nil, storage.ErrInvalidTarget
	}
	mime := strings.ToLower(strings.TrimSpace(req.ContentType))
	ext := ""
	switch mime {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	case "application/pdf":
		ext = ".pdf"
	default:
		return nil, fmt.Errorf("%w: %s", storage.ErrUnsupportedContentType, req.ContentType)
	}
	if req.ContentLength <= 0 {
		return nil, storage.ErrInvalidContentLength
	}
	if req.ContentLength > storage.MaxPrivateUploadBytes {
		return nil, storage.ErrFileTooLarge
	}
	if req.TTL < storage.MinUploadTTL || req.TTL > storage.MaxUploadTTL {
		return nil, storage.ErrInvalidTTL
	}

	key := strings.TrimSuffix(req.Prefix, "/") + "/" + uuid.NewString() + ext
	return &storage.PresignedUploadResult{
		URL:       "https://r2.example.invalid/private-docs/" + key + "?signed=1",
		Method:    http.MethodPut,
		Bucket:    "private-docs",
		ObjectKey: key,
		ExpiresAt: time.Now().UTC().Add(req.TTL),
		Headers: map[string]string{
			"Content-Type": mime,
		},
	}, nil
}

func (f *fakePresignedStorage) GeneratePresignedDownloadURL(ctx context.Context, key, downloadFilename string, ttl time.Duration) (string, error) {
	f.mu.Lock()
	f.downloadKeys = append(f.downloadKeys, key)
	f.downloadTTLs = append(f.downloadTTLs, ttl)
	f.mu.Unlock()
	return fmt.Sprintf("https://r2.example.invalid/signed/%s?filename=%s&ttl=%d", key, downloadFilename, int(ttl.Seconds())), nil
}

func (f *fakePresignedStorage) BuildPublicURL(key string) (string, error) {
	return "https://r2.example.invalid/public-media/" + key, nil
}

type spyPushProvider struct {
	mu    sync.Mutex
	calls []string
}

func (p *spyPushProvider) SendPush(ctx context.Context, userID uuid.UUID, title, body, category string, data map[string]any) error {
	p.mu.Lock()
	p.calls = append(p.calls, category+":"+title)
	p.mu.Unlock()
	return nil
}

func (p *spyPushProvider) Count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.calls)
}

type fakeMessagingStore struct {
	mu sync.Mutex

	prefState notificationPrefState
	prefErr   error

	createdNotifs     []NotificationDTO
	markReadCalled    int
	markReadLastID    *uuid.UUID
	insertedChatCalls []struct {
		reservaID uuid.UUID
		senderID  uuid.UUID
		req       SendChatMessageReq
	}
	insertChatErr   error
	receivedReports []ReceivedReportDTO
	ticketMessages  []TicketMessageDTO
}

func (f *fakeMessagingStore) CreateNotification(ctx context.Context, tx pgx.Tx, userID uuid.UUID, category, title, message, priority string, data map[string]any) (*NotificationDTO, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := NotificationDTO{
		ID:        uuid.New(),
		UsuarioID: userID,
		Categoria: category,
		Titulo:    title,
		Mensaje:   message,
		Datos:     data,
		Prioridad: priority,
		CreatedAt: time.Now().UTC(),
	}
	f.createdNotifs = append(f.createdNotifs, n)
	return &n, nil
}

func (f *fakeMessagingStore) GetNotificationEffectivePreference(ctx context.Context, userID uuid.UUID, category string) (notificationPrefState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.prefState, f.prefErr
}

func (f *fakeMessagingStore) GetUserNotifications(ctx context.Context, userID uuid.UUID, limit, offset int) ([]NotificationDTO, error) {
	return nil, nil
}

func (f *fakeMessagingStore) MarkNotificationsRead(ctx context.Context, userID uuid.UUID, notificationID *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.markReadCalled++
	f.markReadLastID = notificationID
	return nil
}

func (f *fakeMessagingStore) GetNotificationPreferences(ctx context.Context, userID uuid.UUID) ([]NotificationPrefDTO, error) {
	return nil, nil
}

func (f *fakeMessagingStore) UpsertNotificationPreference(ctx context.Context, userID uuid.UUID, category string, pushEnabled, inAppEnabled bool) (*NotificationPrefDTO, error) {
	return &NotificationPrefDTO{ID: uuid.New(), Categoria: category, PushHabilitado: pushEnabled, InAppHabilitado: inAppEnabled}, nil
}

func (f *fakeMessagingStore) CreateReservationChat(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) error {
	return nil
}

func (f *fakeMessagingStore) CloseReservationChat(ctx context.Context, tx pgx.Tx, reservaID uuid.UUID) error {
	return nil
}

func (f *fakeMessagingStore) GetUserChats(ctx context.Context, userID uuid.UUID) ([]ChatSummaryDTO, error) {
	return nil, nil
}

func (f *fakeMessagingStore) GetChatMessages(ctx context.Context, reservaID, userID uuid.UUID, limit, offset int) ([]ChatMessageDTO, error) {
	return nil, nil
}

func (f *fakeMessagingStore) InsertChatMessage(ctx context.Context, reservaID, senderID uuid.UUID, req SendChatMessageReq) (*ChatMessageDTO, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.insertChatErr != nil {
		return nil, f.insertChatErr
	}
	f.insertedChatCalls = append(f.insertedChatCalls, struct {
		reservaID uuid.UUID
		senderID  uuid.UUID
		req       SendChatMessageReq
	}{reservaID: reservaID, senderID: senderID, req: req})
	return &ChatMessageDTO{
		ID:            uuid.New(),
		ChatID:        uuid.New(),
		RemitenteID:   senderID,
		ClientEventID: req.ClientEventID,
		Tipo:          req.Tipo,
		Contenido:     req.Contenido,
		Archivo:       req.Archivo,
		Lat:           req.Lat,
		Lng:           req.Lng,
		EnviadoAt:     time.Now().UTC(),
	}, nil
}

func (f *fakeMessagingStore) ReportChatMessage(ctx context.Context, msgID, reporterID uuid.UUID, motivo string) error {
	return nil
}

func (f *fakeMessagingStore) CreateSOSAlert(ctx context.Context, userID uuid.UUID, req CreateSOSReq, emergencyContacts []uuid.UUID) (*SOSAlertDTO, bool, error) {
	return &SOSAlertDTO{ID: uuid.New(), ViajeID: req.ViajeID, UsuarioID: userID, Estado: "generada", GeneradoAt: time.Now().UTC()}, true, nil
}

func (f *fakeMessagingStore) CreateIncident(ctx context.Context, reporterID uuid.UUID, req CreateIncidentReq) (*IncidentDTO, error) {
	return &IncidentDTO{ID: uuid.New(), ViajeID: req.ViajeID, ReportadoPor: reporterID, Descripcion: req.Descripcion, Estado: "pendiente", Prioridad: "normal", CreatedAt: time.Now().UTC()}, nil
}

func (f *fakeMessagingStore) CreateReport(ctx context.Context, reporterID uuid.UUID, req CreateReportReq) (*ReportDTO, error) {
	now := time.Now().UTC()
	return &ReportDTO{ID: uuid.New(), ViajeID: req.ViajeID, ReservaID: req.ReservaID, ReportanteID: reporterID, ReportadoID: req.ReportadoID, CategoriaPrincipalID: req.CategoriaPrincipalID, Descripcion: req.Descripcion, Estado: "recibido", NotificadoAt: &now, CreatedAt: now}, nil
}

func (f *fakeMessagingStore) GetReceivedReports(ctx context.Context, userID uuid.UUID) ([]ReceivedReportDTO, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]ReceivedReportDTO, len(f.receivedReports))
	for i, r := range f.receivedReports {
		cp := r
		if r.Evidencias != nil {
			cp.Evidencias = append([]string(nil), r.Evidencias...)
		}
		out[i] = cp
	}
	return out, nil
}

func (f *fakeMessagingStore) CreateDefense(ctx context.Context, reporteID, userID uuid.UUID, req PresentDefenseReq) error {
	return nil
}

func (f *fakeMessagingStore) CreateSanctionAppeal(ctx context.Context, sancionID, userID uuid.UUID, motivo string) error {
	return nil
}

func (f *fakeMessagingStore) CreateTicket(ctx context.Context, userID uuid.UUID, req CreateTicketReq) (*TicketDTO, error) {
	return &TicketDTO{ID: uuid.New(), Codigo: "TKT-001", UsuarioID: userID, Categoria: req.Categoria, Asunto: req.Asunto, Descripcion: req.Descripcion, Prioridad: "normal", Estado: "abierto", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}, nil
}

func (f *fakeMessagingStore) GetUserTickets(ctx context.Context, userID uuid.UUID) ([]TicketDTO, error) {
	return nil, nil
}

func (f *fakeMessagingStore) AddTicketMessage(ctx context.Context, ticketID, autorID uuid.UUID, req AddTicketMessageReq) (*TicketMessageDTO, error) {
	return &TicketMessageDTO{ID: uuid.New(), TicketID: ticketID, AutorID: autorID, Mensaje: req.Mensaje, Adjuntos: append([]string{}, req.Adjuntos...), CreatedAt: time.Now().UTC()}, nil
}

func (f *fakeMessagingStore) GetTicketMessages(ctx context.Context, ticketID, userID uuid.UUID) ([]TicketMessageDTO, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]TicketMessageDTO, len(f.ticketMessages))
	for i, m := range f.ticketMessages {
		cp := m
		if m.Adjuntos != nil {
			cp.Adjuntos = append([]string(nil), m.Adjuntos...)
		}
		out[i] = cp
	}
	return out, nil
}

func newTestServiceWithFakeStore(store *fakeMessagingStore, hub *realtime.Hub, push realtime.PushProvider) *Service {
	svc := NewService(nil, &mockIdentityPort{}, hub, push, nil)
	svc.repo = store
	return svc
}

func withAuthRequest(method, target string, body string, userID uuid.UUID) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	claims := &auth.Claims{
		UserID:    userID,
		SessionID: uuid.New(),
		Roles:     []string{"pasajero"},
	}
	return req.WithContext(auth.WithClaims(req.Context(), claims))
}

func withChiParam(req *http.Request, key, value string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add(key, value)
	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
}

func TestMessagingModuleStructs(t *testing.T) {
	userID := uuid.New()
	cmd := contracts.NotifyCmd{
		UserID:   userID,
		Category: "sos",
		Title:    "Prueba SOS",
		Message:  "Mensaje de prueba",
		Priority: "critica",
		SendPush: false,
	}

	if cmd.Category != "sos" {
		t.Fatalf("expected category sos, got %s", cmd.Category)
	}

	svc := NewService(nil, &mockIdentityPort{}, nil, nil, nil)
	if svc == nil {
		t.Fatal("expected service instance, got nil")
	}
}

func TestPresignUploadHandler(t *testing.T) {
	userID := uuid.New()

	t.Run("missing storage returns 503 SERVICE_UNAVAILABLE", func(t *testing.T) {
		svc := NewService(nil, nil, nil, nil, nil)
		h := NewHandler(svc)

		req := withAuthRequest(http.MethodPost, "/safety/presign-upload", `{"contexto":"incidente","mime_type":"image/jpeg","content_length":1024}`, userID)
		rr := httptest.NewRecorder()
		h.PresignUpload(rr, req)

		if rr.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503, got %d body=%s", rr.Code, rr.Body.String())
		}
		var env httpx.Envelope
		if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if env.Error == nil || env.Error.Code != "SERVICE_UNAVAILABLE" {
			t.Fatalf("expected SERVICE_UNAVAILABLE error code, got %+v", env.Error)
		}
	})

	t.Run("valid contexts return presigned private upload url", func(t *testing.T) {
		contexts := []string{"incidente", "reporte", "descargo", "ticket", "chat"}
		for _, ctxName := range contexts {
			store := newFakePresignedStorage()
			svc := NewService(nil, nil, nil, nil, nil)
			svc.SetStorage(store)
			h := NewHandler(svc)

			body := fmt.Sprintf(`{"contexto":%q,"mime_type":"application/pdf","content_length":4096}`, ctxName)
			req := withAuthRequest(http.MethodPost, "/safety/presign-upload", body, userID)
			rr := httptest.NewRecorder()
			h.PresignUpload(rr, req)

			if rr.Code != http.StatusOK {
				t.Fatalf("contexto=%s expected 200, got %d body=%s", ctxName, rr.Code, rr.Body.String())
			}

			if len(store.uploadReqs) != 1 {
				t.Fatalf("expected 1 storage upload call, got %d", len(store.uploadReqs))
			}
			gotReq := store.uploadReqs[0]
			expectedPrefix := "safety/" + ctxName + "/" + userID.String()
			if gotReq.Target != storage.BucketTargetPrivate {
				t.Fatalf("expected private bucket target, got %s", gotReq.Target)
			}
			if gotReq.Prefix != expectedPrefix {
				t.Fatalf("expected prefix %q, got %q", expectedPrefix, gotReq.Prefix)
			}
			if gotReq.TTL != 10*time.Minute {
				t.Fatalf("expected 10m TTL, got %s", gotReq.TTL)
			}

			var env struct {
				Success bool                          `json:"success"`
				Data    storage.PresignedUploadResult `json:"data"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
				t.Fatalf("unmarshal response: %v", err)
			}
			if !env.Success || !strings.HasPrefix(env.Data.ObjectKey, expectedPrefix+"/") {
				t.Fatalf("unexpected presign response: %+v", env)
			}
		}
	})

	t.Run("invalid context returns 400", func(t *testing.T) {
		store := newFakePresignedStorage()
		svc := NewService(nil, nil, nil, nil, nil)
		svc.SetStorage(store)
		h := NewHandler(svc)

		req := withAuthRequest(http.MethodPost, "/safety/presign-upload", `{"contexto":"avatar","mime_type":"image/jpeg","content_length":1024}`, userID)
		rr := httptest.NewRecorder()
		h.PresignUpload(rr, req)

		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid context, got %d body=%s", rr.Code, rr.Body.String())
		}
	})

	t.Run("disallowed mime type returns 400", func(t *testing.T) {
		store := newFakePresignedStorage()
		svc := NewService(nil, nil, nil, nil, nil)
		svc.SetStorage(store)
		h := NewHandler(svc)

		req := withAuthRequest(http.MethodPost, "/safety/presign-upload", `{"contexto":"chat","mime_type":"application/x-msdownload","content_length":1024}`, userID)
		rr := httptest.NewRecorder()
		h.PresignUpload(rr, req)

		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for disallowed mime, got %d body=%s", rr.Code, rr.Body.String())
		}
	})

	t.Run("unknown JSON field rejected with 400", func(t *testing.T) {
		store := newFakePresignedStorage()
		svc := NewService(nil, nil, nil, nil, nil)
		svc.SetStorage(store)
		h := NewHandler(svc)

		req := withAuthRequest(http.MethodPost, "/safety/presign-upload", `{"contexto":"chat","mime_type":"image/png","content_length":512,"unexpected":"boom"}`, userID)
		rr := httptest.NewRecorder()
		h.PresignUpload(rr, req)

		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for unknown field, got %d body=%s", rr.Code, rr.Body.String())
		}
	})
}

func TestUnknownJSONFieldsRejectedAcrossHandlers(t *testing.T) {
	userID := uuid.New()
	someID := uuid.New()
	store := &fakeMessagingStore{}
	svc := newTestServiceWithFakeStore(store, nil, nil)
	h := NewHandler(svc)

	cases := []struct {
		name string
		call func(w http.ResponseWriter)
	}{
		{
			name: "SendChatMessage",
			call: func(w http.ResponseWriter) {
				req := withChiParam(withAuthRequest(http.MethodPost, "/chats/"+someID.String()+"/messages", `{"tipo":"texto","contenido":"hola","extra":1}`, userID), "reserva_id", someID.String())
				h.SendChatMessage(w, req)
			},
		},
		{
			name: "ReportChatMessage",
			call: func(w http.ResponseWriter) {
				req := withChiParam(withAuthRequest(http.MethodPost, "/chats/messages/"+someID.String()+"/report", `{"motivo":"spam","extra":1}`, userID), "id", someID.String())
				h.ReportChatMessage(w, req)
			},
		},
		{
			name: "UpdateNotificationPreferences",
			call: func(w http.ResponseWriter) {
				req := withAuthRequest(http.MethodPut, "/notifications/preferences", `{"categoria":"chat","push_habilitado":true,"in_app_habilitado":true,"extra":1}`, userID)
				h.UpdateNotificationPreferences(w, req)
			},
		},
		{
			name: "TriggerSOS",
			call: func(w http.ResponseWriter) {
				req := withAuthRequest(http.MethodPost, "/sos", `{"viaje_id":"`+someID.String()+`","lat":-12.04,"lng":-77.04,"extra":1}`, userID)
				h.TriggerSOS(w, req)
			},
		},
		{
			name: "CreateIncident",
			call: func(w http.ResponseWriter) {
				req := withAuthRequest(http.MethodPost, "/incidents", `{"viaje_id":"`+someID.String()+`","descripcion":"falla","extra":1}`, userID)
				h.CreateIncident(w, req)
			},
		},
		{
			name: "CreateReport",
			call: func(w http.ResponseWriter) {
				req := withAuthRequest(http.MethodPost, "/reports", `{"viaje_id":"`+someID.String()+`","extra":1}`, userID)
				h.CreateReport(w, req)
			},
		},
		{
			name: "PresentDefense",
			call: func(w http.ResponseWriter) {
				req := withChiParam(withAuthRequest(http.MethodPost, "/reports/"+someID.String()+"/defense", `{"mensaje":"descargo","extra":1}`, userID), "id", someID.String())
				h.PresentDefense(w, req)
			},
		},
		{
			name: "SubmitAppeal",
			call: func(w http.ResponseWriter) {
				req := withChiParam(withAuthRequest(http.MethodPost, "/sanctions/"+someID.String()+"/appeal", `{"motivo":"apelacion","extra":1}`, userID), "id", someID.String())
				h.SubmitAppeal(w, req)
			},
		},
		{
			name: "CreateTicket",
			call: func(w http.ResponseWriter) {
				req := withAuthRequest(http.MethodPost, "/support/tickets", `{"categoria":"pagos","asunto":"a","descripcion":"d","extra":1}`, userID)
				h.CreateTicket(w, req)
			},
		},
		{
			name: "AddTicketMessage",
			call: func(w http.ResponseWriter) {
				req := withChiParam(withAuthRequest(http.MethodPost, "/support/tickets/"+someID.String()+"/messages", `{"mensaje":"hola","extra":1}`, userID), "id", someID.String())
				h.AddTicketMessage(w, req)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			tc.call(rr)
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("%s: expected 400 for unknown field, got %d body=%s", tc.name, rr.Code, rr.Body.String())
			}
		})
	}
}

func TestMarkNotificationsReadQueryValidation(t *testing.T) {
	userID := uuid.New()

	t.Run("invalid id query returns 400 and does not mark all read", func(t *testing.T) {
		store := &fakeMessagingStore{}
		h := NewHandler(newTestServiceWithFakeStore(store, nil, nil))

		req := withAuthRequest(http.MethodPatch, "/notifications/read?id=not-a-uuid", "", userID)
		rr := httptest.NewRecorder()
		h.MarkNotificationsRead(rr, req)

		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d body=%s", rr.Code, rr.Body.String())
		}
		if store.markReadCalled != 0 {
			t.Fatalf("expected 0 repo calls on invalid id, got %d", store.markReadCalled)
		}
	})

	t.Run("empty id query returns 400", func(t *testing.T) {
		store := &fakeMessagingStore{}
		h := NewHandler(newTestServiceWithFakeStore(store, nil, nil))

		req := withAuthRequest(http.MethodPatch, "/notifications/read?id=", "", userID)
		rr := httptest.NewRecorder()
		h.MarkNotificationsRead(rr, req)

		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d body=%s", rr.Code, rr.Body.String())
		}
		if store.markReadCalled != 0 {
			t.Fatalf("expected 0 repo calls on empty id, got %d", store.markReadCalled)
		}
	})

	t.Run("valid id query marks only single notification", func(t *testing.T) {
		store := &fakeMessagingStore{}
		h := NewHandler(newTestServiceWithFakeStore(store, nil, nil))
		notifID := uuid.New()

		req := withAuthRequest(http.MethodPatch, "/notifications/read?id="+notifID.String(), "", userID)
		rr := httptest.NewRecorder()
		h.MarkNotificationsRead(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d body=%s", rr.Code, rr.Body.String())
		}
		if store.markReadCalled != 1 || store.markReadLastID == nil || *store.markReadLastID != notifID {
			t.Fatalf("expected single notification mark read for %s, got calls=%d id=%v", notifID, store.markReadCalled, store.markReadLastID)
		}
	})

	t.Run("omitted id query marks all notifications read", func(t *testing.T) {
		store := &fakeMessagingStore{}
		h := NewHandler(newTestServiceWithFakeStore(store, nil, nil))

		req := withAuthRequest(http.MethodPatch, "/notifications/read", "", userID)
		rr := httptest.NewRecorder()
		h.MarkNotificationsRead(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d body=%s", rr.Code, rr.Body.String())
		}
		if store.markReadCalled != 1 || store.markReadLastID != nil {
			t.Fatalf("expected mark-all call (nil id), got calls=%d id=%v", store.markReadCalled, store.markReadLastID)
		}
	})
}

func TestHandleWSMessageRouting(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := realtime.NewHub(nil)
	go hub.Run(ctx)

	store := &fakeMessagingStore{}
	svc := newTestServiceWithFakeStore(store, hub, nil)

	userID := uuid.New()
	reservaID := uuid.New()
	eventID := uuid.New()

	// Verify non-chat.send messages are ignored.
	svc.HandleWSMessage(ctx, userID, realtime.ClientMessage{
		Type:    "gps.ping",
		ViajeID: uuid.NewString(),
	})
	if len(store.insertedChatCalls) != 0 {
		t.Fatalf("expected gps.ping to be ignored, got %d inserts", len(store.insertedChatCalls))
	}

	// Verify invalid reserva_id is ignored without panic or DB insert.
	svc.HandleWSMessage(ctx, userID, realtime.ClientMessage{
		Type:      "chat.send",
		ReservaID: "bad-uuid",
		Content:   "hola",
	})
	if len(store.insertedChatCalls) != 0 {
		t.Fatalf("expected invalid reserva_id to be rejected, got %d inserts", len(store.insertedChatCalls))
	}

	// Connect a WebSocket client to the Hub, subscribe to reservation:{reservaID}, and send chat.send.
	srv := httptest.NewServer(hub.ServeWS(
		func(ctx context.Context, token string) (uuid.UUID, error) {
			return userID, nil
		},
		func(ctx context.Context, uid uuid.UUID, room string) error {
			return nil
		},
		svc.HandleWSMessage,
	))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "?token=test-token"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer conn.Close()

	resRoom := realtime.ReservationRoom(reservaID)
	if err := conn.WriteJSON(realtime.ClientMessage{
		Type: "subscribe",
		Room: resRoom,
	}); err != nil {
		t.Fatalf("subscribe write: %v", err)
	}

	// Wait until subscription is registered.
	deadline := time.Now().Add(2 * time.Second)
	for hub.RoomSubscriberCount(resRoom) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if hub.RoomSubscriberCount(resRoom) != 1 {
		t.Fatalf("expected 1 subscriber in %s", resRoom)
	}

	if err := conn.WriteJSON(realtime.ClientMessage{
		Type:          "chat.send",
		ReservaID:     reservaID.String(),
		ClientEventID: eventID.String(),
		MsgType:       "texto",
		Content:       "Ya llegue al paradero",
	}); err != nil {
		t.Fatalf("chat.send write: %v", err)
	}

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read broadcasted chat.message_new: %v", err)
	}

	var env struct {
		Type    string         `json:"type"`
		Room    string         `json:"room"`
		Payload ChatMessageDTO `json:"payload"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("unmarshal ws envelope: %v", err)
	}
	if env.Type != "chat.message_new" {
		t.Fatalf("expected chat.message_new, got %s", env.Type)
	}
	if env.Room != resRoom {
		t.Fatalf("expected room %s, got %s", resRoom, env.Room)
	}
	if env.Payload.RemitenteID != userID {
		t.Fatalf("expected remitente_id %s, got %s", userID, env.Payload.RemitenteID)
	}
	if env.Payload.Contenido == nil || *env.Payload.Contenido != "Ya llegue al paradero" {
		t.Fatalf("unexpected message content: %+v", env.Payload)
	}

	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.insertedChatCalls) != 1 {
		t.Fatalf("expected 1 persisted chat message, got %d", len(store.insertedChatCalls))
	}
	if store.insertedChatCalls[0].reservaID != reservaID || store.insertedChatCalls[0].senderID != userID {
		t.Fatalf("expected reservaID=%s senderID=%s, got %+v", reservaID, userID, store.insertedChatCalls[0])
	}
}

func TestChatClosedReturns409Conflict(t *testing.T) {
	userID := uuid.New()
	reservaID := uuid.New()
	store := &fakeMessagingStore{
		insertChatErr: httpx.Conflict("CHAT_CLOSED", "El chat para esta reserva se encuentra cerrado."),
	}
	h := NewHandler(newTestServiceWithFakeStore(store, nil, nil))

	req := withChiParam(
		withAuthRequest(http.MethodPost, "/chats/"+reservaID.String()+"/messages", `{"tipo":"texto","contenido":"hola"}`, userID),
		"reserva_id",
		reservaID.String(),
	)
	rr := httptest.NewRecorder()
	h.SendChatMessage(rr, req)

	if rr.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict, got %d body=%s", rr.Code, rr.Body.String())
	}
	var env httpx.Envelope
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if env.Error == nil || env.Error.Code != "CHAT_CLOSED" {
		t.Fatalf("expected CHAT_CLOSED error code, got %+v", env.Error)
	}
}

func TestPresignedDownloadsAndDiasRestantes(t *testing.T) {
	loc := limaLocation()
	now := time.Date(2026, 5, 10, 14, 0, 0, 0, loc)
	tToday := time.Date(2026, 5, 10, 8, 0, 0, 0, loc)
	tThreeDaysAgo := time.Date(2026, 5, 7, 22, 0, 0, 0, loc)
	tExpired := time.Date(2026, 5, 1, 9, 0, 0, 0, loc)

	if got := computeDiasRestantes(&tToday, now, 7); got != 7 {
		t.Fatalf("expected 7 remaining days, got %d", got)
	}
	if got := computeDiasRestantes(&tThreeDaysAgo, now, 7); got != 4 {
		t.Fatalf("expected 4 remaining days, got %d", got)
	}
	if got := computeDiasRestantes(&tExpired, now, 7); got != 0 {
		t.Fatalf("expected 0 remaining days for expired report, got %d", got)
	}
	if got := computeDiasRestantes(nil, now, 7); got != 0 {
		t.Fatalf("expected 0 remaining days for nil notificado_at, got %d", got)
	}

	userID := uuid.New()
	ticketID := uuid.New()
	r2Store := newFakePresignedStorage()
	store := &fakeMessagingStore{
		receivedReports: []ReceivedReportDTO{
			{
				ReportDTO: ReportDTO{
					ID:           uuid.New(),
					ReportadoID:  userID,
					Descripcion:  "Reporte de prueba",
					Estado:       "recibido",
					NotificadoAt: &tThreeDaysAgo,
					CreatedAt:    tThreeDaysAgo,
				},
				DiasRestantes: 4,
				Evidencias: []string{
					"safety/reporte/user-1/ev1.jpg",
					"https://cdn.example.com/public.jpg",
				},
			},
		},
		ticketMessages: []TicketMessageDTO{
			{
				ID:       uuid.New(),
				TicketID: ticketID,
				AutorID:  userID,
				Mensaje:  "Adjunto comprobante",
				Adjuntos: []string{
					"safety/ticket/user-1/doc.pdf",
					"http://legacy.example.com/file.png",
				},
				CreatedAt: now,
			},
		},
	}

	svc := newTestServiceWithFakeStore(store, nil, nil)
	svc.SetStorage(r2Store)

	reports, err := svc.GetReceivedReports(context.Background(), userID)
	if err != nil {
		t.Fatalf("GetReceivedReports: %v", err)
	}
	if len(reports) != 1 || reports[0].DiasRestantes != 4 {
		t.Fatalf("unexpected reports: %+v", reports)
	}
	if !strings.HasPrefix(reports[0].Evidencias[0], "https://r2.example.invalid/signed/safety/reporte/user-1/ev1.jpg") {
		t.Fatalf("expected R2 key to be presigned, got %q", reports[0].Evidencias[0])
	}
	if reports[0].Evidencias[1] != "https://cdn.example.com/public.jpg" {
		t.Fatalf("expected https URL to remain unchanged, got %q", reports[0].Evidencias[1])
	}

	msgs, err := svc.GetTicketMessages(context.Background(), ticketID, userID)
	if err != nil {
		t.Fatalf("GetTicketMessages: %v", err)
	}
	if len(msgs) != 1 || len(msgs[0].Adjuntos) != 2 {
		t.Fatalf("unexpected ticket messages: %+v", msgs)
	}
	if !strings.HasPrefix(msgs[0].Adjuntos[0], "https://r2.example.invalid/signed/safety/ticket/user-1/doc.pdf") {
		t.Fatalf("expected R2 ticket attachment to be presigned, got %q", msgs[0].Adjuntos[0])
	}
	if msgs[0].Adjuntos[1] != "http://legacy.example.com/file.png" {
		t.Fatalf("expected http URL to remain unchanged, got %q", msgs[0].Adjuntos[1])
	}
	if len(r2Store.downloadTTLs) != 2 || r2Store.downloadTTLs[0] != 3*time.Minute || r2Store.downloadTTLs[1] != 3*time.Minute {
		t.Fatalf("expected 3m download TTLs, got %+v", r2Store.downloadTTLs)
	}
}

func TestNotifyRespectsPreferencesAndCriticalAlerts(t *testing.T) {
	userID := uuid.New()

	t.Run("skips push when user disabled push for non-critical category", func(t *testing.T) {
		store := &fakeMessagingStore{
			prefState: notificationPrefState{
				IsCritical:   false,
				PushEnabled:  false,
				InAppEnabled: true,
			},
		}
		push := &spyPushProvider{}
		svc := newTestServiceWithFakeStore(store, nil, push)

		err := svc.Notify(context.Background(), contracts.NotifyCmd{
			UserID:   userID,
			Category: "promocion",
			Title:    "Descuento",
			Message:  "S/ 5.00 de descuento",
			Priority: "baja",
			SendPush: true,
		})
		if err != nil {
			t.Fatalf("Notify: %v", err)
		}
		if len(store.createdNotifs) != 1 {
			t.Fatalf("expected 1 in-app notification, got %d", len(store.createdNotifs))
		}
		if push.Count() != 0 {
			t.Fatalf("expected push to be skipped, got %d calls", push.Count())
		}
	})

	t.Run("skips both in-app and push when user disabled both for non-critical category", func(t *testing.T) {
		store := &fakeMessagingStore{
			prefState: notificationPrefState{
				IsCritical:   false,
				PushEnabled:  false,
				InAppEnabled: false,
			},
		}
		push := &spyPushProvider{}
		svc := newTestServiceWithFakeStore(store, nil, push)

		err := svc.Notify(context.Background(), contracts.NotifyCmd{
			UserID:   userID,
			Category: "promocion",
			Title:    "Promo",
			Message:  "Promo",
			Priority: "baja",
			SendPush: true,
		})
		if err != nil {
			t.Fatalf("Notify: %v", err)
		}
		if len(store.createdNotifs) != 0 || push.Count() != 0 {
			t.Fatalf("expected 0 in-app and 0 push, got notifs=%d push=%d", len(store.createdNotifs), push.Count())
		}
	})

	t.Run("always delivers critical SOS alert regardless of preference", func(t *testing.T) {
		store := &fakeMessagingStore{
			prefState: notificationPrefState{
				IsCritical:   false,
				PushEnabled:  false,
				InAppEnabled: false,
			},
		}
		push := &spyPushProvider{}
		svc := newTestServiceWithFakeStore(store, nil, push)

		err := svc.Notify(context.Background(), contracts.NotifyCmd{
			UserID:   userID,
			Category: "sos",
			Title:    "Alerta SOS",
			Message:  "Emergencia en viaje",
			Priority: "critica",
			SendPush: true,
		})
		if err != nil {
			t.Fatalf("Notify: %v", err)
		}
		if len(store.createdNotifs) != 1 || push.Count() != 1 {
			t.Fatalf("expected critical SOS to bypass preferences, got notifs=%d push=%d", len(store.createdNotifs), push.Count())
		}
	})

	t.Run("defaults to enabled on preference lookup error", func(t *testing.T) {
		store := &fakeMessagingStore{
			prefErr: errors.New("db hiccup"),
		}
		push := &spyPushProvider{}
		svc := newTestServiceWithFakeStore(store, nil, push)

		err := svc.Notify(context.Background(), contracts.NotifyCmd{
			UserID:   userID,
			Category: "reserva",
			Title:    "Reserva confirmada",
			Message:  "Tu asiento esta confirmado",
			Priority: "alta",
			SendPush: true,
		})
		if err != nil {
			t.Fatalf("Notify: %v", err)
		}
		if len(store.createdNotifs) != 1 || push.Count() != 1 {
			t.Fatalf("expected fail-open delivery on pref lookup error, got notifs=%d push=%d", len(store.createdNotifs), push.Count())
		}
	})
}

func TestEmptySlicesEncodeAsJSONArray(t *testing.T) {
	userID := uuid.New()
	ticketID := uuid.New()
	store := &fakeMessagingStore{}
	h := NewHandler(newTestServiceWithFakeStore(store, nil, nil))

	checks := []struct {
		name string
		call func(w http.ResponseWriter)
	}{
		{"GetChats", func(w http.ResponseWriter) { h.GetChats(w, withAuthRequest(http.MethodGet, "/chats", "", userID)) }},
		{"GetNotifications", func(w http.ResponseWriter) { h.GetNotifications(w, withAuthRequest(http.MethodGet, "/notifications", "", userID)) }},
		{"GetNotificationPreferences", func(w http.ResponseWriter) {
			h.GetNotificationPreferences(w, withAuthRequest(http.MethodGet, "/notifications/preferences", "", userID))
		}},
		{"GetReceivedReports", func(w http.ResponseWriter) {
			h.GetReceivedReports(w, withAuthRequest(http.MethodGet, "/reports/received", "", userID))
		}},
		{"GetTickets", func(w http.ResponseWriter) { h.GetTickets(w, withAuthRequest(http.MethodGet, "/support/tickets", "", userID)) }},
		{"GetTicketMessages", func(w http.ResponseWriter) {
			req := withChiParam(withAuthRequest(http.MethodGet, "/support/tickets/"+ticketID.String()+"/messages", "", userID), "id", ticketID.String())
			h.GetTicketMessages(w, req)
		}},
	}

	for _, tc := range checks {
		t.Run(tc.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			tc.call(rr)
			if rr.Code != http.StatusOK {
				t.Fatalf("%s expected 200, got %d body=%s", tc.name, rr.Code, rr.Body.String())
			}
			if !bytes.Contains(rr.Body.Bytes(), []byte(`"data":[]`)) {
				t.Fatalf("%s expected empty JSON array \"data\":[], got %s", tc.name, rr.Body.String())
			}
		})
	}
}

func TestRegisterRoutesMountsAllEndpoints(t *testing.T) {
	mgr, err := auth.NewManager("test-access-secret", "test-refresh-secret", 15*time.Minute, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	authMw := auth.NewMiddleware(mgr, nil)
	svc := NewService(nil, nil, nil, nil, nil)
	h := NewHandler(svc)

	r := chi.NewRouter()
	RegisterRoutes(r, h, authMw)

	mounted := make(map[string]bool)
	err = chi.Walk(r, func(method string, route string, handler http.Handler, middlewares ...func(http.Handler) http.Handler) error {
		mounted[method+" "+route] = true
		return nil
	})
	if err != nil {
		t.Fatalf("chi.Walk: %v", err)
	}

	expected := []string{
		"GET /chats",
		"GET /chats/{reserva_id}/messages",
		"POST /chats/{reserva_id}/messages",
		"POST /chats/messages/{id}/report",
		"GET /notifications",
		"PATCH /notifications/read",
		"GET /notifications/preferences",
		"PUT /notifications/preferences",
		"POST /safety/presign-upload",
		"POST /sos",
		"POST /incidents",
		"POST /reports",
		"GET /reports/received",
		"POST /reports/{id}/defense",
		"POST /sanctions/{id}/appeal",
		"GET /support/tickets",
		"POST /support/tickets",
		"GET /support/tickets/{id}/messages",
		"POST /support/tickets/{id}/messages",
	}

	for _, route := range expected {
		if !mounted[route] {
			t.Errorf("expected route %q to be mounted, mounted=%v", route, mounted)
		}
	}

	// Verify RequireAuth blocks unauthenticated calls to POST /safety/presign-upload with 401.
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/safety/presign-upload", strings.NewReader(`{"contexto":"chat","mime_type":"image/jpeg","content_length":100}`))
	r.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without Bearer token, got %d body=%s", rr.Code, rr.Body.String())
	}
}

func TestCreateReportAcceptsCategoriaNombre(t *testing.T) {
	reporterID := uuid.New()
	reportedID := uuid.New()
	viajeID := uuid.New()
	reservaID := uuid.New()

	store := &fakeMessagingStore{}
	h := NewHandler(newTestServiceWithFakeStore(store, nil, nil))

	t.Run("accepts categoria_nombre matching Android DTO without categoria_principal_id", func(t *testing.T) {
		body := fmt.Sprintf(
			`{"viaje_id":%q,"reserva_id":%q,"reportado_id":%q,"categoria_nombre":"Incumplimiento","categorias_adicionales":[],"descripcion":"El conductor no llego","evidencias":["safety/reporte/ev1.jpg"]}`,
			viajeID, reservaID, reportedID,
		)
		req := withAuthRequest(http.MethodPost, "/reports", body, reporterID)
		rr := httptest.NewRecorder()
		h.CreateReport(rr, req)

		if rr.Code != http.StatusCreated {
			t.Fatalf("expected 201 Created, got %d body=%s", rr.Code, rr.Body.String())
		}
	})

	t.Run("rejects when both categoria_principal_id and categoria_nombre are missing", func(t *testing.T) {
		body := fmt.Sprintf(
			`{"viaje_id":%q,"reserva_id":%q,"reportado_id":%q,"descripcion":"Sin categoria"}`,
			viajeID, reservaID, reportedID,
		)
		req := withAuthRequest(http.MethodPost, "/reports", body, reporterID)
		rr := httptest.NewRecorder()
		h.CreateReport(rr, req)

		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request, got %d body=%s", rr.Code, rr.Body.String())
		}
	})
}
