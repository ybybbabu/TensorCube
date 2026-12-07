package agent

import (
	"context"
	"encoding/json"
	"testing"

	"voice-agent-system/internal/provider"
)

func TestPlanUpdateToolPublishesDynamicPlanSnapshots(t *testing.T) {
	var updates []provider.PlanUpdate
	state := newPlanState(func(update provider.PlanUpdate) {
		updates = append(updates, update)
	})
	tool := planUpdateTool{state: state}

	_, err := tool.Execute(context.Background(), json.RawMessage(`{
		"steps":[
			{"id":"inspect","title":"检查项目","status":"in_progress"},
			{"id":"verify","title":"运行测试","status":"pending"}
		],
		"current_step_id":"inspect",
		"note":"先确认现状"
	}`))
	if err != nil {
		t.Fatalf("first plan update: %v", err)
	}
	_, err = tool.Execute(context.Background(), json.RawMessage(`{
		"steps":[
			{"id":"inspect","title":"检查项目","status":"completed"},
			{"id":"implement","title":"实现修改","status":"in_progress"},
			{"id":"verify","title":"运行测试","status":"pending"}
		],
		"current_step_id":"implement"
	}`))
	if err != nil {
		t.Fatalf("second plan update: %v", err)
	}

	if len(updates) != 2 {
		t.Fatalf("updates = %d, want 2", len(updates))
	}
	if updates[0].Revision != 1 || updates[1].Revision != 2 {
		t.Fatalf("revisions = %d, %d; want 1, 2", updates[0].Revision, updates[1].Revision)
	}
	if len(updates[1].Steps) != 3 || updates[1].CurrentStepID != "implement" {
		t.Fatalf("latest plan = %#v", updates[1])
	}
}

func TestPlanUpdateToolRejectsInvalidPlan(t *testing.T) {
	tool := planUpdateTool{state: newPlanState(nil)}
	_, err := tool.Execute(context.Background(), json.RawMessage(`{
		"steps":[
			{"id":"same","title":"一步","status":"pending"},
			{"id":"same","title":"重复","status":"pending"}
		]
	}`))
	if err == nil {
		t.Fatal("duplicate step id was accepted")
	}
}
