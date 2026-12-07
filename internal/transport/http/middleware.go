package httptransport

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"voice-agent-system/internal/app"
)

func corsMiddleware(corsOrigins []string) gin.HandlerFunc {
	allowedOrigins := make(map[string]struct{}, len(corsOrigins))
	allowAllOrigins := false
	for _, origin := range corsOrigins {
		if strings.TrimSpace(origin) == "*" {
			allowAllOrigins = true
			continue
		}
		if origin != "" {
			allowedOrigins[origin] = struct{}{}
		}
	}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		_, originAllowed := allowedOrigins[origin]
		if allowAllOrigins {
			originAllowed = origin != ""
		}
		if originAllowed {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Vary", "Origin")
			c.Header("Access-Control-Allow-Methods", "GET,POST,PUT,PATCH,DELETE,OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Authorization,Content-Type,Acp-Connection-Id,Acp-Session-Id")
			c.Header("Access-Control-Expose-Headers", "Acp-Connection-Id,Acp-Session-Id")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func authMiddleware(application *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := ""
		header := c.GetHeader("Authorization")
		if strings.HasPrefix(header, "Bearer ") {
			token = strings.TrimPrefix(header, "Bearer ")
		}
		ctx, err := application.ResolveAuthContext(c.Request.Context(), token)
		if err != nil {
			status := http.StatusUnauthorized
			message := "invalid bearer token\n"
			if application != nil && !application.AuthEnabled {
				status = http.StatusInternalServerError
				message = "default user is not configured\n"
			} else if token == "" {
				message = "missing bearer token\n"
			}
			c.AbortWithStatus(status)
			_, _ = c.Writer.Write([]byte(message))
			return
		}
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}
