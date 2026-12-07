package conversation

import (
	"context"
	"errors"
	"testing"
)

func TestServiceCreatesAgentConversationAndMessages(t *testing.T) {
	repo := NewMemoryRepository()
	svc := NewService(repo)
	ctx := context.Background()

	agent, err := svc.CreateAgent(ctx, "user_1", CreateAgentInput{Name: "Coach", SystemPrompt: "Be direct."})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	conv, err := svc.StartConversation(ctx, "user_1", agent.ID, "Morning")
	if err != nil {
		t.Fatalf("start conversation: %v", err)
	}
	turn, err := svc.StartTurn(ctx, conv.ID)
	if err != nil {
		t.Fatalf("start turn: %v", err)
	}
	if err := svc.AppendMessage(ctx, conv.ID, turn.ID, "user", "hello"); err != nil {
		t.Fatalf("append message: %v", err)
	}
	messages, err := svc.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("list messages: %v", err)
	}
	if len(messages) != 1 || messages[0].Role != "user" {
		t.Fatalf("messages = %#v", messages)
	}
}

func TestServicePersistsToolPermissionModeWhenCreatingConversation(t *testing.T) {
	repo := NewMemoryRepository()
	svc := NewService(repo)
	ctx := context.Background()

	conv, err := svc.StartConversation(ctx, "user_1", "", "Full access", Workspace{
		ToolPermissionMode: "full_access",
	})
	if err != nil {
		t.Fatalf("start conversation: %v", err)
	}
	if conv.ToolPermissionMode != "full_access" {
		t.Fatalf("tool permission mode = %q, want full_access", conv.ToolPermissionMode)
	}
}

func TestServiceCreatesPersistentSideChatWithoutCopyingHistory(t *testing.T) {
	ctx := context.Background()
	svc := NewService(NewMemoryRepository())
	parent, err := svc.StartConversation(ctx, "user_1", "", "Main", Workspace{
		PrimaryWorkingDir:  t.TempDir(),
		ToolPermissionMode: "full_access",
		ModelProviderID:    "provider",
		ModelID:            "model",
	})
	if err != nil {
		t.Fatalf("start parent: %v", err)
	}
	turn, err := svc.StartTurn(ctx, parent.ID)
	if err != nil {
		t.Fatalf("start parent turn: %v", err)
	}
	if err := svc.AppendMessage(ctx, parent.ID, turn.ID, "user", "parent history"); err != nil {
		t.Fatalf("append parent message: %v", err)
	}
	side, err := svc.StartSideConversation(ctx, "user_1", parent.ID, "Side", []SideChatContextItem{{Source: "file", Text: "selected", Path: "main.go"}})
	if err != nil {
		t.Fatalf("start side chat: %v", err)
	}
	if side.Type != "side_chat" || side.ParentConversationID != parent.ID || side.PrimaryWorkingDir != parent.PrimaryWorkingDir || side.ToolPermissionMode != "full_access" {
		t.Fatalf("side chat = %#v", side)
	}
	messages, err := svc.ListMessages(ctx, side.ID)
	if err != nil {
		t.Fatalf("list side messages: %v", err)
	}
	if len(messages) != 0 {
		t.Fatalf("side messages = %#v, want empty history", messages)
	}
	mainItems, err := svc.ListConversations(ctx, "user_1", false)
	if err != nil {
		t.Fatalf("list main conversations: %v", err)
	}
	if len(mainItems) != 1 || mainItems[0].ID != parent.ID {
		t.Fatalf("main conversations = %#v", mainItems)
	}
	sideItems, err := svc.ListSideConversations(ctx, "user_1", parent.ID, false)
	if err != nil {
		t.Fatalf("list side conversations: %v", err)
	}
	if len(sideItems) != 1 || sideItems[0].ID != side.ID {
		t.Fatalf("side conversations = %#v", sideItems)
	}
}

