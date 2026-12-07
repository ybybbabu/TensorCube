package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"voice-agent-system/internal/agentprompt"
	"voice-agent-system/internal/branding"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
)

func defaultToolPermissionMode(value string) string {
	if value == "full_access" {
		return value
	}
	return "approval"
}

func workspaceJSON(path string) string {
	value, _ := json.Marshal(conversation.WorkspaceDirectory{
		SourcePath: path,
		WorkingDir: path,
		Mode:       "direct",
	})
	return string(value)
}

func workspaceListJSON(paths []string) (string, error) {
	items := make([]conversation.WorkspaceDirectory, 0, len(paths))
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		items = append(items, conversation.WorkspaceDirectory{SourcePath: path, WorkingDir: path, Mode: "direct"})
	}
	value, err := json.Marshal(items)
	return string(value), err
}

func (s *Store) GetUserRuntimeSettings(ctx context.Context, ownerID string) (conversation.UserRuntimeSettings, error) {
	var settings conversation.UserRuntimeSettings
	var mode, prompt, customInstructions, mcpServers, shellNetwork, sshAccess, fileAccess, historyMode, defaultProviderID, defaultModelID, reasoningEffort, usageConsent, updatedAt string
	var usagePrompted int
	err := s.db.QueryRowContext(ctx, `SELECT owner_id, system_prompt_mode, system_prompt, custom_instructions, mcp_servers, shell_network, ssh_access, file_access, history_mode, default_provider_id, default_model_id, reasoning_effort, usage_prompted, usage_consent, updated_at FROM user_runtime_settings WHERE owner_id = ?`, ownerID).Scan(&settings.OwnerID, &mode, &prompt, &customInstructions, &mcpServers, &shellNetwork, &sshAccess, &fileAccess, &historyMode, &defaultProviderID, &defaultModelID, &reasoningEffort, &usagePrompted, &usageConsent, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		settings = conversation.UserRuntimeSettings{OwnerID: ownerID, SystemPromptMode: agentprompt.ModeCode, SystemPrompt: agentprompt.PromptForMode(agentprompt.ModeCode, nil), MCPServers: []provider.MCPServerConfig{}, ShellNetwork: "none", SSHAccess: "none", HistoryMode: provider.HistoryModeFinalResponseOnly}
		return s.SaveUserRuntimeSettings(ctx, settings)
	}
	if err != nil {
		return settings, err
	}
	settings.SystemPromptMode = mode
	settings.SystemPrompt = prompt
	settings.CustomInstructions = customInstructions
	_ = json.Unmarshal([]byte(mcpServers), &settings.MCPServers)
	settings.ShellNetwork = provider.NormalizeSandboxNetwork(shellNetwork)
	settings.SSHAccess = provider.NormalizeSSHAccess(sshAccess)
	settings.HistoryMode = provider.NormalizeHistoryMode(historyMode)
	if err := json.Unmarshal([]byte(fileAccess), &settings.FileAccess); err != nil {
		return settings, err
	}
	settings.FileAccess, err = provider.NormalizeFileAccess(settings.FileAccess)
	if err != nil {
		return settings, err
	}
	settings.DefaultProviderID = defaultProviderID
	settings.DefaultModelID = defaultModelID
	settings.ReasoningEffort = reasoningEffort
	settings.UsagePrompted = usagePrompted != 0
	settings.UsageConsent = normalizeUsageConsent(usageConsent)
	settings.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
	return settings, nil
}

func (s *Store) ListRuntimeSettingsOwners(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT owner_id FROM user_runtime_settings WHERE mcp_servers <> '[]'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var owners []string
	for rows.Next() {
		var owner string
		if err := rows.Scan(&owner); err != nil {
			return nil, err
		}
		owners = append(owners, owner)
	}
	return owners, rows.Err()
}

// normalizeUsageConsent keeps the stored value in the granted/declined
// vocabulary; anything unexpected reads as declined (the safe default).
func normalizeUsageConsent(value string) string {
	if value == "granted" {
		return "granted"
	}
	return "declined"
}

