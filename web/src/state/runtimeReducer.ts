import type {
  LLMDeltaPayload,
  ToolCallPayload,
  ToolApprovalPayload,
  ToolResultPayload,
  ContextUsagePayload,
  ContextCompactionPayload,
  PlanUpdatedPayload,
  LLMRetryStatusPayload,
  RealtimeEvent,
  TTSBoundary,
  TranscriptPayload,
  TurnFailedPayload,
} from "../client/contracts";
// Bounds that keep one long turn from growing the client heap without limit.
// The raw event stream and full tool outputs stay authoritative on the server;
// the client only needs enough to render the live turn and drive recovery.
export const MAX_RUNTIME_EVENTS = 400;
export const MAX_RUNTIME_ERRORS = 20;
export const MAX_TOOL_RESULT_CHARS = 16 * 1024;

export interface RuntimeState {
  errors?: AgentError[];
  status: string;
  phase: RuntimePhase;
  events: RealtimeEvent[];
  conversationId?: string;
  turnId?: string;
  asrPartial: string;
  asrFinal: string;
  voiceInputText: string;
  voiceInputState: "idle" | "recording" | "stopping" | "stopped" | "failed";
  voiceInputRevision: number;
  assistantText: string;
  thoughtText: string;
  ttsState: string;
  toolActivities: ToolActivity[];
  turnBlocks: TurnBlock[];
  turnStartedAt?: number;
  turnDurationMs?: number;
  contextUsage?: ContextUsagePayload;
  contextCompaction?: ContextCompactionPayload;
}

export interface AgentError {
  id: string;
  message: string;
  source: string;
  createdAt: string;
  turnId?: string;
  detail?: string;
}

export interface FileChangeBlockItem {
  path: string;
  status: "added" | "modified" | "deleted" | string;
  additions: number;
  deletions: number;
  diff: string;
}

export type TurnBlock =
  | { kind: "thought" | "text"; text: string }
  | { kind: "retry"; attempt: number; maxAttempts: number; message: string }
  | { kind: "plan"; steps: PlanUpdatedPayload["steps"]; currentStepId?: string; note?: string; revision: number }
  | { kind: "tool"; activity: ToolActivity }
  | { kind: "file_changes"; files: FileChangeBlockItem[]; additions: number; deletions: number };

export type ToolActivity = (ToolCallPayload & { status: "pending" | "awaiting_approval" | "completed" | "failed"; result?: ToolResultPayload }) | { id: string; name: string; status: "awaiting_approval"; description?: string; arguments?: unknown };

export type RuntimePhase = "ready" | "busy" | "error";

export type RuntimeAction =
  | { type: "reset_session" }
  | { type: "restore"; state: RuntimeState }
  | {
      type: "reset_turn";
      status?: string;
      phase?: RuntimePhase;
      ttsState?: string;
    }
  | { type: "event"; event: RealtimeEvent }
  | { type: "status"; status: string; phase: RuntimePhase; ttsState?: string }
  | { type: "conversation"; conversationId: string | undefined }
  | {
      type: "switch_conversation";
      conversationId: string | undefined;
      status: string;
    };

export const initialRuntimeState: RuntimeState = {
  status: "Ready",
  phase: "ready",
  events: [],
  conversationId: undefined,
  turnId: undefined,
  asrPartial: "",
  asrFinal: "",
  voiceInputText: "",
  voiceInputState: "idle",
  voiceInputRevision: 0,
  assistantText: "",
  thoughtText: "",
  ttsState: "Idle",
  toolActivities: [],
  turnBlocks: [],
  turnStartedAt: undefined,
  turnDurationMs: undefined,
};

