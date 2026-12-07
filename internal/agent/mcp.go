package agent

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
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"voice-agent-system/internal/branding"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/sandbox"
)

const (
	// mcpInitializeTimeout bounds starting a server whose package is already
	// on disk and completing the handshake. Keep this separate from normal
	// tool-call timeouts.
	mcpInitializeTimeout = 60 * time.Second
	// mcpInstallTimeout bounds a server that is started through npx before its
	// package has been downloaded, so the handshake also waits for the install.
	// Large packages take minutes: mongodb-mcp-server downloads about 600 MB
	// and took 2m24s on a first install. It is an upper bound, not a wait: the
	// handshake completes as soon as the server is up.
	mcpInstallTimeout    = 10 * time.Minute
	mcpToolListTimeout   = 30 * time.Second
	mcpToolCallTimeout   = 60 * time.Second
	mcpToolNameMaxLength = 64
)

// NewMCPToolRegistry starts the configured stdio MCP servers and exposes their
// tools through the same registry used by ReAct. The returned cleanup function
// must be called when the Agent run finishes.
func NewMCPToolRegistry(ctx context.Context, servers []provider.MCPServerConfig) (*ToolRegistry, func(), error) {
	return NewMCPToolRegistryWithSandbox(ctx, servers, sandbox.Disabled())
}

func NewMCPToolRegistryWithSandbox(ctx context.Context, servers []provider.MCPServerConfig, executor *sandbox.Executor) (*ToolRegistry, func(), error) {
	tools := make([]Tool, 0)
	clients := make([]*mcpClient, 0, len(servers))
	cleanup := func() {
		for _, client := range clients {
			_ = client.close()
		}
	}
	for index, config := range servers {
		if !config.IsEnabled() {
			log.Printf("mcp server disabled name=%q", config.Name)
			continue
		}
		if err := ctx.Err(); err != nil {
			cleanup()
			return nil, func() {}, err
		}
		client, discovered, err := startMCPClient(ctx, config, index, executor)
		if err != nil {
			cleanup()
			return nil, func() {}, err
		}
		clients = append(clients, client)
		for _, tool := range discovered {
			tools = append(tools, tool)
		}
	}
	return NewToolRegistry(tools...), cleanup, nil
}

type mcpClient struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	stderr *mcpStderrBuffer
	// installs is set when this process downloads its package through npx
	// before the server starts, which makes the first handshake slow.
	installs    bool
	httpClient  *http.Client
	endpoint    string
	headers     map[string]string
	label       string
	sessionID   atomic.Pointer[string]
	mu          sync.Mutex
	closed      sync.Once
	unavailable chan error
}

type mcpTool struct {
	client     *mcpClient
	remoteName string
	definition provider.ToolDefinition
}

func (t mcpTool) Definition() provider.ToolDefinition { return t.definition }

func (t mcpTool) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, mcpToolCallTimeout)
	defer cancel()
	var result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text,omitempty"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	params := map[string]any{
		"name":      t.remoteName,
		"arguments": json.RawMessage(arguments),
	}
	log.Printf("mcp tools/call start server=%s tool=%s", t.client.label, t.remoteName)
	if err := t.client.call(callCtx, "tools/call", params, &result); err != nil {
		log.Printf("mcp tools/call failed server=%s tool=%s err=%v", t.client.label, t.remoteName, err)
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, os.ErrClosed) || errors.Is(err, syscall.EPIPE) {
			select {
			case t.client.unavailable <- errors.New("MCP connection closed."):
			default:
			}
		}
		return "", err
	}
	log.Printf("mcp tools/call complete server=%s tool=%s", t.client.label, t.remoteName)
	parts := make([]string, 0, len(result.Content))
	for _, item := range result.Content {
		if item.Text != "" {
			parts = append(parts, item.Text)
		}
	}
	content := strings.Join(parts, "\n")
	if result.IsError {
		return content, errors.New(content)
	}
	return content, nil
}

