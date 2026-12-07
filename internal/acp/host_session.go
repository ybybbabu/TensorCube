package acp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"voice-agent-system/internal/agent"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/scheduledtask"
	"voice-agent-system/internal/speech"
)

// ConversationService is the conversation surface the ACP translation layer
// needs to resolve or create the conversation behind an ACP session.
type ConversationService interface {
	StartConversation(ctx context.Context, ownerID, agentID, title string, workspace ...conversation.Workspace) (conversation.Conversation, error)
	GetConversation(ctx context.Context, ownerID, conversationID string) (conversation.Conversation, error)
	RuntimeAgent(ctx context.Context, ownerID string) (conversation.Agent, error)
}

// TurnStarter starts durable streaming turns through the ConversationHost.
// conversationhost.Host satisfies it; the handle is the shared session
// surface defined by the scheduledtask package.
type TurnStarter interface {
	StartStreamingTurn(ctx context.Context, auth contracts.AuthContext, input speech.StartTurnInput) (scheduledtask.TurnSessionHandle, error)
}

// TurnCanceller stops the in-process turn currently writing to a
// conversation; the UI stop path uses the same host method.
type TurnCanceller interface {
	CancelConversationTurn(ctx context.Context, ownerID, conversationID string) error
}

// HostSessionService implements SessionService by translating ACP sessions
// onto host streaming turns. It replaces PersistentService's execution loop:
// persistence flows through the host turnRecorder, so ACP sessions gain
// partial checkpoints, crash recovery, and event hub publication.
type HostSessionService struct {
	host          TurnStarter
	canceller     TurnCanceller
	conversations ConversationService
	defaultOwner  string
	mcp           *agent.MCPManager

	mu       sync.Mutex
	sessions map[string]*hostSession
}

func (s *HostSessionService) SetMCPManager(manager *agent.MCPManager) {
	s.mcp = manager
}

var _ SessionService = (*HostSessionService)(nil)

// NewHostSessionService wires the translation layer. defaultOwner applies
// when a client does not authenticate (agentd local mode).
func NewHostSessionService(host TurnStarter, canceller TurnCanceller, conversations ConversationService, defaultOwner string) *HostSessionService {
	return &HostSessionService{
		host:          host,
		canceller:     canceller,
		conversations: conversations,
		defaultOwner:  defaultOwner,
		sessions:      make(map[string]*hostSession),
	}
}

// hostSession maps an ACP session id onto the durable conversation that
// backs it plus the spec snapshot the turn needs.
type hostSession struct {
	id             string
	conversationID string
	ownerID        string
	spec           agent.SessionSpec
}

func (s *HostSessionService) ownerFor(ctx context.Context, spec agent.SessionSpec) string {
	if id := auth.FromContext(ctx).UserID; id != "" {
		return id
	}
	if id := strings.TrimSpace(spec.OwnerID); id != "" {
		return id
	}
	return s.defaultOwner
}

func cloneLLMProvider(src *provider.LLMProviderConfig) *provider.LLMProviderConfig {
	if src == nil {
		return nil
	}
	copied := *src
	return &copied
}

// NewSession resolves the runtime agent, creates the backing conversation,
// and records the mapping. The conversation is durable; the mapping is
// process-local and re-established through LoadSession.
func (s *HostSessionService) NewSession(ctx context.Context, spec agent.SessionSpec) (string, error) {
	if s.host == nil || s.conversations == nil {
		return "", errors.New("acp: host session service is not configured")
	}
	owner := s.ownerFor(ctx, spec)
	agentProfile, err := s.conversations.RuntimeAgent(ctx, owner)
	if err != nil {
		return "", err
	}
	title := "New conversation"
	conv, err := s.conversations.StartConversation(ctx, owner, agentProfile.ID, title, conversation.Workspace{
		PrimaryWorkingDir:     spec.WorkingDir,
		AdditionalWorkingDirs: append([]string(nil), spec.AdditionalDirectories...),
	})
	if err != nil {
		return "", err
	}
	s.mcp.ConfigureSession(conv.ID, agentProfile.ID, spec.MCPServers, agentProfile.ShellNetwork, agentProfile.FileAccess)
	session := &hostSession{
		id:             conv.ID,
		conversationID: conv.ID,
		ownerID:        owner,
		spec:           spec,
	}
	s.mu.Lock()
	s.sessions[session.id] = session
	s.mu.Unlock()
	return session.id, nil
}

