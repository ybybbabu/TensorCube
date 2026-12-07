package speech

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"voice-agent-system/internal/capabilities"
	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/platform/telemetry"
	"voice-agent-system/internal/provider"
)

const voiceInputFlushTimeout = 3 * time.Second

// VoiceInputConfig contains only temporary speech-input state. It deliberately
// has no conversation turn or persistence fields.
type VoiceInputConfig struct {
	SessionID      string
	ConversationID string
	CorrelationID  string
	Codec          string
	SampleRate     int
	Channels       int
	ManualPrefix   string
}

// VoiceInputSession owns one ASR stream until the user or the server stops it.
type VoiceInputSession struct {
	config VoiceInputConfig
	asr    provider.ASRSession
	sink   EventSink

	mu         sync.Mutex
	state      string
	transcript string
	revision   int
	lastSeq    int
	finalText  string
	finalCh    chan struct{}
	closedCh   chan struct{}
	closeOnce  sync.Once
}

func NewVoiceInputSession(ctx context.Context, registry *capabilities.Registry, config VoiceInputConfig, sink EventSink) (*VoiceInputSession, error) {
	if registry == nil {
		return nil, capabilities.ErrASRNotConfigured
	}
	asr, err := registry.ResolveASR("")
	if err != nil {
		return nil, err
	}
	stream, err := asr.StartSession(ctx, provider.AudioStream{Codec: config.Codec, SampleRate: config.SampleRate, Channels: config.Channels})
	if err != nil {
		return nil, err
	}
	session := &VoiceInputSession{
		config:   config,
		asr:      stream,
		sink:     sink,
		state:    "recording",
		finalCh:  make(chan struct{}),
		closedCh: make(chan struct{}),
	}
	go session.readASR(ctx)
	return session, nil
}

func (s *VoiceInputSession) ID() string { return s.config.SessionID }

func (s *VoiceInputSession) WriteAudio(ctx context.Context, chunk provider.AudioChunk) error {
	s.mu.Lock()
	if s.state != "recording" {
		s.mu.Unlock()
		return errors.New("voice input session is not recording")
	}
	if chunk.Sequence > s.lastSeq {
		s.lastSeq = chunk.Sequence
	}
	s.mu.Unlock()
	return s.asr.WriteAudio(ctx, chunk)
}

func (s *VoiceInputSession) WriteRawAudio(ctx context.Context, sequence int, data []byte) error {
	return s.WriteAudio(ctx, provider.AudioChunk{
		Sequence: sequence, Codec: s.config.Codec, SampleRate: s.config.SampleRate,
		Channels: s.config.Channels, Data: data,
	})
}

func (s *VoiceInputSession) Stop(ctx context.Context, reason string) (string, error) {
	s.mu.Lock()
	if s.state == "stopped" || s.state == "failed" {
		text := s.finalText
		s.mu.Unlock()
		return text, nil
	}
	s.state = "stopping"
	s.mu.Unlock()
	_ = s.publish(ctx, contracts.EventVoiceInputStopping, map[string]any{
		"voice_session_id": s.config.SessionID,
		"reason":           reason,
	})
	if err := s.asr.EndInput(ctx); err != nil {
		return s.fail(ctx, err)
	}
	flushCtx, cancel := context.WithTimeout(ctx, voiceInputFlushTimeout)
	defer cancel()
	select {
	case <-s.finalCh:
	case <-s.closedCh:
	case <-flushCtx.Done():
		return s.stopWithSnapshot(ctx, reason, false)
	}
	return s.stopWithSnapshot(ctx, reason, true)
}

func (s *VoiceInputSession) stopWithSnapshot(ctx context.Context, reason string, finalized bool) (string, error) {
	s.mu.Lock()
	s.state = "stopped"
	if s.finalText == "" {
		s.finalText = s.transcript
	}
	text := s.finalText
	revision := s.revision
	s.mu.Unlock()
	_ = s.publish(ctx, contracts.EventVoiceInputStopped, map[string]any{
		"voice_session_id": s.config.SessionID,
		"revision":         revision,
		"text":             composeVoiceText(s.config.ManualPrefix, text),
		"reason":           reason,
		"finalized":        finalized,
	})
	return text, nil
}

