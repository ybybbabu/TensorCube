package httptransport

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"voice-agent-system/internal/app"
	"voice-agent-system/internal/usage"
)

func authConfig(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"enabled": a == nil || a.AuthEnabled, "debug_tools": a != nil && a.DebugToolsEnabled})
	}
}

func login(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body authRequest
		if !decodeJSON(c, &body) {
			return
		}
		account := body.Account
		if account == "" {
			account = body.Email
		}
		tokens, err := a.Auth.Login(c.Request.Context(), account, body.Password)
		if err != nil {
			c.String(http.StatusUnauthorized, err.Error())
			return
		}
		if a.UsageStats != nil {
			a.UsageStats.Track(usage.Event{
				Name: "auth.login",
				IP:   requestIP(c.Request, a.UsageStats.TrustProxyHeaders()),
				User: usage.HashUserID(account),
			})
		}
		c.JSON(http.StatusOK, tokens)
	}
}
