package config

import "testing"

func TestEffectiveLLMResolvesProtocolsAndLegacyFallbacks(t *testing.T) {
	cases := []struct {
		name string
		in   LLMConfig
		want LLMConfig
	}{
		{
			name: "modern protocol config passes through",
			in:   LLMConfig{Protocol: "OpenAI-Responses ", BaseURL: "https://api.example.com/v1", APIKey: "k", Model: "m"},
			want: LLMConfig{Protocol: "openai-responses", BaseURL: "https://api.example.com/v1", APIKey: "k", Model: "m"},
		},
		{
			name: "legacy aliyun maps to openai-chat with defaults",
			in:   LLMConfig{Provider: "aliyun", Aliyun: LegacyAliyunConfig{APIKey: "k", Model: "qwen-plus"}},
			want: LLMConfig{Protocol: "openai-chat", BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", APIKey: "k", Model: "qwen-plus"},
		},
		{
			name: "legacy ollama maps to its compatible endpoint",
			in:   LLMConfig{Provider: "ollama", Ollama: LegacyOllamaConfig{Model: "qwen2.5:7b"}},
			want: LLMConfig{Protocol: "openai-chat", BaseURL: "http://127.0.0.1:11434/v1", Model: "qwen2.5:7b"},
		},
		{
			name: "empty config defaults to openai-chat without endpoint",
			in:   LLMConfig{},
			want: LLMConfig{Protocol: "openai-chat"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.in.EffectiveLLM()
			if got.Protocol != tc.want.Protocol || got.BaseURL != tc.want.BaseURL || got.APIKey != tc.want.APIKey || got.Model != tc.want.Model {
				t.Fatalf("EffectiveLLM() = %+v, want %+v", got, tc.want)
			}
		})
	}
}
