package conversationhost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/speech"
)

func TestHostRunsBatchTurnWithDurableHistory(t *testing.T) {
	ctx := context.Background()
	base := conversation.NewMemoryRepository()
	repo := &trackingRepository{Repository: base}
	conversations := conversation.NewService(repo)
	agent, _ := conversations.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Agent", SystemPrompt: "Help"})
	conv, _ := conversations.StartConversation(ctx, "user_1", agent.ID, "HTTP conversation")
	previous, _ := conversations.StartTurn(ctx, conv.ID)
	_ = conversations.AppendMessage(ctx, conv.ID, previous.ID, "user", "Earlier question")
	_ = conversations.AppendMessage(ctx, conv.ID, previous.ID, "assistant", "Earlier answer")
	llm := &hostCapturingLLM{}
	host := New(conversations, speech.NewService(hostASR{}, llm, hostTTS{}), nil)

	events, err := host.RunTurn(ctx, contracts.AuthContext{UserID: "user_1"}, speech.RunTurnInput{
		CommandID:      "cmd_1",
		ConversationID: conv.ID,
		AgentID:        agent.ID,
		TextInput:      "New question",
	})
	if err != nil {
		t.Fatalf("run turn: %v", err)
	}
	if events[len(events)-1].Type != contracts.EventTurnCompleted {
		t.Fatalf("last event = %s, want TurnCompleted", events[len(events)-1].Type)
	}
	if len(llm.request.History) != 2 || llm.request.History[0] != "user: Earlier question" || llm.request.History[1] != "assistant: Earlier answer" {
		t.Fatalf("history = %#v", llm.request.History)
	}
	messages, _ := conversations.ListMessages(ctx, conv.ID)
	if len(messages) != 4 || messages[2].Text != "New question" || messages[3].Text != "Batch answer" {
		t.Fatalf("messages = %#v", messages)
	}
	if repo.lastTurn.Status != conversation.TurnCompleted {
		t.Fatalf("turn status = %q, want completed", repo.lastTurn.Status)
	}
}

func TestHostRejectsConversationOwnedByAnotherUser(t *testing.T) {
	ctx := context.Background()
	repo := conversation.NewMemoryRepository()
	conversations := conversation.NewService(repo)
	agent, _ := conversations.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Agent"})
	conv, _ := conversations.StartConversation(ctx, "user_1", agent.ID, "Chat")
	host := New(conversations, speech.NewService(hostASR{}, &hostCapturingLLM{}, hostTTS{}), nil)

	if _, err := host.RunTurn(ctx, contracts.AuthContext{UserID: "user_2"}, speech.RunTurnInput{ConversationID: conv.ID, AgentID: agent.ID, TextInput: "Hello"}); err == nil {
		t.Fatal("expected ownership check to fail")
	}
	messages, _ := conversations.ListMessages(ctx, conv.ID)
	if len(messages) != 0 {
		t.Fatalf("messages = %#v, want none", messages)
	}
}

func TestHostStopsBatchExecutionWhenUserMessageCannotBeSaved(t *testing.T) {
	ctx := context.Background()
	base := conversation.NewMemoryRepository()
	repo := &hostAppendFailRepository{Repository: base}
	conversations := conversation.NewService(repo)
	agent, _ := conversations.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Agent"})
	conv, _ := conversations.StartConversation(ctx, "user_1", agent.ID, "Chat")
	llm := &hostCapturingLLM{}
	host := New(conversations, speech.NewService(hostASR{}, llm, hostTTS{}), nil)

	events, err := host.RunTurn(ctx, contracts.AuthContext{UserID: "user_1"}, speech.RunTurnInput{ConversationID: conv.ID, AgentID: agent.ID, TextInput: "Do not lose me"})
	if err != nil {
		t.Fatalf("storage failure should be delivered as an event: %v", err)
	}
	last := events[len(events)-1]
	payload, ok := last.Payload.(contracts.TurnFailedPayload)
	if last.Type != contracts.EventTurnFailed || !ok || payload.Stage != "storage" {
		t.Fatalf("last event = %#v, want storage failure", last)
	}
	if llm.calls != 0 {
		t.Fatalf("LLM calls = %d, want 0", llm.calls)
	}
	if repo.lastTurn.Status != conversation.TurnFailed || repo.lastTurn.ErrorStage != "storage" {
		t.Fatalf("turn = %#v, want storage failure", repo.lastTurn)
	}
}

