import { Quote } from "lucide-react";
import { useEffect, useState, type RefObject } from "react";
import type { SelectedContext, SelectionContextSource } from "../client/selectionContext";

interface SelectionContextActionProps {
  containerRef: RefObject<HTMLElement | null>;
  source: SelectionContextSource;
  path?: string | (() => string | undefined);
  allowedSelector?: string;
  onAdd(context: SelectedContext): void;
  onStartSideChat?(context: SelectedContext): void;
}

interface PendingSelection {
  text: string;
  top: number;
  left: number;
}

export function SelectionContextAction({ containerRef, source, path, allowedSelector, onAdd, onStartSideChat }: SelectionContextActionProps) {
  const [pending, setPending] = useState<PendingSelection | null>(null);

  useEffect(() => {
    const update = () => {
      const selection = window.getSelection();
      const root = containerRef.current;
      if (!selection || selection.rangeCount === 0 || selection.isCollapsed || !root) {
        setPending(null);
        return;
      }
      const anchor = selection.anchorNode;
      const focus = selection.focusNode;
      if (!anchor || !focus || !root.contains(anchor) || !root.contains(focus)) {
        setPending(null);
        return;
      }
      if (allowedSelector) {
        const anchorElement = anchor.nodeType === Node.ELEMENT_NODE ? anchor as Element : anchor.parentElement;
        const focusElement = focus.nodeType === Node.ELEMENT_NODE ? focus as Element : focus.parentElement;
        if (!anchorElement?.closest(allowedSelector) || !focusElement?.closest(allowedSelector)) {
          setPending(null);
          return;
        }
      }
      const text = selection.toString().trim();
      if (!text) {
        setPending(null);
        return;
      }
      const rect = selection.getRangeAt(0).getBoundingClientRect();
      if (!rect.width && !rect.height) {
        setPending(null);
        return;
      }
      setPending({
        text,
        top: Math.max(8, rect.top - 40),
        left: Math.max(8, Math.min(window.innerWidth - 180, rect.left + rect.width / 2 - 90)),
      });
    };
    const schedule = () => window.setTimeout(update, 0);
    document.addEventListener("selectionchange", schedule);
    document.addEventListener("mouseup", schedule);
    window.addEventListener("scroll", update, true);
    window.addEventListener("resize", update);
    return () => {
      document.removeEventListener("selectionchange", schedule);
      document.removeEventListener("mouseup", schedule);
      window.removeEventListener("scroll", update, true);
      window.removeEventListener("resize", update);
    };
  }, [containerRef]);

  if (!pending) return null;
  const resolvedPath = typeof path === "function" ? path() : path;
  const context = {
    id: `selection-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
    source,
    text: pending.text,
    path: resolvedPath?.trim() || undefined,
  } satisfies SelectedContext;
  return (
    <div className="selection-context-actions" style={{ top: pending.top, left: pending.left }}>
      <button
        className="selection-context-action"
        type="button"
        onMouseDown={(event) => event.preventDefault()}
        onClick={() => {
          onAdd(context);
          window.getSelection()?.removeAllRanges();
          setPending(null);
        }}
        aria-label="加入消息上下文"
        title="加入消息上下文"
      >
        <Quote size={14} aria-hidden="true" />
        <span>加入消息上下文</span>
      </button>
      {onStartSideChat ? <button
        className="selection-context-action selection-context-side-chat"
        type="button"
        onMouseDown={(event) => event.preventDefault()}
        onClick={() => {
          onStartSideChat(context);
          window.getSelection()?.removeAllRanges();
          setPending(null);
        }}
        aria-label="发起侧边聊天"
        title="发起侧边聊天"
      >
        <span aria-hidden="true">↗</span>
        <span>发起侧边聊天</span>
      </button> : null}
    </div>
  );
}
