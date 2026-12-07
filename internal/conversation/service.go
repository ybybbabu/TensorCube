package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"voice-agent-system/internal/agentprompt"
	"voice-agent-system/internal/branding"
	"voice-agent-system/internal/projectrules"
	"voice-agent-system/internal/provider"
)

const (
	// DefaultVoiceConfig 是新建 Agent 的默认音色配置。
	DefaultVoiceConfig = `{"voice":"Warm studio"}`
	// DefaultModelConfig 是新建 Agent 的默认模型配置。
	DefaultModelConfig = `{"model":"qwen-plus"}`
)

var (
	// ErrNotFound 表示请求的会话领域对象不存在。
	ErrNotFound = errors.New("conversation: not found")
	// ErrInvalidReference 表示对象之间的引用关系不合法。
	ErrInvalidReference = errors.New("conversation: invalid reference")
	// ErrConflict 表示乐观锁版本与当前记录不一致。
	ErrConflict = errors.New("conversation: version conflict")
)

// CreateAgentInput 表示创建 Agent 所需的输入参数。
type CreateAgentInput struct {
	// Name 是 Agent 展示名称。
	Name string
	// Description 是 Agent 描述。
	Description string
	// SystemPrompt 是发送给 LLM 的系统提示词。
	SystemPrompt string
	// SystemPromptMode 是服务端预设的提示词模式，客户端不能提交完整提示词。
	SystemPromptMode   string
	CustomInstructions string
	// PrimaryWorkingDir 是 Agent 的主工作目录。
	PrimaryWorkingDir string
	// AdditionalWorkingDirs 是 Agent 可访问的副工作目录。
	AdditionalWorkingDirs []string
	MCPServers            []provider.MCPServerConfig
	// ShellNetwork controls whether run_shell may use the network.
	ShellNetwork string
	// SSHAccess controls whether run_shell may use the host SSH agent.
	SSHAccess   string
	FileAccess  provider.FileAccessPolicy
	HistoryMode string
	// VoiceConfig 是 TTS 音色配置 JSON。
	VoiceConfig string
	// ModelConfig 是 LLM 模型配置 JSON。
	ModelConfig string
	// DefaultProviderID / DefaultModelID / ReasoningEffort 是用户级默认
	// 模型选择（任务/界面指令/新对话未指定时继承）。
	DefaultProviderID string
	DefaultModelID    string
	ReasoningEffort   string
}

// Service 封装会话领域的业务规则。
type Service struct {
	runtimeSettingsSaved func(UserRuntimeSettings)
	repo                 Repository
	// promptOverrides 让配置文件覆盖内置 code/work 系统提示词，键为模式名。
	promptOverrides map[string]string
	llm             provider.LLM
}

func (s *Service) SetRuntimeSettingsSaved(handler func(UserRuntimeSettings)) {
	s.runtimeSettingsSaved = handler
}

// NewService 创建会话领域服务。
func NewService(repo Repository, models ...provider.LLM) *Service {
	var model provider.LLM
	if len(models) > 0 {
		model = models[0]
	}
	return &Service{repo: repo, llm: model}
}

// SetPromptOverrides 安装来自配置文件的系统提示词覆盖，键为模式名（code/work）。
func (s *Service) SetPromptOverrides(overrides map[string]string) {
	if s != nil {
		s.promptOverrides = overrides
	}
}

// GetUserRuntimeSettings reads the single user-scoped runtime configuration.
// PatchUsageConsent persists the usage-statistics choice and marks the
// prompt as shown without touching any other runtime setting.
func (s *Service) PatchUsageConsent(ctx context.Context, ownerID, consent string) error {
	runtimeRepo, ok := s.repo.(RuntimeSettingsRepository)
	if !ok {
		return errors.New("conversation: runtime settings storage is unavailable")
	}
	settings, err := runtimeRepo.GetUserRuntimeSettings(ctx, ownerID)
	if err != nil {
		return err
	}
	settings.UsagePrompted = true
	settings.UsageConsent = consent
	_, err = runtimeRepo.SaveUserRuntimeSettings(ctx, settings)
	return err
}

func (s *Service) GetUserRuntimeSettings(ctx context.Context, ownerID string) (UserRuntimeSettings, error) {
	runtimeRepo, ok := s.repo.(RuntimeSettingsRepository)
	if ok {
		settings, err := runtimeRepo.GetUserRuntimeSettings(ctx, ownerID)
		settings.HistoryMode = provider.NormalizeHistoryMode(settings.HistoryMode)
		return settings, err
	}
	// Compatibility adapters may still only implement the old repository
	// surface. Read their virtual runtime projection without requiring a table.
	agent, err := s.repo.GetAgent(ctx, ownerID, "runtime_"+ownerID)
	if err != nil {
		return UserRuntimeSettings{}, err
	}
	return UserRuntimeSettings{OwnerID: ownerID, SystemPromptMode: agent.SystemPromptMode, SystemPrompt: agent.SystemPrompt, MCPServers: agent.MCPServers, ShellNetwork: agent.ShellNetwork, SSHAccess: agent.SSHAccess, FileAccess: agent.FileAccess, HistoryMode: provider.NormalizeHistoryMode(agent.HistoryMode), UpdatedAt: agent.UpdatedAt}, nil
}

func (s *Service) SaveUserRuntimeSettings(ctx context.Context, ownerID string, input CreateAgentInput) (UserRuntimeSettings, error) {
	fileAccess, err := provider.NormalizeFileAccess(input.FileAccess)
	if err != nil {
		return UserRuntimeSettings{}, fmt.Errorf("%w: %v", ErrInvalidReference, err)
	}
	mode := agentprompt.NormalizeMode(input.SystemPromptMode)
	runtimeRepo, ok := s.repo.(RuntimeSettingsRepository)
	if ok {
		// A runtime save can happen before the asynchronous Agent load
		// finishes. Preserve fields omitted by that initial draft so a page
		// refresh cannot replace the stored sandbox policy with defaults.
		current, err := runtimeRepo.GetUserRuntimeSettings(ctx, ownerID)
		if err != nil {
			return UserRuntimeSettings{}, err
		}
		if strings.TrimSpace(input.SystemPromptMode) == "" {
			mode = agentprompt.NormalizeMode(current.SystemPromptMode)
		}
		if input.MCPServers == nil {
			input.MCPServers = current.MCPServers
		}
		if strings.TrimSpace(input.ShellNetwork) == "" {
			input.ShellNetwork = current.ShellNetwork
		}
		if strings.TrimSpace(input.SSHAccess) == "" {
			input.SSHAccess = current.SSHAccess
		}
		if input.FileAccess.Mode == "" && input.FileAccess.Directories == nil && !input.FileAccess.AllowSensitive {
			fileAccess = current.FileAccess
		}
		if input.DefaultProviderID == "" && input.DefaultModelID == "" && input.ReasoningEffort == "" {
			input.DefaultProviderID = current.DefaultProviderID
			input.DefaultModelID = current.DefaultModelID
			input.ReasoningEffort = current.ReasoningEffort
		}
		saved, err := runtimeRepo.SaveUserRuntimeSettings(ctx, UserRuntimeSettings{
			OwnerID: ownerID, SystemPromptMode: mode,
			SystemPrompt: agentprompt.PromptForMode(mode, s.promptOverrides), MCPServers: input.MCPServers,
			CustomInstructions: strings.TrimSpace(input.CustomInstructions),
			ShellNetwork:       provider.NormalizeSandboxNetwork(input.ShellNetwork),
			SSHAccess:          provider.NormalizeSSHAccess(input.SSHAccess), FileAccess: fileAccess,
			HistoryMode:       provider.NormalizeHistoryMode(input.HistoryMode),
			DefaultProviderID: strings.TrimSpace(input.DefaultProviderID),
			DefaultModelID:    strings.TrimSpace(input.DefaultModelID),
			ReasoningEffort:   strings.TrimSpace(input.ReasoningEffort),
			UsagePrompted:     current.UsagePrompted,
			UsageConsent:      current.UsageConsent,
		})
		if err == nil && s.runtimeSettingsSaved != nil {
			s.runtimeSettingsSaved(saved)
		}
		return saved, err
	}
	input.FileAccess = fileAccess
	legacy, err := s.repo.CreateAgent(ctx, Agent{ID: "runtime_" + ownerID, OwnerID: ownerID, SystemPromptMode: mode, SystemPrompt: agentprompt.PromptForMode(mode, s.promptOverrides), MCPServers: input.MCPServers, ShellNetwork: input.ShellNetwork, SSHAccess: input.SSHAccess, FileAccess: input.FileAccess, HistoryMode: provider.NormalizeHistoryMode(input.HistoryMode)})
	if err != nil {
		return UserRuntimeSettings{}, err
	}
	return UserRuntimeSettings{OwnerID: ownerID, SystemPromptMode: legacy.SystemPromptMode, SystemPrompt: legacy.SystemPrompt, MCPServers: legacy.MCPServers, ShellNetwork: legacy.ShellNetwork, SSHAccess: legacy.SSHAccess, FileAccess: legacy.FileAccess, HistoryMode: provider.NormalizeHistoryMode(legacy.HistoryMode), UpdatedAt: legacy.UpdatedAt}, nil
}

