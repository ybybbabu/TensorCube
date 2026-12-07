import { expect, test } from "vitest";
import { groupStoredMessages, mergeMessages, normalizeLegacySkillPrompt, resolveRevisionMessage } from "./messageHistory";
import type { ChatMessage } from "../components/ConversationSidebar";

const local: ChatMessage = { id: "user-local", role: "user", text: "hello", createdAt: 1 };
const stored: ChatMessage = { ...local, id: "message-server", serverMessageId: "message-server", turnId: "turn-1" };

test("restores the original request from legacy expanded skill messages", () => {
  const expanded = "## Active Agent Skills (MANDATORY)\n\n## Skill: publish-test-release\n\n发布流程说明。\n\n## Original user request\n$publish-test-release 先只发玩具项目";
  expect(normalizeLegacySkillPrompt(expanded)).toBe("$publish-test-release 先只发玩具项目");
  expect(normalizeLegacySkillPrompt("普通用户输入")).toBe("普通用户输入");
});

test("reconciles optimistic IDs and keeps the editing identity stable", () => {
  const messages = mergeMessages([local], [stored]);
  expect(messages).toEqual([{ ...stored, id: local.id }]);
  expect(resolveRevisionMessage(messages[0], [stored])).toBe("message-server");
});

test("preserves repeated user text from different turns and resolves attachment prompts by turn", () => {
  const second = { ...stored, id: "second", serverMessageId: "second", turnId: "turn-2", createdAt: 2 };
  const messages = mergeMessages([stored], [second]);
  expect(messages).toHaveLength(2);
  expect(resolveRevisionMessage({ ...local, turnId: "turn-2" }, [stored, { ...second, text: "hello\nattachment" }])).toBe("second");
  expect(() => resolveRevisionMessage(stored, messages)).toThrow("已发生变化");
});

test("binds an optimistic repeated message to the latest durable occurrence", () => {
  const optimistic: ChatMessage = { id: "optimistic", role: "user", text: "same", createdAt: 3 };
  const first: ChatMessage = { id: "server-1", serverMessageId: "server-1", turnId: "turn-1", role: "user", text: "same", createdAt: 1 };
  const latest: ChatMessage = { id: "server-2", serverMessageId: "server-2", turnId: "turn-2", role: "user", text: "same", createdAt: 3 };
  const merged = mergeMessages([optimistic], [first, latest]);

  expect(merged.find((message) => message.id === "optimistic")).toMatchObject({
    serverMessageId: "server-2",
    turnId: "turn-2",
  });
  expect(resolveRevisionMessage(merged.find((message) => message.id === "optimistic")!, [first, latest])).toBe("server-2");
});

test("does not revise a different last message when optimistic history has not synchronized", () => {
  expect(resolveRevisionMessage(local, [stored])).toBe("message-server");
  // A turn id that matches no stored row falls back to text; with a different
  // text the match must still fail.
  expect(() => resolveRevisionMessage({ ...local, turnId: "missing", text: "different" }, [stored])).toThrow();
  expect(() => resolveRevisionMessage(local, [])).toThrow();
});

const user: ChatMessage = { id: "user-1", serverMessageId: "user-1", turnId: "turn-1", kind: "user", role: "user", text: "检查项目", createdAt: 1 };
const stepOne: ChatMessage = { id: "step-1", serverMessageId: "step-1", turnId: "turn-1", kind: "assistant_step", stepId: "turn-1:step:1", stepIndex: 1, role: "assistant", text: "先读取配置", createdAt: 2, stepToolCalls: ["call-1"] };
const tool: ChatMessage = { id: "tool-1", serverMessageId: "tool-1", turnId: "turn-1", kind: "tool_call", stepId: "call-1", role: "assistant", text: "配置内容", createdAt: 3, toolActivities: [{ id: "call-1", name: "read_file", arguments: { path: "config.json" }, status: "completed" }] };
const stepTwo: ChatMessage = { id: "step-2", serverMessageId: "step-2", turnId: "turn-1", kind: "assistant_step", stepId: "turn-1:step:2", stepIndex: 2, role: "assistant", text: "检查完成", createdAt: 4, thought: "已拿到配置" };

