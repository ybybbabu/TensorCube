package httptransport

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/conversation"
)

func listPeople(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		authCtx := auth.FromContext(c.Request.Context())
		items, err := a.Conversations.ListPeople(c.Request.Context(), authCtx.UserID)
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		result := make([]personResponse, 0, len(items))
		for _, p := range items {
			result = append(result, personResponse{ID: p.ID, Name: p.Name, Description: p.Description})
		}
		c.JSON(http.StatusOK, gin.H{"items": result})
	}
}

func createPerson(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body createPersonRequest
		if !decodeJSON(c, &body) {
			return
		}
		if strings.TrimSpace(body.Name) == "" {
			c.String(http.StatusBadRequest, "person name is required")
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		p, err := a.Conversations.CreatePerson(c.Request.Context(), authCtx.UserID, strings.TrimSpace(body.Name), strings.TrimSpace(body.Description))
		if err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		c.JSON(http.StatusCreated, personResponse{ID: p.ID, Name: p.Name, Description: p.Description})
	}
}

func updatePerson(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body createPersonRequest
		if !decodeJSON(c, &body) {
			return
		}
		if strings.TrimSpace(body.Name) == "" {
			c.String(http.StatusBadRequest, "person name is required")
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		person, err := a.Conversations.UpdatePerson(c.Request.Context(), authCtx.UserID, c.Param("id"), strings.TrimSpace(body.Name), strings.TrimSpace(body.Description))
		if err != nil {
			writeConversationError(c, err)
			return
		}
		c.JSON(http.StatusOK, personResponse{ID: person.ID, Name: person.Name, Description: person.Description})
	}
}

func deletePerson(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		authCtx := auth.FromContext(c.Request.Context())
		if err := a.Conversations.DeletePerson(c.Request.Context(), authCtx.UserID, c.Param("id")); err != nil {
			writeConversationError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func createTeam(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body createTeamRequest
		if !decodeJSON(c, &body) {
			return
		}
		if strings.TrimSpace(body.Name) == "" {
			c.String(http.StatusBadRequest, "team name is required")
			return
		}
		if len(body.Members) == 0 {
			c.String(http.StatusBadRequest, "at least one team member is required")
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		inputs := teamInputs(body.Members)
		team, err := a.Conversations.CreateTeam(c.Request.Context(), authCtx.UserID, strings.TrimSpace(body.Name), strings.TrimSpace(body.Description), inputs)
		if err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		c.JSON(http.StatusCreated, toTeamResponse(team))
	}
}

func updateTeam(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body createTeamRequest
		if !decodeJSON(c, &body) {
			return
		}
		if strings.TrimSpace(body.Name) == "" {
			c.String(http.StatusBadRequest, "team name is required")
			return
		}
		if len(body.Members) == 0 {
			c.String(http.StatusBadRequest, "at least one team member is required")
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		team, err := a.Conversations.UpdateTeam(c.Request.Context(), authCtx.UserID, c.Param("id"), strings.TrimSpace(body.Name), strings.TrimSpace(body.Description), teamInputs(body.Members))
		if err != nil {
			writeConversationError(c, err)
			return
		}
		c.JSON(http.StatusOK, toTeamResponse(team))
	}
}

func listTeams(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		authCtx := auth.FromContext(c.Request.Context())
		items, err := a.Conversations.ListTeams(c.Request.Context(), authCtx.UserID)
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		result := make([]teamResponse, 0, len(items))
		for _, item := range items {
			result = append(result, toTeamResponse(item))
		}
		c.JSON(http.StatusOK, gin.H{"items": result})
	}
}

func teamInputs(members []teamMemberRequest) []conversation.TeamMemberInput {
	inputs := make([]conversation.TeamMemberInput, 0, len(members))
	for _, member := range members {
		inputs = append(inputs, conversation.TeamMemberInput{
			PersonID:        strings.TrimSpace(member.PersonID),
			Name:            strings.TrimSpace(member.Name),
			Description:     strings.TrimSpace(member.Description),
			RoleDescription: strings.TrimSpace(member.RoleDescription),
		})
	}
	return inputs
}

func toTeamResponse(team conversation.Team) teamResponse {
	result := teamResponse{ID: team.ID, Name: team.Name, Description: team.Description, CreatedAt: team.CreatedAt, UpdatedAt: team.UpdatedAt, Members: make([]teamMemberResponse, 0, len(team.Members))}
	for _, m := range team.Members {
		result.Members = append(result.Members, teamMemberResponse{PersonID: m.PersonID, Name: m.Person.Name, Description: m.Person.Description, RoleDescription: m.RoleDescription, Position: m.Position})
	}
	return result
}
