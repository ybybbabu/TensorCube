package bot

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"voice-agent-system/internal/agent"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
)

// Service runs configured external messaging channels in this local process.
type Service struct {
	repo          Repository
	conversations *conversation.Service
	persistent    *agent.PersistentService
	weChat        *weChatClient

	ctx          context.Context
	cancel       context.CancelFunc
	wake         chan struct{}
	mu           sync.Mutex
	running      map[string]struct{}
	weChatStatus map[string]WeChatRuntimeStatus
	seen         map[string]time.Time
	qrcodes      map[string]weChatQRCodeSession
	messageLocks map[string]*sync.Mutex
}

type weChatQRCodeSession struct {
	OwnerID   string
	Code      string
	Content   string
	ExpiresAt time.Time
}

func NewService(repo Repository, conversations *conversation.Service, persistent *agent.PersistentService) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		repo: repo, conversations: conversations, persistent: persistent, weChat: newWeChatClient(),
		ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1), running: make(map[string]struct{}), weChatStatus: make(map[string]WeChatRuntimeStatus), seen: make(map[string]time.Time), qrcodes: make(map[string]weChatQRCodeSession), messageLocks: make(map[string]*sync.Mutex),
	}
}

func (s *Service) StartWeChatQRCode(ctx context.Context, ownerID string) (WeChatQRCode, error) {
	config, err := s.GetWeChatConfig(ctx, ownerID)
	if err != nil {
		return WeChatQRCode{}, err
	}
	qrcode, err := s.weChat.GetQRCode(ctx, config.BaseURL)
	if err != nil {
		return WeChatQRCode{}, err
	}
	s.mu.Lock()
	s.qrcodes[qrcode.Code] = weChatQRCodeSession{OwnerID: ownerID, Code: qrcode.Code, Content: qrcode.Content, ExpiresAt: time.Now().Add(5 * time.Minute)}
	s.mu.Unlock()
	return WeChatQRCode{Code: qrcode.Code, Content: qrcode.Content}, nil
}

func (s *Service) GetWeChatQRCodeStatus(ctx context.Context, ownerID, code string) (WeChatQRCodeStatus, error) {
	s.mu.Lock()
	session, ok := s.qrcodes[code]
	s.mu.Unlock()
	if !ok || session.OwnerID != ownerID || time.Now().After(session.ExpiresAt) {
		return WeChatQRCodeStatus{Status: "expired"}, nil
	}
	config, err := s.GetWeChatConfig(ctx, ownerID)
	if err != nil {
		return WeChatQRCodeStatus{}, err
	}
	status, err := s.weChat.GetQRCodeStatus(ctx, config.BaseURL, code)
	if err != nil {
		return WeChatQRCodeStatus{}, err
	}
	if status.Status == "confirmed" && status.Token != "" && status.AccountID != "" {
		if status.BaseURL == "" {
			status.BaseURL = config.BaseURL
		}
		if _, err := s.SaveWeChatConfig(ctx, WeChatConfig{
			OwnerID: ownerID, Enabled: config.Enabled, AccountID: status.AccountID, Token: status.Token,
			BaseURL: status.BaseURL, DefaultAgentID: config.DefaultAgentID, WorkingDir: config.WorkingDir,
		}); err != nil {
			return WeChatQRCodeStatus{}, err
		}
	}
	return status, nil
}

func (s *Service) Start() {
	if s == nil || s.repo == nil || s.conversations == nil || s.persistent == nil {
		return
	}
	go s.run()
}

func (s *Service) Close() {
	if s != nil && s.cancel != nil {
		s.cancel()
	}
}

func (s *Service) GetWeChatConfig(ctx context.Context, ownerID string) (WeChatConfig, error) {
	if s == nil || s.repo == nil {
		return WeChatConfig{}, errors.New("微信 Bot 服务未配置")
	}
	config, err := s.repo.GetWeChatConfig(ctx, ownerID)
	if err != nil {
		return WeChatConfig{}, err
	}
	if config.BaseURL == "" {
		config.BaseURL = DefaultWeChatBaseURL
	}
	return config, nil
}

