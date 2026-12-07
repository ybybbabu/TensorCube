package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"voice-agent-system/internal/provider"
)

const (
	defaultSubagentMaxDepth      = 1
	defaultSubagentMaxConcurrent = 4
)

var (
	ErrSubagentNotFound  = errors.New("agent: subagent not found")
	ErrSubagentTaskEmpty = errors.New("agent: subagent task is empty")
)

// SubagentStatus is the lifecycle state of one delegated execution.
type SubagentStatus string

const (
	SubagentRunning   SubagentStatus = "running"
	SubagentCompleted SubagentStatus = "completed"
	SubagentFailed    SubagentStatus = "failed"
	SubagentCanceled  SubagentStatus = "canceled"
)

// SubagentSummary is intentionally transport-neutral. The parent Agent can
// inspect it through tools, while a future UI can expose the same data.
type SubagentSummary struct {
	ID          string         `json:"id"`
	ParentRunID string         `json:"parent_run_id,omitempty"`
	Role        string         `json:"role,omitempty"`
	Task        string         `json:"task"`
	Status      SubagentStatus `json:"status"`
	Result      string         `json:"result,omitempty"`
	Error       string         `json:"error,omitempty"`
	StartedAt   time.Time      `json:"started_at"`
	FinishedAt  *time.Time     `json:"finished_at,omitempty"`
}

type subagentRun struct {
	SubagentSummary
	ownerID string
	cancel  context.CancelFunc
	done    chan struct{}
}

type subagentExecutor func(context.Context, provider.AgentRequest) (<-chan provider.AgentEvent, error)

type agentEventSinkKey struct{}

func withAgentEventSink(ctx context.Context, sink func(provider.AgentEvent) error) context.Context {
	return context.WithValue(ctx, agentEventSinkKey{}, sink)
}

func agentEventSinkFromContext(ctx context.Context) func(provider.AgentEvent) error {
	sink, _ := ctx.Value(agentEventSinkKey{}).(func(provider.AgentEvent) error)
	return sink
}

// SubagentManager owns delegated runs for one Agent runtime process. Runs are
// intentionally independent from conversation members and are not injected
// into the parent conversation history automatically.
type SubagentManager struct {
	mu       sync.Mutex
	runs     map[string]*subagentRun
	execute  subagentExecutor
	maxDepth int
}

func NewSubagentManager(execute subagentExecutor) *SubagentManager {
	return &SubagentManager{runs: make(map[string]*subagentRun), execute: execute, maxDepth: defaultSubagentMaxDepth}
}

func (m *SubagentManager) Start(ctx context.Context, parent provider.AgentRequest, role, task, workingDir string, additionalDirectories []string) (SubagentSummary, error) {
	if m == nil || m.execute == nil {
		return SubagentSummary{}, errors.New("agent: subagent manager is not configured")
	}
	task = strings.TrimSpace(task)
	if task == "" {
		return SubagentSummary{}, ErrSubagentTaskEmpty
	}
	if parent.Depth >= m.maxDepth {
		return SubagentSummary{}, fmt.Errorf("agent: subagent maximum depth %d reached", m.maxDepth)
	}
	id, err := newSubagentID()
	if err != nil {
		return SubagentSummary{}, err
	}
	childCtx, cancel := context.WithCancel(ctx)
	now := time.Now().UTC()
	run := &subagentRun{
		SubagentSummary: SubagentSummary{ID: id, ParentRunID: parent.RunID, Role: strings.TrimSpace(role), Task: task, Status: SubagentRunning, StartedAt: now},
		ownerID:         parent.OwnerID,
		cancel:          cancel,
		done:            make(chan struct{}),
	}
	m.mu.Lock()
	active := 0
	for _, existing := range m.runs {
		if existing.Status == SubagentRunning {
			active++
		}
	}
	if active >= defaultSubagentMaxConcurrent {
		m.mu.Unlock()
		cancel()
		return SubagentSummary{}, fmt.Errorf("agent: maximum concurrent subagents %d reached", defaultSubagentMaxConcurrent)
	}
	m.runs[id] = run
	m.mu.Unlock()

	child := parent
	child.RunID = id
	child.ParentRunID = parent.RunID
	child.Depth = parent.Depth + 1
	// A child gets a task-scoped execution context. It can use the project
	// workspace and MCP servers, but does not receive member-management tools.
	child.ConversationID = ""
	child.History = append([]string(nil), parent.History...)
	child.Prompt = task
	child.WorkingDir = firstNonEmpty(strings.TrimSpace(workingDir), parent.WorkingDir)
	if len(additionalDirectories) > 0 {
		child.AdditionalDirectories = append([]string(nil), additionalDirectories...)
	}
	child.SystemPrompt = subagentSystemPrompt(parent.SystemPrompt, role)

	go m.run(childCtx, run, child)
	return run.SubagentSummary, nil
}

