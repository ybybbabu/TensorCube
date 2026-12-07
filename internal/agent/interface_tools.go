package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"voice-agent-system/internal/provider"
)

// InterfaceToolActions 是 Agent 与用户界面服务之间的最小桥接。
type InterfaceToolActions struct {
	List   func(context.Context, string) (string, error)
	Get    func(context.Context, string, string) (string, error)
	Create func(context.Context, string, string, string, string) (string, error)
	Update func(context.Context, string, string, string, string, string, *int64) (string, error)
	Patch  func(context.Context, string, string, *string, *string, *string, *int64) (string, error)
	// SaveAutomation binds or replaces the command attached to an interface.
	// It is the same path the management page uses, so the scheduler task and
	// the interface version stay consistent.
	SaveAutomation func(context.Context, string, string, InterfaceAutomationInput) (string, error)
}

// InterfaceAutomationInput 是界面已有的“界面指令”：执行指令及其自动执行计划。
type InterfaceAutomationInput struct {
	Prompt          string `json:"prompt"`
	Recurrence      string `json:"recurrence"`
	IntervalSeconds int    `json:"interval_seconds"`
	CronExpression  string `json:"cron_expression"`
	Enabled         bool   `json:"enabled"`
}

const interfaceAutomationSchema = `,"automation":{"type":"object","description":"The interface command shown as 界面指令 in the management page. Omit to leave it unchanged.","properties":{"prompt":{"type":"string","description":"What the agent should do to update this interface."},"recurrence":{"type":"string","enum":["interval","cron","once"]},"interval_seconds":{"type":"integer","minimum":1},"cron_expression":{"type":"string"},"enabled":{"type":"boolean"}},"required":["prompt"]}`

func decodeInterfaceAutomation(raw *json.RawMessage) (*InterfaceAutomationInput, error) {
	if raw == nil {
		return nil, nil
	}
	var input InterfaceAutomationInput
	if err := json.Unmarshal(*raw, &input); err != nil {
		return nil, err
	}
	return &input, nil
}

func NewInterfaceTools(actions InterfaceToolActions, ownerID string) []Tool {
	return []Tool{
		listInterfacesTool{actions: actions, ownerID: ownerID},
		getInterfaceTool{actions: actions, ownerID: ownerID},
		createInterfaceTool{actions: actions, ownerID: ownerID},
		updateInterfaceTool{actions: actions, ownerID: ownerID},
		patchInterfaceTool{actions: actions, ownerID: ownerID},
	}
}

type listInterfacesTool struct {
	actions InterfaceToolActions
	ownerID string
}

func (t listInterfacesTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "list_interfaces", Description: "List the user's persistent custom interfaces with their versions and, when attached, the interface command (automation) the user configured for each.", InputSchema: json.RawMessage(`{"type":"object","properties":{}}`)}
}

func (t listInterfacesTool) Execute(ctx context.Context, _ json.RawMessage) (string, error) {
	if t.actions.List == nil || t.ownerID == "" {
		return "", errors.New("interface listing is unavailable")
	}
	return t.actions.List(ctx, t.ownerID)
}

type getInterfaceTool struct {
	actions InterfaceToolActions
	ownerID string
}

func (t getInterfaceTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "get_interface", Description: "Read one persistent custom interface, including its controlled JSON schema and, when attached, the interface command (automation): what the user asked the agent to do to this interface and on which schedule.", InputSchema: json.RawMessage(`{"type":"object","properties":{"interface_id":{"type":"string"}},"required":["interface_id"]}`)}
}

func (t getInterfaceTool) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		ID string `json:"interface_id"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", err
	}
	if strings.TrimSpace(input.ID) == "" || t.actions.Get == nil {
		return "", errors.New("interface_id is required")
	}
	return t.actions.Get(ctx, t.ownerID, strings.TrimSpace(input.ID))
}

type createInterfaceTool struct {
	actions InterfaceToolActions
	ownerID string
}

func (t createInterfaceTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "create_interface", Description: "Create a persistent custom interface using the controlled schema format. Optionally attach an automation (the 界面指令 command) at the same time. Never use arbitrary HTML, CSS, JavaScript, or executable expressions.", InputSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"},"description":{"type":"string"},"schema":{"type":"object"}` + interfaceAutomationSchema + `},"required":["name","schema"]}`)}
}

