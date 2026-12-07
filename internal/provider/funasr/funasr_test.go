package funasr

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"net/http"
	"net/http/httptest"

	"nhooyr.io/websocket"
	"voice-agent-system/internal/provider"
)

func TestTranscribeSpeaksFunASRProtocol(t *testing.T) {
	ctx := context.Background()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Errorf("accept websocket: %v", err)
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")

		typ, data, err := conn.Read(ctx)
		if err != nil {
			t.Errorf("read config: %v", err)
			return
		}
		if typ != websocket.MessageText {
			t.Errorf("config message type = %v, want text", typ)
			return
		}
		var config map[string]any
		if err := json.Unmarshal(data, &config); err != nil {
			t.Errorf("unmarshal config: %v", err)
			return
		}
		if config["mode"] != "online" {
			t.Errorf("mode = %v, want online", config["mode"])
		}
		if config["is_speaking"] != true {
			t.Errorf("is_speaking = %v, want true", config["is_speaking"])
		}
		if config["audio_fs"] != float64(16000) {
			t.Errorf("audio_fs = %v, want 16000", config["audio_fs"])
		}
		chunkSize, ok := config["chunk_size"].([]any)
		if !ok {
			t.Errorf("chunk_size = %T, want []any", config["chunk_size"])
		} else if len(chunkSize) != 3 || chunkSize[0] != float64(5) || chunkSize[1] != float64(10) || chunkSize[2] != float64(5) {
			t.Errorf("chunk_size = %v, want [5 10 5]", chunkSize)
		}
		if config["chunk_interval"] != float64(10) {
			t.Errorf("chunk_interval = %v, want 10", config["chunk_interval"])
		}

		typ, data, err = conn.Read(ctx)
		if err != nil {
			t.Errorf("read audio: %v", err)
			return
		}
		if typ != websocket.MessageBinary {
			t.Errorf("audio message type = %v, want binary", typ)
			return
		}
		if string(data) != "pcm-data" {
			t.Errorf("audio chunk = %q, want pcm-data", string(data))
			return
		}
		if err := conn.Write(ctx, websocket.MessageText, []byte(`{"text":"你好","is_final":false,"mode":"online","wav_name":"test"}`)); err != nil {
			t.Errorf("write partial: %v", err)
			return
		}

		typ, data, err = conn.Read(ctx)
		if err != nil {
			t.Errorf("read end: %v", err)
			return
		}
		if typ != websocket.MessageText {
			t.Errorf("end message type = %v, want text", typ)
			return
		}
		var end map[string]any
		if err := json.Unmarshal(data, &end); err != nil {
			t.Errorf("unmarshal end: %v", err)
			return
		}
		if end["is_speaking"] != false {
			t.Errorf("end is_speaking = %v, want false", end["is_speaking"])
			return
		}
		if err := conn.Write(ctx, websocket.MessageText, []byte(`{"text":"你好世界","is_final":true,"mode":"online","wav_name":"test"}`)); err != nil {
			t.Errorf("write final: %v", err)
			return
		}
	}))
	defer server.Close()

	client := New(Config{URL: "ws" + strings.TrimPrefix(server.URL, "http")})
	events, err := client.Transcribe(ctx, provider.AudioStream{
		SampleRate: 16000,
		Chunks:     [][]byte{[]byte("pcm-data")},
	})
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("len(events) = %d, want 2", len(events))
	}
	if events[0].Type != "partial" || events[0].Text != "你好" {
		t.Fatalf("events[0] = %+v, want partial 你好", events[0])
	}
	if events[1].Type != "final" || events[1].Text != "你好世界" {
		t.Fatalf("events[1] = %+v, want final 你好世界", events[1])
	}
}

func TestTranscribeRejectsEmptyURL(t *testing.T) {
	_, err := New(Config{}).Transcribe(context.Background(), provider.AudioStream{})
	if err == nil {
		t.Fatal("Transcribe error = nil, want error")
	}
}

func TestTranscribeReturnsDecodeErrorWithoutContinuingWrites(t *testing.T) {
	ctx := context.Background()
	readAfterInvalid := make(chan websocket.MessageType, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Errorf("accept websocket: %v", err)
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")

		if _, _, err := conn.Read(ctx); err != nil {
			t.Errorf("read config: %v", err)
			return
		}
		if typ, _, err := conn.Read(ctx); err != nil {
			t.Errorf("read first audio: %v", err)
			return
		} else if typ != websocket.MessageBinary {
			t.Errorf("first audio message type = %v, want binary", typ)
			return
		}
		if err := conn.Write(ctx, websocket.MessageText, []byte(`{"text":`)); err != nil {
			t.Errorf("write invalid json: %v", err)
			return
		}
		typ, _, err := conn.Read(ctx)
		if err == nil {
			readAfterInvalid <- typ
		}
	}))
	defer server.Close()

	client := New(Config{
		URL:          "ws" + strings.TrimPrefix(server.URL, "http"),
		FinalTimeout: 50 * time.Millisecond,
	})
	_, err := client.Transcribe(ctx, provider.AudioStream{
		SampleRate: 16000,
		Chunks:     [][]byte{[]byte("first"), []byte("second")},
	})
	if err == nil {
		t.Fatal("Transcribe error = nil, want decode error")
	}
	if !strings.Contains(err.Error(), "decode funasr transcript") {
		t.Fatalf("Transcribe error = %v, want decode error", err)
	}
	select {
	case typ := <-readAfterInvalid:
		t.Fatalf("server read another client message type %v after invalid transcript", typ)
	case <-time.After(25 * time.Millisecond):
	}
}

func TestTranscribeTimesOutWhenFinalTranscriptMissing(t *testing.T) {
	ctx := context.Background()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Errorf("accept websocket: %v", err)
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")

		if _, _, err := conn.Read(ctx); err != nil {
			t.Errorf("read config: %v", err)
			return
		}
		if _, _, err := conn.Read(ctx); err != nil {
			t.Errorf("read audio: %v", err)
			return
		}
		if _, _, err := conn.Read(ctx); err != nil {
			t.Errorf("read end: %v", err)
			return
		}
		_, _, _ = conn.Read(ctx)
	}))
	defer server.Close()

	client := New(Config{
		URL:          "ws" + strings.TrimPrefix(server.URL, "http"),
		FinalTimeout: 20 * time.Millisecond,
	})
	_, err := client.Transcribe(ctx, provider.AudioStream{
		SampleRate: 16000,
		Chunks:     [][]byte{[]byte("pcm-data")},
	})
	if err == nil {
		t.Fatal("Transcribe error = nil, want missing final error")
	}
	if !strings.Contains(err.Error(), "missing final") {
		t.Fatalf("Transcribe error = %v, want missing final error", err)
	}
}
