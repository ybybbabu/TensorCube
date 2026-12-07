package httptransport

import (
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/speech"
	"voice-agent-system/internal/usage"
)

func startTurnStream(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body startTurnStreamRequest
		if !decodeJSON(c, &body) {
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		conv, err := a.ConversationHost.ResolveConversation(c.Request.Context(), authCtx.UserID, body.AgentID, body.ConversationID, "HTTP conversation")
		if err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		events, err := a.ConversationHost.RunTurn(c.Request.Context(), contracts.AuthContext{UserID: authCtx.UserID, SessionID: authCtx.SessionID}, speech.RunTurnInput{
			CommandID:      "http_cmd",
			ConversationID: conv.ID,
			AgentID:        body.AgentID,
			TextInput:      body.AudioText,
		})
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		if a.UsageStats != nil {
			a.UsageStats.Track(usage.Event{
				Name: "conversation.turn.completed",
				User: usage.HashUserID(authCtx.UserID),
				Properties: map[string]any{
					"conversation_id": conv.ID,
					"has_audio_text":  strings.TrimSpace(body.AudioText) != "",
					"event_count":     len(events),
				},
			})
		}
		if err := WriteSSE(c.Writer, events); err != nil {
			log.Printf("write SSE: %v", err)
		}
	}
}