// PatchDefaultModel updates only the user-level model fallback. It does not
// touch MCP configuration, so changing the default model never starts MCP
// processes or downloads their packages.
func (s *Service) PatchDefaultModel(ctx context.Context, ownerID, providerID, modelID, reasoningEffort string) (UserRuntimeSettings, error) {
	runtimeRepo, ok := s.repo.(RuntimeSettingsRepository)
	if !ok {
		return UserRuntimeSettings{}, errors.New("conversation: runtime settings storage is unavailable")
	}
	settings, err := runtimeRepo.GetUserRuntimeSettings(ctx, ownerID)
	if err != nil {
		return UserRuntimeSettings{}, err
	}
	settings.DefaultProviderID = strings.TrimSpace(providerID)
	settings.DefaultModelID = strings.TrimSpace(modelID)
	settings.ReasoningEffort = strings.TrimSpace(reasoningEffort)
	return runtimeRepo.SaveUserRuntimeSettings(ctx, settings)
}

type PeopleRecommendation struct {
	PersonID string
	Reason   string
}

// RecommendPeople 根据会话标题和描述，从人员库中推荐适合参与本次会话的成员。
func (s *Service) RecommendPeople(ctx context.Context, ownerID, title, description string) ([]PeopleRecommendation, error) {
	if s.llm == nil {
		return nil, errors.New("conversation: recommendation model is not configured")
	}
	repo, ok := s.repo.(TeamRepository)
	if !ok {
		return nil, errors.New("conversation: people are not supported")
	}
	people, err := repo.ListPeople(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	if len(people) == 0 {
		return []PeopleRecommendation{}, nil
	}
	var catalog strings.Builder
	for _, person := range people {
		fmt.Fprintf(&catalog, "- id=%s; name=%s; description=%s\n", person.ID, person.Name, person.Description)
	}
	prompt := "根据会话标题和描述，从人员库中选择最适合参与的人员。只返回 JSON 数组，不要 Markdown。每项格式为 {\"person_id\":\"...\",\"reason\":\"...\"}。如果没有合适人员返回空数组。\n会话标题：" + title + "\n会话描述：" + description + "\n人员库：\n" + catalog.String()
	events, err := s.llm.Generate(ctx, provider.LLMRequest{
		SystemPrompt: "你是人员协作推荐器。只能使用给定人员库中的 id，推荐理由要简短具体。",
		Prompt:       prompt,
	})
	if err != nil {
		return nil, err
	}
	var output strings.Builder
	for _, event := range events {
		output.WriteString(event.Delta)
	}
	raw := strings.TrimSpace(output.String())
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimPrefix(raw, "```")
	raw = strings.TrimSuffix(strings.TrimSpace(raw), "```")
	var result []PeopleRecommendation
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &result); err != nil {
		return nil, fmt.Errorf("conversation: invalid recommendation response: %w", err)
	}
	allowed := make(map[string]struct{}, len(people))
	for _, person := range people {
		allowed[person.ID] = struct{}{}
	}
	filtered := make([]PeopleRecommendation, 0, len(result))
	for _, item := range result {
		if _, exists := allowed[item.PersonID]; exists {
			filtered = append(filtered, item)
		}
	}
	return filtered, nil
}

// CreateAgent 创建归属于指定用户的 Agent。
func (s *Service) CreateAgent(ctx context.Context, ownerID string, input CreateAgentInput) (Agent, error) {
	if input.VoiceConfig == "" {
		input.VoiceConfig = DefaultVoiceConfig
	}
	if input.ModelConfig == "" {
		input.ModelConfig = DefaultModelConfig
	}
	input.SystemPromptMode = agentprompt.NormalizeMode(input.SystemPromptMode)
	settings, err := s.SaveUserRuntimeSettings(ctx, ownerID, input)
	if err != nil {
		return Agent{}, err
	}
	return Agent{
		ID:                    "runtime_" + ownerID,
		OwnerID:               ownerID,
		Name:                  input.Name,
		Description:           input.Description,
		SystemPrompt:          settings.SystemPrompt,
		SystemPromptMode:      input.SystemPromptMode,
		PrimaryWorkingDir:     input.PrimaryWorkingDir,
		AdditionalWorkingDirs: input.AdditionalWorkingDirs,
		MCPServers:            input.MCPServers,
		ShellNetwork:          settings.ShellNetwork,
		SSHAccess:             settings.SSHAccess, FileAccess: settings.FileAccess,
		HistoryMode: settings.HistoryMode,
		VoiceConfig: input.VoiceConfig,
		ModelConfig: input.ModelConfig,
	}, nil
}

// GetAgent 按归属用户读取 Agent 配置。
func (s *Service) GetAgent(ctx context.Context, ownerID string, agentID string) (Agent, error) {
	// Compatibility callers may still send a historical Agent id. Give old
	// adapters a chance to validate it, while the new runtime id is virtual.
	if agentID != "" && agentID != "runtime_"+ownerID {
		return s.repo.GetAgent(ctx, ownerID, agentID)
	}
	return s.RuntimeAgent(ctx, ownerID)
}

// RuntimeAgent materializes the user-scoped runtime settings for the legacy
// runtime request type. It is not a persisted Agent entity.
func (s *Service) RuntimeAgent(ctx context.Context, ownerID string) (Agent, error) {
	settings, err := s.GetUserRuntimeSettings(ctx, ownerID)
	if err != nil {
		return Agent{}, err
	}
	return Agent{ID: "runtime_" + ownerID, OwnerID: ownerID, Name: branding.Name(), SystemPrompt: settings.SystemPrompt, CustomInstructions: settings.CustomInstructions, SystemPromptMode: settings.SystemPromptMode, MCPServers: settings.MCPServers, ShellNetwork: provider.NormalizeSandboxNetwork(settings.ShellNetwork), SSHAccess: provider.NormalizeSSHAccess(settings.SSHAccess), FileAccess: settings.FileAccess, HistoryMode: settings.HistoryMode, DefaultProviderID: settings.DefaultProviderID, DefaultModelID: settings.DefaultModelID, ReasoningEffort: settings.ReasoningEffort, CreatedAt: settings.UpdatedAt, UpdatedAt: settings.UpdatedAt}, nil
}

// ListAgents 返回用户保存的 Agent 配置，最新配置排在最前面。
func (s *Service) ListAgents(ctx context.Context, ownerID string) ([]Agent, error) {
	item, err := s.GetAgent(ctx, ownerID, "")
	if err != nil {
		return nil, err
	}
	return []Agent{item}, nil
}

// UpdateAgent replaces the editable configuration for one saved Agent.
// Repository keeps this optional so existing non-persistent test adapters stay compatible.
func (s *Service) UpdateAgent(ctx context.Context, ownerID, agentID string, input CreateAgentInput) (Agent, error) {
	settings, err := s.SaveUserRuntimeSettings(ctx, ownerID, input)
	if err != nil {
		return Agent{}, err
	}
	return Agent{ID: "runtime_" + ownerID, OwnerID: ownerID, Name: branding.Name(), SystemPrompt: settings.SystemPrompt, CustomInstructions: settings.CustomInstructions, SystemPromptMode: settings.SystemPromptMode, MCPServers: settings.MCPServers, ShellNetwork: provider.NormalizeSandboxNetwork(settings.ShellNetwork), SSHAccess: provider.NormalizeSSHAccess(settings.SSHAccess), FileAccess: settings.FileAccess, HistoryMode: settings.HistoryMode, DefaultProviderID: settings.DefaultProviderID, DefaultModelID: settings.DefaultModelID, ReasoningEffort: settings.ReasoningEffort, UpdatedAt: settings.UpdatedAt, CreatedAt: settings.UpdatedAt}, nil
}

