package aliyun

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"voice-agent-system/internal/provider"
)

// Config 表示阿里云兼容 OpenAI 接口的客户端配置。
type Config struct {
	// APIKey 是阿里云访问密钥。
	APIKey string
	// BaseURL 是兼容 OpenAI Chat Completions 的基础地址。
	BaseURL string
	// Model 是请求使用的模型名称。
	Model string
	// RequestTimeout limits a generation. Zero leaves deadline control to ctx.
	RequestTimeout time.Duration
}

// Client 是阿里云 LLM 服务适配器。
type Client struct {
	cfg        Config
	httpClient *http.Client
}

// New 创建阿里云 LLM 客户端。
func New(cfg Config) *Client {
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	return &Client{cfg: cfg, httpClient: &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport)}}
}

// Generate collects the stream for legacy batch callers.
func (c *Client) Generate(ctx context.Context, req provider.LLMRequest) ([]provider.LLMEvent, error) {
	stream, err := c.GenerateStream(ctx, req)
	if err != nil {
		return nil, err
	}
	events := make([]provider.LLMEvent, 0, 16)
	for event := range stream {
		if event.Err != nil {
			return nil, event.Err
		}
		events = append(events, event)
	}
	return events, nil
}

// GenerateStream exposes each SSE delta as soon as it is decoded.
func (c *Client) GenerateStream(ctx context.Context, req provider.LLMRequest) (<-chan provider.LLMEvent, error) {
	if err := provider.ValidateMessages(req.InputMessages()); err != nil {
		return nil, err
	}
	ctx, cancel := requestContext(ctx, c.cfg.RequestTimeout)
	resp, err := c.postChat(ctx, provider.AgentRequest{SystemPrompt: req.SystemPrompt, Prompt: req.Prompt, History: req.History, Messages: req.Messages, Tools: req.Tools, Images: req.Images})
	if err != nil {
		cancel()
		return nil, err
	}
	out := make(chan provider.LLMEvent, 16)
	go func() {
		defer cancel()
		defer resp.Body.Close()
		defer close(out)
		if err := parseSSEToChannel(ctx, resp.Body, out); err != nil {
			out <- provider.LLMEvent{Err: err}
		}
	}()
	return out, nil
}

