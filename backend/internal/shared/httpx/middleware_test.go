package httpx_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

func TestIPKeyFunc_TrustedProxyVsSpoof(t *testing.T) {
	cases := []struct {
		name       string
		remoteAddr string
		xff        string
		xRealIP    string
		want       string
	}{
		{
			name:       "public remote addr ignores spoofed XFF and X-Real-IP",
			remoteAddr: "203.0.113.45:54321",
			xff:        "198.51.100.10, 10.0.0.1",
			xRealIP:    "198.51.100.20",
			want:       "203.0.113.45",
		},
		{
			name:       "loopback IPv4 trusts XFF first IP",
			remoteAddr: "127.0.0.1:4444",
			xff:        "190.12.34.56, 127.0.0.1",
			xRealIP:    "190.12.34.99",
			want:       "190.12.34.56",
		},
		{
			name:       "loopback IPv6 trusts X-Real-IP when XFF absent",
			remoteAddr: "[::1]:4444",
			xRealIP:    "190.12.34.77",
			want:       "190.12.34.77",
		},
		{
			name:       "RFC1918 10/8 trusts XFF",
			remoteAddr: "10.0.2.15:8080",
			xff:        "181.65.10.20",
			want:       "181.65.10.20",
		},
		{
			name:       "Docker bridge 172.16/12 trusts XFF",
			remoteAddr: "172.18.0.2:5555",
			xff:        "181.65.10.30",
			want:       "181.65.10.30",
		},
		{
			name:       "RFC1918 192.168/16 trusts X-Real-IP",
			remoteAddr: "192.168.1.5:1234",
			xRealIP:    "181.65.10.40",
			want:       "181.65.10.40",
		},
		{
			name:       "trusted proxy falls back to remote host when headers absent",
			remoteAddr: "127.0.0.1:9999",
			want:       "127.0.0.1",
		},
		{
			name:       "empty remote addr returns unknown",
			remoteAddr: "",
			xff:        "1.2.3.4",
			want:       "unknown",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.remoteAddr
			if tc.xff != "" {
				req.Header.Set("X-Forwarded-For", tc.xff)
			}
			if tc.xRealIP != "" {
				req.Header.Set("X-Real-IP", tc.xRealIP)
			}
			if got := httpx.IPKeyFunc(req); got != tc.want {
				t.Fatalf("IPKeyFunc() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGzipMiddleware(t *testing.T) {
	t.Run("compresses JSON response, adds Vary, removes Content-Length", func(t *testing.T) {
		payload := strings.Repeat(`{"ok":true,"city":"Lima"}`, 32)
		h := httpx.Gzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Length", "9999")
			w.Header().Add("Vary", "Origin")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(payload))
		}))

		req := httptest.NewRequest(http.MethodGet, "/api/v1/trips", nil)
		req.Header.Set("Accept-Encoding", "gzip, deflate")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}
		if got := rec.Header().Get("Content-Length"); got != "" {
			t.Fatalf("Content-Length = %q, want empty", got)
		}
		vary := strings.Join(rec.Header().Values("Vary"), ",")
		if !strings.Contains(vary, "Origin") || !strings.Contains(vary, "Accept-Encoding") {
			t.Fatalf("Vary = %q, want Origin and Accept-Encoding", vary)
		}

		gr, err := gzip.NewReader(rec.Body)
		if err != nil {
			t.Fatalf("gzip.NewReader: %v", err)
		}
		defer gr.Close()
		decompressed, err := io.ReadAll(gr)
		if err != nil {
			t.Fatalf("read gunzipped body: %v", err)
		}
		if string(decompressed) != payload {
			t.Fatalf("decompressed mismatch: got len=%d, want len=%d", len(decompressed), len(payload))
		}
	})

	t.Run("skips when client does not accept gzip or q=0", func(t *testing.T) {
		h := httpx.Gzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("plain"))
		}))

		for _, ae := range []string{"", "deflate", "gzip;q=0"} {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if ae != "" {
				req.Header.Set("Accept-Encoding", ae)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Header().Get("Content-Encoding") != "" {
				t.Fatalf("AE=%q: expected no Content-Encoding, got %q", ae, rec.Header().Get("Content-Encoding"))
			}
			if rec.Body.String() != "plain" {
				t.Fatalf("AE=%q: body = %q, want plain", ae, rec.Body.String())
			}
		}
	})

	t.Run("skips HEAD, WebSocket Upgrade, 204, 304, and pre-encoded responses", func(t *testing.T) {
		cases := []struct {
			name   string
			method string
			header http.Header
			code   int
			enc    string
		}{
			{"HEAD", http.MethodHead, nil, http.StatusOK, ""},
			{"WebSocket Upgrade", http.MethodGet, http.Header{"Connection": []string{"Upgrade"}, "Upgrade": []string{"websocket"}}, http.StatusSwitchingProtocols, ""},
			{"204 No Content", http.MethodGet, nil, http.StatusNoContent, ""},
			{"304 Not Modified", http.MethodGet, nil, http.StatusNotModified, ""},
			{"Already br encoded", http.MethodGet, nil, http.StatusOK, "br"},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				h := httpx.Gzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if tc.enc != "" {
						w.Header().Set("Content-Encoding", tc.enc)
					}
					w.WriteHeader(tc.code)
					if tc.code == http.StatusOK && tc.method != http.MethodHead {
						_, _ = w.Write([]byte("pre-encoded-bytes"))
					}
				}))

				req := httptest.NewRequest(tc.method, "/", nil)
				req.Header.Set("Accept-Encoding", "gzip")
				for k, vals := range tc.header {
					for _, v := range vals {
						req.Header.Add(k, v)
					}
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)

				if got := rec.Header().Get("Content-Encoding"); got != tc.enc {
					t.Fatalf("Content-Encoding = %q, want %q", got, tc.enc)
				}
				if tc.code == http.StatusNoContent || tc.code == http.StatusNotModified {
					if rec.Body.Len() != 0 {
						t.Fatalf("expected empty body for status %d, got %d bytes", tc.code, rec.Body.Len())
					}
				}
			})
		}
	})

	t.Run("supports Flush and Unwrap", func(t *testing.T) {
		var flushed bool
		h := httpx.Gzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("chunk"))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
				flushed = true
			}
		}))

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if !flushed || !rec.Flushed {
			t.Fatalf("expected Flush to propagate (flushed=%v rec.Flushed=%v)", flushed, rec.Flushed)
		}
	})
}

