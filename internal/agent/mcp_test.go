package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"voice-agent-system/internal/branding"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/sandbox"
)

func TestReActContinuesWithHealthyMCPWhenOfflineNPXPackageIsMissing(t *testing.T) {
	const helper = "MCP_OFFLINE_TEST_HELPER"
	if os.Getenv(helper) == "1" {
		mcpHelperProcess()
		return
	}
	t.Setenv("HOME", t.TempDir())
	model := &scriptedLLM{responses: [][]provider.LLMEvent{{{Delta: "answer"}}}}
	runtime := NewReActRuntime(model, nil, 2)
	runtime.SetSandboxPolicy(provider.SandboxPolicy{Enabled: true, Network: "none"})
	defer runtime.MCPManager().CloseAll()

	offline := provider.MCPServerConfig{Name: "missing", Command: "npx", Args: []string{"example-fixture@latest"}}
	_, _, err := startMCPClient(context.Background(), offline, 0, sandbox.New(sandbox.Config{
		Enabled: true, Network: "none", FailClosed: true,
	}))
	if err == nil || !strings.Contains(err.Error(), "package is not cached and sandbox network is disabled") {
		t.Fatalf("offline launch = %v, want a cache error before spawning a process", err)
	}
	servers := []provider.MCPServerConfig{
		offline,
		{Name: "healthy", Command: os.Args[0], Args: []string{"-test.run=TestReActContinuesWithHealthyMCPWhenOfflineNPXPackageIsMissing", "--"}, Env: map[string]string{helper: "1"}},
	}
	manager := runtime.MCPManager()
	manager.Configure("fixture", servers, "none", provider.FileAccessPolicy{})
	waitMCPStatus(t, manager, "fixture", servers, "none", 0, "unavailable")
	waitMCPStatus(t, manager, "fixture", servers, "none", 1, "ready")
	events, err := runtime.Run(context.Background(), provider.AgentRequest{Prompt: "hello", MCPKey: "fixture", MCPServers: servers})
	if err != nil {
		t.Fatal(err)
	}
	var answer bool
	for event := range events {
		if event.Err != nil {
			t.Fatal(event.Err)
		}
		answer = answer || event.Delta == "answer"
	}
	if !answer || len(model.requests) != 1 || !strings.Contains(model.requests[0].SystemPrompt, "mcp__healthy__echo") {
		t.Fatalf("answer = %v, model requests = %#v", answer, model.requests)
	}
}

func TestMCPStdioDiscoveryAndCall(t *testing.T) {
	if os.Getenv("AGENT_X_MCP_HELPER") == "1" {
		mcpHelperProcess()
		return
	}
	registry, cleanup, err := NewMCPToolRegistry(context.Background(), []provider.MCPServerConfig{{
		Name:    "fixture",
		Command: os.Args[0],
		Args:    []string{"-test.run=TestMCPStdioDiscoveryAndCall", "--"},
		Env:     map[string]string{"AGENT_X_MCP_HELPER": "1"},
	}})
	if err != nil {
		t.Fatalf("start MCP server: %v", err)
	}
	defer cleanup()
	definitions := registry.Definitions()
	if len(definitions) != 1 || definitions[0].Name != "mcp__fixture__echo" {
		t.Fatalf("definitions = %+v", definitions)
	}
	result, err := registry.Execute(context.Background(), "mcp__fixture__echo", json.RawMessage(`{"text":"hello"}`))
	if err != nil {
		t.Fatalf("execute MCP tool: %v", err)
	}
	if result != "echo: hello" {
		t.Fatalf("result = %q", result)
	}
}

