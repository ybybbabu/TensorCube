package speech

import (
	"time"

	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/platform/telemetry"
)

func (s *Service) event(correlationID string, typ contracts.EventType, conversationID string, turnID string, traceID string, payload any) contracts.Event {
	return contracts.Event{
		ID:             telemetry.NewEventID(),
		CorrelationID:  correlationID,
		Type:           typ,
		ConversationID: conversationID,
		TurnID:         turnID,
		TraceID:        traceID,
		Payload:        payload,
		CreatedAt:      time.Now().UTC(),
	}
}

func (s *Service) failed(correlationID string, conversationID string, turnID string, traceID string, stage string, message string) contracts.Event {
	return s.failedWithRetryable(correlationID, conversationID, turnID, traceID, stage, message, isRetryableInputStage(stage))
}

func (s *Service) failedWithRetryable(correlationID string, conversationID string, turnID string, traceID string, stage string, message string, retryable bool) contracts.Event {
	return s.event(correlationID, contracts.EventTurnFailed, conversationID, turnID, traceID, contracts.TurnFailedPayload{
		Stage:       stage,
		Retryable:   retryable,
		UserMessage: message,
		TraceID:     traceID,
	})
}

func isRetryableInputStage(stage string) bool {
	return stage == "audio" || stage == "asr"
}