func TestServiceAppliesRealProviderDefaults(t *testing.T) {
	repo := NewMemoryRepository()
	svc := NewService(repo)

	agent, err := svc.CreateAgent(context.Background(), "user_1", CreateAgentInput{Name: "Coach"})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}

	if agent.VoiceConfig != DefaultVoiceConfig {
		t.Fatalf("voice config = %q, want %q", agent.VoiceConfig, DefaultVoiceConfig)
	}
	if agent.ModelConfig != DefaultModelConfig {
		t.Fatalf("model config = %q, want %q", agent.ModelConfig, DefaultModelConfig)
	}
}

func TestServiceRejectsConversationWithMissingAgent(t *testing.T) {
	repo := NewMemoryRepository()
	svc := NewService(repo)
	ctx := context.Background()

	_, err := svc.StartConversation(ctx, "user_1", "missing_agent", "Morning")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("start conversation error = %v, want %v", err, ErrNotFound)
	}
}

func TestServiceCreatesTeamWithNewAndExistingPeople(t *testing.T) {
	ctx := context.Background()
	svc := NewService(NewMemoryRepository())
	existing, err := svc.CreatePerson(ctx, "user_1", "Researcher", "Finds evidence")
	if err != nil {
		t.Fatalf("create person: %v", err)
	}
	team, err := svc.CreateTeam(ctx, "user_1", "Launch", "Coordinates a launch", []TeamMemberInput{
		{PersonID: existing.ID, RoleDescription: "Research lead"},
		{Name: "Writer", Description: "Writes clear copy", RoleDescription: "Delivery lead"},
	})
	if err != nil {
		t.Fatalf("create team: %v", err)
	}
	if len(team.Members) != 2 || team.Members[0].RoleDescription != "Research lead" || team.Members[1].Person.Name != "Writer" {
		t.Fatalf("team members = %#v", team.Members)
	}
	people, err := svc.ListPeople(ctx, "user_1")
	if err != nil || len(people) != 2 {
		t.Fatalf("people = %#v, err = %v", people, err)
	}
	conv, err := svc.StartTeamConversation(ctx, "user_1", team.ID, "", "Launch discussion")
	if err != nil {
		t.Fatalf("start team conversation: %v", err)
	}
	if conv.Type != "team" || conv.TeamID != team.ID {
		t.Fatalf("conversation = %#v", conv)
	}
}

func TestServiceUsesDefaultRoleForTeamMember(t *testing.T) {
	ctx := context.Background()
	svc := NewService(NewMemoryRepository())
	person, err := svc.CreatePerson(ctx, "user_1", "Reviewer", "Reviews decisions")
	if err != nil {
		t.Fatalf("create person: %v", err)
	}

	team, err := svc.CreateTeam(ctx, "user_1", "Review", "", []TeamMemberInput{{PersonID: person.ID}})
	if err != nil {
		t.Fatalf("create team: %v", err)
	}
	if got, want := team.Members[0].RoleDescription, "团队成员"; got != want {
		t.Fatalf("role = %q, want %q", got, want)
	}
}

func TestServiceRejectsConversationBeforeCreateWhenAgentOwnerMismatches(t *testing.T) {
	repo := &ownerMismatchRepository{t: t}
	svc := NewService(repo)
	ctx := context.Background()

	_, err := svc.StartConversation(ctx, "user_2", "agent_1", "Morning")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("start conversation error = %v, want %v", err, ErrNotFound)
	}
	if !repo.getAgentCalled {
		t.Fatal("expected StartConversation to call GetAgent")
	}
}

func TestServiceRejectsMessageWithMissingTurn(t *testing.T) {
	repo := NewMemoryRepository()
	svc := NewService(repo)
	ctx := context.Background()

	agent, err := svc.CreateAgent(ctx, "user_1", CreateAgentInput{Name: "Coach"})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	conv, err := svc.StartConversation(ctx, "user_1", agent.ID, "Morning")
	if err != nil {
		t.Fatalf("start conversation: %v", err)
	}

	err = svc.AppendMessage(ctx, conv.ID, "missing_turn", "user", "hello")
	if !errors.Is(err, ErrInvalidReference) {
		t.Fatalf("append message error = %v, want %v", err, ErrInvalidReference)
	}
}

