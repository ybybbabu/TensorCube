package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"voice-agent-system/internal/attachments"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/sandbox"
)

func TestWorkspaceToolsReadOwnedAttachment(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	workspace := t.TempDir()
	directory, err := attachments.NewBatch("owner", "conversation")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "notes.txt")
	const content = "attachment contents"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	readArgs, err := json.Marshal(map[string]string{"path": path})
	if err != nil {
		t.Fatal(err)
	}
	ownerTools := newWorkspaceToolRegistry(workspace, nil, "", sandbox.Disabled(), "owner", false)
	got, err := ownerTools.Execute(context.Background(), "read_file", readArgs)
	if err != nil || got != content {
		t.Fatalf("read attachment: got %q, err %v", got, err)
	}
	otherTools := newWorkspaceToolRegistry(workspace, nil, "", sandbox.Disabled(), "other", true)
	if _, err := otherTools.Execute(context.Background(), "read_file", readArgs); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("read attachment with different owner: %v", err)
	}
}

func TestWorkspaceShellSupportsPipefailWhenBashIsAvailable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell test")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash unavailable")
	}
	registry := NewWorkspaceToolRegistry(t.TempDir(), nil)
	output, err := registry.Execute(context.Background(), "run_shell", json.RawMessage(`{"command":"set -euo pipefail; printf compatible"}`))
	if err != nil || output != "compatible" {
		t.Fatalf("output=%q error=%v", output, err)
	}
	if _, err := registry.Execute(context.Background(), "run_shell", json.RawMessage(`{"command":"set -euo pipefail; false | true; printf should-not-run"}`)); err == nil {
		t.Fatal("failed pipeline was ignored")
	}
}

func TestWaitToolHonorsCancellationAndBounds(t *testing.T) {
	registry := DefaultToolRegistry()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := registry.Execute(ctx, "wait", json.RawMessage(`{"seconds":1,"reason":"test"}`)); !errors.Is(err, context.Canceled) {
		t.Fatalf("wait error=%v, want context cancellation", err)
	}
	if _, err := registry.Execute(context.Background(), "wait", json.RawMessage(`{"seconds":601}`)); err == nil {
		t.Fatal("wait accepted an unbounded duration")
	}
}

func TestShellFallsBackToPOSIXWhenBashUnavailable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell test")
	}
	t.Setenv("PATH", t.TempDir())
	if shellName() != "sh" {
		t.Fatalf("unexpected fallback: %s", shellName())
	}
}

func TestWorkspaceToolsReadWriteAndRejectEscape(t *testing.T) {
	root := t.TempDir()
	registry := NewWorkspaceToolRegistry(root, nil)

	content := `{"path":"notes/todo.txt","content":"hello"}`
	if _, err := registry.Execute(context.Background(), "write_file", []byte(content)); err != nil {
		t.Fatalf("write_file: %v", err)
	}
	result, err := registry.Execute(context.Background(), "read_file", json.RawMessage(`{"path":"notes/todo.txt"}`))
	if err != nil || result != "hello" {
		t.Fatalf("read_file result=%q err=%v", result, err)
	}
	if _, err := registry.Execute(context.Background(), "read_file", json.RawMessage(`{"path":"../outside.txt"}`)); err == nil {
		t.Fatal("read_file allowed a path outside the workspace")
	}
}