// StartConversation 为指定用户和 Agent 创建会话，并将成员直接绑定到会话。
func (s *Service) StartConversation(ctx context.Context, ownerID string, agentID string, title string, workspace ...Workspace) (Conversation, error) {
	// agentID is retained in the compatibility signature. Runtime settings are
	// user-scoped and no longer require resolving an Agent entity.
	if agentID != "" {
		if _, err := s.GetAgent(ctx, ownerID, agentID); err != nil {
			return Conversation{}, err
		}
	}
	conv := Conversation{OwnerID: ownerID, AgentID: agentID, Title: title, Members: defaultConversationMembers()}
	if len(workspace) > 0 {
		input := workspace[0]
		members, err := s.buildConversationMembers(ctx, ownerID, input.Members)
		if err != nil {
			return Conversation{}, err
		}
		primary, additional, cleanup, err := provisionWorkspace(ctx, input)
		if err != nil {
			return Conversation{}, err
		}
		created, err := s.repo.CreateConversation(ctx, Conversation{
			OwnerID:               ownerID,
			AgentID:               agentID,
			Title:                 title,
			Description:           input.Description,
			CustomInstructions:    strings.TrimSpace(input.CustomInstructions),
			Members:               members,
			PrimaryWorkspace:      primary,
			AdditionalWorkspaces:  additional,
			PrimaryWorkingDir:     primary.WorkingDir,
			AdditionalWorkingDirs: workingDirectories(additional),
			ModelProviderID:       input.ModelProviderID,
			ModelID:               input.ModelID,
			ReasoningEffort:       input.ReasoningEffort,
			ToolPermissionMode:    input.ToolPermissionMode,
		})
		if err != nil {
			cleanup()
			return Conversation{}, err
		}
		return created, nil
	}
	return s.repo.CreateConversation(ctx, conv)
}

// StartSideConversation creates an independent, persistent side chat. It
// inherits the parent's workspace and runtime settings but never copies its
// messages.
func (s *Service) StartSideConversation(ctx context.Context, ownerID, parentConversationID, title string, contextItems []SideChatContextItem) (Conversation, error) {
	parent, err := s.repo.GetConversation(ctx, ownerID, parentConversationID)
	if err != nil {
		return Conversation{}, err
	}
	if parent.Type == "side_chat" {
		return Conversation{}, ErrInvalidReference
	}
	encoded, err := json.Marshal(contextItems)
	if err != nil {
		return Conversation{}, err
	}
	return s.repo.CreateConversation(ctx, Conversation{
		OwnerID:               ownerID,
		AgentID:               parent.AgentID,
		Type:                  "side_chat",
		ParentConversationID:  parent.ID,
		SideChatContext:       string(encoded),
		Title:                 strings.TrimSpace(title),
		Description:           "侧边聊天",
		PrimaryWorkingDir:     parent.PrimaryWorkingDir,
		AdditionalWorkingDirs: append([]string(nil), parent.AdditionalWorkingDirs...),
		PrimaryWorkspace:      parent.PrimaryWorkspace,
		AdditionalWorkspaces:  append([]WorkspaceDirectory(nil), parent.AdditionalWorkspaces...),
		ModelProviderID:       parent.ModelProviderID,
		ModelID:               parent.ModelID,
		ReasoningEffort:       parent.ReasoningEffort,
		ToolPermissionMode:    parent.ToolPermissionMode,
	})
}

// ListSideConversations returns side chats attached to one main conversation.
func (s *Service) ListSideConversations(ctx context.Context, ownerID, parentConversationID string, includeArchived bool) ([]Conversation, error) {
	repo, ok := s.repo.(interface {
		ListSideConversations(context.Context, string, string, bool) ([]Conversation, error)
	})
	if !ok {
		return nil, errors.New("conversation: side chats are not supported")
	}
	return repo.ListSideConversations(ctx, ownerID, parentConversationID, includeArchived)
}

func (s *Service) StartTeamConversation(ctx context.Context, ownerID, teamID, agentID, title string, workspace ...Workspace) (Conversation, error) {
	teams, ok := s.repo.(TeamRepository)
	if !ok {
		return Conversation{}, errors.New("conversation: teams are not supported")
	}
	if _, err := teams.GetTeam(ctx, ownerID, teamID); err != nil {
		return Conversation{}, err
	}
	conv := Conversation{OwnerID: ownerID, AgentID: agentID, Type: "team", TeamID: teamID, Title: title}
	if len(workspace) > 0 {
		conv.PrimaryWorkingDir = workspace[0].PrimaryWorkingDir
		conv.AdditionalWorkingDirs = append([]string(nil), workspace[0].AdditionalWorkingDirs...)
	}
	return s.repo.CreateConversation(ctx, conv)
}

func (s *Service) CreatePerson(ctx context.Context, ownerID, name, description string) (Person, error) {
	repo, ok := s.repo.(TeamRepository)
	if !ok {
		return Person{}, errors.New("conversation: people are not supported")
	}
	return repo.CreatePerson(ctx, Person{OwnerID: ownerID, Name: name, Description: description})
}

func (s *Service) UpdatePerson(ctx context.Context, ownerID, personID, name, description string) (Person, error) {
	repo, ok := s.repo.(TeamRepository)
	if !ok {
		return Person{}, errors.New("conversation: people are not supported")
	}
	return repo.UpdatePerson(ctx, Person{ID: personID, OwnerID: ownerID, Name: name, Description: description})
}

func (s *Service) DeletePerson(ctx context.Context, ownerID, personID string) error {
	repo, ok := s.repo.(TeamRepository)
	if !ok {
		return errors.New("conversation: people are not supported")
	}
	return repo.DeletePerson(ctx, ownerID, personID)
}

func (s *Service) ListPeople(ctx context.Context, ownerID string) ([]Person, error) {
	repo, ok := s.repo.(TeamRepository)
	if !ok {
		return nil, errors.New("conversation: people are not supported")
	}
	return repo.ListPeople(ctx, ownerID)
}

type TeamMemberInput struct {
	PersonID        string
	Name            string
	Description     string
	RoleDescription string
}

func (s *Service) CreateTeam(ctx context.Context, ownerID, name, description string, members []TeamMemberInput) (Team, error) {
	repo, ok := s.repo.(TeamRepository)
	if !ok {
		return Team{}, errors.New("conversation: teams are not supported")
	}
	team, err := s.buildTeam(ctx, repo, ownerID, name, description, members)
	if err != nil {
		return Team{}, err
	}
	return repo.CreateTeam(ctx, team)
}

func (s *Service) buildTeam(ctx context.Context, repo TeamRepository, ownerID, name, description string, members []TeamMemberInput) (Team, error) {
	team := Team{OwnerID: ownerID, Name: name, Description: description}
	for index, input := range members {
		personID := input.PersonID
		var person Person
		var err error
		if personID == "" {
			person, err = repo.CreatePerson(ctx, Person{OwnerID: ownerID, Name: input.Name, Description: input.Description})
			if err != nil {
				return Team{}, err
			}
			personID = person.ID
		} else {
			people, listErr := repo.ListPeople(ctx, ownerID)
			if listErr != nil {
				return Team{}, listErr
			}
			for _, candidate := range people {
				if candidate.ID == personID {
					person = candidate
					break
				}
			}
			if person.ID == "" {
				return Team{}, ErrNotFound
			}
		}
		role := strings.TrimSpace(input.RoleDescription)
		if role == "" {
			role = "团队成员"
		}
		team.Members = append(team.Members, TeamMember{PersonID: personID, Person: person, RoleDescription: role, Position: index})
	}
	return team, nil
}

func (s *Service) UpdateTeam(ctx context.Context, ownerID, teamID, name, description string, members []TeamMemberInput) (Team, error) {
	repo, ok := s.repo.(TeamRepository)
	if !ok {
		return Team{}, errors.New("conversation: teams are not supported")
	}
	if _, err := repo.GetTeam(ctx, ownerID, teamID); err != nil {
		return Team{}, err
	}
	team, err := s.buildTeam(ctx, repo, ownerID, name, description, members)
	if err != nil {
		return Team{}, err
	}
	team.ID = teamID
	return repo.UpdateTeam(ctx, team)
}

func (s *Service) ListTeams(ctx context.Context, ownerID string) ([]Team, error) {
	repo, ok := s.repo.(TeamRepository)
	if !ok {
		return nil, errors.New("conversation: teams are not supported")
	}
	return repo.ListTeams(ctx, ownerID)
}

func (s *Service) GetTeam(ctx context.Context, ownerID, teamID string) (Team, error) {
	repo, ok := s.repo.(TeamRepository)
	if !ok {
		return Team{}, errors.New("conversation: teams are not supported")
	}
	return repo.GetTeam(ctx, ownerID, teamID)
}

type Workspace struct {
	PrimaryWorkingDir     string
	AdditionalWorkingDirs []string
	PrimaryMode           string
	AdditionalModes       []string
	Description           string
	CustomInstructions    string
	Members               []ConversationMemberInput
	ModelProviderID       string
	ModelID               string
	ReasoningEffort       string
	ToolPermissionMode    string
}

