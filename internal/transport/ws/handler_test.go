package ws

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"nhooyr.io/websocket"

	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
)

func TestHandlerStreamsTurnEventsThroughTurnCompleted(t *testing.T) {
	a := newTestApp()
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()

	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws?token="+tokens.AccessToken, nil)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	command := map[string]any{
		"id":              "ws_cmd_1",
		"type":            "StartTurn",
		"conversation_id": "",
		"payload": map[string]any{
			"agent_id":   agent.ID,
			"audio_text": "hello over ws",
		},
	}
	writeCommand(t, ctx, conn, command)

	var sawUserMessage bool
	var sawTTSAudio bool
	for {
		event, binaryFrame := readEventMaybeBinary(t, ctx, conn)
		if binaryFrame != nil {
			if len(event.Binary) == 0 {
				t.Fatalf("binary frame without audio payload")
			}
			sawTTSAudio = true
			continue
		}
		if event.CorrelationID != "ws_cmd_1" {
			t.Fatalf("event correlation_id = %q, want ws_cmd_1", event.CorrelationID)
		}
		if event.ConversationID == "" {
			t.Fatalf("event missing conversation_id: %#v", event)
		}
		if event.Type == contracts.EventUserMessageCommitted {
			sawUserMessage = true
		}
		if event.Type == contracts.EventTTSChunk {
			// The boundary metadata arrives as a text event right before its
			// binary frame; the frame was already consumed above.
			sawTTSAudio = true
		}
		if event.Type == contracts.EventTurnCompleted {
			break
		}
	}
	if !sawUserMessage {
		t.Fatal("missing UserMessageCommitted event")
	}
	if !sawTTSAudio {
		t.Fatal("missing TTS audio binary frame")
	}
}

func TestHandlerDeliversImageAttachmentToModel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var data bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	if err := encoder.Encode(&data, image.NewRGBA(image.Rect(0, 0, 256, 256))); err != nil {
		t.Fatal(err)
	}
	want := provider.ImageInput{Name: "example.png", MimeType: "image/png", DataBase64: base64.StdEncoding.EncodeToString(data.Bytes())}
	model := &imageCapturingLLM{received: make(chan provider.ImageInput, 1)}
	a := app.NewWithDependencies(auth.NewMemoryUserStore(), conversation.NewMemoryRepository(), []byte("test-secret"), fakeASR{}, model, fakeTTS{})
	tokens, agent := createUserTokenAndAgent(t, ctx, a)
	server := httptest.NewServer(NewHandler(a))
	defer server.Close()
	conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer conn.Close(websocket.StatusNormalClosure, "")
	writeCommand(t, ctx, conn, map[string]any{
		"id": "image-cmd", "type": "StartTurn",
		"payload": map[string]any{
			"agent_id": agent.ID, "output_mode": "text", "images": []provider.ImageInput{want},
		},
	})
	conversationID := readUntilCompletedAndReturnConversationID(t, ctx, conn, "image-cmd")
	select {
	case got := <-model.received:
		if got != want {
			t.Fatal("model received a different image")
		}
	default:
		t.Fatal("model did not receive the image")
	}
	messages, err := a.Conversations.ListMessages(ctx, conversationID)
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range messages {
		if message.Kind == conversation.MessageKindUser {
			var metadata struct {
				Images []provider.ImageInput `json:"images"`
			}
			if err := json.Unmarshal([]byte(message.Metadata), &metadata); err != nil {
				t.Fatal(err)
			}
			if message.Text != "" || len(metadata.Images) != 1 || metadata.Images[0] != want {
				t.Fatal("user record did not preserve the image separately from its text")
			}
			return
		}
	}
	t.Fatal("missing persisted user message")
}

func TestHandlerVoiceInputOnlyUpdatesComposerUntilTextTurnStarts(t *testing.T) {
	a := newTestApp()
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)
	server := httptest.NewServer(NewHandler(a))
	defer server.Close()
	conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer conn.Close(websocket.StatusNormalClosure, "")

	writeCommand(t, ctx, conn, map[string]any{
		"id": "voice_start", "type": "StartVoiceInput", "conversation_id": "",
		"payload": map[string]any{
			"codec": "pcm", "encoding": "pcm_s16le", "sample_rate": 16000, "channels": 1,
			"manual_prefix": "请整理 ",
		},
	})
	var voiceSessionID string
	for voiceSessionID == "" {
		event := readEvent(t, ctx, conn)
		if event.Type != contracts.EventVoiceInputStarted {
			continue
		}
		payload, ok := event.Payload.(map[string]any)
		if !ok {
			t.Fatalf("voice start payload = %#v", event.Payload)
		}
		voiceSessionID, _ = payload["voice_session_id"].(string)
	}
	if voiceSessionID == "" {
		t.Fatal("missing voice session id")
	}
	writeBinaryAudioFrame(t, ctx, conn, 1, []byte("会议记录"))
	writeCommand(t, ctx, conn, map[string]any{
		"id": "voice_stop", "type": "StopVoiceInput",
		"payload": map[string]any{"voice_session_id": voiceSessionID, "last_sequence": 1, "reason": "user"},
	})
	var stopped contracts.Event
	for stopped.Type != contracts.EventVoiceInputStopped {
		stopped = readEvent(t, ctx, conn)
		if stopped.Type == contracts.EventTurnStarted || stopped.Type == contracts.EventUserMessageCommitted {
			t.Fatalf("voice input created a turn before send: %s", stopped.Type)
		}
	}
	if payload, ok := stopped.Payload.(map[string]any); !ok || payload["text"] != "请整理 会议记录" {
		t.Fatalf("voice stopped payload = %#v", stopped.Payload)
	}
	writeStartTurnCommand(t, ctx, conn, "text_after_voice", agent.ID, "请整理 会议记录")
	readUntilCompleted(t, ctx, conn, "text_after_voice")
}

