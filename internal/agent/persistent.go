package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"

	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/branding"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/skills"
)

// PersistentService adapts the storage-free AgentRuntime to the product
// Conversation model. The runtime can be replaced or restarted without
// making its in-memory session history authoritative.
type PersistentService struct {
	conversations       *conversation.Service
	runtime             provider.AgentRuntime
	skills              *skills.Catalog
	ownerID             string
	defaultSystemPrompt string
	// outputDefault is the process-wide llm.max_output_tokens fallback used
	// when a conversation's selected model does not set its own limit.
	outputDefault int

	mu       sync.Mutex
	sessions map[string]*persistentSession
}

type persistentSession struct {
	conversationID        string
	agentID               string
	ownerID               string
	systemPrompt          string
	workingDir            string
	additionalDirectories []string
	mcpServers            []provider.MCPServerConfig
	shellNetwork          string
	sshAccess             string
	fileAccess            provider.FileAccessPolicy
	provider              *provider.LLMProviderConfig
	cancel                context.CancelFunc
}

// NewPersistentService creates an Agent Service whose ACP sessions are backed
// by durable Conversations and Messages.
func NewPersistentService(conversations *conversation.Service, runtime provider.AgentRuntime, ownerID string) *PersistentService {
	return NewPersistentServiceWithSystemPrompt(conversations, runtime, ownerID, "You are a helpful AI agent.")
}

// NewPersistentServiceWithSystemPrompt creates a persistent service with the
// configured fallback used only by legacy sessions that have no stored prompt.
func NewPersistentServiceWithSystemPrompt(conversations *conversation.Service, runtime provider.AgentRuntime, ownerID, systemPrompt string) *PersistentService {
	return NewPersistentServiceWithConfig(conversations, runtime, ownerID, systemPrompt, 0)
}

// NewPersistentServiceWithConfig also carries the process-wide output-token
// default from llm.max_output_tokens. Zero falls back to the provider constant.
func NewPersistentServiceWithConfig(conversations *conversation.Service, runtime provider.AgentRuntime, ownerID, systemPrompt string, outputDefault int) *PersistentService {
	if strings.TrimSpace(ownerID) == "" {
		ownerID = "local"
	}
	if strings.TrimSpace(systemPrompt) == "" {
		systemPrompt = "You are a helpful AI agent."
	}
	return &PersistentService{
		conversations: conversations,
		runtime:       runtime,
		outputDefault: outputDefault,
		skills: func() *skills.Catalog {
			catalog, _ := skills.NewUserCatalog()
			return catalog
		}(),
		ownerID:             ownerID,
		defaultSystemPrompt: systemPrompt,
		sessions:            make(map[string]*persistentSession),
	}
}

func (s *PersistentService) NewSession(ctx context.Context, spec SessionSpec) (string, error) {
	if s == nil || s.conversations == nil || s.runtime == nil {
		return "", errors.New("agent: persistent service is not configured")
	}
	ownerID := s.ownerID
	if strings.TrimSpace(spec.OwnerID) != "" {
		ownerID = spec.OwnerID
	}
	_, err := s.conversations.SaveUserRuntimeSettings(ctx, ownerID, conversation.CreateAgentInput{
		Name: branding.Name(), Description: branding.Name() + " native ACP service",
		SystemPrompt: spec.SystemPrompt, MCPServers: append([]provider.MCPServerConfig(nil), spec.MCPServers...), ShellNetwork: spec.ShellNetwork,
		SSHAccess: spec.SSHAccess, FileAccess: spec.FileAccess,
	})
	if err != nil {
		return "", err
	}
	agentProfile, err := s.conversations.RuntimeAgent(ctx, ownerID)
	if err != nil {
		return "", err
	}
	conv, err := s.conversations.StartConversation(ctx, ownerID, agentProfile.ID, "New conversation", conversation.Workspace{
		PrimaryWorkingDir:     spec.WorkingDir,
		AdditionalWorkingDirs: append([]string(nil), spec.AdditionalDirectories...),
	})
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.sessions[conv.ID] = &persistentSession{
		conversationID:        conv.ID,
		agentID:               agentProfile.ID,
		ownerID:               ownerID,
		systemPrompt:          spec.SystemPrompt,
		workingDir:            spec.WorkingDir,
		additionalDirectories: append([]string(nil), spec.AdditionalDirectories...),
		mcpServers:            append([]provider.MCPServerConfig(nil), spec.MCPServers...),
		shellNetwork:          provider.NormalizeSandboxNetwork(spec.ShellNetwork),
		sshAccess:             provider.NormalizeSSHAccess(spec.SSHAccess), fileAccess: spec.FileAccess,
		provider: cloneProvider(spec.Provider),
	}
	s.mu.Unlock()
	if mcp, ok := s.runtime.(mcpSessionConfigurer); ok {
		mcp.ConfigureMCP(conv.ID, agentProfile.ID, spec.MCPServers, spec.ShellNetwork, spec.FileAccess)
	}
	return conv.ID, nil
}

