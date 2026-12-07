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

	"voice-agent-system/internal/provider"
)

type scriptedLLM struct {
	responses [][]provider.LLMEvent
	requests  []provider.LLMRequest
}

type gatedStreamingLLM struct {
	firstSent chan struct{}
	continue_ chan struct{}
}

type retryingStreamingLLM struct {
	attempt  int
	requests []provider.LLMRequest
}

func (l *gatedStreamingLLM) Generate(context.Context, provider.LLMRequest) ([]provider.LLMEvent, error) {
	return nil, nil
}

func (l *gatedStreamingLLM) GenerateStream(context.Context, provider.LLMRequest) (<-chan provider.LLMEvent, error) {
	out := make(chan provider.LLMEvent)
	go func() {
		defer close(out)
		out <- provider.LLMEvent{Delta: "first"}
		close(l.firstSent)
		<-l.continue_
		out <- provider.LLMEvent{Delta: " second"}
		out <- provider.LLMEvent{Done: true}
	}()
	return out, nil
}

func (l *retryingStreamingLLM) Generate(context.Context, provider.LLMRequest) ([]provider.LLMEvent, error) {
	return nil, nil
}

func (l *retryingStreamingLLM) GenerateStream(_ context.Context, request provider.LLMRequest) (<-chan provider.LLMEvent, error) {
	l.attempt++
	l.requests = append(l.requests, request)
	out := make(chan provider.LLMEvent, 2)
	if l.attempt == 1 {
		out <- provider.LLMEvent{Delta: "partial"}
		out <- provider.LLMEvent{Err: errors.New("response.failed: service_unavailable_error")}
	} else {
		out <- provider.LLMEvent{Delta: "complete"}
	}
	close(out)
	return out, nil
}

func (l *scriptedLLM) Generate(_ context.Context, request provider.LLMRequest) ([]provider.LLMEvent, error) {
	l.requests = append(l.requests, request)
	response := l.responses[0]
	l.responses = l.responses[1:]
	return response, nil
}

type testTool struct{}

func (testTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "echo", Description: "Echo input"}
}

func (testTool) Execute(_ context.Context, args json.RawMessage) (string, error) {
	return string(args), nil
}

func TestReActRuntimeExecutesToolAfterApproval(t *testing.T) {
	model := &scriptedLLM{responses: [][]provider.LLMEvent{
		{{ToolCall: &provider.ToolCall{ID: "call-1", Name: "echo", Arguments: json.RawMessage(`{"value":"ok"}`)}}},
		{{Delta: "final answer"}},
	}}
	runtime := NewReActRuntime(model, NewToolRegistry(testTool{}), 3)
	runtime.SetApprovalHandler(func(context.Context, provider.ApprovalRequest) (provider.PermissionDecision, error) {
		return provider.PermissionAllowOnce, nil
	})
	var events []provider.AgentEvent
	out, err := runtime.Run(context.Background(), provider.AgentRequest{Prompt: "do it"})
	if err != nil {
		t.Fatal(err)
	}
	for event := range out {
		if event.ModelMessages != nil && !event.Done {
			continue
		}
		events = append(events, event)
	}
	if len(events) != 5 {
		t.Fatalf("events = %d, want tool call, approval, result, final, done", len(events))
	}
	if events[0].ToolCall == nil || events[1].ApprovalRequest == nil || events[2].ToolResult == nil {
		t.Fatalf("unexpected tool event sequence: %#v", events[:3])
	}
	if events[2].ToolResult.Content != `{"value":"ok"}` {
		t.Fatalf("tool result = %q", events[2].ToolResult.Content)
	}
	if events[3].Delta != "final answer" || !events[4].Done {
		t.Fatalf("final events = %#v", events[3:5])
	}
	if len(model.requests) != 2 {
		t.Fatalf("model calls = %d, want 2", len(model.requests))
	}
}

