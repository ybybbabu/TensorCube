package projectrules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadIncludesAncestorRulesInSpecificityOrder(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "project", "pkg")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("root rules"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "project", "CLAUDE.md"), []byte("project rules"), 0o600); err != nil {
		t.Fatal(err)
	}
	value := Load(child)
	if !strings.Contains(value, "root rules") || !strings.Contains(value, "project rules") {
		t.Fatalf("rules = %q", value)
	}
	if strings.Index(value, "root rules") > strings.Index(value, "project rules") {
		t.Fatalf("specific rule was not ordered after ancestor rule: %q", value)
	}
}