func (t createInterfaceTool) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		Name        string           `json:"name"`
		Description string           `json:"description"`
		Schema      json.RawMessage  `json:"schema"`
		Automation  *json.RawMessage `json:"automation"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", err
	}
	if strings.TrimSpace(input.Name) == "" || len(input.Schema) == 0 || t.actions.Create == nil {
		return "", errors.New("name and schema are required")
	}
	automation, err := decodeInterfaceAutomation(input.Automation)
	if err != nil {
		return "", err
	}
	if automation != nil && t.actions.SaveAutomation == nil {
		return "", errors.New("interface automation is unavailable")
	}
	result, err := t.actions.Create(ctx, t.ownerID, strings.TrimSpace(input.Name), strings.TrimSpace(input.Description), string(input.Schema))
	if err != nil || automation == nil {
		return result, err
	}
	// The interface exists now; report an automation failure instead of
	// silently dropping the command the user asked for.
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(result), &created); err != nil || created.ID == "" {
		return result, err
	}
	saved, err := t.actions.SaveAutomation(ctx, t.ownerID, created.ID, *automation)
	if err != nil {
		return result, fmt.Errorf("interface %s was created but its automation was not saved: %w", created.ID, err)
	}
	return saved, nil
}

type updateInterfaceTool struct {
	actions InterfaceToolActions
	ownerID string
}

func (t updateInterfaceTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "update_interface", Description: "Replace a persistent custom interface's metadata and schema. Read it first when the current schema is unknown.", InputSchema: json.RawMessage(`{"type":"object","properties":{"interface_id":{"type":"string"},"name":{"type":"string"},"description":{"type":"string"},"schema":{"type":"object"},"version":{"type":"integer"}},"required":["interface_id","name","schema"]}`)}
}

func (t updateInterfaceTool) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		ID          string          `json:"interface_id"`
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Schema      json.RawMessage `json:"schema"`
		Version     *int64          `json:"version"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", err
	}
	if strings.TrimSpace(input.ID) == "" || strings.TrimSpace(input.Name) == "" || len(input.Schema) == 0 || t.actions.Update == nil {
		return "", errors.New("interface_id, name and schema are required")
	}
	return t.actions.Update(ctx, t.ownerID, strings.TrimSpace(input.ID), strings.TrimSpace(input.Name), strings.TrimSpace(input.Description), string(input.Schema), input.Version)
}

type patchInterfaceTool struct {
	actions InterfaceToolActions
	ownerID string
}

func (t patchInterfaceTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "patch_interface", Description: "Partially update a persistent custom interface, or change its interface command (automation) when the user asks to edit 界面指令 or its schedule. Preserve existing elements unless the user asks to remove them.", InputSchema: json.RawMessage(`{"type":"object","properties":{"interface_id":{"type":"string"},"name":{"type":"string"},"description":{"type":"string"},"schema":{"type":"object"},"version":{"type":"integer"}` + interfaceAutomationSchema + `},"required":["interface_id"]}`)}
}

func (t patchInterfaceTool) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		ID          string           `json:"interface_id"`
		Name        *string          `json:"name"`
		Description *string          `json:"description"`
		Schema      *json.RawMessage `json:"schema"`
		Version     *int64           `json:"version"`
		Automation  *json.RawMessage `json:"automation"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", err
	}
	if strings.TrimSpace(input.ID) == "" || t.actions.Patch == nil {
		return "", errors.New("interface_id is required")
	}
	automation, err := decodeInterfaceAutomation(input.Automation)
	if err != nil {
		return "", err
	}
	if automation != nil && t.actions.SaveAutomation == nil {
		return "", errors.New("interface automation is unavailable")
	}
	id := strings.TrimSpace(input.ID)
	if input.Name == nil && input.Description == nil && input.Schema == nil && automation != nil {
		// Only the command changes. Saving it advances the interface version.
		return t.actions.SaveAutomation(ctx, t.ownerID, id, *automation)
	}
	var schema *string
	if input.Schema != nil {
		value := string(*input.Schema)
		schema = &value
	}
	result, err := t.actions.Patch(ctx, t.ownerID, id, input.Name, input.Description, schema, input.Version)
	if err != nil || automation == nil {
		return result, err
	}
	// The document changed; report an automation failure instead of silently
	// dropping the command the user asked for.
	if _, err := t.actions.SaveAutomation(ctx, t.ownerID, id, *automation); err != nil {
		return result, fmt.Errorf("interface %s was updated but its automation was not saved: %w", id, err)
	}
	return result, nil
}
