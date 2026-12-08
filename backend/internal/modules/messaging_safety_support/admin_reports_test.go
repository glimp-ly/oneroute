package messagingsafetysupport

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestNormalizeReportStatusFilter(t *testing.T) {
	cases := []struct {
		raw     string
		wantLen int
		wantErr bool
	}{
		{"", 3, false},
		{"pendiente", 3, false},
		{"en_revision", 1, false},
		{"esperando_descargo", 1, false},
		{"resuelto", 1, false},
		{"resueltos", 2, false},
		{"todos", 5, false},
		{"otro", 0, true},
	}
	for _, tc := range cases {
		got, err := normalizeReportStatusFilter(tc.raw)
		if (err != nil) != tc.wantErr {
			t.Fatalf("normalizeReportStatusFilter(%q) err=%v, wantErr=%v", tc.raw, err, tc.wantErr)
		}
		if !tc.wantErr && len(got) != tc.wantLen {
			t.Fatalf("normalizeReportStatusFilter(%q) len=%d, want %d", tc.raw, len(got), tc.wantLen)
		}
	}
}

func TestNormalizeReportScope(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		want    string
		wantErr bool
	}{
		{"", "mine", false},
		{"mine", "mine", false},
		{"unassigned", "unassigned", false},
		{"all", "all", false},
		{"invalid", "", true},
	} {
		got, err := normalizeReportScope(tc.raw)
		if (err != nil) != tc.wantErr {
			t.Fatalf("normalizeReportScope(%q) err=%v, wantErr=%v", tc.raw, err, tc.wantErr)
		}
		if !tc.wantErr && got != tc.want {
			t.Fatalf("normalizeReportScope(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestValidateAdminReviewReportReq(t *testing.T) {
	if _, err := validateAdminReviewReportReq(AdminReviewReportReq{Estado: "resuelto"}); err == nil {
		t.Fatal("expected error when resolving without conclusion")
	}
	if _, err := validateAdminReviewReportReq(AdminReviewReportReq{Estado: "archivado", Conclusion: "  "}); err == nil {
		t.Fatal("expected error when archiving without conclusion")
	}
	got, err := validateAdminReviewReportReq(AdminReviewReportReq{Estado: "resuelto", Conclusion: "Validado con evidencia."})
	if err != nil || got != "resuelto" {
		t.Fatalf("expected valid resuelto review, got (%q, %v)", got, err)
	}
	if _, err := validateAdminReviewReportReq(AdminReviewReportReq{Estado: "recibido"}); err == nil {
		t.Fatal("expected error for invalid target state")
	}
}

func TestAdminReportsRoutesRequireAuth(t *testing.T) {
	r := chi.NewRouter()
	h := NewHandler(NewService(NewRepository(nil), nil, nil, nil, nil))
	r.Route("/api/v1", func(api chi.Router) {
		RegisterRoutes(api, h, auth.NewMiddleware(nil, nil))
	})
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/admin/reports"},
		{http.MethodGet, "/api/v1/admin/reports/123/documents"},
		{http.MethodPost, "/api/v1/admin/reports/123/review"},
		{http.MethodPatch, "/api/v1/admin/reports/123/assign"},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s returned %d, want 401", tc.method, tc.path, w.Code)
		}
	}
}

type spyReportDownloadStorage struct {
	downloadKeys []string
}

func (s *spyReportDownloadStorage) UploadPublic(context.Context, string, io.Reader, int64, string) (string, error) {
	return "", nil
}
func (s *spyReportDownloadStorage) UploadPrivate(context.Context, string, io.Reader, int64, string) (string, error) {
	return "", nil
}
func (s *spyReportDownloadStorage) PresignedGetURL(context.Context, string, time.Duration) (string, error) {
	return "", nil
}
func (s *spyReportDownloadStorage) Delete(context.Context, string, string) error { return nil }
func (s *spyReportDownloadStorage) HealthCheck(context.Context) error             { return nil }
func (s *spyReportDownloadStorage) GeneratePresignedUploadURL(context.Context, storage.PresignedUploadRequest) (*storage.PresignedUploadResult, error) {
	return nil, nil
}
func (s *spyReportDownloadStorage) GeneratePresignedDownloadURL(_ context.Context, key, filename string, _ time.Duration) (string, error) {
	s.downloadKeys = append(s.downloadKeys, key)
	return "https://download.example.invalid/" + filename, nil
}
func (s *spyReportDownloadStorage) BuildPublicURL(string) (string, error) { return "", nil }

type spyReportInlineStorage struct {
	spyReportDownloadStorage
	inlineKeys []string
	inlineErr  error
}

func (s *spyReportInlineStorage) GeneratePresignedInlineURL(_ context.Context, key, filename string, _ time.Duration) (string, error) {
	s.inlineKeys = append(s.inlineKeys, key)
	if s.inlineErr != nil {
		return "", s.inlineErr
	}
	return "https://inline.example.invalid/" + filename, nil
}

