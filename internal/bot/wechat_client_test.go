package bot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWeChatClientSendTextIncludesContextToken(t *testing.T) {
	var request struct {
		Msg struct {
			ToUserID     string `json:"to_user_id"`
			ContextToken string `json:"context_token"`
			ItemList     []struct {
				TextItem struct {
					Text string `json:"text"`
				} `json:"text_item"`
			} `json:"item_list"`
		} `json:"msg"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, requestHTTP *http.Request) {
		if err := json.NewDecoder(requestHTTP.Body).Decode(&request); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		_, _ = response.Write([]byte(`{"ret":0,"errcode":0}`))
	}))
	defer server.Close()

	client := newWeChatClient()
	client.httpClient = server.Client()
	err := client.SendText(context.Background(), WeChatConfig{
		BaseURL: server.URL,
		Token:   "token",
	}, "user-1", "context-1", " hello ")
	if err != nil {
		t.Fatalf("SendText() error = %v", err)
	}
	if request.Msg.ToUserID != "user-1" || request.Msg.ContextToken != "context-1" {
		t.Fatalf("request recipient/context = %q/%q", request.Msg.ToUserID, request.Msg.ContextToken)
	}
	if len(request.Msg.ItemList) != 1 || request.Msg.ItemList[0].TextItem.Text != "hello" {
		t.Fatalf("request text = %#v", request.Msg.ItemList)
	}
}

func TestWeChatClientSendTextRejectsEmptyText(t *testing.T) {
	client := newWeChatClient()
	err := client.SendText(context.Background(), WeChatConfig{}, "user-1", "context-1", "  ")
	if err == nil || !strings.Contains(err.Error(), "不能为空") {
		t.Fatalf("SendText() error = %v", err)
	}
}

func TestWeChatClientGetUpdatesParsesTextMessages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		_, _ = response.Write([]byte(`{
			"ret": 0,
			"get_updates_buf": "next",
			"msgs": [{
				"message_id": "message-1",
				"from_user_id": "user-1",
				"context_token": "context-1",
				"item_list": [{"type": 1, "text_item": {"text": "hello"}}]
			}]
		}`))
	}))
	defer server.Close()

	client := newWeChatClient()
	client.httpClient = server.Client()
	updates, err := client.GetUpdates(context.Background(), WeChatConfig{BaseURL: server.URL, Token: "token", SyncBuffer: "previous"})
	if err != nil {
		t.Fatalf("GetUpdates() error = %v", err)
	}
	if updates.SyncBuffer != "next" || len(updates.Messages) != 1 {
		t.Fatalf("updates = %#v", updates)
	}
	message := updates.Messages[0]
	if message.ID != "message-1" || message.FromUserID != "user-1" || message.ContextToken != "context-1" || message.Text != "hello" {
		t.Fatalf("message = %#v", message)
	}
}

func TestWeChatClientGetUpdatesParsesNumericMessageID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		_, _ = response.Write([]byte(`{
			"ret": 0,
			"get_updates_buf": "next",
			"msgs": [{
				"message_id": 987654321012345678,
				"from_user_id": "user-1",
				"context_token": "context-1",
				"item_list": [{"type": 1, "text_item": {"text": "hello"}}]
			}]
		}`))
	}))
	defer server.Close()

	client := newWeChatClient()
	client.httpClient = server.Client()
	updates, err := client.GetUpdates(context.Background(), WeChatConfig{BaseURL: server.URL, Token: "token"})
	if err != nil {
		t.Fatalf("GetUpdates() error = %v", err)
	}
	if len(updates.Messages) != 1 || updates.Messages[0].ID != "987654321012345678" {
		t.Fatalf("message ID = %#v", updates.Messages)
	}
}
