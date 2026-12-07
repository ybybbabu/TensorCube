package provider

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// MCPServerConfig describes a local stdio or remote Streamable HTTP MCP server.
type MCPServerConfig struct {
	Name string `json:"name"`
	// Enabled is a pointer for backward compatibility: old configs without
	// this field remain enabled, while false explicitly disables the server.
	Enabled   *bool             `json:"enabled,omitempty"`
	Transport string            `json:"transport,omitempty"`
	Command   string            `json:"command"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	CWD       string            `json:"cwd,omitempty"`
	URL       string            `json:"url,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	// SandboxNetwork is retained for config compatibility. Local MCP processes
	// now use the Agent-level sandbox network permission shared with Shell.
	SandboxNetwork string `json:"sandbox_network,omitempty"`
}

func (c MCPServerConfig) IsEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

// NormalizeSandboxNetwork keeps user-facing shell network settings within the
// supported sandbox policy. Empty and unknown values remain offline.
func NormalizeSandboxNetwork(value string) string {
	if strings.EqualFold(strings.TrimSpace(value), "all") {
		return "all"
	}
	return "none"
}

// NormalizeSSHAccess keeps Git/SSH credential access within the supported
// modes. "agent" forwards the host SSH agent, while "host" allows the
// sandboxed command to read the host SSH configuration and keys.
func NormalizeSSHAccess(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "agent", "host":
		return strings.ToLower(strings.TrimSpace(value))
	}
	return "none"
}

// LLMRequest 表示发送给大模型的对话生成请求。
type LLMRequest struct {
	// SystemPrompt 是 Agent 的系统提示词。
	SystemPrompt string
	// Prompt 是当前用户输入。
	Prompt string
	// History 是按时间顺序排列的历史消息文本。
	History []string
	// Messages 为结构化历史；非 nil 时取代旧版 History。
	Messages []Message
	// Tools 是当前 Agent 可请求调用的工具定义。
	Tools  []ToolDefinition
	Images []ImageInput
}

type ImageInput struct {
	Name       string `json:"name,omitempty"`
	MimeType   string `json:"mime_type"`
	DataBase64 string `json:"data_base64"`
}

// DefaultMaxOutputTokens is sent when neither the selected model definition
// nor the process-wide config sets an output limit. Compatible gateways
// commonly default to a small cap (for example 8192), which truncates long
// reasoning summaries mid-turn with incomplete reason=max_output_tokens.
const DefaultMaxOutputTokens = 32768

// LLMProviderConfig is the provider selected for one turn.
type LLMProviderConfig struct {
	ID               string `json:"id"`
	Name             string `json:"name,omitempty"`
	Protocol         string `json:"protocol"`
	BaseURL          string `json:"base_url"`
	APIKey           string `json:"api_key"`
	Model            string `json:"model"`
	ReasoningEffort  string `json:"reasoning_effort,omitempty"`
	MaxContextTokens int    `json:"max_context_tokens,omitempty"`
	// MaxOutputTokens caps one response's output tokens. Zero means the
	// process-wide default applies; see DefaultMaxOutputTokens.
	MaxOutputTokens      int `json:"max_output_tokens,omitempty"`
	ProcessOutputDefault int `json:"-"`
	// Models is accepted for compatibility with older clients that sent the
	// complete provider record. The selected turn only uses Model.
	Models json.RawMessage `json:"models,omitempty"`
}

// EffectiveMaxOutputTokens resolves the output cap sent to the provider:
// the selected model's limit wins, then the process-wide default, then the
// built-in constant.
func (c *LLMProviderConfig) EffectiveMaxOutputTokens() int {
	if c == nil {
		return DefaultMaxOutputTokens
	}
	if c.MaxOutputTokens > 0 {
		return c.MaxOutputTokens
	}
	if c.ProcessOutputDefault > 0 {
		return c.ProcessOutputDefault
	}
	return DefaultMaxOutputTokens
}

// ToolDefinition 描述模型可调用的工具。
type ToolDefinition struct {
	Name         string
	Description  string
	InputSchema  json.RawMessage
	OutputSchema json.RawMessage
	// Group identifies the source group shown in progressive tool discovery.
	Group string
}

// LLMEvent 表示大模型流式输出中的一条事件。
type LLMEvent struct {
	Refusal string
	// ResponseItem 保留 Responses 的完整输出项，用于无状态重放。
	ResponseItem json.RawMessage
	// Delta 是本次增量输出文本。
	Delta string
	// Thought 是模型明确标记为思考/推理的增量文本。
	Thought string
	// Done 表示模型输出已经结束。
	Done bool
	// ToolCall 是模型请求执行工具时携带的结构化调用。
	ToolCall *ToolCall
	// Err reports an asynchronous stream failure after a stream has started.
	Err error
}