func TestHandlerBroadcastsUserConversationEventsToEveryWebSocket(t *testing.T) {
	a := newTestApp()
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()
	first := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer first.Close(websocket.StatusNormalClosure, "")
	second := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer second.Close(websocket.StatusNormalClosure, "")

	writeStartTurnCommand(t, ctx, first, "broadcast_turn", agent.ID, "broadcast to every connection")

	var sawStarted bool
	for {
		event := readEvent(t, ctx, second)
		if event.ConversationID == "" {
			t.Fatalf("broadcast event missing conversation_id: %#v", event)
		}
		if event.Type == contracts.EventTurnStarted {
			sawStarted = true
		}
		if event.Type == contracts.EventTurnCompleted {
			break
		}
	}
	if !sawStarted {
		t.Fatal("second websocket did not receive TurnStarted")
	}
}

func TestHandlerPublishesTextDeltaBeforeLLMCompletes(t *testing.T) {
	llm := newControlledStreamingLLM()
	repo := conversation.NewMemoryRepository()
	a := app.NewWithDependencies(auth.NewMemoryUserStore(), repo, []byte("test-secret"), fakeASR{}, llm, fakeTTS{})
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()
	conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer conn.Close(websocket.StatusNormalClosure, "")

	writeStartTurnCommand(t, ctx, conn, "cmd_stream_text", agent.ID, "stream this")
	llm.events <- provider.AgentEvent{Delta: "first delta"}

	for {
		event := readEvent(t, ctx, conn)
		if event.Type == contracts.EventTurnCompleted {
			t.Fatal("turn completed before the first LLM delta reached the websocket")
		}
		if event.Type == contracts.EventLLMDelta {
			break
		}
	}
	select {
	case <-llm.done:
		t.Fatal("LLM completed before the first delta was delivered")
	default:
	}
}

func TestHandlerTextOutputCompletesWhenTTSIsUnavailable(t *testing.T) {
	a := app.NewWithDependencies(
		auth.NewMemoryUserStore(),
		conversation.NewMemoryRepository(),
		[]byte("test-secret"),
		fakeASR{},
		fakeLLM{},
		failingTTS{err: errors.New("tts unavailable")},
	)
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)
	server := httptest.NewServer(NewHandler(a))
	defer server.Close()
	conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer conn.Close(websocket.StatusNormalClosure, "")

	writeCommand(t, ctx, conn, map[string]any{
		"id":   "text_without_tts",
		"type": "StartTurn",
		"payload": map[string]any{
			"agent_id":      agent.ID,
			"audio_text":    "text only",
			"output_mode":   "text",
			"can_show_text": true,
		},
	})

	for {
		event := readEvent(t, ctx, conn)
		if event.Type == contracts.EventTurnFailed {
			t.Fatalf("unexpected failure: %#v", event)
		}
		if event.Type == contracts.EventTurnCompleted {
			return
		}
	}
}

func TestHandlerPropagatesOpenTelemetryTraceParentToEvents(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	a := newTestApp()
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()

	header := http.Header{}
	header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"?token="+tokens.AccessToken, &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	writeCommand(t, ctx, conn, map[string]any{
		"id":   "cmd_traceparent",
		"type": "StartTurn",
		"payload": map[string]any{
			"agent_id":   agent.ID,
			"audio_text": "hello traceparent",
		},
	})

	event := readEvent(t, ctx, conn)
	if event.TraceID != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Fatalf("event trace_id = %q, want propagated traceparent trace id", event.TraceID)
	}
}

func TestHandlerStreamsMultipleTurnsOnOneConnection(t *testing.T) {
	a := newTestApp()
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()

	conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer conn.Close(websocket.StatusNormalClosure, "")

	writeStartTurnCommand(t, ctx, conn, "ws_cmd_1", agent.ID, "first turn")
	readUntilCompleted(t, ctx, conn, "ws_cmd_1")

	writeStartTurnCommand(t, ctx, conn, "ws_cmd_2", agent.ID, "second turn")
	readUntilCompleted(t, ctx, conn, "ws_cmd_2")
}

func TestHandlerReusesConversationFromCommand(t *testing.T) {
	a := newTestApp()
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()

	conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer conn.Close(websocket.StatusNormalClosure, "")

	writeStartTurnCommand(t, ctx, conn, "ws_cmd_1", agent.ID, "first turn")
	conversationID := readUntilCompletedAndReturnConversationID(t, ctx, conn, "ws_cmd_1")

	writeCommand(t, ctx, conn, map[string]any{
		"id":              "ws_cmd_2",
		"type":            "StartTurn",
		"conversation_id": conversationID,
		"payload": map[string]any{
			"agent_id":   agent.ID,
			"audio_text": "second turn",
		},
	})
	reusedConversationID := readUntilCompletedAndReturnConversationID(t, ctx, conn, "ws_cmd_2")
	if reusedConversationID != conversationID {
		t.Fatalf("conversation id = %q, want reused %q", reusedConversationID, conversationID)
	}
}

