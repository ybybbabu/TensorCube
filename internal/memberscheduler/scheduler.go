package memberscheduler

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
)

// Scheduler runs conversation members independently of UI turns. A member
// cycle is persisted as an assistant message with dispatch metadata so it is
// visible in the same conversation timeline.
type Scheduler struct {
	conversations *conversation.Service
	runtime       provider.AgentRuntime
	interval      time.Duration
	cancel        context.CancelFunc
	wg            sync.WaitGroup
	mu            sync.Mutex
	inFlight      map[string]struct{}
}

func New(conversations *conversation.Service, runtime provider.AgentRuntime) *Scheduler {
	return &Scheduler{conversations: conversations, runtime: runtime, interval: 5 * time.Second, inFlight: make(map[string]struct{})}
}

func (s *Scheduler) Start() {
	if s == nil || s.conversations == nil || s.runtime == nil || s.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.run(ctx)
	}()
}

func (s *Scheduler) Close() {
	if s == nil || s.cancel == nil {
		return
	}
	s.cancel()
	s.wg.Wait()
	s.cancel = nil
}

func (s *Scheduler) run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.tick(ctx)
		}
	}
}

func (s *Scheduler) tick(ctx context.Context) {
	items, err := s.conversations.ListDueConversationMembers(ctx, time.Now().UTC(), 10)
	if err != nil {
		return
	}
	for _, item := range items {
		item := item
		if !s.claim(item.Member.ID) {
			continue
		}
		go s.runMember(ctx, item)
	}
}

func (s *Scheduler) claim(memberID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.inFlight[memberID]; ok {
		return false
	}
	s.inFlight[memberID] = struct{}{}
	return true
}

func (s *Scheduler) release(memberID string) {
	s.mu.Lock()
	delete(s.inFlight, memberID)
	s.mu.Unlock()
}

