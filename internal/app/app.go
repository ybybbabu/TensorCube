package app

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"voice-agent-system/internal/agent"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/bot"
	"voice-agent-system/internal/capabilities"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/conversationevents"
	"voice-agent-system/internal/conversationhost"
	"voice-agent-system/internal/customui"
	"voice-agent-system/internal/knowledgebase"
	"voice-agent-system/internal/memberscheduler"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/scheduledtask"
	"voice-agent-system/internal/speech"
	"voice-agent-system/internal/usage"
)

// App 聚合认证、会话、语音流水线和持久化仓储。
type App struct {
	// Auth 负责用户认证和令牌签发。
	Auth *auth.Service
	// UserPreferences persists account-scoped UI preferences when supported by
	// the configured user store.
	UserPreferences auth.UserPreferencesStore
	// Conversations 负责 Agent、会话、轮次和消息管理。
	Conversations *conversation.Service
	// KnowledgeBases 管理当前用户注册的知识库及其文件。
	KnowledgeBases *knowledgebase.Service
	// Interfaces 管理用户持久化的可定制界面。
	Interfaces *customui.Service
	// InterfaceAutomations binds interface commands to the shared scheduler.
	InterfaceAutomations *customui.AutomationService
	// Speech 负责无持久化的批量 ASR、LLM、TTS 执行流程。
	Speech *speech.Service
	// TurnRuntime 负责 WebSocket 等实时通道的真流式语音交互流程。
	TurnRuntime *speech.TurnRuntime
	// ConversationHost 在可替换 Runtime 外围拥有产品层对话和持久化。
	ConversationHost *conversationhost.Host
	// AgentRuntime 负责 ACP 和 CLI 使用的文本 Agent 会话。
	AgentRuntime *agent.Service
	// AgentExecutor 是无持久化的核心执行器，由 Agent Service 持有产品级历史。
	AgentExecutor provider.AgentRuntime
	// Repo 是会话领域的持久化接口。
	Repo conversation.Repository
	// MCPManager owns configured MCP connections for the application lifetime.
	MCPManager *agent.MCPManager
	// BotService manages locally configured external chat channels.
	BotService *bot.Service
	// MemberScheduler drives periodic leader/member dispatch cycles.
	MemberScheduler *memberscheduler.Scheduler
	// ScheduledTasks manages user-defined once, interval, and cron jobs.
	ScheduledTasks *scheduledtask.Service
	SpeechSettings *capabilities.Manager
	capabilities   *capabilities.Registry
	// ScheduledTaskScheduler executes due scheduled tasks in the background.
	ScheduledTaskScheduler *scheduledtask.Scheduler
	// ConversationEvents distributes transient activity such as scheduled task
	// output. Persistent history remains in Conversations.
	ConversationEvents *conversationevents.Hub
	// DefaultSystemPrompt is server-owned and cannot be replaced by a UI draft.
	DefaultSystemPrompt string
	// UsageStats asynchronously reports privacy-preserving product events.
	UsageStats *usage.Service
	// AuthEnabled controls whether request identities must come from JWT.
	AuthEnabled bool
	// DebugToolsEnabled controls whether the runtime debug workspace is exposed.
	DebugToolsEnabled bool
	// DefaultUserID is used as the user scope when authentication is disabled.
	DefaultUserID string
}

func (a *App) SetDebugToolsEnabled(enabled bool) {
	if a != nil {
		a.DebugToolsEnabled = enabled
	}
}

// CapabilityRegistry exposes the live speech registry to transport-owned
// temporary input sessions.
func (a *App) CapabilityRegistry() *capabilities.Registry {
	if a == nil {
		return nil
	}
	return a.capabilities
}

// SetAgentLoopBreakerLimit configures the identical-tool-call loop breaker
// on the product ReAct runtime. Zero keeps the runtime default; negative
// disables the breaker.
func (a *App) SetAgentLoopBreakerLimit(limit int) {
	if a == nil {
		return
	}
	if react, ok := a.AgentExecutor.(*agent.ReActRuntime); ok {
		react.SetMaxRepeatedToolCalls(limit)
	}
}

