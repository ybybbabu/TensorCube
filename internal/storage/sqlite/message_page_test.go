package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"voice-agent-system/internal/conversation"
)

// The client pages history backwards with before=<oldest sequence>. The store
// must return a chronological page and a hasMore flag without a second query.
func TestListMessagesPage(t *testing.T) {
	ctx := context.Background()
	store, err := Open("file:" + filepath.Join(t.TempDir(), "messages-page.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()
	conv, err := store.CreateConversation(ctx, conversation.Conversation{OwnerID: "user_1", Title: "Paged"})
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	turn, err := store.CreateTurn(ctx, conversation.Turn{ConversationID: conv.ID, Status: conversation.TurnStarted})
	if err != nil {
		t.Fatalf("create turn: %v", err)
	}
	const total = 25
	for index := 0; index < total; index += 1 {
		if err := store.AppendMessage(ctx, conversation.Message{
			ConversationID: conv.ID, TurnID: turn.ID, Kind: conversation.MessageKindUser,
			Role: "user", Text: string(rune('a' + index)), Status: "completed",
		}); err != nil {
			t.Fatalf("append message %d: %v", index, err)
		}
	}

	// First page: newest 10 rows, chronological inside the page.
	first, err := store.ListMessagesPage(ctx, conv.ID, 0, 10)
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	if len(first.Messages) != 10 || !first.HasMore {
		t.Fatalf("first page = %d messages hasMore=%v, want 10 true", len(first.Messages), first.HasMore)
	}
	if first.Messages[0].Text != string(rune('a'+total-10)) || first.Messages[9].Text != string(rune('a'+total-1)) {
		t.Fatalf("first page covers %q..%q, want %q..%q", first.Messages[0].Text, first.Messages[9].Text, string(rune('a'+total-10)), string(rune('a'+total-1)))
	}

	// Follow-up pages walk backwards using the oldest sequence as the cursor.
	second, err := store.ListMessagesPage(ctx, conv.ID, first.Messages[0].Sequence, 10)
	if err != nil {
		t.Fatalf("second page: %v", err)
	}
	if len(second.Messages) != 10 || !second.HasMore {
		t.Fatalf("second page = %d messages hasMore=%v, want 10 true", len(second.Messages), second.HasMore)
	}
	// The cursor is exclusive: the newest row of page two is the row right
	// before page one's oldest row, with no overlap.
	if second.Messages[9].Text != string(rune('a'+total-11)) {
		t.Fatalf("second page ends at %q, want %q (the row before page one's oldest)", second.Messages[9].Text, string(rune('a'+total-11)))
	}
	third, err := store.ListMessagesPage(ctx, conv.ID, second.Messages[0].Sequence, 10)
	if err != nil {
		t.Fatalf("third page: %v", err)
	}
	if len(third.Messages) != 5 || third.HasMore {
		t.Fatalf("third page = %d messages hasMore=%v, want 5 false", len(third.Messages), third.HasMore)
	}
	if third.Messages[0].Text != "a" {
		t.Fatalf("third page starts at %q, want the oldest message", third.Messages[0].Text)
	}

	// Full history is unchanged for the legacy non-paged path.
	all, err := store.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if len(all) != total || all[0].Sequence == 0 {
		t.Fatalf("full list = %d messages, want %d with sequence populated", len(all), total)
	}

	// An empty conversation reports no rows and no more pages.
	empty, err := store.CreateConversation(ctx, conversation.Conversation{OwnerID: "user_1", Title: "Empty"})
	if err != nil {
		t.Fatalf("create empty conversation: %v", err)
	}
	page, err := store.ListMessagesPage(ctx, empty.ID, 0, 10)
	if err != nil {
		t.Fatalf("empty page: %v", err)
	}
	if len(page.Messages) != 0 || page.HasMore {
		t.Fatalf("empty conversation page = %#v", page)
	}
}