type ConversationMemberInput struct {
	PersonID                string
	Name                    string
	Description             string
	RoleDescription         string
	IsLeader                bool
	ScheduleEnabled         *bool
	ScheduleIntervalSeconds int
}

func (s *Service) buildConversationMembers(ctx context.Context, ownerID string, inputs []ConversationMemberInput) ([]ConversationMember, error) {
	members := make([]ConversationMember, 0, len(inputs)+1)
	seen := make(map[string]struct{}, len(inputs))
	hasLeader := false
	var byID map[string]Person
	if repo, ok := s.repo.(TeamRepository); ok {
		people, err := repo.ListPeople(ctx, ownerID)
		if err != nil {
			return nil, err
		}
		byID = make(map[string]Person, len(people))
		for _, person := range people {
			byID[person.ID] = person
		}
	}
	for _, input := range inputs {
		personID := strings.TrimSpace(input.PersonID)
		person := Person{}
		if personID != "" {
			var ok bool
			person, ok = byID[personID]
			if !ok {
				return nil, ErrNotFound
			}
		} else if strings.TrimSpace(input.Name) == "" {
			return nil, ErrNotFound
		}
		key := personID
		if key == "" {
			key = "name:" + strings.ToLower(strings.TrimSpace(input.Name))
		}
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		role := strings.TrimSpace(input.RoleDescription)
		if role == "" {
			role = "成员"
		}
		name := strings.TrimSpace(input.Name)
		if name == "" {
			name = person.Name
		}
		description := strings.TrimSpace(input.Description)
		if description == "" {
			description = person.Description
		}
		interval := input.ScheduleIntervalSeconds
		if interval <= 0 {
			interval = 300
		}
		enabled := false
		if input.ScheduleEnabled != nil {
			enabled = *input.ScheduleEnabled
		}
		members = append(members, ConversationMember{PersonID: personID, Person: person, Name: name, Description: description, RoleDescription: role, Position: len(members), IsLeader: input.IsLeader, ScheduleEnabled: enabled, ScheduleIntervalSeconds: interval, Status: "idle"})
		hasLeader = hasLeader || input.IsLeader
	}
	if !hasLeader {
		members = append([]ConversationMember{{Name: "Leader", Description: "负责分析当前对话并调度成员工作。", RoleDescription: "对话调度负责人", Position: 0, IsLeader: true, ScheduleEnabled: false, ScheduleIntervalSeconds: 300, Status: "idle"}}, members...)
		for index := range members {
			members[index].Position = index
		}
	}
	return members, nil
}

func defaultConversationMembers() []ConversationMember {
	return []ConversationMember{{Name: "Leader", Description: "负责分析当前对话并调度成员工作。", RoleDescription: "对话调度负责人", Position: 0, IsLeader: true, ScheduleEnabled: false, ScheduleIntervalSeconds: 300, Status: "idle"}}
}

func (s *Service) AddConversationMember(ctx context.Context, ownerID, conversationID string, input ConversationMemberInput) (ConversationMember, error) {
	if _, err := s.repo.GetConversation(ctx, ownerID, conversationID); err != nil {
		return ConversationMember{}, err
	}
	// Every conversation has exactly one scheduler-owned Leader. Members added
	// later are workers; they cannot accidentally create a second Leader.
	input.IsLeader = false
	members, err := s.buildConversationMembers(ctx, ownerID, []ConversationMemberInput{input})
	if err != nil {
		return ConversationMember{}, err
	}
	memberRepo, ok := s.repo.(ConversationMemberRepository)
	if !ok {
		return ConversationMember{}, errors.New("conversation: member management is not supported")
	}
	return memberRepo.CreateConversationMember(ctx, ownerID, conversationID, members[len(members)-1])
}

func (s *Service) ListConversationMembers(ctx context.Context, ownerID, conversationID string) ([]ConversationMember, error) {
	if _, err := s.repo.GetConversation(ctx, ownerID, conversationID); err != nil {
		return nil, err
	}
	memberRepo, ok := s.repo.(ConversationMemberRepository)
	if !ok {
		return nil, errors.New("conversation: member management is not supported")
	}
	return memberRepo.ListConversationMembers(ctx, ownerID, conversationID)
}

func (s *Service) UpdateConversationMember(ctx context.Context, ownerID, conversationID, memberID string, input ConversationMemberInput) (ConversationMember, error) {
	memberRepo, ok := s.repo.(ConversationMemberRepository)
	if !ok {
		return ConversationMember{}, errors.New("conversation: member management is not supported")
	}
	members, err := s.buildConversationMembers(ctx, ownerID, []ConversationMemberInput{input})
	if err != nil {
		return ConversationMember{}, err
	}
	members[len(members)-1].ID = memberID
	if input.ScheduleEnabled == nil {
		current, listErr := memberRepo.ListConversationMembers(ctx, ownerID, conversationID)
		if listErr != nil {
			return ConversationMember{}, listErr
		}
		for _, item := range current {
			if item.ID == memberID {
				members[len(members)-1].ScheduleEnabled = item.ScheduleEnabled
				break
			}
		}
	}
	return memberRepo.UpdateConversationMember(ctx, ownerID, conversationID, members[len(members)-1])
}

func (s *Service) DeleteConversationMember(ctx context.Context, ownerID, conversationID, memberID string) error {
	memberRepo, ok := s.repo.(ConversationMemberRepository)
	if !ok {
		return errors.New("conversation: member management is not supported")
	}
	return memberRepo.DeleteConversationMember(ctx, ownerID, conversationID, memberID)
}

func (s *Service) ListMemberDispatchLogs(ctx context.Context, ownerID, conversationID, memberID string, limit int) ([]MemberDispatchLog, error) {
	if _, err := s.repo.GetConversation(ctx, ownerID, conversationID); err != nil {
		return nil, err
	}
	memberRepo, ok := s.repo.(ConversationMemberRepository)
	if !ok {
		return nil, errors.New("conversation: member management is not supported")
	}
	return memberRepo.ListMemberDispatchLogs(ctx, conversationID, memberID, limit)
}

func (s *Service) ListDueConversationMembers(ctx context.Context, now time.Time, limit int) ([]ScheduledConversationMember, error) {
	memberRepo, ok := s.repo.(ConversationMemberRepository)
	if !ok {
		return nil, errors.New("conversation: member scheduling is not supported")
	}
	return memberRepo.ListDueConversationMembers(ctx, now, limit)
}

func (s *Service) UpdateMemberSchedule(ctx context.Context, ownerID, conversationID, memberID, status string, last, next time.Time) error {
	memberRepo, ok := s.repo.(ConversationMemberRepository)
	if !ok {
		return errors.New("conversation: member scheduling is not supported")
	}
	return memberRepo.UpdateMemberSchedule(ctx, ownerID, conversationID, memberID, status, last, next)
}

func (s *Service) CreateMemberDispatchLog(ctx context.Context, ownerID string, item MemberDispatchLog) (MemberDispatchLog, error) {
	memberRepo, ok := s.repo.(ConversationMemberRepository)
	if !ok {
		return MemberDispatchLog{}, errors.New("conversation: member scheduling is not supported")
	}
	return memberRepo.CreateMemberDispatchLog(ctx, ownerID, item)
}

func (s *Service) UpdateMemberDispatchLog(ctx context.Context, ownerID string, item MemberDispatchLog) error {
	memberRepo, ok := s.repo.(ConversationMemberRepository)
	if !ok {
		return errors.New("conversation: member scheduling is not supported")
	}
	return memberRepo.UpdateMemberDispatchLog(ctx, ownerID, item)
}

// GetConversation 按归属用户读取会话。
func (s *Service) GetConversation(ctx context.Context, ownerID string, conversationID string) (Conversation, error) {
	return s.repo.GetConversation(ctx, ownerID, conversationID)
}

// ListConversations 按最近活动时间列出用户会话。
func (s *Service) ListConversations(ctx context.Context, ownerID string, includeArchived bool) ([]Conversation, error) {
	return s.repo.ListConversations(ctx, ownerID, includeArchived)
}

// UpdateConversation 更新用户可编辑的会话元数据。
func (s *Service) UpdateConversation(ctx context.Context, ownerID string, patch ConversationPatch) (Conversation, error) {
	return s.repo.UpdateConversation(ctx, ownerID, patch)
}