type fakeAdminReportsReader struct {
	listItems []AdminReportDTO
	docs      *AdminReportDocumentsDTO
	err       error
}

func (f *fakeAdminReportsReader) listAdminReports(context.Context, []string, string, uuid.UUID) ([]AdminReportDTO, error) {
	return f.listItems, f.err
}

func (f *fakeAdminReportsReader) getAdminReportDocuments(context.Context, uuid.UUID, uuid.UUID) (*AdminReportDocumentsDTO, error) {
	return f.docs, f.err
}

func TestListAdminReportsClearsKeysWithoutPresigning(t *testing.T) {
	spy := &spyReportInlineStorage{}
	svc := NewService(nil, nil, nil, nil, nil)
	svc.SetStorage(spy)

	evID1 := uuid.New()
	evID2 := uuid.New()
	defID := uuid.New()
	tipo := "image/jpeg"
	reader := &fakeAdminReportsReader{
		listItems: []AdminReportDTO{
			{
				ID: uuid.New(),
				Evidencias: []AdminReportEvidenceDTO{
					{ID: evID1, Archivo: "safety/reporte/u1/ev1.jpg", TipoArchivo: &tipo},
					{ID: evID2, Archivo: "safety/reporte/u1/ev2.pdf"},
				},
				Descargos: []AdminReportDefenseDTO{
					{ID: defID, Mensaje: "descargo", Evidencias: []string{"safety/descargo/u2/d1.png"}},
				},
			},
		},
	}

	items, err := svc.listAdminReportsWithReader(context.Background(), reader, []string{"recibido"}, "mine", uuid.New())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(spy.inlineKeys) != 0 || len(spy.downloadKeys) != 0 {
		t.Fatalf("listAdminReports must not sign URLs, got inline=%v download=%v", spy.inlineKeys, spy.downloadKeys)
	}
	if len(items) != 1 || len(items[0].Evidencias) != 2 || len(items[0].Descargos) != 1 || len(items[0].Descargos[0].Evidencias) != 1 {
		t.Fatalf("expected slice lengths and metadata preserved, got %+v", items)
	}
	if items[0].Evidencias[0].ID != evID1 || items[0].Evidencias[0].TipoArchivo == nil || *items[0].Evidencias[0].TipoArchivo != tipo {
		t.Fatalf("expected evidence metadata preserved, got %+v", items[0].Evidencias[0])
	}
	if items[0].Evidencias[0].Archivo != "" || items[0].Evidencias[1].Archivo != "" || items[0].Descargos[0].Evidencias[0] != "" {
		t.Fatalf("expected all file keys cleared in listAdminReports, got %+v", items[0])
	}
}

