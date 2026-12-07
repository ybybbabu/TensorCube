package cosyvoice

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"voice-agent-system/internal/provider"
)

func TestSynthesizeStreamsPCMEvents(t *testing.T) {
	t.Parallel()

	var called bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if r.URL.Path != "/v1/synthesize/stream" {
			t.Fatalf("path = %q, want /v1/synthesize/stream", r.URL.Path)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Fatalf("Content-Type = %q, want application/json", got)
		}

		var body struct {
			Text   string `json:"text"`
			Lang   string `json:"lang"`
			Voice  string `json:"voice"`
			Format string `json:"format"`
			Stream bool   `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if body.Text != "你好" || body.Lang != "zh" || body.Voice != "alice" || body.Format != "pcm_s16le" || !body.Stream {
			t.Fatalf("request body = %+v", body)
		}

		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = w.Write([]byte(`{"codec":"pcm_s16le","sample_rate":22050,"channels":1,"audio_b64":"` + base64.StdEncoding.EncodeToString([]byte("audio-1")) + `","done":false}` + "\n"))
		_, _ = w.Write([]byte(`{"done":true}` + "\n"))
	}))
	defer server.Close()

	client := New(Config{URL: server.URL})
	events, err := client.Synthesize(context.Background(), provider.TTSRequest{Text: "你好", Voice: "alice"})
	if err != nil {
		t.Fatalf("Synthesize returned error: %v", err)
	}
	if !called {
		t.Fatal("server was not called")
	}
	if len(events) != 1 {
		t.Fatalf("len(events) = %d, want 1", len(events))
	}
	if events[0].Sequence != 1 {
		t.Fatalf("Sequence = %d, want 1", events[0].Sequence)
	}
	if events[0].Codec != "pcm" {
		t.Fatalf("Codec = %q, want pcm", events[0].Codec)
	}
	if events[0].SampleRate != 22050 || events[0].Channels != 1 {
		t.Fatalf("audio format = %d Hz/%d channels, want 22050 Hz/1 channel", events[0].SampleRate, events[0].Channels)
	}
	if string(events[0].Audio) != "audio-1" {
		t.Fatalf("Audio = %q, want audio-1", string(events[0].Audio))
	}
	if events[0].Done {
		t.Fatal("Done = true, want false for non-terminal audio frame")
	}
}

func TestSynthesizeRejectsReservedCompressedCodecBeforeHTTP(t *testing.T) {
	t.Parallel()

	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer server.Close()

	client := New(Config{URL: server.URL, OutputCodec: "mp3"})
	_, err := client.Synthesize(context.Background(), provider.TTSRequest{Text: "hello"})
	if err == nil {
		t.Fatal("Synthesize returned nil error, want reserved codec error")
	}
	if called {
		t.Fatal("server was called for reserved codec")
	}
}

func TestSynthesizeErrorsWhenStreamMissingDone(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = w.Write([]byte(`{"codec":"pcm_s16le","audio_b64":"` + base64.StdEncoding.EncodeToString([]byte("audio-1")) + `","done":false}` + "\n"))
	}))
	defer server.Close()

	client := New(Config{URL: server.URL})
	_, err := client.Synthesize(context.Background(), provider.TTSRequest{Text: "hello"})
	if err == nil {
		t.Fatal("Synthesize returned nil error, want missing done error")
	}
}