func startMCPClient(ctx context.Context, config provider.MCPServerConfig, index int, executor *sandbox.Executor) (*mcpClient, []Tool, error) {
	if strings.EqualFold(strings.TrimSpace(config.Transport), "streamable_http") || strings.TrimSpace(config.URL) != "" {
		return startHTTPMCPClient(ctx, config, index)
	}
	if strings.TrimSpace(config.Command) == "" {
		return nil, nil, fmt.Errorf("mcp server %q: command is required", mcpLabel(config, index))
	}
	log.Printf("mcp stdio start server=%q command=%q", config.Name, config.Command)
	// MCP and shell commands share the executor's network policy. This keeps
	// the user-facing sandbox setting authoritative for every local process.
	network := executor.Network()
	env, npmCacheDir, err := prepareMCPProcessEnv(config)
	if err != nil {
		return nil, nil, fmt.Errorf("mcp server %q: prepare environment: %w", config.Name, err)
	}
	// Look through an `env` prefix to what actually runs, so that
	// `/usr/bin/env PATH=… npx pkg` is treated as the npx server it is.
	prefix, command, commandArgs, ok := unwrapEnvCommand(config.Command, config.Args)
	if !ok {
		return nil, nil, fmt.Errorf("mcp server %q: command %q is given no command to run", config.Name, config.Command)
	}
	// The prefix stays in front of whatever is run: it is how a configuration
	// selects a Node installation through PATH=….
	var args []string
	// Only a server started through npx without its package on disk installs
	// anything; its first handshake has to wait for the download.
	installs := false
	if cachedCommand, cachedArgs, found := cachedNPXCommand(npmCacheDir, command, normalizedMCPCommandArgs(command, commandArgs)); found {
		log.Printf("mcp stdio reuse cached npx package server=%q command=%q", config.Name, cachedCommand)
		command, args = cachedCommand, cachedArgs
	} else {
		installs = mcpCommandIsNPX(command)
		if installs {
			log.Printf("mcp stdio install npx package server=%q package=%q", config.Name, npxPackageNameOf(normalizedMCPCommandArgs(command, commandArgs)))
			if executor.Enabled() && network == "none" {
				return nil, nil, fmt.Errorf("mcp server %q: package is not cached and sandbox network is disabled", config.Name)
			}
		}
		args = normalizedMCPCommandArgs(command, commandArgs)
	}
	if len(prefix) > 0 {
		command, args = config.Command, append(append([]string(nil), prefix...), append([]string{command}, args...)...)
	}
	// MCPManager may reuse this process across multiple Agent turns. The
	// request context still bounds initialize/tool calls, but must not own the
	// child process or it will be killed when the current turn completes.
	cmd, err := executor.CommandWithNetwork(context.Background(), config.CWD, env, network, command, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("mcp server %q: sandbox command: %w", config.Name, err)
	}
	configureMCPProcess(cmd)
	if strings.TrimSpace(config.CWD) != "" {
		cmd.Dir = config.CWD
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, fmt.Errorf("mcp server %q: create stdin: %w", config.Name, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, nil, fmt.Errorf("mcp server %q: create stdout: %w", config.Name, err)
	}
	stderr := &mcpStderrBuffer{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, nil, fmt.Errorf("mcp server %q: start: %w", config.Name, err)
	}
	client := &mcpClient{cmd: cmd, stdin: stdin, stdout: bufio.NewReader(stdout), stderr: stderr, label: mcpLabel(config, index), installs: installs, unavailable: make(chan error, 1)}
	return initializeMCPClient(ctx, client, config, index)
}

func prepareMCPProcessEnv(config provider.MCPServerConfig) ([]string, string, error) {
	env := append([]string(nil), os.Environ()...)
	if os.Getenv("VSCODE_INSPECTOR_OPTIONS") != "" {
		// 终端自动附加调试器会影响 MCP 握手。显式配置的环境变量仍可覆盖。
		env = setMCPEnvironmentValue(env, "VSCODE_INSPECTOR_OPTIONS", "")
		if strings.Contains(os.Getenv("NODE_OPTIONS"), "bootloader.js") {
			env = setMCPEnvironmentValue(env, "NODE_OPTIONS", "")
		}
	}
	for key, value := range config.Env {
		env = setMCPEnvironmentValue(env, key, value)
	}
	// Judge by what is run rather than by the first word, so that
	// `/usr/bin/env PATH=… npx pkg` gets the same cache as `npx pkg`.
	_, command, _, ok := unwrapEnvCommand(config.Command, config.Args)
	if !ok || !mcpCommandUsesNPMCache(command) {
		return env, "", nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return nil, "", err
	}
	identity, err := json.Marshal(struct {
		Command string
		Args    []string
		CWD     string
		Env     map[string]string
	}{
		Command: config.Command,
		Args:    normalizedMCPCommandArgs(config.Command, config.Args),
		CWD:     config.CWD,
		Env:     config.Env,
	})
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(identity)
	cacheKey := fmt.Sprintf("%x", sum[:8])
	cacheDir := filepath.Join(home, branding.HomeDirectory(), "mcp", "npm-cache", cacheKey)
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return nil, "", err
	}
	env = setMCPEnvironmentValue(env, "NPM_CONFIG_CACHE", cacheDir)
	return env, cacheDir, nil
}

