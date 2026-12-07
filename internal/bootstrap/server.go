package bootstrap

import (
	"net/http"

	"voice-agent-system/internal/acp"
	"voice-agent-system/internal/app"
	"voice-agent-system/internal/config"
	httptransport "voice-agent-system/internal/transport/http"
)

func NewHTTPHandler(a *app.App, cfg config.Config) http.Handler {
	// The API and ACP endpoints share one application process. ACP must use the
	// persistent adapter so sessions created through /acp are visible in the
	// conversation APIs and survive runtime restarts.
	// ACP runs as a translation layer over the ConversationHost: host turns
	// own persistence, so ACP sessions share checkpoints and recovery with
	// chat turns.
	hostSessions := acp.NewHostSessionService(a.ConversationHost, a.ConversationHost, a.Conversations, "local")
	hostSessions.SetMCPManager(a.MCPManager)
	return httptransport.NewRouterWithCORSAndACP(a, cfg.HTTP.CORSOrigins, hostSessions)
}
