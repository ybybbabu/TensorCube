package acp

import "encoding/json"
import "voice-agent-system/internal/provider"

const (
	ProtocolVersion          = 1
	Initialize               = "initialize"
	SessionNew               = "session/new"
	SessionLoad              = "session/load"
	SessionPrompt            = "session/prompt"
	SessionCancel            = "session/cancel"
	SessionUpdate            = "session/update"
	SessionRequestPermission = "session/request_permission"
	SkillsList               = "skills/list"
	SkillsRead               = "skills/read"
	SkillsCreate             = "skills/create"
)

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type initializeParams struct {
	ProtocolVersion int            `json:"protocolVersion"`
	Meta            map[string]any `json:"_meta,omitempty"`
}

type initializeResult struct {
	ProtocolVersion   int               `json:"protocolVersion"`
	AgentCapabilities agentCapabilities `json:"agentCapabilities"`
	AgentInfo         implementation    `json:"agentInfo"`
}

type agentCapabilities struct {
	LoadSession        bool               `json:"loadSession"`
	PromptCapabilities promptCapabilities `json:"promptCapabilities"`
}

type promptCapabilities struct {
	EmbeddedContext bool `json:"embeddedContext"`
	Image           bool `json:"image"`
	Audio           bool `json:"audio"`
}

type implementation struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version"`
}

type sessionNewParams struct {
	CWD                   string                      `json:"cwd"`
	AdditionalDirectories []string                    `json:"additionalDirectories,omitempty"`
	MCPServers            []provider.MCPServerConfig  `json:"mcpServers,omitempty"`
	ShellNetwork          string                      `json:"shellNetwork,omitempty"`
	SSHAccess             string                      `json:"sshAccess,omitempty"`
	FileAccess            provider.FileAccessPolicy   `json:"fileAccess,omitempty"`
	Provider              *provider.LLMProviderConfig `json:"provider,omitempty"`
	Meta                  map[string]any              `json:"_meta,omitempty"`
}

type sessionNewResult struct {
	SessionID string `json:"sessionId"`
}

type skillReadParams struct {
	Name string `json:"name"`
}

type sessionIDParams struct {
	SessionID             string                      `json:"sessionId"`
	CWD                   string                      `json:"cwd,omitempty"`
	AdditionalDirectories []string                    `json:"additionalDirectories,omitempty"`
	MCPServers            []provider.MCPServerConfig  `json:"mcpServers,omitempty"`
	ShellNetwork          string                      `json:"shellNetwork,omitempty"`
	SSHAccess             string                      `json:"sshAccess,omitempty"`
	FileAccess            provider.FileAccessPolicy   `json:"fileAccess,omitempty"`
	Provider              *provider.LLMProviderConfig `json:"provider,omitempty"`
}

type promptParams struct {
	SessionID string         `json:"sessionId"`
	Prompt    []contentBlock `json:"prompt"`
}

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

type promptResult struct {
	StopReason string `json:"stopReason"`
}

type sessionUpdateParams struct {
	SessionID string        `json:"sessionId"`
	Update    sessionUpdate `json:"update"`
}

type sessionUpdate struct {
	SessionUpdate string          `json:"sessionUpdate"`
	Content       contentBlock    `json:"content,omitempty"`
	MessageID     string          `json:"messageId,omitempty"`
	ToolCall      *toolCallUpdate `json:"toolCall,omitempty"`
	Retry         *retryStatus    `json:"retry,omitempty"`
	Plan          *planUpdate     `json:"plan,omitempty"`
}

type retryStatus struct {
	Attempt     int    `json:"attempt"`
	MaxAttempts int    `json:"maxAttempts"`
	Message     string `json:"message"`
	ResetOutput bool   `json:"resetOutput,omitempty"`
}

type planUpdate struct {
	Steps         []provider.PlanStep `json:"steps"`
	CurrentStepID string              `json:"currentStepId,omitempty"`
	Note          string              `json:"note,omitempty"`
	Revision      int                 `json:"revision"`
}

type toolCallUpdate struct {
	ToolCallID string `json:"toolCallId"`
	Title      string `json:"title,omitempty"`
	Kind       string `json:"kind"`
	Name       string `json:"name,omitempty"`
	Status     string `json:"status,omitempty"`
	RawInput   any    `json:"rawInput,omitempty"`
	RawOutput  any    `json:"rawOutput,omitempty"`
}

type requestPermissionParams struct {
	SessionID string             `json:"sessionId"`
	ToolCall  permissionToolCall `json:"toolCall"`
	Options   []permissionOption `json:"options"`
}

type permissionToolCall struct {
	ToolCallID string `json:"toolCallId"`
	Title      string `json:"title"`
	Name       string `json:"name,omitempty"`
	RawInput   any    `json:"rawInput,omitempty"`
}

type permissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

type requestPermissionResponse struct {
	Outcome permissionOutcome `json:"outcome"`
}

type permissionOutcome struct {
	Outcome  string `json:"outcome"`
	OptionID string `json:"optionId,omitempty"`
}

func response(id json.RawMessage, result any) message {
	return message{JSONRPC: "2.0", ID: id, Result: result}
}

func errorResponse(id json.RawMessage, code int, text string) message {
	return message{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: text}}
}

func notification(method string, params any) message {
	return message{JSONRPC: "2.0", Method: method, Params: mustRaw(params)}
}

func mustRaw(value any) json.RawMessage {
	raw, _ := json.Marshal(value)
	return raw
}
