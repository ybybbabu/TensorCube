package acp

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"voice-agent-system/internal/agent"
)

func TestStdioClientCompletesTextConversation(t *testing.T) {
	if os.Getenv("ACP_TEST_HELPER") == "1" {
		err := NewServer(agent.NewService(staticRuntime{})).ServeStdio(context.Background(), os.Stdin, os.Stdout)
		if err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	client, err := NewStdioClient(context.Background(), ClientOptions{
		Command: os.Args[0],
		Args:    []string{"-test.run=TestStdioClientCompletesTextConversation"},
		CWD:     t.TempDir(),
		Env:     []string{"ACP_TEST_HELPER=1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	assertClientConversation(t, client)
}

func TestHTTPClientCompletesTextConversation(t *testing.T) {
	server := httptest.NewServer(NewServer(agent.NewService(staticRuntime{})).HTTPHandler())
	defer server.Close()

	client, err := NewHTTPClient(server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	assertClientConversation(t, client)
}

func TestWebSocketClientCompletesTextConversation(t *testing.T) {
	server := httptest.NewServer(NewServer(agent.NewService(staticRuntime{})).WebSocketHandler())
	defer server.Close()

	endpoint := "ws" + strings.TrimPrefix(server.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client, err := NewWebSocketClient(ctx, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	assertClientConversation(t, client)
}

func assertClientConversation(t *testing.T, client *Client) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	sessionID, err := client.NewSession(ctx, "/tmp", "Be concise.")
	if err != nil {
		t.Fatal(err)
	}
	if sessionID == "" {
		t.Fatal("session id is empty")
	}
	var response strings.Builder
	if err := client.Prompt(ctx, sessionID, "hello", func(delta string) {
		response.WriteString(delta)
	}); err != nil {
		t.Fatal(err)
	}
	if response.String() != "response" {
		t.Fatalf("response = %q, want response", response.String())
	}
}