test("groups the steps and tool calls of one turn into a single assistant message", () => {
  const grouped = groupStoredMessages([user, stepOne, tool, stepTwo]);
  expect(grouped).toHaveLength(2);
  expect(grouped[0]).toEqual(user);
  expect(grouped[1]).toMatchObject({ id: "step-1", serverMessageId: "step-1", turnId: "turn-1", role: "assistant", text: "检查完成", thought: "已拿到配置" });
  expect(grouped[1]).not.toHaveProperty("kind");
  expect(grouped[1]).not.toHaveProperty("stepId");
  expect(grouped[1].blocks).toEqual([
    { kind: "text", text: "先读取配置" },
    { kind: "tool", activity: tool.toolActivities![0] },
    { kind: "thought", text: "已拿到配置" },
    { kind: "text", text: "检查完成" },
  ]);
  expect(grouped[1].toolActivities).toEqual(tool.toolActivities);
});

// The shape a turn had while checkpoints and snapshots each opened a step:
// the streamed row repeats as the snapshot row that carries the tool calls.
test("drops the streamed duplicate of a step that the snapshot repeated", () => {
  const streamed: ChatMessage = { id: "step-1", serverMessageId: "step-1", turnId: "turn-1", kind: "assistant_step", stepId: "turn-1:step:1", stepIndex: 1, role: "assistant", text: "我先确认两件事", createdAt: 2, thought: "需要先看看" };
  const snapshot: ChatMessage = { ...streamed, id: "step-2", serverMessageId: "step-2", stepId: "turn-1:step:2", stepIndex: 4, createdAt: 3, stepToolCalls: ["call-1"] };
  const grouped = groupStoredMessages([user, streamed, snapshot, tool]);

  expect(grouped).toHaveLength(2);
  // The snapshot row is the authoritative one, so it names the turn.
  expect(grouped[1]).toMatchObject({ id: "step-2", serverMessageId: "step-2" });
  expect(grouped[1].blocks).toEqual([
    { kind: "thought", text: "需要先看看" },
    { kind: "text", text: "我先确认两件事" },
    { kind: "tool", activity: tool.toolActivities![0] },
  ]);
});

// The last step of such a turn had the whole turn's text written over it.
test("keeps only its own words from a step that repeats the whole turn", () => {
  const first: ChatMessage = { ...stepOne, text: "我先确认两件事" };
  const second: ChatMessage = { ...stepTwo, text: "环境中没有可用的工具", thought: undefined, stepToolCalls: ["call-2"] };
  const last: ChatMessage = { id: "step-3", serverMessageId: "step-3", turnId: "turn-1", kind: "assistant_step", stepId: "turn-1:step:3", stepIndex: 5, role: "assistant", text: "我先确认两件事环境中没有可用的工具已创建工作台", createdAt: 5 };
  const grouped = groupStoredMessages([user, first, tool, second, last]);

  expect(grouped[1].text).toBe("已创建工作台");
  expect((grouped[1].blocks ?? []).filter((block) => block.kind === "text")).toEqual([
    { kind: "text", text: "我先确认两件事" },
    { kind: "text", text: "环境中没有可用的工具" },
    { kind: "text", text: "已创建工作台" },
  ]);
});

