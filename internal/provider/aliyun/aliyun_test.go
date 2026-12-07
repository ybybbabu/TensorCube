package aliyun

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"voice-agent-system/internal/provider"
)

func TestGenerateStreamsChatCompletion(t *testing.T) {
	var gotAuth string
	var gotPath string
	var gotBody struct {
		Model    string `json:"model"`
		Stream   bool   `json:"stream"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"你\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"好\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	client := New(Config{APIKey: "key-123", BaseURL: srv.URL + "/", Model: "qwen-test"})
	events, err := client.Generate(context.Background(), provider.LLMRequest{
		SystemPrompt: "be brief",
		History:      []string{"hello"},
		Prompt:       "say hi",
	})
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}

	if gotAuth != "Bearer key-123" {
		t.Fatalf("Authorization = %q, want %q", gotAuth, "Bearer key-123")
	}
	if gotPath != "/chat/completions" {
		t.Fatalf("path = %q, want /chat/completions", gotPath)
	}
	if gotBody.Model != "qwen-test" {
		t.Fatalf("model = %q, want qwen-test", gotBody.Model)
	}
	if !gotBody.Stream {
		t.Fatal("stream = false, want true")
	}
	if len(gotBody.Messages) != 3 {
		t.Fatalf("messages length = %d, want 3", len(gotBody.Messages))
	}
	if gotBody.Messages[0].Role != "system" || gotBody.Messages[0].Content != "be brief" {
		t.Fatalf("system message = %+v", gotBody.Messages[0])
	}
	if gotBody.Messages[1].Role != "user" || gotBody.Messages[1].Content != "hello" {
		t.Fatalf("history message = %+v", gotBody.Messages[1])
	}
	if gotBody.Messages[2].Role != "user" || gotBody.Messages[2].Content != "say hi" {
		t.Fatalf("prompt message = %+v", gotBody.Messages[2])
	}

	var combined strings.Builder
	for _, event := range events {
		combined.WriteString(event.Delta)
	}
	if combined.String() != "你好" {
		t.Fatalf("combined deltas = %q, want 你好", combined.String())
	}
	if len(events) == 0 || !events[len(events)-1].Done {
		t.Fatalf("last event = %+v, want Done", events)
	}
}

func TestGenerateStreamsReasoningContent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"先检查工具。\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"完成。\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	client := New(Config{APIKey: "key-123", BaseURL: srv.URL, Model: "qwen-test"})
	events, err := client.Generate(context.Background(), provider.LLMRequest{Prompt: "hello"})
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}
	if len(events) != 3 {
		t.Fatalf("events = %#v, want reasoning, text, done", events)
	}
	if events[0].Thought != "先检查工具。" {
		t.Fatalf("reasoning event = %#v", events[0])
	}
	if events[1].Delta != "完成。" {
		t.Fatalf("text event = %#v", events[1])
	}
}

func TestGenerateDoesNotAppendEmptyPromptMessage(t *testing.T) {
	var gotBody struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	client := New(Config{APIKey: "key-123", BaseURL: srv.URL, Model: "qwen-test"})
	_, err := client.Generate(context.Background(), provider.LLMRequest{
		SystemPrompt: "be brief",
		History:      []string{"hello"},
	})
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}

	if len(gotBody.Messages) != 2 {
		t.Fatalf("messages length = %d, want system and history only", len(gotBody.Messages))
	}
}

func TestGeneratePreservesServiceHistoryRoles(t *testing.T) {
	var gotBody struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	client := New(Config{APIKey: "key-123", BaseURL: srv.URL, Model: "qwen-test"})
	_, err := client.Generate(context.Background(), provider.LLMRequest{
		History: []string{
			"user: previous question",
			"assistant: previous answer",
		},
		Prompt: "new question",
	})
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}

	want := []struct {
		role    string
		content string
	}{
		{role: "user", content: "previous question"},
		{role: "assistant", content: "previous answer"},
		{role: "user", content: "new question"},
	}
	if len(gotBody.Messages) != len(want) {
		t.Fatalf("messages = %+v, want length %d", gotBody.Messages, len(want))
	}
	for i, wantMessage := range want {
		if gotBody.Messages[i].Role != wantMessage.role || gotBody.Messages[i].Content != wantMessage.content {
			t.Fatalf("message[%d] = %+v, want role=%q content=%q", i, gotBody.Messages[i], wantMessage.role, wantMessage.content)
		}
	}
}

func TestGenerateErrorsWhenStreamMissingDone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n"))
	}))
	defer srv.Close()

	client := New(Config{APIKey: "key-123", BaseURL: srv.URL, Model: "qwen-test"})
	_, err := client.Generate(context.Background(), provider.LLMRequest{Prompt: "hello"})
	if err == nil {
		t.Fatal("Generate returned nil error, want missing done error")
	}
	if !strings.Contains(err.Error(), "missing [DONE]") {
		t.Fatalf("error = %q, want missing [DONE]", err.Error())
	}
}

func TestGenerateStopsAtDoneWithoutWaitingForBodyEOF(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("test server does not support flushing")
		}
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
		flusher.Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	client := New(Config{APIKey: "key-123", BaseURL: srv.URL, Model: "qwen-test"})
	done := make(chan error, 1)
	go func() {
		_, err := client.Generate(context.Background(), provider.LLMRequest{Prompt: "hello"})
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Generate returned error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Generate waited for body EOF after [DONE]")
	}
}

func TestGenerateStreamEmitsDeltaBeforeResponseCompletes(t *testing.T) {
	continueResponse := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher := w.(http.Flusher)
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"first\"}}]}\n\n"))
		flusher.Flush()
		<-continueResponse
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	client := New(Config{APIKey: "key-123", BaseURL: srv.URL, Model: "qwen-test"})
	stream, err := client.GenerateStream(context.Background(), provider.LLMRequest{Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-stream:
		if event.Delta != "first" {
			t.Fatalf("first event = %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("first delta was buffered until the response completed")
	}
	close(continueResponse)
	for range stream {
	}
}

func TestGenerateAcceptsLargeStreamChunk(t *testing.T) {
	content := strings.Repeat("x", 70*1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write([]byte(`data: {"choices":[{"delta":{"content":"` + content + `"}}]}` + "\n\n")); err != nil {
			t.Fatalf("write chunk: %v", err)
		}
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	client := New(Config{APIKey: "key-123", BaseURL: srv.URL, Model: "qwen-test"})
	events, err := client.Generate(context.Background(), provider.LLMRequest{Prompt: "hello"})
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("events length = %d, want 2", len(events))
	}
	if events[0].Delta != content {
		t.Fatalf("delta length = %d, want %d", len(events[0].Delta), len(content))
	}
	if !events[1].Done {
		t.Fatalf("last event = %+v, want Done", events[1])
	}
}

// 缺密钥的配置必须能构造客户端（启动放行），报错发生在实际调用时。
func TestGenerateStreamRequiresAPIKeyOnlyAtCallTime(t *testing.T) {
	client := New(Config{APIKey: "", BaseURL: "https://example.invalid", Model: "qwen-plus"})
	_, err := client.GenerateStream(context.Background(), provider.LLMRequest{Messages: []provider.Message{{Role: "user", Text: "hi"}}})
	if err == nil || !strings.Contains(err.Error(), "aliyun api key is required") {
		t.Fatalf("expected call-time api key error, got %v", err)
	}
}