func (s *PersistentService) LoadSession(ctx context.Context, id string) error {
	return s.loadSession(ctx, id, SessionSpec{})
}

// LoadSessionWithSpec restores durable session settings and applies the
// provider selected by the current client when one is supplied.
func (s *PersistentService) LoadSessionWithSpec(ctx context.Context, id string, spec SessionSpec) error {
	return s.loadSession(ctx, id, spec)
}

func (s *PersistentService) loadSession(ctx context.Context, id string, spec SessionSpec) error {
	if s == nil || s.conversations == nil {
		return errors.New("agent: persistent service is not configured")
	}
	ownerID := s.requestOwner(ctx)
	conv, err := s.conversations.GetConversation(ctx, ownerID, id)
	if err != nil {
		return err
	}
	systemPrompt := s.defaultSystemPrompt
	workingDir := conv.PrimaryWorkingDir
	additionalDirectories := append([]string(nil), conv.AdditionalWorkingDirs...)
	var mcpServers []provider.MCPServerConfig
	shellNetwork := "none"
	sshAccess := "none"
	var fileAccess provider.FileAccessPolicy
	var selectedProvider *provider.LLMProviderConfig
	if profile, profileErr := s.conversations.RuntimeAgent(ctx, ownerID); profileErr == nil {
		if profile.SystemPrompt != "" {
			systemPrompt = profile.SystemPrompt
		}
		mcpServers = append([]provider.MCPServerConfig(nil), profile.MCPServers...)
		shellNetwork = profile.ShellNetwork
		sshAccess = profile.SSHAccess
		fileAccess = profile.FileAccess
	}
	if spec.Provider != nil {
		selectedProvider = cloneProvider(spec.Provider)
		selectedProvider.ProcessOutputDefault = s.outputDefault
	} else if conv.ModelProviderID != "" && conv.ModelID != "" {
		if configured, providerErr := s.conversations.GetModelProvider(ctx, ownerID, conv.ModelProviderID); providerErr == nil {
			selectedProvider = &provider.LLMProviderConfig{
				ID:              configured.ID,
				Name:            configured.Name,
				Protocol:        configured.Protocol,
				BaseURL:         configured.BaseURL,
				APIKey:          configured.APIKey,
				Model:           conv.ModelID,
				ReasoningEffort: conv.ReasoningEffort,
			}
			selectedProvider.ProcessOutputDefault = s.outputDefault
			// The catalog entry is the per-model authority: its reasoning and
			// output limits win over any stale conversation-level value.
			if definition, ok := configured.FindModelDefinition(conv.ModelID); ok {
				if definition.ReasoningEffort != "" && selectedProvider.ReasoningEffort == "" {
					selectedProvider.ReasoningEffort = definition.ReasoningEffort
				}
				if definition.MaxContextTokens > 0 {
					selectedProvider.MaxContextTokens = definition.MaxContextTokens
				}
				if definition.MaxOutputTokens > 0 {
					selectedProvider.MaxOutputTokens = definition.MaxOutputTokens
				}
			}
		}
	}
	s.mu.Lock()
	s.sessions[id] = &persistentSession{conversationID: conv.ID, agentID: conv.AgentID, ownerID: conv.OwnerID, systemPrompt: systemPrompt, workingDir: workingDir, additionalDirectories: additionalDirectories, mcpServers: mcpServers, shellNetwork: shellNetwork, sshAccess: sshAccess, fileAccess: fileAccess, provider: selectedProvider}
	s.mu.Unlock()
	return nil
}