// The overwritten step also carried a verbatim copy of an earlier step's thinking.
test("drops the copied thinking from a step that repeats the whole turn", () => {
  const first: ChatMessage = { ...stepOne, text: "先看当前时间", thought: "需要先确定迭代窗口" };
  const second: ChatMessage = { ...stepTwo, text: "验证 RawResults", thought: undefined, stepToolCalls: ["call-2"] };
  const last: ChatMessage = { id: "step-3", serverMessageId: "step-3", turnId: "turn-1", kind: "assistant_step", stepId: "turn-1:step:3", stepIndex: 3, role: "assistant", text: "先看当前时间验证 RawResults关键发现", thought: "需要先确定迭代窗口", createdAt: 5, stepToolCalls: ["call-3"] };
  const grouped = groupStoredMessages([user, first, tool, second, last]);

  const thoughts = (grouped[1].blocks ?? []).filter((block) => block.kind === "thought");
  expect(thoughts).toEqual([{ kind: "thought", text: "需要先确定迭代窗口" }]);
  expect((grouped[1].blocks ?? []).filter((block) => block.kind === "text")).toEqual([
    { kind: "text", text: "先看当前时间" },
    { kind: "text", text: "验证 RawResults" },
    { kind: "text", text: "关键发现" },
  ]);
});

// The final step's thinking was the earlier steps' thinking joined with newlines.
test("keeps only its own thinking from a step that repeats every earlier thought", () => {
  const a = "先看看工作项。";
  const b = "拿到了，接下来读评论。";
  const own = "数据结构清楚了，可以开始查日志。";
  const first: ChatMessage = { ...stepOne, text: "甲", thought: a };
  const second: ChatMessage = { ...stepTwo, text: "乙", thought: b, stepToolCalls: ["call-2"] };
  const last: ChatMessage = { id: "step-3", serverMessageId: "step-3", turnId: "turn-1", kind: "assistant_step", stepId: "turn-1:step:3", stepIndex: 3, role: "assistant", text: "最终回复", thought: `${a}\n${b}\n${own}`, createdAt: 5 };
  const grouped = groupStoredMessages([user, first, tool, second, last]);

  expect((grouped[1].blocks ?? []).filter((block) => block.kind === "thought")).toEqual([
    { kind: "thought", text: a },
    { kind: "thought", text: b },
    { kind: "thought", text: own },
  ]);
  expect(grouped[1].text).toBe("最终回复");
});

test("keeps thinking that is not a copy on a step that is not overwritten", () => {
  const first: ChatMessage = { ...stepOne, text: "甲", thought: "想法一" };
  const second: ChatMessage = { ...stepTwo, text: "乙", thought: "想法二", stepToolCalls: ["call-2"] };
  const third: ChatMessage = { id: "step-3", serverMessageId: "step-3", turnId: "turn-1", kind: "assistant_step", stepId: "turn-1:step:3", stepIndex: 3, role: "assistant", text: "甲乙丙", thought: "想法三", createdAt: 5 };
  const grouped = groupStoredMessages([user, first, second, third]);
  expect((grouped[1].blocks ?? []).filter((block) => block.kind === "thought")).toEqual([
    { kind: "thought", text: "想法一" },
    { kind: "thought", text: "想法二" },
    { kind: "thought", text: "想法三" },
  ]);
});

test("does not strip a step that merely repeats the only step before it", () => {
  const first: ChatMessage = { ...stepOne, text: "好的" };
  const second: ChatMessage = { ...stepTwo, text: "好的", thought: undefined };
  const grouped = groupStoredMessages([user, first, second]);
  expect((grouped[1].blocks ?? []).filter((block) => block.kind === "text")).toHaveLength(2);
});

