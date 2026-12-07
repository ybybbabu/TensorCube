package scheduledtask

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robfig/cron/v3"

	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/conversationevents"
	"voice-agent-system/internal/platform/telemetry"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/speech"
)

var (
	ErrNotFound    = errors.New("scheduled task: not found")
	ErrInvalid     = errors.New("scheduled task: invalid configuration")
	ErrUnavailable = errors.New("scheduled task: persistence is unavailable")
)

const DefaultTimezone = "Asia/Shanghai"

type Service struct {
	repo          Repository
	conversations ConversationService
	runtime       Runtime
	// turnStarter starts durable streaming turns through the conversation
	// host. When present, execute uses it so task turns get the same
	// persistence, checkpoints, and cancel registration as chat turns; a
	// user pressing stop in the UI cancels them through the host's single
	// CancelTurn path. Nil (tests, minimal deployments) keeps the legacy
	// direct-runtime loop.
	turnStarter            TurnStarter
	events                 *conversationevents.Hub
	interfaceVersionReader func(context.Context, string, string) (int64, error)
}

func NewService(repo Repository, conversations ConversationService, runtime Runtime, host TurnStarter, hubs ...*conversationevents.Hub) *Service {
	var events *conversationevents.Hub
	if len(hubs) > 0 {
		events = hubs[0]
	}
	return &Service{repo: repo, conversations: conversations, runtime: runtime, turnStarter: host, events: events}
}

// SetInterfaceVersionReader connects the scheduler to custom interface
// storage without making this generic package depend on customui.
func (s *Service) SetInterfaceVersionReader(reader func(context.Context, string, string) (int64, error)) {
	if s != nil {
		s.interfaceVersionReader = reader
	}
}

func (s *Service) Create(ctx context.Context, task Task) (Task, error) {
	if err := validateTask(&task); err != nil {
		return Task{}, err
	}
	if task.Status == "" {
		task.Status = StatusActive
	}
	if task.NextRunAt.IsZero() {
		task.NextRunAt = firstRun(task, time.Now().UTC())
	}
	return s.repo.CreateTask(ctx, task)
}

func (s *Service) Get(ctx context.Context, ownerID, taskID string) (Task, error) {
	return s.repo.GetTask(ctx, ownerID, taskID)
}

func (s *Service) List(ctx context.Context, ownerID string) ([]Task, error) {
	return s.repo.ListTasks(ctx, ownerID)
}

func (s *Service) Update(ctx context.Context, task Task) (Task, error) {
	if err := validateTask(&task); err != nil {
		return Task{}, err
	}
	current, err := s.repo.GetTask(ctx, task.OwnerID, task.ID)
	if err != nil {
		return Task{}, err
	}
	if task.ExpectedInterfaceID == "" {
		task.ExpectedInterfaceID = current.ExpectedInterfaceID
	}
	if task.ExpectedInterfaceVersion == 0 {
		task.ExpectedInterfaceVersion = current.ExpectedInterfaceVersion
	}
	if task.NextRunAt.IsZero() || current.Recurrence != task.Recurrence || current.IntervalSeconds != task.IntervalSeconds || current.CronExpression != task.CronExpression {
		task.NextRunAt = firstRun(task, time.Now().UTC())
	}
	if task.Status == "" {
		task.Status = current.Status
	}
	return s.repo.UpdateTask(ctx, task)
}

func (s *Service) Delete(ctx context.Context, ownerID, taskID string) error {
	return s.repo.DeleteTask(ctx, ownerID, taskID)
}

func (s *Service) Pause(ctx context.Context, ownerID, taskID string) error {
	task, err := s.repo.GetTask(ctx, ownerID, taskID)
	if err != nil {
		return err
	}
	task.Status = StatusPaused
	_, err = s.repo.UpdateTask(ctx, task)
	return err
}

func (s *Service) Resume(ctx context.Context, ownerID, taskID string) error {
	task, err := s.repo.GetTask(ctx, ownerID, taskID)
	if err != nil {
		return err
	}
	task.Status = StatusActive
	task.NextRunAt = firstRun(task, time.Now().UTC())
	_, err = s.repo.UpdateTask(ctx, task)
	return err
}

