package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/skills"
)

func TestServiceStreamsAndKeepsHistory(t *testing.T) {
	runtime := &recordingRuntime{}
	service := NewService(runtime)
	sessionID, err := service.NewSession(context.Background(), SessionSpec{SystemPrompt: "Be brief"})
	if err != nil {
		t.Fatal(err)
	}
	var text string
	err = service.Prompt(context.Background(), sessionID, "hello", func(event Event) error {
		text += event.Delta
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if text != "hello world" {
		t.Fatalf("text = %q", text)
	}
	if runtime.requests[0].SystemPrompt != "Be brief" {
		t.Fatalf("system prompt = %q", runtime.requests[0].SystemPrompt)
	}

	err = service.Prompt(context.Background(), sessionID, "again", func(Event) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(runtime.requests[1].History) != 2 {
		t.Fatalf("history = %#v", runtime.requests[1].History)
	}
}

func TestServiceResolvesSkillIntoAgentRequest(t *testing.T) {
	root := t.TempDir()
	writeAgentSkill(t, root, "playwright", "---\nname: playwright\ndescription: Browser automation\n---\nUse playwright-cli.")
	runtime := &recordingRuntime{}
	service := NewService(runtime)
	service.skills = skills.NewCatalog(root)

	sessionID, err := service.NewSession(context.Background(), SessionSpec{})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Prompt(context.Background(), sessionID, "Use $playwright to inspect the page.", func(Event) error {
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
}

func writeAgentSkill(t *testing.T, root, name, content string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

type recordingRuntime struct {
	requests []provider.AgentRequest
}

func (r *recordingRuntime) Run(_ context.Context, request provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	r.requests = append(r.requests, request)
	events := make(chan provider.AgentEvent, 2)
	events <- provider.AgentEvent{Delta: "hello "}
	events <- provider.AgentEvent{Delta: "world", Done: true}
	close(events)
	return events, nil
}
