package httptransport

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/conversation"
)

func listModelProviders(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		authCtx := auth.FromContext(c.Request.Context())
		items, err := a.Conversations.ListModelProviders(c.Request.Context(), authCtx.UserID)
		if err != nil {
			writeConversationError(c, err)
			return
		}
		result := make([]modelProviderResponse, 0, len(items))
		for _, item := range items {
			result = append(result, toModelProviderResponse(item))
		}
		c.JSON(http.StatusOK, gin.H{"items": result})
	}
}

func createModelProvider(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body modelProviderRequest
		if !decodeJSON(c, &body) {
			return
		}
		if !validModelProviderRequest(c, body) {
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		item, err := a.Conversations.CreateModelProvider(c.Request.Context(), authCtx.UserID, conversation.ModelProvider{Name: strings.TrimSpace(body.Name), Protocol: strings.TrimSpace(body.Protocol), BaseURL: strings.TrimRight(strings.TrimSpace(body.BaseURL), "/"), APIKey: strings.TrimSpace(body.APIKey), Models: body.Models})
		if err != nil {
			writeConversationError(c, err)
			return
		}
		c.JSON(http.StatusCreated, toModelProviderResponse(item))
	}
}

func updateModelProvider(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body modelProviderRequest
		if !decodeJSON(c, &body) {
			return
		}
		if !validModelProviderRequest(c, body) {
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		item, err := a.Conversations.UpdateModelProvider(c.Request.Context(), authCtx.UserID, conversation.ModelProvider{ID: c.Param("id"), Name: strings.TrimSpace(body.Name), Protocol: strings.TrimSpace(body.Protocol), BaseURL: strings.TrimRight(strings.TrimSpace(body.BaseURL), "/"), APIKey: strings.TrimSpace(body.APIKey), Models: body.Models})
		if err != nil {
			writeConversationError(c, err)
			return
		}
		c.JSON(http.StatusOK, toModelProviderResponse(item))
	}
}

func deleteModelProvider(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		authCtx := auth.FromContext(c.Request.Context())
		if err := a.Conversations.DeleteModelProvider(c.Request.Context(), authCtx.UserID, c.Param("id")); err != nil {
			writeConversationError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

// discoverModelProvider proxies the provider's catalog endpoint so browser
// clients do not need direct cross-origin access to provider credentials.
func discoverModelProvider(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body modelProviderRequest
		if !decodeJSON(c, &body) {
			return
		}
		if !validModelProviderRequest(c, body) {
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		if _, err := a.Conversations.GetModelProvider(c.Request.Context(), authCtx.UserID, c.Param("id")); err != nil {
			writeConversationError(c, err)
			return
		}
		models, err := discoverModels(c.Request.Context(), conversation.ModelProvider{
			Protocol: strings.TrimSpace(body.Protocol),
			BaseURL:  strings.TrimRight(strings.TrimSpace(body.BaseURL), "/"),
			APIKey:   strings.TrimSpace(body.APIKey),
		})
		if err != nil {
			c.String(http.StatusBadGateway, "model discovery failed: %s", err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"models": models})
	}
}

func discoverModels(ctx context.Context, provider conversation.ModelProvider) ([]conversation.ModelDefinition, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, strings.TrimRight(provider.BaseURL, "/")+"/models", nil)
	if err != nil {
		return nil, fmt.Errorf("create provider request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if provider.Protocol == "anthropic" {
		req.Header.Set("x-api-key", provider.APIKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	} else if provider.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+provider.APIKey)
	}

	response, err := (&http.Client{}).Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 16*1024))
		return nil, fmt.Errorf("provider returned %s: %s", response.Status, strings.TrimSpace(string(body)))
	}
	var payload struct {
		Data []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
			Name        string `json:"name"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode provider models: %w", err)
	}
	models := make([]conversation.ModelDefinition, 0, len(payload.Data))
	for _, item := range payload.Data {
		if id := strings.TrimSpace(item.ID); id != "" {
			name := strings.TrimSpace(item.DisplayName)
			if name == "" {
				name = strings.TrimSpace(item.Name)
			}
			models = append(models, conversation.ModelDefinition{ID: id, Name: name})
		}
	}
	return models, nil
}

func validModelProviderRequest(c *gin.Context, body modelProviderRequest) bool {
	if strings.TrimSpace(body.Name) == "" || strings.TrimSpace(body.BaseURL) == "" {
		c.String(http.StatusBadRequest, "provider name and base_url are required")
		return false
	}
	switch strings.TrimSpace(body.Protocol) {
	case "openai-chat", "openai-responses", "anthropic":
		return true
	default:
		c.String(http.StatusBadRequest, "unsupported provider protocol")
		return false
	}
}
