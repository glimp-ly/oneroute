package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultBrevoBaseURL     = "https://api.brevo.com/v3"
	defaultBrevoFromName    = "Notificaciones One Route"
	defaultBrevoActionLabel = "Abrir en el panel interno"
	defaultBrevoHTTPTimeout = 10 * time.Second
)

// ErrNoAdminRecipients is returned when no worker or fallback email addresses are available for delivery.
var ErrNoAdminRecipients = errors.New("admin notifier: no recipient emails resolved")

// AdminRecipient represents a target worker or administrator email address.
type AdminRecipient struct {
	Name  string
	Email string
}

// AdminNotificationField represents an ordered label/value pair displayed in an operational alert.
type AdminNotificationField struct {
	Label string
	Value string
}

// AdminNotification describes an operational email notification sent to OneRoute workers/administrators.
type AdminNotification struct {
	Recipients  []AdminRecipient
	ToEmail     string
	EventType   string
	Subject     string
	Title       string
	Summary     string
	ReferenceID string
	OccurredAt  time.Time
	ActionURL   string
	ActionLabel string
	Details     []AdminNotificationField
}

// AdminNotifier sends operational notifications to OneRoute administrators.
type AdminNotifier interface {
	NotifyAdmin(ctx context.Context, msg AdminNotification) error
}

// MockAdminNotifier logs operational admin notifications using structured logging.
type MockAdminNotifier struct {
	logger *slog.Logger
}

var _ AdminNotifier = (*MockAdminNotifier)(nil)

// NewMockAdminNotifier constructs a MockAdminNotifier.
func NewMockAdminNotifier(logger *slog.Logger) *MockAdminNotifier {
	return &MockAdminNotifier{logger: logger}
}

// NotifyAdmin logs operational alert metadata without external network calls.
func (m *MockAdminNotifier) NotifyAdmin(ctx context.Context, msg AdminNotification) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	logger := m.logger
	if logger == nil {
		logger = slog.Default()
	}

	recipients := collectAdminRecipients(msg, "")
	recipientEmails := make([]string, 0, len(recipients))
	for _, r := range recipients {
		recipientEmails = append(recipientEmails, r.Email)
	}

	logger.Info(
		"ADMIN_NOTIFICATION_MOCK",
		"event_type", strings.TrimSpace(msg.EventType),
		"subject", sanitizeHeaderValue(strings.TrimSpace(msg.Subject)),
		"reference_id", strings.TrimSpace(msg.ReferenceID),
		"recipients_count", len(recipientEmails),
		"recipients", strings.Join(recipientEmails, ","),
		"action_url", sanitizeActionURL(msg.ActionURL),
		"details_count", len(msg.Details),
	)
	return nil
}

// BrevoAdminNotifier delivers operational admin alert emails using the Brevo transactional email API.
type BrevoAdminNotifier struct {
	apiKey            string
	fromEmail         string
	fromName          string
	defaultAdminEmail string
	baseURL           string
	client            *http.Client
}

var _ AdminNotifier = (*BrevoAdminNotifier)(nil)

// NewBrevoAdminNotifier constructs a BrevoAdminNotifier with defaults for fromName, baseURL, and HTTP client.
func NewBrevoAdminNotifier(apiKey, fromEmail, fromName, defaultAdminEmail, baseURL string, client *http.Client) (*BrevoAdminNotifier, error) {
	trimmedKey := strings.TrimSpace(apiKey)
	if trimmedKey == "" {
		return nil, errors.New("brevo admin notifier: api key is required")
	}

	cleanFromEmail := sanitizeHeaderValue(strings.TrimSpace(fromEmail))
	if cleanFromEmail == "" {
		return nil, errors.New("brevo admin notifier: from email is required")
	}

	cleanFromName := sanitizeHeaderValue(strings.TrimSpace(fromName))
	if cleanFromName == "" {
		cleanFromName = defaultBrevoFromName
	}

	cleanDefaultAdmin := sanitizeHeaderValue(strings.TrimSpace(defaultAdminEmail))

	cleanBaseURL := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if cleanBaseURL == "" {
		cleanBaseURL = defaultBrevoBaseURL
	}

	if client == nil {
		client = &http.Client{Timeout: defaultBrevoHTTPTimeout}
	}

	return &BrevoAdminNotifier{
		apiKey:            trimmedKey,
		fromEmail:         cleanFromEmail,
		fromName:          cleanFromName,
		defaultAdminEmail: cleanDefaultAdmin,
		baseURL:           cleanBaseURL,
		client:            client,
	}, nil
}

type brevoEmailAddress struct {
	Name  string `json:"name,omitempty"`
	Email string `json:"email"`
}

type brevoSendEmailRequest struct {
	Sender      brevoEmailAddress   `json:"sender"`
	To          []brevoEmailAddress `json:"to"`
	Subject     string              `json:"subject"`
	HTMLContent string              `json:"htmlContent"`
	TextContent string              `json:"textContent"`
}

