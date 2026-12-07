package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"voice-agent-system/internal/provider"
)

// KnowledgeBaseContext 描述当前用户可用的知识库目录。
type KnowledgeBaseContext struct {
	ID       string
	Name     string
	RootPath string
}

// KnowledgeBaseToolActions 是 Agent 工具到知识库服务的最小桥接。
type KnowledgeBaseToolActions struct {
	CreateFile func(context.Context, string, string, string, string) error
	UpdateFile func(context.Context, string, string, string, string) error
}

func NewKnowledgeBaseFileTools(actions KnowledgeBaseToolActions, ownerID string) []Tool {
	return []Tool{
		knowledgeBaseFileTool{actions: actions, ownerID: ownerID, update: false},
		knowledgeBaseFileTool{actions: actions, ownerID: ownerID, update: true},
	}
}

type knowledgeBaseFileTool struct {
	actions KnowledgeBaseToolActions
	ownerID string
	update  bool
}

func (t knowledgeBaseFileTool) Definition() provider.ToolDefinition {
	if t.update {
		return provider.ToolDefinition{
			Name:        "update_knowledge_base_file",
			Description: "Update an existing UTF-8 text file in one of the user's knowledge bases. Use the knowledge base id and a relative path.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"knowledge_base_id":{"type":"string"},"path":{"type":"string"},"content":{"type":"string"}},"required":["knowledge_base_id","path","content"]}`),
		}
	}
	return provider.ToolDefinition{
		Name:        "create_knowledge_base_file",
		Description: "Create a UTF-8 text or Markdown file in one of the user's knowledge bases. Use the knowledge base id and a relative path.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"knowledge_base_id":{"type":"string"},"path":{"type":"string"},"content":{"type":"string"}},"required":["knowledge_base_id","path","content"]}`),
	}
}

func (t knowledgeBaseFileTool) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		KnowledgeBaseID string `json:"knowledge_base_id"`
		Path            string `json:"path"`
		Content         string `json:"content"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", err
	}
	if strings.TrimSpace(input.KnowledgeBaseID) == "" || strings.TrimSpace(input.Path) == "" || t.ownerID == "" {
		return "", errors.New("knowledge_base_id and path are required")
	}
	var err error
	if t.update {
		if t.actions.UpdateFile == nil {
			return "", errors.New("knowledge base file update is unavailable")
		}
		err = t.actions.UpdateFile(ctx, t.ownerID, input.KnowledgeBaseID, input.Path, input.Content)
	} else {
		if t.actions.CreateFile == nil {
			return "", errors.New("knowledge base file creation is unavailable")
		}
		err = t.actions.CreateFile(ctx, t.ownerID, input.KnowledgeBaseID, input.Path, input.Content)
	}
	if err != nil {
		return "", err
	}
	return "knowledge base file saved: " + input.Path, nil
}
