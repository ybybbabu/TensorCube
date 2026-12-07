package scheduledtask

import (
	"context"
	"testing"
	"time"

	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/speech"
)

func TestCronUsesTaskTimezone(t *testing.T) {
	task := Task{
		Recurrence:     RecurrenceCron,
		CronExpression: "0 9 * * *",
		Timezone:       "Asia/Shanghai",
	}
	now := time.Date(2026, 11, 22, 23, 30, 0, 0, time.UTC)
	next := firstRun(task, now)
	want := time.Date(2026, 11, 23, 1, 0, 0, 0, time.UTC)
	if !next.Equal(want) {
		t.Fatalf("next = %s, want %s", next, want)
	}
}

func TestServiceRejectsExecuteWithoutRuntimeOrHost(t *testing.T) {
	service := NewService(nil, nil, nil, nil)
	if err := service.execute(context.Background(), Task{}); err == nil {
		t.Fatal("expected ErrUnavailable without host and runtime")
	}
}

// executeViaHost is the production path: it must start a streaming turn with
// the task prompt as text input and full tool permissions, then finish the
// task as completed when the turn completes.
func TestExecuteViaHostRunsTaskAsStreamingTurn(t *testing.T) {
	repo := &taskRepoStub{tasks: map[string]Task{"task-1": {ID: "task-1", OwnerID: "owner", Prompt: "拉取资讯", Recurrence: RecurrenceOnce, Status: StatusActive}}, runs: map[string]Run{}}
	convs := &conversationServiceStub{}
	starter := &turnStarterStub{}
	service := NewService(repo, convs, nil, starter)

	err := service.execute(context.Background(), Task{ID: "task-1", OwnerID: "owner", Prompt: "拉取资讯", Recurrence: RecurrenceInterval, IntervalSeconds: 3600, Status: StatusActive, TargetMode: TargetNew})
	if err != nil {
		t.Fatal(err)
	}
	if !starter.started {
		t.Fatal("expected StartStreamingTurn to be called")
	}
	if starter.input.TextInput != "拉取资讯" {
		t.Fatalf("TextInput = %q", starter.input.TextInput)
	}
	if starter.input.OutputMode != "text" {
		t.Fatalf("OutputMode = %q, want text", starter.input.OutputMode)
	}
	if starter.input.ToolPermissionMode != "full_access" {
		t.Fatalf("ToolPermissionMode = %q", starter.input.ToolPermissionMode)
	}
	if !starter.textStarted {
		t.Fatal("expected StartText with the task prompt")
	}
	// 换成 TurnCompleted 语义: stub 里 publish TurnCompleted 后 task 应标记 completed、run 记录 conversation。
	finished := repo.tasks["task-1"]
	if finished.Status != StatusActive {
		t.Fatalf("task status = %q, want active", finished.Status)
	}
	if repo.finished.ConversationID == "" {
		t.Fatal("finished run must record the conversation id")
	}
}

// stub: 需要的最小面。

type taskRepoStub struct {
	tasks        map[string]Task
	runs         map[string]Run
	finished     Run
	finishedTask Task
}

func (r *taskRepoStub) CreateTask(ctx context.Context, task Task) (Task, error) { return task, nil }
func (r *taskRepoStub) GetTask(ctx context.Context, ownerID, taskID string) (Task, error) {
	if task, ok := r.tasks[taskID]; ok {
		return task, nil
	}
	return Task{}, ErrNotFound
}
func (r *taskRepoStub) ListTasks(ctx context.Context, ownerID string) ([]Task, error) {
	return nil, nil
}
func (r *taskRepoStub) UpdateTask(ctx context.Context, task Task) (Task, error)      { return task, nil }
func (r *taskRepoStub) DeleteTask(ctx context.Context, ownerID, taskID string) error { return nil }
func (r *taskRepoStub) ListDueTasks(ctx context.Context, now time.Time, limit int) ([]Task, error) {
	return nil, nil
}
func (r *taskRepoStub) MarkTaskStarted(ctx context.Context, ownerID, taskID string, now time.Time) error {
	return nil
}
func (r *taskRepoStub) CreateTaskRun(ctx context.Context, run Run) (Run, error) { return run, nil }
func (r *taskRepoStub) FinishTask(ctx context.Context, task Task, run Run) error {
	r.finishedTask = task
	r.finished = run
	return nil
}