export function runtimeReducer(
  state: RuntimeState,
  action: RuntimeAction,
): RuntimeState {
  if (action.type === "reset_session") {
    return initialRuntimeState;
  }

  if (action.type === "restore") {
    return action.state;
  }

  if (action.type === "reset_turn") {
    return {
      ...state,
      status: action.status ?? state.status,
      phase: action.phase ?? state.phase,
      asrPartial: "",
      asrFinal: "",
      voiceInputText: "",
      voiceInputState: "idle",
      voiceInputRevision: 0,
      assistantText: "",
      thoughtText: "",
      turnId: undefined,
      ttsState: action.ttsState ?? "Idle",
      events: [],
      toolActivities: [],
      turnBlocks: [],
      turnStartedAt: undefined,
      turnDurationMs: undefined,
    };
  }

  if (action.type === "status") {
    return {
      ...state,
      errors: action.phase === "error" && !(state.phase === "error" && state.status === action.status)
        ? [{ id: `request-${(state.errors ?? []).length}`, message: action.status, source: "请求失败", createdAt: new Date().toISOString(), turnId: state.turnId }, ...(state.errors ?? [])].slice(0, MAX_RUNTIME_ERRORS)
        : state.errors,
      status: action.status,
      phase: action.phase,
      ttsState: action.ttsState ?? state.ttsState,
    };
  }

  if (action.type === "conversation") {
    return {
      ...state,
      conversationId: action.conversationId,
    };
  }

  if (action.type === "switch_conversation") {
    return {
      ...initialRuntimeState,
      conversationId: action.conversationId,
      turnId: undefined,
      status: action.status,
      phase: "ready",
    };
  }

  const { event } = action;
  const error = errorFromEvent(event);
  const next: RuntimeState = {
    ...state,
    errors: error && !state.errors?.some((item) => item.id === error.id)
      ? [error, ...(state.errors ?? [])].slice(0, MAX_RUNTIME_ERRORS)
      : state.errors,
    events: [event, ...state.events].slice(0, MAX_RUNTIME_EVENTS),
    conversationId: event.conversation_id ?? state.conversationId,
    turnId: event.turn_id ?? state.turnId,
  };

  if (event.type === "TurnStarted") {
    return {
      ...next,
      turnStartedAt: Date.parse(event.created_at) || Date.now(),
      turnDurationMs: undefined,
    };
  }


  if (event.type === "ContextUsageUpdated" && isContextUsagePayload(event.payload)) {
    return { ...next, contextUsage: event.payload };
  }

  if (
    (event.type === "ContextCompactionStarted"
      || event.type === "ContextCompactionCompleted"
      || event.type === "ContextCompactionFailed")
    && isContextCompactionPayload(event.payload)
  ) {
    return { ...next, contextCompaction: event.payload };
  }

  if (event.type === "PlanUpdated" && isPlanUpdatedPayload(event.payload)) {
    const planBlock: Extract<TurnBlock, { kind: "plan" }> = {
      kind: "plan",
      steps: event.payload.steps,
      currentStepId: event.payload.current_step_id,
      note: event.payload.note,
      revision: event.payload.revision,
    };
    return {
      ...next,
      turnBlocks: event.payload.steps.length
        ? upsertPlanBlock(next.turnBlocks, planBlock)
        : next.turnBlocks.filter((block) => block.kind !== "plan"),
    };
  }

  if (event.type === "ASRPartial" && isTranscriptPayload(event.payload)) {
    return {
      ...next,
      asrPartial: event.payload.text,
    };
  }

  if (event.type === "ASRFinal" && isTranscriptPayload(event.payload)) {
    return {
      ...next,
      asrFinal: event.payload.text,
    };
  }

  if (event.type === "VoiceInputStarted" && isVoiceTranscriptPayload(event.payload)) {
    return {
      ...next,
      voiceInputText: event.payload.manual_prefix ?? "",
      voiceInputState: "recording",
      voiceInputRevision: event.payload.revision ?? 0,
      status: "Recording",
      phase: "busy",
    };
  }

  if (event.type === "VoiceTranscriptUpdated" && isVoiceTranscriptPayload(event.payload)) {
    if (event.payload.revision < next.voiceInputRevision) return next;
    return {
      ...next,
      voiceInputText: event.payload.text,
      voiceInputState: event.payload.is_final ? "stopping" : "recording",
      voiceInputRevision: event.payload.revision,
      status: event.payload.is_final ? "Finalizing transcript" : "Recording",
      phase: "busy",
    };
  }

  if (event.type === "VoiceInputStopping") {
    return { ...next, voiceInputState: "stopping", status: "Finalizing transcript", phase: "busy" };
  }

  if (event.type === "VoiceInputStopped" && isVoiceTranscriptPayload(event.payload)) {
    return {
      ...next,
      voiceInputText: event.payload.text,
      voiceInputState: "stopped",
      voiceInputRevision: event.payload.revision,
      status: event.payload.reason === "max_duration" ? "Recording limit reached. Review and send." : "Review and send",
      phase: "ready",
    };
  }

  if (event.type === "VoiceInputFailed" && isVoiceTranscriptPayload(event.payload)) {
    return {
      ...next,
      voiceInputText: event.payload.text,
      voiceInputState: "failed",
      voiceInputRevision: event.payload.revision ?? next.voiceInputRevision,
      status: event.payload.error ?? "Voice input failed",
      phase: "error",
    };
  }

  if (event.type === "LLMDelta" && isLLMDeltaPayload(event.payload)) {
    return {
      ...next,
      assistantText: `${next.assistantText}${event.payload.text}`,
      turnBlocks: appendTextBlock(next.turnBlocks, "text", event.payload.text),
    };
  }

  if (event.type === "LLMThoughtDelta" && isLLMDeltaPayload(event.payload)) {
    return {
      ...next,
      thoughtText: `${next.thoughtText}${event.payload.text}`,
      turnBlocks: appendTextBlock(next.turnBlocks, "thought", event.payload.text),
    };
  }

  if (event.type === "AssistantMessageCommitted") {
    const fileChanges = parseFileChangesBlocks(event.payload);
    if (fileChanges.length > 0) {
      return { ...next, turnBlocks: [...next.turnBlocks, ...fileChanges] };
    }
  }

  if (event.type === "LLMRetryStatus" && isLLMRetryStatusPayload(event.payload)) {
    const turnBlocks = event.payload.reset_output
      ? next.turnBlocks.filter((block) => block.kind === "retry")
      : next.turnBlocks;
    return {
      ...next,
      assistantText: event.payload.reset_output ? "" : next.assistantText,
      thoughtText: event.payload.reset_output ? "" : next.thoughtText,
      toolActivities: event.payload.reset_output ? [] : next.toolActivities,
      turnBlocks: [
        ...turnBlocks,
        {
          kind: "retry",
          attempt: event.payload.attempt,
          maxAttempts: event.payload.max_attempts,
          message: event.payload.message,
        },
      ],
    };
  }

  if (event.type === "ToolCall" && isToolCallPayload(event.payload)) {
    const activity = { ...event.payload, status: "pending" as const };
    return { ...next, toolActivities: upsertTool(next.toolActivities, activity), turnBlocks: appendToolBlock(next.turnBlocks, activity) };
  }
  if (event.type === "ToolApprovalRequested" && isToolApprovalPayload(event.payload)) {
    const activity = { ...event.payload, status: "awaiting_approval" as const };
    return { ...next, toolActivities: upsertTool(next.toolActivities, activity), turnBlocks: updateToolBlock(next.turnBlocks, activity) };
  }
  if (event.type === "ToolResult" && isToolResultPayload(event.payload)) {
    const activity: ToolActivity = { id: event.payload.id, name: event.payload.name, status: (event.payload.is_error ? "failed" : "completed") as "failed" | "completed", result: clampToolResult(event.payload) };
    if (event.payload.arguments !== undefined) {
      activity.arguments = event.payload.arguments;
    }
    return { ...next, toolActivities: upsertTool(next.toolActivities, activity), turnBlocks: updateToolBlock(next.turnBlocks, activity) };
  }

  if (event.type === "TTSChunk" && event.payload !== null && event.payload !== undefined && isTTSChunkPayload(event.payload)) {
    return {
      ...next,
      ttsState: `Speaking chunk ${event.payload.sequence}`,
    };
  }

  if (event.type === "TurnCompleted") {
    return {
      ...next,
      status: "Turn completed",
      phase: "ready",
      ttsState: "Idle",
      turnDurationMs: durationSince(next.turnStartedAt),
    };
  }

  if (event.type === "TurnCanceled") {
    return {
      ...next,
      status: "Turn canceled",
      phase: "ready",
      ttsState: "Canceled",
      turnDurationMs: durationSince(next.turnStartedAt),
    };
  }

  if (event.type === "TurnFailed") {
    return {
      ...next,
      status: isTurnFailedPayload(event.payload)
        ? event.payload.user_message
        : "Turn failed",
      phase: "error",
      ttsState: "Failed",
      turnDurationMs: durationSince(next.turnStartedAt),
    };
  }

  return next;
}

