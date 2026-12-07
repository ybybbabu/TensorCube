package conversationevents

import (
	"testing"
	"time"

	"voice-agent-system/internal/contracts"
)

func TestHubDeliversEventsOnlyToMatchingOwner(t *testing.T) {
	hub := NewHub()
	ownerEvents, unsubscribe := hub.Subscribe("owner-a")
	defer unsubscribe()
	otherEvents, unsubscribeOther := hub.Subscribe("owner-b")
	defer unsubscribeOther()

	hub.Publish("owner-a", contracts.Event{ID: "event-a", Type: contracts.EventTurnStarted})
	select {
	case event := <-ownerEvents:
		if event.ID != "event-a" {
			t.Fatalf("event ID = %q, want event-a", event.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("expected owner event")
	}
	select {
	case event := <-otherEvents:
		t.Fatalf("unexpected cross-owner event: %#v", event)
	case <-time.After(20 * time.Millisecond):
	}
}

func TestHubUnsubscribeClosesStream(t *testing.T) {
	hub := NewHub()
	events, unsubscribe := hub.Subscribe("owner-a")
	unsubscribe()
	_, open := <-events
	if open {
		t.Fatal("events stream remains open after unsubscribe")
	}
}