// SetAuthConfig applies the process-wide authentication mode while preserving
// the same user-scoped business services in either mode.
func (a *App) SetAuthConfig(enabled bool, defaultUserID string) {
	if a == nil {
		return
	}
	a.AuthEnabled = enabled
	a.DefaultUserID = defaultUserID
	if a.DefaultUserID == "" {
		a.DefaultUserID = "local"
	}
}

// ResolveAuthContext resolves a request identity for HTTP and socket entry
// points using the same policy.
func (a *App) ResolveAuthContext(ctx context.Context, token string) (context.Context, error) {
	if a == nil {
		return ctx, auth.ErrMissingIdentity
	}
	return auth.ResolveContext(ctx, a.Auth, a.AuthEnabled, a.DefaultUserID, token)
}

// SetModelResolver connects the UI-selected provider to the replaceable Agent
// runtime. Runtimes that do not support dynamic models keep their own default.
func (a *App) SetModelResolver(resolve func(provider.AgentRequest) (provider.LLM, error)) {
	if a == nil || a.AgentExecutor == nil {
		return
	}
	if runtime, ok := a.AgentExecutor.(interface {
		SetModelResolver(func(provider.AgentRequest) (provider.LLM, error))
	}); ok {
		runtime.SetModelResolver(resolve)
	}
}

func (a *App) SetSandboxPolicy(policy provider.SandboxPolicy) {
	if a == nil || a.AgentExecutor == nil {
		return
	}
	if runtime, ok := a.AgentExecutor.(interface {
		SetSandboxPolicy(provider.SandboxPolicy)
	}); ok {
		runtime.SetSandboxPolicy(policy)
	}
}

// NewWithDependencies 使用外部注入的依赖创建应用实例，主要用于测试或定制装配。
func NewWithDependencies(users auth.UserStore, repo conversation.Repository, jwtSecret []byte, asr provider.ASR, llm provider.LLM, tts provider.TTS) *App {
	return NewWithDependenciesAndLLMTimeout(users, repo, jwtSecret, asr, llm, tts, 2*time.Minute)
}

// NewWithDependenciesAndLLMTimeout is the configuration-aware application constructor.
// A zero timeout disables the ReAct model-step deadline for local debugging.
func NewWithDependenciesAndLLMTimeout(users auth.UserStore, repo conversation.Repository, jwtSecret []byte, asr provider.ASR, llm provider.LLM, tts provider.TTS, llmTimeout time.Duration) *App {
	return NewWithDependenciesAndRuntimeConfig(users, repo, jwtSecret, asr, llm, tts, llmTimeout, 0)
}

// NewWithDependenciesAndRuntimeConfig creates an application with the
// configured ReAct step limit and per-model request timeout.
func NewWithDependenciesAndRuntimeConfig(users auth.UserStore, repo conversation.Repository, jwtSecret []byte, asr provider.ASR, llm provider.LLM, tts provider.TTS, llmTimeout time.Duration, maxSteps int) *App {
	return NewWithDependenciesAndRuntimeConfigAndAuthTTL(users, repo, jwtSecret, asr, llm, tts, llmTimeout, maxSteps, 48*time.Hour)
}

// NewWithDependenciesAndRuntimeConfigAndAuthTTL creates an application with
// explicit runtime and access-token settings.
func NewWithDependenciesAndRuntimeConfigAndAuthTTL(users auth.UserStore, repo conversation.Repository, jwtSecret []byte, asr provider.ASR, llm provider.LLM, tts provider.TTS, llmTimeout time.Duration, maxSteps int, authTTL time.Duration) *App {
	return NewWithDependenciesAndRuntimeConfigAndAuthTTLAndTurnTimeout(users, repo, jwtSecret, asr, llm, tts, llmTimeout, maxSteps, authTTL, 10*time.Minute)
}

// NewWithDependenciesAndRuntimeConfigAndAuthTTLAndTurnTimeout creates an
// application with explicit model, turn, and access-token settings.
func NewWithDependenciesAndRuntimeConfigAndAuthTTLAndTurnTimeout(users auth.UserStore, repo conversation.Repository, jwtSecret []byte, asr provider.ASR, llm provider.LLM, tts provider.TTS, llmTimeout time.Duration, maxSteps int, authTTL time.Duration, turnTimeout time.Duration) *App {
	return newAppWithCapabilities(users, repo, jwtSecret, asr, llm, tts, capabilities.NewRegistry(), llmTimeout, maxSteps, authTTL, turnTimeout)
}

