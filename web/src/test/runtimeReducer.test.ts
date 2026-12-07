import { expect, test } from "vitest";
import {
  initialRuntimeState,
  runtimeReducer,
} from "../state/runtimeReducer";
import type { RealtimeEvent } from "../client/contracts";

test("ASRPartial updates partial text and records the event", () => {
  const event = makeEvent("ASRPartial", { text: "hel", stability: 0.7 });

  const state = runtimeReducer(initialRuntimeState, { type: "event", event });

  expect(state.asrPartial).toBe("hel");
  expect(state.events).toEqual([event]);
});

test("ASRFinal updates final text and keeps partial text", () => {
  const state = runtimeReducer(
    { ...initialRuntimeState, asrPartial: "hello" },
    { type: "event", event: makeEvent("ASRFinal", { text: "hello there" }) },
  );

  expect(state.asrFinal).toBe("hello there");
  expect(state.asrPartial).toBe("hello");
});

test("LLMDelta appends assistant text", () => {
  const first = runtimeReducer(initialRuntimeState, {
    type: "event",
    event: makeEvent("LLMDelta", { text: "Hi" }),
  });

  const second = runtimeReducer(first, {
    type: "event",
    event: makeEvent("LLMDelta", { text: " there" }),
  });

  expect(second.assistantText).toBe("Hi there");
});

test("LLMThoughtDelta appends model thought text separately", () => {
  const state = runtimeReducer(initialRuntimeState, {
    type: "event",
    event: makeEvent("LLMThoughtDelta", { text: "先检查工具。" }),
  });

  expect(state.thoughtText).toBe("先检查工具。");
  expect(state.assistantText).toBe("");
});

test("turn blocks preserve the interleaved thought, tool, and output order", () => {
  let state = runtimeReducer(initialRuntimeState, {
    type: "event",
    event: makeEvent("LLMDelta", { text: "先说一段。" }),
  });
  state = runtimeReducer(state, {
    type: "event",
    event: makeEvent("ToolCall", { id: "tool_1", name: "read_file", arguments: { path: "README.md" } } as never),
  });
  state = runtimeReducer(state, {
    type: "event",
    event: makeEvent("ToolResult", { id: "tool_1", name: "read_file", content: "内容" } as never),
  });
  state = runtimeReducer(state, {
    type: "event",
    event: makeEvent("LLMThoughtDelta", { text: "根据工具结果继续判断。" }),
  });
  state = runtimeReducer(state, {
    type: "event",
    event: makeEvent("LLMDelta", { text: "最后给出结论。" }),
  });

  expect(state.turnBlocks.map((block) => block.kind)).toEqual(["text", "tool", "thought", "text"]);
  expect(state.turnBlocks[1]).toMatchObject({
    kind: "tool",
    activity: { id: "tool_1", status: "completed", arguments: { path: "README.md" } },
  });
});

test("AssistantMessageCommitted appends the generated file changes block", () => {
  const state = runtimeReducer(
    { ...initialRuntimeState, assistantText: "已完成修改。" },
    {
      type: "event",
      event: makeEvent("AssistantMessageCommitted", {
        text: "已完成修改。",
        blocks: [{
          kind: "file_changes",
          additions: 1,
          deletions: 0,
          files: [{
            path: "main.go",
            status: "modified",
            additions: 1,
            deletions: 0,
            diff: "+return nil",
          }],
        }],
      } as never),
    },
  );

  expect(state.turnBlocks).toEqual([{
    kind: "file_changes",
    additions: 1,
    deletions: 0,
    files: [{
      path: "main.go",
      status: "modified",
      additions: 1,
      deletions: 0,
      diff: "+return nil",
    }],
  }]);
});

test("TTSChunk updates speaking state", () => {
  const state = runtimeReducer(initialRuntimeState, {
    type: "event",
    event: makeEvent("TTSChunk", {
      sequence: 3,
      codec: "mp3",
      sample_rate: 16000,
      channels: 1,
    }),
  });

  expect(state.ttsState).toBe("Speaking chunk 3");
});

test("TurnCompleted marks terminal status and preserves last TTS state", () => {
  const state = runtimeReducer(
    { ...initialRuntimeState, status: "Recording", ttsState: "Speaking chunk 1" },
    { type: "event", event: makeEvent("TurnCompleted", null) },
  );

  expect(state.status).toBe("Turn completed");
  expect(state.phase).toBe("ready");
  expect(state.ttsState).toBe("Idle");
});

test("reset_turn prepares a fresh listening turn", () => {
  const state = runtimeReducer(
    {
      ...initialRuntimeState,
      status: "Turn completed",
      events: [makeEvent("TurnCompleted", null)],
      asrPartial: "hel",
      asrFinal: "hello",
      assistantText: "Hi",
      thoughtText: "先分析",
      ttsState: "Speaking chunk 1",
    },
    {
      type: "reset_turn",
      status: "Recording",
      phase: "busy",
      ttsState: "Listening",
    },
  );

  expect(state.status).toBe("Recording");
  expect(state.phase).toBe("busy");
  expect(state.events).toEqual([]);
  expect(state.asrPartial).toBe("");
  expect(state.asrFinal).toBe("");
  expect(state.assistantText).toBe("");
  expect(state.thoughtText).toBe("");
  expect(state.ttsState).toBe("Listening");
});

