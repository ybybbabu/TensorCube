package speech

import (
	"context"
	"testing"
	"time"

	"voice-agent-system/internal/capabilities"
	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/provider"
)

func TestMergeTranscriptBuildsFullTextFromChunks(t *testing.T) {
	text := ""
	for _, chunk := range []string{"今天", "下午", "三点", "三点半"} {
		text = mergeTranscript(text, chunk)
	}
	if text != "今天下午三点半" {
		t.Fatalf("merged transcript = %q", text)
	}
	if got := mergeTranscript("hello", "world"); got != "hello world" {
		t.Fatalf("ASCII transcript = %q", got)
	}
}

func TestVoiceInputStopPublishesTranscriptWithoutUserMessage(t *testing.T) {
	asr := &testInputASR{events: make(chan provider.ASREvent, 4)}
	registry := capabilities.NewRegistry()
	registry.RegisterASR(testInputProvider{session: asr})
	events := make(chan contracts.Event, 8)
	session, err := NewVoiceInputSession(context.Background(), registry, VoiceInputConfig{
		SessionID: "voice_test", ConversationID: "conversation", CorrelationID: "command",
		Codec: "pcm", SampleRate: 16000, Channels: 1,
	}, func(_ context.Context, event contracts.Event) error { events <- event; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := session.WriteRawAudio(context.Background(), 1, []byte("audio")); err != nil {
		t.Fatal(err)
	}
	asr.events <- provider.ASREvent{Type: "partial", Text: "今天"}
	asr.events <- provider.ASREvent{Type: "partial", Text: "下午"}
	stopDone := make(chan struct{})
	go func() { _, _ = session.Stop(context.Background(), "user"); close(stopDone) }()
	asr.events <- provider.ASREvent{Type: "final", Text: "三点"}
	select {
	case <-stopDone:
	case <-time.After(time.Second):
		t.Fatal("voice input did not stop")
	}
	var stopped bool
	for len(events) > 0 {
		if (<-events).Type == contracts.EventVoiceInputStopped {
			stopped = true
		}
	}
	if !stopped {
		t.Fatal("missing VoiceInputStopped")
	}
}

type testInputProvider struct{ session *testInputASR }

func (p testInputProvider) ID() string { return "test" }
func (p testInputProvider) StartSession(context.Context, provider.AudioStream) (provider.ASRSession, error) {
	return p.session, nil
}

type testInputASR struct{ events chan provider.ASREvent }

func (s *testInputASR) WriteAudio(context.Context, provider.AudioChunk) error { return nil }
func (s *testInputASR) EndInput(context.Context) error                        { return nil }
func (s *testInputASR) Events() <-chan provider.ASREvent                      { return s.events }
func (s *testInputASR) Close(context.Context) error                           { return nil }
