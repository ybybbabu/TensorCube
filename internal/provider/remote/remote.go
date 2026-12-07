// Package remote provides streaming clients for the provider protocols exposed
// by the Web/Desktop model settings.
package remote

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"

	"voice-agent-system/internal/provider"
)

type Client struct {
	cfg  provider.LLMProviderConfig
	http *http.Client
}

func New(cfg provider.LLMProviderConfig) (*Client, error) {
	cfg.Protocol = strings.TrimSpace(strings.ToLower(cfg.Protocol))
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	cfg.Model = strings.TrimSpace(cfg.Model)
	if cfg.BaseURL == "" || cfg.Model == "" {
		return nil, errors.New("provider base URL and model are required")
	}
	switch cfg.Protocol {
	case "openai-chat", "openai-responses", "anthropic":
	default:
		return nil, fmt.Errorf("unsupported provider protocol %q", cfg.Protocol)
	}
	return &Client{cfg: cfg, http: http.DefaultClient}, nil
}

func (c *Client) Generate(ctx context.Context, req provider.LLMRequest) ([]provider.LLMEvent, error) {
	stream, err := c.GenerateStream(ctx, req)
	if err != nil {
		return nil, err
	}
	var events []provider.LLMEvent
	for event := range stream {
		if event.Err != nil {
			return nil, event.Err
		}
		events = append(events, event)
	}
	return events, nil
}

func (c *Client) GenerateStream(ctx context.Context, req provider.LLMRequest) (<-chan provider.LLMEvent, error) {
	body, path, headers, err := c.requestBody(req)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create provider request: %w", err)
	}
	log.Printf("llm remote request start protocol=%s model=%s path=%s", c.cfg.Protocol, c.cfg.Model, path)
	httpReq.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		httpReq.Header.Set(key, value)
	}
	resp, err := c.http.Do(httpReq)
	if err != nil {
		log.Printf("llm remote request failed protocol=%s model=%s err=%v", c.cfg.Protocol, c.cfg.Model, err)
		return nil, provider.WrapLLMError(fmt.Errorf("post provider request: %w", err), !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
		trimmed := truncateLog(strings.TrimSpace(string(message)), 8192)
		log.Printf("llm remote response failed protocol=%s model=%s status=%s body=%s", c.cfg.Protocol, c.cfg.Model, resp.Status, trimmed)
		return nil, provider.WrapLLMError(fmt.Errorf("provider request failed with status %s: %s", resp.Status, trimmed), resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500)
	}
	out := make(chan provider.LLMEvent, 16)
	go func() {
		defer close(out)
		defer resp.Body.Close()
		var parseErr error
		switch c.cfg.Protocol {
		case "openai-chat":
			parseErr = parseOpenAIChat(ctx, resp.Body, out)
		case "openai-responses":
			parseErr = parseOpenAIResponses(ctx, resp.Body, out)
		case "anthropic":
			parseErr = parseAnthropic(ctx, resp.Body, out)
		}
		if parseErr != nil {
			log.Printf("llm remote stream failed protocol=%s model=%s err=%v", c.cfg.Protocol, c.cfg.Model, parseErr)
			send(ctx, out, provider.LLMEvent{Err: provider.WrapLLMError(parseErr, provider.IsRetryableLLMError(parseErr))})
		}
	}()
	return out, nil
}

func (c *Client) ResponseSource() string {
	return c.cfg.Protocol + ":" + c.cfg.BaseURL + ":" + c.cfg.Model
}

