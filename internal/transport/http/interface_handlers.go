package httptransport

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/customui"
	"voice-agent-system/internal/scheduledtask"
)

func interfaceAutomationService(a *app.App, c *gin.Context) (*customui.AutomationService, bool) {
	if a == nil || a.InterfaceAutomations == nil {
		c.String(http.StatusNotImplemented, "interface automation is unavailable")
		return nil, false
	}
	return a.InterfaceAutomations, true
}

func listInterfaces(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.Interfaces == nil {
			c.String(http.StatusNotImplemented, "interface management is unavailable")
			return
		}
		items, err := a.Interfaces.List(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID)
		if err != nil {
			writeInterfaceError(c, err)
			return
		}
		result := make([]interfaceResponse, 0, len(items))
		for _, item := range items {
			result = append(result, toInterfaceResponseWithWarnings(a, item))
		}
		c.JSON(http.StatusOK, gin.H{"items": result})
	}
}

func createInterface(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.Interfaces == nil {
			c.String(http.StatusNotImplemented, "interface management is unavailable")
			return
		}
		var body interfaceRequest
		if !decodeJSON(c, &body) {
			return
		}
		item, err := a.Interfaces.Create(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID, body.Name, body.Description, string(body.Schema))
		if err != nil {
			writeInterfaceError(c, err)
			return
		}
		c.JSON(http.StatusCreated, toInterfaceResponseWithWarnings(a, item))
	}
}

func getInterface(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.Interfaces == nil {
			c.String(http.StatusNotImplemented, "interface management is unavailable")
			return
		}
		item, err := a.Interfaces.Get(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID, c.Param("id"))
		if err != nil {
			writeInterfaceError(c, err)
			return
		}
		c.JSON(http.StatusOK, toInterfaceResponseWithWarnings(a, item))
	}
}

func updateInterface(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.Interfaces == nil {
			c.String(http.StatusNotImplemented, "interface management is unavailable")
			return
		}
		var body interfaceRequest
		if !decodeJSON(c, &body) {
			return
		}
		item, err := a.Interfaces.Update(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID, c.Param("id"), body.Name, body.Description, string(body.Schema), body.Version)
		if err != nil {
			writeInterfaceError(c, err)
			return
		}
		c.JSON(http.StatusOK, toInterfaceResponseWithWarnings(a, item))
	}
}

func patchInterface(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.Interfaces == nil {
			c.String(http.StatusNotImplemented, "interface management is unavailable")
			return
		}
		var body interfacePatchRequest
		if !decodeJSON(c, &body) {
			return
		}
		var schema *string
		if body.Schema != nil {
			value := string(*body.Schema)
			schema = &value
		}
		item, err := a.Interfaces.Patch(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID, c.Param("id"), customui.PatchInput{Name: body.Name, Description: body.Description, SchemaJSON: schema, Version: body.Version})
		if err != nil {
			writeInterfaceError(c, err)
			return
		}
		c.JSON(http.StatusOK, toInterfaceResponseWithWarnings(a, item))
	}
}

func deleteInterface(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.Interfaces == nil {
			c.String(http.StatusNotImplemented, "interface management is unavailable")
			return
		}
		var err error
		ownerID := auth.FromContext(c.Request.Context()).UserID
		if a.InterfaceAutomations != nil {
			err = a.InterfaceAutomations.DeleteInterface(c.Request.Context(), ownerID, c.Param("id"))
		} else {
			err = a.Interfaces.Delete(c.Request.Context(), ownerID, c.Param("id"))
		}
		if err != nil {
			writeInterfaceError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func getInterfaceAutomation(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		service, ok := interfaceAutomationService(a, c)
		if !ok {
			return
		}
		item, err := service.Get(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID, c.Param("id"))
		if err != nil {
			writeInterfaceError(c, err)
			return
		}
		c.JSON(http.StatusOK, toInterfaceAutomationResponse(item))
	}
}

func saveInterfaceAutomation(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		service, ok := interfaceAutomationService(a, c)
		if !ok {
			return
		}
		var body interfaceAutomationRequest
		if !decodeJSON(c, &body) {
			return
		}
		item, err := service.Save(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID, c.Param("id"), customui.AutomationInput{
			Prompt: body.Prompt, Recurrence: body.Recurrence, IntervalSeconds: body.IntervalSeconds,
			CronExpression: body.CronExpression, Enabled: body.Enabled,
			ModelProviderID: body.ModelProviderID, ModelID: body.ModelID, ReasoningEffort: body.ReasoningEffort,
		})
		if err != nil {
			writeInterfaceError(c, err)
			return
		}
		c.JSON(http.StatusOK, toInterfaceAutomationResponse(item))
	}
}