// EffectiveSystemPrompt merges instruction layers from broad to specific.
func (s *Service) EffectiveSystemPrompt(ctx context.Context, ownerID string, conv Conversation, agent Agent) (string, error) {
	settings, err := s.GetUserRuntimeSettings(ctx, ownerID)
	if err != nil {
		return "", err
	}
	parts := []string{agent.SystemPrompt}
	if strings.TrimSpace(settings.CustomInstructions) != "" {
		parts = append(parts, "## 用户/Agent 自定义指令\n\n"+strings.TrimSpace(settings.CustomInstructions))
	}
	if rules := projectrules.LoadCustom(conv.PrimaryWorkingDir); rules != "" {
		parts = append(parts, "## 项目自定义指令\n\n"+rules)
	}
	if strings.TrimSpace(conv.CustomInstructions) != "" {
		parts = append(parts, "## 对话自定义指令\n\n"+strings.TrimSpace(conv.CustomInstructions))
	}
	return strings.Join(parts, "\n\n"), nil
}

func (s *Service) ForkConversation(ctx context.Context, ownerID, conversationID, messageID string) (Conversation, error) {
	repo, ok := s.repo.(ForkRepository)
	if !ok {
		return Conversation{}, errors.New("conversation: fork is not supported")
	}
	return repo.ForkConversation(ctx, ownerID, conversationID, messageID)
}

// ReviseConversation truncates durable history at the selected message. The
// caller then appends the edited user message as a new turn.
func (s *Service) ReviseConversation(ctx context.Context, ownerID, conversationID, messageID string) (Conversation, error) {
	if _, err := s.repo.GetConversation(ctx, ownerID, conversationID); err != nil {
		return Conversation{}, err
	}
	repo, ok := s.repo.(MessageRevisionRepository)
	if !ok {
		return Conversation{}, errors.New("conversation: message revision is not supported")
	}
	if err := repo.TruncateMessagesFrom(ctx, conversationID, messageID); err != nil {
		return Conversation{}, err
	}
	return s.repo.GetConversation(ctx, ownerID, conversationID)
}

func (s *Service) CreateModelProvider(ctx context.Context, ownerID string, provider ModelProvider) (ModelProvider, error) {
	repo, ok := s.repo.(ModelProviderRepository)
	if !ok {
		return ModelProvider{}, errors.New("conversation: model providers are not supported")
	}
	provider.OwnerID = ownerID
	return repo.CreateModelProvider(ctx, provider)
}

func (s *Service) GetModelProvider(ctx context.Context, ownerID, id string) (ModelProvider, error) {
	repo, ok := s.repo.(ModelProviderRepository)
	if !ok {
		return ModelProvider{}, errors.New("conversation: model providers are not supported")
	}
	return repo.GetModelProvider(ctx, ownerID, id)
}

func (s *Service) ListModelProviders(ctx context.Context, ownerID string) ([]ModelProvider, error) {
	repo, ok := s.repo.(ModelProviderRepository)
	if !ok {
		return nil, errors.New("conversation: model providers are not supported")
	}
	return repo.ListModelProviders(ctx, ownerID)
}

func (s *Service) UpdateModelProvider(ctx context.Context, ownerID string, provider ModelProvider) (ModelProvider, error) {
	repo, ok := s.repo.(ModelProviderRepository)
	if !ok {
		return ModelProvider{}, errors.New("conversation: model providers are not supported")
	}
	provider.OwnerID = ownerID
	return repo.UpdateModelProvider(ctx, provider)
}

func (s *Service) DeleteModelProvider(ctx context.Context, ownerID, id string) error {
	repo, ok := s.repo.(ModelProviderRepository)
	if !ok {
		return errors.New("conversation: model providers are not supported")
	}
	return repo.DeleteModelProvider(ctx, ownerID, id)
}

// DeleteConversation 删除用户会话；hard 控制是否物理删除消息记录。
func (s *Service) DeleteConversation(ctx context.Context, ownerID string, conversationID string, version *int64, hard bool) error {
	conv, err := s.repo.GetConversation(ctx, ownerID, conversationID)
	if err != nil {
		return err
	}
	if version != nil && conv.Version != *version {
		return ErrConflict
	}
	return s.repo.DeleteConversation(ctx, ownerID, conversationID, version, hard)
}

// AutoTitle generates a short title for a newly used conversation. Title
// generation is best effort and never blocks the first turn.
func (s *Service) AutoTitle(ctx context.Context, ownerID, conversationID, firstMessage string) {
	conv, err := s.repo.GetConversation(ctx, ownerID, conversationID)
	if err != nil || strings.TrimSpace(conv.Title) != "" && strings.TrimSpace(conv.Title) != "New conversation" {
		return
	}
	title := fallbackConversationTitle(firstMessage)
	if s.llm != nil {
		events, generateErr := s.llm.Generate(ctx, provider.LLMRequest{
			SystemPrompt: "你是对话标题生成器，只返回一个简短、准确的中文标题，不要 Markdown、引号或解释，长度不超过 32 个字。",
			Prompt:       "请根据这条用户消息生成对话标题：\n" + strings.TrimSpace(firstMessage),
		})
		if generateErr == nil {
			var output strings.Builder
			for _, event := range events {
				output.WriteString(event.Delta)
			}
			if generated := normalizeConversationTitle(output.String()); generated != "" {
				title = generated
			}
		}
	}
	_, _ = s.repo.UpdateConversation(ctx, ownerID, ConversationPatch{ID: conversationID, Title: &title, Version: &conv.Version})
}

func fallbackConversationTitle(message string) string {
	return normalizeConversationTitle(message)
}

func normalizeConversationTitle(value string) string {
	value = strings.TrimSpace(value)
	value = strings.Trim(value, "`\"'“”‘’")
	value = strings.Split(value, "\n")[0]
	value = strings.TrimSpace(strings.TrimLeft(value, "#*- "))
	runes := []rune(value)
	if len(runes) > 32 {
		value = string(runes[:32]) + "..."
	}
	return strings.TrimSpace(value)
}

// StartTurn 在会话中创建新的交互轮次。
func (s *Service) StartTurn(ctx context.Context, conversationID string) (Turn, error) {
	return s.repo.CreateTurn(ctx, Turn{ConversationID: conversationID, Status: TurnStarted})
}

// MarkTurnProcessing 将已经创建且成功启动运行时的轮次标记为处理中。
func (s *Service) MarkTurnProcessing(ctx context.Context, turn Turn) error {
	turn.Status = TurnProcessing
	return s.repo.UpdateTurn(ctx, turn)
}

// CompleteTurn 将轮次标记为完成。
func (s *Service) CompleteTurn(ctx context.Context, turn Turn) error {
	turn.Status = TurnCompleted
	return s.repo.UpdateTurn(ctx, turn)
}

// FailTurn 将轮次标记为失败并记录阶段和原因。
func (s *Service) FailTurn(ctx context.Context, turn Turn, stage string, message string) error {
	turn.Status = TurnFailed
	turn.ErrorStage = stage
	turn.ErrorMessage = message
	return s.repo.UpdateTurn(ctx, turn)
}

// CancelTurn 将轮次标记为已取消。
func (s *Service) CancelTurn(ctx context.Context, turn Turn) error {
	turn.Status = TurnCanceled
	return s.repo.UpdateTurn(ctx, turn)
}

// RecoverStartedTurns closes turns left in a running state by a previous
// process. They cannot still be active after a process restart.
func (s *Service) RecoverStartedTurns(ctx context.Context) (int, error) {
	repository, ok := s.repo.(StartedTurnRepository)
	if !ok {
		return 0, nil
	}
	turns, err := repository.ListStartedTurns(ctx)
	if err != nil {
		return 0, err
	}
	recovered := 0
	for _, turn := range turns {
		turn.Status = TurnFailed
		turn.ErrorStage = "runtime"
		turn.ErrorMessage = "服务重启时轮次仍在执行"
		if err := s.repo.UpdateTurn(ctx, turn); err != nil {
			return recovered, err
		}
		recovered++
	}
	return recovered, nil
}

// AppendStructuredMessage appends one protocol-neutral message record.
func (s *Service) AppendStructuredMessage(ctx context.Context, message Message) error {
	if message.Kind == "" {
		return errors.New("conversation: message kind is required")
	}
	return s.repo.AppendMessage(ctx, message)
}

