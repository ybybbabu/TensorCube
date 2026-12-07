// Package cosyvoice adapts the CosyVoice streaming client as a capabilities
// TTS provider. The stream implementation is the provider package itself.
package cosyvoice

import (
	"context"

	"voice-agent-system/internal/capabilities"
	"voice-agent-system/internal/provider"
	providercosyvoice "voice-agent-system/internal/provider/cosyvoice"
)

// Config mirrors the provider connection settings.
type Config = providercosyvoice.Config

// Provider wraps one CosyVoice client for the capabilities registry.
type Provider struct {
	client *providercosyvoice.Client
}

// New returns the provider ready for registration.
func New(cfg Config) *Provider {
	return &Provider{client: providercosyvoice.New(cfg)}
}

// ID reports the stable provider name.
func (p *Provider) ID() string { return "cosyvoice" }

// StartStream opens one streaming synthesis session.
func (p *Provider) StartStream(ctx context.Context, req provider.TTSRequest) (provider.TTSStream, error) {
	return p.client.StartStream(ctx, req)
}

// Compile-time interface check.
var _ capabilities.TTSProvider = (*Provider)(nil)
