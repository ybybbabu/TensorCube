package httptransport

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/projectrules"
)

func createConversation(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body createConversationRequest
		if !decodeJSON(c, &body) {
			return
		}
		title := strings.TrimSpace(body.Title)
		if body.ToolPermissionMode != "" && body.ToolPermissionMode != "approval" && body.ToolPermissionMode != "full_access" {
			c.String(http.StatusBadRequest, "tool_permission_mode must be approval or full_access")
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		memberInputs := make([]conversation.ConversationMemberInput, 0, len(body.Members))
		for _, member := range body.Members {
			memberInputs = append(memberInputs, conversation.ConversationMemberInput{PersonID: strings.TrimSpace(member.PersonID), Name: strings.TrimSpace(member.Name), Description: strings.TrimSpace(member.Description), RoleDescription: strings.TrimSpace(member.RoleDescription), IsLeader: member.IsLeader, ScheduleEnabled: member.ScheduleEnabled, ScheduleIntervalSeconds: member.ScheduleIntervalSeconds})
		}
		workspace := conversation.Workspace{
			PrimaryWorkingDir: strings.TrimSpace(body.PrimaryWorkingDir), AdditionalWorkingDirs: body.AdditionalWorkingDirs,
			PrimaryMode: strings.TrimSpace(body.PrimaryMode), AdditionalModes: body.AdditionalModes,
			Description: strings.TrimSpace(body.Description), CustomInstructions: strings.TrimSpace(body.CustomInstructions), Members: memberInputs,
			ModelProviderID:    strings.TrimSpace(body.ModelProviderID),
			ModelID:            strings.TrimSpace(body.ModelID),
			ReasoningEffort:    strings.TrimSpace(body.ReasoningEffort),
			ToolPermissionMode: strings.TrimSpace(body.ToolPermissionMode),
		}
		conv, err := a.Conversations.StartConversation(c.Request.Context(), authCtx.UserID, strings.TrimSpace(body.AgentID), title, workspace)
		if err != nil {
			writeConversationError(c, err)
			return
		}
		c.JSON(http.StatusCreated, toConversationResponse(conv))
	}
}

func recommendPeople(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body struct {
			Title       string `json:"title"`
			Description string `json:"description"`
		}
		if !decodeJSON(c, &body) {
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		items, err := a.Conversations.RecommendPeople(c.Request.Context(), authCtx.UserID, strings.TrimSpace(body.Title), strings.TrimSpace(body.Description))
		if err != nil {
			writeConversationError(c, err)
			return
		}
		result := make([]peopleRecommendationResponse, 0, len(items))
		for _, item := range items {
			result = append(result, peopleRecommendationResponse{PersonID: item.PersonID, Reason: item.Reason})
		}
		c.JSON(http.StatusOK, gin.H{"items": result})
	}
}

func listConversations(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		authCtx := auth.FromContext(c.Request.Context())
		items, err := a.Conversations.ListConversations(c.Request.Context(), authCtx.UserID, c.Query("include_archived") == "true")
		if err != nil {
			writeConversationError(c, err)
			return
		}
		result := make([]conversationResponse, 0, len(items))
		for _, item := range items {
			response := toConversationResponse(item)
			if a.ConversationHost != nil {
				if active, ok := a.ConversationHost.ActiveTurnFor(authCtx.UserID, item.ID); ok {
					response.ActiveTurnID = active.TurnID
					response.TurnStatus = string(active.Status)
				}
			}
			result = append(result, response)
		}
		c.JSON(http.StatusOK, gin.H{"items": result})
	}
}

func createSideChat(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body createSideChatRequest
		if !decodeJSON(c, &body) {
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		title := strings.TrimSpace(body.Title)
		if title == "" {
			title = "侧边聊天"
		}
		conv, err := a.Conversations.StartSideConversation(c.Request.Context(), authCtx.UserID, c.Param("id"), title, body.ContextItems)
		if err != nil {
			writeConversationError(c, err)
			return
		}
		c.JSON(http.StatusCreated, toConversationResponse(conv))
	}
}

