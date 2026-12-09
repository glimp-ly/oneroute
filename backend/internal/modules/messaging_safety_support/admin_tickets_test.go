package messagingsafetysupport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
)

type ticketAlertTestStore struct {
	*fakeMessagingStore
	asignadoA *uuid.UUID
	codigo    string
}

func (s *ticketAlertTestStore) CreateTicket(ctx context.Context, userID uuid.UUID, req CreateTicketReq) (*TicketDTO, error) {
	t, err := s.fakeMessagingStore.CreateTicket(ctx, userID, req)
	if err != nil {
		return nil, err
	}
	if s.codigo != "" {
		t.Codigo = s.codigo
	}
	t.AsignadoA = s.asignadoA
	return t, nil
}

func TestNormalizeTicketStatusFilter(t *testing.T) {
	cases := []struct {
		raw     string
		want    []string
		wantErr bool
	}{
		{raw: "", want: []string{"abierto", "en_proceso", "esperando_usuario"}},
		{raw: "pendiente", want: []string{"abierto", "en_proceso", "esperando_usuario"}},
		{raw: " PENDIENTE ", want: []string{"abierto", "en_proceso", "esperando_usuario"}},
		{raw: "abierto", want: []string{"abierto"}},
		{raw: "en_proceso", want: []string{"en_proceso"}},
		{raw: "esperando_usuario", want: []string{"esperando_usuario"}},
		{raw: "resuelto", want: []string{"resuelto"}},
		{raw: "aprobado", want: []string{"resuelto"}},
		{raw: "cerrado", want: []string{"cerrado"}},
		{raw: "rechazado", want: []string{"cerrado"}},
		{raw: "todos", want: nil},
		{raw: "desconocido", wantErr: true},
	}

	for _, tc := range cases {
		got, err := normalizeTicketStatusFilter(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("normalizeTicketStatusFilter(%q) expected error, got %v", tc.raw, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("normalizeTicketStatusFilter(%q) unexpected error: %v", tc.raw, err)
		}
		if !slices.Equal(got, tc.want) {
			t.Fatalf("normalizeTicketStatusFilter(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestBuildTicketDashboardURL(t *testing.T) {
	ticketID := uuid.MustParse("b2c3d4e5-1111-2222-3333-444455556666")
	if got := buildTicketDashboardURL("", ticketID, false); got != "" {
		t.Fatalf("expected empty URL for blank base, got %q", got)
	}
	if got := buildTicketDashboardURL("https://admin.oneroute.pe/", uuid.Nil, false); got != "" {
		t.Fatalf("expected empty URL for nil ticketID, got %q", got)
	}
	if got := buildTicketDashboardURL("https://admin.oneroute.pe///", ticketID, false); got != "https://admin.oneroute.pe/?tab=tickets&id="+ticketID.String() {
		t.Fatalf("unexpected assigned dashboard URL: %q", got)
	}
	if got := buildTicketDashboardURL("https://admin.oneroute.pe", ticketID, true); got != "https://admin.oneroute.pe/?tab=tickets&id="+ticketID.String()+"&scope=unassigned" {
		t.Fatalf("unexpected unassigned dashboard URL: %q", got)
	}
}

func TestCreateTicketNotifiesAdminAsynchronously(t *testing.T) {
	t.Run("assigned worker resolves requester identity and single worker recipient", func(t *testing.T) {
		userID := uuid.New()
		workerID := uuid.New()

		identity := &mockAlertIdentityPort{
			users: map[uuid.UUID]*contracts.UserSummary{
				userID: {
					ID:        userID,
					Nombres:   "Valeria",
					Apellidos: "Mendoza",
					Correo:    "valeria.mendoza@oneroute.pe",
				},
			},
		}
		queue := &mockAlertReviewerQueue{
			contacts: []contracts.ReviewerContact{
				{UserID: workerID, Name: "Mateo Soporte", Email: "mateo.soporte@oneroute.pe"},
			},
		}
		ch := make(chan providers.AdminNotification, 1)
		notifier := &spyReportAdminNotifier{ch: ch}

		store := &ticketAlertTestStore{
			fakeMessagingStore: &fakeMessagingStore{},
			asignadoA:          &workerID,
			codigo:             "AB12CD34",
		}
		svc := NewService(nil, identity, nil, nil, nil)
		svc.repo = store
		svc.SetReviewerQueue(queue)
		svc.SetAdminNotifier(notifier)
		svc.SetDashboardURL("https://admin.oneroute.pe/")

		longDesc := strings.Repeat("No se acredito el pago en mi billetera despues del viaje ", 10) + "ayuda."
		ticket, err := svc.CreateTicket(context.Background(), userID, CreateTicketReq{
			Categoria:   "pagos",
			Asunto:      "Saldo pendiente por acreditar",
			Descripcion: longDesc,
			Prioridad:   "alta",
		})
		if err != nil {
			t.Fatalf("CreateTicket returned unexpected error: %v", err)
		}
		if ticket == nil {
			t.Fatal("expected non-nil TicketDTO")
		}

		select {
		case got := <-ch:
			wantRef := "#TKT-AB12CD34"
			if got.EventType != "ticket_soporte" {
				t.Fatalf("EventType = %q, want ticket_soporte", got.EventType)
			}
			if got.ReferenceID != wantRef {
				t.Fatalf("ReferenceID = %q, want %q", got.ReferenceID, wantRef)
			}
			wantSubject := "Nuevo ticket de soporte #TKT-AB12CD34: Saldo pendiente por acreditar"
			if got.Subject != wantSubject {
				t.Fatalf("Subject = %q, want %q", got.Subject, wantSubject)
			}
			if got.Title != "Nuevo ticket de soporte #TKT-AB12CD34" {
				t.Fatalf("Title = %q, want %q", got.Title, "Nuevo ticket de soporte #TKT-AB12CD34")
			}
			if !got.OccurredAt.Equal(ticket.CreatedAt) {
				t.Fatalf("OccurredAt = %v, want %v", got.OccurredAt, ticket.CreatedAt)
			}
			wantURL := fmt.Sprintf("https://admin.oneroute.pe/?tab=tickets&id=%s", ticket.ID.String())
			if got.ActionURL != wantURL {
				t.Fatalf("ActionURL = %q, want %q", got.ActionURL, wantURL)
			}
			if got.ActionLabel != "Atender ticket en el panel" {
				t.Fatalf("ActionLabel = %q, want %q", got.ActionLabel, "Atender ticket en el panel")
			}
			if len(got.Recipients) != 1 || got.Recipients[0].Email != "mateo.soporte@oneroute.pe" || got.Recipients[0].Name != "Mateo Soporte" {
				t.Fatalf("unexpected Recipients: %+v", got.Recipients)
			}
			if len(got.Summary) > 240 || !strings.HasSuffix(got.Summary, "...") || !utf8.ValidString(got.Summary) {
				t.Fatalf("expected valid UTF-8 truncated summary <= 240 bytes, got len=%d valid=%t summary=%q", len(got.Summary), utf8.ValidString(got.Summary), got.Summary)
			}

			checks := map[string]string{
				"Ticket":             wantRef,
				"Estado":             ticket.Estado,
				"Asignacion":         "Asignado a trabajador",
				"Categoria":          "pagos",
				"Prioridad":          ticket.Prioridad,
				"Solicitante":        "Valeria Mendoza",
				"Cuenta solicitante": "valeria.mendoza@oneroute.pe",
				"Asunto":             "Saldo pendiente por acreditar",
				"Descripcion":        got.Summary,
			}
			for label, want := range checks {
				val, ok := findDetailValue(got.Details, label)
				if !ok || val != want {
					t.Fatalf("detail %q = (%q, %t), want %q; all=%+v", label, val, ok, want, got.Details)
				}
			}

			queue.mu.Lock()
			if len(queue.calls) != 1 {
				queue.mu.Unlock()
				t.Fatalf("expected 1 ResolveNotificationRecipients call, got %d", len(queue.calls))
			}
			call := queue.calls[0]
			queue.mu.Unlock()
			if call.assignedReviewerID == nil || *call.assignedReviewerID != workerID {
				t.Fatalf("assignedReviewerID = %v, want %s", call.assignedReviewerID, workerID)
			}
			if !slices.Equal(call.allowedRoles, supportStaffRoles) {
				t.Fatalf("allowedRoles = %v, want %v", call.allowedRoles, supportStaffRoles)
			}
			if !slices.Equal(call.excludeUserIDs, []uuid.UUID{userID}) {
				t.Fatalf("excludeUserIDs = %v, want [%s]", call.excludeUserIDs, userID)
			}

			identity.mu.Lock()
			lookedUp := slices.Contains(identity.lookups, userID)
			identity.mu.Unlock()
			if !lookedUp {
				t.Fatalf("expected GetUserSummary lookup for %s, got %v", userID, identity.lookups)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for async ticket notification")
		}
	})

	t.Run("unassigned queue resolves multi-worker recipients and scope=unassigned link", func(t *testing.T) {
		userID := uuid.New()
		identity := &mockAlertIdentityPort{
			errByID: map[uuid.UUID]error{
				userID: errors.New("lookup unavailable"),
			},
		}
		queue := &mockAlertReviewerQueue{
			contacts: []contracts.ReviewerContact{
				{UserID: uuid.New(), Name: "Admin Uno", Email: "admin1@oneroute.pe"},
				{UserID: uuid.New(), Name: "Soporte Dos", Email: "soporte2@oneroute.pe"},
			},
		}
		ch := make(chan providers.AdminNotification, 1)
		notifier := &spyReportAdminNotifier{ch: ch}

		store := &ticketAlertTestStore{
			fakeMessagingStore: &fakeMessagingStore{},
			asignadoA:          nil,
			codigo:             "ZZ99AA11",
		}
		svc := NewService(nil, identity, nil, nil, nil)
		svc.repo = store
		svc.SetReviewerQueue(queue)
		svc.SetAdminNotifier(notifier)
		svc.SetDashboardURL("https://admin.oneroute.pe")

		ticket, err := svc.CreateTicket(context.Background(), userID, CreateTicketReq{
			Categoria:   "cuenta",
			Asunto:      "Error al actualizar DNI",
			Descripcion: "No puedo completar la verificacion.",
		})
		if err != nil {
			t.Fatalf("CreateTicket returned unexpected error: %v", err)
		}

		select {
		case got := <-ch:
			if len(got.Recipients) != 2 {
				t.Fatalf("expected 2 worker recipients, got %+v", got.Recipients)
			}
			wantURL := fmt.Sprintf("https://admin.oneroute.pe/?tab=tickets&id=%s&scope=unassigned", ticket.ID.String())
			if got.ActionURL != wantURL {
				t.Fatalf("ActionURL = %q, want %q", got.ActionURL, wantURL)
			}
			if val, ok := findDetailValue(got.Details, "Asignacion"); !ok || val != "Sin asignar - en cola" {
				t.Fatalf("Asignacion = (%q, %t), want Sin asignar - en cola", val, ok)
			}
			if val, ok := findDetailValue(got.Details, "Solicitante"); !ok || val != userID.String() {
				t.Fatalf("Solicitante fallback = (%q, %t), want %s", val, ok, userID)
			}
			if val, ok := findDetailValue(got.Details, "Cuenta solicitante"); !ok || val != userID.String() {
				t.Fatalf("Cuenta solicitante fallback = (%q, %t), want %s", val, ok, userID)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for async unassigned ticket notification")
		}
	})

	t.Run("slow and failing notifier does not block or fail CreateTicket", func(t *testing.T) {
		ch := make(chan providers.AdminNotification, 1)
		notifier := &spyReportAdminNotifier{
			ch:    ch,
			err:   errors.New("brevo unavailable"),
			delay: 80 * time.Millisecond,
		}
		svc := newTestServiceWithFakeStore(&fakeMessagingStore{}, nil, nil)
		svc.SetAdminNotifier(notifier)

		start := time.Now()
		ticket, err := svc.CreateTicket(context.Background(), uuid.New(), CreateTicketReq{
			Categoria:   "aplicacion",
			Asunto:      "Falla en pantalla de mapa",
			Descripcion: "La pantalla queda en blanco al abrir detalles.",
		})
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("CreateTicket should not fail when notifier errors: %v", err)
		}
		if ticket == nil {
			t.Fatal("expected non-nil TicketDTO")
		}
		if elapsed >= 80*time.Millisecond {
			t.Fatalf("expected non-blocking CreateTicket, elapsed=%v", elapsed)
		}
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for async notifier attempt")
		}
	})
}

func TestNotifyTicketAssignedAsync(t *testing.T) {
	t.Run("sends async Brevo alert to manually assigned worker", func(t *testing.T) {
		ticketID := uuid.New()
		userID := uuid.New()
		assigneeID := uuid.New()
		createdAt := time.Date(2026, 12, 9, 10, 15, 0, 0, time.UTC)

		identity := &mockAlertIdentityPort{
			users: map[uuid.UUID]*contracts.UserSummary{
				userID: {ID: userID, Nombres: "Lucia", Apellidos: "Paredes", Correo: "lucia.paredes@oneroute.pe"},
			},
		}
		queue := &mockAlertReviewerQueue{
			contacts: []contracts.ReviewerContact{
				{UserID: assigneeID, Name: "Camila Soporte", Email: "camila.soporte@oneroute.pe"},
			},
		}
		ch := make(chan providers.AdminNotification, 1)
		notifier := &spyReportAdminNotifier{ch: ch}

		svc := NewService(nil, identity, nil, nil, nil)
		svc.SetReviewerQueue(queue)
		svc.SetAdminNotifier(notifier)
		svc.SetDashboardURL("https://admin.oneroute.pe/")

		svc.notifyTicketAssignedAsync(assignedTicketSummary{
			ID:          ticketID,
			Codigo:      "TK9012",
			UsuarioID:   userID,
			Categoria:   "reservas",
			Asunto:      "Reembolso de reserva cancelada",
			Descripcion: "Asignacion manual para atencion prioritaria.",
			Prioridad:   "alta",
			Estado:      "en_proceso",
			CreatedAt:   createdAt,
		}, assigneeID)

		select {
		case got := <-ch:
			if got.EventType != "ticket_asignado" {
				t.Fatalf("EventType = %q, want ticket_asignado", got.EventType)
			}
			if got.ReferenceID != "#TKT-TK9012" {
				t.Fatalf("ReferenceID = %q, want #TKT-TK9012", got.ReferenceID)
			}
			if got.Subject != "Ticket asignado #TKT-TK9012: Reembolso de reserva cancelada" {
				t.Fatalf("unexpected Subject %q", got.Subject)
			}
			if got.Title != "Ticket asignado #TKT-TK9012" {
				t.Fatalf("unexpected Title %q", got.Title)
			}
			if len(got.Recipients) != 1 || got.Recipients[0].Email != "camila.soporte@oneroute.pe" {
				t.Fatalf("unexpected Recipients %+v", got.Recipients)
			}
			wantURL := fmt.Sprintf("https://admin.oneroute.pe/?tab=tickets&id=%s", ticketID.String())
			if got.ActionURL != wantURL {
				t.Fatalf("ActionURL = %q, want %q", got.ActionURL, wantURL)
			}
			if !got.OccurredAt.Equal(createdAt) {
				t.Fatalf("OccurredAt = %v, want %v", got.OccurredAt, createdAt)
			}
			if val, ok := findDetailValue(got.Details, "Solicitante"); !ok || val != "Lucia Paredes" {
				t.Fatalf("Solicitante = (%q, %t), want Lucia Paredes", val, ok)
			}
			if val, ok := findDetailValue(got.Details, "Cuenta solicitante"); !ok || val != "lucia.paredes@oneroute.pe" {
				t.Fatalf("Cuenta solicitante = (%q, %t), want lucia.paredes@oneroute.pe", val, ok)
			}
			if val, ok := findDetailValue(got.Details, "Asignacion"); !ok || val != "Asignado a trabajador" {
				t.Fatalf("Asignacion = (%q, %t), want Asignado a trabajador", val, ok)
			}

			queue.mu.Lock()
			if len(queue.calls) != 1 || queue.calls[0].assignedReviewerID == nil || *queue.calls[0].assignedReviewerID != assigneeID {
				queue.mu.Unlock()
				t.Fatalf("expected ResolveNotificationRecipients called with assigneeID %s, got %+v", assigneeID, queue.calls)
			}
			queue.mu.Unlock()
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for assigned ticket notification")
		}
	})

	t.Run("nil adminNotifier or zero IDs fall back gracefully", func(t *testing.T) {
		svc := NewService(nil, nil, nil, nil, nil)
		svc.notifyTicketAssignedAsync(assignedTicketSummary{ID: uuid.New()}, uuid.New())
		svc.SetAdminNotifier(&spyReportAdminNotifier{})
		svc.notifyTicketAssignedAsync(assignedTicketSummary{ID: uuid.Nil}, uuid.New())
		svc.notifyTicketAssignedAsync(assignedTicketSummary{ID: uuid.New()}, uuid.Nil)
	})
}

func TestAdminReviewTicketValidation(t *testing.T) {
	t.Run("validateAdminReviewTicketReq enforces valid states and reply for esperando_usuario", func(t *testing.T) {
		if _, _, _, err := validateAdminReviewTicketReq(AdminReviewTicketReq{Estado: "abierto"}); err == nil {
			t.Fatal("expected error for invalid state abierto")
		}
		if _, _, _, err := validateAdminReviewTicketReq(AdminReviewTicketReq{Estado: ""}); err == nil {
			t.Fatal("expected error for empty state")
		}
		if _, _, _, err := validateAdminReviewTicketReq(AdminReviewTicketReq{
			Estado:      "esperando_usuario",
			Respuesta:   "   ",
			NotaInterna: "nota interna solamente",
		}); err == nil {
			t.Fatal("expected error when esperando_usuario lacks respuesta")
		}

		estado, resp, nota, err := validateAdminReviewTicketReq(AdminReviewTicketReq{
			Estado:      " ESPERANDO_USUARIO ",
			Respuesta:   " Adjunta el comprobante por favor. ",
			NotaInterna: " Se solicito evidencia. ",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if estado != "esperando_usuario" || resp != "Adjunta el comprobante por favor." || nota != "Se solicito evidencia." {
			t.Fatalf("unexpected normalized values: estado=%q resp=%q nota=%q", estado, resp, nota)
		}

		for _, valid := range []string{"en_proceso", "resuelto", "cerrado"} {
			gotEstado, _, _, err := validateAdminReviewTicketReq(AdminReviewTicketReq{Estado: valid})
			if err != nil || gotEstado != valid {
				t.Fatalf("expected valid state %q without required reply, got (%q, %v)", valid, gotEstado, err)
			}
		}
	})

	t.Run("AdminReviewTicket HTTP handler rejects invalid id and validation errors", func(t *testing.T) {
		svc := newTestServiceWithFakeStore(&fakeMessagingStore{}, nil, nil)
		h := NewHandler(svc)
		claims := &auth.Claims{UserID: uuid.New(), Roles: []string{"soporte"}}

		makeReq := func(id string, body any) *httptest.ResponseRecorder {
			raw, _ := json.Marshal(body)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/tickets/"+id+"/review", bytes.NewReader(raw))
			req.Header.Set("Content-Type", "application/json")
			rctx := chi.NewRouteContext()
			rctx.URLParams.Add("id", id)
			ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
			ctx = auth.WithClaims(ctx, claims)
			req = req.WithContext(ctx)
			rr := httptest.NewRecorder()
			h.AdminReviewTicket(rr, req)
			return rr
		}

		if rr := makeReq("not-a-uuid", AdminReviewTicketReq{Estado: "en_proceso"}); rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid uuid, got %d", rr.Code)
		}
		if rr := makeReq(uuid.New().String(), AdminReviewTicketReq{Estado: "invalido"}); rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid estado, got %d (%s)", rr.Code, rr.Body.String())
		}
		if rr := makeReq(uuid.New().String(), AdminReviewTicketReq{Estado: "esperando_usuario"}); rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 when esperando_usuario missing respuesta, got %d (%s)", rr.Code, rr.Body.String())
		}
		var errResp httpx.Envelope
		if err := json.Unmarshal(makeReq(uuid.New().String(), AdminReviewTicketReq{Estado: "esperando_usuario"}).Body.Bytes(), &errResp); err != nil {
			t.Fatalf("failed to decode error json: %v", err)
		}
		if errResp.Error == nil || errResp.Error.Code == "" {
			t.Fatal("expected structured error code in response")
		}
	})
}
