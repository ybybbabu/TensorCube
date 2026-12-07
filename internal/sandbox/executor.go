package sandbox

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

	"voice-agent-system/internal/attachments"
	"voice-agent-system/internal/branding"
	"voice-agent-system/internal/provider"
)

const (
	modeWorkspace = "workspace"
	modeHost      = "host"
	backendSRT    = "srt"
)

type Config struct {
	Enabled           bool
	Backend           string
	Mode              string
	Network           string
	Runner            string
	Node              string
	FailClosed        bool
	SSHAgent          bool
	SSHHost           bool
	FileAccess        provider.FileAccessPolicy
	WriteRoots        []string
	AttachmentOwnerID string
}

type Executor struct {
	config Config
}

func New(config Config) *Executor {
	if strings.TrimSpace(config.Backend) == "" {
		config.Backend = backendSRT
	}
	if strings.TrimSpace(config.Mode) == "" {
		config.Mode = modeWorkspace
	}
	if strings.TrimSpace(config.Network) == "" {
		config.Network = "none"
	}
	if strings.TrimSpace(config.Node) == "" {
		config.Node = "node"
	}
	return &Executor{config: config}
}

func Disabled() *Executor {
	return New(Config{Mode: modeHost, FailClosed: false})
}

func (e *Executor) Enabled() bool {
	return e != nil && e.config.Enabled && e.config.Mode != modeHost
}

// Network returns the effective network policy used for sandboxed commands.
// MCP processes use the same policy so one user setting governs both paths.
func (e *Executor) Network() string {
	if e == nil || strings.TrimSpace(e.config.Network) == "" {
		return "none"
	}
	return e.config.Network
}

// WithNetwork returns an executor that keeps the same sandbox backend while
// overriding the network policy for one Agent run.
func (e *Executor) WithNetwork(network string) *Executor {
	if e == nil {
		return nil
	}
	config := e.config
	if strings.TrimSpace(network) != "" {
		config.Network = network
	}
	return New(config)
}

// WithSSHAgent controls whether the host SSH agent may be forwarded into the
// sandboxed command. It never exposes private key files.
func (e *Executor) WithSSHAgent(enabled bool) *Executor {
	if e == nil {
		return nil
	}
	config := e.config
	config.SSHAgent = enabled
	if enabled {
		config.SSHHost = false
	}
	return New(config)
}

// WithHostSSH allows a sandboxed command to read the host SSH configuration
// and keys. The command may also use a discovered host SSH agent socket.
func (e *Executor) WithHostSSH(enabled bool) *Executor {
	if e == nil {
		return nil
	}
	config := e.config
	config.SSHHost = enabled
	if enabled {
		config.SSHAgent = true
	}
	return New(config)
}

func (e *Executor) WithFileAccess(policy provider.FileAccessPolicy, roots []string) *Executor {
	if e == nil {
		e = Disabled()
	}
	config := e.config
	config.FileAccess = policy
	config.WriteRoots = append([]string(nil), roots...)
	return New(config)
}

func (e *Executor) WithAttachmentAccess(ownerID string) *Executor {
	config := e.config
	config.AttachmentOwnerID = ownerID
	return New(config)
}

func (e *Executor) Command(ctx context.Context, cwd string, env []string, command string, args ...string) (*exec.Cmd, error) {
	return e.commandWithOptions(ctx, cwd, env, e.config.Network, e.sshMode(), command, args...)
}

// CommandWithNetwork starts a command with a per-process network policy.
// This is used by MCP processes because their upstream service often needs
// network access, while shell execution keeps the global default.
func (e *Executor) CommandWithNetwork(ctx context.Context, cwd string, env []string, network string, command string, args ...string) (*exec.Cmd, error) {
	return e.commandWithOptions(ctx, cwd, env, network, "none", command, args...)
}

func (e *Executor) sshMode() string {
	if e.config.SSHHost {
		return "host"
	}
	if e.config.SSHAgent {
		return "agent"
	}
	return "none"
}

