package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
)

func TestFileAccessPersistsPerUser(t *testing.T) {
	ctx := context.Background()
	databaseURL := "file:" + filepath.Join(t.TempDir(), "permissions.db")
	store, err := Open(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	service := conversation.NewService(store)
	directory := t.TempDir()
	_, err = service.SaveUserRuntimeSettings(ctx, "owner", conversation.CreateAgentInput{
		ShellNetwork: "all",
		SSHAccess:    "agent",
		FileAccess:   provider.FileAccessPolicy{Mode: "custom", Directories: []string{directory}, AllowSensitive: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service = conversation.NewService(store)
	if _, err := service.SaveUserRuntimeSettings(ctx, "owner", conversation.CreateAgentInput{SystemPromptMode: "work"}); err != nil {
		t.Fatal(err)
	}
	profile, err := service.RuntimeAgent(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if profile.FileAccess.Mode != "custom" || !profile.FileAccess.AllowSensitive || len(profile.FileAccess.Directories) != 1 || profile.FileAccess.Directories[0] != directory {
		t.Fatalf("restored policy = %#v", profile.FileAccess)
	}
	if profile.ShellNetwork != "all" || profile.SSHAccess != "agent" {
		t.Fatalf("restored network = %q, ssh = %q", profile.ShellNetwork, profile.SSHAccess)
	}
	other, err := service.RuntimeAgent(ctx, "other")
	if err != nil {
		t.Fatal(err)
	}
	if other.FileAccess.Mode != "workspace" || other.FileAccess.AllowSensitive || len(other.FileAccess.Directories) != 0 {
		t.Fatalf("other user's default policy = %#v", other.FileAccess)
	}
}