function errorFromEvent(event: RealtimeEvent): AgentError | undefined {
  const payload = event.payload && typeof event.payload === "object" ? event.payload as unknown as Record<string, unknown> : {};
  let message = "";
  let source = "";
  if (event.type === "TurnFailed") {
    source = "Agent 失败";
    message = typeof payload.user_message === "string" ? payload.user_message : "Turn failed";
  } else return undefined;
  const detail = [payload.stage, payload.provider_code, payload.trace_id].filter((item) => typeof item === "string" && item).join(" · ");
  return { id: event.id, message, source, createdAt: event.created_at, turnId: event.turn_id, detail: detail || undefined };
}

function durationSince(startedAt?: number) {
  return startedAt ? Math.max(0, Date.now() - startedAt) : undefined;
}

function isTranscriptPayload(payload: unknown): payload is TranscriptPayload {
  return Boolean(
    payload &&
      typeof payload === "object" &&
      "text" in payload &&
      typeof payload.text === "string",
  );
}

function isLLMDeltaPayload(payload: unknown): payload is LLMDeltaPayload {
  return isTranscriptPayload(payload);
}

function isLLMRetryStatusPayload(payload: unknown): payload is LLMRetryStatusPayload {
  return Boolean(
    payload &&
      typeof payload === "object" &&
      "attempt" in payload &&
      typeof payload.attempt === "number" &&
      "max_attempts" in payload &&
      typeof payload.max_attempts === "number" &&
      "message" in payload &&
      typeof payload.message === "string",
  );
}

