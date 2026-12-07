package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"voice-agent-system/internal/agent"
	"voice-agent-system/internal/applog"
	"voice-agent-system/internal/bootstrap"
	"voice-agent-system/internal/config"
)

// runMCP exposes this agent as an MCP tool server over stdio JSON-RPC, so
// other coding agents can use this runtime as a tool. The method surface is the
// MCP core: initialize, tools/list, tools/call. One tool is exposed:
// "run_prompt" runs one prompt in a fresh embedded session.
func runMCP(args []string) error {
	closeLog, err := applog.Setup("cube-mcp")
	if err != nil {
		return err
	}
	defer closeLog()

	flags := newFlagSet("mcp")
	configPath := flags.String("config", config.DefaultFile(), "configuration file")
	if err := flags.Parse(args); err != nil {
		return err
	}

	cfg, err := config.LoadFile(*configPath)
	if err != nil {
		return err
	}
	application, err := bootstrap.NewApplication(cfg)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := application.Close(); closeErr != nil {
			fmt.Fprintf(os.Stderr, "cube mcp: close application: %v\n", closeErr)
		}
	}()

	server := &mcpServer{service: application.App.AgentRuntime, owner: strOr(cfg.Auth.DefaultUserID, "local")}
	return server.serve(context.Background(), os.Stdin, os.Stdout)
}

const (
	mcpToolName        = "run_prompt"
	mcpToolDescription = "Run one prompt through the agent with its tools, workspace, and model configuration."
)

// embeddedService is the session surface the MCP shell needs; the app's
// AgentRuntime satisfies it.
type embeddedService interface {
	NewSession(ctx context.Context, spec agent.SessionSpec) (string, error)
	Prompt(ctx context.Context, id string, prompt string, emit func(agent.Event) error) error
}

type mcpServer struct {
	service embeddedService
	owner   string
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func (s *mcpServer) serve(ctx context.Context, input io.Reader, output io.Writer) error {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var writes sync.Mutex
	emit := func(value any) error {
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		writes.Lock()
		defer writes.Unlock()
		_, err = output.Write(append(data, '\n'))
		return err
	}
	for scanner.Scan() {
		var request rpcRequest
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			_ = emit(map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "parse error"}})
			continue
		}
		switch request.Method {
		case "initialize":
			_ = emit(map[string]any{
				"jsonrpc": "2.0", "id": request.ID,
				"result": map[string]any{
					"protocolVersion": "2025-06-18",
					"capabilities":    map[string]any{"tools": map[string]any{}},
					"serverInfo":      map[string]any{"name": "cube-mcp", "version": "1"},
				},
			})
		case "notifications/initialized", "initialized":
			// No response for notifications.
		case "tools/list":
			_ = emit(map[string]any{
				"jsonrpc": "2.0", "id": request.ID,
				"result": map[string]any{"tools": []any{map[string]any{
					"name":        mcpToolName,
					"description": mcpToolDescription,
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"prompt": map[string]any{"type": "string", "description": "The prompt to run."},
						},
						"required": []string{"prompt"},
					},
				}}},
			})
		case "tools/call":
			var params struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			_ = json.Unmarshal(request.Params, &params)
			if params.Name != mcpToolName {
				_ = emit(errorResponse(request.ID, -32602, "unknown tool "+params.Name))
				continue
			}
			var args struct {
				Prompt string `json:"prompt"`
			}
			_ = json.Unmarshal(params.Arguments, &args)
			if strings.TrimSpace(args.Prompt) == "" {
				_ = emit(errorResponse(request.ID, -32602, "prompt is required"))
				continue
			}
			answer, err := s.answer(ctx, args.Prompt)
			if err != nil {
				_ = emit(errorResponse(request.ID, -32000, err.Error()))
				continue
			}
			_ = emit(map[string]any{
				"jsonrpc": "2.0", "id": request.ID,
				"result": map[string]any{"content": []any{map[string]any{"type": "text", "text": answer}}, "isError": false},
			})
		default:
			_ = emit(errorResponse(request.ID, -32601, "method not found: "+request.Method))
		}
	}
	return scanner.Err()
}

// answer opens a fresh embedded session per call: MCP tool calls are
// independent, and the conversation persists in the shared storage anyway.
func (s *mcpServer) answer(ctx context.Context, prompt string) (string, error) {
	sessionID, err := s.service.NewSession(ctx, agent.SessionSpec{
		OwnerID:      s.owner,
		WorkingDir:   workingDirectory(),
		SystemPrompt: "You are answering an MCP tool call. Answer concisely with the concrete result.",
	})
	if err != nil {
		return "", err
	}
	var output strings.Builder
	if err := s.service.Prompt(ctx, sessionID, prompt, func(event agent.Event) error {
		if event.Delta != "" {
			output.WriteString(event.Delta)
		}
		return nil
	}); err != nil {
		return "", err
	}
	return output.String(), nil
}

func errorResponse(id json.RawMessage, code int, message string) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}}
}
