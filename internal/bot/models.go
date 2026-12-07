// Package bot provides external messaging channel integrations.
package bot

import (
	"context"
	"time"
)

const (
	ProviderWeChat       = "wechat"
	DefaultWeChatBaseURL = "https://ilinkai.weixin.qq.com"
)

// WeChatConfig is the locally stored iLink Bot account configuration.
// Token is never returned through the HTTP settings endpoint.
type WeChatConfig struct {
	OwnerID        string
	Enabled        bool
	AccountID      string
	Token          string
	BaseURL        string
	DefaultAgentID string
	WorkingDir     string
	SyncBuffer     string
	UpdatedAt      time.Time
}

type WeChatQRCode struct {
	Code    string
	Content string
}

type WeChatQRCodeStatus struct {
	Status    string
	AccountID string
	Token     string
	BaseURL   string
}

// WeChatRuntimeStatus is an observable snapshot of the local iLink worker.
// The integration uses HTTP long polling rather than a persistent WebSocket.
type WeChatRuntimeStatus struct {
	Enabled       bool
	Configured    bool
	WorkerRunning bool
	Polling       bool
	State         string
	LastSuccessAt time.Time
	LastError     string
}

// ConversationBinding maps a remote private chat to an internal conversation.
type ConversationBinding struct {
	OwnerID        string
	Provider       string
	ExternalChatID string
	ConversationID string
	ContextToken   string
	UpdatedAt      time.Time
}

// Repository persists bot configuration and external conversation bindings.
type Repository interface {
	GetWeChatConfig(context.Context, string) (WeChatConfig, error)
	SaveWeChatConfig(context.Context, WeChatConfig) (WeChatConfig, error)
	ListEnabledWeChatConfigs(context.Context) ([]WeChatConfig, error)
	UpdateWeChatSyncBuffer(context.Context, string, string) error
	GetConversationBinding(context.Context, string, string, string) (ConversationBinding, error)
	SaveConversationBinding(context.Context, ConversationBinding) (ConversationBinding, error)
}
