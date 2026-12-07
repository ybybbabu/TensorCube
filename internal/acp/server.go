package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/google/uuid"
	"nhooyr.io/websocket"

	"voice-agent-system/internal/agent"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/skills"
)

// Server exposes an Agent Service using ACP v1 JSON-RPC.
type Server struct {
	service             SessionService
	defaultSystemPrompt string
	skills              *skills.Catalog
}

// SessionService is the Agent Service boundary used by ACP. The concrete
// implementation may be in-memory for legacy tests or storage-backed for the
// standalone Agent Service process.
type SessionService interface {
	NewSession(context.Context, agent.SessionSpec) (string, error)
	LoadSession(context.Context, string) error
	Prompt(context.Context, string, string, func(agent.Event) error) error
	Cancel(context.Context, string) error
}

type permissionRequester interface {
	RequestPermission(context.Context, string, provider.ApprovalRequest) (provider.PermissionDecision, error)
}

type permissionRequesterContextKey struct{}

func withPermissionRequester(ctx context.Context, requester permissionRequester) context.Context {
	return context.WithValue(ctx, permissionRequesterContextKey{}, requester)
}

func permissionRequesterFromContext(ctx context.Context) permissionRequester {
	requester, _ := ctx.Value(permissionRequesterContextKey{}).(permissionRequester)
	return requester
}

func NewServer(service SessionService) *Server {
	return NewServerWithSystemPrompt(service, "")
}

// NewServerWithSystemPrompt creates an ACP endpoint with a server-owned
// system prompt. Session metadata is intentionally not allowed to override it.
func NewServerWithSystemPrompt(service SessionService, systemPrompt string) *Server {
	catalog, _ := skills.NewUserCatalog()
	return NewServerWithSkills(service, systemPrompt, catalog)
}

func NewServerWithSkills(service SessionService, systemPrompt string, catalog *skills.Catalog) *Server {
	if strings.TrimSpace(systemPrompt) == "" {
		systemPrompt = "You are a helpful AI agent."
	}
	return &Server{service: service, defaultSystemPrompt: systemPrompt, skills: catalog}
}

// ServeStdio serves newline-delimited JSON-RPC on stdin/stdout.
func (s *Server) ServeStdio(ctx context.Context, input io.Reader, output io.Writer) error {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var writes sync.Mutex
	var prompts sync.WaitGroup
	emit := func(out message) error {
		writes.Lock()
		defer writes.Unlock()
		return writeJSONLine(output, out)
	}
	peer := newRPCPeer(func(value message) error { return emit(value) })
	connectionCtx := ctx
	for scanner.Scan() {
		var request message
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			if err := emit(errorResponse(nil, -32700, "invalid JSON")); err != nil {
				return err
			}
			continue
		}
		if request.Method == "" && hasRequestID(request.ID) && peer.resolve(request) {
			continue
		}
		if request.Method == SessionPrompt {
			prompts.Add(1)
			go func() {
				defer prompts.Done()
				_ = s.handle(withPermissionRequester(connectionCtx, peer), request, emit)
			}()
			continue
		}
		if request.Method == Initialize {
			connectionCtx = contextWithInitializeOwner(connectionCtx, request.Params)
		}
		if err := s.handle(withPermissionRequester(connectionCtx, peer), request, emit); err != nil {
			return err
		}
	}
	prompts.Wait()
	return scanner.Err()
}

// WebSocketHandler serves ACP JSON-RPC messages as WebSocket text frames.
func (s *Server) WebSocketHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")
		var writeMu sync.Mutex
		write := func(out message) error {
			payload, err := json.Marshal(out)
			if err != nil {
				return err
			}
			writeMu.Lock()
			defer writeMu.Unlock()
			return conn.Write(r.Context(), websocket.MessageText, payload)
		}
		peer := newRPCPeer(write)
		for {
			_, payload, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			var request message
			if err := json.Unmarshal(payload, &request); err != nil {
				_ = write(errorResponse(nil, -32700, "invalid JSON"))
				continue
			}
			if request.Method == "" && hasRequestID(request.ID) && peer.resolve(request) {
				continue
			}
			if request.Method == SessionPrompt {
				go func() {
					if err := s.handle(withPermissionRequester(r.Context(), peer), request, write); err != nil {
						_ = write(errorResponse(request.ID, -32000, err.Error()))
					}
				}()
				continue
			}
			if err := s.handle(withPermissionRequester(r.Context(), peer), request, write); err != nil {
				_ = write(errorResponse(request.ID, -32000, err.Error()))
			}
		}
	})
}

// HTTPHandler implements the ACP Streamable HTTP profile used by the official
// TypeScript SDK: initialize is synchronous, subsequent responses/events are
// delivered through an SSE stream, and POST carries client messages.
func (s *Server) HTTPHandler() http.Handler {
	return s.HTTPHandlerWithCORS(nil)
}

// HTTPHandlerWithCORS exposes ACP Streamable HTTP with an explicit Origin
// allowlist. A nil list preserves the legacy unrestricted behavior used by
// standalone protocol tests and non-browser clients.
func (s *Server) HTTPHandlerWithCORS(origins []string) http.Handler {
	transport := newHTTPTransport(s, origins)
	return transport
}

