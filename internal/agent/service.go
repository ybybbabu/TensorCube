// Package agent contains the transport-independent Agent runtime.
package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"

	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/skills"
)

var (
	ErrSessionNotFound = errors.New("agent: session not found")
	ErrEmptyPrompt     = errors.New("agent: prompt is empty")
)

// Event is the transport-independent stream emitted by a text Agent session.
type Event struct {
	Delta           string
	Thought         string
	Retry           *provider.RetryStatus
	Done            bool
	Err             error
	ToolCall        *provider.ToolCall
	ToolResult      *provider.ToolResult
	ApprovalRequest *provider.ApprovalRequest
	Plan            *provider.PlanUpdate
}

// SessionSpec contains the portable portion of an ACP session setup request.
type SessionSpec struct {
	OwnerID               string
	AgentID               string
	WorkingDir            string
	AdditionalDirectories []string
	SystemPrompt          string
	MCPServers            []provider.MCPServerConfig
	ShellNetwork          string
	SSHAccess             string
	FileAccess            provider.FileAccessPolicy
	HistoryMode           string
	Provider              *provider.LLMProviderConfig
}

type session struct {
	id                    string
	agentID               string
	ownerID               string
	workingDir            string
	additionalDirectories []string
	systemPrompt          string
	mcpServers            []provider.MCPServerConfig
	shellNetwork          string
	sshAccess             string
	fileAccess            provider.FileAccessPolicy
	historyMode           string
	provider              *provider.LLMProviderConfig
	history               []string
	messages              []provider.Message
	active                *activeTurn
}

type activeTurn struct {
	cancel context.CancelFunc
}

// Service owns text sessions and delegates model execution to AgentRuntime.
// It deliberately has no HTTP, WebSocket or stdio knowledge.
type Service struct {
	runtime provider.AgentRuntime
	skills  *skills.Catalog

	mu       sync.Mutex
	sessions map[string]*session
}

func NewService(runtime provider.AgentRuntime) *Service {
	catalog, _ := skills.NewUserCatalog()
	return &Service{runtime: runtime, skills: catalog, sessions: make(map[string]*session)}
}

type mcpSessionConfigurer interface {
	ConfigureMCP(key, accountKey string, servers []provider.MCPServerConfig, network string, access provider.FileAccessPolicy)
}

func (s *Service) NewSession(_ context.Context, spec SessionSpec) (string, error) {
	id, err := newID("sess")
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.sessions[id] = &session{
		id:                    id,
		agentID:               spec.AgentID,
		ownerID:               spec.OwnerID,
		workingDir:            spec.WorkingDir,
		additionalDirectories: append([]string(nil), spec.AdditionalDirectories...),
		systemPrompt:          spec.SystemPrompt,
		mcpServers:            append([]provider.MCPServerConfig(nil), spec.MCPServers...),
		shellNetwork:          provider.NormalizeSandboxNetwork(spec.ShellNetwork),
		sshAccess:             provider.NormalizeSSHAccess(spec.SSHAccess), fileAccess: spec.FileAccess,
		historyMode: provider.NormalizeHistoryMode(spec.HistoryMode),
		provider:    cloneProvider(spec.Provider),
	}
	s.mu.Unlock()
	if mcp, ok := s.runtime.(mcpSessionConfigurer); ok {
		mcp.ConfigureMCP(id, "", spec.MCPServers, spec.ShellNetwork, spec.FileAccess)
	}
	return id, nil
}

func (s *Service) LoadSession(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sessions[id]; !ok {
		return ErrSessionNotFound
	}
	return nil
}

