package remote

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"voice-agent-system/internal/provider"
)

func protocolFixture() provider.LLMRequest {
	return provider.LLMRequest{SystemPrompt: "System rules", Messages: []provider.Message{
		{Role: "user", Text: "检查这张图片", Images: []provider.ImageInput{{MimeType: "image/png", DataBase64: "AAAA"}}},
		{Role: "assistant", Text: "检查文件", ToolCalls: []provider.ToolCall{
			{ID: "call_one", Name: "read_file", Arguments: json.RawMessage(`{"path":"a.txt"}`)},
			{ID: "call_two", Name: "read_file", Arguments: json.RawMessage(`{"path":"b.txt"}`)},
		}},
		{Role: "tool", ToolCallID: "call_one", Text: "first result"},
		{Role: "tool", ToolCallID: "call_two", Text: "permission denied", IsError: true},
	}}
}

func TestStructuredOpenAIWireMessages(t *testing.T) {
	for _, protocol := range []string{"openai-chat", "openai-responses"} {
		t.Run(protocol, func(t *testing.T) {
			client, _ := New(provider.LLMProviderConfig{Protocol: protocol, BaseURL: "http://example.invalid", Model: "test"})
			raw, _, _, err := client.requestBody(protocolFixture())
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]any
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Fatal(err)
			}
			if protocol == "openai-chat" {
				items := body["messages"].([]any)
				if len(items) != 5 {
					t.Fatalf("messages = %s", raw)
				}
				calls := items[2].(map[string]any)["tool_calls"].([]any)
				if len(calls) != 2 || calls[0].(map[string]any)["id"] != "call_one" {
					t.Fatalf("calls = %#v", calls)
				}
				function := calls[0].(map[string]any)["function"].(map[string]any)
				if function["arguments"] != `{"path":"a.txt"}` {
					t.Fatal(function)
				}
				for i, id := range []string{"call_one", "call_two"} {
					result := items[i+3].(map[string]any)
					if result["role"] != "tool" || result["tool_call_id"] != id {
						t.Fatal(result)
					}
				}
				parts := items[1].(map[string]any)["content"].([]any)
				if parts[1].(map[string]any)["type"] != "image_url" {
					t.Fatal(parts)
				}
			} else {
				if body["instructions"] != "System rules" {
					t.Fatal("system prompt missing from instructions")
				}
				items := body["input"].([]any)
				if len(items) != 6 {
					t.Fatalf("input = %s", raw)
				}
				if items[0].(map[string]any)["role"] != "user" {
					t.Fatal(items[0])
				}
				for i, id := range []string{"call_one", "call_two"} {
					call := items[i+2].(map[string]any)
					result := items[i+4].(map[string]any)
					if call["type"] != "function_call" || call["call_id"] != id || result["type"] != "function_call_output" || result["call_id"] != id {
						t.Fatalf("input = %s", raw)
					}
				}
				parts := items[0].(map[string]any)["content"].([]any)
				if parts[1].(map[string]any)["type"] != "input_image" {
					t.Fatal(parts)
				}
				if body["store"] != false {
					t.Fatal("expected stateless request")
				}
			}
		})
	}
}