// LoadSession re-attaches an ACP session id to its conversation.
func (s *HostSessionService) LoadSession(ctx context.Context, id string) error {
	return s.LoadSessionWithSpec(ctx, id, agent.SessionSpec{})
}

// LoadSessionWithSpec re-attaches with an optional owner override.
func (s *HostSessionService) LoadSessionWithSpec(ctx context.Context, id string, spec agent.SessionSpec) error {
	owner := s.ownerFor(ctx, spec)
	if s.mcp != nil && spec.MCPServers != nil && s.conversations != nil {
		if _, err := s.conversations.GetConversation(ctx, owner, id); err != nil {
			return agent.ErrSessionNotFound
		}
		profile, err := s.conversations.RuntimeAgent(ctx, owner)
		if err != nil {
			return err
		}
		s.mcp.ConfigureSession(id, profile.ID, spec.MCPServers, profile.ShellNetwork, profile.FileAccess)
	}
	s.mu.Lock()
	if current, ok := s.sessions[id]; ok && current.ownerID == owner {
		if spec.MCPServers != nil || spec.Provider != nil {
			updated := *current
			updated.spec = spec
			s.sessions[id] = &updated
		}
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	if s.conversations == nil {
		return agent.ErrSessionNotFound
	}
	if _, err := s.conversations.GetConversation(ctx, owner, id); err != nil {
		return agent.ErrSessionNotFound
	}
	s.mu.Lock()
	s.sessions[id] = &hostSession{id: id, conversationID: id, ownerID: owner, spec: spec}
	s.mu.Unlock()
	return nil
}

// Prompt runs one turn through the host and translates the host event stream
// into the agent.Event emit the ACP server expects. Persistence, approval,
// cancellation, and checkpointing belong to the host.
func (s *HostSessionService) Prompt(ctx context.Context, id string, prompt string, emit func(agent.Event) error) error {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return agent.ErrEmptyPrompt
	}
	s.mu.Lock()
	session, ok := s.sessions[id]
	s.mu.Unlock()
	if owner := auth.FromContext(ctx).UserID; ok && owner != "" && owner != session.ownerID {
		return agent.ErrSessionNotFound
	}
	if !ok {
		if err := s.LoadSession(ctx, id); err != nil {
			return err
		}
		s.mu.Lock()
		session = s.sessions[id]
		s.mu.Unlock()
	}
	if s.host == nil {
		return errors.New("acp: host session service is not configured")
	}

	terminal := make(chan agent.Event, 2)
	// The sink translates the host's contract events into agent events. The
	// approval path stays interactive: the ACP server injects the requester
	// into ctx, and the host's approval handler consults it.
	sink := func(eventCtx context.Context, event contracts.Event) error {
		switch event.Type {
		case contracts.EventLLMDelta:
			if payload, ok := event.Payload.(contracts.LLMDeltaPayload); ok {
				return emit(agent.Event{Delta: payload.Text})
			}
		case contracts.EventLLMThoughtDelta:
			if payload, ok := event.Payload.(contracts.LLMDeltaPayload); ok {
				return emit(agent.Event{Thought: payload.Text})
			}
		case contracts.EventLLMRetryStatus:
			if payload, ok := event.Payload.(contracts.LLMRetryStatusPayload); ok {
				return emit(agent.Event{Retry: &provider.RetryStatus{
					Attempt: payload.Attempt, MaxAttempts: payload.MaxAttempts,
					Message: payload.Message, ResetOutput: payload.ResetOutput,
				}})
			}
		case contracts.EventToolCall:
			if payload, ok := event.Payload.(contracts.ToolCallPayload); ok {
				return emit(agent.Event{ToolCall: &provider.ToolCall{
					ID: payload.ID, Name: payload.Name, Arguments: rawArguments(payload.Arguments),
				}})
			}
		case contracts.EventToolResult:
			if payload, ok := event.Payload.(contracts.ToolResultPayload); ok {
				return emit(agent.Event{ToolResult: &provider.ToolResult{
					ID: payload.ID, Name: payload.Name, Arguments: rawArguments(payload.Arguments),
					Content: payload.Content, IsError: payload.IsError,
				}})
			}
		case contracts.EventToolApprovalRequested:
			if payload, ok := event.Payload.(contracts.ToolApprovalPayload); ok {
				return emit(agent.Event{ApprovalRequest: &provider.ApprovalRequest{
					ID: payload.ID, ToolName: payload.Name, Description: payload.Description,
					Arguments: rawArguments(payload.Arguments),
				}})
			}
		case contracts.EventPlanUpdated:
			if payload, ok := event.Payload.(contracts.PlanUpdatedPayload); ok {
				steps := make([]provider.PlanStep, 0, len(payload.Steps))
				for _, step := range payload.Steps {
					steps = append(steps, provider.PlanStep{ID: step.ID, Title: step.Title, Status: step.Status, Detail: step.Detail})
				}
				return emit(agent.Event{Plan: &provider.PlanUpdate{Steps: steps, CurrentStepID: payload.CurrentStepID, Note: payload.Note, Revision: payload.Revision}})
			}
		case contracts.EventTurnCompleted:
			// Mirror PersistentService semantics: the emit stream ends with a
			// Done event, and the terminal channel unblocks the prompt call.
			if err := emit(agent.Event{Done: true}); err != nil {
				return err
			}
			select {
			case terminal <- agent.Event{Done: true}:
			default:
			}
		case contracts.EventTurnFailed:
			message := "turn failed"
			if payload, ok := event.Payload.(contracts.TurnFailedPayload); ok && payload.UserMessage != "" {
				message = payload.UserMessage
			}
			select {
			case terminal <- agent.Event{Err: errors.New(message)}:
			default:
			}
		case contracts.EventTurnCanceled:
			select {
			case terminal <- agent.Event{Err: context.Canceled}:
			default:
			}
		}
		return nil
	}

	input := speech.StartTurnInput{
		ConversationID:     session.conversationID,
		TextInput:          prompt,
		OutputMode:         "text",
		EventSink:          sink,
		Provider:           cloneLLMProvider(session.spec.Provider),
		SessionMCPServers:  session.spec.MCPServers,
		SessionMCPKey:      session.conversationID,
		ToolPermissionMode: toolPermissionModeFrom(ctx),
	}
	handle, err := s.host.StartStreamingTurn(ctx, contracts.AuthContext{UserID: session.ownerID}, input)
	if err != nil {
		return err
	}
	defer func() {
		// Terminal events may race the context deadline; closing a finished
		// turn is a no-op.
		_ = handle.Close(context.Background())
	}()
	if err := handle.StartText(prompt); err != nil {
		return err
	}

	select {
	case event := <-terminal:
		if event.Err != nil {
			return event.Err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-handle.Done():
		// Defensive: the turn finalized without a terminal sink event; the
		// recorder already persisted the outcome.
		return nil
	}
}

// Cancel stops the in-flight host turn for the session's conversation.
func (s *HostSessionService) Cancel(ctx context.Context, id string) error {
	s.mu.Lock()
	session, ok := s.sessions[id]
	s.mu.Unlock()
	if owner := auth.FromContext(ctx).UserID; !ok || (owner != "" && owner != session.ownerID) {
		return agent.ErrSessionNotFound
	}
	if s.canceller == nil {
		return errors.New("acp: turn cancellation is unavailable")
	}
	return s.canceller.CancelConversationTurn(ctx, session.ownerID, session.conversationID)
}

// toolPermissionModeFrom reports the approval policy injected by the ACP
// server. ACP clients drive approvals through request_permission, so the
// default mode defers to the host approval handler.
func toolPermissionModeFrom(ctx context.Context) string {
	if permissionRequesterFromContext(ctx) != nil {
		return ""
	}
	// Unattended runs (no interactive requester) auto-approve like scheduled
	// tasks: ACP exec-style clients send prompts that must not block.
	return "full_access"
}

// rawArguments coerces a decoded contract payload argument value back to
// JSON bytes for the provider event structs.
func rawArguments(value any) json.RawMessage {
	if value == nil {
		return nil
	}
	if raw, ok := value.(json.RawMessage); ok {
		return raw
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return encoded
}
