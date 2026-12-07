import { fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, test, vi } from "vitest";
import { translateDocument } from "../i18n";
import { PermissionModeSelector } from "./PermissionModeSelector";

afterEach(() => {
  document.body.innerHTML = "";
});

describe("PermissionModeSelector", () => {
  test("opens a descriptive menu and changes the permission mode", () => {
    const onChange = vi.fn();
    const view = render(<PermissionModeSelector value="approval" onChange={onChange} />);

    const trigger = screen.getByRole("button", { name: "Tool permission mode" });
    expect(trigger.getAttribute("data-mode")).toBe("approval");
    fireEvent.click(trigger);
    expect(screen.getByText("执行工具前请求确认")).toBeTruthy();
    const fullAccess = screen.getByRole("menuitemradio", { name: /完全权限/ });
    expect(fullAccess.getAttribute("data-mode")).toBe("full_access");
    expect(within(fullAccess).getByText("Agent 无需审批即可运行命令、修改或删除文件，可能造成数据丢失。")).toBeTruthy();

    translateDocument("en");
    expect(within(fullAccess).getByText("The agent can run commands, modify files, or delete files without approval. This may cause data loss.")).toBeTruthy();
    fireEvent.click(fullAccess);

    expect(onChange).toHaveBeenCalledWith("full_access");
    view.rerender(<PermissionModeSelector value="full_access" onChange={onChange} />);
    expect(trigger.getAttribute("data-mode")).toBe("full_access");
  });
});
