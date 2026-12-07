package acp

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"voice-agent-system/internal/agent"
	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/scheduledtask"
	"voice-agent-system/internal/speech"
)

// fakeHost records StartStreamingTurn calls and lets tests drive the sink.
type fakeHost struct {
	mu       sync.Mutex
	started  []speech.StartTurnInput
	auths    []contracts.AuthContext
	sink     speech.EventSink
	closed   int
	failNext bool
}

func (h *fakeHost) StartStreamingTurn(ctx context.Context, auth contracts.AuthContext, input speech.StartTurnInput) (scheduledtask.TurnSessionHandle, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.started = append(h.started, input)
	h.auths = append(h.auths, auth)
	h.sink = input.EventSink
	return &fakeHandle{host: h}, nil
}

type fakeHandle struct {
	host   *fakeHost
	done   chan struct{}
	texted bool
}

func (f *fakeHandle) StartText(text string) error {
	f.texted = true
	f.host.mu.Lock()
	fail := f.host.failNext
	f.host.mu.Unlock()
	if fail {
		// Fail before any completion events.
		_ = f.host.sink(context.Background(), contracts.Event{Type: contracts.EventTurnFailed, Payload: contracts.TurnFailedPayload{Stage: "runtime", UserMessage: "model exploded"}})
		return nil
	}
	// The host publishes the committed user message, a delta, and completes.
	_ = f.host.sink(context.Background(), contracts.Event{Type: contracts.EventUserMessageCommitted, Payload: contracts.TranscriptPayload{Text: text}})
	_ = f.host.sink(context.Background(), contracts.Event{Type: contracts.EventLLMDelta, Payload: contracts.LLMDeltaPayload{Text: "answer"}})
	_ = f.host.sink(context.Background(), contracts.Event{Type: contracts.EventTurnCompleted})
	if f.done != nil {
		close(f.done)
	}
	return nil
}

func (f *fakeHandle) Done() <-chan struct{} { return f.done }

func (f *fakeHandle) Close(ctx context.Context) error {
	f.host.mu.Lock()
	f.host.closed++
	f.host.mu.Unlock()
	return nil
}

// fakeConversations backs the session mapping.
type fakeConversations struct {
	agent conversation.Agent
}

func (c *fakeConversations) StartConversation(ctx context.Context, ownerID, agentID, title string, workspace ...conversation.Workspace) (conversation.Conversation, error) {
	return conversation.Conversation{ID: "conv_new", OwnerID: ownerID, AgentID: agentID, Title: title}, nil
}

func (c *fakeConversations) GetConversation(ctx context.Context, ownerID, conversationID string) (conversation.Conversation, error) {
	if conversationID == "missing" {
		return conversation.Conversation{}, errors.New("not found")
	}
	return conversation.Conversation{ID: conversationID, OwnerID: ownerID}, nil
}

func (c *fakeConversations) RuntimeAgent(ctx context.Context, ownerID string) (conversation.Agent, error) {
	return c.agent, nil
}

type fakeCanceller struct {
	canceled []string
}

func (f *fakeCanceller) CancelConversationTurn(ctx context.Context, ownerID string, conversationID string) error {
	f.canceled = append(f.canceled, ownerID+"/"+conversationID)
	return nil
}

func newTestHostService() (*HostSessionService, *fakeHost, *fakeCanceller) {
	host := &fakeHost{}
	canceller := &fakeCanceller{}
	service := NewHostSessionService(host, canceller, &fakeConversations{agent: conversation.Agent{ID: "agent_1"}}, "local")
	return service, host, canceller
}

