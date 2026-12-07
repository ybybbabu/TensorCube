package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"voice-agent-system/internal/auth"
)

func TestStorePersistsAuthUsersAcrossReopen(t *testing.T) {
	databaseURL := "file:" + filepath.Join(t.TempDir(), "voice-agent.db")
	ctx := context.Background()

	store, err := Open(databaseURL)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	created, err := store.CreateUser(ctx, "person@example.com", []byte("hash"))
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened, err := Open(databaseURL)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()

	found, err := reopened.FindByEmail(ctx, "person@example.com")
	if err != nil {
		t.Fatalf("find user: %v", err)
	}
	if found.ID != created.ID || found.Email != "person@example.com" || string(found.PasswordHash) != "hash" {
		t.Fatalf("found user = %#v, want id %q email person@example.com hash", found, created.ID)
	}
	if found.CreatedAt.IsZero() {
		t.Fatal("found user CreatedAt is zero")
	}
}

func TestStoreRejectsDuplicateAuthUserEmail(t *testing.T) {
	store, err := Open("file:" + filepath.Join(t.TempDir(), "voice-agent.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	if _, err := store.CreateUser(ctx, "person@example.com", []byte("hash")); err != nil {
		t.Fatalf("create user: %v", err)
	}
	_, err = store.CreateUser(ctx, "person@example.com", []byte("other"))
	if !errors.Is(err, auth.ErrUserExists) {
		t.Fatalf("duplicate err = %v, want %v", err, auth.ErrUserExists)
	}
}
