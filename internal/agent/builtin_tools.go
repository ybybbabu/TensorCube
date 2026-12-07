package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"voice-agent-system/internal/attachments"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/sandbox"
	"voice-agent-system/internal/skills"
)

// DefaultToolRegistry 返回默认启用的低风险工具。文件和 shell 工具仍按
// 会话工作目录显式注册；联网工具由服务端统一控制并记录来源。
func DefaultToolRegistry() *ToolRegistry {
	tools := []Tool{currentTimeTool{}, calculatorTool{}, waitTool{}}
	tools = append(tools, DefaultWebToolRegistry()...)
	return NewToolRegistry(tools...)
}

type waitTool struct{}

func (waitTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{
		Name:        "wait",
		Description: "Wait for a bounded number of seconds without starting a shell process. Use this only when an external operation needs time before it can be checked again.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"seconds":{"type":"integer","minimum":1,"maximum":600},"reason":{"type":"string"}},"required":["seconds"]}`),
	}
}

func (waitTool) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		Seconds int    `json:"seconds"`
		Reason  string `json:"reason"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", fmt.Errorf("wait arguments: %w", err)
	}
	if input.Seconds < 1 || input.Seconds > 600 {
		return "", errors.New("wait: seconds must be between 1 and 600")
	}
	timer := time.NewTimer(time.Duration(input.Seconds) * time.Second)
	defer timer.Stop()
	select {
	case <-timer.C:
		if reason := strings.TrimSpace(input.Reason); reason != "" {
			return fmt.Sprintf("Waited %d seconds: %s", input.Seconds, reason), nil
		}
		return fmt.Sprintf("Waited %d seconds", input.Seconds), nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// NewWorkspaceToolRegistry exposes the file and shell tools for one
// conversation. File paths are restricted to the conversation roots; shell
// commands run in the primary root and still require an approval decision.
func NewWorkspaceToolRegistry(primary string, additional []string) *ToolRegistry {
	return NewWorkspaceToolRegistryWithSkillRoot(primary, additional, "")
}

// NewWorkspaceToolRegistryWithSkillRoot 与 NewWorkspaceToolRegistry 相同，
// 但会让 shell 工具把当前 Skill 根目录映射到 CODEX_HOME。
func NewWorkspaceToolRegistryWithSkillRoot(primary string, additional []string, skillRoot string) *ToolRegistry {
	return NewWorkspaceToolRegistryWithSkillRootAndSandbox(primary, additional, skillRoot, sandbox.Disabled())
}

func NewWorkspaceToolRegistryWithSkillRootAndSandbox(primary string, additional []string, skillRoot string, executor *sandbox.Executor) *ToolRegistry {
	return newWorkspaceToolRegistry(primary, additional, skillRoot, executor, "", false)
}

// NewWorkspaceToolRegistryWithSkillRootAndSandboxAndFileAccess creates workspace
// tools using the same file-access policy as the shell sandbox.
func NewWorkspaceToolRegistryWithSkillRootAndSandboxAndFileAccess(primary string, additional []string, skillRoot string, executor *sandbox.Executor, fileAccess provider.FileAccessPolicy) *ToolRegistry {
	return newWorkspaceToolRegistry(primary, additional, skillRoot, executor, "", fileAccess.Mode == "all")
}

func newWorkspaceToolRegistry(primary string, additional []string, skillRoot string, executor *sandbox.Executor, ownerID string, allowAll bool) *ToolRegistry {
	workspace := newWorkspaceToolsWithAccess(primary, additional, allowAll)
	if workspace == nil {
		if ownerID == "" {
			return NewToolRegistry()
		}
		return NewToolRegistry(readFileTool{ownerID: ownerID})
	}
	skillHome := ""
	if root := strings.TrimSpace(skillRoot); root != "" {
		skillHome = filepath.Dir(filepath.Clean(root))
	}
	return NewToolRegistry(
		readFileTool{workspace: workspace, ownerID: ownerID},
		writeFileTool{workspace: workspace},
		runShellTool{workspace: workspace, skillHome: skillHome, executor: executor},
		applyPatchTool{workspace: workspace},
		projectChecksTool{workspace: workspace, executor: executor},
	)
}

// NewSkillToolRegistry exposes the user Skill catalog without weakening the
// conversation workspace path boundary used by read_file.
func NewSkillToolRegistry(skillRoot string) *ToolRegistry {
	if strings.TrimSpace(skillRoot) == "" {
		return NewToolRegistry()
	}
	return NewToolRegistry(
		listSkillsTool{catalog: skills.NewCatalog(skillRoot)},
		readSkillTool{catalog: skills.NewCatalog(skillRoot)},
	)
}

type listSkillsTool struct {
	catalog *skills.Catalog
}

func (t listSkillsTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{
		Name:        "list_skills",
		Description: "List the available user Skills by name and short description. Skill details are not included.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
	}
}

func (t listSkillsTool) Execute(_ context.Context, _ json.RawMessage) (string, error) {
	items, err := t.catalog.List()
	if err != nil {
		return "", fmt.Errorf("list_skills: %w", err)
	}
	data, err := json.Marshal(items)
	if err != nil {
		return "", fmt.Errorf("list_skills: %w", err)
	}
	return string(data), nil
}

type readSkillTool struct {
	catalog *skills.Catalog
}

func (t readSkillTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{
		Name:        "read_skill",
		Description: "Read the full SKILL.md instructions for one available Skill. Use this instead of read_file for files under ~/.agents/skills.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"}},"required":["name"]}`),
	}
}

