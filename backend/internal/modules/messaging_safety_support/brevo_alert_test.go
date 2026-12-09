package messagingsafetysupport

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
)

type spyReportAdminNotifier struct {
	mu    sync.Mutex
	calls []providers.AdminNotification
	ch    chan providers.AdminNotification
	err   error
	delay time.Duration
}

func (s *spyReportAdminNotifier) NotifyAdmin(ctx context.Context, msg providers.AdminNotification) error {
	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s.mu.Lock()
	s.calls = append(s.calls, msg)
	s.mu.Unlock()
	if s.ch != nil {
		s.ch <- msg
	}
	return s.err
}

type reportAlertTestStore struct {
	*fakeMessagingStore
	responsableID   *uuid.UUID
	categoriaNombre string
}

func (s *reportAlertTestStore) CreateReport(ctx context.Context, reporterID uuid.UUID, req CreateReportReq) (*ReportDTO, error) {
	rep, err := s.fakeMessagingStore.CreateReport(ctx, reporterID, req)
	if err != nil {
		return nil, err
	}
	rep.ResponsableID = s.responsableID
	if s.categoriaNombre != "" {
		rep.CategoriaNombre = s.categoriaNombre
	} else {
		rep.CategoriaNombre = strings.TrimSpace(req.CategoriaNombre)
	}
	return rep, nil
}

type mockAlertIdentityPort struct {
	mu        sync.Mutex
	users     map[uuid.UUID]*contracts.UserSummary
	errByID   map[uuid.UUID]error
	lookups   []uuid.UUID
}

func (m *mockAlertIdentityPort) GetUserSummary(_ context.Context, userID uuid.UUID) (*contracts.UserSummary, error) {
	m.mu.Lock()
	m.lookups = append(m.lookups, userID)
	m.mu.Unlock()
	if m.errByID != nil {
		if err, ok := m.errByID[userID]; ok {
			return nil, err
		}
	}
	if m.users != nil {
		if u, ok := m.users[userID]; ok {
			return u, nil
		}
	}
	return nil, errors.New("user not found")
}

func (m *mockAlertIdentityPort) GetEmergencyContacts(context.Context, uuid.UUID) ([]contracts.EmergencyContactDTO, error) {
	return nil, nil
}

func (m *mockAlertIdentityPort) RecalculateRatingStats(context.Context, pgx.Tx, uuid.UUID, string) error {
	return nil
}

type reviewerResolveCall struct {
	assignedReviewerID *uuid.UUID
	allowedRoles       []string
	excludeUserIDs     []uuid.UUID
}

type mockAlertReviewerQueue struct {
	mu       sync.Mutex
	contacts []contracts.ReviewerContact
	err      error
	calls    []reviewerResolveCall
}

func (m *mockAlertReviewerQueue) PickAvailableReviewer(context.Context, pgx.Tx, []string, []uuid.UUID) (*uuid.UUID, error) {
	return nil, nil
}

func (m *mockAlertReviewerQueue) ResolveNotificationRecipients(_ context.Context, assignedReviewerID *uuid.UUID, allowedRoles []string, excludeUserIDs []uuid.UUID) ([]contracts.ReviewerContact, error) {
	var assignedCopy *uuid.UUID
	if assignedReviewerID != nil {
		id := *assignedReviewerID
		assignedCopy = &id
	}
	m.mu.Lock()
	m.calls = append(m.calls, reviewerResolveCall{
		assignedReviewerID: assignedCopy,
		allowedRoles:       append([]string(nil), allowedRoles...),
		excludeUserIDs:     append([]uuid.UUID(nil), excludeUserIDs...),
	})
	m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	return append([]contracts.ReviewerContact(nil), m.contacts...), nil
}

func findDetailValue(details []providers.AdminNotificationField, label string) (string, bool) {
	for _, d := range details {
		if d.Label == label {
			return d.Value, true
		}
	}
	return "", false
}

