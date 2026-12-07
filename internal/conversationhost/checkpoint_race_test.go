package conversationhost

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
)

// TestCheckpointAfterSnapshotKeepsToolCalls reproduces the production race:
// the 750ms checkpoint (text-only partial) and the ModelMessages snapshot
// (authoritative, with tool calls) both persist the same step row; when the
// checkpoint lands after the snapshot, the calls must not be lost.
// TestCheckpointAfterSnapshotKeepsToolCalls reproduces the production
// incident: after the authoritative ModelMessages snapshot (with tool
// calls) claims a step row, a later 750ms checkpoint carrying only text and
// a thought opened a duplicate call-less step row. The next turn's history
// rebuild then saw orphan function_call_outputs and the provider rejected
// the request.
func TestCheckpointAfterSnapshotKeepsToolCalls(t *testing.T) {
	repo := conversation.NewMemoryRepository()
	convs := conversation.NewService(repo, nil)
	ctx := context.Background()
	agent, err := convs.CreateAgent(ctx, "owner", conversation.CreateAgentInput{Name: "Agent", SystemPrompt: "Help"})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := convs.StartConversation(ctx, "owner", agent.ID, "race")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := convs.StartTurn(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	recorder := newTurnRecorder(convs, "owner", conv, turn, nil, nil, func(context.Context, contracts.Event) error { return nil })

	fullText := "模型输出的完整文本，包含最终结论。"
	call := provider.ToolCall{ID: "call_x", Name: "fetch_url", Arguments: json.RawMessage(`{"url":"https://x"}`)}
	snapshot := []provider.Message{
		{Role: "user", Text: "prompt"},
		{Role: "assistant", Text: fullText, ToolCalls: []provider.ToolCall{call}},
		{Role: "tool", ToolCallID: "call_x", Name: "fetch_url", Text: "result"},
	}

	// Reversed order case: checkpoint lands first (pending row without
	// calls), then the snapshot arrives and must claim + overwrite it.
	partialFirstEvent := contracts.Event{Type: contracts.EventAssistantMessagePartial, Payload: map[string]any{"text": fullText}, ConversationID: conv.ID, TurnID: turn.ID, CreatedAt: time.Now()}
	if err := recorder.Handle(ctx, partialFirstEvent); err != nil {
		t.Fatal(err)
	}

	// Snapshot first (authoritative, claims the pending row).
	snapshotEvent := contracts.Event{Type: contracts.EventModelContextUpdated, Payload: snapshot, ConversationID: conv.ID, TurnID: turn.ID, CreatedAt: time.Now()}
	if err := recorder.Handle(ctx, snapshotEvent); err != nil {
		t.Fatal(err)
	}
	// Checkpoint arrives after the snapshot with the same streamed text.
	partialEvent := contracts.Event{Type: contracts.EventAssistantMessagePartial, Payload: map[string]any{"text": fullText}, ConversationID: conv.ID, TurnID: turn.ID, CreatedAt: time.Now()}
	if err := recorder.Handle(ctx, partialEvent); err != nil {
		t.Fatal(err)
	}

	// Third case: after the snapshot claimed the pending row, a later
	// checkpoint arrives with a thought summary; it must not open a new
	// call-less step row duplicating the text.
	postSnapshotCheckpoint := contracts.Event{Type: contracts.EventAssistantMessagePartial, Payload: map[string]any{"text": fullText, "thought": "思考摘要"}, ConversationID: conv.ID, TurnID: turn.ID, CreatedAt: time.Now()}
	if err := recorder.Handle(ctx, postSnapshotCheckpoint); err != nil {
		t.Fatal(err)
	}

	messages, err := convs.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range messages {
		if message.Kind != conversation.MessageKindAssistantStep {
			continue
		}
		var envelope provider.StoredMessageEnvelope
		if err := json.Unmarshal([]byte(message.Metadata), &envelope); err != nil {
			t.Fatal(err)
		}
		if len(envelope.Message.ToolCalls) == 0 {
			t.Fatalf("step %s lost its tool calls after checkpoint: text=%q", message.StepID, message.Text)
		}
		if !strings.Contains(message.Text, fullText) {
			t.Fatalf("step %s text = %q", message.StepID, message.Text)
		}
	}
}