func (t readSkillTool) Execute(_ context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", fmt.Errorf("read_skill arguments: %w", err)
	}
	input.Name = strings.TrimPrefix(strings.TrimSpace(input.Name), "$")
	result, err := t.catalog.Read(input.Name)
	if err != nil {
		return "", fmt.Errorf("read_skill %q: %w", input.Name, err)
	}
	return result.Content, nil
}

type workspaceTools struct {
	primary  string
	roots    []string
	allowAll bool
}

func newWorkspaceTools(primary string, additional []string) *workspaceTools {
	return newWorkspaceToolsWithAccess(primary, additional, false)
}

func newWorkspaceToolsWithAccess(primary string, additional []string, allowAll bool) *workspaceTools {
	primary = strings.TrimSpace(primary)
	if primary == "" {
		return nil
	}
	primary, err := filepath.Abs(primary)
	if err != nil {
		return nil
	}
	roots := []string{filepath.Clean(primary)}
	for _, value := range additional {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		absolute, err := filepath.Abs(value)
		if err == nil {
			roots = append(roots, filepath.Clean(absolute))
		}
	}
	return &workspaceTools{primary: roots[0], roots: roots, allowAll: allowAll}
}

func (w *workspaceTools) resolve(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("file path is required")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(w.primary, path)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	absolute = filepath.Clean(absolute)
	if w.allowAll {
		return absolute, nil
	}
	for _, root := range w.roots {
		relative, err := filepath.Rel(root, absolute)
		if err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return absolute, nil
		}
	}
	return "", fmt.Errorf("path %q is outside the conversation workspace", path)
}

type readFileTool struct {
	workspace *workspaceTools
	ownerID   string
}

func (t readFileTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "read_file", Description: "Read a UTF-8 text file in the conversation workspace or a user attachment by its supplied absolute path.", InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`)}
}

func (t readFileTool) Execute(_ context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", fmt.Errorf("read_file arguments: %w", err)
	}
	path, err := t.resolve(strings.TrimSpace(input.Path))
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read_file %q: %w", input.Path, err)
	}
	if len(data) > 4*1024*1024 {
		return "", errors.New("read_file: file exceeds 4 MiB output limit")
	}
	return string(data), nil
}

func (t readFileTool) resolve(path string) (string, error) {
	if !filepath.IsAbs(path) && t.workspace != nil && path != "" {
		path = filepath.Join(t.workspace.primary, path)
	}
	if resolved, managed, err := attachments.ResolveRead(t.ownerID, path); managed {
		return resolved, err
	}
	if t.workspace == nil {
		return "", errors.New("conversation workspace is unavailable")
	}
	resolved, err := t.workspace.resolve(path)
	if err != nil {
		return "", err
	}
	if physical, err := filepath.EvalSymlinks(resolved); err == nil {
		if attachment, managed, err := attachments.ResolveRead(t.ownerID, physical); managed {
			return attachment, err
		}
	}
	return resolved, nil
}

type writeFileTool struct{ workspace *workspaceTools }

func (t writeFileTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "write_file", Description: "Create or replace a UTF-8 text file inside the conversation workspace.", InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path","content"]}`)}
}

func (t writeFileTool) Execute(_ context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", fmt.Errorf("write_file arguments: %w", err)
	}
	path, err := t.workspace.resolve(input.Path)
	if err != nil {
		return "", err
	}
	if attachments.IsManaged(path) {
		return "", errors.New("write_file: conversation attachments are read-only")
	}
	if len(input.Content) > 4*1024*1024 {
		return "", errors.New("write_file: content exceeds 4 MiB limit")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("write_file directory: %w", err)
	}
	if err := os.WriteFile(path, []byte(input.Content), 0o600); err != nil {
		return "", fmt.Errorf("write_file %q: %w", input.Path, err)
	}
	return fmt.Sprintf("wrote %d bytes to %s", len(input.Content), input.Path), nil
}

type runShellTool struct {
	workspace *workspaceTools
	skillHome string
	executor  *sandbox.Executor
}