func TestHostSessionPromptTranslatesHostEvents(t *testing.T) {
	service, host, _ := newTestHostService()
	sessionID, err := service.NewSession(context.Background(), agent.SessionSpec{SystemPrompt: "test"})
	if err != nil {
		t.Fatal(err)
	}

	var events []agent.Event
	err = service.Prompt(context.Background(), sessionID, "hello", func(event agent.Event) error {
		events = append(events, event)
		return nil
	})
	if err != nil {
		t.Fatalf("prompt: %v", err)
	}

	// The host received a text-only streaming turn bound to the session's
	// conversation.
	if len(host.started) != 1 {
		t.Fatalf("host starts = %d", len(host.started))
	}
	input := host.started[0]
	if input.ConversationID != "conv_new" || input.TextInput != "hello" || input.OutputMode != "text" {
		t.Fatalf("host input = %+v", input)
	}

	// Events translated: user message is invisible (persistence detail),
	// delta arrives, and Done terminates the prompt.
	var sawDelta, sawDone bool
	for _, event := range events {
		if event.Delta == "answer" {
			sawDelta = true
		}
		if event.Done {
			sawDone = true
		}
	}
	if !sawDelta || !sawDone {
		t.Fatalf("translated events = %#v", events)
	}
}

func TestHostSessionDoesNotOverwriteAccountPermissions(t *testing.T) {
	ctx := context.Background()
	conversations := conversation.NewService(conversation.NewMemoryRepository())
	_, err := conversations.SaveUserRuntimeSettings(ctx, "local", conversation.CreateAgentInput{
		ShellNetwork: "all", SSHAccess: "agent", FileAccess: provider.FileAccessPolicy{Mode: "custom"},
	})
	if err != nil {
		t.Fatal(err)
	}
	host := &fakeHost{}
	service := NewHostSessionService(host, nil, conversations, "local")
	id, err := service.NewSession(ctx, agent.SessionSpec{
		ShellNetwork: "none", SSHAccess: "none", FileAccess: provider.FileAccessPolicy{Mode: "workspace"},
		MCPServers: []provider.MCPServerConfig{{Name: "session-only"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	settings, err := conversations.GetUserRuntimeSettings(ctx, "local")
	if err != nil {
		t.Fatal(err)
	}
	if settings.ShellNetwork != "all" || settings.SSHAccess != "agent" || settings.FileAccess.Mode != "custom" || len(settings.MCPServers) != 0 {
		t.Fatalf("session changed account settings: %#v", settings)
	}
	if err := service.Prompt(ctx, id, "hello", func(agent.Event) error { return nil }); err != nil {
		t.Fatal(err)
	}
	got := host.started[0].SessionMCPServers
	if len(got) != 1 || got[0].Name != "session-only" {
		t.Fatalf("session MCP servers = %#v", got)
	}
}

func TestHostSessionCancelReachesHost(t *testing.T) {
	service, _, canceller := newTestHostService()
	sessionID, err := service.NewSession(context.Background(), agent.SessionSpec{})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Cancel(context.Background(), sessionID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if len(canceller.canceled) != 1 || canceller.canceled[0] != "local/conv_new" {
		t.Fatalf("cancels = %v", canceller.canceled)
	}
}

func TestHostSessionLoadRejectsUnknownConversation(t *testing.T) {
	service, _, _ := newTestHostService()
	if err := service.LoadSession(context.Background(), "missing"); !errors.Is(err, agent.ErrSessionNotFound) {
		t.Fatalf("load missing = %v", err)
	}
}

func TestHostSessionPromptFailurePropagates(t *testing.T) {
	service, host, _ := newTestHostService()
	sessionID, _ := service.NewSession(context.Background(), agent.SessionSpec{})
	// The fake handle replays a failure terminal instead of completion.
	host.mu.Lock()
	host.failNext = true
	host.mu.Unlock()

	err := service.Prompt(context.Background(), sessionID, "boom", func(event agent.Event) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "model exploded") {
		t.Fatalf("prompt error = %v", err)
	}
}

func TestToolPermissionModeDefersToRequester(t *testing.T) {
	if mode := toolPermissionModeFrom(context.Background()); mode != "full_access" {
		t.Fatalf("no requester → full_access, got %q", mode)
	}
	withRequester := withPermissionRequester(context.Background(), stubRequester{})
	if mode := toolPermissionModeFrom(withRequester); mode != "" {
		t.Fatalf("requester present → host approval, got %q", mode)
	}
}

type stubRequester struct{}

func (stubRequester) RequestPermission(context.Context, string, provider.ApprovalRequest) (provider.PermissionDecision, error) {
	return provider.PermissionAllowOnce, nil
}
