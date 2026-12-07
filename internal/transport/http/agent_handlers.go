package httptransport

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"voice-agent-system/internal/agentprompt"
	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/conversation"
)

// getRuntimeConfig exposes the user-scoped runtime configuration. The
// compatibility /agents handlers below use the same storage and projection.
func getRuntimeConfig(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		authCtx := auth.FromContext(c.Request.Context())
		runtime, err := a.Conversations.RuntimeAgent(c.Request.Context(), authCtx.UserID)
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		c.JSON(http.StatusOK, newAgentResponse(runtime))
	}
}

func saveRuntimeConfig(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body createAgentRequest
		if !decodeJSON(c, &body) {
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		if _, err := a.Conversations.SaveUserRuntimeSettings(c.Request.Context(), authCtx.UserID, conversation.CreateAgentInput{
			SystemPromptMode: body.SystemPromptMode, CustomInstructions: body.CustomInstructions, MCPServers: body.MCPServers, ShellNetwork: body.ShellNetwork, SSHAccess: body.SSHAccess, FileAccess: body.FileAccess, HistoryMode: body.HistoryMode,
			DefaultProviderID: body.DefaultProviderID, DefaultModelID: body.DefaultModelID, ReasoningEffort: body.ReasoningEffort,
		}); err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		runtime, err := a.Conversations.RuntimeAgent(c.Request.Context(), authCtx.UserID)
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		c.JSON(http.StatusOK, newAgentResponse(runtime))
	}
}

func getMCPStatus(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		profile, err := a.Conversations.RuntimeAgent(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID)
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": a.MCPManager.Status(profile.ID, profile.MCPServers, profile.ShellNetwork, profile.FileAccess)})
	}
}

func patchDefaultModel(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body patchDefaultModelRequest
		if !decodeJSON(c, &body) {
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		if _, err := a.Conversations.PatchDefaultModel(c.Request.Context(), authCtx.UserID, body.DefaultProviderID, body.DefaultModelID, body.ReasoningEffort); err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		runtime, err := a.Conversations.RuntimeAgent(c.Request.Context(), authCtx.UserID)
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		c.JSON(http.StatusOK, newAgentResponse(runtime))
	}
}

func createAgent(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body createAgentRequest
		if !decodeJSON(c, &body) {
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		agent, err := a.Conversations.CreateAgent(c.Request.Context(), authCtx.UserID, conversation.CreateAgentInput{
			Name: body.Name, SystemPromptMode: body.SystemPromptMode, CustomInstructions: body.CustomInstructions,
			PrimaryWorkingDir: body.PrimaryWorkingDir, AdditionalWorkingDirs: body.AdditionalWorkingDirs,
			MCPServers: body.MCPServers, ShellNetwork: body.ShellNetwork, SSHAccess: body.SSHAccess, FileAccess: body.FileAccess, HistoryMode: body.HistoryMode,
		})
		if err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		c.JSON(http.StatusOK, newAgentResponse(agent))
	}
}

func updateAgent(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body createAgentRequest
		if !decodeJSON(c, &body) {
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		_, err := a.Conversations.GetAgent(c.Request.Context(), authCtx.UserID, c.Param("id"))
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, conversation.ErrNotFound) {
				status = http.StatusNotFound
			}
			c.String(status, err.Error())
			return
		}
		updated, err := a.Conversations.UpdateAgent(c.Request.Context(), authCtx.UserID, c.Param("id"), conversation.CreateAgentInput{
			Name: body.Name, SystemPromptMode: body.SystemPromptMode, CustomInstructions: body.CustomInstructions,
			PrimaryWorkingDir: body.PrimaryWorkingDir, AdditionalWorkingDirs: body.AdditionalWorkingDirs,
			MCPServers: body.MCPServers, ShellNetwork: body.ShellNetwork, SSHAccess: body.SSHAccess, FileAccess: body.FileAccess, HistoryMode: body.HistoryMode,
		})
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, conversation.ErrNotFound) {
				status = http.StatusNotFound
			}
			c.String(status, err.Error())
			return
		}
		c.JSON(http.StatusOK, newAgentResponse(updated))
	}
}

func listAgents(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		authCtx := auth.FromContext(c.Request.Context())
		items, err := a.Conversations.ListAgents(c.Request.Context(), authCtx.UserID)
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		result := make([]agentResponse, 0, len(items))
		for _, item := range items {
			result = append(result, newAgentResponse(item))
		}
		c.JSON(http.StatusOK, gin.H{"items": result})
	}
}

func newAgentResponse(agent conversation.Agent) agentResponse {
	return agentResponse{
		ID:                    agent.ID,
		Name:                  agent.Name,
		Description:           agent.Description,
		SystemPrompt:          agent.SystemPrompt,
		SystemPromptMode:      agentprompt.NormalizeMode(agent.SystemPromptMode),
		CustomInstructions:    agent.CustomInstructions,
		PrimaryWorkingDir:     agent.PrimaryWorkingDir,
		AdditionalWorkingDirs: agent.AdditionalWorkingDirs,
		MCPServers:            agent.MCPServers,
		ShellNetwork:          agent.ShellNetwork,
		SSHAccess:             agent.SSHAccess, FileAccess: agent.FileAccess, HistoryMode: agent.HistoryMode,
		DefaultProviderID: agent.DefaultProviderID,
		DefaultModelID:    agent.DefaultModelID,
		ReasoningEffort:   agent.ReasoningEffort,
		CreatedAt:         agent.CreatedAt,
	}
}
