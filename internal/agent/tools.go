package agent

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"voice-agent-system/internal/provider"
)

// Tool 是 ReAct 循环可以执行的最小工具边界。
type Tool interface {
	Definition() provider.ToolDefinition
	Execute(context.Context, json.RawMessage) (string, error)
}

// ToolRegistry 保存按名称索引的工具。注册表不包含传输层或 UI 逻辑。
type ToolRegistry struct {
	tools          map[string]Tool
	mcpNames       map[string]struct{}
	exposedMCP     map[string]struct{}
	progressiveMCP bool
}

func NewToolRegistry(tools ...Tool) *ToolRegistry {
	registry := &ToolRegistry{tools: make(map[string]Tool, len(tools))}
	for _, tool := range tools {
		if tool == nil || tool.Definition().Name == "" {
			continue
		}
		registry.tools[tool.Definition().Name] = tool
	}
	return registry
}

// NewProgressiveToolRegistry keeps all MCP tools executable locally but only
// exposes their names and descriptions until the model searches for them or
// asks for their details.
func NewProgressiveToolRegistry(baseTools, mcpTools []Tool) *ToolRegistry {
	registry := NewToolRegistry(append(append([]Tool(nil), baseTools...), mcpTools...)...)
	registry.mcpNames = make(map[string]struct{}, len(mcpTools))
	registry.exposedMCP = make(map[string]struct{})
	registry.progressiveMCP = len(mcpTools) > 0
	for _, tool := range mcpTools {
		if tool != nil && tool.Definition().Name != "" {
			registry.mcpNames[tool.Definition().Name] = struct{}{}
		}
	}
	// tool_search is currently NOT registered for the model. The keyword
	// matcher (toolSearchTool below) is too naive for real catalogs: it
	// ANDs all query tokens against name+description, which either misses
	// tools phrased differently or floods results with weak matches, and
	// it has no ranking. The progressive flow works without it — the
	// system prompt already lists every MCP tool's name and short
	// description in the catalog, so the model picks names directly and
	// calls list_tools_detail. Re-enable by registering the line below
	// once search is rebuilt (embedding/alias ranking, tokenized match,
	// result cap tuning) and after revalidating the prompt guidance in
	// react.go; keep the Execute implementation for that work.
	// registry.tools[toolSearchName] = toolSearchTool{registry: registry}
	registry.tools[listToolsDetailName] = listToolsDetailTool{registry: registry}
	return registry
}

func (r *ToolRegistry) Definitions() []provider.ToolDefinition {
	if r == nil {
		return nil
	}
	definitions := make([]provider.ToolDefinition, 0, len(r.tools))
	for _, tool := range r.tools {
		definitions = append(definitions, tool.Definition())
	}
	sort.Slice(definitions, func(i, j int) bool { return definitions[i].Name < definitions[j].Name })
	return definitions
}

func (r *ToolRegistry) DefinitionsForLLM() []provider.ToolDefinition {
	if r == nil || !r.progressiveMCP {
		return r.Definitions()
	}
	definitions := make([]provider.ToolDefinition, 0, len(r.tools))
	for name, tool := range r.tools {
		if _, hidden := r.mcpNames[name]; hidden {
			if _, exposed := r.exposedMCP[name]; !exposed {
				continue
			}
		}
		definitions = append(definitions, tool.Definition())
	}
	sort.Slice(definitions, func(i, j int) bool { return definitions[i].Name < definitions[j].Name })
	return definitions
}

func (r *ToolRegistry) expose(names ...string) {
	for _, name := range names {
		if _, ok := r.mcpNames[name]; ok {
			r.exposedMCP[name] = struct{}{}
		}
	}
}

func (r *ToolRegistry) mcpDefinitions() []provider.ToolDefinition {
	definitions := make([]provider.ToolDefinition, 0, len(r.mcpNames))
	for name := range r.mcpNames {
		if tool, ok := r.tools[name]; ok {
			definitions = append(definitions, tool.Definition())
		}
	}
	sort.Slice(definitions, func(i, j int) bool { return definitions[i].Name < definitions[j].Name })
	return definitions
}

