package conversation

import (
	"time"
	"voice-agent-system/internal/provider"
)

type Person struct {
	ID          string
	OwnerID     string
	Name        string
	Description string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type TeamMember struct {
	PersonID        string
	Person          Person
	RoleDescription string
	Position        int
}

// ConversationMember 是直接附属于会话的成员配置。
type ConversationMember struct {
	ID                      string
	PersonID                string
	Person                  Person
	Name                    string
	Description             string
	RoleDescription         string
	Position                int
	IsLeader                bool
	ScheduleEnabled         bool
	ScheduleIntervalSeconds int
	Status                  string
	LastScheduledAt         time.Time
	NextScheduledAt         time.Time
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

type MemberDispatchLog struct {
	ID             string
	ConversationID string
	MemberID       string
	Trigger        string
	Status         string
	Summary        string
	StartedAt      time.Time
	CompletedAt    time.Time
}

type ScheduledConversationMember struct {
	OwnerID        string
	ConversationID string
	Member         ConversationMember
}

// WorkspaceDirectory 描述一个会话目录的来源及实际执行路径。
type WorkspaceDirectory struct {
	SourcePath   string
	Mode         string
	WorkingDir   string
	WorktreePath string
}

type Team struct {
	ID          string
	OwnerID     string
	Name        string
	Description string
	Members     []TeamMember
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Agent 表示一个可配置的语音智能体。
type Agent struct {
	// ID 是 Agent 唯一标识。
	ID string
	// OwnerID 是 Agent 所属用户 ID。
	OwnerID string
	// Name 是 Agent 展示名称。
	Name string
	// Description 是 Agent 描述。
	Description string
	// SystemPrompt 是发送给 LLM 的系统提示词。
	SystemPrompt       string
	CustomInstructions string
	// SystemPromptMode 是服务端预设的提示词模式。
	SystemPromptMode string
	// PrimaryWorkingDir 是 Agent 的主工作目录。
	PrimaryWorkingDir string
	// AdditionalWorkingDirs 是 Agent 可访问的副工作目录。
	AdditionalWorkingDirs []string
	MCPServers            []provider.MCPServerConfig
	ShellNetwork          string
	SSHAccess             string
	FileAccess            provider.FileAccessPolicy
	HistoryMode           string
	// VoiceConfig 是 TTS 音色配置 JSON。
	VoiceConfig string
	// ModelConfig 是 LLM 模型配置 JSON。
	ModelConfig string
	// DefaultProviderID / DefaultModelID / ReasoningEffort 是用户级默认
	// 模型选择（RuntimeAgent 投影自 user_runtime_settings）。
	DefaultProviderID string
	DefaultModelID    string
	ReasoningEffort   string
	// AudioRetentionHours 是音频文件保留小时数。
	AudioRetentionHours int
	// CreatedAt 是创建时间。
	CreatedAt time.Time
	// UpdatedAt 是更新时间。
	UpdatedAt time.Time
}

// UserRuntimeSettings 是用户级运行配置。它不是可创建的 Agent 实例；每个
// owner 只有一份当前配置，MCP 与系统提示词都从这里读取。
type UserRuntimeSettings struct {
	OwnerID            string
	SystemPromptMode   string
	SystemPrompt       string
	CustomInstructions string
	MCPServers         []provider.MCPServerConfig
	ShellNetwork       string
	SSHAccess          string
	FileAccess         provider.FileAccessPolicy
	HistoryMode        string
	// DefaultProviderID / DefaultModelID / ReasoningEffort are the user's
	// default model selection. Tasks, interface automations, and new
	// conversations inherit them when they do not select a provider
	// themselves; the startup yaml model is only a deployment-level
	// fallback of last resort.
	DefaultProviderID string
	DefaultModelID    string
	ReasoningEffort   string
	// UsagePrompted records whether the usage-statistics consent prompt was
	// already shown; UsageConsent holds the choice, declining by default.
	UsagePrompted bool
	UsageConsent  string
	UpdatedAt     time.Time
}

// ModelDefinition describes a model exposed by a provider.
type ModelDefinition struct {
	ID                    string  `json:"id"`
	Name                  string  `json:"name,omitempty"`
	ReasoningEffort       string  `json:"reasoning_effort,omitempty"`
	InputPricePerMillion  float64 `json:"input_price_per_million,omitempty"`
	OutputPricePerMillion float64 `json:"output_price_per_million,omitempty"`
	MaxContextTokens      int     `json:"max_context_tokens,omitempty"`
	// MaxOutputTokens caps one response's output tokens. Zero means the
	// process-wide llm.max_output_tokens default applies.
	MaxOutputTokens int `json:"max_output_tokens,omitempty"`
}

// FindModelDefinition returns the catalog entry for modelID. A zero value
// with ok=false means the provider catalog does not list that model, so
// callers fall back to conversation-level or process-wide defaults.
func (p ModelProvider) FindModelDefinition(modelID string) (ModelDefinition, bool) {
	for _, model := range p.Models {
		if model.ID == modelID {
			return model, true
		}
	}
	return ModelDefinition{}, false
}

// ModelProvider is a user-owned model endpoint and its model catalog.
type ModelProvider struct {
	ID        string
	OwnerID   string
	Name      string
	Protocol  string
	BaseURL   string
	APIKey    string
	Models    []ModelDefinition
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Conversation 表示独立于具体 Runtime 和 Agent 生命周期的产品对话。
type Conversation struct {
	// ID 是会话唯一标识。
	ID string
	// OwnerID 是会话所属用户 ID。
	OwnerID string
	// AgentID 是兼容旧数据的默认 Agent ID，不构成对话所有权关系。
	AgentID              string
	Type                 string
	TeamID               string
	ParentConversationID string
	SideChatContext      string
	// RuntimeType 是最近一次使用的执行后端类型，不构成对话所有权关系。
	RuntimeType           string
	PrimaryWorkingDir     string
	AdditionalWorkingDirs []string
	PrimaryWorkspace      WorkspaceDirectory
	AdditionalWorkspaces  []WorkspaceDirectory
	// Title 是会话标题。
	Title string
	// Description 是会话任务背景。
	Description        string
	CustomInstructions string
	// Members 是本次会话直接选择的人员。
	Members []ConversationMember
	// Status 是会话状态。
	Status string
	// Pinned 表示会话是否在列表中置顶。
	Pinned bool
	// WidthMode controls the conversation reading width independently per conversation.
	WidthMode string
	// ModelProviderID and ModelID persist the model selection for this conversation.
	ModelProviderID string
	ModelID         string
	ReasoningEffort string
	// ToolPermissionMode controls whether tool calls require user approval.
	ToolPermissionMode string
	// Version 用于同步和元数据更新的乐观锁。
	Version int64
	// CreatedAt 是创建时间。
	CreatedAt time.Time
	// UpdatedAt 是更新时间。
	UpdatedAt time.Time
	// LastMessageAt 是会话最近一条消息的时间。
	LastMessageAt time.Time
}

// Message 表示会话中的一条文本消息。
type Message struct {
	// ID 是消息唯一标识。
	ID string
	// ConversationID 是消息所属会话 ID。
	ConversationID string
	// TurnID 是消息所属交互轮次 ID。
	TurnID string
	// Kind 是内部规范消息类型。
	Kind string
	// StepID 标识同一轮中的 step 或 tool 执行记录。
	StepID string
	// StepIndex 是 assistant step 在当前 turn 中的顺序，从 1 开始。
	StepIndex int
	// Role 是消息角色，例如 user 或 assistant。
	Role string
	// Text 是消息正文。
	Text string
	// Metadata 是消息扩展元数据 JSON。
	Metadata string
	// Status 是消息状态，例如 completed 或 partial。
	Status string
	// Sequence 是会话内的持久化行序号，从 1 开始递增；分页游标基于它。
	Sequence int64
	// TurnStatus 是该消息所属轮次的当前状态，仅在查询历史消息时填充。
	TurnStatus TurnStatus
	// CreatedAt 是消息创建时间。
	CreatedAt time.Time
}

const (
	MessageKindUser          = "user"
	MessageKindAssistantStep = "assistant_step"
	MessageKindToolCall      = "tool_call"
)

// ConversationPatch 表示可独立更新的会话元数据。
type ConversationPatch struct {
	ID                    string
	Title                 *string
	Pinned                *bool
	Status                *string
	WidthMode             *string
	ModelProviderID       *string
	ModelID               *string
	ReasoningEffort       *string
	ToolPermissionMode    *string
	PrimaryWorkingDir     *string
	AdditionalWorkingDirs *[]string
	CustomInstructions    *string
	Version               *int64
}

// SideChatContextItem stores content explicitly selected by the user when a
// side chat is opened.
type SideChatContextItem struct {
	Source string `json:"source"`
	Text   string `json:"text"`
	Path   string `json:"path,omitempty"`
}

// TurnStatus 表示一次交互轮次的处理状态。
type TurnStatus string

const (
	// TurnStarted 表示轮次已创建。
	TurnStarted TurnStatus = "started"
	// TurnStreaming 表示轮次正在接收流式输入。
	TurnStreaming TurnStatus = "streaming"
	// TurnProcessing 表示轮次正在进行 ASR、LLM 或 TTS 处理。
	TurnProcessing TurnStatus = "processing"
	// TurnCompleted 表示轮次已成功完成。
	TurnCompleted TurnStatus = "completed"
	// TurnFailed 表示轮次处理失败。
	TurnFailed TurnStatus = "failed"
	// TurnCanceled 表示轮次已取消。
	TurnCanceled TurnStatus = "canceled"
)

// Turn 表示一次从文字或语音输入到助手输出的交互轮次。
type Turn struct {
	// ID 是轮次唯一标识。
	ID string
	// ConversationID 是轮次所属会话 ID。
	ConversationID string
	// Status 是当前轮次状态。
	Status TurnStatus
	// ErrorStage 是失败发生的流水线阶段。
	ErrorStage string
	// ErrorMessage 是失败详情。
	ErrorMessage string
	// CreatedAt 是创建时间。
	CreatedAt time.Time
	// UpdatedAt 是更新时间。
	UpdatedAt time.Time
}