func TestTurnRecorderPersistsCanonicalMessagesAndCompletion(t *testing.T) {
	ctx := context.Background()
	base := conversation.NewMemoryRepository()
	repo := &trackingRepository{Repository: base}
	conversations := conversation.NewService(repo)
	agent, err := conversations.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Agent", SystemPrompt: "Help"})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	conv, err := conversations.StartConversation(ctx, "user_1", agent.ID, "WebSocket conversation")
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	turn, err := conversations.StartTurn(ctx, conv.ID)
	if err != nil {
		t.Fatalf("create turn: %v", err)
	}
	recorder := &turnRecorder{
		conversations: conversations,
		turn:          turn,
		ownerID:       "user_1",
		conversation:  conv.ID,
	}

	events := []contracts.Event{
		{Type: contracts.EventUserMessageCommitted, ConversationID: conv.ID, TurnID: turn.ID, Payload: contracts.TranscriptPayload{Text: "A useful title", Stability: 1}},
		{Type: contracts.EventAssistantMessageCommitted, ConversationID: conv.ID, TurnID: turn.ID, Payload: map[string]string{"text": "The answer"}},
		{Type: contracts.EventTurnCompleted, ConversationID: conv.ID, TurnID: turn.ID},
	}
	for _, event := range events {
		if err := recorder.Handle(ctx, event); err != nil {
			t.Fatalf("handle %s: %v", event.Type, err)
		}
	}

	messages, err := conversations.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("list messages: %v", err)
	}
	if len(messages) != 2 || messages[0].Role != "user" || messages[0].Text != "A useful title" || messages[1].Role != "assistant" || messages[1].Text != "The answer" {
		t.Fatalf("messages = %#v", messages)
	}
	if repo.lastTurn.Status != conversation.TurnCompleted {
		t.Fatalf("turn status = %q, want completed", repo.lastTurn.Status)
	}
	updated, err := conversations.GetConversation(ctx, "user_1", conv.ID)
	if err != nil {
		t.Fatalf("get conversation: %v", err)
	}
	if updated.Title != "A useful title" {
		t.Fatalf("title = %q, want generated title", updated.Title)
	}
}

func TestTurnRecorderPersistsPartialAssistantMessageOnCancel(t *testing.T) {
	ctx := context.Background()
	base := conversation.NewMemoryRepository()
	repo := &trackingRepository{Repository: base}
	conversations := conversation.NewService(repo)
	agent, err := conversations.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Agent", SystemPrompt: "Help"})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	conv, err := conversations.StartConversation(ctx, "user_1", agent.ID, "WebSocket conversation")
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	turn, err := conversations.StartTurn(ctx, conv.ID)
	if err != nil {
		t.Fatalf("create turn: %v", err)
	}
	recorder := &turnRecorder{
		conversations: conversations,
		turn:          turn,
		ownerID:       "user_1",
		conversation:  conv.ID,
	}

	events := []contracts.Event{
		{Type: contracts.EventUserMessageCommitted, ConversationID: conv.ID, TurnID: turn.ID, Payload: contracts.TranscriptPayload{Text: "A useful title", Stability: 1}},
		{Type: contracts.EventLLMThoughtDelta, ConversationID: conv.ID, TurnID: turn.ID, Payload: contracts.LLMDeltaPayload{Text: "先检查现场。"}},
		{Type: contracts.EventLLMDelta, ConversationID: conv.ID, TurnID: turn.ID, Payload: contracts.LLMDeltaPayload{Text: "已经收到部分回复"}},
		{Type: contracts.EventAssistantMessagePartial, ConversationID: conv.ID, TurnID: turn.ID, Payload: map[string]string{
			"text":    "已经收到部分回复",
			"thought": "先检查现场。",
		}},
		{Type: contracts.EventTurnCanceled, ConversationID: conv.ID, TurnID: turn.ID},
	}
	for _, event := range events {
		if err := recorder.Handle(ctx, event); err != nil {
			t.Fatalf("handle %s: %v", event.Type, err)
		}
	}

	messages, err := conversations.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("list messages: %v", err)
	}
	if len(messages) != 2 || messages[1].Kind != conversation.MessageKindAssistantStep || messages[1].Text != "已经收到部分回复" {
		t.Fatalf("messages = %#v, want partial assistant message", messages)
	}
	var metadata map[string]any
	if err := json.Unmarshal([]byte(messages[1].Metadata), &metadata); err != nil {
		t.Fatalf("decode partial metadata: %v", err)
	}
	messageMetadata, _ := metadata["message"].(map[string]any)
	if messageMetadata["reasoning_summary"] != "先检查现场。" {
		t.Fatalf("partial metadata = %#v, want thought", metadata)
	}
	if repo.lastTurn.Status != conversation.TurnCanceled {
		t.Fatalf("turn status = %q, want canceled", repo.lastTurn.Status)
	}
}