// unwrapEnvCommand looks through an `env` prefix to the command it runs.
//
// A server may be configured as `/usr/bin/env PATH=… npx pkg`, which is how a
// configuration selects a Node installation for npx. Judging the command by
// its first word would then see `env`: the server would miss the npm cache the
// sandbox makes writable, and never reuse the package it already downloaded.
//
// prefix is everything env is given before the command it runs, such as its
// options and VAR=VALUE assignments. It is empty when the command is not env.
// The prefix can be put back in front of a replacement command, which keeps
// an assignment such as PATH=… in effect.
//
// ok is false when env is given nothing to run; it then only prints the
// environment.
func unwrapEnvCommand(command string, args []string) (prefix []string, executed string, rest []string, ok bool) {
	command = strings.TrimSpace(command)
	if !mcpCommandIsEnv(command) {
		return nil, command, append([]string(nil), args...), true
	}
	// Work on the words after "-S" has been expanded, so that the prefix and
	// the command come from one consistent list.
	words := append([]string(nil), args...)
	// env reads its own options only until the first assignment or command.
	optionsEnded := false
	for cursor := 0; cursor < len(words); {
		argument := words[cursor]
		if !optionsEnded && (argument == "-S" || argument == "--split-string") {
			// -S takes the next argument and splits it into several words.
			if cursor+1 >= len(words) {
				return nil, "", nil, false
			}
			fields := strings.Fields(words[cursor+1])
			if len(fields) == 0 {
				return nil, "", nil, false
			}
			words = append(append([]string(nil), words[:cursor]...), append(fields, words[cursor+2:]...)...)
			// "-S" and its string are consumed; the fields are read from here.
			continue
		}
		if strings.Contains(argument, "=") {
			// VAR=VALUE, before and after "-" alike.
			cursor++
			continue
		}
		if optionsEnded {
			// After "-", a word that merely looks like an option is the command.
			return words[:cursor:cursor], argument, append([]string(nil), words[cursor+1:]...), true
		}
		if argument == "-" {
			// "-" ends option processing; assignments are still read.
			optionsEnded = true
			cursor++
			continue
		}
		if argument == "-C" || argument == "--chdir" || argument == "-u" || argument == "--unset" {
			// These take their value as the next word.
			cursor += 2
			continue
		}
		if strings.HasPrefix(argument, "-") {
			// A flag, or an option written as --name=value / -Cdir / -uNAME.
			cursor++
			continue
		}
		return words[:cursor:cursor], argument, append([]string(nil), words[cursor+1:]...), true
	}
	return nil, "", nil, false
}

func mcpCommandIsEnv(command string) bool {
	switch strings.ToLower(filepath.Base(strings.TrimSpace(command))) {
	case "env":
		return true
	default:
		return false
	}
}

func normalizedMCPCommandArgs(command string, args []string) []string {
	normalized := append([]string(nil), args...)
	if !mcpCommandIsNPX(command) || npxConfirmationSpecified(normalized) {
		return normalized
	}
	return append([]string{"-y"}, normalized...)
}

// npxPackageNameOf names the package an npx argument list runs, or "".
func npxPackageNameOf(args []string) string {
	name, index := npxPackageName(args)
	if index < 0 {
		return ""
	}
	return name
}

func mcpCommandUsesNPMCache(command string) bool {
	switch strings.ToLower(filepath.Base(strings.TrimSpace(command))) {
	case "npm", "npm.cmd", "npx", "npx.cmd":
		return true
	default:
		return false
	}
}

func mcpCommandIsNPX(command string) bool {
	switch strings.ToLower(filepath.Base(strings.TrimSpace(command))) {
	case "npx", "npx.cmd":
		return true
	default:
		return false
	}
}

func npxConfirmationSpecified(args []string) bool {
	for _, arg := range args {
		switch strings.ToLower(strings.TrimSpace(arg)) {
		case "-y", "--yes", "--no", "--no-yes":
			return true
		}
		if strings.HasPrefix(arg, "--yes=") || strings.HasPrefix(arg, "--no-yes=") {
			return true
		}
	}
	return false
}

