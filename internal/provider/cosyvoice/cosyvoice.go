package cosyvoice

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/provider/audio"
)

// Config 表示 CosyVoice 客户端配置。
type Config struct {
	// URL 是 CosyVoice 语音合成服务地址。
	URL string
	// OutputCodec 是期望输出给客户端的音频格式。
	OutputCodec string
}

// Client 是 CosyVoice 语音合成服务适配器。
type Client struct {
	cfg        Config
	httpClient *http.Client
}

// New 创建 CosyVoice 客户端。
func New(cfg Config) *Client {
	cfg.URL = strings.TrimRight(strings.TrimSpace(cfg.URL), "/")
	return &Client{cfg: cfg, httpClient: &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport)}}
}

// ID is the stable runtime capability identifier used by the page-managed
// capability registry.
func (c *Client) ID() string { return "cosyvoice" }

// Synthesize 调用 CosyVoice 流式接口将文本合成为音频。
func (c *Client) Synthesize(ctx context.Context, req provider.TTSRequest) ([]provider.TTSEvent, error) {
	stream, err := c.newStream(req)
	if err != nil {
		return nil, err
	}
	result := make(chan error, 1)
	go func() {
		if err := stream.WriteText(ctx, provider.TextChunk{Sequence: 1, Text: req.Text}); err != nil {
			close(stream.events)
			result <- err
			return
		}
		result <- stream.EndInput(ctx)
	}()
	var events []provider.TTSEvent
	for event := range stream.Events() {
		if len(event.Audio) > 0 {
			events = append(events, event)
		}
	}
	return events, <-result
}

// StartStream 创建 CosyVoice 流式语音合成会话。
func (c *Client) StartStream(_ context.Context, req provider.TTSRequest) (provider.TTSStream, error) {
	return c.newStream(req)
}

func (c *Client) newStream(req provider.TTSRequest) (*ttsStream, error) {
	outputCodec, err := audio.NormalizeCodec(c.cfg.OutputCodec)
	if err != nil {
		return nil, fmt.Errorf("normalize cosyvoice output codec: %w", err)
	}
	if audio.RequiresTranscoding(outputCodec) {
		return nil, fmt.Errorf("cosyvoice output codec %q requires an encoder that is not implemented", outputCodec)
	}
	if c.cfg.URL == "" {
		return nil, errors.New("cosyvoice url is required")
	}
	if _, err := url.ParseRequestURI(c.cfg.URL); err != nil {
		return nil, fmt.Errorf("cosyvoice url is invalid: %w", err)
	}
	return &ttsStream{client: c, voice: req.Voice, events: make(chan provider.TTSEvent, 16), nextSequence: 1}, nil
}

type ttsStream struct {
	client       *Client
	voice        string
	events       chan provider.TTSEvent
	nextSequence int
}

func (s *ttsStream) WriteText(ctx context.Context, text provider.TextChunk) error {
	if strings.TrimSpace(text.Text) == "" {
		return errors.New("cosyvoice text is required")
	}

	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(synthesizeRequest{
		Text:   text.Text,
		Lang:   "zh",
		Voice:  s.voice,
		Format: "pcm_s16le",
		Stream: true,
	}); err != nil {
		return fmt.Errorf("encode cosyvoice request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, s.client.cfg.URL+"/v1/synthesize/stream", &buf)
	if err != nil {
		return fmt.Errorf("create cosyvoice request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := s.client.httpClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("post cosyvoice request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024))
		if len(bytes.TrimSpace(body)) > 0 {
			return fmt.Errorf("cosyvoice request failed with status %s: %s", resp.Status, strings.TrimSpace(string(body)))
		}
		return fmt.Errorf("cosyvoice request failed with status %s", resp.Status)
	}

	return parseStreamToChannel(ctx, resp.Body, s.events, &s.nextSequence)
}

func (s *ttsStream) EndInput(ctx context.Context) error {
	defer close(s.events)
	select {
	case s.events <- provider.TTSEvent{Done: true}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *ttsStream) Events() <-chan provider.TTSEvent {
	return s.events
}

func (s *ttsStream) Close(ctx context.Context) error {
	return nil
}

type synthesizeRequest struct {
	Text   string `json:"text"`
	Lang   string `json:"lang"`
	Voice  string `json:"voice"`
	Format string `json:"format"`
	Stream bool   `json:"stream"`
}

type streamFrame struct {
	Codec      string `json:"codec"`
	SampleRate int    `json:"sample_rate"`
	Channels   int    `json:"channels"`
	Audio64    string `json:"audio_b64"`
	Done       bool   `json:"done"`
}

func parseStreamToChannel(ctx context.Context, body io.Reader, out chan<- provider.TTSEvent, sequence *int) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		var frame streamFrame
		if err := json.Unmarshal(line, &frame); err != nil {
			return fmt.Errorf("decode cosyvoice stream: %w", err)
		}
		if frame.Audio64 != "" {
			codec, err := audio.NormalizeCodec(frame.Codec)
			if err != nil {
				return fmt.Errorf("normalize cosyvoice frame codec: %w", err)
			}
			if codec != audio.CodecPCM {
				return fmt.Errorf("unsupported cosyvoice frame codec %q", frame.Codec)
			}
			chunk, err := base64.StdEncoding.DecodeString(frame.Audio64)
			if err != nil {
				return fmt.Errorf("decode cosyvoice audio: %w", err)
			}
			event := provider.TTSEvent{
				Sequence:   *sequence,
				Codec:      string(audio.CodecPCM),
				SampleRate: frame.SampleRate,
				Channels:   frame.Channels,
				Audio:      chunk,
			}
			select {
			case out <- event:
				*sequence++
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if frame.Done {
			return nil
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read cosyvoice stream: %w", err)
	}
	return errors.New("cosyvoice stream missing done")
}
