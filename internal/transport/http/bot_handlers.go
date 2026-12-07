package httptransport

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/bot"
)

type weChatConfigRequest struct {
	Enabled         bool   `json:"enabled"`
	AccountID       string `json:"account_id"`
	Token           string `json:"token"`
	BaseURL         string `json:"base_url"`
	DefaultAgentID  string `json:"default_agent_id"`
	WorkingDir      string `json:"working_dir"`
	TokenConfigured bool   `json:"token_configured"`
}

type weChatConfigResponse struct {
	Enabled         bool   `json:"enabled"`
	AccountID       string `json:"account_id"`
	TokenConfigured bool   `json:"token_configured"`
	BaseURL         string `json:"base_url"`
	DefaultAgentID  string `json:"default_agent_id"`
	WorkingDir      string `json:"working_dir"`
}

type weChatRuntimeStatusResponse struct {
	Enabled       bool      `json:"enabled"`
	Configured    bool      `json:"configured"`
	WorkerRunning bool      `json:"worker_running"`
	Polling       bool      `json:"polling"`
	State         string    `json:"state"`
	Connection    string    `json:"connection"`
	LastSuccessAt time.Time `json:"last_success_at,omitempty"`
	LastError     string    `json:"last_error,omitempty"`
}

type weChatQRCodeResponse struct {
	Code    string `json:"code"`
	Content string `json:"content"`
}

type weChatQRCodeStatusResponse struct {
	Status    string `json:"status"`
	AccountID string `json:"account_id,omitempty"`
}

func startWeChatQRCode(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.BotService == nil {
			c.String(http.StatusServiceUnavailable, "微信 Bot 服务未配置")
			return
		}
		ownerID := auth.FromContext(c.Request.Context()).UserID
		qrcode, err := a.BotService.StartWeChatQRCode(c.Request.Context(), ownerID)
		if err != nil {
			c.String(http.StatusBadGateway, err.Error())
			return
		}
		c.JSON(http.StatusOK, weChatQRCodeResponse{Code: qrcode.Code, Content: qrcode.Content})
	}
}

func getWeChatQRCodeStatus(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.BotService == nil {
			c.String(http.StatusServiceUnavailable, "微信 Bot 服务未配置")
			return
		}
		code := strings.TrimSpace(c.Query("code"))
		if code == "" {
			c.String(http.StatusBadRequest, "二维码 code 不能为空")
			return
		}
		ownerID := auth.FromContext(c.Request.Context()).UserID
		status, err := a.BotService.GetWeChatQRCodeStatus(c.Request.Context(), ownerID, code)
		if err != nil {
			c.String(http.StatusBadGateway, err.Error())
			return
		}
		c.JSON(http.StatusOK, weChatQRCodeStatusResponse{Status: status.Status, AccountID: status.AccountID})
	}
}

func getWeChatConfig(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.BotService == nil {
			c.String(http.StatusServiceUnavailable, "微信 Bot 服务未配置")
			return
		}
		ownerID := auth.FromContext(c.Request.Context()).UserID
		config, err := a.BotService.GetWeChatConfig(c.Request.Context(), ownerID)
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		c.JSON(http.StatusOK, toWeChatConfigResponse(config))
	}
}

func getWeChatRuntimeStatus(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.BotService == nil {
			c.String(http.StatusServiceUnavailable, "微信 Bot 服务未配置")
			return
		}
		status, err := a.BotService.GetWeChatRuntimeStatus(c.Request.Context(), auth.FromContext(c.Request.Context()).UserID)
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		c.JSON(http.StatusOK, weChatRuntimeStatusResponse{
			Enabled: status.Enabled, Configured: status.Configured, WorkerRunning: status.WorkerRunning,
			Polling: status.Polling, State: status.State, Connection: "long_polling",
			LastSuccessAt: status.LastSuccessAt, LastError: status.LastError,
		})
	}
}

func saveWeChatConfig(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.BotService == nil {
			c.String(http.StatusServiceUnavailable, "微信 Bot 服务未配置")
			return
		}
		var body weChatConfigRequest
		if !decodeJSON(c, &body) {
			return
		}
		ownerID := auth.FromContext(c.Request.Context()).UserID
		config, err := a.BotService.SaveWeChatConfig(c.Request.Context(), bot.WeChatConfig{
			OwnerID: ownerID, Enabled: body.Enabled, AccountID: strings.TrimSpace(body.AccountID),
			Token: strings.TrimSpace(body.Token), BaseURL: strings.TrimSpace(body.BaseURL),
			DefaultAgentID: strings.TrimSpace(body.DefaultAgentID), WorkingDir: strings.TrimSpace(body.WorkingDir),
		})
		if err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		c.JSON(http.StatusOK, toWeChatConfigResponse(config))
	}
}

func toWeChatConfigResponse(config bot.WeChatConfig) weChatConfigResponse {
	return weChatConfigResponse{
		Enabled: config.Enabled, AccountID: config.AccountID, TokenConfigured: strings.TrimSpace(config.Token) != "",
		BaseURL: config.BaseURL, DefaultAgentID: config.DefaultAgentID, WorkingDir: config.WorkingDir,
	}
}
