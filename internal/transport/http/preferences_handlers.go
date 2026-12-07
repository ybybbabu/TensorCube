package httptransport

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
)

type preferencesResponse struct {
	Theme    string `json:"theme"`
	Language string `json:"language"`
}

type updatePreferencesRequest struct {
	Theme    *string `json:"theme"`
	Language *string `json:"language"`
}

func getPreferences(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.UserPreferences == nil {
			c.JSON(http.StatusOK, preferencesResponse{Theme: "blue-purple", Language: "zh-CN"})
			return
		}
		ctx := auth.FromContext(c.Request.Context())
		prefs, err := a.UserPreferences.GetUserPreferences(c.Request.Context(), ctx.UserID)
		if err != nil {
			c.String(http.StatusInternalServerError, "load preferences: %v", err)
			return
		}
		if prefs.Theme == "" {
			prefs.Theme = "blue-purple"
		}
		if prefs.Language == "" {
			prefs.Language = "zh-CN"
		}
		c.JSON(http.StatusOK, preferencesResponse{Theme: prefs.Theme, Language: prefs.Language})
	}
}

func updatePreferences(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body updatePreferencesRequest
		if !decodeJSON(c, &body) {
			return
		}
		if body.Theme == nil && body.Language == nil {
			c.String(http.StatusBadRequest, "theme or language is required")
			return
		}
		ctx := auth.FromContext(c.Request.Context())
		prefs := auth.UserPreferences{Theme: "blue-purple", Language: "zh-CN"}
		if a.UserPreferences != nil {
			loaded, err := a.UserPreferences.GetUserPreferences(c.Request.Context(), ctx.UserID)
			if err != nil {
				c.String(http.StatusInternalServerError, "load preferences: %v", err)
				return
			}
			if loaded.Theme != "" {
				prefs.Theme = loaded.Theme
			}
			if loaded.Language != "" {
				prefs.Language = loaded.Language
			}
		}
		if body.Theme != nil {
			prefs.Theme = strings.TrimSpace(*body.Theme)
			switch prefs.Theme {
			case "blue-purple", "blue-purple-dark", "blue-yellow", "light-blue":
			default:
				c.String(http.StatusBadRequest, "unsupported theme")
				return
			}
		}
		if body.Language != nil {
			prefs.Language = strings.TrimSpace(*body.Language)
			switch prefs.Language {
			case "zh-CN", "en":
			default:
				c.String(http.StatusBadRequest, "unsupported language")
				return
			}
		}
		if a.UserPreferences != nil {
			if err := a.UserPreferences.SaveUserPreferences(c.Request.Context(), ctx.UserID, prefs); err != nil {
				c.String(http.StatusInternalServerError, "save preferences: %v", err)
				return
			}
		}
		c.JSON(http.StatusOK, preferencesResponse{Theme: prefs.Theme, Language: prefs.Language})
	}
}
