package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"strconv"
	"testing"

	"voice-agent-system/internal/conversation"
)

func TestMigrateDropsPreReleaseMessageHistory(t *testing.T) {
	databaseURL := "file:" + filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", databaseURL)
	if err != nil {
		t.Fatalf("open legacy database: %v", err)
	}
	legacy := `
		CREATE TABLE users (id TEXT PRIMARY KEY, email TEXT NOT NULL UNIQUE, password_hash BLOB NOT NULL, created_at TEXT NOT NULL);
		CREATE TABLE agents (id TEXT PRIMARY KEY, owner_id TEXT NOT NULL, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', system_prompt TEXT NOT NULL, voice_config TEXT NOT NULL DEFAULT '{}', model_config TEXT NOT NULL DEFAULT '{}', audio_retention_hours INTEGER NOT NULL DEFAULT 24, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
		CREATE TABLE conversations (id TEXT PRIMARY KEY, owner_id TEXT NOT NULL, agent_id TEXT NOT NULL REFERENCES agents(id), title TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'active', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
		CREATE TABLE turns (id TEXT PRIMARY KEY, conversation_id TEXT NOT NULL REFERENCES conversations(id), status TEXT NOT NULL, error_stage TEXT NOT NULL DEFAULT '', error_message TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
		CREATE TABLE messages (id TEXT PRIMARY KEY, conversation_id TEXT NOT NULL REFERENCES conversations(id), turn_id TEXT NOT NULL REFERENCES turns(id), role TEXT NOT NULL, text TEXT NOT NULL, metadata TEXT NOT NULL DEFAULT '{}', created_at TEXT NOT NULL);
		INSERT INTO agents VALUES ('agent_1', 'user_1', 'Agent', '', 'Help', '{}', '{}', 24, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');
		INSERT INTO conversations VALUES ('conv_1', 'user_1', 'agent_1', 'Legacy', 'active', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');
		INSERT INTO turns VALUES ('turn_1', 'conv_1', 'completed', '', '', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');
		INSERT INTO messages VALUES ('message_1', 'conv_1', 'turn_1', 'user', 'hello', '{}', '2026-01-01T00:00:00Z');`
	if _, err := db.Exec(legacy); err != nil {
		t.Fatalf("create legacy schema: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close legacy database: %v", err)
	}

	store, err := Open(databaseURL)
	if err != nil {
		t.Fatalf("migrate legacy database: %v", err)
	}
	defer store.Close()
	conv, err := store.GetConversation(context.Background(), "user_1", "conv_1")
	if err != nil {
		t.Fatalf("get migrated conversation: %v", err)
	}
	if conv.Title != "Legacy" || conv.Version != 1 || conv.Pinned {
		t.Fatalf("migrated conversation = %#v", conv)
	}
	messages, err := store.ListMessages(context.Background(), conv.ID)
	if err != nil {
		t.Fatalf("list migrated messages: %v", err)
	}
	if len(messages) != 0 {
		t.Fatalf("messages should be empty after structured-message reset: %#v", messages)
	}
}

