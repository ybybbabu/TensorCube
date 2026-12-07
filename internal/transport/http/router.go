package httptransport

import (
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"voice-agent-system/internal/acp"
	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/platform/telemetry"
	terminaltransport "voice-agent-system/internal/terminal"
	wstransport "voice-agent-system/internal/transport/ws"
	"voice-agent-system/internal/usage"
)

// NewRouter creates a Gin HTTP router with default local frontend CORS origins.
func NewRouter(a *app.App) http.Handler {
	return NewRouterWithCORS(a, []string{"http://localhost:5173", "http://127.0.0.1:5173"})
}

// NewRouterWithCORS creates a Gin HTTP router with the provided CORS origins.
func NewRouterWithCORS(a *app.App, corsOrigins []string) http.Handler {
	return NewRouterWithCORSAndACP(a, corsOrigins, nil)
}

// NewRouterWithCORSAndACP creates the unified API and ACP HTTP surface. A
// caller may provide a persistent ACP service; nil keeps the legacy in-memory
// service for isolated protocol tests and compatibility callers.
func NewRouterWithCORSAndACP(a *app.App, corsOrigins []string, acpService acp.SessionService) http.Handler {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	for _, middleware := range telemetry.GinMiddleware("voice-agent-api") {
		r.Use(middleware)
	}
	r.Use(corsMiddleware(corsOrigins))
	r.Use(usageMiddleware(a.UsageStats))
	r.GET("/healthz", healthz)
	r.GET("/auth/config", authConfig(a))
	r.POST("/auth/login", login(a))
	r.GET("/ws", gin.WrapH(wstransport.NewHandlerWithOrigins(a, corsOrigins)))
	r.GET("/v1/conversations/:id/terminal", gin.WrapH(terminaltransport.NewHandler(a, corsOrigins)))

	protected := r.Group("/")
	protected.Use(authMiddleware(a))
	protected.GET("/v1/preferences", getPreferences(a))
	protected.GET("/v1/workspace/branch", workspaceBranch(a))
	protected.PATCH("/v1/preferences", updatePreferences(a))
	protected.POST("/agents", createAgent(a))
	protected.GET("/agents", listAgents(a))
	protected.PUT("/agents/:id", updateAgent(a))
	protected.GET("/v1/usage-consent", getUsageConsent(a))
	protected.PUT("/v1/usage-consent", updateUsageConsent(a))
	protected.GET("/v1/runtime-config", getRuntimeConfig(a))
	protected.PUT("/v1/runtime-config", saveRuntimeConfig(a))
	protected.PATCH("/v1/runtime-config/default-model", patchDefaultModel(a))
	protected.GET("/v1/mcp/status", getMCPStatus(a))
	protected.GET("/v1/people", listPeople(a))
	protected.POST("/v1/people", createPerson(a))
	protected.PUT("/v1/people/:id", updatePerson(a))
	protected.DELETE("/v1/people/:id", deletePerson(a))
	protected.POST("/v1/people/recommend", recommendPeople(a))
	protected.GET("/v1/model-providers", listModelProviders(a))
	protected.POST("/v1/model-providers", createModelProvider(a))
	protected.POST("/v1/model-providers/:id/discover", discoverModelProvider(a))
	protected.PUT("/v1/model-providers/:id", updateModelProvider(a))
	protected.DELETE("/v1/model-providers/:id", deleteModelProvider(a))
	protected.GET("/v1/skills", listSkills())
	protected.POST("/v1/skills", createSkill())
	protected.GET("/v1/skills/:name", readSkill())
	protected.GET("/v1/filesystem/directories", listDirectories(a))
	protected.GET("/v1/knowledge-bases", listKnowledgeBases(a))
	protected.POST("/v1/knowledge-bases", createKnowledgeBase(a))
	protected.PUT("/v1/knowledge-bases/:id", updateKnowledgeBase(a))
	protected.DELETE("/v1/knowledge-bases/:id", deleteKnowledgeBase(a))
	protected.GET("/v1/knowledge-bases/:id/tree", listKnowledgeBaseTree(a))
	protected.GET("/v1/knowledge-bases/:id/file", readKnowledgeBaseFile(a))
	protected.PUT("/v1/knowledge-bases/:id/file", writeKnowledgeBaseFile(a))
	protected.POST("/v1/knowledge-bases/:id/file", writeKnowledgeBaseFile(a))
	protected.DELETE("/v1/knowledge-bases/:id/file", deleteKnowledgeBaseFile(a))
	protected.GET("/v1/interfaces", listInterfaces(a))
	protected.GET("/v1/interfaces/settings", getInterfaceSettings(a))
	protected.PUT("/v1/interfaces/settings", updateInterfaceSettings(a))
	protected.POST("/v1/interfaces", createInterface(a))
	protected.GET("/v1/interfaces/:id", getInterface(a))
	protected.PUT("/v1/interfaces/:id", updateInterface(a))
	protected.PATCH("/v1/interfaces/:id", patchInterface(a))
	protected.DELETE("/v1/interfaces/:id", deleteInterface(a))
	protected.GET("/v1/interfaces/:id/automation", getInterfaceAutomation(a))
	protected.PUT("/v1/interfaces/:id/automation", saveInterfaceAutomation(a))
	protected.POST("/v1/interfaces/:id/automation/run", runInterfaceAutomation(a))
	protected.POST("/v1/interfaces/:id/automation/pause", pauseInterfaceAutomation(a))
	protected.POST("/v1/interfaces/:id/automation/resume", resumeInterfaceAutomation(a))
	protected.POST("/v1/conversations", createConversation(a))
	protected.GET("/v1/conversations", listConversations(a))
	protected.GET("/v1/conversations/:id", getConversation(a))
	protected.PATCH("/v1/conversations/:id", updateConversation(a))
	protected.DELETE("/v1/conversations/:id", deleteConversation(a))
	protected.POST("/v1/conversations/:id/fork", forkConversation(a))
	protected.POST("/v1/conversations/:id/side-chats", createSideChat(a))
	protected.GET("/v1/conversations/:id/side-chats", listSideChats(a))
	protected.POST("/v1/conversations/:id/revise", reviseConversation(a))
	protected.GET("/v1/conversations/:id/messages", listConversationMessages(a))
	protected.GET("/v1/conversations/:id/files", listConversationFiles(a))
	protected.POST("/v1/conversations/:id/attachments", uploadConversationAttachments(a))
	protected.GET("/v1/conversations/:id/files/content", readConversationFile(a))
	protected.GET("/v1/conversations/:id/diff", getConversationDiff(a))
	protected.GET("/v1/project-instructions", getProjectInstructions(a))
	protected.PUT("/v1/project-instructions", putProjectInstructions(a))
	protected.GET("/v1/conversations/:id/audit", auditConversationWorkspace(a))
	protected.GET("/v1/conversations/:id/members", listConversationMembers(a))
	protected.POST("/v1/conversations/:id/members", createConversationMember(a))
	protected.PATCH("/v1/conversations/:id/members/:member_id", updateConversationMember(a))
	protected.DELETE("/v1/conversations/:id/members/:member_id", deleteConversationMember(a))
	protected.GET("/v1/conversations/:id/member-dispatches", listMemberDispatchLogs(a))
	protected.GET("/v1/scheduled-tasks", listScheduledTasks(a))
	protected.POST("/v1/scheduled-tasks", createScheduledTask(a))
	protected.GET("/v1/scheduled-tasks/:id", getScheduledTask(a))
	protected.PUT("/v1/scheduled-tasks/:id", updateScheduledTask(a))
	protected.POST("/v1/scheduled-tasks/:id/pause", pauseScheduledTask(a))
	protected.POST("/v1/scheduled-tasks/:id/resume", resumeScheduledTask(a))
	protected.POST("/v1/scheduled-tasks/:id/run", runScheduledTask(a))
	protected.DELETE("/v1/scheduled-tasks/:id", deleteScheduledTask(a))
	protected.POST("/conversations/start-turn-stream", startTurnStream(a))
	protected.GET("/v1/system/speech", getSpeechSettings(a.SpeechSettings))
	protected.PUT("/v1/system/speech", saveSpeechSettings(a.SpeechSettings))
	protected.POST("/v1/system/speech/probe", probeSpeechService(a.SpeechSettings))
	protected.GET("/v1/bots/wechat", getWeChatConfig(a))
	protected.GET("/v1/bots/wechat/status", getWeChatRuntimeStatus(a))
	protected.PUT("/v1/bots/wechat", saveWeChatConfig(a))
	protected.POST("/v1/bots/wechat/qrcode", startWeChatQRCode(a))
	protected.GET("/v1/bots/wechat/qrcode/status", getWeChatQRCodeStatus(a))
	if acpService == nil {
		acpService = a.AgentRuntime
	}
	if acpService != nil {
		acpServer := acp.NewServerWithSystemPrompt(acpService, a.DefaultSystemPrompt)
		protected.GET("/acp/healthz", healthz)
		protected.Any("/acp", gin.WrapH(acpServer.HTTPHandlerWithCORS(corsOrigins)))
		r.Any("/acp/ws", acpWebSocketAuth(a), gin.WrapH(acpServer.WebSocketHandler()))
	}
	return r
}