func (s *Service) RunNow(ctx context.Context, ownerID, taskID string) error {
	task, err := s.repo.GetTask(ctx, ownerID, taskID)
	if err != nil {
		return err
	}
	return s.execute(ctx, task)
}

func validateTask(task *Task) error {
	task.Name = strings.TrimSpace(task.Name)
	task.Prompt = strings.TrimSpace(task.Prompt)
	task.Recurrence = strings.TrimSpace(task.Recurrence)
	task.Timezone = strings.TrimSpace(task.Timezone)
	task.TargetMode = strings.TrimSpace(task.TargetMode)
	if task.Name == "" || task.Prompt == "" {
		return fmt.Errorf("%w: name and prompt are required", ErrInvalid)
	}
	switch task.Recurrence {
	case RecurrenceOnce:
	case RecurrenceInterval:
		if task.IntervalSeconds <= 0 {
			return fmt.Errorf("%w: interval_seconds must be positive", ErrInvalid)
		}
	case RecurrenceCron:
		if _, err := cron.ParseStandard(task.CronExpression); err != nil {
			return fmt.Errorf("%w: invalid cron expression: %v", ErrInvalid, err)
		}
		if task.Timezone == "" {
			task.Timezone = DefaultTimezone
		}
		if _, err := time.LoadLocation(task.Timezone); err != nil {
			return fmt.Errorf("%w: invalid timezone %q: %v", ErrInvalid, task.Timezone, err)
		}
	default:
		return fmt.Errorf("%w: unsupported recurrence %q", ErrInvalid, task.Recurrence)
	}
	switch task.TargetMode {
	case TargetConversation:
		if strings.TrimSpace(task.ConversationID) == "" {
			return fmt.Errorf("%w: conversation_id is required", ErrInvalid)
		}
	case TargetProject:
		if strings.TrimSpace(task.ProjectPath) == "" {
			return fmt.Errorf("%w: project_path is required", ErrInvalid)
		}
	case TargetNew:
	default:
		return fmt.Errorf("%w: unsupported target_mode %q", ErrInvalid, task.TargetMode)
	}
	return nil
}

func firstRun(task Task, now time.Time) time.Time {
	switch task.Recurrence {
	case RecurrenceInterval:
		return now.Add(time.Duration(task.IntervalSeconds) * time.Second)
	case RecurrenceCron:
		schedule, err := cron.ParseStandard(task.CronExpression)
		if err == nil {
			return schedule.Next(taskTimeInZone(task, now)).UTC()
		}
	}
	return now
}

func nextRun(task Task, now time.Time) time.Time {
	switch task.Recurrence {
	case RecurrenceOnce:
		return time.Time{}
	case RecurrenceInterval:
		return now.Add(time.Duration(task.IntervalSeconds) * time.Second)
	case RecurrenceCron:
		schedule, err := cron.ParseStandard(task.CronExpression)
		if err == nil {
			return schedule.Next(taskTimeInZone(task, now)).UTC()
		}
	}
	return time.Time{}
}

func taskTimeInZone(task Task, now time.Time) time.Time {
	timezone := strings.TrimSpace(task.Timezone)
	if timezone == "" {
		timezone = DefaultTimezone
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		location = time.FixedZone("UTC", 0)
	}
	return now.In(location)
}

// defaultTaskTimeout bounds one scheduled task run. The scheduler runs turns
// on a background context that is never canceled by user actions, so without
// this cap a stuck model loop keeps burning tokens until the process restarts.
const defaultTaskTimeout = 15 * time.Minute

