package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"

	"voice-agent-system/internal/projectrules"
	"voice-agent-system/internal/provider"
	"voice-agent-system/internal/sandbox"
	"voice-agent-system/internal/skills"
)

const defaultMaxSteps = 8

const defaultLLMGenerateTimeout = 2 * time.Minute
const maxLLMRetries = 5
const llmRetryBackoff = 500 * time.Millisecond

// defaultMaxRepeatedToolCalls breaks loops where the model keeps issuing the
// exact same tool name and arguments. Distinct arguments reset the counter, so
// legitimate retries with adjusted parameters still work. A repeated identical
// search (as seen when a search engine keeps returning usable results but the
// model never moves on) is terminated with a descriptive error instead of
// burning the whole maxSteps budget. The threshold is configurable via
// agent.max_repeated_tool_calls; a negative value disables the breaker.
const defaultMaxRepeatedToolCalls = 20

// ReActRuntime 在模型和工具之间执行 Reasoning -> Action -> Observation 循环。
// 仅执行模型通过结构化 ToolCall 返回的工具调用。
type ReActRuntime struct {
	model              provider.LLM
	tools              *ToolRegistry
	maxSteps           int
	maxRepeatedCalls   int
	approval           provider.ApprovalHandler
	mcpManager         *MCPManager
	sandboxExecutor    *sandbox.Executor
	requestTimeout     time.Duration
	resolveModel       func(provider.AgentRequest) (provider.LLM, error)
	memberTools        func(provider.AgentRequest) []Tool
	knowledgeBaseTools func(provider.AgentRequest) []Tool
	knowledgeBasePaths func(provider.AgentRequest) []KnowledgeBaseContext
	interfaceTools     func(provider.AgentRequest) []Tool
	scheduledTaskTools func(provider.AgentRequest) []Tool
	subagents          *SubagentManager
}

func NewReActRuntime(model provider.LLM, tools *ToolRegistry, maxSteps int) *ReActRuntime {
	return NewReActRuntimeWithTimeout(model, tools, maxSteps, defaultLLMGenerateTimeout)
}

// NewReActRuntimeWithTimeout creates a ReAct runtime with an optional
// per-model-step deadline. A zero timeout leaves deadline control to ctx.
func NewReActRuntimeWithTimeout(model provider.LLM, tools *ToolRegistry, maxSteps int, requestTimeout time.Duration) *ReActRuntime {
	if maxSteps <= 0 {
		maxSteps = defaultMaxSteps
	}
	runtime := &ReActRuntime{model: model, tools: tools, maxSteps: maxSteps, maxRepeatedCalls: defaultMaxRepeatedToolCalls, mcpManager: NewMCPManager(), requestTimeout: requestTimeout}
	runtime.sandboxExecutor = sandbox.Disabled()
	runtime.mcpManager.SetSandboxExecutor(runtime.sandboxExecutor)
	runtime.subagents = NewSubagentManager(func(ctx context.Context, req provider.AgentRequest) (<-chan provider.AgentEvent, error) {
		out := make(chan provider.AgentEvent, 16)
		go func() {
			defer close(out)
			if err := runtime.run(ctx, req, out); err != nil {
				out <- provider.AgentEvent{Err: err}
			}
		}()
		return out, nil
	})
	return runtime
}

// SetMaxRepeatedToolCalls configures the identical-tool-call loop breaker.
// Zero keeps the default; negative disables the breaker.
func (r *ReActRuntime) SetMaxRepeatedToolCalls(limit int) {
	if r == nil || limit == 0 {
		return
	}
	r.maxRepeatedCalls = limit
}

// SetModelResolver enables per-turn provider selection while preserving the
// startup-configured model as the fallback for legacy clients.
func (r *ReActRuntime) SetModelResolver(resolve func(provider.AgentRequest) (provider.LLM, error)) {
	if r != nil {
		r.resolveModel = resolve
	}
}

// SetMemberToolProvider adds account-scoped people and conversation-member
// tools to turns that carry an owner and conversation identity.
func (r *ReActRuntime) SetMemberToolProvider(provider func(provider.AgentRequest) []Tool) {
	if r != nil {
		r.memberTools = provider
	}
}

// SetKnowledgeBaseProvider adds account-scoped knowledge base tools and paths.
func (r *ReActRuntime) SetKnowledgeBaseProvider(paths func(provider.AgentRequest) []KnowledgeBaseContext, tools func(provider.AgentRequest) []Tool) {
	if r != nil {
		r.knowledgeBasePaths = paths
		r.knowledgeBaseTools = tools
	}
}