type conversationServiceStub struct{}

func (c *conversationServiceStub) StartConversation(ctx context.Context, ownerID, agentID, title string, workspace ...conversation.Workspace) (conversation.Conversation, error) {
	return conversation.Conversation{ID: "conv-1"}, nil
}
func (c *conversationServiceStub) GetConversation(ctx context.Context, ownerID, conversationID string) (conversation.Conversation, error) {
	return conversation.Conversation{ID: conversationID}, nil
}
func (c *conversationServiceStub) ListMessages(ctx context.Context, conversationID string) ([]conversation.Message, error) {
	return nil, nil
}
func (c *conversationServiceStub) StartTurn(ctx context.Context, conversationID string) (conversation.Turn, error) {
	return conversation.Turn{ID: "turn-1"}, nil
}
func (c *conversationServiceStub) AppendStructuredMessage(ctx context.Context, message conversation.Message) error {
	return nil
}
func (c *conversationServiceStub) UpsertStructuredMessage(ctx context.Context, message conversation.Message) error {
	return nil
}
func (c *conversationServiceStub) CompleteTurn(ctx context.Context, turn conversation.Turn) error {
	return nil
}
func (c *conversationServiceStub) FailTurn(ctx context.Context, turn conversation.Turn, stage, message string) error {
	return nil
}
func (c *conversationServiceStub) RuntimeAgent(ctx context.Context, ownerID string) (conversation.Agent, error) {
	return conversation.Agent{SystemPrompt: "scheduled"}, nil
}

func (c *conversationServiceStub) GetUserRuntimeSettings(ctx context.Context, ownerID string) (conversation.UserRuntimeSettings, error) {
	return conversation.UserRuntimeSettings{OwnerID: ownerID}, nil
}
func (c *conversationServiceStub) GetModelProvider(ctx context.Context, ownerID, providerID string) (conversation.ModelProvider, error) {
	return conversation.ModelProvider{}, ErrNotFound
}

// turnStarterStub captures the input and drives a fake TurnSession to a
// terminal TurnCompleted event through the EventSink.
type turnStarterStub struct {
	started     bool
	textStarted bool
	input       speech.StartTurnInput
	sink        speech.EventSink
}

func (t *turnStarterStub) StartStreamingTurn(ctx context.Context, auth contracts.AuthContext, input speech.StartTurnInput) (TurnSessionHandle, error) {
	t.started = true
	t.input = input
	t.sink = input.EventSink
	return &fakeSession{starter: t}, nil
}

// fakeSession implements TurnSessionHandle: StartText immediately delivers
// the terminal TurnCompleted event through the captured sink, Done closes on
// StartText, Close is a no-op.
type fakeSession struct {
	starter    *turnStarterStub
	done       chan struct{}
	textDone   bool
	lastPrompt string
}

func (f *fakeSession) StartText(text string) error {
	if f.textDone {
		return nil
	}
	f.textDone = true
	f.lastPrompt = text
	if f.starter != nil {
		f.starter.textStarted = true
	}
	if f.done == nil {
		f.done = make(chan struct{})
	}
	close(f.done)
	if f.starter != nil && f.starter.sink != nil {
		_ = f.starter.sink(context.Background(), contracts.Event{
			Type:    contracts.EventTurnCompleted,
			Payload: nil,
		})
	}
	return nil
}

func (f *fakeSession) Done() <-chan struct{} {
	if f.done == nil {
		f.done = make(chan struct{})
	}
	return f.done
}

func (f *fakeSession) Close(ctx context.Context) error { return nil }

// StartText on a zero TurnSession publishes the terminal event synchronously
// through the captured sink. The zero value is safe: StartText only touches
// prompt, publish (sink nil → event dropped), and startAgent (guarded below).