func TestHandlerAcceptsAuthorizationHeaderToken(t *testing.T) {
	a := newTestApp()
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()

	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + tokens.AccessToken}},
	})
	if err != nil {
		t.Fatalf("dial websocket with authorization header: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	writeStartTurnCommand(t, ctx, conn, "header_token", agent.ID, "hello with header token")
	readUntilCompleted(t, ctx, conn, "header_token")
}

func TestHandlerAcceptsAccessTokenQueryToken(t *testing.T) {
	a := newTestApp()
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()

	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws?access_token="+url.QueryEscape(" "+tokens.AccessToken+" "), nil)
	if err != nil {
		t.Fatalf("dial websocket with access_token query: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	writeStartTurnCommand(t, ctx, conn, "access_token_query", agent.ID, "hello with access_token query")
	readUntilCompleted(t, ctx, conn, "access_token_query")
}

func TestAccessTokenFromRequestPrecedence(t *testing.T) {
	headerWins := httptest.NewRequest(http.MethodGet, "/ws?access_token=query-token&token=legacy-token", nil)
	headerWins.Header.Set("Authorization", "Bearer header-token")
	if got := accessTokenFromRequest(headerWins); got != "header-token" {
		t.Fatalf("token = %q, want header-token", got)
	}

	accessTokenWins := httptest.NewRequest(http.MethodGet, "/ws?access_token=query-token&token=legacy-token", nil)
	if got := accessTokenFromRequest(accessTokenWins); got != "query-token" {
		t.Fatalf("token = %q, want query-token", got)
	}
}

func TestHandlerAcceptsAppendAudioChunkAndCommitAudio(t *testing.T) {
	a := newTestApp()
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()

	conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer conn.Close(websocket.StatusNormalClosure, "")

	writeCommand(t, ctx, conn, map[string]any{
		"id":      "stream_cmd",
		"type":    "StartTurn",
		"turn_id": "client_turn_1",
		"payload": map[string]any{
			"agent_id":       agent.ID,
			"codec":          "pcm",
			"encoding":       "pcm_s16le",
			"sample_rate":    16000,
			"channels":       1,
			"can_play_audio": true,
			"can_show_text":  true,
		},
	})
	assertEventType(t, readEvent(t, ctx, conn), contracts.EventTurnStarted)
	writeBinaryAudioFrame(t, ctx, conn, 1, []byte("hello by chunk"))
	event := readEvent(t, ctx, conn)
	if event.Type != contracts.EventAudioAccepted {
		t.Fatalf("event type = %s, want %s", event.Type, contracts.EventAudioAccepted)
	}
	// Binary frames carry no command id; AudioAccepted correlates to the
	// StartTurn command that opened the audio turn.
	if event.CorrelationID != "stream_cmd" {
		t.Fatalf("event correlation_id = %q, want stream_cmd", event.CorrelationID)
	}
	if event.ConversationID == "" {
		t.Fatalf("event missing conversation_id: %#v", event)
	}
	payload, ok := event.Payload.(map[string]any)
	if !ok {
		t.Fatalf("AudioAccepted payload = %#v, want object", event.Payload)
	}
	if got, _ := payload["sequence"].(float64); got != 1 {
		t.Fatalf("AudioAccepted sequence = %v, want 1", payload["sequence"])
	}
	writeCommand(t, ctx, conn, map[string]any{
		"id":      "commit_cmd",
		"type":    "CommitAudio",
		"turn_id": "client_turn_1",
	})
	readUntilCompleted(t, ctx, conn, "stream_cmd")
}

func TestHandlerRejectsDuplicatePendingStartWithoutOverwritingChunks(t *testing.T) {
	a, repo := newCountingTestApp()
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()

	conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer conn.Close(websocket.StatusNormalClosure, "")

	writePendingStartTurnCommand(t, ctx, conn, "first_start", "client_turn_1", agent.ID)
	assertEventType(t, readEvent(t, ctx, conn), contracts.EventTurnStarted)
	writeAudioChunkCommand(t, ctx, conn, "chunk_cmd", "client_turn_1", "first chunk")
	event := readEvent(t, ctx, conn)
	if event.Type != contracts.EventAudioAccepted {
		t.Fatalf("event type = %s, want %s", event.Type, contracts.EventAudioAccepted)
	}

	writePendingStartTurnCommand(t, ctx, conn, "duplicate_start", "client_turn_1", agent.ID)
	assertTurnFailedWithMessage(t, readEvent(t, ctx, conn), "command", "pending turn already exists")
	if got := repo.createConversationCount(); got != 1 {
		t.Fatalf("created conversations = %d, want 1", got)
	}

	writeCommand(t, ctx, conn, map[string]any{
		"id":      "commit_cmd",
		"type":    "CommitAudio",
		"turn_id": "client_turn_1",
	})
	readUntilCompleted(t, ctx, conn, "first_start")
}

func TestHandlerKeepsPendingTurnAfterEmptyCommitForRetry(t *testing.T) {
	a := newTestApp()
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()

	conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer conn.Close(websocket.StatusNormalClosure, "")

	writePendingStartTurnCommand(t, ctx, conn, "stream_cmd", "client_turn_1", agent.ID)
	assertEventType(t, readEvent(t, ctx, conn), contracts.EventTurnStarted)
	writeCommand(t, ctx, conn, map[string]any{
		"id":      "empty_commit",
		"type":    "CommitAudio",
		"turn_id": "client_turn_1",
	})
	assertTurnFailedWithMessage(t, readEvent(t, ctx, conn), "asr", "missing audio chunks")

	writeAudioChunkCommand(t, ctx, conn, "chunk_cmd", "client_turn_1", "retry chunk")
	event := readEvent(t, ctx, conn)
	if event.Type != contracts.EventAudioAccepted {
		t.Fatalf("event type = %s, want %s", event.Type, contracts.EventAudioAccepted)
	}
	writeCommand(t, ctx, conn, map[string]any{
		"id":      "retry_commit",
		"type":    "CommitAudio",
		"turn_id": "client_turn_1",
	})
	readUntilCompleted(t, ctx, conn, "stream_cmd")
}

func TestHandlerReturnsTurnFailedWhenStreamingStartFails(t *testing.T) {
	repo := &failOnceGetConversationRepository{Repository: conversation.NewMemoryRepository(), err: errors.New("commit failed")}
	a := app.NewWithDependencies(auth.NewMemoryUserStore(), repo, []byte("test-secret"), fakeASR{}, fakeLLM{}, fakeTTS{})
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()

	conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer conn.Close(websocket.StatusNormalClosure, "")

	writePendingStartTurnCommand(t, ctx, conn, "stream_cmd", "client_turn_1", agent.ID)
	event := readEvent(t, ctx, conn)
	assertTurnFailedWithMessage(t, event, "turn", "commit failed")
}

func TestHandlerReturnsTurnFailedWhenStreamingASRStartFails(t *testing.T) {
	asr := &failOnceASR{err: errors.New("asr unavailable")}
	a := app.NewWithDependencies(auth.NewMemoryUserStore(), conversation.NewMemoryRepository(), []byte("test-secret"), asr, fakeLLM{}, fakeTTS{})
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()

	conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer conn.Close(websocket.StatusNormalClosure, "")

	writePendingStartTurnCommand(t, ctx, conn, "stream_cmd", "client_turn_1", agent.ID)
	event := readEvent(t, ctx, conn)
	assertEventType(t, event, contracts.EventTurnStarted)
	writeAudioChunkCommand(t, ctx, conn, "chunk_cmd", "client_turn_1", "retryable event chunk")
	event = readEvent(t, ctx, conn)
	assertEventType(t, event, contracts.EventAudioAccepted)
	writeCommand(t, ctx, conn, map[string]any{
		"id":      "commit_cmd",
		"type":    "CommitAudio",
		"turn_id": "client_turn_1",
	})
	event = readEvent(t, ctx, conn)
	assertTurnFailedWithMessage(t, event, "asr", "asr unavailable")
}

func TestHandlerDeletesPendingTurnAfterLateStageTurnFailedEvent(t *testing.T) {
	cases := []struct {
		name    string
		app     *app.App
		stage   string
		message string
	}{
		{
			name:    "llm",
			app:     app.NewWithDependencies(auth.NewMemoryUserStore(), conversation.NewMemoryRepository(), []byte("test-secret"), fakeASR{}, failingLLM{err: errors.New("llm unavailable")}, fakeTTS{}),
			stage:   "agent",
			message: "llm unavailable",
		},
		{
			name:    "tts",
			app:     app.NewWithDependencies(auth.NewMemoryUserStore(), conversation.NewMemoryRepository(), []byte("test-secret"), fakeASR{}, fakeLLM{}, failingTTS{err: errors.New("tts unavailable")}),
			stage:   "tts",
			message: "tts unavailable",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			tokens, agent := createUserTokenAndAgent(t, ctx, tc.app)

			server := httptest.NewServer(NewHandler(tc.app))
			defer server.Close()

			conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
			defer conn.Close(websocket.StatusNormalClosure, "")

			writePendingStartTurnCommand(t, ctx, conn, "stream_cmd", "client_turn_1", agent.ID)
			assertEventType(t, readEvent(t, ctx, conn), contracts.EventTurnStarted)
			writeAudioChunkCommand(t, ctx, conn, "chunk_cmd", "client_turn_1", "late stage failure chunk")
			event := readEvent(t, ctx, conn)
			if event.Type != contracts.EventAudioAccepted {
				t.Fatalf("event type = %s, want %s", event.Type, contracts.EventAudioAccepted)
			}

			writeCommand(t, ctx, conn, map[string]any{
				"id":      "commit_cmd",
				"type":    "CommitAudio",
				"turn_id": "client_turn_1",
			})
			readUntilTurnFailedWithRetryable(t, ctx, conn, "stream_cmd", tc.stage, tc.message, false)

			writeCommand(t, ctx, conn, map[string]any{
				"id":      "retry_commit",
				"type":    "CommitAudio",
				"turn_id": "client_turn_1",
			})
			assertTurnFailedWithMessage(t, readEvent(t, ctx, conn), "command", "missing pending turn")
		})
	}
}

func TestHasRetryableInputFailureDetectsOnlyPreMutationStages(t *testing.T) {
	cases := []struct {
		name   string
		events []contracts.Event
		want   bool
	}{
		{
			name: "typed retryable audio failure",
			events: []contracts.Event{{
				Type:    contracts.EventTurnFailed,
				Payload: contracts.TurnFailedPayload{Stage: "audio", Retryable: true},
			}},
			want: true,
		},
		{
			name: "map retryable asr failure",
			events: []contracts.Event{{
				Type:    contracts.EventTurnFailed,
				Payload: map[string]any{"stage": "asr", "retryable": true},
			}},
			want: true,
		},
		{
			name: "pointer retryable asr failure",
			events: []contracts.Event{{
				Type:    contracts.EventTurnFailed,
				Payload: &contracts.TurnFailedPayload{Stage: "asr", Retryable: true},
			}},
			want: true,
		},
		{
			name: "typed retryable llm failure",
			events: []contracts.Event{{
				Type:    contracts.EventTurnFailed,
				Payload: contracts.TurnFailedPayload{Stage: "llm", Retryable: true},
			}},
			want: false,
		},
		{
			name: "map retryable tts failure",
			events: []contracts.Event{{
				Type:    contracts.EventTurnFailed,
				Payload: map[string]any{"stage": "tts", "retryable": true},
			}},
			want: false,
		},
		{
			name: "retryable unknown stage",
			events: []contracts.Event{{
				Type:    contracts.EventTurnFailed,
				Payload: contracts.TurnFailedPayload{Stage: "other", Retryable: true},
			}},
			want: false,
		},
		{
			name: "non retryable turn failed",
			events: []contracts.Event{{
				Type:    contracts.EventTurnFailed,
				Payload: contracts.TurnFailedPayload{Stage: "asr", Retryable: false},
			}},
			want: false,
		},
		{
			name: "retryable field on another event",
			events: []contracts.Event{{
				Type:    contracts.EventTurnCompleted,
				Payload: map[string]any{"retryable": true},
			}},
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasRetryableInputFailure(tc.events); got != tc.want {
				t.Fatalf("hasRetryableInputFailure() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHandlerRejectsPendingStartsOverLimit(t *testing.T) {
	a, repo := newCountingTestApp()
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()

	conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer conn.Close(websocket.StatusNormalClosure, "")

	for i := 0; i < maxPendingTurns; i++ {
		writePendingStartTurnCommand(t, ctx, conn, fmt.Sprintf("stream_cmd_%d", i), fmt.Sprintf("client_turn_%d", i), agent.ID)
		assertEventType(t, readEvent(t, ctx, conn), contracts.EventTurnStarted)
	}
	writePendingStartTurnCommand(t, ctx, conn, "over_limit", "client_turn_over_limit", agent.ID)
	assertTurnFailedWithMessage(t, readEvent(t, ctx, conn), "command", "too many pending turns")
	if got := repo.createConversationCount(); got != maxPendingTurns {
		t.Fatalf("created conversations = %d, want %d", got, maxPendingTurns)
	}
}

func TestHandlerAcceptsSharedStartTurnCapabilityFields(t *testing.T) {
	a := newTestApp()
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()

	conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer conn.Close(websocket.StatusNormalClosure, "")

	writeCommand(t, ctx, conn, map[string]any{
		"id":   "ws_capabilities",
		"type": "StartTurn",
		"payload": map[string]any{
			"agent_id":       agent.ID,
			"audio_text":     "hello with capabilities",
			"codec":          "pcm",
			"encoding":       "pcm_s16le",
			"sample_rate":    16000,
			"channels":       1,
			"output_mode":    "audio_text",
			"can_play_audio": true,
			"can_show_text":  true,
			"duplex":         false,
		},
	})
	readUntilCompleted(t, ctx, conn, "ws_capabilities")
}

func TestHandlerRejectsMissingToken(t *testing.T) {
	server := httptest.NewServer(NewHandler(newTestApp()))
	defer server.Close()

	_, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(server.URL, "http")+"/ws", nil)
	if err == nil {
		t.Fatal("expected missing token dial to fail")
	}
}

func TestHandlerRejectsInvalidToken(t *testing.T) {
	server := httptest.NewServer(NewHandler(newTestApp()))
	defer server.Close()

	_, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(server.URL, "http")+"/ws?token=invalid", nil)
	if err == nil {
		t.Fatal("expected invalid token dial to fail")
	}
}

func TestHandlerSendsTurnFailedForMalformedCommand(t *testing.T) {
	a := newTestApp()
	ctx := context.Background()
	tokens, _ := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()

	conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer conn.Close(websocket.StatusNormalClosure, "")

	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":`)); err != nil {
		t.Fatalf("write malformed command: %v", err)
	}

	assertTurnFailed(t, readEvent(t, ctx, conn), "command")
}

func TestHandlerSendsTurnFailedForInvalidCommands(t *testing.T) {
	cases := []struct {
		name    string
		command string
		stage   string
	}{
		{
			name:    "unsupported command type",
			command: `{"id":"bad_cmd","type":"CreateAgent","payload":{"agent_id":"agent_1","audio_text":"hello"}}`,
			stage:   "command",
		},
		{
			name:    "missing agent id",
			command: `{"id":"bad_cmd","type":"StartTurn","payload":{"audio_text":"hello"}}`,
			stage:   "command",
		},
		{
			name:    "commit without pending turn",
			command: `{"id":"bad_cmd","type":"CommitAudio","turn_id":"missing_turn"}`,
			stage:   "command",
		},
		{
			name:    "unknown envelope field",
			command: `{"id":"bad_cmd","type":"StartTurn","unexpected":true,"payload":{"agent_id":"agent_1","audio_text":"hello"}}`,
			stage:   "command",
		},
		{
			name:    "unknown payload field",
			command: `{"id":"bad_cmd","type":"StartTurn","payload":{"agent_id":"agent_1","audio_text":"hello","unexpected":true}}`,
			stage:   "command",
		},
		{
			name:    "trailing envelope value",
			command: `{"id":"bad_cmd","type":"StartTurn","payload":{"agent_id":"agent_1","audio_text":"hello"}} {}`,
			stage:   "command",
		},
		{
			name:    "trailing payload value",
			command: `{"id":"bad_cmd","type":"StartTurn","payload":{"agent_id":"agent_1","audio_text":"hello"} {}}`,
			stage:   "command",
		},
		{
			name:    "nonexistent agent",
			command: `{"id":"bad_cmd","type":"StartTurn","payload":{"agent_id":"agent_missing","audio_text":"hello"}}`,
			stage:   "conversation",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			ctx := context.Background()
			tokens, _ := createUserTokenAndAgent(t, ctx, a)

			server := httptest.NewServer(NewHandler(a))
			defer server.Close()

			conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
			defer conn.Close(websocket.StatusNormalClosure, "")

			if err := conn.Write(ctx, websocket.MessageText, []byte(tc.command)); err != nil {
				t.Fatalf("write invalid command: %v", err)
			}
			assertTurnFailed(t, readEvent(t, ctx, conn), tc.stage)
		})
	}
}

func TestHandlerSendsTurnFailedForUnauthorizedAgent(t *testing.T) {
	a := newTestApp()
	ctx := context.Background()
	_, agent := createUserTokenAndAgent(t, ctx, a)
	otherTokens := createUserToken(t, ctx, a, "other@example.com")

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()

	conn := dialWS(t, ctx, server.URL, otherTokens.AccessToken)
	defer conn.Close(websocket.StatusNormalClosure, "")

	writeStartTurnCommand(t, ctx, conn, "unauthorized_agent", agent.ID, "hello")
	assertTurnFailed(t, readEvent(t, ctx, conn), "conversation")
}

func TestHandlerSendsTurnFailedForNonTextFrame(t *testing.T) {
	a := newTestApp()
	ctx := context.Background()
	tokens, _ := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewHandler(a))
	defer server.Close()

	conn := dialWS(t, ctx, server.URL, tokens.AccessToken)
	defer conn.Close(websocket.StatusNormalClosure, "")

	if err := conn.Write(ctx, websocket.MessageBinary, []byte(`{"type":"StartTurn"}`)); err != nil {
		t.Fatalf("write binary command: %v", err)
	}
	assertTurnFailed(t, readEvent(t, ctx, conn), "command")
}

func newTestApp() *app.App {
	repo := conversation.NewMemoryRepository()
	return app.NewWithDependencies(auth.NewMemoryUserStore(), repo, []byte("test-secret"), fakeASR{}, fakeLLM{}, fakeTTS{})
}

func newCountingTestApp() (*app.App, *countingConversationRepository) {
	repo := &countingConversationRepository{Repository: conversation.NewMemoryRepository()}
	return app.NewWithDependencies(auth.NewMemoryUserStore(), repo, []byte("test-secret"), fakeASR{}, fakeLLM{}, fakeTTS{}), repo
}

type countingConversationRepository struct {
	conversation.Repository
	mu                         sync.Mutex
	createdConversationRecords int
}

func (r *countingConversationRepository) CreateConversation(ctx context.Context, conv conversation.Conversation) (conversation.Conversation, error) {
	created, err := r.Repository.CreateConversation(ctx, conv)
	if err != nil {
		return conversation.Conversation{}, err
	}
	r.mu.Lock()
	r.createdConversationRecords++
	r.mu.Unlock()
	return created, nil
}

func (r *countingConversationRepository) createConversationCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.createdConversationRecords
}

