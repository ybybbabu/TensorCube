import "@testing-library/jest-dom/vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { fireEvent } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { ConversationPane, FOLLOW_BOTTOM_DISTANCE } from "./ConversationPane";
import type { WorkspaceConversation } from "./ConversationSidebar";
import { initialRuntimeState } from "../state/runtimeReducer";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

const conversation: WorkspaceConversation = {
  id: "conversation-1",
  title: "测试对话",
  pinned: false,
  updatedAt: Date.now(),
  messages: [],
};

function props(text: string) {
  return {
    conversation,
    runtime: {
      ...initialRuntimeState,
      turnBlocks: [{ kind: "thought" as const, text }],
      thoughtText: text,
    },
    connection: { phase: "online" as const, status: "Ready" },
    isSaving: false,
    isRecording: false,
    isTurnActive: true,
    hasTurnHandle: false,
    onOpenConversations: vi.fn(),
    onNewConversation: vi.fn(),
    onOpenTools: vi.fn(),
    toolsCollapsed: false,
    onToggleTools: vi.fn(),
    onStartRecording: vi.fn(),
    onStopRecording: vi.fn(),
    onCancelTurn: vi.fn(),
    permissionMode: "approval" as const,
    onPermissionModeChange: vi.fn(),
    onSendText: vi.fn(async () => true),
    onEditMessage: vi.fn(),
    onCancelEdit: vi.fn(),
    widthMode: "normal" as const,
    onWidthModeChange: vi.fn(),
    onModelChange: vi.fn(),
    onForkMessage: vi.fn(),
    skills: [],
    people: [],
  };
}

test("实时展示处理过程并持续更新 thought block", () => {
  const view = render(<ConversationPane {...props("先检查工具。")} />);

  const thought = screen.getByText("先检查工具。");
  const processing = screen.getByText("思考过程").closest("details");
  expect(thought).toBeInTheDocument();
  expect(processing).toHaveAttribute("open");
  expect(thought).toBeVisible();

  view.rerender(<ConversationPane {...props("先检查工具。然后继续分析。")} />);

  expect(screen.getByText("先检查工具。然后继续分析。")).toBeVisible();
});