func cachedNPXCommand(cacheDir, command string, args []string) (string, []string, bool) {
	if cacheDir == "" || !mcpCommandIsNPX(command) {
		return "", nil, false
	}
	packageName, packageIndex := npxPackageName(args)
	if packageName == "" || packageIndex < 0 {
		return "", nil, false
	}
	manifestPaths, err := filepath.Glob(filepath.Join(cacheDir, "_npx", "*", "node_modules", packageName, "package.json"))
	if err != nil || len(manifestPaths) == 0 {
		return "", nil, false
	}
	for _, manifestPath := range manifestPaths {
		entrypoint, ok := npxPackageEntrypoint(manifestPath, packageName)
		if !ok {
			continue
		}
		return "node", append([]string{entrypoint}, args[packageIndex+1:]...), true
	}
	return "", nil, false
}

func npxPackageName(args []string) (string, int) {
	for index := 0; index < len(args); index++ {
		value := strings.TrimSpace(args[index])
		if value == "" {
			continue
		}
		switch value {
		case "-y", "--yes", "--no", "--no-yes":
			continue
		case "-p", "--package", "-c", "--call":
			index++
			continue
		}
		if strings.HasPrefix(value, "-") {
			continue
		}
		if at := strings.LastIndex(value, "@"); at > 0 && (value[0] != '@' || at > strings.LastIndex(value, "/")) {
			value = value[:at]
		}
		return value, index
	}
	return "", -1
}