// NotifyAdmin delivers an operational email via Brevo POST /smtp/email.
// It intentionally never sets replyTo so all worker responses remain tracked inside the internal dashboard.
func (p *BrevoAdminNotifier) NotifyAdmin(ctx context.Context, msg AdminNotification) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	recipients := collectAdminRecipients(msg, p.defaultAdminEmail)
	if len(recipients) == 0 {
		return ErrNoAdminRecipients
	}

	toList := make([]brevoEmailAddress, 0, len(recipients))
	for _, rec := range recipients {
		toList = append(toList, brevoEmailAddress{
			Name:  rec.Name,
			Email: rec.Email,
		})
	}

	subject := sanitizeHeaderValue(strings.TrimSpace(msg.Subject))
	if subject == "" {
		subject = sanitizeHeaderValue(strings.TrimSpace(msg.Title))
	}
	if subject == "" {
		subject = "Notificacion operativa One Route"
	}

	htmlContent, textContent := buildAdminNotificationContent(msg)

	payloadBytes, err := json.Marshal(brevoSendEmailRequest{
		Sender: brevoEmailAddress{
			Name:  p.fromName,
			Email: p.fromEmail,
		},
		To:          toList,
		Subject:     subject,
		HTMLContent: htmlContent,
		TextContent: textContent,
	})
	if err != nil {
		return fmt.Errorf("brevo admin notifier: encode payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/smtp/email", bytes.NewReader(payloadBytes))
	if err != nil {
		return fmt.Errorf("brevo admin notifier: build request: %w", err)
	}
	req.Header.Set("api-key", p.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("brevo admin notifier: send request: %w", sanitizeHTTPClientError(err, p.apiKey))
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	_, _ = io.ReadAll(io.LimitReader(resp.Body, maxProviderErrBodyBytes))

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("brevo admin notifier: unexpected status %d", resp.StatusCode)
	}

	return nil
}

func collectAdminRecipients(msg AdminNotification, fallbackEmail string) []AdminRecipient {
	seen := make(map[string]struct{}, len(msg.Recipients)+2)
	out := make([]AdminRecipient, 0, len(msg.Recipients)+1)
	add := func(name, rawEmail string) {
		cleanEmail := sanitizeHeaderValue(strings.TrimSpace(rawEmail))
		if cleanEmail == "" {
			return
		}
		key := strings.ToLower(cleanEmail)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		out = append(out, AdminRecipient{
			Name:  sanitizeHeaderValue(strings.TrimSpace(name)),
			Email: cleanEmail,
		})
	}
	for _, r := range msg.Recipients {
		add(r.Name, r.Email)
	}
	add("", msg.ToEmail)
	if len(out) == 0 {
		add("", fallbackEmail)
	}
	return out
}

func sanitizeActionURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Host == "" {
		return ""
	}
	return parsed.String()
}

func formatLimaNotificationTime(ts time.Time) string {
	if ts.IsZero() {
		return ""
	}
	loc, err := time.LoadLocation("America/Lima")
	if err != nil {
		loc = time.FixedZone("PET", -5*3600)
	}
	return ts.In(loc).Format("02/01/2006 15:04 PET")
}