// GetWeChatRuntimeStatus reports configuration readiness and the local worker
// state without exposing the channel credential.
func (s *Service) GetWeChatRuntimeStatus(ctx context.Context, ownerID string) (WeChatRuntimeStatus, error) {
	config, err := s.GetWeChatConfig(ctx, ownerID)
	if err != nil {
		return WeChatRuntimeStatus{}, err
	}
	configured := config.Enabled && config.AccountID != "" && config.Token != "" && config.DefaultAgentID != ""
	s.mu.Lock()
	status := s.weChatStatus[ownerID]
	_, status.WorkerRunning = s.running[ownerID]
	s.mu.Unlock()
	status.Enabled = config.Enabled
	status.Configured = configured
	if !config.Enabled {
		status.State = "disabled"
		status.Polling = false
		return status, nil
	}
	if !configured {
		status.State = "configuration_required"
		status.Polling = false
		return status, nil
	}
	if status.WorkerRunning {
		if status.Polling || status.LastSuccessAt.IsZero() {
			status.State = "connecting"
		} else if status.LastError != "" {
			status.State = "error"
		} else {
			status.State = "connected"
		}
		return status, nil
	}
	status.State = "starting"
	return status, nil
}

// SaveWeChatConfig keeps an existing token when the settings form submits an empty token.
func (s *Service) SaveWeChatConfig(ctx context.Context, config WeChatConfig) (WeChatConfig, error) {
	if s == nil || s.repo == nil {
		return WeChatConfig{}, errors.New("微信 Bot 服务未配置")
	}
	config.OwnerID = strings.TrimSpace(config.OwnerID)
	config.AccountID = strings.TrimSpace(config.AccountID)
	config.DefaultAgentID = strings.TrimSpace(config.DefaultAgentID)
	config.WorkingDir = strings.TrimSpace(config.WorkingDir)
	config.BaseURL = strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	if config.BaseURL == "" {
		config.BaseURL = DefaultWeChatBaseURL
	}
	if previous, err := s.repo.GetWeChatConfig(ctx, config.OwnerID); err == nil {
		// The settings API intentionally does not expose credentials. Preserve
		// both values when a form submits empty fields, including the race where
		// QR confirmation writes them just before a save.
		if strings.TrimSpace(config.AccountID) == "" {
			config.AccountID = previous.AccountID
		}
		if strings.TrimSpace(config.Token) == "" {
			config.Token = previous.Token
		}
		if strings.TrimSpace(config.SyncBuffer) == "" {
			config.SyncBuffer = previous.SyncBuffer
		}
	}
	saved, err := s.repo.SaveWeChatConfig(ctx, config)
	if err != nil {
		return WeChatConfig{}, err
	}
	s.signal()
	return saved, nil
}

func (s *Service) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) run() {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		s.startConfiguredWorkers()
		select {
		case <-s.ctx.Done():
			return
		case <-s.wake:
		case <-ticker.C:
		}
	}
}

func (s *Service) startConfiguredWorkers() {
	configs, err := s.repo.ListEnabledWeChatConfigs(s.ctx)
	if err != nil {
		log.Printf("微信 Bot 配置读取失败: %v", err)
		return
	}
	for _, config := range configs {
		if config.OwnerID == "" || config.AccountID == "" || config.Token == "" || config.DefaultAgentID == "" {
			continue
		}
		s.mu.Lock()
		if _, exists := s.running[config.OwnerID]; exists {
			s.mu.Unlock()
			continue
		}
		s.running[config.OwnerID] = struct{}{}
		status := s.weChatStatus[config.OwnerID]
		status.Enabled = true
		status.Configured = true
		status.WorkerRunning = true
		status.State = "connecting"
		status.LastError = ""
		s.weChatStatus[config.OwnerID] = status
		s.mu.Unlock()
		log.Printf("微信 Bot 启动轮询（%s，账号=%s）", config.OwnerID, config.AccountID)
		go func(ownerID string) {
			defer func() {
				s.mu.Lock()
				delete(s.running, ownerID)
				status := s.weChatStatus[ownerID]
				status.WorkerRunning = false
				status.Polling = false
				if status.LastError == "" {
					status.State = "stopped"
				}
				s.weChatStatus[ownerID] = status
				s.mu.Unlock()
				log.Printf("微信 Bot 轮询退出（%s）", ownerID)
			}()
			s.runWeChatWorker(ownerID)
		}(config.OwnerID)
	}
}

