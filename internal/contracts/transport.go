package contracts

import "context"

// AuthContext 表示跨协议共享的认证和追踪上下文。
type AuthContext struct {
	// UserID 是当前用户 ID。
	UserID string
	// SessionID 是当前登录会话 ID。
	SessionID string
	// DeviceID 是设备端接入标识。
	DeviceID string
	// TraceID 是当前请求或连接的追踪 ID。
	TraceID string
}

// CommandHandler 定义命令处理入口。
type CommandHandler interface {
	// HandleCommand 处理客户端命令并返回需要推送的事件。
	HandleCommand(ctx context.Context, auth AuthContext, cmd Command) ([]Event, error)
}

// EventPublisher 定义事件发布能力。
type EventPublisher interface {
	// Publish 发布一条事件到具体传输通道。
	Publish(ctx context.Context, event Event) error
}
