package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"voice-agent-system/internal/agent"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/skills"
)

func TestStdioInitializeNewSessionAndPrompt(t *testing.T) {
	service := agent.NewService(staticRuntime{})
	server := NewServer(service)
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":"/tmp","mcpServers":[]}}`,
	}, "\n") + "\n"
	var output bytes.Buffer
	if err := server.ServeStdio(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %d: %s", len(lines), output.String())
	}
	var created struct {
		Result sessionNewResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &created); err != nil {
		t.Fatal(err)
	}
	if created.Result.SessionID == "" {
		t.Fatal("missing session id")
	}

	prompt := message{JSONRPC: "2.0", ID: json.RawMessage(`3`), Method: SessionPrompt, Params: mustRaw(promptParams{
		SessionID: created.Result.SessionID,
		Prompt:    []contentBlock{{Type: "text", Text: "hello"}},
	})}
	var messages []message
	if err := server.handle(context.Background(), prompt, func(value message) error {
		messages = append(messages, value)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 || messages[0].Method != SessionUpdate {
		t.Fatalf("messages = %#v", messages)
	}
	result, ok := messages[1].Result.(promptResult)
	if !ok || result.StopReason != "end_turn" {
		t.Fatalf("result = %#v", messages[1].Result)
	}
}

func TestPromptCanBeCanceledWhileRunning(t *testing.T) {
	runtime := &cancelRuntime{started: make(chan struct{})}
	service := agent.NewService(runtime)
	server := NewServer(service)
	sessionID, err := service.NewSession(context.Background(), agent.SessionSpec{})
	if err != nil {
		t.Fatal(err)
	}
	prompt := message{JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: SessionPrompt, Params: mustRaw(promptParams{
		SessionID: sessionID,
		Prompt:    []contentBlock{{Type: "text", Text: "wait"}},
	})}
	var mu sync.Mutex
	var messages []message
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.handle(context.Background(), prompt, func(value message) error {
			mu.Lock()
			messages = append(messages, value)
			mu.Unlock()
			return nil
		})
	}()
	select {
	case <-runtime.started:
	case <-time.After(time.Second):
		t.Fatal("prompt did not start")
	}
	cancel := message{JSONRPC: "2.0", Method: SessionCancel, Params: mustRaw(sessionIDParams{SessionID: sessionID})}
	if err := server.handle(context.Background(), cancel, func(message) error {
		t.Fatal("cancel notification must not produce a response")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("prompt was not canceled")
	}
	mu.Lock()
	defer mu.Unlock()
	result, ok := messages[len(messages)-1].Result.(promptResult)
	if !ok || result.StopReason != "cancelled" {
		t.Fatalf("messages = %#v", messages)
	}
}

func TestToolCallUpdatesIncludeRequiredKind(t *testing.T) {
	server := NewServer(agent.NewService(toolEventRuntime{}))
	sessionID, err := server.service.NewSession(context.Background(), agent.SessionSpec{})
	if err != nil {
		t.Fatal(err)
	}
	prompt := message{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`1`),
		Method:  SessionPrompt,
		Params: mustRaw(promptParams{
			SessionID: sessionID,
			Prompt:    []contentBlock{{Type: "text", Text: "run"}},
		}),
	}
	var messages []message
	if err := server.handle(context.Background(), prompt, func(value message) error {
		messages = append(messages, value)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(messages) != 3 {
		t.Fatalf("messages = %#v", messages)
	}
	for _, item := range messages[:2] {
		var update sessionUpdateParams
		if err := json.Unmarshal(item.Params, &update); err != nil {
			t.Fatal(err)
		}
		if update.Update.ToolCall == nil || update.Update.ToolCall.Kind != "execute" {
			t.Fatalf("tool update = %#v", update.Update.ToolCall)
		}
	}
}

func TestThoughtUpdatesUseACPThoughtChunk(t *testing.T) {
	server := NewServer(agent.NewService(thoughtRuntime{}))
	sessionID, err := server.service.NewSession(context.Background(), agent.SessionSpec{})
	if err != nil {
		t.Fatal(err)
	}
	prompt := message{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`1`),
		Method:  SessionPrompt,
		Params: mustRaw(promptParams{
			SessionID: sessionID,
			Prompt:    []contentBlock{{Type: "text", Text: "think"}},
		}),
	}
	var messages []message
	if err := server.handle(context.Background(), prompt, func(value message) error {
		messages = append(messages, value)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 {
		t.Fatalf("messages = %#v", messages)
	}
	var update sessionUpdateParams
	if err := json.Unmarshal(messages[0].Params, &update); err != nil {
		t.Fatal(err)
	}
	if update.Update.SessionUpdate != "agent_thought_chunk" || update.Update.Content.Text != "先检查工具。" {
		t.Fatalf("update = %#v", update.Update)
	}
}

func TestSkillEndpointsListAndReadFromAgentCatalog(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "pdf"), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: pdf\ndescription: PDF work\n---\nRead PDFs carefully."
	if err := os.WriteFile(filepath.Join(root, "pdf", "SKILL.md"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	server := NewServerWithSkills(agent.NewService(staticRuntime{}), "", skills.NewCatalog(root))

	var listed message
	if err := server.handle(context.Background(), message{JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: SkillsList}, func(value message) error {
		listed = value
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(listed.Result)
	if err != nil {
		t.Fatal(err)
	}
	var listResult struct {
		Items []skills.Skill `json:"items"`
	}
	if err := json.Unmarshal(payload, &listResult); err != nil {
		t.Fatal(err)
	}
	if len(listResult.Items) != 1 || listResult.Items[0].Name != "pdf" {
		t.Fatalf("items = %#v", listResult.Items)
	}

	var read message
	if err := server.handle(context.Background(), message{JSONRPC: "2.0", ID: json.RawMessage(`2`), Method: SkillsRead, Params: mustRaw(skillReadParams{Name: "pdf"})}, func(value message) error {
		read = value
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	payload, err = json.Marshal(read.Result)
	if err != nil {
		t.Fatal(err)
	}
	var skill skills.ReadResult
	if err := json.Unmarshal(payload, &skill); err != nil {
		t.Fatal(err)
	}
	if skill.Description != "PDF work" || skill.Content != content {
		t.Fatalf("skill = %#v", skill)
	}
}

type staticRuntime struct{}

func (staticRuntime) Run(_ context.Context, _ provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	events := make(chan provider.AgentEvent, 1)
	events <- provider.AgentEvent{Delta: "response", Done: true}
	close(events)
	return events, nil
}

type toolEventRuntime struct{}

func (toolEventRuntime) Run(_ context.Context, _ provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	events := make(chan provider.AgentEvent, 3)
	events <- provider.AgentEvent{ToolCall: &provider.ToolCall{ID: "call-1", Name: "run_shell", Arguments: json.RawMessage(`{"command":"pwd"}`)}}
	events <- provider.AgentEvent{ToolResult: &provider.ToolResult{ID: "call-1", Name: "run_shell", Content: "/tmp"}}
	events <- provider.AgentEvent{Done: true}
	close(events)
	return events, nil
}

type thoughtRuntime struct{}

func (thoughtRuntime) Run(_ context.Context, _ provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	events := make(chan provider.AgentEvent, 2)
	events <- provider.AgentEvent{Thought: "先检查工具。"}
	events <- provider.AgentEvent{Done: true}
	close(events)
	return events, nil
}

type cancelRuntime struct {
	started chan struct{}
}

func (r *cancelRuntime) Run(ctx context.Context, _ provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	events := make(chan provider.AgentEvent)
	close(r.started)
	go func() {
		<-ctx.Done()
		close(events)
	}()
	return events, nil
}