func (c *Client) postChat(ctx context.Context, req provider.AgentRequest) (*http.Response, error) {
	if c.cfg.APIKey == "" {
		return nil, errors.New("aliyun api key is required")
	}
	if c.cfg.BaseURL == "" {
		return nil, errors.New("aliyun base url is required")
	}
	if c.cfg.Model == "" {
		return nil, errors.New("aliyun model is required")
	}

	body := chatRequest{
		Model:    c.cfg.Model,
		Stream:   true,
		Messages: buildMessages(provider.LLMRequest{SystemPrompt: req.SystemPrompt, Prompt: req.Prompt, History: req.History, Messages: req.Messages, Images: req.Images}),
		Tools:    convertTools(req.Tools),
	}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(body); err != nil {
		return nil, fmt.Errorf("encode aliyun request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+"/chat/completions", &buf)
	if err != nil {
		return nil, fmt.Errorf("create aliyun request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")

	log.Printf("llm aliyun request start model=%s tools=%d messages=%d", c.cfg.Model, len(body.Tools), len(body.Messages))
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		log.Printf("llm aliyun request failed model=%s err=%v", c.cfg.Model, err)
		return nil, fmt.Errorf("post aliyun request: %w", err)
	}
	log.Printf("llm aliyun response model=%s status=%s", c.cfg.Model, resp.Status)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		return nil, fmt.Errorf("aliyun request failed with status %s", resp.Status)
	}
	return resp, nil
}

type message struct {
	Refusal    string           `json:"refusal,omitempty"`
	Role       string           `json:"role"`
	Content    any              `json:"content"`
	ToolCalls  []map[string]any `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
}

type openAITool struct {
	Type     string         `json:"type"`
	Function openAIFunction `json:"function"`
}

type openAIFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type chatRequest struct {
	Model    string       `json:"model"`
	Stream   bool         `json:"stream"`
	Messages []message    `json:"messages"`
	Tools    []openAITool `json:"tools,omitempty"`
}

func convertTools(definitions []provider.ToolDefinition) []openAITool {
	tools := make([]openAITool, 0, len(definitions))
	for _, definition := range definitions {
		tools = append(tools, openAITool{Type: "function", Function: openAIFunction{
			Name: definition.Name, Description: definition.Description, Parameters: provider.ToolParameters(definition.InputSchema),
		}})
	}
	return tools
}

func buildMessages(req provider.LLMRequest) []message {
	messages := []message{}
	for _, item := range provider.ChatMessages(req) {
		m := message{Role: item["role"].(string), Content: item["content"]}
		m.ToolCalls, _ = item["tool_calls"].([]map[string]any)
		m.ToolCallID, _ = item["tool_call_id"].(string)
		m.Refusal, _ = item["refusal"].(string)
		messages = append(messages, m)
	}
	return messages
}

func historyMessage(history string) message {
	for _, role := range []string{"user", "assistant", "system"} {
		prefix := role + ": "
		if strings.HasPrefix(history, prefix) {
			return message{Role: role, Content: strings.TrimPrefix(history, prefix)}
		}
	}
	return message{Role: "user", Content: history}
}

func parseSSEToChannel(ctx context.Context, body interface {
	Read([]byte) (int, error)
}, out chan<- provider.LLMEvent) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	done := false
	toolCalls := make(map[int]*provider.ToolCall)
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
			return fmt.Errorf("decode aliyun stream: %w", err)
		}
		finished := false
		for _, choice := range chunk.Choices {
			if choice.FinishReason != nil && (*choice.FinishReason == "length" || *choice.FinishReason == "content_filter") {
				return fmt.Errorf("aliyun stream incomplete: %s", *choice.FinishReason)
			}
			if choice.Delta.Refusal != "" && !sendEvent(ctx, out, provider.LLMEvent{Refusal: choice.Delta.Refusal}) {
				return ctx.Err()
			}
			if choice.Delta.Content != "" {
				if !sendEvent(ctx, out, provider.LLMEvent{Delta: choice.Delta.Content}) {
					return ctx.Err()
				}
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
			if thought != "" {
				if !sendEvent(ctx, out, provider.LLMEvent{Thought: thought}) {
					return ctx.Err()
				}
			}
			for _, fragment := range choice.Delta.ToolCalls {
				call := toolCalls[fragment.Index]
				if call == nil {
					call = &provider.ToolCall{}
					toolCalls[fragment.Index] = call
				}
				if fragment.ID != "" {
					call.ID = fragment.ID
				}
				if fragment.Function.Name != "" {
					call.Name = fragment.Function.Name
				}
				call.Arguments = append(call.Arguments, []byte(fragment.Function.Arguments)...)
			}
			if choice.FinishReason != nil && strings.TrimSpace(*choice.FinishReason) != "" {
				finished = true
			}
		}
		if finished {
			done = true
			break
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read aliyun stream: %w", err)
	}
	if !done {
		return errors.New("aliyun stream missing [DONE]")
	}
	indices := make([]int, 0, len(toolCalls))
	for index := range toolCalls {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	for _, index := range indices {
		call := toolCalls[index]
		if call.Name != "" {
			if len(call.Arguments) == 0 {
				call.Arguments = json.RawMessage(`{}`)
			}
			if call.ID == "" || !json.Valid(call.Arguments) {
				return errors.New("aliyun function call missing id or valid arguments")
			}
			if !sendEvent(ctx, out, provider.LLMEvent{ToolCall: call}) {
				return ctx.Err()
			}
		}
	}
	if !sendEvent(ctx, out, provider.LLMEvent{Done: true}) {
		return ctx.Err()
	}
	return nil
}

func requestContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, timeout)
}

func sendEvent(ctx context.Context, out chan<- provider.LLMEvent, event provider.LLMEvent) bool {
	select {
	case out <- event:
		return true
	case <-ctx.Done():
		return false
	}
}