func (t runShellTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "run_shell", Description: fmt.Sprintf("Run a command using %s in the primary conversation workspace. Use syntax supported by this shell. The full command is shown for approval before execution.", shellName()), InputSchema: json.RawMessage(`{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]}`)}
}

func (t runShellTool) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", fmt.Errorf("run_shell arguments: %w", err)
	}
	if strings.TrimSpace(input.Command) == "" {
		return "", errors.New("run_shell command is required")
	}
	env := os.Environ()
	if t.skillHome != "" {
		replaced := false
		for index, value := range env {
			if strings.HasPrefix(value, "CODEX_HOME=") {
				env[index] = "CODEX_HOME=" + t.skillHome
				replaced = true
				break
			}
		}
		if !replaced {
			env = append(env, "CODEX_HOME="+t.skillHome)
		}
	}
	command, err := t.executor.Command(ctx, t.workspace.primary, env, shellName(), shellFlag(), input.Command)
	if err != nil {
		return "", err
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err = command.Run()
	output := formatShellOutput(stdout.String(), stderr.String())
	if len(output) > 4*1024*1024 {
		if err != nil {
			return output[:4*1024*1024], fmt.Errorf("run_shell output exceeded 4 MiB: %w", err)
		}
		return output[:4*1024*1024], errors.New("run_shell output exceeded 4 MiB")
	}
	if err != nil {
		return output, fmt.Errorf("run_shell: %w", err)
	}
	return output, nil
}

func formatShellOutput(stdout, stderr string) string {
	stdout = strings.TrimSuffix(stdout, "\n")
	stderr = strings.TrimSuffix(stderr, "\n")
	switch {
	case stdout == "" && stderr == "":
		return ""
	case stderr == "":
		return stdout
	case stdout == "":
		return "[stderr]\n" + stderr
	default:
		return stdout + "\n\n[stderr]\n" + stderr
	}
}

type currentTimeTool struct{}

func (currentTimeTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "current_time", Description: "Get the current UTC time.", InputSchema: json.RawMessage(`{"type":"object","properties":{}}`)}
}

func (currentTimeTool) Execute(context.Context, json.RawMessage) (string, error) {
	return time.Now().UTC().Format(time.RFC3339), nil
}

type calculatorTool struct{}

func (calculatorTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "calculator", Description: "Evaluate a basic arithmetic expression using numbers, +, -, *, /, and parentheses.", InputSchema: json.RawMessage(`{"type":"object","properties":{"expression":{"type":"string"}},"required":["expression"]}`)}
}

func (calculatorTool) Execute(_ context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		Expression string `json:"expression"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", fmt.Errorf("calculator arguments: %w", err)
	}
	if strings.TrimSpace(input.Expression) == "" {
		return "", errors.New("calculator expression is required")
	}
	value, rest, err := parseAddSub(strings.ReplaceAll(input.Expression, " ", ""))
	if err != nil {
		return "", err
	}
	if rest != "" {
		return "", fmt.Errorf("calculator: unexpected input %q", rest)
	}
	return strconv.FormatFloat(value, 'f', -1, 64), nil
}

func parseAddSub(value string) (float64, string, error) {
	left, rest, err := parseMulDiv(value)
	for err == nil && len(rest) > 0 && (rest[0] == '+' || rest[0] == '-') {
		op := rest[0]
		var right float64
		right, rest, err = parseMulDiv(rest[1:])
		if err != nil {
			return 0, rest, err
		}
		if op == '+' {
			left += right
		} else {
			left -= right
		}
	}
	return left, rest, err
}

func parseMulDiv(value string) (float64, string, error) {
	left, rest, err := parseAtom(value)
	for err == nil && len(rest) > 0 && (rest[0] == '*' || rest[0] == '/') {
		op := rest[0]
		var right float64
		right, rest, err = parseAtom(rest[1:])
		if err != nil {
			return 0, rest, err
		}
		if op == '*' {
			left *= right
		} else {
			if right == 0 {
				return 0, rest, errors.New("calculator: division by zero")
			}
			left /= right
		}
	}
	return left, rest, err
}

func parseAtom(value string) (float64, string, error) {
	if value == "" {
		return 0, value, errors.New("calculator: expected number")
	}
	if value[0] == '(' {
		result, rest, err := parseAddSub(value[1:])
		if err != nil {
			return 0, rest, err
		}
		if rest == "" || rest[0] != ')' {
			return 0, rest, errors.New("calculator: missing closing parenthesis")
		}
		return result, rest[1:], nil
	}
	end := 0
	for end < len(value) && ((value[end] >= '0' && value[end] <= '9') || value[end] == '.') {
		end++
	}
	if end == 0 {
		return 0, value, fmt.Errorf("calculator: expected number near %q", value)
	}
	number, err := strconv.ParseFloat(value[:end], 64)
	return number, value[end:], err
}
