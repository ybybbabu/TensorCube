package speech

import (
	"context"
	"errors"

	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/platform/telemetry"
	"voice-agent-system/internal/provider"

	"go.opentelemetry.io/otel/attribute"
)

func (s *Service) runASR(ctx context.Context, input RunTurnInput) ([]provider.ASREvent, string, error) {
	asrCtx, asrSpan := telemetry.Tracer("voice-agent-system/internal/speech").Start(ctx, "asr.transcribe")
	asrSpan.SetAttributes(attribute.String("audio.codec", input.Codec))
	asrEvents, err := s.asr.Transcribe(asrCtx, provider.AudioStream{
		Codec:      input.Codec,
		SampleRate: input.SampleRate,
		Channels:   input.Channels,
		Chunks:     input.AudioChunks,
	})
	asrSpan.End()
	if err != nil {
		return nil, "", err
	}
	finalTranscript := ""
	for _, asrEvent := range asrEvents {
		if asrEvent.Type == "final" {
			finalTranscript = asrEvent.Text
		}
	}
	if finalTranscript == "" {
		return asrEvents, "", errors.New("missing final transcript")
	}
	return asrEvents, finalTranscript, nil
}

func (s *Service) runLLM(ctx context.Context, agent conversation.Agent, prompt string, history []string, messages []provider.Message) ([]provider.LLMEvent, string, error) {
	if s.llm == nil {
		// The startup model is optional: the process runs without llm.base_url
		// configured, so fail this batch turn instead of panicking.
		return nil, "", errors.New("llm: no startup model is configured (llm.base_url / llm.model)")
	}
	llmCtx, llmSpan := telemetry.Tracer("voice-agent-system/internal/speech").Start(ctx, "llm.generate")
	llmSpan.SetAttributes(attribute.String("agent.id", agent.ID))
	llmEvents, err := s.llm.Generate(llmCtx, provider.LLMRequest{SystemPrompt: agent.SystemPrompt, Prompt: prompt, History: history, Messages: messages})
	llmSpan.End()
	if err != nil {
		return nil, "", err
	}
	assistantText := ""
	for _, llmEvent := range llmEvents {
		assistantText += llmEvent.Delta
	}
	return llmEvents, assistantText, nil
}

func (s *Service) runTTS(ctx context.Context, agent conversation.Agent, text string) ([]provider.TTSEvent, error) {
	ttsCtx, ttsSpan := telemetry.Tracer("voice-agent-system/internal/speech").Start(ctx, "tts.synthesize")
	ttsSpan.SetAttributes(attribute.String("agent.id", agent.ID))
	ttsEvents, err := s.tts.Synthesize(ttsCtx, provider.TTSRequest{Text: text, Voice: voiceName(agent.VoiceConfig)})
	ttsSpan.End()
	if err != nil {
		return nil, err
	}
	return ttsEvents, nil
}