func TestMCPManagerKeepsStdioProcessAcrossTurns(t *testing.T) {
	if os.Getenv("AGENT_X_MCP_HELPER") == "1" {
		mcpHelperProcess()
		return
	}
	manager := NewMCPManager()
	defer manager.CloseAll()
	servers := []provider.MCPServerConfig{{
		Name:    "fixture",
		Command: os.Args[0],
		Args:    []string{"-test.run=TestMCPManagerKeepsStdioProcessAcrossTurns", "--"},
		Env:     map[string]string{"AGENT_X_MCP_HELPER": "1"},
	}}
	manager.Configure("fixture", servers, "none", provider.FileAccessPolicy{})
	waitMCPStatus(t, manager, "fixture", servers, "none", 0, "ready")
	tools := manager.ReadyTools("fixture", "", servers, "none", provider.FileAccessPolicy{})
	manager.Configure("fixture", servers, "none", provider.FileAccessPolicy{})
	again := manager.ReadyTools("fixture", "", servers, "none", provider.FileAccessPolicy{})
	if len(tools) != 1 || len(again) != 1 || tools[0].(mcpTool).client != again[0].(mcpTool).client {
		t.Fatal("unchanged configuration should retain its connection")
	}
	registry := NewToolRegistry(again...)

	result, err := registry.Execute(context.Background(), "mcp__fixture__echo", json.RawMessage(`{"text":"after-cancel"}`))
	if err != nil {
		t.Fatalf("execute MCP tool after configuration reconciliation: %v", err)
	}
	if result != "echo: after-cancel" {
		t.Fatalf("result = %q", result)
	}
}

func TestDisabledMCPIsNotStartedOrDiscovered(t *testing.T) {
	disabled := false
	registry, cleanup, err := NewMCPToolRegistry(context.Background(), []provider.MCPServerConfig{{
		Name: "disabled", Enabled: &disabled, Command: "command-that-must-not-start",
	}})
	if err != nil {
		t.Fatalf("disabled MCP returned error: %v", err)
	}
	defer cleanup()
	if definitions := registry.Definitions(); len(definitions) != 0 {
		t.Fatalf("disabled MCP definitions = %+v, want none", definitions)
	}
}

func TestMCPNPMProcessEnvironmentUsesIsolatedCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("NPM_CONFIG_CACHE", filepath.Join(home, "shared-cache"))

	env, cacheDir, err := prepareMCPProcessEnv(provider.MCPServerConfig{
		Name:    "chrome-devtools",
		Command: "npx",
		Args:    []string{"-y", "chrome-devtools-mcp@latest"},
		Env:     map[string]string{"MCP_FIXTURE": "yes"},
	})
	if err != nil {
		t.Fatalf("prepare MCP environment: %v", err)
	}
	if cacheDir == "" {
		t.Fatal("npx environment did not receive an isolated cache directory")
	}
	expectedRoot := filepath.Join(home, branding.HomeDirectory(), "mcp", "npm-cache")
	if filepath.Dir(cacheDir) != expectedRoot {
		t.Fatalf("cacheDir = %q, want directly below %q", cacheDir, expectedRoot)
	}
	if _, err := os.Stat(cacheDir); err != nil {
		t.Fatalf("cache directory was not created: %v", err)
	}
	if got := environmentValue(env, "NPM_CONFIG_CACHE"); got != cacheDir {
		t.Fatalf("NPM_CONFIG_CACHE = %q, want %q", got, cacheDir)
	}
	if got := environmentValue(env, "MCP_FIXTURE"); got != "yes" {
		t.Fatalf("MCP_FIXTURE = %q, want yes", got)
	}
}

func TestNormalizedMCPCommandArgsAddsNPXYesFlag(t *testing.T) {
	if got := normalizedMCPCommandArgs("npx", []string{"@playwright/mcp@latest"}); !slicesEqual(got, []string{"-y", "@playwright/mcp@latest"}) {
		t.Fatalf("npx args = %#v", got)
	}
	if got := normalizedMCPCommandArgs("npx", []string{"-y", "chrome-devtools-mcp@latest"}); !slicesEqual(got, []string{"-y", "chrome-devtools-mcp@latest"}) {
		t.Fatalf("npx args with -y = %#v", got)
	}
	if got := normalizedMCPCommandArgs("npx", []string{"--yes", "chrome-devtools-mcp@latest"}); !slicesEqual(got, []string{"--yes", "chrome-devtools-mcp@latest"}) {
		t.Fatalf("npx args with --yes = %#v", got)
	}
	if got := normalizedMCPCommandArgs("npx", []string{"--no", "package"}); !slicesEqual(got, []string{"--no", "package"}) {
		t.Fatalf("npx args with explicit --no = %#v", got)
	}
	if got := normalizedMCPCommandArgs("node", []string{"server.js"}); !slicesEqual(got, []string{"server.js"}) {
		t.Fatalf("node args = %#v", got)
	}
}

