package sandbox

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"testing"

	"voice-agent-system/internal/provider"
)

func TestDisabledExecutorRunsDirectCommands(t *testing.T) {
	command := Disabled()
	child, err := command.Command(context.Background(), t.TempDir(), nil, "echo", "ok")
	if err != nil {
		t.Fatalf("command: %v", err)
	}
	if child.Path == "" {
		t.Fatal("direct command path is empty")
	}
}

func TestFileAccessPolicyIsPassedWithoutDisablingSandbox(t *testing.T) {
	root, extra := t.TempDir(), t.TempDir()
	executor := New(Config{Enabled: true, Runner: "executor.go", FailClosed: true, Network: "none"})
	child, err := executor.WithFileAccess(provider.FileAccessPolicy{Mode: "all"}, []string{root, extra}).Command(context.Background(), root, nil, "git", "status")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for index, argument := range child.Args {
		if argument != "--file-access" {
			continue
		}
		var policy struct {
			provider.FileAccessPolicy
			WorkspaceRoots []string `json:"workspace_roots"`
		}
		if err := json.Unmarshal([]byte(child.Args[index+1]), &policy); err != nil {
			t.Fatal(err)
		}
		if policy.Mode != "all" || policy.AllowSensitive || len(policy.WorkspaceRoots) != 2 || policy.WorkspaceRoots[1] != extra {
			t.Fatalf("runner policy = %#v", policy)
		}
		found = true
	}
	if !found || !executor.Enabled() {
		t.Fatal("file policy bypassed sandbox runner")
	}
}

func TestEnabledExecutorFailsClosedWithoutRunner(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("runner path behavior is platform independent but Windows test environments use a different shell")
	}
	executor := New(Config{Enabled: true, Backend: "srt", Mode: "workspace", FailClosed: true, Node: "node"})
	if _, err := executor.Command(context.Background(), t.TempDir(), nil, "echo", "ok"); err == nil {
		t.Fatal("command succeeded without configured sandbox runner")
	}
}

func TestRunnerPathIsAbsoluteBeforeChangingCommandDirectory(t *testing.T) {
	executor := New(Config{
		Enabled:    true,
		Backend:    "srt",
		Mode:       "workspace",
		Runner:     "executor.go",
		FailClosed: true,
		Node:       "node",
	})
	path, err := executor.runnerPath()
	if err != nil {
		t.Fatalf("runner path: %v", err)
	}
	if !filepath.IsAbs(path) {
		t.Fatalf("runner path = %q, want absolute path", path)
	}
}

func TestSSHAccessModesAreEncodedForRunner(t *testing.T) {
	root := t.TempDir()
	for _, test := range []struct {
		name string
		exec *Executor
		want string
	}{
		{name: "agent", exec: New(Config{Enabled: true, Backend: "srt", Mode: "workspace", Runner: "executor.go", FailClosed: true}).WithSSHAgent(true), want: "--ssh-agent"},
		{name: "host", exec: New(Config{Enabled: true, Backend: "srt", Mode: "workspace", Runner: "executor.go", FailClosed: true}).WithHostSSH(true), want: "--ssh-host"},
	} {
		t.Run(test.name, func(t *testing.T) {
			child, err := test.exec.Command(context.Background(), root, nil, "git", "status")
			if err != nil {
				t.Fatalf("command: %v", err)
			}
			found := false
			for _, arg := range child.Args {
				if arg == test.want {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("runner args = %#v, want %q", child.Args, test.want)
			}
		})
	}
}