// NewWithDependenciesAndCapabilities shares the runtime registry with bootstrap.
func NewWithDependenciesAndCapabilities(users auth.UserStore, repo conversation.Repository, jwtSecret []byte, asr provider.ASR, llm provider.LLM, tts provider.TTS, registry *capabilities.Registry, llmTimeout time.Duration, maxSteps int, authTTL time.Duration, turnTimeout time.Duration) *App {
	return newAppWithCapabilities(users, repo, jwtSecret, asr, llm, tts, registry, llmTimeout, maxSteps, authTTL, turnTimeout)
}

func newAppWithCapabilities(users auth.UserStore, repo conversation.Repository, jwtSecret []byte, asr provider.ASR, llm provider.LLM, tts provider.TTS, registry *capabilities.Registry, llmTimeout time.Duration, maxSteps int, authTTL time.Duration, turnTimeout time.Duration) *App {
	if authTTL <= 0 {
		authTTL = 48 * time.Hour
	}
	convs := conversation.NewService(repo, llm)
	authSvc := auth.NewService(users, jwtSecret, authTTL)
	var userPreferences auth.UserPreferencesStore
	if store, ok := users.(auth.UserPreferencesStore); ok {
		userPreferences = store
	}
	var knowledgeBases *knowledgebase.Service
	if repository, ok := repo.(knowledgebase.Repository); ok {
		knowledgeBases = knowledgebase.NewService(repository)
	}
	var interfaces *customui.Service
	if repository, ok := repo.(customui.Repository); ok {
		interfaces = customui.NewService(repository)
	}
	// The scheduler that backs interface commands is built after the agent
	// runtime, so the tool provider reads it through this holder.
	var interfaceAutomations atomic.Pointer[customui.AutomationService]
	var agentRuntime provider.AgentRuntime
	var mcpManager *agent.MCPManager
	if runtime, ok := llm.(provider.AgentRuntime); ok {
		// Tests and custom integrations may provide a complete runtime. The
		// built-in HTTP LLM adapters intentionally expose only provider.LLM so
		// they cannot bypass the product orchestrator.
		agentRuntime = runtime
	} else if model, ok := llm.(provider.LLM); ok {
		// LLM always runs behind the product ReAct orchestrator so MCP tools
		// and approval policy are applied consistently. A custom runtime can
		// still be injected when it does not expose the LLM interface.
		react := agent.NewReActRuntimeWithTimeout(model, agent.DefaultToolRegistry(), maxSteps, llmTimeout)
		agentRuntime = react
		mcpManager = react.MCPManager()
	} else {
		react := agent.NewReActRuntimeWithTimeout(llm, agent.DefaultToolRegistry(), maxSteps, llmTimeout)
		agentRuntime = react
		mcpManager = react.MCPManager()
	}
	if react, ok := agentRuntime.(*agent.ReActRuntime); ok {
		if knowledgeBases != nil {
			react.SetKnowledgeBaseProvider(
				func(req provider.AgentRequest) []agent.KnowledgeBaseContext {
					items, err := knowledgeBases.Paths(context.Background(), req.OwnerID)
					if err != nil {
						return nil
					}
					result := make([]agent.KnowledgeBaseContext, 0, len(items))
					for _, item := range items {
						result = append(result, agent.KnowledgeBaseContext{ID: item.ID, Name: item.Name, RootPath: item.RootPath})
					}
					return result
				},
				func(req provider.AgentRequest) []agent.Tool {
					return agent.NewKnowledgeBaseFileTools(agent.KnowledgeBaseToolActions{
						CreateFile: func(ctx context.Context, ownerID, knowledgeBaseID, path, content string) error {
							return knowledgeBases.CreateFile(ctx, ownerID, knowledgeBaseID, path, content)
						},
						UpdateFile: func(ctx context.Context, ownerID, knowledgeBaseID, path, content string) error {
							return knowledgeBases.UpdateFile(ctx, ownerID, knowledgeBaseID, path, content)
						},
					}, req.OwnerID)
				},
			)
		}
		if interfaces != nil {
			react.SetInterfaceProvider(func(req provider.AgentRequest) []agent.Tool {
				return agent.NewInterfaceTools(agent.InterfaceToolActions{
					List: func(ctx context.Context, ownerID string) (string, error) {
						items, err := interfaces.List(ctx, ownerID)
						if err != nil {
							return "", err
						}
						return marshalInterfaces(items)
					},
					Get: func(ctx context.Context, ownerID, id string) (string, error) {
						item, err := interfaces.Get(ctx, ownerID, id)
						if err != nil {
							return "", err
						}
						if service := interfaceAutomations.Load(); service != nil {
							automation, err := service.Get(ctx, ownerID, id)
							if err != nil {
								return "", err
							}
							return marshalInterfaceWithAutomation(item, automation)
						}
						return marshalInterface(item)
					},
					Create: func(ctx context.Context, ownerID, name, description, schema string) (string, error) {
						item, err := interfaces.Create(ctx, ownerID, name, description, schema)
						if err != nil {
							return "", err
						}
						return marshalInterface(item)
					},
					Update: func(ctx context.Context, ownerID, id, name, description, schema string, version *int64) (string, error) {
						item, err := interfaces.Update(ctx, ownerID, id, name, description, schema, version)
						if err != nil {
							return "", err
						}
						return marshalInterface(item)
					},
					Patch: func(ctx context.Context, ownerID, id string, name, description, schema *string, version *int64) (string, error) {
						item, err := interfaces.Patch(ctx, ownerID, id, customui.PatchInput{Name: name, Description: description, SchemaJSON: schema, Version: version})
						if err != nil {
							return "", err
						}
						return marshalInterface(item)
					},
					SaveAutomation: func(ctx context.Context, ownerID, id string, input agent.InterfaceAutomationInput) (string, error) {
						service := interfaceAutomations.Load()
						if service == nil {
							return "", errors.New("interface automation is unavailable")
						}
						item, err := service.Save(ctx, ownerID, id, customui.AutomationInput{
							Prompt: input.Prompt, Recurrence: input.Recurrence, IntervalSeconds: input.IntervalSeconds,
							CronExpression: input.CronExpression, Enabled: input.Enabled,
						})
						if err != nil {
							return "", err
						}
						return marshalInterfaceAutomation(item)
					},
				}, req.OwnerID)
			})
		}
	}
	// Speech capabilities are registry-driven: batch adapters register when
	// the deployment configured speech, and the registry stays empty for a
	// text-only deployment.
	turnRegistry := registry
	if turnRegistry == nil {
		turnRegistry = capabilities.NewRegistry()
	}
	if asr != nil {
		turnRegistry.RegisterASR(&asrBatchCapability{asr: provider.StreamingASRFromBatch(asr)})
	}
	if tts != nil {
		turnRegistry.RegisterTTS(&ttsBatchCapability{tts: provider.StreamingTTSFromBatch(tts)})
	}
	turnRuntime := speech.NewTurnRuntimeWithCapabilitiesAndTimeout(turnRegistry, agentRuntime, turnTimeout)
	batchRuntime := speech.NewServiceWithCapabilities(asr, llm, tts, turnRegistry)
	conversationEvents := conversationevents.NewHub()
	conversationHost := conversationhost.New(convs, batchRuntime, turnRuntime)
	conversationHost.SetEventPublisher(conversationEvents.Publish)
	var scheduledTasks *scheduledtask.Service
	if taskRepo, ok := repo.(scheduledtask.Repository); ok {
		scheduledTasks = scheduledtask.NewService(taskRepo, convs, agentRuntime, conversationHost, conversationEvents)
	}
	if react, ok := agentRuntime.(*agent.ReActRuntime); ok && scheduledTasks != nil {
		react.SetScheduledTaskProvider(func(req provider.AgentRequest) []agent.Tool {
			return agent.NewScheduledTaskTools(agent.ScheduledTaskToolActions{
				Create: func(ctx context.Context, ownerID string, input agent.ScheduledTaskInput) (string, error) {
					created, err := scheduledTasks.Create(ctx, scheduledtask.Task{
						OwnerID:               ownerID,
						Name:                  input.Name,
						Description:           input.Description,
						Prompt:                input.Prompt,
						Recurrence:            input.Recurrence,
						IntervalSeconds:       input.IntervalSeconds,
						CronExpression:        input.CronExpression,
						Timezone:              input.Timezone,
						TargetMode:            input.TargetMode,
						ConversationID:        input.ConversationID,
						ProjectPath:           input.ProjectPath,
						PrimaryWorkingDir:     input.PrimaryWorkingDir,
						AdditionalWorkingDirs: input.AdditionalWorkingDirs,
						PrimaryMode:           input.PrimaryMode,
						AdditionalModes:       input.AdditionalModes,
						ModelProviderID:       input.ModelProviderID,
						ModelID:               input.ModelID,
						ReasoningEffort:       input.ReasoningEffort,
						ActiveSkills:          input.ActiveSkills,
					})
					if err != nil {
						return "", err
					}
					result, err := json.Marshal(map[string]any{
						"id":              created.ID,
						"name":            created.Name,
						"recurrence":      created.Recurrence,
						"cron_expression": created.CronExpression,
						"timezone":        created.Timezone,
						"target_mode":     created.TargetMode,
						"conversation_id": created.ConversationID,
						"project_path":    created.ProjectPath,
						"next_run_at":     created.NextRunAt,
						"status":          created.Status,
					})
					return string(result), err
				},
			}, req.OwnerID, req.ConversationID, req.WorkingDir)
		})
	}
	app := &App{
		Auth:               authSvc,
		UserPreferences:    userPreferences,
		Conversations:      convs,
		KnowledgeBases:     knowledgeBases,
		Interfaces:         interfaces,
		Speech:             batchRuntime,
		TurnRuntime:        turnRuntime,
		ConversationHost:   conversationHost,
		AgentRuntime:       agent.NewService(agentRuntime),
		AgentExecutor:      agentRuntime,
		Repo:               repo,
		MCPManager:         mcpManager,
		ScheduledTasks:     scheduledTasks,
		ConversationEvents: conversationEvents,
	}
	app.capabilities = turnRegistry
	if mcpManager != nil {
		convs.SetRuntimeSettingsSaved(func(settings conversation.UserRuntimeSettings) {
			app.MCPManager.Configure("runtime_"+settings.OwnerID, settings.MCPServers, settings.ShellNetwork, settings.FileAccess)
		})
	}
	if interfaces != nil && scheduledTasks != nil {
		scheduledTasks.SetInterfaceVersionReader(func(ctx context.Context, ownerID, interfaceID string) (int64, error) {
			item, err := interfaces.Get(ctx, ownerID, interfaceID)
			if err != nil {
				return 0, err
			}
			return item.Version, nil
		})
		app.InterfaceAutomations = customui.NewAutomationService(interfacesRepository(repo), scheduledTasks)
		interfaceAutomations.Store(app.InterfaceAutomations)
	}
	app.SetAuthConfig(true, "local")
	return app
}