func (s *Store) SaveUserRuntimeSettings(ctx context.Context, settings conversation.UserRuntimeSettings) (conversation.UserRuntimeSettings, error) {
	if settings.SystemPromptMode == "" {
		settings.SystemPromptMode = agentprompt.ModeCode
	}
	if settings.SystemPrompt == "" {
		settings.SystemPrompt = agentprompt.PromptForMode(settings.SystemPromptMode, nil)
	}
	if settings.MCPServers == nil {
		settings.MCPServers = []provider.MCPServerConfig{}
	}
	settings.ShellNetwork = provider.NormalizeSandboxNetwork(settings.ShellNetwork)
	settings.SSHAccess = provider.NormalizeSSHAccess(settings.SSHAccess)
	settings.HistoryMode = provider.NormalizeHistoryMode(settings.HistoryMode)
	encoded, err := json.Marshal(settings.MCPServers)
	if err != nil {
		return settings, err
	}
	settings.FileAccess, err = provider.NormalizeFileAccess(settings.FileAccess)
	if err != nil {
		return settings, err
	}
	fileAccess, err := json.Marshal(settings.FileAccess)
	if err != nil {
		return settings, err
	}
	settings.UpdatedAt = time.Now().UTC()
	if settings.UsageConsent == "" {
		settings.UsageConsent = "declined"
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO user_runtime_settings (owner_id, system_prompt_mode, system_prompt, custom_instructions, mcp_servers, shell_network, ssh_access, file_access, history_mode, default_provider_id, default_model_id, reasoning_effort, usage_prompted, usage_consent, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(owner_id) DO UPDATE SET system_prompt_mode = excluded.system_prompt_mode, system_prompt = excluded.system_prompt, custom_instructions = excluded.custom_instructions, mcp_servers = excluded.mcp_servers, shell_network = excluded.shell_network, ssh_access = excluded.ssh_access, file_access = excluded.file_access, history_mode = excluded.history_mode, default_provider_id = excluded.default_provider_id, default_model_id = excluded.default_model_id, reasoning_effort = excluded.reasoning_effort, usage_prompted = excluded.usage_prompted, usage_consent = excluded.usage_consent, updated_at = excluded.updated_at`, settings.OwnerID, settings.SystemPromptMode, settings.SystemPrompt, strings.TrimSpace(settings.CustomInstructions), string(encoded), settings.ShellNetwork, settings.SSHAccess, string(fileAccess), settings.HistoryMode, settings.DefaultProviderID, settings.DefaultModelID, settings.ReasoningEffort, boolToInt(settings.UsagePrompted), normalizeUsageConsent(settings.UsageConsent), settings.UpdatedAt.Format(time.RFC3339Nano))
	return settings, err
}

// CreateAgent 创建 Agent。
func (s *Store) CreateAgent(ctx context.Context, agent conversation.Agent) (conversation.Agent, error) {
	settings, err := s.SaveUserRuntimeSettings(ctx, conversation.UserRuntimeSettings{
		OwnerID: agent.OwnerID, SystemPromptMode: agent.SystemPromptMode,
		SystemPrompt: agent.SystemPrompt, MCPServers: append([]provider.MCPServerConfig(nil), agent.MCPServers...), ShellNetwork: agent.ShellNetwork, SSHAccess: agent.SSHAccess, FileAccess: agent.FileAccess,
		HistoryMode: agent.HistoryMode,
	})
	return runtimeAgent(settings), err
}

// GetAgent 按归属用户读取 Agent。
func (s *Store) GetAgent(ctx context.Context, ownerID string, agentID string) (conversation.Agent, error) {
	if agentID != "" && agentID != "runtime_"+ownerID {
		return conversation.Agent{}, conversation.ErrNotFound
	}
	settings, err := s.GetUserRuntimeSettings(ctx, ownerID)
	if err != nil {
		return conversation.Agent{}, err
	}
	return runtimeAgent(settings), nil
}

// ListAgents returns the single compatibility view of the user's runtime.
func (s *Store) ListAgents(ctx context.Context, ownerID string) ([]conversation.Agent, error) {
	agent, err := s.GetAgent(ctx, ownerID, "")
	if err != nil {
		return nil, err
	}
	return []conversation.Agent{agent}, nil
}

// UpdateAgent updates the user's single runtime configuration.
func (s *Store) UpdateAgent(ctx context.Context, agent conversation.Agent) (conversation.Agent, error) {
	if agent.ID != "" && agent.ID != "runtime_"+agent.OwnerID {
		return conversation.Agent{}, conversation.ErrNotFound
	}
	settings, err := s.SaveUserRuntimeSettings(ctx, conversation.UserRuntimeSettings{
		OwnerID: agent.OwnerID, SystemPromptMode: agent.SystemPromptMode,
		SystemPrompt: agent.SystemPrompt, MCPServers: append([]provider.MCPServerConfig(nil), agent.MCPServers...), ShellNetwork: agent.ShellNetwork, SSHAccess: agent.SSHAccess, FileAccess: agent.FileAccess,
		HistoryMode: agent.HistoryMode,
	})
	return runtimeAgent(settings), err
}

func runtimeAgent(settings conversation.UserRuntimeSettings) conversation.Agent {
	return conversation.Agent{
		ID: "runtime_" + settings.OwnerID, OwnerID: settings.OwnerID, Name: branding.Name(),
		SystemPrompt: settings.SystemPrompt, SystemPromptMode: settings.SystemPromptMode,
		CustomInstructions: settings.CustomInstructions,
		MCPServers:         settings.MCPServers, ShellNetwork: settings.ShellNetwork, SSHAccess: settings.SSHAccess, FileAccess: settings.FileAccess, CreatedAt: settings.UpdatedAt, UpdatedAt: settings.UpdatedAt,
		HistoryMode: settings.HistoryMode,
	}
}

// CreateConversation 创建会话。
func (s *Store) CreateConversation(ctx context.Context, conv conversation.Conversation) (conversation.Conversation, error) {
	now := time.Now().UTC()
	if conv.AgentID != "" && conv.AgentID != "runtime_"+conv.OwnerID {
		// Keep direct Store callers from accidentally reviving a historical
		// per-Agent reference. The value is never checked against a table.
		return conv, conversation.ErrInvalidReference
	}
	if conv.AgentID == "" {
		conv.AgentID = ""
	}
	conv.ID = ensureID(conv.ID)
	conv.Status = "active"
	conv.Version = 1
	conv.CreatedAt = now
	conv.UpdatedAt = now
	conv.LastMessageAt = now
	additionalDirs, err := json.Marshal(conv.AdditionalWorkingDirs)
	if err != nil {
		return conv, err
	}
	primaryWorkspace, err := json.Marshal(conv.PrimaryWorkspace)
	if err != nil {
		return conv, err
	}
	additionalWorkspaces, err := json.Marshal(conv.AdditionalWorkspaces)
	if err != nil {
		return conv, err
	}
	if conv.WidthMode == "" {
		conv.WidthMode = "normal"
	}
	if conv.ToolPermissionMode == "" {
		conv.ToolPermissionMode = "approval"
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return conv, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO conversations (id, owner_id, agent_id, runtime_type, type, team_id, parent_conversation_id, side_chat_context, primary_working_dir, additional_working_dirs, title, description, custom_instructions, primary_workspace, additional_workspaces, width_mode, model_provider_id, model_id, reasoning_effort, tool_permission_mode, status, pinned, version, created_at, updated_at, last_message_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		conv.ID, conv.OwnerID, conv.AgentID, conv.RuntimeType, defaultConversationType(conv.Type), conv.TeamID, conv.ParentConversationID, conv.SideChatContext, conv.PrimaryWorkingDir, string(additionalDirs), conv.Title, conv.Description, strings.TrimSpace(conv.CustomInstructions), string(primaryWorkspace), string(additionalWorkspaces), conv.WidthMode, conv.ModelProviderID, conv.ModelID, conv.ReasoningEffort, defaultToolPermissionMode(conv.ToolPermissionMode), conv.Status, conv.Pinned, conv.Version,
		conv.CreatedAt.Format(time.RFC3339Nano), conv.UpdatedAt.Format(time.RFC3339Nano), conv.LastMessageAt.Format(time.RFC3339Nano))
	if err != nil {
		return conv, err
	}
	for _, member := range conv.Members {
		memberID := member.ID
		if memberID == "" {
			memberID = ensureID("")
		}
		name := member.Name
		if name == "" {
			name = member.Person.Name
		}
		description := member.Description
		if description == "" {
			description = member.Person.Description
		}
		interval := member.ScheduleIntervalSeconds
		if interval <= 0 {
			interval = 300
		}
		status := member.Status
		if status == "" {
			status = "idle"
		}
		nextScheduledAt := member.NextScheduledAt
		if member.ScheduleEnabled && nextScheduledAt.IsZero() {
			nextScheduledAt = now.Add(time.Duration(interval) * time.Second)
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO conversation_participants (id, conversation_id, person_id, name, description, role_description, position, is_leader, schedule_enabled, schedule_interval_seconds, status, last_scheduled_at, next_scheduled_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, memberID, conv.ID, nullableString(member.PersonID), name, description, member.RoleDescription, member.Position, member.IsLeader, member.ScheduleEnabled, interval, status, nullableTime(member.LastScheduledAt), nullableTime(nextScheduledAt), now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano)); err != nil {
			return conv, err
		}
	}
	if err := tx.Commit(); err != nil {
		return conv, err
	}
	return s.GetConversation(ctx, conv.OwnerID, conv.ID)
}

// GetConversation 按归属用户读取会话。
func (s *Store) GetConversation(ctx context.Context, ownerID string, conversationID string) (conversation.Conversation, error) {
	row := s.db.QueryRowContext(ctx, conversationSelect+` WHERE owner_id = ? AND id = ?`, ownerID, conversationID)
	conv, err := scanConversation(row)
	if err != nil {
		return conv, err
	}
	conv.Members, err = s.loadConversationMembers(ctx, conv.ID)
	return conv, err
}

// ListConversations 按置顶和最近活动时间列出用户会话。
func (s *Store) ListConversations(ctx context.Context, ownerID string, includeArchived bool) ([]conversation.Conversation, error) {
	query := conversationSelect + ` WHERE owner_id = ? AND type != 'side_chat' AND status != 'deleted'`
	if !includeArchived {
		query += ` AND status != 'archived'`
	}
	query += ` ORDER BY pinned DESC, last_message_at DESC, updated_at DESC, id DESC`
	rows, err := s.db.QueryContext(ctx, query, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var conversations []conversation.Conversation
	for rows.Next() {
		conv, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		conv.Members, err = s.loadConversationMembers(ctx, conv.ID)
		if err != nil {
			return nil, err
		}
		conversations = append(conversations, conv)
	}
	return conversations, rows.Err()
}

// ListSideConversations lists persistent side chats without exposing them in
// the main conversation list.
func (s *Store) ListSideConversations(ctx context.Context, ownerID, parentConversationID string, includeArchived bool) ([]conversation.Conversation, error) {
	query := conversationSelect + ` WHERE owner_id = ? AND type = 'side_chat' AND parent_conversation_id = ? AND status != 'deleted'`
	if !includeArchived {
		query += ` AND status != 'archived'`
	}
	query += ` ORDER BY last_message_at DESC, updated_at DESC, id DESC`
	rows, err := s.db.QueryContext(ctx, query, ownerID, parentConversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var conversations []conversation.Conversation
	for rows.Next() {
		conv, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		conv.Members, err = s.loadConversationMembers(ctx, conv.ID)
		if err != nil {
			return nil, err
		}
		conversations = append(conversations, conv)
	}
	return conversations, rows.Err()
}

// UpdateConversation 更新会话标题、置顶或状态，并执行可选的乐观锁检查。
func (s *Store) UpdateConversation(ctx context.Context, ownerID string, patch conversation.ConversationPatch) (conversation.Conversation, error) {
	sets := []string{"updated_at = ?", "version = version + 1"}
	args := []any{time.Now().UTC().Format(time.RFC3339Nano)}
	if patch.Title != nil {
		sets = append(sets, "title = ?")
		args = append(args, *patch.Title)
	}
	if patch.Pinned != nil {
		sets = append(sets, "pinned = ?")
		args = append(args, *patch.Pinned)
	}
	if patch.Status != nil {
		sets = append(sets, "status = ?")
		args = append(args, *patch.Status)
	}
	if patch.WidthMode != nil {
		sets = append(sets, "width_mode = ?")
		args = append(args, *patch.WidthMode)
	}
	if patch.ModelProviderID != nil {
		sets = append(sets, "model_provider_id = ?")
		args = append(args, *patch.ModelProviderID)
	}
	if patch.ModelID != nil {
		sets = append(sets, "model_id = ?")
		args = append(args, *patch.ModelID)
	}
	if patch.ReasoningEffort != nil {
		sets = append(sets, "reasoning_effort = ?")
		args = append(args, *patch.ReasoningEffort)
	}
	if patch.ToolPermissionMode != nil {
		sets = append(sets, "tool_permission_mode = ?")
		args = append(args, *patch.ToolPermissionMode)
	}
	if patch.PrimaryWorkingDir != nil {
		sets = append(sets, "primary_working_dir = ?", "primary_workspace = ?")
		args = append(args, *patch.PrimaryWorkingDir, workspaceJSON(*patch.PrimaryWorkingDir))
	}
	if patch.AdditionalWorkingDirs != nil {
		additionalDirs, err := json.Marshal(*patch.AdditionalWorkingDirs)
		if err != nil {
			return conversation.Conversation{}, err
		}
		additionalWorkspaces, err := workspaceListJSON(*patch.AdditionalWorkingDirs)
		if err != nil {
			return conversation.Conversation{}, err
		}
		sets = append(sets, "additional_working_dirs = ?", "additional_workspaces = ?")
		args = append(args, string(additionalDirs), string(additionalWorkspaces))
	}
	if patch.CustomInstructions != nil {
		sets = append(sets, "custom_instructions = ?")
		args = append(args, strings.TrimSpace(*patch.CustomInstructions))
	}
	query := `UPDATE conversations SET ` + strings.Join(sets, ", ") + ` WHERE owner_id = ? AND id = ?`
	args = append(args, ownerID, patch.ID)
	if patch.Version != nil {
		query += ` AND version = ?`
		args = append(args, *patch.Version)
	}
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return conversation.Conversation{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return conversation.Conversation{}, err
	}
	if affected == 0 {
		if patch.Version != nil {
			if _, getErr := s.GetConversation(ctx, ownerID, patch.ID); getErr == nil {
				return conversation.Conversation{}, conversation.ErrConflict
			}
		}
		return conversation.Conversation{}, conversation.ErrNotFound
	}
	return s.GetConversation(ctx, ownerID, patch.ID)
}

// DeleteConversation 软删除会话，不级联移除关联的轮次和消息。
func (s *Store) DeleteConversation(ctx context.Context, ownerID string, conversationID string, version *int64, hard bool) error {
	query := `UPDATE conversations SET status = 'deleted', updated_at = ?, version = version + 1 WHERE owner_id = ? AND id = ? AND status != 'deleted'`
	args := []any{time.Now().UTC().Format(time.RFC3339Nano), ownerID, conversationID}
	if version != nil {
		query += ` AND version = ?`
		args = append(args, *version)
	}
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected > 0 {
		if !hard {
			return nil
		}
		return s.deleteConversationRows(ctx, conversationID)
	}
	if version != nil {
		if _, getErr := s.GetConversation(ctx, ownerID, conversationID); getErr == nil {
			return conversation.ErrConflict
		}
	}
	return conversation.ErrNotFound
}

// deleteConversationRows removes the conversation's messages, turns, and
// members after the soft-deleted tombstone is written. Called only for hard
// deletes; the tombstone keeps the audit/restore story either way.
func (s *Store) deleteConversationRows(ctx context.Context, conversationID string) error {
	return retryBusy(ctx, func() error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, `DELETE FROM messages WHERE conversation_id = ?`, conversationID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM turns WHERE conversation_id = ?`, conversationID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM conversation_participants WHERE conversation_id = ?`, conversationID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM conversation_members WHERE conversation_id = ?`, conversationID); err != nil {
			return err
		}
		return tx.Commit()
	})
}