func TestGetAdminReportDocumentsSignsOnDemandWithInlineAndFallback(t *testing.T) {
	t.Run("prefers InlinePresignedStorage when available", func(t *testing.T) {
		spy := &spyReportInlineStorage{}
		svc := NewService(nil, nil, nil, nil, nil)
		svc.SetStorage(spy)

		reader := &fakeAdminReportsReader{
			docs: &AdminReportDocumentsDTO{
				Evidencias: []AdminReportEvidenceDTO{
					{ID: uuid.New(), Archivo: "safety/reporte/u1/ev1.pdf"},
				},
				Descargos: []AdminReportDefenseDTO{
					{ID: uuid.New(), Evidencias: []string{"safety/descargo/u2/d1.png", "https://already.example/x.jpg"}},
				},
			},
		}

		got, err := svc.getAdminReportDocumentsWithReader(context.Background(), reader, uuid.New(), uuid.New())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(spy.inlineKeys) != 2 || len(spy.downloadKeys) != 0 {
			t.Fatalf("expected 2 inline signs and 0 download signs, got inline=%v download=%v", spy.inlineKeys, spy.downloadKeys)
		}
		if !strings.HasPrefix(got.Evidencias[0].Archivo, "https://inline.example.invalid/") {
			t.Fatalf("unexpected evidence url %q", got.Evidencias[0].Archivo)
		}
		if !strings.HasPrefix(got.Descargos[0].Evidencias[0], "https://inline.example.invalid/") {
			t.Fatalf("unexpected defense url %q", got.Descargos[0].Evidencias[0])
		}
		if got.Descargos[0].Evidencias[1] != "https://already.example/x.jpg" {
			t.Fatalf("expected remote URL untouched, got %q", got.Descargos[0].Evidencias[1])
		}
	})

	t.Run("falls back to presignDownloadKey when InlinePresignedStorage is absent", func(t *testing.T) {
		spy := &spyReportDownloadStorage{}
		svc := NewService(nil, nil, nil, nil, nil)
		svc.SetStorage(spy)

		reader := &fakeAdminReportsReader{
			docs: &AdminReportDocumentsDTO{
				Evidencias: []AdminReportEvidenceDTO{
					{ID: uuid.New(), Archivo: "safety/reporte/u1/ev1.jpg"},
				},
				Descargos: []AdminReportDefenseDTO{
					{ID: uuid.New(), Evidencias: []string{"safety/descargo/u2/d1.pdf"}},
				},
			},
		}

		got, err := svc.getAdminReportDocumentsWithReader(context.Background(), reader, uuid.New(), uuid.New())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(spy.downloadKeys) != 2 {
			t.Fatalf("expected 2 fallback download signs, got %v", spy.downloadKeys)
		}
		if !strings.HasPrefix(got.Evidencias[0].Archivo, "https://download.example.invalid/") ||
			!strings.HasPrefix(got.Descargos[0].Evidencias[0], "https://download.example.invalid/") {
			t.Fatalf("expected fallback signed URLs, got %+v", got)
		}
	})

	t.Run("clears private keys when storage is nil and propagates 404/403", func(t *testing.T) {
		svc := NewService(nil, nil, nil, nil, nil)
		reader := &fakeAdminReportsReader{
			docs: &AdminReportDocumentsDTO{
				Evidencias: []AdminReportEvidenceDTO{{ID: uuid.New(), Archivo: "safety/reporte/u1/ev1.jpg"}},
				Descargos:  nil,
			},
		}
		got, err := svc.getAdminReportDocumentsWithReader(context.Background(), reader, uuid.New(), uuid.New())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Descargos == nil || len(got.Descargos) != 0 {
			t.Fatalf("expected non-nil empty Descargos, got %#v", got.Descargos)
		}
		if got.Evidencias[0].Archivo != "" {
			t.Fatalf("expected raw key cleared without storage, got %q", got.Evidencias[0].Archivo)
		}

		notFoundReader := &fakeAdminReportsReader{err: httpx.NotFound("El reporte no existe.")}
		if _, err := svc.getAdminReportDocumentsWithReader(context.Background(), notFoundReader, uuid.New(), uuid.New()); err == nil {
			t.Fatal("expected 404 propagated")
		}
	})
}

type fakeReportsAuthRow struct {
	val bool
}

func (r fakeReportsAuthRow) Scan(dest ...any) error {
	if len(dest) > 0 {
		if b, ok := dest[0].(*bool); ok {
			*b = r.val
		}
	}
	return nil
}

type fakeReportsAuthDB struct {
	roles []string
}

func (db *fakeReportsAuthDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}
func (db *fakeReportsAuthDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, nil
}
func (db *fakeReportsAuthDB) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	if strings.Contains(sql, "FROM usuario_rol") && len(args) >= 2 {
		if required, ok := args[1].([]string); ok {
			for _, role := range db.roles {
				if slices.Contains(required, role) {
					return fakeReportsAuthRow{val: true}
				}
			}
			return fakeReportsAuthRow{val: false}
		}
	}
	return fakeReportsAuthRow{val: true}
}

func TestAdminGetReportDocumentsRouteEnforcesRoles(t *testing.T) {
	mgr, err := auth.NewManager("test-secret-for-unit-tests-32-bytes", "test-refresh-secret-for-tests-32b", 5*time.Minute, time.Hour)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	uid := uuid.New()
	sid := uuid.New()

	t.Run("rejects pasajero with 403", func(t *testing.T) {
		token, err := mgr.GenerateAccessToken(uid, sid, []string{"pasajero"}, true, false)
		if err != nil {
			t.Fatalf("GenerateAccessToken: %v", err)
		}
		r := chi.NewRouter()
		h := NewHandler(NewService(NewRepository(nil), nil, nil, nil, nil))
		r.Route("/api/v1", func(api chi.Router) {
			RegisterRoutes(api, h, auth.NewMiddleware(mgr, &fakeReportsAuthDB{roles: []string{"pasajero"}}))
		})
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/"+uuid.NewString()+"/documents", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", w.Code)
		}
	})

	for _, role := range []string{"admin", "moderador", "soporte"} {
		t.Run("allows "+role+" past role middleware", func(t *testing.T) {
			token, err := mgr.GenerateAccessToken(uid, sid, []string{role}, true, false)
			if err != nil {
				t.Fatalf("GenerateAccessToken: %v", err)
			}
			r := chi.NewRouter()
			h := NewHandler(NewService(NewRepository(nil), nil, nil, nil, nil))
			r.Route("/api/v1", func(api chi.Router) {
				RegisterRoutes(api, h, auth.NewMiddleware(mgr, &fakeReportsAuthDB{roles: []string{role}}))
			})
			req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/"+uuid.NewString()+"/documents", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != http.StatusServiceUnavailable {
				t.Fatalf("role=%s status = %d, want 503", role, w.Code)
			}
		})
	}
}