test("status action can update TTS state with status", () => {
  const state = runtimeReducer(initialRuntimeState, {
    type: "status",
    status: "Processing audio",
    phase: "busy",
    ttsState: "Processing",
  });

  expect(state.status).toBe("Processing audio");
  expect(state.phase).toBe("busy");
  expect(state.ttsState).toBe("Processing");
});

test("TurnFailed exposes an error phase", () => {
  const state = runtimeReducer(initialRuntimeState, {
    type: "event",
    event: makeEvent("TurnFailed", {
      stage: "llm",
      retryable: true,
      user_message: "Provider unavailable",
      trace_id: "trace_failure",
    }),
  });

  expect(state.status).toBe("Provider unavailable");
  expect(state.phase).toBe("error");
});

test("reset_session clears all runtime state", () => {
  const state = runtimeReducer(
    {
      ...initialRuntimeState,
      status: "Turn completed",
      conversationId: "conv_1",
      events: [makeEvent("TurnCompleted", null)],
      assistantText: "Private response",
    },
    { type: "reset_session" },
  );

  expect(state).toEqual(initialRuntimeState);
});

function makeEvent(
  type: RealtimeEvent["type"],
  payload: RealtimeEvent["payload"],
): RealtimeEvent {
  return {
    id: `evt_${type}`,
    type,
    conversation_id: "conv_1",
    turn_id: "turn_1",
    created_at: "2026-06-20T00:00:00Z",
    payload,
  } as RealtimeEvent;
}

test("keeps backend error history across turns and deduplicates replayed events", () => {
  const failure = makeEvent("TurnFailed", { stage: "llm", user_message: "provider unavailable", trace_id: "trace-1", retryable: false });
  let state = runtimeReducer(initialRuntimeState, { type: "event", event: failure });
  state = runtimeReducer(state, { type: "event", event: failure });
  expect(state.errors).toHaveLength(1);
  state = runtimeReducer(state, { type: "reset_turn", phase: "busy" });
  expect(state.errors?.[0]).toMatchObject({ message: "provider unavailable", detail: "llm · trace-1" });
  state = runtimeReducer(state, { type: "status", phase: "error", status: "network disconnected" });
  expect(state.errors).toHaveLength(2);
  expect(runtimeReducer(state, { type: "reset_session" }).errors).toBeUndefined();
});

test("keeps recoverable tool and retry failures out of the fatal error list", () => {
  let state = initialRuntimeState;
  const events = [
    { ...makeEvent("LLMRetryStatus", { attempt: 1, max_attempts: 3, message: "rate limited" }), id: "retry" },
    { ...makeEvent("ToolResult", { id: "tool", name: "shell", content: "permission denied", is_error: true } as never), id: "tool" },
    { ...makeEvent("ContextCompactionFailed", { reason: "summary failed" } as never), id: "compact" },
    { ...makeEvent("TurnCompleted", null), id: "done" },
  ];
  for (const event of events) state = runtimeReducer(state, { type: "event", event });
  expect(state.errors).toBeUndefined();
  expect(state.toolActivities[0]).toMatchObject({ id: "tool", status: "failed" });
  expect(state.phase).toBe("ready");
});

// ---------------------------------------------------------------------------
// Memory bounds: a long session must not grow the client heap without limit.
// ---------------------------------------------------------------------------

test("事件窗口有上限：超过 MAX_RUNTIME_EVENTS 时只保留最新事件", () => {
  let state = initialRuntimeState;
  const total = 450;
  for (let index = 0; index < total; index += 1) {
    const event = { ...makeEvent("LLMDelta", { text: `chunk-${index}` }), id: `evt_delta_${index}` };
    state = runtimeReducer(state, { type: "event", event });
  }
  expect(state.events.length).toBe(400);
  // The newest events are kept; the oldest fall out of the window.
  expect(state.events[0].id).toBe("evt_delta_449");
  expect(state.assistantText).toContain("chunk-449");
});

test("错误窗口有上限：连续失败轮次不会让 errors 无限增长", () => {
  let state = initialRuntimeState;
  for (let index = 0; index < 30; index += 1) {
    const event = { ...makeEvent("TurnFailed", { stage: "llm", user_message: `failure-${index}`, trace_id: `trace-${index}`, retryable: false }), id: `evt_fail_${index}` };
    state = runtimeReducer(state, { type: "event", event });
  }
  expect((state.errors ?? []).length).toBe(20);
  expect(state.errors?.[0]?.message).toBe("failure-29");
});

test("超长工具结果被截断并带省略标记", () => {
  const huge = "x".repeat(64 * 1024);
  const state = runtimeReducer(initialRuntimeState, {
    type: "event",
    event: makeEvent("ToolResult", { id: "tool_big", name: "run_shell", content: huge } as never),
  });
  const activity = state.toolActivities.find((item) => item.id === "tool_big");
  expect(activity).toBeDefined();
  const content = (activity as { result?: { content: string } }).result?.content ?? "";
  expect(content.length).toBeLessThan(huge.length);
  expect(content).toContain("输出已截断");
  // The turn block shares the same clamped payload.
  const block = state.turnBlocks.find((item) => item.kind === "tool") as { activity: { result?: { content: string } } } | undefined;
  expect(block?.activity.result?.content).toBe(content);
});