func listSideChats(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		authCtx := auth.FromContext(c.Request.Context())
		if _, err := a.Conversations.GetConversation(c.Request.Context(), authCtx.UserID, c.Param("id")); err != nil {
			writeConversationError(c, err)
			return
		}
		items, err := a.Conversations.ListSideConversations(c.Request.Context(), authCtx.UserID, c.Param("id"), c.Query("include_archived") == "true")
		if err != nil {
			writeConversationError(c, err)
			return
		}
		result := make([]conversationResponse, 0, len(items))
		for _, item := range items {
			result = append(result, toConversationResponse(item))
		}
		c.JSON(http.StatusOK, gin.H{"items": result})
	}
}

func getConversation(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		authCtx := auth.FromContext(c.Request.Context())
		conv, err := a.Conversations.GetConversation(c.Request.Context(), authCtx.UserID, c.Param("id"))
		if err != nil {
			writeConversationError(c, err)
			return
		}
		c.JSON(http.StatusOK, toConversationResponse(conv))
	}
}

func updateConversation(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body updateConversationRequest
		if !decodeJSON(c, &body) {
			return
		}
		if body.Title == nil && body.Pinned == nil && body.Status == nil && body.WidthMode == nil && body.ModelProviderID == nil && body.ModelID == nil && body.ReasoningEffort == nil && body.ToolPermissionMode == nil && body.PrimaryWorkingDir == nil && body.AdditionalWorkingDirs == nil && body.CustomInstructions == nil {
			c.String(http.StatusBadRequest, "at least one conversation field is required")
			return
		}
		if body.Title != nil {
			title := strings.TrimSpace(*body.Title)
			if title == "" {
				c.String(http.StatusBadRequest, "conversation title is required")
				return
			}
			body.Title = &title
		}
		if body.Status != nil && *body.Status != "active" && *body.Status != "archived" {
			c.String(http.StatusBadRequest, "conversation status must be active or archived")
			return
		}
		if body.WidthMode != nil && *body.WidthMode != "normal" && *body.WidthMode != "wide" && *body.WidthMode != "full" {
			c.String(http.StatusBadRequest, "conversation width_mode must be normal, wide, or full")
			return
		}
		if body.ToolPermissionMode != nil && *body.ToolPermissionMode != "approval" && *body.ToolPermissionMode != "full_access" {
			c.String(http.StatusBadRequest, "tool_permission_mode must be approval or full_access")
			return
		}
		if err := validateWorkspaceUpdate(body.PrimaryWorkingDir, body.AdditionalWorkingDirs); err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		conv, err := a.Conversations.UpdateConversation(c.Request.Context(), authCtx.UserID, conversation.ConversationPatch{
			ID:                    c.Param("id"),
			Title:                 body.Title,
			Pinned:                body.Pinned,
			Status:                body.Status,
			WidthMode:             body.WidthMode,
			ModelProviderID:       body.ModelProviderID,
			ModelID:               body.ModelID,
			ReasoningEffort:       body.ReasoningEffort,
			ToolPermissionMode:    body.ToolPermissionMode,
			PrimaryWorkingDir:     body.PrimaryWorkingDir,
			AdditionalWorkingDirs: body.AdditionalWorkingDirs,
			CustomInstructions:    body.CustomInstructions,
			Version:               body.Version,
		})
		if err != nil {
			writeConversationError(c, err)
			return
		}
		c.JSON(http.StatusOK, toConversationResponse(conv))
	}
}

func validateWorkspaceUpdate(primary *string, additional *[]string) error {
	paths := make([]string, 0, 1)
	if primary != nil {
		paths = append(paths, *primary)
	}
	if additional != nil {
		paths = append(paths, *additional...)
	}
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("workspace directory is unavailable: %s", path)
		}
		if !info.IsDir() {
			return fmt.Errorf("workspace path is not a directory: %s", path)
		}
	}
	return nil
}