func TestTurnRecorderUpdatesOnePartialAssistantSnapshot(t *testing.T) {
	ctx := context.Background()
	base := conversation.NewMemoryRepository()
	repo := &trackingRepository{Repository: base}
	conversations := conversation.NewService(repo)
	agent, err := conversations.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Agent", SystemPrompt: "Help"})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	conv, err := conversations.StartConversation(ctx, "user_1", agent.ID, "WebSocket conversation")
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	turn, err := conversations.StartTurn(ctx, conv.ID)
	if err != nil {
		t.Fatalf("create turn: %v", err)
	}
	recorder := &turnRecorder{
		conversations: conversations,
		turn:          turn,
		ownerID:       "user_1",
		conversation:  conv.ID,
	}

	for _, text := range []string{"第一段", "第一段第二段"} {
		if err := recorder.Handle(ctx, contracts.Event{
			Type:           contracts.EventAssistantMessagePartial,
			ConversationID: conv.ID,
			TurnID:         turn.ID,
			Payload:        map[string]string{"text": text},
		}); err != nil {
			t.Fatalf("save partial %q: %v", text, err)
		}
	}
	messages, err := conversations.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("list messages: %v", err)
	}
	if len(messages) != 1 || messages[0].Kind != conversation.MessageKindAssistantStep || messages[0].Text != "第一段第二段" {
		t.Fatalf("messages = %#v, want one latest partial assistant message", messages)
	}

	if err := recorder.Handle(ctx, contracts.Event{
		Type:           contracts.EventAssistantMessageCommitted,
		ConversationID: conv.ID,
		TurnID:         turn.ID,
		Payload:        map[string]string{"text": "第一段第二段完成"},
	}); err != nil {
		t.Fatalf("save completed message: %v", err)
	}
	messages, err = conversations.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("list completed messages: %v", err)
	}
	if len(messages) != 1 || messages[0].Kind != conversation.MessageKindAssistantStep || messages[0].Text != "第一段第二段完成" {
		t.Fatalf("messages = %#v, want one completed assistant message", messages)
	}
}

func TestHostMarksStreamingTurnProcessingAfterRuntimeStarts(t *testing.T) {
	ctx := context.Background()
	base := conversation.NewMemoryRepository()
	repo := &trackingRepository{Repository: base}
	conversations := conversation.NewService(repo)
	agent, err := conversations.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Agent"})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	conv, err := conversations.StartConversation(ctx, "user_1", agent.ID, "Streaming conversation")
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	runtime := speech.NewTurnRuntime(nil, hostAgentRuntime{}, nil)
	host := New(conversations, nil, runtime)

	sessionHandle, err := host.StartStreamingTurn(ctx, contracts.AuthContext{UserID: "user_1"}, speech.StartTurnInput{
		ConversationID: conv.ID,
		AgentID:        agent.ID,
		TextInput:      "start processing",
	})
	if err != nil {
		t.Fatalf("start streaming turn: %v", err)
	}
	session := sessionHandle.(*speech.TurnSession)
	defer session.Close(context.Background())
	if repo.lastTurn.Status != conversation.TurnProcessing {
		t.Fatalf("turn status = %q, want processing", repo.lastTurn.Status)
	}
}

