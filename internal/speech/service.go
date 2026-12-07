package speech

import (
	"context"
	"errors"
	"strings"

	"voice-agent-system/internal/capabilities"
	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/platform/telemetry"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/skills"

	"go.opentelemetry.io/otel/attribute"
)

var errPipelineFailed = errors.New("speech pipeline failed")

// Service 编排批量 ASR、LLM 和 TTS，生成可推送给客户端的事件流。
// Conversation、Turn 和 Message 的持久化由外围 Conversation Host 负责。
type Service struct {
	asr    provider.ASR
	llm    provider.LLM
	tts    provider.TTS
	skills *skills.Catalog
	caps   *capabilities.Registry
}

// NewService 创建语音交互流水线服务。
func NewService(asr provider.ASR, llm provider.LLM, tts provider.TTS) *Service {
	return NewServiceWithCapabilities(asr, llm, tts, nil)
}

func NewServiceWithCapabilities(asr provider.ASR, llm provider.LLM, tts provider.TTS, registry *capabilities.Registry) *Service {
	catalog, _ := skills.NewUserCatalog()
	return &Service{asr: asr, llm: llm, tts: tts, skills: catalog, caps: registry}
}

// RunTurn 执行一次不拥有持久化状态的批量交互。
func (s Service) RunTurn(ctx context.Context, input RunTurnInput) ([]contracts.Event, error) {
	if input.ConversationID == "" || input.TurnID == "" || input.Agent.ID == "" {
		return nil, errors.New("missing conversation, turn, or agent execution context")
	}
	// Resolve once so replacing a provider cannot change an in-flight turn.
	if s.caps != nil {
		if s.asr == nil && strings.TrimSpace(input.TextInput) == "" {
			active, _ := s.caps.ResolveASR("")
			s.asr, _ = active.(provider.ASR)
		}
		if s.tts == nil && wantsAudio(input.OutputMode) {
			active, _ := s.caps.ResolveTTS("")
			s.tts, _ = active.(provider.TTS)
			if s.tts == nil && input.OutputMode != "audio" {
				input.OutputMode = "text"
			}
		}
	}
	ctx, span := telemetry.Tracer("voice-agent-system/internal/speech").Start(ctx, "speech.run_turn")
	defer span.End()
	span.SetAttributes(
		attribute.String("agent.id", input.AgentID),
		attribute.String("conversation.id", input.ConversationID),
		attribute.String("audio.codec", input.Codec),
		attribute.Int("audio.sample_rate", input.SampleRate),
		attribute.Int("audio.channels", input.Channels),
	)
	traceID := input.TraceID
	if traceID == "" {
		traceID = telemetry.TraceID(ctx)
	}
	events := make([]contracts.Event, 0, 8)
	emit := func(event contracts.Event) error {
		events = append(events, event)
		if input.EventSink != nil {
			return input.EventSink(ctx, event)
		}
		return nil
	}
	makeEvent := func(typ contracts.EventType, payload any) contracts.Event {
		return s.event(input.CommandID, typ, input.ConversationID, input.TurnID, traceID, payload)
	}
	makeBinaryEvent := func(typ contracts.EventType, payload any, audio []byte, sequence int) contracts.Event {
		event := s.event(input.CommandID, typ, input.ConversationID, input.TurnID, traceID, payload)
		event.Binary = audio
		event.BinarySequence = int32(sequence)
		return event
	}
	if err := emit(makeEvent(contracts.EventTurnStarted, nil)); err != nil {
		return events, err
	}

	finalTranscript, err := s.resolveUserTranscript(ctx, input, traceID, emit)
	if err != nil {
		if errors.Is(err, errPipelineFailed) {
			return events, nil
		}
		return events, err
	}
	prompt, _, _, err := resolveSkillPrompt(s.skills, finalTranscript)
	if err != nil {
		if emitErr := emit(s.failed(input.CommandID, input.ConversationID, input.TurnID, traceID, "agent", err.Error())); emitErr != nil {
			return events, emitErr
		}
		return events, nil
	}

	llmEvents, assistantText, err := s.runLLM(ctx, input.Agent, prompt, input.History, input.Messages)
	if err != nil {
		if emitErr := emit(s.failed(input.CommandID, input.ConversationID, input.TurnID, traceID, "llm", err.Error())); emitErr != nil {
			return events, emitErr
		}
		return events, nil
	}
	for _, llmEvent := range llmEvents {
		if llmEvent.Thought != "" {
			if err := emit(makeEvent(contracts.EventLLMThoughtDelta, contracts.LLMDeltaPayload{Text: llmEvent.Thought})); err != nil {
				return events, err
			}
		}
		if llmEvent.Delta != "" {
			if err := emit(makeEvent(contracts.EventLLMDelta, contracts.LLMDeltaPayload{Text: llmEvent.Delta})); err != nil {
				return events, err
			}
		}
	}
	if err := emit(makeEvent(contracts.EventAssistantMessageCommitted, map[string]string{"text": assistantText})); err != nil {
		return events, err
	}
	if !wantsAudio(input.OutputMode) {
		if err := emit(makeEvent(contracts.EventTurnCompleted, nil)); err != nil {
			return events, err
		}
		return events, nil
	}

	ttsEvents, err := s.runTTS(ctx, input.Agent, assistantText)
	if err != nil {
		if emitErr := emit(s.failed(input.CommandID, input.ConversationID, input.TurnID, traceID, "tts", err.Error())); emitErr != nil {
			return events, emitErr
		}
		return events, nil
	}
	for _, ttsEvent := range ttsEvents {
		if err := emit(makeBinaryEvent(contracts.EventTTSChunk, contracts.TTSBoundary{Sequence: ttsEvent.Sequence, Codec: ttsEvent.Codec, SampleRate: ttsEvent.SampleRate, Channels: ttsEvent.Channels}, ttsEvent.Audio, ttsEvent.Sequence)); err != nil {
			return events, err
		}
	}
	if err := emit(makeEvent(contracts.EventTurnCompleted, nil)); err != nil {
		return events, err
	}
	return events, nil
}

