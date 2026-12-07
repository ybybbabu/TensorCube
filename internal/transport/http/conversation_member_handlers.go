package httptransport

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/conversation"
)

func listConversationMembers(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := auth.FromContext(c.Request.Context())
		members, err := a.Conversations.ListConversationMembers(c.Request.Context(), ctx.UserID, c.Param("id"))
		if err != nil {
			writeConversationError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": memberResponses(members)})
	}
}

func createConversationMember(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body conversationMemberRequest
		if !decodeJSON(c, &body) {
			return
		}
		ctx := auth.FromContext(c.Request.Context())
		member, err := a.Conversations.AddConversationMember(c.Request.Context(), ctx.UserID, c.Param("id"), memberInput(body))
		if err != nil {
			writeConversationError(c, err)
			return
		}
		c.JSON(http.StatusCreated, toConversationMemberResponse(member))
	}
}

func updateConversationMember(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body conversationMemberRequest
		if !decodeJSON(c, &body) {
			return
		}
		ctx := auth.FromContext(c.Request.Context())
		member, err := a.Conversations.UpdateConversationMember(c.Request.Context(), ctx.UserID, c.Param("id"), c.Param("member_id"), memberInput(body))
		if err != nil {
			writeConversationError(c, err)
			return
		}
		c.JSON(http.StatusOK, toConversationMemberResponse(member))
	}
}

func deleteConversationMember(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := auth.FromContext(c.Request.Context())
		if err := a.Conversations.DeleteConversationMember(c.Request.Context(), ctx.UserID, c.Param("id"), c.Param("member_id")); err != nil {
			writeConversationError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func listMemberDispatchLogs(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := auth.FromContext(c.Request.Context())
		limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
		logs, err := a.Conversations.ListMemberDispatchLogs(c.Request.Context(), ctx.UserID, c.Param("id"), c.Query("member_id"), limit)
		if err != nil {
			writeConversationError(c, err)
			return
		}
		result := make([]memberDispatchLogResponse, 0, len(logs))
		for _, item := range logs {
			result = append(result, memberDispatchLogResponse{ID: item.ID, MemberID: item.MemberID, Trigger: item.Trigger, Status: item.Status, Summary: item.Summary, StartedAt: item.StartedAt, CompletedAt: item.CompletedAt})
		}
		c.JSON(http.StatusOK, gin.H{"items": result})
	}
}

func memberInput(body conversationMemberRequest) conversation.ConversationMemberInput {
	return conversation.ConversationMemberInput{PersonID: strings.TrimSpace(body.PersonID), Name: strings.TrimSpace(body.Name), Description: strings.TrimSpace(body.Description), RoleDescription: strings.TrimSpace(body.RoleDescription), IsLeader: body.IsLeader, ScheduleEnabled: body.ScheduleEnabled, ScheduleIntervalSeconds: body.ScheduleIntervalSeconds}
}

func memberResponses(items []conversation.ConversationMember) []conversationMemberResponse {
	result := make([]conversationMemberResponse, 0, len(items))
	for _, item := range items {
		result = append(result, toConversationMemberResponse(item))
	}
	return result
}

func toConversationMemberResponse(item conversation.ConversationMember) conversationMemberResponse {
	name := item.Name
	if name == "" {
		name = item.Person.Name
	}
	description := item.Description
	if description == "" {
		description = item.Person.Description
	}
	return conversationMemberResponse{ID: item.ID, PersonID: item.PersonID, Name: name, Description: description, RoleDescription: item.RoleDescription, Position: item.Position, IsLeader: item.IsLeader, ScheduleEnabled: item.ScheduleEnabled, ScheduleIntervalSeconds: item.ScheduleIntervalSeconds, Status: item.Status, LastScheduledAt: item.LastScheduledAt, NextScheduledAt: item.NextScheduledAt}
}
