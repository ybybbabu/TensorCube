package usage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"voice-agent-system/internal/config"
)

// Event is the deliberately small, privacy-preserving analytics payload.
// Callers should never put message content, API keys, file contents, or full
// tool arguments in Properties.
type Event struct {
	Name       string         `json:"event"`
	Timestamp  time.Time      `json:"timestamp"`
	IP         string         `json:"ip,omitempty"`
	User       string         `json:"user_id,omitempty"`
	Properties map[string]any `json:"properties,omitempty"`
}

type Service struct {
	cfg    config.UsageStatsConfig
	client *http.Client
	queue  chan Event
	done   chan struct{}
	stop   chan struct{}
	once   sync.Once
}

func New(cfg config.UsageStatsConfig) *Service {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 3 * time.Second
	}
	s := &Service{
		cfg:    cfg,
		client: &http.Client{Timeout: cfg.Timeout},
		queue:  make(chan Event, 256),
		done:   make(chan struct{}),
		stop:   make(chan struct{}),
	}
	if !cfg.Enabled || strings.TrimSpace(cfg.Endpoint) == "" {
		close(s.done)
		return s
	}
	go s.run()
	return s
}

// Track is non-blocking. Analytics must never add latency or failure modes to
// the product request that produced the event.
func (s *Service) Track(event Event) {
	if s == nil || !s.cfg.Enabled || strings.TrimSpace(s.cfg.Endpoint) == "" {
		return
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}
	select {
	case s.queue <- event:
	default:
		log.Printf("usage stats queue full; dropping event %q", event.Name)
	}
}

func (s *Service) run() {
	defer close(s.done)
	for {
		select {
		case event := <-s.queue:
			s.send(event)
		case <-s.stop:
			return
		}
	}
}

func (s *Service) send(event Event) {
	body, err := json.Marshal(event)
	if err != nil {
		log.Printf("usage stats encode: %v", err)
		return
	}
	req, err := http.NewRequest(http.MethodPost, s.cfg.Endpoint, bytes.NewReader(body))
	if err != nil {
		log.Printf("usage stats request: %v", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(s.cfg.APIKey) != "" {
		req.Header.Set("Authorization", "Bearer "+s.cfg.APIKey)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		log.Printf("usage stats send %q: %v", event.Name, err)
		return
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		log.Printf("usage stats send %q: status %s", event.Name, resp.Status)
	}
}

func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	s.once.Do(func() { close(s.stop) })
	select {
	case <-s.done:
	case <-time.After(s.cfg.Timeout + time.Second):
	}
	return nil
}

func (s *Service) TrustProxyHeaders() bool {
	return s != nil && s.cfg.TrustProxyHeaders
}

// HashUserID avoids sending account names or emails to a product analytics
// endpoint while still allowing distinct-user counts.
func HashUserID(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
