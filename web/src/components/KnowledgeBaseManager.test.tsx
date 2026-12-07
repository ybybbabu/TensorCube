import "@testing-library/jest-dom/vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { KnowledgeBaseManager } from "./KnowledgeBaseManager";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

test("默认折叠各级目录，展开后可以打开文件，切换知识库会重置展开状态", async () => {
  const file = (path: string, is_dir = false) => ({ path, is_dir, name: path.split("/").at(-1), size: 16 });
  const fetch = vi.fn(async (url: string) => {
    const path = new URL(url).pathname;
    if (path.endsWith("/tree")) {
      return Response.json({ items: [file("guides", true), file("guides/install", true), file("guides/install/start.md"), file("README.md")] });
    }
    if (path.endsWith("/file")) return Response.json({ content: "# Start here" });
    return Response.json({ items: [
      { id: "first", name: "文档一", root_path: "/docs/first" },
      { id: "second", name: "文档二", root_path: "/docs/second" },
    ] });
  });
  vi.stubGlobal("fetch", fetch);
  render(<KnowledgeBaseManager accessToken="test-token" />);

  const tree = within(await screen.findByRole("navigation", { name: "知识库文件目录" }));
  const guides = await tree.findByRole("button", { name: "guides" });
  expect(guides).toHaveAttribute("aria-expanded", "false");
  expect(tree.getByRole("button", { name: /README\.md/ })).toBeVisible();
  expect(tree.queryByRole("button", { name: "install" })).not.toBeInTheDocument();
  fireEvent.click(guides);

  const install = tree.getByRole("button", { name: "install" });
  expect(install).toHaveAttribute("aria-expanded", "false");
  expect(tree.queryByRole("button", { name: /start\.md/ })).not.toBeInTheDocument();
  fireEvent.click(install);
  fireEvent.click(tree.getByRole("button", { name: /start\.md/ }));
  expect(await screen.findByDisplayValue("# Start here")).toBeVisible();
  expect(fetch).toHaveBeenCalledWith(expect.stringContaining("/first/file?path=guides%2Finstall%2Fstart.md"), expect.anything());

  fireEvent.click(guides);
  expect(tree.queryByRole("button", { name: /start\.md/ })).not.toBeInTheDocument();
  expect(screen.getByDisplayValue("# Start here")).toBeVisible();
  fireEvent.click(guides);
  expect(tree.getByRole("button", { name: /start\.md/ })).toBeVisible();

  fireEvent.click(screen.getByRole("button", { name: "打开知识库 文档二" }));
  expect(await tree.findByRole("button", { name: "guides" })).toHaveAttribute("aria-expanded", "false");
  expect(screen.queryByDisplayValue("# Start here")).not.toBeInTheDocument();
});

test("在新建弹窗中选中目录后回填路径", async () => {
  vi.stubGlobal("fetch", vi.fn(async (url: string) => Response.json(url.includes("/filesystem/directories")
    ? { current: "/fixtures", parent: "/", items: [{ name: "docs", path: "/fixtures/docs", is_dir: true }] }
    : { items: [] },
  )));
  render(<KnowledgeBaseManager accessToken="test-token" />);

  fireEvent.click(screen.getByRole("button", { name: "新建知识库" }));
  const form = within(screen.getByRole("dialog", { name: "新建知识库" }));
  expect(form.getByRole("button", { name: "保存" })).toBeDisabled();
  fireEvent.click(form.getByRole("button", { name: "知识库目录" }));

  const browser = within(screen.getByRole("dialog", { name: "Select 知识库目录" }));
  fireEvent.click(await browser.findByRole("button", { name: "Select docs" }));
  expect(screen.queryByRole("dialog", { name: "Select 知识库目录" })).not.toBeInTheDocument();
  expect(form.getByText("/fixtures/docs")).toBeVisible();
  expect(form.getByRole("button", { name: "保存" })).toBeEnabled();
});
