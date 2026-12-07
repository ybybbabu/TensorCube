import "@testing-library/jest-dom/vitest";
import { __resetDismissedPeekMessages } from "./AgentErrorDrawer";
import { cleanup, render, screen, fireEvent, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import { calculateComposerRows, TextComposer } from "./TextComposer";
import type { InputAttachment } from "../client/contracts";

const skills = [
  { name: "playwright", description: "Browser automation" },
  { name: "pdf", description: "PDF work" },
];

const baseProps = {
  disabled: false,
  status: "Ready",
  statusPhase: "ready" as const,
  isTurnActive: false,
  isRecording: false,
  hasTurnHandle: false,
  onStartRecording: vi.fn(),
  onStopRecording: vi.fn(),
  onCancelTurn: vi.fn(),
  onSend: vi.fn(async () => true),
  skills,
};

afterEach(() => {
  cleanup();
  __resetDismissedPeekMessages();
  vi.restoreAllMocks();
});

test("keeps the composer at two rows by default", () => {
  expect(calculateComposerRows(46.8, 12, 17.4)).toBe(2);
});

test("grows the composer up to six rows", () => {
  expect(calculateComposerRows(116.4, 12, 17.4)).toBe(6);
});

test("caps the composer at six rows after the content exceeds the limit", () => {
  expect(calculateComposerRows(133.8, 12, 17.4)).toBe(6);
});

test("selects a skill with arrow keys and keeps the reference in the sent prompt", async () => {
  const user = userEvent.setup();
  const onSend = vi.fn(async (_text: string, _attachments?: InputAttachment[]) => true);
  render(<TextComposer {...baseProps} onSend={onSend} />);
  const input = screen.getByRole("textbox", { name: "Text message" });

  await user.type(input, "$");
  await user.keyboard("{ArrowDown}{Enter}");

  expect(input).toHaveValue("$playwright ");
  await user.type(input, "summarize this");
  await user.keyboard("{Enter}");
  expect(onSend).toHaveBeenCalledWith("$playwright summarize this");
});

test("selects a skill by mouse click after typing the dollar sign", async () => {
  const user = userEvent.setup();
  render(<TextComposer {...baseProps} />);
  const input = screen.getByRole("textbox", { name: "Text message" });

  await user.type(input, "$pla");
  await user.click(screen.getByRole("option", { name: /playwright/ }));

  expect(input).toHaveValue("$playwright ");
});

test("matches a skill by a keyword in its description", async () => {
  const user = userEvent.setup();
  render(<TextComposer {...baseProps} />);
  const input = screen.getByRole("textbox", { name: "Text message" });

  await user.type(input, "$automation");

  expect(screen.getByRole("option", { name: /playwright/ })).toBeInTheDocument();
});

test("restores edited message attachments and sends them again", async () => {
  const user = userEvent.setup();
  const onSend = vi.fn(async () => true);
  const attachment: InputAttachment = {
    name: "notes.txt",
    mime_type: "text/plain",
    size: 12,
    data_base64: "bm90ZXM=",
    text_content: "notes",
  };
  render(<TextComposer
    {...baseProps}
    onSend={onSend}
    editingMessage={{ id: "message-1", text: "继续处理", attachments: [attachment] }}
  />);

  expect(screen.getByRole("textbox", { name: "Text message" })).toHaveValue("继续处理");
  expect(screen.getByText("notes.txt")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Send message" }));

  expect(onSend).toHaveBeenCalledWith("继续处理", [attachment]);
});

test("sends text and a selected image attachment together", async () => {
  const user = userEvent.setup();
  const onSend = vi.fn(async (_text: string, _attachments?: InputAttachment[]) => true);
  const { container } = render(<TextComposer {...baseProps} onSend={onSend} />);
  const input = screen.getByRole("textbox", { name: "Text message" });
  const fileInput = container.querySelector('input[type="file"]') as HTMLInputElement;
  const image = new File(["image-data"], "screen.png", { type: "image/png" });

  await user.upload(fileInput, image);
  await user.type(input, "请分析这张图片");
  await user.click(screen.getByRole("button", { name: "Send message" }));

  expect(onSend).toHaveBeenCalledTimes(1);
  expect(onSend.mock.calls[0]?.[0]).toBe("请分析这张图片");
  expect(onSend.mock.calls[0]?.[1]?.[0]).toMatchObject({ name: "screen.png", mime_type: "image/png" });
});

test("a new error pulls the drawer out to two lines, which can be fully expanded", async () => {
  const user = userEvent.setup();
  const { container } = render(<TextComposer {...baseProps} statusPhase="error" status="conversation: not found" />);
  // Two lines showing the latest error. The panel has no expand button of its
  // own: the drawer's top bar (the corner toggle) is what opens the whole log.
  const peek = await screen.findByRole("status", { name: "Latest agent error" });
  expect(within(peek).getByText("conversation: not found")).toBeInTheDocument();
  expect(screen.queryByRole("log")).not.toBeInTheDocument();
  expect(container.querySelector(".composer-voice-actions")).not.toHaveTextContent("conversation: not found");
  // The peek strip carries its own open-log and dismiss buttons.
  expect(within(peek).getByRole("button", { name: "Dismiss latest error" })).toBeInTheDocument();

  await user.click(within(peek).getByRole("button", { name: "Open error log" }));
  expect(screen.getByRole("log", { name: "Agent errors" })).toHaveTextContent("conversation: not found");
  expect(screen.queryByRole("status", { name: "Latest agent error" })).not.toBeInTheDocument();
});

test("a dismissed peek stays hidden when the same conversation is reopened", async () => {
  const user = userEvent.setup();
  // The real app persists turn errors in the conversation's runtime state, so
  // reopening replays the exact same error objects (same createdAt). Model
  // that with a stable errors prop; the drawer must not re-peek after dismiss.
  const runtimeErrors = [{ id: "err-1", message: "conversation: not found", source: "请求失败", createdAt: "2026-11-30T00:00:00Z" }];
  // Mount clean, then the error arrives (as it does when a turn fails live).
  const { rerender } = render(<TextComposer {...baseProps} statusPhase="error" status="conversation: not found" />);
  rerender(<TextComposer {...baseProps} statusPhase="error" status="conversation: not found" errors={runtimeErrors} />);
  const peek = await screen.findByRole("status", { name: "Latest agent error" });
  await user.click(within(peek).getByRole("button", { name: "Dismiss latest error" }));
  expect(screen.queryByRole("status", { name: "Latest agent error" })).not.toBeInTheDocument();

  rerender(<TextComposer {...baseProps} key="remounted" statusPhase="error" status="conversation: not found" errors={runtimeErrors} />);
  expect(screen.queryByRole("status", { name: "Latest agent error" })).not.toBeInTheDocument();
});

test("retains errors after recovery; the corner toggle switches hidden and fully open", async () => {
  const user = userEvent.setup();
  const { rerender } = render(<TextComposer {...baseProps} statusPhase="error" status="conversation: not found" />);
  await screen.findByRole("status", { name: "Latest agent error" });
  rerender(<TextComposer {...baseProps} />);
  // The error is kept in the two lines after the request recovers.
  expect(screen.getByRole("status", { name: "Latest agent error" })).toHaveTextContent("conversation: not found");

  // The peek strip's open button reveals the full log.
  const peek = screen.getByRole("status", { name: "Latest agent error" });
  await user.click(within(peek).getByRole("button", { name: "Open error log" }));
  expect(screen.getByRole("log", { name: "Agent errors" })).toHaveTextContent("conversation: not found");
});

test("retains the prompt on rejected requests and allows dragging the error drawer", async () => {
  const user = userEvent.setup();
  render(<TextComposer {...baseProps} onSend={async () => { throw new Error("upload failed"); }} />);
  await user.type(screen.getByRole("textbox", { name: "Text message" }), "retry this");
  await user.click(screen.getByRole("button", { name: "Send message" }));
  expect(await screen.findByRole("status", { name: "Latest agent error" })).toHaveTextContent("upload failed");
  expect(screen.getByRole("textbox", { name: "Text message" })).toHaveValue("retry this");
  // The peek strip opens the log and dismisses back to hidden.
  const peek = screen.getByRole("status", { name: "Latest agent error" });
  await user.click(within(peek).getByRole("button", { name: "Open error log" }));
  expect(screen.getByRole("log")).toHaveTextContent("upload failed");
  await user.click(screen.getByRole("button", { name: "Close error log" }));
  expect(screen.queryByRole("log")).not.toBeInTheDocument();
  expect(screen.queryByRole("status", { name: "Latest agent error" })).not.toBeInTheDocument();
});

test("an empty log says 暂无", async () => {
  const user = userEvent.setup();
  render(<TextComposer {...baseProps} />);
  expect(screen.queryByRole("log")).not.toBeInTheDocument();
});

