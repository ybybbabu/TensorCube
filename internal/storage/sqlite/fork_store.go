package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"voice-agent-system/internal/conversation"
)

// ForkConversation creates a materialized history snapshot through messageID.
// The fork has new turn/message identities, so later edits and turns are independent.
func (s *Store) ForkConversation(ctx context.Context, ownerID, conversationID, messageID string) (conversation.Conversation, error) {
	source, err := s.GetConversation(ctx, ownerID, conversationID)
	if err != nil {
		return conversation.Conversation{}, err
	}
	var targetSequence int
	if err := s.db.QueryRowContext(ctx, `SELECT sequence FROM messages WHERE conversation_id = ? AND id = ?`, conversationID, messageID).Scan(&targetSequence); err != nil {
		if err == sql.ErrNoRows {
			return conversation.Conversation{}, conversation.ErrNotFound
		}
		return conversation.Conversation{}, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, turn_id, message_kind, step_id, step_index, role, text, metadata, status, created_at FROM messages WHERE conversation_id = ? AND sequence <= ? ORDER BY sequence ASC, created_at ASC, id ASC`, conversationID, targetSequence)
	if err != nil {
		return conversation.Conversation{}, err
	}
	defer rows.Close()
	type sourceMessage struct {
		oldMessageID, oldTurn, kind, stepID, role, text, metadata, status, createdAt string
		stepIndex                                                                    int
	}
	var messages []sourceMessage
	for rows.Next() {
		var item sourceMessage
		if err := rows.Scan(&item.oldMessageID, &item.oldTurn, &item.kind, &item.stepID, &item.stepIndex, &item.role, &item.text, &item.metadata, &item.status, &item.createdAt); err != nil {
			return conversation.Conversation{}, err
		}
		messages = append(messages, item)
	}
	if err := rows.Err(); err != nil {
		return conversation.Conversation{}, err
	}
	if len(messages) == 0 {
		return conversation.Conversation{}, fmt.Errorf("conversation: cannot fork before message")
	}

	now := time.Now().UTC()
	fork := source
	fork.ID = ensureID("")
	fork.Title = source.Title + " (fork)"
	fork.Status = "active"
	fork.Version = 1
	fork.CreatedAt, fork.UpdatedAt, fork.LastMessageAt = now, now, now
	additionalDirs, _ := json.Marshal(fork.AdditionalWorkingDirs)
	primaryWorkspace, _ := json.Marshal(fork.PrimaryWorkspace)
	additionalWorkspaces, _ := json.Marshal(fork.AdditionalWorkspaces)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return conversation.Conversation{}, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO conversations (id, owner_id, agent_id, runtime_type, type, team_id, primary_working_dir, additional_working_dirs, title, description, primary_workspace, additional_workspaces, width_mode, model_provider_id, model_id, reasoning_effort, tool_permission_mode, status, pinned, version, created_at, updated_at, last_message_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, fork.ID, fork.OwnerID, nullableString(fork.AgentID), fork.RuntimeType, defaultConversationType(fork.Type), fork.TeamID, fork.PrimaryWorkingDir, string(additionalDirs), fork.Title, fork.Description, string(primaryWorkspace), string(additionalWorkspaces), fork.WidthMode, fork.ModelProviderID, fork.ModelID, fork.ReasoningEffort, defaultToolPermissionMode(fork.ToolPermissionMode), fork.Status, false, fork.Version, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		return conversation.Conversation{}, err
	}
	turnIDs := map[string]string{}
	for index, item := range messages {
		turnID := turnIDs[item.oldTurn]
		if turnID == "" {
			turnID = ensureID("")
			turnIDs[item.oldTurn] = turnID
			if _, err = tx.ExecContext(ctx, `INSERT INTO turns (id, conversation_id, status, created_at, updated_at, completed_at) VALUES (?, ?, 'completed', ?, ?, ?)`, turnID, fork.ID, item.createdAt, item.createdAt, item.createdAt); err != nil {
				return conversation.Conversation{}, err
			}
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO messages (id, conversation_id, turn_id, message_kind, step_id, step_index, role, text, metadata, status, sequence, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, ensureID(""), fork.ID, turnID, item.kind, item.stepID, item.stepIndex, item.role, item.text, item.metadata, item.status, index+1, item.createdAt); err != nil {
			return conversation.Conversation{}, err
		}
	}
	for _, member := range fork.Members {
		memberID := ensureID("")
		interval := member.ScheduleIntervalSeconds
		if interval <= 0 {
			interval = 300
		}
		name := member.Name
		if name == "" {
			name = member.Person.Name
		}
		description := member.Description
		if description == "" {
			description = member.Person.Description
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO conversation_participants (id, conversation_id, person_id, name, description, role_description, position, is_leader, schedule_enabled, schedule_interval_seconds, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, memberID, fork.ID, nullableString(member.PersonID), name, description, member.RoleDescription, member.Position, member.IsLeader, member.ScheduleEnabled, interval, "idle", now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano)); err != nil {
			return conversation.Conversation{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return conversation.Conversation{}, err
	}
	return s.GetConversation(ctx, ownerID, fork.ID)
}
