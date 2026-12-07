package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"voice-agent-system/internal/scheduledtask"
)

func (s *Store) CreateTask(ctx context.Context, task scheduledtask.Task) (scheduledtask.Task, error) {
	now := time.Now().UTC()
	task.ID = ensureID(task.ID)
	task.CreatedAt, task.UpdatedAt = now, now
	if task.Status == "" {
		task.Status = scheduledtask.StatusActive
	}
	additionalDirs, err := json.Marshal(task.AdditionalWorkingDirs)
	if err != nil {
		return task, err
	}
	additionalModes, err := json.Marshal(task.AdditionalModes)
	if err != nil {
		return task, err
	}
	mcpServers, err := json.Marshal(task.MCPServers)
	if err != nil {
		return task, err
	}
	activeSkills, err := json.Marshal(task.ActiveSkills)
	if err != nil {
		return task, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO scheduled_tasks
		(id, owner_id, name, description, prompt, recurrence, interval_seconds, cron_expression, timezone, target_mode,
		conversation_id, project_path, agent_id, model_provider_id, model_id, reasoning_effort,
		primary_working_dir, additional_working_dirs, primary_mode, additional_modes, mcp_servers, active_skills,
		expected_interface_id, expected_interface_version, status, next_run_at, last_run_at, last_error, run_count, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		task.ID, task.OwnerID, task.Name, task.Description, task.Prompt, task.Recurrence, task.IntervalSeconds, task.CronExpression, task.Timezone, task.TargetMode,
		task.ConversationID, task.ProjectPath, task.AgentID, task.ModelProviderID, task.ModelID, task.ReasoningEffort,
		task.PrimaryWorkingDir, string(additionalDirs), task.PrimaryMode, string(additionalModes), string(mcpServers), string(activeSkills), task.ExpectedInterfaceID, task.ExpectedInterfaceVersion,
		task.Status, nullableTaskTime(task.NextRunAt), nullableTaskTime(task.LastRunAt), task.LastError, task.RunCount, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	return task, err
}

func (s *Store) GetTask(ctx context.Context, ownerID, taskID string) (scheduledtask.Task, error) {
	return s.scanTask(s.db.QueryRowContext(ctx, scheduledTaskSelect+` WHERE owner_id = ? AND id = ?`, ownerID, taskID))
}

func (s *Store) ListTasks(ctx context.Context, ownerID string) ([]scheduledtask.Task, error) {
	rows, err := s.db.QueryContext(ctx, scheduledTaskSelect+` WHERE owner_id = ? ORDER BY status ASC, next_run_at ASC, updated_at DESC`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []scheduledtask.Task
	for rows.Next() {
		task, scanErr := s.scanTask(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		result = append(result, task)
	}
	return result, rows.Err()
}

func (s *Store) UpdateTask(ctx context.Context, task scheduledtask.Task) (scheduledtask.Task, error) {
	additionalDirs, err := json.Marshal(task.AdditionalWorkingDirs)
	if err != nil {
		return task, err
	}
	additionalModes, err := json.Marshal(task.AdditionalModes)
	if err != nil {
		return task, err
	}
	mcpServers, err := json.Marshal(task.MCPServers)
	if err != nil {
		return task, err
	}
	activeSkills, err := json.Marshal(task.ActiveSkills)
	if err != nil {
		return task, err
	}
	now := time.Now().UTC()
	result, err := s.db.ExecContext(ctx, `UPDATE scheduled_tasks SET name=?, description=?, prompt=?, recurrence=?, interval_seconds=?, cron_expression=?, timezone=?,
		target_mode=?, conversation_id=?, project_path=?, agent_id=?, model_provider_id=?, model_id=?, reasoning_effort=?,
		primary_working_dir=?, additional_working_dirs=?, primary_mode=?, additional_modes=?, mcp_servers=?, active_skills=?,
		expected_interface_id=?, expected_interface_version=?, status=?, next_run_at=?, last_run_at=?, last_error=?, run_count=?, updated_at=? WHERE owner_id=? AND id=?`,
		task.Name, task.Description, task.Prompt, task.Recurrence, task.IntervalSeconds, task.CronExpression, task.Timezone, task.TargetMode, task.ConversationID,
		task.ProjectPath, task.AgentID, task.ModelProviderID, task.ModelID, task.ReasoningEffort, task.PrimaryWorkingDir, string(additionalDirs),
		task.PrimaryMode, string(additionalModes), string(mcpServers), string(activeSkills), task.ExpectedInterfaceID, task.ExpectedInterfaceVersion, task.Status, nullableTaskTime(task.NextRunAt),
		nullableTaskTime(task.LastRunAt), task.LastError, task.RunCount, now.Format(time.RFC3339Nano), task.OwnerID, task.ID)
	if err != nil {
		return task, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return task, err
	}
	if changed == 0 {
		return task, scheduledtask.ErrNotFound
	}
	task.UpdatedAt = now
	return task, nil
}

func (s *Store) DeleteTask(ctx context.Context, ownerID, taskID string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM scheduled_tasks WHERE owner_id = ? AND id = ?`, ownerID, taskID)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return scheduledtask.ErrNotFound
	}
	return nil
}

func (s *Store) ListDueTasks(ctx context.Context, now time.Time, limit int) ([]scheduledtask.Task, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, scheduledTaskSelect+` WHERE status = ? AND next_run_at IS NOT NULL AND next_run_at <= ? ORDER BY next_run_at ASC LIMIT ?`, scheduledtask.StatusActive, now.UTC().Format(time.RFC3339Nano), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []scheduledtask.Task
	for rows.Next() {
		task, scanErr := s.scanTask(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		result = append(result, task)
	}
	return result, rows.Err()
}

func (s *Store) MarkTaskStarted(ctx context.Context, ownerID, taskID string, now time.Time) error {
	return retryBusy(ctx, func() error {
		result, err := s.db.ExecContext(ctx, `UPDATE scheduled_tasks SET status = ?, updated_at = ? WHERE owner_id = ? AND id = ? AND status IN (?, ?, ?)`, scheduledtask.StatusRunning, now.UTC().Format(time.RFC3339Nano), ownerID, taskID, scheduledtask.StatusActive, scheduledtask.StatusPaused, scheduledtask.StatusError)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return scheduledtask.ErrNotFound
		}
		return nil
	})
}

func (s *Store) CreateTaskRun(ctx context.Context, run scheduledtask.Run) (scheduledtask.Run, error) {
	run.ID = ensureID(run.ID)
	_, err := s.db.ExecContext(ctx, `INSERT INTO scheduled_task_runs (id, task_id, conversation_id, status, error_message, started_at, completed_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		run.ID, run.TaskID, run.ConversationID, run.Status, run.ErrorMessage, run.StartedAt.UTC().Format(time.RFC3339Nano), nullableTaskTime(run.CompletedAt))
	return run, err
}

func (s *Store) FinishTask(ctx context.Context, task scheduledtask.Task, run scheduledtask.Run) error {
	return retryBusy(ctx, func() error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		now := time.Now().UTC().Format(time.RFC3339Nano)
		if _, err = tx.ExecContext(ctx, `UPDATE scheduled_tasks SET status=?, next_run_at=?, last_run_at=?, last_error=?, run_count=?, updated_at=? WHERE owner_id=? AND id=?`,
			task.Status, nullableTaskTime(task.NextRunAt), nullableTaskTime(task.LastRunAt), task.LastError, task.RunCount, now, task.OwnerID, task.ID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE scheduled_task_runs SET conversation_id=?, status=?, error_message=?, completed_at=? WHERE id=? AND task_id=?`,
			run.ConversationID, run.Status, run.ErrorMessage, nullableTaskTime(run.CompletedAt), run.ID, task.ID); err != nil {
			return err
		}
		return tx.Commit()
	})
}

const scheduledTaskSelect = `SELECT id, owner_id, name, description, prompt, recurrence, interval_seconds, cron_expression, timezone, target_mode,
	conversation_id, project_path, agent_id, model_provider_id, model_id, reasoning_effort, primary_working_dir,
	additional_working_dirs, primary_mode, additional_modes, mcp_servers, active_skills, status, next_run_at, last_run_at,
	expected_interface_id, expected_interface_version, last_error, run_count, created_at, updated_at FROM scheduled_tasks`

type taskScanner interface{ Scan(...any) error }

func (s *Store) scanTask(row taskScanner) (scheduledtask.Task, error) {
	var task scheduledtask.Task
	var additionalDirs, additionalModes, mcpServers, activeSkills string
	var nextRun, lastRun, created, updated sql.NullString
	err := row.Scan(&task.ID, &task.OwnerID, &task.Name, &task.Description, &task.Prompt, &task.Recurrence, &task.IntervalSeconds, &task.CronExpression, &task.Timezone, &task.TargetMode,
		&task.ConversationID, &task.ProjectPath, &task.AgentID, &task.ModelProviderID, &task.ModelID, &task.ReasoningEffort, &task.PrimaryWorkingDir,
		&additionalDirs, &task.PrimaryMode, &additionalModes, &mcpServers, &activeSkills, &task.Status, &nextRun, &lastRun, &task.ExpectedInterfaceID, &task.ExpectedInterfaceVersion, &task.LastError,
		&task.RunCount, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return scheduledtask.Task{}, scheduledtask.ErrNotFound
	}
	if err != nil {
		return task, err
	}
	_ = json.Unmarshal([]byte(additionalDirs), &task.AdditionalWorkingDirs)
	_ = json.Unmarshal([]byte(additionalModes), &task.AdditionalModes)
	_ = json.Unmarshal([]byte(mcpServers), &task.MCPServers)
	_ = json.Unmarshal([]byte(activeSkills), &task.ActiveSkills)
	task.NextRunAt = parseTaskTime(nextRun)
	task.LastRunAt = parseTaskTime(lastRun)
	task.CreatedAt = parseTaskTime(created)
	task.UpdatedAt = parseTaskTime(updated)
	return task, nil
}

func nullableTaskTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func parseTaskTime(value sql.NullString) time.Time {
	if !value.Valid || value.String == "" {
		return time.Time{}
	}
	parsed, _ := time.Parse(time.RFC3339Nano, value.String)
	return parsed
}
