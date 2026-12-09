package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
)

func TestPublicAndInternalAPIHandlers(t *testing.T) {
	router := NewRouter(AppDependencies{Logger: newTestLogger(), AuthMiddleware: auth.NewMiddleware(nil, nil)})
	public := publicAPIHandler(router)
	internal := internalAPIHandler(router)

	for _, test := range []struct {
		name    string
		handler http.Handler
		path    string
		status  int
	}{
		{"public liveness", public, "/livez", http.StatusOK},
		{"mobile session uses public API", public, "/api/v1/me", http.StatusUnauthorized},
		{"public admin hidden", public, "/api/v1/admin/summary", http.StatusNotFound},
		{"encoded admin hidden", public, "/api/v1/%61dmin/summary", http.StatusNotFound},
		{"public service route hidden", public, "/api/v1/internal/status", http.StatusNotFound},
		{"dashboard admin still requires auth", internal, "/api/v1/admin/summary", http.StatusUnauthorized},
		{"dashboard does not mount mobile profile", internal, "/api/v1/me", http.StatusNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, test.path, nil)
			r.Header.Set("X-Forwarded-Host", "oneroute-api:8081")
			w := httptest.NewRecorder()
			test.handler.ServeHTTP(w, r)
			if w.Code != test.status {
				t.Errorf("%s: HTTP %d, esperado %d", test.path, w.Code, test.status)
			}
		})
	}
}
