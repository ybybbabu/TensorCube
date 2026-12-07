package sqlite

import (
	"context"
	"database/sql"
	"time"

	"voice-agent-system/internal/bot"
	"voice-agent-system/internal/conversation"
)

func (s *Store) GetWeChatConfig(ctx context.Context, ownerID string) (bot.WeChatConfig, error) {
	row := s.db.QueryRowContext(ctx, `SELECT owner_id, enabled, account_id, token, base_url, default_agent_id, working_dir, sync_buffer, updated_at FROM bot_configs WHERE owner_id = ? AND provider = ?`, ownerID, bot.ProviderWeChat)
	var config bot.WeChatConfig
	var enabled int
	var updatedAt string
	if err := row.Scan(&config.OwnerID, &enabled, &config.AccountID, &config.Token, &config.BaseURL, &config.DefaultAgentID, &config.WorkingDir, &config.SyncBuffer, &updatedAt); err != nil {
		if err == sql.ErrNoRows {
			return bot.WeChatConfig{OwnerID: ownerID, BaseURL: bot.DefaultWeChatBaseURL}, nil
		}
		return bot.WeChatConfig{}, err
	}
	config.Enabled = enabled != 0
	config.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
	return config, nil
}

func (s *Store) SaveWeChatConfig(ctx context.Context, config bot.WeChatConfig) (bot.WeChatConfig, error) {
	now := time.Now().UTC()
	config.UpdatedAt = now
	err := retryBusy(ctx, func() error {
		_, err := s.db.ExecContext(ctx, `INSERT INTO bot_configs (owner_id, provider, enabled, account_id, token, base_url, default_agent_id, working_dir, sync_buffer, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(owner_id, provider) DO UPDATE SET enabled = excluded.enabled, account_id = excluded.account_id, token = excluded.token, base_url = excluded.base_url, default_agent_id = excluded.default_agent_id, working_dir = excluded.working_dir, sync_buffer = excluded.sync_buffer, updated_at = excluded.updated_at`,
			config.OwnerID, bot.ProviderWeChat, config.Enabled, config.AccountID, config.Token, config.BaseURL, config.DefaultAgentID, config.WorkingDir, config.SyncBuffer, now.Format(time.RFC3339Nano))
		return err
	})
	return config, err
}

func (s *Store) ListEnabledWeChatConfigs(ctx context.Context) ([]bot.WeChatConfig, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT owner_id, enabled, account_id, token, base_url, default_agent_id, working_dir, sync_buffer, updated_at FROM bot_configs WHERE provider = ? AND enabled = 1`, bot.ProviderWeChat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []bot.WeChatConfig
	for rows.Next() {
		var config bot.WeChatConfig
		var enabled int
		var updatedAt string
		if err := rows.Scan(&config.OwnerID, &enabled, &config.AccountID, &config.Token, &config.BaseURL, &config.DefaultAgentID, &config.WorkingDir, &config.SyncBuffer, &updatedAt); err != nil {
			return nil, err
		}
		config.Enabled = enabled != 0
		config.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
		result = append(result, config)
	}
	return result, rows.Err()
}

func (s *Store) UpdateWeChatSyncBuffer(ctx context.Context, ownerID, syncBuffer string) error {
	return retryBusy(ctx, func() error {
		_, err := s.db.ExecContext(ctx, `UPDATE bot_configs SET sync_buffer = ?, updated_at = ? WHERE owner_id = ? AND provider = ?`, syncBuffer, time.Now().UTC().Format(time.RFC3339Nano), ownerID, bot.ProviderWeChat)
		return err
	})
}

func (s *Store) GetConversationBinding(ctx context.Context, ownerID, provider, externalChatID string) (bot.ConversationBinding, error) {
	row := s.db.QueryRowContext(ctx, `SELECT owner_id, provider, external_chat_id, conversation_id, context_token, updated_at FROM external_conversation_bindings WHERE owner_id = ? AND provider = ? AND external_chat_id = ?`, ownerID, provider, externalChatID)
	var binding bot.ConversationBinding
	var updatedAt string
	if err := row.Scan(&binding.OwnerID, &binding.Provider, &binding.ExternalChatID, &binding.ConversationID, &binding.ContextToken, &updatedAt); err != nil {
		if err == sql.ErrNoRows {
			return bot.ConversationBinding{}, conversation.ErrNotFound
		}
		return bot.ConversationBinding{}, err
	}
	binding.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
	return binding, nil
}

func (s *Store) SaveConversationBinding(ctx context.Context, binding bot.ConversationBinding) (bot.ConversationBinding, error) {
	now := time.Now().UTC()
	binding.UpdatedAt = now
	err := retryBusy(ctx, func() error {
		_, err := s.db.ExecContext(ctx, `INSERT INTO external_conversation_bindings (owner_id, provider, external_chat_id, conversation_id, context_token, updated_at) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(owner_id, provider, external_chat_id) DO UPDATE SET conversation_id = excluded.conversation_id, context_token = excluded.context_token, updated_at = excluded.updated_at`,
			binding.OwnerID, binding.Provider, binding.ExternalChatID, binding.ConversationID, binding.ContextToken, now.Format(time.RFC3339Nano))
		return err
	})
	return binding, err
}