func (s *Scheduler) runMember(ctx context.Context, item conversation.ScheduledConversationMember) {
	defer s.release(item.Member.ID)
	now := time.Now().UTC()
	interval := time.Duration(item.Member.ScheduleIntervalSeconds) * time.Second
	if interval <= 0 {
		interval = time.Minute
	}
	next := now.Add(interval)
	if err := s.conversations.UpdateMemberSchedule(ctx, item.OwnerID, item.ConversationID, item.Member.ID, "running", now, next); err != nil {
		return
	}
	logItem, err := s.conversations.CreateMemberDispatchLog(ctx, item.OwnerID, conversation.MemberDispatchLog{ConversationID: item.ConversationID, MemberID: item.Member.ID, Trigger: "schedule", Status: "running", StartedAt: now})
	if err != nil {
		_ = s.conversations.UpdateMemberSchedule(ctx, item.OwnerID, item.ConversationID, item.Member.ID, "error", now, next)
		return
	}
	turn, err := s.conversations.StartTurn(ctx, item.ConversationID)
	if err != nil {
		s.finish(ctx, item, logItem, "error", err.Error(), now, next, turn)
		return
	}
	conv, err := s.conversations.GetConversation(ctx, item.OwnerID, item.ConversationID)
	if err != nil {
		s.finish(ctx, item, logItem, "error", err.Error(), now, next, turn)
		return
	}
	agentProfile := conversation.Agent{SystemPrompt: "你是一个负责推进当前对话任务的协作成员。"}
	if stored, getErr := s.conversations.RuntimeAgent(ctx, item.OwnerID); getErr == nil {
		agentProfile = stored
	}
	messages, err := s.conversations.ListMessages(ctx, item.ConversationID)
	if err != nil {
		s.finish(ctx, item, logItem, "error", err.Error(), now, next, turn)
		return
	}
	history := make([]string, 0, len(messages))
	for _, message := range messages {
		history = append(history, message.Role+": "+message.Text)
	}
	role := item.Member.RoleDescription
	if role == "" {
		role = "协作成员"
	}
	prompt := fmt.Sprintf("你是当前对话中的%s %q。请查看当前对话历史，判断是否有工作需要继续推进。", role, item.Member.Name)
	if item.Member.IsLeader {
		members, _ := s.conversations.ListConversationMembers(ctx, item.OwnerID, item.ConversationID)
		prompt += "你是 Leader，负责调度成员。成员状态如下：\n"
		for _, member := range members {
			prompt += fmt.Sprintf("- %s (%s): status=%s, interval=%ds\n", member.Name, member.RoleDescription, member.Status, member.ScheduleIntervalSeconds)
		}
		prompt += "请分析当前任务，必要时使用成员管理工具增加成员，并给出下一步调度计划。"
	} else {
		prompt += "请推进你负责的工作；如果没有可执行工作，简要说明原因。"
	}
	if err := s.conversations.AppendStructuredMessage(ctx, conversation.Message{
		ConversationID: item.ConversationID, TurnID: turn.ID, Kind: conversation.MessageKindUser,
		Role: "user", Text: prompt, Status: "completed",
	}); err != nil {
		s.finish(ctx, item, logItem, "error", err.Error(), now, next, turn)
		return
	}
	approvalCtx := provider.WithApprovalHandler(ctx, func(context.Context, provider.ApprovalRequest) (provider.PermissionDecision, error) {
		return provider.PermissionAllowAlways, nil
	})
	request := provider.AgentRequest{OwnerID: item.OwnerID, ConversationID: item.ConversationID, SystemPrompt: agentProfile.SystemPrompt, Prompt: prompt, History: history, WorkingDir: conv.PrimaryWorkingDir, AdditionalDirectories: conv.AdditionalWorkingDirs, MCPServers: agentProfile.MCPServers, MCPKey: agentProfile.ID, SandboxNetwork: agentProfile.ShellNetwork, SSHAccess: agentProfile.SSHAccess, FileAccess: agentProfile.FileAccess}
	request.Messages = conversation.ModelHistoryWithMode(messages, agentProfile.HistoryMode)
	if conv.ModelProviderID != "" {
		if selected, providerErr := s.conversations.GetModelProvider(ctx, item.OwnerID, conv.ModelProviderID); providerErr == nil {
			request.Provider = &provider.LLMProviderConfig{ID: selected.ID, Name: selected.Name, Protocol: selected.Protocol, BaseURL: selected.BaseURL, APIKey: selected.APIKey, Model: conv.ModelID, ReasoningEffort: conv.ReasoningEffort}
			if definition, ok := selected.FindModelDefinition(conv.ModelID); ok && definition.MaxOutputTokens > 0 {
				request.Provider.MaxOutputTokens = definition.MaxOutputTokens
			}
			request.Model = conv.ModelID
		}
	}
	events, err := s.runtime.Run(approvalCtx, request)
	if err != nil {
		s.finish(ctx, item, logItem, "error", err.Error(), now, next, turn)
		return
	}
	var text, thought strings.Builder
	var tokenUsage *provider.ContextUsage
	for event := range events {
		if event.ContextUsage != nil {
			tokenUsage = event.ContextUsage
		}
		if event.ModelMessages != nil {
			rows, err := conversation.StructuredModelMessages(turn.ID, event.ModelMessages, tokenUsage)
			if err != nil {
				s.finish(ctx, item, logItem, "error", err.Error(), now, next, turn)
				return
			}
			for _, row := range rows {
				if row.Kind == conversation.MessageKindUser {
					continue
				}
				row.ConversationID = item.ConversationID
				if err := s.conversations.UpsertStructuredMessage(context.Background(), row); err != nil {
					s.finish(ctx, item, logItem, "error", err.Error(), now, next, turn)
					return
				}
			}
		}
		if event.Err != nil {
			s.finish(ctx, item, logItem, "error", event.Err.Error(), now, next, turn)
			return
		}
		text.WriteString(event.Delta)
		thought.WriteString(event.Thought)
	}
	_ = s.conversations.CompleteTurn(ctx, turn)
	summary := strings.TrimSpace(text.String())
	if summary == "" {
		summary = "成员调度周期已完成"
	}
	if summary == "" {
		summary = "member cycle completed"
	}
	_ = s.conversations.UpdateMemberDispatchLog(ctx, item.OwnerID, conversation.MemberDispatchLog{ID: logItem.ID, Status: "completed", Summary: summary, CompletedAt: time.Now().UTC()})
	_ = s.conversations.UpdateMemberSchedule(ctx, item.OwnerID, item.ConversationID, item.Member.ID, "idle", now, next)
}

func (s *Scheduler) finish(ctx context.Context, item conversation.ScheduledConversationMember, logItem conversation.MemberDispatchLog, status, summary string, last, next time.Time, turn conversation.Turn) {
	if !turn.CreatedAt.IsZero() {
		_ = s.conversations.FailTurn(ctx, turn, "member_scheduler", summary)
	}
	_ = s.conversations.UpdateMemberDispatchLog(ctx, item.OwnerID, conversation.MemberDispatchLog{ID: logItem.ID, Status: status, Summary: summary, CompletedAt: time.Now().UTC()})
	_ = s.conversations.UpdateMemberSchedule(ctx, item.OwnerID, item.ConversationID, item.Member.ID, status, last, next)
}
