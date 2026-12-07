package workspacechanges

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

var ErrNotGitWorktree = errors.New("workspace is not a git worktree")

// Tracker records the primary workspace state before an agent turn and
// computes the files changed by that turn when it completes.
type Tracker struct {
	scopeRoot string
	gitRoot   string
	baseline  map[string]fileState
}

type fileState struct {
	exists bool
	data   []byte
}

type ChangeSet struct {
	Files     []FileChange `json:"files"`
	Additions int          `json:"additions"`
	Deletions int          `json:"deletions"`
}

type FileChange struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Diff      string `json:"diff"`
}

// Capture takes a lightweight snapshot of files that are already dirty. Clean
// files are read from HEAD only if the agent changes them later.
func Capture(ctx context.Context, root string) (*Tracker, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, ErrNotGitWorktree
	}
	scopeRoot, err := filepath.Abs(root)
	if err != nil || scopeRoot == "" {
		return nil, err
	}
	scopeRoot, err = filepath.EvalSymlinks(scopeRoot)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(scopeRoot)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("workspace %q is not a directory", scopeRoot)
	}
	gitRoot, err := gitTopLevel(ctx, scopeRoot)
	tracker := &Tracker{
		scopeRoot: scopeRoot,
		gitRoot:   gitRoot,
		baseline:  make(map[string]fileState),
	}
	if err != nil {
		tracker.gitRoot = ""
		if err := tracker.captureDirectorySnapshot(); err != nil {
			return nil, err
		}
		return tracker, nil
	}
	status, statusErr := gitStatus(ctx, gitRoot)
	if statusErr != nil {
		return nil, statusErr
	}
	for _, path := range statusPaths(status) {
		if tracker.inScope(path) {
			tracker.baseline[path] = tracker.readCurrent(path)
		}
	}
	return tracker, nil
}

