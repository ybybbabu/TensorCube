package contracts

import "time"

// EventType 表示服务端推送给客户端的事件类型。
type EventType string

const (
	EventModelContextUpdated EventType = "ModelContextUpdated"
	// EventSessionAccepted 表示连接或会话认证成功。
	EventSessionAccepted           EventType = "SessionAccepted"
	EventSpeechAvailabilityChanged EventType = "SpeechAvailabilityChanged"
	// EventTurnStarted 表示语音交互轮次已开始。
	EventTurnStarted EventType = "TurnStarted"
	// EventAudioAccepted 表示服务端已接收音频分片。
	EventAudioAccepted EventType = "AudioAccepted"
	// Voice input events belong to a temporary ASR session and do not create a Turn.
	EventVoiceInputStarted      EventType = "VoiceInputStarted"
	EventVoiceTranscriptUpdated EventType = "VoiceTranscriptUpdated"
	EventVoiceInputStopping     EventType = "VoiceInputStopping"
	EventVoiceInputStopped      EventType = "VoiceInputStopped"
	EventVoiceInputFailed       EventType = "VoiceInputFailed"
	// EventASRPartial 表示 ASR 产生了中间识别结果。
	EventASRPartial EventType = "ASRPartial"
	// EventASRFinal 表示 ASR 产生了最终识别结果。
	EventASRFinal EventType = "ASRFinal"
	// EventUserMessageCommitted 表示用户输入已定稿并持久化。文本输入
	// 与语音识别定稿都会发布该事件；turnRecorder 以它触发用户消息落库，
	// 旁听方以它补全对话视图。ASR* 系列仅保留语音识别语义。
	EventUserMessageCommitted EventType = "UserMessageCommitted"
	// EventLLMDelta 表示 LLM 产生了一段增量文本。
	EventLLMDelta EventType = "LLMDelta"
	// EventLLMThoughtDelta 表示 LLM 明确返回的一段思考过程增量。
	EventLLMThoughtDelta            EventType = "LLMThoughtDelta"
	EventLLMRetryStatus             EventType = "LLMRetryStatus"
	EventToolCall                   EventType = "ToolCall"
	EventToolApprovalRequested      EventType = "ToolApprovalRequested"
	EventToolResult                 EventType = "ToolResult"
	EventContextUsageUpdated        EventType = "ContextUsageUpdated"
	EventContextCompactionStarted   EventType = "ContextCompactionStarted"
	EventContextCompactionCompleted EventType = "ContextCompactionCompleted"
	EventContextCompactionFailed    EventType = "ContextCompactionFailed"
	EventPlanUpdated                EventType = "PlanUpdated"
	// EventAssistantMessageCommitted 表示助手消息已经写入会话历史。
	EventAssistantMessageCommitted EventType = "AssistantMessageCommitted"
	// EventAssistantMessagePartial 表示助手输出中断时已保存的部分消息。
	EventAssistantMessagePartial EventType = "AssistantMessagePartial"
	// EventTTSChunk 表示 TTS 产生了一段音频输出。
	EventTTSChunk EventType = "TTSChunk"
	// EventTurnCompleted 表示当前轮次已完成。
	EventTurnCompleted EventType = "TurnCompleted"
	// EventTurnFailed 表示当前轮次处理失败。
	EventTurnFailed EventType = "TurnFailed"
	// EventTurnCanceled 表示当前轮次已取消。
	EventTurnCanceled EventType = "TurnCanceled"
)

// Event 是 HTTP SSE、WebSocket、MQTT 共用的服务端事件信封。
type Event struct {
	// ID 是事件唯一标识。
	ID string `json:"id"`
	// CorrelationID 是触发该事件的客户端命令 ID。
	CorrelationID string `json:"correlation_id,omitempty"`
	// Type 是事件类型。
	Type EventType `json:"type"`
	// ConversationID 是事件关联的会话 ID。
	ConversationID string `json:"conversation_id,omitempty"`
	// TurnID 是事件关联的轮次 ID。
	TurnID string `json:"turn_id,omitempty"`
	// TraceID 是贯穿一次请求或流式会话的追踪 ID。
	TraceID string `json:"trace_id,omitempty"`
	// Payload 是事件类型对应的业务负载。
	Payload any `json:"payload,omitempty"`
	// Binary 携带音频帧的原始字节。Type 为 TTSChunk 时，WS/stdio 承载将
	// 以二进制帧写出（事件头信息仍在 Payload 的 TTSBoundary 中），JSON
	// 承载会拒绝此类事件而不是回退 base64。
	Binary []byte `json:"-"`
	// BinarySequence 是二进制帧的序号，写入帧头供客户端排序与丢帧检测。
	BinarySequence int32 `json:"-"`
	// CreatedAt 是服务端创建事件的时间。
	CreatedAt time.Time `json:"created_at"`
}