func TestStreamingTurnSurvivesDisconnectedCallerAndPublishesToHub(t *testing.T) {
	parentCtx, disconnect := context.WithCancel(context.Background())
	defer disconnect()
	base := conversation.NewMemoryRepository()
	repo := &trackingRepository{Repository: base}
	conversations := conversation.NewService(repo)
	profile, err := conversations.CreateAgent(parentCtx, "user_1", conversation.CreateAgentInput{Name: "Agent"})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := conversations.StartConversation(parentCtx, "user_1", profile.ID, "Streaming conversation")
	if err != nil {
		t.Fatal(err)
	}
	runtime := &hostDelayedAgentRuntime{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	host := New(conversations, nil, speech.NewTurnRuntime(nil, runtime, nil))
	terminal := make(chan contracts.Event, 1)
	host.SetEventPublisher(func(_ string, event contracts.Event) {
		if event.Type == contracts.EventTurnCompleted {
			terminal <- event
		}
	})

	sessionHandle, err := host.StartStreamingTurn(parentCtx, contracts.AuthContext{UserID: "user_1"}, speech.StartTurnInput{
		ConversationID: conv.ID,
		AgentID:        profile.ID,
		TextInput:      "continue after disconnect",
		OutputMode:     "text",
	})
	if err != nil {
		t.Fatalf("start streaming turn: %v", err)
	}
	session := sessionHandle.(*speech.TurnSession)
	defer session.Close(context.Background())
	if err := session.StartText("continue after disconnect"); err != nil {
		t.Fatalf("start text: %v", err)
	}
	select {
	case <-runtime.started:
	case <-time.After(time.Second):
		t.Fatal("agent did not start")
	}
	disconnect()
	close(runtime.release)

	select {
	case event := <-terminal:
		if event.ConversationID != conv.ID || event.TurnID != session.TurnID() {
			t.Fatalf("terminal event = %#v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("turn did not complete after caller disconnect")
	}
	messages, err := conversations.ListMessages(context.Background(), conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 || messages[1].Text != "completed after disconnect" || messages[1].Status != "completed" {
		t.Fatalf("messages = %#v", messages)
	}
	if repo.lastTurn.Status != conversation.TurnCompleted {
		t.Fatalf("turn status = %q, want completed", repo.lastTurn.Status)
	}
	host.mu.Lock()
	active := len(host.activeTurns)
	host.mu.Unlock()
	if active != 0 {
		t.Fatalf("active turns = %d, want 0", active)
	}
}

type trackingRepository struct {
	conversation.Repository
	lastTurn conversation.Turn
}

func TestRecorderPersistsProtocolSnapshotWithoutBroadcastingIt(t *testing.T) {
	ctx := context.Background()
	service := conversation.NewService(conversation.NewMemoryRepository())
	profile, err := service.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Agent"})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := service.StartConversation(ctx, "user_1", profile.ID, "protocol")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.StartTurn(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	recorder := newTurnRecorder(service, "user_1", conv, turn, nil, nil, func(_ context.Context, event contracts.Event) error {
		if event.Type == contracts.EventModelContextUpdated {
			t.Fatal("internal snapshot broadcast")
		}
		return nil
	})
	snapshot := []provider.Message{
		{Role: "user", Text: "original"},
		{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "call_1", Name: "read_file", Arguments: json.RawMessage(`{"path":"a"}`)}}},
		{Role: "tool", ToolCallID: "call_1", Text: "result"},
		{Role: "assistant", Text: "done"},
	}
	for _, event := range []contracts.Event{
		{Type: contracts.EventUserMessageCommitted, Payload: contracts.TranscriptPayload{Text: "original"}},
		{Type: contracts.EventModelContextUpdated, Payload: snapshot},
		{Type: contracts.EventAssistantMessageCommitted, Payload: map[string]string{"text": "done"}},
	} {
		event.ConversationID, event.TurnID = conv.ID, turn.ID
		if err := recorder.Handle(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	stored, err := service.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	history := conversation.ModelHistory(stored)
	if len(history) != 4 || history[2].ToolCallID != "call_1" {
		t.Fatalf("%#v", history)
	}
	if err := provider.ValidateMessages(history); err != nil {
		t.Fatal(err)
	}
}

func TestRecorderSavesToolCheckpointBeforeTurnCompletes(t *testing.T) {
	ctx := context.Background()
	service := conversation.NewService(conversation.NewMemoryRepository())
	profile, err := service.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Agent"})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := service.StartConversation(ctx, "user_1", profile.ID, "checkpoints")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.StartTurn(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	recorder := newTurnRecorder(service, "user_1", conv, turn, nil, nil, nil)
	snapshot := []provider.Message{{Role: "user", Text: "task"}, {Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "c", Name: "read_file", Arguments: json.RawMessage(`{}`)}}}}
	save := func(messages []provider.Message) {
		t.Helper()
		if err := recorder.Handle(ctx, contracts.Event{Type: contracts.EventModelContextUpdated, ConversationID: conv.ID, TurnID: turn.ID, Payload: messages}); err != nil {
			t.Fatal(err)
		}
	}
	save(snapshot)
	rows, err := service.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Kind != conversation.MessageKindUser || rows[1].Kind != conversation.MessageKindAssistantStep {
		t.Fatalf("%#v", rows)
	}
	snapshot = append(snapshot, provider.Message{Role: "tool", ToolCallID: "c", Text: "data"})
	save(snapshot)
	rows, err = service.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	history := conversation.ModelHistory(rows)
	if len(rows) != 3 || len(history) != 3 || history[2].Text != "data" {
		t.Fatalf("rows=%#v history=%#v", rows, history)
	}
}

type hostAppendFailRepository struct {
	conversation.Repository
	lastTurn conversation.Turn
}

func (r *hostAppendFailRepository) AppendMessage(context.Context, conversation.Message) error {
	return errors.New("append failed")
}

func (r *hostAppendFailRepository) UpdateTurn(ctx context.Context, turn conversation.Turn) error {
	r.lastTurn = turn
	return r.Repository.UpdateTurn(ctx, turn)
}

type hostASR struct{}

func (hostASR) Transcribe(context.Context, provider.AudioStream) ([]provider.ASREvent, error) {
	return []provider.ASREvent{{Type: "final", Text: "Spoken question", Stability: 1}}, nil
}

type hostCapturingLLM struct {
	request provider.LLMRequest
	calls   int
}

