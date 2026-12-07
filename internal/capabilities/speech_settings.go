package capabilities

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

type Type string

const (
	TypeASR Type = "asr"
	TypeTTS Type = "tts"
)

type Config struct {
	Provider    string `json:"provider"`
	Endpoint    string `json:"endpoint"`
	OutputCodec string `json:"output_codec,omitempty"`
	Enabled     bool   `json:"enabled"`
}

type Status struct {
	Config
	Ready     bool       `json:"ready"`
	Error     string     `json:"error,omitempty"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
}

type Settings struct {
	ASR Status `json:"asr"`
	TTS Status `json:"tts"`
}

type ServiceAvailability struct {
	Enabled  bool `json:"enabled"`
	Ready    bool `json:"ready"`
	Checking bool `json:"checking"`
}

type SpeechAvailability struct {
	ASR ServiceAvailability `json:"asr"`
	TTS ServiceAvailability `json:"tts"`
}

type ConfigStore interface {
	ListSpeechConfigs(context.Context) (map[Type]Config, error)
	SaveSpeechConfig(context.Context, Type, Config) error
}

type Factory struct {
	ASR func(Config) (ASRProvider, func(context.Context) error, error)
	TTS func(Config) (TTSProvider, func(context.Context) error, error)
}

var ErrInvalidConfig = errors.New("invalid speech settings")

type speechSlot struct {
	status Status
	asr    ASRProvider
	tts    TTSProvider
	probe  func(context.Context) error
	check  uint64
}

// Manager persists desired settings and publishes only ready providers for new turns.
type Manager struct {
	store    ConfigStore
	registry *Registry
	factory  Factory

	writes           sync.Mutex
	mu               sync.Mutex
	slots            map[Type]*speechSlot
	subscribers      map[chan SpeechAvailability]struct{}
	lastAvailability SpeechAvailability
}

func NewManager(store ConfigStore, registry *Registry, factory Factory) *Manager {
	return &Manager{store: store, registry: registry, factory: factory, slots: make(map[Type]*speechSlot)}
}

// Load restores saved settings before serving requests. Health is checked by Monitor.
func (m *Manager) Load(ctx context.Context) error {
	configs, err := m.store.ListSpeechConfigs(ctx)
	if err != nil {
		return fmt.Errorf("load speech settings: %w", err)
	}
	for target, config := range configs {
		slot, err := m.prepare(target, config)
		if err != nil {
			slot = &speechSlot{status: Status{Config: config, Error: err.Error()}}
		}
		m.slots[target] = slot
	}
	m.lastAvailability = m.availability()
	return nil
}

func (m *Manager) prepare(target Type, config Config) (*speechSlot, error) {
	config.Provider = strings.TrimSpace(config.Provider)
	config.Endpoint = strings.TrimSpace(config.Endpoint)
	config.OutputCodec = strings.TrimSpace(config.OutputCodec)
	if target == TypeASR {
		config.OutputCodec = ""
	}
	slot := &speechSlot{status: Status{Config: config}}
	if config.Endpoint == "" && !config.Enabled {
		return slot, nil
	}
	var err error
	if target == TypeASR {
		slot.asr, slot.probe, err = m.factory.ASR(config)
	} else {
		slot.tts, slot.probe, err = m.factory.TTS(config)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidConfig, err)
	}
	return slot, nil
}

func (m *Manager) Save(ctx context.Context, target Type, config Config) (Status, error) {
	if err := validateType(target); err != nil {
		return Status{}, err
	}
	slot, err := m.prepare(target, config)
	if err != nil {
		return Status{}, err
	}
	if slot.status.Enabled {
		slot.status = checkAvailability(ctx, slot.probe, slot.status.Config)
	}

	m.writes.Lock()
	defer m.writes.Unlock()

	if err := m.store.SaveSpeechConfig(ctx, target, slot.status.Config); err != nil {
		return Status{}, fmt.Errorf("save speech settings: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.slots[target] = slot
	m.publish(target, slot)
	return slot.status, nil
}

func (m *Manager) Probe(ctx context.Context, target Type) (Status, error) {
	if err := validateType(target); err != nil {
		return Status{}, err
	}
	m.mu.Lock()
	slot := m.slots[target]
	if slot == nil {
		m.mu.Unlock()
		return Status{}, nil
	}
	if !slot.status.Enabled || slot.probe == nil {
		status := slot.status
		m.mu.Unlock()
		return status, nil
	}
	slot.check++
	check := slot.check
	config := slot.status.Config
	m.mu.Unlock()

	status := checkAvailability(ctx, slot.probe, config)

	m.mu.Lock()
	defer m.mu.Unlock()
	current := m.slots[target]
	if current != slot || check != slot.check || ctx.Err() != nil {
		return current.status, nil
	}
	slot.status = status
	m.publish(target, slot)
	return status, nil
}

func checkAvailability(ctx context.Context, probe func(context.Context) error, config Config) Status {
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err := probe(probeCtx)

	now := time.Now().UTC()
	status := Status{Config: config, CheckedAt: &now, Ready: err == nil}
	if err != nil {
		status.Error = err.Error()
	}
	return status
}

// publish runs under mu so readiness and the active provider stay in sync.
func (m *Manager) publish(target Type, slot *speechSlot) {
	if target == TypeASR {
		var active ASRProvider
		if slot.status.Ready {
			active = slot.asr
		}
		m.registry.replaceASR(active)
	} else {
		var active TTSProvider
		if slot.status.Ready {
			active = slot.tts
		}
		m.registry.replaceTTS(active)
	}

	current := m.availability()
	if current == m.lastAvailability {
		return
	}
	m.lastAvailability = current
	for updates := range m.subscribers {
		// 只保留最新快照，慢连接不会阻塞探测或保存配置。
		select {
		case <-updates:
		default:
		}
		updates <- current
	}
}

// Monitor checks each configured service at startup and during the server lifetime.
func (m *Manager) Monitor(ctx context.Context) {
	const interval = 15 * time.Second
	var workers sync.WaitGroup
	for _, target := range []Type{TypeASR, TypeTTS} {
		workers.Add(1)
		go func(target Type) {
			defer workers.Done()
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for ctx.Err() == nil {
				_, _ = m.Probe(ctx, target)
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}(target)
	}
	workers.Wait()
}

func (m *Manager) Settings() Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	var settings Settings
	if slot := m.slots[TypeASR]; slot != nil {
		settings.ASR = slot.status
	}
	if slot := m.slots[TypeTTS]; slot != nil {
		settings.TTS = slot.status
	}
	return settings
}

// SubscribeAvailability 将订阅和初始快照放在同一把锁下，避免漏掉变化。
func (m *Manager) SubscribeAvailability() (<-chan SpeechAvailability, func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.subscribers == nil {
		m.subscribers = make(map[chan SpeechAvailability]struct{})
	}
	updates := make(chan SpeechAvailability, 1)
	updates <- m.availability()
	m.subscribers[updates] = struct{}{}
	return updates, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		delete(m.subscribers, updates)
	}
}

func (m *Manager) availability() SpeechAvailability {
	forSlot := func(slot *speechSlot) ServiceAvailability {
		if slot == nil || !slot.status.Enabled {
			return ServiceAvailability{}
		}
		status := slot.status
		return ServiceAvailability{
			Enabled: true, Ready: status.Ready,
			Checking: status.CheckedAt == nil && status.Error == "",
		}
	}
	return SpeechAvailability{ASR: forSlot(m.slots[TypeASR]), TTS: forSlot(m.slots[TypeTTS])}
}

func validateType(target Type) error {
	if target != TypeASR && target != TypeTTS {
		return fmt.Errorf("%w: target must be asr or tts", ErrInvalidConfig)
	}
	return nil
}
