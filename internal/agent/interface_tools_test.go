package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// fakeInterfaceActions records calls so tests can assert which service path a
// tool invocation took, without a database or scheduler.
type fakeInterfaceActions struct {
	InterfaceToolActions
	patched       []string
	saved         []string
	savedInput    []InterfaceAutomationInput
	automationErr error
}

func newFakeInterfaceActions() *fakeInterfaceActions {
	actions := &fakeInterfaceActions{}
	actions.List = func(context.Context, string) (string, error) { return `[{"id":"iface-1"}]`, nil }
	actions.Get = func(_ context.Context, _ string, id string) (string, error) {
		return `{"id":"` + id + `","automation":{"prompt":"获取今天的 AI 资讯"}}`, nil
	}
	actions.Create = func(_ context.Context, _ string, name, description, schema string) (string, error) {
		return `{"id":"iface-new","name":"` + name + `","description":"` + description + `","schema":` + schema + `}`, nil
	}
	actions.Patch = func(_ context.Context, _ string, id string, _ *string, _ *string, _ *string, _ *int64) (string, error) {
		actions.patched = append(actions.patched, id)
		return `{"id":"` + id + `","version":2}`, nil
	}
	actions.SaveAutomation = func(_ context.Context, _ string, id string, input InterfaceAutomationInput) (string, error) {
		if actions.automationErr != nil {
			return "", actions.automationErr
		}
		actions.saved = append(actions.saved, id)
		actions.savedInput = append(actions.savedInput, input)
		return `{"automation":{"prompt":"` + input.Prompt + `"}}`, nil
	}
	return actions
}

func interfaceToolsByName(t *testing.T, actions InterfaceToolActions) map[string]Tool {
	t.Helper()
	tools := map[string]Tool{}
	for _, tool := range NewInterfaceTools(actions, "owner-a") {
		tools[tool.Definition().Name] = tool
	}
	return tools
}

