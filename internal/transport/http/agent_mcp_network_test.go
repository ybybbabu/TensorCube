package httptransport

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"voice-agent-system/internal/agent"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/sandbox"
)

// When relaunched with this set, the test binary acts as a stdio MCP server.
const mcpNetworkHelperEnv = "AGENT_X_HTTP_MCP_NETWORK_HELPER"

// mcpNetworkHelperProcess is a minimal stdio MCP server: it answers the
// handshake and lists no tools. A save needs a real server to start.
func mcpNetworkHelperProcess() {
	scanner := bufio.NewScanner(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		var request struct {
			ID     int64  `json:"id"`
			Method string `json:"method"`
		}
		if json.Unmarshal(scanner.Bytes(), &request) != nil || request.ID == 0 {
			continue
		}
		var result any = map[string]any{}
		switch request.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}, "serverInfo": map[string]string{"name": "fixture", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{}}
		}
		_ = encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
	}
}

// fixtureMCPServer is a stdio MCP server run by this test binary.
func fixtureMCPServer(t *testing.T) provider.MCPServerConfig {
	t.Helper()
	return provider.MCPServerConfig{
		Name:      "fixture",
		Command:   os.Args[0],
		Args:      []string{"-test.run=TestHTTPSaveStartsMCPUnderTheSavedNetworkPolicy", "--"},
		Env:       map[string]string{mcpNetworkHelperEnv: "1"},
		Transport: "stdio",
	}
}

// mcpRequestBody is the runtime-config payload with one server and a policy.
func mcpRequestBody(t *testing.T, server provider.MCPServerConfig, network string) string {
	t.Helper()
	raw, err := json.Marshal(server)
	if err != nil {
		t.Fatal(err)
	}
	return `{"system_prompt_mode":"work","shell_network":"` + network + `","mcp_servers":[` + string(raw) + `]}`
}

// Saving an MCP configuration starts the servers to validate them. That start
// must use the network policy being saved, not the application default: a
// server that downloads its package through npx on first start fails with
// "host is not on the allow list" when it is denied the network.
func TestHTTPSaveStartsMCPUnderTheSavedNetworkPolicy(t *testing.T) {
	if os.Getenv(mcpNetworkHelperEnv) == "1" {
		mcpNetworkHelperProcess()
		return
	}
	const (
		email    = "person@example.com"
		password = "password-123456"
	)
	a := newTestApp()
	// The application default denies network access.
	manager := a.MCPManager
	manager.SetSandboxExecutor(sandbox.New(sandbox.Config{Enabled: true, Network: "none"}))
	defer manager.CloseAll()
	handler := NewRouter(a)
	createUser(t, context.Background(), a, email, password)

	login := httptest.NewRecorder()
	handler.ServeHTTP(login, httptest.NewRequest(http.MethodPost, "/auth/login",
		strings.NewReader(`{"email":"`+email+`","password":"`+password+`"}`)))
	if login.Code != http.StatusOK {
		t.Fatalf("login status = %d body = %s", login.Code, login.Body.String())
	}
	token := parseToken(t, login.Body.Bytes())

	server := fixtureMCPServer(t)

	save := func(network string) *httptest.ResponseRecorder {
		res := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/v1/runtime-config", strings.NewReader(mcpRequestBody(t, server, network)))
		req.Header.Set("Authorization", "Bearer "+token)
		handler.ServeHTTP(res, req)
		return res
	}
	if res := save("all"); res.Code != http.StatusOK {
		t.Fatalf("save status = %d body = %s", res.Code, res.Body.String())
	}

	// The runtime config is cached under the runtime agent's id.
	claims, err := a.Auth.VerifyAccessToken(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := a.Conversations.RuntimeAgent(context.Background(), claims.UserID)
	if err != nil {
		t.Fatal(err)
	}
	waitReady := func(network string) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			if manager.Status(runtime.ID, runtime.MCPServers, network, runtime.FileAccess)[0].State == "ready" {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("MCP never became ready under network=%q", network)
	}
	waitReady("all")

	// Saving with "none" starts the server under that policy instead.
	if res := save("none"); res.Code != http.StatusOK {
		t.Fatalf("save with network=none status = %d body = %s", res.Code, res.Body.String())
	}
	waitReady("none")

	req := httptest.NewRequest(http.MethodGet, "/v1/mcp/status", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	var body struct {
		Items []agent.MCPStatus `json:"items"`
	}
	decodeJSONBody(t, res.Body.Bytes(), &body)
	if res.Code != http.StatusOK || len(body.Items) != 1 || body.Items[0].State != "ready" {
		t.Fatalf("MCP status response = %d %s", res.Code, res.Body.String())
	}
}