func buildAdminNotificationContent(msg AdminNotification) (htmlContent, textContent string) {
	title := strings.TrimSpace(msg.Title)
	if title == "" {
		title = strings.TrimSpace(msg.Subject)
	}
	if title == "" {
		title = "Alerta operativa One Route"
	}
	eventType := strings.TrimSpace(msg.EventType)
	summary := strings.TrimSpace(msg.Summary)
	referenceID := strings.TrimSpace(msg.ReferenceID)
	occurredText := formatLimaNotificationTime(msg.OccurredAt)
	actionURL := sanitizeActionURL(msg.ActionURL)
	actionLabel := strings.TrimSpace(msg.ActionLabel)
	if actionLabel == "" {
		actionLabel = defaultBrevoActionLabel
	}

	var textBuilder strings.Builder
	textBuilder.WriteString(title)
	textBuilder.WriteString("\n")
	if eventType != "" {
		textBuilder.WriteString("Evento: ")
		textBuilder.WriteString(eventType)
		textBuilder.WriteString("\n")
	}
	if referenceID != "" {
		textBuilder.WriteString("Referencia: ")
		textBuilder.WriteString(referenceID)
		textBuilder.WriteString("\n")
	}
	if occurredText != "" {
		textBuilder.WriteString("Fecha: ")
		textBuilder.WriteString(occurredText)
		textBuilder.WriteString("\n")
	}
	if summary != "" {
		textBuilder.WriteString("\n")
		textBuilder.WriteString(summary)
		textBuilder.WriteString("\n")
	}
	if len(msg.Details) > 0 {
		textBuilder.WriteString("\nDetalles:\n")
		for _, field := range msg.Details {
			textBuilder.WriteString("- ")
			textBuilder.WriteString(strings.TrimSpace(field.Label))
			textBuilder.WriteString(": ")
			textBuilder.WriteString(strings.TrimSpace(field.Value))
			textBuilder.WriteString("\n")
		}
	}
	if actionURL != "" {
		textBuilder.WriteString("\n")
		textBuilder.WriteString(actionLabel)
		textBuilder.WriteString(": ")
		textBuilder.WriteString(actionURL)
		textBuilder.WriteString("\n")
	}

	var htmlBuilder strings.Builder
	htmlBuilder.WriteString("<!DOCTYPE html><html lang=\"es\"><body style=\"margin:0;padding:24px;background:#f4f6f8;font-family:Arial,sans-serif;color:#111827;\">")
	htmlBuilder.WriteString("<div style=\"max-width:600px;margin:0 auto;background:#ffffff;border:1px solid #e5e7eb;border-radius:8px;padding:24px;\">")
	htmlBuilder.WriteString("<p style=\"margin:0 0 8px 0;font-size:12px;font-weight:700;letter-spacing:0.06em;text-transform:uppercase;color:#0f766e;\">Notificaciones One Route</p>")
	htmlBuilder.WriteString("<h1 style=\"margin:0 0 12px 0;font-size:20px;line-height:1.3;color:#111827;\">")
	htmlBuilder.WriteString(html.EscapeString(title))
	htmlBuilder.WriteString("</h1>")
	if eventType != "" || referenceID != "" || occurredText != "" {
		htmlBuilder.WriteString("<p style=\"margin:0 0 14px 0;font-size:12px;color:#4b5563;\">")
		sep := false
		if eventType != "" {
			htmlBuilder.WriteString("<strong>Evento:</strong> ")
			htmlBuilder.WriteString(html.EscapeString(eventType))
			sep = true
		}
		if referenceID != "" {
			if sep {
				htmlBuilder.WriteString(" | ")
			}
			htmlBuilder.WriteString("<strong>Referencia:</strong> ")
			htmlBuilder.WriteString(html.EscapeString(referenceID))
			sep = true
		}
		if occurredText != "" {
			if sep {
				htmlBuilder.WriteString(" | ")
			}
			htmlBuilder.WriteString("<strong>Fecha:</strong> ")
			htmlBuilder.WriteString(html.EscapeString(occurredText))
		}
		htmlBuilder.WriteString("</p>")
	}
	if summary != "" {
		htmlBuilder.WriteString("<p style=\"margin:0 0 18px 0;font-size:14px;line-height:1.5;color:#374151;\">")
		htmlBuilder.WriteString(html.EscapeString(summary))
		htmlBuilder.WriteString("</p>")
	}
	if len(msg.Details) > 0 {
		htmlBuilder.WriteString("<table style=\"width:100%;border-collapse:collapse;font-size:13px;\">")
		for _, field := range msg.Details {
			htmlBuilder.WriteString("<tr>")
			htmlBuilder.WriteString("<td style=\"padding:8px 10px;border-top:1px solid #e5e7eb;font-weight:600;color:#374151;width:36%;vertical-align:top;\">")
			htmlBuilder.WriteString(html.EscapeString(strings.TrimSpace(field.Label)))
			htmlBuilder.WriteString("</td>")
			htmlBuilder.WriteString("<td style=\"padding:8px 10px;border-top:1px solid #e5e7eb;color:#111827;vertical-align:top;\">")
			htmlBuilder.WriteString(html.EscapeString(strings.TrimSpace(field.Value)))
			htmlBuilder.WriteString("</td>")
			htmlBuilder.WriteString("</tr>")
		}
		htmlBuilder.WriteString("</table>")
	}
	if actionURL != "" {
		escapedURL := html.EscapeString(actionURL)
		htmlBuilder.WriteString("<div style=\"margin-top:20px;\">")
		htmlBuilder.WriteString("<a href=\"")
		htmlBuilder.WriteString(escapedURL)
		htmlBuilder.WriteString("\" style=\"display:inline-block;padding:10px 18px;background:#0f766e;color:#ffffff;text-decoration:none;border-radius:6px;font-size:14px;font-weight:600;\">")
		htmlBuilder.WriteString(html.EscapeString(actionLabel))
		htmlBuilder.WriteString("</a></div>")
	}
	htmlBuilder.WriteString("<p style=\"margin:18px 0 0 0;font-size:12px;color:#6b7280;\">Este aviso es solo informativo. Toda gestion o respuesta debe quedar registrada en el panel interno de One Route.</p>")
	htmlBuilder.WriteString("</div></body></html>")

	return htmlBuilder.String(), textBuilder.String()
}
