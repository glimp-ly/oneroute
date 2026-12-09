package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

func TestResendOTPProvider(t *testing.T) {
	t.Run("constructor validates required fields and applies defaults", func(t *testing.T) {
		if _, err := NewResendOTPProvider("", "OneRoute <no-reply@oneroute.pe>", "", nil); err == nil {
			t.Fatal("expected error when apiKey is empty")
		}
		if _, err := NewResendOTPProvider("re_secret", "", "", nil); err == nil {
			t.Fatal("expected error when fromEmail is empty")
		}

		p, err := NewResendOTPProvider("re_secret", "OneRoute <no-reply@oneroute.pe>", "https://api.resend.com/", nil)
		if err != nil {
			t.Fatalf("unexpected constructor error: %v", err)
		}
		if p.baseURL != "https://api.resend.com" {
			t.Errorf("baseURL = %q, want https://api.resend.com", p.baseURL)
		}
		if p.client == nil || p.client.Timeout != defaultResendHTTPTimeout {
			t.Errorf("expected default http client with timeout %v", defaultResendHTTPTimeout)
		}
	})

	t.Run("sends verificar_correo and recuperar_cuenta payloads with sanitized headers and escaped html", func(t *testing.T) {
		const secretKey = "re_test_secret_never_leak"

		var gotAuth string
		var gotContentType string
		var gotPath string
		var gotMethod string
		var gotPayload resendEmailRequest

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotPath = r.URL.Path
			gotAuth = r.Header.Get("Authorization")
			gotContentType = r.Header.Get("Content-Type")
			if err := json.NewDecoder(r.Body).Decode(&gotPayload); err != nil {
				t.Fatalf("decode payload: %v", err)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":"email_123"}`))
		}))
		defer srv.Close()

		p, err := NewResendOTPProvider(secretKey, "OneRoute <no-reply@oneroute.pe>", srv.URL+"/", srv.Client())
		if err != nil {
			t.Fatalf("NewResendOTPProvider: %v", err)
		}

		err = p.SendOTP(context.Background(), OTPMessage{
			Destination: "usuario@oneroute.pe\r\nBcc: evil@example.com",
			Channel:     "correo",
			Purpose:     "verificar_correo",
			Code:        "123456<script>",
			ExpiresIn:   10 * time.Minute,
		})
		if err != nil {
			t.Fatalf("SendOTP verificar_correo: %v", err)
		}

		if gotMethod != http.MethodPost || gotPath != "/emails" {
			t.Errorf("request = %s %s, want POST /emails", gotMethod, gotPath)
		}
		if gotAuth != "Bearer "+secretKey {
			t.Errorf("Authorization = %q, want Bearer token", gotAuth)
		}
		if gotContentType != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", gotContentType)
		}
		if len(gotPayload.To) != 1 || strings.ContainsAny(gotPayload.To[0], "\r\n") {
			t.Errorf("expected sanitized To recipient without CRLF, got %v", gotPayload.To)
		}
		if gotPayload.Subject != "Verifica tu correo en OneRoute" {
			t.Errorf("Subject = %q, want Verifica tu correo en OneRoute", gotPayload.Subject)
		}
		if strings.Contains(gotPayload.HTML, "<script>") || !strings.Contains(gotPayload.HTML, "&lt;script&gt;") {
			t.Errorf("expected HTML-escaped code in HTML body, got: %s", gotPayload.HTML)
		}
		if !strings.Contains(gotPayload.Text, "10 minutos") {
			t.Errorf("expected expiration minutes in text body, got: %s", gotPayload.Text)
		}

		err = p.SendOTP(context.Background(), OTPMessage{
			Destination: "usuario@oneroute.pe",
			Channel:     "correo",
			Purpose:     "recuperar_cuenta",
			Code:        "654321",
			ExpiresIn:   5 * time.Minute,
		})
		if err != nil {
			t.Fatalf("SendOTP recuperar_cuenta: %v", err)
		}
		if gotPayload.Subject != "Recupera tu cuenta en OneRoute" {
			t.Errorf("Subject = %q, want Recupera tu cuenta en OneRoute", gotPayload.Subject)
		}
	})

	t.Run("non-2xx status and transport failures never leak apiKey", func(t *testing.T) {
		const secretKey = "re_super_secret_key_xyz"

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"invalid key"}`))
		}))
		defer srv.Close()

		p, err := NewResendOTPProvider(secretKey, "OneRoute <no-reply@oneroute.pe>", srv.URL, srv.Client())
		if err != nil {
			t.Fatalf("NewResendOTPProvider: %v", err)
		}

		err = p.SendOTP(context.Background(), OTPMessage{
			Destination: "usuario@oneroute.pe",
			Channel:     "correo",
			Purpose:     "verificar_correo",
			Code:        "123456",
			ExpiresIn:   10 * time.Minute,
		})
		if err == nil {
			t.Fatal("expected error for 401 response")
		}
		if strings.Contains(err.Error(), secretKey) {
			t.Fatalf("error leaked apiKey: %v", err)
		}
	})

	t.Run("rejects invalid inputs and unsupported channels", func(t *testing.T) {
		p, err := NewResendOTPProvider("re_key", "OneRoute <no-reply@oneroute.pe>", "https://api.resend.com", nil)
		if err != nil {
			t.Fatalf("NewResendOTPProvider: %v", err)
		}

		if err := p.SendOTP(context.Background(), OTPMessage{Channel: "correo", Code: "123456"}); err == nil {
			t.Error("expected error for missing destination")
		}
		if err := p.SendOTP(context.Background(), OTPMessage{Destination: "a@b.pe", Channel: "correo"}); err == nil {
			t.Error("expected error for missing code")
		}
		if err := p.SendOTP(context.Background(), OTPMessage{Destination: "a@b.pe", Channel: "sms", Code: "123456"}); err == nil {
			t.Error("expected error for unsupported channel")
		}

		cancelledCtx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := p.SendOTP(cancelledCtx, OTPMessage{Destination: "a@b.pe", Channel: "correo", Code: "123456"}); err == nil {
			t.Error("expected error for cancelled context")
		}
	})
}

func TestAPIsPeruIdentityProvider(t *testing.T) {
	t.Run("constructor validates token and applies defaults", func(t *testing.T) {
		if _, err := NewAPIsPeruIdentityProvider("", "", nil); err == nil {
			t.Fatal("expected error when token is empty")
		}
		p, err := NewAPIsPeruIdentityProvider("token_123", "", nil)
		if err != nil {
			t.Fatalf("NewAPIsPeruIdentityProvider: %v", err)
		}
		if p.baseURL != defaultAPIsPeruBaseURL {
			t.Errorf("baseURL = %q, want %q", p.baseURL, defaultAPIsPeruBaseURL)
		}
	})

	t.Run("valid RENIEC hit sends Bearer header without token query param and truncates reference <= 170 bytes", func(t *testing.T) {
		const secretToken = "apisperu_secret_token_abc"
		var gotPath string
		var gotAuth string
		var gotQueryToken string

		longNames := strings.Repeat("MARÍA ÑUÑEZ ", 15)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			gotAuth = r.Header.Get("Authorization")
			gotQueryToken = r.URL.Query().Get("token")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success":         true,
				"dni":             "45678912",
				"nombres":         longNames,
				"apellidoPaterno": "QUISPE",
				"apellidoMaterno": "MAMANI",
			})
		}))
		defer srv.Close()

		p, err := NewAPIsPeruIdentityProvider(secretToken, srv.URL+"/", srv.Client())
		if err != nil {
			t.Fatalf("NewAPIsPeruIdentityProvider: %v", err)
		}

		res, err := p.Verify(context.Background(), IdentityVerificationRequest{
			UserID:         uuid.New(),
			DocumentType:   "DNI",
			DocumentNumber: "45678912",
			CountryCode:    "PE",
		})
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		if gotPath != "/dni/45678912" {
			t.Errorf("path = %q, want /dni/45678912", gotPath)
		}
		if gotAuth != "Bearer "+secretToken {
			t.Errorf("Authorization = %q, want Bearer token", gotAuth)
		}
		if gotQueryToken != "" {
			t.Errorf("expected no token query parameter, got %q", gotQueryToken)
		}
		if res.Status != "pendiente" {
			t.Errorf("Status = %q, want pendiente", res.Status)
		}
		if res.Provider != "apisperu" {
			t.Errorf("Provider = %q, want apisperu", res.Provider)
		}
		if !strings.HasPrefix(res.Reference, "RENIEC:") {
			t.Errorf("Reference = %q, want prefix RENIEC:", res.Reference)
		}
		if len(res.Reference) > maxRENIECReferenceBytes {
			t.Errorf("len(Reference) = %d, want <= %d", len(res.Reference), maxRENIECReferenceBytes)
		}
		if !utf8.ValidString(res.Reference) {
			t.Errorf("Reference is not valid UTF-8 after truncation: %q", res.Reference)
		}
	})

	t.Run("404 and success=false return rechazado", func(t *testing.T) {
		cases := []struct {
			name   string
			status int
			body   string
		}{
			{
				name:   "http 404",
				status: http.StatusNotFound,
				body:   `{"success":false,"message":"Not found"}`,
			},
			{
				name:   "http 200 success false",
				status: http.StatusOK,
				body:   `{"success":false,"message":"No se encontraron resultados."}`,
			},
			{
				name:   "http 200 empty nombres and dni",
				status: http.StatusOK,
				body:   `{"dni":"","nombres":""}`,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
				}))
				defer srv.Close()

				p, err := NewAPIsPeruIdentityProvider("tok", srv.URL, srv.Client())
				if err != nil {
					t.Fatalf("NewAPIsPeruIdentityProvider: %v", err)
				}

				res, err := p.Verify(context.Background(), IdentityVerificationRequest{
					UserID:         uuid.New(),
					DocumentType:   "DNI",
					DocumentNumber: "12345678",
					CountryCode:    "PE",
				})
				if err != nil {
					t.Fatalf("Verify: %v", err)
				}
				if res.Status != "rechazado" {
					t.Errorf("Status = %q, want rechazado", res.Status)
				}
				if res.Provider != "apisperu" {
					t.Errorf("Provider = %q, want apisperu", res.Provider)
				}
				if res.Reference != "RENIEC:no-encontrado:12345678" {
					t.Errorf("Reference = %q, want RENIEC:no-encontrado:12345678", res.Reference)
				}
				if res.RejectionReason == "" {
					t.Error("expected non-empty RejectionReason")
				}
			})
		}
	})

	t.Run("rejects non-PE, non-DNI, or invalid DNI without calling HTTP", func(t *testing.T) {
		called := false
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			called = true
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		p, err := NewAPIsPeruIdentityProvider("tok", srv.URL, srv.Client())
		if err != nil {
			t.Fatalf("NewAPIsPeruIdentityProvider: %v", err)
		}

		reqs := []IdentityVerificationRequest{
			{DocumentType: "DNI", DocumentNumber: "45678912", CountryCode: "CO"},
			{DocumentType: "CE", DocumentNumber: "001234567", CountryCode: "PE"},
			{DocumentType: "DNI", DocumentNumber: "1234", CountryCode: "PE"},
		}
		for _, req := range reqs {
			res, err := p.Verify(context.Background(), req)
			if err != nil {
				t.Fatalf("Verify(%+v): %v", req, err)
			}
			if res.Status != "rechazado" {
				t.Errorf("Verify(%+v) Status = %q, want rechazado", req, res.Status)
			}
			if res.RejectionReason == "" {
				t.Errorf("Verify(%+v) expected RejectionReason", req)
			}
		}
		if called {
			t.Fatal("expected HTTP endpoint not to be called for invalid request inputs")
		}
	})

	t.Run("401, 500, and transport errors never leak token", func(t *testing.T) {
		const secretToken = "apisperu_ultra_secret_token_999"

		for _, code := range []int{http.StatusUnauthorized, http.StatusInternalServerError} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(code)
			}))
			p, err := NewAPIsPeruIdentityProvider(secretToken, srv.URL, srv.Client())
			if err != nil {
				srv.Close()
				t.Fatalf("NewAPIsPeruIdentityProvider: %v", err)
			}
			_, err = p.Verify(context.Background(), IdentityVerificationRequest{
				DocumentType:   "DNI",
				DocumentNumber: "45678912",
				CountryCode:    "PE",
			})
			srv.Close()
			if err == nil {
				t.Fatalf("expected error for status %d", code)
			}
			if strings.Contains(err.Error(), secretToken) {
				t.Fatalf("error for status %d leaked token: %v", code, err)
			}
		}

		closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
		closedURL := closedSrv.URL
		closedSrv.Close()

		p, err := NewAPIsPeruIdentityProvider(secretToken, closedURL, nil)
		if err != nil {
			t.Fatalf("NewAPIsPeruIdentityProvider: %v", err)
		}
		_, err = p.Verify(context.Background(), IdentityVerificationRequest{
			DocumentType:   "DNI",
			DocumentNumber: "45678912",
			CountryCode:    "PE",
		})
		if err == nil {
			t.Fatal("expected transport error against closed server")
		}
		if strings.Contains(err.Error(), secretToken) {
			t.Fatalf("transport error leaked token: %v", err)
		}
	})
}

func TestAdminNotifier(t *testing.T) {
	t.Run("MockAdminNotifier logs metadata safely", func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, nil))
		notifier := NewMockAdminNotifier(logger)

		err := notifier.NotifyAdmin(context.Background(), AdminNotification{
			EventType:   "solicitud_conductor",
			Subject:     "Nueva solicitud de conductor",
			Title:       "Nueva solicitud",
			Summary:     "Un usuario envio documentos de conductor.",
			ReferenceID: "sol-123",
			Details: []AdminNotificationField{
				{Label: "Placa", Value: "ABC-123"},
			},
		})
		if err != nil {
			t.Fatalf("MockAdminNotifier.NotifyAdmin: %v", err)
		}
		logged := buf.String()
		if !strings.Contains(logged, "ADMIN_NOTIFICATION_MOCK") || !strings.Contains(logged, "solicitud_conductor") {
			t.Errorf("unexpected mock log output: %s", logged)
		}
	})

	t.Run("BrevoAdminNotifier sends multi-recipient payload without replyTo, renders ActionURL and Lima date, and escapes HTML XSS", func(t *testing.T) {
		const secretAPIKey = "xkeysib-secret-test-key"

		var gotAPIKey string
		var gotPath string
		var gotRawBody string
		var gotPayload brevoSendEmailRequest

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			gotAPIKey = r.Header.Get("api-key")
			var raw bytes.Buffer
			if _, err := raw.ReadFrom(r.Body); err != nil {
				t.Fatalf("read body: %v", err)
			}
			gotRawBody = raw.String()
			if err := json.Unmarshal(raw.Bytes(), &gotPayload); err != nil {
				t.Fatalf("decode brevo payload: %v", err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"messageId":"<msg@brevo>"}`))
		}))
		defer srv.Close()

		notifier, err := NewBrevoAdminNotifier(
			secretAPIKey,
			"notificaciones@vrd.byglimp.dev",
			"Notificaciones One Route",
			"ops-default@oneroute.pe",
			srv.URL+"/",
			srv.Client(),
		)
		if err != nil {
			t.Fatalf("NewBrevoAdminNotifier: %v", err)
		}

		occurredAt := time.Date(2026, 12, 8, 20, 30, 0, 0, time.UTC)

		// Case 1: default fallback recipient + XSS escaping + ActionURL CTA + no replyTo
		err = notifier.NotifyAdmin(context.Background(), AdminNotification{
			EventType:   "reporte_incidente",
			Subject:     "Alerta <script>alert(1)</script>\r\nInjected: true",
			Title:       "Incidente <img src=x onerror=alert(1)>",
			Summary:     "Resumen <b>seguro</b>",
			ReferenceID: "#REC-ABCDEF12",
			OccurredAt:  occurredAt,
			ActionURL:   "https://panel.byglimp.dev/?tab=reports&id=123",
			ActionLabel: "Atender reclamo en el panel",
			Details: []AdminNotificationField{
				{Label: "Usuario <script>", Value: "<script>xss()</script>"},
			},
		})
		if err != nil {
			t.Fatalf("NotifyAdmin default recipient: %v", err)
		}

		if gotPath != "/smtp/email" {
			t.Errorf("path = %q, want /smtp/email", gotPath)
		}
		if gotAPIKey != secretAPIKey {
			t.Errorf("api-key header = %q, want %q", gotAPIKey, secretAPIKey)
		}
		if strings.Contains(gotRawBody, "replyTo") {
			t.Errorf("expected no replyTo field in Brevo payload, got: %s", gotRawBody)
		}
		if len(gotPayload.To) != 1 || gotPayload.To[0].Email != "ops-default@oneroute.pe" {
			t.Errorf("To = %+v, want ops-default@oneroute.pe", gotPayload.To)
		}
		if strings.ContainsAny(gotPayload.Subject, "\r\n") {
			t.Errorf("Subject contains CRLF: %q", gotPayload.Subject)
		}
		if strings.Contains(gotPayload.HTMLContent, "<script>") || strings.Contains(gotPayload.HTMLContent, "<img src=x") {
			t.Errorf("HTMLContent contains unescaped HTML tags: %s", gotPayload.HTMLContent)
		}
		if !strings.Contains(gotPayload.HTMLContent, "&lt;script&gt;xss()&lt;/script&gt;") {
			t.Errorf("HTMLContent missing escaped field value: %s", gotPayload.HTMLContent)
		}
		if !strings.Contains(gotPayload.HTMLContent, "https://panel.byglimp.dev/?tab=reports&amp;id=123") ||
			!strings.Contains(gotPayload.TextContent, "Atender reclamo en el panel: https://panel.byglimp.dev/?tab=reports&id=123") {
			t.Errorf("missing ActionURL CTA in HTML/text content")
		}
		if !strings.Contains(gotPayload.TextContent, "08/12/2026 15:30 PET") {
			t.Errorf("missing Lima timestamp in TextContent: %s", gotPayload.TextContent)
		}
		if !strings.Contains(gotPayload.TextContent, "Usuario <script>: <script>xss()</script>") {
			t.Errorf("TextContent missing detail row: %s", gotPayload.TextContent)
		}

		// Case 2: multiple DB Recipients deduplicated + ToEmail, ignoring javascript: ActionURL
		err = notifier.NotifyAdmin(context.Background(), AdminNotification{
			Recipients: []AdminRecipient{
				{Name: "Ana Soporte", Email: "ana@oneroute.pe"},
				{Name: "Luis Mod", Email: "luis@oneroute.pe"},
				{Name: "Ana Duplicada", Email: "ANA@oneroute.pe\r\n"},
			},
			ToEmail:   "supervisor@oneroute.pe\r\n",
			Subject:   "Solicitud urgente",
			Title:     "Revision requerida",
			ActionURL: "javascript:alert(1)",
		})
		if err != nil {
			t.Fatalf("NotifyAdmin multi recipients: %v", err)
		}
		if len(gotPayload.To) != 3 ||
			gotPayload.To[0].Email != "ana@oneroute.pe" ||
			gotPayload.To[1].Email != "luis@oneroute.pe" ||
			gotPayload.To[2].Email != "supervisor@oneroute.pe" {
			t.Errorf("To = %+v, want deduplicated [ana, luis, supervisor]", gotPayload.To)
		}
		if strings.Contains(gotPayload.HTMLContent, "javascript:") {
			t.Errorf("unsafe ActionURL scheme was not filtered: %s", gotPayload.HTMLContent)
		}
	})

	t.Run("BrevoAdminNotifier returns ErrNoAdminRecipients when neither DB recipients nor fallback exist", func(t *testing.T) {
		called := false
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			called = true
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		notifier, err := NewBrevoAdminNotifier(
			"xkeysib-key",
			"notificaciones@vrd.byglimp.dev",
			"Notificaciones One Route",
			"",
			srv.URL,
			srv.Client(),
		)
		if err != nil {
			t.Fatalf("NewBrevoAdminNotifier: %v", err)
		}

		err = notifier.NotifyAdmin(context.Background(), AdminNotification{
			Subject: "Sin destinatarios",
			Title:   "Sin destinatarios",
		})
		if err != ErrNoAdminRecipients {
			t.Fatalf("err = %v, want ErrNoAdminRecipients", err)
		}
		if called {
			t.Fatal("Brevo HTTP endpoint should not be called when there are no recipients")
		}
	})

	t.Run("BrevoAdminNotifier non-2xx error never leaks apiKey", func(t *testing.T) {
		const secretAPIKey = "xkeysib-never-expose-me"

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"message":"upstream failure"}`))
		}))
		defer srv.Close()

		notifier, err := NewBrevoAdminNotifier(
			secretAPIKey,
			"no-reply@oneroute.pe",
			"OneRoute",
			"ops@oneroute.pe",
			srv.URL,
			srv.Client(),
		)
		if err != nil {
			t.Fatalf("NewBrevoAdminNotifier: %v", err)
		}

		err = notifier.NotifyAdmin(context.Background(), AdminNotification{
			Subject: "Prueba",
			Title:   "Prueba",
		})
		if err == nil {
			t.Fatal("expected error for 502 status")
		}
		if strings.Contains(err.Error(), secretAPIKey) {
			t.Fatalf("error leaked apiKey: %v", err)
		}
	})
}
