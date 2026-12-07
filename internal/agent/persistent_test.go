package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/skills"
)

type persistentTestRuntime struct{}

func (persistentTestRuntime) Run(_ context.Context, req provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	out := make(chan provider.AgentEvent, 2)
	go func() {
		out <- provider.AgentEvent{Delta: "reply to: " + req.Prompt}
		out <- provider.AgentEvent{Done: true}
		close(out)
	}()
	return out, nil
}

type interleavedPersistentRuntime struct{}

func (interleavedPersistentRuntime) Run(_ context.Context, _ provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	out := make(chan provider.AgentEvent, 6)
	out <- provider.AgentEvent{Thought: "先分析目录。"}
	out <- provider.AgentEvent{ToolCall: &provider.ToolCall{ID: "tool-1", Name: "read_file", Arguments: []byte(`{"path":"README.md"}`)}}
	out <- provider.AgentEvent{Thought: "再检查文件。"}
	out <- provider.AgentEvent{ToolResult: &provider.ToolResult{ID: "tool-1", Name: "read_file", Content: "file contents"}}
	out <- provider.AgentEvent{Delta: "完成。"}
	out <- provider.AgentEvent{Done: true}
	close(out)
	return out, nil
}

func TestPersistentServiceStoresConversationMessages(t *testing.T) {
	ctx := context.Background()
	repo := conversation.NewMemoryRepository()
	conversations := conversation.NewService(repo)
	service := NewPersistentService(conversations, persistentTestRuntime{}, "local")

	sessionID, err := service.NewSession(ctx, SessionSpec{SystemPrompt: "test"})
	if err != nil {
		t.Fatal(err)
	}
	var events []Event
	if err := service.Prompt(ctx, sessionID, "hello", func(event Event) error {
		events = append(events, event)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) == 0 || !events[len(events)-1].Done {
		t.Fatalf("events = %#v, want terminal event", events)
	}

	messages, err := conversations.ListMessages(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 {
		t.Fatalf("message count = %d, want 2", len(messages))
	}
	if messages[0].Role != "user" || messages[0].Text != "hello" {
		t.Fatalf("user message = %#v", messages[0])
	}
	if messages[1].Kind != conversation.MessageKindAssistantStep || messages[1].Text != "reply to: hello" {
		t.Fatalf("assistant message = %#v", messages[1])
	}
}

func TestPersistentServiceStoresInterleavedAssistantBlocks(t *testing.T) {
	ctx := context.Background()
	repo := conversation.NewMemoryRepository()
	conversations := conversation.NewService(repo)
	service := NewPersistentService(conversations, interleavedPersistentRuntime{}, "local")

	sessionID, err := service.NewSession(ctx, SessionSpec{SystemPrompt: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Prompt(ctx, sessionID, "inspect the project", func(Event) error { return nil }); err != nil {
		t.Fatal(err)
	}

	messages, err := conversations.ListMessages(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 {
		t.Fatalf("message count = %d, want 2", len(messages))
	}
	var metadata provider.StoredMessageEnvelope
	if err := json.Unmarshal([]byte(messages[1].Metadata), &metadata); err != nil {
		t.Fatalf("metadata = %q: %v", messages[1].Metadata, err)
	}
	if metadata.Kind != "assistant_step" || metadata.Message.ReasoningSummary != "先分析目录。再检查文件。" {
		t.Fatalf("metadata = %#v", metadata)
	}
}

func TestPersistentServiceStoresPartialAssistantOnRuntimeFailure(t *testing.T) {
	ctx := context.Background()
	repo := conversation.NewMemoryRepository()
	conversations := conversation.NewService(repo)
	service := NewPersistentService(conversations, partialFailureRuntime{}, "local")

	sessionID, err := service.NewSession(ctx, SessionSpec{SystemPrompt: "test"})
	if err != nil {
		t.Fatal(err)
	}
	err = service.Prompt(ctx, sessionID, "hello", func(Event) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "runtime stopped") {
		t.Fatalf("err = %v, want runtime failure", err)
	}

	messages, err := conversations.ListMessages(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 {
		t.Fatalf("message count = %d, want user plus partial assistant", len(messages))
	}
	if messages[1].Kind != conversation.MessageKindAssistantStep || messages[1].Text != "partial answer" {
		t.Fatalf("partial message = %#v", messages[1])
	}
}

func TestPersistentServiceLoadsConversationAfterRestart(t *testing.T) {
	ctx := context.Background()
	repo := conversation.NewMemoryRepository()
	conversations := conversation.NewService(repo)
	first := NewPersistentService(conversations, persistentTestRuntime{}, "local")
	sessionID, err := first.NewSession(ctx, SessionSpec{SystemPrompt: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Prompt(ctx, sessionID, "first", func(Event) error { return nil }); err != nil {
		t.Fatal(err)
	}

	second := NewPersistentService(conversations, persistentTestRuntime{}, "local")
	if err := second.LoadSession(ctx, sessionID); err != nil {
		t.Fatal(err)
	}
	if err := second.Prompt(ctx, sessionID, "second", func(Event) error { return nil }); err != nil {
		t.Fatal(err)
	}
	messages, err := conversations.ListMessages(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 4 || messages[2].Text != "second" {
		t.Fatalf("messages after reload = %#v", messages)
	}
}

func TestPersistentServiceRejectsUnknownSkillBeforeStartingTurn(t *testing.T) {
	ctx := context.Background()
	repo := conversation.NewMemoryRepository()
	conversations := conversation.NewService(repo)
	service := NewPersistentService(conversations, persistentTestRuntime{}, "local")
	service.skills = skills.NewCatalog(t.TempDir())

	sessionID, err := service.NewSession(ctx, SessionSpec{SystemPrompt: "test"})
	if err != nil {
		t.Fatal(err)
	}
	err = service.Prompt(ctx, sessionID, "use $missing", func(Event) error { return nil })
	if !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("err = %v, want skill not found", err)
	}
	messages, err := conversations.ListMessages(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 0 {
		t.Fatalf("messages = %#v, want no persisted messages", messages)
	}
}

func TestPersistentServiceResolvesSkillIntoAgentRequest(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	skillDir := filepath.Join(root, "playwright")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: playwright\ndescription: Browser automation\n---\nUse playwright-cli."), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := conversation.NewMemoryRepository()
	conversations := conversation.NewService(repo)
	runtime := &capturingPersistentRuntime{}
	service := NewPersistentService(conversations, runtime, "local")
	service.skills = skills.NewCatalog(root)

	sessionID, err := service.NewSession(ctx, SessionSpec{})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Prompt(ctx, sessionID, "Use $playwright to inspect the page.", func(Event) error {
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if len(runtime.requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(runtime.requests))
	}
	request := runtime.requests[0]
	if len(request.ActiveSkills) != 1 || request.ActiveSkills[0] != "playwright" {
		t.Fatalf("active skills = %#v", request.ActiveSkills)
	}
	if request.SkillRoot != root {
		t.Fatalf("skill root = %q, want %q", request.SkillRoot, root)
	}
	if !strings.Contains(request.Prompt, "Use playwright-cli.") ||
		!strings.Contains(request.Prompt, "Use $playwright to inspect the page.") {
		t.Fatalf("prompt = %q, want resolved skill and original request", request.Prompt)
	}
	messages, err := conversations.ListMessages(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) == 0 || messages[0].Text != "Use $playwright to inspect the page." {
		t.Fatalf("stored user message = %#v, want original request", messages)
	}
}

type capturingPersistentRuntime struct {
	requests []provider.AgentRequest
}

type partialFailureRuntime struct{}

func (partialFailureRuntime) Run(_ context.Context, _ provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	out := make(chan provider.AgentEvent, 2)
	out <- provider.AgentEvent{Delta: "partial answer"}
	out <- provider.AgentEvent{Err: errors.New("runtime stopped")}
	close(out)
	return out, nil
}

type unexpectedCloseRuntime struct{}

func (unexpectedCloseRuntime) Run(_ context.Context, _ provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	out := make(chan provider.AgentEvent, 1)
	out <- provider.AgentEvent{Delta: "partial before close"}
	close(out)
	return out, nil
}

type blockedAfterOutputRuntime struct{}

func (blockedAfterOutputRuntime) Run(ctx context.Context, _ provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	out := make(chan provider.AgentEvent, 1)
	go func() {
		out <- provider.AgentEvent{Thought: "正在检查现场。"}
		<-ctx.Done()
		close(out)
	}()
	return out, nil
}

func (r *capturingPersistentRuntime) Run(_ context.Context, request provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	r.requests = append(r.requests, request)
	out := make(chan provider.AgentEvent, 1)
	out <- provider.AgentEvent{Done: true}
	close(out)
	return out, nil
}

func TestPersistentServiceMarksUnexpectedRuntimeCloseAsFailedAndKeepsPartial(t *testing.T) {
	ctx := context.Background()
	repo := conversation.NewMemoryRepository()
	conversations := conversation.NewService(repo)
	service := NewPersistentService(conversations, unexpectedCloseRuntime{}, "local")
	sessionID, err := service.NewSession(ctx, SessionSpec{})
	if err != nil {
		t.Fatal(err)
	}
	err = service.Prompt(ctx, sessionID, "hello", func(Event) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "closed before completion") {
		t.Fatalf("err = %v, want unexpected close error", err)
	}
	messages, err := conversations.ListMessages(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 || messages[1].Kind != conversation.MessageKindAssistantStep || messages[1].Text != "partial before close" {
		t.Fatalf("messages = %#v, want persisted partial assistant", messages)
	}
}

func TestPersistentServiceCheckpointsBlockedRuntime(t *testing.T) {
	ctx := context.Background()
	repo := conversation.NewMemoryRepository()
	conversations := conversation.NewService(repo)
	service := NewPersistentService(conversations, blockedAfterOutputRuntime{}, "local")
	sessionID, err := service.NewSession(ctx, SessionSpec{})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- service.Prompt(ctx, sessionID, "hello", func(Event) error { return nil })
	}()
	time.Sleep(50 * time.Millisecond)
	if err := service.Cancel(ctx, sessionID); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Fatal("expected canceled prompt")
	}
}

// snapshotRuntime emits what ReActRuntime emits for two tool steps and a final
// answer: deltas first, then the protocol snapshot of every step.
type snapshotRuntime struct{}

func (snapshotRuntime) Run(_ context.Context, _ provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	out := make(chan provider.AgentEvent, 32)
	speak := func(role, text string, calls ...provider.ToolCall) provider.Message {
		message := provider.Message{Role: role, Text: text}
		if role == "assistant" {
			message.ToolCalls = calls
		}
		return message
	}
	first := speak("assistant", "我先确认两件事", provider.ToolCall{ID: "c1", Name: "list_interfaces", Arguments: json.RawMessage(`{}`)})
	second := speak("assistant", "", provider.ToolCall{ID: "c2", Name: "create_interface", Arguments: json.RawMessage(`{}`)})
	final := speak("assistant", "最终回复")
	snapshot := func(messages ...provider.Message) {
		out <- provider.AgentEvent{ModelMessages: messages}
	}
	out <- provider.AgentEvent{Delta: "我先确认两件事"}
	snapshot(speak("user", "task"), first)
	out <- provider.AgentEvent{ToolResult: &provider.ToolResult{ID: "c1", Name: "list_interfaces", Content: "[]"}}
	snapshot(speak("user", "task"), first, provider.Message{Role: "tool", ToolCallID: "c1", Name: "list_interfaces", Text: "[]"})
	snapshot(speak("user", "task"), first, provider.Message{Role: "tool", ToolCallID: "c1", Name: "list_interfaces", Text: "[]"}, second)
	out <- provider.AgentEvent{ToolResult: &provider.ToolResult{ID: "c2", Name: "create_interface", Content: "{}"}}
	snapshot(speak("user", "task"), first, provider.Message{Role: "tool", ToolCallID: "c1", Name: "list_interfaces", Text: "[]"}, second, provider.Message{Role: "tool", ToolCallID: "c2", Name: "create_interface", Text: "{}"})
	out <- provider.AgentEvent{Delta: "最终回复"}
	out <- provider.AgentEvent{Done: true, ModelMessages: []provider.Message{speak("user", "task"), first, provider.Message{Role: "tool", ToolCallID: "c1", Name: "list_interfaces", Text: "[]"}, second, provider.Message{Role: "tool", ToolCallID: "c2", Name: "create_interface", Text: "{}"}, final}}
	close(out)
	return out, nil
}

func TestPersistentServiceKeepsEachStepTextWithProtocolSnapshots(t *testing.T) {
	ctx := context.Background()
	repo := conversation.NewMemoryRepository()
	conversations := conversation.NewService(repo)
	service := NewPersistentService(conversations, snapshotRuntime{}, "local")

	sessionID, err := service.NewSession(ctx, SessionSpec{SystemPrompt: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Prompt(ctx, sessionID, "task", func(Event) error { return nil }); err != nil {
		t.Fatal(err)
	}
	messages, err := conversations.ListMessages(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	var steps []conversation.Message
	for _, message := range messages {
		if message.Kind == conversation.MessageKindAssistantStep {
			steps = append(steps, message)
		}
	}
	want := []struct {
		text     string
		terminal bool
	}{{"我先确认两件事", false}, {"", false}, {"最终回复", true}}
	if len(steps) != len(want) {
		t.Fatalf("steps = %d, want %d: %#v", len(steps), len(want), steps)
	}
	for index, expected := range want {
		step := steps[index]
		var envelope provider.StoredMessageEnvelope
		if err := json.Unmarshal([]byte(step.Metadata), &envelope); err != nil {
			t.Fatal(err)
		}
		if step.Text != expected.text || envelope.Message.Text != expected.text || step.StepIndex != index+1 || envelope.Terminal != expected.terminal {
			t.Fatalf("step %d: text %q (envelope %q) index %d terminal %v, want %q index %d terminal %v",
				index+1, step.Text, envelope.Message.Text, step.StepIndex, envelope.Terminal, expected.text, index+1, expected.terminal)
		}
	}
}
