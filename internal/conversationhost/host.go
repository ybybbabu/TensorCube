// Package conversationhost owns durable conversation state around replaceable execution backends.
package conversationhost

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/platform/telemetry"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/scheduledtask"
	"voice-agent-system/internal/speech"
	"voice-agent-system/internal/workspacechanges"
)

// Host coordinates product conversations and a replaceable streaming speech runtime.
type Host struct {
	conversations *conversation.Service
	batch         *speech.Service
	runtime       *speech.TurnRuntime
	mu            sync.Mutex
	activeTurns   map[string]activeTurn
	publish       func(string, contracts.Event)
}

type activeTurn struct {
	ownerID        string
	conversationID string
	session        *speech.TurnSession
}

// ActiveTurnSnapshot describes a Turn that is still attached to this process.
type ActiveTurnSnapshot struct {
	TurnID         string
	ConversationID string
	Status         conversation.TurnStatus
}

// New creates a Conversation Host around durable state and a storage-free runtime.
func New(conversations *conversation.Service, batch *speech.Service, runtime *speech.TurnRuntime) *Host {
	return &Host{conversations: conversations, batch: batch, runtime: runtime, activeTurns: make(map[string]activeTurn)}
}

// SetEventPublisher lets detached turns continue publishing to reconnecting clients.
func (h *Host) SetEventPublisher(publish func(string, contracts.Event)) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.publish = publish
	h.mu.Unlock()
}

// ResolveConversation creates a conversation when needed or validates ownership of an existing one.
func (h *Host) ResolveConversation(ctx context.Context, ownerID string, agentID string, conversationID string, title string) (conversation.Conversation, error) {
	if conversationID == "" {
		return h.conversations.StartConversation(ctx, ownerID, agentID, title)
	}
	conv, err := h.conversations.GetConversation(ctx, ownerID, conversationID)
	if err != nil {
		return conversation.Conversation{}, err
	}
	return conv, nil
}

// RunTurn executes a compatibility batch turn while retaining all durable state in the Host.
func (h *Host) RunTurn(ctx context.Context, auth contracts.AuthContext, input speech.RunTurnInput) ([]contracts.Event, error) {
	if h.batch == nil {
		return nil, errors.New("conversation host has no batch runtime")
	}
	agent, _, conv, turn, messages, err := h.prepareTurn(ctx, auth.UserID, input.AgentID, input.ConversationID)
	if err != nil {
		return nil, err
	}
	delivered := make([]contracts.Event, 0, 8)
	downstream := input.EventSink
	recorder := newTurnRecorder(h.conversations, auth.UserID, conv, turn, messages, nil, func(ctx context.Context, event contracts.Event) error {
		delivered = append(delivered, event)
		if downstream != nil {
			return downstream(ctx, event)
		}
		return nil
	})
	input.TurnID = turn.ID
	input.Agent = agent
	input.History = historyFromMessages(messages)
	input.TraceID = auth.TraceID
	input.Messages = conversation.ModelHistoryWithMode(messages, agent.HistoryMode)
	input.EventSink = recorder.Handle
	if _, err := h.batch.RunTurn(ctx, input); err != nil {
		if recorder.persistenceError() != nil {
			return delivered, nil
		}
		_ = h.conversations.FailTurn(ctx, turn, "runtime", err.Error())
		return delivered, err
	}
	return delivered, nil
}

