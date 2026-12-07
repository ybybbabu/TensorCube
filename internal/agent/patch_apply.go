package agent

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"voice-agent-system/internal/attachments"
)

type patchOperationKind string

const (
	patchUpdate patchOperationKind = "update"
	patchAdd    patchOperationKind = "add"
	patchDelete patchOperationKind = "delete"
)

type patchOperation struct {
	kind    patchOperationKind
	path    string
	moveTo  string
	hunks   []patchHunk
	content []string
}

type patchHunk struct {
	oldStart int
	lines    []patchLine
}

type patchLine struct {
	kind byte
	text string
}

type patchFileState struct {
	content []byte
	mode    fs.FileMode
	exists  bool
}

var patchHunkHeader = regexp.MustCompile(`^@@(?: -([0-9]+)(?:,[0-9]+)? \+[0-9]+(?:,[0-9]+)?)?(?: @@.*)?$`)

func applyPatchDocument(root, document string) (string, error) {
	return applyPatchDocumentWithAccess(root, document, false)
}

func applyPatchDocumentWithAccess(root, document string, allowAll bool) (string, error) {
	operations, err := parsePatchDocument(document)
	if err != nil {
		return "", err
	}
	if len(operations) == 0 {
		return "", errors.New("apply_patch: patch contains no file operations")
	}

	states := make(map[string]patchFileState)
	summaries := make([]string, 0, len(operations))
	for _, operation := range operations {
		path, err := resolvePatchPathWithAccess(root, operation.path, allowAll)
		if err != nil {
			return "", err
		}
		state, err := loadPatchFileState(path, states)
		if err != nil {
			return "", err
		}

		switch operation.kind {
		case patchAdd:
			if state.exists {
				return "", fmt.Errorf("apply_patch: file already exists: %s", operation.path)
			}
			content := strings.Join(operation.content, "\n")
			if len(operation.content) > 0 {
				content += "\n"
			}
			states[path] = patchFileState{content: []byte(content), mode: 0o600, exists: true}
			summaries = append(summaries, patchSummary("A", operation.path, "", len(operation.content), 0))
		case patchDelete:
			if !state.exists {
				return "", fmt.Errorf("apply_patch: file does not exist: %s", operation.path)
			}
			deletedLines, _ := splitPatchLines(state.content)
			deleted := len(deletedLines)
			states[path] = patchFileState{mode: state.mode}
			summaries = append(summaries, patchSummary("D", operation.path, "", 0, deleted))
		case patchUpdate:
			if !state.exists {
				return "", fmt.Errorf("apply_patch: file does not exist: %s", operation.path)
			}
			updated, err := applyPatchHunks(state.content, operation.hunks)
			if err != nil {
				return "", fmt.Errorf("apply_patch %s: %w", operation.path, err)
			}
			targetPath := path
			added, deleted := countPatchHunkLines(operation.hunks)
			summary := patchSummary("M", operation.path, "", added, deleted)
			if operation.moveTo != "" {
				targetPath, err = resolvePatchPathWithAccess(root, operation.moveTo, allowAll)
				if err != nil {
					return "", err
				}
				targetState, targetErr := loadPatchFileState(targetPath, states)
				if targetErr != nil {
					return "", targetErr
				}
				if targetState.exists {
					return "", fmt.Errorf("apply_patch: move target already exists: %s", operation.moveTo)
				}
				states[path] = patchFileState{mode: state.mode}
				summary = patchSummary("R", operation.path, operation.moveTo, added, deleted)
			}
			states[targetPath] = patchFileState{content: updated, mode: state.mode, exists: true}
			summaries = append(summaries, summary)
		default:
			return "", fmt.Errorf("apply_patch: unsupported operation %q", operation.kind)
		}
	}

	for path, state := range states {
		if state.exists {
			if err := writePatchFile(path, state.content, state.mode); err != nil {
				return "", err
			}
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("apply_patch remove %s: %w", path, err)
		}
	}
	return strings.Join(summaries, "\n"), nil
}

