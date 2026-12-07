package provider

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileAccessDefaultsAndValidation(t *testing.T) {
	policy, err := NormalizeFileAccess(FileAccessPolicy{})
	if err != nil || policy.Mode != "workspace" || policy.AllowSensitive {
		t.Fatalf("default policy = %#v, %v", policy, err)
	}
	home, _ := os.UserHomeDir()
	policy, err = NormalizeFileAccess(FileAccessPolicy{Mode: "custom", Directories: []string{"~", "~/extra", home, ""}})
	if err != nil || len(policy.Directories) != 2 || policy.Directories[0] != home || policy.Directories[1] != filepath.Join(home, "extra") {
		t.Fatalf("normalized policy = %#v, %v", policy, err)
	}
	for _, invalid := range []FileAccessPolicy{{Mode: "invalid"}, {Mode: "custom", Directories: []string{"relative"}}} {
		if _, err := NormalizeFileAccess(invalid); err == nil {
			t.Fatalf("accepted invalid policy: %#v", invalid)
		}
	}
}
