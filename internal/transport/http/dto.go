package httptransport

import (
	"encoding/json"
	"time"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/scheduledtask"
)

type authRequest struct {
	Account  string `json:"account"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type createAgentRequest struct {
	Name                  string                     `json:"name"`
	SystemPrompt          string                     `json:"system_prompt"`
	SystemPromptMode      string                     `json:"system_prompt_mode"`
	CustomInstructions    string                     `json:"custom_instructions"`
	PrimaryWorkingDir     string                     `json:"primary_working_dir"`
	AdditionalWorkingDirs []string                   `json:"additional_working_dirs"`
	MCPServers            []provider.MCPServerConfig `json:"mcp_servers"`
	ShellNetwork          string                     `json:"shell_network"`
	SSHAccess             string                     `json:"ssh_access"`
	FileAccess            provider.FileAccessPolicy  `json:"file_access"`
	HistoryMode           string                     `json:"history_mode"`
	// 用户级默认模型选择（任务/界面指令/新对话继承）。
	DefaultProviderID string `json:"default_provider_id"`
	DefaultModelID    string `json:"default_model_id"`
	ReasoningEffort   string `json:"reasoning_effort"`
}

type patchDefaultModelRequest struct {
	DefaultProviderID string `json:"default_provider_id"`
	DefaultModelID    string `json:"default_model_id"`
	ReasoningEffort   string `json:"reasoning_effort"`
}

type startTurnStreamRequest struct {
	AgentID        string `json:"agent_id"`
	ConversationID string `json:"conversation_id"`
	AudioText      string `json:"audio_text"`
}

type agentResponse struct {
	ID                    string                     `json:"id"`
	Name                  string                     `json:"name"`
	Description           string                     `json:"description"`
	SystemPrompt          string                     `json:"system_prompt"`
	SystemPromptMode      string                     `json:"system_prompt_mode"`
	CustomInstructions    string                     `json:"custom_instructions"`
	PrimaryWorkingDir     string                     `json:"primary_working_dir"`
	AdditionalWorkingDirs []string                   `json:"additional_working_dirs"`
	MCPServers            []provider.MCPServerConfig `json:"mcp_servers"`
	ShellNetwork          string                     `json:"shell_network"`
	SSHAccess             string                     `json:"ssh_access"`
	FileAccess            provider.FileAccessPolicy  `json:"file_access"`
	HistoryMode           string                     `json:"history_mode"`
	// 用户级默认模型选择。
	DefaultProviderID string    `json:"default_provider_id"`
	DefaultModelID    string    `json:"default_model_id"`
	ReasoningEffort   string    `json:"reasoning_effort"`
	CreatedAt         time.Time `json:"created_at"`
}

type createConversationRequest struct {
	AgentID               string                      `json:"agent_id"`
	Title                 string                      `json:"title"`
	Description           string                      `json:"description"`
	PrimaryWorkingDir     string                      `json:"primary_working_dir"`
	AdditionalWorkingDirs []string                    `json:"additional_working_dirs"`
	PrimaryMode           string                      `json:"primary_mode"`
	AdditionalModes       []string                    `json:"additional_modes"`
	Members               []conversationMemberRequest `json:"members"`
	ModelProviderID       string                      `json:"model_provider_id"`
	ModelID               string                      `json:"model_id"`
	ReasoningEffort       string                      `json:"reasoning_effort"`
	ToolPermissionMode    string                      `json:"tool_permission_mode"`
	CustomInstructions    string                      `json:"custom_instructions"`
}

type conversationMemberRequest struct {
	ID                      string `json:"id,omitempty"`
	PersonID                string `json:"person_id,omitempty"`
	Name                    string `json:"name"`
	Description             string `json:"description"`
	RoleDescription         string `json:"role_description"`
	IsLeader                bool   `json:"is_leader"`
	ScheduleEnabled         *bool  `json:"schedule_enabled"`
	ScheduleIntervalSeconds int    `json:"schedule_interval_seconds"`
}

type createPersonRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}
type teamMemberRequest struct {
	PersonID        string `json:"person_id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	RoleDescription string `json:"role_description"`
}
type createTeamRequest struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Members     []teamMemberRequest `json:"members"`
}
type personResponse struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}
type teamMemberResponse struct {
	PersonID        string `json:"person_id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	RoleDescription string `json:"role_description"`
	Position        int    `json:"position"`
}
type teamResponse struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	Description string               `json:"description"`
	Members     []teamMemberResponse `json:"members"`
	CreatedAt   time.Time            `json:"created_at"`
	UpdatedAt   time.Time            `json:"updated_at"`
}

type updateConversationRequest struct {
	Title                 *string   `json:"title"`
	Pinned                *bool     `json:"pinned"`
	Status                *string   `json:"status"`
	WidthMode             *string   `json:"width_mode"`
	ModelProviderID       *string   `json:"model_provider_id"`
	ModelID               *string   `json:"model_id"`
	ReasoningEffort       *string   `json:"reasoning_effort"`
	ToolPermissionMode    *string   `json:"tool_permission_mode"`
	PrimaryWorkingDir     *string   `json:"primary_working_dir"`
	AdditionalWorkingDirs *[]string `json:"additional_working_dirs"`
	CustomInstructions    *string   `json:"custom_instructions"`
	Version               *int64    `json:"version"`
}

type forkConversationRequest struct {
	MessageID string `json:"message_id"`
}

type reviseConversationRequest struct {
	MessageID string `json:"message_id"`
}

type createSideChatRequest struct {
	Title        string                             `json:"title"`
	ContextItems []conversation.SideChatContextItem `json:"context_items"`
}

type conversationResponse struct {
	ID                      string                       `json:"id"`
	AgentID                 string                       `json:"agent_id,omitempty"`
	RuntimeType             string                       `json:"runtime_type,omitempty"`
	Type                    string                       `json:"type"`
	ParentConversationID    string                       `json:"parent_conversation_id,omitempty"`
	SideChatContext         string                       `json:"side_chat_context,omitempty"`
	Title                   string                       `json:"title"`
	Description             string                       `json:"description,omitempty"`
	CustomInstructions      string                       `json:"custom_instructions,omitempty"`
	Status                  string                       `json:"status"`
	Pinned                  bool                         `json:"pinned"`
	Version                 int64                        `json:"version"`
	CreatedAt               time.Time                    `json:"created_at"`
	UpdatedAt               time.Time                    `json:"updated_at"`
	LastMessageAt           time.Time                    `json:"last_message_at"`
	PrimaryProjectPath      string                       `json:"primary_project_path,omitempty"`
	PrimaryWorkingDir       string                       `json:"primary_working_dir,omitempty"`
	AdditionalWorkingDirs   []string                     `json:"additional_working_dirs,omitempty"`
	Members                 []conversationMemberResponse `json:"members,omitempty"`
	PrimaryMode             string                       `json:"primary_mode,omitempty"`
	AdditionalModes         []string                     `json:"additional_modes,omitempty"`
	PrimaryWorktreePath     string                       `json:"primary_worktree_path,omitempty"`
	AdditionalWorktreePaths []string                     `json:"additional_worktree_paths,omitempty"`
	WidthMode               string                       `json:"width_mode"`
	ModelProviderID         string                       `json:"model_provider_id,omitempty"`
	ModelID                 string                       `json:"model_id,omitempty"`
	ReasoningEffort         string                       `json:"reasoning_effort,omitempty"`
	ToolPermissionMode      string                       `json:"tool_permission_mode"`
	ActiveTurnID            string                       `json:"active_turn_id,omitempty"`
	TurnStatus              string                       `json:"turn_status,omitempty"`
}

type conversationMemberResponse struct {
	ID                      string    `json:"id"`
	PersonID                string    `json:"person_id,omitempty"`
	Name                    string    `json:"name"`
	Description             string    `json:"description"`
	RoleDescription         string    `json:"role_description"`
	Position                int       `json:"position"`
	IsLeader                bool      `json:"is_leader"`
	ScheduleEnabled         bool      `json:"schedule_enabled"`
	ScheduleIntervalSeconds int       `json:"schedule_interval_seconds"`
	Status                  string    `json:"status"`
	LastScheduledAt         time.Time `json:"last_scheduled_at,omitempty"`
	NextScheduledAt         time.Time `json:"next_scheduled_at,omitempty"`
}

type memberDispatchLogResponse struct {
	ID          string    `json:"id"`
	MemberID    string    `json:"member_id"`
	Trigger     string    `json:"trigger"`
	Status      string    `json:"status"`
	Summary     string    `json:"summary"`
	StartedAt   time.Time `json:"started_at"`
	CompletedAt time.Time `json:"completed_at,omitempty"`
}

type modelProviderRequest struct {
	Name     string                         `json:"name"`
	Protocol string                         `json:"protocol"`
	BaseURL  string                         `json:"base_url"`
	APIKey   string                         `json:"api_key"`
	Models   []conversation.ModelDefinition `json:"models"`
}

type knowledgeBaseRequest struct {
	Name     string `json:"name"`
	RootPath string `json:"root_path"`
}

type knowledgeBaseResponse struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	RootPath  string    `json:"root_path"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type knowledgeBaseFileResponse struct {
	Path       string    `json:"path"`
	Name       string    `json:"name"`
	IsDir      bool      `json:"is_dir"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modified_at"`
}

type knowledgeBaseFileRequest struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type interfaceRequest struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
	Version     *int64          `json:"version"`
}

