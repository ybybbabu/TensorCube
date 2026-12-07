package bootstrap

import (
	"testing"

	"voice-agent-system/internal/config"
	"voice-agent-system/internal/provider/remote"
)

func TestBuildDefaultLLM(t *testing.T) {
	for _, cfg := range []config.LLMConfig{
		{Protocol: "openai-chat", BaseURL: "https://api.openai.com/v1", Model: "gpt-x"},
		{Protocol: "anthropic", BaseURL: "https://api.anthropic.com", Model: "claude-x"},
		{Provider: "aliyun", Aliyun: config.LegacyAliyunConfig{APIKey: "secret", Model: "qwen-plus"}},
		{Provider: "ollama", Ollama: config.LegacyOllamaConfig{Model: "qwen2.5:7b"}},
	} {
		llm, err := buildDefaultLLM(config.Config{LLM: cfg})
		if _, ok := llm.(*remote.Client); err != nil || !ok {
			t.Fatalf("buildDefaultLLM = %T, %v", llm, err)
		}
	}
	llm, err := buildDefaultLLM(config.Config{})
	if llm != nil || err != nil {
		t.Fatalf("empty model config = %T, %v", llm, err)
	}
}