func (s *Service) resolveUserTranscript(ctx context.Context, input RunTurnInput, traceID string, emit func(contracts.Event) error) (string, error) {
	if text := strings.TrimSpace(input.TextInput); text != "" {
		// Typed input is a committed user message, not an ASR result.
		return text, emit(s.event(input.CommandID, contracts.EventUserMessageCommitted, input.ConversationID, input.TurnID, traceID, contracts.TranscriptPayload{Text: text, Stability: 1}))
	}

	input, publicAudioErr, err := normalizeInputAudio(input)
	if err != nil {
		if emitErr := emit(s.failed(input.CommandID, input.ConversationID, input.TurnID, traceID, "audio", publicAudioErr)); emitErr != nil {
			return "", emitErr
		}
		return "", errPipelineFailed
	}

	asrEvents, finalTranscript, err := s.runASR(ctx, input)
	for _, asrEvent := range asrEvents {
		eventType := contracts.EventASRPartial
		if asrEvent.Type == "final" {
			eventType = contracts.EventASRFinal
		}
		if sinkErr := emit(s.event(input.CommandID, eventType, input.ConversationID, input.TurnID, traceID, contracts.TranscriptPayload{Text: asrEvent.Text, Stability: asrEvent.Stability})); sinkErr != nil {
			return "", sinkErr
		}
		if asrEvent.Type == "final" {
			// The finalized transcript is a committed user message.
			if sinkErr := emit(s.event(input.CommandID, contracts.EventUserMessageCommitted, input.ConversationID, input.TurnID, traceID, contracts.TranscriptPayload{Text: asrEvent.Text, Stability: asrEvent.Stability})); sinkErr != nil {
				return "", sinkErr
			}
		}
	}
	if err != nil {
		if emitErr := emit(s.failed(input.CommandID, input.ConversationID, input.TurnID, traceID, "asr", err.Error())); emitErr != nil {
			return "", emitErr
		}
		return "", errPipelineFailed
	}
	return finalTranscript, nil
}
