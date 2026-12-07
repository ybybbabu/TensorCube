package auth

import (
	"context"
	"errors"
	"strings"
)

// Context 表示从认证令牌和接入端解析出的调用身份。
type Context struct {
	// UserID 是当前登录用户 ID。
	UserID string
	// SessionID 是令牌对应的会话 ID。
	SessionID string
	// DeviceID 是设备端接入时携带的设备 ID。
	DeviceID string
	// TraceID 是贯穿一次请求或流式会话的追踪 ID。
	TraceID string
}

type contextKey struct{}

var ErrMissingIdentity = errors.New("missing authentication identity")

// WithContext 将认证上下文写入标准 context。
func WithContext(ctx context.Context, authCtx Context) context.Context {
	return context.WithValue(ctx, contextKey{}, authCtx)
}

// FromContext 从标准 context 中读取认证上下文。
func FromContext(ctx context.Context) Context {
	if value, ok := ctx.Value(contextKey{}).(Context); ok {
		return value
	}
	return Context{}
}

// ResolveContext resolves the request identity for both authenticated and
// authentication-disabled deployments. The disabled mode deliberately keeps
// the same user-scoped business path and only changes where UserID comes from.
func ResolveContext(ctx context.Context, verifier TokenVerifier, enabled bool, defaultUserID, token string) (context.Context, error) {
	if !enabled {
		userID := strings.TrimSpace(defaultUserID)
		if userID == "" {
			return ctx, ErrMissingIdentity
		}
		return WithContext(ctx, Context{UserID: userID}), nil
	}
	if verifier == nil || strings.TrimSpace(token) == "" {
		return ctx, ErrMissingIdentity
	}
	claims, err := verifier.VerifyAccessToken(ctx, strings.TrimSpace(token))
	if err != nil {
		return ctx, err
	}
	return WithContext(ctx, Context{UserID: claims.UserID, SessionID: claims.SessionID}), nil
}