func (s *Service) runWeChatWorker(ownerID string) {
	for {
		if s.ctx.Err() != nil {
			return
		}
		config, err := s.repo.GetWeChatConfig(s.ctx, ownerID)
		if err != nil {
			log.Printf("微信 Bot 读取配置失败（%s）: %v", ownerID, err)
			return
		}
		if !config.Enabled || config.AccountID == "" || config.Token == "" || config.DefaultAgentID == "" {
			s.setWeChatPollingStatus(ownerID, false, "configuration_required", "", false)
			log.Printf("微信 Bot 配置不完整，停止轮询（%s，enabled=%t，account=%t，token=%t，agent=%t）",
				ownerID, config.Enabled, config.AccountID != "", config.Token != "", config.DefaultAgentID != "")
			return
		}
		s.setWeChatPollingStatus(ownerID, true, "connecting", "", false)
		pollCtx, cancel := context.WithTimeout(s.ctx, 40*time.Second)
		updates, err := s.weChat.GetUpdates(pollCtx, config)
		cancel()
		if err != nil {
			s.setWeChatPollingStatus(ownerID, false, "error", err.Error(), false)
			log.Printf("微信 Bot 轮询失败（%s）: %v", ownerID, err)
			if !waitContext(s.ctx, 2*time.Second) {
				return
			}
			continue
		}
		s.setWeChatPollingStatus(ownerID, false, "connected", "", true)
		log.Printf("微信 Bot 收到轮询结果（%s，消息数=%d，游标更新=%t）", ownerID, len(updates.Messages), updates.SyncBuffer != "" && updates.SyncBuffer != config.SyncBuffer)
		if updates.SyncBuffer != "" && updates.SyncBuffer != config.SyncBuffer {
			if err := s.repo.UpdateWeChatSyncBuffer(s.ctx, ownerID, updates.SyncBuffer); err != nil {
				log.Printf("微信 Bot 保存游标失败（%s）: %v", ownerID, err)
			}
			config.SyncBuffer = updates.SyncBuffer
		}
		for _, message := range updates.Messages {
			go s.processWeChatMessage(config, message)
		}
	}
}

func (s *Service) setWeChatPollingStatus(ownerID string, polling bool, state, lastError string, success bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := s.weChatStatus[ownerID]
	status.Polling = polling
	status.State = state
	status.LastError = lastError
	if success {
		status.LastSuccessAt = time.Now().UTC()
	}
	s.weChatStatus[ownerID] = status
}

