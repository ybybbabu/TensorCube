package agent

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"voice-agent-system/internal/provider"
)

func waitMCPStatus(t *testing.T, manager *MCPManager, key string, servers []provider.MCPServerConfig, network string, index int, state string) MCPStatus {
	t.Helper()
	var status MCPStatus
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		status = manager.Status(key, servers, network, provider.FileAccessPolicy{})[index]
		if status.State == state {
			return status
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("server %d: status = %+v, want %s", index, status, state)
	return status
}

func TestMCPManagerDoesNotWaitForPendingServers(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	manager := NewMCPManager()
	defer manager.CloseAll()
	servers := []provider.MCPServerConfig{{Name: "pending", URL: server.URL}}
	access := provider.FileAccessPolicy{}
	manager.Configure("account", servers, "none", access)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("background startup did not begin")
	}
	if got := manager.Status("account", servers, "none", access)[0].State; got != "starting" {
		t.Fatalf("status = %s, want starting", got)
	}
	if got := manager.ReadyTools("account", "", servers, "none", access); len(got) != 0 {
		t.Fatalf("pending server exposed tools: %v", got)
	}
}

func TestMCPManagerReconcilesNetworkAndEnabledState(t *testing.T) {
	const helper = "AGENT_X_MCP_MANAGER_HELPER"
	if os.Getenv(helper) == "1" {
		mcpHelperProcess()
		return
	}
	manager := NewMCPManager()
	defer manager.CloseAll()
	servers := []provider.MCPServerConfig{{
		Name: "fixture", Command: os.Args[0],
		Args: []string{"-test.run=^TestMCPManagerReconcilesNetworkAndEnabledState$"},
		Env:  map[string]string{helper: "1"},
	}}
	access := provider.FileAccessPolicy{}
	manager.Configure("account", servers, "all", access)
	waitMCPStatus(t, manager, "account", servers, "all", 0, "ready")
	manager.Configure("account", servers, "none", access)
	if got := manager.ReadyTools("account", "", servers, "all", access); len(got) != 0 {
		t.Fatal("old network policy still exposes tools")
	}
	waitMCPStatus(t, manager, "account", servers, "none", 0, "ready")
	disabled := false
	replacement := append([]provider.MCPServerConfig(nil), servers...)
	replacement[0].Enabled = &disabled
	manager.Configure("account", replacement, "none", access)
	waitMCPStatus(t, manager, "account", replacement, "none", 0, "disabled")
	if got := manager.ReadyTools("session", "account", servers, "none", access); len(got) != 0 {
		t.Fatal("stale session config exposed a disabled account tool")
	}
	manager.Configure("account", servers, "none", access)
	waitMCPStatus(t, manager, "account", servers, "none", 0, "ready")
}

func TestMCPManagerReportsSafeFailureReason(t *testing.T) {
	const secret = "fixture-credential"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, secret, http.StatusUnauthorized)
	}))
	defer server.Close()
	manager := NewMCPManager()
	defer manager.CloseAll()
	servers := []provider.MCPServerConfig{{Name: "fixture", URL: server.URL}}
	manager.Configure("account", servers, "none", provider.FileAccessPolicy{})
	status := waitMCPStatus(t, manager, "account", servers, "none", 0, "unavailable")
	if !strings.Contains(status.Reason, "401") || strings.Contains(status.Reason, secret) {
		t.Fatalf("unexpected failure reason %q", status.Reason)
	}
}
