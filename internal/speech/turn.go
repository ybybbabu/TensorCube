package speech

import (
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
)

// RunTurnInput 表示执行一轮交互所需的输入。
type RunTurnInput struct {
	Messages []provider.Message
	// CommandID 是触发本轮处理的客户端命令 ID。
	CommandID string
	// ConversationID 是本轮所属会话 ID。
	ConversationID string
	// TurnID 是 Conversation Host 创建的产品层轮次 ID。
	TurnID string
	// AgentID 是调用方选择的执行配置 ID，供外围 Host 解析。
	AgentID string
	// Agent 是 Conversation Host 解析后的执行配置。
	Agent conversation.Agent
	// History 是 Conversation Host 为本轮构造的标准历史上下文。
	History []string
	// TraceID 是外围 Transport 或 Host 传入的链路标识。
	TraceID string
	// TextInput 是可选的文字输入；存在时跳过 ASR，直接进入 LLM/TTS。
	TextInput string
	// OutputMode 控制是否生成语音输出；text 模式不调用 TTS。
	OutputMode string
	// AudioChunks 是按顺序排列的输入音频分片。
	AudioChunks [][]byte
	// Codec 是输入音频编码格式。
	Codec string
	// SampleRate 是输入音频采样率。
	SampleRate int
	// Channels 是输入音频声道数。
	Channels int
	// EventSink 在每个事件生成时同步接收事件。
	EventSink EventSink
}

const defaultVoice = "Warm studio"

func wantsAudio(outputMode string) bool {
	return outputMode == "" || outputMode == "audio" || outputMode == "audio_text"
}