func interfacesRepository(repo conversation.Repository) customui.Repository {
	repository, _ := repo.(customui.Repository)
	return repository
}

// interfaceCommand is the user-facing 界面指令 of an interface. An empty prompt
// means the user has not attached a command yet.
type interfaceCommand struct {
	Prompt          string `json:"prompt"`
	Recurrence      string `json:"recurrence,omitempty"`
	IntervalSeconds int    `json:"interval_seconds,omitempty"`
	CronExpression  string `json:"cron_expression,omitempty"`
	Enabled         bool   `json:"enabled,omitempty"`
	Status          string `json:"status,omitempty"`
	NextRunAt       string `json:"next_run_at,omitempty"`
	LastRunAt       string `json:"last_run_at,omitempty"`
	LastError       string `json:"last_error,omitempty"`
	RunCount        int    `json:"run_count,omitempty"`
}

func interfaceCommandFromAutomation(item customui.Automation) interfaceCommand {
	command := interfaceCommand{
		Prompt: item.Prompt, Recurrence: item.Recurrence, IntervalSeconds: item.IntervalSeconds,
		CronExpression: item.CronExpression, Enabled: item.Enabled, Status: item.Status, RunCount: item.RunCount,
	}
	if !item.NextRunAt.IsZero() {
		command.NextRunAt = item.NextRunAt.Format(time.RFC3339)
	}
	if !item.LastRunAt.IsZero() {
		command.LastRunAt = item.LastRunAt.Format(time.RFC3339)
	}
	command.LastError = item.LastError
	return command
}

