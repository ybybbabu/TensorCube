package conversation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"voice-agent-system/internal/branding"
)

const (
	workspaceModeDirect   = "direct"
	workspaceModeWorktree = "worktree"
)

func provisionWorkspace(ctx context.Context, input Workspace) (WorkspaceDirectory, []WorkspaceDirectory, func(), error) {
	primaryInput := WorkspaceDirectory{SourcePath: strings.TrimSpace(input.PrimaryWorkingDir), Mode: input.PrimaryMode}
	if primaryInput.SourcePath != "" && primaryInput.Mode == "" {
		primaryInput.Mode = workspaceModeDirect
	}
	additionalInputs := make([]WorkspaceDirectory, 0, len(input.AdditionalWorkingDirs))
	for index, path := range input.AdditionalWorkingDirs {
		mode := workspaceModeDirect
		if index < len(input.AdditionalModes) && input.AdditionalModes[index] != "" {
			mode = input.AdditionalModes[index]
		}
		additionalInputs = append(additionalInputs, WorkspaceDirectory{SourcePath: strings.TrimSpace(path), Mode: mode})
	}
	if primaryInput.SourcePath == "" && len(additionalInputs) == 0 {
		return WorkspaceDirectory{}, nil, func() {}, nil
	}

	root := ""
	created := make([]WorkspaceDirectory, 0, len(additionalInputs)+1)
	cleanup := func() {
		for index := len(created) - 1; index >= 0; index-- {
			_ = gitWorktreeRemove(context.Background(), created[index])
		}
		if root != "" {
			_ = os.RemoveAll(root)
		}
	}
	provision := func(input WorkspaceDirectory, name string) (WorkspaceDirectory, error) {
		if input.SourcePath == "" {
			return WorkspaceDirectory{}, nil
		}
		source, err := filepath.Abs(filepath.Clean(input.SourcePath))
		if err != nil {
			return WorkspaceDirectory{}, err
		}
		switch input.Mode {
		case "", workspaceModeDirect:
			info, statErr := os.Stat(source)
			if statErr != nil {
				return WorkspaceDirectory{}, fmt.Errorf("workspace source %q is not available: %w", source, statErr)
			}
			if !info.IsDir() {
				return WorkspaceDirectory{}, fmt.Errorf("workspace source %q is not a directory", source)
			}
			return WorkspaceDirectory{SourcePath: source, Mode: workspaceModeDirect, WorkingDir: source}, nil
		case workspaceModeWorktree:
			if root == "" {
				home, homeErr := os.UserHomeDir()
				if homeErr != nil {
					return WorkspaceDirectory{}, fmt.Errorf("resolve workspace directory: %w", homeErr)
				}
				hash, hashErr := workspaceHash()
				if hashErr != nil {
					return WorkspaceDirectory{}, hashErr
				}
				root = filepath.Join(home, branding.HomeDirectory(), "workspaces", hash)
			}
			target := filepath.Join(root, name)
			if err := gitWorktreeAdd(ctx, source, target); err != nil {
				return WorkspaceDirectory{}, err
			}
			dir := WorkspaceDirectory{SourcePath: source, Mode: workspaceModeWorktree, WorkingDir: target, WorktreePath: target}
			created = append(created, dir)
			return dir, nil
		default:
			return WorkspaceDirectory{}, fmt.Errorf("unsupported workspace mode %q", input.Mode)
		}
	}
	primary, err := provision(primaryInput, "primary")
	if err != nil {
		cleanup()
		return WorkspaceDirectory{}, nil, func() {}, err
	}
	additional := make([]WorkspaceDirectory, 0, len(additionalInputs))
	for index, item := range additionalInputs {
		dir, provisionErr := provision(item, fmt.Sprintf("additional-%d", index+1))
		if provisionErr != nil {
			cleanup()
			return WorkspaceDirectory{}, nil, func() {}, provisionErr
		}
		if dir.SourcePath != "" {
			additional = append(additional, dir)
		}
	}
	return primary, additional, cleanup, nil
}

func workingDirectories(items []WorkspaceDirectory) []string {
	result := make([]string, 0, len(items))
	for _, item := range items {
		if item.WorkingDir != "" {
			result = append(result, item.WorkingDir)
		}
	}
	return result
}

func removeConversationWorktrees(ctx context.Context, conv Conversation) error {
	items := append([]WorkspaceDirectory{conv.PrimaryWorkspace}, conv.AdditionalWorkspaces...)
	for _, item := range items {
		if item.Mode == workspaceModeWorktree && item.WorktreePath != "" {
			if err := gitWorktreeRemove(ctx, item); err != nil {
				return err
			}
		}
	}
	return nil
}

func gitWorktreeAdd(ctx context.Context, source, target string) error {
	info, err := os.Stat(source)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("workspace source %q is not a directory", source)
	}
	check := exec.CommandContext(ctx, "git", "-C", source, "rev-parse", "--is-inside-work-tree")
	if output, err := check.CombinedOutput(); err != nil || strings.TrimSpace(string(output)) != "true" {
		return fmt.Errorf("workspace source %q is not a Git working tree", source)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("create worktree parent: %w", err)
	}
	command := exec.CommandContext(ctx, "git", "-C", source, "worktree", "add", "--detach", target, "HEAD")
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("create worktree for %q: %s", source, strings.TrimSpace(string(output)))
	}
	return nil
}

func gitWorktreeRemove(ctx context.Context, item WorkspaceDirectory) error {
	if _, err := os.Stat(item.WorktreePath); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return fmt.Errorf("inspect worktree %q: %w", item.WorktreePath, err)
	}
	command := exec.CommandContext(ctx, "git", "-C", item.SourcePath, "worktree", "remove", "--force", item.WorktreePath)
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("remove worktree %q: %s", item.WorktreePath, strings.TrimSpace(string(output)))
	}
	return os.RemoveAll(item.WorktreePath)
}

func workspaceHash() (string, error) {
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate workspace hash: %w", err)
	}
	return hex.EncodeToString(raw), nil
}
