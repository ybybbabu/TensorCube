package customui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"voice-agent-system/internal/scheduledtask"
)

// AutomationTaskService is the small part of the shared scheduler needed by
// interface automations. Keeping this boundary here prevents HTTP handlers
// from having to coordinate two persistence services themselves.
type AutomationTaskService interface {
	Create(context.Context, scheduledtask.Task) (scheduledtask.Task, error)
	Get(context.Context, string, string) (scheduledtask.Task, error)
	Update(context.Context, scheduledtask.Task) (scheduledtask.Task, error)
	Delete(context.Context, string, string) error
	RunNow(context.Context, string, string) error
}

type AutomationService struct {
	repo  Repository
	tasks AutomationTaskService
}

func NewAutomationService(repo Repository, tasks AutomationTaskService) *AutomationService {
	return &AutomationService{repo: repo, tasks: tasks}
}

func (s *AutomationService) Get(ctx context.Context, ownerID, interfaceID string) (Automation, error) {
	if s == nil || s.repo == nil || s.tasks == nil {
		return Automation{}, errors.New("interface automation is unavailable")
	}
	item, err := s.repo.GetInterface(ctx, ownerID, interfaceID)
	if err != nil {
		return Automation{}, err
	}
	result := Automation{TaskID: item.AutomationTaskID, Prompt: item.AutomationPrompt, Recurrence: scheduledtask.RecurrenceInterval, IntervalSeconds: 86400, Status: "inactive"}
	if item.AutomationTaskID == "" {
		return result, nil
	}
	task, err := s.tasks.Get(ctx, ownerID, item.AutomationTaskID)
	if err != nil {
		return Automation{}, err
	}
	result.Recurrence = task.Recurrence
	result.IntervalSeconds = task.IntervalSeconds
	result.CronExpression = task.CronExpression
	result.ModelProviderID = task.ModelProviderID
	result.ModelID = task.ModelID
	result.ReasoningEffort = task.ReasoningEffort
	result.Enabled = task.Status == scheduledtask.StatusActive || task.Status == scheduledtask.StatusRunning
	result.Status = task.Status
	result.NextRunAt = task.NextRunAt
	result.LastRunAt = task.LastRunAt
	result.LastError = task.LastError
	result.RunCount = task.RunCount
	return result, nil
}

func (s *AutomationService) Save(ctx context.Context, ownerID, interfaceID string, input AutomationInput) (Automation, error) {
	if s == nil || s.repo == nil || s.tasks == nil {
		return Automation{}, errors.New("interface automation is unavailable")
	}
	item, err := s.repo.GetInterface(ctx, ownerID, interfaceID)
	if err != nil {
		return Automation{}, err
	}
	input.Prompt = strings.TrimSpace(input.Prompt)
	if input.Prompt == "" {
		return Automation{}, ErrInvalidRequest
	}
	if input.Recurrence == "" {
		input.Recurrence = scheduledtask.RecurrenceInterval
	}
	if input.Recurrence == scheduledtask.RecurrenceInterval && input.IntervalSeconds <= 0 {
		input.IntervalSeconds = 86400
	}
	if input.Recurrence == scheduledtask.RecurrenceOnce && !input.Enabled {
		// A disabled one-off task has no useful next run. It remains paused and
		// can still be invoked with the manual RunNow action.
		input.Enabled = false
	}
	task := scheduledtask.Task{
		ID: item.AutomationTaskID, OwnerID: ownerID, Name: "界面自动化：" + item.Name,
		Description: item.Description, Prompt: interfaceAutomationPrompt(item.ID, input.Prompt),
		Recurrence: input.Recurrence, IntervalSeconds: input.IntervalSeconds,
		CronExpression: strings.TrimSpace(input.CronExpression), TargetMode: scheduledtask.TargetNew,
		ExpectedInterfaceID: item.ID, ExpectedInterfaceVersion: item.Version + 1,
		ModelProviderID: input.ModelProviderID, ModelID: input.ModelID, ReasoningEffort: input.ReasoningEffort,
		Status: scheduledtask.StatusPaused,
	}
	if input.Enabled {
		task.Status = scheduledtask.StatusActive
	}
	if task.ID == "" {
		task.ID = uuid.NewString()
		if _, err = s.tasks.Create(ctx, task); err != nil {
			return Automation{}, err
		}
	} else {
		current, getErr := s.tasks.Get(ctx, ownerID, task.ID)
		if getErr != nil {
			return Automation{}, getErr
		}
		// Preserve MCP and scheduler enrichment; model selection follows the
		// input when provided and keeps the previous value when cleared.
		task.AgentID = current.AgentID
		if task.ModelProviderID == "" {
			task.ModelProviderID = current.ModelProviderID
		}
		if task.ModelID == "" {
			task.ModelID = current.ModelID
		}
		if task.ReasoningEffort == "" {
			task.ReasoningEffort = current.ReasoningEffort
		}
		task.MCPServers, task.ActiveSkills = current.MCPServers, current.ActiveSkills
		if _, err = s.tasks.Update(ctx, task); err != nil {
			return Automation{}, err
		}
	}
	item.AutomationPrompt = input.Prompt
	item.AutomationTaskID = task.ID
	item.Version++
	item.UpdatedAt = time.Now().UTC()
	if _, err = s.repo.UpdateInterface(ctx, item); err != nil {
		return Automation{}, err
	}
	return s.Get(ctx, ownerID, interfaceID)
}