func TestInterfaceToolsExposeTheExistingCommandInResults(t *testing.T) {
	actions := newFakeInterfaceActions()
	tools := interfaceToolsByName(t, actions.InterfaceToolActions)

	result, err := tools["get_interface"].Execute(context.Background(), json.RawMessage(`{"interface_id":"iface-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Automation struct {
			Prompt string `json:"prompt"`
		} `json:"automation"`
	}
	if err := json.Unmarshal([]byte(result), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Automation.Prompt != "获取今天的 AI 资讯" {
		t.Fatalf("expected the attached command in get_interface output, got %s", result)
	}
	if actions.saved != nil {
		t.Fatal("get_interface must not save anything")
	}
}

func TestPatchInterfaceCommandOnlyUsesAutomationPath(t *testing.T) {
	actions := newFakeInterfaceActions()
	tools := interfaceToolsByName(t, actions.InterfaceToolActions)

	result, err := tools["patch_interface"].Execute(context.Background(), json.RawMessage(`{"interface_id":"iface-1","automation":{"prompt":"汇总本周告警","recurrence":"cron","cron_expression":"0 9 * * 1","enabled":true}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(actions.patched) != 0 {
		t.Fatalf("command-only patch must not rewrite the schema, patched %v", actions.patched)
	}
	if len(actions.saved) != 1 || actions.saved[0] != "iface-1" {
		t.Fatalf("expected one automation save on iface-1, got %v", actions.saved)
	}
	want := InterfaceAutomationInput{Prompt: "汇总本周告警", Recurrence: "cron", CronExpression: "0 9 * * 1", Enabled: true}
	if actions.savedInput[0] != want {
		t.Fatalf("automation input = %+v, want %+v", actions.savedInput[0], want)
	}
	if !strings.Contains(result, "汇总本周告警") {
		t.Fatalf("expected the saved command in the result, got %s", result)
	}
}

func TestPatchInterfaceSchemaAndCommandTogether(t *testing.T) {
	actions := newFakeInterfaceActions()
	tools := interfaceToolsByName(t, actions.InterfaceToolActions)

	_, err := tools["patch_interface"].Execute(context.Background(), json.RawMessage(`{"interface_id":"iface-1","schema":{"version":1,"elements":[]},"version":1,"automation":{"prompt":"每天更新"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(actions.patched) != 1 || len(actions.saved) != 1 {
		t.Fatalf("expected both the document patch and the automation save, patched %v saved %v", actions.patched, actions.saved)
	}
}

func TestPatchInterfaceWithoutAutomationLeavesTheCommandAlone(t *testing.T) {
	actions := newFakeInterfaceActions()
	tools := interfaceToolsByName(t, actions.InterfaceToolActions)

	if _, err := tools["patch_interface"].Execute(context.Background(), json.RawMessage(`{"interface_id":"iface-1","description":"只改描述"}`)); err != nil {
		t.Fatal(err)
	}
	if len(actions.patched) != 1 || len(actions.saved) != 0 {
		t.Fatalf("a document-only patch must not touch the command, patched %v saved %v", actions.patched, actions.saved)
	}
}

func TestPatchInterfaceReportsAutomationFailure(t *testing.T) {
	actions := newFakeInterfaceActions()
	actions.automationErr = errors.New("scheduler unavailable")
	tools := interfaceToolsByName(t, actions.InterfaceToolActions)

	// Command-only: the failure is the whole result.
	if _, err := tools["patch_interface"].Execute(context.Background(), json.RawMessage(`{"interface_id":"iface-1","automation":{"prompt":"x"}}`)); err == nil {
		t.Fatal("expected the automation error to surface")
	}

	// Schema and command: the schema change already happened, so the error
	// must say so instead of pretending nothing was written.
	_, err := tools["patch_interface"].Execute(context.Background(), json.RawMessage(`{"interface_id":"iface-1","description":"d","automation":{"prompt":"x"}}`))
	if err == nil || !strings.Contains(err.Error(), "was updated but its automation was not saved") {
		t.Fatalf("expected a partial-failure error, got %v", err)
	}
}

func TestCreateInterfaceAttachesTheCommand(t *testing.T) {
	actions := newFakeInterfaceActions()
	tools := interfaceToolsByName(t, actions.InterfaceToolActions)

	if _, err := tools["create_interface"].Execute(context.Background(), json.RawMessage(`{"name":"资讯看板","schema":{"version":1,"elements":[]},"automation":{"prompt":"获取今天的 AI 行业资讯"}}`)); err != nil {
		t.Fatal(err)
	}
	if len(actions.saved) != 1 || actions.saved[0] != "iface-new" || actions.savedInput[0].Prompt != "获取今天的 AI 行业资讯" {
		t.Fatalf("expected the command to be attached to the new interface, saved %v input %+v", actions.saved, actions.savedInput)
	}
}

func TestInterfaceToolsRejectAutomationWhenTheSchedulerIsMissing(t *testing.T) {
	actions := newFakeInterfaceActions()
	actions.SaveAutomation = nil
	tools := interfaceToolsByName(t, actions.InterfaceToolActions)

	if _, err := tools["patch_interface"].Execute(context.Background(), json.RawMessage(`{"interface_id":"iface-1","automation":{"prompt":"x"}}`)); err == nil {
		t.Fatal("expected an unavailable error when automation is not wired")
	}
	if len(actions.patched) != 0 {
		t.Fatalf("nothing must be written when the command cannot be saved, patched %v", actions.patched)
	}
}

func TestInterfaceAutomationSchemaIsValidJSON(t *testing.T) {
	for _, tool := range NewInterfaceTools(newFakeInterfaceActions().InterfaceToolActions, "owner-a") {
		definition := tool.Definition()
		var schema map[string]any
		if err := json.Unmarshal(definition.InputSchema, &schema); err != nil {
			t.Fatalf("%s has an invalid input schema: %v", definition.Name, err)
		}
		properties, _ := schema["properties"].(map[string]any)
		_, hasAutomation := properties["automation"]
		switch definition.Name {
		case "create_interface", "patch_interface":
			if !hasAutomation {
				t.Fatalf("%s must accept an automation object", definition.Name)
			}
		default:
			if hasAutomation {
				t.Fatalf("%s must not accept an automation object", definition.Name)
			}
		}
	}
}
