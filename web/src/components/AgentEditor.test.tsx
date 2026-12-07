import "@testing-library/jest-dom/vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { useState } from "react";
import type { DraftAgentConfig } from "../client/contracts";
import { AgentEditor } from "./AgentEditor";

afterEach(cleanup);

test("默认保护敏感路径，三种范围可切换且保存完整配置", () => {
  const saved = vi.fn();
  function Settings() {
    const [draft, setDraft] = useState<DraftAgentConfig>({ name: "Agent", voice: "", temperature: 0, systemPrompt: "" });
    return <AgentEditor draft={draft} agent={null} status="" isSaving={false}
      onDraftChange={setDraft} onSave={(event) => { event.preventDefault(); saved(draft); }} />;
  }
  render(<Settings />);
  expect(screen.getByLabelText("沙箱文件权限")).toHaveValue("workspace");
  expect(screen.getByRole("checkbox", { name: "保护敏感路径" })).toBeChecked();
  fireEvent.change(screen.getByLabelText("沙箱文件权限"), { target: { value: "custom" } });
  fireEvent.click(screen.getByRole("button", { name: "添加目录" }));
  fireEvent.click(screen.getByRole("button", { name: "添加目录" }));
  expect(screen.getAllByRole("button", { name: /允许写入目录/ })).toHaveLength(2);
  fireEvent.click(screen.getByRole("button", { name: "移除目录 1" }));
  expect(screen.getAllByRole("button", { name: /允许写入目录/ })).toHaveLength(1);
  fireEvent.change(screen.getByLabelText("沙箱文件权限"), { target: { value: "all" } });
  expect(screen.queryByRole("button", { name: "添加目录" })).toBeNull();
  fireEvent.click(screen.getByRole("checkbox", { name: "保护敏感路径" }));
  fireEvent.click(screen.getByRole("button", { name: "Save" }));
  expect(saved).toHaveBeenCalledWith(expect.objectContaining({ fileAccess: { mode: "all", allow_sensitive: true, directories: [""] } }));
});
