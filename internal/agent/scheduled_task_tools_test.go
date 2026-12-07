package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestCreateScheduledTaskToolDefaultsToCurrentConversationAndTimezone(t *testing.T) {
	var captured ScheduledTaskInput
	tool := NewScheduledTaskTools(ScheduledTaskToolActions{
		Create: func(_ context.Context, ownerID string, input ScheduledTaskInput) (string, error) {
			if ownerID != "owner-1" {
				t.Fatalf("ownerID = %q", ownerID)
			}
			captured = input
			return `{"id":"task-1"}`, nil
		},
	}, "owner-1", "conversation-1", "/workspace")

	result, err := tool[0].Execute(context.Background(), json.RawMessage(`{
		"name":"每日检查",
		"prompt":"打开页面并检查状态",
		"recurrence":"cron",
		"cron_expression":"0 9 * * *"
	}`))
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if result != `{"id":"task-1"}` {
		t.Fatalf("result = %q", result)
	}
	if captured.TargetMode != "conversation" || captured.ConversationID != "conversation-1" {
		t.Fatalf("target = %#v", captured)
	}
	if captured.Timezone != "Asia/Shanghai" {
		t.Fatalf("timezone = %q", captured.Timezone)
	}
}

func TestCreateScheduledTaskToolUsesWorkingDirectoryForNewConversation(t *testing.T) {
	var captured ScheduledTaskInput
	tool := NewScheduledTaskTools(ScheduledTaskToolActions{
		Create: func(_ context.Context, _ string, input ScheduledTaskInput) (string, error) {
			captured = input
			return "ok", nil
		},
	}, "owner-1", "", "/workspace")

	_, err := tool[0].Execute(context.Background(), json.RawMessage(`{
		"name":"构建检查",
		"prompt":"运行测试",
		"recurrence":"interval",
		"interval_seconds":300,
		"target_mode":"new_conversation"
	}`))
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if captured.PrimaryWorkingDir != "/workspace" {
		t.Fatalf("working directory = %q", captured.PrimaryWorkingDir)
	}
	if captured.TargetMode != "new_conversation" {
		t.Fatalf("target mode = %q", captured.TargetMode)
	}
}

func TestCreateScheduledTaskToolRequiresTaskBasics(t *testing.T) {
	tool := NewScheduledTaskTools(ScheduledTaskToolActions{
		Create: func(context.Context, string, ScheduledTaskInput) (string, error) {
			return "unexpected", nil
		},
	}, "owner-1", "conversation-1", "")

	_, err := tool[0].Execute(context.Background(), json.RawMessage(`{"name":"x","prompt":"y"}`))
	if err == nil || !strings.Contains(err.Error(), "recurrence") {
		t.Fatalf("error = %v", err)
	}
}
