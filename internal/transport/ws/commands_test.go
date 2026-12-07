package ws

import (
	"encoding/json"
	"testing"
)

func TestDecodeStartTurnPayloadAcceptsSerializedProviderConfig(t *testing.T) {
	cmd := commandEnvelope{
		Payload: json.RawMessage(`{
			"agent_id": "agent-1",
			"codec": "pcm",
			"provider": {
				"id": "provider-1",
				"name": "Custom provider",
				"protocol": "openai-chat",
				"base_url": "https://example.com/v1",
				"api_key": "secret",
				"model": "model-1",
				"reasoning_effort": "medium",
				"max_context_tokens": 128000
			}
		}`),
	}

	payload, err := decodeStartTurnPayload(cmd)
	if err != nil {
		t.Fatalf("decode start turn payload: %v", err)
	}
	if payload.Provider == nil {
		t.Fatal("provider is nil")
	}
	if payload.Provider.BaseURL != "https://example.com/v1" || payload.Provider.MaxContextTokens != 128000 {
		t.Fatalf("provider = %#v", payload.Provider)
	}
}
