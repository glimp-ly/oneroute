package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultResendBaseURL     = "https://api.resend.com"
	defaultResendHTTPTimeout = 10 * time.Second
	maxProviderErrBodyBytes  = 4096
)

// ResendOTPProvider sends OTP verification emails via the Resend HTTP API.
type ResendOTPProvider struct {
	apiKey    string
	fromEmail string
	baseURL   string
	client    *http.Client
}

var _ OTPProvider = (*ResendOTPProvider)(nil)

// NewResendOTPProvider constructs a ResendOTPProvider with defaults for baseURL and HTTP client.
func NewResendOTPProvider(apiKey, fromEmail, baseURL string, client *http.Client) (*ResendOTPProvider, error) {
	trimmedKey := strings.TrimSpace(apiKey)
	if trimmedKey == "" {
		return nil, errors.New("resend otp: api key is required")
	}

	cleanFrom := sanitizeHeaderValue(strings.TrimSpace(fromEmail))
	if cleanFrom == "" {
		return nil, errors.New("resend otp: from email is required")
	}

	cleanBaseURL := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if cleanBaseURL == "" {
		cleanBaseURL = defaultResendBaseURL
	}

	if client == nil {
		client = &http.Client{Timeout: defaultResendHTTPTimeout}
	}

	return &ResendOTPProvider{
		apiKey:    trimmedKey,
		fromEmail: cleanFrom,
		baseURL:   cleanBaseURL,
		client:    client,
	}, nil
}

type resendEmailRequest struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	HTML    string   `json:"html"`
	Text    string   `json:"text"`
}

// SendOTP delivers an OTP verification email through Resend when Channel is correo.
func (p *ResendOTPProvider) SendOTP(ctx context.Context, msg OTPMessage) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	dest := sanitizeHeaderValue(strings.TrimSpace(msg.Destination))
	if dest == "" {
		return errors.New("otp destination is required")
	}

	code := sanitizeHeaderValue(strings.TrimSpace(msg.Code))
	if code == "" {
		return errors.New("otp code is required")
	}

	channel := strings.ToLower(strings.TrimSpace(msg.Channel))
	if channel != "" && channel != "correo" {
		return fmt.Errorf("resend otp: unsupported channel %q", msg.Channel)
	}

	purpose := strings.ToLower(sanitizeHeaderValue(strings.TrimSpace(msg.Purpose)))
	subject, heading, intro := resendOTPCopy(purpose)
	subject = sanitizeHeaderValue(subject)

	htmlBody, textBody := buildResendOTPContent(heading, intro, code, msg.ExpiresIn)

	payloadBytes, err := json.Marshal(resendEmailRequest{
		From:    p.fromEmail,
		To:      []string{dest},
		Subject: subject,
		HTML:    htmlBody,
		Text:    textBody,
	})
	if err != nil {
		return fmt.Errorf("resend otp: encode payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/emails", bytes.NewReader(payloadBytes))
	if err != nil {
		return fmt.Errorf("resend otp: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("resend otp: send request: %w", sanitizeHTTPClientError(err, p.apiKey))
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	_, _ = io.ReadAll(io.LimitReader(resp.Body, maxProviderErrBodyBytes))

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("resend otp: unexpected status %d", resp.StatusCode)
	}

	return nil
}

func resendOTPCopy(purpose string) (subject, heading, intro string) {
	switch purpose {
	case "verificar_correo":
		return "Verifica tu correo en OneRoute",
			"Verifica tu correo electronico",
			"Ingresa el siguiente codigo de verificacion para confirmar tu correo electronico en OneRoute:"
	case "recuperar_cuenta":
		return "Recupera tu cuenta en OneRoute",
			"Recuperacion de cuenta",
			"Ingresa el siguiente codigo de verificacion para restablecer el acceso a tu cuenta en OneRoute:"
	default:
		return "Codigo de verificacion OneRoute",
			"Codigo de verificacion",
			"Ingresa el siguiente codigo de verificacion para continuar en OneRoute:"
	}
}

func buildResendOTPContent(heading, intro, code string, expiresIn time.Duration) (htmlBody, textBody string) {
	minutesText := ""
	if expiresIn > 0 {
		mins := max(1, int(expiresIn.Minutes()))
		minutesText = fmt.Sprintf("Este codigo vence en %d minutos.", mins)
	}

	var textBuilder strings.Builder
	textBuilder.WriteString(heading)
	textBuilder.WriteString("\n\n")
	textBuilder.WriteString(intro)
	textBuilder.WriteString("\n\nCodigo: ")
	textBuilder.WriteString(code)
	textBuilder.WriteString("\n")
	if minutesText != "" {
		textBuilder.WriteString(minutesText)
		textBuilder.WriteString("\n")
	}
	textBuilder.WriteString("\nSi no solicitaste este codigo, puedes ignorar este mensaje.\n")

	escapedHeading := html.EscapeString(heading)
	escapedIntro := html.EscapeString(intro)
	escapedCode := html.EscapeString(code)
	escapedExpiry := html.EscapeString(minutesText)

	var htmlBuilder strings.Builder
	htmlBuilder.WriteString("<!DOCTYPE html><html lang=\"es\"><body style=\"margin:0;padding:24px;background:#f4f6f8;font-family:Arial,sans-serif;color:#111827;\">")
	htmlBuilder.WriteString("<div style=\"max-width:520px;margin:0 auto;background:#ffffff;border:1px solid #e5e7eb;border-radius:8px;padding:24px;\">")
	htmlBuilder.WriteString("<p style=\"margin:0 0 8px 0;font-size:12px;font-weight:700;letter-spacing:0.06em;text-transform:uppercase;color:#0f766e;\">OneRoute</p>")
	htmlBuilder.WriteString("<h1 style=\"margin:0 0 12px 0;font-size:20px;line-height:1.3;color:#111827;\">")
	htmlBuilder.WriteString(escapedHeading)
	htmlBuilder.WriteString("</h1>")
	htmlBuilder.WriteString("<p style=\"margin:0 0 20px 0;font-size:14px;line-height:1.5;color:#374151;\">")
	htmlBuilder.WriteString(escapedIntro)
	htmlBuilder.WriteString("</p>")
	htmlBuilder.WriteString("<div style=\"margin:0 0 20px 0;padding:16px;background:#f0fdfa;border:1px solid #99f6e4;border-radius:6px;text-align:center;\">")
	htmlBuilder.WriteString("<span style=\"font-size:28px;font-weight:700;letter-spacing:6px;color:#0f766e;\">")
	htmlBuilder.WriteString(escapedCode)
	htmlBuilder.WriteString("</span></div>")
	if escapedExpiry != "" {
		htmlBuilder.WriteString("<p style=\"margin:0 0 12px 0;font-size:13px;color:#4b5563;\">")
		htmlBuilder.WriteString(escapedExpiry)
		htmlBuilder.WriteString("</p>")
	}
	htmlBuilder.WriteString("<p style=\"margin:0;font-size:12px;color:#6b7280;\">Si no solicitaste este codigo, puedes ignorar este mensaje.</p>")
	htmlBuilder.WriteString("</div></body></html>")

	return htmlBuilder.String(), textBuilder.String()
}

func sanitizeHTTPClientError(err error, secret string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if secret != "" && strings.Contains(msg, secret) {
		return errors.New("http request failed")
	}
	return err
}
