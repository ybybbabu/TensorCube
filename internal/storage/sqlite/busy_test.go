package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"voice-agent-system/internal/conversation"
)

// SQLITE_BUSY (517) was returned to a user creating a conversation while other
// writes were in flight. The driver (modernc.org/sqlite) documents that
// concurrent writes are not supported and recommends a single connection; the
// busy_timeout PRAGMA is not implemented by this driver, so nothing else
// serialises writers. This test reproduces the user-facing failure: many
// concurrent conversation creations plus message writes must all succeed.
func TestConcurrentWritesDoNotReturnBusy(t *testing.T) {
	store, err := Open("file:" + filepath.Join(t.TempDir(), "busy-concurrent.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()
	ctx := context.Background()

	// The user hit 517 while a conversation was being created, with the store
	// pool at 4 connections and background writers (member dispatch, message
	// checkpoints) running at the same time. Hammer the same shape: many
	// workers, each doing several writes, for long enough to overlap.
	const workers = 8
	const rounds = 12
	var wg sync.WaitGroup
	errs := make(chan error, workers*rounds)
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for round := 0; round < rounds; round++ {
				conv, err := store.CreateConversation(ctx, conversation.Conversation{OwnerID: "owner", Title: fmt.Sprintf("c%d-%d", worker, round)})
				if err != nil {
					errs <- fmt.Errorf("create conversation %d/%d: %w", worker, round, err)
					return
				}
				turn2, err := store.CreateTurn(ctx, conversation.Turn{ConversationID: conv.ID, Status: conversation.TurnStarted})
				if err != nil {
					errs <- fmt.Errorf("create turn %d/%d: %w", worker, round, err)
					return
				}
				for message := 0; message < 3; message++ {
					err := store.AppendMessage(ctx, conversation.Message{
						ConversationID: conv.ID, TurnID: turn2.ID, Kind: conversation.MessageKindUser,
						Role: "user", Text: "hi", Status: "completed",
					})
					if err != nil {
						errs <- fmt.Errorf("append message %d/%d/%d: %w", worker, round, message, err)
						return
					}
				}
			}
		}(worker)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
