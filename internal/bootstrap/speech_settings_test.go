package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nhooyr.io/websocket"

	"voice-agent-system/internal/capabilities"
	"voice-agent-system/internal/config"
	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/speech"
)

func TestSpeechSettingsSurviveRestartAndActivateRecoveredServices(t *testing.T) {
	var asrOnline, ttsReady atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_, _ = fmt.Fprintf(w, `{"ok":%t}`, ttsReady.Load())
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"一句语音回复。"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
		case "/v1/synthesize/stream":
			w.Header().Set("Content-Type", "application/x-ndjson")
			_, _ = fmt.Fprintln(w, `{"codec":"pcm_s16le","sample_rate":22050,"channels":1,"audio_b64":"AAE="}`)
			_, _ = fmt.Fprintln(w, `{"done":true}`)
		case "/asr":
			if !asrOnline.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			// Availability probes ping. Real sessions also send a JSON start message.
			for {
				if _, _, err := conn.Read(ctx); err != nil {
					return
				}
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	asrURL := strings.Replace(upstream.URL, "http://", "ws://", 1) + "/asr"
	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "config.yaml")
	yaml := fmt.Sprintf(`database:
  url: %q
auth:
  enabled: false
capabilities:
  asr:
    provider: funasr
    funasr: {ws_url: %q}
asr:
  provider: funasr
tts:
  provider: cosyvoice
`, "file:"+filepath.Join(dir, "agent.db"), asrURL)
	if err := os.WriteFile(yamlPath, []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadFile(yamlPath)
	if err != nil {
		t.Fatal(err)
	}

	cfg.LLM = config.LLMConfig{Protocol: "openai-chat", BaseURL: upstream.URL + "/v1", Model: "fixture"}
	application, err := NewApplication(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if application != nil {
			_ = application.Close()
		}
	}()
	handler := NewHTTPHandler(application.App, cfg)
	server := httptest.NewServer(handler)
	defer server.Close()
	wsURL := strings.Replace(server.URL, "http://", "ws://", 1) + "/ws?speech_state=1"
	connect := func() *websocket.Conn {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		socket, _, err := websocket.Dial(ctx, wsURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = socket.CloseNow() })
		return socket
	}
	socket := connect()
	expectSpeech := func(socket *websocket.Conn, asr, tts capabilities.ServiceAvailability) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, data, err := socket.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var event struct {
			Type  contracts.EventType             `json:"type"`
			State capabilities.SpeechAvailability `json:"payload"`
		}
		if err := json.Unmarshal(data, &event); err != nil {
			t.Fatal(err)
		}
		if event.Type != contracts.EventSpeechAvailabilityChanged || event.State.ASR != asr || event.State.TTS != tts {
			t.Fatalf("speech event = %s", data)
		}
	}
	disabled := capabilities.ServiceAvailability{}
	unavailable := capabilities.ServiceAvailability{Enabled: true}
	ready := capabilities.ServiceAvailability{Enabled: true, Ready: true}
	expectSpeech(socket, disabled, disabled)
	request := func(method, path string, body any, status int, into any) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(method, path, bytes.NewReader(data)))
		if res.Code != status {
			t.Fatalf("%s %s returned %d, want %d. Body: %s", method, path, res.Code, status, res.Body)
		}
		if into != nil {
			if err := json.Unmarshal(res.Body.Bytes(), into); err != nil {
				t.Fatal(err)
			}
		}
	}

	const settingsPath = "/v1/system/speech"
	request(http.MethodGet, "/v1/capabilities", nil, http.StatusNotFound, nil)
	var settings capabilities.Settings
	request(http.MethodGet, settingsPath, nil, http.StatusOK, &settings)
	if settings.ASR.Enabled || settings.TTS.Enabled || settings.ASR.Endpoint != "" {
		t.Fatalf("startup applied YAML speech settings: %+v", settings)
	}

	asrConfig := map[string]any{"target": "asr", "provider": "funasr", "endpoint": asrURL, "enabled": true}
	var asr, tts capabilities.Status
	request(http.MethodPut, settingsPath, asrConfig, http.StatusOK, &asr)
	if !asr.Enabled || asr.Ready || asr.Error == "" || asr.CheckedAt == nil {
		t.Fatalf("offline ASR status = %+v", asr)
	}
	expectSpeech(socket, unavailable, disabled)
	request(http.MethodPut, settingsPath, map[string]any{
		"target": "tts", "provider": "cosyvoice", "endpoint": upstream.URL, "enabled": true,
	}, http.StatusOK, &tts)
	if tts.Ready || tts.Error != "CosyVoice model is not ready" {
		t.Fatalf("unready TTS status = %+v", tts)
	}
	expectSpeech(socket, unavailable, unavailable)

	asrOnline.Store(true)
	ttsReady.Store(true)
	request(http.MethodPost, settingsPath+"/probe", map[string]string{"target": "asr"}, http.StatusOK, &asr)
	expectSpeech(socket, ready, unavailable)
	request(http.MethodPost, settingsPath+"/probe", map[string]string{"target": "tts"}, http.StatusOK, &tts)
	if !asr.Ready || !tts.Ready {
		t.Fatalf("services did not recover, ASR=%+v TTS=%+v", asr, tts)
	}
	expectSpeech(socket, ready, ready)
	// 同一结果的重复探测不会在推送队列插入新事件。
	request(http.MethodPost, settingsPath+"/probe", map[string]string{"target": "asr"}, http.StatusOK, &asr)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	turn := speech.StartTurnInput{
		ConversationID: "conv", TurnID: "turn", Agent: conversation.Agent{ID: "agent"},
		Codec: "pcm", SampleRate: 16000, Channels: 1, OutputMode: "text",
	}
	session, err := application.App.TurnRuntime.StartTurn(ctx, turn)
	if err != nil {
		t.Fatalf("ready FunASR must resolve and start a session: %v", err)
	}
	defer session.Close(ctx)
	voiceOutput := turn
	voiceOutput.TurnID = "tts-turn"
	voiceOutput.TextInput = "你好"
	voiceOutput.OutputMode = "audio_text"
	transcriptEvents := make(chan contracts.Event, 32)
	voiceOutput.EventSink = func(_ context.Context, event contracts.Event) error {
		transcriptEvents <- event
		return nil
	}
	ttsSession, err := application.App.TurnRuntime.StartTurn(ctx, voiceOutput)
	if err != nil {
		t.Fatal(err)
	}
	defer ttsSession.Close(ctx)
	if err := ttsSession.StartText(voiceOutput.TextInput); err != nil {
		t.Fatal(err)
	}
	var audioReceived bool
