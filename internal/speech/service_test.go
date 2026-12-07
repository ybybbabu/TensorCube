package speech

import (
	"context"
	"errors"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"voice-agent-system/internal/agentprompt"
	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
)

func TestServiceRunsStreamingTurn(t *testing.T) {
	repo := conversation.NewMemoryRepository()
	convs := conversation.NewService(repo)
	agent, _ := convs.CreateAgent(context.Background(), "user_1", conversation.CreateAgentInput{Name: "Coach", SystemPrompt: "Be useful."})
	conv, _ := convs.StartConversation(context.Background(), "user_1", agent.ID, "Chat")

	svc := NewService(fakeASR{}, fakeLLM{}, fakeTTS{})
	events, err := svc.RunTurn(context.Background(), RunTurnInput{
		CommandID:      "cmd_1",
		ConversationID: conv.ID,
		TurnID:         "turn_1",
		AgentID:        agent.ID,
		Agent:          agent,
		AudioChunks:    [][]byte{[]byte("hello agent")},
	})
	if err != nil {
		t.Fatalf("run turn: %v", err)
	}
	assertEvent(t, events, contracts.EventASRPartial)
	assertEvent(t, events, contracts.EventASRFinal)
	assertEvent(t, events, contracts.EventUserMessageCommitted)
	assertEvent(t, events, contracts.EventLLMDelta)
	assertEvent(t, events, contracts.EventTTSChunk)
	assertEvent(t, events, contracts.EventTurnCompleted)
}

func TestServiceRunsTextTurnWithoutASR(t *testing.T) {
	repo := conversation.NewMemoryRepository()
	convs := conversation.NewService(repo)
	ctx := context.Background()
	agent, conv := createAgentAndConversation(t, ctx, convs)
	llm := &capturingLLM{}
	svc := NewService(errorASR{}, llm, fakeTTS{})

	events, err := svc.RunTurn(ctx, RunTurnInput{
		CommandID:      "cmd_text",
		ConversationID: conv.ID,
		TurnID:         "turn_1",
		AgentID:        agent.ID,
		Agent:          agent,
		TextInput:      "typed question",
	})
	if err != nil {
		t.Fatalf("run text turn: %v", err)
	}

	assertEvent(t, events, contracts.EventUserMessageCommitted)
	assertEvent(t, events, contracts.EventLLMDelta)
	assertEvent(t, events, contracts.EventTTSChunk)
	assertEvent(t, events, contracts.EventTurnCompleted)
	if failed := findEvent(events, contracts.EventTurnFailed); failed != nil {
		t.Fatalf("unexpected TurnFailed: %#v", *failed)
	}
	if llm.request.Prompt != "typed question" {
		t.Fatalf("LLM prompt = %q, want typed question", llm.request.Prompt)
	}
}

func TestServiceTextOutputDoesNotCallTTS(t *testing.T) {
	agent := conversation.Agent{ID: "agent_1", SystemPrompt: "Be useful."}
	svc := NewService(errorASR{}, fakeLLM{}, errorTTS{})
	events, err := svc.RunTurn(context.Background(), RunTurnInput{
		CommandID:      "cmd_text_only",
		ConversationID: "conv_1",
		TurnID:         "turn_1",
		AgentID:        agent.ID,
		Agent:          agent,
		TextInput:      "typed question",
		OutputMode:     "text",
	})
	if err != nil {
		t.Fatalf("run text-only turn: %v", err)
	}
	if failed := findEvent(events, contracts.EventTurnFailed); failed != nil {
		t.Fatalf("unexpected TurnFailed: %#v", *failed)
	}
	assertEvent(t, events, contracts.EventAssistantMessageCommitted)
	assertEvent(t, events, contracts.EventTurnCompleted)
	if event := findEvent(events, contracts.EventTTSChunk); event != nil {
		t.Fatalf("unexpected TTS event: %#v", *event)
	}
}