func npxPackageEntrypoint(manifestPath, packageName string) (string, bool) {
	var manifest struct {
		Bin json.RawMessage `json:"bin"`
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil || json.Unmarshal(data, &manifest) != nil || len(manifest.Bin) == 0 {
		return "", false
	}
	var binaryPath string
	if json.Unmarshal(manifest.Bin, &binaryPath) != nil {
		var binaries map[string]string
		if json.Unmarshal(manifest.Bin, &binaries) != nil {
			return "", false
		}
		binaryName := filepath.Base(packageName)
		binaryPath = binaries[binaryName]
		if binaryPath == "" && len(binaries) == 1 {
			for _, value := range binaries {
				binaryPath = value
			}
		}
	}
	if strings.TrimSpace(binaryPath) == "" {
		return "", false
	}
	entrypoint := filepath.Join(filepath.Dir(manifestPath), filepath.Clean(binaryPath))
	if !pathWithin(filepath.Dir(manifestPath), entrypoint) {
		return "", false
	}
	if info, err := os.Stat(entrypoint); err != nil || info.IsDir() {
		return "", false
	}
	return entrypoint, true
}

func pathWithin(root, target string) bool {
	relative, err := filepath.Rel(root, target)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func setMCPEnvironmentValue(env []string, key, value string) []string {
	filtered := make([]string, 0, len(env)+1)
	for _, item := range env {
		name, _, ok := strings.Cut(item, "=")
		if ok && strings.EqualFold(name, key) {
			continue
		}
		filtered = append(filtered, item)
	}
	return append(filtered, key+"="+value)
}

func startHTTPMCPClient(ctx context.Context, config provider.MCPServerConfig, index int) (*mcpClient, []Tool, error) {
	if strings.TrimSpace(config.URL) == "" {
		return nil, nil, fmt.Errorf("mcp server %q: url is required for streamable_http", config.Name)
	}
	client := &mcpClient{httpClient: &http.Client{}, endpoint: strings.TrimSpace(config.URL), headers: config.Headers, label: mcpLabel(config, index), unavailable: make(chan error, 1)}
	return initializeMCPClient(ctx, client, config, index)
}

// mcpInitializeTimeoutFor is how long a server may take to start and complete
// the handshake. A server that downloads its package through npx first can
// take minutes, and only that case gets the longer bound.
func mcpInitializeTimeoutFor(client *mcpClient) time.Duration {
	if client != nil && client.installs {
		return mcpInstallTimeout
	}
	return mcpInitializeTimeout
}

func initializeMCPClient(ctx context.Context, client *mcpClient, config provider.MCPServerConfig, index int) (*mcpClient, []Tool, error) {
	log.Printf("mcp initialize start server=%s transport=%s", client.label, mcpTransport(config))
	initializeCtx, cancel := context.WithTimeout(ctx, mcpInitializeTimeoutFor(client))
	var initialized map[string]any
	if err := client.call(initializeCtx, "initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]string{"name": "agent-workbench", "version": "0.1.0"},
	}, &initialized); err != nil {
		cancel()
		_ = client.close()
		return nil, nil, fmt.Errorf("mcp server %q: initialize: %w", config.Name, err)
	}
	log.Printf("mcp initialize complete server=%s", client.label)
	if err := client.notify(initializeCtx, "notifications/initialized", map[string]any{}); err != nil {
		cancel()
		_ = client.close()
		return nil, nil, fmt.Errorf("mcp server %q: initialized notification: %w", config.Name, err)
	}
	log.Printf("mcp initialized notification sent server=%s", client.label)
	cancel()
	listCtx, listCancel := context.WithTimeout(ctx, mcpToolListTimeout)
	defer listCancel()
	var listed struct {
		Tools []struct {
			Name         string          `json:"name"`
			Description  string          `json:"description"`
			InputSchema  json.RawMessage `json:"inputSchema"`
			OutputSchema json.RawMessage `json:"outputSchema"`
		} `json:"tools"`
	}
	log.Printf("mcp tools/list start server=%s", client.label)
	if err := client.call(listCtx, "tools/list", map[string]any{}, &listed); err != nil {
		_ = client.close()
		return nil, nil, fmt.Errorf("mcp server %q: tools/list: %w", config.Name, err)
	}
	log.Printf("mcp tools/list complete server=%s tools=%d", client.label, len(listed.Tools))
	prefix := strings.TrimSpace(config.Name)
	if prefix == "" {
		prefix = fmt.Sprintf("server_%d", index+1)
	}
	tools := make([]Tool, 0, len(listed.Tools))
	usedNames := make(map[string]struct{}, len(listed.Tools))
	for _, item := range listed.Tools {
		if strings.TrimSpace(item.Name) == "" {
			continue
		}
		schema := item.InputSchema
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		tools = append(tools, mcpTool{client: client, remoteName: item.Name, definition: provider.ToolDefinition{
			Name:         mcpToolDefinitionName(prefix, item.Name, usedNames),
			Description:  item.Description,
			InputSchema:  schema,
			OutputSchema: item.OutputSchema,
			Group:        client.label,
		}})
	}
	return client, tools, nil
}

func mcpLabel(config provider.MCPServerConfig, index int) string {
	if name := strings.TrimSpace(config.Name); name != "" {
		return name
	}
	return fmt.Sprintf("server_%d", index+1)
}

func mcpTransport(config provider.MCPServerConfig) string {
	if strings.EqualFold(strings.TrimSpace(config.Transport), "streamable_http") || strings.TrimSpace(config.URL) != "" {
		return "streamable_http"
	}
	return "stdio"
}

func mcpToolDefinitionName(serverName, remoteName string, used map[string]struct{}) string {
	serverPart := normalizeMCPToolNamePart(serverName)
	if serverPart == "" {
		serverPart = "server"
	}
	remotePart := normalizeMCPToolNamePart(remoteName)
	if remotePart == "" {
		remotePart = "tool"
	}
	base := "mcp__" + serverPart + "__" + remotePart
	candidate := limitMCPToolName(base, "")
	if _, exists := used[candidate]; !exists {
		used[candidate] = struct{}{}
		return candidate
	}
	for index := 2; ; index++ {
		candidate = limitMCPToolName(base, fmt.Sprintf("_%s_%d", shortMCPToolHash(serverName+"\x00"+remoteName), index))
		if _, exists := used[candidate]; !exists {
			used[candidate] = struct{}{}
			return candidate
		}
	}
}

func normalizeMCPToolNamePart(value string) string {
	var normalized strings.Builder
	for _, char := range value {
		switch {
		case char >= 'a' && char <= 'z',
			char >= 'A' && char <= 'Z',
			char >= '0' && char <= '9',
			char == '_',
			char == '-':
			normalized.WriteRune(char)
		default:
			normalized.WriteByte('_')
		}
	}
	return strings.Trim(normalized.String(), "_")
}

func limitMCPToolName(base, suffix string) string {
	candidate := base + suffix
	if len(candidate) <= mcpToolNameMaxLength {
		return candidate
	}
	if len(suffix) >= mcpToolNameMaxLength {
		return suffix[len(suffix)-mcpToolNameMaxLength:]
	}
	return base[:mcpToolNameMaxLength-len(suffix)] + suffix
}

func shortMCPToolHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return fmt.Sprintf("%x", sum[:4])
}