func (e *Executor) commandWithOptions(ctx context.Context, cwd string, env []string, network string, sshMode string, command string, args ...string) (*exec.Cmd, error) {
	if e == nil || !e.Enabled() {
		return directCommand(ctx, cwd, env, command, args...), nil
	}
	if e.config.Backend != backendSRT {
		return nil, fmt.Errorf("sandbox backend %q is not supported", e.config.Backend)
	}
	if runtime.GOOS == "windows" && e.config.Mode == modeHost {
		return directCommand(ctx, cwd, env, command, args...), nil
	}
	runner, err := e.runnerPath()
	if err != nil {
		if e.config.FailClosed {
			return nil, err
		}
		return directCommand(ctx, cwd, env, command, args...), nil
	}
	cwd, err = filepath.Abs(strings.TrimSpace(cwd))
	if err != nil || cwd == "" {
		return nil, errors.New("sandbox working directory is required")
	}
	if info, statErr := os.Stat(cwd); statErr != nil || !info.IsDir() {
		return nil, fmt.Errorf("sandbox working directory is unavailable: %s", cwd)
	}
	if env == nil {
		env = os.Environ()
	}
	if sshMode == "none" {
		env = withoutEnvironmentValue(env, "SSH_AUTH_SOCK")
	}
	network = strings.TrimSpace(network)
	if network == "" {
		network = e.config.Network
	}
	if network == "" {
		network = "none"
	}
	runnerArgs := []string{runner, "--cwd", cwd, "--network", network}
	policy, err := provider.NormalizeFileAccess(e.config.FileAccess)
	if err != nil {
		return nil, err
	}
	attachmentRoot, attachmentReadRoot := attachments.SandboxPaths(e.config.AttachmentOwnerID)
	filesystem, err := json.Marshal(struct {
		provider.FileAccessPolicy
		WorkspaceRoots     []string `json:"workspace_roots"`
		AttachmentRoot     string   `json:"attachment_root,omitempty"`
		AttachmentReadRoot string   `json:"attachment_read_root,omitempty"`
	}{policy, e.config.WriteRoots, attachmentRoot, attachmentReadRoot})
	if err != nil {
		return nil, err
	}
	runnerArgs = append(runnerArgs, "--file-access", string(filesystem))
	if sshMode == "agent" {
		runnerArgs = append(runnerArgs, "--ssh-agent")
	}
	if sshMode == "host" {
		runnerArgs = append(runnerArgs, "--ssh-host")
	}
	runnerArgs = append(runnerArgs, "--")
	runnerArgs = append(runnerArgs, command)
	runnerArgs = append(runnerArgs, args...)
	node := strings.TrimSpace(os.Getenv(branding.Env("SANDBOX_NODE")))
	if node == "" {
		node = e.config.Node
	}
	child := exec.CommandContext(ctx, node, runnerArgs...)
	child.Dir = cwd
	child.Env = env
	return child, nil
}

func withoutEnvironmentValue(env []string, key string) []string {
	filtered := make([]string, 0, len(env))
	prefix := key + "="
	for _, value := range env {
		if strings.HasPrefix(value, prefix) {
			continue
		}
		filtered = append(filtered, value)
	}
	return filtered
}

func (e *Executor) runnerPath() (string, error) {
	if value := strings.TrimSpace(e.config.Runner); value != "" {
		return resolveRunnerPath(value)
	}
	if value := strings.TrimSpace(os.Getenv(branding.Env("SANDBOX_RUNNER"))); value != "" {
		return resolveRunnerPath(value)
	}
	return "", errors.New("sandbox runner is not configured")
}

func resolveRunnerPath(value string) (string, error) {
	path := strings.TrimSpace(value)
	if path == "" {
		return "", errors.New("sandbox runner is not configured")
	}
	if !filepath.IsAbs(path) {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return "", fmt.Errorf("sandbox runner %q is unavailable: %w", value, err)
		}
		path = absolute
	}
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("sandbox runner %q is unavailable: %w", value, err)
	}
	return path, nil
}

func directCommand(ctx context.Context, cwd string, env []string, command string, args ...string) *exec.Cmd {
	child := exec.CommandContext(ctx, command, args...)
	child.Dir = cwd
	child.Env = env
	return child
}
