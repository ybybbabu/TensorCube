package acp

import (
	"context"
	"testing"
	"time"
)

func TestHTTPConnectionEnqueueKeepsLatestEventWithoutBlocking(t *testing.T) {
	connection := &httpConnection{
		ctx:      context.Background(),
		general:  make(chan []byte, 1),
		sessions: map[string]chan []byte{"session-1": make(chan []byte, 1)},
		done:     make(chan struct{}),
	}
	stream := connection.sessionStream("session-1")
	stream <- []byte("stale")

	finished := make(chan struct{})
	go func() {
		connection.enqueue("session-1", []byte("latest"))
		close(finished)
	}()

	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("enqueue blocked behind a full session stream")
	}

	select {
	case received := <-stream:
		if string(received) != "latest" {
			t.Fatalf("received = %q, want latest event", received)
		}
	default:
		t.Fatal("session stream has no retained event")
	}
}