func getProjectInstructions(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := strings.TrimSpace(c.Query("path"))
		if path == "" {
			c.String(http.StatusBadRequest, "project path is required")
			return
		}
		content, err := readProjectInstructions(path)
		if err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		c.JSON(http.StatusOK, gin.H{"path": path, "instructions": content})
	}
}

func putProjectInstructions(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body struct {
			Path         string `json:"path"`
			Instructions string `json:"instructions"`
		}
		if !decodeJSON(c, &body) {
			return
		}
		if err := writeProjectInstructions(body.Path, body.Instructions); err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		c.JSON(http.StatusOK, gin.H{"path": strings.TrimSpace(body.Path), "instructions": strings.TrimSpace(body.Instructions)})
	}
}

func projectInstructionsPath(projectPath string) (string, error) {
	projectPath = strings.TrimSpace(projectPath)
	if projectPath == "" {
		return "", fmt.Errorf("project path is required")
	}
	info, err := os.Stat(projectPath)
	if err != nil {
		return "", fmt.Errorf("project directory is unavailable: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("project path is not a directory")
	}
	return projectrules.CustomPath(projectPath), nil
}

func readProjectInstructions(projectPath string) (string, error) {
	path, err := projectInstructionsPath(projectPath)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func writeProjectInstructions(projectPath, content string) error {
	path, err := projectInstructionsPath(projectPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strings.TrimSpace(content)), 0o600)
}

func deleteConversation(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var version *int64
		if raw := strings.TrimSpace(c.Query("version")); raw != "" {
			parsed, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || parsed < 1 {
				c.String(http.StatusBadRequest, "version must be a positive integer")
				return
			}
			version = &parsed
		}
		hard := strings.TrimSpace(c.Query("hard")) == "true" || strings.TrimSpace(c.Query("hard")) == "1"
		authCtx := auth.FromContext(c.Request.Context())
		if err := a.Conversations.DeleteConversation(c.Request.Context(), authCtx.UserID, c.Param("id"), version, hard); err != nil {
			writeConversationError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func forkConversation(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body forkConversationRequest
		if !decodeJSON(c, &body) {
			return
		}
		messageID := strings.TrimSpace(body.MessageID)
		if messageID == "" {
			c.String(http.StatusBadRequest, "message_id is required")
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		conv, err := a.Conversations.ForkConversation(c.Request.Context(), authCtx.UserID, c.Param("id"), messageID)
		if err != nil {
			writeConversationError(c, err)
			return
		}
		c.JSON(http.StatusCreated, toConversationResponse(conv))
	}
}

func reviseConversation(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body reviseConversationRequest
		if !decodeJSON(c, &body) {
			return
		}
		messageID := strings.TrimSpace(body.MessageID)
		if messageID == "" {
			c.String(http.StatusBadRequest, "message_id is required")
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		conv, err := a.Conversations.ReviseConversation(c.Request.Context(), authCtx.UserID, c.Param("id"), messageID)
		if err != nil {
			writeConversationError(c, err)
			return
		}
		c.JSON(http.StatusOK, toConversationResponse(conv))
	}
}

func listConversationMessages(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		authCtx := auth.FromContext(c.Request.Context())
		conversationID := c.Param("id")
		if _, err := a.Conversations.GetConversation(c.Request.Context(), authCtx.UserID, conversationID); err != nil {
			writeConversationError(c, err)
			return
		}
		// ?limit=&before= enables backward paging from the newest row.
		// Without either parameter the endpoint keeps its original
		// return-everything behavior for compatibility.
		limit := 0
		if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
			parsed, err := strconv.ParseInt(raw, 10, 32)
			if err != nil || parsed < 0 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid limit"})
				return
			}
			limit = int(parsed)
		}
		before := int64(0)
		if raw := strings.TrimSpace(c.Query("before")); raw != "" {
			parsed, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || parsed < 0 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid before"})
				return
			}
			before = parsed
		}
		if limit == 0 && before == 0 {
			messages, err := a.Conversations.ListMessages(c.Request.Context(), conversationID)
			if err != nil {
				writeConversationError(c, err)
				return
			}
			c.JSON(http.StatusOK, gin.H{"items": toMessageResponses(messages), "has_more": false})
			return
		}
		page, err := a.Conversations.ListMessagesPage(c.Request.Context(), conversationID, before, limit)
		if err != nil {
			writeConversationError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": toMessageResponses(page.Messages), "has_more": page.HasMore})
	}
}