// StartStreamingTurn persists the product turn and wraps all runtime events with durable recording.
func (h *Host) StartStreamingTurn(ctx context.Context, auth contracts.AuthContext, input speech.StartTurnInput) (scheduledtask.TurnSessionHandle, error) {
	if h.runtime == nil {
		return nil, errors.New("conversation host has no streaming runtime")
	}
	agent, members, conv, turn, messages, err := h.prepareTurn(ctx, auth.UserID, input.AgentID, input.ConversationID)
	if err != nil {
		return nil, err
	}
	if input.SessionMCPServers != nil {
		// Account tools are selected from the latest saved profile. An ACP
		// session may bring additional tools such as desktop capabilities.
		names := make(map[string]bool, len(agent.MCPServers))
		for _, server := range agent.MCPServers {
			names[strings.TrimSpace(server.Name)] = true
		}
		agent.MCPServers = append([]provider.MCPServerConfig(nil), agent.MCPServers...)
		for _, server := range input.SessionMCPServers {
			if !names[strings.TrimSpace(server.Name)] {
				agent.MCPServers = append(agent.MCPServers, server)
			}
		}
	}
	downstream := input.EventSink
	recorder := newTurnRecorder(h.conversations, auth.UserID, conv, turn, messages, input.ReferenceContext, func(eventCtx context.Context, event contracts.Event) error {
		h.publishEvent(auth.UserID, event)
		if downstream == nil {
			return nil
		}
		return downstream(eventCtx, event)
	})
	recorder.images = append([]provider.ImageInput(nil), input.Images...)
	input.TurnID = turn.ID
	input.Agent = agent
	input.Members = members
	input.OwnerID = auth.UserID
	input.History = historyFromMessages(messages)
	input.Messages = conversation.ModelHistoryWithMode(messages, agent.HistoryMode)
	input.EventSink = func(eventCtx context.Context, event contracts.Event) error {
		err := recorder.Handle(eventCtx, event)
		if isTerminalTurnEvent(event.Type) {
			h.unregisterTurn(turn.ID)
		}
		return err
	}
	// A browser WebSocket may disappear while a turn is still executing.
	// Preserve trace/auth values but detach the turn from that connection's cancellation.
	session, err := h.runtime.StartTurn(context.WithoutCancel(ctx), input)
	if err != nil {
		_ = h.conversations.FailTurn(ctx, turn, "runtime", err.Error())
		return nil, err
	}
	if err := h.conversations.MarkTurnProcessing(ctx, turn); err != nil {
		// The runtime has already been allocated, so release it before
		// returning. The turn must not be left in started when its state
		// transition cannot be persisted.
		_ = session.Close(context.Background())
		_ = h.conversations.FailTurn(context.Background(), turn, "storage", err.Error())
		return nil, err
	}
	h.registerTurn(turn.ID, activeTurn{ownerID: auth.UserID, conversationID: conv.ID, session: session})
	if err := input.EventSink(ctx, contracts.Event{
		ID:             telemetry.NewEventID(),
		CorrelationID:  input.CommandID,
		Type:           contracts.EventTurnStarted,
		ConversationID: conv.ID,
		TurnID:         turn.ID,
		TraceID:        auth.TraceID,
		CreatedAt:      time.Now().UTC(),
	}); err != nil {
		_ = session.Close(context.Background())
		return nil, err
	}
	return session, nil
}

func (h *Host) registerTurn(id string, turn activeTurn) {
	h.mu.Lock()
	h.activeTurns[id] = turn
	h.mu.Unlock()
}

func (h *Host) unregisterTurn(id string) {
	h.mu.Lock()
	delete(h.activeTurns, id)
	h.mu.Unlock()
}

// ActiveTurnFor returns the current in-process Turn for a conversation.
func (h *Host) ActiveTurnFor(ownerID string, conversationID string) (ActiveTurnSnapshot, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for turnID, turn := range h.activeTurns {
		if turn.ownerID != ownerID || turn.conversationID != conversationID {
			continue
		}
		return ActiveTurnSnapshot{
			TurnID:         turnID,
			ConversationID: turn.conversationID,
			Status:         conversation.TurnProcessing,
		}, true
	}
	return ActiveTurnSnapshot{}, false
}

// CancelTurn closes an in-process Turn after checking its owner.
func (h *Host) CancelTurn(ctx context.Context, ownerID string, turnID string) error {
	h.mu.Lock()
	turn, ok := h.activeTurns[turnID]
	h.mu.Unlock()
	if !ok || turn.ownerID != ownerID || turn.session == nil {
		return errors.New("active turn not found")
	}
	return turn.session.Close(ctx)
}

// CancelConversationTurn closes the in-process Turn currently writing to a
// conversation. The UI stop button only knows the conversation (scheduled
// task runs and interface automations never hand it a turn id), so the host
// resolves the conversation's active turn itself.
func (h *Host) CancelConversationTurn(ctx context.Context, ownerID string, conversationID string) error {
	h.mu.Lock()
	var match *speech.TurnSession
	for _, turn := range h.activeTurns {
		if turn.ownerID == ownerID && turn.conversationID == conversationID && turn.session != nil {
			match = turn.session
			break
		}
	}
	h.mu.Unlock()
	if match == nil {
		return errors.New("active turn not found")
	}
	return match.Close(ctx)
}

// ResolveToolApproval sends an approval decision to an in-process Turn.
func (h *Host) ResolveToolApproval(ownerID string, turnID string, requestID string, decision provider.PermissionDecision) error {
	h.mu.Lock()
	turn, ok := h.activeTurns[turnID]
	h.mu.Unlock()
	if !ok || turn.ownerID != ownerID || turn.session == nil {
		return errors.New("active turn not found")
	}
	if !turn.session.ResolveToolApproval(requestID, decision) {
		return errors.New("approval request is no longer waiting")
	}
	return nil
}

func (h *Host) publishEvent(ownerID string, event contracts.Event) {
	h.mu.Lock()
	publish := h.publish
	h.mu.Unlock()
	if publish != nil {
		publish(ownerID, event)
	}
}