// CreateTurn 创建语音交互轮次。
func (s *Store) CreateTurn(ctx context.Context, turn conversation.Turn) (conversation.Turn, error) {
	now := time.Now().UTC()
	turn.ID = ensureID(turn.ID)
	turn.CreatedAt = now
	turn.UpdatedAt = now
	err := retryBusy(ctx, func() error {
		_, err := s.db.ExecContext(ctx, `INSERT INTO turns (id, conversation_id, status, error_stage, error_message, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			turn.ID, turn.ConversationID, string(turn.Status), turn.ErrorStage, turn.ErrorMessage, turn.CreatedAt.Format(time.RFC3339Nano), turn.UpdatedAt.Format(time.RFC3339Nano))
		return err
	})
	return turn, err
}

// UpdateTurn 更新语音交互轮次状态和错误信息。
func (s *Store) UpdateTurn(ctx context.Context, turn conversation.Turn) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	var completedAt any
	if turn.Status == conversation.TurnCompleted || turn.Status == conversation.TurnFailed || turn.Status == conversation.TurnCanceled {
		completedAt = now
	}
	return retryBusy(ctx, func() error {
		_, err := s.db.ExecContext(ctx, `UPDATE turns SET status = ?, error_stage = ?, error_message = ?, updated_at = ?, completed_at = COALESCE(?, completed_at) WHERE id = ?`,
			string(turn.Status), turn.ErrorStage, turn.ErrorMessage, now, completedAt, turn.ID)
		return err
	})
}

// ListStartedTurns lists turns that were not closed by the previous process.
func (s *Store) ListStartedTurns(ctx context.Context) ([]conversation.Turn, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, conversation_id, status, error_stage, error_message, created_at, updated_at FROM turns WHERE status IN ('started', 'streaming', 'processing') ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var turns []conversation.Turn
	for rows.Next() {
		var turn conversation.Turn
		var status, createdAt, updatedAt string
		if err := rows.Scan(&turn.ID, &turn.ConversationID, &status, &turn.ErrorStage, &turn.ErrorMessage, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		turn.Status = conversation.TurnStatus(status)
		turn.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
		if err != nil {
			return nil, err
		}
		turn.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt)
		if err != nil {
			return nil, err
		}
		turns = append(turns, turn)
	}
	return turns, rows.Err()
}

// AppendMessage 追加会话消息。
func (s *Store) AppendMessage(ctx context.Context, msg conversation.Message) error {
	msg.ID = ensureID(msg.ID)
	if msg.Kind == "" {
		return errors.New("messages: kind is required")
	}
	if msg.Metadata == "" {
		msg.Metadata = "{}"
	}
	if msg.Status == "" {
		msg.Status = "completed"
	}
	return retryBusy(ctx, func() error {
		now := time.Now().UTC()
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, `INSERT INTO messages (id, conversation_id, turn_id, message_kind, step_id, step_index, role, text, metadata, status, sequence, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, COALESCE((SELECT MAX(sequence) + 1 FROM messages WHERE conversation_id = ?), 1), ?)`,
			msg.ID, msg.ConversationID, msg.TurnID, msg.Kind, msg.StepID, msg.StepIndex, msg.Role, msg.Text, msg.Metadata, msg.Status, msg.ConversationID, now.Format(time.RFC3339Nano)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE conversations SET updated_at = ?, last_message_at = ? WHERE id = ?`,
			now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), msg.ConversationID); err != nil {
			return err
		}
		return tx.Commit()
	})
}

