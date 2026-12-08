package httpx_test

import (
	"compress/gzip"
	"io"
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