func (s *Service) execute(ctx context.Context, task Task) error {
	if s.conversations == nil || (s.turnStarter == nil && s.runtime == nil) {
		return ErrUnavailable
	}
	now := time.Now().UTC()
	keepPaused := task.Status == StatusPaused
	if err := s.repo.MarkTaskStarted(ctx, task.OwnerID, task.ID, now); err != nil {
		return err
	}
	run := Run{TaskID: task.ID, Status: StatusRunning, StartedAt: now}
	run, err := s.repo.CreateTaskRun(ctx, run)
	if err != nil {
		// MarkTaskStarted already moved the task to running. Persist the
		// failure even when the run row itself could not be created, so a
		// storage error cannot leave the task permanently stuck in running.
		return s.finishFailure(ctx, task, run, err)
	}
	// Bound the run independently of the (uncancelable) scheduler context.
	ctx, cancelRun := context.WithTimeout(ctx, defaultTaskTimeout)
	defer cancelRun()
	if s.turnStarter != nil {
		return s.executeViaHost(ctx, task, run, keepPaused, now)
	}
	conv, err := s.targetConversation(ctx, task)
	if err != nil {
		return s.finishFailure(ctx, task, run, err)
	}
	if task.AgentID == "" {
		task.AgentID = conv.AgentID
	}
	if task.ModelProviderID == "" {
		task.ModelProviderID = conv.ModelProviderID
	}
	if task.ModelID == "" {
		task.ModelID = conv.ModelID
	}
	if task.ReasoningEffort == "" {
		task.ReasoningEffort = conv.ReasoningEffort
	}
	return s.executeLegacy(ctx, task, run, conv, keepPaused, now)
}

// executeViaHost runs the task as a durable streaming turn through the
// conversation host — the same path as an interactive chat turn. The host's
// turnRecorder owns persistence and checkpoints, the session is registered in
// the host's activeTurn map (so the UI stop button cancels it through the
// single CancelTurn path), and the TurnRuntime's own turn timer bounds the
// run on top of defaultTaskTimeout.
func (s *Service) executeViaHost(ctx context.Context, task Task, run Run, keepPaused bool, now time.Time) error {
	conv, err := s.targetConversation(ctx, task)
	if err != nil {
		return s.finishFailure(ctx, task, run, err)
	}
	if task.AgentID == "" {
		task.AgentID = conv.AgentID
	}
	if task.ModelID == "" {
		task.ModelID = conv.ModelID
	}
	// Layer 3 fallback: the user's default model. Tasks and interface
	// automations rarely pin a provider; without this they fell to the
	// startup yaml model and failed with a provider 401 in deployments
	// that never configured it.
	if task.ModelProviderID == "" || task.ModelID == "" {
		if settings, settingsErr := s.conversations.GetUserRuntimeSettings(ctx, task.OwnerID); settingsErr == nil {
			if task.ModelProviderID == "" {
				task.ModelProviderID = settings.DefaultProviderID
			}
			if task.ModelID == "" {
				task.ModelID = settings.DefaultModelID
			}
			if task.ReasoningEffort == "" {
				task.ReasoningEffort = settings.ReasoningEffort
			}
		}
	}
	terminal := make(chan contracts.Event, 4)
	sink := func(eventCtx context.Context, event contracts.Event) error {
		switch event.Type {
		case contracts.EventTurnCompleted, contracts.EventTurnFailed, contracts.EventTurnCanceled:
			select {
			case terminal <- event:
			default:
			}
		}
		if s.events != nil {
			s.events.Publish(task.OwnerID, event)
		}
		return nil
	}
	var providerConfig *provider.LLMProviderConfig
	if task.ModelProviderID != "" {
		if selected, getErr := s.conversations.GetModelProvider(ctx, task.OwnerID, task.ModelProviderID); getErr == nil {
			providerConfig = &provider.LLMProviderConfig{ID: selected.ID, Name: selected.Name, Protocol: selected.Protocol, BaseURL: selected.BaseURL, APIKey: selected.APIKey, Model: task.ModelID, ReasoningEffort: task.ReasoningEffort}
			if definition, ok := selected.FindModelDefinition(task.ModelID); ok && definition.MaxOutputTokens > 0 {
				providerConfig.MaxOutputTokens = definition.MaxOutputTokens
			}
		}
	}
	session, err := s.turnStarter.StartStreamingTurn(ctx, contracts.AuthContext{UserID: task.OwnerID}, speech.StartTurnInput{
		CommandID:          "scheduled_task_" + task.ID,
		ConversationID:     conv.ID,
		AgentID:            task.AgentID,
		TextInput:          task.Prompt,
		OutputMode:         "text",
		EventSink:          sink,
		ProviderID:         task.ModelProviderID,
		Model:              task.ModelID,
		Provider:           providerConfig,
		ToolPermissionMode: "full_access",
	})
	if err != nil {
		return s.finishFailure(ctx, task, run, err)
	}
	defer func() {
		// Terminal events may race with the context deadline; closing an
		// already-finished session is a no-op.
		_ = session.Close(context.Background())
	}()
	if err := session.StartText(task.Prompt); err != nil {
		return s.finishFailure(ctx, task, run, err)
	}
	select {
	case event := <-terminal:
		return s.finishTerminalEvent(ctx, task, run, conv, event, keepPaused, now)
	case <-ctx.Done():
		_ = session.Close(context.Background())
		err := ctx.Err()
		run.ErrorMessage = err.Error()
		run.Status = StatusError
		task.Status = StatusError
		task.LastError = err.Error()
		return s.completeRun(ctx, task, run, conv.ID, keepPaused, now)
	case <-session.Done():
		// beginFinalization closes Done() before the terminal event finishes
		// its synchronous publish chain (partial snapshot, then TurnFailed),
		// so this case can wake with the terminal event still in flight.
		// Wait briefly for it instead of misreporting the outcome; durable
		// state was persisted by the recorder either way.
		select {
		case event := <-terminal:
			return s.finishTerminalEvent(ctx, task, run, conv, event, keepPaused, now)
		case <-time.After(2 * time.Second):
		}
		run.Status = StatusError
		run.ErrorMessage = "turn ended without a terminal event"
		task.LastError = run.ErrorMessage
		task.Status = StatusError
		return s.completeRun(ctx, task, run, conv.ID, keepPaused, now)
	}
}

