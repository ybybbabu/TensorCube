package contracts

import "time"

// CommandType 表示客户端发往服务端的命令类型。
type CommandType string

const (
	// CommandLogin 表示登录命令。
	CommandLogin CommandType = "Login"
	// CommandRefreshToken 表示刷新令牌命令。
	CommandRefreshToken CommandType = "RefreshToken"
	// CommandCreateAgent 表示创建 Agent 命令。
	CommandCreateAgent CommandType = "CreateAgent"
	// CommandUpdateAgent 表示更新 Agent 命令。
	CommandUpdateAgent CommandType = "UpdateAgent"
	// CommandStartConversation 表示开始新会话命令。
	CommandStartConversation CommandType = "StartConversation"
	// CommandStartTurn starts a persisted text/agent turn after input is ready.
	CommandStartTurn CommandType = "StartTurn"
	// CommandStartVoiceInput starts a temporary ASR input session.
	CommandStartVoiceInput CommandType = "StartVoiceInput"
	// CommandStopVoiceInput flushes a temporary ASR input session.
	CommandStopVoiceInput CommandType = "StopVoiceInput"
	// CommandAppendAudioChunk 表示追加一段音频数据命令。
	CommandAppendAudioChunk CommandType = "AppendAudioChunk"
	// CommandCommitAudio 表示提交已追加音频并开始处理命令。
	CommandCommitAudio CommandType = "CommitAudio"
	// CommandCancelTurn 表示取消当前轮次命令。
	CommandCancelTurn CommandType = "CancelTurn"
	// CommandToolApprovalResponse carries a user's allow/reject decision.
	CommandToolApprovalResponse CommandType = "ToolApprovalResponse"
	// CommandListMessages 表示列出会话消息命令。
	CommandListMessages CommandType = "ListMessages"
)

// Command 是 HTTP、WebSocket、MQTT 共用的客户端命令信封。
type Command struct {
	// ID 是命令唯一标识，用于和事件关联。
	ID string `json:"id"`
	// Type 是命令类型。
	Type CommandType `json:"type"`
	// ConversationID 是命令关联的会话 ID。
	ConversationID string `json:"conversation_id,omitempty"`
	// TurnID 是命令关联的轮次 ID。
	TurnID string `json:"turn_id,omitempty"`
	// DeviceID 是发出命令的设备 ID。
	DeviceID string `json:"device_id,omitempty"`
	// Payload 是命令类型对应的业务负载。
	Payload any `json:"payload,omitempty"`
	// SentAt 是客户端发送命令的时间。
	SentAt time.Time `json:"sent_at"`
}

// AudioChunkPayload 表示流式音频输入的一段数据。
type AudioChunkPayload struct {
	// Sequence 是客户端侧递增的音频分片序号。
	Sequence int `json:"sequence"`
	// Codec 是音频编码格式，例如 pcm、mp3、aac。
	Codec string `json:"codec"`
	// Encoding 是 PCM 等 codec 下的采样编码，例如 pcm_s16le。
	Encoding string `json:"encoding"`
	// SampleRate 是音频采样率。
	SampleRate int `json:"sample_rate"`
	// Channels 是音频声道数。
	Channels int `json:"channels"`
	// DataBase64 是音频分片的 base64 编码内容。
	DataBase64 string `json:"data_base64,omitempty"`
}

// StartTurnPayload 表示开始一轮交互时的输入、能力和音频参数。
type StartTurnPayload struct {
	// AgentID 是本轮交互使用的 Agent ID。
	AgentID string `json:"agent_id"`
	// AudioText 是可选的文字输入；存在时服务端可直接以文本启动本轮交互。
	AudioText string `json:"audio_text,omitempty"`
	// Codec 是输入音频编码格式。
	Codec string `json:"codec"`
	// Encoding 是 PCM 等 codec 下的采样编码，例如 pcm_s16le。
	Encoding string `json:"encoding,omitempty"`
	// SampleRate 是输入音频采样率。
	SampleRate int `json:"sample_rate"`
	// Channels 是输入音频声道数。
	Channels int `json:"channels"`
	// OutputMode 表示客户端期望的输出模式。
	OutputMode string `json:"output_mode"`
	// CanPlayAudio 表示客户端是否能播放语音输出。
	CanPlayAudio bool `json:"can_play_audio"`
	// CanShowText 表示客户端是否能展示文本输出。
	CanShowText bool `json:"can_show_text"`
	// Duplex 表示客户端是否支持双工音频交互。
	Duplex bool `json:"duplex"`
}
