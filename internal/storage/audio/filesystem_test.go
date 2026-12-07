package audio

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFilesystemStoreWritesReadsAndDeletesExpiredAudio(t *testing.T) {
	store := NewFilesystemStore(t.TempDir())
	ctx := context.Background()
	object, err := store.Put(ctx, PutInput{
		TurnID:    "turn_1",
		Purpose:   "input",
		Codec:     "pcm",
		Data:      []byte("audio bytes"),
		ExpiresAt: time.Now().Add(-time.Minute),
	})
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	got, err := store.Get(ctx, object.Key)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if string(got) != "audio bytes" {
		t.Fatalf("got %q", got)
	}
	deleted, err := store.DeleteExpired(ctx, time.Now())
	if err != nil {
		t.Fatalf("delete expired: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("deleted = %d", deleted)
	}
	if _, err := store.Get(ctx, object.Key); err == nil {
		t.Fatal("expected expired object to be deleted")
	}
}

func TestFilesystemStoreRejectsUnknownTraversalKey(t *testing.T) {
	tempDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tempDir, "outside"), []byte("outside bytes"), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	store := NewFilesystemStore(filepath.Join(tempDir, "audio"))
	ctx := context.Background()

	if _, err := store.Get(ctx, "../outside"); err == nil {
		t.Fatal("expected traversal key to be rejected")
	}
}
