package messagingsafetysupport

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/go-chi/chi/v5"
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