func runInterfaceAutomation(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		service, ok := interfaceAutomationService(a, c)
		if !ok {
			return
		}
		err := service.RunNow(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID, c.Param("id"))
		if err != nil {
			writeInterfaceError(c, err)
			return
		}
		c.Status(http.StatusAccepted)
	}
}

func pauseInterfaceAutomation(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		service, ok := interfaceAutomationService(a, c)
		if !ok {
			return
		}
		err := service.Pause(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID, c.Param("id"))
		if err != nil {
			writeInterfaceError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func resumeInterfaceAutomation(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		service, ok := interfaceAutomationService(a, c)
		if !ok {
			return
		}
		err := service.Resume(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID, c.Param("id"))
		if err != nil {
			writeInterfaceError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func toInterfaceResponse(item customui.Interface) interfaceResponse {
	return interfaceResponse{ID: item.ID, Name: item.Name, Description: item.Description, Schema: []byte(item.SchemaJSON), Version: item.Version, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt}
}

// toInterfaceResponseWithWarnings appends the render-time embed allow-list
// check result so the UI can show blocked-embed hints instead of failing the
// create/save itself.
func toInterfaceResponseWithWarnings(a *app.App, item customui.Interface) interfaceResponse {
	response := toInterfaceResponse(item)
	if a.Interfaces != nil {
		response.EmbedWarnings = a.Interfaces.CheckEmbedHosts(item.SchemaJSON)
	}
	return response
}

func toInterfaceAutomationResponse(item customui.Automation) interfaceAutomationResponse {
	return interfaceAutomationResponse{TaskID: item.TaskID, Prompt: item.Prompt, Recurrence: item.Recurrence, IntervalSeconds: item.IntervalSeconds, CronExpression: item.CronExpression, Enabled: item.Enabled, ModelProviderID: item.ModelProviderID, ModelID: item.ModelID, ReasoningEffort: item.ReasoningEffort, Status: item.Status, NextRunAt: item.NextRunAt, LastRunAt: item.LastRunAt, LastError: item.LastError, RunCount: item.RunCount}
}

func writeInterfaceError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, customui.ErrNotFound):
		c.String(http.StatusNotFound, err.Error())
	case errors.Is(err, customui.ErrInvalidRequest), errors.Is(err, customui.ErrInvalidSchema):
		c.String(http.StatusBadRequest, err.Error())
	case errors.Is(err, scheduledtask.ErrInvalid):
		c.String(http.StatusBadRequest, err.Error())
	case errors.Is(err, scheduledtask.ErrNotFound):
		c.String(http.StatusNotFound, err.Error())
	case errors.Is(err, customui.ErrConflict):
		c.String(http.StatusConflict, err.Error())
	default:
		c.String(http.StatusInternalServerError, err.Error())
	}
}

// getInterfaceSettings returns the deployment-level interface settings
// (embed allow-list) that the management page edits.
func getInterfaceSettings(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.Interfaces == nil {
			c.String(http.StatusNotImplemented, "interface settings are unavailable")
			return
		}
		settings, err := a.Interfaces.GetInterfaceSettings(c.Request.Context())
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		c.JSON(http.StatusOK, gin.H{"embed_allow_hosts": settings.EmbedAllowHosts, "updated_at": settings.UpdatedAt})
	}
}

type updateInterfaceSettingsRequest struct {
	EmbedAllowHosts []string `json:"embed_allow_hosts"`
}

// updateInterfaceSettings replaces the embed allow-list.
func updateInterfaceSettings(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.Interfaces == nil {
			c.String(http.StatusNotImplemented, "interface settings are unavailable")
			return
		}
		var body updateInterfaceSettingsRequest
		if !decodeJSON(c, &body) {
			return
		}
		settings, err := a.Interfaces.UpdateEmbedAllowHosts(c.Request.Context(), body.EmbedAllowHosts)
		if err != nil {
			writeInterfaceError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"embed_allow_hosts": settings.EmbedAllowHosts, "updated_at": settings.UpdatedAt})
	}
}
