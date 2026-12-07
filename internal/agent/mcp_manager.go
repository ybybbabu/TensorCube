package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"

	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/sandbox"
)

// MCPManager owns background MCP startup and the ready tool snapshots.
type MCPManager struct {
	mu       sync.Mutex
	scopes   map[string]map[string]*managedMCP
	executor *sandbox.Executor
	workers  sync.WaitGroup
	closed   bool
}

type MCPStatus struct {
	Index  int    `json:"index"`
	Name   string `json:"name"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

type managedMCP struct {
	policy string
	status MCPStatus
	tools  []Tool
	cancel context.CancelFunc
}

func NewMCPManager() *MCPManager {
	return &MCPManager{scopes: make(map[string]map[string]*managedMCP)}
}

func (m *MCPManager) SetSandboxExecutor(executor *sandbox.Executor) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.executor = executor
}

func mcpConfigKey(server provider.MCPServerConfig, index int) string {
	if server.Name == "" {
		server.Name = mcpLabel(server, index)
	}
	// An omitted enabled flag and true are equivalent.
	server.Enabled = nil
	raw, _ := json.Marshal(server)
	return string(raw)
}

func mcpPolicyKey(network string, access provider.FileAccessPolicy) string {
	access, _ = provider.NormalizeFileAccess(access)
	raw, _ := json.Marshal(access)
	return provider.NormalizeSandboxNetwork(network) + ":" + string(raw)
}

// Configure reconciles a saved account or a session's configuration without
// waiting for any process or handshake. Unchanged entries are shared by turns.
func (m *MCPManager) Configure(key string, servers []provider.MCPServerConfig, network string, access provider.FileAccessPolicy) {
	m.configure(key, "", servers, network, access)
}

func (m *MCPManager) ConfigureSession(key, accountKey string, servers []provider.MCPServerConfig, network string, access provider.FileAccessPolicy) {
	m.configure(key, accountKey, servers, network, access)
}

func (m *MCPManager) configure(key, accountKey string, servers []provider.MCPServerConfig, network string, access provider.FileAccessPolicy) {
	if m == nil || key == "" {
		return
	}
	policy := mcpPolicyKey(network, access)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	previous := m.scopes[key]
	next := make(map[string]*managedMCP, len(servers))
	for index, server := range servers {
		id := mcpConfigKey(server, index)
		name := mcpLabel(server, index)
		if accountKey != "" && m.accountContainsName(accountKey, name) {
			continue
		}
		if !server.IsEnabled() {
			next[id] = &managedMCP{status: MCPStatus{Name: name, State: "disabled"}, cancel: func() {}}
			continue
		}
		if next[id] != nil {
			continue
		}
		if entry := previous[id]; entry != nil && entry.policy == policy && entry.status.State != "disabled" {
			next[id] = entry
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		entry := &managedMCP{
			policy: policy, cancel: cancel,
			status: MCPStatus{Name: name, State: "starting"},
		}
		next[id] = entry
		executor := m.executor
		if executor == nil {
			executor = sandbox.Disabled()
		} else {
			executor = executor.WithNetwork(provider.NormalizeSandboxNetwork(network)).WithFileAccess(access, nil)
		}
		m.workers.Add(1)
		go m.start(ctx, entry, server, index, executor)
	}
	for id, entry := range previous {
		if next[id] != entry {
			entry.cancel()
		}
	}
	if len(next) == 0 {
		delete(m.scopes, key)
	} else {
		m.scopes[key] = next
	}
}

// The account settings take precedence over stale copies in ACP sessions,
// including when the user disables an account server.
func (m *MCPManager) accountContainsName(key, name string) bool {
	for _, entry := range m.scopes[key] {
		if entry.status.Name == name {
			return true
		}
	}
	return false
}

func (m *MCPManager) start(ctx context.Context, entry *managedMCP, server provider.MCPServerConfig, index int, executor *sandbox.Executor) {
	defer m.workers.Done()
	if ctx.Err() != nil {
		return
	}
	client, tools, err := startMCPClient(ctx, server, index, executor)
	if err != nil {
		m.fail(ctx, entry, server, err)
		return
	}
	defer client.close()
	m.mu.Lock()
	if ctx.Err() == nil {
		entry.status.State = "ready"
		entry.tools = tools
	}
	m.mu.Unlock()

	select {
	case <-ctx.Done():
	case err := <-client.unavailable:
		m.fail(ctx, entry, server, err)
	}
}

func (m *MCPManager) fail(ctx context.Context, entry *managedMCP, server provider.MCPServerConfig, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	entry.status.State = "unavailable"
	entry.status.Reason = mcpFailureReason(server, err)
	entry.tools = nil
	log.Printf("mcp unavailable server=%q reason=%s", entry.status.Name, entry.status.Reason)
}

func mcpFailureReason(server provider.MCPServerConfig, err error) string {
	reason := err.Error()
	if errors.Is(err, context.DeadlineExceeded) {
		return "MCP connection timed out."
	}
	// These sources can contain credentials echoed by a child or upstream.
	for _, marker := range []string{" (stderr:", "MCP HTTP error", "MCP error"} {
		if i := strings.Index(reason, marker); i >= 0 {
			if marker == " (stderr:" {
				reason = reason[:i]
			} else {
				var code int
				if _, err := fmt.Sscanf(reason[i:], marker+" %d", &code); err == nil {
					reason = reason[:i] + fmt.Sprintf("%s %d", marker, code)
				} else {
					reason = reason[:i] + marker
				}
			}
		}
	}
	if server.URL != "" {
		reason = strings.ReplaceAll(reason, server.URL, "[endpoint]")
	}
	var secrets []string
	for _, values := range []map[string]string{server.Env, server.Headers} {
		for _, value := range values {
			if value != "" {
				secrets = append(secrets, value)
			}
		}
	}
	sort.Slice(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	for _, value := range secrets {
		reason = strings.ReplaceAll(reason, value, "[redacted]")
	}
	return reason
}

func (m *MCPManager) Status(key string, servers []provider.MCPServerConfig, network string, access provider.FileAccessPolicy) []MCPStatus {
	status := make([]MCPStatus, 0, len(servers))
	policy := mcpPolicyKey(network, access)
	if m != nil {
		m.mu.Lock()
		defer m.mu.Unlock()
	}
	for index, server := range servers {
		item := MCPStatus{Index: index, Name: mcpLabel(server, index), State: "starting"}
		if !server.IsEnabled() {
			item.State = "disabled"
		} else if m == nil {
			item.State, item.Reason = "unavailable", "MCP runtime is unavailable."
		} else if entry := m.scopes[key][mcpConfigKey(server, index)]; entry != nil && entry.policy == policy {
			item.State, item.Reason = entry.status.State, entry.status.Reason
		}
		status = append(status, item)
	}
	return status
}

// ReadyTools performs a read-only lookup. Session entries may also reuse
// ready account connections with the exact same configuration and policy.
func (m *MCPManager) ReadyTools(key, fallbackKey string, servers []provider.MCPServerConfig, network string, access provider.FileAccessPolicy) []Tool {
	if m == nil {
		return nil
	}
	policy := mcpPolicyKey(network, access)
	m.mu.Lock()
	defer m.mu.Unlock()
	var tools []Tool
	for index, server := range servers {
		if !server.IsEnabled() {
			continue
		}
		id := mcpConfigKey(server, index)
		entry := m.scopes[key][id]
		if m.accountContainsName(fallbackKey, mcpLabel(server, index)) {
			entry = nil
			for _, accountEntry := range m.scopes[fallbackKey] {
				if accountEntry.status.Name == mcpLabel(server, index) {
					entry = accountEntry
					break
				}
			}
		}
		if entry != nil && entry.policy == policy && entry.status.State == "ready" {
			tools = append(tools, entry.tools...)
		}
	}
	return tools
}

func (m *MCPManager) CloseAll() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.closed = true
	for _, entries := range m.scopes {
		for _, entry := range entries {
			entry.cancel()
		}
	}
	clear(m.scopes)
	m.mu.Unlock()
	m.workers.Wait()
}
