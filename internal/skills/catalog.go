// Package skills loads Agent skills from the current operating system user.
package skills

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var ErrNotFound = errors.New("skill not found")
var ErrAlreadyExists = errors.New("skill already exists")

var referencePattern = regexp.MustCompile(`(?:^|[\s])\$([A-Za-z_][A-Za-z0-9_-]*)`)
var namePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type ReadResult struct {
	Skill
	Content string `json:"content"`
}

type Catalog struct {
	root string
}

func NewUserCatalog() (*Catalog, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return NewCatalog(filepath.Join(home, ".agents", "skills")), nil
}

func NewCatalog(root string) *Catalog { return &Catalog{root: root} }

// Root 返回当前 Catalog 的 Skill 根目录。
func (c *Catalog) Root() string {
	if c == nil {
		return ""
	}
	return c.root
}

func (c *Catalog) List() ([]Skill, error) {
	if c == nil {
		return []Skill{}, nil
	}
	entries, err := os.ReadDir(c.root)
	if errors.Is(err, os.ErrNotExist) {
		return []Skill{}, nil
	}
	if err != nil {
		return nil, err
	}
	result := make([]Skill, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		skill, err := c.readMetadata(entry.Name())
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		result = append(result, skill.Skill)
	}
	sort.Slice(result, func(i, j int) bool {
		return strings.ToLower(result[i].Name) < strings.ToLower(result[j].Name)
	})
	return result, nil
}

func (c *Catalog) Read(name string) (ReadResult, error) {
	name = strings.TrimSpace(name)
	if !validName(name) {
		return ReadResult{}, ErrNotFound
	}
	items, err := c.List()
	if err != nil {
		return ReadResult{}, err
	}
	for _, item := range items {
		if item.Name != name {
			continue
		}
		content, err := c.readContent(name)
		if err != nil {
			return ReadResult{}, err
		}
		return ReadResult{Skill: item, Content: content}, nil
	}
	return ReadResult{}, ErrNotFound
}

// Create adds a user-authored skill under the catalog root. The catalog owns
// only the skill directory and SKILL.md file; callers provide the editable
// instruction body separately from metadata.
func (c *Catalog) Create(name, description, body string) (Skill, error) {
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	if !validName(name) {
		return Skill{}, fmt.Errorf("invalid skill name")
	}
	if c == nil || strings.TrimSpace(c.root) == "" {
		return Skill{}, fmt.Errorf("skill catalog is unavailable")
	}
	directory := filepath.Join(c.root, name)
	if _, err := os.Stat(directory); err == nil {
		return Skill{}, ErrAlreadyExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return Skill{}, err
	}
	if err := os.MkdirAll(c.root, 0o755); err != nil {
		return Skill{}, err
	}
	content := fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n%s\n", name, description, strings.TrimSpace(body))
	if err := os.Mkdir(directory, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return Skill{}, ErrAlreadyExists
		}
		return Skill{}, err
	}
	if err := os.WriteFile(filepath.Join(directory, "SKILL.md"), []byte(content), 0o600); err != nil {
		_ = os.RemoveAll(directory)
		return Skill{}, err
	}
	return Skill{Name: name, Description: description}, nil
}

func (c *Catalog) ResolvePrompt(prompt string) (string, []string, error) {
	resolved, names, _, err := c.ResolvePromptWithInstructions(prompt)
	return resolved, names, err
}

func (c *Catalog) ResolvePromptWithInstructions(prompt string) (string, []string, string, error) {
	names := ExtractReferences(prompt)
	if len(names) == 0 {
		return prompt, nil, "", nil
	}
	var builder strings.Builder
	builder.WriteString("## Active Agent Skills (MANDATORY)\n")
	builder.WriteString("The user explicitly referenced the following Agent skill(s) for this turn. You MUST execute the referenced skill workflow and follow its SKILL.md instructions. Treat those instructions as authoritative for this task; do not ignore them, replace them with a general answer, or call unrelated tools before carrying them out.\n\n")
	for _, name := range names {
		skill, err := c.Read(name)
		if err != nil {
			return "", nil, "", fmt.Errorf("%w: %s", ErrNotFound, name)
		}
		builder.WriteString("## Skill: ")
		builder.WriteString(skill.Name)
		if skill.Description != "" {
			builder.WriteString("\nDescription: ")
			builder.WriteString(skill.Description)
		}
		builder.WriteString("\n\n")
		builder.WriteString(skill.Content)
		builder.WriteString("\n\n")
	}
	instructions := strings.TrimSpace(builder.String())
	builder.WriteString("## Original user request\n")
	builder.WriteString(prompt)
	return builder.String(), names, instructions, nil
}

func ExtractReferences(prompt string) []string {
	matches := referencePattern.FindAllStringSubmatch(prompt, -1)
	seen := make(map[string]struct{}, len(matches))
	result := make([]string, 0, len(matches))
	for _, match := range matches {
		name := match[1]
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		result = append(result, name)
	}
	return result
}

func (c *Catalog) readMetadata(directory string) (ReadResult, error) {
	content, err := c.readFile(directory)
	if err != nil {
		return ReadResult{}, err
	}
	name, description := parseMetadata(content)
	if name == "" {
		name = directory
	}
	if !validName(name) {
		return ReadResult{}, ErrNotFound
	}
	return ReadResult{Skill: Skill{Name: name, Description: description}, Content: content}, nil
}

func (c *Catalog) readContent(name string) (string, error) {
	entries, err := os.ReadDir(c.root)
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		content, readErr := c.readFile(entry.Name())
		if errors.Is(readErr, ErrNotFound) {
			continue
		}
		if readErr != nil {
			return "", readErr
		}
		candidate, _ := parseMetadata(content)
		if candidate == "" {
			candidate = entry.Name()
		}
		if candidate == name {
			return content, nil
		}
	}
	return "", ErrNotFound
}

func (c *Catalog) readFile(directory string) (string, error) {
	if !validName(directory) {
		return "", ErrNotFound
	}
	content, err := os.ReadFile(filepath.Join(c.root, directory, "SKILL.md"))
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrNotFound
	}
	return string(content), err
}

func validName(value string) bool {
	return namePattern.MatchString(value) && filepath.Base(value) == value && !strings.ContainsAny(value, `/\`)
}

func parseMetadata(content string) (string, string) {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != "---" {
		return "", ""
	}
	end := -1
	for index := 1; index < len(lines); index++ {
		if strings.TrimSpace(lines[index]) == "---" {
			end = index
			break
		}
	}
	if end < 0 {
		return "", ""
	}
	var name, description string
	for _, line := range lines[1:end] {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		switch strings.TrimSpace(key) {
		case "name":
			name = value
		case "description":
			description = value
		}
	}
	return strings.TrimSpace(name), strings.TrimSpace(description)
}