func (r *ToolRegistry) progressiveCatalog() string {
	if r == nil || !r.progressiveMCP {
		return ""
	}
	groups := map[string][]provider.ToolDefinition{}
	for _, definition := range r.mcpDefinitions() {
		group := definition.Group
		if group == "" {
			group = "MCP"
		}
		groups[group] = append(groups[group], definition)
	}
	groupNames := make([]string, 0, len(groups))
	for group := range groups {
		groupNames = append(groupNames, group)
	}
	sort.Strings(groupNames)
	var builder strings.Builder
	for _, group := range groupNames {
		builder.WriteString("\n- ")
		builder.WriteString(group)
		builder.WriteString(":")
		for _, definition := range groups[group] {
			builder.WriteString("\n  - ")
			builder.WriteString(definition.Name)
			builder.WriteString(": ")
			builder.WriteString(definition.Description)
		}
	}
	return builder.String()
}

const (
	toolSearchName      = "tool_search"
	listToolsDetailName = "list_tools_detail"
)

type toolSearchTool struct{ registry *ToolRegistry }

func (t toolSearchTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: toolSearchName, Description: "Search available MCP tools by natural language or keywords. Returns matching tool names and short descriptions; use list_tools_detail before calling a matched tool.", InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"},"max_results":{"type":"integer","minimum":1,"maximum":30}},"required":["query"]}`)}
}
func (t toolSearchTool) Execute(_ context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		Query      string `json:"query"`
		MaxResults int    `json:"max_results"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", err
	}
	query := strings.ToLower(strings.TrimSpace(input.Query))
	if query == "" {
		return "", errors.New("tool_search: query is required")
	}
	if input.MaxResults <= 0 || input.MaxResults > 30 {
		input.MaxResults = 12
	}
	type match struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Group       string `json:"group,omitempty"`
	}
	result := make([]match, 0, input.MaxResults)
	for _, definition := range t.registry.mcpDefinitions() {
		text := strings.ToLower(definition.Name + " " + definition.Description + " " + definition.Group)
		matched := true
		for _, token := range strings.Fields(query) {
			if !strings.Contains(text, token) {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		result = append(result, match{Name: definition.Name, Description: definition.Description, Group: definition.Group})
		if len(result) >= input.MaxResults {
			break
		}
	}
	encoded, err := json.Marshal(result)
	return string(encoded), err
}

type listToolsDetailTool struct{ registry *ToolRegistry }

func (t listToolsDetailTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{Name: listToolsDetailName, Description: "Return full MCP tool details for known tool names, including input and output schemas. Use directly when the target tool is already known; tool_search is optional.", InputSchema: json.RawMessage(`{"type":"object","properties":{"names":{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":30}},"required":["names"]}`)}
}
func (t listToolsDetailTool) Execute(_ context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		Names []string `json:"names"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", err
	}
	if len(input.Names) == 0 {
		return "", errors.New("list_tools_detail: names is required")
	}
	type detail struct {
		Name         string          `json:"name"`
		Description  string          `json:"description"`
		InputSchema  json.RawMessage `json:"input_schema"`
		OutputSchema json.RawMessage `json:"output_schema,omitempty"`
		Group        string          `json:"group,omitempty"`
	}
	result := make([]detail, 0, len(input.Names))
	for _, name := range input.Names {
		if tool, ok := t.registry.tools[name]; ok {
			definition := tool.Definition()
			result = append(result, detail{Name: definition.Name, Description: definition.Description, InputSchema: schemaOrEmpty(definition.InputSchema), OutputSchema: schemaOrNil(definition.OutputSchema), Group: definition.Group})
			t.registry.expose(name)
		}
	}
	encoded, err := json.Marshal(result)
	return string(encoded), err
}

func schemaOrEmpty(value json.RawMessage) json.RawMessage {
	if len(value) == 0 {
		return json.RawMessage(`{}`)
	}
	return value
}
func schemaOrNil(value json.RawMessage) json.RawMessage {
	if len(value) == 0 {
		return nil
	}
	return value
}

func (r *ToolRegistry) Tools() []Tool {
	if r == nil {
		return nil
	}
	tools := make([]Tool, 0, len(r.tools))
	for _, tool := range r.tools {
		tools = append(tools, tool)
	}
	return tools
}

func (r *ToolRegistry) Execute(ctx context.Context, name string, arguments json.RawMessage) (string, error) {
	if r == nil {
		return "", errors.New("agent: tool registry is not configured")
	}
	tool, ok := r.tools[name]
	if !ok {
		return "", errors.New("agent: unknown tool: " + name)
	}
	if _, isMCP := r.mcpNames[name]; isMCP {
		if _, exposed := r.exposedMCP[name]; !exposed {
			return "", errors.New("agent: MCP tool is not available yet; call list_tools_detail first: " + name)
		}
	}
	return tool.Execute(ctx, arguments)
}
