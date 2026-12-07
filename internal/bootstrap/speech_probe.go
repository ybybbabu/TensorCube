package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"nhooyr.io/websocket"

	"voice-agent-system/internal/capabilities"
	"voice-agent-system/internal/provider/audio"
	"voice-agent-system/internal/provider/cosyvoice"
	"voice-agent-system/internal/provider/funasr"
)

func speechFactory() capabilities.Factory {
	return capabilities.Factory{
		ASR: func(cfg capabilities.Config) (capabilities.ASRProvider, func(context.Context) error, error) {
			if cfg.Provider != "funasr" {
				return nil, nil, fmt.Errorf("unsupported ASR provider %q", cfg.Provider)
			}
			if err := validateSpeechEndpoint(cfg.Endpoint, "ws", "wss"); err != nil {
				return nil, nil, err
			}
			client := funasr.New(funasr.Config{URL: cfg.Endpoint})
			return client, func(ctx context.Context) error { return probeASREndpoint(ctx, cfg.Endpoint) }, nil
		},
		TTS: func(cfg capabilities.Config) (capabilities.TTSProvider, func(context.Context) error, error) {
			if cfg.Provider != "cosyvoice" {
				return nil, nil, fmt.Errorf("unsupported TTS provider %q", cfg.Provider)
			}
			if err := validateSpeechEndpoint(cfg.Endpoint, "http", "https"); err != nil {
				return nil, nil, err
			}
			codec, err := audio.NormalizeCodec(cfg.OutputCodec)
			if err != nil || codec != audio.CodecPCM {
				return nil, nil, errors.New("CosyVoice output codec must be PCM")
			}
			base := strings.TrimRight(cfg.Endpoint, "/")
			client := cosyvoice.New(cosyvoice.Config{URL: base, OutputCodec: string(codec)})
			return client, func(ctx context.Context) error { return probeTTSEndpoint(ctx, base) }, nil
		},
	}
}

func validateSpeechEndpoint(endpoint, scheme, secureScheme string) error {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		(parsed.Scheme != scheme && parsed.Scheme != secureScheme) {
		return fmt.Errorf("enter a valid %s:// or %s:// endpoint without credentials, query, or fragment", scheme, secureScheme)
	}
	return nil
}

var speechProbeClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func probeASREndpoint(ctx context.Context, endpoint string) error {
	conn, _, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{HTTPClient: speechProbeClient})
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	return conn.Ping(conn.CloseRead(ctx))
}

func probeTTSEndpoint(ctx context.Context, endpoint string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/health", nil)
	if err != nil {
		return err
	}
	response, err := speechProbeClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("CosyVoice health check returned %s", response.Status)
	}
	var health struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 64*1024)).Decode(&health); err != nil {
		return errors.New("invalid CosyVoice health response")
	}
	if !health.OK {
		return errors.New("CosyVoice model is not ready")
	}
	return nil
}