func TestCachedNPXCommandUsesInstalledPackageEntrypoint(t *testing.T) {
	cacheDir := t.TempDir()
	packageDir := filepath.Join(cacheDir, "_npx", "fixture", "node_modules", "example-mcp")
	entrypoint := filepath.Join(packageDir, "dist", "index.js")
	if err := os.MkdirAll(filepath.Dir(entrypoint), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entrypoint, []byte("#!/usr/bin/env node\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packageDir, "package.json"), []byte(`{"bin":"dist/index.js"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	command, args, ok := cachedNPXCommand(cacheDir, "npx", []string{"-y", "example-mcp@latest", "--stdio"})
	if !ok {
		t.Fatal("cached npx command was not resolved")
	}
	if command != "node" {
		t.Fatalf("command = %q, want node", command)
	}
	if !slicesEqual(args, []string{entrypoint, "--stdio"}) {
		t.Fatalf("args = %#v", args)
	}
}

func slicesEqual(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func TestMCPProcessEnvironmentLeavesNonNPMCommandsUnchanged(t *testing.T) {
	env, cacheDir, err := prepareMCPProcessEnv(provider.MCPServerConfig{
		Command: "node",
		Env:     map[string]string{"MCP_FIXTURE": "yes"},
	})
	if err != nil {
		t.Fatalf("prepare MCP environment: %v", err)
	}
	if cacheDir != "" {
		t.Fatalf("cacheDir = %q, want empty", cacheDir)
	}
	if got := environmentValue(env, "MCP_FIXTURE"); got != "yes" {
		t.Fatalf("MCP_FIXTURE = %q, want yes", got)
	}
}

func environmentValue(env []string, key string) string {
	for _, item := range env {
		name, value, ok := strings.Cut(item, "=")
		if ok && strings.EqualFold(name, key) {
			return value
		}
	}
	return ""
}

func TestMCPToolDefinitionNameIsProviderCompatible(t *testing.T) {
	used := map[string]struct{}{}
	tests := []struct {
		server string
		remote string
		want   string
	}{
		{server: "fixture", remote: "echo", want: "mcp__fixture__echo"},
		{server: "Chrome DevTools", remote: "page.navigate:main", want: "mcp__Chrome_DevTools__page_navigate_main"},
		{server: "中文 server", remote: "工具/列表", want: "mcp__server__tool"},
	}
	for _, test := range tests {
		got := mcpToolDefinitionName(test.server, test.remote, used)
		if got != test.want {
			t.Fatalf("mcpToolDefinitionName(%q, %q) = %q, want %q", test.server, test.remote, got, test.want)
		}
		for _, char := range got {
			if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '_' || char == '-') {
				t.Fatalf("tool name %q contains provider-incompatible character %q", got, char)
			}
		}
		if len(got) > mcpToolNameMaxLength {
			t.Fatalf("tool name %q has length %d, want <= %d", got, len(got), mcpToolNameMaxLength)
		}
	}
}

func TestMCPToolDefinitionNameDisambiguatesCollisions(t *testing.T) {
	used := map[string]struct{}{}
	first := mcpToolDefinitionName("fixture", "foo.bar", used)
	second := mcpToolDefinitionName("fixture", "foo/bar", used)
	if first == second {
		t.Fatalf("normalized MCP tool names collided: %q", first)
	}
	if second == "mcp__fixture__foo_bar" {
		t.Fatalf("collision should receive a stable suffix: %q", second)
	}
}

func TestMCPStreamableHTTPDiscoveryAndCall(t *testing.T) {
	var session string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			if r.Header.Get("Mcp-Session-Id") != session {
				t.Errorf("DELETE session = %q, want %q", r.Header.Get("Mcp-Session-Id"), session)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var request struct {
			ID     int64           `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		if request.Method == "initialize" {
			session = "fixture-session"
			w.Header().Set("Mcp-Session-Id", session)
		}
		if request.Method == "notifications/initialized" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch request.Method {
		case "initialize":
			_, _ = os.Stdout.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/tools/list_changed"}` + "\n"))
			result = map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}, "serverInfo": map[string]string{"name": "fixture", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "echo", "description": "Echo text", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"text": map[string]string{"type": "string"}}}}}}
		case "tools/call":
			var params struct {
				Arguments struct {
					Text string `json:"text"`
				} `json:"arguments"`
			}
			_ = json.Unmarshal(request.Params, &params)
			result = map[string]any{"content": []any{map[string]string{"type": "text", "text": "echo: " + params.Arguments.Text}}}
		default:
			result = map[string]any{}
		}
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
		if request.Method == "tools/call" {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: message\ndata: " + string(body) + "\n\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer server.Close()

	registry, cleanup, err := NewMCPToolRegistry(context.Background(), []provider.MCPServerConfig{
		{Name: "http_fixture", Transport: "streamable_http", URL: server.URL, Headers: map[string]string{"X-Fixture": "yes"}},
	})
	if err != nil {
		t.Fatalf("start HTTP MCP server: %v", err)
	}
	defer cleanup()
	if len(registry.Definitions()) != 1 || registry.Definitions()[0].Name != "mcp__http_fixture__echo" {
		t.Fatalf("definitions = %+v", registry.Definitions())
	}
	result, err := registry.Execute(context.Background(), "mcp__http_fixture__echo", json.RawMessage(`{"text":"hello"}`))
	if err != nil {
		t.Fatalf("execute HTTP MCP tool: %v", err)
	}
	if result != "echo: hello" {
		t.Fatalf("result = %q", result)
	}
}