type interfacePatchRequest struct {
	Name        *string          `json:"name"`
	Description *string          `json:"description"`
	Schema      *json.RawMessage `json:"schema"`
	Version     *int64           `json:"version"`
}

type interfaceAutomationRequest struct {
	Prompt          string `json:"prompt"`
	Recurrence      string `json:"recurrence"`
	IntervalSeconds int    `json:"interval_seconds"`
	CronExpression  string `json:"cron_expression"`
	Enabled         bool   `json:"enabled"`
	// 模型选择（可选）：未指定时继承用户默认模型。
	ModelProviderID string `json:"model_provider_id"`
	ModelID         string `json:"model_id"`
	ReasoningEffort string `json:"reasoning_effort"`
}

type interfaceAutomationResponse struct {
	TaskID          string    `json:"task_id,omitempty"`
	Prompt          string    `json:"prompt"`
	Recurrence      string    `json:"recurrence"`
	IntervalSeconds int       `json:"interval_seconds"`
	CronExpression  string    `json:"cron_expression,omitempty"`
	Enabled         bool      `json:"enabled"`
	ModelProviderID string    `json:"model_provider_id,omitempty"`
	ModelID         string    `json:"model_id,omitempty"`
	ReasoningEffort string    `json:"reasoning_effort,omitempty"`
	Status          string    `json:"status"`
	NextRunAt       time.Time `json:"next_run_at,omitempty"`
	LastRunAt       time.Time `json:"last_run_at,omitempty"`
	LastError       string    `json:"last_error,omitempty"`
	RunCount        int       `json:"run_count"`
}

