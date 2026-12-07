package usage

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"voice-agent-system/internal/config"
)

func TestServiceSendsStructuredEvent(t *testing.T) {
	received := make(chan Event, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var event Event
		if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
			t.Errorf("decode event: %v", err)
			return
		}
		received <- event
	}))
	defer server.Close()

	service := New(config.UsageStatsConfig{Enabled: true, Endpoint: server.URL, Timeout: time.Second})
	service.Track(Event{Name: "test.event", IP: "127.0.0.1", Properties: map[string]any{"method": "GET"}})
	defer service.Close()
	select {
	case event := <-received:
		if event.Name != "test.event" || event.IP == "" {
			t.Fatalf("event = %#v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for usage event")
	}
}

func TestHashUserIDIsStableAndOpaque(t *testing.T) {
	if first, second := HashUserID("alice"), HashUserID("alice"); first != second || first == "alice" {
		t.Fatalf("hashes = %q, %q", first, second)
	}
}
