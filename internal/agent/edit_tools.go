package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/sandbox"
)

type applyPatchTool struct {
	workspace *workspaceTools
}

func (applyPatchTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{
		Name:        "apply_patch",
		Description: "Apply a Codex-style patch to files inside the primary workspace. One patch may contain multiple Update, Add, Delete, and Move operations across files. Prefer this for focused code edits; it preserves surrounding user changes and returns the resulting diff.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"patch":{"type":"string"}},"required":["patch"]}`),
	}
}

func (t applyPatchTool) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		Patch string `json:"patch"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", fmt.Errorf("apply_patch arguments: %w", err)
	}
	if strings.TrimSpace(input.Patch) == "" {
		return "", errors.New("apply_patch: patch is required")
	}
	if t.workspace == nil || t.workspace.primary == "" {
		return "", errors.New("apply_patch: primary workspace is not configured")
	}
	output, err := applyPatchDocumentWithAccess(t.workspace.primary, input.Patch, t.workspace.allowAll)
	if err != nil {
		return strings.TrimSpace(output), err
	}
	return strings.TrimSpace(output), nil
}

type projectChecksTool struct {
	workspace *workspaceTools
	executor  *sandbox.Executor
}

func (projectChecksTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{
		Name:        "verify_changes",
		Description: "Run the smallest relevant project checks after code changes. Detects Go and Node projects and reports each command with its exit status and output.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"commands":{"type":"array","items":{"type":"string"},"maxItems":8},"timeout_seconds":{"type":"integer","minimum":1,"maximum":900}}}`),
	}
}

func (t projectChecksTool) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		Commands       []string `json:"commands"`
		TimeoutSeconds int      `json:"timeout_seconds"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", fmt.Errorf("verify_changes arguments: %w", err)
	}
	if t.workspace == nil {
		return "", errors.New("verify_changes: primary workspace is not configured")
	}
	if len(input.Commands) == 0 {
		input.Commands = detectProjectChecks(t.workspace.primary)
	}
	if len(input.Commands) == 0 {
		return "No standard project checks detected.", nil
	}
	if input.TimeoutSeconds <= 0 {
		input.TimeoutSeconds = 300
	}
	if input.TimeoutSeconds > 900 {
		input.TimeoutSeconds = 900
	}
	var builder strings.Builder
	failed := false
	for _, text := range input.Commands {
		commandText := strings.TrimSpace(text)
		if commandText == "" {
			continue
		}
		checkCtx, cancel := context.WithTimeout(ctx, time.Duration(input.TimeoutSeconds)*time.Second)
		command, err := t.executor.Command(checkCtx, t.workspace.primary, os.Environ(), shellName(), shellFlag(), commandText)
		if err != nil {
			cancel()
			return "", err
		}
		output, runErr := command.CombinedOutput()
		cancel()
		fmt.Fprintf(&builder, "$ %s\n", commandText)
		if len(output) > 128*1024 {
			output = output[:128*1024]
			builder.WriteString(string(output))
			builder.WriteString("\n[output truncated]\n")
		} else {
			builder.Write(output)
		}
		if runErr != nil {
			failed = true
			fmt.Fprintf(&builder, "\n[failed] %v\n\n", runErr)
		} else {
			builder.WriteString("\n[passed]\n\n")
		}
	}
	result := strings.TrimSpace(builder.String())
	if failed {
		return result, errors.New("one or more project checks failed")
	}
	return result, nil
}

func detectProjectChecks(root string) []string {
	var result []string
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
		result = append(result, "go test ./...")
	}
	if _, err := os.Stat(filepath.Join(root, "package.json")); err == nil {
		result = append(result, "npm test")
	}
	return result
}

func shellName() string {
	if os.PathSeparator == '\\' {
		return "cmd"
	}
	if _, err := exec.LookPath("bash"); err == nil {
		return "bash"
	}
	return "sh"
}

func shellFlag() string {
	if os.PathSeparator == '\\' {
		return "/C"
	}
	return "-c"
}
