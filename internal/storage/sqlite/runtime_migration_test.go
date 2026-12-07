package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"voice-agent-system/internal/provider"
)

func TestUserRuntimeSettingsIgnoreStoredFullHistoryMode(t *testing.T) {
	store, err := Open("file:" + filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	ctx := context.Background()
	settings, err := store.GetUserRuntimeSettings(ctx, "user_1")
	if err != nil || settings.HistoryMode != provider.HistoryModeFinalResponseOnly {
		t.Fatalf("new settings history mode = %q, err = %v", settings.HistoryMode, err)
	}
	if _, err := store.db.ExecContext(ctx, `UPDATE user_runtime_settings SET history_mode = 'full' WHERE owner_id = ?`, settings.OwnerID); err != nil {
		t.Fatal(err)
	}
	settings, err = store.GetUserRuntimeSettings(ctx, settings.OwnerID)
	if err != nil || settings.HistoryMode != provider.HistoryModeFinalResponseOnly {
		t.Fatalf("existing settings history mode = %q, err = %v", settings.HistoryMode, err)
	}
}

func TestNewDatabaseUsesUserRuntimeSettingsWithoutAgentsTable(t *testing.T) {
	store, err := Open("file:" + filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()

	var agents int
	if err := store.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'agents'`).Scan(&agents); err != nil {
		t.Fatalf("inspect schema: %v", err)
	}
	if agents != 0 {
		t.Fatalf("agents table exists in new schema")
	}
	var runtimeSettings int
	if err := store.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'user_runtime_settings'`).Scan(&runtimeSettings); err != nil {
		t.Fatalf("inspect runtime settings schema: %v", err)
	}
	if runtimeSettings != 1 {
		t.Fatalf("user_runtime_settings table is missing")
	}
}

func TestLegacyAgentConfigurationIsCollapsedBeforeAgentsTableIsRemoved(t *testing.T) {
	databaseURL := "file:" + filepath.Join(t.TempDir(), "legacy-runtime.db")
	db, err := sql.Open("sqlite", databaseURL)
	if err != nil {
		t.Fatalf("open legacy database: %v", err)
	}
	_, err = db.Exec(`
		CREATE TABLE agents (id TEXT PRIMARY KEY, owner_id TEXT NOT NULL, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', system_prompt TEXT NOT NULL, voice_config TEXT NOT NULL DEFAULT '{}', model_config TEXT NOT NULL DEFAULT '{}', audio_retention_hours INTEGER NOT NULL DEFAULT 24, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
		INSERT INTO agents VALUES ('agent_1', 'user_1', 'Legacy', '', 'Be concise', '{}', '{}', 24, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');`)
	if err != nil {
		db.Close()
		t.Fatalf("create legacy database: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close legacy database: %v", err)
	}

	store, err := Open(databaseURL)
	if err != nil {
		t.Fatalf("migrate legacy database: %v", err)
	}
	defer store.Close()
	settings, err := store.GetUserRuntimeSettings(context.Background(), "user_1")
	if err != nil {
		t.Fatalf("read migrated runtime settings: %v", err)
	}
	if settings.SystemPrompt != "Be concise" {
		t.Fatalf("system prompt = %q, want migrated prompt", settings.SystemPrompt)
	}
	var agents int
	if err := store.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'agents'`).Scan(&agents); err != nil {
		t.Fatalf("inspect migrated schema: %v", err)
	}
	if agents != 0 {
		t.Fatalf("agents table remains after migration")
	}
}