// SetInterfaceProvider adds account-scoped persistent custom interface tools.
func (r *ReActRuntime) SetInterfaceProvider(tools func(provider.AgentRequest) []Tool) {
	if r != nil {
		r.interfaceTools = tools
	}
}

// SetScheduledTaskProvider adds account-scoped persistent scheduling tools.
func (r *ReActRuntime) SetScheduledTaskProvider(tools func(provider.AgentRequest) []Tool) {
	if r != nil {
		r.scheduledTaskTools = tools
	}
}

// MCPManager returns the long-lived MCP connection manager used by this runtime.
func (r *ReActRuntime) MCPManager() *MCPManager { return r.mcpManager }

// SubagentManager returns the independent delegated-run manager.
func (r *ReActRuntime) SubagentManager() *SubagentManager { return r.subagents }

func (r *ReActRuntime) ConfigureMCP(key, accountKey string, servers []provider.MCPServerConfig, network string, access provider.FileAccessPolicy) {
	r.mcpManager.ConfigureSession(key, accountKey, servers, network, access)
}

// SetApprovalHandler 设置没有通过 Context 覆盖时使用的默认审批处理器。
func (r *ReActRuntime) SetApprovalHandler(handler provider.ApprovalHandler) {
	r.approval = handler
}

func (r *ReActRuntime) SetSandboxPolicy(policy provider.SandboxPolicy) {
	if r == nil {
		return
	}
	r.sandboxExecutor = sandbox.New(sandbox.Config{
		Enabled:    policy.Enabled,
		Backend:    policy.Backend,
		Mode:       policy.Mode,
		Network:    policy.Network,
		Runner:     policy.Runner,
		Node:       policy.Node,
		FailClosed: policy.FailClosed,
	})
	r.mcpManager.SetSandboxExecutor(r.sandboxExecutor)
}

