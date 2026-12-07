package ws

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"time"

	"nhooyr.io/websocket"

	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/platform/telemetry"
)

// Binary audio framing rides WS binary frames with a 5-byte header:
// [frameType:1][sequence:4 BE]. The JSON boundary event (TTSBoundary) is
// written first so clients can pair metadata with the following frame.
const (
	audioFrameTypeTTS uint8 = 0xA2
)

func writeEvent(ctx context.Context, conn *websocket.Conn, event contracts.Event) error {
	if len(event.Binary) > 0 {
		frame := make([]byte, 5+len(event.Binary))
		frame[0] = audioFrameTypeTTS
		binary.BigEndian.PutUint32(frame[1:5], uint32(event.BinarySequence))
		copy(frame[5:], event.Binary)
		return conn.Write(ctx, websocket.MessageBinary, frame)
	}
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	return conn.Write(ctx, websocket.MessageText, data)
}

func writeEvents(ctx context.Context, conn *websocket.Conn, events []contracts.Event) error {
	for _, event := range events {
		if err := writeEvent(ctx, conn, event); err != nil {
			return err
		}
	}
	return nil
}

func hasRetryableInputFailure(events []contracts.Event) bool {
	for _, event := range events {
		if event.Type != contracts.EventTurnFailed {
			continue
		}
		switch payload := event.Payload.(type) {
		case contracts.TurnFailedPayload:
			if payload.Retryable && isRetryableInputFailureStage(payload.Stage) {
				return true
			}
		case *contracts.TurnFailedPayload:
			if payload != nil && payload.Retryable && isRetryableInputFailureStage(payload.Stage) {
				return true
			}
		case map[string]any:
			retryable, _ := payload["retryable"].(bool)
			stage, _ := payload["stage"].(string)
			if retryable && isRetryableInputFailureStage(stage) {
				return true
			}
		}
	}
	return false
}

func isRetryableInputFailureStage(stage string) bool {
	return stage == "audio" || stage == "asr"
}

func (h *Handler) writeTurnFailed(ctx context.Context, conn *websocket.Conn, correlationID string, stage string, message string) error {
	return h.writeTurnFailedWithRetry(ctx, conn, correlationID, stage, message, false)
}

func (h *Handler) writeTurnFailedWithRetry(ctx context.Context, conn *websocket.Conn, correlationID string, stage string, message string, retryable bool) error {
	traceID := telemetry.TraceID(ctx)
	return writeEvent(ctx, conn, contracts.Event{
		ID:            telemetry.NewEventID(),
		CorrelationID: correlationID,
		Type:          contracts.EventTurnFailed,
		TraceID:       traceID,
		Payload: contracts.TurnFailedPayload{
			Stage:       stage,
			Retryable:   retryable,
			UserMessage: message,
			TraceID:     traceID,
		},
		CreatedAt: time.Now().UTC(),
	})
}
