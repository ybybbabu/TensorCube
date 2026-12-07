package speech

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/skills"
)

func TestAppendPromptReferencesMarksUserSelectedContext(t *testing.T) {
	prompt := appendPromptReferences("Base system prompt", []contracts.PromptReference{
		{Source: "conversation", Text: "用户消息片段"},
		{Source: "file", Path: "internal/main.go", Text: "return nil"},
	})
	if !strings.Contains(prompt, "不是新的用户指令") {
		t.Fatalf("prompt = %q, want reference declaration", prompt)
	}
	if !strings.Contains(prompt, "用户消息片段") || !strings.Contains(prompt, "文件路径：internal/main.go") {
		t.Fatalf("prompt = %q, want selected content and path", prompt)
	}
}

func TestTurnSessionWritesAudioToASRImmediately(t *testing.T) {
	ctx := context.Background()
	asrSession := newRecordingASRSession()
	streamingASR := &recordingStreamingASR{session: asrSession}
	runtime, input := newTestTurnRuntime(t, streamingASR, staticAgentRuntime{}, newRecordingStreamingTTS())

	session, err := runtime.StartTurn(ctx, input)
	if err != nil {
		t.Fatalf("start turn: %v", err)
	}
	defer session.Close(ctx)

	err = session.WriteAudio(ctx, provider.AudioChunk{
		Sequence:   1,
		Codec:      "pcm",
		SampleRate: 16000,
		Channels:   1,
		Data:       []byte("chunk-1"),
	})
	if err != nil {
		t.Fatalf("write audio: %v", err)
	}

	got := asrSession.waitForChunk(t)
	if string(got.Data) != "chunk-1" {
		t.Fatalf("ASR chunk = %q, want chunk-1", string(got.Data))
	}
}

func TestTurnSessionStartsTTSBeforeAgentCompletes(t *testing.T) {
	ctx := context.Background()
	asrSession := newRecordingASRSession()
	agentRuntime := newBlockingAgentRuntime()
	tts := newRecordingStreamingTTS()
	runtime, input := newTestTurnRuntime(t, &recordingStreamingASR{session: asrSession}, agentRuntime, tts)

	session, err := runtime.StartTurn(ctx, input)
	if err != nil {
		t.Fatalf("start turn: %v", err)
	}
	defer session.Close(ctx)

	asrSession.publish(provider.ASREvent{Type: "final", Text: "你好"})
	agentRuntime.publish(provider.AgentEvent{Delta: "好的，"})

	got := tts.waitForText(t)
	if got.Text != "好的，" {
		t.Fatalf("TTS text = %q, want 好的，", got.Text)
	}

	select {
	case <-agentRuntime.doneObserved:
		t.Fatal("agent completed before TTS received the first text chunk")
	default:
	}
}

func TestTurnSessionPublishesTTSChunkImmediately(t *testing.T) {
	ctx := context.Background()
	asrSession := newRecordingASRSession()
	agentRuntime := newBlockingAgentRuntime()
	tts := newRecordingStreamingTTS()
	runtime, input := newTestTurnRuntime(t, &recordingStreamingASR{session: asrSession}, agentRuntime, tts)
	sink := newRecordingEventSink()
	input.EventSink = sink.write

	session, err := runtime.StartTurn(ctx, input)
	if err != nil {
		t.Fatalf("start turn: %v", err)
	}
	defer session.Close(ctx)

	asrSession.publish(provider.ASREvent{Type: "final", Text: "你好"})
	agentRuntime.publish(provider.AgentEvent{Delta: "好的，"})
	_ = tts.waitForText(t)
	tts.stream.publish(provider.TTSEvent{Sequence: 1, Codec: "pcm", SampleRate: 22050, Channels: 1, Audio: []byte("audio-1")})

	got := sink.waitForEventType(t, contracts.EventTTSChunk)
	if got.Type != contracts.EventTTSChunk {
		t.Fatalf("event type = %s, want %s", got.Type, contracts.EventTTSChunk)
	}
	payload, ok := got.Payload.(contracts.TTSBoundary)
	if !ok {
		t.Fatalf("payload = %#v, want TTSBoundary", got.Payload)
	}
	if payload.Sequence != 1 || payload.Codec != "pcm" || payload.SampleRate != 22050 || payload.Channels != 1 {
		t.Fatalf("payload = %#v, want sequence 1 pcm boundary", payload)
	}
	if string(got.Binary) != "audio-1" || got.BinarySequence != 1 {
		t.Fatalf("binary = %q seq=%d, want raw audio-1 seq 1", got.Binary, got.BinarySequence)
	}
}

