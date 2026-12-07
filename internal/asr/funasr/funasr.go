// Package funasr adapts the FunASR streaming client as a capabilities ASR
// provider. The session implementation is the provider package itself.
package funasr

import (
	"context"

	"voice-agent-system/internal/capabilities"
	"voice-agent-system/internal/provider"
	providerfunasr "voice-agent-system/internal/provider/funasr"
)

// Config mirrors the provider connection settings.
type Config = providerfunasr.Config

// Provider wraps one FunASR client for the capabilities registry.
type Provider struct {
	client *providerfunasr.Client
}

// New registers nothing; it returns the provider ready for registration.
func New(cfg Config) *Provider {
	return &Provider{client: providerfunasr.New(cfg)}
}

// ID reports the stable provider name.
func (p *Provider) ID() string { return "funasr" }

// StartSession opens one streaming recognition session.
func (p *Provider) StartSession(ctx context.Context, audio provider.AudioStream) (provider.ASRSession, error) {
	return p.client.StartSession(ctx, audio)
}

// Compile-time interface check.
var _ capabilities.ASRProvider = (*Provider)(nil)
