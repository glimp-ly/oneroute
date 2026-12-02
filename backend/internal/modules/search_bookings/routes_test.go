package searchbookings

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
)

func TestRegisterRoutesMountsAllModule3Endpoints(t *testing.T) {
	h := NewHandler(NewService(nil, Dependencies{}))
	r := chi.NewRouter()
	r.Route("/api/v1", func(api chi.Router) {
		h.RegisterRoutes(api, nil)
	})

	const sampleID = "11111111-1111-1111-1111-111111111111"
	cases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/trips/search", ""},
		{http.MethodGet, "/api/v1/trips/" + sampleID, ""},
		{http.MethodPost, "/api/v1/trips/" + sampleID + "/quote", `{"recogida":{"lat":-12.1,"lng":-77.0},"destino":{"lat":-12.09,"lng":-77.03},"asientos":1}`},
		{http.MethodPost, "/api/v1/trips/" + sampleID + "/requests", `{"recogida":{"lat":-12.1,"lng":-77.0},"destino":{"lat":-12.09,"lng":-77.03},"asientos":1}`},
		{http.MethodDelete, "/api/v1/requests/" + sampleID, ""},
		{http.MethodPost, "/api/v1/reservations/" + sampleID + "/confirm", ""},
		{http.MethodGet, "/api/v1/reservations/mine", ""},
		{http.MethodPost, "/api/v1/reservations/" + sampleID + "/modify-pickup", `{"punto":{"lat":-12.1,"lng":-77.0}}`},
		{http.MethodPost, "/api/v1/reservations/" + sampleID + "/modify-destination", `{"punto":{"lat":-12.09,"lng":-77.03}}`},
		{http.MethodPost, "/api/v1/reservations/" + sampleID + "/modify-seats", `{"asientos":2}`},
	}

	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code == http.StatusNotFound || rec.Code == http.StatusMethodNotAllowed {
				t.Fatalf("%s %s returned %d (not mounted)", tc.method, tc.path, rec.Code)
			}
		})
	}
}

func TestRegisterRoutesEnforcesAuthOnProtectedEndpoints(t *testing.T) {
	h := NewHandler(NewService(nil, Dependencies{}))
	mw := auth.NewMiddleware(nil, nil)
	r := chi.NewRouter()
	r.Route("/api/v1", func(api chi.Router) {
		h.RegisterRoutes(api, mw)
	})

	const sampleID = "11111111-1111-1111-1111-111111111111"

	publicCases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/trips/search"},
		{http.MethodGet, "/api/v1/trips/" + sampleID},
	}
	for _, tc := range publicCases {
		t.Run("public_"+tc.method+"_"+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code == http.StatusUnauthorized || rec.Code == http.StatusForbidden || rec.Code == http.StatusNotFound || rec.Code == http.StatusMethodNotAllowed {
				t.Fatalf("public route %s %s blocked with %d", tc.method, tc.path, rec.Code)
			}
		})
	}

	protectedCases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/trips/" + sampleID + "/quote", `{"recogida":{"lat":-12.1,"lng":-77.0},"destino":{"lat":-12.09,"lng":-77.03},"asientos":1}`},
		{http.MethodPost, "/api/v1/trips/" + sampleID + "/requests", `{"recogida":{"lat":-12.1,"lng":-77.0},"destino":{"lat":-12.09,"lng":-77.03},"asientos":1}`},
		{http.MethodDelete, "/api/v1/requests/" + sampleID, ""},
		{http.MethodPost, "/api/v1/reservations/" + sampleID + "/confirm", ""},
		{http.MethodGet, "/api/v1/reservations/mine", ""},
		{http.MethodPost, "/api/v1/reservations/" + sampleID + "/modify-pickup", `{"punto":{"lat":-12.1,"lng":-77.0}}`},
		{http.MethodPost, "/api/v1/reservations/" + sampleID + "/modify-destination", `{"punto":{"lat":-12.09,"lng":-77.03}}`},
		{http.MethodPost, "/api/v1/reservations/" + sampleID + "/modify-seats", `{"asientos":2}`},
	}
	for _, tc := range protectedCases {
		t.Run("protected_"+tc.method+"_"+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("protected route %s %s returned %d, want 401", tc.method, tc.path, rec.Code)
			}
		})
	}
}
