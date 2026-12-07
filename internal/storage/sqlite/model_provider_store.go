package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"voice-agent-system/internal/conversation"
)

func (s *Store) CreateModelProvider(ctx context.Context, item conversation.ModelProvider) (conversation.ModelProvider, error) {
	now := time.Now().UTC()
	item.ID = ensureID(item.ID)
	item.CreatedAt, item.UpdatedAt = now, now
	models, err := json.Marshal(item.Models)
	if err != nil {
		return item, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO model_providers (id, owner_id, name, protocol, base_url, api_key, models, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, item.ID, item.OwnerID, item.Name, item.Protocol, item.BaseURL, item.APIKey, string(models), now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		return item, err
	}
	return s.GetModelProvider(ctx, item.OwnerID, item.ID)
}

func (s *Store) GetModelProvider(ctx context.Context, ownerID, id string) (conversation.ModelProvider, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, owner_id, name, protocol, base_url, api_key, models, created_at, updated_at FROM model_providers WHERE owner_id = ? AND id = ?`, ownerID, id)
	return scanModelProvider(row)
}

func (s *Store) ListModelProviders(ctx context.Context, ownerID string) ([]conversation.ModelProvider, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, owner_id, name, protocol, base_url, api_key, models, created_at, updated_at FROM model_providers WHERE owner_id = ? ORDER BY updated_at DESC, id DESC`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]conversation.ModelProvider, 0)
	for rows.Next() {
		item, err := scanModelProvider(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) UpdateModelProvider(ctx context.Context, item conversation.ModelProvider) (conversation.ModelProvider, error) {
	models, err := json.Marshal(item.Models)
	if err != nil {
		return item, err
	}
	now := time.Now().UTC()
	result, err := s.db.ExecContext(ctx, `UPDATE model_providers SET name = ?, protocol = ?, base_url = ?, api_key = ?, models = ?, updated_at = ? WHERE owner_id = ? AND id = ?`, item.Name, item.Protocol, item.BaseURL, item.APIKey, string(models), now.Format(time.RFC3339Nano), item.OwnerID, item.ID)
	if err != nil {
		return item, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return item, err
	}
	if changed == 0 {
		return item, conversation.ErrNotFound
	}
	return s.GetModelProvider(ctx, item.OwnerID, item.ID)
}

func (s *Store) DeleteModelProvider(ctx context.Context, ownerID, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM model_providers WHERE owner_id = ? AND id = ?`, ownerID, id)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return conversation.ErrNotFound
	}
	return nil
}

type modelProviderScanner interface{ Scan(...any) error }

func scanModelProvider(row modelProviderScanner) (conversation.ModelProvider, error) {
	var item conversation.ModelProvider
	var models, createdAt, updatedAt string
	if err := row.Scan(&item.ID, &item.OwnerID, &item.Name, &item.Protocol, &item.BaseURL, &item.APIKey, &models, &createdAt, &updatedAt); err != nil {
		if err == sql.ErrNoRows {
			return item, conversation.ErrNotFound
		}
		return item, err
	}
	if models != "" {
		_ = json.Unmarshal([]byte(models), &item.Models)
	}
	var err error
	if item.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt); err != nil {
		return item, err
	}
	if item.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt); err != nil {
		return item, err
	}
	return item, nil
}
