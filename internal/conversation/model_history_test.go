package conversation

import (
	"encoding/json"
	"strings"
	"testing"

	"voice-agent-system/internal/provider"
)

func TestNormalizeUserMessageTextRestoresOriginalSkillRequest(t *testing.T) {
	expanded := "## Active Agent Skills (MANDATORY)\n\n## Skill: publish-test-release\n\n发布流程说明。\n\n## Original user request\n$publish-test-release 先只发玩具项目"
	if got := NormalizeUserMessageText(expanded); got != "$publish-test-release 先只发玩具项目" {
		t.Fatalf("normalized text = %q", got)
	}
	if got := NormalizeUserMessageText("普通用户输入"); got != "普通用户输入" {
		t.Fatalf("ordinary text = %q", got)
	}
}

func TestModelHistoryNormalizesLegacyExpandedSkillUserMessage(t *testing.T) {
	messages := []Message{
		{
			TurnID: "turn-1", Kind: MessageKindUser, Role: "user",
			Text: "## Active Agent Skills (MANDATORY)\n\n## Skill: review\n\n指令正文\n\n## Original user request\n$review 检查代码",
		},
	}
	history := ModelHistory(messages)
	if len(history) != 1 || history[0].Text != "$review 检查代码" {
		t.Fatalf("history = %#v", history)
	}
}

func structuredMessage(t *testing.T, turnID, kind, stepID string, index int, message provider.Message, terminal bool, result *provider.ToolResult) Message {
	t.Helper()
	raw, err := json.Marshal(provider.StoredMessageEnvelope{
		Version:   provider.StoredMessageSchemaVersion,
		Kind:      kind,
		StepID:    stepID,
		StepIndex: index,
		Message:   message,
		ToolCall: func() *provider.ToolCall {
			if len(message.ToolCalls) == 0 {
				if result != nil {
					return &provider.ToolCall{ID: result.ID, Name: result.Name, Arguments: result.Arguments}
				}
				return nil
			}
			return &message.ToolCalls[0]
		}(),
		ToolResult: result,
		Terminal:   terminal,
	})
	if err != nil {
		t.Fatal(err)
	}
	return Message{
		TurnID: turnID, Kind: kind, StepID: stepID, StepIndex: index,
		Role: "assistant", Text: message.Text, Metadata: string(raw), Status: "completed",
	}
}

func TestModelHistoryRebuildsStructuredToolLoop(t *testing.T) {
	turnID := "turn-1"
	call := provider.ToolCall{ID: "call-1", Name: "read_file", Arguments: json.RawMessage(`{"path":"a.txt"}`)}
	messages := []Message{
		{TurnID: turnID, Kind: MessageKindUser, Role: "user", Text: "读取文件", Status: "completed"},
		structuredMessage(t, turnID, MessageKindAssistantStep, "step-1", 1, provider.Message{
			Role: "assistant", Text: "我先读取文件。", ToolCalls: []provider.ToolCall{call},
		}, false, nil),
		structuredMessage(t, turnID, MessageKindToolCall, call.ID, 1, provider.Message{}, false, &provider.ToolResult{
			ID: call.ID, Name: call.Name, Arguments: call.Arguments, Content: "内容",
		}),
		structuredMessage(t, turnID, MessageKindAssistantStep, "step-2", 2, provider.Message{
			Role: "assistant", Text: "文件内容已读取。",
		}, true, nil),
	}
	history := ModelHistory(messages)
	if len(history) != 4 || history[0].Role != "user" || history[1].Role != "assistant" || history[2].Role != "tool" || history[3].Text != "文件内容已读取。" {
		t.Fatalf("history = %#v", history)
	}
	if err := provider.ValidateMessages(history); err != nil {
		t.Fatal(err)
	}
}

func TestFinalResponseOnlyUsesTerminalStep(t *testing.T) {
	turnID := "turn-completed"
	call := provider.ToolCall{ID: "call-1", Name: "run_shell", Arguments: json.RawMessage(`{}`)}
	messages := []Message{
		{TurnID: turnID, Kind: MessageKindUser, Role: "user", Text: "执行任务", Status: "completed", TurnStatus: TurnCompleted},
		structuredMessage(t, turnID, MessageKindAssistantStep, "step-1", 1, provider.Message{Role: "assistant", Text: "执行中", ToolCalls: []provider.ToolCall{call}}, false, nil),
		structuredMessage(t, turnID, MessageKindToolCall, call.ID, 1, provider.Message{}, false, &provider.ToolResult{ID: call.ID, Name: call.Name, Content: "工具输出"}),
		structuredMessage(t, turnID, MessageKindAssistantStep, "step-2", 2, provider.Message{Role: "assistant", Text: "已完成"}, true, nil),
	}
	for _, mode := range []string{"", "full", provider.HistoryModeFinalResponseOnly} {
		history := ModelHistoryWithMode(messages, mode)
		if len(history) != 2 || history[0].Role != "user" || history[0].Text != "执行任务" ||
			history[1].Role != "assistant" || history[1].Text != "已完成" || len(history[1].ToolCalls) != 0 {
			t.Fatalf("history for mode %q = %#v", mode, history)
		}
	}
}