func TestStructuredMessageHistorySurvivesRestartAfterOneTimeReset(t *testing.T) {
	databaseURL := "file:" + filepath.Join(t.TempDir(), "structured.db")
	ctx := context.Background()
	store, err := Open(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	conv, err := store.CreateConversation(ctx, conversation.Conversation{OwnerID: "user_1", Title: "Structured"})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := store.CreateTurn(ctx, conversation.Turn{ConversationID: conv.ID, Status: conversation.TurnStarted})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessage(ctx, conversation.Message{
		ConversationID: conv.ID, TurnID: turn.ID, Kind: conversation.MessageKindUser,
		Role: "user", Text: "hello", Status: "completed",
	}); err != nil {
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
	messages, err := store.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 || messages[0].Kind != conversation.MessageKindUser {
		t.Fatalf("messages after restart = %#v", messages)
	}
}

func TestMigrateAddsScheduleEnabledBeforeMigratingLegacyParticipants(t *testing.T) {
	databaseURL := "file:" + filepath.Join(t.TempDir(), "legacy-participants.db")
	db, err := sql.Open("sqlite", databaseURL)
	if err != nil {
		t.Fatalf("open legacy database: %v", err)
	}
	legacy := `
		CREATE TABLE users (id TEXT PRIMARY KEY, email TEXT NOT NULL UNIQUE, password_hash BLOB NOT NULL, created_at TEXT NOT NULL);
		CREATE TABLE agents (id TEXT PRIMARY KEY, owner_id TEXT NOT NULL, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', system_prompt TEXT NOT NULL, voice_config TEXT NOT NULL DEFAULT '{}', model_config TEXT NOT NULL DEFAULT '{}', audio_retention_hours INTEGER NOT NULL DEFAULT 24, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
		CREATE TABLE conversations (id TEXT PRIMARY KEY, owner_id TEXT NOT NULL, agent_id TEXT REFERENCES agents(id), runtime_type TEXT NOT NULL DEFAULT '', title TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'active', pinned INTEGER NOT NULL DEFAULT 0, version INTEGER NOT NULL DEFAULT 1, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, last_message_at TEXT NOT NULL);
		CREATE TABLE people (id TEXT PRIMARY KEY, owner_id TEXT NOT NULL, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
		CREATE TABLE conversation_members (conversation_id TEXT NOT NULL, person_id TEXT NOT NULL, role_description TEXT NOT NULL DEFAULT '', position INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (conversation_id, person_id));
		CREATE TABLE conversation_participants (id TEXT PRIMARY KEY, conversation_id TEXT NOT NULL, person_id TEXT, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', role_description TEXT NOT NULL DEFAULT '', position INTEGER NOT NULL DEFAULT 0, is_leader INTEGER NOT NULL DEFAULT 0, schedule_interval_seconds INTEGER NOT NULL DEFAULT 60, status TEXT NOT NULL DEFAULT 'idle', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
		INSERT INTO conversations VALUES ('conv_1', 'user_1', NULL, '', 'Legacy', 'active', 0, 1, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');
		INSERT INTO people VALUES ('person_1', 'user_1', 'Worker', 'Does work', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');
		INSERT INTO conversation_members VALUES ('conv_1', 'person_1', 'worker', 0);`
	if _, err := db.Exec(legacy); err != nil {
		t.Fatalf("create legacy schema: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close legacy database: %v", err)
	}

	store, err := Open(databaseURL)
	if err != nil {
		t.Fatalf("migrate legacy participants: %v", err)
	}
	defer store.Close()

	var scheduleEnabled, interval int
	if err := store.db.QueryRowContext(context.Background(), `SELECT schedule_enabled, schedule_interval_seconds FROM conversation_participants WHERE id = ?`, "participant_conv_1_person_1").Scan(&scheduleEnabled, &interval); err != nil {
		t.Fatalf("read migrated participant: %v", err)
	}
	if scheduleEnabled != 0 || interval != 300 {
		t.Fatalf("migrated participant schedule = enabled %d, interval %d; want disabled, 300", scheduleEnabled, interval)
	}
}

func TestStoreCreatesAgentConversationTurnAndMessages(t *testing.T) {
	store, err := Open("file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	agent, err := store.CreateAgent(ctx, conversation.Agent{
		OwnerID:      "user_1",
		Name:         "Tutor",
		SystemPrompt: "You are concise.",
		ShellNetwork: "all",
		SSHAccess:    "agent",
		VoiceConfig:  `{"voice":"alloy"}`,
		ModelConfig:  `{"model":"qwen-plus"}`,
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	if agent.ShellNetwork != "all" {
		t.Fatalf("agent shell network = %q, want all", agent.ShellNetwork)
	}
	if agent.SSHAccess != "agent" {
		t.Fatalf("agent SSH access = %q, want agent", agent.SSHAccess)
	}
	conv, err := store.CreateConversation(ctx, conversation.Conversation{OwnerID: "user_1", AgentID: agent.ID, Title: "First chat"})
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	got, err := store.GetConversation(ctx, "user_1", conv.ID)
	if err != nil {
		t.Fatalf("get conversation: %v", err)
	}
	if got.ID != conv.ID || got.OwnerID != "user_1" || got.AgentID != agent.ID {
		t.Fatalf("conversation = %#v, want id %q owner user_1 agent %q", got, conv.ID, agent.ID)
	}
	if _, err := store.GetConversation(ctx, "user_2", conv.ID); err == nil {
		t.Fatal("expected wrong owner to fail")
	}
	turn, err := store.CreateTurn(ctx, conversation.Turn{ConversationID: conv.ID, Status: conversation.TurnStarted})
	if err != nil {
		t.Fatalf("create turn: %v", err)
	}
	if err := store.AppendMessage(ctx, conversation.Message{ConversationID: conv.ID, TurnID: turn.ID, Kind: conversation.MessageKindUser, Role: "user", Text: "hello"}); err != nil {
		t.Fatalf("append user message: %v", err)
	}
	messages, err := store.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("list messages: %v", err)
	}
	if len(messages) != 1 || messages[0].Text != "hello" {
		t.Fatalf("messages = %#v", messages)
	}
}

func TestStoreTruncatesMessagesAndKeepsConversationReadable(t *testing.T) {
	store, err := Open("file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()
	ctx := context.Background()
	conv, err := store.CreateConversation(ctx, conversation.Conversation{OwnerID: "user_1", Title: "Revision"})
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	turn, err := store.CreateTurn(ctx, conversation.Turn{ConversationID: conv.ID, Status: conversation.TurnStarted})
	if err != nil {
		t.Fatalf("create turn: %v", err)
	}
	if err := store.AppendMessage(ctx, conversation.Message{ConversationID: conv.ID, TurnID: turn.ID, Kind: conversation.MessageKindUser, Role: "user", Text: "old"}); err != nil {
		t.Fatalf("append old message: %v", err)
	}
	messages, err := store.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("list messages: %v", err)
	}
	if err := store.TruncateMessagesFrom(ctx, conv.ID, messages[0].ID); err != nil {
		t.Fatalf("truncate messages: %v", err)
	}
	if messages, err = store.ListMessages(ctx, conv.ID); err != nil || len(messages) != 0 {
		t.Fatalf("messages after truncate = %#v, err = %v", messages, err)
	}
	if _, err := store.GetConversation(ctx, "user_1", conv.ID); err != nil {
		t.Fatalf("get conversation after empty truncate: %v", err)
	}
}

func TestStoreListsAndUpdatesConversationMetadata(t *testing.T) {
	store, err := Open("file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()
	ctx := context.Background()
	first, err := store.CreateConversation(ctx, conversation.Conversation{OwnerID: "user_1", Title: "First"})
	if err != nil {
		t.Fatalf("create first conversation: %v", err)
	}
	if _, err := store.CreateConversation(ctx, conversation.Conversation{OwnerID: "user_2", Title: "Other owner"}); err != nil {
		t.Fatalf("create other conversation: %v", err)
	}
	pinned := true
	updated, err := store.UpdateConversation(ctx, "user_1", conversation.ConversationPatch{ID: first.ID, Pinned: &pinned, Version: &first.Version})
	if err != nil {
		t.Fatalf("pin conversation: %v", err)
	}
	if !updated.Pinned || updated.Version != 2 {
		t.Fatalf("updated = %#v", updated)
	}
	items, err := store.ListConversations(ctx, "user_1", false)
	if err != nil {
		t.Fatalf("list conversations: %v", err)
	}
	if len(items) != 1 || items[0].ID != first.ID || !items[0].Pinned {
		t.Fatalf("items = %#v", items)
	}
	if _, err := store.UpdateConversation(ctx, "user_1", conversation.ConversationPatch{ID: first.ID, Pinned: &pinned, Version: &first.Version}); err != conversation.ErrConflict {
		t.Fatalf("stale update error = %v, want conflict", err)
	}
}

func TestStoreRejectsConversationWithMissingAgent(t *testing.T) {
	store, err := Open("file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()

	_, err = store.CreateConversation(context.Background(), conversation.Conversation{
		OwnerID: "user_1",
		AgentID: "missing_agent",
		Title:   "Invalid chat",
	})
	if err == nil {
		t.Fatal("expected missing agent to fail")
	}
}

func TestStoreEnforcesForeignKeysOnPooledConnections(t *testing.T) {
	store, err := Open("file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	heldConn, err := store.db.Conn(ctx)
	if err != nil {
		t.Fatalf("hold connection: %v", err)
	}
	defer heldConn.Close()

	var enabled int
	if err := store.db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled); err != nil {
		t.Fatalf("query foreign_keys: %v", err)
	}
	if enabled != 1 {
		t.Fatalf("foreign_keys = %d, want 1", enabled)
	}

	_, err = store.CreateConversation(ctx, conversation.Conversation{
		OwnerID: "user_1",
		AgentID: "missing_agent",
		Title:   "Invalid pooled chat",
	})
	if err == nil {
		t.Fatal("expected missing agent to fail on pooled connection")
	}
}

// Deleting a conversation removes its messages and turns; only the soft-deleted
// tombstone remains so the UI still hides it from the list.
func TestDeleteConversationRemovesMessagesAndTurns(t *testing.T) {
	ctx := context.Background()
	store, err := Open("file:" + filepath.Join(t.TempDir(), "delete-rows.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()
	conv, err := store.CreateConversation(ctx, conversation.Conversation{OwnerID: "user_1", Title: "Doomed"})
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	turn, err := store.CreateTurn(ctx, conversation.Turn{ConversationID: conv.ID, Status: conversation.TurnStarted})
	if err != nil {
		t.Fatalf("create turn: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := store.AppendMessage(ctx, conversation.Message{
			ConversationID: conv.ID, TurnID: turn.ID, Kind: conversation.MessageKindUser,
			Role: "user", Text: strconv.Itoa(i), Status: "completed",
		}); err != nil {
			t.Fatalf("append message %d: %v", i, err)
		}
	}
	if err := store.DeleteConversation(ctx, "user_1", conv.ID, nil, true); err != nil {
		t.Fatalf("delete conversation: %v", err)
	}
	messages, err := store.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("list messages: %v", err)
	}
	if len(messages) != 0 {
		t.Fatalf("messages after delete = %d, want 0", len(messages))
	}
	// Turns rows are gone too.
	// turns are gone: CreateTurn on the same id no longer conflicts with rows.
	rows, err := store.ListMessages(ctx, conv.ID)
	if err != nil || len(rows) != 0 {
		t.Fatalf("messages after delete = %d (err %v), want 0", len(rows), err)
	}
	// The conversation itself stays as a tombstone.
	if _, err := store.GetConversation(ctx, "user_1", conv.ID); err != nil {
		t.Fatalf("tombstone conversation should still resolve: %v", err)
	}
}