func TestWorkspaceToolsAllowAllPathsForFullAccess(t *testing.T) {
	root := t.TempDir()
	external := t.TempDir()
	target := filepath.Join(external, "outside.txt")
	if err := os.WriteFile(target, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	registry := NewWorkspaceToolRegistryWithSkillRootAndSandboxAndFileAccess(
		root,
		nil,
		"",
		sandbox.Disabled(),
		provider.FileAccessPolicy{Mode: "all", AllowSensitive: true},
	)
	result, err := registry.Execute(context.Background(), "read_file", mustJSON(map[string]string{"path": target}))
	if err != nil || result != "outside" {
		t.Fatalf("full access read result=%q err=%v", result, err)
	}
	if _, err := registry.Execute(context.Background(), "write_file", mustJSON(map[string]string{"path": filepath.Join(external, "created.txt"), "content": "created"})); err != nil {
		t.Fatalf("full access write: %v", err)
	}
	patch := fmt.Sprintf("*** Begin Patch\n*** Add File: %s\n+patched\n*** End Patch", filepath.Join(external, "patched.txt"))
	if _, err := registry.Execute(context.Background(), "apply_patch", mustJSON(map[string]string{"patch": patch})); err != nil {
		t.Fatalf("full access apply_patch: %v", err)
	}
}

func mustJSON(value any) json.RawMessage {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return data
}

func TestApplyPatchSupportsMultipleFileOperationsWithoutExternalCommand(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "existing.txt"), []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	registry := NewWorkspaceToolRegistry(root, nil)
	patch := `*** Begin Patch
*** Update File: existing.txt
@@
 one
-two
+updated
*** Add File: added.txt
+created
*** End Patch`
	arguments, err := json.Marshal(map[string]string{"patch": patch})
	if err != nil {
		t.Fatal(err)
	}

	result, err := registry.Execute(context.Background(), "apply_patch", arguments)
	if err != nil {
		t.Fatalf("apply_patch: %v", err)
	}
	if !strings.Contains(result, "M existing.txt") || !strings.Contains(result, "A added.txt") {
		t.Fatalf("unexpected result=%q", result)
	}
	existing, err := os.ReadFile(filepath.Join(root, "existing.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(existing) != "one\nupdated\n" {
		t.Fatalf("existing=%q", existing)
	}
	added, err := os.ReadFile(filepath.Join(root, "added.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(added) != "created\n" {
		t.Fatalf("added=%q", added)
	}
}

func TestApplyPatchRejectsOutsideWorkspaceBeforeWriting(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "existing.txt")
	if err := os.WriteFile(target, []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	registry := NewWorkspaceToolRegistry(root, nil)
	patch := `*** Begin Patch
*** Update File: existing.txt
@@
-one
+changed
*** Add File: ../outside.txt
+must not be written
*** End Patch`
	arguments, err := json.Marshal(map[string]string{"patch": patch})
	if err != nil {
		t.Fatal(err)
	}

	_, err = registry.Execute(context.Background(), "apply_patch", arguments)
	if err == nil {
		t.Fatal("apply_patch succeeded for a path outside the workspace")
	}
	content, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "one\n" {
		t.Fatalf("existing file changed after rejected patch: %q", content)
	}
}

func TestSkillToolsReadSkillOutsideConversationWorkspace(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, "publish")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: publish\ndescription: Publish changes\n---\n\nRun the release workflow."
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	registry := NewSkillToolRegistry(root)

	list, err := registry.Execute(context.Background(), "list_skills", json.RawMessage(`{}`))
	if err != nil || !strings.Contains(list, `"name":"publish"`) || !strings.Contains(list, `"description":"Publish changes"`) {
		t.Fatalf("list_skills result=%q err=%v", list, err)
	}
	read, err := registry.Execute(context.Background(), "read_skill", json.RawMessage(`{"name":"publish"}`))
	if err != nil || read != content {
		t.Fatalf("read_skill result=%q err=%v", read, err)
	}
	read, err = registry.Execute(context.Background(), "read_skill", json.RawMessage(`{"name":"$publish"}`))
	if err != nil || read != content {
		t.Fatalf("read_skill with marker result=%q err=%v", read, err)
	}
}

func TestWorkspaceShellRunsInPrimaryDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture uses POSIX pwd")
	}
	root := t.TempDir()
	result, err := NewWorkspaceToolRegistry(root, nil).Execute(context.Background(), "run_shell", json.RawMessage(`{"command":"pwd"}`))
	if err != nil {
		t.Fatalf("run_shell: %v", err)
	}
	actual, err := filepath.Abs(strings.TrimSpace(result))
	if err != nil || actual != root {
		t.Fatalf("run_shell cwd=%q, want %q", result, root)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceShellMapsSkillRootToCodexHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture uses POSIX environment")
	}
	root := t.TempDir()
	skillRoot := filepath.Join(root, "skills")
	result, err := NewWorkspaceToolRegistryWithSkillRoot(root, nil, skillRoot).Execute(
		context.Background(),
		"run_shell",
		json.RawMessage(`{"command":"printf %s \"$CODEX_HOME\""}`),
	)
	if err != nil {
		t.Fatalf("run_shell: %v", err)
	}
	if strings.TrimSpace(result) != root {
		t.Fatalf("CODEX_HOME=%q, want %q", result, root)
	}
}

func TestWorkspaceShellReturnsStderrWhenCommandFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture uses POSIX stderr")
	}
	root := t.TempDir()
	result, err := NewWorkspaceToolRegistry(root, nil).Execute(
		context.Background(),
		"run_shell",
		json.RawMessage(`{"command":"printf stdout; printf stderr >&2; exit 7"}`),
	)
	if err == nil {
		t.Fatal("run_shell succeeded, want command failure")
	}
	if !strings.Contains(result, "stdout") || !strings.Contains(result, "[stderr]\nstderr") {
		t.Fatalf("run_shell result=%q, want stdout and stderr", result)
	}
}
