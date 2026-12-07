import { render, cleanup, fireEvent, waitFor } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { useRef, useState } from "react";
import { useVirtualRows } from "./useVirtualRows";

// Regression for the "messages pile on top of each other" bug: measured
// heights landed in a ref, but the offsets memo never recomputed because no
// state changed after measurement. Rows kept their estimate-based absolute
// tops while real content was taller, so neighbors overlapped.
//
// jsdom reports 0 for every getBoundingClientRect, so the harness simulates
// the browser's measurement by calling the hook's measure() with a fake
// element whose bounding rect reflects the configured row height.

function fakeElement(height: number) {
  return {
    getBoundingClientRect: () => ({ height, top: 0, bottom: height, left: 0, right: 0, width: 100, x: 0, y: 0, toJSON: () => ({}) }),
  } as unknown as HTMLElement;
}

function Harness({ items, realHeights }: { items: { id: string }[]; realHeights: Record<string, number> }) {
  const viewportRef = useRef<HTMLDivElement>(null);
  const [measured, setMeasured] = useState(false);
  const rows = useVirtualRows(items, viewportRef, 40, 2);

  // The browser delivers heights after first layout; simulate that landing.
  const report = () => {
    for (const item of rows.visible) {
      rows.measure(item.id, fakeElement(realHeights[item.id] ?? 40));
    }
    setMeasured(true);
  };

  return <div>
    <div ref={viewportRef} className="viewport" style={{ height: 200, overflow: "auto" }} onScroll={rows.onScroll}>
      <div className="virtual-rows" style={{ height: rows.totalHeight }} data-testid="rows">
        {rows.visible.map((item) => <div
          key={item.id}
          style={rows.itemStyle(item.id)}
          data-testid={`row-${item.id}`}
        >{item.id}</div>)}
      </div>
    </div>
    <button type="button" onClick={report}>{measured ? "measured" : "report"}</button>
    <span data-testid="total">{rows.totalHeight}</span>
  </div>;
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

test("测高落地后 offsets 重算，行位置不再重叠", async () => {
  const items = Array.from({ length: 20 }, (_, index) => ({ id: `m${index}` }));
  const heights = Object.fromEntries(items.map((item) => [item.id, 100]));
  const view = render(<Harness items={items} realHeights={heights} />);
  const total = view.getByTestId("total");

  // First paint uses estimates: 20 * 40.
  expect(Number(total.textContent)).toBe(800);

  // Measurements arrive (100px per row): the hook must recompute so the
  // spacer grows. Before the fix this stayed at 800 forever and rows overlapped.
  fireEvent.click(view.getByRole("button", { name: "report" }));
  await waitFor(() => expect(Number(total.textContent)).toBeGreaterThan(800), { timeout: 2000 });
});

test("虚拟窗口只挂载可视行", () => {
  const items = Array.from({ length: 100 }, (_, index) => ({ id: `m${index}` }));
  const view = render(<Harness items={items} realHeights={{}} />);
  const mounted = view.getAllByTestId(/^row-m\d+$/);
  // Viewport 200px + overscan of 2 rows on each side at the top of the list.
  expect(mounted.length).toBeLessThan(20);
  expect(mounted.length).toBeGreaterThan(0);
});

test("滚动改变挂载窗口", async () => {
  const items = Array.from({ length: 100 }, (_, index) => ({ id: `m${index}` }));
  const view = render(<Harness items={items} realHeights={{}} />);
  const viewport = view.container.querySelector(".viewport") as HTMLDivElement;
  const before = view.getAllByTestId(/^row-m\d+$/).map((node) => node.dataset.testid);

  viewport.scrollTop = 1600;
  fireEvent.scroll(viewport);

  await waitFor(() => {
    const after = view.getAllByTestId(/^row-m\d+$/).map((node) => node.dataset.testid);
    expect(after).not.toEqual(before);
    // Deep in the list, not the first rows.
    expect(after).toContain("row-m40");
  });
});
