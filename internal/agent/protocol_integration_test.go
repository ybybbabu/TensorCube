package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/provider/remote"
)

func TestOpenAIProtocolToolLoopAndHistoryReload(t *testing.T) {
	for _, protocol := range []string{"openai-chat", "openai-responses"} {
		t.Run(protocol, func(t *testing.T) {
			var mu sync.Mutex
			bodies := []map[string]any{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					w.WriteHeader(400)
					return
				}
				if protocol == "openai-responses" {
					for index, rawItem := range body["input"].([]any) {
						item := rawItem.(map[string]any)
						if item["role"] != "assistant" {
							continue
						}
						for _, rawPart := range item["content"].([]any) {
							kind := rawPart.(map[string]any)["type"]
							if kind != "output_text" && kind != "refusal" {
								t.Errorf("input[%d] has invalid assistant content type %v", index, kind)
								http.Error(w, "invalid assistant content type", http.StatusBadRequest)
								return
							}
						}
					}
				}
				mu.Lock()
				bodies = append(bodies, body)
				index := len(bodies)
				mu.Unlock()
				w.Header().Set("Content-Type", "text/event-stream")
				if protocol == "openai-chat" {
					if index == 1 {
						fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_a\",\"type\":\"function\",\"function\":{\"name\":\"echo\",\"arguments\":\"{\\\"value\\\":\\\"a\\\"}\"}},{\"index\":1,\"id\":\"call_b\",\"type\":\"function\",\"function\":{\"name\":\"echo\",\"arguments\":\"{\\\"value\\\":\\\"b\\\"}\"}}]}}]}\n\n")
					} else {
						fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"}}]}\n\n")
					}
					fmt.Fprint(w, "data: [DONE]\n\n")
				} else {
					if index == 1 {
						fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"output\":[{\"type\":\"function_call\",\"id\":\"fc_a\",\"call_id\":\"call_a\",\"name\":\"echo\",\"arguments\":\"{\\\"value\\\":\\\"a\\\"}\",\"status\":\"completed\"},{\"type\":\"function_call\",\"id\":\"fc_b\",\"call_id\":\"call_b\",\"name\":\"echo\",\"arguments\":\"{\\\"value\\\":\\\"b\\\"}\",\"status\":\"completed\"}]}}\n\n")
					} else {
						fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"done\"}\n\ndata: {\"type\":\"response.completed\"}\n\n")
					}
				}
			}))
			defer server.Close()
			model, err := remote.New(provider.LLMProviderConfig{Protocol: protocol, Model: "test", BaseURL: server.URL, APIKey: "test"})
			if err != nil {
				t.Fatal(err)
			}
			runtime := NewReActRuntime(model, NewToolRegistry(testTool{}), 3)
			runtime.SetApprovalHandler(func(context.Context, provider.ApprovalRequest) (provider.PermissionDecision, error) {
				return provider.PermissionAllowOnce, nil
			})
			run := func(req provider.AgentRequest) []provider.Message {
				t.Helper()
				out, err := runtime.Run(context.Background(), req)
				if err != nil {
					t.Fatal(err)
				}
				var snapshot []provider.Message
				for event := range out {
					if event.Err != nil {
						t.Fatal(event.Err)
					}
					if event.ModelMessages != nil {
						snapshot = event.ModelMessages
					}
				}
				return snapshot
			}
			snapshot := run(provider.AgentRequest{Prompt: "original task"})
			if len(snapshot) != 5 || snapshot[0].Text != "original task" || len(snapshot[1].ToolCalls) != 2 {
				t.Fatalf("%#v", snapshot)
			}
			if err := provider.ValidateMessages(snapshot); err != nil {
				t.Fatal(err)
			}
			historyRows, err := conversation.StructuredModelMessages("t", snapshot, nil)
			if err != nil {
				t.Fatal(err)
			}
			history := conversation.ModelHistory(historyRows)
			run(provider.AgentRequest{Prompt: "next task", Messages: history})
			mu.Lock()
			defer mu.Unlock()
			if len(bodies) != 3 {
				t.Fatalf("requests: %d", len(bodies))
			}
			for _, index := range []int{1, 2} {
				raw, _ := json.Marshal(bodies[index])
				if !strings.Contains(string(raw), "original task") || strings.Contains(string(raw), "Continue the task using") || strings.Contains(string(raw), "tool: echo") {
					t.Fatalf("task or protocol lost: %s", raw)
				}
				if protocol == "openai-chat" {
					messages := bodies[index]["messages"].([]any)
					if messages[2].(map[string]any)["tool_calls"] == nil || messages[3].(map[string]any)["tool_call_id"] != "call_a" || messages[4].(map[string]any)["tool_call_id"] != "call_b" {
						t.Fatalf("%s", raw)
					}
				} else if strings.Count(string(raw), `"type":"function_call_output"`) != 2 || strings.Count(string(raw), `"type":"function_call"`) != 2 {
					t.Fatalf("missing or duplicated tool items: %s", raw)
				}
			}
		})
	}
}

func TestCompactionKeepsWholeToolExchanges(t *testing.T) {
	history := []provider.Message{}
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("call_%d", i)
		history = append(history, provider.Message{Role: "user", Text: "task"},
			provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: id, Name: "read_file", Arguments: json.RawMessage(`{}`)}}},
			provider.Message{Role: "tool", ToolCallID: id, Text: strings.Repeat("large result ", 1000)},
			provider.Message{Role: "assistant", Text: "done"})
	}
	compacted, _, changed := compactMessages(history, 100)
	if !changed {
		t.Fatal("history not compacted")
	}
	if err := provider.ValidateMessages(compacted); err != nil {
		t.Fatal(err)
	}
	if compacted[0].Role == "user" || compacted[0].Role == "tool" {
		t.Fatal("summary incorrectly assigned")
	}
}

func TestPlainTextToolMarkersAreNotExecuted(t *testing.T) {
	model := &scriptedLLM{responses: [][]provider.LLMEvent{{{Delta: `<tool_call>{"name":"echo","arguments":{}}</tool_call>`}}}}
	runtime := NewReActRuntime(model, NewToolRegistry(testTool{}), 1)
	out, err := runtime.Run(context.Background(), provider.AgentRequest{Prompt: "show an example"})
	if err != nil {
		t.Fatal(err)
	}
	for event := range out {
		if event.Err != nil {
			t.Fatal(event.Err)
		}
		if event.ToolCall != nil {
			t.Fatal("text was interpreted as executable tool call")
		}
	}
}
