package ollama

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"voice-agent-system/internal/provider"
)

// Config 表示 Ollama 客户端配置。
type Config struct {
	// BaseURL 是本地或远程 Ollama 服务地址。
	BaseURL string
	// Model 是请求使用的模型名称。
	Model string
	// RequestTimeout limits a generation. Zero leaves deadline control to ctx.
	RequestTimeout time.Duration
}

// Client 是 Ollama LLM 服务适配器。
type Client struct {
	cfg        Config
	httpClient *http.Client
}

// New 创建 Ollama LLM 客户端。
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

// GenerateStream exposes each NDJSON delta as soon as it is decoded.
func (c *Client) GenerateStream(ctx context.Context, req provider.LLMRequest) (<-chan provider.LLMEvent, error) {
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
		if err := parseStreamToChannel(ctx, resp.Body, out); err != nil {
			out <- provider.LLMEvent{Err: err}
		}
	}()
	return out, nil
}

func (c *Client) postChat(ctx context.Context, req provider.AgentRequest) (*http.Response, error) {
	if c.cfg.BaseURL == "" {
		return nil, errors.New("ollama base url is required")
	}
	if c.cfg.Model == "" {
		return nil, errors.New("ollama model is required")
	}

	body := chatRequest{
		Model:    c.cfg.Model,
		Stream:   true,
		Messages: buildMessages(provider.LLMRequest{SystemPrompt: req.SystemPrompt, Prompt: req.Prompt, History: req.History, Messages: req.Messages, Images: req.Images}),
		Tools:    convertTools(req.Tools),
	}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(body); err != nil {
		return nil, fmt.Errorf("encode ollama request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+"/api/chat", &buf)
	if err != nil {
		return nil, fmt.Errorf("create ollama request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	log.Printf("llm ollama request start model=%s tools=%d messages=%d", c.cfg.Model, len(body.Tools), len(body.Messages))
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		log.Printf("llm ollama request failed model=%s err=%v", c.cfg.Model, err)
		return nil, fmt.Errorf("post ollama request: %w", err)
	}
	log.Printf("llm ollama response model=%s status=%s", c.cfg.Model, resp.Status)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		return nil, fmt.Errorf("ollama request failed with status %s", resp.Status)
	}
	return resp, nil
}

type message struct {
	ToolName  string           `json:"tool_name,omitempty"`
	Role      string           `json:"role"`
	Content   string           `json:"content"`
	Images    []string         `json:"images,omitempty"`
	ToolCalls []ollamaToolCall `json:"tool_calls,omitempty"`
}

type ollamaToolCall struct {
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}

type ollamaTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description,omitempty"`
		Parameters  json.RawMessage `json:"parameters,omitempty"`
	} `json:"function"`
}

type chatRequest struct {
	Model    string       `json:"model"`
	Stream   bool         `json:"stream"`
	Messages []message    `json:"messages"`
	Tools    []ollamaTool `json:"tools,omitempty"`
}

func convertTools(definitions []provider.ToolDefinition) []ollamaTool {
	tools := make([]ollamaTool, 0, len(definitions))
	for _, definition := range definitions {
		tool := ollamaTool{Type: "function"}
		tool.Function.Name = definition.Name
		tool.Function.Description = definition.Description
		tool.Function.Parameters = definition.InputSchema
		tools = append(tools, tool)
	}
	return tools
}

func buildMessages(req provider.LLMRequest) []message {
	messages := make([]message, 0, len(req.History)+2)
	if req.SystemPrompt != "" {
		messages = append(messages, message{Role: "system", Content: req.SystemPrompt})
	}
	for _, item := range req.InputMessages() {
		m := message{Role: item.Role, Content: item.Text}
		if item.Role == "tool" {
			m.ToolName = item.Name
		}
		for _, call := range item.ToolCalls {
			c := ollamaToolCall{}
			c.Function.Name, c.Function.Arguments = call.Name, call.Arguments
			m.ToolCalls = append(m.ToolCalls, c)
		}
		for _, image := range item.Images {
			m.Images = append(m.Images, image.DataBase64)
		}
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

func parseStreamToChannel(ctx context.Context, body interface {
	Read([]byte) (int, error)
}, out chan<- provider.LLMEvent) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var chunk struct {
			Message struct {
				Content   string           `json:"content"`
				ToolCalls []ollamaToolCall `json:"tool_calls"`
			} `json:"message"`
			Done bool `json:"done"`
		}
		if err := json.Unmarshal(line, &chunk); err != nil {
			return fmt.Errorf("decode ollama stream: %w", err)
		}
		if chunk.Message.Content != "" {
			if !sendEvent(ctx, out, provider.LLMEvent{Delta: chunk.Message.Content}) {
				return ctx.Err()
			}
		}
		for _, toolCall := range chunk.Message.ToolCalls {
			arguments := toolCall.Function.Arguments
			if len(arguments) == 0 {
				arguments = json.RawMessage(`{}`)
			}
			if !sendEvent(ctx, out, provider.LLMEvent{ToolCall: &provider.ToolCall{Name: toolCall.Function.Name, Arguments: arguments}}) {
				return ctx.Err()
			}
		}
		if chunk.Done {
			sendEvent(ctx, out, provider.LLMEvent{Done: true})
			return nil
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read ollama stream: %w", err)
	}
	return errors.New("ollama stream missing done")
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
