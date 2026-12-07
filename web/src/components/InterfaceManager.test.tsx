import "@testing-library/jest-dom/vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { InterfaceManager } from "./InterfaceManager";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const richInterface = {
  id: "interface-rich",
  name: "资讯看板",
  description: "新闻和媒体",
  version: 1,
  created_at: "2026-11-14T00:00:00Z",
  updated_at: "2026-11-14T00:00:00Z",
  schema: {
    version: 1 as const,
    columns: 12,
    elements: [
      { type: "table", props: { title: "新闻", columns: ["标题", "来源"], rows: [["今天的新闻 [查看原文](https://example.com/news)", "示例"]] } },
      { type: "link", props: { text: "打开首页", url: "https://example.com" } },
      { type: "line_chart", props: { title: "走势", labels: ["一", "二"], values: [1, 2] } },
      { type: "bar_chart", props: { title: "数量", labels: ["A", "B"], values: [3, 4] } },
      { type: "pie_chart", props: { title: "占比", labels: ["完成", "待办"], values: [8, 2] } },
      { type: "audio", props: { title: "音频", src: "https://example.com/audio.mp3" } },
      { type: "video", props: { title: "视频", src: "https://example.com/video.mp4" } },
    ],
  },
};

test("renders links, charts, audio, and video interface elements", async () => {
  const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    if (url.endsWith("/v1/interfaces")) {
      return new Response(JSON.stringify({ items: [richInterface] }), { status: 200, headers: { "Content-Type": "application/json" } });
    }
    if (url.endsWith("/v1/interfaces/interface-rich")) {
      return new Response(JSON.stringify(richInterface), { status: 200, headers: { "Content-Type": "application/json" } });
    }
    if (url.endsWith("/v1/interfaces/interface-rich/automation")) {
      return new Response(JSON.stringify({ prompt: "", recurrence: "once", interval_seconds: 86400, enabled: false, status: "inactive", run_count: 0 }), { status: 200, headers: { "Content-Type": "application/json" } });
    }
    throw new Error(`unexpected request: ${url}`);
  });
  vi.stubGlobal("fetch", fetchMock);

  render(<InterfaceManager accessToken="test-token" />);

  expect(await screen.findByRole("link", { name: "查看原文" })).toHaveAttribute("href", "https://example.com/news");
  expect(screen.getByRole("link", { name: "打开首页" })).toHaveAttribute("target", "_blank");
  expect(screen.getByRole("img", { name: "折线图" })).toBeInTheDocument();
  expect(screen.getByRole("img", { name: "柱状图" })).toBeInTheDocument();
  expect(screen.getByRole("img", { name: "饼图" })).toBeInTheDocument();
  expect(document.querySelector("audio")).toBeInTheDocument();
  expect(document.querySelector("video")).toBeInTheDocument();
});
