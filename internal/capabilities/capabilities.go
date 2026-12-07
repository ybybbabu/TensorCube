// Package capabilities is the single registration point for pluggable
// runtime capabilities. Slots are resolved per turn instead of being wired at
// construction time: an unregistered ASR or TTS simply means a text-only
// deployment, and the resolver reports a structured error instead of
// panicking. Implementation packages (funasr, cosyvoice) depend on this
// package; it depends on none of them.
package capabilities

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"voice-agent-system/internal/provider"
)

// ASRProvider describes a speech-recognition capability implementation.
type ASRProvider interface {
	// ID is the stable provider name used in configuration (for example
	// "funasr").
	ID() string
	// StartSession opens one streaming recognition session.
	StartSession(ctx context.Context, audio provider.AudioStream) (provider.ASRSession, error)
}

// TTSProvider describes a speech-synthesis capability implementation.
type TTSProvider interface {
	// ID is the stable provider name used in configuration (for example
	// "cosyvoice").
	ID() string
	// StartStream opens one streaming synthesis session.
	StartStream(ctx context.Context, req provider.TTSRequest) (provider.TTSStream, error)
}

// Registry holds the registered providers. The zero value is a usable empty
// registry: a text-only deployment.
type Registry struct {
	mu   sync.RWMutex
	asrs map[string]ASRProvider
	ttss map[string]TTSProvider
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{asrs: make(map[string]ASRProvider), ttss: make(map[string]TTSProvider)}
}

// RegisterASR installs an ASR implementation under its ID.
func (r *Registry) RegisterASR(p ASRProvider) {
	if r == nil || p == nil {
		return
	}
	r.mu.Lock()
	if r.asrs == nil {
		r.asrs = make(map[string]ASRProvider)
	}
	r.asrs[p.ID()] = p
	r.mu.Unlock()
}

// RegisterTTS installs a TTS implementation under its ID.
func (r *Registry) RegisterTTS(p TTSProvider) {
	if r == nil || p == nil {
		return
	}
	r.mu.Lock()
	if r.ttss == nil {
		r.ttss = make(map[string]TTSProvider)
	}
	r.ttss[p.ID()] = p
	r.mu.Unlock()
}

// replaceASR atomically replaces the provider used by new turns.
func (r *Registry) replaceASR(p ASRProvider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	clear(r.asrs)
	if p != nil {
		r.asrs[p.ID()] = p
	}
}

func (r *Registry) replaceTTS(p TTSProvider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	clear(r.ttss)
	if p != nil {
		r.ttss[p.ID()] = p
	}
}

// ResolveASR finds a registered ASR provider. An empty id with exactly one
// registered provider resolves to that provider; otherwise the id must match.
func (r *Registry) ResolveASR(id string) (ASRProvider, error) {
	if r == nil {
		return nil, ErrASRNotConfigured
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.asrs) == 0 {
		return nil, ErrASRNotConfigured
	}
	if id == "" {
		if len(r.asrs) == 1 {
			for _, p := range r.asrs {
				return p, nil
			}
		}
		return nil, errors.New("capabilities: multiple ASR providers registered, specify a provider ID")
	}
	if p, ok := r.asrs[id]; ok {
		return p, nil
	}
	return nil, fmt.Errorf("capabilities: unknown ASR provider %q", id)
}

// ResolveTTS finds a registered TTS provider. An empty id with exactly one
// registered provider resolves to that provider; otherwise the id must match.
func (r *Registry) ResolveTTS(id string) (TTSProvider, error) {
	if r == nil {
		return nil, ErrTTSNotConfigured
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.ttss) == 0 {
		return nil, ErrTTSNotConfigured
	}
	if id == "" {
		if len(r.ttss) == 1 {
			for _, p := range r.ttss {
				return p, nil
			}
		}
		return nil, errors.New("capabilities: multiple TTS providers registered, specify a provider ID")
	}
	if p, ok := r.ttss[id]; ok {
		return p, nil
	}
	return nil, fmt.Errorf("capabilities: unknown TTS provider %q", id)
}

// ErrASRNotConfigured is returned when speech input is requested in a
// deployment without a registered ASR provider.
var ErrASRNotConfigured = errors.New("capabilities: speech input is not enabled in this deployment (no ASR provider registered)")

// ErrTTSNotConfigured is returned when speech output is requested in a
// deployment without a registered TTS provider.
var ErrTTSNotConfigured = errors.New("capabilities: speech output is not enabled in this deployment (no TTS provider registered)")
