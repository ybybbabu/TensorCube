package provider

import (
	"encoding/json"
	"fmt"
	"strings"
)

const StoredMessageSchemaVersion = 2

// StoredMessageEnvelope 是持久化层使用的协议无关消息结构。
// Message 保留可转换到 Chat Completions、Responses、Anthropic Messages
// 的规范字段；Kind/StepID/TokenUsage 描述产品运行过程，不依赖具体供应商。
type StoredMessageEnvelope struct {
	Version    int              `json:"version"`
	Kind       string           `json:"kind"`
	StepID     string           `json:"step_id,omitempty"`
	StepIndex  int              `json:"step_index,omitempty"`
	Message    Message          `json:"message,omitempty"`
	ToolCall   *ToolCall        `json:"tool_call,omitempty"`
	ToolResult *ToolResult      `json:"tool_result,omitempty"`
	TokenUsage *ContextUsage    `json:"token_usage,omitempty"`
	Terminal   bool             `json:"terminal,omitempty"`
	Blocks     []map[string]any `json:"blocks,omitempty"`
}

// Message 是内部消息结构，不使用文本前缀表达工具调用。
type Message struct {
	Role           string            `json:"role"`
	Text           string            `json:"text,omitempty"`
	Refusal        string            `json:"refusal,omitempty"`
	Images         []ImageInput      `json:"images,omitempty"`
	ToolCalls      []ToolCall        `json:"tool_calls,omitempty"`
	ToolCallID     string            `json:"tool_call_id,omitempty"`
	Name           string            `json:"name,omitempty"`
	IsError        bool              `json:"is_error,omitempty"`
	ResponseItems  []json.RawMessage `json:"response_items,omitempty"`
	ResponseSource string            `json:"response_source,omitempty"`
	// 以下字段用于保存中断状态和展示摘要，不冒充原生 reasoning。
	Status           string `json:"status,omitempty"`
	ReasoningSummary string `json:"reasoning_summary,omitempty"`
}

// 工具参数以字符串落库，保留模型返回的 JSON 原文及数值精度。
func (call ToolCall) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}{call.ID, call.Name, string(call.Arguments)})
}

func (call *ToolCall) UnmarshalJSON(data []byte) error {
	var stored struct {
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(data, &stored); err != nil {
		return err
	}
	arguments := stored.Arguments
	if len(arguments) > 0 && arguments[0] == '"' {
		var text string
		if err := json.Unmarshal(arguments, &text); err != nil {
			return err
		}
		arguments = json.RawMessage(text)
	}
	call.ID, call.Name, call.Arguments = stored.ID, stored.Name, arguments
	return nil
}

func ToolParameters(schema json.RawMessage) json.RawMessage {
	if len(schema) == 0 || string(schema) == "null" {
		return json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return schema
}

func LegacyMessages(history []string) []Message {
	result := make([]Message, 0, len(history))
	for _, text := range history {
		role := "user"
		for _, candidate := range []string{"user", "assistant", "system", "developer"} {
			if strings.HasPrefix(text, candidate+": ") {
				role, text = candidate, strings.TrimPrefix(text, candidate+": ")
				break
			}
		}
		// 旧数据缺少调用 ID 时只保留为说明文本，不能伪造工具结果。
		if strings.HasPrefix(text, "tool: ") || strings.HasPrefix(text, "conversation summary: ") {
			role = "assistant"
		}
		result = append(result, Message{Role: role, Text: text})
	}
	return result
}

func (r LLMRequest) InputMessages() []Message {
	messages := append([]Message{}, r.Messages...)
	if r.Messages == nil {
		messages = LegacyMessages(r.History)
	}
	if r.Prompt != "" || len(r.Images) > 0 {
		messages = append(messages, Message{Role: "user", Text: r.Prompt, Images: r.Images})
	}
	return messages
}

// ValidateMessages 防止孤立结果、缺失结果或错误角色进入模型协议。
func ValidateMessages(messages []Message) error {
	pending := map[string]bool{}
	for _, message := range messages {
		if message.Role == "tool" {
			if !pending[message.ToolCallID] {
				return fmt.Errorf("tool result has no matching call: %q", message.ToolCallID)
			}
			delete(pending, message.ToolCallID)
			continue
		}
		if len(pending) > 0 {
			return fmt.Errorf("assistant tool calls are missing results")
		}
		switch message.Role {
		case "user", "assistant", "system", "developer":
		default:
			return fmt.Errorf("invalid message role %q", message.Role)
		}
		for _, call := range message.ToolCalls {
			if message.Role != "assistant" || call.ID == "" || call.Name == "" || pending[call.ID] || !json.Valid(call.Arguments) {
				return fmt.Errorf("invalid assistant tool call %q", call.ID)
			}
			pending[call.ID] = true
		}
	}
	if len(pending) > 0 {
		return fmt.Errorf("assistant tool calls are missing results")
	}
	return nil
}

// CloseInterruptedToolCalls 只对历史请求补充明确的中断诊断，不改写持久化原文，
// 不把没有回执的操作说成成功，也不重放执行工具。
func CloseInterruptedToolCalls(messages []Message) []Message {
	result := make([]Message, 0, len(messages))
	pending := []ToolCall{}
	finish := func() {
		for _, call := range pending {
			result = append(result, Message{Role: "tool", ToolCallID: call.ID, Name: call.Name, IsError: true, Status: "interrupted",
				Text: `{"status":"interrupted","source":"runtime","message":"No tool result was recorded before interruption. Execution outcome is unknown; verify the actual state before retrying."}`})
		}
		pending = nil
	}
	for _, message := range messages {
		if message.Role != "tool" {
			finish()
		}
		result = append(result, message)
		if message.Role == "assistant" {
			pending = append(pending, message.ToolCalls...)
		}
		if message.Role == "tool" {
			remaining := pending[:0]
			for _, call := range pending {
				if call.ID != message.ToolCallID {
					remaining = append(remaining, call)
				}
			}
			pending = remaining
		}
	}
	finish()
	return result
}

// ChatMessages 同时供远程 OpenAI 和兼容 Chat Completions 的适配器使用。
func ChatMessages(req LLMRequest) []map[string]any {
	messages := make([]map[string]any, 0)
	if req.SystemPrompt != "" {
		messages = append(messages, map[string]any{"role": "system", "content": req.SystemPrompt})
	}
	for _, item := range req.InputMessages() {
		m := map[string]any{"role": item.Role, "content": item.Text}
		if item.Refusal != "" {
			m["refusal"] = item.Refusal
			if item.Text == "" {
				m["content"] = nil
			}
		}
		if len(item.Images) > 0 {
			parts := []map[string]any{{"type": "text", "text": item.Text}}
			for _, image := range item.Images {
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + image.MimeType + ";base64," + image.DataBase64}})
			}
			m["content"] = parts
		}
		if item.Role == "tool" {
			m["tool_call_id"] = item.ToolCallID
		}
		if len(item.ToolCalls) > 0 {
			calls := make([]map[string]any, 0, len(item.ToolCalls))
			for _, call := range item.ToolCalls {
				calls = append(calls, map[string]any{"id": call.ID, "type": "function", "function": map[string]any{"name": call.Name, "arguments": string(call.Arguments)}})
			}
			m["tool_calls"] = calls
			if item.Text == "" {
				m["content"] = nil
			}
		}
		messages = append(messages, m)
	}
	return messages
}
