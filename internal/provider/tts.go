package provider

import "context"

// TTSRequest 表示发送给语音合成服务的请求。
type TTSRequest struct {
	// Text 是需要合成的文本。
	Text string
	// Voice 是期望使用的音色名称。
	Voice string
}

// TTSEvent 表示语音合成流式输出中的一段音频。
type TTSEvent struct {
	// Sequence 是音频分片序号。
	Sequence int
	// Codec 是输出音频编码格式。
	Codec string
	// SampleRate 是音频采样率。
	SampleRate int
	// Channels 是音频声道数。
	Channels int
	// Audio 是音频二进制内容。
	Audio []byte
	// Done 表示语音合成已经结束。
	Done bool
}

// TTS 定义语音合成服务接口。
type TTS interface {
	// Synthesize 将文本合成为音频事件序列。
	Synthesize(ctx context.Context, req TTSRequest) ([]TTSEvent, error)
}

// TextChunk 表示送入 TTS 的一段可发音文本。
type TextChunk struct {
	// Sequence 是文本片段序号。
	Sequence int
	// Text 是本次需要合成的文本内容。
	Text string
}

// TTSStream 表示可实时写入文本并读取音频输出的语音合成会话。
type TTSStream interface {
	// WriteText 将 Agent 产生的文本片段立即送入 TTS。
	WriteText(ctx context.Context, text TextChunk) error
	// EndInput 通知 TTS 服务文本输入已经结束。
	EndInput(ctx context.Context) error
	// Events 返回 TTS 实时产生的音频事件。
	Events() <-chan TTSEvent
	// Close 关闭 TTS 会话并释放底层资源。
	Close(ctx context.Context) error
}

// StreamingTTS 定义可创建实时 TTS 会话的服务接口。
type StreamingTTS interface {
	// StartStream 创建一次新的 TTS 流式合成会话。
	StartStream(ctx context.Context, req TTSRequest) (TTSStream, error)
}