// AppendMessage is a small test and domain convenience for plain user or
// final assistant messages. It still writes the structured message format.
func (s *Service) AppendMessage(ctx context.Context, conversationID, turnID, role, text string) error {
	switch role {
	case "user":
		return s.AppendStructuredMessage(ctx, Message{
			ConversationID: conversationID, TurnID: turnID,
			Kind: MessageKindUser, Role: "user", Text: text, Status: "completed",
		})
	case "assistant":
		stepID := turnID + ":manual"
		raw, err := json.Marshal(provider.StoredMessageEnvelope{
			Version:   provider.StoredMessageSchemaVersion,
			Kind:      "assistant_step",
			StepID:    stepID,
			StepIndex: 1,
			Message:   provider.Message{Role: "assistant", Text: text},
			Terminal:  true,
		})
		if err != nil {
			return err
		}
		return s.UpsertStructuredMessage(ctx, Message{
			ConversationID: conversationID, TurnID: turnID,
			Kind: MessageKindAssistantStep, StepID: stepID, StepIndex: 1,
			Role: "assistant", Text: text, Metadata: string(raw), Status: "completed",
		})
	default:
		return fmt.Errorf("conversation: unsupported message role %q", role)
	}
}

// UpsertStructuredMessage updates one step/tool record in place.
func (s *Service) UpsertStructuredMessage(ctx context.Context, message Message) error {
	if message.Kind == "" || message.StepID == "" {
		return errors.New("conversation: structured message kind and step id are required")
	}
	if repository, ok := s.repo.(MessageUpsertRepository); ok {
		return repository.UpsertMessage(ctx, message)
	}
	return s.repo.AppendMessage(ctx, message)
}

// ListMessages 列出指定会话的历史消息。
func (s *Service) ListMessages(ctx context.Context, conversationID string) ([]Message, error) {
	messages, err := s.repo.ListMessages(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	return normalizeUserMessages(messages), nil
}

// ListMessagesPage 列出指定会话的一页历史消息，从最新向前翻页。
// beforeSequence 为 0 时从最新消息开始；返回值带 hasMore 表示还有更早的历史。
func (s *Service) ListMessagesPage(ctx context.Context, conversationID string, beforeSequence int64, limit int) (MessagePage, error) {
	paged, ok := s.repo.(MessagePageRepository)
	if !ok {
		return MessagePage{}, errors.New("conversation: message pagination is not supported")
	}
	page, err := paged.ListMessagesPage(ctx, conversationID, beforeSequence, limit)
	if err != nil {
		return MessagePage{}, err
	}
	page.Messages = normalizeUserMessages(page.Messages)
	return page, nil
}

func normalizeUserMessages(messages []Message) []Message {
	for index := range messages {
		if messages[index].Kind == MessageKindUser || messages[index].Role == "user" {
			messages[index].Text = NormalizeUserMessageText(messages[index].Text)
		}
	}
	return messages
}

// MemoryRepository 是用于测试和本地临时运行的内存仓储。
type MemoryRepository struct {
	mu            sync.Mutex
	runtimeConfig map[string]UserRuntimeSettings
	people        map[string]Person
	teams         map[string]Team
	conversations map[string]Conversation
	turns         map[string]Turn
	messages      []Message
	dispatchLogs  []MemberDispatchLog
	next          int
}

// NewMemoryRepository 创建内存会话仓储。
func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		runtimeConfig: map[string]UserRuntimeSettings{},
		people:        map[string]Person{},
		teams:         map[string]Team{},
		conversations: map[string]Conversation{},
		turns:         map[string]Turn{},
	}
}

func (r *MemoryRepository) GetUserRuntimeSettings(ctx context.Context, ownerID string) (UserRuntimeSettings, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	settings, ok := r.runtimeConfig[ownerID]
	if !ok {
		settings = UserRuntimeSettings{OwnerID: ownerID, SystemPromptMode: agentprompt.ModeCode, SystemPrompt: agentprompt.PromptForMode(agentprompt.ModeCode, nil), ShellNetwork: "none", SSHAccess: "none", HistoryMode: provider.HistoryModeFinalResponseOnly, UpdatedAt: time.Now().UTC()}
		r.runtimeConfig[ownerID] = settings
	}
	return settings, nil
}

func (r *MemoryRepository) SaveUserRuntimeSettings(ctx context.Context, settings UserRuntimeSettings) (UserRuntimeSettings, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	settings.HistoryMode = provider.NormalizeHistoryMode(settings.HistoryMode)
	settings.UpdatedAt = time.Now().UTC()
	r.runtimeConfig[settings.OwnerID] = settings
	return settings, nil
}

func (r *MemoryRepository) CreatePerson(ctx context.Context, person Person) (Person, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	person.ID = r.id("person")
	person.CreatedAt = time.Now().UTC()
	person.UpdatedAt = person.CreatedAt
	r.people[person.ID] = person
	return person, nil
}

func (r *MemoryRepository) UpdatePerson(ctx context.Context, person Person) (Person, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	current, ok := r.people[person.ID]
	if !ok || current.OwnerID != person.OwnerID {
		return Person{}, ErrNotFound
	}
	person.CreatedAt = current.CreatedAt
	person.UpdatedAt = time.Now().UTC()
	r.people[person.ID] = person
	return person, nil
}

func (r *MemoryRepository) DeletePerson(ctx context.Context, ownerID, personID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	person, ok := r.people[personID]
	if !ok || person.OwnerID != ownerID {
		return ErrNotFound
	}
	for _, team := range r.teams {
		for _, member := range team.Members {
			if member.PersonID == personID {
				return ErrInvalidReference
			}
		}
	}
	delete(r.people, personID)
	return nil
}

func (r *MemoryRepository) ListPeople(ctx context.Context, ownerID string) ([]Person, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := make([]Person, 0)
	for _, person := range r.people {
		if person.OwnerID == ownerID {
			result = append(result, person)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].UpdatedAt.After(result[j].UpdatedAt) })
	return result, nil
}

func (r *MemoryRepository) CreateTeam(ctx context.Context, team Team) (Team, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	team.ID = r.id("team")
	team.CreatedAt = time.Now().UTC()
	team.UpdatedAt = team.CreatedAt
	r.teams[team.ID] = team
	return team, nil
}

func (r *MemoryRepository) UpdateTeam(ctx context.Context, team Team) (Team, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	current, ok := r.teams[team.ID]
	if !ok || current.OwnerID != team.OwnerID {
		return Team{}, ErrNotFound
	}
	team.CreatedAt = current.CreatedAt
	team.UpdatedAt = time.Now().UTC()
	r.teams[team.ID] = team
	return team, nil
}

func (r *MemoryRepository) ListTeams(ctx context.Context, ownerID string) ([]Team, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := make([]Team, 0)
	for _, team := range r.teams {
		if team.OwnerID == ownerID {
			result = append(result, team)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].UpdatedAt.After(result[j].UpdatedAt) })
	return result, nil
}

func (r *MemoryRepository) GetTeam(ctx context.Context, ownerID, teamID string) (Team, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	team, ok := r.teams[teamID]
	if !ok || team.OwnerID != ownerID {
		return Team{}, ErrNotFound
	}
	return team, nil
}

// CreateAgent 在内存中创建 Agent。
func (r *MemoryRepository) CreateAgent(ctx context.Context, agent Agent) (Agent, error) {
	settings, err := r.SaveUserRuntimeSettings(ctx, UserRuntimeSettings{
		OwnerID:          agent.OwnerID,
		SystemPromptMode: agent.SystemPromptMode,
		SystemPrompt:     agent.SystemPrompt,
		MCPServers:       append([]provider.MCPServerConfig(nil), agent.MCPServers...),
		ShellNetwork:     provider.NormalizeSandboxNetwork(agent.ShellNetwork),
		SSHAccess:        provider.NormalizeSSHAccess(agent.SSHAccess), FileAccess: agent.FileAccess,
		HistoryMode: provider.NormalizeHistoryMode(agent.HistoryMode),
	})
	if err != nil {
		return Agent{}, err
	}
	return Agent{ID: "runtime_" + agent.OwnerID, OwnerID: agent.OwnerID, SystemPrompt: settings.SystemPrompt, SystemPromptMode: settings.SystemPromptMode, MCPServers: settings.MCPServers, ShellNetwork: provider.NormalizeSandboxNetwork(settings.ShellNetwork), SSHAccess: provider.NormalizeSSHAccess(settings.SSHAccess), FileAccess: settings.FileAccess, HistoryMode: settings.HistoryMode, CreatedAt: settings.UpdatedAt, UpdatedAt: settings.UpdatedAt}, nil
}

// GetAgent 从内存中按归属用户读取 Agent。
func (r *MemoryRepository) GetAgent(ctx context.Context, ownerID string, agentID string) (Agent, error) {
	if agentID != "" && agentID != "runtime_"+ownerID {
		return Agent{}, ErrNotFound
	}
	settings, err := r.GetUserRuntimeSettings(ctx, ownerID)
	if err != nil {
		return Agent{}, err
	}
	return Agent{ID: "runtime_" + ownerID, OwnerID: ownerID, Name: branding.Name(), SystemPrompt: settings.SystemPrompt, SystemPromptMode: settings.SystemPromptMode, MCPServers: settings.MCPServers, ShellNetwork: provider.NormalizeSandboxNetwork(settings.ShellNetwork), CreatedAt: settings.UpdatedAt, UpdatedAt: settings.UpdatedAt}, nil
}