func (s *Server) handle(ctx context.Context, request message, emit func(message) error) error {
	if request.JSONRPC == "" {
		request.JSONRPC = "2.0"
	}
	switch request.Method {
	case Initialize:
		var params initializeParams
		_ = json.Unmarshal(request.Params, &params)
		ctx = contextWithInitializeOwner(ctx, request.Params)
		version := params.ProtocolVersion
		if version == 0 || version > ProtocolVersion {
			version = ProtocolVersion
		}
		return emit(response(request.ID, initializeResult{
			ProtocolVersion: version,
			AgentCapabilities: agentCapabilities{
				LoadSession:        true,
				PromptCapabilities: promptCapabilities{},
			},
			AgentInfo: implementation{Name: "agent-runtime", Title: "Agent Service", Version: "0.1.3"},
		}))
	case SkillsList:
		if s.skills == nil {
			return emit(response(request.ID, map[string]any{"items": []skills.Skill{}}))
		}
		items, err := s.skills.List()
		if err != nil {
			return emit(errorResponse(request.ID, -32000, err.Error()))
		}
		return emit(response(request.ID, map[string]any{"items": items}))
	case SkillsRead:
		var params skillReadParams
		if err := json.Unmarshal(request.Params, &params); err != nil || strings.TrimSpace(params.Name) == "" {
			return emit(errorResponse(request.ID, -32602, "invalid skills/read params"))
		}
		if s.skills == nil {
			return emit(errorResponse(request.ID, -32004, "skill not found"))
		}
		item, err := s.skills.Read(params.Name)
		if err != nil {
			return emit(errorResponse(request.ID, -32004, fmt.Sprintf("skill not found: %s", params.Name)))
		}
		return emit(response(request.ID, item))
	case SkillsCreate:
		var params struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Content     string `json:"content"`
		}
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return emit(errorResponse(request.ID, -32602, "invalid skills/create params"))
		}
		if s.skills == nil {
			return emit(errorResponse(request.ID, -32000, "skill catalog unavailable"))
		}
		item, err := s.skills.Create(params.Name, params.Description, params.Content)
		if err != nil {
			return emit(errorResponse(request.ID, -32000, err.Error()))
		}
		return emit(response(request.ID, item))
	case SessionNew:
		var params sessionNewParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return emit(errorResponse(request.ID, -32602, "invalid session/new params"))
		}
		ownerID := auth.FromContext(ctx).UserID
		id, err := s.service.NewSession(ctx, agent.SessionSpec{OwnerID: ownerID, WorkingDir: params.CWD, AdditionalDirectories: params.AdditionalDirectories, MCPServers: params.MCPServers, ShellNetwork: params.ShellNetwork, SSHAccess: params.SSHAccess, FileAccess: params.FileAccess, SystemPrompt: s.defaultSystemPrompt, Provider: params.Provider})
		if err != nil {
			return emit(errorResponse(request.ID, -32000, err.Error()))
		}
		return emit(response(request.ID, sessionNewResult{SessionID: id}))
	case SessionLoad:
		var params sessionIDParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return emit(errorResponse(request.ID, -32602, "invalid session/load params"))
		}
		spec := agent.SessionSpec{
			WorkingDir:            params.CWD,
			AdditionalDirectories: params.AdditionalDirectories,
			MCPServers:            params.MCPServers,
			ShellNetwork:          params.ShellNetwork,
			SSHAccess:             params.SSHAccess, FileAccess: params.FileAccess,
			Provider: params.Provider,
		}
		if loader, ok := s.service.(interface {
			LoadSessionWithSpec(context.Context, string, agent.SessionSpec) error
		}); ok {
			if err := loader.LoadSessionWithSpec(ctx, params.SessionID, spec); err != nil {
				return emit(errorResponse(request.ID, -32001, err.Error()))
			}
		} else if err := s.service.LoadSession(ctx, params.SessionID); err != nil {
			return emit(errorResponse(request.ID, -32001, err.Error()))
		}
		return emit(response(request.ID, map[string]any{}))
	case SessionCancel:
		var params sessionIDParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return emit(errorResponse(request.ID, -32602, "invalid session/cancel params"))
		}
		if err := s.service.Cancel(ctx, params.SessionID); err != nil {
			if hasRequestID(request.ID) {
				return emit(errorResponse(request.ID, -32001, err.Error()))
			}
			return nil
		}
		if !hasRequestID(request.ID) {
			return nil
		}
		return emit(response(request.ID, map[string]any{}))
	case SessionPrompt:
		if requester := permissionRequesterFromContext(ctx); requester != nil {
			ctx = provider.WithApprovalHandler(ctx, func(approvalCtx context.Context, approval provider.ApprovalRequest) (provider.PermissionDecision, error) {
				return requester.RequestPermission(approvalCtx, paramsSessionID(request.Params), approval)
			})
		}
		var params promptParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return emit(errorResponse(request.ID, -32602, "invalid session/prompt params"))
		}
		prompt := textPrompt(params.Prompt)
		messageID := uuid.NewString()
		var assistantErr error
		err := s.service.Prompt(ctx, params.SessionID, prompt, func(event agent.Event) error {
			if event.Err != nil {
				assistantErr = event.Err
				return event.Err
			}
			if event.Delta != "" {
				if err := emit(notification(SessionUpdate, sessionUpdateParams{
					SessionID: params.SessionID,
					Update: sessionUpdate{
						SessionUpdate: "agent_message_chunk",
						Content:       contentBlock{Type: "text", Text: event.Delta},
						MessageID:     messageID,
					},
				})); err != nil {
					return err
				}
			}
			if event.Thought != "" {
				if err := emit(notification(SessionUpdate, sessionUpdateParams{
					SessionID: params.SessionID,
					Update: sessionUpdate{
						SessionUpdate: "agent_thought_chunk",
						Content:       contentBlock{Type: "text", Text: event.Thought},
						MessageID:     messageID,
					},
				})); err != nil {
					return err
				}
			}
			if event.Retry != nil {
				if err := emit(notification(SessionUpdate, sessionUpdateParams{
					SessionID: params.SessionID,
					Update: sessionUpdate{
						SessionUpdate: "agent_retry_status",
						Content:       contentBlock{Type: "text", Text: event.Retry.Message},
						Retry: &retryStatus{
							Attempt:     event.Retry.Attempt,
							MaxAttempts: event.Retry.MaxAttempts,
							Message:     event.Retry.Message,
							ResetOutput: event.Retry.ResetOutput,
						},
					},
				},
				)); err != nil {
					return err
				}
			}
			if event.Plan != nil {
				if err := emit(notification(SessionUpdate, sessionUpdateParams{
					SessionID: params.SessionID,
					Update: sessionUpdate{
						SessionUpdate: "agent_plan_update",
						Plan: &planUpdate{
							Steps: event.Plan.Steps, CurrentStepID: event.Plan.CurrentStepID,
							Note: event.Plan.Note, Revision: event.Plan.Revision,
						},
					},
				})); err != nil {
					return err
				}
			}
			if event.ToolCall != nil {
				if err := emit(notification(SessionUpdate, sessionUpdateParams{
					SessionID: params.SessionID,
					Update: sessionUpdate{
						SessionUpdate: "tool_call",
						ToolCall:      &toolCallUpdate{ToolCallID: event.ToolCall.ID, Title: "Run " + event.ToolCall.Name, Kind: toolKind(event.ToolCall.Name), Name: event.ToolCall.Name, Status: "pending", RawInput: decodeJSON(event.ToolCall.Arguments)},
					},
				})); err != nil {
					return err
				}
			}
			if event.ToolResult != nil {
				status := "completed"
				if event.ToolResult.IsError {
					status = "failed"
				}
				if err := emit(notification(SessionUpdate, sessionUpdateParams{
					SessionID: params.SessionID,
					Update: sessionUpdate{
						SessionUpdate: "tool_call_update",
						ToolCall:      &toolCallUpdate{ToolCallID: event.ToolResult.ID, Title: "Run " + event.ToolResult.Name, Kind: toolKind(event.ToolResult.Name), Name: event.ToolResult.Name, Status: status, RawInput: decodeJSON(event.ToolResult.Arguments), RawOutput: event.ToolResult.Content},
					},
				})); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			if assistantErr != nil {
				err = assistantErr
			}
			if errors.Is(err, context.Canceled) {
				return emit(response(request.ID, promptResult{StopReason: "cancelled"}))
			}
			return emit(errorResponse(request.ID, -32000, err.Error()))
		}
		return emit(response(request.ID, promptResult{StopReason: "end_turn"}))
	default:
		return emit(errorResponse(request.ID, -32601, fmt.Sprintf("method not found: %s", request.Method)))
	}
}

func toolKind(name string) string {
	switch strings.TrimSpace(name) {
	case "read_file":
		return "read"
	case "write_file":
		return "edit"
	case "run_shell":
		return "execute"
	default:
		return "other"
	}
}

func contextWithInitializeOwner(ctx context.Context, raw json.RawMessage) context.Context {
	var params initializeParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return ctx
	}
	if ownerID, ok := params.Meta["ownerId"].(string); ok && strings.TrimSpace(ownerID) != "" {
		return auth.WithContext(ctx, auth.Context{UserID: strings.TrimSpace(ownerID)})
	}
	return ctx
}

func paramsSessionID(raw json.RawMessage) string {
	var params sessionIDParams
	_ = json.Unmarshal(raw, &params)
	return params.SessionID
}

func hasRequestID(id json.RawMessage) bool {
	return len(id) > 0 && string(id) != "null"
}

func textPrompt(blocks []contentBlock) string {
	var parts []string
	for _, block := range blocks {
		if block.Type == "text" && strings.TrimSpace(block.Text) != "" {
			parts = append(parts, block.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func writeJSONLine(output io.Writer, value message) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "%s\n", data)
	return err
}