func (l *hostCapturingLLM) Generate(_ context.Context, request provider.LLMRequest) ([]provider.LLMEvent, error) {
	l.calls++
	l.request = request
	return []provider.LLMEvent{{Delta: "Batch answer", Done: true}}, nil
}

type hostTTS struct{}

func (hostTTS) Synthesize(context.Context, provider.TTSRequest) ([]provider.TTSEvent, error) {
	return []provider.TTSEvent{{Sequence: 1, Codec: "pcm", Audio: []byte("audio"), Done: true}}, nil
}

func (r *trackingRepository) UpdateTurn(ctx context.Context, turn conversation.Turn) error {
	r.lastTurn = turn
	return r.Repository.UpdateTurn(ctx, turn)
}

func (r *trackingRepository) UpsertMessage(ctx context.Context, message conversation.Message) error {
	return r.Repository.(conversation.MessageUpsertRepository).UpsertMessage(ctx, message)
}

type hostAgentRuntime struct{}

func (hostAgentRuntime) Run(context.Context, provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	events := make(chan provider.AgentEvent)
	close(events)
	return events, nil
}

type hostDelayedAgentRuntime struct {
	started chan struct{}
	release chan struct{}
}

func (r *hostDelayedAgentRuntime) Run(ctx context.Context, _ provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	events := make(chan provider.AgentEvent, 2)
	go func() {
		defer close(events)
		close(r.started)
		select {
		case <-r.release:
			events <- provider.AgentEvent{Delta: "completed after disconnect"}
			events <- provider.AgentEvent{Done: true}
		case <-ctx.Done():
			events <- provider.AgentEvent{Err: ctx.Err()}
		}
	}()
	return events, nil
}