// finishTerminalEvent maps a host terminal event onto the task/run outcome
// and performs the interface-version verification on success.
func (s *Service) finishTerminalEvent(ctx context.Context, task Task, run Run, conv conversation.Conversation, event contracts.Event, keepPaused bool, now time.Time) error {
	if event.Type == contracts.EventTurnFailed {
		stage, message := failureStageMessage(event.Payload)
		if stage != "" && message != "" {
			message = stage + ": " + message
		}
		run.ErrorMessage = message
		run.Status = StatusError
		task.Status = StatusError
		task.LastError = message
		return s.completeRun(ctx, task, run, conv.ID, keepPaused, now)
	}
	if event.Type == contracts.EventTurnCanceled {
		run.Status = StatusError
		run.ErrorMessage = "turn canceled"
		// 取消后回到 keepPaused 原状态（paused 任务保持 paused，active 保持 active）。
		task.Status = StatusActive
		if keepPaused {
			task.Status = StatusPaused
		}
		task.LastError = "turn canceled"
		return s.completeRun(ctx, task, run, conv.ID, keepPaused, now)
	}
	// Completed: verify the interface was actually updated before declaring
	// success, same contract as the legacy path.
	if task.ExpectedInterfaceID != "" && s.interfaceVersionReader != nil {
		version, readErr := s.interfaceVersionReader(ctx, task.OwnerID, task.ExpectedInterfaceID)
		if readErr != nil {
			return s.finishFailure(ctx, task, run, readErr)
		}
		if version <= task.ExpectedInterfaceVersion {
			return s.finishFailure(ctx, task, run, fmt.Errorf("scheduled interface task completed without updating interface %s", task.ExpectedInterfaceID))
		}
	}
	run.Status = StatusCompleted
	return s.completeRun(ctx, task, run, conv.ID, keepPaused, now)
}

// completeRun persists the final task and run rows shared by both paths.
func (s *Service) completeRun(ctx context.Context, task Task, run Run, conversationID string, keepPaused bool, now time.Time) error {
	run.ConversationID = conversationID
	run.CompletedAt = time.Now().UTC()
	if run.Status != StatusError {
		task.Status = StatusActive
	}
	if keepPaused && run.Status != StatusError {
		task.Status = StatusPaused
	}
	if run.Status == StatusError {
		task.LastRunAt = now
		task.RunCount++
		task.NextRunAt = nextRun(task, run.CompletedAt)
		return s.repo.FinishTask(ctx, task, run)
	}
	task.LastError = ""
	task.LastRunAt = now
	task.RunCount++
	task.NextRunAt = nextRun(task, run.CompletedAt)
	if task.Recurrence == RecurrenceOnce {
		task.Status = StatusCompleted
	}
	return s.repo.FinishTask(ctx, task, run)
}

