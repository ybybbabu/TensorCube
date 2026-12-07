import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, expect, test, vi } from "vitest";
import { MCPManager } from "./MCPManager";

test("renders a stdio MCP server whose saved configuration omits args", () => {
  render(
    <MCPManager
      servers={[{ name: "group_center_agent", command: "/usr/local/bin/group-center-mcp" }]}
      onMCPServersChange={vi.fn(async () => undefined)}
    />,
  );

  expect(screen.getByText("group_center_agent")).toBeTruthy();
  expect(screen.getByText("/usr/local/bin/group-center-mcp")).toBeTruthy();
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

test("locks MCP controls while configuration is being saved", () => {
  const { container } = render(
    <MCPManager
      isValidating
      servers={[{ name: "yunxiao", command: "npx" }]}
      onMCPServersChange={vi.fn(async () => undefined)}
    />,
  );

  const page = within(container);
  expect((page.getByRole("button", { name: "Add MCP server" }) as HTMLButtonElement).disabled).toBe(true);
  expect((page.getByRole("switch", { name: "Disable yunxiao" }) as HTMLButtonElement).disabled).toBe(true);
});

test("shows each server's status and failure reason without blocking edits", async () => {
  vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({
    items: [
      { index: 0, name: "playwright", state: "unavailable", reason: "Sandbox network is disabled." },
      { index: 1, name: "files", state: "ready" },
      { index: 2, name: "catalog", state: "starting" },
    ],
  }))));
  render(<MCPManager accessToken="fixture" servers={[
    { name: "playwright", command: "npx" },
    { name: "files", command: "files" },
    { name: "catalog", command: "catalog" },
    { name: "disabled", command: "disabled", enabled: false },
  ]} onMCPServersChange={vi.fn(async () => undefined)} />);
  expect(await screen.findByText("Sandbox network is disabled.")).toBeTruthy();
  expect(screen.getByText("不可用")).toBeTruthy();
  expect(screen.getByText("可用")).toBeTruthy();
  expect(screen.getByText("启动中")).toBeTruthy();
  expect(screen.getByText("已停用")).toBeTruthy();
  expect((screen.getByRole("button", { name: "Edit playwright" }) as HTMLButtonElement).disabled).toBe(false);
});

test("loads status once per visit and refreshes only on demand", async () => {
  vi.useFakeTimers();
  const fetchStatus = vi.fn(async () => new Response(JSON.stringify({
    items: [{ index: 0, name: "files", state: "ready" }],
  })));
  vi.stubGlobal("fetch", fetchStatus);
  const props = {
    accessToken: "fixture",
    servers: [{ name: "files", command: "files" }],
    onMCPServersChange: vi.fn(async () => undefined),
  };
  const page = (visible = true, isValidating = false) => <StrictMode>
    {visible && <MCPManager {...props} servers={[...props.servers]} isValidating={isValidating} />}
  </StrictMode>;
  const { rerender } = render(page());
  await act(async () => {});
  expect(fetchStatus).toHaveBeenCalledTimes(1);
  expect(screen.getByText("可用")).toBeTruthy();

  rerender(page(true, true));
  rerender(page());
  await act(async () => { await vi.advanceTimersByTimeAsync(10_000); });
  expect(fetchStatus).toHaveBeenCalledTimes(1);

  await act(async () => fireEvent.click(screen.getByRole("button", { name: "刷新 MCP 状态" })));
  expect(fetchStatus).toHaveBeenCalledTimes(2);
  rerender(page(false));
  rerender(page());
  await act(async () => {});
  expect(fetchStatus).toHaveBeenCalledTimes(3);
});