// A real turn interleaves protocol snapshots with AssistantMessageCommitted,
// whose payload is the whole-turn text. The snapshot is the source of truth:
// each model output is exactly one step that keeps its own text and index.
func TestRecorderKeepsOneStepPerModelOutputWhenSnapshotsAndCommitsInterleave(t *testing.T) {
	ctx := context.Background()
	service := conversation.NewService(conversation.NewMemoryRepository())
	profile, err := service.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Agent"})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := service.StartConversation(ctx, "user_1", profile.ID, "interleaved")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.StartTurn(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	recorder := newTurnRecorder(service, "user_1", conv, turn, nil, nil, nil)
	handle := func(event contracts.Event) {
		t.Helper()
		event.ConversationID, event.TurnID = conv.ID, turn.ID
		if err := recorder.Handle(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	first := provider.Message{Role: "assistant", Text: "我先确认两件事", ToolCalls: []provider.ToolCall{{ID: "c1", Name: "list_interfaces", Arguments: json.RawMessage(`{}`)}}}
	second := provider.Message{Role: "assistant", Text: "环境中没有可用的工具", ToolCalls: []provider.ToolCall{{ID: "c2", Name: "create_interface", Arguments: json.RawMessage(`{}`)}}}
	final := provider.Message{Role: "assistant", Text: "最终回复"}

	// Step 1: the model speaks, then calls tools. The session commits the
	// turn-wide text once the member runtime finishes.
	handle(contracts.Event{Type: contracts.EventModelContextUpdated, Payload: []provider.Message{{Role: "user", Text: "task"}, first}})
	handle(contracts.Event{Type: contracts.EventToolCall, Payload: contracts.ToolCallPayload{ID: "c1", Name: "list_interfaces", Arguments: json.RawMessage(`{}`)}})
	handle(contracts.Event{Type: contracts.EventToolResult, Payload: contracts.ToolResultPayload{ID: "c1", Name: "list_interfaces", Content: "[]"}})
	handle(contracts.Event{Type: contracts.EventModelContextUpdated, Payload: []provider.Message{{Role: "user", Text: "task"}, first, {Role: "tool", ToolCallID: "c1", Name: "list_interfaces", Text: "[]"}}})
	handle(contracts.Event{Type: contracts.EventAssistantMessageCommitted, Payload: map[string]string{"text": "我先确认两件事"}})

	// Step 2: another model output and tool call, committed again.
	handle(contracts.Event{Type: contracts.EventModelContextUpdated, Payload: []provider.Message{{Role: "user", Text: "task"}, first, {Role: "tool", ToolCallID: "c1", Name: "list_interfaces", Text: "[]"}, second}})
	handle(contracts.Event{Type: contracts.EventToolResult, Payload: contracts.ToolResultPayload{ID: "c2", Name: "create_interface", Content: "{}"}})
	handle(contracts.Event{Type: contracts.EventModelContextUpdated, Payload: []provider.Message{{Role: "user", Text: "task"}, first, {Role: "tool", ToolCallID: "c1", Name: "list_interfaces", Text: "[]"}, second, {Role: "tool", ToolCallID: "c2", Name: "create_interface", Text: "{}"}}})
	handle(contracts.Event{Type: contracts.EventAssistantMessageCommitted, Payload: map[string]string{"text": "我先确认两件事环境中没有可用的工具"}})

	// Final answer: no tool calls, then the last commit carries all text.
	handle(contracts.Event{Type: contracts.EventModelContextUpdated, Payload: []provider.Message{{Role: "user", Text: "task"}, first, {Role: "tool", ToolCallID: "c1", Name: "list_interfaces", Text: "[]"}, second, {Role: "tool", ToolCallID: "c2", Name: "create_interface", Text: "{}"}, final}})
	handle(contracts.Event{Type: contracts.EventAssistantMessageCommitted, Payload: map[string]string{"text": "我先确认两件事环境中没有可用的工具最终回复"}})
	handle(contracts.Event{Type: contracts.EventTurnCompleted})

	stored, err := service.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	var steps []conversation.Message
	for _, row := range stored {
		if row.Kind == conversation.MessageKindAssistantStep {
			steps = append(steps, row)
		}
	}
	if len(steps) != 3 {
		fat := make([]string, 0, len(steps))
		for _, step := range steps {
			fat = append(fat, fmt.Sprintf("%s idx=%d %q", step.StepID, step.StepIndex, step.Text))
		}
		t.Fatalf("expected one step per model output, got %d:\n%s", len(steps), strings.Join(fat, "\n"))
	}
	for index, want := range []struct {
		text     string
		terminal bool
	}{{"我先确认两件事", false}, {"环境中没有可用的工具", false}, {"最终回复", true}} {
		step := steps[index]
		if step.Text != want.text || step.StepIndex != index+1 {
			t.Fatalf("step %d = %q idx %d, want %q idx %d", index+1, step.Text, step.StepIndex, want.text, index+1)
		}
		var envelope provider.StoredMessageEnvelope
		if err := json.Unmarshal([]byte(step.Metadata), &envelope); err != nil {
			t.Fatal(err)
		}
		if envelope.Terminal != want.terminal || envelope.Message.Text != want.text || envelope.StepIndex != index+1 {
			t.Fatalf("step %d envelope = %+v", index+1, envelope)
		}
	}
}

// The session checkpoints the whole-turn text periodically. Once snapshots
// exist they must not be rewritten by it, and when the final answer is cut
// short the uncovered part must survive.
func TestRecorderKeepsUncoveredStreamingOutputWithoutRewritingSnapshottedSteps(t *testing.T) {
	ctx := context.Background()
	service := conversation.NewService(conversation.NewMemoryRepository())
	profile, err := service.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Agent"})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := service.StartConversation(ctx, "user_1", profile.ID, "canceled-final")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.StartTurn(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	recorder := newTurnRecorder(service, "user_1", conv, turn, nil, nil, nil)
	handle := func(event contracts.Event) {
		t.Helper()
		event.ConversationID, event.TurnID = conv.ID, turn.ID
		if err := recorder.Handle(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	steps := func() []conversation.Message {
		t.Helper()
		stored, err := service.ListMessages(ctx, conv.ID)
		if err != nil {
			t.Fatal(err)
		}
		var result []conversation.Message
		for _, row := range stored {
			if row.Kind == conversation.MessageKindAssistantStep {
				result = append(result, row)
			}
		}
		return result
	}
	describe := func() string {
		parts := make([]string, 0)
		for _, step := range steps() {
			parts = append(parts, fmt.Sprintf("%s idx=%d %q", step.StepID, step.StepIndex, step.Text))
		}
		return strings.Join(parts, " | ")
	}
	call := provider.Message{Role: "assistant", Text: "先查一下", ToolCalls: []provider.ToolCall{{ID: "c1", Name: "read_file", Arguments: json.RawMessage(`{}`)}}}

	handle(contracts.Event{Type: contracts.EventModelContextUpdated, Payload: []provider.Message{{Role: "user", Text: "task"}, call}})
	// Periodic checkpoint: the whole-turn text is still only the first step's.
	handle(contracts.Event{Type: contracts.EventAssistantMessagePartial, Payload: map[string]string{"text": "先查一下"}})
	if got := steps(); len(got) != 1 || got[0].Text != "先查一下" || got[0].StepIndex != 1 {
		t.Fatalf("a checkpoint must not touch the snapshotted step: %s", describe())
	}

	// The final answer starts streaming and the turn is canceled before its
	// snapshot exists.
	handle(contracts.Event{Type: contracts.EventAssistantMessagePartial, Payload: map[string]string{"text": "先查一下最终回复的前半段", "thought": "收尾"}})
	got := steps()
	if len(got) != 2 {
		t.Fatalf("expected the uncovered output to be kept as the next step: %s", describe())
	}
	if got[1].Text != "最终回复的前半段" || got[1].StepIndex != 2 {
		t.Fatalf("pending step = %s", describe())
	}
	var envelope provider.StoredMessageEnvelope
	if err := json.Unmarshal([]byte(got[1].Metadata), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Message.ReasoningSummary != "收尾" || envelope.Terminal {
		t.Fatalf("pending envelope = %+v", envelope)
	}

	// The snapshot of that same model output arrives: it replaces the pending
	// row instead of adding a third step, and is the terminal one.
	final := provider.Message{Role: "assistant", Text: "最终回复的前半段"}
	handle(contracts.Event{Type: contracts.EventModelContextUpdated, Payload: []provider.Message{{Role: "user", Text: "task"}, call, {Role: "tool", ToolCallID: "c1", Name: "read_file", Text: "data"}, final}})
	got = steps()
	if len(got) != 2 || got[1].StepID != turn.ID+":step:2" || got[1].StepIndex != 2 || got[1].Text != "最终回复的前半段" {
		t.Fatalf("the snapshot must replace the pending step: %s", describe())
	}
	if err := json.Unmarshal([]byte(got[1].Metadata), &envelope); err != nil {
		t.Fatal(err)
	}
	if !envelope.Terminal {
		t.Fatalf("the final step must be terminal: %+v", envelope)
	}
}

// This is the timing of a real turn: the 750ms checkpoint fires while the
// model is still streaming, long before the step's snapshot exists. The
// checkpoint row must become that step, not a second one.
func TestRecorderCheckpointBeforeSnapshotBecomesTheSameStep(t *testing.T) {
	ctx := context.Background()
	service := conversation.NewService(conversation.NewMemoryRepository())
	profile, err := service.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Agent"})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := service.StartConversation(ctx, "user_1", profile.ID, "checkpoint-first")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.StartTurn(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	recorder := newTurnRecorder(service, "user_1", conv, turn, nil, nil, nil)
	handle := func(event contracts.Event) {
		t.Helper()
		event.ConversationID, event.TurnID = conv.ID, turn.ID
		if err := recorder.Handle(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	steps := func() []conversation.Message {
		t.Helper()
		stored, err := service.ListMessages(ctx, conv.ID)
		if err != nil {
			t.Fatal(err)
		}
		var result []conversation.Message
		for _, row := range stored {
			if row.Kind == conversation.MessageKindAssistantStep {
				result = append(result, row)
			}
		}
		return result
	}
	describe := func() string {
		parts := make([]string, 0)
		for _, step := range steps() {
			parts = append(parts, fmt.Sprintf("%s idx=%d %q", step.StepID, step.StepIndex, step.Text))
		}
		return strings.Join(parts, " | ")
	}
	first := provider.Message{Role: "assistant", Text: "我先确认两件事", ToolCalls: []provider.ToolCall{{ID: "c1", Name: "list_interfaces", Arguments: json.RawMessage(`{}`)}}}
	second := provider.Message{Role: "assistant", Text: "", ToolCalls: []provider.ToolCall{{ID: "c2", Name: "create_interface", Arguments: json.RawMessage(`{}`)}}}
	final := provider.Message{Role: "assistant", Text: "最终回复"}
	tool1 := provider.Message{Role: "tool", ToolCallID: "c1", Name: "list_interfaces", Text: "[]"}
	tool2 := provider.Message{Role: "tool", ToolCallID: "c2", Name: "create_interface", Text: "{}"}
	user := provider.Message{Role: "user", Text: "task"}

	// Streaming the first output: several checkpoints, then the snapshot.
	for _, text := range []string{"我先", "我先确认两件事"} {
		handle(contracts.Event{Type: contracts.EventAssistantMessagePartial, Payload: map[string]string{"text": text}})
	}
	if got := steps(); len(got) != 1 || got[0].StepIndex != 1 {
		t.Fatalf("checkpoint rows = %s", describe())
	}
	handle(contracts.Event{Type: contracts.EventModelContextUpdated, Payload: []provider.Message{user, first}})
	if got := steps(); len(got) != 1 || got[0].StepID != turn.ID+":step:1" || got[0].StepIndex != 1 || got[0].Text != "我先确认两件事" {
		t.Fatalf("the snapshot must claim the checkpoint row: %s", describe())
	}

	// A tool runs and the second output has no text at all: checkpoints carry
	// nothing new and must not add an empty step.
	for i := 0; i < 3; i++ {
		handle(contracts.Event{Type: contracts.EventAssistantMessagePartial, Payload: map[string]string{"text": "我先确认两件事"}})
	}
	if got := steps(); len(got) != 1 {
		t.Fatalf("idle checkpoints added steps: %s", describe())
	}
	handle(contracts.Event{Type: contracts.EventModelContextUpdated, Payload: []provider.Message{user, first, tool1, second}})
	if got := steps(); len(got) != 2 || got[1].StepIndex != 2 || got[1].Text != "" {
		t.Fatalf("text-less tool step = %s", describe())
	}

	// Final answer: checkpoint first, snapshot after.
	handle(contracts.Event{Type: contracts.EventAssistantMessagePartial, Payload: map[string]string{"text": "我先确认两件事最终"}})
	handle(contracts.Event{Type: contracts.EventModelContextUpdated, Payload: []provider.Message{user, first, tool1, second, tool2, final}})
	handle(contracts.Event{Type: contracts.EventAssistantMessageCommitted, Payload: map[string]string{"text": "我先确认两件事最终回复"}})
	handle(contracts.Event{Type: contracts.EventTurnCompleted})

	got := steps()
	if len(got) != 3 {
		t.Fatalf("expected one step per model output, got %d: %s", len(got), describe())
	}
	for index, want := range []string{"我先确认两件事", "", "最终回复"} {
		if got[index].StepIndex != index+1 || got[index].Text != want || got[index].StepID != fmt.Sprintf("%s:step:%d", turn.ID, index+1) {
			t.Fatalf("steps = %s, want step %d to be %q", describe(), index+1, want)
		}
	}
	stored, err := service.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Rows must read back as the conversation happened: each tool result after
	// the step that requested it.
	var order []string
	for _, row := range stored {
		order = append(order, row.Kind+":"+row.StepID)
	}
	if err := provider.ValidateMessages(conversation.ModelHistory(stored)); err != nil {
		t.Fatalf("stored order = %v: %v", order, err)
	}
}

// The final answer of a snapshot runtime must end up terminal. History modes
// that keep only the final reply depend on that flag.
func TestRecorderMarksTheFinalStepTerminalWhenDonePrecedesCommit(t *testing.T) {
	ctx := context.Background()
	service := conversation.NewService(conversation.NewMemoryRepository())
	profile, err := service.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Agent"})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := service.StartConversation(ctx, "user_1", profile.ID, "terminal")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.StartTurn(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	recorder := newTurnRecorder(service, "user_1", conv, turn, nil, nil, nil)
	handle := func(event contracts.Event) {
		t.Helper()
		event.ConversationID, event.TurnID = conv.ID, turn.ID
		if err := recorder.Handle(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	call := provider.Message{Role: "assistant", Text: "先查一下", ToolCalls: []provider.ToolCall{{ID: "c1", Name: "read_file", Arguments: json.RawMessage(`{}`)}}}
	tool := provider.Message{Role: "tool", ToolCallID: "c1", Name: "read_file", Text: "data"}
	final := provider.Message{Role: "assistant", Text: "最终回复"}
	user := provider.Message{Role: "user", Text: "task"}

	handle(contracts.Event{Type: contracts.EventUserMessageCommitted, Payload: contracts.TranscriptPayload{Text: "task"}})
	handle(contracts.Event{Type: contracts.EventModelContextUpdated, Payload: []provider.Message{user, call}})
	// The final answer streams and is checkpointed before its snapshot.
	handle(contracts.Event{Type: contracts.EventAssistantMessagePartial, Payload: map[string]string{"text": "先查一下最终回复"}})
	// Session order on completion: the Done snapshot, then the commit.
	handle(contracts.Event{Type: contracts.EventModelContextUpdated, Payload: []provider.Message{user, call, tool, final}})
	handle(contracts.Event{Type: contracts.EventAssistantMessageCommitted, Payload: map[string]string{"text": "先查一下最终回复"}})
	handle(contracts.Event{Type: contracts.EventTurnCompleted})

	stored, err := service.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	steps := 0
	for _, row := range stored {
		if row.Kind != conversation.MessageKindAssistantStep {
			continue
		}
		steps++
		var envelope provider.StoredMessageEnvelope
		if err := json.Unmarshal([]byte(row.Metadata), &envelope); err != nil {
			t.Fatal(err)
		}
		if envelope.Terminal != (row.Text == "最终回复") {
			t.Fatalf("step %q terminal = %v", row.Text, envelope.Terminal)
		}
	}
	if steps != 2 {
		t.Fatalf("steps = %d, want 2", steps)
	}
	// The reply must be exactly what the final-only history mode keeps.
	history := conversation.ModelHistoryWithMode(stored, "final_response_only")
	if len(history) != 2 || history[1].Role != "assistant" || history[1].Text != "最终回复" {
		t.Fatalf("final-only history = %#v", history)
	}
}