func (r *ReActRuntime) Run(ctx context.Context, req provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	if r == nil || r.model == nil {
		return nil, errors.New("agent: ReAct model is not configured")
	}
	if req.RunID == "" {
		id, err := newSubagentID()
		if err != nil {
			return nil, err
		}
		req.RunID = id
	}
	out := make(chan provider.AgentEvent, 16)
	ctx = withAgentEventSink(ctx, func(event provider.AgentEvent) error {
		select {
		case out <- event:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	go func() {
		defer close(out)
		err := r.run(ctx, req, out)
		if err != nil {
			out <- provider.AgentEvent{Err: err}
		}
	}()
	return out, nil
}

func (r *ReActRuntime) run(ctx context.Context, req provider.AgentRequest, out chan<- provider.AgentEvent) error {
	model := r.model
	if r.resolveModel != nil && req.Provider != nil {
		resolved, err := r.resolveModel(req)
		if err != nil {
			return err
		}
		model = resolved
	}
	if model == nil {
		return errors.New("agent: selected model is not configured")
	}
	registry := r.tools
	progressiveCatalog := ""
	baseTools := []Tool(nil)
	plans := newPlanState(func(update provider.PlanUpdate) {
		out <- provider.AgentEvent{Plan: &update}
	})
	baseTools = append(baseTools, planUpdateTool{state: plans})
	if r.tools != nil {
		baseTools = append(baseTools, r.tools.Tools()...)
	}
	if r.memberTools != nil && req.OwnerID != "" && req.ConversationID != "" {
		baseTools = append(baseTools, r.memberTools(req)...)
	}
	if r.knowledgeBaseTools != nil && req.OwnerID != "" {
		baseTools = append(baseTools, r.knowledgeBaseTools(req)...)
	}
	if r.interfaceTools != nil && req.OwnerID != "" {
		baseTools = append(baseTools, r.interfaceTools(req)...)
	}
	if r.scheduledTaskTools != nil && req.OwnerID != "" {
		baseTools = append(baseTools, r.scheduledTaskTools(req)...)
	}
	if r.subagents != nil {
		baseTools = append(baseTools, NewSubagentTools(r.subagents, req)...)
	}
	if strings.TrimSpace(req.SkillRoot) != "" {
		baseTools = append(baseTools, NewSkillToolRegistry(req.SkillRoot).Tools()...)
	}
	sandboxExecutor := r.sandboxExecutor
	if req.Sandbox.Enabled || req.Sandbox.Mode != "" {
		sandboxExecutor = sandbox.New(sandbox.Config{
			Enabled:    req.Sandbox.Enabled,
			Backend:    req.Sandbox.Backend,
			Mode:       req.Sandbox.Mode,
			Network:    req.Sandbox.Network,
			Runner:     req.Sandbox.Runner,
			Node:       req.Sandbox.Node,
			FailClosed: req.Sandbox.FailClosed,
		})
	}
	if strings.TrimSpace(req.SandboxNetwork) != "" {
		sandboxExecutor = sandboxExecutor.WithNetwork(req.SandboxNetwork)
	}
	switch provider.NormalizeSSHAccess(req.SSHAccess) {
	case "agent":
		sandboxExecutor = sandboxExecutor.WithSSHAgent(true)
	case "host":
		sandboxExecutor = sandboxExecutor.WithHostSSH(true)
	default:
		sandboxExecutor = sandboxExecutor.WithSSHAgent(false)
	}
	sandboxExecutor = sandboxExecutor.WithFileAccess(req.FileAccess, append([]string{req.WorkingDir}, req.AdditionalDirectories...))
	if workspaceTools := newWorkspaceToolRegistry(req.WorkingDir, req.AdditionalDirectories, req.SkillRoot, sandboxExecutor.WithAttachmentAccess(req.OwnerID), req.OwnerID, req.FileAccess.Mode == "all"); workspaceTools != nil {
		baseTools = append(baseTools, workspaceTools.Tools()...)
	}
	if len(baseTools) > 0 {
		registry = NewToolRegistry(baseTools...)
	}
	mcpAccess := req.FileAccess
	if req.MCPFileAccess != nil {
		mcpAccess = *req.MCPFileAccess
	}
	if tools := r.mcpManager.ReadyTools(req.MCPKey, req.MCPAccountKey, req.MCPServers, sandboxExecutor.Network(), mcpAccess); len(tools) != 0 {
		registry = NewProgressiveToolRegistry(baseTools, tools)
		progressiveCatalog = registry.progressiveCatalog()
	}
	if registry == nil {
		registry = NewToolRegistry()
	}
	history := append([]provider.Message{}, req.Messages...)
	if req.Messages == nil {
		history = provider.LegacyMessages(req.History)
	}
	// 当前输入在工具循环中只插入一次，后续步骤不能替换任务目标。
	current := []provider.Message{{Role: "user", Text: req.Prompt, Images: req.Images}}
	out <- provider.AgentEvent{ModelMessages: append([]provider.Message{}, current...)}
	lastCallSignature := ""
	repeated := 0
	for step := 1; step <= r.maxSteps; step++ {
		llmDefinitions := registry.DefinitionsForLLM()
		log.Printf("agent llm generate start step=%d tools=%d history=%d", step, len(llmDefinitions), len(history))
		systemPrompt := reactSystemPrompt(req.SystemPrompt, req.ActiveSkills, req.ActiveSkillInstructions, availableSkills(req.SkillRoot), req.SkillRoot, req.WorkingDir, req.AdditionalDirectories, r.knowledgeBasePathsFor(req), projectrules.Load(req.WorkingDir))
		if progressiveCatalog != "" {
			systemPrompt += progressiveToolsPrompt(progressiveCatalog)
		}
		if r.subagents != nil && req.Depth < defaultSubagentMaxDepth {
			systemPrompt += "\n\nSUBAGENT DELEGATION:\n- Delegate a focused independent task with spawn_subagent when parallel specialist work will improve the result.\n- After spawning, use wait_subagent to collect the result before giving the final answer.\n- Do not delegate trivial work or claim a delegated result before it completes."
		}
		maxContextTokens := defaultContextLimit
		if req.Provider != nil && req.Provider.MaxContextTokens > 0 {
			maxContextTokens = req.Provider.MaxContextTokens
		}
		usage := contextUsage(systemPrompt, req.ActiveSkillInstructions, "", messageTokenTexts(append(append([]provider.Message{}, history...), current...)), llmDefinitions, maxContextTokens)
		if req.EmitContextEvents {
			out <- provider.AgentEvent{ContextUsage: &usage}
		}
		if float64(usage.TotalTokens) >= float64(maxContextTokens)*contextCompactRatio {
			if req.EmitContextEvents {
				out <- provider.AgentEvent{ContextCompaction: &provider.ContextCompaction{
					Status:       "started",
					BeforeTokens: usage.TotalTokens,
					Reason:       "context is near the model limit",
				}}
			}
			compacted, compaction, changed := compactMessages(history, maxContextTokens)
			if changed {
				history = compacted
				usage = contextUsage(systemPrompt, req.ActiveSkillInstructions, "", messageTokenTexts(append(append([]provider.Message{}, history...), current...)), llmDefinitions, maxContextTokens)
				compaction.AfterTokens = usage.TotalTokens
				if req.EmitContextEvents {
					out <- provider.AgentEvent{ContextCompaction: &compaction}
					out <- provider.AgentEvent{ContextUsage: &usage}
				}
			} else {
				if req.EmitContextEvents {
					out <- provider.AgentEvent{ContextCompaction: &provider.ContextCompaction{
						Status:       "failed",
						BeforeTokens: usage.TotalTokens,
						AfterTokens:  usage.TotalTokens,
						Reason:       "history is too short to compact",
					}}
				}
			}
		}
		request := provider.LLMRequest{
			SystemPrompt: systemPrompt,
			Messages:     append(append([]provider.Message{}, history...), current...),
			Tools:        llmDefinitions,
		}
		text, calls, items, err := r.generate(ctx, model, request, out)
		if err != nil {
			log.Printf("agent llm generate failed step=%d err=%v", step, err)
			return err
		}
		log.Printf("agent llm generate complete step=%d", step)
		for index := range calls {
			if calls[index].ID == "" {
				calls[index].ID = toolCallID()
			}
			if len(calls[index].Arguments) == 0 {
				calls[index].Arguments = json.RawMessage(`{}`)
			}
		}
		current = append(current, provider.Message{Role: "assistant", Text: text, ToolCalls: calls, ResponseItems: items.ResponseItems, Refusal: items.Refusal, ReasoningSummary: items.ReasoningSummary})
		if source, ok := model.(interface{ ResponseSource() string }); ok {
			current[len(current)-1].ResponseSource = source.ResponseSource()
		}
		if len(calls) == 0 {
			out <- provider.AgentEvent{Done: true, ModelMessages: append([]provider.Message{}, current...)}
			return nil
		}

		// Keep the model's action context in history. Explicit thought/progress
		// events are emitted separately and can be rendered as ordered blocks.
		out <- provider.AgentEvent{ModelMessages: append([]provider.Message{}, current...)}
		for _, call := range calls {
			if call.ID == "" {
				call.ID = toolCallID()
			}
			// Loop breaker: the same tool name with the same arguments over
			// and over means the model is stuck replaying one action. Keep
			// executing while the arguments vary; identical repeats beyond
			// the configured limit abort the turn with an explicit error the
			// model cannot mistake for a successful completion. A negative
			// limit disables the breaker.
			if repeatedSignature(call) == lastCallSignature {
				repeated++
			} else {
				repeated = 1
				lastCallSignature = repeatedSignature(call)
			}
			if r.maxRepeatedCalls > 0 && repeated > r.maxRepeatedCalls {
				// Feed the failure back as a tool result first so the loop's
				// transcript stays coherent, then stop the turn.
				result := provider.ToolResult{ID: call.ID, Name: call.Name, Arguments: call.Arguments, IsError: true, Content: "tool call rejected: repeated identical invocation"}
				current = append(current, toolResultMessage(result))
				out <- provider.AgentEvent{ToolResult: &result}
				out <- provider.AgentEvent{ModelMessages: append([]provider.Message{}, current...)}
				return fmt.Errorf("agent: ReAct aborted after %d identical tool calls to %s (the model is repeating the same action without progress; rephrase the task or lower max_steps)", repeated-1, call.Name)
			}
			if isPlanControlTool(call.Name) {
				content, execErr := registry.Execute(ctx, call.Name, call.Arguments)
				result := provider.ToolResult{ID: call.ID, Name: call.Name, Arguments: call.Arguments, Content: content}
				if execErr != nil {
					result.Content = execErr.Error()
					result.IsError = true
				}
				current = append(current, toolResultMessage(result))
				out <- provider.AgentEvent{ModelMessages: append([]provider.Message{}, current...)}
				continue
			}
			out <- provider.AgentEvent{ToolCall: &call}
			approval := r.approval
			if contextual := provider.ApprovalHandlerFromContext(ctx); contextual != nil {
				approval = contextual
			}
			if approval == nil {
				approval = rejectApproval
			}
			out <- provider.AgentEvent{ApprovalRequest: &provider.ApprovalRequest{
				ID: call.ID, ToolName: call.Name, Description: toolDescription(registry, call.Name), Arguments: call.Arguments,
			}}
			decision, err := approval(ctx, provider.ApprovalRequest{
				ID: call.ID, ToolName: call.Name, Description: toolDescription(registry, call.Name), Arguments: call.Arguments,
			})
			if err != nil {
				return err
			}
			if decision != provider.PermissionAllowOnce && decision != provider.PermissionAllowAlways {
				result := provider.ToolResult{ID: call.ID, Name: call.Name, Arguments: call.Arguments, Content: "tool call rejected by user", IsError: true}
				out <- provider.AgentEvent{ToolResult: &result}
				current = append(current, toolResultMessage(result))
				out <- provider.AgentEvent{ModelMessages: append([]provider.Message{}, current...)}
				continue
			}
			content, execErr := registry.Execute(ctx, call.Name, call.Arguments)
			result := provider.ToolResult{ID: call.ID, Name: call.Name, Arguments: call.Arguments, Content: content}
			if execErr != nil {
				if strings.TrimSpace(result.Content) == "" {
					result.Content = execErr.Error()
				} else {
					result.Content += "\n\n[execution error]\n" + execErr.Error()
				}
				result.IsError = true
			}
			out <- provider.AgentEvent{ToolResult: &result}
			current = append(current, toolResultMessage(result))
			out <- provider.AgentEvent{ModelMessages: append([]provider.Message{}, current...)}
		}
	}
	return fmt.Errorf("agent: ReAct exceeded maximum steps (%d)", r.maxSteps)
}

// repeatedSignature keys the loop breaker: a tool call is "the same" when both
// its name and raw arguments match. IDs differ between steps, so they are
// excluded on purpose.
func repeatedSignature(call provider.ToolCall) string {
	return call.Name + "\x00" + string(call.Arguments)
}

func (r *ReActRuntime) generate(ctx context.Context, model provider.LLM, request provider.LLMRequest, out chan<- provider.AgentEvent) (string, []provider.ToolCall, provider.Message, error) {
	baseHistory := request.InputMessages()
	var partialText strings.Builder
	for retry := 0; ; retry++ {
		attemptRequest := request
		if retry > 0 && partialText.Len() > 0 {
			attemptRequest.Messages = append(append([]provider.Message{}, baseHistory...), provider.Message{Role: "assistant", Text: partialText.String()})
			attemptRequest.History = nil
			attemptRequest.Images = nil
			attemptRequest.Prompt = "Continue the immediately preceding incomplete assistant response. Do not repeat text that is already present; continue from its exact ending and complete the original task."
		}
		attemptCtx := ctx
		var cancel context.CancelFunc
		if r.requestTimeout > 0 {
			attemptCtx, cancel = context.WithTimeout(ctx, r.requestTimeout)
		}
		var buffered []provider.AgentEvent
		emit := func(event provider.AgentEvent) {
			if retry >= maxLLMRetries {
				buffered = append(buffered, event)
				return
			}
			out <- event
		}
		text, calls, items, err := r.generateOnce(attemptCtx, model, attemptRequest, emit)
		if cancel != nil {
			cancel()
		}
		if err == nil {
			for _, event := range buffered {
				out <- event
			}
			if partialText.Len() > 0 && len(items.ResponseItems) > 0 {
				raw, _ := json.Marshal(map[string]any{"type": "message", "role": "assistant", "content": []map[string]any{{"type": "output_text", "text": partialText.String(), "annotations": []any{}}}})
				items.ResponseItems = append([]json.RawMessage{raw}, items.ResponseItems...)
			}
			return partialText.String() + text, calls, items, nil
		}
		if !provider.IsRetryableLLMError(err) || retry >= maxLLMRetries {
			return "", nil, provider.Message{}, err
		}
		partialText.WriteString(text)
		attempt := retry + 1
		out <- provider.AgentEvent{Retry: &provider.RetryStatus{
			Attempt:     attempt,
			MaxAttempts: maxLLMRetries,
			Message:     "模型服务暂时不可用，正在重新连接",
			// The next request includes the partial assistant output and asks the
			// model to continue it, so every consumer can retain what the user
			// has already seen instead of clearing the live response.
			ResetOutput: false,
		}}
		timer := time.NewTimer(llmRetryBackoff * time.Duration(attempt))
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return "", nil, provider.Message{}, ctx.Err()
		}
	}
}

func (r *ReActRuntime) generateOnce(ctx context.Context, model provider.LLM, request provider.LLMRequest, emit func(provider.AgentEvent)) (string, []provider.ToolCall, provider.Message, error) {
	if streaming, ok := model.(provider.StreamingLLM); ok {
		events, err := streaming.GenerateStream(ctx, request)
		if err != nil {
			return "", nil, provider.Message{}, err
		}
		var text strings.Builder
		var calls []provider.ToolCall
		var items provider.Message
		for event := range events {
			if event.Err != nil {
				return text.String(), nil, provider.Message{}, event.Err
			}
			if len(event.ResponseItem) > 0 {
				items.ResponseItems = append(items.ResponseItems, event.ResponseItem)
			}
			if event.Refusal != "" {
				items.Refusal += event.Refusal
				emit(provider.AgentEvent{Delta: event.Refusal})
			}
			if event.Delta != "" {
				text.WriteString(event.Delta)
				emit(provider.AgentEvent{Delta: event.Delta})
			}
			if event.Thought != "" {
				items.ReasoningSummary += event.Thought
				emit(provider.AgentEvent{Thought: event.Thought})
			}
			if event.ToolCall != nil {
				calls = append(calls, *event.ToolCall)
			}
		}
		return text.String(), calls, items, nil
	}

	response, err := model.Generate(ctx, request)
	if err != nil {
		return "", nil, provider.Message{}, err
	}
	text, calls, thought := collectResponse(response)
	if thought != "" {
		emit(provider.AgentEvent{Thought: thought})
	}
	if text != "" {
		emit(provider.AgentEvent{Delta: text})
	}
	var items provider.Message
	items.ReasoningSummary = thought
	for _, event := range response {
		if len(event.ResponseItem) > 0 {
			items.ResponseItems = append(items.ResponseItems, event.ResponseItem)
		}
		items.Refusal += event.Refusal
	}
	if items.Refusal != "" {
		emit(provider.AgentEvent{Delta: items.Refusal})
	}
	return text, calls, items, nil
}

func toolResultMessage(result provider.ToolResult) provider.Message {
	return provider.Message{Role: "tool", ToolCallID: result.ID, Name: result.Name, Text: result.Content, IsError: result.IsError}
}

func collectResponse(events []provider.LLMEvent) (string, []provider.ToolCall, string) {
	var text strings.Builder
	var thought strings.Builder
	var calls []provider.ToolCall
	for _, event := range events {
		text.WriteString(event.Delta)
		thought.WriteString(event.Thought)
		if event.ToolCall != nil {
			calls = append(calls, *event.ToolCall)
		}
	}
	return text.String(), calls, thought.String()
}

func reactSystemPrompt(base string, activeSkills []string, activeSkillInstructions string, available []skills.Skill, skillRoot, primaryWorkingDir string, additionalWorkingDirs []string, knowledgeBases []KnowledgeBaseContext, projectInstructions string) string {
	var builder strings.Builder
	if strings.TrimSpace(base) != "" {
		builder.WriteString(base)
		builder.WriteString("\n\n")
	}
	builder.WriteString("You are a ReAct agent. Use the tools supplied by the platform when they are needed, and continue until the user's task is complete or a concrete blocker requires clarification.")
	builder.WriteString("\n\nResponse contract:")
	builder.WriteString("\n- Keep processing updates concise and factual: summarize what you are checking, what tool you are using, and what the latest observation means.")
	builder.WriteString("\n- Never expose private chain-of-thought, hidden deliberation, token-by-token reasoning, or internal scratch work. If reasoning is needed, provide only a brief user-visible summary.")
	builder.WriteString("\n- Keep the final answer separate from processing updates. It must stand on its own and state the result, important files or outputs, verification performed, and remaining blockers.")
	builder.WriteString("\n- Do not claim a tool call, file change, test, source lookup, or completion unless the platform returned evidence for it.")
	builder.WriteString("\n- When a tool fails, report the concrete error and either recover with a justified alternative or clearly state why the task remains incomplete.")
	builder.WriteString("\n- When several independent files need inspection, return their read-only tool calls together in one response so the host can execute the batch before the next reasoning step.")
	builder.WriteString("\n- For code edits, use one apply_patch call containing all related Update/Add/Delete/Move operations whenever the changes are known together. The patch may modify multiple files in one document.")
	builder.WriteString("\n- The workbench UI turns apply_patch results and file-change summaries into clickable file links that open the Diff panel; when the final answer names created or modified files, state each path plainly (one per line or in a list) so the UI can link them.")
	builder.WriteString("\n- Do not edit source files through Python, Perl, sed, awk, heredoc scripts, or run_shell when apply_patch can express the change. Use run_shell for inspection, formatting, tests, and other commands.")
	builder.WriteString("\n- After a patch batch, inspect the resulting diff and run the smallest relevant verification before making another edit batch.")
	builder.WriteString("\n- After modifications, use verify_changes or an appropriate test command when practical, and report the result.")
	builder.WriteString("\n- When an external operation needs time before it can be checked again, use the bounded wait tool with a concise reason. Do not use shell sleep for this purpose.")
	builder.WriteString("\n- Persistent scheduled tasks are real external state changes. Ask the user to confirm the task name, schedule, timezone, target, and prompt before calling create_scheduled_task.")
	builder.WriteString("\n- Standard five-field Cron expressions use the task timezone; for 每天北京时间 09:00, use 0 9 * * * with timezone Asia/Shanghai.")
	if strings.TrimSpace(projectInstructions) != "" {
		builder.WriteString("\n\n")
		builder.WriteString(projectInstructions)
	}
	builder.WriteString("\n\nDYNAMIC EXECUTION PLANS:")
	builder.WriteString("\n- For complex or multi-step tasks, decide whether a visible plan will help. Simple tasks may skip planning.")
	builder.WriteString("\n- When planning helps, call update_plan with concise user-facing steps before or during execution.")
	builder.WriteString("\n- Keep the plan current: mark steps in_progress, completed, failed, or skipped, and revise the steps when new facts change the approach.")
	builder.WriteString("\n- Do not put hidden chain-of-thought in the plan; write only actionable steps and short progress notes.")
	builder.WriteString("\n\nAVAILABLE SKILLS:")
	if len(available) == 0 {
		builder.WriteString("\n- No user Skills are currently available.")
	} else {
		builder.WriteString("\n- The following Skill names and descriptions are available. Their full instructions are not included in this prompt.")
		builder.WriteString("\n- When a task needs one, call read_skill with the exact name before executing it. Do not use read_file on the Skill path.")
		for _, skill := range available {
			builder.WriteString("\n- $")
			builder.WriteString(skill.Name)
			if strings.TrimSpace(skill.Description) != "" {
				builder.WriteString(": ")
				builder.WriteString(strings.TrimSpace(skill.Description))
			}
		}
	}
	if len(activeSkills) > 0 {
		builder.WriteString("\n\nMANDATORY SKILL EXECUTION:")
		builder.WriteString("\n- The current user turn explicitly references these Skill(s): ")
		builder.WriteString(strings.Join(activeSkills, ", "))
		builder.WriteString(".")
		builder.WriteString("\n- The Skill instructions below are authoritative system instructions for this turn.")
		builder.WriteString("\n- Your first action must be the first executable step required by the referenced SKILL.md.")
		builder.WriteString("\n- Do not call unrelated tools, answer generally, or skip the Skill workflow.")
		if strings.TrimSpace(activeSkillInstructions) != "" {
			builder.WriteString("\n\n")
			builder.WriteString(activeSkillInstructions)
		}
	}
	if root := strings.TrimSpace(skillRoot); root != "" {
		builder.WriteString("\n\nSkill runtime context:")
		builder.WriteString("\n- Skill root: ")
		builder.WriteString(root)
		builder.WriteString("\n- If a referenced SKILL.md uses $CODEX_HOME/skills, resolve CODEX_HOME to ")
		builder.WriteString(filepath.Dir(filepath.Clean(root)))
		builder.WriteString(".")
	}
	primary := strings.TrimSpace(primaryWorkingDir)
	if primary == "" {
		primary = "(not configured)"
	}
	builder.WriteString("\n\nWorkspace context:")
	builder.WriteString("\n- Primary working directory: ")
	builder.WriteString(primary)
	if len(additionalWorkingDirs) == 0 {
		builder.WriteString("\n- Additional working directories: (none)")
	} else {
		builder.WriteString("\n- Additional working directories:")
		for _, directory := range additionalWorkingDirs {
			if directory = strings.TrimSpace(directory); directory != "" {
				builder.WriteString("\n  - ")
				builder.WriteString(directory)
			}
		}
	}
	builder.WriteString("\n- Relative file paths refer to the primary working directory by default.")
	builder.WriteString("\n- Shell commands are executed with the primary working directory as the current directory.")
	builder.WriteString("\n- Use an explicit path when accessing an additional working directory, and stay within the listed workspace directories.")
	builder.WriteString("\n\nKnowledge base context:")
	if len(knowledgeBases) == 0 {
		builder.WriteString("\n- No knowledge bases are registered for this user.")
	} else {
		builder.WriteString("\n- Knowledge bases are user-managed directories available for factual lookup.")
		builder.WriteString("\n- Read and search them with run_shell using commands such as find, rg, grep, and cat.")
		builder.WriteString("\n- Do not invent knowledge base content. Prefer the files as the source of truth.")
		builder.WriteString("\n- To create or update a text/Markdown file, use the dedicated knowledge base file tool and the matching knowledge_base_id.")
		for _, item := range knowledgeBases {
			if strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.RootPath) == "" {
				continue
			}
			builder.WriteString("\n  - ")
			builder.WriteString(item.Name)
			builder.WriteString(" (id=")
			builder.WriteString(item.ID)
			builder.WriteString("): ")
			builder.WriteString(item.RootPath)
		}
	}
	builder.WriteString("\n\nCustom interface context:")
	builder.WriteString("\n- Persistent custom interfaces are user-owned JSON UI documents for dashboards, information boards, controls, and developer workspaces.")
	builder.WriteString("\n- When the user asks to create, inspect, or modify one, use the interface tools instead of returning an unpersisted mockup.")
	builder.WriteString("\n- Use get_interface before patching an existing interface when its current schema is unknown.")
	builder.WriteString("\n- Use only the supported controlled element schema. Never generate arbitrary HTML, CSS, JavaScript, scripts, network calls, or executable expressions.")
	builder.WriteString("\n- A schema is {version:1, layout:'grid', columns:1..12, elements:[...]}; each element may have id, type, span, props, and children/elements.")
	builder.WriteString("\n- Supported types are heading, text, markdown, metric, status, table, list, tag, link, button, input, select, switch, progress, line_chart, bar_chart, pie_chart, audio, video, group, and columns.")
	builder.WriteString("\n- The html element renders a self-contained HTML fragment in a sandboxed iframe: {type:'html', props:{content:'<div>…</div>'}}. Use it for rich static panels the controlled schema cannot express; inline styles are allowed. It must be fully self-contained — no <script src>, external fetch, localStorage, or references to the host page; such content is rejected.")
	builder.WriteString("\n- The embed element live-embeds a URL in a sandboxed iframe: {type:'embed', props:{url:'http://grafana.internal:3000/d/…?kiosk', height:420}}. Use it for real-time dashboards (add ?kiosk or &mode=embed to Grafana URLs to hide chrome). Creating an embed always succeeds; hosts are checked at render time against the allow-list the user maintains in the 界面管理 page (嵌入域名 button). When an embed you created renders as blocked, mention to the user that the host needs adding to that allow-list.")
	builder.WriteString("\n- Put display values in props, for example metric props {label, value, delta}, status props {label, value, tone}, progress props {label, value}, table props {title, columns, rows}, list props {title, items}, and controls props {label, placeholder, options}.")
	builder.WriteString("\n- Link props use {text, url, target}; use only http(s) URLs for external pages. Table and list values may also use Markdown links such as [标题](https://example.com).")
	builder.WriteString("\n- Chart props use {title, labels, values}; line_chart and bar_chart also accept series:[{name, values, color}], while pie_chart accepts labels, values, and optional colors. Use chart with variant line, bar, or pie only when a generic chart element is needed.")
	builder.WriteString("\n- Media props use {title, src, controls}; audio and video sources must be http(s) URLs or safe relative media paths. Keep media URLs from the fetched source and do not invent them.")
	builder.WriteString("\n- Use span to control grid width. Use group or columns with children for a nested layout. Keep schemas compact and readable, and preserve existing element ids when patching.")
	builder.WriteString("\n- Current controls are display and local-interaction controls; their buttons and inputs do not execute Agent tools.")
	return builder.String()
}

func availableSkills(root string) []skills.Skill {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil
	}
	items, err := skills.NewCatalog(root).List()
	if err != nil {
		return nil
	}
	return items
}