func marshalInterfaces(items []customui.Interface) (string, error) {
	type summary struct {
		ID          string            `json:"id"`
		Name        string            `json:"name"`
		Description string            `json:"description"`
		Version     int64             `json:"version"`
		Command     *interfaceCommand `json:"automation,omitempty"`
	}
	result := make([]summary, 0, len(items))
	for _, item := range items {
		// Listing stays cheap: only the prompt, which lives on the interface
		// row itself. Schedule state needs a task lookup, so get_interface
		// is the one that reports it.
		entry := summary{ID: item.ID, Name: item.Name, Description: item.Description, Version: item.Version}
		if item.AutomationPrompt != "" {
			entry.Command = &interfaceCommand{Prompt: item.AutomationPrompt}
		}
		result = append(result, entry)
	}
	raw, err := json.Marshal(result)
	return string(raw), err
}

func marshalInterface(item customui.Interface) (string, error) {
	var schema json.RawMessage = json.RawMessage(item.SchemaJSON)
	value := struct {
		ID          string          `json:"id"`
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Schema      json.RawMessage `json:"schema"`
		Version     int64           `json:"version"`
	}{ID: item.ID, Name: item.Name, Description: item.Description, Schema: schema, Version: item.Version}
	raw, err := json.Marshal(value)
	return string(raw), err
}