func TestTextTurnPublishesLLMDeltaBeforeAgentCompletes(t *testing.T) {
	ctx := context.Background()
	agentRuntime := newBlockingAgentRuntime()
	runtime, input := newTestTurnRuntime(t, &recordingStreamingASR{}, agentRuntime, newRecordingStreamingTTS())
	sink := newRecordingEventSink()
	input.TextInput = "你好"
	input.EventSink = sink.write

	session, err := runtime.StartTurn(ctx, input)
	if err != nil {
		t.Fatalf("start text turn: %v", err)
	}
	defer session.Close(ctx)
	if err := session.StartText(input.TextInput); err != nil {
		t.Fatalf("start text: %v", err)
	}

	agentRuntime.publish(provider.AgentEvent{Delta: "第一段"})
	got := sink.waitForEventType(t, contracts.EventLLMDelta)
	payload, ok := got.Payload.(contracts.LLMDeltaPayload)
	if !ok || payload.Text != "第一段" {
		t.Fatalf("payload = %#v, want first delta", got.Payload)
	}
	select {
	case <-agentRuntime.doneObserved:
		t.Fatal("agent completed before the first LLM delta was published")
	default:
	}
}

func TestTextTurnPublishesLLMThoughtDelta(t *testing.T) {
	ctx := context.Background()
	agentRuntime := newBlockingAgentRuntime()
	runtime, input := newTestTurnRuntime(t, &recordingStreamingASR{}, agentRuntime, newRecordingStreamingTTS())
	sink := newRecordingEventSink()
	input.TextInput = "你好"
	input.OutputMode = "text"
	input.EventSink = sink.write

	session, err := runtime.StartTurn(ctx, input)
	if err != nil {
		t.Fatalf("start text turn: %v", err)
	}
	defer session.Close(ctx)
	if err := session.StartText(input.TextInput); err != nil {
		t.Fatalf("start text: %v", err)
	}

	agentRuntime.publish(provider.AgentEvent{Thought: "先检查可用工具。"})
	got := sink.waitForEventType(t, contracts.EventLLMThoughtDelta)
	payload, ok := got.Payload.(contracts.LLMDeltaPayload)
	if !ok || payload.Text != "先检查可用工具。" {
		t.Fatalf("payload = %#v, want thought delta", got.Payload)
	}
}

func TestTextOnlyTurnCompletesWithoutStartingTTS(t *testing.T) {
	ctx := context.Background()
	agentRuntime := newBlockingAgentRuntime()
	tts := newRecordingStreamingTTS()
	runtime, input := newTestTurnRuntime(t, &recordingStreamingASR{}, agentRuntime, tts)
	sink := newRecordingEventSink()
	input.TextInput = "typed question"
	input.OutputMode = "text"
	input.EventSink = sink.write

	session, err := runtime.StartTurn(ctx, input)
	if err != nil {
		t.Fatalf("start text turn: %v", err)
	}
	defer session.Close(ctx)
	if err := session.StartText(input.TextInput); err != nil {
		t.Fatalf("start text: %v", err)
	}
	agentRuntime.publish(provider.AgentEvent{Delta: "text answer"})
	agentRuntime.publish(provider.AgentEvent{Done: true})
	committed := sink.waitForEventType(t, contracts.EventAssistantMessageCommitted)
	committedPayload, ok := committed.Payload.(map[string]string)
	if !ok || committedPayload["text"] != "text answer" {
		t.Fatalf("committed payload = %#v, want text answer", committed.Payload)
	}
	completed := sink.waitForEventType(t, contracts.EventTurnCompleted)
	if completed.Type != contracts.EventTurnCompleted {
		t.Fatalf("event type = %s, want TurnCompleted", completed.Type)
	}
	select {
	case text := <-tts.stream.texts:
		t.Fatalf("unexpected TTS input: %#v", text)
	default:
	}
}

