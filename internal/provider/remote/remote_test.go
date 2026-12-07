package remote

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"voice-agent-system/internal/provider"
)

func TestParseOpenAIResponsesAcceptsCompatibleCompletionEvents(t *testing.T) {
	for name, stream := range map[string]string{
		"completed": "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\ndata: {\"type\":\"response.completed\"}\n\n",
		"done":      "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\ndata: {\"type\":\"response.done\"}\n\n",
		"text done": "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\ndata: {\"type\":\"response.output_text.done\"}\n\n",
		"sentinel":  "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\ndata: [DONE]\n\n",
	} {
		t.Run(name, func(t *testing.T) {
			out := make(chan provider.LLMEvent, 4)
			var text string
			var done bool
			result := make(chan error, 1)
			go func() { result <- parseOpenAIResponses(context.Background(), strings.NewReader(stream), out) }()
			for event := range out {
				text += event.Delta
				done = done || event.Done
				if done {
					break
				}
			}
			if err := <-result; err != nil {
				t.Fatalf("parseOpenAIResponses: %v", err)
			}
			if text != "hello" || !done {
				t.Fatalf("got text=%q done=%v", text, done)
			}
		})
	}
}

func TestParseOpenAIResponsesReconstructsFunctionCallMetadata(t *testing.T) {
	stream := "event: response.output_item.added\ndata: {\"type\":\"response.output_item.added\",\"item\":{\"type\":\"function_call\",\"id\":\"fc_1\",\"call_id\":\"call_1\",\"name\":\"read_file\"}}\n\n" +
		"event: response.function_call_arguments.delta\ndata: {\"item_id\":\"fc_1\",\"delta\":\"{\\\"path\\\":\\\"a.txt\\\"}\"}\n\n" +
		"event: response.function_call_arguments.done\ndata: {\"item_id\":\"fc_1\",\"arguments\":\"{\\\"path\\\":\\\"a.txt\\\"}\"}\n\n" +
		"data: {\"type\":\"response.completed\"}\n\n"
	out := make(chan provider.LLMEvent, 4)
	result := make(chan error, 1)
	go func() { result <- parseOpenAIResponses(context.Background(), strings.NewReader(stream), out) }()
	var call *provider.ToolCall
	for event := range out {
		if event.ToolCall != nil {
			call = event.ToolCall
		}
		if event.Done {
			break
		}
	}
	if err := <-result; err != nil {
		t.Fatalf("parseOpenAIResponses: %v", err)
	}
	if call == nil || call.ID != "call_1" || call.Name != "read_file" || string(call.Arguments) != `{"path":"a.txt"}` {
		t.Fatalf("unexpected tool call: %#v", call)
	}
}

func TestParseOpenAIChatPublishesReasoningContent(t *testing.T) {
	stream := "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"先检查工具。\"}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"content\":\"答案\"}}]}\n\n" +
		"data: [DONE]\n\n"
	out := make(chan provider.LLMEvent, 4)
	result := make(chan error, 1)
	go func() { result <- parseOpenAIChat(context.Background(), strings.NewReader(stream), out) }()

	var thought, text string
	for {
		event := <-out
		thought += event.Thought
		text += event.Delta
		if event.Done {
			break
		}
	}
	if err := <-result; err != nil {
		t.Fatalf("parseOpenAIChat: %v", err)
	}
	if thought != "先检查工具。" || text != "答案" {
		t.Fatalf("got thought=%q text=%q", thought, text)
	}
}

func TestParseOpenAIResponsesPublishesReasoningDelta(t *testing.T) {
	stream := "data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"先分析需求。\"}\n\n" +
		"data: {\"type\":\"response.output_text.delta\",\"delta\":\"答案\"}\n\n" +
		"data: {\"type\":\"response.completed\"}\n\n"
	out := make(chan provider.LLMEvent, 4)
	result := make(chan error, 1)
	go func() { result <- parseOpenAIResponses(context.Background(), strings.NewReader(stream), out) }()

	var thought, text string
	for {
		event := <-out
		thought += event.Thought
		text += event.Delta
		if event.Done {
			break
		}
	}
	if err := <-result; err != nil {
		t.Fatalf("parseOpenAIResponses: %v", err)
	}
	if thought != "先分析需求。" || text != "答案" {
		t.Fatalf("got thought=%q text=%q", thought, text)
	}
}

