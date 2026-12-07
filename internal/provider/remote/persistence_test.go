package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/storage/sqlite"
)

func TestSQLiteStructuredMessagesPreserveProtocolRequestBody(t *testing.T) {
	for _, protocol := range []string{"openai-chat", "openai-responses"} {
		t.Run(protocol, func(t *testing.T) {
			ctx := context.Background()
			databaseURL := "file:" + filepath.Join(t.TempDir(), "messages.db")
			store, err := sqlite.Open(databaseURL)
			if err != nil {
				t.Fatal(err)
			}
			service := conversation.NewService(store)
			agent, err := service.CreateAgent(ctx, "test-user", conversation.CreateAgentInput{Name: "test"})
			if err != nil {
				t.Fatal(err)
			}
			conv, err := service.StartConversation(ctx, "test-user", agent.ID, "roundtrip")
			if err != nil {
				t.Fatal(err)
			}
			turn, err := service.StartTurn(ctx, conv.ID)
			if err != nil {
				t.Fatal(err)
			}
			client, _ := New(provider.LLMProviderConfig{Protocol: protocol, BaseURL: "http://example.invalid", Model: "test"})
			req := protocolFixture()
			req.Messages[0].Text = "  原始问题\n划选内容：中文\n\n"
			req.Messages[1].Text = "  checking\n"
			req.Messages[1].ToolCalls[0].Arguments = json.RawMessage("{ \"path\": \"a.txt\", \"id\": 9007199254740993 }")
			req.Messages[2].Text = "  stdout\n\n[stderr]\n原始输出\n"
			req.Messages[1].ReasoningSummary = "思考摘要"
			if protocol == "openai-responses" {
				req.Messages[1].ResponseSource = client.ResponseSource()
				req.Messages[1].ResponseItems = []json.RawMessage{
					json.RawMessage(`{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"思考摘要"}],"encrypted_content":"opaque-state"}`),
					json.RawMessage(`{"type":"function_call","id":"fc_1","call_id":"call_one","name":"read_file","arguments":"{ \"path\": \"a.txt\", \"id\": 9007199254740993 }","status":"completed"}`),
					json.RawMessage(`{"type":"function_call","id":"fc_2","call_id":"call_two","name":"read_file","arguments":"{\"path\":\"b.txt\"}","status":"completed"}`),
				}
			}
			req.Messages = append(req.Messages, provider.Message{Role: "assistant", Text: "\n 完成 \n", Refusal: ""})
			before, _, _, err := client.requestBody(req)
			if err != nil {
				t.Fatal(err)
			}
			rows, err := conversation.StructuredModelMessages(turn.ID, req.Messages, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				row.ConversationID = conv.ID
				if row.Kind == conversation.MessageKindUser {
					if err := service.AppendStructuredMessage(ctx, row); err != nil {
						t.Fatal(err)
					}
					continue
				}
				if err := service.UpsertStructuredMessage(ctx, row); err != nil {
					t.Fatal(err)
				}
			}
			// 模拟多次结构化 checkpoint，最终只保留每个 step/tool 记录。
			for _, snapshot := range [][]provider.Message{req.Messages[:2], req.Messages[:3], req.Messages} {
				rows, err := conversation.StructuredModelMessages(turn.ID, snapshot, nil)
				if err != nil {
					t.Fatal(err)
				}
				for _, row := range rows {
					if row.Kind == conversation.MessageKindUser {
						continue
					}
					row.ConversationID = conv.ID
					if err := service.UpsertStructuredMessage(ctx, row); err != nil {
						t.Fatal(err)
					}
				}
			}
			stored, err := store.ListMessages(ctx, conv.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(stored) != len(req.Messages) {
				t.Fatalf("rows=%d", len(stored))
			}
			restored := conversation.ModelHistory(stored)
			if len(restored) != len(req.Messages) || restored[1].ReasoningSummary != "思考摘要" {
				t.Fatalf("%#v", restored)
			}
			after, _, _, err := client.requestBody(provider.LLMRequest{SystemPrompt: req.SystemPrompt, Messages: restored})
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatalf("request changed after SQLite reopen\nbefore=%s\nafter=%s", before, after)
			}
		})
	}
}