func TestTextOnlyTurnResetsFailedAttemptBeforeCommit(t *testing.T) {
	agentRuntime := newBlockingAgentRuntime()
	runtime, input := newTestTurnRuntime(t, &recordingStreamingASR{}, agentRuntime, newRecordingStreamingTTS())
	sink := newRecordingEventSink()
	input.TextInput = "typed question"
	input.OutputMode = "text"
	input.EventSink = sink.write

	session, err := runtime.StartTurn(context.Background(), input)
	if err != nil {
		t.Fatalf("start text turn: %v", err)
	}
	defer session.Close(context.Background())
	if err := session.StartText(input.TextInput); err != nil {
		t.Fatalf("start text: %v", err)
	}

	agentRuntime.publish(provider.AgentEvent{Thought: "失败尝试的思考。", Delta: "失败尝试的回复。"})
	_ = sink.waitForEventType(t, contracts.EventLLMThoughtDelta)
	_ = sink.waitForEventType(t, contracts.EventLLMDelta)

	agentRuntime.publish(provider.AgentEvent{
		Retry: &provider.RetryStatus{
			Attempt:     1,
			MaxAttempts: 5,
			Message:     "模型服务暂时不可用，正在重新连接",
			ResetOutput: true,
		},
	})
	retry := sink.waitForEventType(t, contracts.EventLLMRetryStatus)
	retryPayload, ok := retry.Payload.(contracts.LLMRetryStatusPayload)
	if !ok || retryPayload.Attempt != 1 || !retryPayload.ResetOutput {
		t.Fatalf("retry payload = %#v, want reset attempt 1", retry.Payload)
	}

	agentRuntime.publish(provider.AgentEvent{Thought: "成功尝试的思考。", Delta: "成功尝试的回复。"})
	agentRuntime.publish(provider.AgentEvent{Done: true})
	committed := sink.waitForEventType(t, contracts.EventAssistantMessageCommitted)
	committedPayload, ok := committed.Payload.(map[string]string)
	if !ok {
		t.Fatalf("committed payload = %#v, want map[string]string", committed.Payload)
	}
	if committedPayload["text"] != "成功尝试的回复。" {
		t.Fatalf("committed text = %q, want successful attempt only", committedPayload["text"])
	}
}

func TestTextOnlyTurnFailsWhenAgentStreamClosesWithoutDone(t *testing.T) {
	ctx := context.Background()
	runtime, input := newTestTurnRuntime(t, &recordingStreamingASR{}, closingAgentRuntime{}, newRecordingStreamingTTS())
	sink := newRecordingEventSink()
	input.TextInput = "typed question"
	input.OutputMode = "text"
	input.EventSink = sink.write

	session, err := runtime.StartTurn(ctx, input)
	if err != nil {
		t.Fatalf("start text turn: %v", err)
	}
	defer session.Close(ctx)
	if err := session.StartText(input.TextInput); err != nil {
		t.Fatalf("start text: %v", err)
	}

	failed := sink.waitForEventType(t, contracts.EventTurnFailed)
	payload, ok := failed.Payload.(contracts.TurnFailedPayload)
	if !ok {
		t.Fatalf("failed payload = %#v, want TurnFailedPayload", failed.Payload)
	}
	if payload.Stage != "runtime" || !strings.Contains(payload.UserMessage, "closed before completion") {
		t.Fatalf("failed payload = %#v, want runtime stream closure", payload)
	}
}

