package provider

import "context"

type batchASRSession struct {
	asr    ASR
	audio  AudioStream
	events chan ASREvent
	chunks [][]byte
}

// StreamingASRFromBatch 将旧批处理 ASR 包装成流式接口，便于迁移期逐步替换实现。
func StreamingASRFromBatch(asr ASR) StreamingASR {
	if streaming, ok := asr.(StreamingASR); ok {
		return streaming
	}
	return batchStreamingASR{asr: asr}
}

type batchStreamingASR struct {
	asr ASR
}

func (a batchStreamingASR) StartSession(ctx context.Context, audio AudioStream) (ASRSession, error) {
	return &batchASRSession{asr: a.asr, audio: audio, events: make(chan ASREvent, 16)}, nil
}

func (s *batchASRSession) WriteAudio(ctx context.Context, chunk AudioChunk) error {
	s.chunks = append(s.chunks, chunk.Data)
	return nil
}

func (s *batchASRSession) EndInput(ctx context.Context) error {
	s.audio.Chunks = append(s.audio.Chunks, s.chunks...)
	events, err := s.asr.Transcribe(ctx, s.audio)
	if err != nil {
		close(s.events)
		return err
	}
	for _, event := range events {
		s.events <- event
	}
	close(s.events)
	return nil
}

func (s *batchASRSession) Events() <-chan ASREvent {
	return s.events
}

func (s *batchASRSession) Close(ctx context.Context) error {
	return nil
}

// AgentRuntimeFromLLM 将旧 LLM 接口包装成 AgentRuntime，便于迁移期逐步替换实现。
func AgentRuntimeFromLLM(llm LLM) AgentRuntime {
	if runtime, ok := llm.(AgentRuntime); ok {
		return runtime
	}
	return batchAgentRuntime{llm: llm}
}

type batchAgentRuntime struct {
	llm LLM
}

func (r batchAgentRuntime) Run(ctx context.Context, req AgentRequest) (<-chan AgentEvent, error) {
	events, err := r.llm.Generate(ctx, LLMRequest{SystemPrompt: req.SystemPrompt, Prompt: req.Prompt, History: req.History, Messages: req.Messages, Images: req.Images, Tools: req.Tools})
	if err != nil {
		return nil, err
	}
	out := make(chan AgentEvent, len(events))
	for _, event := range events {
		out <- AgentEvent{Delta: event.Delta, Thought: event.Thought, Done: event.Done, ToolCall: event.ToolCall}
	}
	close(out)
	return out, nil
}

// StreamingTTSFromBatch 将旧批处理 TTS 包装成流式接口，便于迁移期逐步替换实现。
func StreamingTTSFromBatch(tts TTS) StreamingTTS {
	if streaming, ok := tts.(StreamingTTS); ok {
		return streaming
	}
	return batchStreamingTTS{tts: tts}
}

type batchStreamingTTS struct {
	tts TTS
}

func (t batchStreamingTTS) StartStream(ctx context.Context, req TTSRequest) (TTSStream, error) {
	return &batchTTSStream{tts: t.tts, req: req, events: make(chan TTSEvent, 16)}, nil
}

type batchTTSStream struct {
	tts    TTS
	req    TTSRequest
	events chan TTSEvent
}

func (s *batchTTSStream) WriteText(ctx context.Context, text TextChunk) error {
	req := s.req
	req.Text = text.Text
	events, err := s.tts.Synthesize(ctx, req)
	if err != nil {
		return err
	}
	for _, event := range events {
		// A batch response ends one segment. EndInput ends the whole stream.
		event.Done = false
		select {
		case s.events <- event:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (s *batchTTSStream) EndInput(ctx context.Context) error {
	defer close(s.events)
	select {
	case s.events <- TTSEvent{Done: true}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *batchTTSStream) Events() <-chan TTSEvent {
	return s.events
}

func (s *batchTTSStream) Close(ctx context.Context) error {
	return nil
}