func (m *SubagentManager) run(ctx context.Context, run *subagentRun, request provider.AgentRequest) {
	defer close(run.done)
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if run.Status == SubagentRunning {
			if err := ctx.Err(); err != nil {
				run.Status = SubagentCanceled
				run.Error = err.Error()
			} else {
				run.Status = SubagentCompleted
			}
		}
		now := time.Now().UTC()
		run.FinishedAt = &now
	}()
	events, err := m.execute(ctx, request)
	if err != nil {
		m.finishError(run, err)
		return
	}
	var result strings.Builder
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-events:
			if !ok {
				m.finishResult(run, result.String())
				return
			}
			if event.Delta != "" {
				result.WriteString(event.Delta)
			}
			if event.Err != nil {
				m.finishError(run, event.Err)
				return
			}
			if event.Done {
				m.finishResult(run, result.String())
				return
			}
			// Child tool activity and approval requests are forwarded directly to
			// the parent turn's event sink. Child prose remains inside the child
			// run and is returned only by wait_subagent.
			if sink := agentEventSinkFromContext(ctx); sink != nil {
				if event.ToolCall != nil || event.ToolResult != nil || event.ApprovalRequest != nil {
					_ = sink(provider.AgentEvent{ToolCall: event.ToolCall, ToolResult: event.ToolResult, ApprovalRequest: event.ApprovalRequest})
				}
			}
		}
	}
}

func (m *SubagentManager) finishResult(run *subagentRun, result string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if run.Status == SubagentRunning {
		run.Result = strings.TrimSpace(result)
	}
}

func (m *SubagentManager) finishError(run *subagentRun, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if run.Status == SubagentRunning {
		run.Status = SubagentFailed
		run.Error = err.Error()
	}
}

func (m *SubagentManager) Get(id string) (SubagentSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	run, ok := m.runs[id]
	if !ok {
		return SubagentSummary{}, ErrSubagentNotFound
	}
	return run.SubagentSummary, nil
}

func (m *SubagentManager) getOwned(id, ownerID string) (*subagentRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	run, ok := m.runs[id]
	if !ok || run.ownerID != ownerID {
		return nil, ErrSubagentNotFound
	}
	return run, nil
}

func (m *SubagentManager) List(parentRunID string) []SubagentSummary {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]SubagentSummary, 0)
	for _, run := range m.runs {
		if parentRunID == "" || run.ParentRunID == parentRunID {
			result = append(result, run.SubagentSummary)
		}
	}
	return result
}

func (m *SubagentManager) ListOwned(ownerID, parentRunID string) []SubagentSummary {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]SubagentSummary, 0)
	for _, run := range m.runs {
		if run.ownerID == ownerID && (parentRunID == "" || run.ParentRunID == parentRunID) {
			result = append(result, run.SubagentSummary)
		}
	}
	return result
}

func (m *SubagentManager) Wait(ctx context.Context, id string) (SubagentSummary, error) {
	m.mu.Lock()
	run, ok := m.runs[id]
	m.mu.Unlock()
	if !ok {
		return SubagentSummary{}, ErrSubagentNotFound
	}
	select {
	case <-run.done:
		return m.Get(id)
	case <-ctx.Done():
		return SubagentSummary{}, ctx.Err()
	}
}

func (m *SubagentManager) WaitOwned(ctx context.Context, ownerID, id string) (SubagentSummary, error) {
	run, err := m.getOwned(id, ownerID)
	if err != nil {
		return SubagentSummary{}, err
	}
	select {
	case <-run.done:
		return m.Get(id)
	case <-ctx.Done():
		return SubagentSummary{}, ctx.Err()
	}
}

func (m *SubagentManager) Cancel(id string) error {
	m.mu.Lock()
	run, ok := m.runs[id]
	m.mu.Unlock()
	if !ok {
		return ErrSubagentNotFound
	}
	run.cancel()
	return nil
}

