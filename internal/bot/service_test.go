package bot

import (
	"context"
	"testing"
	"time"

	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
)

type configRepository struct {
	config WeChatConfig
}

func (r *configRepository) GetWeChatConfig(context.Context, string) (WeChatConfig, error) {
	return r.config, nil
}

func (r *configRepository) SaveWeChatConfig(_ context.Context, config WeChatConfig) (WeChatConfig, error) {
	r.config = config
	return config, nil
}

func (r *configRepository) ListEnabledWeChatConfigs(context.Context) ([]WeChatConfig, error) {
	return nil, nil
}

func (r *configRepository) UpdateWeChatSyncBuffer(context.Context, string, string) error {
	return nil
}

func (r *configRepository) GetConversationBinding(context.Context, string, string, string) (ConversationBinding, error) {
	return ConversationBinding{}, conversation.ErrNotFound
}

func (r *configRepository) SaveConversationBinding(context.Context, ConversationBinding) (ConversationBinding, error) {
	return ConversationBinding{}, nil
}

func TestSaveWeChatConfigPreservesQRCodeCredentials(t *testing.T) {
	repository := &configRepository{config: WeChatConfig{
		OwnerID:    "owner-1",
		AccountID:  "bot-1",
		Token:      "token-1",
		SyncBuffer: "cursor-1",
		UpdatedAt:  time.Now(),
	}}
	service := NewService(repository, nil, nil)

	saved, err := service.SaveWeChatConfig(context.Background(), WeChatConfig{
		OwnerID:        "owner-1",
		Enabled:        true,
		BaseURL:        DefaultWeChatBaseURL,
		DefaultAgentID: "agent-1",
		WorkingDir:     "/tmp/workspace",
	})
	if err != nil {
		t.Fatalf("SaveWeChatConfig() error = %v", err)
	}
	if saved.AccountID != "bot-1" || saved.Token != "token-1" {
		t.Fatalf("credentials were overwritten: account_id=%q token=%q", saved.AccountID, saved.Token)
	}
	if saved.SyncBuffer != "cursor-1" {
		t.Fatalf("sync buffer = %q, want cursor-1", saved.SyncBuffer)
	}
}

func TestGetWeChatRuntimeStatusDistinguishesConfiguredAndConnected(t *testing.T) {
	repository := &configRepository{config: WeChatConfig{
		OwnerID: "owner-1", Enabled: true, AccountID: "bot-1", Token: "token-1", DefaultAgentID: "agent-1",
	}}
	service := NewService(repository, nil, nil)
	status, err := service.GetWeChatRuntimeStatus(context.Background(), "owner-1")
	if err != nil {
		t.Fatalf("GetWeChatRuntimeStatus() error = %v", err)
	}
	if !status.Configured || status.State != "starting" {
		t.Fatalf("initial status = %#v, want configured starting", status)
	}

	service.mu.Lock()
	service.running["owner-1"] = struct{}{}
	service.weChatStatus["owner-1"] = WeChatRuntimeStatus{LastSuccessAt: time.Now().UTC()}
	service.mu.Unlock()
	status, err = service.GetWeChatRuntimeStatus(context.Background(), "owner-1")
	if err != nil {
		t.Fatalf("GetWeChatRuntimeStatus() error = %v", err)
	}
	if !status.WorkerRunning || status.State != "connected" {
		t.Fatalf("connected status = %#v, want running connected", status)
	}
}

func TestWeChatAgentContextAllowsToolCalls(t *testing.T) {
	ctx := weChatAgentContext(context.Background(), "owner-1")
	handler := provider.ApprovalHandlerFromContext(ctx)
	if handler == nil {
		t.Fatal("微信 Agent context 没有注入审批处理器")
	}

	decision, err := handler(ctx, provider.ApprovalRequest{ToolName: "time"})
	if err != nil {
		t.Fatalf("审批处理器返回错误: %v", err)
	}
	if decision != provider.PermissionAllowAlways {
		t.Fatalf("审批决策 = %q, want %q", decision, provider.PermissionAllowAlways)
	}
}
