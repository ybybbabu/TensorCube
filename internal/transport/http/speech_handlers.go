package httptransport

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"voice-agent-system/internal/capabilities"
)

func getSpeechSettings(manager *capabilities.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		if manager == nil {
			c.String(http.StatusServiceUnavailable, "speech settings are unavailable")
			return
		}
		c.JSON(http.StatusOK, manager.Settings())
	}
}

func saveSpeechSettings(manager *capabilities.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		if manager == nil {
			c.String(http.StatusServiceUnavailable, "speech settings are unavailable")
			return
		}
		var body struct {
			Target capabilities.Type `json:"target"`
			capabilities.Config
		}
		if !decodeJSON(c, &body) {
			return
		}
		status, err := manager.Save(c.Request.Context(), body.Target, body.Config)
		if errors.Is(err, capabilities.ErrInvalidConfig) {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		if err != nil {
			c.String(http.StatusInternalServerError, "could not save speech settings")
			return
		}
		c.JSON(http.StatusOK, status)
	}
}

func probeSpeechService(manager *capabilities.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		if manager == nil {
			c.String(http.StatusServiceUnavailable, "speech settings are unavailable")
			return
		}
		var body struct {
			Target capabilities.Type `json:"target"`
		}
		if !decodeJSON(c, &body) {
			return
		}
		status, err := manager.Probe(c.Request.Context(), body.Target)
		if err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		c.JSON(http.StatusOK, status)
	}
}