// Collect compares the current workspace with the captured turn baseline.
// Git worktrees use Git status to find candidates. Plain directories use a
// recursive file snapshot, which keeps per-turn changes available for static
// workspaces that have no repository metadata.
func (t *Tracker) Collect(ctx context.Context) (ChangeSet, error) {
	if t == nil {
		return ChangeSet{}, nil
	}
	current := make(map[string]struct{})
	if t.gitRoot != "" {
		status, err := gitStatus(ctx, t.gitRoot)
		if err != nil {
			return ChangeSet{}, err
		}
		for _, path := range statusPaths(status) {
			if t.inScope(path) {
				current[path] = struct{}{}
			}
		}
	} else {
		currentFiles := make(map[string]fileState)
		if err := t.captureDirectorySnapshotInto(currentFiles); err != nil {
			return ChangeSet{}, err
		}
		for path := range currentFiles {
			current[path] = struct{}{}
		}
	}
	candidates := make(map[string]struct{}, len(t.baseline)+len(current))
	for path := range t.baseline {
		candidates[path] = struct{}{}
	}
	for path := range current {
		candidates[path] = struct{}{}
	}

	paths := make([]string, 0, len(candidates))
	for path := range candidates {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	result := ChangeSet{Files: make([]FileChange, 0, len(paths))}
	for _, path := range paths {
		before, ok := t.baseline[path]
		if !ok {
			before = t.readHEAD(ctx, path)
		}
		after := t.readCurrent(path)
		if fileStatesEqual(before, after) {
			continue
		}
		change := FileChange{Path: t.displayPath(path), Status: changeStatus(before.exists, after.exists)}
		change.Diff, change.Additions, change.Deletions = renderDiff(t.displayPath(path), before, after)
		result.Files = append(result.Files, change)
		result.Additions += change.Additions
		result.Deletions += change.Deletions
	}
	return result, nil
}

// Block returns the persisted assistant block representation used by the
// conversation metadata and the frontend generative message renderer.
func (c ChangeSet) Block() map[string]any {
	return map[string]any{
		"kind":      "file_changes",
		"files":     c.Files,
		"additions": c.Additions,
		"deletions": c.Deletions,
	}
}

func gitTopLevel(ctx context.Context, root string) (string, error) {
	output, err := runGit(ctx, root, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	top, err := filepath.Abs(strings.TrimSpace(output))
	if err != nil || top == "" {
		return "", ErrNotGitWorktree
	}
	top, err = filepath.EvalSymlinks(top)
	if err != nil {
		return "", err
	}
	return top, nil
}

func gitStatus(ctx context.Context, root string) ([]byte, error) {
	command := exec.CommandContext(ctx, "git", "-C", root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	output, err := command.Output()
	if err != nil {
		return nil, err
	}
	return output, nil
}

func runGit(ctx context.Context, root string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	output, err := command.Output()
	if err != nil {
		return "", err
	}
	return string(output), nil
}

func statusPaths(output []byte) []string {
	parts := bytes.Split(output, []byte{0})
	paths := make([]string, 0, len(parts))
	for index := 0; index < len(parts); index++ {
		entry := string(parts[index])
		if len(entry) < 4 {
			continue
		}
		path := filepath.Clean(entry[3:])
		if path == "." || path == "" {
			continue
		}
		paths = append(paths, path)
		if entry[0] == 'R' || entry[0] == 'C' || entry[1] == 'R' || entry[1] == 'C' {
			if index+1 < len(parts) && len(parts[index+1]) > 0 {
				index++
				renamed := filepath.Clean(string(parts[index]))
				if renamed != "." && renamed != "" {
					paths = append(paths, renamed)
				}
			}
		}
	}
	return paths
}

func (t *Tracker) inScope(repoPath string) bool {
	absolute := filepath.Join(t.gitRoot, repoPath)
	relative, err := filepath.Rel(t.scopeRoot, absolute)
	if err != nil {
		return false
	}
	return relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func (t *Tracker) displayPath(repoPath string) string {
	if t.gitRoot == "" {
		return filepath.ToSlash(repoPath)
	}
	absolute := filepath.Join(t.gitRoot, repoPath)
	relative, err := filepath.Rel(t.scopeRoot, absolute)
	if err != nil || relative == "." {
		return filepath.ToSlash(repoPath)
	}
	return filepath.ToSlash(relative)
}

func (t *Tracker) readCurrent(repoPath string) fileState {
	root := t.gitRoot
	if root == "" {
		root = t.scopeRoot
	}
	data, err := os.ReadFile(filepath.Join(root, repoPath))
	if err != nil {
		return fileState{}
	}
	return fileState{exists: true, data: data}
}

func (t *Tracker) readHEAD(ctx context.Context, repoPath string) fileState {
	if t.gitRoot == "" {
		return fileState{}
	}
	output, err := runGit(ctx, t.gitRoot, "show", "HEAD:"+filepath.ToSlash(repoPath))
	if err != nil {
		return fileState{}
	}
	return fileState{exists: true, data: []byte(output)}
}

func (t *Tracker) captureDirectorySnapshot() error {
	return t.captureDirectorySnapshotInto(t.baseline)
}

func (t *Tracker) captureDirectorySnapshotInto(target map[string]fileState) error {
	return filepath.WalkDir(t.scopeRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != t.scopeRoot && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		relative, err := filepath.Rel(t.scopeRoot, path)
		if err != nil || relative == "." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return nil
		}
		target[filepath.Clean(relative)] = t.readCurrent(filepath.Clean(relative))
		return nil
	})
}

func fileStatesEqual(left, right fileState) bool {
	return left.exists == right.exists && bytes.Equal(left.data, right.data)
}

func changeStatus(before, after bool) string {
	switch {
	case !before && after:
		return "added"
	case before && !after:
		return "deleted"
	default:
		return "modified"
	}
}

func renderDiff(path string, before, after fileState) (string, int, int) {
	if !utf8.Valid(before.data) || !utf8.Valid(after.data) {
		return "Binary files differ", 0, 0
	}
	tempDir, err := os.MkdirTemp("", "workspace-diff-")
	if err != nil {
		return "Unable to render diff", 0, 0
	}
	defer os.RemoveAll(tempDir)
	beforePath := filepath.Join(tempDir, "before")
	afterPath := filepath.Join(tempDir, "after")
	if err := os.WriteFile(beforePath, before.data, 0o600); err != nil {
		return "Unable to render diff", 0, 0
	}
	if err := os.WriteFile(afterPath, after.data, 0o600); err != nil {
		return "Unable to render diff", 0, 0
	}
	command := exec.Command("git", "diff", "--no-index", "--no-color", "--unified=3", "--", beforePath, afterPath)
	output, commandErr := command.CombinedOutput()
	if commandErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(commandErr, &exitErr) || exitErr.ExitCode() > 1 {
			return "Unable to render diff", 0, 0
		}
	}
	lines := strings.Split(strings.TrimSuffix(string(output), "\n"), "\n")
	additions, deletions := 0, 0
	for _, line := range lines {
		if strings.HasPrefix(line, "+++ ") || strings.HasPrefix(line, "--- ") {
			continue
		}
		if strings.HasPrefix(line, "+") {
			additions++
		}
		if strings.HasPrefix(line, "-") {
			deletions++
		}
	}
	display := filepath.ToSlash(path)
	var builder strings.Builder
	builder.WriteString(fmt.Sprintf("diff --git a/%s b/%s\n", display, display))
	if !before.exists {
		builder.WriteString("new file\n")
	}
	if !after.exists {
		builder.WriteString("deleted file\n")
	}
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "diff --git "), strings.HasPrefix(line, "index "), strings.HasPrefix(line, "new file mode"), strings.HasPrefix(line, "deleted file mode"):
			continue
		case strings.HasPrefix(line, "--- "):
			builder.WriteString("--- ")
			if before.exists {
				builder.WriteString("a/" + display)
			} else {
				builder.WriteString("/dev/null")
			}
		case strings.HasPrefix(line, "+++ "):
			builder.WriteString("+++ ")
			if after.exists {
				builder.WriteString("b/" + display)
			} else {
				builder.WriteString("/dev/null")
			}
		default:
			builder.WriteString(line)
		}
		builder.WriteByte('\n')
	}
	return strings.TrimSuffix(builder.String(), "\n"), additions, deletions
}
