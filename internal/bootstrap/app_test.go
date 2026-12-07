package bootstrap

import (
	"context"
	"testing"
	"time"

	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/config"
	"voice-agent-system/internal/conversation"
)

func TestNewApplicationUsesConfigJWTSecretAndSQLiteRepository(t *testing.T) {
	cfg := config.Config{
		Database: config.DatabaseConfig{Driver: "sqlite", URL: "file:" + t.TempDir() + "/voice-agent.db"},
		Auth:     config.AuthConfig{JWTSecret: "configured-secret"},
		LLM:      config.LLMConfig{Provider: "ollama"},
	}
	application, err := NewApplication(cfg)
	if err != nil {
		t.Fatalf("new application: %v", err)
	}

	ctx := context.Background()
	if _, err := application.App.Conversations.CreateAgent(ctx, "user_1", conversation.CreateAgentInput{Name: "Coach", SystemPrompt: "Be brief."}); err != nil {
		t.Fatalf("create sqlite-backed agent: %v", err)
	}
	if _, err := application.App.Auth.Register(ctx, "person@example.com", "password-123456"); err != nil {
		t.Fatalf("register: %v", err)
	}
	tokens, err := application.App.Auth.Login(ctx, "person@example.com", "password-123456")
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

	if err := application.Close(); err != nil {
		t.Fatalf("close application: %v", err)
	}
	reopened, err := NewApplication(cfg)
	if err != nil {
		t.Fatalf("reopen application: %v", err)
	}
	defer reopened.Close()
	if _, err := reopened.App.Auth.Login(ctx, "person@example.com", "password-123456"); err != nil {
		t.Fatalf("login after reopen: %v", err)
	}
}

func TestNewApplicationRejectsUnsupportedDBDriver(t *testing.T) {
	_, err := NewApplication(config.Config{
		Database: config.DatabaseConfig{Driver: "postgres", URL: "ignored"},
		Auth:     config.AuthConfig{JWTSecret: "secret"},
	})
	if err == nil {
		t.Fatal("expected unsupported DB driver error")
	}
}