func (s *AutomationService) RunNow(ctx context.Context, ownerID, interfaceID string) error {
	item, err := s.repo.GetInterface(ctx, ownerID, interfaceID)
	if err != nil {
		return err
	}
	if item.AutomationTaskID == "" {
		return ErrInvalidRequest
	}
	return s.tasks.RunNow(ctx, ownerID, item.AutomationTaskID)
}

func (s *AutomationService) Pause(ctx context.Context, ownerID, interfaceID string) error {
	return s.setTaskStatus(ctx, ownerID, interfaceID, false)
}

func (s *AutomationService) Resume(ctx context.Context, ownerID, interfaceID string) error {
	return s.setTaskStatus(ctx, ownerID, interfaceID, true)
}

func (s *AutomationService) setTaskStatus(ctx context.Context, ownerID, interfaceID string, active bool) error {
	item, err := s.repo.GetInterface(ctx, ownerID, interfaceID)
	if err != nil {
		return err
	}
	if item.AutomationTaskID == "" {
		return ErrInvalidRequest
	}
	task, err := s.tasks.Get(ctx, ownerID, item.AutomationTaskID)
	if err != nil {
		return err
	}
	if active {
		task.Status = scheduledtask.StatusActive
	} else {
		task.Status = scheduledtask.StatusPaused
	}
	_, err = s.tasks.Update(ctx, task)
	return err
}

func (s *AutomationService) DeleteInterface(ctx context.Context, ownerID, interfaceID string) error {
	if s == nil || s.repo == nil || s.tasks == nil {
		return errors.New("interface automation is unavailable")
	}
	item, err := s.repo.GetInterface(ctx, ownerID, interfaceID)
	if err != nil {
		return err
	}
	if item.AutomationTaskID != "" {
		if err := s.tasks.Delete(ctx, ownerID, item.AutomationTaskID); err != nil && !errors.Is(err, scheduledtask.ErrNotFound) {
			return err
		}
	}
	return s.repo.DeleteInterface(ctx, ownerID, interfaceID)
}

func interfaceAutomationPrompt(interfaceID, prompt string) string {
	return fmt.Sprintf(`你正在更新自定义界面。
目标界面 ID：%s

这是一个可执行的自动化任务，不是咨询问题。除非目标界面已经被实际更新，否则任务不能结束。

请严格执行以下步骤：
1. 调用 get_interface 读取目标界面的当前 schema 和版本。
2. 按照用户指令完成任务：%s
3. 如果任务涉及实时资讯或互联网内容，必须现在调用 search_web 获取最新结果；必要时调用 fetch_url 读取搜索结果中的公开来源。不要使用界面中已有的旧示例数据，也不要凭记忆编造资讯。
4. 将结果整理为界面支持的 JSON schema，保留现有布局和与本次任务无关的内容，并在内容中保留来源、链接或发布时间。
5. 必须调用 patch_interface 实际更新目标界面，并携带 get_interface 返回的版本号。只有 patch_interface 返回成功后才可以结束任务。
6. 最后简要说明本次更新了哪些内容和来源。

不要只输出建议、JSON 草稿或报告；没有成功调用 patch_interface 就不能声称任务完成。`, interfaceID, prompt)
}