func (c *Client) requestBody(req provider.LLMRequest) ([]byte, string, map[string]string, error) {
	req.Messages = req.InputMessages()
	req.History, req.Images, req.Prompt = nil, nil, ""
	for index := range req.Messages {
		item := &req.Messages[index]
		if item.ResponseSource != "" && item.ResponseSource != c.ResponseSource() {
			item.ResponseItems = nil
		}
	}
	if err := provider.ValidateMessages(req.InputMessages()); err != nil {
		return nil, "", nil, err
	}
	switch c.cfg.Protocol {
	case "openai-chat":
		body := map[string]any{"model": c.cfg.Model, "stream": true, "messages": openAIMessages(req), "tools": openAITools(req.Tools)}
		// Some gateways apply a small default output cap (8192); long reasoning
		// turns then end incomplete with reason=max_output_tokens. Send an
		// explicit limit so the cap comes from our config instead.
		body["max_tokens"] = c.cfg.EffectiveMaxOutputTokens()
		if len(req.Tools) == 0 {
			delete(body, "tools")
		}
		if c.cfg.ReasoningEffort != "" {
			body["reasoning_effort"] = c.cfg.ReasoningEffort
		}
		encoded, err := json.Marshal(body)
		return encoded, "/chat/completions", bearer(c.cfg.APIKey), err
	case "openai-responses":
		body := map[string]any{"model": c.cfg.Model, "stream": true, "input": openAIResponsesInput(req), "tools": responsesTools(req.Tools)}
		if req.SystemPrompt != "" {
			body["instructions"] = req.SystemPrompt
		}
		body["store"] = false
		body["include"] = []string{"reasoning.encrypted_content"}
		// Same reasoning as openai-chat: the Responses API reports the cap as
		// max_output_tokens, and without it a gateway default can truncate the
		// reasoning summary before any visible text is produced.
		body["max_output_tokens"] = c.cfg.EffectiveMaxOutputTokens()
		// Responses only emits readable reasoning deltas when a summary is
		// requested. Keep summary enabled even when the model catalog does not
		// specify an effort, since compatible gateways commonly expose the
		// model's default reasoning level in that case.
		// Ask compatible Responses providers for the detailed user-visible
		// reasoning summary. This is a progress summary, not raw private
		// chain-of-thought, and it preserves useful steps between tool calls.
		reasoning := map[string]string{"summary": "detailed"}
		if c.cfg.ReasoningEffort != "" {
			reasoning["effort"] = c.cfg.ReasoningEffort
		}
		body["reasoning"] = reasoning
		encoded, err := json.Marshal(body)
		return encoded, "/responses", bearer(c.cfg.APIKey), err
	case "anthropic":
		messages := anthropicMessages(req)
		body := map[string]any{"model": c.cfg.Model, "max_tokens": c.cfg.EffectiveMaxOutputTokens(), "stream": true, "messages": messages, "tools": anthropicTools(req.Tools)}
		if req.SystemPrompt != "" {
			body["system"] = req.SystemPrompt
		}
		if budget := anthropicThinkingBudget(c.cfg.ReasoningEffort); budget > 0 {
			body["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
		}
		encoded, err := json.Marshal(body)
		headers := map[string]string{"x-api-key": c.cfg.APIKey, "anthropic-version": "2023-06-01"}
		return encoded, "/messages", headers, err
	default:
		return nil, "", nil, fmt.Errorf("unsupported provider protocol %q", c.cfg.Protocol)
	}
}

func bearer(key string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + key}
}

func openAIMessages(req provider.LLMRequest) []map[string]any {
	return provider.ChatMessages(req)
}

func openAIResponsesInput(req provider.LLMRequest) []map[string]any {
	input := make([]map[string]any, 0)
	for _, item := range req.InputMessages() {
		if item.Role == "assistant" && len(item.ResponseItems) > 0 {
			seenCalls := map[string]bool{}
			for _, raw := range item.ResponseItems {
				var output map[string]any
				decoder := json.NewDecoder(bytes.NewReader(raw))
				decoder.UseNumber()
				if decoder.Decode(&output) == nil {
					normalizeResponsesAssistantMessage(output, len(input))
					input = append(input, output)
					if output["type"] == "message" {
						item.Text = ""
						item.Refusal = ""
					}
					if output["type"] == "function_call" {
						id, _ := output["call_id"].(string)
						seenCalls[id] = true
					}
				}
			}
			calls := []provider.ToolCall{}
			for _, call := range item.ToolCalls {
				if !seenCalls[call.ID] {
					calls = append(calls, call)
				}
			}
			item.ToolCalls = calls
		}
		if item.Role == "tool" {
			input = append(input, map[string]any{"type": "function_call_output", "call_id": item.ToolCallID, "output": item.Text})
			continue
		}
		if item.Text != "" || item.Refusal != "" || len(item.Images) > 0 {
			kind := "input_text"
			if item.Role == "assistant" {
				kind = "output_text"
			}
			content := []map[string]any{}
			if item.Text != "" {
				part := map[string]any{"type": kind, "text": item.Text}
				content = append(content, part)
			}
			for _, image := range item.Images {
				content = append(content, map[string]any{"type": "input_image", "image_url": imageDataURI(image), "detail": "auto"})
			}
			if item.Refusal != "" {
				content = append(content, map[string]any{"type": "refusal", "refusal": item.Refusal})
			}
			message := map[string]any{"type": "message", "role": item.Role, "content": content}
			if item.Status == "in_progress" {
				message["status"] = "incomplete"
			}
			normalizeResponsesAssistantMessage(message, len(input))
			input = append(input, message)
		}
		for _, call := range item.ToolCalls {
			input = append(input, map[string]any{"type": "function_call", "call_id": call.ID, "name": call.Name, "arguments": string(call.Arguments)})
		}
	}
	return input
}

