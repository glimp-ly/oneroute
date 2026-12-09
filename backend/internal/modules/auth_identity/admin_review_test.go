package authidentity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestNormalizeAdminStatusFilter(t *testing.T) {
	cases := []struct {
		raw     string
		want    []string
		wantErr bool
	}{
		{"", []string{"pendiente", "en_revision"}, false},
		{"pendiente", []string{"pendiente", "en_revision"}, false},
		{"en_revision", []string{"en_revision"}, false},
		{"aprobado", []string{"aprobado"}, false},
		{"rechazado", []string{"rechazado"}, false},
		{"todos", []string{"pendiente", "en_revision", "aprobado", "rechazado"}, false},
		{"invalido", nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := normalizeAdminStatusFilter(tc.raw)
			if (err != nil) != tc.wantErr {
				t.Fatalf("normalizeAdminStatusFilter(%q) err=%v, wantErr=%v", tc.raw, err, tc.wantErr)
			}
			if !tc.wantErr {
				if len(got) != len(tc.want) {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
				for i := range got {
					if got[i] != tc.want[i] {
						t.Fatalf("got[%d]=%q, want %q", i, got[i], tc.want[i])
					}
				}
			}
		})
	}
}

func TestIsValidPeruvianDNI(t *testing.T) {
	if dni, ok := isValidPeruvianDNI(" 72381920 "); !ok || dni != "72381920" {
		t.Fatalf("expected valid 8-digit DNI, got (%q, %v)", dni, ok)
	}
	for _, bad := range []string{"", "1234567", "123456789", "1234567A", "72.381.92"} {
		if _, ok := isValidPeruvianDNI(bad); ok {
			t.Fatalf("expected %q to fail DNI validation", bad)
		}
	}
}

func TestSubmitDNIAllowsManualReviewWithoutIdentityProvider(t *testing.T) {
	svc := NewService(NewRepository(nil), nil, Dependencies{Storage: &spyDownloadStorage{}})
	_, err := svc.submitDNI(context.Background(), identityRequest{
		Numero: "123",
		Tipo:   "DNI",
	})
	if err == nil || !strings.Contains(err.Error(), "8 digitos") {
		t.Fatalf("expected 8-digit DNI validation error, got %v", err)
	}
}

func TestSignOptionalDownloadsSignsOnlyObjectKeys(t *testing.T) {
	spy := &spyDownloadStorage{}
	svc := NewService(nil, nil, Dependencies{Storage: spy})
	doc1 := uuid.New()
	doc2 := uuid.New()
	docs := []docStatus{
		{ID: doc1, Tipo: "licencia", Estado: "pendiente", URL: "private/user/licencia.jpg"},
		{ID: doc2, Tipo: "soat", Estado: "pendiente", URL: "https://already-signed.example/soat.pdf"},
	}
	svc.signOptionalDownloads(context.Background(), docs)
	if len(spy.keys) != 1 || spy.keys[0] != "private/user/licencia.jpg" {
		t.Fatalf("expected only object key signed, got %v", spy.keys)
	}
	if !strings.HasPrefix(docs[0].URL, "https://signed.example.invalid/") {
		t.Fatalf("expected signed URL for docs[0], got %q", docs[0].URL)
	}
	if docs[1].URL != "https://already-signed.example/soat.pdf" {
		t.Fatalf("expected already-signed URL untouched, got %q", docs[1].URL)
	}
}

func TestAdminDashboardRoutesRequireAuth(t *testing.T) {
	r := chi.NewRouter()
	h := NewHandler(NewService(NewRepository(nil), nil, Dependencies{}))
	r.Route("/api/v1", func(api chi.Router) {
		h.RegisterRoutes(api, auth.NewMiddleware(nil, nil))
	})
	for _, path := range []string{
		"/api/v1/admin/summary",
		"/api/v1/admin/availability",
		"/api/v1/admin/reviewers",
		"/api/v1/admin/identity/requests",
		"/api/v1/admin/identity/requests/123/documents",
		"/api/v1/admin/driver/requests",
		"/api/v1/admin/driver/requests/123/documents",
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s returned %d, want 401", path, w.Code)
		}
	}
}

