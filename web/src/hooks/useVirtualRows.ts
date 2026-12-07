import { useCallback, useEffect, useMemo, useRef, useState } from "react";

/**
 * Windowed rendering for a vertical list of measured items.
 *
 * Items render once inside their wrappers; a ResizeObserver records each real
 * height keyed by item id, and the layout positions everything with absolute
 * offsets. Only items intersecting the viewport (plus overscan on both sides)
 * stay mounted; everything else collapses to empty space, so DOM node count
 * stays constant no matter how long the conversation grows.
 *
 * The estimated fallback (rowEstimate) is refined as measurements arrive, so
 * the scrollbar stays approximately correct for never-seen items.
 */
export function useVirtualRows<T extends { id: string }>(items: T[], viewportRef: React.RefObject<HTMLElement | null>, rowEstimate = 140, overscan = 4) {
  const heights = useRef(new Map<string, number>());
  const average = useRef(rowEstimate);
  const [scrollTop, setScrollTop] = useState(0);
  const [viewportHeight, setViewportHeight] = useState(600);
  // Bumped whenever a measurement lands, so the offsets below are recomputed
  // with real heights instead of staying on the initial estimates.
  const [measureVersion, setMeasureVersion] = useState(0);

  const offsets = useMemo(() => {
    let top = 0;
    const tops = new Map<string, number>();
    for (const item of items) {
      tops.set(item.id, top);
      top += heights.current.get(item.id) ?? average.current;
    }
    return { tops, total: top };
    // measureVersion is the re-render trigger after heights change.
  }, [items, measureVersion]);

  const measure = useCallback((id: string, element: HTMLElement | null) => {
    if (!element) {
      heights.current.delete(id);
      return;
    }
    const height = element.getBoundingClientRect().height;
    const previous = heights.current.get(id);
    if (height > 0 && previous !== height) {
      heights.current.set(id, height);
      // Exponential smoothing keeps the estimate for unseen rows honest.
      average.current = average.current * 0.9 + height * 0.1;
      setMeasureVersion((version) => version + 1);
    }
  }, []);

  const onScroll = useCallback(() => {
    const viewport = viewportRef.current;
    if (viewport) setScrollTop(viewport.scrollTop);
  }, [viewportRef]);

  useEffect(() => {
    const viewport = viewportRef.current;
    if (!viewport) return;
    setViewportHeight(viewport.clientHeight || 600);
    setScrollTop(viewport.scrollTop);
    // jsdom has no ResizeObserver; fall back to polling nothing (tests drive
    // scroll positions directly).
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(() => {
      setViewportHeight(viewport.clientHeight || 600);
    });
    observer.observe(viewport);
    return () => observer.disconnect();
  }, [viewportRef]);

  // Rows above the viewport gaining real height shift content downward while
  // the browser keeps scrollTop, which reads as a jump. Anchor the first
  // visible row: keep it under the same viewport position by compensating
  // scrollTop for the offset change. The previous offsets are captured during
  // render (before the offsets memo recompute lands), so the delta is real.
  const anchorRef = useRef<{ id: string; previousTop: number; scrollTop: number } | null>(null);
  const previousOffsets = useRef(offsets);
  if (previousOffsets.current !== offsets) {
    // Record what the layout was before this recompute, using the anchor row
    // chosen from the live scroll position.
    const viewport = viewportRef.current;
    const scrollTopNow = viewport ? viewport.scrollTop : scrollTop;
    const previous = previousOffsets.current.tops;
    let anchor: { id: string; top: number } | undefined;
    for (const item of items) {
      const bottom = (previous.get(item.id) ?? 0) + (heights.current.get(item.id) ?? average.current);
      if (bottom >= scrollTopNow) { anchor = { id: item.id, top: previous.get(item.id) ?? 0 }; break; }
    }
    if (anchor && viewport) {
      anchorRef.current = { id: anchor.id, previousTop: anchor.top, scrollTop: scrollTopNow };
    }
    previousOffsets.current = offsets;
  }
  useEffect(() => {
    const viewport = viewportRef.current;
    const anchor = anchorRef.current;
    if (!viewport || !anchor) return;
    const nextTop = offsets.tops.get(anchor.id);
    if (nextTop === undefined) return;
    const delta = nextTop - anchor.previousTop;
    if (delta !== 0 && viewport.scrollTop === anchor.scrollTop) {
      viewport.scrollTop += delta;
    }
    anchorRef.current = null;
  }, [offsets, viewportRef]);

  const { start, end } = useMemo(() => {
    const first = Math.max(0, scrollTop - overscan * average.current);
    const last = scrollTop + viewportHeight + overscan * average.current;
    let startIndex = 0;
    while (startIndex < items.length) {
      const item = items[startIndex];
      if ((offsets.tops.get(item.id) ?? 0) + (heights.current.get(item.id) ?? average.current) >= first) break;
      startIndex += 1;
    }
    let endIndex = startIndex;
    while (endIndex < items.length) {
      const item = items[endIndex];
      if ((offsets.tops.get(item.id) ?? 0) > last) break;
      endIndex += 1;
    }
    return { start: startIndex, end: endIndex };
  }, [items, offsets, scrollTop, viewportHeight]);

  const visible = items.slice(start, end);
  const itemStyle = useCallback((id: string) => {
    const top = offsets.tops.get(id);
    if (top === undefined) return undefined;
    return { position: "absolute" as const, top, left: 0, right: 0 };
  }, [offsets]);

  // Anchor-based scrolling: scrollHeight only reflects the spacer once the
  // browser has laid it out, so "scrollTop = scrollHeight - clientHeight"
  // lands wrong when called between a data change and its paint. Positioning
  // by a row's offset is exact, including before layout settles.
  const scrollToBottom = useCallback(() => {
    const viewport = viewportRef.current;
    if (!viewport) return;
    const fallback = Math.max(0, viewport.scrollHeight - viewport.clientHeight);
    if (!items.length) {
      viewport.scrollTop = fallback;
      return;
    }
    const last = items[items.length - 1];
    const lastTop = offsets.tops.get(last.id) ?? 0;
    const lastHeight = heights.current.get(last.id) ?? average.current;
    // Prefer the row-anchored bottom (exact before layout settles), but never
    // scroll less than the real scrollHeight implies — unmeasured rows above
    // may make the estimate short.
    viewport.scrollTop = Math.max(lastTop + lastHeight - viewport.clientHeight, fallback);
  }, [items, offsets, viewportRef]);

  const scrollToRowTop = useCallback((id: string) => {
    const viewport = viewportRef.current;
    if (!viewport) return false;
    const top = offsets.tops.get(id);
    if (top === undefined) return false;
    viewport.scrollTop = top;
    return true;
  }, [offsets, viewportRef]);

  return {
    visible,
    itemStyle,
    totalHeight: offsets.total,
    measure,
    onScroll,
    scrollToBottom,
    scrollToRowTop,
  };
}
