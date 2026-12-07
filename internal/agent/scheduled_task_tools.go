package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"voice-agent-system/internal/provider"
)

// ScheduledTaskInput 是 Agent 创建定时任务时使用的产品层参数。
// MCP 配置不从模型输入接收，创建任务时由服务端继承当前用户运行配置。
type ScheduledTaskInput struct {
	Name                  string   `json:"name"`
	Description           string   `json:"description,omitempty"`
	Prompt                string   `json:"prompt"`
	Recurrence            string   `json:"recurrence"`
	IntervalSeconds       int      `json:"interval_seconds,omitempty"`
	CronExpression        string   `json:"cron_expression,omitempty"`
	Timezone              string   `json:"timezone,omitempty"`
	TargetMode            string   `json:"target_mode,omitempty"`
	ConversationID        string   `json:"conversation_id,omitempty"`
	ProjectPath           string   `json:"project_path,omitempty"`
	PrimaryWorkingDir     string   `json:"primary_working_dir,omitempty"`
	AdditionalWorkingDirs []string `json:"additional_working_dirs,omitempty"`
	PrimaryMode           string   `json:"primary_mode,omitempty"`
	AdditionalModes       []string `json:"additional_modes,omitempty"`
	ModelProviderID       string   `json:"model_provider_id,omitempty"`
	ModelID               string   `json:"model_id,omitempty"`
	ReasoningEffort       string   `json:"reasoning_effort,omitempty"`
	ActiveSkills          []string `json:"active_skills,omitempty"`
}

// ScheduledTaskToolActions 是 Agent 与产品定时任务服务之间的最小桥接。
type ScheduledTaskToolActions struct {
	Create func(context.Context, string, ScheduledTaskInput) (string, error)
}

func NewScheduledTaskTools(actions ScheduledTaskToolActions, ownerID, conversationID, workingDir string) []Tool {
	return []Tool{createScheduledTaskTool{
		actions:        actions,
		ownerID:        ownerID,
		conversationID: conversationID,
		workingDir:     workingDir,
	}}
}

type createScheduledTaskTool struct {
	actions        ScheduledTaskToolActions
	ownerID        string
	conversationID string
	workingDir     string
}

func (createScheduledTaskTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{
		Name:        "create_scheduled_task",
		Description: "Create a persistent background task that runs an Agent prompt once, at a fixed interval, or on a standard five-field Cron schedule. Ask the user for confirmation before creating it. If target_mode is omitted, the current conversation is used.",
		InputSchema: json.RawMessage(`{
			"type":"object",
			"properties":{
				"name":{"type":"string","description":"任务名称"},
				"description":{"type":"string","description":"任务说明，可选"},
				"prompt":{"type":"string","description":"每次执行时交给 Agent 的具体指令"},
				"recurrence":{"type":"string","enum":["once","interval","cron"]},
				"interval_seconds":{"type":"integer","minimum":1,"description":"recurrence=interval 时的间隔秒数"},
				"cron_expression":{"type":"string","description":"recurrence=cron 时使用的标准五段 Cron，例如 0 9 * * *"},
				"timezone":{"type":"string","description":"Cron 时区，例如 Asia/Shanghai，默认 Asia/Shanghai"},
				"target_mode":{"type":"string","enum":["conversation","project","new_conversation"],"description":"执行目标，省略时使用当前对话"},
				"conversation_id":{"type":"string","description":"target_mode=conversation 时的对话 ID，省略时使用当前对话"},
				"project_path":{"type":"string","description":"target_mode=project 时的项目目录"},
				"primary_working_dir":{"type":"string","description":"新对话或项目任务的主工作目录"},
				"additional_working_dirs":{"type":"array","items":{"type":"string"}},
				"primary_mode":{"type":"string","enum":["direct","worktree"]},
				"additional_modes":{"type":"array","items":{"type":"string","enum":["direct","worktree"]}},
				"model_provider_id":{"type":"string"},
				"model_id":{"type":"string"},
				"reasoning_effort":{"type":"string"},
				"active_skills":{"type":"array","items":{"type":"string"}}
			},
			"required":["name","prompt","recurrence"]
		}`),
	}
}

func (t createScheduledTaskTool) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	var input ScheduledTaskInput
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", errors.New("create_scheduled_task: invalid arguments: " + err.Error())
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	input.Prompt = strings.TrimSpace(input.Prompt)
	input.Recurrence = strings.TrimSpace(input.Recurrence)
	input.CronExpression = strings.TrimSpace(input.CronExpression)
	input.Timezone = strings.TrimSpace(input.Timezone)
	input.TargetMode = strings.TrimSpace(input.TargetMode)
	input.ConversationID = strings.TrimSpace(input.ConversationID)
	input.ProjectPath = strings.TrimSpace(input.ProjectPath)
	input.PrimaryWorkingDir = strings.TrimSpace(input.PrimaryWorkingDir)
	input.PrimaryMode = strings.TrimSpace(input.PrimaryMode)
	input.ModelProviderID = strings.TrimSpace(input.ModelProviderID)
	input.ModelID = strings.TrimSpace(input.ModelID)
	input.ReasoningEffort = strings.TrimSpace(input.ReasoningEffort)

	if input.Name == "" || input.Prompt == "" || input.Recurrence == "" {
		return "", errors.New("create_scheduled_task requires name, prompt, and recurrence")
	}
	if input.Timezone == "" {
		input.Timezone = "Asia/Shanghai"
	}
	if input.TargetMode == "" {
		if t.conversationID != "" {
			input.TargetMode = "conversation"
		} else {
			input.TargetMode = "new_conversation"
		}
	}
	if input.TargetMode == "conversation" && input.ConversationID == "" {
		input.ConversationID = t.conversationID
	}
	if input.TargetMode != "conversation" && input.PrimaryWorkingDir == "" {
		input.PrimaryWorkingDir = t.workingDir
	}
	if input.TargetMode == "conversation" && input.ConversationID == "" {
		return "", errors.New("create_scheduled_task: conversation_id is required when no current conversation exists")
	}
	if input.TargetMode == "project" && input.ProjectPath == "" {
		return "", errors.New("create_scheduled_task: project_path is required for project targets")
	}
	if t.actions.Create == nil || t.ownerID == "" {
		return "", errors.New("create_scheduled_task is unavailable")
	}
	return t.actions.Create(ctx, t.ownerID, input)
}
