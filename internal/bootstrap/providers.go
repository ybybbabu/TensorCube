package bootstrap

import (
	"voice-agent-system/internal/config"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/provider/remote"
)

// buildDefaultLLM wires the startup LLM. The startup model speaks the same
// protocols as UI-managed providers (openai-chat / openai-responses /
// anthropic). No vendor-specific code: an unconfigured or partially
// configured model keeps the process alive and only fails when a turn
// actually needs the default model.
func buildDefaultLLM(cfg config.Config) (provider.LLM, error) {
	var llm provider.LLM
	llmCfg := cfg.LLM.EffectiveLLM()
	if llmCfg.BaseURL != "" && llmCfg.Model != "" {
		client, err := remote.New(provider.LLMProviderConfig{
			Protocol:        llmCfg.Protocol,
			BaseURL:         llmCfg.BaseURL,
			APIKey:          llmCfg.APIKey,
			Model:           llmCfg.Model,
			ReasoningEffort: llmCfg.ReasoningEffort,
			MaxOutputTokens: llmCfg.MaxOutputTokens,
		})
		if err != nil {
			return nil, err
		}
		llm = client
	}
	return llm, nil
}