func isTerminalTurnEvent(eventType contracts.EventType) bool {
	return eventType == contracts.EventTurnCompleted ||
		eventType == contracts.EventTurnFailed ||
		eventType == contracts.EventTurnCanceled
}

func (h *Host) prepareTurn(ctx context.Context, ownerID string, agentID string, conversationID string) (conversation.Agent, []conversation.ConversationMember, conversation.Conversation, conversation.Turn, []conversation.Message, error) {
	// Runtime settings are user-scoped. The agentID argument remains in the
	// transport signature for old clients but is not used to select a stored
	// entity.
	agent, err := h.conversations.RuntimeAgent(ctx, ownerID)
	if err != nil {
		return conversation.Agent{}, nil, conversation.Conversation{}, conversation.Turn{}, nil, err
	}
	conv, err := h.conversations.GetConversation(ctx, ownerID, conversationID)
	if err != nil {
		return conversation.Agent{}, nil, conversation.Conversation{}, conversation.Turn{}, nil, err
	}
	// Working directories belong to the conversation, not the Agent profile.
	agent.PrimaryWorkingDir = conv.PrimaryWorkingDir
	agent.AdditionalWorkingDirs = append([]string(nil), conv.AdditionalWorkingDirs...)
	agent.SystemPrompt, err = h.conversations.EffectiveSystemPrompt(ctx, ownerID, conv, agent)
	if err != nil {
		return conversation.Agent{}, nil, conversation.Conversation{}, conversation.Turn{}, nil, err
	}
	turn, err := h.conversations.StartTurn(ctx, conversationID)
	if err != nil {
		return conversation.Agent{}, nil, conversation.Conversation{}, conversation.Turn{}, nil, err
	}
	messages, err := h.conversations.ListMessages(ctx, conversationID)
	if err != nil {
		_ = h.conversations.FailTurn(ctx, turn, "storage", err.Error())
		return conversation.Agent{}, nil, conversation.Conversation{}, conversation.Turn{}, nil, err
	}
	// Conversation participants are scheduler metadata by default. They must
	// not turn a normal user/agent chat into a sequential multi-member turn.
	// Team conversations are the explicit opt-in for that runtime behavior.
	var members []conversation.ConversationMember
	if conv.Type == "team" && conv.TeamID != "" {
		team, teamErr := h.conversations.GetTeam(ctx, ownerID, conv.TeamID)
		if teamErr != nil {
			_ = h.conversations.FailTurn(ctx, turn, "storage", teamErr.Error())
			return conversation.Agent{}, nil, conversation.Conversation{}, conversation.Turn{}, nil, teamErr
		}
		members = make([]conversation.ConversationMember, 0, len(team.Members))
		for _, member := range team.Members {
			members = append(members, conversation.ConversationMember{PersonID: member.PersonID, Person: member.Person, Name: member.Person.Name, Description: member.Person.Description, RoleDescription: member.RoleDescription, Position: member.Position})
		}
	}
	return agent, members, conv, turn, messages, nil
}

func newTurnRecorder(conversations *conversation.Service, ownerID string, conv conversation.Conversation, turn conversation.Turn, messages []conversation.Message, referenceContext []contracts.PromptReference, downstream speech.EventSink) *turnRecorder {
	return &turnRecorder{
		conversations:    conversations,
		turn:             turn,
		ownerID:          ownerID,
		conversation:     conv.ID,
		initialTitle:     durableTitle(conv.Title, messages),
		downstream:       downstream,
		workspace:        captureWorkspaceChanges(conv.PrimaryWorkingDir),
		referenceContext: append([]contracts.PromptReference(nil), referenceContext...),
	}
}

type turnRecorder struct {
	conversations *conversation.Service
	turn          conversation.Turn
	ownerID       string
	conversation  string
	initialTitle  string
	downstream    speech.EventSink

	mu             sync.Mutex
	userCommitted  bool
	assistantSaved bool
	terminal       bool
	persistErr     error
	toolEvents     []any
	blocks         []map[string]any
	thought        strings.Builder
	stepIndex      int
	lastStepID     string
	lastStep       provider.Message
	stepIDs        map[string]string
	stepIndexes    map[string]int
	// snapshotText is the concatenation of the text of every snapshotted step.
	// AssistantMessagePartial/Committed carry the whole turn's text, so what
	// follows this prefix is output no snapshot has reached yet.
	snapshotText     string
	pendingStepID    string
	pendingIndex     int
	pendingThought   string
	tokenUsage       *provider.ContextUsage
	workspace        *workspacechanges.Tracker
	fileChangesDone  bool
	referenceContext []contracts.PromptReference
	images           []provider.ImageInput
}