func mcpHelperProcess() {
	scanner := bufio.NewScanner(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		var request struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      int64           `json:"id"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params"`
		}
		if json.Unmarshal(scanner.Bytes(), &request) != nil || request.ID == 0 {
			continue
		}
		var result any
		switch request.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}, "serverInfo": map[string]string{"name": "fixture", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "echo", "description": "Echo text", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"text": map[string]string{"type": "string"}}}}}}
		case "tools/call":
			var params struct {
				Arguments struct {
					Text string `json:"text"`
				} `json:"arguments"`
			}
			_ = json.Unmarshal(request.Params, &params)
			result = map[string]any{"content": []any{map[string]string{"type": "text", "text": fmt.Sprintf("echo: %s", params.Arguments.Text)}}}
		default:
			result = map[string]any{}
		}
		_ = encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
	}
}

// A server configured as `/usr/bin/env PATH=… npx pkg` must be recognised as
// an npx server, so the cases follow what the real env(1) does.
func TestUnwrapEnvCommandFindsTheCommandEnvRuns(t *testing.T) {
	tests := []struct {
		name       string
		command    string
		args       []string
		wantPrefix []string
		want       string
		wantRest   []string
		wantOK     bool
	}{
		{
			name: "not env: returned unchanged", command: "npx", args: []string{"-y", "pkg"},
			want: "npx", wantRest: []string{"-y", "pkg"}, wantOK: true,
		},
		{
			name: "absolute env path", command: "/usr/bin/env", args: []string{"npx", "pkg"},
			want: "npx", wantRest: []string{"pkg"}, wantOK: true,
		},
		{
			name: "a PATH assignment, the form used to pick a Node", command: "/usr/bin/env", args: []string{"PATH=/opt/node/bin:/usr/bin", "npx", "-y", "pkg", "--stdio"},
			wantPrefix: []string{"PATH=/opt/node/bin:/usr/bin"}, want: "npx", wantRest: []string{"-y", "pkg", "--stdio"}, wantOK: true,
		},
		{
			name: "several assignments", command: "env", args: []string{"A=1", "B=2", "npx", "pkg"},
			wantPrefix: []string{"A=1", "B=2"}, want: "npx", wantRest: []string{"pkg"}, wantOK: true,
		},
		{
			name: "-i ignores the inherited environment", command: "env", args: []string{"-i", "PATH=/usr/bin", "npx", "pkg"},
			wantPrefix: []string{"-i", "PATH=/usr/bin"}, want: "npx", wantRest: []string{"pkg"}, wantOK: true,
		},
		{
			name: "-u NAME takes the next word", command: "env", args: []string{"-u", "FOO", "npx", "pkg"},
			wantPrefix: []string{"-u", "FOO"}, want: "npx", wantRest: []string{"pkg"}, wantOK: true,
		},
		{
			name: "-uNAME carries its value", command: "env", args: []string{"-uFOO", "npx", "pkg"},
			wantPrefix: []string{"-uFOO"}, want: "npx", wantRest: []string{"pkg"}, wantOK: true,
		},
		{
			name: "-C dir takes the next word", command: "env", args: []string{"-C", "/tmp", "npx", "pkg"},
			wantPrefix: []string{"-C", "/tmp"}, want: "npx", wantRest: []string{"pkg"}, wantOK: true,
		},
		{
			name: "--chdir=dir carries its value", command: "env", args: []string{"--chdir=/tmp", "npx", "pkg"},
			wantPrefix: []string{"--chdir=/tmp"}, want: "npx", wantRest: []string{"pkg"}, wantOK: true,
		},
		{
			// The string after -S is expanded, so it is no longer part of the prefix.
			name: "-S splits the next word", command: "env", args: []string{"-S", "PATH=/usr/bin npx -y pkg"},
			wantPrefix: []string{"PATH=/usr/bin"}, want: "npx", wantRest: []string{"-y", "pkg"}, wantOK: true,
		},
		{
			name: "a lone dash keeps reading assignments", command: "env", args: []string{"-", "PATH=/usr/bin", "npx", "pkg"},
			wantPrefix: []string{"-", "PATH=/usr/bin"}, want: "npx", wantRest: []string{"pkg"}, wantOK: true,
		},
		{
			name: "after a lone dash an option-looking word is the command", command: "env", args: []string{"-", "-weird-command", "arg"},
			wantPrefix: []string{"-"}, want: "-weird-command", wantRest: []string{"arg"}, wantOK: true,
		},
		{
			name: "a non-npx command is found too", command: "/usr/bin/env", args: []string{"PATH=/usr/bin", "node", "server.js"},
			wantPrefix: []string{"PATH=/usr/bin"}, want: "node", wantRest: []string{"server.js"}, wantOK: true,
		},
		{
			name: "env with nothing to run", command: "env", args: []string{"PATH=/usr/bin"},
			wantOK: false,
		},
		{
			name: "env -S with nothing to split", command: "env", args: []string{"-S", "   "},
			wantOK: false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			prefix, got, rest, ok := unwrapEnvCommand(test.command, test.args)
			if ok != test.wantOK {
				t.Fatalf("ok = %v, want %v", ok, test.wantOK)
			}
			if got != test.want {
				t.Fatalf("command = %q, want %q", got, test.want)
			}
			if !slicesEqual(rest, test.wantRest) {
				t.Fatalf("args = %#v, want %#v", rest, test.wantRest)
			}
			if !slicesEqual(prefix, test.wantPrefix) {
				t.Fatalf("prefix = %#v, want %#v", prefix, test.wantPrefix)
			}
		})
	}
}

