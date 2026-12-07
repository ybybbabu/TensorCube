package ws

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"nhooyr.io/websocket"

	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/platform/telemetry"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/speech"
)

// 10 MiB 的附件转为 Base64 后约占 13.34 MiB，剩余空间用于消息正文和命令头。
const maxCommandMessageBytes = 16 * 1024 * 1024

// Handler 处理浏览器、App 或设备端的 WebSocket 实时命令通道。
type Handler struct {
	app            *app.App
	allowedOrigins map[string]struct{}
}

// NewHandler 创建 WebSocket 处理器。
func NewHandler(a *app.App) http.Handler {
	return NewHandlerWithOrigins(a, nil)
}

// NewHandlerWithOrigins 创建带 Origin 白名单的 WebSocket 处理器。
func NewHandlerWithOrigins(a *app.App, origins []string) http.Handler {
	allowedOrigins := make(map[string]struct{}, len(origins))
	for _, origin := range origins {
		if origin = strings.TrimSpace(origin); origin != "" {
			allowedOrigins[origin] = struct{}{}
		}
	}
	return &Handler{app: a, allowedOrigins: allowedOrigins}
}

// ServeHTTP 完成令牌认证并升级为 WebSocket 连接。
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := telemetry.ExtractHTTP(r.Context(), r.Header)
	ctx, span := telemetry.Tracer("voice-agent-system/internal/transport/ws").Start(ctx, "ws.connection")
	defer span.End()
	token := accessTokenFromRequest(r)
	authCtx, err := h.app.ResolveAuthContext(ctx, token)
	if err != nil {
		if h.app.AuthEnabled {
			http.Error(w, "invalid token", http.StatusUnauthorized)
		} else {
			http.Error(w, "default user is not configured", http.StatusInternalServerError)
		}
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: h.originPatterns(r),
	})
	if err != nil {
		return
	}
	conn.SetReadLimit(maxCommandMessageBytes)
	defer conn.Close(websocket.StatusNormalClosure, "")

	identity := auth.FromContext(authCtx)
	sessionAuth := contracts.AuthContext{UserID: identity.UserID, SessionID: identity.SessionID, TraceID: telemetry.TraceID(ctx)}
	if err := newSession(h, conn, sessionAuth).run(authCtx, r.URL.Query().Get("speech_state") == "1"); err != nil {
		_ = conn.Close(websocket.StatusInternalError, err.Error())
	}
}

func (h *Handler) originPatterns(r *http.Request) []string {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return nil
	}
	if _, ok := h.allowedOrigins[origin]; !ok {
		return nil
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return nil
	}
	return []string{u.Host}
}

func (h *Handler) resolveConversation(ctx context.Context, ownerID string, agentID string, conversationID string) (conversation.Conversation, error) {
	return h.app.ConversationHost.ResolveConversation(ctx, ownerID, agentID, conversationID, "WebSocket conversation")
}

func (h *Handler) startStreamingTurn(ctx context.Context, authCtx contracts.AuthContext, commandID string, conversationID string, agentID string, textInput string, outputMode string, codec string, sampleRate int, channels int, providerID string, model string, selectedProvider *provider.LLMProviderConfig, toolPermissionMode string, referenceContext []contracts.PromptReference, images []provider.ImageInput, sink func(contracts.Event) error) (*speech.TurnSession, error) {
	handle, err := h.app.ConversationHost.StartStreamingTurn(ctx, authCtx, speech.StartTurnInput{
		CommandID:          commandID,
		ConversationID:     conversationID,
		AgentID:            agentID,
		TextInput:          textInput,
		OutputMode:         outputMode,
		Codec:              codec,
		SampleRate:         sampleRate,
		Channels:           channels,
		ProviderID:         providerID,
		Model:              model,
		Provider:           selectedProvider,
		ToolPermissionMode: toolPermissionMode,
		ReferenceContext:   referenceContext,
		Images:             images,
		EventSink: func(ctx context.Context, event contracts.Event) error {
			if sink == nil {
				return nil
			}
			return sink(event)
		},
	})
	if err != nil {
		return nil, err
	}
	// The host returns the interface handle; the WS layer keeps the concrete
	// TurnSession because activeTurn cancellation and audio input need it.
	session, ok := handle.(*speech.TurnSession)
	if !ok {
		_ = handle.Close(ctx)
		return nil, errors.New("conversation host returned a non-streaming turn")
	}
	return session, nil
}

func accessTokenFromRequest(r *http.Request) string {
	const prefix = "Bearer "
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(authHeader, prefix) {
		return strings.TrimSpace(strings.TrimPrefix(authHeader, prefix))
	}
	if token := strings.TrimSpace(r.URL.Query().Get("access_token")); token != "" {
		return token
	}
	return strings.TrimSpace(r.URL.Query().Get("token"))
}