func TestServiceRevisesConversationHistory(t *testing.T) {
	ctx := context.Background()
	repo := NewMemoryRepository()
	svc := NewService(repo)
	conv, err := svc.StartConversation(ctx, "user_1", "", "Revision")
	if err != nil {
		t.Fatalf("start conversation: %v", err)
	}
	first, err := svc.StartTurn(ctx, conv.ID)
	if err != nil {
		t.Fatalf("start first turn: %v", err)
	}
	for _, item := range []struct{ role, text string }{{"user", "old question"}, {"assistant", "old answer"}} {
		if err := svc.AppendMessage(ctx, conv.ID, first.ID, item.role, item.text); err != nil {
			t.Fatalf("append first turn: %v", err)
		}
	}
	second, err := svc.StartTurn(ctx, conv.ID)
	if err != nil {
		t.Fatalf("start second turn: %v", err)
	}
	if err := svc.AppendMessage(ctx, conv.ID, second.ID, "user", "new question"); err != nil {
		t.Fatalf("append second turn: %v", err)
	}
	messages, err := svc.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("list messages: %v", err)
	}
	if _, err := svc.ReviseConversation(ctx, "user_1", conv.ID, messages[0].ID); err != nil {
		t.Fatalf("revise conversation: %v", err)
	}
	messages, err = svc.ListMessages(ctx, conv.ID)
	if err != nil {
		t.Fatalf("list revised messages: %v", err)
	}
	if len(messages) != 0 {
		t.Fatalf("revised messages = %#v, want none", messages)
	}
}

type ownerMismatchRepository struct {
	t              *testing.T
	getAgentCalled bool
}

func (r *ownerMismatchRepository) CreateAgent(ctx context.Context, agent Agent) (Agent, error) {
	r.t.Fatal("CreateAgent should not be called")
	return Agent{}, nil
}

func (r *ownerMismatchRepository) GetAgent(ctx context.Context, ownerID string, agentID string) (Agent, error) {
	r.getAgentCalled = true
	if ownerID != "user_2" || agentID != "agent_1" {
		r.t.Fatalf("GetAgent(%q, %q), want user_2, agent_1", ownerID, agentID)
	}
	return Agent{}, ErrNotFound
}

func (r *ownerMismatchRepository) CreateConversation(ctx context.Context, conv Conversation) (Conversation, error) {
	r.t.Fatal("CreateConversation should not be called when GetAgent rejects ownership")
	return Conversation{}, nil
}

func (r *ownerMismatchRepository) GetConversation(ctx context.Context, ownerID string, conversationID string) (Conversation, error) {
	r.t.Fatal("GetConversation should not be called")
	return Conversation{}, nil
}

func (r *ownerMismatchRepository) ListConversations(ctx context.Context, ownerID string, includeArchived bool) ([]Conversation, error) {
	r.t.Fatal("ListConversations should not be called")
	return nil, nil
}

func (r *ownerMismatchRepository) UpdateConversation(ctx context.Context, ownerID string, patch ConversationPatch) (Conversation, error) {
	r.t.Fatal("UpdateConversation should not be called")
	return Conversation{}, nil
}

func (r *ownerMismatchRepository) DeleteConversation(ctx context.Context, ownerID string, conversationID string, version *int64, hard bool) error {
	r.t.Fatal("DeleteConversation should not be called")
	return nil
}

func (r *ownerMismatchRepository) CreateTurn(ctx context.Context, turn Turn) (Turn, error) {
	r.t.Fatal("CreateTurn should not be called")
	return Turn{}, nil
}

func (r *ownerMismatchRepository) UpdateTurn(ctx context.Context, turn Turn) error {
	r.t.Fatal("UpdateTurn should not be called")
	return nil
}

func (r *ownerMismatchRepository) AppendMessage(ctx context.Context, msg Message) error {
	r.t.Fatal("AppendMessage should not be called")
	return nil
}

func (r *ownerMismatchRepository) ListMessages(ctx context.Context, conversationID string) ([]Message, error) {
	r.t.Fatal("ListMessages should not be called")
	return nil, nil
}