type fakeASR struct{}

func (fakeASR) Transcribe(ctx context.Context, audio provider.AudioStream) ([]provider.ASREvent, error) {
	text := strings.TrimSpace(string(bytes.Join(audio.Chunks, []byte(" "))))
	if text == "" {
		text = "test transcript"
	}
	parts := strings.Fields(text)
	partial := text
	if len(parts) > 0 {
		partial = parts[0]
	}
	return []provider.ASREvent{
		{Type: "partial", Text: partial, Stability: 0.6},
		{Type: "final", Text: text, Stability: 1},
	}, nil
}

type failOnceASR struct {
	mu     sync.Mutex
	err    error
	failed bool
}

func (a *failOnceASR) Transcribe(ctx context.Context, audio provider.AudioStream) ([]provider.ASREvent, error) {
	a.mu.Lock()
	if !a.failed {
		a.failed = true
		err := a.err
		a.mu.Unlock()
		return nil, err
	}
	a.mu.Unlock()
	return fakeASR{}.Transcribe(ctx, audio)
}

type failOnceGetConversationRepository struct {
	conversation.Repository
	mu             sync.Mutex
	err            error
	conversationID string
	armed          bool
	failed         bool
}

func (r *failOnceGetConversationRepository) CreateConversation(ctx context.Context, conv conversation.Conversation) (conversation.Conversation, error) {
	created, err := r.Repository.CreateConversation(ctx, conv)
	if err != nil {
		return conversation.Conversation{}, err
	}
	r.mu.Lock()
	r.conversationID = created.ID
	r.armed = true
	r.mu.Unlock()
	return created, nil
}

