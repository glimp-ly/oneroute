package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	defaultAPIsPeruBaseURL     = "https://dniruc.apisperu.com/api/v1"
	defaultAPIsPeruHTTPTimeout = 10 * time.Second
	maxRENIECReferenceBytes    = 170
	maxAPIsPeruBodyBytes       = 65536
)

// APIsPeruIdentityProvider verifies Peruvian DNI documents using the APIs Peru RENIEC endpoint.
type APIsPeruIdentityProvider struct {
	token   string
	baseURL string
	client  *http.Client
}

var _ IdentityProvider = (*APIsPeruIdentityProvider)(nil)

// NewAPIsPeruIdentityProvider constructs an APIsPeruIdentityProvider with defaults for baseURL and HTTP client.
func NewAPIsPeruIdentityProvider(token, baseURL string, client *http.Client) (*APIsPeruIdentityProvider, error) {
	trimmedToken := strings.TrimSpace(token)
	if trimmedToken == "" {
		return nil, errors.New("apisperu identity: api token is required")
	}

	cleanBaseURL := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if cleanBaseURL == "" {
		cleanBaseURL = defaultAPIsPeruBaseURL
	}

	if client == nil {
		client = &http.Client{Timeout: defaultAPIsPeruHTTPTimeout}
	}

	return &APIsPeruIdentityProvider{
		token:   trimmedToken,
		baseURL: cleanBaseURL,
		client:  client,
	}, nil
}

type apisPeruDNIResponse struct {
	Success         *bool  `json:"success"`
	DNI             string `json:"dni"`
	Nombres         string `json:"nombres"`
	ApellidoPaterno string `json:"apellidoPaterno"`
	ApellidoMaterno string `json:"apellidoMaterno"`
	Message         string `json:"message"`
}

// Verify checks the Peruvian DNI against APIs Peru and returns a verification result
// matching the database status domain (pendiente for manual photo review or rechazado).
func (p *APIsPeruIdentityProvider) Verify(ctx context.Context, req IdentityVerificationRequest) (*IdentityVerificationResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	country := strings.ToUpper(strings.TrimSpace(req.CountryCode))
	if country == "" {
		country = "PE"
	}
	if country != "PE" {
		return &IdentityVerificationResult{
			Status:          "rechazado",
			Provider:        "apisperu",
			Reference:       "RENIEC:pais-no-soportado",
			RejectionReason: "Solo se admiten documentos emitidos en Peru (PE)",
		}, nil
	}

	docType := strings.ToUpper(strings.TrimSpace(req.DocumentType))
	if docType == "" {
		docType = "DNI"
	}
	if docType != "DNI" {
		return &IdentityVerificationResult{
			Status:          "rechazado",
			Provider:        "apisperu",
			Reference:       "RENIEC:tipo-no-soportado",
			RejectionReason: "Tipo de documento no soportado por RENIEC",
		}, nil
	}

	dni := strings.TrimSpace(req.DocumentNumber)
	if !isValidDNI(dni) {
		return &IdentityVerificationResult{
			Status:          "rechazado",
			Provider:        "apisperu",
			Reference:       "RENIEC:dni-invalido",
			RejectionReason: "DNI invalido: debe contener exactamente 8 digitos",
		}, nil
	}

	endpoint := fmt.Sprintf("%s/dni/%s", p.baseURL, url.PathEscape(dni))
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("apisperu identity: build request: %w", unwrapNonSecretURLError(err, p.token))
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.token)
	httpReq.Header.Set("Accept", "application/json")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("apisperu identity: query failed: %w", unwrapNonSecretURLError(err, p.token))
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIsPeruBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("apisperu identity: read response: %w", unwrapNonSecretURLError(err, p.token))
	}

	if resp.StatusCode == http.StatusNotFound {
		return &IdentityVerificationResult{
			Status:          "rechazado",
			Provider:        "apisperu",
			Reference:       "RENIEC:no-encontrado:" + dni,
			RejectionReason: "El DNI no figura o no es valido en RENIEC",
		}, nil
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("apisperu identity: unexpected status %d", resp.StatusCode)
	}

	var parsed apisPeruDNIResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("apisperu identity: decode response: %w", err)
	}

	if (parsed.Success != nil && !*parsed.Success) ||
		(strings.TrimSpace(parsed.Nombres) == "" && strings.TrimSpace(parsed.DNI) == "") {
		return &IdentityVerificationResult{
			Status:          "rechazado",
			Provider:        "apisperu",
			Reference:       "RENIEC:no-encontrado:" + dni,
			RejectionReason: "El DNI no figura o no es valido en RENIEC",
		}, nil
	}

	fullName := buildRENIECFullName(parsed.Nombres, parsed.ApellidoPaterno, parsed.ApellidoMaterno)
	if fullName == "" {
		fullName = strings.TrimSpace(parsed.DNI)
	}
	if fullName == "" {
		fullName = dni
	}

	return &IdentityVerificationResult{
		Status:    "pendiente",
		Provider:  "apisperu",
		Reference: truncateUTF8Bytes("RENIEC:"+fullName, maxRENIECReferenceBytes),
	}, nil
}

func buildRENIECFullName(nombres, paterno, materno string) string {
	parts := make([]string, 0, 3)
	for _, raw := range []string{nombres, paterno, materno} {
		trimmed := strings.TrimSpace(raw)
		if trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, " ")
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	for maxBytes > 0 && !utf8.RuneStart(s[maxBytes]) {
		maxBytes--
	}
	return s[:maxBytes]
}

func unwrapNonSecretURLError(err error, secret string) error {
	if err == nil {
		return nil
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		return unwrapNonSecretURLError(urlErr.Err, secret)
	}
	if secret != "" && strings.Contains(err.Error(), secret) {
		return errors.New("transport error")
	}
	return err
}
