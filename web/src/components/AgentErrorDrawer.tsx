import { useEffect, useId, useRef, useState } from "react";
import { CircleAlert, X } from "lucide-react";
import type { AgentError } from "../state/runtimeReducer";

// The drawer has two surfaces. "peek" shows the latest error in two lines
// with a dismiss button; "full" is opened from the peek strip and lists the
// whole log. Without the old corner handle, errors surface themselves: a new
// error pulls the two-line peek out automatically.
type DrawerMode = "hidden" | "peek" | "full";

const FULL_HEIGHT = 180;

// Error messages the user dismissed from the two-line peek. Module-scoped so
// it survives the pane remounting when the user switches conversations and
// back: a dismissed error must not pop out again on return.
const dismissedPeekMessages = new Set<string>();

/** Test seam: cross-test isolation for the module-scoped dismiss memory. */
export function __resetDismissedPeekMessages() {
  dismissedPeekMessages.clear();
}

export function AgentErrorDrawer({ errors }: { errors: AgentError[] }) {
  const [mode, setMode] = useState<DrawerMode>("hidden");
  const [height] = useState(FULL_HEIGHT);
  const contentId = useId();
  // Seeded with the errors present at mount: switching back to a conversation
  // that already had errors must not replay the "a new error arrived" peek —
  // the user already saw (and dismissed) those.
  const previousCount = useRef(errors.length);
  useEffect(() => {
    // A new error pulls the drawer out to two lines, unless the user already
    // has it open, has deliberately closed it, or dismissed this exact message.
    if (errors.length > previousCount.current) {
      const latest = errors[errors.length - 1];
      if (!latest || !dismissedPeekMessages.has(`${latest.message}\u0000${latest.createdAt}`)) {
        setMode((current) => current === "hidden" ? "peek" : current);
      }
    }
    previousCount.current = errors.length;
  }, [errors.length]);
  // "peek" shows the latest error; the log below lists the newest first.
  const latest = errors.length ? errors[errors.length - 1] : undefined;
  return <section className="agent-error-drawer" aria-label="Agent error log" data-mode={mode}>
    {mode === "peek" && latest ? <div className="agent-error-drawer-peek" role="status" aria-label="Latest agent error">
      <header><strong>{latest.source}</strong><time dateTime={latest.createdAt}>{new Date(latest.createdAt).toLocaleTimeString()}</time></header>
      <pre>{latest.message}</pre>
      <span className="agent-error-drawer-peek-actions">
        <button type="button" className="agent-error-drawer-open" onClick={() => setMode("full")} aria-label="Open error log" title="查看完整错误日志"><CircleAlert size={13} aria-hidden="true" /><span>{errors.length}</span></button>
        <button type="button" className="icon-button agent-error-drawer-dismiss" aria-label="Dismiss latest error" title="收起错误提示"
          onClick={() => {
            dismissedPeekMessages.add(`${latest.message}\u0000${latest.createdAt}`);
            setMode("hidden");
          }}>
          <X size={13} aria-hidden="true" />
        </button>
      </span>
    </div> : null}
    <div id={contentId} className="agent-error-drawer-content" hidden={mode !== "full"} style={{ height }} role="log" aria-label="Agent errors" tabIndex={0}>
      {mode === "full" ? <button type="button" className="icon-button agent-error-drawer-close" aria-label="Close error log" title="关闭错误日志" onClick={() => setMode("hidden")}><X size={14} aria-hidden="true" /></button> : null}
      {!errors.length ? <p className="agent-error-empty">暂无</p> : [...errors].reverse().map((error) => <article key={error.id}>
        <header><strong>{error.source}</strong><time dateTime={error.createdAt}>{new Date(error.createdAt).toLocaleTimeString()}</time></header>
        <pre>{error.message}</pre>
        {error.detail ? <small>{error.detail}</small> : null}
      </article>)}
    </div>
  </section>;
}