// A checkpoint cuts the streamed row off mid-thought: no text yet, and a
// shorter prefix of the thinking the snapshot row completes.
test("drops a text-less streamed row whose thinking the next step completes", () => {
  const streamed: ChatMessage = { id: "step-1", serverMessageId: "step-1", turnId: "turn-1", kind: "assistant_step", stepId: "turn-1:step:1", stepIndex: 1, role: "assistant", text: "", createdAt: 2, thought: "The user wants me to look at the requirement. I have a" };
  const snapshot: ChatMessage = { ...streamed, id: "step-2", serverMessageId: "step-2", stepId: "turn-1:step:2", stepIndex: 2, createdAt: 3, thought: "The user wants me to look at the requirement. I have a skill for this, so load it first.", text: "我先读取相关 Skill 说明", stepToolCalls: ["call-1"] };
  const grouped = groupStoredMessages([user, streamed, snapshot, tool]);

  expect(grouped).toHaveLength(2);
  expect(grouped[1]).toMatchObject({ id: "step-2" });
  expect(grouped[1].blocks).toEqual([
    { kind: "thought", text: "The user wants me to look at the requirement. I have a skill for this, so load it first." },
    { kind: "text", text: "我先读取相关 Skill 说明" },
    { kind: "tool", activity: tool.toolActivities![0] },
  ]);
});

test("keeps a step whose thinking merely starts like the step before it", () => {
  // Two real thoughts can share an opening; neither completes the other.
  const first: ChatMessage = { ...stepOne, text: "甲", thought: "先看看情况，然后决定。" };
  const second: ChatMessage = { ...stepTwo, text: "乙", thought: "先看看情况，不对，换个思路。", stepToolCalls: ["call-2"] };
  const grouped = groupStoredMessages([user, first, second]);
  expect((grouped[1].blocks ?? []).filter((block) => block.kind === "thought")).toHaveLength(2);
});

test("keeps a repeated text when the earlier step issued tool calls", () => {
  // Two genuine steps that happen to say the same thing must both survive.
  const first: ChatMessage = { ...stepOne, text: "好的" };
  const second: ChatMessage = { ...stepTwo, text: "好的", thought: undefined, stepToolCalls: ["call-2"] };
  const grouped = groupStoredMessages([user, first, tool, second]);
  expect(grouped[1].blocks).toEqual([
    { kind: "text", text: "好的" },
    { kind: "tool", activity: tool.toolActivities![0] },
    { kind: "text", text: "好的" },
  ]);
});

test("keeps assistant turns of different turns separate and in order", () => {
  const nextUser: ChatMessage = { ...user, id: "user-2", serverMessageId: "user-2", turnId: "turn-2", text: "再来一次", createdAt: 5 };
  const nextStep: ChatMessage = { ...stepOne, id: "step-3", serverMessageId: "step-3", turnId: "turn-2", stepId: "turn-2:step:1", text: "好的", createdAt: 6 };
  expect(groupStoredMessages([user, stepOne, nextUser, nextStep]).map((item) => item.id)).toEqual(["user-1", "step-1", "user-2", "step-3"]);
});

test("replaces a live-streamed assistant message with the durable rows of the same turn", () => {
  const live: ChatMessage = { id: "assistant-local", turnId: "turn-1", role: "assistant", text: "检查完成", createdAt: 4, blocks: [{ kind: "text", text: "检查完成" }] };
  const merged = mergeMessages([user, live], groupStoredMessages([user, stepOne, tool, stepTwo]));
  expect(merged).toHaveLength(2);
  expect(merged[1]).toMatchObject({ id: "assistant-local", serverMessageId: "step-1", turnId: "turn-1", text: "检查完成" });
  expect(merged[1].blocks).toHaveLength(4);
});

test("does not collapse raw step rows that belong to different steps", () => {
  const merged = mergeMessages([], [user, stepOne, tool, stepTwo]);
  expect(merged).toHaveLength(4);
  expect(merged.map((item) => item.id)).toEqual(["user-1", "step-1", "tool-1", "step-2"]);
  const updated = { ...tool, text: "新的结果" };
  expect(mergeMessages(merged, [updated])).toHaveLength(4);
  expect(mergeMessages(merged, [updated])[2].text).toBe("新的结果");
});