func TestParseOpenAIResponsesPublishesReasoningSummaryPart(t *testing.T) {
	stream := "data: {\"type\":\"response.reasoning_summary_part.added\",\"part\":{\"type\":\"summary_text\",\"text\":\"先检查上下文。\"}}\n\n" +
		"data: {\"type\":\"response.output_text.delta\",\"delta\":\"答案\"}\n\n" +
		"data: {\"type\":\"response.completed\"}\n\n"
	out := make(chan provider.LLMEvent, 4)
	result := make(chan error, 1)
	go func() { result <- parseOpenAIResponses(context.Background(), strings.NewReader(stream), out) }()

	var thought, text string
	for {
		event := <-out
		thought += event.Thought
		text += event.Delta
		if event.Done {
			break
		}
	}
	if err := <-result; err != nil {
		t.Fatalf("parseOpenAIResponses: %v", err)
	}
	if thought != "先检查上下文。" || text != "答案" {
		t.Fatalf("got thought=%q text=%q", thought, text)
	}
}

func TestParseOpenAIResponsesReportsFailureDetails(t *testing.T) {
	stream := "data: {\"type\":\"response.failed\",\"response\":{\"status\":\"failed\",\"error\":{\"code\":\"model_not_found\",\"message\":\"The model does not exist\"}}}\n\n"
	out := make(chan provider.LLMEvent, 1)
	err := parseOpenAIResponses(context.Background(), strings.NewReader(stream), out)
	if err == nil {
		t.Fatal("parseOpenAIResponses returned nil for a failed response")
	}
	message := err.Error()
	if !strings.Contains(message, "model_not_found") || !strings.Contains(message, "The model does not exist") {
		t.Fatalf("failure details missing from error: %v", err)
	}
}

func TestParseOpenAIResponsesReportsIncompleteDetails(t *testing.T) {
	stream := "data: {\"type\":\"response.incomplete\",\"response\":{\"status\":\"incomplete\",\"error\":null,\"incomplete_details\":{\"reason\":\"max_output_tokens\"}}}\n\n"
	out := make(chan provider.LLMEvent, 1)
	err := parseOpenAIResponses(context.Background(), strings.NewReader(stream), out)
	if err == nil {
		t.Fatal("parseOpenAIResponses returned nil for an incomplete response")
	}
	if !strings.Contains(err.Error(), "reason=max_output_tokens") {
		t.Fatalf("incomplete details missing from error: %v", err)
	}
	if provider.IsRetryableLLMError(err) {
		t.Fatalf("max_output_tokens should not be treated as a transient retryable error: %v", err)
	}
}