// 兼容旧版本落库的 assistant/input_text；仅修正发送副本，保留原生输出项的字段。
func normalizeResponsesAssistantMessage(message map[string]any, index int) {
	if message["type"] != "message" || message["role"] != "assistant" {
		return
	}
	normalizePart := func(part map[string]any) {
		if part["type"] == "input_text" {
			part["type"] = "output_text"
		}
		if part["type"] == "output_text" && part["annotations"] == nil {
			part["annotations"] = []any{}
		}
	}
	switch content := message["content"].(type) {
	case []map[string]any:
		for _, part := range content {
			normalizePart(part)
		}
	case []any:
		for _, part := range content {
			if value, ok := part.(map[string]any); ok {
				normalizePart(value)
			}
		}
	}
	if message["status"] == nil {
		message["status"] = "completed"
	}
	if message["id"] == nil {
		// 本地历史没有服务端 message ID，生成稳定且在本次输入内唯一的标识。
		raw, _ := json.Marshal(message)
		hash := sha256.Sum256(append([]byte(fmt.Sprintf("%d:", index)), raw...))
		message["id"] = fmt.Sprintf("msg_local_%x", hash[:16])
	}
}

func anthropicMessages(req provider.LLMRequest) []map[string]any {
	messages := []map[string]any{}
	for _, item := range req.InputMessages() {
		if item.Role == "system" || item.Role == "developer" {
			continue
		}
		role := item.Role
		if item.Refusal != "" {
			item.Text += item.Refusal
		}
		blocks := []map[string]any{}
		if role == "tool" {
			role = "user"
			blocks = append(blocks, map[string]any{"type": "tool_result", "tool_use_id": item.ToolCallID, "content": item.Text, "is_error": item.IsError})
		} else {
			if item.Text != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": item.Text})
			}
			for _, image := range item.Images {
				blocks = append(blocks, map[string]any{"type": "image", "source": map[string]string{"type": "base64", "media_type": image.MimeType, "data": image.DataBase64}})
			}
			for _, call := range item.ToolCalls {
				blocks = append(blocks, map[string]any{"type": "tool_use", "id": call.ID, "name": call.Name, "input": call.Arguments})
			}
		}
		if len(blocks) == 0 {
			continue
		}
		if len(messages) > 0 && messages[len(messages)-1]["role"] == role {
			last := messages[len(messages)-1]
			last["content"] = append(last["content"].([]map[string]any), blocks...)
		} else {
			messages = append(messages, map[string]any{"role": role, "content": blocks})
		}
	}
	return messages
}

func imageDataURI(image provider.ImageInput) string {
	return "data:" + image.MimeType + ";base64," + image.DataBase64
}

func openAITools(defs []provider.ToolDefinition) []map[string]any {
	tools := make([]map[string]any, 0, len(defs))
	for _, def := range defs {
		tools = append(tools, map[string]any{"type": "function", "function": map[string]any{"name": def.Name, "description": def.Description, "parameters": provider.ToolParameters(def.InputSchema), "strict": false}})
	}
	return tools
}

func responsesTools(defs []provider.ToolDefinition) []map[string]any {
	tools := make([]map[string]any, 0, len(defs))
	for _, def := range defs {
		tools = append(tools, map[string]any{"type": "function", "name": def.Name, "description": def.Description, "parameters": provider.ToolParameters(def.InputSchema), "strict": false})
	}
	return tools
}

func anthropicTools(defs []provider.ToolDefinition) []map[string]any {
	tools := make([]map[string]any, 0, len(defs))
	for _, def := range defs {
		tools = append(tools, map[string]any{"name": def.Name, "description": def.Description, "input_schema": def.InputSchema})
	}
	return tools
}

