package httptransport

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
)

// getUsageConsent reports the persisted prompt/choice state: prompted says
// whether the dialog should be shown again; consent is granted/declined
// with declined as the default. Reading errors answer 500 with prompted
// true so clients treat the failure as "do not disturb the user".
func getUsageConsent(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		authCtx := auth.FromContext(c.Request.Context())
		settings, err := a.Conversations.GetUserRuntimeSettings(c.Request.Context(), authCtx.UserID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"usage_prompted": true, "usage_consent": "declined", "error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"usage_prompted": settings.UsagePrompted, "usage_consent": settings.UsageConsent})
	}
}

// updateUsageConsent persists the user's choice and marks the prompt as
// shown. It patches only the usage fields: the runtime settings row is
// otherwise owned by the settings editor, and partial updates must never
// clear what they did not send.
func updateUsageConsent(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body struct {
			UsageConsent string `json:"usage_consent"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		if body.UsageConsent != "granted" && body.UsageConsent != "declined" {
			c.String(http.StatusBadRequest, "usage_consent must be granted or declined")
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		if err := a.Conversations.PatchUsageConsent(c.Request.Context(), authCtx.UserID, body.UsageConsent); err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		c.JSON(http.StatusOK, gin.H{"usage_prompted": true, "usage_consent": body.UsageConsent})
	}
}
