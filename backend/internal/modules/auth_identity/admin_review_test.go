package authidentity

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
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
	for _, path := range []string{"/api/v1/admin/summary", "/api/v1/admin/availability", "/api/v1/admin/reviewers", "/api/v1/admin/identity/requests", "/api/v1/admin/driver/requests"} {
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