func (m *SubagentManager) CancelOwned(ownerID, id string) error {
	run, err := m.getOwned(id, ownerID)
	if err != nil {
		return err
	}
	run.cancel()
	return nil
}

type subagentTools struct {
	manager *SubagentManager
	parent  provider.AgentRequest
}

func NewSubagentTools(manager *SubagentManager, parent provider.AgentRequest) []Tool {
	if manager == nil || parent.Depth >= manager.maxDepth {
		return nil
	}
	return []Tool{
		spawnSubagentTool{manager: manager, parent: parent},
		listSubagentsTool{manager: manager, parent: parent},
		waitSubagentTool{manager: manager, ownerID: parent.OwnerID},
		cancelSubagentTool{manager: manager, ownerID: parent.OwnerID},
	}
}

type spawnSubagentTool struct {
	manager *SubagentManager
	parent  provider.AgentRequest
}

func (spawnSubagentTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "spawn_subagent", Description: "Start an independent subagent for a focused project task. Use wait_subagent to collect its result.", InputSchema: json.RawMessage(`{"type":"object","properties":{"role":{"type":"string"},"task":{"type":"string"},"working_dir":{"type":"string"},"additional_directories":{"type":"array","items":{"type":"string"}}},"required":["task"]}`)}
}
func (t spawnSubagentTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var input struct {
		Role                  string   `json:"role"`
		Task                  string   `json:"task"`
		WorkingDir            string   `json:"working_dir"`
		AdditionalDirectories []string `json:"additional_directories"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", err
	}
	run, err := t.manager.Start(ctx, t.parent, input.Role, input.Task, input.WorkingDir, input.AdditionalDirectories)
	if err != nil {
		return "", err
	}
	return encodeSubagentResult(run)
}

type listSubagentsTool struct {
	manager *SubagentManager
	parent  provider.AgentRequest
}

func (listSubagentsTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "list_subagents", Description: "List subagents created by this Agent run and their current status.", InputSchema: json.RawMessage(`{"type":"object","properties":{}}`)}
}
func (t listSubagentsTool) Execute(context.Context, json.RawMessage) (string, error) {
	return encodeSubagentResults(t.manager.ListOwned(t.parent.OwnerID, t.parent.RunID))
}

type waitSubagentTool struct {
	manager *SubagentManager
	ownerID string
}

func (waitSubagentTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "wait_subagent", Description: "Wait for a subagent to finish and return its result.", InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},"timeout_seconds":{"type":"integer","minimum":1}},"required":["id"]}`)}
}
func (t waitSubagentTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var input struct {
		ID             string `json:"id"`
		TimeoutSeconds int    `json:"timeout_seconds"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", err
	}
	waitCtx := ctx
	if input.TimeoutSeconds > 0 {
		var cancel context.CancelFunc
		waitCtx, cancel = context.WithTimeout(ctx, time.Duration(input.TimeoutSeconds)*time.Second)
		defer cancel()
	}
	run, err := t.manager.WaitOwned(waitCtx, t.ownerID, strings.TrimSpace(input.ID))
	if err != nil {
		return "", err
	}
	return encodeSubagentResult(run)
}

type cancelSubagentTool struct {
	manager *SubagentManager
	ownerID string
}

func (cancelSubagentTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "cancel_subagent", Description: "Cancel a running subagent.", InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`)}
}
func (t cancelSubagentTool) Execute(_ context.Context, args json.RawMessage) (string, error) {
	var input struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", err
	}
	if err := t.manager.CancelOwned(t.ownerID, strings.TrimSpace(input.ID)); err != nil {
		return "", err
	}
	return `{"status":"cancel_requested"}`, nil
}

func encodeSubagentResult(value SubagentSummary) (string, error) {
	raw, err := json.Marshal(value)
	return string(raw), err
}
func encodeSubagentResults(value []SubagentSummary) (string, error) {
	raw, err := json.Marshal(value)
	return string(raw), err
}

func subagentSystemPrompt(base, role string) string {
	role = strings.TrimSpace(role)
	if role == "" {
		role = "specialist"
	}
	return strings.TrimSpace(base) + "\n\nYou are a delegated subagent with the role: " + role + ". Work only on the assigned task. Return a concise result, changed files, tests, and blockers to the parent Agent. Do not address the end user directly."
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func newSubagentID() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "subagent_" + hex.EncodeToString(raw[:]), nil
}