function isToolCallPayload(payload: unknown): payload is ToolCallPayload {
  return Boolean(payload && typeof payload === "object" && "id" in payload && "name" in payload);
}

function isToolApprovalPayload(payload: unknown): payload is ToolApprovalPayload {
  return isToolCallPayload(payload);
}

function isToolResultPayload(payload: unknown): payload is ToolResultPayload {
  return Boolean(isToolCallPayload(payload) && "content" in payload);
}

function parseFileChangesBlocks(payload: unknown): Extract<TurnBlock, { kind: "file_changes" }>[] {
  if (!payload || typeof payload !== "object" || !("blocks" in payload) || !Array.isArray(payload.blocks)) {
    return [];
  }
  return payload.blocks.flatMap((item: unknown) => {
    if (!item || typeof item !== "object") {
      return [];
    }
    const block = item as { kind?: unknown; files?: unknown; additions?: unknown; deletions?: unknown };
    if (block.kind !== "file_changes" || !Array.isArray(block.files)) return [];
    const files = block.files.flatMap((file: unknown) => {
      if (!file || typeof file !== "object") return [];
      const item = file as { path?: unknown; status?: unknown; additions?: unknown; deletions?: unknown; diff?: unknown };
      if (typeof item.path !== "string" || typeof item.diff !== "string") return [];
      return [{
        path: item.path,
        status: typeof item.status === "string" ? item.status : "modified",
        additions: typeof item.additions === "number" ? item.additions : 0,
        deletions: typeof item.deletions === "number" ? item.deletions : 0,
        diff: item.diff,
      }];
    });
    return files.length > 0 ? [{
      kind: "file_changes" as const,
      files,
      additions: typeof block.additions === "number" ? block.additions : files.reduce((sum, file) => sum + file.additions, 0),
      deletions: typeof block.deletions === "number" ? block.deletions : files.reduce((sum, file) => sum + file.deletions, 0),
    }] : [];
  });
}