func (s *PersistentService) Prompt(ctx context.Context, id string, prompt string, emit func(Event) error) error {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return ErrEmptyPrompt
	}
	originalPrompt := prompt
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
	s.mu.Lock()
	session, ok := s.sessions[id]
	if !ok {
		s.mu.Unlock()
		if err := s.LoadSession(ctx, id); err != nil {
			return ErrSessionNotFound
		}
		s.mu.Lock()
		session = s.sessions[id]
	}
	if session.ownerID != s.requestOwner(ctx) {
		s.mu.Unlock()
		return ErrSessionNotFound
	}
	if session.cancel != nil {
		session.cancel()
	}
	turnCtx, cancel := context.WithCancel(ctx)
	session.cancel = cancel
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if current := s.sessions[id]; current == session {
			current.cancel = nil
		}
		s.mu.Unlock()
		cancel()
	}()

	messages, err := s.conversations.ListMessages(turnCtx, session.conversationID)
	if err != nil {
		return err
	}
	turn, err := s.conversations.StartTurn(turnCtx, session.conversationID)
	if err != nil {
		return err
	}
	profile, err := s.conversations.RuntimeAgent(turnCtx, session.ownerID)
	if err != nil {
		_ = s.conversations.FailTurn(context.Background(), turn, "settings", err.Error())
		return err
	}
	history := make([]string, 0, len(messages))
	for _, message := range messages {
		history = append(history, message.Role+": "+message.Text)
	}
	if err := s.conversations.AppendStructuredMessage(turnCtx, conversation.Message{
		ConversationID: session.conversationID,
		TurnID:         turn.ID,
		Kind:           conversation.MessageKindUser,
		Role:           "user",
		Text:           originalPrompt,
		Status:         "completed",
	}); err != nil {
		_ = s.conversations.FailTurn(context.Background(), turn, "storage", err.Error())
		return err
	}
	s.conversations.AutoTitle(turnCtx, session.ownerID, session.conversationID, originalPrompt)

	events, err := s.runtime.Run(turnCtx, provider.AgentRequest{
		OwnerID:                 session.ownerID,
		ConversationID:          session.conversationID,
		SystemPrompt:            session.systemPrompt,
		Prompt:                  prompt,
		ActiveSkills:            activeSkills,
		ActiveSkillInstructions: activeSkillInstructions,
		SkillRoot:               s.skills.Root(),
		History:                 history,
		Messages:                conversation.ModelHistoryWithMode(messages, profile.HistoryMode),
		WorkingDir:              session.workingDir,
		AdditionalDirectories:   append([]string(nil), session.additionalDirectories...),
		MCPServers:              append([]provider.MCPServerConfig(nil), session.mcpServers...),
		MCPKey:                  session.conversationID,
		MCPAccountKey:           profile.ID,
		MCPFileAccess:           &session.fileAccess,
		Provider:                cloneProvider(session.provider),
		Model:                   providerModel(session.provider),
		SandboxNetwork:          session.shellNetwork,
		SSHAccess:               session.sshAccess, FileAccess: profile.FileAccess,
		HistoryMode: profile.HistoryMode,
	})
	if err != nil {
		_ = s.conversations.FailTurn(context.Background(), turn, "runtime", err.Error())
		return err
	}
	var tokenUsage *provider.ContextUsage
	var stepText, stepThought strings.Builder
	stepIndex := 0
	structuredSeen := false
	persistSyntheticStep := func(statusText string, terminal bool) error {
		if structuredSeen {
			return nil
		}
		if stepText.Len() == 0 && stepThought.Len() == 0 {
			return nil
		}
		stepIndex++
		stepID := turn.ID + ":step:" + strconv.Itoa(stepIndex)
		message := provider.Message{Role: "assistant", Text: stepText.String(), ReasoningSummary: stepThought.String()}
		raw, err := json.Marshal(provider.StoredMessageEnvelope{
			Version:    provider.StoredMessageSchemaVersion,
			Kind:       "assistant_step",
			StepID:     stepID,
			StepIndex:  stepIndex,
			Message:    message,
			TokenUsage: tokenUsage,
			Terminal:   terminal,
		})
		if err != nil {
			return err
		}
		return s.conversations.UpsertStructuredMessage(context.Background(), conversation.Message{
			ConversationID: session.conversationID,
			TurnID:         turn.ID,
			Kind:           conversation.MessageKindAssistantStep,
			StepID:         stepID,
			StepIndex:      stepIndex,
			Role:           "assistant",
			Text:           message.Text,
			Metadata:       string(raw),
			Status:         "completed",
		})
	}
	for {
		select {
		case <-turnCtx.Done():
			_ = s.conversations.CancelTurn(context.Background(), turn)
			return turnCtx.Err()
		case event, open := <-events:
			if !open {
				if err := turnCtx.Err(); err != nil {
					_ = s.conversations.CancelTurn(context.Background(), turn)
					return err
				}
				err := errors.New("agent runtime stream closed before completion")
				if persistErr := persistSyntheticStep("", false); persistErr != nil {
					_ = s.conversations.FailTurn(context.Background(), turn, "storage", persistErr.Error())
					return persistErr
				}
				_ = s.conversations.FailTurn(context.Background(), turn, "runtime", err.Error())
				return err
			}
			if event.Err != nil {
				if err := persistSyntheticStep("",
					false); err != nil {
					_ = s.conversations.FailTurn(context.Background(), turn, "storage", err.Error())
					return err
				}
				_ = s.conversations.FailTurn(context.Background(), turn, "runtime", event.Err.Error())
				return event.Err
			}
			if event.ContextUsage != nil {
				tokenUsage = event.ContextUsage
			}
			stepText.WriteString(event.Delta)
			stepThought.WriteString(event.Thought)
			if event.ModelMessages != nil {
				structuredSeen = true
				rows, err := conversation.StructuredModelMessages(turn.ID, event.ModelMessages, tokenUsage)
				if err != nil {
					_ = s.conversations.FailTurn(context.Background(), turn, "storage", err.Error())
					return err
				}
				for _, row := range rows {
					if row.Kind == conversation.MessageKindUser {
						continue
					}
					// The snapshot is authoritative: a step that only called
					// tools has no text. stepText is the whole turn's streamed
					// text, so filling it in would fabricate a message the model
					// never sent and feed it back as history.
					row.ConversationID = session.conversationID
					if err := s.conversations.UpsertStructuredMessage(context.Background(), row); err != nil {
						_ = s.conversations.FailTurn(context.Background(), turn, "storage", err.Error())
						return err
					}
				}
			}
			if err := emit(Event{
				Delta:           event.Delta,
				Thought:         event.Thought,
				Retry:           event.Retry,
				Done:            event.Done,
				Err:             event.Err,
				ToolCall:        event.ToolCall,
				ToolResult:      event.ToolResult,
				ApprovalRequest: event.ApprovalRequest,
				Plan:            event.Plan,
			}); err != nil {
				_ = s.conversations.FailTurn(context.Background(), turn, "transport", err.Error())
				return err
			}
			if event.Done {
				if err := persistSyntheticStep("", true); err != nil {
					_ = s.conversations.FailTurn(context.Background(), turn, "storage", err.Error())
					return err
				}
				return s.commitAssistant(turnCtx, turn, emit)
			}
		}
	}
}

func (s *PersistentService) commitAssistant(ctx context.Context, turn conversation.Turn, emit func(Event) error) error {
	if err := s.conversations.CompleteTurn(ctx, turn); err != nil {
		return err
	}
	return emit(Event{Done: true})
}
func (s *PersistentService) Cancel(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[id]
	if !ok {
		return ErrSessionNotFound
	}
	if session.ownerID != s.requestOwner(ctx) {
		return ErrSessionNotFound
	}
	if session.cancel != nil {
		session.cancel()
		session.cancel = nil
	}
	return nil
}

func (s *PersistentService) requestOwner(ctx context.Context) string {
	if ownerID := auth.FromContext(ctx).UserID; ownerID != "" {
		return ownerID
	}
	return s.ownerID
}