// LLMError carries retry information from a provider without making the
// runtime depend on one provider protocol's error string format.
type LLMError struct {
	Err       error
	Retryable bool
}

func (e *LLMError) Error() string {
	if e == nil || e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

func (e *LLMError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func WrapLLMError(err error, retryable bool) error {
	if err == nil {
		return nil
	}
	var existing *LLMError
	if errors.As(err, &existing) {
		return err
	}
	return &LLMError{Err: err, Retryable: retryable}
}

// IsRetryableLLMError is intentionally conservative for untyped provider
// errors, while still recognizing common transient gateway messages.
func IsRetryableLLMError(err error) bool {
	if err == nil {
		return false
	}
	var typed *LLMError
	if errors.As(err, &typed) {
		return typed.Retryable
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	value := strings.ToLower(err.Error())
	for _, marker := range []string{
		"service_unavailable",
		"temporarily unavailable",
		"server_error",
		"overloaded",
		"connection reset",
		"connection refused",
		"unexpected eof",
		"eof",
		"timeout",
		"status 429",
		"status 502",
		"status 503",
		"status 504",
	} {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return false
}

// ToolCall 表示一次模型发起的工具调用。
type ToolCall struct {
	ID        string
	Name      string
	Arguments json.RawMessage
}

// ApprovalRequest 描述一次需要人工确认的工具调用。
type ApprovalRequest struct {
	ID          string
	ToolName    string
	Description string
	Arguments   json.RawMessage
}

// PermissionDecision 是人工审批结果。
type PermissionDecision string

const (
	PermissionAllowOnce    PermissionDecision = "allow_once"
	PermissionAllowAlways  PermissionDecision = "allow_always"
	PermissionRejectOnce   PermissionDecision = "reject_once"
	PermissionRejectAlways PermissionDecision = "reject_always"
)

func ParsePermissionDecision(value string) (PermissionDecision, bool) {
	decision := PermissionDecision(value)
	switch decision {
	case PermissionAllowOnce, PermissionAllowAlways, PermissionRejectOnce, PermissionRejectAlways:
		return decision, true
	default:
		return "", false
	}
}

// ApprovalHandler 在工具执行前请求人工审批。实现可以阻塞等待 UI、CLI 或其他客户端响应。
type ApprovalHandler func(context.Context, ApprovalRequest) (PermissionDecision, error)

type approvalContextKey struct{}

// WithApprovalHandler 将本次 Agent 运行使用的审批处理器写入 Context。
func WithApprovalHandler(ctx context.Context, handler ApprovalHandler) context.Context {
	return context.WithValue(ctx, approvalContextKey{}, handler)
}

// ApprovalHandlerFromContext 读取当前运行上下文中的审批处理器。
func ApprovalHandlerFromContext(ctx context.Context) ApprovalHandler {
	handler, _ := ctx.Value(approvalContextKey{}).(ApprovalHandler)
	return handler
}

// LLM 定义文本生成服务接口。
type LLM interface {
	// Generate 根据请求生成流式文本事件。
	Generate(ctx context.Context, req LLMRequest) ([]LLMEvent, error)
}

// StreamingLLM is implemented by providers that can expose deltas before the
// model response has finished. LLM remains available for compatibility with
// batch callers and test doubles.
type StreamingLLM interface {
	GenerateStream(ctx context.Context, req LLMRequest) (<-chan LLMEvent, error)
}

// AgentRequest 表示发送给核心 Agent Runtime 的请求。
type AgentRequest struct {
	Messages []Message
	// HistoryMode controls how completed conversation turns are rebuilt.
	HistoryMode string
	// OwnerID identifies the account that owns this conversation and its tools.
	OwnerID string
	// ConversationID identifies the durable conversation receiving tool changes.
	ConversationID string
	// RunID identifies this execution instance. It is distinct from the durable
	// conversation so delegated subagents can have independent lifecycles.
	RunID string
	// ParentRunID links a delegated run to its parent Agent execution.
	ParentRunID string
	// Depth limits recursive delegation.
	Depth int
	// SystemPrompt 是 Agent 的系统提示词。
	SystemPrompt string
	// Prompt 是当前用户输入。
	Prompt string
	// ActiveSkills 是本轮用户显式引用且已经加载的 Skill 名称。
	ActiveSkills []string
	// ActiveSkillInstructions 是本轮已加载的 Skill 原文，供运行时作为系统级指令传递给模型。
	ActiveSkillInstructions string
	// SkillRoot 是本轮 Skill 的实际目录，例如 ~/.agents/skills。
	SkillRoot string
	// History 是按时间顺序排列的历史消息文本。
	History []string
	// WorkingDir 是 Agent 的主工作目录。
	WorkingDir string
	// AdditionalDirectories 是 Agent 可访问的副工作目录。
	AdditionalDirectories []string
	MCPServers            []MCPServerConfig
	MCPKey                string
	MCPAccountKey         string
	MCPFileAccess         *FileAccessPolicy
	Tools                 []ToolDefinition
	Provider              *LLMProviderConfig
	Model                 string
	// EmitContextEvents enables context usage and compaction events for
	// transports that expose the context panel.
	EmitContextEvents bool
	Sandbox           SandboxPolicy
	// SandboxNetwork overrides the process-wide shell network policy for this
	// user runtime. Empty preserves the process-wide default.
	SandboxNetwork string
	// SSHAccess controls how run_shell may use host SSH credentials:
	// none, agent, or host.
	SSHAccess  string
	FileAccess FileAccessPolicy
	Images     []ImageInput
}

const HistoryModeFinalResponseOnly = "final_response_only"

// 暂停完整工具历史模式，已有配置和旧客户端提交的值均使用最终回复模式。
func NormalizeHistoryMode(_ string) string {
	return HistoryModeFinalResponseOnly
}

type SandboxPolicy struct {
	Enabled    bool
	Backend    string
	Mode       string
	Network    string
	Runner     string
	Node       string
	FailClosed bool
}

// AgentEvent 表示 Agent Runtime 实时产生的一条事件。
type AgentEvent struct {
	ModelMessages []Message
	// Delta 是本次增量输出文本。
	Delta string
	// Thought 是模型明确返回的思考/推理增量文本。
	Thought string
	// Done 表示 Agent 本轮输出已经结束。
	Done bool
	// Err 表示读取上游流时发生的异步错误。
	Err error
	// Retry describes a transient provider failure and the reconnect attempt.
	Retry *RetryStatus
	// ToolCall 表示 Agent 进入工具执行阶段。
	ToolCall *ToolCall
	// ToolResult 表示工具执行结果，供传输层观察。
	ToolResult *ToolResult
	// ApprovalRequest 表示工具执行前等待人工确认。
	ApprovalRequest *ApprovalRequest
	// ContextUsage 是本次模型请求的上下文组成统计。
	ContextUsage *ContextUsage
	// ContextCompaction 描述一次上下文压缩过程。
	ContextCompaction *ContextCompaction
	// Plan 是 Agent 主动维护的用户可见执行计划。
	Plan *PlanUpdate
}

type PlanStep struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type PlanUpdate struct {
	Steps         []PlanStep `json:"steps"`
	CurrentStepID string     `json:"current_step_id,omitempty"`
	Note          string     `json:"note,omitempty"`
	Revision      int        `json:"revision"`
}

type RetryStatus struct {
	Attempt     int
	MaxAttempts int
	Message     string
	ResetOutput bool
}

// ContextUsage 是发送给模型的上下文估算。Token 由运行时按 UTF-8 文本近似计算，
// provider 没有返回真实 usage 时仍可以稳定地向前端展示趋势。
type ContextUsage struct {
	SystemPromptTokens  int  `json:"system_prompt_tokens"`
	HistoryTokens       int  `json:"history_tokens"`
	ToolsMCPTokens      int  `json:"tools_mcp_tokens"`
	SkillTokens         int  `json:"skill_tokens"`
	CurrentPromptTokens int  `json:"current_prompt_tokens"`
	TotalTokens         int  `json:"total_tokens"`
	MaxContextTokens    int  `json:"max_context_tokens"`
	Estimated           bool `json:"estimated"`
}

// ContextCompaction 描述上下文压缩前后的状态。
type ContextCompaction struct {
	Status          string
	BeforeTokens    int
	AfterTokens     int
	RemovedMessages int
	Summary         string
	Reason          string
}

// ToolResult 是一次工具调用的结果。
type ToolResult struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	Content   string          `json:"content"`
	IsError   bool            `json:"is_error,omitempty"`
}

// AgentRuntime 定义系统核心 Agent 的流式运行接口。
type AgentRuntime interface {
	// Run 根据请求启动 Agent，并返回实时文本事件通道。
	Run(ctx context.Context, req AgentRequest) (<-chan AgentEvent, error)
}
