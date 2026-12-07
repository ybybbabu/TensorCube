package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"voice-agent-system/internal/provider"
)

const planUpdateToolName = "update_plan"

type planState struct {
	mu      sync.Mutex
	steps   []provider.PlanStep
	current string
	note    string
	rev     int
	emit    func(provider.PlanUpdate)
}

func newPlanState(emit func(provider.PlanUpdate)) *planState {
	return &planState{emit: emit}
}

type planUpdateTool struct {
	state *planState
}

func (planUpdateTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{
		Name:        planUpdateToolName,
		Description: "Maintain a concise user-visible execution plan for complex tasks. Use only when planning helps; update it as work progresses.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"steps":{"type":"array","minItems":0,"maxItems":50,"items":{"type":"object","properties":{"id":{"type":"string"},"title":{"type":"string"},"status":{"type":"string","enum":["pending","in_progress","completed","failed","skipped"]},"detail":{"type":"string"}},"required":["id","title","status"]}},"current_step_id":{"type":"string"},"note":{"type":"string"}},"required":["steps"]}`),
	}
}

func (t planUpdateTool) Execute(_ context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		Steps         []provider.PlanStep `json:"steps"`
		CurrentStepID string              `json:"current_step_id"`
		Note          string              `json:"note"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", fmt.Errorf("update_plan arguments: %w", err)
	}
	if len(input.Steps) > 50 {
		return "", errors.New("update_plan: at most 50 steps are allowed")
	}
	seen := make(map[string]struct{}, len(input.Steps))
	for index := range input.Steps {
		step := &input.Steps[index]
		step.ID = strings.TrimSpace(step.ID)
		step.Title = strings.TrimSpace(step.Title)
		step.Status = strings.TrimSpace(step.Status)
		step.Detail = strings.TrimSpace(step.Detail)
		if step.ID == "" || step.Title == "" {
			return "", errors.New("update_plan: every step requires id and title")
		}
		if _, exists := seen[step.ID]; exists {
			return "", fmt.Errorf("update_plan: duplicate step id %q", step.ID)
		}
		seen[step.ID] = struct{}{}
		switch step.Status {
		case "pending", "in_progress", "completed", "failed", "skipped":
		default:
			return "", fmt.Errorf("update_plan: unsupported status %q", step.Status)
		}
	}
	input.CurrentStepID = strings.TrimSpace(input.CurrentStepID)
	if input.CurrentStepID != "" {
		if _, exists := seen[input.CurrentStepID]; !exists {
			return "", fmt.Errorf("update_plan: current step %q does not exist", input.CurrentStepID)
		}
	}

	t.state.mu.Lock()
	t.state.steps = append([]provider.PlanStep(nil), input.Steps...)
	t.state.current = input.CurrentStepID
	t.state.note = strings.TrimSpace(input.Note)
	t.state.rev++
	update := provider.PlanUpdate{
		Steps:         append([]provider.PlanStep(nil), t.state.steps...),
		CurrentStepID: t.state.current,
		Note:          t.state.note,
		Revision:      t.state.rev,
	}
	emit := t.state.emit
	t.state.mu.Unlock()
	if emit != nil {
		emit(update)
	}
	raw, err := json.Marshal(update)
	return string(raw), err
}

func isPlanControlTool(name string) bool {
	return name == planUpdateToolName
}
