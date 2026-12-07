package ws

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"time"

	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/provider"
)

type commandEnvelope struct {
	ID             string                `json:"id"`
	Type           contracts.CommandType `json:"type"`
	ConversationID string                `json:"conversation_id,omitempty"`
	TurnID         string                `json:"turn_id,omitempty"`
	DeviceID       string                `json:"device_id,omitempty"`
	// V is the client's protocol version. The server currently speaks only
	// version 1 and ignores other values; the field reserves the handshake
	// surface for future revisions.
	V       int             `json:"v,omitempty"`
	Payload json.RawMessage `json:"payload"`
	SentAt  time.Time       `json:"sent_at"`
}

type startTurnPayload struct {
	AgentID      string                      `json:"agent_id"`
	AudioText    string                      `json:"audio_text"`
	Codec        string                      `json:"codec"`
	Encoding     string                      `json:"encoding"`
	SampleRate   int                         `json:"sample_rate"`
	Channels     int                         `json:"channels"`
	OutputMode   string                      `json:"output_mode"`
	CanPlayAudio bool                        `json:"can_play_audio"`
	CanShowText  bool                        `json:"can_show_text"`
	Duplex       bool                        `json:"duplex"`
	ProviderID   string                      `json:"provider_id,omitempty"`
	Model        string                      `json:"model,omitempty"`
	Provider     *provider.LLMProviderConfig `json:"provider,omitempty"`
	// MaxOutputTokens overrides the selected model's output cap for this turn
	// when the frontend knows a per-model value the server config lacks.
	MaxOutputTokens    int                         `json:"max_output_tokens,omitempty"`
	ToolPermissionMode string                      `json:"tool_permission_mode,omitempty"`
	ReferenceContext   []contracts.PromptReference `json:"reference_context,omitempty"`
	Images             []provider.ImageInput       `json:"images,omitempty"`
}

type startVoiceInputPayload struct {
	Codec        string `json:"codec"`
	Encoding     string `json:"encoding"`
	SampleRate   int    `json:"sample_rate"`
	Channels     int    `json:"channels"`
	ManualPrefix string `json:"manual_prefix"`
}

type stopVoiceInputPayload struct {
	VoiceSessionID string `json:"voice_session_id"`
	LastSequence   int    `json:"last_sequence"`
	Reason         string `json:"reason"`
}

type toolApprovalResponsePayload struct {
	ID       string `json:"id"`
	Decision string `json:"decision"`
}

type audioChunkPayload struct {
	sequence   int
	codec      string
	sampleRate int
	channels   int
	data       []byte
}

func decodeCommand(data []byte) (commandEnvelope, error) {
	var cmd commandEnvelope
	if err := decodeStrictJSON(data, &cmd); err != nil {
		return commandEnvelope{}, errors.New("invalid JSON: " + err.Error())
	}
	if cmd.Type == "" {
		return cmd, errors.New("missing type")
	}
	return cmd, nil
}

func decodeStartTurnPayload(cmd commandEnvelope) (startTurnPayload, error) {
	if len(cmd.Payload) == 0 {
		return startTurnPayload{}, errors.New("missing payload")
	}
	var payload startTurnPayload
	if err := decodeStrictJSON(cmd.Payload, &payload); err != nil {
		return startTurnPayload{}, errors.New("invalid payload: " + err.Error())
	}
	if payload.AgentID == "" {
		return startTurnPayload{}, errors.New("missing payload.agent_id")
	}
	return payload, nil
}

func decodeStartVoiceInputPayload(cmd commandEnvelope) (startVoiceInputPayload, error) {
	if len(cmd.Payload) == 0 {
		return startVoiceInputPayload{}, errors.New("missing payload")
	}
	var payload startVoiceInputPayload
	if err := decodeStrictJSON(cmd.Payload, &payload); err != nil {
		return startVoiceInputPayload{}, errors.New("invalid payload: " + err.Error())
	}
	if payload.Codec == "" {
		payload.Codec = "pcm"
	}
	if payload.SampleRate == 0 {
		payload.SampleRate = 16000
	}
	if payload.Channels == 0 {
		payload.Channels = 1
	}
	return payload, nil
}

func decodeStopVoiceInputPayload(cmd commandEnvelope) (stopVoiceInputPayload, error) {
	if len(cmd.Payload) == 0 {
		return stopVoiceInputPayload{}, errors.New("missing payload")
	}
	var payload stopVoiceInputPayload
	if err := decodeStrictJSON(cmd.Payload, &payload); err != nil {
		return stopVoiceInputPayload{}, errors.New("invalid payload: " + err.Error())
	}
	if payload.VoiceSessionID == "" {
		return stopVoiceInputPayload{}, errors.New("missing payload.voice_session_id")
	}
	if payload.Reason == "" {
		payload.Reason = "user"
	}
	return payload, nil
}

func decodeAudioChunkPayload(cmd commandEnvelope) (audioChunkPayload, error) {
	if len(cmd.Payload) == 0 {
		return audioChunkPayload{}, errors.New("missing payload")
	}
	var payload contracts.AudioChunkPayload
	if err := decodeStrictJSON(cmd.Payload, &payload); err != nil {
		return audioChunkPayload{}, errors.New("invalid payload: " + err.Error())
	}
	if payload.DataBase64 == "" {
		return audioChunkPayload{}, errors.New("missing payload.data_base64")
	}
	data, err := base64.StdEncoding.DecodeString(payload.DataBase64)
	if err != nil {
		return audioChunkPayload{}, errors.New("invalid payload.data_base64")
	}
	return audioChunkPayload{
		sequence:   payload.Sequence,
		codec:      payload.Codec,
		sampleRate: payload.SampleRate,
		channels:   payload.Channels,
		data:       data,
	}, nil
}

func decodeToolApprovalResponsePayload(cmd commandEnvelope) (toolApprovalResponsePayload, error) {
	if len(cmd.Payload) == 0 {
		return toolApprovalResponsePayload{}, errors.New("missing payload")
	}
	var payload toolApprovalResponsePayload
	if err := decodeStrictJSON(cmd.Payload, &payload); err != nil {
		return toolApprovalResponsePayload{}, errors.New("invalid payload: " + err.Error())
	}
	if payload.ID == "" || payload.Decision == "" {
		return toolApprovalResponsePayload{}, errors.New("payload.id and payload.decision are required")
	}
	if _, ok := provider.ParsePermissionDecision(payload.Decision); !ok {
		return toolApprovalResponsePayload{}, errors.New("invalid payload.decision")
	}
	return payload, nil
}

func decodeStrictJSON(data []byte, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("multiple JSON values")
	}
	return nil
}

func commandID(cmd commandEnvelope) string {
	if cmd.ID != "" {
		return cmd.ID
	}
	return "ws_cmd"
}

func pendingKey(cmd commandEnvelope) (string, error) {
	if cmd.TurnID != "" {
		return cmd.TurnID, nil
	}
	if cmd.ID != "" {
		return cmd.ID, nil
	}
	return "", errors.New("missing turn_id")
}
