package httptransport

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/scheduledtask"
)

func scheduledTaskService(a *app.App, c *gin.Context) (*scheduledtask.Service, bool) {
	if a == nil || a.ScheduledTasks == nil {
		c.String(http.StatusNotImplemented, "scheduled task service is unavailable")
		return nil, false
	}
	return a.ScheduledTasks, true
}

func scheduledTaskFromRequest(ownerID string, body scheduledTaskRequest) scheduledtask.Task {
	return scheduledtask.Task{
		OwnerID: ownerID, Name: strings.TrimSpace(body.Name), Description: strings.TrimSpace(body.Description),
		Prompt: strings.TrimSpace(body.Prompt), Recurrence: strings.TrimSpace(body.Recurrence), IntervalSeconds: body.IntervalSeconds,
		CronExpression: strings.TrimSpace(body.CronExpression), Timezone: strings.TrimSpace(body.Timezone), TargetMode: strings.TrimSpace(body.TargetMode),
		ConversationID: strings.TrimSpace(body.ConversationID), ProjectPath: strings.TrimSpace(body.ProjectPath),
		AgentID: strings.TrimSpace(body.AgentID), ModelProviderID: strings.TrimSpace(body.ModelProviderID), ModelID: strings.TrimSpace(body.ModelID),
		ReasoningEffort: strings.TrimSpace(body.ReasoningEffort), PrimaryWorkingDir: strings.TrimSpace(body.PrimaryWorkingDir),
		AdditionalWorkingDirs: body.AdditionalWorkingDirs, PrimaryMode: strings.TrimSpace(body.PrimaryMode),
		AdditionalModes: body.AdditionalModes, MCPServers: body.MCPServers, ActiveSkills: body.ActiveSkills,
		Status: strings.TrimSpace(body.Status),
	}
}

func listScheduledTasks(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		service, ok := scheduledTaskService(a, c)
		if !ok {
			return
		}
		items, err := service.List(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID)
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		result := make([]scheduledTaskResponse, 0, len(items))
		for _, item := range items {
			result = append(result, toScheduledTaskResponse(item))
		}
		c.JSON(http.StatusOK, gin.H{"items": result})
	}
}

func createScheduledTask(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		service, ok := scheduledTaskService(a, c)
		if !ok {
			return
		}
		var body scheduledTaskRequest
		if !decodeJSON(c, &body) {
			return
		}
		task, err := service.Create(c.Request.Context(), scheduledTaskFromRequest(auth.FromContext(c.Request.Context()).UserID, body))
		if err != nil {
			writeScheduledTaskError(c, err)
			return
		}
		c.JSON(http.StatusCreated, toScheduledTaskResponse(task))
	}
}

func updateScheduledTask(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		service, ok := scheduledTaskService(a, c)
		if !ok {
			return
		}
		var body scheduledTaskRequest
		if !decodeJSON(c, &body) {
			return
		}
		task := scheduledTaskFromRequest(auth.FromContext(c.Request.Context()).UserID, body)
		task.ID = c.Param("id")
		updated, err := service.Update(c.Request.Context(), task)
		if err != nil {
			writeScheduledTaskError(c, err)
			return
		}
		c.JSON(http.StatusOK, toScheduledTaskResponse(updated))
	}
}

func getScheduledTask(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		service, ok := scheduledTaskService(a, c)
		if !ok {
			return
		}
		task, err := service.Get(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID, c.Param("id"))
		if err != nil {
			writeScheduledTaskError(c, err)
			return
		}
		c.JSON(http.StatusOK, toScheduledTaskResponse(task))
	}
}

func pauseScheduledTask(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		service, ok := scheduledTaskService(a, c)
		if !ok {
			return
		}
		err := service.Pause(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID, c.Param("id"))
		if err != nil {
			writeScheduledTaskError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func resumeScheduledTask(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		service, ok := scheduledTaskService(a, c)
		if !ok {
			return
		}
		err := service.Resume(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID, c.Param("id"))
		if err != nil {
			writeScheduledTaskError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func runScheduledTask(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		service, ok := scheduledTaskService(a, c)
		if !ok {
			return
		}
		err := service.RunNow(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID, c.Param("id"))
		if err != nil {
			writeScheduledTaskError(c, err)
			return
		}
		c.Status(http.StatusAccepted)
	}
}

func deleteScheduledTask(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		service, ok := scheduledTaskService(a, c)
		if !ok {
			return
		}
		err := service.Delete(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID, c.Param("id"))
		if err != nil {
			writeScheduledTaskError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func writeScheduledTaskError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, scheduledtask.ErrInvalid):
		c.String(http.StatusBadRequest, err.Error())
	case errors.Is(err, scheduledtask.ErrNotFound):
		c.String(http.StatusNotFound, err.Error())
	default:
		c.String(http.StatusInternalServerError, err.Error())
	}
}
