package projectrules

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"voice-agent-system/internal/branding"
)

// Load returns the applicable project instructions for a working directory.
// Rules are loaded from the user's agent directory and from the working
// directory up through its ancestors. More specific directory rules appear
// later and therefore take precedence during model interpretation.
func Load(workingDir string) string {
	root := strings.TrimSpace(workingDir)
	if root == "" {
		return ""
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return ""
	}
	info, err := os.Stat(root)
	if err != nil {
		return ""
	}
	if !info.IsDir() {
		root = filepath.Dir(root)
	}

	paths := make([]string, 0, 8)
	if home, homeErr := os.UserHomeDir(); homeErr == nil {
		paths = append(paths, filepath.Join(home, ".agents", "AGENTS.md"))
		paths = append(paths, filepath.Join(home, ".agents", "CLAUDE.md"))
	}

	ancestors := make([]string, 0, 8)
	for current := root; ; current = filepath.Dir(current) {
		ancestors = append(ancestors, current)
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
	}
	for index := len(ancestors) - 1; index >= 0; index-- {
		current := ancestors[index]
		paths = append(paths,
			filepath.Join(current, "AGENTS.md"),
			filepath.Join(current, "CLAUDE.md"),
			filepath.Join(current, ".agents", "AGENTS.md"),
		)
	}

	var sections []string
	seen := make(map[string]struct{})
	for _, path := range paths {
		absolute, err := filepath.Abs(path)
		if err != nil {
			continue
		}
		if _, ok := seen[absolute]; ok {
			continue
		}
		seen[absolute] = struct{}{}
		content, err := os.ReadFile(absolute)
		if errors.Is(err, os.ErrNotExist) || err != nil {
			continue
		}
		text := strings.TrimSpace(string(content))
		if text == "" {
			continue
		}
		sections = append(sections, "### "+absolute+"\n\n"+text)
	}
	if len(sections) == 0 {
		return ""
	}
	return "## Project instructions\n\nThe following project instructions apply to this task. Follow the more specific instructions when they conflict with broader ones.\n\n" + strings.Join(sections, "\n\n")
}

// LoadCustom reads explicit project instructions without mixing in
// repository AGENTS.md/CLAUDE.md rules. The file is inherited from ancestors,
// with more specific project files appended later.
func LoadCustom(workingDir string) string {
	root := strings.TrimSpace(workingDir)
	if root == "" {
		return ""
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return ""
	}
	if info, statErr := os.Stat(root); statErr == nil && !info.IsDir() {
		root = filepath.Dir(root)
	}
	var ancestors []string
	for current := root; ; current = filepath.Dir(current) {
		ancestors = append(ancestors, current)
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
	}
	var sections []string
	for index := len(ancestors) - 1; index >= 0; index-- {
		path := CustomPath(ancestors[index])
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			continue
		}
		if text := strings.TrimSpace(string(content)); text != "" {
			sections = append(sections, "### "+path+"\n\n"+text)
		}
	}
	return strings.Join(sections, "\n\n")
}

func CustomPath(projectDir string) string {
	return filepath.Join(projectDir, branding.HomeDirectory(), "instructions.md")
}