func (r *turnRecorder) Handle(ctx context.Context, event contracts.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.terminal {
		return nil
	}
	persistCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := r.persist(persistCtx, event); err != nil {
		r.terminal = true
		r.persistErr = err
		_ = r.conversations.FailTurn(persistCtx, r.turn, "storage", err.Error())
		if r.downstream != nil {
			_ = r.downstream(context.Background(), storageFailure(event, err))
		}
		return err
	}
	if r.downstream != nil {
		// Durable persistence must not depend on the browser socket. A closed
		// socket is expected during cancellation and should not prevent the
		// recorder from reaching a terminal state.
		if event.Type != contracts.EventAssistantMessagePartial && event.Type != contracts.EventModelContextUpdated {
			downstreamEvent := event
			if event.Type == contracts.EventAssistantMessageCommitted {
				downstreamEvent.Payload = r.committedPayload(event.Payload)
			}
			_ = r.downstream(ctx, downstreamEvent)
		}
	}
	return nil
}

func (r *turnRecorder) persistenceError() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.persistErr
}

func (r *turnRecorder) persist(ctx context.Context, event contracts.Event) error {
	switch event.Type {
	case contracts.EventLLMDelta:
		text := llmDeltaText(event.Payload)
		r.appendTextBlock("text", text)
	case contracts.EventLLMThoughtDelta:
		text := llmDeltaText(event.Payload)
		r.thought.WriteString(text)
		r.appendTextBlock("thought", text)
	case contracts.EventLLMRetryStatus:
		if payload, ok := retryStatusPayload(event.Payload); ok {
			if payload.ResetOutput {
				r.thought.Reset()
				r.blocks = retainRetryBlocks(r.blocks)
				r.toolEvents = nil
			}
			r.blocks = append(r.blocks, map[string]any{
				"kind": "retry", "attempt": payload.Attempt, "max_attempts": payload.MaxAttempts, "message": payload.Message,
			})
		}
	case contracts.EventModelContextUpdated:
		if messages, ok := event.Payload.([]provider.Message); ok {
			if err := r.persistStructuredSnapshot(ctx, event.ConversationID, event.TurnID, messages); err != nil {
				return err
			}
			return nil
		}
	case contracts.EventPlanUpdated:
		if payload, ok := planUpdatedPayload(event.Payload); ok {
			steps := make([]map[string]any, 0, len(payload.Steps))
			for _, step := range payload.Steps {
				steps = append(steps, map[string]any{
					"id": step.ID, "title": step.Title, "status": step.Status, "detail": step.Detail,
				})
			}
			block := map[string]any{
				"kind": "plan", "steps": steps, "current_step_id": payload.CurrentStepID,
				"note": payload.Note, "revision": payload.Revision,
			}
			replaced := false
			for index, existing := range r.blocks {
				if existing["kind"] == "plan" {
					r.blocks[index] = block
					replaced = true
					break
				}
			}
			if !replaced {
				r.blocks = append(r.blocks, block)
			}
		}
	case contracts.EventToolCall, contracts.EventToolApprovalRequested, contracts.EventToolResult:
		activity := map[string]any{"type": event.Type, "payload": event.Payload}
		r.toolEvents = append(r.toolEvents, activity)
		r.updateToolBlock(activity)
		if err := r.persistStructuredTool(ctx, event); err != nil {
			return err
		}
	case contracts.EventContextUsageUpdated:
		if usage, ok := event.Payload.(contracts.ContextUsagePayload); ok {
			r.tokenUsage = &provider.ContextUsage{
				SystemPromptTokens: usage.SystemPromptTokens, HistoryTokens: usage.HistoryTokens,
				ToolsMCPTokens: usage.ToolsMCPTokens, SkillTokens: usage.SkillTokens,
				CurrentPromptTokens: usage.CurrentPromptTokens, TotalTokens: usage.TotalTokens,
				MaxContextTokens: usage.MaxContextTokens, Estimated: usage.Estimated,
			}
		}
	case contracts.EventUserMessageCommitted:
		if r.userCommitted {
			return nil
		}
		text := transcriptText(event.Payload)
		if text == "" && len(r.images) == 0 {
			return errors.New("final transcript is empty")
		}
		if len(r.referenceContext) > 0 || len(r.images) > 0 {
			encoded, err := json.Marshal(map[string]any{"reference_context": r.referenceContext, "images": r.images})
			if err != nil {
				return err
			}
			if err := r.conversations.AppendStructuredMessage(ctx, conversation.Message{ConversationID: event.ConversationID, TurnID: event.TurnID, Kind: conversation.MessageKindUser, Role: "user", Text: text, Metadata: string(encoded), Status: "completed"}); err != nil {
				return err
			}
		} else if err := r.conversations.AppendStructuredMessage(ctx, conversation.Message{ConversationID: event.ConversationID, TurnID: event.TurnID, Kind: conversation.MessageKindUser, Role: "user", Text: text, Status: "completed"}); err != nil {
			return err
		}
		if r.initialTitle == "" && text != "" {
			title := titleFromText(text)
			if _, err := r.conversations.UpdateConversation(ctx, r.ownerID, conversation.ConversationPatch{ID: r.conversation, Title: &title}); err != nil {
				return err
			}
			r.initialTitle = title
		}
		r.userCommitted = true
	case contracts.EventAssistantMessageCommitted:
		// The payload is the whole turn's text. It is the final answer only for
		// runtimes that emit no protocol snapshots; otherwise the snapshot of
		// the final model output is the authority.
		r.appendWorkspaceChanges(ctx)
		if r.assistantSaved || len(r.stepIDs) > 0 {
			if len(fileChangeBlocks(r.blocks)) > 0 && r.lastStepID != "" {
				if err := r.persistIndexedStep(ctx, event.ConversationID, event.TurnID, r.lastStep, r.stepIndex, r.lastStepID, true); err != nil {
					return err
				}
			}
			return nil
		}
		text := committedText(event.Payload)
		if r.pendingStepID == "" {
			if text == "" {
				return nil
			}
			// Runtimes without checkpoints only report the answer once.
			r.pendingStepID, r.pendingIndex = event.TurnID+":step:"+strconv.Itoa(r.stepIndex+1), r.stepIndex+1
			r.pendingThought = r.thought.String()
		}
		if err := r.persistIndexedStep(ctx, event.ConversationID, event.TurnID,
			provider.Message{Role: "assistant", Text: text, ReasoningSummary: r.pendingThought},
			r.pendingIndex, r.pendingStepID, true); err != nil {
			return err
		}
		r.assistantSaved = true
	case contracts.EventAssistantMessagePartial:
		if r.assistantSaved {
			return nil
		}
		text, thought := partialMessage(event.Payload)
		if text == "" && thought == "" {
			return nil
		}
		// The payload is the whole turn's text, never one step's, so a
		// checkpoint always describes the step that follows the last snapshot.
		return r.persistPendingStep(ctx, event.ConversationID, event.TurnID, text, thought)
	case contracts.EventTurnCompleted:
		if err := r.conversations.CompleteTurn(ctx, r.turn); err != nil {
			return err
		}
		r.terminal = true
	case contracts.EventTurnFailed:
		stage, message := failureDetails(event.Payload)
		if err := r.conversations.FailTurn(ctx, r.turn, stage, message); err != nil {
			return err
		}
		r.terminal = true
	case contracts.EventTurnCanceled:
		if err := r.conversations.CancelTurn(ctx, r.turn); err != nil {
			return err
		}
		r.terminal = true
	}
	return nil
}

