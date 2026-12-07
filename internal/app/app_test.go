package app

import (
	"context"
	"testing"
	"time"

	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
)

func TestNewWithDependenciesUsesInjectedServices(t *testing.T) {
	users := auth.NewMemoryUserStore()
	repo := conversation.NewMemoryRepository()
	a := NewWithDependencies(users, repo, []byte("configured-secret"), fakeASR{}, fakeLLM{}, fakeTTS{})

	if a.Auth == nil {
		t.Fatal("expected auth service")
	}
	if a.Conversations == nil {
		t.Fatal("expected conversation service")
	}
	if a.Speech == nil {
		t.Fatal("expected speech service")
	}
	if a.Repo != repo {
		t.Fatal("expected injected repository")
	}

	ctx := context.Background()
	if _, err := a.Conversations.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Coach", SystemPrompt: "Be brief."}); err != nil {
		t.Fatalf("create agent: %v", err)
	}
	if _, err := a.Auth.Register(ctx, "person@example.com", "password-123456"); err != nil {
		t.Fatalf("register: %v", err)
	}
	tokens, err := a.Auth.Login(ctx, "person@example.com", "password-123456")
	if err != nil {
		t.Fatalf("login: %v", err)
	}

	testSecretVerifier := auth.NewService(auth.NewMemoryUserStore(), []byte("test-secret"), time.Hour)
	if _, err := testSecretVerifier.VerifyAccessToken(ctx, tokens.AccessToken); err == nil {
		t.Fatal("token verified with test-secret; want configured secret")
	}
	configuredSecretVerifier := auth.NewService(auth.NewMemoryUserStore(), []byte("configured-secret"), time.Hour)
	if _, err := configuredSecretVerifier.VerifyAccessToken(ctx, tokens.AccessToken); err != nil {
		t.Fatalf("token did not verify with configured secret: %v", err)
	}
}

type fakeASR struct{}

func (fakeASR) Transcribe(context.Context, provider.AudioStream) ([]provider.ASREvent, error) {
	return []provider.ASREvent{{Type: "final", Text: "hello"}}, nil
}

type fakeLLM struct{}

func (fakeLLM) Generate(context.Context, provider.LLMRequest) ([]provider.LLMEvent, error) {
	return []provider.LLMEvent{{Delta: "hi"}, {Done: true}}, nil
}

type fakeTTS struct{}

func (fakeTTS) Synthesize(context.Context, provider.TTSRequest) ([]provider.TTSEvent, error) {
	return []provider.TTSEvent{{Sequence: 1, Codec: "pcm", Audio: []byte{1}, Done: true}}, nil
}