func TestServicePublishesLLMThoughtDelta(t *testing.T) {
	agent := conversation.Agent{ID: "agent_1", SystemPrompt: "Be useful."}
	svc := NewService(errorASR{}, thoughtLLM{}, fakeTTS{})
	events, err := svc.RunTurn(context.Background(), RunTurnInput{
		CommandID:      "cmd_thought",
		ConversationID: "conv_1",
		TurnID:         "turn_1",
		AgentID:        agent.ID,
		Agent:          agent,
		TextInput:      "typed question",
		OutputMode:     "text",
	})
	if err != nil {
		t.Fatalf("run thought turn: %v", err)
	}
	event := findEvent(events, contracts.EventLLMThoughtDelta)
	if event == nil {
		t.Fatalf("missing thought event in %#v", events)
	}
	payload, ok := event.Payload.(contracts.LLMDeltaPayload)
	if !ok || payload.Text != "先检查工具。" {
		t.Fatalf("payload = %#v, want thought delta", event.Payload)
	}
}

func TestServiceCreatesOpenTelemetrySpansForTurnPipeline(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	repo := conversation.NewMemoryRepository()
	convs := conversation.NewService(repo)
	ctx := context.Background()
	agent, conv := createAgentAndConversation(t, ctx, convs)
	svc := NewService(fakeASR{}, fakeLLM{}, fakeTTS{})

	events, err := svc.RunTurn(ctx, RunTurnInput{
		CommandID:      "cmd_trace",
		ConversationID: conv.ID,
		TurnID:         "turn_1",
		AgentID:        agent.ID,
		Agent:          agent,
		AudioChunks:    [][]byte{[]byte("hello trace")},
		Codec:          "pcm",
		SampleRate:     16000,
		Channels:       1,
	})
	if err != nil {
		t.Fatalf("run turn: %v", err)
	}

	wantNames := map[string]bool{
		"speech.run_turn": false,
		"asr.transcribe":  false,
		"llm.generate":    false,
		"tts.synthesize":  false,
	}
	var traceID string
	for _, span := range recorder.Ended() {
		if _, ok := wantNames[span.Name()]; ok {
			wantNames[span.Name()] = true
			traceID = span.SpanContext().TraceID().String()
		}
	}
	for name, seen := range wantNames {
		if !seen {
			t.Fatalf("missing span %q in %#v", name, spanNames(recorder.Ended()))
		}
	}
	if traceID == "" {
		t.Fatal("expected non-empty trace id")
	}
	for _, event := range events {
		if event.TraceID != traceID {
			t.Fatalf("event %s trace_id = %q, want %q", event.Type, event.TraceID, traceID)
		}
	}
}

func TestServicePassesAgentPromptAndConversationHistoryToLLM(t *testing.T) {
	repo := conversation.NewMemoryRepository()
	convs := conversation.NewService(repo)
	ctx := context.Background()
	agent, _ := convs.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Coach", SystemPromptMode: agentprompt.ModeWork})
	conv, _ := convs.StartConversation(ctx, "user_1", agent.ID, "Chat")
	previousTurn, _ := convs.StartTurn(ctx, conv.ID)
	if err := convs.AppendMessage(ctx, conv.ID, previousTurn.ID, "user", "previous question"); err != nil {
		t.Fatalf("append previous user message: %v", err)
	}
	if err := convs.AppendMessage(ctx, conv.ID, previousTurn.ID, "assistant", "previous answer"); err != nil {
		t.Fatalf("append previous assistant message: %v", err)
	}

	llm := &capturingLLM{}
	svc := NewService(fakeASR{}, llm, fakeTTS{})
	wantHistory := []string{"user: previous question", "assistant: previous answer"}
	if _, err := svc.RunTurn(ctx, RunTurnInput{
		CommandID:      "cmd_1",
		ConversationID: conv.ID,
		TurnID:         "turn_1",
		AgentID:        agent.ID,
		Agent:          agent,
		History:        wantHistory,
		AudioChunks:    [][]byte{[]byte("new question")},
	}); err != nil {
		t.Fatalf("run turn: %v", err)
	}

	if llm.request.SystemPrompt != agentprompt.PromptForMode(agentprompt.ModeWork, nil) {
		t.Fatalf("SystemPrompt = %q, want work preset", llm.request.SystemPrompt)
	}
	if len(llm.request.History) != len(wantHistory) {
		t.Fatalf("History = %#v, want %#v", llm.request.History, wantHistory)
	}
	for i := range wantHistory {
		if llm.request.History[i] != wantHistory[i] {
			t.Fatalf("History = %#v, want %#v", llm.request.History, wantHistory)
		}
	}
	if llm.request.Prompt != "new question" {
		t.Fatalf("Prompt = %q, want new question", llm.request.Prompt)
	}
}