func parsePatchDocument(document string) ([]patchOperation, error) {
	lines := strings.Split(strings.ReplaceAll(document, "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "*** Begin Patch" {
		return nil, errors.New("apply_patch: patch must start with *** Begin Patch")
	}

	var operations []patchOperation
	for index := 1; index < len(lines); {
		line := lines[index]
		if line == "*** End Patch" {
			return operations, nil
		}
		switch {
		case strings.HasPrefix(line, "*** Update File: "):
			operation := patchOperation{kind: patchUpdate, path: strings.TrimSpace(strings.TrimPrefix(line, "*** Update File: "))}
			index++
			if index < len(lines) && strings.HasPrefix(lines[index], "*** Move to: ") {
				operation.moveTo = strings.TrimSpace(strings.TrimPrefix(lines[index], "*** Move to: "))
				index++
			}
			nextIndex, err := parseUpdateHunks(lines, index, &operation)
			if err != nil {
				return nil, err
			}
			index = nextIndex
			operations = append(operations, operation)
		case strings.HasPrefix(line, "*** Add File: "):
			operation := patchOperation{kind: patchAdd, path: strings.TrimSpace(strings.TrimPrefix(line, "*** Add File: "))}
			index++
			for index < len(lines) && !isPatchOperationHeader(lines[index]) && lines[index] != "*** End Patch" {
				if lines[index] == "*** End of File" || lines[index] == `\ No newline at end of file` {
					index++
					continue
				}
				if !strings.HasPrefix(lines[index], "+") {
					return nil, fmt.Errorf("apply_patch: invalid add-file line %q", lines[index])
				}
				operation.content = append(operation.content, strings.TrimPrefix(lines[index], "+"))
				index++
			}
			operations = append(operations, operation)
		case strings.HasPrefix(line, "*** Delete File: "):
			operation := patchOperation{kind: patchDelete, path: strings.TrimSpace(strings.TrimPrefix(line, "*** Delete File: "))}
			index++
			operations = append(operations, operation)
		case strings.TrimSpace(line) == "":
			index++
		default:
			return nil, fmt.Errorf("apply_patch: unexpected patch line %q", line)
		}
	}
	return nil, errors.New("apply_patch: patch is missing *** End Patch")
}

func parseUpdateHunks(lines []string, index int, operation *patchOperation) (int, error) {
	for index < len(lines) && !isPatchOperationHeader(lines[index]) && lines[index] != "*** End Patch" {
		if strings.TrimSpace(lines[index]) == "" {
			index++
			continue
		}
		match := patchHunkHeader.FindStringSubmatch(lines[index])
		if match == nil {
			return index, fmt.Errorf("apply_patch: invalid hunk header %q", lines[index])
		}
		oldStart := 1
		if match[1] != "" {
			parsed, err := strconv.Atoi(match[1])
			if err != nil {
				return index, fmt.Errorf("apply_patch: invalid hunk line %q: %w", lines[index], err)
			}
			oldStart = parsed
		}
		hunk := patchHunk{oldStart: oldStart}
		index++
		for index < len(lines) && !isPatchOperationHeader(lines[index]) && lines[index] != "*** End Patch" && !strings.HasPrefix(lines[index], "@@") {
			line := lines[index]
			if line == "*** End of File" || line == `\ No newline at end of file` {
				index++
				continue
			}
			if line == "" {
				return index, errors.New("apply_patch: empty hunk line is missing a prefix")
			}
			switch line[0] {
			case ' ', '+', '-':
				hunk.lines = append(hunk.lines, patchLine{kind: line[0], text: line[1:]})
				index++
			default:
				return index, fmt.Errorf("apply_patch: invalid hunk line %q", line)
			}
		}
		if len(hunk.lines) == 0 {
			return index, errors.New("apply_patch: hunk contains no lines")
		}
		operation.hunks = append(operation.hunks, hunk)
	}
	return index, nil
}

func isPatchOperationHeader(line string) bool {
	return strings.HasPrefix(line, "*** Update File: ") ||
		strings.HasPrefix(line, "*** Add File: ") ||
		strings.HasPrefix(line, "*** Delete File: ")
}

func resolvePatchPath(root, value string) (string, error) {
	return resolvePatchPathWithAccess(root, value, false)
}

func resolvePatchPathWithAccess(root, value string, allowAll bool) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || value == "/dev/null" {
		return "", errors.New("apply_patch: file path is required")
	}
	target := filepath.Clean(value)
	if filepath.IsAbs(target) {
		target = filepath.Clean(target)
	} else {
		target = filepath.Join(root, target)
	}
	absolute, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	if attachments.IsManaged(absolute) {
		return "", errors.New("apply_patch: conversation attachments are read-only")
	}
	if allowAll {
		return absolute, nil
	}
	relative, err := filepath.Rel(root, absolute)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("apply_patch: path %q is outside the primary workspace", value)
	}
	return absolute, nil
}

