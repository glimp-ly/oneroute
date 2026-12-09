package main

import (
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
)

func internalAPIPort(value string, publicPort int) (int, error) {
	if value == "" {
		return 0, nil
	}
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 || port == publicPort {
		return 0, fmt.Errorf("INTERNAL_API_PORT debe ser un puerto válido distinto de APP_PORT")
	}
	return port, nil
}

func newHTTPServer(port int, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              fmt.Sprintf(":%d", port),
		Handler:           handler,
		ReadHeaderTimeout: defaultReadHeaderTimeout,
		IdleTimeout:       defaultIdleTimeout,
		MaxHeaderBytes:    defaultMaxHeaderBytes,
	}
}

func isInternalAPIPath(requestPath string) bool {
	for _, prefix := range []string{"/api/v1/admin", "/api/v1/internal"} {
		if requestPath == prefix || strings.HasPrefix(requestPath, prefix+"/") {
			return true
		}
	}
	return false
}

func publicAPIHandler(router http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isInternalAPIPath(r.URL.Path) || isInternalAPIPath(path.Clean(r.URL.Path)) {
			http.NotFound(w, r)
			return
		}
		router.ServeHTTP(w, r)
	})
}

func internalAPIHandler(router http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/livez", "/api/v1/auth/login", "/api/v1/auth/refresh", "/api/v1/auth/logout":
			router.ServeHTTP(w, r)
		default:
			if !isInternalAPIPath(r.URL.Path) {
				http.NotFound(w, r)
				return
			}
			router.ServeHTTP(w, r)
		}
	})
}