func TestNormalizeAdminScope(t *testing.T) {
	cases := []struct {
		raw     string
		want    string
		wantErr bool
	}{
		{"", "mine", false},
		{"mine", "mine", false},
		{"unassigned", "unassigned", false},
		{"ALL", "all", false},
		{"other", "", true},
	}
	for _, tc := range cases {
		got, err := normalizeAdminScope(tc.raw)
		if (err != nil) != tc.wantErr {
			t.Fatalf("normalizeAdminScope(%q) err=%v, wantErr=%v", tc.raw, err, tc.wantErr)
		}
		if !tc.wantErr && got != tc.want {
			t.Fatalf("normalizeAdminScope(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestNormalizeCreateReviewerReq(t *testing.T) {
	req, maxP, err := normalizeCreateReviewerReq(createReviewerReq{
		Nombres:   "Ana ",
		Apellidos: "Lopez",
		Correo:    "Ana.Lopez@oneroute.pe",
		Password:  "Password123!",
		Roles:     []string{"moderador", "soporte", "moderador"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if maxP != 10 || req.Correo != "ana.lopez@oneroute.pe" || len(req.Roles) != 2 {
		t.Fatalf("unexpected normalized reviewer: %+v, maxP=%d", req, maxP)
	}
	if _, _, err := normalizeCreateReviewerReq(createReviewerReq{
		Nombres:   "Ana",
		Apellidos: "Lopez",
		Correo:    "ana@oneroute.pe",
		Password:  "Password123!",
		Roles:     []string{"conductor"},
	}); err == nil {
		t.Fatal("expected error for non-staff role")
	}
}

type spyInlineStorage struct {
	storage.PresignedStorage
	inlineKeys      []string
	inlineFilenames []string
	downloadKeys    []string
	inlineErr       error
}

func (s *spyInlineStorage) GeneratePresignedInlineURL(_ context.Context, key, filename string, _ time.Duration) (string, error) {
	s.inlineKeys = append(s.inlineKeys, key)
	s.inlineFilenames = append(s.inlineFilenames, filename)
	if s.inlineErr != nil {
		return "", s.inlineErr
	}
	return "https://inline.example.invalid/" + filename, nil
}

func (s *spyInlineStorage) GeneratePresignedDownloadURL(_ context.Context, key, downloadFilename string, _ time.Duration) (string, error) {
	s.downloadKeys = append(s.downloadKeys, key)
	return "https://download.example.invalid/" + downloadFilename, nil
}

type fakeAdminReviewReader struct {
	identityItems []adminIdentityRequestDTO
	driverItems   []adminDriverRequestDTO
	identityDocs  *adminIdentityDocumentsDTO
	driverDocs    *adminDriverDocumentsDTO
	err           error
}

func (f *fakeAdminReviewReader) listAdminIdentityRequests(_ context.Context, _ []string, _ string, _ uuid.UUID) ([]adminIdentityRequestDTO, error) {
	return f.identityItems, f.err
}

func (f *fakeAdminReviewReader) listAdminDriverRequests(_ context.Context, _ []string, _ string, _ uuid.UUID) ([]adminDriverRequestDTO, error) {
	return f.driverItems, f.err
}

func (f *fakeAdminReviewReader) getAdminIdentityRequestDocuments(_ context.Context, _, _ uuid.UUID) (*adminIdentityDocumentsDTO, error) {
	return f.identityDocs, f.err
}

func (f *fakeAdminReviewReader) getAdminDriverRequestDocuments(_ context.Context, _, _ uuid.UUID) (*adminDriverDocumentsDTO, error) {
	return f.driverDocs, f.err
}

func TestAdminBatchQueriesUseAnyArray(t *testing.T) {
	for _, tc := range []struct {
		name string
		sql  string
		want []string
	}{
		{"identity_docs", adminIdentityDocsBatchSQL, []string{"FROM documento_privado", "verificacion_identidad_id = ANY($1)", "ORDER BY created_at, id"}},
		{"driver_docs", adminDriverDocsBatchSQL, []string{"FROM documento_conductor", "solicitud_conductor_id = ANY($1)", "ORDER BY created_at, id"}},
		{"driver_identity", adminDriverLatestIdentityBatchSQL, []string{"DISTINCT ON (usuario_id)", "FROM verificacion_identidad", "referencia_proveedor", "usuario_id = ANY($1)", "ORDER BY usuario_id, created_at DESC, id DESC"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, frag := range tc.want {
				if !strings.Contains(tc.sql, frag) {
					t.Fatalf("%s SQL missing %q", tc.name, frag)
				}
			}
		})
	}
}

func TestListAdminIdentityRequestsClearsURLsWithoutSigning(t *testing.T) {
	spy := &spyInlineStorage{}
	svc := NewService(nil, nil, Dependencies{Storage: spy})
	reader := &fakeAdminReviewReader{
		identityItems: []adminIdentityRequestDTO{
			{
				ID: uuid.New(),
				Documentos: []docStatus{
					{ID: uuid.New(), Tipo: "dni_frente", Estado: "vigente", URL: "private/user/frente.jpg"},
					{ID: uuid.New(), Tipo: "dni_reverso", Estado: "vigente", URL: "private/user/reverso.pdf"},
				},
			},
		},
	}

	got, err := svc.listAdminIdentityRequestsWithReader(context.Background(), reader, []string{"pendiente"}, "mine", uuid.New())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(spy.inlineKeys) != 0 || len(spy.downloadKeys) != 0 {
		t.Fatalf("listAdminIdentityRequests must not sign URLs, got inline=%v download=%v", spy.inlineKeys, spy.downloadKeys)
	}
	if len(got) != 1 || len(got[0].Documentos) != 2 {
		t.Fatalf("expected metadata length preserved, got %+v", got)
	}
	for i, d := range got[0].Documentos {
		if d.URL != "" {
			t.Fatalf("doc[%d].URL = %q, want empty string", i, d.URL)
		}
	}
}

func TestListAdminDriverRequestsClearsURLsWithoutSigning(t *testing.T) {
	spy := &spyInlineStorage{}
	svc := NewService(nil, nil, Dependencies{Storage: spy})
	reader := &fakeAdminReviewReader{
		driverItems: []adminDriverRequestDTO{
			{
				ID: uuid.New(),
				Documentos: []docStatus{
					{ID: uuid.New(), Tipo: "licencia", Estado: "pendiente", URL: "private/driver/licencia.pdf"},
				},
				Identidad: &adminDriverIdentitySummaryDTO{
					ID:     uuid.New(),
					Estado: "aprobado",
					Documentos: []docStatus{
						{ID: uuid.New(), Tipo: "dni_frente", Estado: "vigente", URL: "private/driver/dni.jpg"},
					},
				},
			},
			{
				ID: uuid.New(),
				Documentos: []docStatus{
					{ID: uuid.New(), Tipo: "soat", Estado: "pendiente", URL: "private/driver/soat.pdf"},
				},
				Identidad: nil,
			},
		},
	}

	got, err := svc.listAdminDriverRequestsWithReader(context.Background(), reader, []string{"pendiente"}, "mine", uuid.New())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(spy.inlineKeys) != 0 || len(spy.downloadKeys) != 0 {
		t.Fatalf("listAdminDriverRequests must not sign URLs, got inline=%v download=%v", spy.inlineKeys, spy.downloadKeys)
	}
	if got[0].Documentos[0].URL != "" || got[0].Identidad.Documentos[0].URL != "" || got[1].Documentos[0].URL != "" {
		t.Fatalf("expected all document URLs cleared in driver listing, got %+v", got)
	}
}

func TestGetAdminDocumentsSignsOnDemandWithInlineAndFallback(t *testing.T) {
	docID1 := uuid.New()
	docID2 := uuid.New()
	idDocID := uuid.New()

	t.Run("prefers InlinePresignedStorage for identity documents", func(t *testing.T) {
		spy := &spyInlineStorage{}
		svc := NewService(nil, nil, Dependencies{Storage: spy})
		reader := &fakeAdminReviewReader{
			identityDocs: &adminIdentityDocumentsDTO{
				Documentos: []docStatus{
					{ID: docID1, Tipo: "dni_frente", Estado: "vigente", URL: "private/u1/frente.jpg"},
				},
			},
		}
		got, err := svc.getAdminIdentityRequestDocumentsWithReader(context.Background(), reader, uuid.New(), uuid.New())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(spy.inlineKeys) != 1 || len(spy.downloadKeys) != 0 {
			t.Fatalf("expected inline presign only, got inline=%v download=%v", spy.inlineKeys, spy.downloadKeys)
		}
		if !strings.HasPrefix(got.Documentos[0].URL, "https://inline.example.invalid/") {
			t.Fatalf("unexpected inline URL %q", got.Documentos[0].URL)
		}
	})

	t.Run("falls back to GeneratePresignedDownloadURL when InlinePresignedStorage is absent", func(t *testing.T) {
		spy := &spyDownloadStorage{}
		svc := NewService(nil, nil, Dependencies{Storage: spy})
		reader := &fakeAdminReviewReader{
			driverDocs: &adminDriverDocumentsDTO{
				Documentos: []docStatus{
					{ID: docID2, Tipo: "licencia", Estado: "pendiente", URL: "private/u1/lic.pdf"},
				},
				IdentidadDocumentos: []docStatus{
					{ID: idDocID, Tipo: "dni_frente", Estado: "vigente", URL: "private/u1/dni.png"},
				},
			},
		}
		got, err := svc.getAdminDriverRequestDocumentsWithReader(context.Background(), reader, uuid.New(), uuid.New())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(spy.keys) != 2 {
			t.Fatalf("expected 2 fallback download signs, got %v", spy.keys)
		}
		if !strings.HasPrefix(got.Documentos[0].URL, "https://signed.example.invalid/") ||
			!strings.HasPrefix(got.IdentidadDocumentos[0].URL, "https://signed.example.invalid/") {
			t.Fatalf("expected signed fallback URLs, got %+v", got)
		}
	})

	t.Run("handles nil identidad docs slice cleanly and propagates 404/403", func(t *testing.T) {
		svc := NewService(nil, nil, Dependencies{})
		reader := &fakeAdminReviewReader{
			driverDocs: &adminDriverDocumentsDTO{
				Documentos:          []docStatus{{ID: docID2, Tipo: "soat", Estado: "pendiente", URL: "private/u1/soat.pdf"}},
				IdentidadDocumentos: nil,
			},
		}
		got, err := svc.getAdminDriverRequestDocumentsWithReader(context.Background(), reader, uuid.New(), uuid.New())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.IdentidadDocumentos == nil || len(got.IdentidadDocumentos) != 0 {
			t.Fatalf("expected non-nil empty IdentidadDocumentos, got %#v", got.IdentidadDocumentos)
		}
		if got.Documentos[0].URL != "" {
			t.Fatalf("expected raw key cleared when storage is nil, got %q", got.Documentos[0].URL)
		}

		errReader := &fakeAdminReviewReader{err: httpx.NotFound("no existe")}
		if _, err := svc.getAdminIdentityRequestDocumentsWithReader(context.Background(), errReader, uuid.New(), uuid.New()); err == nil {
			t.Fatal("expected 404 error propagated")
		}
	})
}

type fakeAuthRow struct {
	val bool
	err error
}

func (r fakeAuthRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	if len(dest) > 0 {
		if b, ok := dest[0].(*bool); ok {
			*b = r.val
		}
	}
	return nil
}

type fakeAuthDB struct {
	roles []string
}

func (db *fakeAuthDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (db *fakeAuthDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, nil
}

func (db *fakeAuthDB) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	if strings.Contains(sql, "FROM usuario_rol") && len(args) >= 2 {
		if required, ok := args[1].([]string); ok {
			for _, role := range db.roles {
				if slices.Contains(required, role) {
					return fakeAuthRow{val: true}
				}
			}
			return fakeAuthRow{val: false}
		}
	}
	return fakeAuthRow{val: true}
}

func TestAdminDocumentRoutesEnforceRolesAndValidateUUID(t *testing.T) {
	mgr, err := auth.NewManager("test-secret-for-unit-tests-32-bytes", "test-refresh-secret-for-tests-32b", time.Minute*5, time.Hour)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	uid := uuid.New()
	sid := uuid.New()

	t.Run("rejects pasajero role with 403", func(t *testing.T) {
		token, err := mgr.GenerateAccessToken(uid, sid, []string{"pasajero"}, true, false)
		if err != nil {
			t.Fatalf("GenerateAccessToken: %v", err)
		}
		r := chi.NewRouter()
		h := NewHandler(NewService(NewRepository(nil), mgr, Dependencies{}))
		r.Route("/api/v1", func(api chi.Router) {
			h.RegisterRoutes(api, auth.NewMiddleware(mgr, &fakeAuthDB{roles: []string{"pasajero"}}))
		})
		for _, path := range []string{
			"/api/v1/admin/identity/requests/" + uuid.NewString() + "/documents",
			"/api/v1/admin/driver/requests/" + uuid.NewString() + "/documents",
		} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Fatalf("%s returned %d, want 403", path, w.Code)
			}
		}
	})

	t.Run("allows admin and moderador past role middleware", func(t *testing.T) {
		for _, role := range []string{"admin", "moderador"} {
			token, err := mgr.GenerateAccessToken(uid, sid, []string{role}, true, false)
			if err != nil {
				t.Fatalf("GenerateAccessToken: %v", err)
			}
			r := chi.NewRouter()
			h := NewHandler(NewService(NewRepository(nil), mgr, Dependencies{}))
			r.Route("/api/v1", func(api chi.Router) {
				h.RegisterRoutes(api, auth.NewMiddleware(mgr, &fakeAuthDB{roles: []string{role}}))
			})
			for _, path := range []string{
				"/api/v1/admin/identity/requests/not-a-uuid/documents",
				"/api/v1/admin/driver/requests/not-a-uuid/documents",
			} {
				req := httptest.NewRequest(http.MethodGet, path, nil)
				req.Header.Set("Authorization", "Bearer "+token)
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				// Repository pool is nil in unit test, so handler returns 503 after passing RequireRoles.
				if w.Code != http.StatusServiceUnavailable {
					t.Fatalf("role=%s %s returned %d, want 503", role, path, w.Code)
				}
			}
		}
	})
}

func TestAdminSummarySQLUsesSinglePassFilteredCTEs(t *testing.T) {
	requiredCTEs := []string{
		"WITH vi_stats AS",
		"sc_stats AS",
		"inv_stats AS",
		"rep_stats AS",
		"ticket_stats AS",
		"usr_stats AS",
		"FROM vi_stats, sc_stats, inv_stats, rep_stats, ticket_stats, usr_stats",
		"AS tickets_pendientes",
		"AS mis_tickets_pendientes",
		"AS cola_tickets_sin_asignar",
		"AS tickets_resueltos",
	}
	for _, frag := range requiredCTEs {
		if !strings.Contains(adminSummarySQL, frag) {
			t.Fatalf("adminSummarySQL missing %q", frag)
		}
	}
	if count := strings.Count(adminSummarySQL, "COUNT(*) FILTER (WHERE"); count != 18 {
		t.Fatalf("expected 18 FILTER counts in adminSummarySQL, got %d", count)
	}
	for _, tbl := range []string{"FROM verificacion_identidad", "FROM solicitud_conductor", "FROM investigacion", "FROM reporte", "FROM ticket_soporte", "FROM usuario"} {
		if count := strings.Count(adminSummarySQL, tbl); count != 1 {
			t.Fatalf("expected %q once in adminSummarySQL, got %d", tbl, count)
		}
	}
}

func TestAdminSummaryDTOJSONIncludesTicketKPIs(t *testing.T) {
	dto := adminSummaryDTO{
		TicketsPendientes:     7,
		MisTicketsPendientes:  2,
		ColaTicketsSinAsignar: 3,
		TicketsResueltos:      15,
	}
	raw, err := json.Marshal(dto)
	if err != nil {
		t.Fatalf("json.Marshal(adminSummaryDTO): %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	want := map[string]float64{
		"tickets_pendientes":       7,
		"mis_tickets_pendientes":   2,
		"cola_tickets_sin_asignar": 3,
		"tickets_resueltos":        15,
	}
	for key, wantVal := range want {
		gotVal, ok := decoded[key].(float64)
		if !ok || gotVal != wantVal {
			t.Fatalf("decoded[%q] = %v (%T), want %v", key, decoded[key], decoded[key], wantVal)
		}
	}
}

func TestPickAvailableReviewerSQLUsesCrossJoinLateral(t *testing.T) {
	if !strings.Contains(pickAvailableReviewerSQL, "CROSS JOIN LATERAL") {
		t.Fatalf("pickAvailableReviewerSQL must use CROSS JOIN LATERAL")
	}
	if !strings.Contains(pickAvailableReviewerSQL, "AND carga.carga_activa < er.max_pendientes") {
		t.Fatalf("pickAvailableReviewerSQL must filter on carga.carga_activa")
	}
	if !strings.Contains(pickAvailableReviewerSQL, "ORDER BY carga.carga_activa ASC") {
		t.Fatalf("pickAvailableReviewerSQL must order by carga.carga_activa")
	}
	for _, tbl := range []string{"FROM solicitud_conductor", "FROM verificacion_identidad", "FROM investigacion"} {
		if count := strings.Count(pickAvailableReviewerSQL, tbl); count != 1 {
			t.Fatalf("expected %q computed once via LATERAL, got %d", tbl, count)
		}
	}
}

type availabilityStubRow struct {
	scan func(dest ...any) error
}

func (r availabilityStubRow) Scan(dest ...any) error {
	return r.scan(dest...)
}

type availabilityStubDB struct {
	execCalls int
	queries   []string
	fn        func(sql string) pgx.Row
}

func (db *availabilityStubDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	db.execCalls++
	return pgconn.CommandTag{}, nil
}

func (db *availabilityStubDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("not implemented")
}

func (db *availabilityStubDB) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	db.queries = append(db.queries, sql)
	return db.fn(sql)
}

func TestGetReviewerAvailabilityReadOnlyAndDefaults(t *testing.T) {
	uid := uuid.New()

	t.Run("missing empleado_revisor row returns defaults without INSERT", func(t *testing.T) {
		stub := &availabilityStubDB{
			fn: func(sql string) pgx.Row {
				if strings.Contains(sql, "FROM empleado_revisor") {
					return availabilityStubRow{scan: func(...any) error { return pgx.ErrNoRows }}
				}
				return availabilityStubRow{scan: func(dest ...any) error {
					*(dest[0].(*int)) = 2
					*(dest[1].(*int)) = 3
					*(dest[2].(*int)) = 1
					return nil
				}}
			},
		}

		dto, err := getReviewerAvailabilityWithRunner(context.Background(), stub, uid)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if stub.execCalls != 0 {
			t.Fatalf("expected 0 Exec/INSERT calls on GET, got %d", stub.execCalls)
		}
		if len(stub.queries) != 2 {
			t.Fatalf("expected 2 SELECT queries (miss + default load count), got %d", len(stub.queries))
		}
		if dto.UsuarioID != uid || !dto.Disponible || dto.MaxPendientes != 10 {
			t.Fatalf("unexpected defaults: %+v", dto)
		}
		if dto.CargaConductor != 2 || dto.CargaDNI != 3 || dto.CargaReportes != 1 || dto.CargaActiva != 6 {
			t.Fatalf("unexpected loads: %+v", dto)
		}
	})

	t.Run("existing empleado_revisor row uses single SELECT", func(t *testing.T) {
		now := time.Now().UTC()
		stub := &availabilityStubDB{
			fn: func(sql string) pgx.Row {
				if !strings.Contains(sql, "FROM empleado_revisor") {
					t.Fatalf("unexpected fallback query: %s", sql)
				}
				return availabilityStubRow{scan: func(dest ...any) error {
					*(dest[0].(*uuid.UUID)) = uid
					*(dest[1].(*bool)) = false
					*(dest[2].(*int)) = 25
					*(dest[3].(*int)) = 1
					*(dest[4].(*int)) = 4
					*(dest[5].(*int)) = 2
					*(dest[6].(**time.Time)) = &now
					return nil
				}}
			},
		}

		dto, err := getReviewerAvailabilityWithRunner(context.Background(), stub, uid)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if stub.execCalls != 0 || len(stub.queries) != 1 {
			t.Fatalf("expected 0 execs and 1 query, got execs=%d queries=%d", stub.execCalls, len(stub.queries))
		}
		if dto.Disponible || dto.MaxPendientes != 25 || dto.CargaActiva != 7 {
			t.Fatalf("unexpected dto: %+v", dto)
		}
	})
}

func TestPasswordOperationsValidateAndHandleNilPoolBeforeTx(t *testing.T) {
	svc := NewService(nil, nil, Dependencies{})

	if _, err := svc.login(context.Background(), "user@example.com", "Password123!", nil); err == nil {
		t.Fatal("expected unavailable error when repo is nil")
	}
	if _, err := svc.verifyOTP(context.Background(), verifyRequest{
		otpRequest: otpRequest{Proposito: "recuperar_password", Destino: "user@example.com"},
		Codigo:     "123456",
		Password:   "short",
	}); err == nil {
		t.Fatal("expected bad request for short password before tx")
	}
	if _, err := svc.verifyOTP(context.Background(), verifyRequest{
		otpRequest: otpRequest{Proposito: "recuperar_password", Destino: "user@example.com"},
		Codigo:     "123456",
		Password:   "ValidPassword123!",
	}); err == nil {
		t.Fatal("expected unavailable error when repo is nil after hashing password")
	}
}

type spyUploadFailStorage struct {
	storage.PresignedStorage
	uploadCalls int
}

func (s *spyUploadFailStorage) GeneratePresignedUploadURL(_ context.Context, _ storage.PresignedUploadRequest) (*storage.PresignedUploadResult, error) {
	s.uploadCalls++
	return nil, errors.New("unexpected upload presign call")
}

type stubIdentityProvider struct {
	res *providers.IdentityVerificationResult
	err error
}

func (p *stubIdentityProvider) Verify(_ context.Context, _ providers.IdentityVerificationRequest) (*providers.IdentityVerificationResult, error) {
	return p.res, p.err
}

func TestSubmitDNIRejectsInvalidDNIBeforeUploadOrDB(t *testing.T) {
	store := &spyUploadFailStorage{}
	svc := NewService(NewRepository(nil), nil, Dependencies{
		Storage:  store,
		Identity: providers.NewMockIdentityProvider(false),
	})

	_, err := svc.submitDNI(context.Background(), identityRequest{
		Numero: "00000000",
		Tipo:   "DNI",
		Documentos: []document{
			{Tipo: "dni_frente", upload: upload{Mime: "image/jpeg", Size: 1024}},
		},
	})
	var appErr *httpx.AppError
	if !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400 AppError, got %v", err)
	}
	if !strings.Contains(appErr.Message, "invalido") {
		t.Fatalf("expected rejection reason in message, got %q", appErr.Message)
	}
	if store.uploadCalls != 0 {
		t.Fatalf("expected 0 upload presign calls on rejected DNI, got %d", store.uploadCalls)
	}

	// Custom provider returning rechazado with empty reason falls back cleanly.
	svcFallback := NewService(NewRepository(nil), nil, Dependencies{
		Storage: store,
		Identity: &stubIdentityProvider{
			res: &providers.IdentityVerificationResult{Status: "rechazado"},
		},
	})
	_, err = svcFallback.submitDNI(context.Background(), identityRequest{
		Numero: "72381920",
		Tipo:   "DNI",
		Documentos: []document{
			{Tipo: "dni_frente", upload: upload{Mime: "image/jpeg", Size: 1024}},
		},
	})
	if !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest || appErr.Message == "" {
		t.Fatalf("expected HTTP 400 fallback error, got %v", err)
	}
	if store.uploadCalls != 0 {
		t.Fatalf("expected 0 upload presign calls on rejected DNI fallback, got %d", store.uploadCalls)
	}
}

func TestAdminIdentityReferenceSerialization(t *testing.T) {
	ref := "RENIEC:ANA FLORES"
	reqDTO := adminIdentityRequestDTO{
		ID:                  uuid.New(),
		Estado:              "pendiente",
		TipoDocumento:       "DNI",
		NumeroDocumento:     "72381920",
		ReferenciaProveedor: &ref,
		Documentos:          []docStatus{},
	}
	driverSummary := adminDriverIdentitySummaryDTO{
		ID:                  uuid.New(),
		Estado:              "pendiente",
		NumeroDocumento:     "72381920",
		ReferenciaProveedor: &ref,
		Documentos:          []docStatus{},
	}
	rawReq, err := json.Marshal(reqDTO)
	if err != nil {
		t.Fatalf("marshal adminIdentityRequestDTO: %v", err)
	}
	rawDrv, err := json.Marshal(driverSummary)
	if err != nil {
		t.Fatalf("marshal adminDriverIdentitySummaryDTO: %v", err)
	}
	if !strings.Contains(string(rawReq), `"referencia_proveedor":"RENIEC:ANA FLORES"`) {
		t.Fatalf("missing referencia_proveedor in %s", string(rawReq))
	}
	if !strings.Contains(string(rawDrv), `"referencia_proveedor":"RENIEC:ANA FLORES"`) {
		t.Fatalf("missing referencia_proveedor in %s", string(rawDrv))
	}
}

type spyAdminNotifier struct {
	mu    sync.Mutex
	calls []providers.AdminNotification
	ch    chan providers.AdminNotification
	err   error
}

func (s *spyAdminNotifier) NotifyAdmin(_ context.Context, msg providers.AdminNotification) error {
	s.mu.Lock()
	s.calls = append(s.calls, msg)
	s.mu.Unlock()
	if s.ch != nil {
		s.ch <- msg
	}
	return s.err
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestNotifyDriverApplicationAsync(t *testing.T) {
	ch := make(chan providers.AdminNotification, 1)
	spy := &spyAdminNotifier{ch: ch}
	svc := NewService(nil, nil, Dependencies{
		AdminNotifier: spy,
		DashboardURL:  "https://panel.byglimp.dev/",
	})

	solicitudID := uuid.MustParse("abcdef12-3456-7890-abcd-ef1234567890")
	applicantID := uuid.New()
	reviewerID := uuid.New()
	svc.notifyDriverApplicationAsync(solicitudID, applicantID, driverRequest{
		Vehiculo: vehicle{
			Placa:  "abc-123",
			Marca:  "Toyota",
			Modelo: "Yaris",
			Color:  "Gris",
		},
	}, driverApplicationMeta{
		ReviewerID:     &reviewerID,
		ReviewerEmail:  "revisor@oneroute.pe",
		ApplicantName:  "Mateo Paredes",
		ApplicantEmail: "mateo@oneroute.pe",
	})

	select {
	case got := <-ch:
		wantRef := "#COND-ABCDEF12"
		if got.ToEmail != "revisor@oneroute.pe" {
			t.Fatalf("ToEmail = %q, want revisor@oneroute.pe", got.ToEmail)
		}
		if len(got.Recipients) != 1 || got.Recipients[0].Email != "revisor@oneroute.pe" {
			t.Fatalf("Recipients = %+v, want revisor@oneroute.pe", got.Recipients)
		}
		if got.EventType != "solicitud_conductor" {
			t.Fatalf("EventType = %q, want solicitud_conductor", got.EventType)
		}
		if got.ReferenceID != wantRef {
			t.Fatalf("ReferenceID = %q, want %s", got.ReferenceID, wantRef)
		}
		if got.ActionURL != "https://panel.byglimp.dev/?tab=driver&id=abcdef12-3456-7890-abcd-ef1234567890" {
			t.Fatalf("ActionURL = %q", got.ActionURL)
		}
		if got.ActionLabel != "Revisar solicitud en el panel" {
			t.Fatalf("ActionLabel = %q", got.ActionLabel)
		}
		if got.OccurredAt.IsZero() {
			t.Fatal("expected non-zero OccurredAt")
		}
		if !strings.Contains(got.Subject, wantRef) || !strings.Contains(got.Subject, "ABC-123") ||
			!strings.Contains(got.Summary, "Mateo Paredes") || !strings.Contains(got.Summary, "mateo@oneroute.pe") ||
			!strings.Contains(got.Summary, "Toyota Yaris") {
			t.Fatalf("unexpected notification content: %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for async driver admin notification")
	}

	// Unassigned request adds scope=unassigned in ActionURL and ErrNoAdminRecipients logs a warning gracefully.
	logBuf := &syncBuffer{}
	warnLogger := slog.New(slog.NewTextHandler(logBuf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	errCh := make(chan providers.AdminNotification, 1)
	errSvc := NewService(nil, nil, Dependencies{
		AdminNotifier: &spyAdminNotifier{ch: errCh, err: providers.ErrNoAdminRecipients},
		DashboardURL:  "https://panel.byglimp.dev",
		Logger:        warnLogger,
	})
	errSvc.notifyDriverApplicationAsync(solicitudID, applicantID, driverRequest{
		Vehiculo: vehicle{Placa: "XYZ-999", Marca: "Kia", Modelo: "Rio", Color: "Negro"},
	}, driverApplicationMeta{})
	select {
	case got := <-errCh:
		if got.ToEmail != "" || len(got.Recipients) != 0 {
			t.Fatalf("expected empty recipients fallback, got ToEmail=%q Recipients=%+v", got.ToEmail, got.Recipients)
		}
		wantURL := "https://panel.byglimp.dev/?tab=driver&id=abcdef12-3456-7890-abcd-ef1234567890&scope=unassigned"
		if got.ActionURL != wantURL {
			t.Fatalf("ActionURL = %q, want %q", got.ActionURL, wantURL)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for async error-path notification")
	}

	// Wait briefly for warning log write after channel receive.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if strings.Contains(logBuf.String(), "no active worker recipients resolved") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(logBuf.String(), "no active worker recipients resolved") {
		t.Fatalf("expected warning log for ErrNoAdminRecipients, got %q", logBuf.String())
	}

	nilSvc := NewService(nil, nil, Dependencies{})
	nilSvc.notifyDriverApplicationAsync(solicitudID, applicantID, driverRequest{}, driverApplicationMeta{})
}

func TestBuildDashboardItemURL(t *testing.T) {
	id := uuid.MustParse("11223344-5566-7788-99aa-bbccddeeff00")
	if got := buildDashboardItemURL("", "driver", id, false); got != "" {
		t.Fatalf("expected empty URL when baseURL is empty, got %q", got)
	}
	if got := buildDashboardItemURL("   ", "identity", id, true); got != "" {
		t.Fatalf("expected empty URL when baseURL is whitespace, got %q", got)
	}
	if got := buildDashboardItemURL("https://panel.byglimp.dev/", "driver", id, false); got != "https://panel.byglimp.dev/?tab=driver&id=11223344-5566-7788-99aa-bbccddeeff00" {
		t.Fatalf("assigned driver URL = %q", got)
	}
	if got := buildDashboardItemURL("https://panel.byglimp.dev", "identity", id, true); got != "https://panel.byglimp.dev/?tab=identity&id=11223344-5566-7788-99aa-bbccddeeff00&scope=unassigned" {
		t.Fatalf("unassigned identity URL = %q", got)
	}
}

func TestResolveNotificationRecipientsSQLStructure(t *testing.T) {
	assignedWant := []string{
		"FROM usuario u",
		"WHERE u.id = $1",
		"u.estado = 'activo'",
		"TRIM(COALESCE(u.correo, '')) <> ''",
	}
	for _, frag := range assignedWant {
		if !strings.Contains(resolveAssignedRecipientSQL, frag) {
			t.Fatalf("resolveAssignedRecipientSQL missing %q", frag)
		}
	}

	activeWant := []string{
		"FROM usuario u",
		"LEFT JOIN empleado_revisor er ON er.usuario_id = u.id",
		"u.estado = 'activo'",
		"TRIM(COALESCE(u.correo, '')) <> ''",
		"NOT (u.id = ANY($2::uuid[]))",
		"EXISTS (",
		"FROM usuario_rol ur",
		"JOIN rol r ON r.id = ur.rol_id",
		"ur.activo = TRUE",
		"r.activo = TRUE",
		"r.codigo = ANY($1::varchar[])",
		"ORDER BY COALESCE(er.disponible, FALSE) DESC",
		"LIMIT 25",
	}
	for _, frag := range activeWant {
		if !strings.Contains(resolveActiveWorkerRecipientsSQL, frag) {
			t.Fatalf("resolveActiveWorkerRecipientsSQL missing %q", frag)
		}
	}
}

type stubReviewerRows struct {
	items []struct {
		id    uuid.UUID
		name  string
		email string
	}
	idx    int
	closed bool
}

func (r *stubReviewerRows) Close()                                       { r.closed = true }
func (r *stubReviewerRows) Err() error                                   { return nil }
func (r *stubReviewerRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *stubReviewerRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *stubReviewerRows) RawValues() [][]byte                          { return nil }
func (r *stubReviewerRows) Values() ([]any, error)                       { return nil, nil }
func (r *stubReviewerRows) Conn() *pgx.Conn                              { return nil }
func (r *stubReviewerRows) Next() bool {
	if r.idx >= len(r.items) {
		return false
	}
	r.idx++
	return true
}
func (r *stubReviewerRows) Scan(dest ...any) error {
	cur := r.items[r.idx-1]
	*(dest[0].(*uuid.UUID)) = cur.id
	*(dest[1].(*string)) = cur.name
	*(dest[2].(*string)) = cur.email
	return nil
}

type stubRecipientDB struct {
	queryRowErr error
	assigned    struct {
		id    uuid.UUID
		name  string
		email string
	}
	rows         *stubReviewerRows
	queryCalls   int
	lastExclude  []uuid.UUID
	lastRoles    []string
	rowQuerySeen bool
}

func (db *stubRecipientDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (db *stubRecipientDB) QueryRow(_ context.Context, _ string, _ ...any) pgx.Row {
	db.rowQuerySeen = true
	if db.queryRowErr != nil {
		return availabilityStubRow{scan: func(...any) error { return db.queryRowErr }}
	}
	return availabilityStubRow{scan: func(dest ...any) error {
		*(dest[0].(*uuid.UUID)) = db.assigned.id
		*(dest[1].(*string)) = db.assigned.name
		*(dest[2].(*string)) = db.assigned.email
		return nil
	}}
}

func (db *stubRecipientDB) Query(_ context.Context, _ string, args ...any) (pgx.Rows, error) {
	db.queryCalls++
	if len(args) >= 2 {
		if roles, ok := args[0].([]string); ok {
			db.lastRoles = roles
		}
		if excl, ok := args[1].([]uuid.UUID); ok {
			db.lastExclude = excl
		}
	}
	return db.rows, nil
}

func TestResolveNotificationRecipientsBehavior(t *testing.T) {
	var nilRepo *Repository
	if got, err := nilRepo.ResolveNotificationRecipients(context.Background(), nil, []string{"admin"}, nil); err != nil || got != nil {
		t.Fatalf("nil repo returned (%v, %v), want (nil, nil)", got, err)
	}

	assignedID := uuid.New()
	dbAssigned := &stubRecipientDB{
		assigned: struct {
			id    uuid.UUID
			name  string
			email string
		}{id: assignedID, name: "Ana Mod", email: "ana@oneroute.pe"},
	}
	got, err := resolveNotificationRecipientsWithRunner(context.Background(), dbAssigned, &assignedID, []string{"moderador", "admin"}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !dbAssigned.rowQuerySeen || dbAssigned.queryCalls != 0 {
		t.Fatalf("expected assigned QueryRow only, got rowSeen=%v queryCalls=%d", dbAssigned.rowQuerySeen, dbAssigned.queryCalls)
	}
	if len(got) != 1 || got[0].UserID != assignedID || got[0].Email != "ana@oneroute.pe" {
		t.Fatalf("unexpected assigned recipient: %+v", got)
	}

	// When assigned reviewer is missing/inactive/no email (pgx.ErrNoRows), fall back to active workers.
	w1 := uuid.New()
	w2 := uuid.New()
	dbFallback := &stubRecipientDB{
		queryRowErr: pgx.ErrNoRows,
		rows: &stubReviewerRows{
			items: []struct {
				id    uuid.UUID
				name  string
				email string
			}{
				{id: w1, name: "Luis Mod", email: "luis@oneroute.pe"},
				{id: w2, name: "Sofia Admin", email: "sofia@oneroute.pe"},
			},
		},
	}
	gotFallback, err := resolveNotificationRecipientsWithRunner(context.Background(), dbFallback, &assignedID, []string{"moderador", "admin"}, nil)
	if err != nil {
		t.Fatalf("unexpected fallback error: %v", err)
	}
	if dbFallback.queryCalls != 1 || dbFallback.lastExclude == nil || len(dbFallback.lastExclude) != 0 {
		t.Fatalf("expected non-nil empty exclude slice passed to Query, got calls=%d exclude=%#v", dbFallback.queryCalls, dbFallback.lastExclude)
	}
	if len(gotFallback) != 2 || gotFallback[0].Email != "luis@oneroute.pe" || gotFallback[1].Email != "sofia@oneroute.pe" {
		t.Fatalf("unexpected fallback contacts: %+v", gotFallback)
	}
}

func TestNotifyIdentityVerificationAsync(t *testing.T) {
	ch := make(chan providers.AdminNotification, 1)
	spy := &spyAdminNotifier{ch: ch}
	svc := NewService(nil, nil, Dependencies{
		AdminNotifier: spy,
		DashboardURL:  "https://panel.byglimp.dev",
	})

	verifID := uuid.MustParse("deadbeef-1234-5678-90ab-cdef12345678")
	applicantID := uuid.New()
	createdAt := time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC)

	svc.notifyIdentityVerificationAsync(verifID, applicantID, "72381920", &providers.IdentityVerificationResult{
		Provider:  "manual_review",
		Reference: "MANUAL-REF-1",
		Status:    "en_revision",
	}, verificationMeta{
		ReviewerID:     nil,
		ApplicantName:  "Lucia Quispe",
		ApplicantEmail: "lucia@oneroute.pe",
		CreatedAt:      createdAt,
	})

	select {
	case got := <-ch:
		wantRef := "#DNI-DEADBEEF"
		if got.EventType != "verificacion_identidad" {
			t.Fatalf("EventType = %q, want verificacion_identidad", got.EventType)
		}
		if got.ReferenceID != wantRef {
			t.Fatalf("ReferenceID = %q, want %s", got.ReferenceID, wantRef)
		}
		if !got.OccurredAt.Equal(createdAt) {
			t.Fatalf("OccurredAt = %v, want %v", got.OccurredAt, createdAt)
		}
		wantURL := "https://panel.byglimp.dev/?tab=identity&id=deadbeef-1234-5678-90ab-cdef12345678&scope=unassigned"
		if got.ActionURL != wantURL {
			t.Fatalf("ActionURL = %q, want %q", got.ActionURL, wantURL)
		}
		if got.ActionLabel != "Revisar verificacion DNI en el panel" {
			t.Fatalf("ActionLabel = %q", got.ActionLabel)
		}
		if !strings.Contains(got.Subject, wantRef) || !strings.Contains(got.Summary, "Lucia Quispe") ||
			!strings.Contains(got.Summary, "lucia@oneroute.pe") || !strings.Contains(got.Summary, "72381920") {
			t.Fatalf("unexpected notification content: %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for async identity admin notification")
	}
}