func (s *Service) processWeChatMessage(config WeChatConfig, message weChatInboundMessage) {
	if message.FromUserID == "" || message.FromUserID == config.AccountID || message.Text == "" {
		log.Printf("微信 Bot 忽略消息（%s，消息ID=%s，发送方=%s，文本为空或来自 Bot）", config.OwnerID, message.ID, message.FromUserID)
		return
	}
	if message.ID != "" {
		s.mu.Lock()
		now := time.Now()
		for key, seenAt := range s.seen {
			if now.Sub(seenAt) > 5*time.Minute {
				delete(s.seen, key)
			}
		}
		_, duplicate := s.seen[config.OwnerID+":"+message.ID]
		if !duplicate {
			s.seen[config.OwnerID+":"+message.ID] = now
		}
		s.mu.Unlock()
		if duplicate {
			log.Printf("微信 Bot 忽略重复消息（%s，消息ID=%s）", config.OwnerID, message.ID)
			return
		}
	}
	lock := s.messageLock(config.OwnerID + ":" + message.FromUserID)
	lock.Lock()
	defer lock.Unlock()

	log.Printf("微信 Bot 开始处理消息（%s，消息ID=%s，发送方=%s，文本长度=%d）", config.OwnerID, message.ID, message.FromUserID, len([]rune(message.Text)))
	ctx := weChatAgentContext(s.ctx, config.OwnerID)
	binding, err := s.repo.GetConversationBinding(ctx, config.OwnerID, ProviderWeChat, message.FromUserID)
	if err != nil && !errors.Is(err, conversation.ErrNotFound) {
		log.Printf("微信 Bot 读取会话关联失败（%s）: %v", config.OwnerID, err)
		return
	}
	if errors.Is(err, conversation.ErrNotFound) {
		conv, createErr := s.conversations.StartConversation(ctx, config.OwnerID, config.DefaultAgentID, weChatConversationTitle(message.FromUserID), conversation.Workspace{
			PrimaryWorkingDir: config.WorkingDir,
			PrimaryMode:       "direct",
		})
		if createErr != nil {
			log.Printf("微信 Bot 创建会话失败（%s）: %v", config.OwnerID, createErr)
			s.sendWeChatText(ctx, config, message.FromUserID, message.ContextToken, "当前无法创建会话，请稍后再试。")
			return
		}
		binding, err = s.repo.SaveConversationBinding(ctx, ConversationBinding{
			OwnerID: config.OwnerID, Provider: ProviderWeChat, ExternalChatID: message.FromUserID,
			ConversationID: conv.ID, ContextToken: message.ContextToken,
		})
		if err != nil {
			log.Printf("微信 Bot 保存会话关联失败（%s）: %v", config.OwnerID, err)
			return
		}
	} else if message.ContextToken != "" && message.ContextToken != binding.ContextToken {
		binding.ContextToken = message.ContextToken
		if binding, err = s.repo.SaveConversationBinding(ctx, binding); err != nil {
			log.Printf("微信 Bot 更新上下文令牌失败（%s）: %v", config.OwnerID, err)
			return
		}
	}
	if err := s.persistent.LoadSession(ctx, binding.ConversationID); err != nil {
		log.Printf("微信 Bot 加载会话失败（%s）: %v", config.OwnerID, err)
		s.sendWeChatText(ctx, config, message.FromUserID, binding.ContextToken, "当前无法加载会话，请稍后再试。")
		return
	}
	log.Printf("微信 Bot 开始调用 Agent（%s，会话=%s）", config.OwnerID, binding.ConversationID)
	var reply strings.Builder
	err = s.persistent.Prompt(ctx, binding.ConversationID, message.Text, func(event agent.Event) error {
		reply.WriteString(event.Delta)
		return nil
	})
	if err != nil {
		log.Printf("微信 Bot 处理消息失败（%s）: %v", config.OwnerID, err)
		s.sendWeChatText(ctx, config, message.FromUserID, binding.ContextToken, "处理消息时出现错误，请稍后再试。")
		return
	}
	replyText := strings.TrimSpace(reply.String())
	if replyText == "" {
		replyText = "Agent 没有生成文本回复，请稍后重试。"
	}
	log.Printf("微信 Bot Agent 处理完成（%s，会话=%s，回复长度=%d）", config.OwnerID, binding.ConversationID, len([]rune(replyText)))
	if err := s.weChat.SendText(ctx, config, message.FromUserID, binding.ContextToken, replyText); err != nil {
		log.Printf("微信 Bot 发送回复失败（%s）: %v", config.OwnerID, err)
		return
	}
	log.Printf("微信 Bot 回复发送成功（%s，消息ID=%s）", config.OwnerID, message.ID)
}

func weChatAgentContext(parent context.Context, ownerID string) context.Context {
	ctx := auth.WithContext(parent, auth.Context{UserID: ownerID})
	return provider.WithApprovalHandler(ctx, func(context.Context, provider.ApprovalRequest) (provider.PermissionDecision, error) {
		return provider.PermissionAllowAlways, nil
	})
}

func (s *Service) messageLock(key string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if lock, ok := s.messageLocks[key]; ok {
		return lock
	}
	lock := &sync.Mutex{}
	s.messageLocks[key] = lock
	return lock
}

func (s *Service) sendWeChatText(ctx context.Context, config WeChatConfig, toUserID, contextToken, text string) {
	if err := s.weChat.SendText(ctx, config, toUserID, contextToken, text); err != nil {
		log.Printf("微信 Bot 发送错误提示失败（%s）: %v", config.OwnerID, err)
	}
}

func waitContext(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func weChatConversationTitle(senderID string) string {
	if len(senderID) > 18 {
		senderID = senderID[:18]
	}
	return "微信：" + senderID
}
