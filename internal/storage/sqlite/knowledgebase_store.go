package sqlite

import (
	"context"
	"database/sql"
	"time"

	"voice-agent-system/internal/knowledgebase"
)

func (s *Store) Create(ctx context.Context, item knowledgebase.KnowledgeBase) (knowledgebase.KnowledgeBase, error) {
	item.ID = ensureID(item.ID)
	now := time.Now().UTC()
	item.CreatedAt, item.UpdatedAt = now, now
	_, err := s.db.ExecContext(ctx, `INSERT INTO knowledge_bases (id, owner_id, name, root_path, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		item.ID, item.OwnerID, item.Name, item.RootPath, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		return knowledgebase.KnowledgeBase{}, err
	}
	return item, nil
}

func (s *Store) Get(ctx context.Context, ownerID, id string) (knowledgebase.KnowledgeBase, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, owner_id, name, root_path, created_at, updated_at FROM knowledge_bases WHERE owner_id = ? AND id = ?`, ownerID, id)
	return scanKnowledgeBase(row)
}

func (s *Store) List(ctx context.Context, ownerID string) ([]knowledgebase.KnowledgeBase, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, owner_id, name, root_path, created_at, updated_at FROM knowledge_bases WHERE owner_id = ? ORDER BY updated_at DESC, id DESC`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]knowledgebase.KnowledgeBase, 0)
	for rows.Next() {
		item, err := scanKnowledgeBase(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) Update(ctx context.Context, item knowledgebase.KnowledgeBase) (knowledgebase.KnowledgeBase, error) {
	now := time.Now().UTC()
	result, err := s.db.ExecContext(ctx, `UPDATE knowledge_bases SET name = ?, root_path = ?, updated_at = ? WHERE owner_id = ? AND id = ?`,
		item.Name, item.RootPath, now.Format(time.RFC3339Nano), item.OwnerID, item.ID)
	if err != nil {
		return knowledgebase.KnowledgeBase{}, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return knowledgebase.KnowledgeBase{}, err
	}
	if changed == 0 {
		return knowledgebase.KnowledgeBase{}, knowledgebase.ErrNotFound
	}
	return s.Get(ctx, item.OwnerID, item.ID)
}

func (s *Store) Delete(ctx context.Context, ownerID, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM knowledge_bases WHERE owner_id = ? AND id = ?`, ownerID, id)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return knowledgebase.ErrNotFound
	}
	return nil
}

type knowledgeBaseScanner interface {
	Scan(...any) error
}

func scanKnowledgeBase(scanner knowledgeBaseScanner) (knowledgebase.KnowledgeBase, error) {
	var item knowledgebase.KnowledgeBase
	var createdAt, updatedAt string
	err := scanner.Scan(&item.ID, &item.OwnerID, &item.Name, &item.RootPath, &createdAt, &updatedAt)
	if err == sql.ErrNoRows {
		return knowledgebase.KnowledgeBase{}, knowledgebase.ErrNotFound
	}
	if err != nil {
		return knowledgebase.KnowledgeBase{}, err
	}
	item.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return knowledgebase.KnowledgeBase{}, err
	}
	item.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt)
	return item, err
}
