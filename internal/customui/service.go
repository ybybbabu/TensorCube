package customui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type Service struct {
	repo Repository
	// embedAllowHosts 是 embed 元素允许嵌入的 host 白名单（部署级设置，
	// 存库、由管理页读写；空列表拒绝所有嵌入）。
	embedAllowHosts []string
	mu              sync.RWMutex
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// LoadInterfaceSettings 从存储读取部署级界面设置到内存缓存。
func (s *Service) LoadInterfaceSettings(ctx context.Context) error {
	if s == nil || s.repo == nil {
		return nil
	}
	settings, err := s.repo.GetInterfaceSettings(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.embedAllowHosts = settings.EmbedAllowHosts
	s.mu.Unlock()
	return nil
}

// GetInterfaceSettings 返回当前设置。
func (s *Service) GetInterfaceSettings(ctx context.Context) (InterfaceSettings, error) {
	if s == nil || s.repo == nil {
		return InterfaceSettings{}, errors.New("interface service is unavailable")
	}
	return s.repo.GetInterfaceSettings(ctx)
}

// UpdateEmbedAllowHosts 校验并保存新的 host 白名单，随后刷新内存缓存。
func (s *Service) UpdateEmbedAllowHosts(ctx context.Context, hosts []string) (InterfaceSettings, error) {
	if s == nil || s.repo == nil {
		return InterfaceSettings{}, errors.New("interface service is unavailable")
	}
	normalized := make([]string, 0, len(hosts))
	for _, host := range hosts {
		host = strings.ToLower(strings.TrimSpace(host))
		if host == "" {
			continue
		}
		if len(host) > 253 || strings.ContainsAny(host, " /?#") {
			return InterfaceSettings{}, fmt.Errorf("%w: invalid embed host %q", ErrInvalidRequest, host)
		}
		if !slices.Contains(normalized, host) {
			normalized = append(normalized, host)
		}
	}
	settings, err := s.repo.SaveInterfaceSettings(ctx, InterfaceSettings{
		EmbedAllowHosts: normalized,
		UpdatedAt:       time.Now().UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return InterfaceSettings{}, err
	}
	s.mu.Lock()
	s.embedAllowHosts = normalized
	s.mu.Unlock()
	return settings, nil
}

func (s *Service) Create(ctx context.Context, ownerID, name, description, schemaJSON string) (Interface, error) {
	if s == nil || s.repo == nil {
		return Interface{}, errors.New("interface service is unavailable")
	}
	name = strings.TrimSpace(name)
	if ownerID == "" || name == "" {
		return Interface{}, ErrInvalidRequest
	}
	schemaJSON, err := normalizeSchema(schemaJSON)
	if err != nil {
		return Interface{}, err
	}
	// Host allow-listing is enforced at render time, not save time: the agent
	// can record an embed for a host the user has not allow-listed yet, and
	// the UI shows a hint instead of a rejected create.
	now := time.Now().UTC()
	return s.repo.CreateInterface(ctx, Interface{
		ID: uuid.NewString(), OwnerID: ownerID, Name: name, Description: strings.TrimSpace(description),
		SchemaJSON: schemaJSON, Version: 1, CreatedAt: now, UpdatedAt: now,
	})
}

func (s *Service) Get(ctx context.Context, ownerID, id string) (Interface, error) {
	if s == nil || s.repo == nil {
		return Interface{}, errors.New("interface service is unavailable")
	}
	if ownerID == "" || strings.TrimSpace(id) == "" {
		return Interface{}, ErrInvalidRequest
	}
	return s.repo.GetInterface(ctx, ownerID, id)
}

func (s *Service) List(ctx context.Context, ownerID string) ([]Interface, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("interface service is unavailable")
	}
	if ownerID == "" {
		return nil, ErrInvalidRequest
	}
	return s.repo.ListInterfaces(ctx, ownerID)
}

func (s *Service) Update(ctx context.Context, ownerID, id, name, description, schemaJSON string, version *int64) (Interface, error) {
	return s.Patch(ctx, ownerID, id, PatchInput{Name: &name, Description: &description, SchemaJSON: &schemaJSON, Version: version})
}

func (s *Service) Patch(ctx context.Context, ownerID, id string, input PatchInput) (Interface, error) {
	current, err := s.Get(ctx, ownerID, id)
	if err != nil {
		return Interface{}, err
	}
	if input.Version != nil && *input.Version != current.Version {
		return Interface{}, ErrConflict
	}
	if input.Name != nil {
		current.Name = strings.TrimSpace(*input.Name)
		if current.Name == "" {
			return Interface{}, ErrInvalidRequest
		}
	}
	if input.Description != nil {
		current.Description = strings.TrimSpace(*input.Description)
	}
	if input.SchemaJSON != nil {
		current.SchemaJSON, err = normalizeSchema(*input.SchemaJSON)
		if err != nil {
			return Interface{}, err
		}
	}
	current.Version++
	current.UpdatedAt = time.Now().UTC()
	return s.repo.UpdateInterface(ctx, current)
}

func (s *Service) Delete(ctx context.Context, ownerID, id string) error {
	if s == nil || s.repo == nil {
		return errors.New("interface service is unavailable")
	}
	return s.repo.DeleteInterface(ctx, ownerID, id)
}

func normalizeSchema(raw string) (string, error) {
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return "", ErrInvalidSchema
	}
	normalized, err := json.Marshal(value)
	if err != nil {
		return "", ErrInvalidSchema
	}
	if err := ValidateSchema(string(normalized)); err != nil {
		return "", err
	}
	return string(normalized), nil
}

// CheckEmbedHosts reports the embed hosts in a schema that are not on the
// allow-list. The renderer uses this to show a blocked-embed hint; the hosts
// become renderable the moment the user adds them to the allow-list.
func (s *Service) CheckEmbedHosts(schemaJSON string) []string {
	var root struct {
		Elements []struct {
			Type  string `json:"type"`
			Props struct {
				URL string `json:"url"`
			} `json:"props"`
		} `json:"elements"`
	}
	if err := json.Unmarshal([]byte(schemaJSON), &root); err != nil {
		return nil
	}
	blocked := make([]string, 0, 2)
	for _, element := range root.Elements {
		if element.Type != "embed" || element.Props.URL == "" {
			continue
		}
		if !s.EmbedAllowed(element.Props.URL) && !slices.Contains(blocked, element.Props.URL) {
			blocked = append(blocked, element.Props.URL)
		}
	}
	return blocked
}

// EmbedAllowed reports whether an embed URL's host is on the allow-list.
func (s *Service) EmbedAllowed(rawURL string) bool {
	s.mu.RLock()
	allowed := s.embedAllowHosts
	s.mu.RUnlock()
	return EmbedAllowedHost(rawURL, allowed)
}
