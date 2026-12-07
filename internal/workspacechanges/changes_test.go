package workspacechanges

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrackerReportsOnlyChangesMadeAfterCapture(t *testing.T) {
	root := t.TempDir()
	runGitTest(t, root, "init")
	runGitTest(t, root, "config", "user.email", "test@example.com")
	runGitTest(t, root, "config", "user.name", "Test")
	writeTestFile(t, root, "tracked.txt", "before\n")
	writeTestFile(t, root, "preexisting.txt", "local\n")
	runGitTest(t, root, "add", ".")
	runGitTest(t, root, "commit", "-m", "initial")
	writeTestFile(t, root, "preexisting.txt", "local change\n")

	tracker, err := Capture(context.Background(), root)
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	writeTestFile(t, root, "tracked.txt", "before\nafter\n")
	writeTestFile(t, root, "preexisting.txt", "local change\nagent change\n")
	writeTestFile(t, root, "new.txt", "new file\n")

	changes, err := tracker.Collect(context.Background())
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if len(changes.Files) != 3 {
		t.Fatalf("files = %#v, want 3 files", changes.Files)
	}
	if changes.Files[0].Path != "new.txt" || changes.Files[0].Status != "added" {
		t.Fatalf("first change = %#v, want new.txt added", changes.Files[0])
	}
	if changes.Files[1].Path != "preexisting.txt" || changes.Files[1].Status != "modified" {
		t.Fatalf("second change = %#v, want preexisting.txt modified", changes.Files[1])
	}
	if changes.Files[2].Path != "tracked.txt" || changes.Files[2].Status != "modified" {
		t.Fatalf("third change = %#v, want tracked.txt modified", changes.Files[2])
	}
	if changes.Additions != 3 || changes.Deletions != 0 {
		t.Fatalf("stats = +%d -%d, want +3 -0", changes.Additions, changes.Deletions)
	}
}

func TestTrackerReportsDeletion(t *testing.T) {
	root := t.TempDir()
	runGitTest(t, root, "init")
	runGitTest(t, root, "config", "user.email", "test@example.com")
	runGitTest(t, root, "config", "user.name", "Test")
	writeTestFile(t, root, "delete.txt", "remove me\n")
	runGitTest(t, root, "add", ".")
	runGitTest(t, root, "commit", "-m", "initial")

	tracker, err := Capture(context.Background(), root)
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	if err := os.Remove(filepath.Join(root, "delete.txt")); err != nil {
		t.Fatalf("remove: %v", err)
	}
	changes, err := tracker.Collect(context.Background())
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if len(changes.Files) != 1 || changes.Files[0].Status != "deleted" {
		t.Fatalf("changes = %#v, want one deleted file", changes.Files)
	}
	if changes.Files[0].Deletions != 1 {
		t.Fatalf("deletions = %d, want 1", changes.Files[0].Deletions)
	}
}

func TestTrackerReportsChangesInPlainDirectory(t *testing.T) {
	root := t.TempDir()
	tracker, err := Capture(context.Background(), root)
	if err != nil {
		t.Fatalf("capture plain directory: %v", err)
	}
	writeTestFile(t, root, "index.html", "<!doctype html>\n")
	changes, err := tracker.Collect(context.Background())
	if err != nil {
		t.Fatalf("collect plain directory: %v", err)
	}
	if len(changes.Files) != 1 || changes.Files[0].Path != "index.html" || changes.Files[0].Status != "added" {
		t.Fatalf("changes = %#v, want index.html added", changes.Files)
	}
	if !strings.Contains(changes.Files[0].Diff, "+<!doctype html>") {
		t.Fatalf("diff = %q, want new file diff", changes.Files[0].Diff)
	}
}

func runGitTest(t *testing.T, root string, args ...string) {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, args...)...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v (%s)", args, err, output)
	}
}

func writeTestFile(t *testing.T, root, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}