// Prompt streams one response. The callback is invoked in order and may block
// while a transport writes a notification to its client.
func (s *Service) Prompt(ctx context.Context, id string, prompt string, emit func(Event) error) error {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return ErrEmptyPrompt
	}
	originalPrompt := prompt

	s.mu.Lock()
	sess, ok := s.sessions[id]
	if !ok {
		s.mu.Unlock()
		return ErrSessionNotFound
	}
	if sess.active != nil {
		sess.active.cancel()
	}
	turnCtx, cancel := context.WithCancel(ctx)
	turn := &activeTurn{cancel: cancel}
	sess.active = turn
	history := append([]string(nil), sess.history...)
	systemPrompt := sess.systemPrompt
	workingDir := sess.workingDir
	additionalDirectories := append([]string(nil), sess.additionalDirectories...)
	mcpServers := append([]provider.MCPServerConfig(nil), sess.mcpServers...)
	shellNetwork := sess.shellNetwork
	sshAccess := sess.sshAccess
	fileAccess := sess.fileAccess
	selectedProvider := cloneProvider(sess.provider)
	modelHistory := append([]provider.Message{}, sess.messages...)
	modelHistory = provider.CloseInterruptedToolCalls(modelHistory)
	if sess.messages == nil {
		modelHistory = provider.LegacyMessages(history)
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if current, exists := s.sessions[id]; exists && current.active == turn {
			current.active = nil
		}
		s.mu.Unlock()
		cancel()
	}()

	var activeSkills []string
	var activeSkillInstructions string
	if s.skills != nil {
		resolved, names, instructions, err := s.skills.ResolvePromptWithInstructions(prompt)
		if err != nil {
			return err
		}
		prompt = resolved
		activeSkills = names
		activeSkillInstructions = instructions
	}
	if err := emit(Event{Delta: "", Done: false}); err != nil {
		return err
	}
	if err := appendHistory(s, id, "user: "+originalPrompt); err != nil {
		return err
	}
	events, err := s.runtime.Run(turnCtx, provider.AgentRequest{
		SystemPrompt:            systemPrompt,
		Prompt:                  prompt,
		ActiveSkills:            activeSkills,
		ActiveSkillInstructions: activeSkillInstructions,
		SkillRoot:               s.skills.Root(),
		History:                 history,
		Messages:                modelHistory,
		WorkingDir:              workingDir,
		AdditionalDirectories:   additionalDirectories,
		MCPServers:              mcpServers,
		MCPKey:                  id,
		Provider:                selectedProvider,
		Model:                   providerModel(selectedProvider),
		SandboxNetwork:          shellNetwork,
		SSHAccess:               sshAccess, FileAccess: fileAccess,
		HistoryMode: sess.historyMode,
	})
	if err != nil {
		return err
	}
	var assistant strings.Builder
	for {
		select {
		case <-turnCtx.Done():
			return turnCtx.Err()
		case event, ok := <-events:
			if !ok {
				if err := turnCtx.Err(); err != nil {
					return err
				}
				if assistant.Len() > 0 {
					if err := appendHistory(s, id, "assistant: "+assistant.String()); err != nil {
						return err
					}
				}
				return emit(Event{Done: true})
			}
			if event.Err != nil {
				return event.Err
			}
			if event.ModelMessages != nil {
				s.mu.Lock()
				if sess.active == turn {
					sess.messages = append(append([]provider.Message{}, modelHistory...), event.ModelMessages...)
				}
				s.mu.Unlock()
			}
			if event.Delta != "" {
				assistant.WriteString(event.Delta)
				if err := emit(Event{Delta: event.Delta}); err != nil {
					return err
				}
			}
			if event.Thought != "" {
				if err := emit(Event{Thought: event.Thought}); err != nil {
					return err
				}
			}
			if event.Retry != nil {
				if err := emit(Event{Retry: event.Retry}); err != nil {
					return err
				}
			}
			if event.ToolCall != nil {
				if err := emit(Event{ToolCall: event.ToolCall}); err != nil {
					return err
				}
			}
			if event.ToolResult != nil {
				if err := emit(Event{ToolResult: event.ToolResult}); err != nil {
					return err
				}
			}
			if event.ApprovalRequest != nil {
				if err := emit(Event{ApprovalRequest: event.ApprovalRequest}); err != nil {
					return err
				}
			}
			if event.Done {
				if assistant.Len() > 0 {
					if err := appendHistory(s, id, "assistant: "+assistant.String()); err != nil {
						return err
					}
				}
				return emit(Event{Done: true})
			}
		}
	}
}

func cloneProvider(selected *provider.LLMProviderConfig) *provider.LLMProviderConfig {
	if selected == nil {
		return nil
	}
	copy := *selected
	if selected.Models != nil {
		copy.Models = append([]byte(nil), selected.Models...)
	}
	return &copy
}

func providerModel(selected *provider.LLMProviderConfig) string {
	if selected == nil {
		return ""
	}
	return selected.Model
}

func (s *Service) Cancel(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return ErrSessionNotFound
	}
	if sess.active != nil {
		sess.active.cancel()
		sess.active = nil
	}
	return nil
}

func appendHistory(s *Service, id string, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return ErrSessionNotFound
	}
	sess.history = append(sess.history, value)
	return nil
}

func newID(prefix string) (string, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return prefix + "_" + hex.EncodeToString(raw[:]), nil
}
