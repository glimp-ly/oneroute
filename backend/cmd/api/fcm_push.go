package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/jwt"

	"github.com/glimp-ly/oneroute/backend/internal/modules/auth_identity"
)

type pushDeviceStore interface {
	ActiveAndroidPushTokens(context.Context, uuid.UUID) ([]string, error)
	ClearRejectedPushToken(context.Context, uuid.UUID, string) error
}

type fcmPush struct {
	url     string
	client  *http.Client
	devices pushDeviceStore
}

var fcmPrivateKeyField = regexp.MustCompile(`"private_key"\s*:\s*"[^"]*"`)

var fcmProjectID = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)

func newFCMPush(inline string) (*fcmPush, error) {
	raw := []byte(inline)
	if len(raw) == 0 {
		path := strings.TrimSpace(os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"))
		if path == "" {
			return nil, errors.New("falta FCM_CREDENTIALS_JSON o GOOGLE_APPLICATION_CREDENTIALS")
		}
		var err error
		raw, err = os.ReadFile(path)
		if err != nil {
			return nil, errors.New("no se pudo leer el archivo de credenciales FCM")
		}
	}
	var creds struct {
		Type       string `json:"type"`
		Project    string `json:"project_id"`
		Email      string `json:"client_email"`
		PrivateKey string `json:"private_key"`
		KeyID      string `json:"private_key_id"`
	}
	if decodeFCMCredentials(raw, &creds) != nil || creds.Type != "service_account" ||
		!fcmProjectID.MatchString(creds.Project) || creds.Email == "" || creds.PrivateKey == "" {
		return nil, errors.New("se requiere el JSON de una cuenta de servicio de Firebase")
	}
	config := jwt.Config{
		Email: creds.Email, PrivateKey: []byte(creds.PrivateKey), PrivateKeyID: creds.KeyID,
		Scopes:   []string{"https://www.googleapis.com/auth/firebase.messaging"},
		TokenURL: "https://oauth2.googleapis.com/token",
	}
	bounded := &http.Client{Timeout: 8 * time.Second}
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, bounded)
	client := oauth2.NewClient(ctx, config.TokenSource(ctx))
	client.Timeout = 8 * time.Second
	return &fcmPush{
		url: "https://fcm.googleapis.com/v1/projects/" + creds.Project + "/messages:send", client: client,
	}, nil
}

func decodeFCMCredentials(raw []byte, credentials any) error {
	if json.Valid(raw) {
		return json.Unmarshal(raw, credentials)
	}
	// SOPS exec-env may expand the escaped line endings of a PEM in a dotenv value.
	normalized := fcmPrivateKeyField.ReplaceAllFunc(raw, func(field []byte) []byte {
		return []byte(strings.NewReplacer("\r", "\\r", "\n", "\\n").Replace(string(field)))
	})
	return json.Unmarshal(normalized, credentials)
}

func fcmData(user uuid.UUID, data map[string]any) (map[string]string, string) {
	kind, _ := data["notification_type"].(string)
	priority := "high"
	switch kind {
	case "dni_verified":
		priority = "normal"
	case "ticket_reply", "driver_application_reply", "refund_issued", "defense_reviewed",
		"trip_reminder", "route_joined", "frequent_route_available":
	default:
		return nil, ""
	}
	target, _ := data["target_id"].(string)
	targetID, err := uuid.Parse(target)
	if err != nil || targetID == uuid.Nil || user == uuid.Nil {
		return nil, ""
	}
	event, _ := data["event_id"].(string)
	if event == "" || len(event) > 128 {
		event = uuid.NewString()
	}
	return map[string]string{
		"type": kind, "target_id": targetID.String(), "event_id": event, "recipient_user_id": user.String(),
	}, priority
}

func (p *fcmPush) SendPush(ctx context.Context, user uuid.UUID, _, _, _ string, raw map[string]any) error {
	data, priority := fcmData(user, raw)
	if data == nil {
		return nil
	}
	if p.devices == nil {
		return errors.New("almacenamiento de dispositivos no configurado")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tokens, err := p.devices.ActiveAndroidPushTokens(ctx, user)
	if err != nil {
		return err
	}
	var failures []error
	for _, token := range tokens {
		if err := p.send(ctx, user, token, priority, data); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (p *fcmPush) send(ctx context.Context, user uuid.UUID, token, priority string, data map[string]string) error {
	payload := map[string]any{"message": map[string]any{
		"token": token, "data": data, "android": map[string]string{"priority": priority, "restricted_package_name": "com.oneroute", "ttl": "86400s"},
	}}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := p.client.Do(request)
	if err != nil {
		return errors.New("no se pudo contactar al servicio FCM")
	}
	defer response.Body.Close()
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return nil
	}
	var failure struct {
		Error struct {
			Details []struct {
				ErrorCode string `json:"errorCode"`
			} `json:"details"`
		} `json:"error"`
	}
	if response.StatusCode == http.StatusNotFound {
		_ = json.NewDecoder(io.LimitReader(response.Body, 8192)).Decode(&failure)
		for _, detail := range failure.Error.Details {
			if detail.ErrorCode == "UNREGISTERED" {
				return p.devices.ClearRejectedPushToken(ctx, user, token)
			}
		}
	}
	return fmt.Errorf("FCM devolvió HTTP %d", response.StatusCode)
}

var _ pushDeviceStore = (*authidentity.Repository)(nil)