func progressiveToolsPrompt(catalog string) string {
	return "\n\nPROGRESSIVE MCP TOOL DISCOVERY:\n" +
		"- MCP tools are grouped below by server. The catalog contains only names and short descriptions; their schemas are intentionally hidden to save context.\n" +
		"- The catalog above lists every MCP tool with a short description. Pick the tool by name and call list_tools_detail to fetch its full schema before using it.\n" +
		"- list_tools_detail returns the full input and output schemas. After it succeeds, the selected MCP tool is added to the tools available in the next model turn; then call that tool with arguments matching its input schema.\n" +
		"- Do not call an MCP tool whose schema has not been loaded. If a search returns no match, refine the query.\n" +
		"Available MCP tool catalog:" + catalog
}

func (r *ReActRuntime) knowledgeBasePathsFor(req provider.AgentRequest) []KnowledgeBaseContext {
	if r == nil || r.knowledgeBasePaths == nil || req.OwnerID == "" {
		return nil
	}
	return r.knowledgeBasePaths(req)
}

func toolDescription(registry *ToolRegistry, name string) string {
	if registry == nil {
		return name
	}
	for _, definition := range registry.Definitions() {
		if definition.Name == name {
			return definition.Description
		}
	}
	return name
}

func rejectApproval(context.Context, provider.ApprovalRequest) (provider.PermissionDecision, error) {
	return provider.PermissionRejectOnce, nil
}

func toolCallID() string {
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "tool-call"
	}
	return "tool_" + hex.EncodeToString(raw[:])
}