func (r *failOnceGetConversationRepository) GetConversation(ctx context.Context, ownerID string, conversationID string) (conversation.Conversation, error) {
	r.mu.Lock()
	if r.armed && !r.failed && conversationID == r.conversationID {
		r.failed = true
		err := r.err
		r.mu.Unlock()
		return conversation.Conversation{}, err
	}
	r.mu.Unlock()
	return r.Repository.GetConversation(ctx, ownerID, conversationID)
}

type fakeLLM struct{}

type imageCapturingLLM struct {
	received chan provider.ImageInput
}

func (l *imageCapturingLLM) Generate(ctx context.Context, req provider.LLMRequest) ([]provider.LLMEvent, error) {
	for _, message := range req.InputMessages() {
		for _, input := range message.Images {
			select {
			case l.received <- input:
			default:
			}
		}
	}
	return fakeLLM{}.Generate(ctx, req)
}

func (fakeLLM) Generate(ctx context.Context, req provider.LLMRequest) ([]provider.LLMEvent, error) {
	return []provider.LLMEvent{{Delta: "Test response to: " + req.Prompt}, {Done: true}}, nil
}

type controlledStreamingLLM struct {
	events chan provider.AgentEvent
	done   chan struct{}
}

func newControlledStreamingLLM() *controlledStreamingLLM {
	return &controlledStreamingLLM{
		events: make(chan provider.AgentEvent, 8),
		done:   make(chan struct{}),
	}
}