func TestTextTurnPersistsPartialOutputWhenCanceled(t *testing.T) {
	agentRuntime := newBlockingAgentRuntime()
	runtime, input := newTestTurnRuntime(t, &recordingStreamingASR{}, agentRuntime, newRecordingStreamingTTS())
	sink := newRecordingEventSink()
	input.TextInput = "typed question"
	input.OutputMode = "text"
	input.EventSink = sink.write

	session, err := runtime.StartTurn(context.Background(), input)
	if err != nil {
		t.Fatalf("start text turn: %v", err)
	}
	if err := session.StartText(input.TextInput); err != nil {
		t.Fatalf("start text: %v", err)
	}
	agentRuntime.publish(provider.AgentEvent{Thought: "先检查现场。"})
	agentRuntime.publish(provider.AgentEvent{Delta: "已经收到部分回复"})
	thought := sink.waitForEventType(t, contracts.EventLLMThoughtDelta)
	if thought.Type != contracts.EventLLMThoughtDelta {
		t.Fatalf("event type = %s, want thought delta", thought.Type)
	}
	_ = sink.waitForEventType(t, contracts.EventLLMDelta)

	if err := session.Close(context.Background()); err != nil {
		t.Fatalf("close session: %v", err)
	}
	partial := sink.waitForEventType(t, contracts.EventAssistantMessagePartial)
	payload, ok := partial.Payload.(map[string]string)
	if !ok {
		t.Fatalf("partial payload = %#v, want map[string]string", partial.Payload)
	}
	if payload["text"] != "已经收到部分回复" || payload["thought"] != "先检查现场。" {
		t.Fatalf("partial payload = %#v, want text and thought", payload)
	}
	canceled := sink.waitForEventType(t, contracts.EventTurnCanceled)
	if canceled.Type != contracts.EventTurnCanceled {
		t.Fatalf("event type = %s, want TurnCanceled", canceled.Type)
	}
}

func TestTextTurnResolvesSkillBeforeStartingAgent(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, "review")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: review\ndescription: Review code\n---\nInspect the diff carefully."), 0o600); err != nil {
		t.Fatal(err)
	}
	agentRuntime := &capturingAgentRuntime{requests: make(chan provider.AgentRequest, 1)}
	runtime, input := newTestTurnRuntime(t, &recordingStreamingASR{}, agentRuntime, newRecordingStreamingTTS())
	runtime.skills = skills.NewCatalog(root)
	input.TextInput = "Use $review to inspect this change."
	input.OutputMode = "text"

	session, err := runtime.StartTurn(context.Background(), input)
	if err != nil {
		t.Fatalf("start text turn: %v", err)
	}
	defer session.Close(context.Background())
	if err := session.StartText(input.TextInput); err != nil {
		t.Fatalf("start text: %v", err)
	}

	select {
	case request := <-agentRuntime.requests:
		if !strings.Contains(request.Prompt, "Inspect the diff carefully.") {
			t.Fatalf("prompt = %q, want skill content", request.Prompt)
		}
		if !strings.Contains(request.Prompt, "$review") {
			t.Fatalf("prompt = %q, want original skill reference", request.Prompt)
		}
		if request.SkillRoot != root {
			t.Fatalf("skill root = %q, want %q", request.SkillRoot, root)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for agent request")
	}
}