// failureStageMessage extracts the stage and user message from a TurnFailed
// payload; unknown payloads fall back to a generic description.
func failureStageMessage(payload any) (string, string) {
	if failed, ok := payload.(contracts.TurnFailedPayload); ok {
		return failed.Stage, failed.UserMessage
	}
	if m, ok := payload.(map[string]any); ok {
		stage, _ := m["stage"].(string)
		message, _ := m["message"].(string)
		if message == "" {
			message, _ = m["user_message"].(string)
		}
		if stage != "" || message != "" {
			return stage, message
		}
	}
	return "runtime", "turn failed"
}

// executeLegacy drives the agent runtime directly and persists turn state
// itself. It is the fallback when no conversation host is wired (tests,
// minimal deployments); the host path in executeViaHost is the production
// path and shares persistence/cancel with interactive chat turns.
func (s *Service) executeLegacy(ctx context.Context, task Task, run Run, conv conversation.Conversation, keepPaused bool, now time.Time) error {
	turn, err := s.conversations.StartTurn(ctx, conv.ID)
	if err != nil {
		return s.finishFailure(ctx, task, run, err)
	}
	emit := s.eventEmitter(task.OwnerID, conv.ID, turn.ID)
	emit(contracts.EventTurnStarted, nil)
	messages, err := s.conversations.ListMessages(ctx, conv.ID)
	if err != nil {
		emitFailure(emit, "storage", err)
		_ = s.conversations.FailTurn(ctx, turn, "storage", err.Error())
		return s.finishFailure(ctx, task, run, err)
	}
	if err := s.conversations.AppendStructuredMessage(ctx, conversation.Message{
		ConversationID: conv.ID, TurnID: turn.ID, Kind: conversation.MessageKindUser,
		Role: "user", Text: task.Prompt, Metadata: `{"scheduled_task":true}`, Status: "completed",
	}); err != nil {
		emitFailure(emit, "storage", err)
		_ = s.conversations.FailTurn(ctx, turn, "storage", err.Error())
		return s.finishFailure(ctx, task, run, err)
	}
	emit(contracts.EventUserMessageCommitted, contracts.TranscriptPayload{Text: task.Prompt, Stability: 1})
	agentProfile := conversation.Agent{SystemPrompt: "你是一个按计划执行任务的 Agent。"}
	if stored, getErr := s.conversations.RuntimeAgent(ctx, task.OwnerID); getErr == nil {
		agentProfile = stored
		if len(task.MCPServers) == 0 {
			task.MCPServers = append([]provider.MCPServerConfig(nil), stored.MCPServers...)
		}
	}
	request := provider.AgentRequest{
		OwnerID: task.OwnerID, ConversationID: conv.ID, SystemPrompt: agentProfile.SystemPrompt,
		Prompt: task.Prompt, ActiveSkills: append([]string(nil), task.ActiveSkills...),
		History: conversationHistory(messages), WorkingDir: conv.PrimaryWorkingDir,
		Messages:              conversation.ModelHistoryWithMode(messages, agentProfile.HistoryMode),
		AdditionalDirectories: conv.AdditionalWorkingDirs, MCPServers: task.MCPServers, MCPAccountKey: agentProfile.ID,
		SandboxNetwork: agentProfile.ShellNetwork,
		SSHAccess:      agentProfile.SSHAccess, FileAccess: agentProfile.FileAccess,
		Model: task.ModelID,
	}
	if task.ModelProviderID != "" {
		if selected, getErr := s.conversations.GetModelProvider(ctx, task.OwnerID, task.ModelProviderID); getErr == nil {
			request.Provider = &provider.LLMProviderConfig{ID: selected.ID, Name: selected.Name, Protocol: selected.Protocol, BaseURL: selected.BaseURL, APIKey: selected.APIKey, Model: task.ModelID, ReasoningEffort: task.ReasoningEffort}
			if definition, ok := selected.FindModelDefinition(task.ModelID); ok && definition.MaxOutputTokens > 0 {
				request.Provider.MaxOutputTokens = definition.MaxOutputTokens
			}
		}
	}
	// Scheduled tasks run without a connected UI that can answer an approval
	// request. They are explicit user-authored automations, so execute their
	// tools with full permission; otherwise ReAct falls back to rejecting every
	// tool call when no approval handler is present.
	automationCtx := provider.WithApprovalHandler(ctx, func(context.Context, provider.ApprovalRequest) (provider.PermissionDecision, error) {
		return provider.PermissionAllowAlways, nil
	})
	events, err := s.runtime.Run(automationCtx, request)
	if err != nil {
		emitFailure(emit, "runtime", err)
		_ = s.conversations.FailTurn(ctx, turn, "runtime", err.Error())
		return s.finishFailure(ctx, task, run, err)
	}
	var text strings.Builder
	var tokenUsage *provider.ContextUsage
	for event := range events {
		if event.Err != nil {
			emitFailure(emit, "runtime", event.Err)
			_ = s.conversations.FailTurn(ctx, turn, "runtime", event.Err.Error())
			return s.finishFailure(ctx, task, run, event.Err)
		}
		text.WriteString(event.Delta)
		if event.ContextUsage != nil {
			tokenUsage = event.ContextUsage
		}
		if event.ModelMessages != nil {
			rows, err := conversation.StructuredModelMessages(turn.ID, event.ModelMessages, tokenUsage)
			if err != nil {
				return s.finishFailure(ctx, task, run, err)
			}
			for _, row := range rows {
				if row.Kind == conversation.MessageKindUser {
					continue
				}
				row.ConversationID = conv.ID
				if err := s.conversations.UpsertStructuredMessage(context.Background(), row); err != nil {
					return s.finishFailure(ctx, task, run, err)
				}
			}
		}
		publishRuntimeEvent(emit, event)
	}
	if task.ExpectedInterfaceID != "" && s.interfaceVersionReader != nil {
		version, readErr := s.interfaceVersionReader(ctx, task.OwnerID, task.ExpectedInterfaceID)
		if readErr != nil {
			emitFailure(emit, "interface", readErr)
			_ = s.conversations.FailTurn(ctx, turn, "interface", readErr.Error())
			return s.finishFailure(ctx, task, run, readErr)
		}
		if version <= task.ExpectedInterfaceVersion {
			err := fmt.Errorf("scheduled interface task completed without updating interface %s", task.ExpectedInterfaceID)
			emitFailure(emit, "interface", err)
			_ = s.conversations.FailTurn(ctx, turn, "interface", err.Error())
			return s.finishFailure(ctx, task, run, err)
		}
	}
	emit(contracts.EventAssistantMessageCommitted, map[string]string{"text": text.String()})
	if err := s.conversations.CompleteTurn(ctx, turn); err != nil {
		emitFailure(emit, "storage", err)
		return s.finishFailure(ctx, task, run, err)
	}
	emit(contracts.EventTurnCompleted, nil)
	run.Status = StatusCompleted
	run.ConversationID = conv.ID
	run.CompletedAt = time.Now().UTC()
	task.Status = StatusActive
	if keepPaused {
		task.Status = StatusPaused
	}
	task.LastError = ""
	task.LastRunAt = now
	task.RunCount++
	task.NextRunAt = nextRun(task, run.CompletedAt)
	if task.Recurrence == RecurrenceOnce {
		task.Status = StatusCompleted
	}
	return s.repo.FinishTask(ctx, task, run)
}

