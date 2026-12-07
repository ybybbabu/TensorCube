package conversation

import (
	"context"
	"time"
)

// Repository 定义会话领域的持久化接口。
type Repository interface {
	// CreateAgent 创建 Agent。
	CreateAgent(ctx context.Context, agent Agent) (Agent, error)
	// GetAgent 按归属用户读取 Agent。
	GetAgent(ctx context.Context, ownerID string, agentID string) (Agent, error)
	// CreateConversation 创建会话。
	CreateConversation(ctx context.Context, conv Conversation) (Conversation, error)
	// GetConversation 按归属用户读取会话。
	GetConversation(ctx context.Context, ownerID string, conversationID string) (Conversation, error)
	// ListConversations 按最近消息时间列出用户会话。
	ListConversations(ctx context.Context, ownerID string, includeArchived bool) ([]Conversation, error)
	// UpdateConversation 更新标题、置顶或归档状态。
	UpdateConversation(ctx context.Context, ownerID string, patch ConversationPatch) (Conversation, error)
	// DeleteConversation 删除用户会话。hard 为 true 时连消息与轮次一并物理删除，
	// 否则仅写入软删除标记保留历史以支持审计和恢复。
	DeleteConversation(ctx context.Context, ownerID string, conversationID string, version *int64, hard bool) error
	// CreateTurn 创建交互轮次。
	CreateTurn(ctx context.Context, turn Turn) (Turn, error)
	// UpdateTurn 更新交互轮次。
	UpdateTurn(ctx context.Context, turn Turn) error
	// AppendMessage 追加会话消息。
	AppendMessage(ctx context.Context, msg Message) error
	// ListMessages 按会话列出历史消息。
	ListMessages(ctx context.Context, conversationID string) ([]Message, error)
}

// MessagePage is one backward window of a conversation's history. Rows keep
// chronological order inside the page; HasMore reports whether older rows
// exist before the window's first row.
type MessagePage struct {
	Messages []Message
	HasMore  bool
}

// MessagePageRepository pages through history backwards from the newest row.
// BeforeSequence is an exclusive upper bound on the row's sequence (0 starts
// from the newest row); Limit is the page size. It is optional so legacy
// in-memory adapters remain compatible.
type MessagePageRepository interface {
	ListMessagesPage(ctx context.Context, conversationID string, beforeSequence int64, limit int) (MessagePage, error)
}

// RuntimeSettingsRepository stores the one runtime configuration owned by a
// user. It is optional on Repository so older adapters can remain usable
// behind the compatibility Agent API while new persistence uses this surface.
type RuntimeSettingsRepository interface {
	GetUserRuntimeSettings(context.Context, string) (UserRuntimeSettings, error)
	SaveUserRuntimeSettings(context.Context, UserRuntimeSettings) (UserRuntimeSettings, error)
}

// StartedTurnRepository exposes turns that were still running when the
// process stopped, so startup can close them instead of leaving them stuck.
type StartedTurnRepository interface {
	ListStartedTurns(context.Context) ([]Turn, error)
}

// TeamRepository is the optional persistence surface for the people/team domain.
// It remains separate from the conversation contract so legacy adapters stay valid.
type TeamRepository interface {
	CreatePerson(context.Context, Person) (Person, error)
	UpdatePerson(context.Context, Person) (Person, error)
	DeletePerson(context.Context, string, string) error
	ListPeople(context.Context, string) ([]Person, error)
	CreateTeam(context.Context, Team) (Team, error)
	UpdateTeam(context.Context, Team) (Team, error)
	ListTeams(context.Context, string) ([]Team, error)
	GetTeam(context.Context, string, string) (Team, error)
}

// ModelProviderRepository is optional so legacy in-memory adapters remain
// compatible while SQLite and remote deployments persist provider catalogs.
type ModelProviderRepository interface {
	CreateModelProvider(context.Context, ModelProvider) (ModelProvider, error)
	GetModelProvider(context.Context, string, string) (ModelProvider, error)
	ListModelProviders(context.Context, string) ([]ModelProvider, error)
	UpdateModelProvider(context.Context, ModelProvider) (ModelProvider, error)
	DeleteModelProvider(context.Context, string, string) error
}

type ForkRepository interface {
	ForkConversation(context.Context, string, string, string) (Conversation, error)
}

// MessageRevisionRepository removes a message and everything after it so a
// user can edit a prompt and start a replacement turn without leaving the
// old answer in the durable history.
type MessageRevisionRepository interface {
	TruncateMessagesFrom(context.Context, string, string) error
}

// MessageUpsertRepository updates one structured step or tool record in place.
type MessageUpsertRepository interface {
	UpsertMessage(context.Context, Message) error
}

// ConversationMemberRepository stores conversation-local member snapshots.
// A member may optionally reference a person, but does not require one.
type ConversationMemberRepository interface {
	CreateConversationMember(context.Context, string, string, ConversationMember) (ConversationMember, error)
	ListConversationMembers(context.Context, string, string) ([]ConversationMember, error)
	UpdateConversationMember(context.Context, string, string, ConversationMember) (ConversationMember, error)
	DeleteConversationMember(context.Context, string, string, string) error
	ListMemberDispatchLogs(context.Context, string, string, int) ([]MemberDispatchLog, error)
	CreateMemberDispatchLog(context.Context, string, MemberDispatchLog) (MemberDispatchLog, error)
	UpdateMemberDispatchLog(context.Context, string, MemberDispatchLog) error
	ListDueConversationMembers(context.Context, time.Time, int) ([]ScheduledConversationMember, error)
	UpdateMemberSchedule(context.Context, string, string, string, string, time.Time, time.Time) error
}
