package provider

import "context"

// AudioChunk 表示流式送入 ASR 的单个音频分片。
type AudioChunk struct {
	// Sequence 是客户端或服务端递增的音频分片序号。
	Sequence int
	// Codec 是输入音频编码格式，例如 pcm、mp3、aac。
	Codec string
	// SampleRate 是输入音频采样率。
	SampleRate int
	// Channels 是输入音频声道数。
	Channels int
	// Data 是音频分片二进制内容。
	Data []byte
}

// AudioStream 表示送入 ASR 的完整音频流。
type AudioStream struct {
	// Codec 是输入音频编码格式，例如 pcm、mp3、aac。
	Codec string
	// SampleRate 是输入音频采样率。
	SampleRate int
	// Channels 是输入音频声道数。
	Channels int
	// Chunks 是按接收顺序排列的音频分片。
	Chunks [][]byte
}

// ASREvent 表示 ASR 识别过程中的一条文本事件。
type ASREvent struct {
	// Type 是识别结果类型，例如 partial 或 final。
	Type string
	// Text 是识别出的文本内容。
	Text string
	// Stability 是中间识别结果稳定度。
	Stability float64
}

// ASR 定义语音识别服务接口。
type ASR interface {
	// Transcribe 将音频流识别为文本事件序列。
	Transcribe(ctx context.Context, audio AudioStream) ([]ASREvent, error)
}

// ASRSession 表示一次可实时写入音频并读取识别事件的 ASR 会话。
type ASRSession interface {
	// WriteAudio 将客户端最新音频分片立即写入 ASR 服务。
	WriteAudio(ctx context.Context, chunk AudioChunk) error
	// EndInput 通知 ASR 服务客户端音频输入已经结束。
	EndInput(ctx context.Context) error
	// Events 返回 ASR 服务实时产生的识别事件。
	Events() <-chan ASREvent
	// Close 关闭 ASR 会话并释放底层连接。
	Close(ctx context.Context) error
}

// StreamingASR 定义可创建实时 ASR 会话的服务接口。
type StreamingASR interface {
	// StartSession 创建一次新的 ASR 流式识别会话。
	StartSession(ctx context.Context, audio AudioStream) (ASRSession, error)
}