func (s *Service) eventEmitter(ownerID, conversationID, turnID string) func(contracts.EventType, any) {
	return func(eventType contracts.EventType, payload any) {
		if s.events == nil {
			return
		}
		s.events.Publish(ownerID, contracts.Event{
			ID:             telemetry.NewEventID(),
			Type:           eventType,
			ConversationID: conversationID,
			TurnID:         turnID,
			Payload:        payload,
			CreatedAt:      time.Now().UTC(),
		})
	}
}

func emitFailure(emit func(contracts.EventType, any), stage string, err error) {
	if emit == nil || err == nil {
		return
	}
	emit(contracts.EventTurnFailed, contracts.TurnFailedPayload{
		Stage: stage, UserMessage: err.Error(),
	})
}

func publishRuntimeEvent(emit func(contracts.EventType, any), event provider.AgentEvent) {
	if emit == nil {
		return
	}
	if event.Thought != "" {
		emit(contracts.EventLLMThoughtDelta, contracts.LLMDeltaPayload{Text: event.Thought})
	}
	if event.Delta != "" {
		emit(contracts.EventLLMDelta, contracts.LLMDeltaPayload{Text: event.Delta})
	}
	if event.Retry != nil {
		emit(contracts.EventLLMRetryStatus, contracts.LLMRetryStatusPayload{Attempt: event.Retry.Attempt, MaxAttempts: event.Retry.MaxAttempts, Message: event.Retry.Message, ResetOutput: event.Retry.ResetOutput})
	}
	if event.Plan != nil {
		steps := make([]contracts.PlanStepPayload, 0, len(event.Plan.Steps))
		for _, step := range event.Plan.Steps {
			steps = append(steps, contracts.PlanStepPayload{ID: step.ID, Title: step.Title, Status: step.Status, Detail: step.Detail})
		}
		emit(contracts.EventPlanUpdated, contracts.PlanUpdatedPayload{Steps: steps, CurrentStepID: event.Plan.CurrentStepID, Note: event.Plan.Note, Revision: event.Plan.Revision})
	}
	if event.ToolCall != nil {
		emit(contracts.EventToolCall, contracts.ToolCallPayload{ID: event.ToolCall.ID, Name: event.ToolCall.Name, Arguments: decodeArguments(event.ToolCall.Arguments)})
	}
	if event.ToolResult != nil {
		emit(contracts.EventToolResult, contracts.ToolResultPayload{ID: event.ToolResult.ID, Name: event.ToolResult.Name, Arguments: decodeArguments(event.ToolResult.Arguments), Content: event.ToolResult.Content, IsError: event.ToolResult.IsError})
	}
}