function upsertTool(current: ToolActivity[], next: ToolActivity) {
  const index = current.findIndex((item) => item.id === next.id);
  if (index < 0) return [...current, next];
  return current.map((item, itemIndex) => itemIndex === index ? { ...item, ...next } : item);
}

function appendTextBlock(blocks: TurnBlock[], kind: "thought" | "text", text: string) {
  const last = blocks[blocks.length - 1];
  if (last?.kind === kind) {
    return [...blocks.slice(0, -1), { ...last, text: last.text + text } as TurnBlock];
  }
  return [...blocks, { kind, text }];
}

function appendToolBlock(blocks: TurnBlock[], activity: ToolActivity) {
  return [...blocks, { kind: "tool" as const, activity }];
}

function updateToolBlock(blocks: TurnBlock[], activity: ToolActivity) {
  const index = blocks.findIndex((block) => block.kind === "tool" && block.activity.id === activity.id);
  if (index < 0) return appendToolBlock(blocks, activity);
  return blocks.map((block, blockIndex) => {
    if (blockIndex !== index || block.kind !== "tool") return block;
    return { kind: "tool" as const, activity: { ...block.activity, ...activity } };
  });
}

function isTTSChunkPayload(payload: unknown): payload is TTSBoundary {
  return Boolean(
    payload &&
      typeof payload === "object" &&
      "sequence" in payload &&
      typeof (payload as { sequence: unknown }).sequence === "number" &&
      "codec" in payload,
  );
}

function isVoiceTranscriptPayload(payload: unknown): payload is {
  voice_session_id: string;
  revision: number;
  text: string;
  is_final?: boolean;
  reason?: string;
  error?: string;
  manual_prefix?: string;
} {
  return Boolean(
    payload && typeof payload === "object"
      && typeof (payload as { voice_session_id?: unknown }).voice_session_id === "string"
      && typeof (payload as { revision?: unknown }).revision === "number"
      && typeof (payload as { text?: unknown }).text === "string",
  );
}

function isContextUsagePayload(payload: unknown): payload is ContextUsagePayload {
  return Boolean(
    payload
      && typeof payload === "object"
      && "total_tokens" in payload
      && typeof payload.total_tokens === "number"
      && "max_context_tokens" in payload
      && typeof payload.max_context_tokens === "number",
  );
}

function isContextCompactionPayload(payload: unknown): payload is ContextCompactionPayload {
  return Boolean(
    payload
      && typeof payload === "object"
      && "status" in payload
      && typeof payload.status === "string"
      && "before_tokens" in payload
      && typeof payload.before_tokens === "number",
  );
}

function isPlanUpdatedPayload(payload: unknown): payload is PlanUpdatedPayload {
  return Boolean(
    payload
      && typeof payload === "object"
      && Array.isArray((payload as { steps?: unknown }).steps)
      && typeof (payload as { revision?: unknown }).revision === "number",
  );
}

function upsertPlanBlock(blocks: TurnBlock[], plan: Extract<TurnBlock, { kind: "plan" }>) {
  const index = blocks.findIndex((block) => block.kind === "plan");
  if (index < 0) return [...blocks, plan];
  return blocks.map((block, blockIndex) => blockIndex === index ? plan : block);
}

// clampToolResult bounds the retained tool output: huge command or file reads
// otherwise accumulate per tool call, get copied into the persistent message
// cache, and keep the DOM nodes for every past output alive. The server keeps
// the authoritative full content; the truncation marker makes the cut visible.
export function clampToolResult(payload: ToolResultPayload): ToolResultPayload {
  if (payload.content.length <= MAX_TOOL_RESULT_CHARS) return payload;
  const omitted = payload.content.length - MAX_TOOL_RESULT_CHARS;
  return {
    ...payload,
    content: `${payload.content.slice(0, MAX_TOOL_RESULT_CHARS)}\n\n…[输出已截断：省略 ${omitted} 字符，完整内容见服务端记录]`,
  };
}

function isTurnFailedPayload(payload: unknown): payload is TurnFailedPayload {
  return Boolean(
    payload &&
      typeof payload === "object" &&
      "user_message" in payload &&
      typeof payload.user_message === "string",
  );
}