func TestInterruptedTurnRetainsAllStructuredEntries(t *testing.T) {
	turnID := "turn-failed"
	call := provider.ToolCall{ID: "call-1", Name: "run_shell", Arguments: json.RawMessage(`{"command":"go test ./..."}`)}
	messages := []Message{
		{TurnID: turnID, Kind: MessageKindUser, Role: "user", Text: "执行测试", Status: "completed", TurnStatus: TurnFailed},
		structuredMessage(t, turnID, MessageKindAssistantStep, "step-1", 1, provider.Message{Role: "assistant", Text: "开始执行", ToolCalls: []provider.ToolCall{call}}, false, nil),
		structuredMessage(t, turnID, MessageKindToolCall, call.ID, 1, provider.Message{}, false, &provider.ToolResult{ID: call.ID, Name: call.Name, Arguments: call.Arguments, Content: "工具尚未返回", IsError: true}),
	}
	history := ModelHistoryWithMode(messages, provider.HistoryModeFinalResponseOnly)
	if len(history) < 3 || history[0].Role != "user" || !strings.Contains(history[1].Text, "开始执行") {
		t.Fatalf("history = %#v", history)
	}
	if err := provider.ValidateMessages(history); err != nil {
		t.Fatal(err)
	}
}

// Checkpoints can store the following step before the previous step's tool
// result row exists. The protocol still needs each result directly after the
// step that requested it.
func TestModelHistoryPlacesToolResultsAfterTheirStepRegardlessOfRowOrder(t *testing.T) {
	callA := provider.ToolCall{ID: "a", Name: "read_file", Arguments: json.RawMessage(`{}`)}
	callB := provider.ToolCall{ID: "b", Name: "read_file", Arguments: json.RawMessage(`{}`)}
	result := func(id string) *provider.ToolResult {
		return &provider.ToolResult{ID: id, Name: "read_file", Arguments: json.RawMessage(`{}`), Content: "data-" + id}
	}
	stored := []Message{
		structuredMessage(t, "turn", MessageKindAssistantStep, "turn:step:1", 1, provider.Message{Role: "assistant", Text: "先看一眼", ToolCalls: []provider.ToolCall{callA, callB}}, false, nil),
		// Both following rows were stored before a's result.
		structuredMessage(t, "turn", MessageKindAssistantStep, "turn:step:2", 2, provider.Message{Role: "assistant", Text: "完成"}, true, nil),
		structuredMessage(t, "turn", MessageKindToolCall, "b", 0, provider.Message{Role: "assistant"}, false, result("b")),
		structuredMessage(t, "turn", MessageKindToolCall, "a", 0, provider.Message{Role: "assistant"}, false, result("a")),
	}

	history := ModelHistory(stored)
	var order []string
	for _, message := range history {
		order = append(order, message.Role+":"+message.ToolCallID)
	}
	want := []string{"assistant:", "tool:a", "tool:b", "assistant:"}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("history order = %v, want %v", order, want)
	}
	// The point of reordering: the same rows in stored order are not a valid
	// request, the rebuilt history is.
	if err := provider.ValidateMessages(history); err != nil {
		t.Fatalf("rebuilt history is not a valid request: %v", err)
	}
}

// A result whose step was never recorded must not be dropped silently.
func TestModelHistoryKeepsOrphanToolResults(t *testing.T) {
	orphan := &provider.ToolResult{ID: "lost", Name: "read_file", Arguments: json.RawMessage(`{}`), Content: "data"}
	stored := []Message{
		structuredMessage(t, "turn", MessageKindAssistantStep, "turn:step:1", 1, provider.Message{Role: "assistant", Text: "完成"}, true, nil),
		structuredMessage(t, "turn", MessageKindToolCall, "lost", 0, provider.Message{Role: "assistant"}, false, orphan),
	}
	history := ModelHistory(stored)
	if len(history) != 2 || history[1].Role != "tool" || history[1].ToolCallID != "lost" {
		t.Fatalf("history = %#v", history)
	}
}