func TestReActRuntimeUsesHumanDecision(t *testing.T) {
	model := &scriptedLLM{responses: [][]provider.LLMEvent{
		{{ToolCall: &provider.ToolCall{ID: "call-blocked", Name: "echo", Arguments: json.RawMessage(`{"value":"blocked"}`)}}},
		{{Delta: "I could not run it"}},
	}}
	runtime := NewReActRuntime(model, NewToolRegistry(testTool{}), 3)
	ctx := provider.WithApprovalHandler(context.Background(), func(context.Context, provider.ApprovalRequest) (provider.PermissionDecision, error) {
		return provider.PermissionRejectOnce, nil
	})
	out, err := runtime.Run(ctx, provider.AgentRequest{Prompt: "do it"})
	if err != nil {
		t.Fatal(err)
	}
	var result provider.ToolResult
	for event := range out {
		if event.ToolResult != nil {
			result = *event.ToolResult
		}
	}
	if !result.IsError || result.Content != "tool call rejected by user" {
		t.Fatalf("result = %#v", result)
	}
}

func TestReActRuntimeForwardsStreamingDeltaBeforeModelCompletes(t *testing.T) {
	model := &gatedStreamingLLM{
		firstSent: make(chan struct{}),
		continue_: make(chan struct{}),
	}
	runtime := NewReActRuntimeWithTimeout(model, NewToolRegistry(), 1, 0)
	out, err := runtime.Run(context.Background(), provider.AgentRequest{Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}

	select {
	case <-model.firstSent:
	case <-time.After(time.Second):
		t.Fatal("model did not emit the first delta")
	}
	select {
	case event := <-out:
		if event.ModelMessages != nil && !event.Done {
			event = <-out
		}
		if event.Delta != "first" {
			t.Fatalf("first agent event = %#v, want first delta", event)
		}
	case <-time.After(time.Second):
		t.Fatal("ReAct buffered the delta until the model stream completed")
	}

	close(model.continue_)
	var events []provider.AgentEvent
	for event := range out {
		events = append(events, event)
	}
	if len(events) != 2 || events[0].Delta != " second" || !events[1].Done {
		t.Fatalf("remaining events = %#v, want second delta then done", events)
	}
}

func TestReActRuntimeRetriesTransientStreamFailuresWithoutDiscardingOutput(t *testing.T) {
	model := &retryingStreamingLLM{}
	runtime := NewReActRuntimeWithTimeout(model, NewToolRegistry(), 1, 0)
	out, err := runtime.Run(context.Background(), provider.AgentRequest{Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	var events []provider.AgentEvent
	for event := range out {
		if event.ModelMessages != nil && !event.Done {
			continue
		}
		events = append(events, event)
	}
	if len(events) != 4 {
		t.Fatalf("events = %#v, want partial, retry, complete, done", events)
	}
	if events[0].Delta != "partial" {
		t.Fatalf("first event = %#v, want partial delta", events[0])
	}
	if events[1].Retry == nil || events[1].Retry.Attempt != 1 || events[1].Retry.ResetOutput {
		t.Fatalf("retry event = %#v, want retained-output attempt 1", events[1])
	}
	if events[2].Delta != "complete" || !events[3].Done {
		t.Fatalf("successful retry events = %#v", events[2:])
	}
	if len(model.requests) != 2 {
		t.Fatalf("model requests = %d, want 2", len(model.requests))
	}
	second := model.requests[1]
	if second.Prompt != "Continue the immediately preceding incomplete assistant response. Do not repeat text that is already present; continue from its exact ending and complete the original task." {
		t.Fatalf("retry prompt = %q", second.Prompt)
	}
	if len(second.Messages) != 2 || second.Messages[0].Text != "hello" || second.Messages[1].Text != "partial" || second.Messages[1].Role != "assistant" {
		t.Fatalf("retry messages = %#v", second.Messages)
	}
}

func TestReActRuntimeAddsMandatorySkillExecutionInstructions(t *testing.T) {
	model := &scriptedLLM{responses: [][]provider.LLMEvent{
		{{Delta: "done"}},
	}}
	runtime := NewReActRuntime(model, NewToolRegistry(), 1)
	skillRoot := "/tmp/agent-x-skills"
	out, err := runtime.Run(context.Background(), provider.AgentRequest{
		SystemPrompt:            "Base prompt",
		Prompt:                  "Use $playwright to inspect the page.",
		ActiveSkills:            []string{"playwright"},
		ActiveSkillInstructions: "Check npx before using playwright-cli.",
		SkillRoot:               skillRoot,
	})
	if err != nil {
		t.Fatal(err)
	}
	for range out {
	}
	if len(model.requests) != 1 {
		t.Fatalf("model calls = %d, want 1", len(model.requests))
	}
	systemPrompt := model.requests[0].SystemPrompt
	for _, expected := range []string{
		"MANDATORY SKILL EXECUTION",
		"playwright",
		"first executable step required by the referenced SKILL.md",
		"Check npx before using playwright-cli.",
		"resolve CODEX_HOME to /tmp",
	} {
		if !strings.Contains(systemPrompt, expected) {
			t.Fatalf("system prompt = %q, want %q", systemPrompt, expected)
		}
	}
}

func TestReActRuntimeListsSkillSummariesWithoutSkillDetails(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, "publish")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: publish\ndescription: Publish changes\n---\n\nPRIVATE DETAIL BODY"), 0o600); err != nil {
		t.Fatal(err)
	}
	model := &scriptedLLM{responses: [][]provider.LLMEvent{{{Delta: "done"}}}}
	runtime := NewReActRuntime(model, NewToolRegistry(), 1)
	out, err := runtime.Run(context.Background(), provider.AgentRequest{
		SystemPrompt: "Base prompt",
		Prompt:       "What Skills are available?",
		SkillRoot:    root,
	})
	if err != nil {
		t.Fatal(err)
	}
	for range out {
	}
	if len(model.requests) != 1 {
		t.Fatalf("model calls = %d, want 1", len(model.requests))
	}
	systemPrompt := model.requests[0].SystemPrompt
	if !strings.Contains(systemPrompt, "$publish: Publish changes") {
		t.Fatalf("system prompt = %q, want skill summary", systemPrompt)
	}
	if strings.Contains(systemPrompt, "PRIVATE DETAIL BODY") {
		t.Fatalf("system prompt contains skill details: %q", systemPrompt)
	}
}

// TestReActRuntimeBreaksIdenticalToolCallLoops reproduces the scheduled
// "每日资讯" incident: the model kept issuing the same search_web call with the
// same arguments every step. The loop breaker must abort the turn with an
// explicit error once the identical call repeats past the threshold, instead
// of letting it run to maxSteps.
func TestReActRuntimeBreaksIdenticalToolCallLoops(t *testing.T) {
	called := 0
	loopingTool := toolFunc{
		name: "search_web",
		def:  provider.ToolDefinition{Name: "search_web", Description: "search"},
		run: func(ctx context.Context, args json.RawMessage) (string, error) {
			called++
			return `{"results":[]}`, nil
		},
	}
	sameCall := []provider.LLMEvent{{ToolCall: &provider.ToolCall{ID: "", Name: "search_web", Arguments: json.RawMessage(`{"query":"2024年12月 资讯"}`)}}}
	responses := make([][]provider.LLMEvent, 0, 50)
	for i := 0; i < 50; i++ {
		responses = append(responses, sameCall)
	}
	model := &scriptedLLM{responses: responses}
	runtime := NewReActRuntime(model, NewToolRegistry(loopingTool), 1000)
	runtime.SetMaxRepeatedToolCalls(4)
	runtime.SetApprovalHandler(func(context.Context, provider.ApprovalRequest) (provider.PermissionDecision, error) {
		return provider.PermissionAllowOnce, nil
	})
	out, err := runtime.Run(context.Background(), provider.AgentRequest{Prompt: "拉取最新资讯"})
	if err != nil {
		t.Fatal(err)
	}
	var loopErr error
	for event := range out {
		if event.Err != nil {
			loopErr = event.Err
			break
		}
	}
	if loopErr == nil {
		t.Fatal("expected the loop breaker to abort the run")
	}
	if !strings.Contains(loopErr.Error(), "identical tool calls") {
		t.Fatalf("error = %v", loopErr)
	}
	// The breaker fires after the configured 4 identical calls, not after
	// the full maxSteps budget of 1000.
	if called > 4+2 {
		t.Fatalf("tool executed %d times, loop breaker fired too late", called)
	}
}

// Varying arguments must not trigger the breaker: the model legitimately
// retries with adjusted parameters.
func TestReActRuntimeAllowsDistinctToolCalls(t *testing.T) {
	model := &scriptedLLM{responses: [][]provider.LLMEvent{
		{{ToolCall: &provider.ToolCall{ID: "", Name: "search_web", Arguments: json.RawMessage(`{"query":"a"}`)}}},
		{{ToolCall: &provider.ToolCall{ID: "", Name: "search_web", Arguments: json.RawMessage(`{"query":"b"}`)}}},
		{{ToolCall: &provider.ToolCall{ID: "", Name: "search_web", Arguments: json.RawMessage(`{"query":"c"}`)}}},
		{{ToolCall: &provider.ToolCall{ID: "", Name: "search_web", Arguments: json.RawMessage(`{"query":"d"}`)}}},
		{{ToolCall: &provider.ToolCall{ID: "", Name: "search_web", Arguments: json.RawMessage(`{"query":"e"}`)}}},
		{{Delta: "done"}},
	}}
	runtime := NewReActRuntime(model, NewToolRegistry(toolFunc{
		name: "search_web",
		def:  provider.ToolDefinition{Name: "search_web", Description: "search"},
		run:  func(ctx context.Context, args json.RawMessage) (string, error) { return `{}`, nil },
	}), 10)
	runtime.SetApprovalHandler(func(context.Context, provider.ApprovalRequest) (provider.PermissionDecision, error) {
		return provider.PermissionAllowOnce, nil
	})
	out, err := runtime.Run(context.Background(), provider.AgentRequest{Prompt: "search several topics"})
	if err != nil {
		t.Fatal(err)
	}
	sawDone := false
	for event := range out {
		if event.Err != nil {
			t.Fatalf("distinct calls must not trip the breaker: %v", event.Err)
		}
		if event.Done {
			sawDone = true
		}
	}
	if !sawDone {
		t.Fatal("run should reach the final answer")
	}
}

type toolFunc struct {
	name string
	def  provider.ToolDefinition
	run  func(ctx context.Context, args json.RawMessage) (string, error)
}

func (t toolFunc) Definition() provider.ToolDefinition { return t.def }

func (t toolFunc) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	return t.run(ctx, args)
}

