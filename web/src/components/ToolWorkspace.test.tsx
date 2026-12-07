import "@testing-library/jest-dom/vitest";
import { StrictMode, useState } from "react";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { initialRuntimeState } from "../state/runtimeReducer";
import { AgentResponseBlocks } from "./ConversationPane";
import type { WorkspaceConversation } from "./ConversationSidebar";
import { ToolWorkspace } from "./ToolWorkspace";

vi.mock("@xterm/xterm", () => ({ Terminal: vi.fn() }));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const sideChat: WorkspaceConversation = {
  id: "side-chat-1",
  title: "Existing side chat",
  pinned: false,
  updatedAt: 0,
  messages: [],
};

function WorkspaceWithFileLink({ withSideChat, link = "./index.html" }: { withSideChat: boolean; link?: string }) {
  const [request, setRequest] = useState<{ kind: "files"; path: string; nonce: number }>();
  return <>
    <AgentResponseBlocks blocks={[{ kind: "text", text: `[Open the game](${link})` }]} onOpenToolTab={(kind, path) => {
      if (kind === "files" && path) {
        setRequest((current) => ({ kind, path, nonce: (current?.nonce ?? 0) + 1 }));
      }
    }} />
    <ToolWorkspace
      runtime={initialRuntimeState}
      conversationId="conversation-1"
      accessToken="test-token"
      isOpen
      isCollapsed={false}
      isExpanded={false}
      onClose={vi.fn()}
      onToggleCollapsed={vi.fn()}
      onToggleExpanded={vi.fn()}
      onResizeStart={vi.fn()}
      sideChats={withSideChat ? [sideChat] : []}
      activeSideChatId={withSideChat ? sideChat.id : ""}
      tabRequest={request}
    />
  </>;
}

test.each([
  { withSideChat: false, fallback: "Workspace tools" },
  { withSideChat: true, fallback: "Existing side chat" },
])("重新点击文件链接会激活 Files 并加载预览（关闭后回到 $fallback）", async ({ withSideChat, fallback }) => {
  vi.stubGlobal("fetch", vi.fn(async (url: string) => ({
    ok: true,
    json: async () => url.includes("/files/content?")
      ? { path: "index.html", size: 10, content: "Game preview" }
      : { items: [] },
  })));

  const workspace = () => <StrictMode><WorkspaceWithFileLink withSideChat={withSideChat} /></StrictMode>;
  const view = render(workspace());
  const openFile = () => fireEvent.click(screen.getByRole("link", { name: "Open the game" }));
  const tools = within(screen.getByRole("complementary", { name: "Tools" }));

  openFile();
  const filesTab = tools.getByRole("tab", { name: /^Files / });
  expect(filesTab).toHaveAttribute("aria-selected", "true");
  expect(await tools.findByText("Game preview")).toBeVisible();

  view.rerender(workspace());
  expect(filesTab).toHaveAttribute("aria-selected", "true");

  fireEvent.click(tools.getByRole("button", { name: /^Close Files / }));
  expect(tools.queryByRole("tab", { name: /^Files / })).toBeNull();
  if (withSideChat) {
    expect(tools.getByRole("tab", { name: fallback })).toHaveAttribute("aria-selected", "true");
  } else {
    expect(tools.getByText(fallback)).toBeVisible();
  }
  view.rerender(workspace());
  expect(tools.queryByRole("tab", { name: /^Files / })).toBeNull();

  openFile();
  expect(tools.getByRole("tab", { name: /^Files / })).toHaveAttribute("aria-selected", "true");
  expect(await tools.findByText("Game preview")).toBeVisible();
});

test("预览失败时结束加载，再次点击同一个绝对路径可重试", async () => {
  const path = "/workspace/bubble_sort.py";
  const requestPreview = vi.fn()
    .mockResolvedValueOnce(new Response("File missing", { status: 404 }))
    .mockResolvedValueOnce(Response.json({ path, size: 9, content: "print(1)" }));
  vi.stubGlobal("fetch", vi.fn((url: string) => {
    const parsed = new URL(url);
    if (parsed.pathname.endsWith("/files/content")) return requestPreview(parsed.searchParams.get("path"));
    return Promise.resolve(Response.json({ items: [] }));
  }));
  render(<WorkspaceWithFileLink withSideChat={false} link={path} />);
  const clickLink = () => fireEvent.click(screen.getByRole("link", { name: "Open the game" }));
  clickLink();

  const preview = within(await screen.findByRole("region", { name: "File preview" }));
  expect(await preview.findByRole("alert")).toHaveTextContent("File missing");
  expect(preview.queryByText("Loading preview...")).not.toBeInTheDocument();
  clickLink();
  expect(await preview.findByText(path)).toBeVisible();
  expect(preview.queryByRole("alert")).not.toBeInTheDocument();
  expect(requestPreview.mock.calls).toEqual([[path], [path]]);
});
