package capabilities

import (
	"context"
	"errors"
	"testing"

	"voice-agent-system/internal/provider"
)

type stubASR struct{ id string }

func (s stubASR) ID() string { return s.id }
func (s stubASR) StartSession(context.Context, provider.AudioStream) (provider.ASRSession, error) {
	return nil, nil
}

type stubTTS struct{ id string }

func (t stubTTS) ID() string { return t.id }
func (t stubTTS) StartStream(context.Context, provider.TTSRequest) (provider.TTSStream, error) {
	return nil, nil
}

func TestResolveASRRequiresRegistration(t *testing.T) {
	registry := NewRegistry()
	if _, err := registry.ResolveASR(""); !errors.Is(err, ErrASRNotConfigured) {
		t.Fatalf("empty registry must report ErrASRNotConfigured, got %v", err)
	}
	if _, err := registry.ResolveTTS(""); !errors.Is(err, ErrTTSNotConfigured) {
		t.Fatalf("empty registry must report ErrTTSNotConfigured, got %v", err)
	}
}

func TestResolveSoleProviderWithoutID(t *testing.T) {
	registry := NewRegistry()
	registry.RegisterASR(stubASR{id: "funasr"})
	resolved, err := registry.ResolveASR("")
	if err != nil || resolved.ID() != "funasr" {
		t.Fatalf("sole provider resolution failed: %v", err)
	}
}

func TestResolveExplicitIDAndUnknown(t *testing.T) {
	registry := NewRegistry()
	registry.RegisterASR(stubASR{id: "funasr"})
	registry.RegisterASR(stubASR{id: "other"})
	if _, err := registry.ResolveASR(""); err == nil {
		t.Fatal("multiple providers require an explicit id")
	}
	resolved, err := registry.ResolveASR("other")
	if err != nil || resolved.ID() != "other" {
		t.Fatalf("explicit resolution failed: %v", err)
	}
	if _, err := registry.ResolveASR("missing"); err == nil {
		t.Fatal("unknown id must fail")
	}
}
