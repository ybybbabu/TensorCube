package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"voice-agent-system/internal/customui"
)

func (s *Store) CreateInterface(ctx context.Context, item customui.Interface) (customui.Interface, error) {
	item.ID = ensureID(item.ID)
	if item.Version <= 0 {
		item.Version = 1
	}
	now := time.Now().UTC()
	item.CreatedAt, item.UpdatedAt = now, now
	_, err := s.db.ExecContext(ctx, `INSERT INTO custom_interfaces (id, owner_id, name, description, schema_json, automation_prompt, automation_task_id, version, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.OwnerID, item.Name, item.Description, item.SchemaJSON, item.AutomationPrompt, item.AutomationTaskID, item.Version, item.CreatedAt.Format(time.RFC3339Nano), item.UpdatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return customui.Interface{}, err
	}
	return item, nil
}

func (s *Store) GetInterface(ctx context.Context, ownerID, id string) (customui.Interface, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, owner_id, name, description, schema_json, automation_prompt, automation_task_id, version, created_at, updated_at FROM custom_interfaces WHERE owner_id = ? AND id = ?`, ownerID, id)
	return scanInterface(row)
}

func (s *Store) ListInterfaces(ctx context.Context, ownerID string) ([]customui.Interface, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, owner_id, name, description, schema_json, automation_prompt, automation_task_id, version, created_at, updated_at FROM custom_interfaces WHERE owner_id = ? ORDER BY updated_at DESC, id DESC`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]customui.Interface, 0)
	for rows.Next() {
		item, err := scanInterface(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Store) UpdateInterface(ctx context.Context, item customui.Interface) (customui.Interface, error) {
	expectedVersion := item.Version - 1
	result, err := s.db.ExecContext(ctx, `UPDATE custom_interfaces SET name = ?, description = ?, schema_json = ?, automation_prompt = ?, automation_task_id = ?, version = ?, updated_at = ? WHERE owner_id = ? AND id = ? AND version = ?`,
		item.Name, item.Description, item.SchemaJSON, item.AutomationPrompt, item.AutomationTaskID, item.Version, item.UpdatedAt.Format(time.RFC3339Nano), item.OwnerID, item.ID, expectedVersion)
	if err != nil {
		return customui.Interface{}, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return customui.Interface{}, err
	}
	if changed == 0 {
		current, getErr := s.GetInterface(ctx, item.OwnerID, item.ID)
		if getErr != nil {
			return customui.Interface{}, getErr
		}
		if current.Version != expectedVersion {
			return customui.Interface{}, customui.ErrConflict
		}
		return customui.Interface{}, customui.ErrNotFound
	}
	return s.GetInterface(ctx, item.OwnerID, item.ID)
}

func (s *Store) DeleteInterface(ctx context.Context, ownerID, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM custom_interfaces WHERE owner_id = ? AND id = ?`, ownerID, id)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return customui.ErrNotFound
	}
	return nil
}

type interfaceScanner interface {
	Scan(...any) error
}

func scanInterface(scanner interfaceScanner) (customui.Interface, error) {
	var item customui.Interface
	var createdAt, updatedAt string
	err := scanner.Scan(&item.ID, &item.OwnerID, &item.Name, &item.Description, &item.SchemaJSON, &item.AutomationPrompt, &item.AutomationTaskID, &item.Version, &createdAt, &updatedAt)
	if err == sql.ErrNoRows {
		return customui.Interface{}, customui.ErrNotFound
	}
	if err != nil {
		return customui.Interface{}, err
	}
	item.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return customui.Interface{}, err
	}
	item.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt)
	return item, err
}

func (s *Store) GetInterfaceSettings(ctx context.Context) (customui.InterfaceSettings, error) {
	var hostsJSON, updatedAt string
	err := s.db.QueryRowContext(ctx, `SELECT embed_allow_hosts, updated_at FROM customui_settings WHERE id = 'global'`).Scan(&hostsJSON, &updatedAt)
	if err != nil {
		return customui.InterfaceSettings{}, err
	}
	settings := customui.InterfaceSettings{UpdatedAt: updatedAt}
	if hostsJSON != "" {
		_ = json.Unmarshal([]byte(hostsJSON), &settings.EmbedAllowHosts)
	}
	return settings, nil
}

func (s *Store) SaveInterfaceSettings(ctx context.Context, settings customui.InterfaceSettings) (customui.InterfaceSettings, error) {
	hostsJSON, err := json.Marshal(settings.EmbedAllowHosts)
	if err != nil {
		return settings, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO customui_settings (id, embed_allow_hosts, updated_at) VALUES ('global', ?, ?) ON CONFLICT(id) DO UPDATE SET embed_allow_hosts = excluded.embed_allow_hosts, updated_at = excluded.updated_at`, string(hostsJSON), now); err != nil {
		return settings, err
	}
	settings.UpdatedAt = now
	return settings, nil
}
