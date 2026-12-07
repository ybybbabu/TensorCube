package acp

import (
	"context"
	"encoding/json"
	"testing"

	"voice-agent-system/internal/provider"
)

func TestRPCPeerWaitsForPermissionResponse(t *testing.T) {
	requests := make(chan message, 1)
	peer := newRPCPeer(func(request message) error {
		requests <- request
		return nil
	})
	done := make(chan struct{})
	go func() {
		request := <-requests
		var params requestPermissionParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			t.Errorf("permission params: %v", err)
			return
		}
		if params.ToolCall.Name != "calculator" || params.SessionID != "session-1" {
			t.Errorf("permission request = %#v", params)
		}
		peer.resolve(message{ID: request.ID, Result: map[string]any{
			"outcome": map[string]any{"outcome": "selected", "optionId": "allow_once"},
		}})
		close(done)
	}()
	decision, err := peer.RequestPermission(context.Background(), "session-1", provider.ApprovalRequest{ID: "call-1", ToolName: "calculator", Arguments: json.RawMessage(`{"expression":"2+2"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if decision != provider.PermissionAllowOnce {
		t.Fatalf("decision = %q", decision)
	}
	<-done
}