func (c *mcpClient) call(ctx context.Context, method string, params any, result any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.httpClient != nil {
		return c.httpCall(ctx, rpcRequest{JSONRPC: "2.0", ID: nextRPCID(), Method: method, Params: params}, result)
	}
	requestID := nextRPCID()
	if err := c.write(ctx, rpcRequest{JSONRPC: "2.0", ID: requestID, Method: method, Params: params}); err != nil {
		return err
	}
	for {
		var response struct {
			ID     *int64          `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		line, err := c.readLine(ctx)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(line, &response); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
		if response.ID == nil || *response.ID != requestID {
			log.Printf("mcp stdio notification server=%s method=%s", c.label, method)
			continue
		}
		if response.Error != nil {
			return fmt.Errorf("MCP error %d: %s", response.Error.Code, response.Error.Message)
		}
		if result == nil || len(response.Result) == 0 {
			return nil
		}
		return json.Unmarshal(response.Result, result)
	}
}

func (c *mcpClient) notify(ctx context.Context, method string, params any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.write(ctx, rpcRequest{JSONRPC: "2.0", Method: method, Params: params})
}

func (c *mcpClient) write(ctx context.Context, request rpcRequest) error {
	if c.httpClient != nil {
		return c.httpCall(ctx, request, nil)
	}
	data, err := json.Marshal(request)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	done := make(chan error, 1)
	go func() {
		_, err := c.stdin.Write(data)
		done <- err
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-done:
		if err != nil {
			if stderr := c.stderrText(); stderr != "" {
				return fmt.Errorf("%w (stderr: %s)", err, stderr)
			}
		}
		return err
	}
}

// httpCall implements the request/response subset of MCP Streamable HTTP.
// Servers may return either a JSON response or a single-event SSE response.
func (c *mcpClient) httpCall(ctx context.Context, request rpcRequest, result any) error {
	payload, err := json.Marshal(request)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if id := c.sessionID.Load(); id != nil {
		req.Header.Set("Mcp-Session-Id", *id)
	}
	for key, value := range c.headers {
		req.Header.Set(key, value)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		return fmt.Errorf("MCP HTTP error %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if id := resp.Header.Get("Mcp-Session-Id"); id != "" {
		c.sessionID.Store(&id)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return err
	}
	if result == nil || len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	data := bytes.TrimSpace(body)
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "data:") {
				data = bytes.TrimSpace([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))))
				break
			}
		}
	}
	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("decode MCP HTTP response: %w", err)
	}
	if envelope.Error != nil {
		return fmt.Errorf("MCP error %d: %s", envelope.Error.Code, envelope.Error.Message)
	}
	if len(envelope.Result) > 0 {
		return json.Unmarshal(envelope.Result, result)
	}
	return nil
}

func (c *mcpClient) readLine(ctx context.Context) ([]byte, error) {
	result := make(chan struct {
		line []byte
		err  error
	}, 1)
	go func() {
		line, err := c.stdout.ReadBytes('\n')
		result <- struct {
			line []byte
			err  error
		}{line: line, err: err}
	}()
	select {
	case <-ctx.Done():
		if stderr := c.stderrText(); stderr != "" {
			return nil, fmt.Errorf("%w (stderr: %s)", ctx.Err(), stderr)
		}
		return nil, ctx.Err()
	case response := <-result:
		if response.err != nil {
			if stderr := c.stderrText(); stderr != "" {
				return nil, fmt.Errorf("%w (stderr: %s)", response.err, stderr)
			}
			return nil, response.err
		}
		return bytesTrimSpace(response.line), nil
	}
}

func (c *mcpClient) stderrText() string {
	if c == nil || c.stderr == nil {
		return ""
	}
	return strings.TrimSpace(c.stderr.String())
}

func (c *mcpClient) close() error {
	if c.httpClient != nil {
		id := c.sessionID.Load()
		if id == nil {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.endpoint, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Mcp-Session-Id", *id)
		for key, value := range c.headers {
			req.Header.Set(key, value)
		}
		resp, err := c.httpClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		return err
	}
	var err error
	c.closed.Do(func() {
		_ = c.stdin.Close()
		err = terminateMCPProcess(c.cmd)
	})
	return err
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

var rpcID atomic.Int64

func nextRPCID() int64 {
	return rpcID.Add(1)
}

func bytesTrimSpace(value []byte) []byte {
	return []byte(strings.TrimSpace(string(value)))
}

type mcpStderrBuffer struct {
	mu   sync.Mutex
	data bytes.Buffer
}

func (b *mcpStderrBuffer) Write(value []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	originalLength := len(value)
	const maxSize = 32 * 1024
	if remaining := maxSize - b.data.Len(); remaining > 0 {
		if len(value) > remaining {
			value = value[len(value)-remaining:]
		}
		_, _ = b.data.Write(value)
	}
	return originalLength, nil
}

func (b *mcpStderrBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.data.String()
}
