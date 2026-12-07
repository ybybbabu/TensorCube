package agent

import (
	"context"
	"testing"

	"voice-agent-system/internal/provider"
)

func TestSubagentManagerRunsIndependentTaskAndReturnsResult(t *testing.T) {
	manager := NewSubagentManager(func(_ context.Context, request provider.AgentRequest) (<-chan provider.AgentEvent, error) {
		if request.ConversationID != "" {
			t.Errorf("child conversation id = %q, want isolated child run", request.ConversationID)
		}
		if request.WorkingDir != "/workspace/project" {
			t.Errorf("child working directory = %q, want inherited project directory", request.WorkingDir)
		}
		out := make(chan provider.AgentEvent, 2)
		out <- provider.AgentEvent{Delta: "测试方案已完成"}
		out <- provider.AgentEvent{Done: true}
		close(out)
		return out, nil
	})

	run, err := manager.Start(context.Background(), provider.AgentRequest{
		RunID:          "parent-1",
		ConversationID: "conversation-1",
		WorkingDir:     "/workspace/project",
		History:        []string{"user: implement feature"},
	}, "测试人员", "为当前功能设计测试方案", "", nil)
	if err != nil {
		t.Fatalf("start subagent: %v", err)
	}
	if run.Status != SubagentRunning || run.ParentRunID != "parent-1" {
		t.Fatalf("initial run = %#v", run)
	}

	completed, err := manager.Wait(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("wait subagent: %v", err)
	}
	if completed.Status != SubagentCompleted || completed.Result != "测试方案已完成" {
		t.Fatalf("completed run = %#v", completed)
	}
	if len(manager.List("parent-1")) != 1 {
		t.Fatalf("parent subagent list = %#v", manager.List("parent-1"))
	}
}

func TestSubagentManagerHonorsCancellation(t *testing.T) {
	manager := NewSubagentManager(func(ctx context.Context, _ provider.AgentRequest) (<-chan provider.AgentEvent, error) {
		out := make(chan provider.AgentEvent)
		go func() {
			<-ctx.Done()
			close(out)
		}()
		return out, nil
	})
	run, err := manager.Start(context.Background(), provider.AgentRequest{RunID: "parent-2"}, "开发人员", "执行实现", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Cancel(run.ID); err != nil {
		t.Fatal(err)
	}
	completed, err := manager.Wait(context.Background(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if completed.Status != SubagentCanceled {
		t.Fatalf("status = %q, want canceled", completed.Status)
	}
}

func TestReActRuntimeExposesSubagentToolsOnlyToParent(t *testing.T) {
	model := &scriptedLLM{responses: [][]provider.LLMEvent{{{Delta: "done"}}}}
	runtime := NewReActRuntimeWithTimeout(model, NewToolRegistry(), 1, 0)
	out, err := runtime.Run(context.Background(), provider.AgentRequest{Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	for range out {
	}
	if len(model.requests) != 1 {
		t.Fatalf("model calls = %d", len(model.requests))
	}
	names := map[string]bool{}
	for _, tool := range model.requests[0].Tools {
		names[tool.Name] = true
	}
	for _, name := range []string{"spawn_subagent", "list_subagents", "wait_subagent", "cancel_subagent"} {
		if !names[name] {
			t.Fatalf("missing subagent tool %q in %#v", name, names)
		}
	}

	manager := runtime.SubagentManager()
	if _, err := manager.Wait(context.Background(), "missing"); err == nil {
		t.Fatal("missing subagent should return an error")
	}
}