func parseOpenAIChat(ctx context.Context, body io.Reader, out chan<- provider.LLMEvent) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	calls := map[int]*provider.ToolCall{}
	done := false
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			done = true
			break
		}
		var chunk struct {
			Choices []struct {
				FinishReason *string `json:"finish_reason"`
				Delta        struct {
					Refusal          string `json:"refusal"`
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				ReasoningContent string `json:"reasoning_content"`
				Reasoning        string `json:"reasoning"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return err
		}
		for _, choice := range chunk.Choices {
			if choice.FinishReason != nil {
				switch *choice.FinishReason {
				case "length":
					return errors.New("openai chat stream incomplete: reason=max_output_tokens")
				case "content_filter":
					return errors.New("openai chat stream stopped: reason=content_filter")
				}
			}
			if choice.Delta.Refusal != "" && !send(ctx, out, provider.LLMEvent{Refusal: choice.Delta.Refusal}) {
				return ctx.Err()
			}
			if choice.Delta.Content != "" && !send(ctx, out, provider.LLMEvent{Delta: choice.Delta.Content}) {
				return ctx.Err()
			}
			thought := choice.Delta.ReasoningContent
			if thought == "" {
				thought = choice.Delta.Reasoning
			}
			if thought == "" {
				thought = choice.ReasoningContent
			}
			if thought == "" {
				thought = choice.Reasoning
			}
			if thought != "" && !send(ctx, out, provider.LLMEvent{Thought: thought}) {
				return ctx.Err()
			}
			for _, fragment := range choice.Delta.ToolCalls {
				call := calls[fragment.Index]
				if call == nil {
					call = &provider.ToolCall{}
					calls[fragment.Index] = call
				}
				call.ID += fragment.ID
				call.Name += fragment.Function.Name
				call.Arguments = append(call.Arguments, []byte(fragment.Function.Arguments)...)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if !done {
		return errors.New("openai chat stream missing [DONE]")
	}
	indices := make([]int, 0, len(calls))
	for index := range calls {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	for _, index := range indices {
		call := calls[index]
		if call.Name != "" {
			if len(call.Arguments) == 0 {
				call.Arguments = json.RawMessage(`{}`)
			}
			if call.ID == "" || !json.Valid(call.Arguments) {
				return errors.New("openai chat function call missing id or valid arguments")
			}
			if !send(ctx, out, provider.LLMEvent{ToolCall: call}) {
				return ctx.Err()
			}
		}
	}
	if !send(ctx, out, provider.LLMEvent{Done: true}) {
		return ctx.Err()
	}
	return nil
}

func parseOpenAIResponses(ctx context.Context, body io.Reader, out chan<- provider.LLMEvent) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	done := false
	textDone := false
	seenEvent := false
	eventName := ""
	functionCalls := map[string]*provider.ToolCall{}
	callOrder := []string{}
	outputItems := map[int]json.RawMessage{}
	thoughtStreamed := false
	textStreamed, refusalStreamed := false, false
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event:") {
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			done = true
			break
		}
		var event struct {
			Type        string `json:"type"`
			Delta       string `json:"delta"`
			Name        string `json:"name"`
			CallID      string `json:"call_id"`
			Arguments   string `json:"arguments"`
			OutputIndex int    `json:"output_index"`
			ItemID      string `json:"item_id"`
			Item        struct {
				Type      string `json:"type"`
				ID        string `json:"id"`
				CallID    string `json:"call_id"`
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
				Summary   []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"summary"`
			} `json:"item"`
			Part struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"part"`
			ReasoningSummaryText string          `json:"reasoning_summary_text"`
			Error                json.RawMessage `json:"error"`
			Response             struct {
				Output           []json.RawMessage `json:"output"`
				Status           string            `json:"status"`
				Error            json.RawMessage   `json:"error"`
				IncompleteDetail json.RawMessage   `json:"incomplete_details"`
			} `json:"response"`
			IncompleteDetails json.RawMessage `json:"incomplete_details"`
		}
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			return err
		}
		if event.Type == "" {
			event.Type = eventName
		}
		eventName = ""
		seenEvent = true
		switch event.Type {
		case "response.refusal.delta":
			refusalStreamed = true
			if event.Delta != "" && !send(ctx, out, provider.LLMEvent{Refusal: event.Delta}) {
				return ctx.Err()
			}
		case "response.output_text.delta":
			textStreamed = true
			if event.Delta != "" && !send(ctx, out, provider.LLMEvent{Delta: event.Delta}) {
				return ctx.Err()
			}
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta", "response.reasoning.delta":
			thoughtStreamed = true
			if event.Delta != "" && !send(ctx, out, provider.LLMEvent{Thought: event.Delta}) {
				return ctx.Err()
			}
		case "response.reasoning_summary_part.added":
			if event.Part.Text != "" && !send(ctx, out, provider.LLMEvent{Thought: event.Part.Text}) {
				return ctx.Err()
			}
		case "response.output_text.done":
			// A number of OpenAI-compatible gateways omit the final response event
			// and close the SSE stream after the text item is complete.
			textDone = true
		case "response.output_item.added", "response.output_item.done":
			if event.Type == "response.output_item.done" {
				var raw struct {
					Item json.RawMessage `json:"item"`
				}
				if json.Unmarshal([]byte(data), &raw) == nil {
					outputItems[event.OutputIndex] = raw.Item
				}
			}
			if event.Item.Type == "function_call" && event.Item.ID != "" {
				call := functionCalls[event.Item.ID]
				if call == nil {
					call = &provider.ToolCall{}
					functionCalls[event.Item.ID] = call
				}
				call.ID = event.Item.CallID
				call.Name = event.Item.Name
				if event.Item.Arguments != "" {
					call.Arguments = json.RawMessage(event.Item.Arguments)
				}
			}
			if event.Item.Type == "reasoning" && event.Type == "response.output_item.done" && !thoughtStreamed {
				for _, summary := range event.Item.Summary {
					if summary.Text != "" && !send(ctx, out, provider.LLMEvent{Thought: summary.Text}) {
						return ctx.Err()
					}
				}
			}
		case "response.function_call_arguments.delta":
			call := functionCalls[event.ItemID]
			if call == nil {
				call = &provider.ToolCall{}
				functionCalls[event.ItemID] = call
			}
			call.Arguments = append(call.Arguments, []byte(event.Delta)...)
		case "response.function_call_arguments.done":
			call := functionCalls[event.ItemID]
			if call == nil {
				call = &provider.ToolCall{}
				functionCalls[event.ItemID] = call
			}
			if event.CallID != "" {
				call.ID = event.CallID
			} else if call.ID == "" && event.ItemID != "" {
				// Gateways that omit call_id still address the item; reuse the
				// item id so the assembled call is not rejected as incomplete.
				call.ID = event.ItemID
			}
			if event.Name != "" {
				call.Name = event.Name
			}
			args := json.RawMessage(event.Arguments)
			if len(args) == 0 {
				args = call.Arguments
			}
			if len(args) == 0 {
				args = json.RawMessage(`{}`)
			}
			call.Arguments = args
			callOrder = append(callOrder, event.ItemID)
		case "response.completed", "response.done":
			done = true
			for index, item := range event.Response.Output {
				outputItems[index] = item
			}
		case "response.failed", "response.incomplete", "error":
			log.Printf("openai responses stream failure event=%s raw=%s", event.Type, truncateLog(data, 8192))
			message := responseFailureDetail(
				event.Error,
				event.Response.Error,
				event.IncompleteDetails,
				event.Response.IncompleteDetail,
				json.RawMessage(event.Arguments),
			)
			return fmt.Errorf("openai responses stream failed: %s: %s", event.Type, message)
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if !done && !(textDone && seenEvent) {
		return errors.New("openai responses stream did not complete")
	}
	indices := make([]int, 0, len(outputItems))
	for index := range outputItems {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	for _, index := range indices {
		raw := outputItems[index]
		var item struct {
			Type      string `json:"type"`
			ID        string `json:"id"`
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
			Content   []struct {
				Type    string `json:"type"`
				Text    string `json:"text"`
				Refusal string `json:"refusal"`
			} `json:"content"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		if item.Type == "message" {
			for _, part := range item.Content {
				if part.Type == "output_text" && !textStreamed && part.Text != "" && !send(ctx, out, provider.LLMEvent{Delta: part.Text}) {
					return ctx.Err()
				}
				if part.Type == "refusal" && !refusalStreamed && part.Refusal != "" && !send(ctx, out, provider.LLMEvent{Refusal: part.Refusal}) {
					return ctx.Err()
				}
			}
		}
		if item.Type == "function_call" {
			// Some gateways (litellm's responses compatibility layer) emit
			// function_call items whose call_id is empty while the item id is
			// present; fall back to the item id so the call stays addressable
			// for its output pairing.
			callID := item.CallID
			if callID == "" {
				callID = item.ID
			}
			functionCalls[item.ID] = &provider.ToolCall{ID: callID, Name: item.Name, Arguments: json.RawMessage(item.Arguments)}
			callOrder = append(callOrder, item.ID)
		}
		if !send(ctx, out, provider.LLMEvent{ResponseItem: raw}) {
			return ctx.Err()
		}
	}
	seenCalls := map[string]bool{}
	for _, key := range callOrder {
		call := functionCalls[key]
		if call == nil || seenCalls[key] {
			continue
		}
		seenCalls[key] = true
		if call.ID == "" || call.Name == "" || !json.Valid(call.Arguments) {
			return errors.New("openai responses function call missing call_id, name or valid arguments")
		}
		if !send(ctx, out, provider.LLMEvent{ToolCall: call}) {
			return ctx.Err()
		}
	}
	return sendDone(ctx, out)
}