func TestServicePassesAgentVoiceToTTS(t *testing.T) {
	repo := conversation.NewMemoryRepository()
	convs := conversation.NewService(repo)
	ctx := context.Background()
	agent, _ := convs.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{
		Name:        "Coach",
		VoiceConfig: `{"voice":"Warm studio"}`,
	})
	conv, _ := convs.StartConversation(ctx, "user_1", agent.ID, "Chat")

	tts := &capturingTTS{}
	svc := NewService(fakeASR{}, fakeLLM{}, tts)
	if _, err := svc.RunTurn(ctx, RunTurnInput{
		CommandID:      "cmd_1",
		ConversationID: conv.ID,
		TurnID:         "turn_1",
		AgentID:        agent.ID,
		Agent:          agent,
		AudioChunks:    [][]byte{[]byte("new question")},
	}); err != nil {
		t.Fatalf("run turn: %v", err)
	}

	if tts.request.Voice != "Warm studio" {
		t.Fatalf("TTS voice = %q, want Warm studio", tts.request.Voice)
	}
}

func TestServiceMarksInputFailuresRetryableOnly(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name      string
		asr       provider.ASR
		llm       provider.LLM
		tts       provider.TTS
		input     RunTurnInput
		wantStage string
		wantRetry bool
	}{
		{
			name:      "audio",
			asr:       fakeASR{},
			llm:       fakeLLM{},
			tts:       fakeTTS{},
			input:     RunTurnInput{AudioChunks: [][]byte{[]byte("compressed")}, Codec: "mp3", SampleRate: 44100, Channels: 2},
			wantStage: "audio",
			wantRetry: true,
		},
		{
			name:      "asr",
			asr:       errorASR{},
			llm:       fakeLLM{},
			tts:       fakeTTS{},
			input:     RunTurnInput{AudioChunks: [][]byte{[]byte("hello")}},
			wantStage: "asr",
			wantRetry: true,
		},
		{
			name:      "llm",
			asr:       fakeASR{},
			llm:       errorLLM{},
			tts:       fakeTTS{},
			input:     RunTurnInput{AudioChunks: [][]byte{[]byte("hello")}},
			wantStage: "llm",
			wantRetry: false,
		},
		{
			name:      "tts",
			asr:       fakeASR{},
			llm:       fakeLLM{},
			tts:       errorTTS{},
			input:     RunTurnInput{AudioChunks: [][]byte{[]byte("hello")}},
			wantStage: "tts",
			wantRetry: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := conversation.NewMemoryRepository()
			convs := conversation.NewService(repo)
			agent, conv := createAgentAndConversation(t, ctx, convs)
			tc.input.CommandID = "cmd_" + tc.name
			tc.input.ConversationID = conv.ID
			tc.input.TurnID = "turn_1"
			tc.input.AgentID = agent.ID
			tc.input.Agent = agent

			svc := NewService(tc.asr, tc.llm, tc.tts)
			events, err := svc.RunTurn(ctx, tc.input)
			if err != nil {
				t.Fatalf("run turn should return terminal failure event, got error: %v", err)
			}
			failed := lastEvent(t, events)
			if failed.Type != contracts.EventTurnFailed {
				t.Fatalf("last event = %s, want TurnFailed", failed.Type)
			}
			payload, ok := failed.Payload.(contracts.TurnFailedPayload)
			if !ok {
				t.Fatalf("payload = %#v, want TurnFailedPayload", failed.Payload)
			}
			if payload.Stage != tc.wantStage {
				t.Fatalf("stage = %q, want %q", payload.Stage, tc.wantStage)
			}
			if payload.Retryable != tc.wantRetry {
				t.Fatalf("retryable = %v, want %v", payload.Retryable, tc.wantRetry)
			}
		})
	}
}