func TestBuildReportDashboardURL(t *testing.T) {
	reportID := uuid.MustParse("a1b2c3d4-1111-2222-3333-444455556666")
	if got := buildReportDashboardURL("", reportID, false); got != "" {
		t.Fatalf("expected empty URL for blank base, got %q", got)
	}
	if got := buildReportDashboardURL("https://admin.oneroute.pe/", uuid.Nil, false); got != "" {
		t.Fatalf("expected empty URL for nil reportID, got %q", got)
	}
	if got := buildReportDashboardURL("https://admin.oneroute.pe///", reportID, false); got != "https://admin.oneroute.pe/?tab=reports&id="+reportID.String() {
		t.Fatalf("unexpected assigned dashboard URL: %q", got)
	}
	if got := buildReportDashboardURL("https://admin.oneroute.pe", reportID, true); got != "https://admin.oneroute.pe/?tab=reports&id="+reportID.String()+"&scope=unassigned" {
		t.Fatalf("unexpected unassigned dashboard URL: %q", got)
	}
}

func TestCreateReportNotifiesAdminAsynchronously(t *testing.T) {
	t.Run("assigned worker resolves DB reporter/reported identities and single worker recipient", func(t *testing.T) {
		reporterID := uuid.New()
		reportedID := uuid.New()
		workerID := uuid.New()
		tripID := uuid.New()
		reservaID := uuid.New()

		identity := &mockAlertIdentityPort{
			users: map[uuid.UUID]*contracts.UserSummary{
				reporterID: {
					ID:        reporterID,
					Nombres:   "Ana",
					Apellidos: "Torres",
					Correo:    "ana.torres@oneroute.pe",
				},
				reportedID: {
					ID:        reportedID,
					Nombres:   "Carlos",
					Apellidos: "Ruiz",
					Correo:    "carlos.ruiz@oneroute.pe",
				},
			},
		}
		queue := &mockAlertReviewerQueue{
			contacts: []contracts.ReviewerContact{
				{UserID: workerID, Name: "Lucia Soporte", Email: "lucia.soporte@oneroute.pe"},
			},
		}
		ch := make(chan providers.AdminNotification, 1)
		notifier := &spyReportAdminNotifier{ch: ch}

		store := &reportAlertTestStore{
			fakeMessagingStore: &fakeMessagingStore{},
			responsableID:      &workerID,
			categoriaNombre:    "Seguridad",
		}
		svc := NewService(nil, identity, nil, nil, nil)
		svc.repo = store
		svc.SetReviewerQueue(queue)
		svc.SetAdminNotifier(notifier)
		svc.SetDashboardURL("https://admin.oneroute.pe/")

		longDesc := strings.Repeat("Conducta inapropiada durante el viaje ", 12) + "fin."
		rep, err := svc.CreateReport(context.Background(), reporterID, CreateReportReq{
			ViajeID:              tripID,
			ReservaID:            reservaID,
			ReportadoID:          reportedID,
			CategoriaPrincipalID: uuid.New(),
			Descripcion:          longDesc,
		})
		if err != nil {
			t.Fatalf("CreateReport returned unexpected error: %v", err)
		}
		if rep == nil {
			t.Fatal("expected non-nil ReportDTO")
		}

		select {
		case got := <-ch:
			wantRef := formatReportShortRef(rep.ID)
			if !strings.HasPrefix(wantRef, "#REC-") || len(wantRef) != 13 {
				t.Fatalf("unexpected shortRef format %q", wantRef)
			}
			if got.ReferenceID != wantRef {
				t.Fatalf("ReferenceID = %q, want %q", got.ReferenceID, wantRef)
			}
			if got.EventType != "reporte_incidente" {
				t.Fatalf("EventType = %q, want reporte_incidente", got.EventType)
			}
			if !strings.Contains(got.Subject, wantRef) || !strings.Contains(got.Subject, "Seguridad") {
				t.Fatalf("expected shortRef and category in Subject, got %q", got.Subject)
			}
			if got.Title != "Nuevo reclamo "+wantRef {
				t.Fatalf("Title = %q, want %q", got.Title, "Nuevo reclamo "+wantRef)
			}
			if !got.OccurredAt.Equal(rep.CreatedAt) {
				t.Fatalf("OccurredAt = %v, want %v", got.OccurredAt, rep.CreatedAt)
			}
			wantURL := fmt.Sprintf("https://admin.oneroute.pe/?tab=reports&id=%s", rep.ID.String())
			if got.ActionURL != wantURL {
				t.Fatalf("ActionURL = %q, want %q", got.ActionURL, wantURL)
			}
			if got.ActionLabel != "Atender reclamo en el panel" {
				t.Fatalf("ActionLabel = %q, want %q", got.ActionLabel, "Atender reclamo en el panel")
			}
			if len(got.Recipients) != 1 || got.Recipients[0].Email != "lucia.soporte@oneroute.pe" || got.Recipients[0].Name != "Lucia Soporte" {
				t.Fatalf("unexpected Recipients: %+v", got.Recipients)
			}
			if len(got.Summary) > 240 || !strings.HasSuffix(got.Summary, "...") || !utf8.ValidString(got.Summary) {
				t.Fatalf("expected valid UTF-8 truncated summary <= 240 bytes, got len=%d valid=%t summary=%q", len(got.Summary), utf8.ValidString(got.Summary), got.Summary)
			}

			checks := map[string]string{
				"Reclamo":           fmt.Sprintf("%s (%s)", wantRef, rep.ID.String()),
				"Estado":            "recibido",
				"Asignacion":        "Asignado a trabajador",
				"Categoria / Motivo": "Seguridad",
				"Reportante":        "Ana Torres",
				"Cuenta reportante": "ana.torres@oneroute.pe",
				"Reportado":         "Carlos Ruiz",
				"Viaje ID":          tripID.String(),
				"Reserva ID":        reservaID.String(),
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
			if !slices.Equal(call.excludeUserIDs, []uuid.UUID{reporterID, reportedID}) {
				t.Fatalf("excludeUserIDs = %v, want [%s %s]", call.excludeUserIDs, reporterID, reportedID)
			}

			identity.mu.Lock()
			lookedUpReporter := slices.Contains(identity.lookups, reporterID)
			lookedUpReported := slices.Contains(identity.lookups, reportedID)
			identity.mu.Unlock()
			if !lookedUpReporter || !lookedUpReported {
				t.Fatalf("expected GetUserSummary lookups for reporter & reported, got %v", identity.lookups)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for async admin notification")
		}
	})

	t.Run("unassigned queue resolves multi-worker recipients and scope=unassigned link", func(t *testing.T) {
		reporterID := uuid.New()
		reportedID := uuid.New()
		catID := uuid.New()

		identity := &mockAlertIdentityPort{
			errByID: map[uuid.UUID]error{
				reporterID: errors.New("lookup unavailable"),
				reportedID: errors.New("lookup unavailable"),
			},
		}
		queue := &mockAlertReviewerQueue{
			contacts: []contracts.ReviewerContact{
				{UserID: uuid.New(), Name: "Admin Uno", Email: "admin1@oneroute.pe"},
				{UserID: uuid.New(), Name: "Mod Dos", Email: "mod2@oneroute.pe"},
			},
		}
		ch := make(chan providers.AdminNotification, 1)
		notifier := &spyReportAdminNotifier{ch: ch}

		store := &reportAlertTestStore{
			fakeMessagingStore: &fakeMessagingStore{},
			responsableID:      nil,
		}
		svc := NewService(nil, identity, nil, nil, nil)
		svc.repo = store
		svc.SetReviewerQueue(queue)
		svc.SetAdminNotifier(notifier)
		svc.SetDashboardURL("https://admin.oneroute.pe")

		rep, err := svc.CreateReport(context.Background(), reporterID, CreateReportReq{
			ViajeID:              uuid.New(),
			ReservaID:            uuid.New(),
			ReportadoID:          reportedID,
			CategoriaPrincipalID: catID,
			Descripcion:          "Objeto extraviado sin asignacion automatica.",
		})
		if err != nil {
			t.Fatalf("CreateReport returned unexpected error: %v", err)
		}

		select {
		case got := <-ch:
			if len(got.Recipients) != 2 {
				t.Fatalf("expected 2 worker recipients, got %+v", got.Recipients)
			}
			wantURL := fmt.Sprintf("https://admin.oneroute.pe/?tab=reports&id=%s&scope=unassigned", rep.ID.String())
			if got.ActionURL != wantURL {
				t.Fatalf("ActionURL = %q, want %q", got.ActionURL, wantURL)
			}
			if val, ok := findDetailValue(got.Details, "Asignacion"); !ok || val != "Sin asignar - en cola" {
				t.Fatalf("Asignacion = (%q, %t), want Sin asignar - en cola", val, ok)
			}
			if val, ok := findDetailValue(got.Details, "Categoria / Motivo"); !ok || val != catID.String() {
				t.Fatalf("Categoria / Motivo = (%q, %t), want %s", val, ok, catID)
			}
			if val, ok := findDetailValue(got.Details, "Cuenta reportante"); !ok || val != reporterID.String() {
				t.Fatalf("Cuenta reportante fallback = (%q, %t), want %s", val, ok, reporterID)
			}
			if val, ok := findDetailValue(got.Details, "Reportado"); !ok || val != reportedID.String() {
				t.Fatalf("Reportado fallback = (%q, %t), want %s", val, ok, reportedID)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for async unassigned notification")
		}
	})
}

func TestNotifyReportAssignedAsync(t *testing.T) {
	t.Run("sends async Brevo alert to manually assigned worker", func(t *testing.T) {
		reportID := uuid.New()
		viajeID := uuid.New()
		reservaID := uuid.New()
		reporterID := uuid.New()
		reportedID := uuid.New()
		reviewerID := uuid.New()
		createdAt := time.Date(2026, 12, 8, 15, 30, 0, 0, time.UTC)

		identity := &mockAlertIdentityPort{
			users: map[uuid.UUID]*contracts.UserSummary{
				reporterID: {ID: reporterID, Nombres: "Elena", Apellidos: "Vega", Correo: "elena.vega@oneroute.pe"},
				reportedID: {ID: reportedID, Nombres: "Marco", Apellidos: "Diaz"},
			},
		}
		queue := &mockAlertReviewerQueue{
			contacts: []contracts.ReviewerContact{
				{UserID: reviewerID, Name: "Diego Moderador", Email: "diego.mod@oneroute.pe"},
			},
		}
		ch := make(chan providers.AdminNotification, 1)
		notifier := &spyReportAdminNotifier{ch: ch}

		svc := NewService(nil, identity, nil, nil, nil)
		svc.SetReviewerQueue(queue)
		svc.SetAdminNotifier(notifier)
		svc.SetDashboardURL("https://admin.oneroute.pe/")

		svc.notifyReportAssignedAsync(assignedReportSummary{
			ID:              reportID,
			ViajeID:         viajeID,
			ReservaID:       reservaID,
			ReportanteID:    reporterID,
			ReportadoID:     reportedID,
			CategoriaNombre: "Conducta",
			Descripcion:     "Asignacion manual para revision prioritaria.",
			Estado:          "en_revision",
			CreatedAt:       createdAt,
		}, reviewerID)

		select {
		case got := <-ch:
			wantRef := formatReportShortRef(reportID)
			if got.EventType != "reporte_asignado" {
				t.Fatalf("EventType = %q, want reporte_asignado", got.EventType)
			}
			if got.ReferenceID != wantRef {
				t.Fatalf("ReferenceID = %q, want %q", got.ReferenceID, wantRef)
			}
			if !strings.Contains(got.Subject, wantRef) || !strings.Contains(got.Subject, "Conducta") {
				t.Fatalf("unexpected Subject %q", got.Subject)
			}
			if len(got.Recipients) != 1 || got.Recipients[0].Email != "diego.mod@oneroute.pe" {
				t.Fatalf("unexpected Recipients %+v", got.Recipients)
			}
			wantURL := fmt.Sprintf("https://admin.oneroute.pe/?tab=reports&id=%s", reportID.String())
			if got.ActionURL != wantURL {
				t.Fatalf("ActionURL = %q, want %q", got.ActionURL, wantURL)
			}
			if !got.OccurredAt.Equal(createdAt) {
				t.Fatalf("OccurredAt = %v, want %v", got.OccurredAt, createdAt)
			}
			if val, ok := findDetailValue(got.Details, "Reportante"); !ok || val != "Elena Vega" {
				t.Fatalf("Reportante = (%q, %t), want Elena Vega", val, ok)
			}
			if val, ok := findDetailValue(got.Details, "Cuenta reportante"); !ok || val != "elena.vega@oneroute.pe" {
				t.Fatalf("Cuenta reportante = (%q, %t), want elena.vega@oneroute.pe", val, ok)
			}
			if val, ok := findDetailValue(got.Details, "Reportado"); !ok || val != "Marco Diaz" {
				t.Fatalf("Reportado = (%q, %t), want Marco Diaz", val, ok)
			}

			queue.mu.Lock()
			if len(queue.calls) != 1 || queue.calls[0].assignedReviewerID == nil || *queue.calls[0].assignedReviewerID != reviewerID {
				queue.mu.Unlock()
				t.Fatalf("expected ResolveNotificationRecipients called with reviewerID %s, got %+v", reviewerID, queue.calls)
			}
			queue.mu.Unlock()
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for assigned report notification")
		}
	})

	t.Run("nil adminNotifier falls back gracefully", func(t *testing.T) {
		svc := NewService(nil, nil, nil, nil, nil)
		svc.notifyReportAssignedAsync(assignedReportSummary{ID: uuid.New()}, uuid.New())
	})
}

func TestCreateReportDoesNotBlockOrFailOnNotifierErrorOrNil(t *testing.T) {
	t.Run("failing and slow notifier does not block CreateReport", func(t *testing.T) {
		ch := make(chan providers.AdminNotification, 1)
		notifier := &spyReportAdminNotifier{
			ch:    ch,
			err:   errors.New("brevo unavailable"),
			delay: 80 * time.Millisecond,
		}
		svc := newTestServiceWithFakeStore(&fakeMessagingStore{}, nil, nil)
		svc.SetAdminNotifier(notifier)

		start := time.Now()
		rep, err := svc.CreateReport(context.Background(), uuid.New(), CreateReportReq{
			ViajeID:              uuid.New(),
			ReservaID:            uuid.New(),
			ReportadoID:          uuid.New(),
			CategoriaPrincipalID: uuid.New(),
			Descripcion:          "Conductor excedio velocidad permitida.",
		})
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("CreateReport should not fail when notifier errors: %v", err)
		}
		if rep == nil {
			t.Fatal("expected non-nil ReportDTO")
		}
		if elapsed >= 80*time.Millisecond {
			t.Fatalf("expected non-blocking CreateReport, elapsed=%v", elapsed)
		}

		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for async notifier attempt")
		}
	})

	t.Run("ErrNoAdminRecipients does not fail or block CreateReport", func(t *testing.T) {
		ch := make(chan providers.AdminNotification, 1)
		notifier := &spyReportAdminNotifier{
			ch:  ch,
			err: providers.ErrNoAdminRecipients,
		}
		svc := newTestServiceWithFakeStore(&fakeMessagingStore{}, nil, nil)
		svc.SetAdminNotifier(notifier)

		rep, err := svc.CreateReport(context.Background(), uuid.New(), CreateReportReq{
			ViajeID:              uuid.New(),
			ReservaID:            uuid.New(),
			ReportadoID:          uuid.New(),
			CategoriaPrincipalID: uuid.New(),
			Descripcion:          "Incidente reportado sin destinatarios.",
		})
		if err != nil {
			t.Fatalf("CreateReport should not fail on ErrNoAdminRecipients: %v", err)
		}
		if rep == nil {
			t.Fatal("expected non-nil ReportDTO")
		}
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for async notifier attempt")
		}
	})

	t.Run("nil notifier succeeds cleanly", func(t *testing.T) {
		svc := newTestServiceWithFakeStore(&fakeMessagingStore{}, nil, nil)
		rep, err := svc.CreateReport(context.Background(), uuid.New(), CreateReportReq{
			ViajeID:              uuid.New(),
			ReservaID:            uuid.New(),
			ReportadoID:          uuid.New(),
			CategoriaPrincipalID: uuid.New(),
			Descripcion:          "Objeto olvidado en el vehiculo.",
		})
		if err != nil {
			t.Fatalf("CreateReport with nil notifier failed: %v", err)
		}
		if rep == nil {
			t.Fatal("expected non-nil ReportDTO")
		}
	})
}