type interfaceResponse struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
	Version     int64           `json:"version"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
	// EmbedWarnings lists embed URLs whose host is not on the allow-list.
	// Saved schemas always persist; the renderer blocks these embeds and shows
	// a hint until the host is allow-listed.
	EmbedWarnings []string `json:"embed_warnings,omitempty"`
}

type modelProviderResponse struct {
	ID        string                         `json:"id"`
	Name      string                         `json:"name"`
	Protocol  string                         `json:"protocol"`
	BaseURL   string                         `json:"base_url"`
	APIKey    string                         `json:"api_key"`
	Models    []conversation.ModelDefinition `json:"models"`
	CreatedAt time.Time                      `json:"created_at"`
	UpdatedAt time.Time                      `json:"updated_at"`
}

type scheduledTaskRequest struct {
	Name                  string                     `json:"name"`
	Description           string                     `json:"description"`
	Prompt                string                     `json:"prompt"`
	Recurrence            string                     `json:"recurrence"`
	IntervalSeconds       int                        `json:"interval_seconds"`
	CronExpression        string                     `json:"cron_expression"`
	Timezone              string                     `json:"timezone"`
	TargetMode            string                     `json:"target_mode"`
	ConversationID        string                     `json:"conversation_id"`
	ProjectPath           string                     `json:"project_path"`
	AgentID               string                     `json:"agent_id"`
	ModelProviderID       string                     `json:"model_provider_id"`
	ModelID               string                     `json:"model_id"`
	ReasoningEffort       string                     `json:"reasoning_effort"`
	PrimaryWorkingDir     string                     `json:"primary_working_dir"`
	AdditionalWorkingDirs []string                   `json:"additional_working_dirs"`
	PrimaryMode           string                     `json:"primary_mode"`
	AdditionalModes       []string                   `json:"additional_modes"`
	MCPServers            []provider.MCPServerConfig `json:"mcp_servers"`
	ActiveSkills          []string                   `json:"active_skills"`
	Status                string                     `json:"status"`
}

type scheduledTaskResponse struct {
	ID                    string                     `json:"id"`
	OwnerID               string                     `json:"owner_id"`
	Name                  string                     `json:"name"`
	Description           string                     `json:"description"`
	Prompt                string                     `json:"prompt"`
	Recurrence            string                     `json:"recurrence"`
	IntervalSeconds       int                        `json:"interval_seconds"`
	CronExpression        string                     `json:"cron_expression"`
	Timezone              string                     `json:"timezone"`
	TargetMode            string                     `json:"target_mode"`
	ConversationID        string                     `json:"conversation_id,omitempty"`
	ProjectPath           string                     `json:"project_path,omitempty"`
	AgentID               string                     `json:"agent_id,omitempty"`
	ModelProviderID       string                     `json:"model_provider_id,omitempty"`
	ModelID               string                     `json:"model_id,omitempty"`
	ReasoningEffort       string                     `json:"reasoning_effort,omitempty"`
	PrimaryWorkingDir     string                     `json:"primary_working_dir,omitempty"`
	AdditionalWorkingDirs []string                   `json:"additional_working_dirs,omitempty"`
	PrimaryMode           string                     `json:"primary_mode,omitempty"`
	AdditionalModes       []string                   `json:"additional_modes,omitempty"`
	MCPServers            []provider.MCPServerConfig `json:"mcp_servers,omitempty"`
	ActiveSkills          []string                   `json:"active_skills,omitempty"`
	Status                string                     `json:"status"`
	NextRunAt             time.Time                  `json:"next_run_at,omitempty"`
	LastRunAt             time.Time                  `json:"last_run_at,omitempty"`
	LastError             string                     `json:"last_error,omitempty"`
	RunCount              int                        `json:"run_count"`
	CreatedAt             time.Time                  `json:"created_at"`
	UpdatedAt             time.Time                  `json:"updated_at"`
}

func toScheduledTaskResponse(task scheduledtask.Task) scheduledTaskResponse {
	return scheduledTaskResponse{
		ID: task.ID, OwnerID: task.OwnerID, Name: task.Name, Description: task.Description, Prompt: task.Prompt,
		Recurrence: task.Recurrence, IntervalSeconds: task.IntervalSeconds, CronExpression: task.CronExpression, Timezone: task.Timezone,
		TargetMode: task.TargetMode, ConversationID: task.ConversationID, ProjectPath: task.ProjectPath, AgentID: task.AgentID,
		ModelProviderID: task.ModelProviderID, ModelID: task.ModelID, ReasoningEffort: task.ReasoningEffort,
		PrimaryWorkingDir: task.PrimaryWorkingDir, AdditionalWorkingDirs: task.AdditionalWorkingDirs, PrimaryMode: task.PrimaryMode,
		AdditionalModes: task.AdditionalModes, MCPServers: task.MCPServers, ActiveSkills: task.ActiveSkills, Status: task.Status,
		NextRunAt: task.NextRunAt, LastRunAt: task.LastRunAt, LastError: task.LastError, RunCount: task.RunCount,
		CreatedAt: task.CreatedAt, UpdatedAt: task.UpdatedAt,
	}
}

func toModelProviderResponse(item conversation.ModelProvider) modelProviderResponse {
	return modelProviderResponse{ID: item.ID, Name: item.Name, Protocol: item.Protocol, BaseURL: item.BaseURL, APIKey: item.APIKey, Models: item.Models, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt}
}

type peopleRecommendationResponse struct {
	PersonID string `json:"person_id"`
	Reason   string `json:"reason"`
}

type messageResponse struct {
	ID             string    `json:"id"`
	ConversationID string    `json:"conversation_id"`
	TurnID         string    `json:"turn_id"`
	Kind           string    `json:"kind,omitempty"`
	StepID         string    `json:"step_id,omitempty"`
	StepIndex      int       `json:"step_index,omitempty"`
	Role           string    `json:"role"`
	Text           string    `json:"text"`
	Status         string    `json:"status"`
	TurnStatus     string    `json:"turn_status,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	Metadata       string    `json:"metadata,omitempty"`
	// Sequence carries the durable row order so the client can page backwards
	// with before=<oldest sequence>.
	Sequence int64 `json:"sequence,omitempty"`
}
