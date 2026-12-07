package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"voice-agent-system/internal/provider"
)

type progressiveFixtureTool struct{}

func (progressiveFixtureTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{
		Name:         "mcp__docs__read",
		Description:  "Read a document from the documentation server",
		InputSchema:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}}}`),
		Group:        "docs",
	}
}

func (progressiveFixtureTool) Execute(context.Context, json.RawMessage) (string, error) {
	return "ok", nil
}

func TestProgressiveToolRegistryLoadsMCPSchemasOnDemand(t *testing.T) {
	registry := NewProgressiveToolRegistry(nil, []Tool{progressiveFixtureTool{}})
	if definitionNames(registry.DefinitionsForLLM())["mcp__docs__read"] {
		t.Fatal("MCP schema was exposed before discovery")
	}
	// tool_search is deliberately unregistered pending a proper ranking
	// implementation (see NewProgressiveToolRegistry); list_tools_detail is
	// the only progressive entry point.
	if definitionNames(registry.DefinitionsForLLM())[toolSearchName] {
		t.Fatal("tool_search must not be registered for the model")
	}
	if !definitionNames(registry.DefinitionsForLLM())[listToolsDetailName] {
		t.Fatal("list_tools_detail is missing")
	}
	// The catalog the system prompt embeds still lists the tool for direct
	// name-based discovery.
	if !strings.Contains(registry.progressiveCatalog(), "mcp__docs__read") {
		t.Fatalf("progressive catalog = %q", registry.progressiveCatalog())
	}
	if _, err := registry.Execute(context.Background(), "mcp__docs__read", json.RawMessage(`{"path":"README.md"}`)); err == nil {
		t.Fatal("hidden MCP tool was executable before list_tools_detail")
	}

	detailResult, err := registry.Execute(context.Background(), listToolsDetailName, json.RawMessage(`{"names":["mcp__docs__read"]}`))
	if err != nil || detailResult == "" {
		t.Fatalf("list_tools_detail = %q, err = %v", detailResult, err)
	}
	if !definitionNames(registry.DefinitionsForLLM())["mcp__docs__read"] {
		t.Fatal("tools_detail did not expose the discovered MCP tool")
	}
	if _, err := registry.Execute(context.Background(), "mcp__docs__read", json.RawMessage(`{"path":"README.md"}`)); err != nil {
		t.Fatalf("exposed MCP tool could not be called: %v", err)
	}
	if !containsJSON(detailResult, "output_schema") {
		t.Fatalf("list_tools_detail did not include output schema: %s", detailResult)
	}
}

func definitionNames(definitions []provider.ToolDefinition) map[string]bool {
	result := make(map[string]bool, len(definitions))
	for _, definition := range definitions {
		result[definition.Name] = true
	}
	return result
}

func containsJSON(raw, key string) bool {
	var values []map[string]any
	if json.Unmarshal([]byte(raw), &values) != nil || len(values) == 0 {
		return false
	}
	_, ok := values[0][key]
	return ok
}