test("执行计划移入状态悬浮窗并随流式更新，历史消息也能恢复计划", () => {
  const plan = {
    kind: "plan" as const,
    revision: 1,
    steps: [{ id: "verify", title: "验证修改", status: "in_progress" }],
    currentStepId: "verify",
  };
  const view = render(<ConversationPane {...props("")} runtime={{ ...initialRuntimeState, turnId: "turn-plan", turnBlocks: [plan] }} />);
  expect(view.container.querySelector(".message-stream .agent-plan-block")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Show workspace changes" }));
  expect(screen.getByText("执行计划 0/1")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Expand workspace changes" }));
  expect(screen.getByText("验证修改").closest(".workspace-status-float")).not.toBeNull();
  const completed = { ...plan, revision: 2, steps: [{ ...plan.steps[0], status: "completed" }] };
  view.rerender(<ConversationPane {...props("")} runtime={{ ...initialRuntimeState, turnId: "turn-plan", turnBlocks: [completed] }} />);
  expect(screen.getByText("执行计划 1/1")).toBeVisible();
  view.rerender(<ConversationPane {...props("")} isTurnActive={false} runtime={initialRuntimeState}
    messages={[{ id: "saved-plan", role: "assistant", text: "完成", createdAt: Date.now(), blocks: [completed] }]} />);
  expect(screen.getByText("执行计划 1/1")).toBeVisible();
  expect(view.container.querySelector(".message-stream .agent-plan-block")).toBeNull();
});

test("停止后保留已经收到的部分输出", () => {
  render(<ConversationPane {...props("先检查工具。")} runtime={{
    ...props("先检查工具。").runtime,
    turnId: "turn-canceled",
    assistantText: "已经收到部分回复",
    turnBlocks: [{ kind: "text", text: "已经收到部分回复" }],
    events: [{
      id: "evt-canceled",
      type: "TurnCanceled",
      turn_id: "turn-canceled",
      created_at: new Date().toISOString(),
      payload: { reason: "user" },
    }],
  }} conversation={{ ...conversation, messages: [] }} isTurnActive={false} />);

  expect(screen.getByText("已经收到部分回复")).toBeVisible();
});

test("重连状态和执行中的工具名称标记为进行态", () => {
  render(<ConversationPane {...props("分析中")} runtime={{
    ...props("分析中").runtime,
    turnBlocks: [
      { kind: "tool", activity: { id: "tool-1", name: "read_file", status: "pending" } },
      { kind: "retry", message: "模型服务暂时不可用，正在重新连接", attempt: 1, maxAttempts: 5 },
    ],
  }} />);

  expect(screen.getAllByText("模型服务暂时不可用，正在重新连接 1/5").some((element) => element.classList.contains("activity-shimmer"))).toBe(true);
  expect(screen.getAllByText("read_file").some((element) => element.classList.contains("activity-shimmer"))).toBe(true);
});

test("工具调用整行可展开，run_shell 命令不出现在标题中", () => {
  const view = render(<ConversationPane {...props("")} runtime={{
    ...initialRuntimeState,
    turnBlocks: [{ kind: "tool", activity: {
      id: "shell-1",
      name: "run_shell",
      status: "completed",
      arguments: { command: "printf hello" },
      result: { id: "shell-1", name: "run_shell", content: "hello", is_error: false },
    } }],
  }} />);

  const summary = screen.getByText("执行 run_shell").closest("summary");
  expect(summary).not.toBeNull();
  expect(summary).not.toHaveTextContent("printf hello");
  expect(summary).not.toHaveTextContent("Completed");
  expect(summary?.querySelector(".tool-activity-status")?.getAttribute("data-label")).toBe("Completed");
  expect(summary?.querySelector(".tool-activity-status-icon-completed")).not.toBeNull();
  expect(summary?.querySelector(".tool-activity-chevron")).not.toBeNull();
  expect(view.container.querySelector(".tool-details-toggle")).toBeNull();

  const details = summary?.parentElement;
  expect(details?.querySelector(".copyable-tool-output, .copyable-code-block")).not.toBeNull();
  expect(details?.querySelector("code")?.textContent).toContain("$ printf hello");
  fireEvent.click(summary as HTMLElement);
  expect(details).toHaveAttribute("open");
});

test("实时工具状态缺少 block 时仍显示工具调用", () => {
  render(<ConversationPane {...props("")} runtime={{
    ...initialRuntimeState,
    toolActivities: [{ id: "tool-live-only", name: "read_file", status: "pending", arguments: { path: "config.yaml" } }],
  }} />);

  expect(screen.getByText("读取 config.yaml")).toBeVisible();
});

test("实时响应按时间顺序交错展示思考、step text、tool call 和后续文本", () => {
  render(<ConversationPane {...props("")} runtime={{
    ...initialRuntimeState,
    turnBlocks: [
      { kind: "thought", text: "先分析需求。" },
      { kind: "text", text: "我先读取配置。" },
      { kind: "tool", activity: { id: "tool-ordered", name: "read_file", status: "completed", arguments: { path: "config.yaml" } } },
      { kind: "thought", text: "根据配置继续判断。" },
      { kind: "text", text: "现在给出结论。" },
    ],
  }} />);

  const content = screen.getByText("处理过程").closest("details")?.querySelector(".agent-processing-content");
  expect(content).not.toBeNull();
  const rendered = Array.from(content?.children ?? []).map((element) => element.textContent ?? "");
  expect(rendered.findIndex((text) => text.includes("先分析需求。"))).toBeLessThan(rendered.findIndex((text) => text.includes("我先读取配置。")));
  expect(rendered.findIndex((text) => text.includes("我先读取配置。"))).toBeLessThan(rendered.findIndex((text) => text.includes("读取 config.yaml")));
  expect(rendered.findIndex((text) => text.includes("读取 config.yaml"))).toBeLessThan(rendered.findIndex((text) => text.includes("根据配置继续判断。")));
  expect(rendered.findIndex((text) => text.includes("根据配置继续判断。"))).toBeLessThan(rendered.findIndex((text) => text.includes("现在给出结论。")));
});

test("历史消息默认收起处理过程并展示回复正文", () => {
  const view = render(<ConversationPane {...props("分析中")} conversation={{
    ...conversation,
    messages: [{
      id: "assistant-1",
      role: "assistant",
      text: "已经完成文件检查。",
      createdAt: Date.now(),
      blocks: [
        { kind: "thought", text: "读取工作区并检查相关文件。" },
        { kind: "text", text: "已经完成文件检查。" },
      ],
    }],
  }} isTurnActive={false} />);

  expect(screen.getByText("已经完成文件检查。")).toBeVisible();
  expect(screen.getByText("思考过程").closest("details")).not.toHaveAttribute("open");
  expect(screen.queryByText("最终结果")).not.toBeInTheDocument();
});

test("加粗的工具输入标签不会把后续回复吞进代码块", () => {
  const text = [
    "正在分析图片。",
    "",
    "**Input:**",
    "```json",
    '{"imageSource":"example.png"}',
    "```",
    "*Executing on server...*",
    "**Output:**",
    '**analyze_image_result_summary:** [{"text":"图像描述"}]',
    "                                                看完了，下面是结果。",
    "",
    "## 画面概况",
    "",
    "- 一张室内照片。",
  ].join("\n");
  const view = render(<ConversationPane {...props("")} isTurnActive={false} runtime={initialRuntimeState}
    conversation={{ ...conversation, messages: [{
      id: "assistant-image-analysis",
      role: "assistant",
      text,
      createdAt: Date.now(),
    }] }} />);

  const blocks = view.container.querySelectorAll(".message-markdown pre");
  expect(blocks).toHaveLength(1);
  expect(blocks[0].querySelector("code.language-json")?.textContent?.trim()).toBe('{"imageSource":"example.png"}');
  expect(screen.getByRole("heading", { name: "画面概况", level: 2 })).toBeVisible();
  expect(screen.getByText("一张室内照片。")).toBeVisible();
});

test("工具调用前的 step 文本展示在处理过程，最终文本展示在正文", () => {
  render(<ConversationPane {...props("读取文件。")} conversation={{
    ...conversation,
    messages: [{
      id: "assistant-2",
      role: "assistant",
      text: "已完成检查。",
      createdAt: Date.now(),
      blocks: [
        { kind: "text", text: "我先读取相关文件。" },
        { kind: "tool", activity: { id: "tool-1", name: "read_file", status: "completed", result: { id: "tool-1", name: "read_file", content: "内容", is_error: false } } },
        { kind: "text", text: "已完成检查。" },
      ],
    }],
  }} isTurnActive={false} />);

  const processing = screen.getByText("处理过程").closest("details");
  expect(processing).not.toHaveAttribute("open");
  expect(processing).toHaveTextContent("我先读取相关文件。");
  expect(processing).not.toHaveTextContent("思考过程");
  expect(screen.getByText("已完成检查。")).toBeVisible();
});

test("结构化处理块不完整时仍展示正文和思考摘要", () => {
  render(<ConversationPane {...props("")} conversation={{
    ...conversation,
    messages: [{
      id: "assistant-fallback",
      role: "assistant",
      text: "来自消息正文的回复。",
      thought: "来自消息元数据的思考摘要。",
      createdAt: Date.now(),
      blocks: [{ kind: "tool", activity: { id: "tool-fallback", name: "read_file", status: "completed" } }],
    }],
  }} isTurnActive={false} />);

  expect(screen.getByText("来自消息正文的回复。")).toBeVisible();
  expect(screen.getByText("思考过程").closest("details")).not.toHaveAttribute("open");
  expect(screen.getByText("来自消息元数据的思考摘要。")).toBeInTheDocument();
});

test("悬停输入框上下文圆环即显示上下文信息面板，圆环本身不显示百分比", () => {
  const view = render(<ConversationPane {...props("分析中")} runtime={{
    ...props("分析中").runtime,
    contextUsage: {
      system_prompt_tokens: 120,
      history_tokens: 240,
      tools_mcp_tokens: 80,
      skill_tokens: 40,
      current_prompt_tokens: 20,
      total_tokens: 500,
      max_context_tokens: 1000,
      usage_ratio: 0.5,
      estimated: true,
    },
    contextCompaction: {
      status: "completed",
      before_tokens: 900,
      after_tokens: 500,
      removed_messages: 4,
      reason: "history reached the context threshold",
    },
  }} />);

  const trigger = screen.getByRole("button", { name: /Context usage \d+ percent/ });
  expect(screen.queryByRole("region", { name: "Context usage information" })).not.toBeInTheDocument();
  // The ring is the only thing shown: no percentage text next to it. Its arc
  // length must match the ratio the button announces.
  expect(trigger).toHaveTextContent("");
  // The label rounds to whole percent, so allow for up to half a percent.
  const label = /Context usage (\d+) percent/.exec(trigger.getAttribute("aria-label") ?? "")?.[1];
  const arc = trigger.querySelector<SVGCircleElement>(".context-usage-ring-value");
  expect(label).not.toBeUndefined();
  expect(arc).not.toBeNull();
  const percent = Number(label);
  const arcOffset = parseFloat(arc?.style.strokeDashoffset ?? "");
  const arcLength = parseFloat(arc?.style.strokeDasharray ?? "");
  const circumference = 2 * Math.PI * 8;
  expect((1 - arcOffset / arcLength) * 100).toBeCloseTo(percent, 0);
  expect(arcLength).toBeCloseTo(circumference, 5);
  fireEvent.mouseEnter(trigger);
  expect(screen.getByRole("region", { name: "Context usage information" })).toBeVisible();
  expect(screen.getByText("系统提示词")).toBeVisible();
  expect(screen.getByText("已压缩 4 条历史消息，节省 400 tokens")).toBeVisible();
});

test("离开底部足够远时显示回到底部按钮，点击后回到最新消息并隐藏", () => {
  const view = render(<ConversationPane {...props("")} isTurnActive={false} />);
  const stream = view.container.querySelector(".message-stream") as HTMLDivElement;
  Object.defineProperty(stream, "scrollHeight", { configurable: true, value: 1000 });
  Object.defineProperty(stream, "clientHeight", { configurable: true, value: 400 });
  // At the bottom there is nothing to go back to.
  expect(screen.queryByRole("button", { name: "Scroll to latest message" })).not.toBeInTheDocument();

  // 1000 - 400 = 600px of content; the furthest the view can be from the bottom.
  expect(600).toBeGreaterThan(FOLLOW_BOTTOM_DISTANCE);
  stream.scrollTop = 0;
  fireEvent.scroll(stream);
  const button = screen.getByRole("button", { name: "Scroll to latest message" });
  expect(button).toHaveAttribute("title", "回到底部");

  fireEvent.click(button);
  expect(stream.scrollTop).toBe(600);
  expect(screen.queryByRole("button", { name: "Scroll to latest message" })).not.toBeInTheDocument();
});

test("停在底部附近（触发距离以内）不显示回到底部按钮", () => {
  const view = render(<ConversationPane {...props("")} isTurnActive={false} />);
  const stream = view.container.querySelector(".message-stream") as HTMLDivElement;
  Object.defineProperty(stream, "scrollHeight", { configurable: true, value: 1000 });
  Object.defineProperty(stream, "clientHeight", { configurable: true, value: 400 });
  // Just inside the range that still counts as "at the bottom".
  stream.scrollTop = 600 - FOLLOW_BOTTOM_DISTANCE + 1;
  fireEvent.scroll(stream);
  expect(screen.queryByRole("button", { name: "Scroll to latest message" })).not.toBeInTheDocument();
  // One pixel further and the button appears.
  stream.scrollTop = 600 - FOLLOW_BOTTOM_DISTANCE;
  fireEvent.scroll(stream);
  expect(screen.getByRole("button", { name: "Scroll to latest message" })).toBeInTheDocument();
});

test("不滚动、只展开处理过程时，回到底部按钮自动出现", async () => {
  // Growth below the view fires no scroll event. The stream listens for the
  // toggle of a processing block and re-checks where the view is.
  const stored: WorkspaceConversation = {
    ...conversation,
    messages: [
      { id: "m1", turnId: "t1", role: "user" as const, text: "看看这个", createdAt: 1 },
      { id: "m2", turnId: "t1", role: "assistant" as const, text: "结论。", thought: "想了一想", createdAt: 2 },
    ],
  };
  const view = render(<ConversationPane {...props("")} conversation={stored} isTurnActive={false} />);
  const stream = view.container.querySelector(".message-stream") as HTMLDivElement;
  // The content is taller than the view only once the block is expanded; jsdom
  // has no layout, so its height is modelled here.
  let expanded = false;
  Object.defineProperty(stream, "scrollHeight", { configurable: true, get: () => (expanded ? 1000 : 400) });
  Object.defineProperty(stream, "clientHeight", { configurable: true, value: 400 });
  stream.scrollTop = 0;
  fireEvent.scroll(stream);
  expect(screen.queryByRole("button", { name: "Scroll to latest message" })).not.toBeInTheDocument();

  const details = screen.getByText("思考过程").closest("details") as HTMLDetailsElement;
  expanded = true;
  details.open = true;
  // Only the native toggle event: no scroll is dispatched.
  await waitFor(() => expect(screen.getByRole("button", { name: "Scroll to latest message" })).toBeInTheDocument());

  // Collapsing it again brings the content back within the view, and the button goes away.
  expanded = false;
  details.open = false;
  await waitFor(() => expect(screen.queryByRole("button", { name: "Scroll to latest message" })).not.toBeInTheDocument());
});

test("发送消息开始新的一轮时回到消息流底部并恢复跟随", () => {
  const view = render(<ConversationPane {...props("")} isTurnActive={false} />)
  const stream = view.container.querySelector(".message-stream") as HTMLDivElement;
  Object.defineProperty(stream, "scrollHeight", { configurable: true, value: 1000 });
  Object.defineProperty(stream, "clientHeight", { configurable: true, value: 400 });

  // The user has scrolled back into the history, so the view is not at the bottom.
  stream.scrollTop = 0;
  fireEvent.scroll(stream);
  expect(screen.getByRole("button", { name: "Scroll to latest message" })).toBeInTheDocument();

  // Sending a message starts a turn: the view jumps to the newest message.
  view.rerender(<ConversationPane {...props("")} isTurnActive={true} />);
  expect(stream.scrollTop).toBe(600);
  // Following has resumed, so the way back is no longer offered.
  expect(screen.queryByRole("button", { name: "Scroll to latest message" })).not.toBeInTheDocument();

  // Scrolling back again during the turn stops following, as it should. 1000 of
  // content less the 400 view leaves 600 to scroll; go further than the range
  // that still counts as being at the bottom.
  stream.scrollTop = 600 - FOLLOW_BOTTOM_DISTANCE - 40;
  fireEvent.scroll(stream);
  expect(stream.scrollTop).toBe(600 - FOLLOW_BOTTOM_DISTANCE - 40);
  expect(screen.getByRole("button", { name: "Scroll to latest message" })).toBeInTheDocument();
});

test("切换对话时直接定位到消息流底部", () => {
  const firstConversation = {
    ...conversation,
    messages: [{ id: "first", role: "assistant" as const, text: "第一条对话", createdAt: Date.now() }],
  };
  const secondConversation = {
    ...conversation,
    id: "conversation-2",
    messages: [{ id: "second", role: "assistant" as const, text: "第二条对话", createdAt: Date.now() }],
  };
  const view = render(<ConversationPane {...props("")} conversation={firstConversation} isTurnActive={false} />);
  const stream = view.container.querySelector(".message-stream") as HTMLDivElement;
  Object.defineProperty(stream, "scrollHeight", { configurable: true, value: 1000 });
  Object.defineProperty(stream, "clientHeight", { configurable: true, value: 400 });

  view.rerender(<ConversationPane {...props("")} conversation={secondConversation} isTurnActive={false} />);

  expect(stream.scrollTop).toBe(600);
});

test("历史消息加载完成前不渲染缓存消息", () => {
  const view = render(<ConversationPane {...props("")} conversation={{
    ...conversation,
    messages: [{ id: "cached", role: "assistant" as const, text: "缓存内容", createdAt: Date.now() }],
  }} historyLoaded={false} isTurnActive={false} />);

  expect(screen.queryByText("缓存内容")).not.toBeInTheDocument();
  expect(screen.getByText("正在加载对话")).toBeVisible();

  view.rerender(<ConversationPane {...props("")} conversation={{
    ...conversation,
    messages: [{ id: "cached", role: "assistant" as const, text: "缓存内容", createdAt: Date.now() }],
  }} historyLoaded isTurnActive={false} />);

  expect(screen.getByText("缓存内容")).toBeVisible();
});

test("最后一条用户消息在原位置切换为精简编辑框", async () => {
  const onSubmitEdit = vi.fn(async () => true);
  const view = render(<ConversationPane {...props("")} conversation={{
    ...conversation,
    messages: [
      { id: "user-1", role: "user" as const, text: "第一条", createdAt: Date.now() },
      { id: "user-2", role: "user" as const, text: "最后一条", createdAt: Date.now() },
    ],
  }} isTurnActive={false} onSubmitEdit={onSubmitEdit} />);

  expect(screen.getAllByRole("button", { name: "Edit and resend message" })).toHaveLength(1);
  fireEvent.click(screen.getByRole("button", { name: "Edit and resend message" }));
  view.rerender(<ConversationPane {...props("")} conversation={{
    ...conversation,
    messages: [
      { id: "user-1", role: "user" as const, text: "第一条", createdAt: Date.now() },
      { id: "user-2", role: "user" as const, text: "最后一条", createdAt: Date.now() },
    ],
  }} isTurnActive={false} editingMessage={{ id: "user-2", text: "最后一条" }} onSubmitEdit={onSubmitEdit} />);

  const editor = screen.getByRole("textbox", { name: "Edit message" });
  expect(editor).toHaveValue("最后一条");
  expect(screen.getByRole("button", { name: "取消" })).toBeVisible();
  expect(screen.getByRole("button", { name: "发送" })).toBeVisible();
  expect(screen.queryByRole("button", { name: "Add files and images" })).toBeInTheDocument();

  fireEvent.change(editor, { target: { value: "修改后的内容" } });
  fireEvent.click(screen.getByRole("button", { name: "发送" }));
  expect(onSubmitEdit).toHaveBeenCalledWith("user-2", "修改后的内容");

  view.unmount();
});

test("消息用时按天小时分钟秒动态格式化", () => {
  render(<ConversationPane {...props("")} isTurnActive={false} runtime={initialRuntimeState}
    conversation={{ ...conversation, messages: [{
      id: "duration",
      role: "assistant",
      text: "完成",
      createdAt: Date.now(),
      durationMs: (((1 * 24 + 1) * 60 + 1) * 60 + 1) * 1000,
    }] }} />);

  expect(screen.getByText("用时 1天1小时1分钟1秒")).toBeInTheDocument();
});

test("用户消息展示已引用的划选内容", () => {
  render(<ConversationPane {...props("")} isTurnActive={false} runtime={initialRuntimeState}
    conversation={{ ...conversation, messages: [{
      id: "referenced",
      role: "user",
      text: "请分析",
      createdAt: Date.now(),
      references: [{ id: "ref-1", source: "file", path: "report.md", text: "这是划选的内容" }],
    }] }} />);

  expect(screen.getByText("引用内容")).toBeInTheDocument();
  expect(screen.getByText("这是划选的内容")).toBeInTheDocument();
});