func TestResponsesPreservesReasoningAndDoesNotDuplicateCalls(t *testing.T) {
	reasoning := `{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"检查文件"}],"encrypted_content":"opaque"}`
	call := `{"type":"function_call","id":"fc_1","call_id":"call_1","name":"read_file","arguments":"{\"path\":\"a.txt\"}","status":"completed"}`
	stream := "data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"检查文件\"}\n\n" +
		"data: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":" + reasoning + "}\n\n" +
		"data: {\"type\":\"response.function_call_arguments.done\",\"item_id\":\"fc_1\",\"call_id\":\"call_1\",\"name\":\"read_file\",\"arguments\":\"{\\\"path\\\":\\\"a.txt\\\"}\"}\n\n" +
		"data: {\"type\":\"response.output_item.done\",\"output_index\":1,\"item\":" + call + "}\n\n" +
		"data: {\"type\":\"response.completed\",\"response\":{\"output\":[" + reasoning + "," + call + "]}}\n\n"
	out := make(chan provider.LLMEvent, 16)
	if err := parseOpenAIResponses(context.Background(), strings.NewReader(stream), out); err != nil {
		t.Fatal(err)
	}
	close(out)
	message := provider.Message{Role: "assistant"}
	thought := ""
	for event := range out {
		thought += event.Thought
		if event.ToolCall != nil {
			message.ToolCalls = append(message.ToolCalls, *event.ToolCall)
		}
		if event.ResponseItem != nil {
			message.ResponseItems = append(message.ResponseItems, event.ResponseItem)
		}
	}
	if thought != "检查文件" || len(message.ToolCalls) != 1 || len(message.ResponseItems) != 2 {
		t.Fatalf("%s %#v", thought, message)
	}
	client, _ := New(provider.LLMProviderConfig{Protocol: "openai-responses", BaseURL: "http://example.invalid", Model: "test"})
	request := provider.LLMRequest{Messages: []provider.Message{{Role: "user", Text: "任务"}, message, {Role: "tool", ToolCallID: "call_1", Text: "result"}}}
	raw, _, _, err := client.requestBody(request)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Input []json.RawMessage `json:"input"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Input) != 4 || !strings.Contains(string(body.Input[1]), `"encrypted_content":"opaque"`) || !strings.Contains(string(body.Input[3]), `"call_id":"call_1"`) {
		t.Fatalf("%s", raw)
	}
	request.Messages[1].ResponseSource = "another-provider"
	raw, _, _, err = client.requestBody(request)
	if err != nil || strings.Contains(string(raw), `"encrypted_content":"opaque"`) {
		t.Fatalf("cross-provider reasoning replay: %s %v", raw, err)
	}
}

func TestOpenAIRejectsOrphanedToolResults(t *testing.T) {
	for _, protocol := range []string{"openai-chat", "openai-responses"} {
		client, _ := New(provider.LLMProviderConfig{Protocol: protocol, BaseURL: "http://example.invalid", Model: "test"})
		_, _, _, err := client.requestBody(provider.LLMRequest{Messages: []provider.Message{{Role: "tool", ToolCallID: "missing", Text: "orphan"}}})
		if err == nil {
			t.Fatal("orphan tool result accepted")
		}
	}
}

func TestChatRefusalAndTruncatedToolCall(t *testing.T) {
	out := make(chan provider.LLMEvent, 8)
	stream := "data: {\"choices\":[{\"delta\":{\"refusal\":\"Cannot help\"}}]}\n\ndata: [DONE]\n\n"
	if err := parseOpenAIChat(context.Background(), strings.NewReader(stream), out); err != nil {
		t.Fatal(err)
	}
	close(out)
	refusal := ""
	for event := range out {
		refusal += event.Refusal
	}
	if refusal != "Cannot help" {
		t.Fatal(refusal)
	}
	messages := provider.ChatMessages(provider.LLMRequest{Messages: []provider.Message{{Role: "assistant", Refusal: refusal}}})
	if messages[0]["refusal"] != refusal || messages[0]["content"] != nil {
		t.Fatal(messages)
	}

	out = make(chan provider.LLMEvent, 8)
	stream = "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c1\",\"function\":{\"name\":\"run_shell\",\"arguments\":\"{\\\"command\\\":\"}}]}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}]}\n\ndata: [DONE]\n\n"
	if err := parseOpenAIChat(context.Background(), strings.NewReader(stream), out); err == nil {
		t.Fatal("truncated call accepted")
	}
	close(out)
	for event := range out {
		if event.ToolCall != nil {
			t.Fatal("truncated call emitted")
		}
	}
}

func TestResponsesCompletedMessageWithoutDeltas(t *testing.T) {
	out := make(chan provider.LLMEvent, 8)
	stream := `data: {"type":"response.completed","response":{"output":[{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"done","annotations":[]}]}]}}` + "\n\n"
	if err := parseOpenAIResponses(context.Background(), strings.NewReader(stream), out); err != nil {
		t.Fatal(err)
	}
	close(out)
	text, items := "", 0
	for event := range out {
		text += event.Delta
		if len(event.ResponseItem) > 0 {
			items++
		}
	}
	if text != "done" || items != 1 {
		t.Fatalf("text=%q items=%d", text, items)
	}
}

func TestResponsesAssistantHistoryUsesOutputContent(t *testing.T) {
	client, _ := New(provider.LLMProviderConfig{Protocol: "openai-responses", BaseURL: "http://example.invalid", Model: "test"})
	legacyRaw := json.RawMessage(`{"type":"message","role":"assistant","content":[{"type":"input_text","text":"已收到部分回复"}]}`)
	req := provider.LLMRequest{SystemPrompt: "rules", Messages: []provider.Message{
		{Role: "user", Text: "你好"},
		{Role: "user", Text: "你好"},
		{Role: "assistant", Text: "你好！有什么软件开发任务需要我帮你完成？"},
		{Role: "assistant", Refusal: "无法处理此请求"},
		{Role: "assistant", Text: "已收到部分回复", ResponseItems: []json.RawMessage{legacyRaw}},
		{Role: "assistant", Text: "未结束", Status: "in_progress"},
		{Role: "assistant", Text: "你好！有什么软件开发任务需要我帮你完成？"},
		{Role: "user", Text: "继续"},
	}}
	raw, _, _, err := client.requestBody(req)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Instructions string `json:"instructions"`
		Input        []struct {
			Role    string `json:"role"`
			ID      string `json:"id"`
			Status  string `json:"status"`
			Content []struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Refusal     string `json:"refusal"`
				Annotations []any  `json:"annotations"`
			} `json:"content"`
		} `json:"input"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body.Instructions != "rules" || len(body.Input) != 8 {
		t.Fatalf("%s", raw)
	}
	ids := map[string]bool{}
	for i, item := range body.Input {
		if item.Role == "assistant" {
			if item.ID == "" || ids[item.ID] || item.Status == "" {
				t.Fatalf("invalid assistant identity at %d: %+v", i, item)
			}
			ids[item.ID] = true
			for _, part := range item.Content {
				if part.Type != "output_text" && part.Type != "refusal" {
					t.Fatalf("input[%d] invalid assistant content: %s", i, raw)
				}
				if part.Type == "output_text" && part.Annotations == nil {
					t.Fatalf("annotations missing at %d", i)
				}
			}
		} else if item.Content[0].Type != "input_text" {
			t.Fatalf("user content changed at %d", i)
		}
	}
	if body.Input[3].Content[0].Type != "refusal" || body.Input[3].Content[0].Refusal != "无法处理此请求" {
		t.Fatal("refusal flattened")
	}
	if body.Input[4].Content[0].Text != "已收到部分回复" || body.Input[5].Status != "incomplete" {
		t.Fatal("retry/partial message lost")
	}
	if string(req.Messages[4].ResponseItems[0]) != string(legacyRaw) {
		t.Fatal("stored legacy item mutated")
	}
}