// Putting the prefix back must give exactly the words env is given: prefix,
// then the command, then its arguments.
func TestUnwrapEnvCommandPrefixRebuildsTheOriginalWords(t *testing.T) {
	args := []string{"-i", "PATH=/opt/node/bin", "npx", "-y", "pkg", "--stdio"}
	prefix, command, rest, ok := unwrapEnvCommand("/usr/bin/env", args)
	if !ok {
		t.Fatal("env is given a command")
	}
	if rebuilt := append(append(append([]string(nil), prefix...), command), rest...); !slicesEqual(rebuilt, args) {
		t.Fatalf("rebuilt words = %#v, want the original %#v", rebuilt, args)
	}
}

// The real env(1) is the reference: for each case the word the function reports
// must be the one env actually tries to execute.
func TestUnwrapEnvCommandAgreesWithTheRealEnvCommand(t *testing.T) {
	// Each case is the part of an env command line between "env" and "npx pkg".
	prefixes := [][]string{
		{"PATH=/nonexistent"},
		{"-i", "PATH=/nonexistent"},
		{"-u", "FOO", "PATH=/nonexistent"},
		{"-uFOO", "PATH=/nonexistent"},
		{"-C", "/tmp", "PATH=/nonexistent"},
		{"--chdir=/tmp", "PATH=/nonexistent"},
		{"-S", "PATH=/nonexistent npx pkg"},
		{"-", "PATH=/nonexistent"},
	}
	for _, prefix := range prefixes {
		args := append(append([]string(nil), prefix...), "npx", "pkg")
		_, command, _, ok := unwrapEnvCommand("/usr/bin/env", args)
		if !ok || command != "npx" {
			t.Fatalf("%v: reported command %q, want npx", args, command)
		}
		// env runs the command it finds. With no such directory on PATH it
		// fails by naming the command, which proves which word it took.
		output, err := exec.Command("/usr/bin/env", args...).CombinedOutput()
		if err == nil {
			t.Fatalf("%v: env unexpectedly succeeded: %s", args, output)
		}
		if !strings.Contains(string(output), "npx") {
			t.Fatalf("%v: real env did not try to run npx: %s", args, output)
		}
	}
}