func (s *VoiceInputSession) Close(ctx context.Context) error {
	s.closeOnce.Do(func() {
		close(s.closedCh)
		_ = s.asr.Close(ctx)
	})
	return nil
}

func (s *VoiceInputSession) readASR(ctx context.Context) {
	defer s.closeOnce.Do(func() { close(s.closedCh) })
	for {
		select {
		case event, ok := <-s.asr.Events():
			if !ok {
				s.mu.Lock()
				if s.finalText == "" {
					s.finalText = s.transcript
				}
				s.mu.Unlock()
				closeOnce(s.finalCh)
				return
			}
			text := strings.TrimSpace(event.Text)
			if text == "" {
				if event.Type == "final" {
					closeOnce(s.finalCh)
				}
				continue
			}
			s.mu.Lock()
			s.transcript = mergeTranscript(s.transcript, text)
			s.revision++
			if event.Type == "final" {
				s.finalText = s.transcript
			}
			revision := s.revision
			transcript := s.transcript
			s.mu.Unlock()
			_ = s.publish(ctx, contracts.EventVoiceTranscriptUpdated, map[string]any{
				"voice_session_id": s.config.SessionID,
				"revision":         revision,
				"text":             composeVoiceText(s.config.ManualPrefix, transcript),
				"is_final":         event.Type == "final",
			})
			if event.Type == "final" {
				closeOnce(s.finalCh)
			}
		case <-ctx.Done():
			return
		}
	}
}

func (s *VoiceInputSession) fail(ctx context.Context, err error) (string, error) {
	s.mu.Lock()
	s.state = "failed"
	s.finalText = s.transcript
	text := s.finalText
	s.mu.Unlock()
	_ = s.publish(ctx, contracts.EventVoiceInputFailed, map[string]any{
		"voice_session_id": s.config.SessionID,
		"text":             composeVoiceText(s.config.ManualPrefix, text),
		"error":            err.Error(),
	})
	return text, err
}

func (s *VoiceInputSession) publish(ctx context.Context, typ contracts.EventType, payload any) error {
	if s.sink == nil {
		return nil
	}
	return s.sink(ctx, contracts.Event{
		ID: telemetry.NewEventID(), CorrelationID: s.config.CorrelationID,
		Type: typ, ConversationID: s.config.ConversationID, Payload: payload,
		CreatedAt: time.Now().UTC(),
	})
}

func closeOnce(ch chan struct{}) {
	select {
	case <-ch:
	default:
		close(ch)
	}
}

func mergeTranscript(current, incoming string) string {
	current = strings.TrimSpace(current)
	incoming = strings.TrimSpace(incoming)
	if current == "" {
		return incoming
	}
	if incoming == "" || incoming == current {
		return current
	}
	if strings.HasPrefix(incoming, current) {
		return incoming
	}
	if strings.HasPrefix(current, incoming) {
		return current
	}
	currentRunes := []rune(current)
	incomingRunes := []rune(incoming)
	maxOverlap := len(currentRunes)
	if len(incomingRunes) < maxOverlap {
		maxOverlap = len(incomingRunes)
	}
	for overlap := maxOverlap; overlap > 0; overlap-- {
		if string(currentRunes[len(currentRunes)-overlap:]) == string(incomingRunes[:overlap]) {
			return string(currentRunes) + string(incomingRunes[overlap:])
		}
	}
	separator := ""
	if needsWordSeparator(current, incoming) {
		separator = " "
	}
	return current + separator + incoming
}

func needsWordSeparator(current, incoming string) bool {
	if current == "" || incoming == "" {
		return false
	}
	left, _ := utf8.DecodeLastRuneInString(current)
	right, _ := utf8.DecodeRuneInString(incoming)
	return (left <= 127 && right <= 127) && (left == ' ' || right == ' ' || (left >= 'A' && left <= 'z') || (right >= 'A' && right <= 'z'))
}

func composeVoiceText(prefix, transcript string) string {
	prefix = strings.TrimRight(prefix, " \t\n")
	transcript = strings.TrimSpace(transcript)
	if prefix == "" {
		return transcript
	}
	if transcript == "" {
		return prefix
	}
	return prefix + " " + transcript
}