func (r *turnRecorder) appendWorkspaceChanges(ctx context.Context) {
	if r.fileChangesDone {
		return
	}
	r.fileChangesDone = true
	if r.workspace == nil {
		return
	}
	changes, err := r.workspace.Collect(ctx)
	if err != nil || len(changes.Files) == 0 {
		return
	}
	r.blocks = append(r.blocks, changes.Block())
}

func (r *turnRecorder) committedPayload(payload any) any {
	fileBlocks := make([]map[string]any, 0, 1)
	for _, block := range r.blocks {
		if block["kind"] == "file_changes" {
			fileBlocks = append(fileBlocks, block)
		}
	}
	if len(fileBlocks) == 0 {
		return payload
	}
	return map[string]any{
		"text":   committedText(payload),
		"blocks": fileBlocks,
	}
}

func providerMessageKey(message provider.Message) string {
	raw, _ := json.Marshal(message)
	return string(raw)
}

func (r *turnRecorder) persistStructuredSnapshot(ctx context.Context, conversationID, turnID string, messages []provider.Message) error {
	if r.stepIDs == nil {
		r.stepIDs = make(map[string]string)
		r.stepIndexes = make(map[string]int)
	}
	for index := range messages {
		message := messages[index]
		switch message.Role {
		case "user":
			if !r.userCommitted {
				if err := r.conversations.AppendStructuredMessage(ctx, conversation.Message{
					ConversationID: conversationID,
					TurnID:         turnID,
					Kind:           conversation.MessageKindUser,
					Role:           "user",
					Text:           conversation.NormalizeUserMessageText(message.Text),
					Status:         "completed",
				}); err != nil {
					return err
				}
				r.userCommitted = true
			}
		case "assistant":
			key := providerMessageKey(message)
			stepID := r.stepIDs[key]
			stepIndex := r.stepIndexes[key]
			if stepID == "" {
				// Checkpoints stream the text before the model finishes, so the
				// next step may already exist as a pending row. Claim it instead
				// of opening a second step for the same model output.
				r.stepIndex++
				if claimed := r.pendingStepID; claimed != "" {
					stepID = claimed
					r.pendingStepID = ""
				} else {
					stepID = turnID + ":step:" + strconv.Itoa(r.stepIndex)
				}
				stepIndex = r.stepIndex
				r.stepIDs[key] = stepID
				r.stepIndexes[key] = stepIndex
				r.snapshotText += message.Text
			}
			r.lastStepID = stepID
			r.lastStep = message
			if err := r.persistIndexedStep(ctx, conversationID, turnID, message, stepIndex, stepID, len(message.ToolCalls) == 0); err != nil {
				return err
			}
		case "tool":
			call := provider.ToolCall{ID: message.ToolCallID, Name: message.Name, Arguments: json.RawMessage(`{}`)}
			for previous := index - 1; previous >= 0; previous-- {
				if messages[previous].Role != "assistant" {
					continue
				}
				for _, candidate := range messages[previous].ToolCalls {
					if candidate.ID == message.ToolCallID {
						call = candidate
					}
				}
				break
			}
			raw, err := json.Marshal(provider.StoredMessageEnvelope{
				Version:  provider.StoredMessageSchemaVersion,
				Kind:     "tool_call",
				StepID:   message.ToolCallID,
				ToolCall: &call,
				ToolResult: &provider.ToolResult{
					ID: message.ToolCallID, Name: message.Name, Arguments: call.Arguments,
					Content: message.Text, IsError: message.IsError,
				},
			})
			if err != nil {
				return err
			}
			if err := r.conversations.UpsertStructuredMessage(ctx, conversation.Message{
				ConversationID: conversationID,
				TurnID:         turnID,
				Kind:           conversation.MessageKindToolCall,
				StepID:         message.ToolCallID,
				Role:           "assistant",
				Text:           message.Text,
				Metadata:       string(raw),
				Status:         "completed",
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// persistPendingStep keeps streamed output that no snapshot covers yet, such
// as the final answer when the turn is canceled mid-stream. It always uses the
// index right after the last snapshotted step, so it is the row the snapshot of
// the same model output claims when the model finishes.
func (r *turnRecorder) persistPendingStep(ctx context.Context, conversationID, turnID, text, thought string) error {
	if !strings.HasPrefix(text, r.snapshotText) {
		// A retried model call can restart the output; keep it all rather than
		// dropping text on a guess.
		r.snapshotText = ""
	}
	uncovered := strings.TrimPrefix(text, r.snapshotText)
	if uncovered == "" {
		// Everything streamed so far is already covered by an authoritative
		// snapshot: the checkpoint must neither open a new step row (a
		// call-less duplicate would orphan the snapshot's tool results and
		// poison the next request's history) nor duplicate the thought that
		// the snapshot already carries.
		return nil
	}
	if r.pendingStepID == "" {
		r.pendingStepID, r.pendingIndex = turnID+":step:"+strconv.Itoa(r.stepIndex+1), r.stepIndex+1
	}
	if thought != "" {
		r.pendingThought = thought
	}
	return r.persistIndexedStep(ctx, conversationID, turnID,
		provider.Message{Role: "assistant", Text: uncovered, ReasoningSummary: r.pendingThought},
		r.pendingIndex, r.pendingStepID, false)
}

// persistStructuredStep stores the fallback step written from whole-turn
// assistant text events, which only runtimes without protocol snapshots emit.
func (r *turnRecorder) persistStructuredStep(ctx context.Context, conversationID, turnID string, message provider.Message, terminal bool) error {
	return r.persistIndexedStep(ctx, conversationID, turnID, message, r.stepIndex, r.lastStepID, terminal)
}

// persistIndexedStep stores one step under a fixed id and index. Re-storing the
// same step must never move it, so both values are taken from the step, not
// from the recorder's running counter.
func (r *turnRecorder) persistIndexedStep(ctx context.Context, conversationID, turnID string, message provider.Message, stepIndex int, stepID string, terminal bool) error {
	metadata, err := structuredStepMetadata(&message, r.tokenUsage, stepIndex, stepID, terminal, fileChangeBlocks(r.blocks))
	if err != nil {
		return err
	}
	return r.conversations.UpsertStructuredMessage(ctx, conversation.Message{
		ConversationID: conversationID,
		TurnID:         turnID,
		Kind:           conversation.MessageKindAssistantStep,
		StepID:         stepID,
		StepIndex:      stepIndex,
		Role:           "assistant",
		Text:           message.Text,
		Metadata:       metadata,
		Status:         "completed",
	})
}

func structuredStepMetadata(message *provider.Message, usage *provider.ContextUsage, stepIndex int, stepID string, terminal bool, blocks []map[string]any) (string, error) {
	envelope := provider.StoredMessageEnvelope{
		Version:    provider.StoredMessageSchemaVersion,
		Kind:       "assistant_step",
		StepID:     stepID,
		StepIndex:  stepIndex,
		Message:    *message,
		TokenUsage: usage,
		Terminal:   terminal,
		Blocks:     blocks,
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func fileChangeBlocks(blocks []map[string]any) []map[string]any {
	result := make([]map[string]any, 0, len(blocks))
	for _, block := range blocks {
		if block["kind"] == "file_changes" {
			result = append(result, block)
		}
	}
	return result
}

func (r *turnRecorder) persistStructuredTool(ctx context.Context, event contracts.Event) error {
	var id, name string
	var arguments json.RawMessage
	var result *provider.ToolResult
	switch event.Type {
	case contracts.EventToolCall:
		payload, ok := event.Payload.(contracts.ToolCallPayload)
		if !ok {
			return nil
		}
		id, name = payload.ID, payload.Name
		arguments, _ = json.Marshal(payload.Arguments)
	case contracts.EventToolApprovalRequested:
		payload, ok := event.Payload.(contracts.ToolApprovalPayload)
		if !ok {
			return nil
		}
		id, name = payload.ID, payload.Name
		arguments, _ = json.Marshal(payload.Arguments)
	case contracts.EventToolResult:
		payload, ok := event.Payload.(contracts.ToolResultPayload)
		if !ok {
			return nil
		}
		id, name = payload.ID, payload.Name
		arguments, _ = json.Marshal(payload.Arguments)
		result = &provider.ToolResult{ID: payload.ID, Name: payload.Name, Arguments: arguments, Content: payload.Content, IsError: payload.IsError}
	default:
		return nil
	}
	if id == "" || name == "" {
		return nil
	}
	if len(arguments) == 0 || string(arguments) == "null" {
		arguments = json.RawMessage(`{}`)
	}
	envelope := provider.StoredMessageEnvelope{
		Version:    provider.StoredMessageSchemaVersion,
		Kind:       "tool_call",
		StepID:     id,
		ToolCall:   &provider.ToolCall{ID: id, Name: name, Arguments: arguments},
		ToolResult: result,
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	text := ""
	if result != nil {
		text = result.Content
	}
	return r.conversations.UpsertStructuredMessage(ctx, conversation.Message{
		ConversationID: event.ConversationID,
		TurnID:         event.TurnID,
		Kind:           conversation.MessageKindToolCall,
		StepID:         id,
		Role:           "assistant",
		Text:           text,
		Metadata:       string(raw),
		Status:         "completed",
	})
}

func (r *turnRecorder) appendTextBlock(kind, text string) {
	if text == "" {
		return
	}
	if len(r.blocks) > 0 && r.blocks[len(r.blocks)-1]["kind"] == kind {
		r.blocks[len(r.blocks)-1]["text"] = r.blocks[len(r.blocks)-1]["text"].(string) + text
		return
	}
	r.blocks = append(r.blocks, map[string]any{"kind": kind, "text": text})
}

func (r *turnRecorder) updateToolBlock(activity map[string]any) {
	payload, _ := activity["payload"].(map[string]any)
	id, _ := payload["id"].(string)
	if id == "" {
		encoded, _ := json.Marshal(activity["payload"])
		var decoded map[string]any
		if json.Unmarshal(encoded, &decoded) == nil {
			payload = decoded
			id, _ = payload["id"].(string)
		}
	}
	for index, block := range r.blocks {
		if block["kind"] != "tool" || block["id"] != id {
			continue
		}
		previous, _ := r.blocks[index]["activity"].(map[string]any)
		mergedPayload := map[string]any{}
		if previousPayload := normalizePayloadMap(previous["payload"]); previousPayload != nil {
			for key, value := range previousPayload {
				mergedPayload[key] = value
			}
		}
		if nextPayload := normalizePayloadMap(activity["payload"]); nextPayload != nil {
			for key, value := range nextPayload {
				mergedPayload[key] = value
			}
		}
		mergedActivity := map[string]any{"type": activity["type"], "payload": mergedPayload}
		r.blocks[index] = map[string]any{"kind": "tool", "id": id, "activity": mergedActivity}
		return
	}
	r.blocks = append(r.blocks, map[string]any{"kind": "tool", "id": id, "activity": activity})
}

func normalizePayloadMap(value any) map[string]any {
	if payload, ok := value.(map[string]any); ok {
		return payload
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil {
		return nil
	}
	return payload
}

func durableTitle(title string, messages []conversation.Message) string {
	if len(messages) == 0 && (title == "" || title == "New conversation" || title == "WebSocket conversation") {
		return ""
	}
	return title
}

func titleFromText(text string) string {
	runes := []rune(text)
	if len(runes) > 32 {
		return string(runes[:32]) + "..."
	}
	return text
}

func captureWorkspaceChanges(root string) *workspacechanges.Tracker {
	tracker, err := workspacechanges.Capture(context.Background(), root)
	if err != nil {
		return nil
	}
	return tracker
}

func historyFromMessages(messages []conversation.Message) []string {
	history := make([]string, 0, len(messages))
	for _, message := range messages {
		history = append(history, message.Role+": "+message.Text)
	}
	return history
}

func transcriptText(payload any) string {
	switch value := payload.(type) {
	case contracts.TranscriptPayload:
		return value.Text
	case map[string]any:
		text, _ := value["text"].(string)
		return text
	default:
		return ""
	}
}

func committedText(payload any) string {
	switch value := payload.(type) {
	case map[string]string:
		return value["text"]
	case map[string]any:
		text, _ := value["text"].(string)
		return text
	default:
		return ""
	}
}

func partialMessage(payload any) (string, string) {
	switch value := payload.(type) {
	case map[string]string:
		return value["text"], value["thought"]
	case map[string]any:
		text, _ := value["text"].(string)
		thought, _ := value["thought"].(string)
		return text, thought
	default:
		return "", ""
	}
}

func llmDeltaText(payload any) string {
	switch value := payload.(type) {
	case contracts.LLMDeltaPayload:
		return value.Text
	case *contracts.LLMDeltaPayload:
		if value != nil {
			return value.Text
		}
	case map[string]string:
		return value["text"]
	case map[string]any:
		text, _ := value["text"].(string)
		return text
	}
	return ""
}

func retryStatusPayload(payload any) (contracts.LLMRetryStatusPayload, bool) {
	switch value := payload.(type) {
	case contracts.LLMRetryStatusPayload:
		return value, true
	case *contracts.LLMRetryStatusPayload:
		if value != nil {
			return *value, true
		}
	case map[string]any:
		attempt, attemptOK := value["attempt"].(float64)
		maxAttempts, maxOK := value["max_attempts"].(float64)
		message, messageOK := value["message"].(string)
		if attemptOK && maxOK && messageOK {
			return contracts.LLMRetryStatusPayload{Attempt: int(attempt), MaxAttempts: int(maxAttempts), Message: message}, true
		}
	}
	return contracts.LLMRetryStatusPayload{}, false
}

func planUpdatedPayload(payload any) (contracts.PlanUpdatedPayload, bool) {
	switch value := payload.(type) {
	case contracts.PlanUpdatedPayload:
		return value, true
	case *contracts.PlanUpdatedPayload:
		if value != nil {
			return *value, true
		}
	case map[string]any:
		raw, err := json.Marshal(value)
		if err != nil {
			return contracts.PlanUpdatedPayload{}, false
		}
		var decoded contracts.PlanUpdatedPayload
		if json.Unmarshal(raw, &decoded) == nil {
			return decoded, true
		}
	}
	return contracts.PlanUpdatedPayload{}, false
}

func retainRetryBlocks(blocks []map[string]any) []map[string]any {
	retained := make([]map[string]any, 0, len(blocks))
	for _, block := range blocks {
		if block["kind"] == "retry" {
			retained = append(retained, block)
		}
	}
	return retained
}

func failureDetails(payload any) (string, string) {
	if value, ok := payload.(contracts.TurnFailedPayload); ok {
		return value.Stage, value.UserMessage
	}
	return "runtime", "turn failed"
}

func storageFailure(source contracts.Event, err error) contracts.Event {
	traceID := source.TraceID
	if traceID == "" {
		traceID = telemetry.TraceID(context.Background())
	}
	return contracts.Event{
		ID:             telemetry.NewEventID(),
		CorrelationID:  source.CorrelationID,
		Type:           contracts.EventTurnFailed,
		ConversationID: source.ConversationID,
		TurnID:         source.TurnID,
		TraceID:        traceID,
		Payload: contracts.TurnFailedPayload{
			Stage:       "storage",
			Retryable:   false,
			UserMessage: err.Error(),
			TraceID:     traceID,
		},
		CreatedAt: time.Now().UTC(),
	}
}
