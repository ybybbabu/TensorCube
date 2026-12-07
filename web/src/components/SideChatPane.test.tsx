import "@testing-library/jest-dom/vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { SideChatPane } from "./SideChatPane";
import { initialRuntimeState, type RuntimeState } from "../state/runtimeReducer";
import { MODEL_PROVIDERS_STORAGE_KEY, type ModelProviderConfig } from "../client/modelProviderClient";
import type { WorkspaceConversation } from "./ConversationSidebar";

const sideChat: WorkspaceConversation = {
  id: "side-1",
  title: "关于某段代码",
  pinned: false,
  updatedAt: 1,
  toolPermissionMode: "approval",
  serverConversationId: "srv-side-1",
  version: 3,
  modelProviderId: "provider-1",
  modelId: "glm-5.3",
};

const runtime = (patch: Partial<RuntimeState> = {}): RuntimeState => ({ ...initialRuntimeState, ...patch });

beforeEach(() => {
  window.localStorage.clear();
});

afterEach(() => {
  cleanup();
  window.localStorage.clear();
  vi.restoreAllMocks();
});

function paneProps(overrides: Partial<Parameters<typeof SideChatPane>[0]> = {}) {
  return {
    sideChats: [sideChat],
    activeSideChatId: "side-1",
    messages: [],
    runtime: runtime(),
    context: [],
    onSend: vi.fn().mockResolvedValue(true),
    onCancel: vi.fn(),
    onClose: vi.fn(),
    onDelete: vi.fn().mockResolvedValue(undefined),
    ...overrides,
  };
}

test("渲染权限模式控件并把切换交给 onPermissionModeChange", async () => {
  const onPermissionModeChange = vi.fn();
  render(<SideChatPane {...paneProps({ onPermissionModeChange })} />);
  const toggle = await screen.findByRole("button", { name: "Tool permission mode" });
  expect(toggle).toBeInTheDocument();
  fireEvent.click(toggle);
  const fullAccess = await screen.findByRole("menuitemradio", { name: /完全权限/ });
  fireEvent.click(fullAccess);
  expect(onPermissionModeChange).toHaveBeenCalledWith("side-1", "full_access");
});

test("未提供 onPermissionModeChange 时不渲染权限模式控件", () => {
  render(<SideChatPane {...paneProps()} />);
  expect(screen.queryByRole("button", { name: "Tool permission mode" })).not.toBeInTheDocument();
});

test("turn 进行中输入框禁用，防止新消息打断", async () => {
  render(<SideChatPane {...paneProps({ runtime: runtime({ phase: "busy", status: "Processing" }) })} />);
  const textarea = await screen.findByLabelText("Text message");
  expect(textarea).toBeDisabled();
});

test("流式状态无内容时展示状态行", async () => {
  render(<SideChatPane {...paneProps({ runtime: runtime({ phase: "busy", status: "Thinking", turnBlocks: [] }) })} />);
  const pane = screen.getByRole("region", { name: "Side chat" });
  const status = await waitFor(() => {
    const node = pane.querySelector(".side-chat-status");
    expect(node).not.toBeNull();
    return node as HTMLElement;
  });
  expect(status).toHaveTextContent("Thinking");
});

test("模型选择写入 localStorage 并回调 onModelChange", async () => {
  const provider: ModelProviderConfig = {
    id: "provider-1",
    name: "内网",
    protocol: "openai-responses",
    baseUrl: "http://gw/v1",
    apiKey: "k",
    models: [{ id: "glm-5.3" }, { id: "kimi-k3" }],
  };
  window.localStorage.setItem(MODEL_PROVIDERS_STORAGE_KEY, JSON.stringify([provider]));
  const onModelChange = vi.fn();
  render(<SideChatPane {...paneProps({ onModelChange })} />);
  const trigger = await screen.findByRole("button", { name: "Side chat model" });
  fireEvent.click(trigger);
  const option = await screen.findByText("kimi-k3");
  fireEvent.click(option);
  await waitFor(() => expect(onModelChange).toHaveBeenCalledWith("side-1", "provider-1", "kimi-k3", "medium"));
  const stored = JSON.parse(window.localStorage.getItem("models.conversation.side-1") ?? "{}");
  expect(stored).toEqual({ providerId: "provider-1", model: "kimi-k3", reasoningEffort: "medium" });
});