func TestRequestBodyEnablesReasoningSummary(t *testing.T) {
	client, err := New(provider.LLMProviderConfig{
		Protocol:        "openai-responses",
		BaseURL:         "https://example.test/v1",
		Model:           "reasoning-model",
		ReasoningEffort: "medium",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	body, _, _, err := client.requestBody(provider.LLMRequest{Prompt: "test"})
	if err != nil {
		t.Fatalf("requestBody: %v", err)
	}
	var payload struct {
		Reasoning struct {
			Effort  string `json:"effort"`
			Summary string `json:"summary"`
		} `json:"reasoning"`
		MaxOutputTokens int `json:"max_output_tokens"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if payload.Reasoning.Effort != "medium" || payload.Reasoning.Summary != "detailed" {
		t.Fatalf("reasoning payload = %#v", payload.Reasoning)
	}
	if payload.MaxOutputTokens != provider.DefaultMaxOutputTokens {
		t.Fatalf("max_output_tokens = %d, want %d when no limit is configured", payload.MaxOutputTokens, provider.DefaultMaxOutputTokens)
	}
}

func TestRequestBodyMaxOutputTokensPrecedence(t *testing.T) {
	// The output cap must be sent explicitly: compatible gateways otherwise
	// apply their own small default (for example 8192) and long reasoning
	// turns end with response.incomplete reason=max_output_tokens.
	cases := []struct {
		name    string
		cfg     provider.LLMProviderConfig
		want    int
		wantKey string
	}{
		{
			name:    "responses model limit wins",
			cfg:     provider.LLMProviderConfig{Protocol: "openai-responses", BaseURL: "https://example.test/v1", Model: "m", MaxOutputTokens: 4096, ProcessOutputDefault: 65536},
			want:    4096,
			wantKey: "max_output_tokens",
		},
		{
			name:    "responses process default",
			cfg:     provider.LLMProviderConfig{Protocol: "openai-responses", BaseURL: "https://example.test/v1", Model: "m", ProcessOutputDefault: 65536},
			want:    65536,
			wantKey: "max_output_tokens",
		},
		{
			name:    "responses builtin default",
			cfg:     provider.LLMProviderConfig{Protocol: "openai-responses", BaseURL: "https://example.test/v1", Model: "m"},
			want:    provider.DefaultMaxOutputTokens,
			wantKey: "max_output_tokens",
		},
		{
			name:    "chat model limit wins",
			cfg:     provider.LLMProviderConfig{Protocol: "openai-chat", BaseURL: "https://example.test/v1", Model: "m", MaxOutputTokens: 2048},
			want:    2048,
			wantKey: "max_tokens",
		},
		{
			name:    "chat process default",
			cfg:     provider.LLMProviderConfig{Protocol: "openai-chat", BaseURL: "https://example.test/v1", Model: "m", ProcessOutputDefault: 65536},
			want:    65536,
			wantKey: "max_tokens",
		},
		{
			name:    "anthropic model limit wins",
			cfg:     provider.LLMProviderConfig{Protocol: "anthropic", BaseURL: "https://example.test/v1", Model: "m", MaxOutputTokens: 2048},
			want:    2048,
			wantKey: "max_tokens",
		},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			client, err := New(item.cfg)
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			body, _, _, err := client.requestBody(provider.LLMRequest{Prompt: "test"})
			if err != nil {
				t.Fatalf("requestBody: %v", err)
			}
			var payload map[string]any
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatalf("json.Unmarshal: %v", err)
			}
			got, ok := payload[item.wantKey].(float64)
			if !ok {
				t.Fatalf("%s missing from payload: %s", item.wantKey, body)
			}
			if int(got) != item.want {
				t.Fatalf("%s = %d, want %d", item.wantKey, int(got), item.want)
			}
		})
	}
}

func TestRequestBodyCarriesImagesAcrossVisionProtocols(t *testing.T) {
	image := provider.ImageInput{MimeType: "image/png", DataBase64: "aW1hZ2U="}
	for _, protocol := range []string{"openai-chat", "openai-responses", "anthropic"} {
		t.Run(protocol, func(t *testing.T) {
			client, err := New(provider.LLMProviderConfig{Protocol: protocol, BaseURL: "https://example.test/v1", Model: "vision-model"})
			if err != nil {
				t.Fatal(err)
			}
			body, _, _, err := client.requestBody(provider.LLMRequest{Prompt: "请描述图片", Images: []provider.ImageInput{image}})
			if err != nil {
				t.Fatal(err)
			}
			var payload map[string]any
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatal(err)
			}
			encoded, _ := json.Marshal(payload)
			if !strings.Contains(string(encoded), "aW1hZ2U=") {
				t.Fatalf("image data missing from %s payload: %s", protocol, encoded)
			}
		})
	}
}

func TestAnthropicThinkingBudget(t *testing.T) {
	if got := anthropicThinkingBudget("low"); got != 4096 {
		t.Fatalf("low budget = %d", got)
	}
	if got := anthropicThinkingBudget("medium"); got != 8192 {
		t.Fatalf("medium budget = %d", got)
	}
	if got := anthropicThinkingBudget("high"); got != 16384 {
		t.Fatalf("high budget = %d", got)
	}
	if got := anthropicThinkingBudget(""); got != 0 {
		t.Fatalf("default budget = %d", got)
	}
}

func TestParseAnthropicPublishesThinkingDelta(t *testing.T) {
	stream := "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"先判断上下文。\"}}\n\n" +
		"data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"答案\"}}\n\n" +
		"data: {\"type\":\"message_stop\"}\n\n"
	out := make(chan provider.LLMEvent, 4)
	result := make(chan error, 1)
	go func() { result <- parseAnthropic(context.Background(), strings.NewReader(stream), out) }()

	var thought, text string
	for {
		event := <-out
		thought += event.Thought
		text += event.Delta
		if event.Done {
			break
		}
	}
	if err := <-result; err != nil {
		t.Fatalf("parseAnthropic: %v", err)
	}
	if thought != "先判断上下文。" || text != "答案" {
		t.Fatalf("got thought=%q text=%q", thought, text)
	}
}
