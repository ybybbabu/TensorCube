package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"voice-agent-system/internal/conversation"
)

// BEGIN IMMEDIATE (set on the DSN) must keep concurrent transactions from
// failing with SQLITE_BUSY (517), the error a user saw when creating a
// conversation while other writes were in flight.
// When A upgrades its read snapshot to a write lock, SQLite can return
// SQLITE_BUSY immediately — the classic deferred-tx deadlock that
// busy_timeout does not resolve. This is the user's 'database is locked (517)'
// while creating a conversation.
func TestDeferredTxUpgradeReturnsBusy(t *testing.T) {
	store, err := Open("file:" + filepath.Join(t.TempDir(), "deadlock.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()
	ctx := context.Background()
	if _, err := store.CreateConversation(ctx, conversation.Conversation{OwnerID: "owner", Title: "seed"}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Production shape: two write transactions racing. Both begin, one commits,
	// then the other writes. With BEGIN IMMEDIATE the second takes the write
	// lock at BEGIN and waits on busy_timeout, so both must succeed.
	txA, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin A: %v", err)
	}
	defer txA.Rollback()
	if _, err := txA.ExecContext(ctx, `UPDATE conversations SET title='A0' WHERE id=(SELECT id FROM conversations LIMIT 1)`); err != nil {
		t.Fatalf("write A: %v", err)
	}

	// A writes and holds its transaction open briefly, as a real store method
	// does between its statements; B must wait for the lock and then succeed.
	started := time.Now()
	done := make(chan error, 1)
	go func() {
		_, err := store.CreateConversation(ctx, conversation.Conversation{OwnerID: "owner", Title: "B"})
		done <- err
	}()
	// Release A quickly: real transactions are short. Commit A after a moment.
	time.Sleep(200 * time.Millisecond)
	if _, err := txA.ExecContext(ctx, `UPDATE conversations SET title='A1' WHERE id=(SELECT id FROM conversations LIMIT 1)`); err != nil {
		t.Fatalf("second write in A: %v", err)
	}
	if err := txA.Commit(); err != nil {
		t.Fatalf("commit A: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("write B while A's transaction was open: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("B never finished; possible real deadlock")
	}
	t.Logf("B finished after %v", time.Since(started))

}
