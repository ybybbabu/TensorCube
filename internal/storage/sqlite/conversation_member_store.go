package sqlite

import (
	"context"
	"database/sql"
	"time"

	"voice-agent-system/internal/conversation"
)

func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func (s *Store) CreateConversationMember(ctx context.Context, ownerID, conversationID string, member conversation.ConversationMember) (conversation.ConversationMember, error) {
	if !s.conversationOwned(ctx, ownerID, conversationID) {
		return conversation.ConversationMember{}, conversation.ErrNotFound
	}
	now := time.Now().UTC()
	member.ID = ensureID(member.ID)
	if member.ScheduleIntervalSeconds <= 0 {
		member.ScheduleIntervalSeconds = 300
	}
	if member.Status == "" {
		member.Status = "idle"
	}
	if member.ScheduleEnabled && member.NextScheduledAt.IsZero() {
		member.NextScheduledAt = now.Add(time.Duration(member.ScheduleIntervalSeconds) * time.Second)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO conversation_participants (id, conversation_id, person_id, name, description, role_description, position, is_leader, schedule_enabled, schedule_interval_seconds, status, last_scheduled_at, next_scheduled_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, member.ID, conversationID, nullableString(member.PersonID), member.Name, member.Description, member.RoleDescription, member.Position, member.IsLeader, member.ScheduleEnabled, member.ScheduleIntervalSeconds, member.Status, nullableTime(member.LastScheduledAt), nullableTime(member.NextScheduledAt), now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		return conversation.ConversationMember{}, err
	}
	items, err := s.ListConversationMembers(ctx, ownerID, conversationID)
	if err != nil {
		return conversation.ConversationMember{}, err
	}
	for _, item := range items {
		if item.ID == member.ID {
			return item, nil
		}
	}
	return member, nil
}

func (s *Store) ListConversationMembers(ctx context.Context, ownerID, conversationID string) ([]conversation.ConversationMember, error) {
	if !s.conversationOwned(ctx, ownerID, conversationID) {
		return nil, conversation.ErrNotFound
	}
	return s.loadConversationMembers(ctx, conversationID)
}

func (s *Store) UpdateConversationMember(ctx context.Context, ownerID, conversationID string, member conversation.ConversationMember) (conversation.ConversationMember, error) {
	if !s.conversationOwned(ctx, ownerID, conversationID) {
		return conversation.ConversationMember{}, conversation.ErrNotFound
	}
	if member.ScheduleIntervalSeconds <= 0 {
		member.ScheduleIntervalSeconds = 300
	}
	result, err := s.db.ExecContext(ctx, `UPDATE conversation_participants SET person_id = ?, name = ?, description = ?, role_description = ?, position = ?, is_leader = ?, schedule_enabled = ?, schedule_interval_seconds = ?, updated_at = ? WHERE id = ? AND conversation_id = ?`, nullableString(member.PersonID), member.Name, member.Description, member.RoleDescription, member.Position, member.IsLeader, member.ScheduleEnabled, member.ScheduleIntervalSeconds, time.Now().UTC().Format(time.RFC3339Nano), member.ID, conversationID)
	if err != nil {
		return conversation.ConversationMember{}, err
	}
	changed, err := result.RowsAffected()
	if err != nil || changed == 0 {
		if err != nil {
			return conversation.ConversationMember{}, err
		}
		return conversation.ConversationMember{}, conversation.ErrNotFound
	}
	items, err := s.ListConversationMembers(ctx, ownerID, conversationID)
	if err != nil {
		return conversation.ConversationMember{}, err
	}
	for _, item := range items {
		if item.ID == member.ID {
			return item, nil
		}
	}
	return conversation.ConversationMember{}, conversation.ErrNotFound
}

func (s *Store) DeleteConversationMember(ctx context.Context, ownerID, conversationID, memberID string) error {
	if !s.conversationOwned(ctx, ownerID, conversationID) {
		return conversation.ErrNotFound
	}
	var leader bool
	err := s.db.QueryRowContext(ctx, `SELECT is_leader FROM conversation_participants WHERE id = ? AND conversation_id = ?`, memberID, conversationID).Scan(&leader)
	if err != nil {
		if err == sql.ErrNoRows {
			return conversation.ErrNotFound
		}
		return err
	}
	if leader {
		return conversation.ErrInvalidReference
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM conversation_participants WHERE id = ? AND conversation_id = ?`, memberID, conversationID)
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

func (s *Store) ListMemberDispatchLogs(ctx context.Context, conversationID, memberID string, limit int) ([]conversation.MemberDispatchLog, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, conversation_id, member_id, trigger, status, summary, started_at, COALESCE(completed_at, '') FROM member_dispatch_logs WHERE conversation_id = ? AND (? = '' OR member_id = ?) ORDER BY started_at DESC LIMIT ?`, conversationID, memberID, memberID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var logs []conversation.MemberDispatchLog
	for rows.Next() {
		var item conversation.MemberDispatchLog
		var startedAt, completedAt string
		if err := rows.Scan(&item.ID, &item.ConversationID, &item.MemberID, &item.Trigger, &item.Status, &item.Summary, &startedAt, &completedAt); err != nil {
			return nil, err
		}
		item.StartedAt, _ = time.Parse(time.RFC3339Nano, startedAt)
		item.CompletedAt, _ = time.Parse(time.RFC3339Nano, completedAt)
		logs = append(logs, item)
	}
	return logs, rows.Err()
}

func (s *Store) CreateMemberDispatchLog(ctx context.Context, ownerID string, item conversation.MemberDispatchLog) (conversation.MemberDispatchLog, error) {
	if !s.conversationOwned(ctx, ownerID, item.ConversationID) {
		return conversation.MemberDispatchLog{}, conversation.ErrNotFound
	}
	item.ID = ensureID(item.ID)
	if item.StartedAt.IsZero() {
		item.StartedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO member_dispatch_logs (id, conversation_id, member_id, trigger, status, summary, started_at, completed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, item.ID, item.ConversationID, item.MemberID, item.Trigger, item.Status, item.Summary, item.StartedAt.UTC().Format(time.RFC3339Nano), nullableTime(item.CompletedAt))
	return item, err
}

func (s *Store) UpdateMemberDispatchLog(ctx context.Context, ownerID string, item conversation.MemberDispatchLog) error {
	result, err := s.db.ExecContext(ctx, `UPDATE member_dispatch_logs SET status = ?, summary = ?, completed_at = ? WHERE id = ? AND conversation_id IN (SELECT id FROM conversations WHERE owner_id = ?)`, item.Status, item.Summary, nullableTime(item.CompletedAt), item.ID, ownerID)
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

func (s *Store) ListDueConversationMembers(ctx context.Context, now time.Time, limit int) ([]conversation.ScheduledConversationMember, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `SELECT c.owner_id, cm.conversation_id, cm.id, COALESCE(cm.person_id, ''), cm.name, cm.description, cm.role_description, cm.position, cm.is_leader, cm.schedule_enabled, cm.schedule_interval_seconds, cm.status, COALESCE(cm.last_scheduled_at, ''), COALESCE(cm.next_scheduled_at, ''), cm.created_at, cm.updated_at FROM conversation_participants cm JOIN conversations c ON c.id = cm.conversation_id WHERE c.status = 'active' AND cm.schedule_enabled = 1 AND cm.status != 'running' AND (cm.next_scheduled_at IS NULL OR cm.next_scheduled_at = '' OR cm.next_scheduled_at <= ?) ORDER BY COALESCE(cm.next_scheduled_at, '') ASC LIMIT ?`, now.UTC().Format(time.RFC3339Nano), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]conversation.ScheduledConversationMember, 0)
	for rows.Next() {
		var item conversation.ScheduledConversationMember
		var last, next, created, updated string
		if err := rows.Scan(&item.OwnerID, &item.ConversationID, &item.Member.ID, &item.Member.PersonID, &item.Member.Name, &item.Member.Description, &item.Member.RoleDescription, &item.Member.Position, &item.Member.IsLeader, &item.Member.ScheduleEnabled, &item.Member.ScheduleIntervalSeconds, &item.Member.Status, &last, &next, &created, &updated); err != nil {
			return nil, err
		}
		item.Member.LastScheduledAt, _ = time.Parse(time.RFC3339Nano, last)
		item.Member.NextScheduledAt, _ = time.Parse(time.RFC3339Nano, next)
		item.Member.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		item.Member.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Store) UpdateMemberSchedule(ctx context.Context, ownerID, conversationID, memberID, status string, last, next time.Time) error {
	result, err := s.db.ExecContext(ctx, `UPDATE conversation_participants SET status = ?, last_scheduled_at = ?, next_scheduled_at = ?, updated_at = ? WHERE id = ? AND conversation_id = ? AND conversation_id IN (SELECT id FROM conversations WHERE owner_id = ?)`, status, nullableTime(last), nullableTime(next), time.Now().UTC().Format(time.RFC3339Nano), memberID, conversationID, ownerID)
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

func (s *Store) conversationOwned(ctx context.Context, ownerID, conversationID string) bool {
	var exists int
	return s.db.QueryRowContext(ctx, `SELECT 1 FROM conversations WHERE id = ? AND owner_id = ?`, conversationID, ownerID).Scan(&exists) == nil
}
