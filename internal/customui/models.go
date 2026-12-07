package customui

import "time"

// Interface 是用户持久化的可定制界面文档。
type Interface struct {
	ID               string
	OwnerID          string
	Name             string
	Description      string
	SchemaJSON       string
	AutomationPrompt string
	AutomationTaskID string
	Version          int64
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Automation describes the optional command attached to an interface. The
// scheduler owns execution state; the interface owns the user-facing prompt.
type Automation struct {
	TaskID          string
	Prompt          string
	Recurrence      string
	IntervalSeconds int
	CronExpression  string
	Enabled         bool
	// 模型选择（空表示继承用户默认）。
	ModelProviderID string
	ModelID         string
	ReasoningEffort string
	Status          string
	NextRunAt       time.Time
	LastRunAt       time.Time
	LastError       string
	RunCount        int
}

type AutomationInput struct {
	Prompt          string
	Recurrence      string
	IntervalSeconds int
	CronExpression  string
	Enabled         bool
	// 模型选择（可选）：未指定时继承用户默认模型。
	ModelProviderID string
	ModelID         string
	ReasoningEffort string
}

// PatchInput 描述对界面文档的部分更新。
type PatchInput struct {
	Name        *string
	Description *string
	SchemaJSON  *string
	Version     *int64
}

// InterfaceSettings 是界面嵌入的部署级设置：embed 元件的 host 白名单。
type InterfaceSettings struct {
	EmbedAllowHosts []string `json:"embed_allow_hosts"`
	UpdatedAt       string   `json:"updated_at"`
}
