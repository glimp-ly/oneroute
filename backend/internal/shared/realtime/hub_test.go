package realtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type countingMarshaler struct {
	calls atomic.Int32
}

func (c *countingMarshaler) MarshalJSON() ([]byte, error) {
	c.calls.Add(1)
	return []byte(`{"ok":true}`), nil
}

func TestHubLimitsDefaultsAndPublishZeroMarshal(t *testing.T) {
	hub := NewHub(testLogger())
	if hub.maxConnections != 500 {
		t.Fatalf("maxConnections = %d, want 500", hub.maxConnections)
	}
	if hub.maxConnectionsPerUser != 5 {
		t.Fatalf("maxConnectionsPerUser = %d, want 5", hub.maxConnectionsPerUser)
	}
	if hub.maxInboundMsgsPerWindow != 20 {
		t.Fatalf("maxInboundMsgsPerWindow = %d, want 20", hub.maxInboundMsgsPerWindow)
	}
	if hub.inboundRateWindow != 10*time.Second {
		t.Fatalf("inboundRateWindow = %v, want 10s", hub.inboundRateWindow)
	}
	if hub.maxDroppedMessages != 16 {
		t.Fatalf("maxDroppedMessages = %d, want 16", hub.maxDroppedMessages)
	}

	payload := &countingMarshaler{}
	hub.Publish("trip:no-subscribers", "trip.gps_updated", payload)
	if got := payload.calls.Load(); got != 0 {
		t.Fatalf("expected 0 json.Marshal calls for empty room, got %d", got)
	}
}

func TestHubConnectionLimitsRejectWith429(t *testing.T) {
	userA := uuid.New()
	userB := uuid.New()
	validator := func(_ context.Context, token string) (uuid.UUID, error) {
		switch token {
		case "a":
			return userA, nil
		case "b":
			return userB, nil
		default:
			return uuid.Nil, errors.New("bad token")
		}
	}

	t.Run("enforces per-user connection limit with 429 RATE_LIMITED", func(t *testing.T) {
		hub := NewHubWithOptions(testLogger(), HubOptions{
			MaxConnections:        10,
			MaxConnectionsPerUser: 2,
		})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			hub.Run(ctx)
			close(done)
		}()
		defer func() {
			cancel()
			<-done
		}()

		srv := httptest.NewServer(hub.ServeWS(validator, nil, nil))
		defer srv.Close()

		c1, r1, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "token=a"), nil)
		if err != nil {
			t.Fatalf("dial 1 failed: %v", err)
		}
		if r1 != nil {
			r1.Body.Close()
		}
		defer c1.Close()

		c2, r2, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "token=a"), nil)
		if err != nil {
			t.Fatalf("dial 2 failed: %v", err)
		}
		if r2 != nil {
			r2.Body.Close()
		}
		defer c2.Close()

		// 3rd connection for userA exceeds per-user limit (2).
		c3, r3, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "token=a"), nil)
		if err == nil {
			_ = c3.Close()
			t.Fatal("expected 3rd connection for userA to be rejected")
		}
		if r3 == nil || r3.StatusCode != http.StatusTooManyRequests {
			status := 0
			if r3 != nil {
				status = r3.StatusCode
				r3.Body.Close()
			}
			t.Fatalf("expected HTTP 429, got %d", status)
		}
		var body struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.NewDecoder(r3.Body).Decode(&body)
		r3.Body.Close()
		if body.Error.Code != "RATE_LIMITED" {
			t.Fatalf("expected RATE_LIMITED, got %q", body.Error.Code)
		}

		// userB can still connect.
		cb, rb, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "token=b"), nil)
		if err != nil {
			t.Fatalf("dial userB failed: %v", err)
		}
		if rb != nil {
			rb.Body.Close()
		}
		cb.Close()
	})

	t.Run("enforces global connection limit and releases slot on close", func(t *testing.T) {
		hub := NewHubWithOptions(testLogger(), HubOptions{
			MaxConnections:        2,
			MaxConnectionsPerUser: 5,
		})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			hub.Run(ctx)
			close(done)
		}()
		defer func() {
			cancel()
			<-done
		}()

		srv := httptest.NewServer(hub.ServeWS(validator, nil, nil))
		defer srv.Close()

		c1, r1, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "token=a"), nil)
		if err != nil {
			t.Fatalf("dial 1 failed: %v", err)
		}
		if r1 != nil {
			r1.Body.Close()
		}
		c2, r2, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "token=b"), nil)
		if err != nil {
			t.Fatalf("dial 2 failed: %v", err)
		}
		if r2 != nil {
			r2.Body.Close()
		}
		defer c2.Close()

		c3, r3, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "token=b"), nil)
		if err == nil {
			_ = c3.Close()
			t.Fatal("expected 3rd global connection to be rejected")
		}
		if r3 == nil || r3.StatusCode != http.StatusTooManyRequests {
			t.Fatalf("expected HTTP 429, got %v", r3)
		}
		r3.Body.Close()

		// Closing c1 frees a global slot.
		_ = c1.Close()
		waitForCondition(t, time.Second, func() bool {
			return hub.RoomSubscriberCount(UserRoom(userA)) == 0
		}, "userA unregistered after close")

		c4, r4, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "token=a"), nil)
		if err != nil {
			t.Fatalf("expected new connection to succeed after slot freed: %v", err)
		}
		if r4 != nil {
			r4.Body.Close()
		}
		c4.Close()
	})
}

