package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadFileScansYAMLAndEnvironmentIntoConfig(t *testing.T) {
	t.Setenv("LLM_ALIYUN_API_KEY", "env-key")
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeConfigFile(t, path, `
http:
  addr: ":9090"
  cors_origins:
    - "http://localhost:5173"
database:
  driver: "sqlite"
  url: "file:test.db"
auth:
  jwt_secret: "yaml-secret"
asr:
  provider: "funasr"
  funasr:
    ws_url: "ws://127.0.0.1:10095"
llm:
  provider: "aliyun"
  request_timeout: "4h"
  aliyun:
    api_key: "yaml-key"
    base_url: "https://dashscope.aliyuncs.com/compatible-mode/v1"
    model: "qwen-plus"
  ollama:
    base_url: "http://127.0.0.1:11434"
    model: "qwen2.5:7b"
tts:
  provider: "cosyvoice"
  cosyvoice:
    url: "http://127.0.0.1:9233"
    output_codec: "pcm"
agent:
  max_steps: 12
  turn_timeout: "2d"
  sandbox:
    enabled: true
    backend: "srt"
    mode: "workspace"
    network: "none"
    runner: "desktop/sandbox-runner.cjs"
    node: "node"
    fail_closed: true
usage_stats:
  enabled: true
  endpoint: "https://analytics.example.com/events"
  timeout: "5s"
  trust_proxy_headers: true
`)

	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	if cfg.HTTP.Addr != ":9090" {
		t.Fatalf("http addr = %q, want :9090", cfg.HTTP.Addr)
	}
	if cfg.HTTP.CORSOrigins[0] != "http://localhost:5173" {
		t.Fatalf("cors origins = %#v", cfg.HTTP.CORSOrigins)
	}
	if cfg.Database.URL != "file:test.db" {
		t.Fatalf("database url = %q, want file:test.db", cfg.Database.URL)
	}
	if cfg.Auth.JWTSecret != "yaml-secret" {
		t.Fatalf("jwt secret = %q, want yaml-secret", cfg.Auth.JWTSecret)
	}
	if cfg.LLM.Aliyun.APIKey != "env-key" {
		t.Fatalf("aliyun key = %q, want env override", cfg.LLM.Aliyun.APIKey)
	}
	if cfg.LLM.RequestTimeout != 4*time.Hour {
		t.Fatalf("llm request timeout = %s, want 4h", cfg.LLM.RequestTimeout)
	}
	if cfg.Agent.MaxSteps != 12 {
		t.Fatalf("agent max steps = %d, want 12", cfg.Agent.MaxSteps)
	}
	if time.Duration(cfg.Agent.TurnTimeout) != 2*24*time.Hour {
		t.Fatalf("agent turn timeout = %s, want 48h", time.Duration(cfg.Agent.TurnTimeout))
	}
	if !cfg.Agent.Sandbox.Enabled || cfg.Agent.Sandbox.Backend != "srt" || cfg.Agent.Sandbox.Mode != "workspace" || cfg.Agent.Sandbox.Network != "none" || !cfg.Agent.Sandbox.FailClosed {
		t.Fatalf("sandbox config = %#v", cfg.Agent.Sandbox)
	}
	if !cfg.UsageStats.Enabled || cfg.UsageStats.Endpoint == "" || cfg.UsageStats.Timeout != 5*time.Second || !cfg.UsageStats.TrustProxyHeaders {
		t.Fatalf("usage stats config = %#v", cfg.UsageStats)
	}
}

func TestParseFlexibleDurationSupportsSecondsMinutesHoursAndDays(t *testing.T) {
	tests := []struct {
		input string
		want  time.Duration
	}{
		{input: "5s", want: 5 * time.Second},
		{input: "3m", want: 3 * time.Minute},
		{input: "2h", want: 2 * time.Hour},
		{input: "1d", want: 24 * time.Hour},
		{input: "1.5d", want: 36 * time.Hour},
	}
	for _, test := range tests {
		got, err := ParseFlexibleDuration(test.input)
		if err != nil {
			t.Errorf("ParseFlexibleDuration(%q): %v", test.input, err)
			continue
		}
		if got != test.want {
			t.Errorf("ParseFlexibleDuration(%q) = %s, want %s", test.input, got, test.want)
		}
	}
}

func TestParseFlexibleDurationRejectsInvalidValues(t *testing.T) {
	for _, input := range []string{"", "10x", "d", "1day"} {
		if _, err := ParseFlexibleDuration(input); err == nil {
			t.Errorf("ParseFlexibleDuration(%q) succeeded, want error", input)
		}
	}
}

func TestLoadFileAcceptsDisabledLLMRequestTimeout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeConfigFile(t, path, `
http:
  addr: ":8080"
database:
  driver: "sqlite"
  url: "file:voice_agent.db"
auth:
  jwt_secret: "dev-secret-change-me"
asr:
  provider: "funasr"
llm:
  provider: "ollama"
  request_timeout: "0s"
tts:
  provider: "cosyvoice"
`)

	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.LLM.RequestTimeout != 0 {
		t.Fatalf("llm request timeout = %s, want 0s", cfg.LLM.RequestTimeout)
	}
}

func TestLoadFileAcceptsDisabledAuthenticationWithDefaultUser(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeConfigFile(t, path, `
http:
  addr: ":8080"
database:
  driver: "sqlite"
  url: "file:voice_agent.db"
auth:
  enabled: false
  default_user_id: "desktop-local"
  jwt_secret: "dev-secret-change-me"
asr:
  provider: "funasr"
llm:
  provider: "ollama"
tts:
  provider: "cosyvoice"
`)

	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Auth.Enabled {
		t.Fatal("auth enabled = true, want false")
	}
	if cfg.Auth.DefaultUserID != "desktop-local" {
		t.Fatalf("default user id = %q, want desktop-local", cfg.Auth.DefaultUserID)
	}
}

func TestWatchFileReloadsConfigOnChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeConfigFile(t, path, minimalConfigYAML(":8080"))
	updates := make(chan Config, 1)

	watcher, err := WatchFile(path, func(cfg Config) {
		select {
		case updates <- cfg:
		default:
		}
	})
	if err != nil {
		t.Fatalf("watch config: %v", err)
	}
	defer watcher.Close()

	writeConfigFile(t, path, minimalConfigYAML(":9090"))

	select {
	case cfg := <-updates:
		if cfg.HTTP.Addr != ":9090" {
			t.Fatalf("watched http addr = %q, want :9090", cfg.HTTP.Addr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for config watch update")
	}
}

func writeConfigFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config file: %v", err)
	}
}

func minimalConfigYAML(addr string) string {
	return `
http:
  addr: "` + addr + `"
database:
  driver: "sqlite"
  url: "file:voice_agent.db"
auth:
  jwt_secret: "dev-secret-change-me"
asr:
  provider: "funasr"
llm:
  provider: "ollama"
tts:
  provider: "cosyvoice"
`
}
