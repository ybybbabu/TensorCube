import { useEffect, useLayoutEffect, useState } from "react";
import type { HTMLAttributes, ReactNode, RefObject } from "react";
import { createPortal } from "react-dom";

export interface PopoverSurfaceProps extends HTMLAttributes<HTMLDivElement> {
  children: ReactNode;
  /**
   * The element the popover anchors to. When provided, the popover renders
   * through a portal with position: fixed, so overflow clipping inside
   * dialogs and scroll containers cannot hide it. Legacy callers without an
   * anchor keep the in-place absolute positioning.
   */
  anchorRef?: RefObject<HTMLElement | null>;
  /** Preferred vertical placement; auto flips when the viewport is tight. */
  placement?: "top" | "bottom";
}

interface AnchorRect {
  top: number;
  left: number;
  minWidth: number;
  above: boolean;
  maxHeight: number;
}

/**
 * PopoverSurface renders a floating surface. With an anchorRef it portals to
 * the document body and positions itself with fixed coordinates measured
 * from the anchor's bounding rect — the only reliable way to escape
 * `overflow: auto` ancestors (dialogs, scroll panes). Legacy usage without
 * an anchor keeps the original absolutely-positioned inline behavior.
 */
export function PopoverSurface({ children, className = "", anchorRef, placement = "top", ...props }: PopoverSurfaceProps) {
  const [rect, setRect] = useState<AnchorRect | null>(null);

  useLayoutEffect(() => {
    if (!anchorRef?.current) return;
    const anchor = anchorRef.current.getBoundingClientRect();
    // Default to the requested placement; flip when the other side has more
    // room (menus are up to ~520px tall, viewport height minus 24px).
    const menuMax = Math.min(520, window.innerHeight - 24);
    const roomAbove = anchor.top;
    const roomBelow = window.innerHeight - anchor.bottom;
    const openUpward = placement === "top"
      ? roomAbove >= menuMax * 0.6 || roomAbove > roomBelow
      : roomBelow < menuMax * 0.75 || roomBelow <= roomAbove;
    setRect({
      top: openUpward ? Math.max(8, anchor.top - 8) : anchor.bottom + 8,
      left: Math.max(8, Math.min(anchor.left, window.innerWidth - 8 - Math.min(460, window.innerWidth - 24))),
      minWidth: anchor.width,
      above: openUpward,
      // Clamp to the available space on the opening side so the tail never
      // runs past the viewport edge.
      maxHeight: Math.max(160, Math.min(520, openUpward ? anchor.top - 16 : window.innerHeight - anchor.bottom - 16)),
    });
  }, [anchorRef, placement]);

  useEffect(() => {
    if (!anchorRef?.current || !rect) return;
    // Keep the surface glued to the anchor while the page scrolls or resizes.
    const realign = () => {
      const anchor = anchorRef.current?.getBoundingClientRect();
      if (!anchor) return;
      setRect((current) => (current ? { ...current, top: current.above ? Math.max(8, anchor.top - 8) : anchor.bottom + 8, maxHeight: Math.max(160, Math.min(520, current.above ? anchor.top - 16 : window.innerHeight - anchor.bottom - 16)) } : current));
    };
    window.addEventListener("scroll", realign, true);
    window.addEventListener("resize", realign);
    return () => {
      window.removeEventListener("scroll", realign, true);
      window.removeEventListener("resize", realign);
    };
  }, [anchorRef, rect]);

  if (anchorRef && rect) {
    return createPortal(
      <div
        className={`ui-popover-surface ui-popover-fixed${className ? ` ${className}` : ""}`}
        style={{
          top: `${rect.top}px`,
          left: `${rect.left}px`,
          minWidth: `${Math.max(rect.minWidth, 200)}px`,
          maxHeight: `${rect.maxHeight}px`,
          transform: rect.above ? "translateY(-100%)" : undefined,
        }}
        {...props}
      >
        {children}
      </div>,
      document.body,
    );
  }
  return (
    <div className={`ui-popover-surface${className ? ` ${className}` : ""}`} {...props}>
      {children}
    </div>
  );
}