// TranscriptPayload 表示 ASR 文本识别结果。
type TranscriptPayload struct {
	// Text 是识别出的文本。
	Text string `json:"text"`
	// Stability 是中间结果稳定度。
	Stability float64 `json:"stability,omitempty"`
}

// PromptReference is user-selected context attached to one agent turn.
type PromptReference struct {
	Source string `json:"source"`
	Text   string `json:"text"`
	Path   string `json:"path,omitempty"`
}

// LLMDeltaPayload 表示 LLM 增量文本。
type LLMDeltaPayload struct {
	// Text 是本次增量输出文本。
	Text string `json:"text"`
}

type LLMRetryStatusPayload struct {
	Attempt     int    `json:"attempt"`
	MaxAttempts int    `json:"max_attempts"`
	Message     string `json:"message"`
	ResetOutput bool   `json:"reset_output,omitempty"`
}

type ToolCallPayload struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Arguments   any    `json:"arguments,omitempty"`
	Description string `json:"description,omitempty"`
}

type ToolApprovalPayload struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Arguments   any    `json:"arguments,omitempty"`
}

type ToolResultPayload struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments any    `json:"arguments,omitempty"`
	Content   string `json:"content"`
	IsError   bool   `json:"is_error,omitempty"`
}

type ContextUsagePayload struct {
	SystemPromptTokens  int     `json:"system_prompt_tokens"`
	HistoryTokens       int     `json:"history_tokens"`
	ToolsMCPTokens      int     `json:"tools_mcp_tokens"`
	SkillTokens         int     `json:"skill_tokens"`
	CurrentPromptTokens int     `json:"current_prompt_tokens"`
	TotalTokens         int     `json:"total_tokens"`
	MaxContextTokens    int     `json:"max_context_tokens"`
	UsageRatio          float64 `json:"usage_ratio"`
	Estimated           bool    `json:"estimated"`
}

type ContextCompactionPayload struct {
	Status          string `json:"status"`
	BeforeTokens    int    `json:"before_tokens"`
	AfterTokens     int    `json:"after_tokens"`
	RemovedMessages int    `json:"removed_messages"`
	Summary         string `json:"summary,omitempty"`
	Reason          string `json:"reason,omitempty"`
}

type PlanStepPayload struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type PlanUpdatedPayload struct {
	Steps         []PlanStepPayload `json:"steps"`
	CurrentStepID string            `json:"current_step_id,omitempty"`
	Note          string            `json:"note,omitempty"`
	Revision      int               `json:"revision"`
}

type ToolApprovalResponsePayload struct {
	ID       string `json:"id"`
	Decision string `json:"decision"`
}

// TTSBoundary 是一段 TTS 音频帧的元数据；音频字节经 WS/stdio 的二进制
// 帧跟随其后，不再以 base64 内嵌 JSON。
type TTSBoundary struct {
	// Sequence 是音频分片序号，与二进制帧头一致。
	Sequence int `json:"sequence"`
	// Codec 是音频编码格式。
	Codec string `json:"codec"`
	// SampleRate 是音频采样率。
	SampleRate int `json:"sample_rate"`
	// Channels 是音频声道数。
	Channels int `json:"channels"`
}

// TurnFailedPayload 表示轮次失败详情。
type TurnFailedPayload struct {
	// Stage 是失败发生的流水线阶段。
	Stage string `json:"stage"`
	// Retryable 表示客户端是否可以重试。
	Retryable bool `json:"retryable"`
	// UserMessage 是可展示给用户的错误信息。
	UserMessage string `json:"user_message"`
	// ProviderCode 是外部服务返回的错误码。
	ProviderCode string `json:"provider_code,omitempty"`
	// TraceID 是用于排查问题的追踪 ID。
	TraceID string `json:"trace_id"`
}