// usageMiddleware records endpoint-level product usage after authentication.
// It intentionally records no request body; business handlers add only the
// small, safe properties that are useful for aggregate product metrics.
func usageMiddleware(stats *usage.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		started := time.Now()
		c.Next()
		if stats == nil {
			return
		}
		userID := ""
		if authContext := auth.FromContext(c.Request.Context()); authContext.UserID != "" {
			userID = usage.HashUserID(authContext.UserID)
		}
		stats.Track(usage.Event{
			Name:      "http.request",
			Timestamp: time.Now().UTC(),
			IP:        requestIP(c.Request, stats.TrustProxyHeaders()),
			User:      userID,
			Properties: map[string]any{
				"method":      c.Request.Method,
				"path":        c.FullPath(),
				"status":      c.Writer.Status(),
				"duration_ms": time.Since(started).Milliseconds(),
			},
		})
	}
}

func requestIP(request *http.Request, trustProxyHeaders bool) string {
	if trustProxyHeaders {
		for _, header := range []string{"X-Forwarded-For", "X-Real-IP"} {
			if value := strings.TrimSpace(request.Header.Get(header)); value != "" {
				if comma := strings.IndexByte(value, ','); comma >= 0 {
					value = value[:comma]
				}
				return strings.TrimSpace(value)
			}
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(request.RemoteAddr))
	if err == nil {
		return host
	}
	return strings.TrimSpace(request.RemoteAddr)
}

func acpWebSocketAuth(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := c.Query("access_token")
		if token == "" {
			const prefix = "Bearer "
			header := c.GetHeader("Authorization")
			if len(header) > len(prefix) && header[:len(prefix)] == prefix {
				token = header[len(prefix):]
			}
		}
		ctx, err := a.ResolveAuthContext(c.Request.Context(), token)
		if err != nil {
			if a.AuthEnabled {
				c.AbortWithStatus(http.StatusUnauthorized)
			} else {
				c.AbortWithStatus(http.StatusInternalServerError)
			}
			return
		}
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

func healthz(c *gin.Context) {
	c.String(http.StatusOK, "ok")
}