func toMessageResponses(messages []conversation.Message) []messageResponse {
	result := make([]messageResponse, 0, len(messages))
	for _, message := range messages {
		result = append(result, messageResponse{
			ID:             message.ID,
			ConversationID: message.ConversationID,
			TurnID:         message.TurnID,
			Kind:           message.Kind,
			StepID:         message.StepID,
			StepIndex:      message.StepIndex,
			Role:           message.Role,
			Text:           message.Text,
			Status:         message.Status,
			TurnStatus:     string(message.TurnStatus),
			CreatedAt:      message.CreatedAt,
			Metadata:       message.Metadata,
			Sequence:       message.Sequence,
		})
	}
	return result
}

func toConversationResponse(conv conversation.Conversation) conversationResponse {
	result := conversationResponse{
		ID:                    conv.ID,
		AgentID:               conv.AgentID,
		RuntimeType:           conv.RuntimeType,
		Type:                  conv.Type,
		ParentConversationID:  conv.ParentConversationID,
		SideChatContext:       conv.SideChatContext,
		Title:                 conv.Title,
		Description:           conv.Description,
		CustomInstructions:    conv.CustomInstructions,
		Status:                conv.Status,
		Pinned:                conv.Pinned,
		Version:               conv.Version,
		CreatedAt:             conv.CreatedAt,
		UpdatedAt:             conv.UpdatedAt,
		LastMessageAt:         conv.LastMessageAt,
		PrimaryProjectPath:    conv.PrimaryWorkspace.SourcePath,
		PrimaryWorkingDir:     conv.PrimaryWorkingDir,
		AdditionalWorkingDirs: conv.AdditionalWorkingDirs,
		PrimaryMode:           conv.PrimaryWorkspace.Mode,
	}
	for _, member := range conv.Members {
		name := member.Name
		if name == "" {
			name = member.Person.Name
		}
		description := member.Description
		if description == "" {
			description = member.Person.Description
		}
		result.Members = append(result.Members, conversationMemberResponse{ID: member.ID, PersonID: member.PersonID, Name: name, Description: description, RoleDescription: member.RoleDescription, Position: member.Position, IsLeader: member.IsLeader, ScheduleEnabled: member.ScheduleEnabled, ScheduleIntervalSeconds: member.ScheduleIntervalSeconds, Status: member.Status, LastScheduledAt: member.LastScheduledAt, NextScheduledAt: member.NextScheduledAt})
	}
	for _, item := range conv.AdditionalWorkspaces {
		result.AdditionalModes = append(result.AdditionalModes, item.Mode)
		result.AdditionalWorktreePaths = append(result.AdditionalWorktreePaths, item.WorktreePath)
	}
	result.PrimaryWorktreePath = conv.PrimaryWorkspace.WorktreePath
	result.WidthMode = conv.WidthMode
	result.ModelProviderID = conv.ModelProviderID
	result.ModelID = conv.ModelID
	result.ReasoningEffort = conv.ReasoningEffort
	result.ToolPermissionMode = conv.ToolPermissionMode
	return result
}

func writeConversationError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, conversation.ErrNotFound):
		c.String(http.StatusNotFound, err.Error())
	case errors.Is(err, conversation.ErrConflict):
		c.String(http.StatusConflict, err.Error())
	case errors.Is(err, conversation.ErrInvalidReference):
		c.String(http.StatusBadRequest, err.Error())
	default:
		c.String(http.StatusInternalServerError, err.Error())
	}
}