func (l *controlledStreamingLLM) Generate(ctx context.Context, req provider.LLMRequest) ([]provider.LLMEvent, error) {
	return nil, errors.New("batch generation should not be used for websocket text turns")
}

func (l *controlledStreamingLLM) Run(ctx context.Context, req provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	out := make(chan provider.AgentEvent)
	go func() {
		defer close(out)
		defer close(l.done)
		for {
			select {
			case event := <-l.events:
				out <- event
				if event.Done || event.Err != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}

type failingLLM struct {
	err error
}

func (l failingLLM) Generate(ctx context.Context, req provider.LLMRequest) ([]provider.LLMEvent, error) {
	return nil, l.err
}

type fakeTTS struct{}

func (fakeTTS) Synthesize(ctx context.Context, req provider.TTSRequest) ([]provider.TTSEvent, error) {
	return []provider.TTSEvent{{Sequence: 1, Codec: "pcm", Audio: []byte("audio"), Done: true}}, nil
}

type failingTTS struct {
	err error
}

func (t failingTTS) Synthesize(ctx context.Context, req provider.TTSRequest) ([]provider.TTSEvent, error) {
	return nil, t.err
}

func createUserTokenAndAgent(t *testing.T, ctx context.Context, a *app.App) (tokens struct {
	AccessToken  string
	RefreshToken string
}, agent conversation.Agent) {
	t.Helper()
	tokens = createUserToken(t, ctx, a, "person@example.com")
	claims, err := a.Auth.VerifyAccessToken(ctx, tokens.AccessToken)
	if err != nil {
		t.Fatalf("verify access token: %v", err)
	}
	agent, err = a.Conversations.CreateAgent(ctx, claims.UserID, conversation.CreateAgentInput{Name: "Coach", SystemPrompt: "Be brief."})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	return tokens, agent
}

func createUserToken(t *testing.T, ctx context.Context, a *app.App, email string) struct {
	AccessToken  string
	RefreshToken string
} {
	t.Helper()
	if _, err := a.Auth.Register(ctx, email, "password-123456"); err != nil {
		t.Fatalf("register: %v", err)
	}
	authTokens, err := a.Auth.Login(ctx, email, "password-123456")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	return struct {
		AccessToken  string
		RefreshToken string
	}(authTokens)
}

func dialWS(t *testing.T, ctx context.Context, serverURL string, token string) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(serverURL, "http")+"/ws?token="+token, nil)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	return conn
}

func writeStartTurnCommand(t *testing.T, ctx context.Context, conn *websocket.Conn, commandID string, agentID string, audioText string) {
	t.Helper()
	writeCommand(t, ctx, conn, map[string]any{
		"id":   commandID,
		"type": "StartTurn",
		"payload": map[string]any{
			"agent_id":   agentID,
			"audio_text": audioText,
		},
	})
}

func writePendingStartTurnCommand(t *testing.T, ctx context.Context, conn *websocket.Conn, commandID string, turnID string, agentID string) {
	t.Helper()
	writeCommand(t, ctx, conn, map[string]any{
		"id":      commandID,
		"type":    "StartTurn",
		"turn_id": turnID,
		"payload": map[string]any{
			"agent_id":    agentID,
			"codec":       "pcm",
			"encoding":    "pcm_s16le",
			"sample_rate": 16000,
			"channels":    1,
		},
	})
}

func writeAudioChunkCommand(t *testing.T, ctx context.Context, conn *websocket.Conn, commandID string, turnID string, text string) {
	t.Helper()
	// Audio input rides binary frames now ([0xA1][seq:4 BE][raw bytes]);
	// commandID/turnID stay unused because frames carry no turn identity.
	_ = commandID
	_ = turnID
	writeBinaryAudioFrame(t, ctx, conn, 1, []byte(text))
}

func writeBinaryAudioFrame(t *testing.T, ctx context.Context, conn *websocket.Conn, sequence int, audio []byte) {
	t.Helper()
	frame := make([]byte, 5+len(audio))
	frame[0] = 0xA1
	binary.BigEndian.PutUint32(frame[1:5], uint32(sequence))
	copy(frame[5:], audio)
	if err := conn.Write(ctx, websocket.MessageBinary, frame); err != nil {
		t.Fatalf("write audio frame: %v", err)
	}
}

func readUntilCompleted(t *testing.T, ctx context.Context, conn *websocket.Conn, correlationID string) {
	t.Helper()
	_ = readUntilCompletedAndReturnConversationID(t, ctx, conn, correlationID)
}

func readUntilTurnFailed(t *testing.T, ctx context.Context, conn *websocket.Conn, correlationID string, stage string, message string) {
	t.Helper()
	readUntilTurnFailedWithRetryable(t, ctx, conn, correlationID, stage, message, true)
}

func readUntilTurnFailedWithRetryable(t *testing.T, ctx context.Context, conn *websocket.Conn, correlationID string, stage string, message string, retryable bool) {
	t.Helper()
	for {
		event := readEvent(t, ctx, conn)
		if event.CorrelationID != correlationID {
			t.Fatalf("event correlation_id = %q, want %q", event.CorrelationID, correlationID)
		}
		if event.Type == contracts.EventTurnFailed {
			assertTurnFailedWithMessage(t, event, stage, message)
			payload, ok := event.Payload.(map[string]any)
			if !ok {
				t.Fatalf("TurnFailed payload = %#v, want object", event.Payload)
			}
			if got, _ := payload["retryable"].(bool); got != retryable {
				t.Fatalf("TurnFailed retryable = %v, want %v", payload["retryable"], retryable)
			}
			return
		}
	}
}

func readUntilCompletedAndReturnConversationID(t *testing.T, ctx context.Context, conn *websocket.Conn, correlationID string) string {
	t.Helper()
	var conversationID string
	for {
		event := readEvent(t, ctx, conn)
		if event.CorrelationID != correlationID {
			t.Fatalf("event correlation_id = %q, want %q", event.CorrelationID, correlationID)
		}
		if event.ConversationID == "" {
			t.Fatalf("event missing conversation_id: %#v", event)
		}
		if conversationID == "" {
			conversationID = event.ConversationID
		}
		if event.Type == contracts.EventTurnCompleted {
			return conversationID
		}
	}
}

func assertTurnFailed(t *testing.T, event contracts.Event, stage string) {
	t.Helper()
	if event.Type != contracts.EventTurnFailed {
		t.Fatalf("event type = %s, want %s", event.Type, contracts.EventTurnFailed)
	}
	if event.TraceID == "" {
		t.Fatalf("TurnFailed event missing trace_id: %#v", event)
	}
	payload, ok := event.Payload.(map[string]any)
	if !ok {
		t.Fatalf("TurnFailed payload = %#v, want object", event.Payload)
	}
	if got, _ := payload["stage"].(string); got != stage {
		t.Fatalf("TurnFailed stage = %q, want %q", got, stage)
	}
}

func assertEventType(t *testing.T, event contracts.Event, eventType contracts.EventType) {
	t.Helper()
	if event.Type != eventType {
		t.Fatalf("event type = %s, want %s", event.Type, eventType)
	}
}

func assertTurnFailedWithMessage(t *testing.T, event contracts.Event, stage string, message string) {
	t.Helper()
	assertTurnFailed(t, event, stage)
	payload, ok := event.Payload.(map[string]any)
	if !ok {
		t.Fatalf("TurnFailed payload = %#v, want object", event.Payload)
	}
	if got, _ := payload["user_message"].(string); got != message {
		t.Fatalf("TurnFailed user_message = %q, want %q", got, message)
	}
}

func writeCommand(t *testing.T, ctx context.Context, conn *websocket.Conn, command any) {
	t.Helper()
	data, err := json.Marshal(command)
	if err != nil {
		t.Fatalf("marshal command: %v", err)
	}
	if err := conn.Write(ctx, websocket.MessageText, data); err != nil {
		t.Fatalf("write command: %v", err)
	}
}

func readEvent(t *testing.T, ctx context.Context, conn *websocket.Conn) contracts.Event {
	t.Helper()
	// Binary frames carry TTS audio; skip them and decode the next text JSON
	// event.
	for {
		event, binaryFrame := readEventMaybeBinary(t, ctx, conn)
		if binaryFrame == nil {
			return event
		}
	}
}

// readEventMaybeBinary returns the next text event and the raw payload of a
// binary audio frame if one arrives first, so TTS tests can pair the boundary
// event with its audio bytes.
func readEventMaybeBinary(t *testing.T, ctx context.Context, conn *websocket.Conn) (contracts.Event, []byte) {
	t.Helper()
	for {
		readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		typ, data, err := conn.Read(readCtx)
		cancel()
		if err != nil {
			t.Fatalf("read event: %v", err)
		}
		if typ != websocket.MessageText {
			return contracts.Event{Type: contracts.EventTTSChunk, Binary: data[5:], BinarySequence: int32(binary.BigEndian.Uint32(data[1:5]))}, data
		}
		var event contracts.Event
		if err := json.Unmarshal(data, &event); err != nil {
			t.Fatalf("decode event %s: %v", data, err)
		}
		return event, nil
	}
}