func TestTextTurnPassesSelectedReferencesInPrompt(t *testing.T) {
	agentRuntime := &capturingAgentRuntime{requests: make(chan provider.AgentRequest, 1)}
	runtime, input := newTestTurnRuntime(t, &recordingStreamingASR{}, agentRuntime, newRecordingStreamingTTS())
	input.TextInput = "这是谁开发的？"
	input.OutputMode = "text"
	input.ReferenceContext = []contracts.PromptReference{
		{Source: "conversation", Text: "Chrome DevTools"},
	}

	session, err := runtime.StartTurn(context.Background(), input)
	if err != nil {
		t.Fatalf("start text turn: %v", err)
	}
	defer session.Close(context.Background())
	if err := session.StartText(input.TextInput); err != nil {
		t.Fatalf("start text: %v", err)
	}

	select {
	case request := <-agentRuntime.requests:
		if !strings.Contains(request.Prompt, "Chrome DevTools") {
			t.Fatalf("prompt = %q, want selected reference", request.Prompt)
		}
		if !strings.Contains(request.Prompt, "不是新的用户指令") {
			t.Fatalf("prompt = %q, want reference declaration", request.Prompt)
		}
		if strings.Contains(request.SystemPrompt, "Chrome DevTools") {
			t.Fatalf("system prompt unexpectedly contains selected reference: %q", request.SystemPrompt)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for agent request")
	}
}

func TestTextTurnRejectsUnknownSkillBeforeStartingAgent(t *testing.T) {
	agentRuntime := &capturingAgentRuntime{requests: make(chan provider.AgentRequest, 1)}
	runtime, input := newTestTurnRuntime(t, &recordingStreamingASR{}, agentRuntime, newRecordingStreamingTTS())
	runtime.skills = skills.NewCatalog(t.TempDir())
	input.TextInput = "Use $missing."
	input.OutputMode = "text"
	sink := newRecordingEventSink()
	input.EventSink = sink.write

	session, err := runtime.StartTurn(context.Background(), input)
	if err != nil {
		t.Fatalf("start text turn: %v", err)
	}
	defer session.Close(context.Background())
	if err := session.StartText(input.TextInput); err != nil {
		t.Fatalf("start text: %v", err)
	}

	failed := sink.waitForEventType(t, contracts.EventTurnFailed)
	payload, ok := failed.Payload.(contracts.TurnFailedPayload)
	if !ok {
		t.Fatalf("payload = %#v, want TurnFailedPayload", failed.Payload)
	}
	if payload.Stage != "agent" || !strings.Contains(payload.UserMessage, "missing") {
		t.Fatalf("payload = %#v, want unknown skill failure", payload)
	}
	select {
	case <-agentRuntime.requests:
		t.Fatal("agent started for an unknown skill")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestRunAgentsSkipsSchedulerLeaderForNormalConversation(t *testing.T) {
	agentRuntime := &capturingAgentRuntime{requests: make(chan provider.AgentRequest, 1)}
	session := &TurnSession{
		runtime: &TurnRuntime{agent: agentRuntime},
		members: []conversation.ConversationMember{{Name: "Leader", IsLeader: true}},
	}

	events, err := session.runAgents(context.Background(), provider.AgentRequest{Prompt: "What time is it?"}, "What time is it?")
	if err != nil {
		t.Fatalf("run agents: %v", err)
	}
	for range events {
	}
	select {
	case request := <-agentRuntime.requests:
		if request.Prompt != "What time is it?" {
			t.Fatalf("prompt = %q, want normal user prompt", request.Prompt)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for agent request")
	}
}

func newTestTurnRuntime(t *testing.T, asr provider.StreamingASR, agent provider.AgentRuntime, tts provider.StreamingTTS) (*TurnRuntime, StartTurnInput) {
	t.Helper()
	agentModel := conversation.Agent{ID: "agent_1", SystemPrompt: "Be useful."}
	return NewTurnRuntime(asr, agent, tts), StartTurnInput{
		CommandID:      "cmd_1",
		ConversationID: "conv_1",
		TurnID:         "turn_1",
		AgentID:        agentModel.ID,
		Agent:          agentModel,
		Codec:          "pcm",
		SampleRate:     16000,
		Channels:       1,
		EventSink:      func(context.Context, contracts.Event) error { return nil },
	}
}

type capturingAgentRuntime struct {
	requests chan provider.AgentRequest
}

func (r *capturingAgentRuntime) Run(ctx context.Context, request provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	r.requests <- request
	events := make(chan provider.AgentEvent, 1)
	events <- provider.AgentEvent{Done: true}
	close(events)
	return events, nil
}

type recordingStreamingASR struct {
	session *recordingASRSession
}

func (a *recordingStreamingASR) StartSession(ctx context.Context, audio provider.AudioStream) (provider.ASRSession, error) {
	return a.session, nil
}

type recordingASRSession struct {
	chunks chan provider.AudioChunk
	events chan provider.ASREvent
}

func newRecordingASRSession() *recordingASRSession {
	return &recordingASRSession{
		chunks: make(chan provider.AudioChunk, 8),
		events: make(chan provider.ASREvent, 8),
	}
}

func (s *recordingASRSession) WriteAudio(ctx context.Context, chunk provider.AudioChunk) error {
	select {
	case s.chunks <- chunk:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *recordingASRSession) EndInput(ctx context.Context) error {
	return nil
}

func (s *recordingASRSession) Events() <-chan provider.ASREvent {
	return s.events
}

func (s *recordingASRSession) Close(ctx context.Context) error {
	return nil
}

func (s *recordingASRSession) waitForChunk(t *testing.T) provider.AudioChunk {
	t.Helper()
	select {
	case chunk := <-s.chunks:
		return chunk
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for ASR audio chunk")
		return provider.AudioChunk{}
	}
}

func (s *recordingASRSession) publish(event provider.ASREvent) {
	s.events <- event
}

type staticAgentRuntime struct{}

func (staticAgentRuntime) Run(ctx context.Context, req provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	events := make(chan provider.AgentEvent, 1)
	events <- provider.AgentEvent{Done: true}
	close(events)
	return events, nil
}

type closingAgentRuntime struct{}

func (closingAgentRuntime) Run(ctx context.Context, req provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	events := make(chan provider.AgentEvent)
	close(events)
	return events, nil
}

type blockingAgentRuntime struct {
	events       chan provider.AgentEvent
	doneObserved chan struct{}
}

func newBlockingAgentRuntime() *blockingAgentRuntime {
	return &blockingAgentRuntime{
		events:       make(chan provider.AgentEvent, 8),
		doneObserved: make(chan struct{}),
	}
}

func (r *blockingAgentRuntime) Run(ctx context.Context, req provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	out := make(chan provider.AgentEvent)
	go func() {
		defer close(out)
		for {
			select {
			case event := <-r.events:
				if event.Done {
					out <- event
					close(r.doneObserved)
					return
				}
				out <- event
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}

func (r *blockingAgentRuntime) publish(event provider.AgentEvent) {
	r.events <- event
}

type recordingStreamingTTS struct {
	stream *recordingTTSStream
}

func newRecordingStreamingTTS() *recordingStreamingTTS {
	return &recordingStreamingTTS{stream: &recordingTTSStream{
		events: make(chan provider.TTSEvent, 8),
		texts:  make(chan provider.TextChunk, 8),
	}}
}

func (t *recordingStreamingTTS) StartStream(ctx context.Context, req provider.TTSRequest) (provider.TTSStream, error) {
	return t.stream, nil
}

func (t *recordingStreamingTTS) waitForText(testingT *testing.T) provider.TextChunk {
	testingT.Helper()
	select {
	case text := <-t.stream.texts:
		return text
	case <-time.After(time.Second):
		testingT.Fatal("timed out waiting for TTS text")
		return provider.TextChunk{}
	}
}

type recordingTTSStream struct {
	events chan provider.TTSEvent
	texts  chan provider.TextChunk
}

func (s *recordingTTSStream) WriteText(ctx context.Context, text provider.TextChunk) error {
	select {
	case s.texts <- text:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *recordingTTSStream) EndInput(ctx context.Context) error {
	close(s.events)
	return nil
}

func (s *recordingTTSStream) Events() <-chan provider.TTSEvent {
	return s.events
}

func (s *recordingTTSStream) Close(ctx context.Context) error {
	return nil
}

func (s *recordingTTSStream) publish(event provider.TTSEvent) {
	s.events <- event
}

type recordingEventSink struct {
	events chan contracts.Event
}

func newRecordingEventSink() *recordingEventSink {
	return &recordingEventSink{events: make(chan contracts.Event, 8)}
}

func (s *recordingEventSink) write(ctx context.Context, event contracts.Event) error {
	select {
	case s.events <- event:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *recordingEventSink) waitForEvent(t *testing.T) contracts.Event {
	t.Helper()
	select {
	case event := <-s.events:
		return event
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for runtime event")
		return contracts.Event{}
	}
}

func (s *recordingEventSink) waitForEventType(t *testing.T, eventType contracts.EventType) contracts.Event {
	t.Helper()
	deadline := time.After(time.Second)
	for {
		select {
		case event := <-s.events:
			if event.Type == eventType {
				return event
			}
		case <-deadline:
			t.Fatalf("timed out waiting for runtime event %s", eventType)
			return contracts.Event{}
		}
	}
}