// The turn a user edits may have failed before any assistant output: the
// frontend holds an optimistic message whose turnId is a client id, while the
// server stored the message under its own turn id. Editing that message must
// still resolve to the stored row.
test("resolves an optimistic message whose turn id only exists locally", () => {
  const optimistic: ChatMessage = { id: "local-1", turnId: "turn-42", role: "user", text: "原文", createdAt: 1 };
  const storedRow: ChatMessage = { id: "server-1", serverMessageId: "server-1", turnId: "id_real_turn", kind: "user", role: "user", text: "原文", createdAt: 2 };
  expect(resolveRevisionMessage(optimistic, [storedRow])).toBe("server-1");
});

// A turn id that DOES exist in the stored rows must keep strict matching.
test("a known turn id still requires the same turn", () => {
  const edited: ChatMessage = { id: "local-1", turnId: "id_real_turn", role: "user", text: "原文", createdAt: 1 };
  const other: ChatMessage = { id: "server-2", serverMessageId: "server-2", turnId: "id_other_turn", kind: "user", role: "user", text: "别的", createdAt: 2 };
  expect(() => resolveRevisionMessage(edited, [other])).toThrow("尚未同步");
});

// A tool result row can be stored after the model's later steps: a tool that
// finishes while the final answer streams lands after the terminal step in row
// order. It must still be attached to the step that issued the call.
test("attaches a late tool row to the step that issued the call", () => {
  const callId = "call_late";
  const issuer: ChatMessage = { id: "step-9", serverMessageId: "step-9", turnId: "turn-1", kind: "assistant_step", stepId: "turn-1:step:9", stepIndex: 9, role: "assistant", text: "查一下评论", createdAt: 2, stepToolCalls: [callId] };
  const terminal: ChatMessage = { id: "step-10", serverMessageId: "step-10", turnId: "turn-1", kind: "assistant_step", stepId: "turn-1:step:10", stepIndex: 10, role: "assistant", text: "结论。", createdAt: 3 };
  const lateTool: ChatMessage = { id: "tool-late", serverMessageId: "tool-late", turnId: "turn-1", kind: "tool_call", stepId: callId, role: "assistant", text: "评论内容", createdAt: 4, toolActivities: [{ id: callId, name: "list_change_request_comments", arguments: {}, status: "completed" }] };

  const grouped = groupStoredMessages([user, issuer, terminal, lateTool]);
  // [user, one assistant turn]: the late tool joins the turn that issued it
  // instead of opening a phantom group after the answer.
  expect(grouped).toHaveLength(2);
  expect(grouped[1].role).toBe("assistant");
  expect(grouped[1].text).toBe("结论。");
  expect((grouped[1].blocks ?? []).some((block) => block.kind === "tool" && block.activity.id === callId)).toBe(true);
  // And it splices in at the issuing step, so the reply stays the LAST block:
  // the message must not end with a tool.
  const kinds = (grouped[1].blocks ?? []).map((block) => block.kind);
  expect(kinds).toEqual(["text", "tool", "text"]);
});

// When no step issued the call (orphan result), the row keeps its own place.
test("keeps an orphan tool row where it is", () => {
  const orphan: ChatMessage = { id: "tool-x", serverMessageId: "tool-x", turnId: "turn-1", kind: "tool_call", stepId: "call_unknown", role: "assistant", text: "结果", createdAt: 4, toolActivities: [{ id: "call_unknown", name: "run_shell", arguments: {}, status: "completed" }] };
  const terminal: ChatMessage = { id: "step-1", serverMessageId: "step-1", turnId: "turn-1", kind: "assistant_step", stepId: "turn-1:step:1", stepIndex: 1, role: "assistant", text: "答", createdAt: 3 };
  const grouped = groupStoredMessages([user, terminal, orphan]);
  // No step declared this call, so the row cannot be attached by id and stays
  // merged into the same turn after the answer (the previous-group branch).
  expect(grouped).toHaveLength(2);
  expect(grouped[1].text).toBe("答");
  expect((grouped[1].blocks ?? []).some((block) => block.kind === "tool" && block.activity.id === "call_unknown")).toBe(true);
});