// A negative threshold disables the breaker: some workflows legitimately
// repeat the same call and rely on maxSteps alone.
func TestReActRuntimeDisablesLoopBreakerWithNegativeLimit(t *testing.T) {
	called := 0
	loopingTool := toolFunc{
		name: "search_web",
		def:  provider.ToolDefinition{Name: "search_web", Description: "search"},
		run: func(ctx context.Context, args json.RawMessage) (string, error) {
			called++
			return `{"results":[]}`, nil
		},
	}
	sameCall := []provider.LLMEvent{{ToolCall: &provider.ToolCall{ID: "", Name: "search_web", Arguments: json.RawMessage(`{"query":"x"}`)}}}
	responses := make([][]provider.LLMEvent, 0, 12)
	for i := 0; i < 12; i++ {
		responses = append(responses, sameCall)
	}
	model := &scriptedLLM{responses: responses}
	runtime := NewReActRuntime(model, NewToolRegistry(loopingTool), 12)
	runtime.SetMaxRepeatedToolCalls(-1)
	runtime.SetApprovalHandler(func(context.Context, provider.ApprovalRequest) (provider.PermissionDecision, error) {
		return provider.PermissionAllowOnce, nil
	})
	out, err := runtime.Run(context.Background(), provider.AgentRequest{Prompt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	for event := range out {
		if event.Err != nil {
			// The breaker is disabled, so only the maxSteps cap may fire.
			if !strings.Contains(event.Err.Error(), "exceeded maximum steps") {
				t.Fatalf("breaker must stay disabled: %v", event.Err)
			}
		}
	}
	if called != 12 {
		t.Fatalf("executed %d times, want all 12 steps to run", called)
	}
}
