package scheduledtask

import (
	"context"
	"time"

	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/speech"
)

const (
	RecurrenceOnce     = "once"
	RecurrenceInterval = "interval"
	RecurrenceCron     = "cron"

	TargetConversation = "conversation"
	TargetProject      = "project"
	TargetNew          = "new_conversation"

	StatusActive    = "active"
	StatusPaused    = "paused"
	StatusCompleted = "completed"
	StatusRunning   = "running"
	StatusError     = "error"
)

type Task struct {
	ID                    string
	OwnerID               string
	Name                  string
	Description           string
	Prompt                string
	Recurrence            string
	IntervalSeconds       int
	CronExpression        string
	Timezone              string
	TargetMode            string
	ConversationID        string
	ProjectPath           string
	AgentID               string
	ModelProviderID       string
	ModelID               string
	ReasoningEffort       string
	PrimaryWorkingDir     string
	AdditionalWorkingDirs []string
	PrimaryMode           string
	AdditionalModes       []string
	MCPServers            []provider.MCPServerConfig
	ActiveSkills          []string
	// ExpectedInterfaceID/Version make interface automations verifiable: the
	// scheduler only reports success after the target version advances.
	ExpectedInterfaceID      string
	ExpectedInterfaceVersion int64
	Status                   string
	NextRunAt                time.Time
	LastRunAt                time.Time
	LastError                string
	RunCount                 int
	CreatedAt                time.Time
	UpdatedAt                time.Time
}

type Run struct {
	ID             string
	TaskID         string
	ConversationID string
	Status         string
	ErrorMessage   string
	StartedAt      time.Time
	CompletedAt    time.Time
}

type Repository interface {
	CreateTask(ctx context.Context, task Task) (Task, error)
	GetTask(ctx context.Context, ownerID, taskID string) (Task, error)
	ListTasks(ctx context.Context, ownerID string) ([]Task, error)
	UpdateTask(ctx context.Context, task Task) (Task, error)
	DeleteTask(ctx context.Context, ownerID, taskID string) error
	ListDueTasks(ctx context.Context, now time.Time, limit int) ([]Task, error)
	MarkTaskStarted(ctx context.Context, ownerID, taskID string, now time.Time) error
	FinishTask(ctx context.Context, task Task, run Run) error
	CreateTaskRun(ctx context.Context, run Run) (Run, error)
}

type ConversationService interface {
	StartConversation(ctx context.Context, ownerID, agentID, title string, workspace ...conversation.Workspace) (conversation.Conversation, error)
	GetConversation(ctx context.Context, ownerID, conversationID string) (conversation.Conversation, error)
	ListMessages(ctx context.Context, conversationID string) ([]conversation.Message, error)
	StartTurn(ctx context.Context, conversationID string) (conversation.Turn, error)
	AppendStructuredMessage(ctx context.Context, message conversation.Message) error
	UpsertStructuredMessage(ctx context.Context, message conversation.Message) error
	CompleteTurn(ctx context.Context, turn conversation.Turn) error
	FailTurn(ctx context.Context, turn conversation.Turn, stage, message string) error
	RuntimeAgent(ctx context.Context, ownerID string) (conversation.Agent, error)
	// GetUserRuntimeSettings resolves the owner's default model selection.
	GetUserRuntimeSettings(ctx context.Context, ownerID string) (conversation.UserRuntimeSettings, error)
	GetModelProvider(ctx context.Context, ownerID, providerID string) (conversation.ModelProvider, error)
}

type Runtime interface {
	Run(ctx context.Context, request provider.AgentRequest) (<-chan provider.AgentEvent, error)
}

// TurnSessionHandle is the surface a background driver (scheduled tasks)
// needs from a started streaming turn: push the text prompt, wait for a
// terminal state, and close/stop the turn. *speech.TurnSession satisfies it.
type TurnSessionHandle interface {
	StartText(text string) error
	Done() <-chan struct{}
	Close(ctx context.Context) error
}

// TurnStarter is the conversation-host capability execute relies on: it
// starts a durable streaming turn (persistence, checkpoints, and cancel
// registration included) instead of the service driving the agent runtime
// itself. *conversationhost.Host satisfies it.
type TurnStarter interface {
	StartStreamingTurn(ctx context.Context, auth contracts.AuthContext, input speech.StartTurnInput) (TurnSessionHandle, error)
}