// ListAgents 列出内存中的用户 Agent。
func (r *MemoryRepository) ListAgents(ctx context.Context, ownerID string) ([]Agent, error) {
	agent, err := (&Service{repo: r}).GetAgent(ctx, ownerID, "")
	if err != nil {
		return nil, err
	}
	return []Agent{agent}, nil
}

// UpdateAgent replaces a stored in-memory Agent configuration.
func (r *MemoryRepository) UpdateAgent(ctx context.Context, agent Agent) (Agent, error) {
	if agent.ID != "" && agent.ID != "runtime_"+agent.OwnerID {
		return Agent{}, ErrNotFound
	}
	settings, err := r.SaveUserRuntimeSettings(ctx, UserRuntimeSettings{
		OwnerID:          agent.OwnerID,
		SystemPromptMode: agent.SystemPromptMode,
		SystemPrompt:     agent.SystemPrompt,
		MCPServers:       append([]provider.MCPServerConfig(nil), agent.MCPServers...),
		ShellNetwork:     provider.NormalizeSandboxNetwork(agent.ShellNetwork),
		SSHAccess:        provider.NormalizeSSHAccess(agent.SSHAccess), FileAccess: agent.FileAccess,
		HistoryMode: provider.NormalizeHistoryMode(agent.HistoryMode),
	})
	if err != nil {
		return Agent{}, err
	}
	return Agent{ID: "runtime_" + agent.OwnerID, OwnerID: agent.OwnerID, Name: branding.Name(), SystemPrompt: settings.SystemPrompt, SystemPromptMode: settings.SystemPromptMode, MCPServers: settings.MCPServers, ShellNetwork: provider.NormalizeSandboxNetwork(settings.ShellNetwork), SSHAccess: provider.NormalizeSSHAccess(settings.SSHAccess), FileAccess: settings.FileAccess, HistoryMode: settings.HistoryMode, CreatedAt: settings.UpdatedAt, UpdatedAt: settings.UpdatedAt}, nil
}

// CreateConversation 在内存中创建会话。
func (r *MemoryRepository) CreateConversation(ctx context.Context, conv Conversation) (Conversation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	conv.ID = r.id("conv")
	now := time.Now().UTC()
	conv.Status = "active"
	if conv.WidthMode == "" {
		conv.WidthMode = "normal"
	}
	if conv.ToolPermissionMode == "" {
		conv.ToolPermissionMode = "approval"
	}
	conv.Version = 1
	conv.CreatedAt = now
	conv.UpdatedAt = now
	conv.LastMessageAt = now
	r.conversations[conv.ID] = conv
	return conv, nil
}

func (r *MemoryRepository) CreateConversationMember(ctx context.Context, ownerID, conversationID string, member ConversationMember) (ConversationMember, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	conv, ok := r.conversations[conversationID]
	if !ok || conv.OwnerID != ownerID {
		return ConversationMember{}, ErrNotFound
	}
	member.ID = r.id("member")
	if member.ScheduleIntervalSeconds <= 0 {
		member.ScheduleIntervalSeconds = 300
	}
	if member.Status == "" {
		member.Status = "idle"
	}
	if member.ScheduleEnabled && member.NextScheduledAt.IsZero() {
		member.NextScheduledAt = time.Now().UTC().Add(time.Duration(member.ScheduleIntervalSeconds) * time.Second)
	}
	conv.Members = append(conv.Members, member)
	r.conversations[conversationID] = conv
	return member, nil
}

func (r *MemoryRepository) ListConversationMembers(ctx context.Context, ownerID, conversationID string) ([]ConversationMember, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	conv, ok := r.conversations[conversationID]
	if !ok || conv.OwnerID != ownerID {
		return nil, ErrNotFound
	}
	return append([]ConversationMember(nil), conv.Members...), nil
}

func (r *MemoryRepository) UpdateConversationMember(ctx context.Context, ownerID, conversationID string, member ConversationMember) (ConversationMember, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	conv, ok := r.conversations[conversationID]
	if !ok || conv.OwnerID != ownerID {
		return ConversationMember{}, ErrNotFound
	}
	for index := range conv.Members {
		if conv.Members[index].ID == member.ID {
			member.Position = conv.Members[index].Position
			member.CreatedAt = conv.Members[index].CreatedAt
			member.UpdatedAt = time.Now().UTC()
			conv.Members[index] = member
			r.conversations[conversationID] = conv
			return member, nil
		}
	}
	return ConversationMember{}, ErrNotFound
}

func (r *MemoryRepository) DeleteConversationMember(ctx context.Context, ownerID, conversationID, memberID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	conv, ok := r.conversations[conversationID]
	if !ok || conv.OwnerID != ownerID {
		return ErrNotFound
	}
	for index, member := range conv.Members {
		if member.ID == memberID {
			if member.IsLeader {
				return ErrInvalidReference
			}
			conv.Members = append(conv.Members[:index], conv.Members[index+1:]...)
			r.conversations[conversationID] = conv
			return nil
		}
	}
	return ErrNotFound
}

func (r *MemoryRepository) ListMemberDispatchLogs(ctx context.Context, conversationID, memberID string, limit int) ([]MemberDispatchLog, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := make([]MemberDispatchLog, 0)
	for index := len(r.dispatchLogs) - 1; index >= 0 && len(result) < limit; index-- {
		item := r.dispatchLogs[index]
		if item.ConversationID == conversationID && (memberID == "" || item.MemberID == memberID) {
			result = append(result, item)
		}
	}
	return result, nil
}

func (r *MemoryRepository) CreateMemberDispatchLog(ctx context.Context, ownerID string, item MemberDispatchLog) (MemberDispatchLog, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	conv, ok := r.conversations[item.ConversationID]
	if !ok || conv.OwnerID != ownerID {
		return MemberDispatchLog{}, ErrNotFound
	}
	item.ID = r.id("dispatch")
	if item.StartedAt.IsZero() {
		item.StartedAt = time.Now().UTC()
	}
	r.dispatchLogs = append(r.dispatchLogs, item)
	return item, nil
}

func (r *MemoryRepository) UpdateMemberDispatchLog(ctx context.Context, ownerID string, item MemberDispatchLog) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for index := range r.dispatchLogs {
		if r.dispatchLogs[index].ID == item.ID {
			r.dispatchLogs[index].Status = item.Status
			r.dispatchLogs[index].Summary = item.Summary
			r.dispatchLogs[index].CompletedAt = item.CompletedAt
			return nil
		}
	}
	return ErrNotFound
}

func (r *MemoryRepository) ListDueConversationMembers(ctx context.Context, now time.Time, limit int) ([]ScheduledConversationMember, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := make([]ScheduledConversationMember, 0)
	for _, conv := range r.conversations {
		if conv.Status != "active" {
			continue
		}
		for _, member := range conv.Members {
			if !member.ScheduleEnabled || member.Status == "running" || (!member.NextScheduledAt.IsZero() && member.NextScheduledAt.After(now)) {
				continue
			}
			result = append(result, ScheduledConversationMember{OwnerID: conv.OwnerID, ConversationID: conv.ID, Member: member})
			if limit > 0 && len(result) >= limit {
				return result, nil
			}
		}
	}
	return result, nil
}

func (r *MemoryRepository) UpdateMemberSchedule(ctx context.Context, ownerID, conversationID, memberID, status string, last, next time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	conv, ok := r.conversations[conversationID]
	if !ok || conv.OwnerID != ownerID {
		return ErrNotFound
	}
	for index := range conv.Members {
		if conv.Members[index].ID == memberID {
			conv.Members[index].Status = status
			conv.Members[index].LastScheduledAt = last
			conv.Members[index].NextScheduledAt = next
			r.conversations[conversationID] = conv
			return nil
		}
	}
	return ErrNotFound
}

// GetConversation 从内存中按归属用户读取会话。
func (r *MemoryRepository) GetConversation(ctx context.Context, ownerID string, conversationID string) (Conversation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	conv, ok := r.conversations[conversationID]
	if !ok || conv.OwnerID != ownerID {
		return Conversation{}, ErrNotFound
	}
	return conv, nil
}