func marshalInterfaceWithAutomation(item customui.Interface, automation customui.Automation) (string, error) {
	var schema json.RawMessage = json.RawMessage(item.SchemaJSON)
	value := struct {
		ID          string            `json:"id"`
		Name        string            `json:"name"`
		Description string            `json:"description"`
		Schema      json.RawMessage   `json:"schema"`
		Version     int64             `json:"version"`
		Automation  *interfaceCommand `json:"automation,omitempty"`
	}{ID: item.ID, Name: item.Name, Description: item.Description, Schema: schema, Version: item.Version}
	if automation.Prompt != "" || automation.TaskID != "" {
		command := interfaceCommandFromAutomation(automation)
		value.Automation = &command
	}
	raw, err := json.Marshal(value)
	return string(raw), err
}

func marshalInterfaceAutomation(item customui.Automation) (string, error) {
	raw, err := json.Marshal(map[string]any{"automation": interfaceCommandFromAutomation(item)})
	return string(raw), err
}

func (a *App) Close() error {
	if a != nil && a.BotService != nil {
		a.BotService.Close()
	}
	if a != nil && a.MemberScheduler != nil {
		a.MemberScheduler.Close()
	}
	if a != nil && a.ScheduledTaskScheduler != nil {
		a.ScheduledTaskScheduler.Close()
	}
	if a != nil && a.MCPManager != nil {
		a.MCPManager.CloseAll()
	}
	if a != nil && a.UsageStats != nil {
		_ = a.UsageStats.Close()
	}
	return nil
}

// asrBatchCapability adapts a batch ASR behind the capabilities interface.
type asrBatchCapability struct{ asr provider.StreamingASR }

func (c *asrBatchCapability) ID() string { return "asr" }

func (c *asrBatchCapability) StartSession(ctx context.Context, audio provider.AudioStream) (provider.ASRSession, error) {
	return c.asr.StartSession(ctx, audio)
}

// ttsBatchCapability adapts a batch TTS behind the capabilities interface.
type ttsBatchCapability struct{ tts provider.StreamingTTS }

func (c *ttsBatchCapability) ID() string { return "tts" }

func (c *ttsBatchCapability) StartStream(ctx context.Context, req provider.TTSRequest) (provider.TTSStream, error) {
	return c.tts.StartStream(ctx, req)
}