// UpsertMessage replaces the snapshot for one turn and role. This keeps
// streaming assistant checkpoints recoverable without creating duplicate rows.
func (s *Store) UpsertMessage(ctx context.Context, msg conversation.Message) error {
	msg.ID = ensureID(msg.ID)
	if msg.Kind == "" || msg.StepID == "" {
		return errors.New("messages: structured kind and step id are required")
	}
	if msg.Metadata == "" {
		msg.Metadata = "{}"
	}
	if msg.Status == "" {
		msg.Status = "completed"
	}
	return retryBusy(ctx, func() error {
		now := time.Now().UTC()
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		result, err := tx.ExecContext(ctx, `UPDATE messages SET text = ?, metadata = ?, status = ?, step_index = ? WHERE conversation_id = ? AND turn_id = ? AND message_kind = ? AND step_id = ? AND role = ?`,
			msg.Text, msg.Metadata, msg.Status, msg.StepIndex, msg.ConversationID, msg.TurnID, msg.Kind, msg.StepID, msg.Role)
		if err != nil {
			return err
		}
		updated, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if updated == 0 {
			if _, err := tx.ExecContext(ctx, `INSERT INTO messages (id, conversation_id, turn_id, message_kind, step_id, step_index, role, text, metadata, status, sequence, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, COALESCE((SELECT MAX(sequence) + 1 FROM messages WHERE conversation_id = ?), 1), ?)`,
				msg.ID, msg.ConversationID, msg.TurnID, msg.Kind, msg.StepID, msg.StepIndex, msg.Role, msg.Text, msg.Metadata, msg.Status, msg.ConversationID, now.Format(time.RFC3339Nano)); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE conversations SET updated_at = ?, last_message_at = ? WHERE id = ?`,
			now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), msg.ConversationID); err != nil {
			return err
		}
		return tx.Commit()
	})
}

// ListMessages 按会话列出历史消息。
func (s *Store) ListMessages(ctx context.Context, conversationID string) ([]conversation.Message, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.id, m.conversation_id, m.turn_id, m.message_kind, m.step_id, m.step_index, m.role, m.text, m.metadata, m.status, m.sequence, m.created_at, COALESCE(t.status, '') FROM messages m LEFT JOIN turns t ON t.id = m.turn_id WHERE m.conversation_id = ? ORDER BY m.sequence ASC, m.created_at ASC, m.id ASC`, conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var messages []conversation.Message
	for rows.Next() {
		var msg conversation.Message
		var createdAt string
		var turnStatus string
		if err := rows.Scan(&msg.ID, &msg.ConversationID, &msg.TurnID, &msg.Kind, &msg.StepID, &msg.StepIndex, &msg.Role, &msg.Text, &msg.Metadata, &msg.Status, &msg.Sequence, &createdAt, &turnStatus); err != nil {
			return nil, err
		}
		msg.TurnStatus = conversation.TurnStatus(turnStatus)
		msg.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
		if err != nil {
			return nil, err
		}
		messages = append(messages, msg)
	}
	return messages, rows.Err()
}

// ListMessagesPage returns one backward window of history. beforeSequence is
// an exclusive upper bound on sequence; 0 starts from the newest row. Rows are
// read newest-first with LIMIT+1 and reversed, so the page stays chronological
// and HasMore is known without a separate count query.
func (s *Store) ListMessagesPage(ctx context.Context, conversationID string, beforeSequence int64, limit int) (conversation.MessagePage, error) {
	if limit <= 0 {
		limit = 200
	}
	const columns = `m.id, m.conversation_id, m.turn_id, m.message_kind, m.step_id, m.step_index, m.role, m.text, m.metadata, m.status, m.sequence, m.created_at, COALESCE(t.status, '')`
	base := ` FROM messages m LEFT JOIN turns t ON t.id = m.turn_id WHERE m.conversation_id = ?`
	args := []any{conversationID}
	if beforeSequence > 0 {
		base += ` AND m.sequence < ?`
		args = append(args, beforeSequence)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+base+` ORDER BY m.sequence DESC, m.created_at DESC, m.id DESC LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return conversation.MessagePage{}, err
	}
	defer rows.Close()
	newest := make([]conversation.Message, 0, limit+1)
	for rows.Next() {
		var msg conversation.Message
		var createdAt string
		var turnStatus string
		if err := rows.Scan(&msg.ID, &msg.ConversationID, &msg.TurnID, &msg.Kind, &msg.StepID, &msg.StepIndex, &msg.Role, &msg.Text, &msg.Metadata, &msg.Status, &msg.Sequence, &createdAt, &turnStatus); err != nil {
			return conversation.MessagePage{}, err
		}
		msg.TurnStatus = conversation.TurnStatus(turnStatus)
		if msg.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt); err != nil {
			return conversation.MessagePage{}, err
		}
		newest = append(newest, msg)
	}
	if err := rows.Err(); err != nil {
		return conversation.MessagePage{}, err
	}
	hasMore := len(newest) > limit
	if hasMore {
		newest = newest[:limit]
	}
	// Reverse into chronological order for the response.
	messages := make([]conversation.Message, len(newest))
	for index, msg := range newest {
		messages[len(newest)-1-index] = msg
	}
	return conversation.MessagePage{Messages: messages, HasMore: hasMore}, nil
}

// TruncateMessagesFrom removes the selected message and all later messages.
func (s *Store) TruncateMessagesFrom(ctx context.Context, conversationID, messageID string) error {
	return retryBusy(ctx, func() error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		var sequence int
		if err := tx.QueryRowContext(ctx, `SELECT sequence FROM messages WHERE conversation_id = ? AND id = ?`, conversationID, messageID).Scan(&sequence); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return conversation.ErrNotFound
			}
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM messages WHERE conversation_id = ? AND sequence >= ?`, conversationID, sequence); err != nil {
			return err
		}
		var lastMessageAt sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT created_at FROM messages WHERE conversation_id = ? ORDER BY sequence DESC, created_at DESC, id DESC LIMIT 1`, conversationID).Scan(&lastMessageAt); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		last := now
		if lastMessageAt.Valid {
			last = lastMessageAt.String
		}
		if _, err := tx.ExecContext(ctx, `UPDATE conversations SET updated_at = ?, last_message_at = ?, version = version + 1 WHERE id = ?`, now, last, conversationID); err != nil {
			return err
		}
		return tx.Commit()
	})
}

const conversationSelect = `SELECT id, owner_id, COALESCE(agent_id, ''), runtime_type, type, team_id, parent_conversation_id, side_chat_context, primary_working_dir, additional_working_dirs, title, description, custom_instructions, primary_workspace, additional_workspaces, width_mode, model_provider_id, model_id, reasoning_effort, tool_permission_mode, status, pinned, version, created_at, updated_at, last_message_at FROM conversations`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanConversation(row rowScanner) (conversation.Conversation, error) {
	var conv conversation.Conversation
	var createdAt, updatedAt, lastMessageAt, additionalDirs, primaryWorkspace, additionalWorkspaces string
	if err := row.Scan(
		&conv.ID, &conv.OwnerID, &conv.AgentID, &conv.RuntimeType, &conv.Type, &conv.TeamID, &conv.ParentConversationID, &conv.SideChatContext, &conv.PrimaryWorkingDir, &additionalDirs, &conv.Title, &conv.Description, &conv.CustomInstructions, &primaryWorkspace, &additionalWorkspaces, &conv.WidthMode, &conv.ModelProviderID, &conv.ModelID, &conv.ReasoningEffort, &conv.ToolPermissionMode, &conv.Status,
		&conv.Pinned, &conv.Version, &createdAt, &updatedAt, &lastMessageAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return conversation.Conversation{}, conversation.ErrNotFound
		}
		return conversation.Conversation{}, err
	}
	if conv.WidthMode == "" {
		conv.WidthMode = "normal"
	}
	conv.ToolPermissionMode = defaultToolPermissionMode(conv.ToolPermissionMode)
	if additionalDirs != "" {
		_ = json.Unmarshal([]byte(additionalDirs), &conv.AdditionalWorkingDirs)
	}
	if primaryWorkspace != "" {
		_ = json.Unmarshal([]byte(primaryWorkspace), &conv.PrimaryWorkspace)
	}
	if additionalWorkspaces != "" {
		_ = json.Unmarshal([]byte(additionalWorkspaces), &conv.AdditionalWorkspaces)
	}
	var err error
	if conv.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt); err != nil {
		return conversation.Conversation{}, err
	}
	if conv.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt); err != nil {
		return conversation.Conversation{}, err
	}
	if conv.LastMessageAt, err = time.Parse(time.RFC3339Nano, lastMessageAt); err != nil {
		return conversation.Conversation{}, err
	}
	return conv, nil
}

func (s *Store) loadConversationMembers(ctx context.Context, conversationID string) ([]conversation.ConversationMember, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT cm.id, COALESCE(cm.person_id, ''), cm.name, cm.description, cm.role_description, cm.position, cm.is_leader, cm.schedule_enabled, cm.schedule_interval_seconds, cm.status, COALESCE(cm.last_scheduled_at, ''), COALESCE(cm.next_scheduled_at, ''), cm.created_at, cm.updated_at, COALESCE(p.owner_id, ''), COALESCE(p.created_at, ''), COALESCE(p.updated_at, '') FROM conversation_participants cm LEFT JOIN people p ON p.id = cm.person_id WHERE cm.conversation_id = ? ORDER BY cm.position ASC`, conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var members []conversation.ConversationMember
	for rows.Next() {
		var member conversation.ConversationMember
		var createdAt, updatedAt, lastScheduledAt, nextScheduledAt, personCreatedAt, personUpdatedAt string
		if err := rows.Scan(&member.ID, &member.PersonID, &member.Name, &member.Description, &member.RoleDescription, &member.Position, &member.IsLeader, &member.ScheduleEnabled, &member.ScheduleIntervalSeconds, &member.Status, &lastScheduledAt, &nextScheduledAt, &createdAt, &updatedAt, &member.Person.OwnerID, &personCreatedAt, &personUpdatedAt); err != nil {
			return nil, err
		}
		member.Person.ID = member.PersonID
		member.Person.Name = member.Name
		member.Person.Description = member.Description
		member.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
		member.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
		member.LastScheduledAt, _ = time.Parse(time.RFC3339Nano, lastScheduledAt)
		member.NextScheduledAt, _ = time.Parse(time.RFC3339Nano, nextScheduledAt)
		member.Person.CreatedAt, _ = time.Parse(time.RFC3339Nano, personCreatedAt)
		member.Person.UpdatedAt, _ = time.Parse(time.RFC3339Nano, personUpdatedAt)
		members = append(members, member)
	}
	return members, rows.Err()
}

func defaultConversationType(value string) string {
	if value == "" {
		return "conversation"
	}
	return value
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