func responseFailureDetail(rawValues ...json.RawMessage) string {
	for _, raw := range rawValues {
		if detail := responseErrorDetail(raw); detail != "" {
			return detail
		}
	}
	return "provider returned a failed response without details"
}

func responseErrorDetail(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return truncateLog(strings.TrimSpace(string(raw)), 2048)
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	object, ok := value.(map[string]any)
	if !ok {
		return truncateLog(strings.TrimSpace(string(raw)), 2048)
	}
	parts := make([]string, 0, 4)
	for _, key := range []string{"type", "code", "message", "param", "reason"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			parts = append(parts, key+"="+strings.TrimSpace(text))
		}
	}
	if nested, ok := object["error"]; ok {
		encoded, _ := json.Marshal(nested)
		if detail := responseErrorDetail(encoded); detail != "" {
			parts = append(parts, detail)
		}
	}
	return strings.Join(parts, " ")
}

func truncateLog(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "...[truncated]"
}

func parseAnthropic(ctx context.Context, body io.Reader, out chan<- provider.LLMEvent) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	var call *provider.ToolCall
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		var event struct {
			Type  string `json:"type"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				Signature   string `json:"signature"`
				PartialJSON string `json:"partial_json"`
			} `json:"delta"`
			ContentBlock struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"content_block"`
		}
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			return err
		}
		switch event.Type {
		case "content_block_start":
			if event.ContentBlock.Type == "tool_use" {
				call = &provider.ToolCall{ID: event.ContentBlock.ID, Name: event.ContentBlock.Name}
			}
		case "content_block_delta":
			if event.Delta.Type == "text_delta" && event.Delta.Text != "" {
				if !send(ctx, out, provider.LLMEvent{Delta: event.Delta.Text}) {
					return ctx.Err()
				}
			}
			if event.Delta.Type == "thinking_delta" && event.Delta.Thinking != "" {
				if !send(ctx, out, provider.LLMEvent{Thought: event.Delta.Thinking}) {
					return ctx.Err()
				}
			}
			if event.Delta.Type == "input_json_delta" && call != nil {
				call.Arguments = append(call.Arguments, []byte(event.Delta.PartialJSON)...)
			}
		case "content_block_stop":
			if call != nil {
				if len(call.Arguments) == 0 {
					call.Arguments = json.RawMessage(`{}`)
				}
				if !send(ctx, out, provider.LLMEvent{ToolCall: call}) {
					return ctx.Err()
				}
				call = nil
			}
		case "message_stop":
			return sendDone(ctx, out)
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return errors.New("anthropic stream ended without message_stop")
}

func send(ctx context.Context, out chan<- provider.LLMEvent, event provider.LLMEvent) bool {
	select {
	case out <- event:
		return true
	case <-ctx.Done():
		return false
	}
}
func sendDone(ctx context.Context, out chan<- provider.LLMEvent) error {
	if !send(ctx, out, provider.LLMEvent{Done: true}) {
		return ctx.Err()
	}
	return nil
}

func anthropicThinkingBudget(effort string) int {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "low":
		return 4096
	case "medium":
		return 8192
	case "high":
		return 16384
	default:
		return 0
	}
}
