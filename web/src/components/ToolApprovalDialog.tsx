import { Check, ShieldAlert, X } from "lucide-react";
import { useEffect, useState } from "react";
import { getDesktopAcpBridge } from "../client/desktopAcp";

interface ApprovalRequest {
  requestId: string;
  id?: string;
  name?: string;
  title?: string;
  arguments?: unknown;
  options?: Array<{ optionId: string; kind: string }>;
  source?: "browser" | "desktop";
}

export function ToolApprovalDialog() {
  const [request, setRequest] = useState<ApprovalRequest | null>(null);

  useEffect(() => {
    const handle = (event: Event) => setRequest((event as CustomEvent<ApprovalRequest>).detail);
    window.addEventListener("tools:approval-request", handle);
    const bridge = getDesktopAcpBridge();
    const unsubscribe = bridge?.onPermissionRequest?.((value) => {
      const raw = value as { requestId: string; toolCall?: { toolCallId?: string; name?: string; title?: string; rawInput?: unknown }; options?: Array<{ optionId: string; kind: string }> };
      setRequest({ requestId: raw.requestId, id: raw.toolCall?.toolCallId, name: raw.toolCall?.name, title: raw.toolCall?.title, arguments: raw.toolCall?.rawInput, options: raw.options, source: "desktop" });
    });
    return () => {
      window.removeEventListener("tools:approval-request", handle);
      unsubscribe?.();
    };
  }, []);

  if (!request) return null;
  const argumentText = request.arguments === undefined ? "No arguments" : JSON.stringify(request.arguments, null, 2);
  const respond = (optionId: string) => {
    if (request.source === "desktop") {
      void getDesktopAcpBridge()?.respondPermission?.(request.requestId, optionId);
    } else {
      window.dispatchEvent(new CustomEvent("tools:approval-response", { detail: { requestId: request.requestId, optionId } }));
    }
    setRequest(null);
  };
  const allowOption = request.options?.find((option) => option.kind === "allow_once")?.optionId ?? "allow_once";
  const rejectOption = request.options?.find((option) => option.kind === "reject_once")?.optionId ?? "reject_once";

  return <div className="tool-approval-overlay" role="presentation">
    <section className="tool-approval-dialog" role="dialog" aria-modal="true" aria-labelledby="tool-approval-title">
      <header><div><ShieldAlert size={19} aria-hidden="true" /><div><strong id="tool-approval-title">Allow tool execution?</strong><span>{request.title ?? request.name ?? "Agent tool"}</span></div></div><button className="icon-button" type="button" onClick={() => respond(rejectOption)} aria-label="Reject tool" title="Reject"><X size={17} aria-hidden="true" /></button></header>
      <p>The agent requested this tool while working on your conversation.</p>
      <pre>{argumentText}</pre>
      <footer><button className="secondary-button" type="button" onClick={() => respond(rejectOption)}>Reject</button><button className="primary-button" type="button" onClick={() => respond(allowOption)}><Check size={15} aria-hidden="true" />Allow once</button></footer>
    </section>
  </div>;
}