ttsEvents:
	for {
		select {
		case event := <-transcriptEvents:
			switch event.Type {
			case contracts.EventTTSChunk:
				audioReceived = len(event.Binary) > 0
			case contracts.EventTurnCompleted:
				break ttsEvents
			case contracts.EventTurnFailed:
				t.Fatalf("voice synthesis failed: %+v", event.Payload)
			}
		case <-ctx.Done():
			t.Fatal("voice synthesis did not finish")
		}
	}
	if !audioReceived {
		t.Fatal("hot-plugged TTS did not emit audio")
	}

	asrConfig["enabled"] = false
	request(http.MethodPut, settingsPath, asrConfig, http.StatusOK, &asr)
	if asr.Enabled || asr.Ready || asr.Endpoint != asrURL {
		t.Fatalf("disabled ASR status = %+v", asr)
	}
	expectSpeech(socket, disabled, ready)
	_ = socket.CloseNow()
	socket = connect()
	expectSpeech(socket, disabled, ready)
	_ = socket.CloseNow()
	if _, err := application.App.TurnRuntime.StartTurn(ctx, turn); !errors.Is(err, capabilities.ErrASRNotConfigured) {
		t.Fatalf("disabled ASR should reject new rounds: %v", err)
	}
	if err := session.WriteAudio(ctx, provider.AudioChunk{Codec: "pcm", SampleRate: 16000, Channels: 1, Data: []byte{0, 0}}); err != nil {
		t.Fatalf("disabling ASR interrupted an existing session: %v", err)
	}
	_ = session.Close(ctx)
	if err := application.Close(); err != nil {
		t.Fatal(err)
	}
	application = nil

	reopened, err := NewApplication(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	handler = NewHTTPHandler(reopened.App, cfg)
	request(http.MethodGet, settingsPath, nil, http.StatusOK, &settings)
	if settings.ASR.Enabled || settings.ASR.Endpoint != asrURL || !settings.TTS.Enabled || settings.TTS.Endpoint != upstream.URL {
		t.Fatalf("restart did not restore page settings: %+v", settings)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		reopened.App.SpeechSettings.Monitor(ctx)
	}()
	defer func() {
		stop()
		<-done
	}()
	deadline := time.Now().Add(3 * time.Second)
	for !reopened.App.SpeechSettings.Settings().TTS.Ready {
		if time.Now().After(deadline) {
			t.Fatal("startup health monitor did not activate TTS")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