func decodeArguments(raw json.RawMessage) any {
	var value any
	if len(raw) > 0 && json.Unmarshal(raw, &value) == nil {
		return value
	}
	return string(raw)
}

func (s *Service) finishFailure(ctx context.Context, task Task, run Run, err error) error {
	run.Status = StatusError
	run.ErrorMessage = err.Error()
	run.CompletedAt = time.Now().UTC()
	task.Status = StatusError
	task.LastError = err.Error()
	task.LastRunAt = run.StartedAt
	task.RunCount++
	task.NextRunAt = nextRun(task, run.CompletedAt)
	return s.repo.FinishTask(ctx, task, run)
}

func (s *Service) targetConversation(ctx context.Context, task Task) (conversation.Conversation, error) {
	if task.TargetMode == TargetConversation {
		conv, err := s.conversations.GetConversation(ctx, task.OwnerID, task.ConversationID)
		if err != nil {
			return conversation.Conversation{}, err
		}
		if task.AgentID == "" {
			task.AgentID = conv.AgentID
		}
		return conv, nil
	}
	title := task.Name
	if task.TargetMode == TargetProject {
		task.PrimaryWorkingDir = task.ProjectPath
	}
	return s.conversations.StartConversation(ctx, task.OwnerID, task.AgentID, title, conversation.Workspace{
		PrimaryWorkingDir:     task.PrimaryWorkingDir,
		AdditionalWorkingDirs: task.AdditionalWorkingDirs,
		PrimaryMode:           task.PrimaryMode,
		AdditionalModes:       task.AdditionalModes,
		Description:           task.Description,
		ModelProviderID:       task.ModelProviderID,
		ModelID:               task.ModelID,
		ReasoningEffort:       task.ReasoningEffort,
	})
}

func conversationHistory(messages []conversation.Message) []string {
	history := make([]string, 0, len(messages))
	for _, message := range messages {
		history = append(history, message.Role+": "+message.Text)
	}
	return history
}