// ListConversations 从内存中按最近活动时间列出用户会话。
func (r *MemoryRepository) ListConversations(ctx context.Context, ownerID string, includeArchived bool) ([]Conversation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Conversation
	for _, conv := range r.conversations {
		if conv.OwnerID != ownerID || conv.Type == "side_chat" || conv.Status == "deleted" || (!includeArchived && conv.Status == "archived") {
			continue
		}
		out = append(out, conv)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out, nil
}

func (r *MemoryRepository) ListSideConversations(ctx context.Context, ownerID, parentConversationID string, includeArchived bool) ([]Conversation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Conversation
	for _, conv := range r.conversations {
		if conv.OwnerID != ownerID || conv.Type != "side_chat" || conv.ParentConversationID != parentConversationID || conv.Status == "deleted" || (!includeArchived && conv.Status == "archived") {
			continue
		}
		out = append(out, conv)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

// UpdateConversation 更新内存会话元数据。
func (r *MemoryRepository) UpdateConversation(ctx context.Context, ownerID string, patch ConversationPatch) (Conversation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	conv, ok := r.conversations[patch.ID]
	if !ok || conv.OwnerID != ownerID {
		return Conversation{}, ErrNotFound
	}
	if patch.Version != nil && conv.Version != *patch.Version {
		return Conversation{}, ErrConflict
	}
	if patch.Title != nil {
		conv.Title = *patch.Title
	}
	if patch.Pinned != nil {
		conv.Pinned = *patch.Pinned
	}
	if patch.Status != nil {
		conv.Status = *patch.Status
	}
	if patch.WidthMode != nil {
		conv.WidthMode = *patch.WidthMode
	}
	if patch.ToolPermissionMode != nil {
		conv.ToolPermissionMode = *patch.ToolPermissionMode
	}
	if patch.CustomInstructions != nil {
		conv.CustomInstructions = strings.TrimSpace(*patch.CustomInstructions)
	}
	if patch.PrimaryWorkingDir != nil {
		conv.PrimaryWorkingDir = strings.TrimSpace(*patch.PrimaryWorkingDir)
		conv.PrimaryWorkspace = WorkspaceDirectory{SourcePath: conv.PrimaryWorkingDir, WorkingDir: conv.PrimaryWorkingDir, Mode: "direct"}
	}
	if patch.AdditionalWorkingDirs != nil {
		conv.AdditionalWorkingDirs = append([]string(nil), (*patch.AdditionalWorkingDirs)...)
		conv.AdditionalWorkspaces = make([]WorkspaceDirectory, 0, len(conv.AdditionalWorkingDirs))
		for _, directory := range conv.AdditionalWorkingDirs {
			directory = strings.TrimSpace(directory)
			if directory == "" {
				continue
			}
			conv.AdditionalWorkspaces = append(conv.AdditionalWorkspaces, WorkspaceDirectory{SourcePath: directory, WorkingDir: directory, Mode: "direct"})
		}
	}
	conv.Version++
	conv.UpdatedAt = time.Now().UTC()
	r.conversations[conv.ID] = conv
	return conv, nil
}

// DeleteConversation 软删除内存会话。
func (r *MemoryRepository) DeleteConversation(ctx context.Context, ownerID string, conversationID string, version *int64, hard bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	conv, ok := r.conversations[conversationID]
	if !ok || conv.OwnerID != ownerID {
		return ErrNotFound
	}
	if version != nil && conv.Version != *version {
		return ErrConflict
	}
	conv.Status = "deleted"
	conv.Version++
	conv.UpdatedAt = time.Now().UTC()
	r.conversations[conversationID] = conv
	if hard {
		kept := r.messages[:0]
		for _, message := range r.messages {
			if message.ConversationID != conversationID {
				kept = append(kept, message)
			}
		}
		r.messages = kept
	}
	return nil
}

// CreateTurn 在内存中创建交互轮次。
func (r *MemoryRepository) CreateTurn(ctx context.Context, turn Turn) (Turn, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.conversations[turn.ConversationID]; !ok {
		return Turn{}, ErrInvalidReference
	}
	turn.ID = r.id("turn")
	r.turns[turn.ID] = turn
	return turn, nil
}

// UpdateTurn 在内存中更新交互轮次。
func (r *MemoryRepository) UpdateTurn(ctx context.Context, turn Turn) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.turns[turn.ID]; !ok {
		return ErrNotFound
	}
	r.turns[turn.ID] = turn
	return nil
}

func (r *MemoryRepository) ListStartedTurns(ctx context.Context) ([]Turn, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var result []Turn
	for _, turn := range r.turns {
		if turn.Status == TurnStarted || turn.Status == TurnStreaming || turn.Status == TurnProcessing {
			result = append(result, turn)
		}
	}
	return result, nil
}

// AppendMessage 在内存中追加会话消息。
func (r *MemoryRepository) AppendMessage(ctx context.Context, msg Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.conversations[msg.ConversationID]; !ok {
		return ErrInvalidReference
	}
	turn, ok := r.turns[msg.TurnID]
	if !ok || turn.ConversationID != msg.ConversationID {
		return ErrInvalidReference
	}
	msg.ID = r.id("msg")
	if msg.Status == "" {
		msg.Status = "completed"
	}
	if msg.Kind == "" {
		return errors.New("conversation: message kind is required")
	}
	msg.CreatedAt = time.Now().UTC()
	r.messages = append(r.messages, msg)
	conv := r.conversations[msg.ConversationID]
	conv.UpdatedAt = msg.CreatedAt
	conv.LastMessageAt = msg.CreatedAt
	r.conversations[conv.ID] = conv
	return nil
}

// UpsertMessage replaces the message snapshot for one turn and role.
func (r *MemoryRepository) UpsertMessage(ctx context.Context, msg Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.conversations[msg.ConversationID]; !ok {
		return ErrInvalidReference
	}
	turn, ok := r.turns[msg.TurnID]
	if !ok || turn.ConversationID != msg.ConversationID {
		return ErrInvalidReference
	}
	if msg.Metadata == "" {
		msg.Metadata = "{}"
	}
	if msg.Kind == "" || msg.StepID == "" {
		return errors.New("conversation: structured message kind and step id are required")
	}
	if msg.Status == "" {
		msg.Status = "completed"
	}
	for index := range r.messages {
		current := &r.messages[index]
		if current.ConversationID == msg.ConversationID && current.TurnID == msg.TurnID &&
			current.Kind == msg.Kind && current.StepID == msg.StepID && current.Role == msg.Role {
			msg.ID = current.ID
			msg.CreatedAt = current.CreatedAt
			r.messages[index] = msg
			conv := r.conversations[msg.ConversationID]
			conv.UpdatedAt = time.Now().UTC()
			conv.LastMessageAt = conv.UpdatedAt
			r.conversations[conv.ID] = conv
			return nil
		}
	}
	msg.ID = r.id("msg")
	msg.CreatedAt = time.Now().UTC()
	r.messages = append(r.messages, msg)
	conv := r.conversations[msg.ConversationID]
	conv.UpdatedAt = msg.CreatedAt
	conv.LastMessageAt = msg.CreatedAt
	r.conversations[conv.ID] = conv
	return nil
}

// ListMessages 从内存中列出指定会话的历史消息。
func (r *MemoryRepository) ListMessages(ctx context.Context, conversationID string) ([]Message, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Message
	for _, msg := range r.messages {
		if msg.ConversationID == conversationID {
			msg.TurnStatus = r.turns[msg.TurnID].Status
			out = append(out, msg)
		}
	}
	return out, nil
}

// TruncateMessagesFrom removes the selected message and all following
// messages, matching the SQLite revision semantics.
func (r *MemoryRepository) TruncateMessagesFrom(ctx context.Context, conversationID, messageID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	conv, ok := r.conversations[conversationID]
	if !ok {
		return ErrNotFound
	}
	cut := -1
	for index, msg := range r.messages {
		if msg.ConversationID == conversationID && msg.ID == messageID {
			cut = index
			break
		}
	}
	if cut < 0 {
		return ErrNotFound
	}
	kept := make([]Message, 0, len(r.messages)-1)
	truncating := false
	removed := false
	for index, msg := range r.messages {
		if msg.ConversationID == conversationID {
			if index == cut {
				truncating = true
			}
			if truncating {
				removed = true
				continue
			}
		}
		kept = append(kept, msg)
	}
	if !removed {
		return ErrNotFound
	}
	r.messages = kept
	var last time.Time
	for _, msg := range r.messages {
		if msg.ConversationID == conversationID && msg.CreatedAt.After(last) {
			last = msg.CreatedAt
		}
	}
	conv.UpdatedAt = last
	conv.LastMessageAt = last
	conv.Version++
	r.conversations[conversationID] = conv
	return nil
}

func (r *MemoryRepository) id(prefix string) string {
	r.next++
	return prefix + "_" + strconv.Itoa(r.next)
}