// `/usr/bin/env PATH=… npx pkg` must get the isolated npm cache the sandbox
// makes writable. Judged by its first word it looks like `env`, and npm then
// writes to its default cache, which is read-only inside the sandbox (EROFS).
func TestMCPEnvNPXProcessEnvironmentUsesIsolatedCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("NPM_CONFIG_CACHE", filepath.Join(home, "shared-cache"))

	config := provider.MCPServerConfig{
		Name:    "mongodb_of_production",
		Command: "/usr/bin/env",
		Args: []string{
			"PATH=/opt/node-v22/bin:/usr/local/bin", "npx", "mongodb-mcp-server@1.12.0",
			"--transport", "stdio", "--loggers", "stderr", "--readOnly",
		},
		Env: map[string]string{"MDB_MCP_CONNECTION_STRING": "mongodb://user:pass@host/?authSource=admin"},
	}
	env, cacheDir, err := prepareMCPProcessEnv(config)
	if err != nil {
		t.Fatalf("prepare MCP environment: %v", err)
	}
	if cacheDir == "" {
		t.Fatal("an npx server started through env did not receive an isolated cache directory")
	}
	if got := environmentValue(env, "NPM_CONFIG_CACHE"); got != cacheDir {
		t.Fatalf("NPM_CONFIG_CACHE = %q, want %q", got, cacheDir)
	}
	if _, err := os.Stat(cacheDir); err != nil {
		t.Fatalf("cache directory was not created: %v", err)
	}
	// A plain `env` that runs something else must not be given an npm cache.
	other, otherCache, err := prepareMCPProcessEnv(provider.MCPServerConfig{
		Name: "plain", Command: "/usr/bin/env", Args: []string{"PATH=/usr/bin", "node", "server.js"},
	})
	if err != nil {
		t.Fatalf("prepare plain environment: %v", err)
	}
	if otherCache != "" || environmentValue(other, "NPM_CONFIG_CACHE") != filepath.Join(home, "shared-cache") {
		t.Fatalf("a non-npm command through env must keep the inherited cache: cacheDir=%q", otherCache)
	}
}

