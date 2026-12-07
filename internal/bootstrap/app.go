package bootstrap

import (
	"context"
	"log"
	"strings"
	"time"

	"voice-agent-system/internal/agent"
	"voice-agent-system/internal/agentprompt"
	"voice-agent-system/internal/app"
	"voice-agent-system/internal/bot"
	"voice-agent-system/internal/capabilities"
	"voice-agent-system/internal/config"
	"voice-agent-system/internal/memberscheduler"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/provider/remote"
	"voice-agent-system/internal/scheduledtask"
	"voice-agent-system/internal/usage"
)

type Application struct {
	App          *app.App
	Repositories Repositories
}

func NewApplication(cfg config.Config) (*Application, error) {
	repositories, err := buildRepositories(cfg)
	if err != nil {
		return nil, err
	}

	llm, err := buildDefaultLLM(cfg)
	if err != nil {
		if repositories.Close != nil {
			_ = repositories.Close()
		}
		return nil, err
	}
	registry := capabilities.NewRegistry()
	manager := capabilities.NewManager(repositories.Speech, registry, speechFactory())
	if err := manager.Load(context.Background()); err != nil {
		_ = repositories.Close()
		return nil, err
	}

	application := &Application{
		App: app.NewWithDependenciesAndCapabilities(
			repositories.Users,
			repositories.Conversations,
			[]byte(cfg.Auth.JWTSecret),
			nil,
			llm,
			nil,
			registry,
			cfg.LLM.RequestTimeout,
			cfg.Agent.MaxSteps,
			cfg.Auth.SessionTTL,
			time.Duration(cfg.Agent.TurnTimeout),
		),
		Repositories: repositories,
	}
	application.App.SpeechSettings = manager
	if recovered, err := application.App.Conversations.RecoverStartedTurns(context.Background()); err != nil {
		log.Printf("recover interrupted turns failed: %v", err)
	} else if recovered > 0 {
		log.Printf("recovered interrupted turns: %d", recovered)
	}
	application.App.SetAuthConfig(cfg.Auth.Enabled, cfg.Auth.DefaultUserID)
	application.App.SetDebugToolsEnabled(cfg.Agent.DebugTools)
	// 相同 tool call 循环熔断阈值：0 用默认，负数关闭；yaml agent.max_repeated_tool_calls。
	application.App.SetAgentLoopBreakerLimit(cfg.Agent.MaxRepeatedToolCalls)
	// 界面 embed 元件的 host 白名单存库，由管理页读写；启动时载入。
	if application.App.Interfaces != nil {
		if err := application.App.Interfaces.LoadInterfaceSettings(context.Background()); err != nil {
			log.Printf("[interface] load embed allow hosts failed: %v", err)
		}
	}
	// 配置文件里的 code/work 提示词覆盖优先于内置预设。
	promptOverrides := map[string]string{}
	if strings.TrimSpace(cfg.Agent.SystemPromptCode) != "" {
		promptOverrides[agentprompt.ModeCode] = cfg.Agent.SystemPromptCode
	}
	if strings.TrimSpace(cfg.Agent.SystemPromptWork) != "" {
		promptOverrides[agentprompt.ModeWork] = cfg.Agent.SystemPromptWork
	}
	if len(promptOverrides) > 0 {
		application.App.Conversations.SetPromptOverrides(promptOverrides)
	}
	application.App.SetSandboxPolicy(provider.SandboxPolicy{
		Enabled:    cfg.Agent.Sandbox.Enabled,
		Backend:    cfg.Agent.Sandbox.Backend,
		Mode:       cfg.Agent.Sandbox.Mode,
		Network:    cfg.Agent.Sandbox.Network,
		Runner:     cfg.Agent.Sandbox.Runner,
		Node:       cfg.Agent.Sandbox.Node,
		FailClosed: cfg.Agent.Sandbox.FailClosed,
	})
	if mcp := application.App.MCPManager; mcp != nil {
		if store, ok := repositories.Conversations.(interface {
			ListRuntimeSettingsOwners(context.Context) ([]string, error)
		}); ok {
			ctx := context.Background()
			owners, err := store.ListRuntimeSettingsOwners(ctx)
			if err != nil {
				log.Printf("load MCP accounts: %v", err)
			}
			for _, owner := range owners {
				profile, err := application.App.Conversations.RuntimeAgent(ctx, owner)
				if err != nil {
					log.Printf("load MCP account: %v", err)
					continue
				}
				mcp.Configure(profile.ID, profile.MCPServers, profile.ShellNetwork, profile.FileAccess)
			}
		}
	}
	application.App.DefaultSystemPrompt = cfg.Agent.SystemPrompt
	application.App.UsageStats = usage.New(cfg.UsageStats)
	if repositories.Bots != nil {
		persistentAgent := agent.NewPersistentServiceWithConfig(application.App.Conversations, application.App.AgentExecutor, "local", cfg.Agent.SystemPrompt, cfg.LLM.MaxOutputTokens)
		application.App.BotService = bot.NewService(repositories.Bots, application.App.Conversations, persistentAgent)
		application.App.BotService.Start()
	}
	application.App.SetModelResolver(func(req provider.AgentRequest) (provider.LLM, error) {
		if req.Provider == nil {
			return nil, nil
		}
		selected := *req.Provider
		if selected.Model == "" {
			selected.Model = req.Model
		}
		if selected.ProcessOutputDefault == 0 {
			selected.ProcessOutputDefault = cfg.LLM.MaxOutputTokens
		}
		return remote.New(selected)
	})
	application.App.MemberScheduler = memberscheduler.New(application.App.Conversations, application.App.AgentExecutor)
	// 成员功能暂时暂停开发：保留实现和数据，但不启动后台成员调度。
	if application.App.ScheduledTasks != nil {
		application.App.ScheduledTaskScheduler = scheduledtask.NewScheduler(application.App.ScheduledTasks)
		application.App.ScheduledTaskScheduler.Start()
	}
	return application, nil
}

func (a *Application) Close() error {
	if a == nil {
		return nil
	}
	if a.App != nil {
		_ = a.App.Close()
	}
	if a.Repositories.Close == nil {
		return nil
	}
	return a.Repositories.Close()
}
