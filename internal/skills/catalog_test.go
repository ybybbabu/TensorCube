package skills

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatalogListsAndReadsSkills(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "playwright", "---\nname: playwright\ndescription: Browser automation\n---\n\nUse Playwright.")
	writeSkill(t, root, "fallback", "# Fallback\n\nNo frontmatter.")
	catalog := NewCatalog(root)

	items, err := catalog.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Name != "fallback" || items[1].Name != "playwright" {
		t.Fatalf("items = %#v", items)
	}
	result, err := catalog.Read("playwright")
	if err != nil {
		t.Fatal(err)
	}
	if result.Description != "Browser automation" || !strings.Contains(result.Content, "Use Playwright") {
		t.Fatalf("result = %#v", result)
	}
}

func TestCatalogCreatesSkill(t *testing.T) {
	root := t.TempDir()
	catalog := NewCatalog(root)
	created, err := catalog.Create("release_notes", "Release note workflow", "Read the changes and prepare release notes.")
	if err != nil {
		t.Fatalf("create skill: %v", err)
	}
	if created.Name != "release_notes" || created.Description != "Release note workflow" {
		t.Fatalf("created skill = %#v", created)
	}
	read, err := catalog.Read("release_notes")
	if err != nil {
		t.Fatalf("read created skill: %v", err)
	}
	if !strings.Contains(read.Content, "name: release_notes") || !strings.Contains(read.Content, "Read the changes") {
		t.Fatalf("created content = %q", read.Content)
	}
	if _, err := catalog.Create("release_notes", "Duplicate", "body"); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("duplicate error = %v, want %v", err, ErrAlreadyExists)
	}
}

func TestResolvePromptRejectsUnknownSkillBeforeReturningPrompt(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "pdf", "---\nname: pdf\ndescription: PDF work\n---\nRead PDFs carefully.")
	catalog := NewCatalog(root)
	prompt, names, instructions, err := catalog.ResolvePromptWithInstructions("Please use $pdf and summarize this.")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != "pdf" ||
		!strings.Contains(prompt, "## Active Agent Skills (MANDATORY)") ||
		!strings.Contains(prompt, "Read PDFs carefully.") ||
		!strings.Contains(prompt, "## Original user request") ||
		!strings.Contains(prompt, "$pdf") ||
		!strings.Contains(instructions, "Read PDFs carefully.") {
		t.Fatalf("prompt=%q names=%v", prompt, names)
	}
	_, _, err = catalog.ResolvePrompt("Use $missing.")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestExtractReferencesDeduplicatesAndIgnoresMoney(t *testing.T) {
	got := ExtractReferences("Use $playwright $playwright and cost $20.")
	if len(got) != 1 || got[0] != "playwright" {
		t.Fatalf("got = %#v", got)
	}
}

func writeSkill(t *testing.T, root, name, content string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
