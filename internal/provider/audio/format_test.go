package audio

import "testing"

func TestNormalizeCodec(t *testing.T) {
	tests := map[string]Codec{
		"pcm":        CodecPCM,
		"pcm16":      CodecPCM,
		"pcm_s16le":  CodecPCM,
		"audio/pcm":  CodecPCM,
		"mp3":        CodecMP3,
		"audio/mpeg": CodecMP3,
		"aac":        CodecAAC,
		"audio/aac":  CodecAAC,
	}
	for input, want := range tests {
		got, err := NormalizeCodec(input)
		if err != nil {
			t.Fatalf("NormalizeCodec(%q): %v", input, err)
		}
		if got != want {
			t.Fatalf("NormalizeCodec(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestNormalizeCodecRejectsUnsupported(t *testing.T) {
	if _, err := NormalizeCodec("flac"); err == nil {
		t.Fatal("expected unsupported codec to fail")
	}
}

func TestRequiresTranscoding(t *testing.T) {
	if RequiresTranscoding(CodecPCM) {
		t.Fatal("pcm should not require transcoding for first runtime path")
	}
	if !RequiresTranscoding(CodecMP3) {
		t.Fatal("mp3 should require transcoding")
	}
	if !RequiresTranscoding(CodecAAC) {
		t.Fatal("aac should require transcoding")
	}
}