func TestHubInboundRateLimitAndDisconnect(t *testing.T) {
	userID := uuid.New()
	validator := func(_ context.Context, _ string) (uuid.UUID, error) {
		return userID, nil
	}

	var handled atomic.Int32
	onMsg := func(_ context.Context, _ uuid.UUID, _ ClientMessage) {
		handled.Add(1)
	}

	hub := NewHubWithOptions(testLogger(), HubOptions{
		MaxInboundMsgsPerWindow: 2,
		InboundRateWindow:       10 * time.Second,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		hub.Run(ctx)
		close(done)
	}()
	defer func() {
		cancel()
		<-done
	}()

	srv := httptest.NewServer(hub.ServeWS(validator, nil, onMsg))
	defer srv.Close()

	conn, resp, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "token=ok"), nil)
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	if resp != nil {
		resp.Body.Close()
	}
	defer conn.Close()

	msg := ClientMessage{Type: "gps.ping", ViajeID: "v1"}
	// 2 allowed messages + 2 rate-limited warnings + 3rd violation triggers close.
	for i := 0; i < 5; i++ {
		if err := conn.WriteJSON(msg); err != nil {
			t.Fatalf("write message %d failed: %v", i, err)
		}
	}

	// Read the RATE_LIMITED error envelopes.
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var gotRateLimited int
	for {
		var env EventEnvelope
		if err := conn.ReadJSON(&env); err != nil {
			break
		}
		if env.Type == "error" {
			payloadBytes, _ := json.Marshal(env.Payload)
			var errPayload map[string]string
			_ = json.Unmarshal(payloadBytes, &errPayload)
			if errPayload["code"] == "RATE_LIMITED" {
				gotRateLimited++
			}
		}
	}

	if gotRateLimited < 1 {
		t.Fatalf("expected at least 1 RATE_LIMITED error frame, got %d", gotRateLimited)
	}
	if got := handled.Load(); got != 2 {
		t.Fatalf("expected exactly 2 handled messages before rate limit, got %d", got)
	}

	waitForCondition(t, time.Second, func() bool {
		return hub.RoomSubscriberCount(UserRoom(userID)) == 0
	}, "abusive client disconnected and unregistered")
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func TestHubEvictsSlowClientAfterMaxDroppedMessages(t *testing.T) {
	var logBuf syncBuffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	hub := NewHubWithOptions(logger, HubOptions{
		MaxDroppedMessages: 3,
	})

	slowUser := uuid.New()
	slowClient := newClient(hub, nil, slowUser, 2, nil)
	room := TripRoom(uuid.New())
	hub.Subscribe(slowClient, room)

	// Fill the 2-slot send buffer: 0 dropped.
	hub.Publish(room, "trip.gps_updated", map[string]int{"seq": 1})
	hub.Publish(room, "trip.gps_updated", map[string]int{"seq": 2})
	if got := slowClient.droppedMsgs.Load(); got != 0 {
		t.Fatalf("droppedMsgs = %d, want 0 after buffer fill", got)
	}

	// Drop 2 messages (< MaxDroppedMessages=3): client stays subscribed.
	hub.Publish(room, "trip.gps_updated", map[string]int{"seq": 3})
	hub.Publish(room, "trip.gps_updated", map[string]int{"seq": 4})
	if got := slowClient.droppedMsgs.Load(); got != 2 {
		t.Fatalf("droppedMsgs = %d, want 2", got)
	}
	if got := hub.RoomSubscriberCount(room); got != 1 {
		t.Fatalf("RoomSubscriberCount = %d, want 1 before threshold", got)
	}

	// Drain 1 message and publish successfully: droppedMsgs must reset to 0.
	<-slowClient.send
	hub.Publish(room, "trip.gps_updated", map[string]int{"seq": 5})
	if got := slowClient.droppedMsgs.Load(); got != 0 {
		t.Fatalf("droppedMsgs = %d, want 0 after successful send", got)
	}

	// Saturate again and drop MaxDroppedMessages (3) consecutive times to trigger eviction.
	for i := 6; i <= 8; i++ {
		hub.Publish(room, "trip.gps_updated", map[string]int{"seq": i})
	}

	waitForCondition(t, time.Second, func() bool {
		return hub.RoomSubscriberCount(room) == 0
	}, "slow client evicted and unregistered from room")

	// Send channel should be closed after draining the 2 buffered frames.
	for i := 0; i < 2; i++ {
		if _, ok := <-slowClient.send; !ok {
			t.Fatalf("expected buffered frame %d before channel close", i)
		}
	}
	if _, ok := <-slowClient.send; ok {
		t.Fatal("expected slowClient.send channel to be closed after eviction")
	}
	if !strings.Contains(logBuf.String(), "evicting slow websocket client") {
		t.Fatalf("expected eviction warning log, got %q", logBuf.String())
	}
}