func TestLimitRequestBody(t *testing.T) {
	t.Run("rejects request exceeding limit with 413 in DecodeJSON", func(t *testing.T) {
		h := httpx.LimitRequestBody(64)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				Text string `json:"text"`
			}
			if err := httpx.DecodeJSON(r, &payload); err != nil {
				httpx.WriteError(w, err)
				return
			}
			httpx.WriteJSON(w, http.StatusOK, payload, nil)
		}))

		oversized := `{"text":"` + strings.Repeat("a", 80) + `"}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/test", strings.NewReader(oversized))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusRequestEntityTooLarge, rec.Body.String())
		}

		var env struct {
			Success bool             `json:"success"`
			Error   *httpx.ErrorBody `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal error envelope: %v", err)
		}
		if env.Success || env.Error == nil || env.Error.Code != "PAYLOAD_TOO_LARGE" {
			t.Fatalf("expected PAYLOAD_TOO_LARGE error envelope, got %+v", env)
		}
	})

	t.Run("allows request within limit", func(t *testing.T) {
		h := httpx.LimitRequestBody(64)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				Text string `json:"text"`
			}
			if err := httpx.DecodeJSON(r, &payload); err != nil {
				httpx.WriteError(w, err)
				return
			}
			httpx.WriteJSON(w, http.StatusOK, payload, nil)
		}))

		req := httptest.NewRequest(http.MethodPost, "/api/v1/test", strings.NewReader(`{"text":"lima"}`))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("defaults to 1 MiB when maxBytes <= 0 and ignores nil body", func(t *testing.T) {
		h := httpx.LimitRequestBody(0)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body == nil {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			var payload struct {
				Text string `json:"text"`
			}
			if err := httpx.DecodeJSON(r, &payload, httpx.WithMaxBytes(2<<20)); err != nil {
				httpx.WriteError(w, err)
				return
			}
			httpx.WriteJSON(w, http.StatusOK, payload, nil)
		}))

		nilReq := httptest.NewRequest(http.MethodGet, "/api/v1/test", nil)
		nilReq.Body = nil
		nilRec := httptest.NewRecorder()
		h.ServeHTTP(nilRec, nilReq)
		if nilRec.Code != http.StatusNoContent {
			t.Fatalf("nil body status = %d, want 204", nilRec.Code)
		}

		oversized := `{"text":"` + strings.Repeat("x", (1<<20)+32) + `"}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/test", strings.NewReader(oversized))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("default limit status = %d, want %d", rec.Code, http.StatusRequestEntityTooLarge)
		}
	})
}

func TestRecoverer_ReusesResponseRecorder(t *testing.T) {
	t.Run("does not nest a second responseRecorder under StructuredLogger", func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&buf, nil))

		origRec := httptest.NewRecorder()
		h := httpx.StructuredLogger(logger)(httpx.Recoverer(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			unwrapper, ok := w.(interface{ Unwrap() http.ResponseWriter })
			if !ok {
				t.Fatalf("expected ResponseWriter to implement Unwrap(), got %T", w)
			}
			if unwrapper.Unwrap() != origRec {
				t.Fatalf("expected single responseRecorder wrapping origRec directly, got %T", unwrapper.Unwrap())
			}
			panic("boom before headers")
		})))

		req := httptest.NewRequest(http.MethodGet, "/api/v1/panic", nil)
		h.ServeHTTP(origRec, req)

		if origRec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500", origRec.Code)
		}

		var env struct {
			Success bool             `json:"success"`
			Error   *httpx.ErrorBody `json:"error"`
		}
		if err := json.Unmarshal(origRec.Body.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal 500 envelope: %v", err)
		}
		if env.Success || env.Error == nil || env.Error.Code != "INTERNAL_ERROR" {
			t.Fatalf("expected INTERNAL_ERROR envelope, got %+v", env)
		}

		logs := buf.String()
		if !strings.Contains(logs, `"msg":"panic_recovered"`) {
			t.Fatalf("expected panic_recovered log, got %s", logs)
		}
		if !strings.Contains(logs, `"msg":"http_request"`) || !strings.Contains(logs, `"status":500`) {
			t.Fatalf("expected StructuredLogger status=500 log, got %s", logs)
		}
	})

	t.Run("does not overwrite headers if panic happens after WriteHeader", func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&buf, nil))

		origRec := httptest.NewRecorder()
		h := httpx.StructuredLogger(logger)(httpx.Recoverer(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte("partial"))
			panic("boom after headers")
		})))

		req := httptest.NewRequest(http.MethodPost, "/api/v1/partial", nil)
		h.ServeHTTP(origRec, req)

		if origRec.Code != http.StatusAccepted {
			t.Fatalf("status = %d, want 202", origRec.Code)
		}
		if origRec.Body.String() != "partial" {
			t.Fatalf("body = %q, want partial", origRec.Body.String())
		}
	})

	t.Run("works standalone without StructuredLogger", func(t *testing.T) {
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		h := httpx.Recoverer(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			panic("standalone boom")
		}))

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/standalone", nil))
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500", rec.Code)
		}
	})
}

func TestStructuredLogger_LivezSilencesInfoOnly(t *testing.T) {
	t.Run("omits INFO log on /livez 200", func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))

		h := httpx.StructuredLogger(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/livez", nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if buf.Len() != 0 {
			t.Fatalf("expected no log output for /livez 200, got %s", buf.String())
		}
	})

	t.Run("logs WARN and ERROR on /livez >= 400 and INFO on normal routes", func(t *testing.T) {
		cases := []struct {
			name      string
			path      string
			status    int
			wantLevel string
		}{
			{name: "livez 400 logs WARN", path: "/livez", status: http.StatusBadRequest, wantLevel: "WARN"},
			{name: "livez 503 logs ERROR", path: "/livez", status: http.StatusServiceUnavailable, wantLevel: "ERROR"},
			{name: "normal route 200 logs INFO", path: "/api/v1/trips", status: http.StatusOK, wantLevel: "INFO"},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var buf bytes.Buffer
				logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))

				h := httpx.StructuredLogger(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(tc.status)
				}))

				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))

				var entry map[string]any
				if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
					t.Fatalf("expected JSON log line, got %q (err=%v)", buf.String(), err)
				}
				if gotLevel, _ := entry["level"].(string); gotLevel != tc.wantLevel {
					t.Fatalf("level = %q, want %q (entry=%v)", gotLevel, tc.wantLevel, entry)
				}
				if gotPath, _ := entry["path"].(string); gotPath != tc.path {
					t.Fatalf("path = %q, want %q", gotPath, tc.path)
				}
			})
		}
	})
}
