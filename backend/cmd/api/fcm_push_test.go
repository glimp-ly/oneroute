package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

type fcmTestDevices struct{ cleared string }

func (s *fcmTestDevices) ActiveAndroidPushTokens(context.Context, uuid.UUID) ([]string, error) {
	return []string{"fixture-device"}, nil
}
func (s *fcmTestDevices) ClearRejectedPushToken(_ context.Context, _ uuid.UUID, token string) error {
	s.cleared = token
	return nil
}

func TestFCMDeliversDataToDispatcherAndClearsUnregisteredDevices(t *testing.T) {
	user, target := uuid.New(), uuid.New()
	devices := &fcmTestDevices{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var envelope struct {
			Message struct {
				Data         map[string]string `json:"data"`
				Notification json.RawMessage   `json:"notification"`
			} `json:"message"`
		}
		if err := json.NewDecoder(r.Body).Decode(&envelope); err != nil {
			t.Error(err)
		}
		if envelope.Message.Notification != nil || envelope.Message.Data["target_id"] != target.String() ||
			envelope.Message.Data["recipient_user_id"] != user.String() || envelope.Message.Data["event_id"] != "ticket-event" ||
			envelope.Message.Data["type"] != "ticket_reply" {
			t.Error("payload FCM incorrecto")
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"details":[{"errorCode":"UNREGISTERED"}]}}`))
	}))
	defer server.Close()
	push := fcmPush{url: server.URL, client: server.Client(), devices: devices}
	if err := push.SendPush(context.Background(), user, "", "", "", map[string]any{
		"notification_type": "ticket_reply", "target_id": target.String(), "event_id": "ticket-event",
	}); err != nil {
		t.Fatal(err)
	}
	if devices.cleared != "fixture-device" {
		t.Fatal("no se limpió el token rechazado")
	}
}

func TestFCMCredentialsDecodeDotenvExpandedPEM(t *testing.T) {
	var decoded struct {
		PrivateKey string `json:"private_key"`
	}
	expected := "-----BEGIN PRIVATE KEY-----\nfixture\n-----END PRIVATE KEY-----\n"
	validJSON, err := json.Marshal(map[string]string{"private_key": expected})
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		string(validJSON),
		`{"private_key": "-----BEGIN PRIVATE KEY-----
fixture
-----END PRIVATE KEY-----
"}`,
	} {
		if err := decodeFCMCredentials([]byte(raw), &decoded); err != nil || decoded.PrivateKey != expected {
			t.Fatalf("unexpected decoding error: %v", err)
		}
	}
}