// Once the package is downloaded, the server must start from the cached
// entrypoint, and the PATH assignment in front must still apply to it.
func TestMCPEnvNPXReusesCachedPackageAndKeepsThePrefix(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	config := provider.MCPServerConfig{
		Name:    "mongodb_of_production",
		Command: "/usr/bin/env",
		Args:    []string{"PATH=/opt/node-v22/bin", "npx", "mongodb-mcp-server@1.12.0", "--transport", "stdio", "--readOnly"},
	}
	_, cacheDir, err := prepareMCPProcessEnv(config)
	if err != nil || cacheDir == "" {
		t.Fatalf("no cache directory for an npx server started through env: %v", err)
	}
	// Install the package the way npx leaves it.
	packageDir := filepath.Join(cacheDir, "_npx", "abc", "node_modules", "mongodb-mcp-server")
	entrypoint := filepath.Join(packageDir, "dist", "index.js")
	if err := os.MkdirAll(filepath.Dir(entrypoint), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entrypoint, []byte("#!/usr/bin/env node\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packageDir, "package.json"), []byte(`{"bin":"dist/index.js"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	prefix, command, commandArgs, ok := unwrapEnvCommand(config.Command, config.Args)
	if !ok {
		t.Fatal("env is given a command")
	}
	cachedCommand, cachedArgs, found := cachedNPXCommand(cacheDir, command, normalizedMCPCommandArgs(command, commandArgs))
	if !found {
		t.Fatal("the downloaded package was not reused for an npx server started through env")
	}
	// This is how startMCPClient puts the command back together.
	rebuilt := append(append(append([]string(nil), prefix...), cachedCommand), cachedArgs...)
	want := []string{"PATH=/opt/node-v22/bin", "node", entrypoint, "--transport", "stdio", "--readOnly"}
	if !slicesEqual(rebuilt, want) {
		t.Fatalf("command words = %#v, want %#v", rebuilt, want)
	}
}

// Before a package is downloaded, the confirmation flag is added to npx, not
// to env, which does not know it.
func TestMCPEnvNPXAddsTheConfirmationFlagAfterNpx(t *testing.T) {
	_, command, commandArgs, ok := unwrapEnvCommand("/usr/bin/env", []string{"PATH=/opt/node/bin", "npx", "mongodb-mcp-server@1.12.0"})
	if !ok || command != "npx" {
		t.Fatalf("command = %q, want npx", command)
	}
	if got := normalizedMCPCommandArgs(command, commandArgs); !slicesEqual(got, []string{"-y", "mongodb-mcp-server@1.12.0"}) {
		t.Fatalf("npx args = %#v", got)
	}
}

// Only a server that has to download its package gets the long handshake
// bound. A server that is already on disk must keep failing fast when it hangs.
func TestMCPInitializeTimeoutDependsOnWhetherTheServerInstalls(t *testing.T) {
	if got := mcpInitializeTimeoutFor(&mcpClient{}); got != mcpInitializeTimeout {
		t.Fatalf("timeout for a server that is already installed = %v, want %v", got, mcpInitializeTimeout)
	}
	if got := mcpInitializeTimeoutFor(nil); got != mcpInitializeTimeout {
		t.Fatalf("timeout for a nil client = %v, want %v", got, mcpInitializeTimeout)
	}
	if got := mcpInitializeTimeoutFor(&mcpClient{installs: true}); got != mcpInstallTimeout {
		t.Fatalf("timeout for a server that installs its package = %v, want %v", got, mcpInstallTimeout)
	}
	// The install bound has to be long enough for a large package: a real first
	// install of mongodb-mcp-server (about 600 MB) took 2m24s.
	if mcpInstallTimeout < 5*time.Minute {
		t.Fatalf("mcpInstallTimeout = %v, want at least 5m", mcpInstallTimeout)
	}
}

// An npx server whose package is not on disk installs it; the same server with
// the package present does not. This is what selects the handshake timeout.
func TestMCPClientMarksOnlyADownloadingNPXServerAsInstalling(t *testing.T) {
	if got := mcpInitializeTimeoutFor(&mcpClient{}); got != mcpInitializeTimeout {
		t.Fatalf("a server started from an installed package must use the short bound, got %v", got)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	config := provider.MCPServerConfig{
		Name:    "through-env",
		Command: "/usr/bin/env",
		Args:    []string{"PATH=/opt/node/bin", "npx", "example-mcp@latest", "--stdio"},
	}
	_, cacheDir, err := prepareMCPProcessEnv(config)
	if err != nil || cacheDir == "" {
		t.Fatalf("no cache directory: %v", err)
	}
	_, command, commandArgs, ok := unwrapEnvCommand(config.Command, config.Args)
	if !ok {
		t.Fatal("env is given a command")
	}
	if !mcpCommandIsNPX(command) {
		t.Fatalf("command = %q, want npx", command)
	}
	if _, _, found := cachedNPXCommand(cacheDir, command, normalizedMCPCommandArgs(command, commandArgs)); found {
		t.Fatal("nothing is installed yet, so the package must not be reported as cached")
	}
}
