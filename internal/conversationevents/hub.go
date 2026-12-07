// Package conversationevents distributes transient conversation activity to
// connected clients. Durable history remains owned by the conversation store.
package conversationevents

import (
	"sync"

	"voice-agent-system/internal/contracts"
)

// Hub fan-outs activity for one owner to all of that owner's connected clients.
// Subscribers are intentionally bounded: a slow browser must never delay an
// Agent turn or scheduled job.
type Hub struct {
	mu          sync.Mutex
	nextID      uint64
	subscribers map[string]map[uint64]chan contracts.Event
}

func NewHub() *Hub {
	return &Hub{subscribers: make(map[string]map[uint64]chan contracts.Event)}
}

// Subscribe returns a live-only event stream and a cancellation function.
func (h *Hub) Subscribe(ownerID string) (<-chan contracts.Event, func()) {
	channel := make(chan contracts.Event, 128)
	if h == nil || ownerID == "" {
		close(channel)
		return channel, func() {}
	}

	h.mu.Lock()
	id := h.nextID
	h.nextID++
	if h.subscribers[ownerID] == nil {
		h.subscribers[ownerID] = make(map[uint64]chan contracts.Event)
	}
	h.subscribers[ownerID][id] = channel
	h.mu.Unlock()

	var once sync.Once
	return channel, func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			items := h.subscribers[ownerID]
			current, ok := items[id]
			if !ok {
				return
			}
			delete(items, id)
			if len(items) == 0 {
				delete(h.subscribers, ownerID)
			}
			close(current)
		})
	}
}

// Publish sends an event to currently connected clients. Events are dropped
// for an individual slow client; the final durable message can always be read
// back from the conversation API.
func (h *Hub) Publish(ownerID string, event contracts.Event) {
	if h == nil || ownerID == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, subscriber := range h.subscribers[ownerID] {
		select {
		case subscriber <- event:
		default:
		}
	}
}