func loadPatchFileState(path string, pending map[string]patchFileState) (patchFileState, error) {
	if state, ok := pending[path]; ok {
		return state, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return patchFileState{}, nil
		}
		return patchFileState{}, fmt.Errorf("apply_patch read %s: %w", path, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return patchFileState{}, fmt.Errorf("apply_patch stat %s: %w", path, err)
	}
	return patchFileState{content: data, mode: info.Mode(), exists: true}, nil
}

func applyPatchHunks(content []byte, hunks []patchHunk) ([]byte, error) {
	lines, finalNewline := splitPatchLines(content)
	searchFrom := 0
	for _, hunk := range hunks {
		oldLines := make([]string, 0, len(hunk.lines))
		newLines := make([]string, 0, len(hunk.lines))
		for _, line := range hunk.lines {
			if line.kind != '+' {
				oldLines = append(oldLines, line.text)
			}
			if line.kind != '-' {
				newLines = append(newLines, line.text)
			}
		}
		expected := hunk.oldStart - 1
		if expected < searchFrom {
			expected = searchFrom
		}
		position := findPatchLines(lines, oldLines, expected)
		if position < 0 {
			return nil, fmt.Errorf("hunk context was not found near line %d", hunk.oldStart)
		}
		replaced := make([]string, 0, len(lines)-len(oldLines)+len(newLines))
		replaced = append(replaced, lines[:position]...)
		replaced = append(replaced, newLines...)
		replaced = append(replaced, lines[position+len(oldLines):]...)
		lines = replaced
		searchFrom = position + len(newLines)
	}
	result := strings.Join(lines, "\n")
	if finalNewline {
		result += "\n"
	}
	return []byte(result), nil
}

func findPatchLines(lines, wanted []string, start int) int {
	if len(wanted) == 0 {
		if start < 0 {
			return 0
		}
		if start > len(lines) {
			return len(lines)
		}
		return start
	}
	for _, candidate := range []int{start, 0} {
		for index := candidate; index+len(wanted) <= len(lines); index++ {
			matches := true
			for offset := range wanted {
				if lines[index+offset] != wanted[offset] {
					matches = false
					break
				}
			}
			if matches {
				return index
			}
		}
	}
	return -1
}

// patchSummary renders one file operation for the tool result. The leading
// JSON object carries the machine-readable facts (path and +/- line counts)
// the UI uses to render a clickable per-file row; the plain-text tail keeps
// the result readable for the model and for plain logs.
func patchSummary(status, path, moveTo string, additions, deletions int) string {
	target := path
	if moveTo != "" {
		target = moveTo
	}
	if moveTo != "" {
		return fmt.Sprintf(`{"status":"%s","path":%q,"moveFrom":%q,"additions":%d,"deletions":%d} %s %s -> %s (+%d/-%d)`, status, target, path, additions, deletions, status, path, moveTo, additions, deletions)
	}
	return fmt.Sprintf(`{"status":"%s","path":%q,"additions":%d,"deletions":%d} %s %s (+%d/-%d)`, status, target, additions, deletions, status, path, additions, deletions)
}

// countPatchHunkLines totals added and removed lines across a file's hunks.
func countPatchHunkLines(hunks []patchHunk) (added, deleted int) {
	for _, hunk := range hunks {
		for _, line := range hunk.lines {
			switch line.kind {
			case '+':
				added++
			case '-':
				deleted++
			}
		}
	}
	return added, deleted
}

func splitPatchLines(content []byte) ([]string, bool) {
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	finalNewline := strings.HasSuffix(text, "\n")
	if finalNewline {
		text = strings.TrimSuffix(text, "\n")
	}
	if text == "" {
		return nil, finalNewline
	}
	return strings.Split(text, "\n"), finalNewline
}

func writePatchFile(path string, content []byte, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("apply_patch mkdir %s: %w", path, err)
	}
	if mode.Perm() == 0 {
		mode = 0o600
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".apply-patch-*")
	if err != nil {
		return fmt.Errorf("apply_patch temp file %s: %w", path, err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(mode.Perm()); err != nil {
		_ = temp.Close()
		return fmt.Errorf("apply_patch chmod %s: %w", path, err)
	}
	if _, err := temp.Write(content); err != nil {
		_ = temp.Close()
		return fmt.Errorf("apply_patch write %s: %w", path, err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("apply_patch close %s: %w", path, err)
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("apply_patch replace %s: %w", path, err)
	}
	return nil
}
