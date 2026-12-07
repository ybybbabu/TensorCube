package conversation

import (
	"encoding/json"
	"strconv"
	"strings"

	"voice-agent-system/internal/provider"
)

const (
	expandedSkillPromptHeader = "## Active Agent Skills (MANDATORY)"
	originalUserRequestHeader = "## Original user request"
)

// NormalizeUserMessageText restores the original request from the expanded
// skill prompt format used by older Agent runs.
func NormalizeUserMessageText(text string) string {
	if !strings.Contains(text, expandedSkillPromptHeader) {
		return text
	}
	marker := "\n" + originalUserRequestHeader + "\n"
	index := strings.LastIndex(text, marker)
	if index < 0 {
		return text
	}
	original := strings.TrimSpace(text[index+len(marker):])
	if original == "" {
		return text
	}
	return original
}

// StructuredModelMessages converts a model-context snapshot into durable
// protocol-neutral rows. Callers can upsert the returned rows on every
// snapshot; StepID keeps the same step stable across repeated checkpoints.
func StructuredModelMessages(turnID string, messages []provider.Message, usage *provider.ContextUsage) ([]Message, error) {
	result := make([]Message, 0, len(messages))
	stepIndex := 0
	for _, message := range messages {
		switch message.Role {
		case "user":
			metadata := ""
			if len(message.Images) > 0 {
				raw, err := json.Marshal(map[string]any{"images": message.Images})
				if err != nil {
					return nil, err
				}
				metadata = string(raw)
			}
			result = append(result, Message{
				TurnID: turnID, Kind: MessageKindUser, Role: "user",
				Text: NormalizeUserMessageText(message.Text), Metadata: metadata, Status: "completed",
			})
		case "assistant":
			stepIndex++
			stepID := turnID + ":step:" + strconv.Itoa(stepIndex)
			envelope := provider.StoredMessageEnvelope{
				Version:    provider.StoredMessageSchemaVersion,
				Kind:       "assistant_step",
				StepID:     stepID,
				StepIndex:  stepIndex,
				Message:    message,
				TokenUsage: usage,
				Terminal:   len(message.ToolCalls) == 0,
			}
			raw, err := json.Marshal(envelope)
			if err != nil {
				return nil, err
			}
			result = append(result, Message{
				TurnID: turnID, Kind: MessageKindAssistantStep, StepID: stepID,
				StepIndex: stepIndex, Role: "assistant", Text: message.Text,
				Metadata: string(raw), Status: "completed",
			})
		case "tool":
			call := provider.ToolCall{ID: message.ToolCallID, Name: message.Name, Arguments: json.RawMessage(`{}`)}
			toolResult := provider.ToolResult{
				ID: message.ToolCallID, Name: message.Name, Arguments: call.Arguments,
				Content: message.Text, IsError: message.IsError,
			}
			envelope := provider.StoredMessageEnvelope{
				Version:    provider.StoredMessageSchemaVersion,
				Kind:       "tool_call",
				StepID:     message.ToolCallID,
				ToolCall:   &call,
				ToolResult: &toolResult,
			}
			raw, err := json.Marshal(envelope)
			if err != nil {
				return nil, err
			}
			result = append(result, Message{
				TurnID: turnID, Kind: MessageKindToolCall, StepID: message.ToolCallID,
				Role: "assistant", Text: message.Text, Metadata: string(raw), Status: "completed",
			})
		}
	}
	return result, nil
}
