package audio

import (
	"fmt"
	"strings"
)

// Codec 表示系统支持或预留支持的音频编码格式。
type Codec string

const (
	// CodecPCM 表示原始 PCM 音频。
	CodecPCM Codec = "pcm"
	// CodecMP3 表示 MP3 压缩音频。
	CodecMP3 Codec = "mp3"
	// CodecAAC 表示 AAC 压缩音频。
	CodecAAC Codec = "aac"
)

// NormalizeCodec 将外部输入的音频格式名称归一化为系统内部枚举。
func NormalizeCodec(raw string) (Codec, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "pcm", "pcm16", "pcm_s16le", "s16le", "audio/pcm":
		return CodecPCM, nil
	case "mp3", "mpeg", "audio/mpeg":
		return CodecMP3, nil
	case "aac", "audio/aac", "audio/mp4":
		return CodecAAC, nil
	default:
		return "", fmt.Errorf("unsupported audio codec %q", raw)
	}
}

// RequiresTranscoding 判断指定格式是否需要额外编解码能力。
func RequiresTranscoding(codec Codec) bool {
	return codec == CodecMP3 || codec == CodecAAC
}