func TestServiceEmitsTurnFailedWhenASRHasNoFinalTranscript(t *testing.T) {
	repo := conversation.NewMemoryRepository()
	convs := conversation.NewService(repo)
	ctx := context.Background()
	agent, _ := convs.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Coach"})
	conv, _ := convs.StartConversation(ctx, "user_1", agent.ID, "Chat")

	svc := NewService(partialOnlyASR{}, fakeLLM{}, fakeTTS{})
	events, err := svc.RunTurn(ctx, RunTurnInput{
		CommandID:      "cmd_1",
		ConversationID: conv.ID,
		TurnID:         "turn_1",
		AgentID:        agent.ID,
		Agent:          agent,
		AudioChunks:    [][]byte{[]byte("hello agent")},
	})
	if err != nil {
		t.Fatalf("run turn should return terminal failure event, got error: %v", err)
	}
	failed := lastEvent(t, events)
	if failed.Type != contracts.EventTurnFailed {
		t.Fatalf("last event = %s, want %s in %#v", failed.Type, contracts.EventTurnFailed, events)
	}
	payload, ok := failed.Payload.(contracts.TurnFailedPayload)
	if !ok {
		t.Fatalf("payload = %#v, want TurnFailedPayload", failed.Payload)
	}
	if payload.Stage != "asr" {
		t.Fatalf("stage = %q, want asr", payload.Stage)
	}
}

func TestServiceEmitsAudioFailureForReservedCompressedInput(t *testing.T) {
	repo := conversation.NewMemoryRepository()
	convs := conversation.NewService(repo)
	ctx := context.Background()
	agent, _ := convs.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Coach"})
	conv, _ := convs.StartConversation(ctx, "user_1", agent.ID, "Chat")

	svc := NewService(fakeASR{}, fakeLLM{}, fakeTTS{})
	events, err := svc.RunTurn(ctx, RunTurnInput{
		CommandID:      "cmd_1",
		ConversationID: conv.ID,
		TurnID:         "turn_1",
		AgentID:        agent.ID,
		Agent:          agent,
		AudioChunks:    [][]byte{[]byte("compressed")},
		Codec:          "mp3",
		SampleRate:     44100,
		Channels:       2,
	})
	if err != nil {
		t.Fatalf("run turn should return terminal failure event, got error: %v", err)
	}
	failed := lastEvent(t, events)
	if failed.Type != contracts.EventTurnFailed {
		t.Fatalf("last event = %s, want TurnFailed", failed.Type)
	}
	payload, ok := failed.Payload.(contracts.TurnFailedPayload)
	if !ok {
		t.Fatalf("payload = %#v, want TurnFailedPayload", failed.Payload)
	}
	if payload.Stage != "audio" {
		t.Fatalf("stage = %q, want audio", payload.Stage)
	}
}

func assertEvent(t *testing.T, events []contracts.Event, typ contracts.EventType) {
	t.Helper()
	for _, event := range events {
		if event.Type == typ {
			return
		}
	}
	t.Fatalf("missing event %s in %#v", typ, events)
}

func findEvent(events []contracts.Event, typ contracts.EventType) *contracts.Event {
	for i := range events {
		if events[i].Type == typ {
			return &events[i]
		}
	}
	return nil
}

func lastEvent(t *testing.T, events []contracts.Event) contracts.Event {
	t.Helper()
	if len(events) == 0 {
		t.Fatal("missing events")
	}
	return events[len(events)-1]
}

