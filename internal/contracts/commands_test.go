package contracts

import (
	"encoding/json"
	"testing"
)

func TestStartTurnPayloadCarriesPCMEncoding(t *testing.T) {
	raw := []byte(`{
		"agent_id":"agent_123",
		"audio_text":"typed request",
		"codec":"pcm",
		"encoding":"pcm_s16le",
		"sample_rate":16000,
		"channels":1,
		"output_mode":"audio_text",
		"can_play_audio":true,
		"can_show_text":true,
		"duplex":false
	}`)
	var payload StartTurnPayload

	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal start turn payload: %v", err)
	}

	if payload.Encoding != "pcm_s16le" {
		t.Fatalf("encoding = %q, want pcm_s16le", payload.Encoding)
	}
	if payload.AudioText != "typed request" {
		t.Fatalf("audio_text = %q, want typed request", payload.AudioText)
	}
}
