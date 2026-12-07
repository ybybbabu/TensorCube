package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"voice-agent-system/internal/provider"
)

// MemberToolActions is the narrow bridge from the ReAct runtime to the
// product conversation service. The runtime does not import conversation
// storage types, which keeps it replaceable.
type MemberToolActions struct {
	AddPerson            func(context.Context, string, string, string) (string, error)
	AddMember            func(context.Context, string, string, string, string, string, int, bool) (string, error)
	ListMembers          func(context.Context, string, string) (string, error)
	UpdateMemberSchedule func(context.Context, string, string, string, int) error
}

func NewMemberManagementTools(actions MemberToolActions, ownerID, conversationID string) []Tool {
	return []Tool{
		addPersonTool{actions: actions, ownerID: ownerID},
		addConversationMemberTool{actions: actions, ownerID: ownerID, conversationID: conversationID},
		listConversationMembersTool{actions: actions, ownerID: ownerID, conversationID: conversationID},
		updateConversationMemberScheduleTool{actions: actions, ownerID: ownerID, conversationID: conversationID},
	}
}

type addPersonTool struct {
	actions MemberToolActions
	ownerID string
}

func (t addPersonTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "add_person", Description: "Add a reusable person profile to the user's people library.", InputSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"},"description":{"type":"string"}},"required":["name","description"]}`)}
}

func (t addPersonTool) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", err
	}
	if strings.TrimSpace(input.Name) == "" || t.actions.AddPerson == nil {
		return "", errors.New("add_person requires a name")
	}
	id, err := t.actions.AddPerson(ctx, t.ownerID, strings.TrimSpace(input.Name), strings.TrimSpace(input.Description))
	if err != nil {
		return "", err
	}
	return "created person " + id, nil
}

type addConversationMemberTool struct {
	actions        MemberToolActions
	ownerID        string
	conversationID string
}

type listConversationMembersTool struct {
	actions        MemberToolActions
	ownerID        string
	conversationID string
}

func (t listConversationMembersTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "list_conversation_members", Description: "List current conversation members, roles, statuses, and schedule intervals.", InputSchema: json.RawMessage(`{"type":"object","properties":{}}`)}
}

func (t listConversationMembersTool) Execute(ctx context.Context, _ json.RawMessage) (string, error) {
	if t.actions.ListMembers == nil {
		return "", errors.New("conversation member listing is unavailable")
	}
	return t.actions.ListMembers(ctx, t.ownerID, t.conversationID)
}

type updateConversationMemberScheduleTool struct {
	actions        MemberToolActions
	ownerID        string
	conversationID string
}

func (t updateConversationMemberScheduleTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "update_member_schedule", Description: "Change a conversation member's periodic scheduling interval in seconds.", InputSchema: json.RawMessage(`{"type":"object","properties":{"member_id":{"type":"string"},"schedule_interval_seconds":{"type":"integer","minimum":10}},"required":["member_id","schedule_interval_seconds"]}`)}
}

func (t updateConversationMemberScheduleTool) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		MemberID                string `json:"member_id"`
		ScheduleIntervalSeconds int    `json:"schedule_interval_seconds"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", err
	}
	if input.MemberID == "" || input.ScheduleIntervalSeconds < 10 || t.actions.UpdateMemberSchedule == nil {
		return "", errors.New("member_id and a schedule interval of at least 10 seconds are required")
	}
	if err := t.actions.UpdateMemberSchedule(ctx, t.ownerID, t.conversationID, input.MemberID, input.ScheduleIntervalSeconds); err != nil {
		return "", err
	}
	return "updated member schedule", nil
}

func (t addConversationMemberTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: "add_conversation_member", Description: "Add a member to the current conversation. The member may be a new standalone member or reference a person profile.", InputSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"},"description":{"type":"string"},"role_description":{"type":"string"},"person_id":{"type":"string"},"schedule_interval_seconds":{"type":"integer","minimum":10},"is_leader":{"type":"boolean"}},"required":["name","description","role_description"]}`)}
}

func (t addConversationMemberTool) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		Name                    string `json:"name"`
		Description             string `json:"description"`
		RoleDescription         string `json:"role_description"`
		PersonID                string `json:"person_id"`
		ScheduleIntervalSeconds int    `json:"schedule_interval_seconds"`
		IsLeader                bool   `json:"is_leader"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", err
	}
	if strings.TrimSpace(input.Name) == "" || t.actions.AddMember == nil {
		return "", errors.New("add_conversation_member requires a name")
	}
	if input.ScheduleIntervalSeconds <= 0 {
		input.ScheduleIntervalSeconds = 60
	}
	id, err := t.actions.AddMember(ctx, t.ownerID, t.conversationID, strings.TrimSpace(input.Name), strings.TrimSpace(input.Description), strings.TrimSpace(input.RoleDescription), input.ScheduleIntervalSeconds, input.IsLeader)
	if err != nil {
		return "", err
	}
	return "added conversation member " + id, nil
}