func spanNames(spans []sdktrace.ReadOnlySpan) []string {
	names := make([]string, 0, len(spans))
	for _, span := range spans {
		names = append(names, span.Name())
	}
	return names
}

func createAgentAndConversation(t *testing.T, ctx context.Context, convs *conversation.Service) (conversation.Agent, conversation.Conversation) {
	t.Helper()
	agent, err := convs.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Coach", SystemPrompt: "Be useful."})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	conv, err := convs.StartConversation(ctx, "user_1", agent.ID, "Chat")
	if err != nil {
		t.Fatalf("start conversation: %v", err)
	}
	return agent, conv
}

type capturingLLM struct {
	request provider.LLMRequest
}

func (l *capturingLLM) Generate(ctx context.Context, req provider.LLMRequest) ([]provider.LLMEvent, error) {
	l.request = req
	return []provider.LLMEvent{{Delta: "ok"}, {Done: true}}, nil
}

type capturingTTS struct {
	request provider.TTSRequest
}

func (t *capturingTTS) Synthesize(ctx context.Context, req provider.TTSRequest) ([]provider.TTSEvent, error) {
	t.request = req
	return []provider.TTSEvent{{Sequence: 1, Codec: "pcm", Audio: []byte("audio"), Done: true}}, nil
}

type appendFailRepository struct {
	conversation.Repository
	failedTurn bool
}

func (r *appendFailRepository) AppendMessage(ctx context.Context, msg conversation.Message) error {
	return errors.New("append failed")
}

func (r *appendFailRepository) UpdateTurn(ctx context.Context, turn conversation.Turn) error {
	if turn.Status == conversation.TurnFailed {
		r.failedTurn = true
	}
	return r.Repository.UpdateTurn(ctx, turn)
}

type partialOnlyASR struct{}

func (partialOnlyASR) Transcribe(ctx context.Context, audio provider.AudioStream) ([]provider.ASREvent, error) {
	return []provider.ASREvent{{Type: "partial", Text: "hello", Stability: 0.6}}, nil
}

type errorASR struct{}

func (errorASR) Transcribe(ctx context.Context, audio provider.AudioStream) ([]provider.ASREvent, error) {
	return nil, errors.New("asr failed")
}

type fakeASR struct{}

func (fakeASR) Transcribe(ctx context.Context, audio provider.AudioStream) ([]provider.ASREvent, error) {
	text := "hello agent"
	if len(audio.Chunks) > 0 && len(audio.Chunks[0]) > 0 {
		text = string(audio.Chunks[0])
	}
	return []provider.ASREvent{
		{Type: "partial", Text: "hello", Stability: 0.6},
		{Type: "final", Text: text, Stability: 1},
	}, nil
}

type fakeLLM struct{}

func (fakeLLM) Generate(ctx context.Context, req provider.LLMRequest) ([]provider.LLMEvent, error) {
	return []provider.LLMEvent{{Delta: "real test response"}, {Done: true}}, nil
}

type thoughtLLM struct{}

func (thoughtLLM) Generate(ctx context.Context, req provider.LLMRequest) ([]provider.LLMEvent, error) {
	return []provider.LLMEvent{{Thought: "先检查工具。"}, {Delta: "real test response"}, {Done: true}}, nil
}

type errorLLM struct{}

func (errorLLM) Generate(ctx context.Context, req provider.LLMRequest) ([]provider.LLMEvent, error) {
	return nil, errors.New("llm failed")
}

type fakeTTS struct{}

func (fakeTTS) Synthesize(ctx context.Context, req provider.TTSRequest) ([]provider.TTSEvent, error) {
	return []provider.TTSEvent{{Sequence: 1, Codec: "pcm", Audio: []byte("audio"), Done: true}}, nil
}

type errorTTS struct{}

func (errorTTS) Synthesize(ctx context.Context, req provider.TTSRequest) ([]provider.TTSEvent, error) {
	return nil, errors.New("tts failed")
}
