package sqlite

import (
	"context"
	"testing"
	"time"

	"voice-agent-system/internal/scheduledtask"
)

func TestStorePersistsScheduledTaskAndRun(t *testing.T) {
	store, err := Open("file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	now := time.Now().UTC()
	created, err := store.CreateTask(ctx, scheduledtask.Task{
		OwnerID:      "user_1",
		Name:         "检查构建",
		Prompt:       "检查项目状态",
		Recurrence:   scheduledtask.RecurrenceOnce,
		TargetMode:   scheduledtask.TargetNew,
		Status:       scheduledtask.StatusActive,
		NextRunAt:    now,
		PrimaryMode:  "direct",
		ActiveSkills: []string{"review"},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	found, err := store.GetTask(ctx, "user_1", created.ID)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}
	if found.Name != "检查构建" || len(found.ActiveSkills) != 1 || found.ActiveSkills[0] != "review" {
		t.Fatalf("task = %#v", found)
	}

	if err := store.MarkTaskStarted(ctx, "user_1", created.ID, now); err != nil {
		t.Fatalf("mark task started: %v", err)
	}
	run, err := store.CreateTaskRun(ctx, scheduledtask.Run{
		TaskID:    created.ID,
		Status:    scheduledtask.StatusRunning,
		StartedAt: now,
	})
	if err != nil {
		t.Fatalf("create task run: %v", err)
	}
	run.Status = scheduledtask.StatusCompleted
	run.CompletedAt = now.Add(time.Second)
	created.Status = scheduledtask.StatusCompleted
	created.LastRunAt = now
	created.NextRunAt = time.Time{}
	created.RunCount = 1
	if err := store.FinishTask(ctx, created, run); err != nil {
		t.Fatalf("finish task: %v", err)
	}
	found, err = store.GetTask(ctx, "user_1", created.ID)
	if err != nil {
		t.Fatalf("get finished task: %v", err)
	}
	if found.Status != scheduledtask.StatusCompleted || found.RunCount != 1 {
		t.Fatalf("finished task = %#v", found)
	}

	created.Status = scheduledtask.StatusError
	created.LastError = "previous run failed"
	created.NextRunAt = now
	if _, err := store.UpdateTask(ctx, created); err != nil {
		t.Fatalf("mark task as errored: %v", err)
	}
	if err := store.MarkTaskStarted(ctx, "user_1", created.ID, now); err != nil {
		t.Fatalf("retry errored task: %v", err)
	}
	found, err = store.GetTask(ctx, "user_1", created.ID)
	if err != nil {
		t.Fatalf("get retried task: %v", err)
	}
	if found.Status != scheduledtask.StatusRunning {
		t.Fatalf("retried task status = %q, want running", found.Status)
	}
}
