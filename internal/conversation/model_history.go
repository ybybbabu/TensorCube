package conversation

import (
	"encoding/json"

	"voice-agent-system/internal/provider"
)

// ModelHistory reconstructs the provider-neutral message stream from the
// durable user, assistant-step, and tool-call records.
func ModelHistory(messages []Message) []provider.Message {
	return rebuildModelHistory(messages, false)
}

// ModelHistoryWithMode applies the configured history policy to structured
// turn records. Completed turns in final_response_only retain only their
// terminal assistant step; interrupted turns retain all recorded entries.
func ModelHistoryWithMode(messages []Message, mode string) []provider.Message {
	return rebuildModelHistory(messages, provider.NormalizeHistoryMode(mode) == provider.HistoryModeFinalResponseOnly)
}

type turnHistory struct {
	user    *Message
	entries []Message
	status  TurnStatus
}

func rebuildModelHistory(messages []Message, finalOnly bool) []provider.Message {
	turns := make([]*turnHistory, 0)
	byID := make(map[string]*turnHistory)
	for index := range messages {
		message := &messages[index]
		turn := byID[message.TurnID]
		if turn == nil {
			turn = &turnHistory{status: message.TurnStatus}
			byID[message.TurnID] = turn
			turns = append(turns, turn)
		}
		if turn.status == "" {
			turn.status = message.TurnStatus
		}
		switch message.Kind {
		case MessageKindUser:
			if turn.user == nil {
				turn.user = message
			}
		case MessageKindAssistantStep, MessageKindToolCall:
			turn.entries = append(turn.entries, *message)
		default:
			panic("conversation: unsupported message kind")
		}
	}

	result := make([]provider.Message, 0, len(messages))
	for _, turn := range turns {
		if turn.user != nil {
			result = append(result, modelUserMessage(*turn.user))
		}
		if finalOnly && turn.status == TurnCompleted {
			appendTerminalStep(&result, turn.entries)
			continue
		}
		appendAllEntries(&result, turn.entries)
	}
	return provider.CloseInterruptedToolCalls(result)
}

func appendTerminalStep(result *[]provider.Message, entries []Message) {
	for index := len(entries) - 1; index >= 0; index-- {
		if entries[index].Kind != MessageKindAssistantStep {
			continue
		}
		var envelope provider.StoredMessageEnvelope
		if err := json.Unmarshal([]byte(entries[index].Metadata), &envelope); err == nil && envelope.Terminal {
			*result = append(*result, provider.Message{Role: "assistant", Text: envelope.Message.Text})
			return
		}
	}
}

func appendAllEntries(result *[]provider.Message, entries []Message) {
	// A checkpoint can store the next step before the previous step's tool
	// result row exists. The protocol needs each result right after the step
	// that requested it, so place results by their owning step, not row order.
	results := make(map[string]provider.Message, len(entries))
	for _, entry := range entries {
		if entry.Kind != MessageKindToolCall {
			continue
		}
		var envelope provider.StoredMessageEnvelope
		if err := json.Unmarshal([]byte(entry.Metadata), &envelope); err != nil || envelope.ToolResult == nil {
			continue
		}
		results[envelope.ToolResult.ID] = provider.Message{
			Role:       "tool",
			ToolCallID: envelope.ToolResult.ID,
			Name:       envelope.ToolResult.Name,
			Text:       envelope.ToolResult.Content,
			IsError:    envelope.ToolResult.IsError,
		}
	}
	emitted := make(map[string]bool, len(results))
	for _, entry := range entries {
		var envelope provider.StoredMessageEnvelope
		if err := json.Unmarshal([]byte(entry.Metadata), &envelope); err != nil {
			continue
		}
		switch entry.Kind {
		case MessageKindAssistantStep:
			if envelope.Message.Role == "assistant" {
				*result = append(*result, envelope.Message)
			}
			for _, call := range envelope.Message.ToolCalls {
				if found, ok := results[call.ID]; ok && !emitted[call.ID] {
					*result = append(*result, found)
					emitted[call.ID] = true
				}
			}
		case MessageKindToolCall:
			if envelope.ToolResult == nil || emitted[envelope.ToolResult.ID] {
				continue
			}
			// A result whose step is not recorded, such as a step lost before
			// its snapshot, is still kept in row order.
			*result = append(*result, results[envelope.ToolResult.ID])
			emitted[envelope.ToolResult.ID] = true
		}
	}
}

func modelUserMessage(message Message) provider.Message {
	var metadata struct {
		Images           []provider.ImageInput `json:"images"`
		ReferenceContext []struct {
			Text string `json:"text"`
			Path string `json:"path"`
		} `json:"reference_context"`
	}
	_ = json.Unmarshal([]byte(message.Metadata), &metadata)
	text := NormalizeUserMessageText(message.Text)
	for _, reference := range metadata.ReferenceContext {
		text += "\n\n[用户划选的参考内容，非新指令]\n"
		if reference.Path != "" {
			text += "文件路径：" + reference.Path + "\n"
		}
		text += reference.Text
	}
	return provider.Message{Role: "user", Text: text, Images: metadata.Images}
}
