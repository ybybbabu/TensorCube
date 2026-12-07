package funasr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"nhooyr.io/websocket"

	"voice-agent-system/internal/provider"
)

// Config 表示 FunASR WebSocket 客户端配置。
type Config struct {
	// URL 是 FunASR WebSocket 服务地址。
	URL string
	// FinalTimeout 是等待最终识别结果的超时时间。
	FinalTimeout time.Duration
}

// Client 是 FunASR 语音识别服务适配器。
type Client struct {
	cfg Config
}

// New 创建 FunASR 客户端。
func New(cfg Config) *Client {
	return &Client{cfg: cfg}
}

// ID is the stable runtime capability identifier used by the page-managed
// capability registry.
func (c *Client) ID() string { return "funasr" }

// Transcribe 通过 FunASR WebSocket 协议识别音频流。
func (c *Client) Transcribe(ctx context.Context, audio provider.AudioStream) ([]provider.ASREvent, error) {
	session, err := c.StartSession(ctx, audio)
	if err != nil {
		return nil, err
	}
	defer session.Close(ctx)
	for i, chunk := range audio.Chunks {
		if err := session.WriteAudio(ctx, provider.AudioChunk{Sequence: i + 1, Codec: audio.Codec, SampleRate: audio.SampleRate, Channels: audio.Channels, Data: chunk}); err != nil {
			return nil, err
		}
	}
	if err := session.EndInput(ctx); err != nil {
		return nil, err
	}
	timer := time.NewTimer(c.finalTimeout())
	defer timer.Stop()
	var events []provider.ASREvent
	for {
		select {
		case event, ok := <-session.Events():
			if !ok {
				if errProvider, ok := session.(interface{ Err() error }); ok {
					if err := errProvider.Err(); err != nil {
						return nil, err
					}
				}
				return nil, errors.New("funasr transcript missing final result")
			}
			events = append(events, event)
			if event.Type == "final" {
				return events, nil
			}
		case <-timer.C:
			return nil, errors.New("funasr transcript missing final result: timeout waiting for final transcript")
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// StartSession 创建 FunASR 实时识别会话。
func (c *Client) StartSession(ctx context.Context, audio provider.AudioStream) (provider.ASRSession, error) {
	if c.cfg.URL == "" {
		return nil, errors.New("funasr url is required")
	}

	header := http.Header{}
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(header))
	conn, _, err := websocket.Dial(ctx, c.cfg.URL, &websocket.DialOptions{HTTPClient: http.DefaultClient, HTTPHeader: header})
	if err != nil {
		return nil, fmt.Errorf("dial funasr: %w", err)
	}

	session := &Session{
		conn:   conn,
		events: make(chan provider.ASREvent, 16),
		errs:   make(chan error, 1),
		done:   make(chan struct{}),
	}
	if err := session.writeJSON(ctx, startConfig(audio)); err != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, err
	}
	go session.readLoop(ctx)
	return session, nil
}

// Session 表示一次 FunASR WebSocket 识别会话。
type Session struct {
	conn   *websocket.Conn
	events chan provider.ASREvent
	errs   chan error
	done   chan struct{}
}

// WriteAudio 将音频分片立即写入 FunASR。
func (s *Session) WriteAudio(ctx context.Context, chunk provider.AudioChunk) error {
	if err := s.write(ctx, websocket.MessageBinary, chunk.Data, "write funasr audio"); err != nil {
		return err
	}
	select {
	case <-s.done:
		if err := s.Err(); err != nil {
			return err
		}
		return errors.New("funasr session closed")
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Millisecond):
		return nil
	}
}

// EndInput 通知 FunASR 音频输入结束。
func (s *Session) EndInput(ctx context.Context) error {
	return s.writeJSON(ctx, map[string]bool{"is_speaking": false})
}

// Events 返回 FunASR 实时识别事件。
func (s *Session) Events() <-chan provider.ASREvent {
	return s.events
}

// Close 关闭 FunASR 会话。
func (s *Session) Close(ctx context.Context) error {
	err := s.conn.Close(websocket.StatusNormalClosure, "")
	select {
	case <-s.done:
	case <-ctx.Done():
		return ctx.Err()
	}
	return err
}

func (s *Session) readLoop(ctx context.Context) {
	defer close(s.done)
	defer close(s.events)
	for {
		typ, data, err := s.conn.Read(ctx)
		if err != nil {
			s.publishError(fmt.Errorf("read funasr transcript: %w", err))
			return
		}
		if typ != websocket.MessageText {
			s.publishError(fmt.Errorf("read funasr transcript: unexpected message type %v", typ))
			return
		}
		var reply transcriptReply
		if err := json.Unmarshal(data, &reply); err != nil {
			s.publishError(fmt.Errorf("decode funasr transcript: %w", err))
			return
		}
		eventType := "partial"
		if reply.IsFinal {
			eventType = "final"
		}
		s.events <- provider.ASREvent{Type: eventType, Text: reply.Text}
		if reply.IsFinal {
			return
		}
	}
}

// Err 返回 FunASR 会话读取过程中捕获到的错误。
func (s *Session) Err() error {
	select {
	case err := <-s.errs:
		return err
	default:
		return nil
	}
}

func (s *Session) publishError(err error) {
	select {
	case s.errs <- err:
	default:
	}
}

func (s *Session) writeJSON(ctx context.Context, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode funasr message: %w", err)
	}
	return s.write(ctx, websocket.MessageText, data, "write funasr message")
}

func (s *Session) write(ctx context.Context, typ websocket.MessageType, data []byte, label string) error {
	select {
	case <-s.done:
		return errors.New("funasr session closed")
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	if err := s.conn.Write(ctx, typ, data); err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	return nil
}

type transcriptReply struct {
	Text    string `json:"text"`
	IsFinal bool   `json:"is_final"`
}

func (c *Client) finalTimeout() time.Duration {
	if c.cfg.FinalTimeout > 0 {
		return c.cfg.FinalTimeout
	}
	return 10 * time.Second
}

func startConfig(audio provider.AudioStream) map[string]any {
	sampleRate := audio.SampleRate
	if sampleRate == 0 {
		sampleRate = 16000
	}

	return map[string]any{
		"mode":           "online",
		"chunk_size":     []int{5, 10, 5},
		"chunk_interval": 10,
		"is_speaking":    true,
		"audio_fs":       sampleRate,
	}
}
