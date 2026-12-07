import { Minus, Square, X } from "lucide-react";

interface DesktopWindow {
  desktopBridge?: {
    titlebar?: {
      minimize(): void;
      maximize(): void;
      close(): void;
    };
  };
}

// The desktop shell hides the system title bar; this bar supplies the drag
// region, the product name, and the window controls. In the browser it
// renders nothing.
export function DesktopTitleBar() {
  if (typeof window === "undefined") return null;
  const bridge = (window as DesktopWindow).desktopBridge?.titlebar;
  if (!bridge) return null;
  const platform = (window as DesktopWindow & { desktopBridge?: { platform?: string } }).desktopBridge?.platform;
  return <div className="desktop-titlebar" data-platform={platform} role="presentation">
    <span className="desktop-titlebar-drag" />
    <span className="desktop-titlebar-actions">
      <button type="button" aria-label="Minimize window" title="最小化" onClick={() => bridge.minimize()}><Minus size={14} aria-hidden="true" /></button>
      <button type="button" aria-label="Maximize window" title="最大化 / 还原" onClick={() => bridge.maximize()}><Square size={12} aria-hidden="true" /></button>
      <button type="button" className="desktop-titlebar-close" aria-label="Close window" title="关闭（后台运行）" onClick={() => bridge.close()}><X size={14} aria-hidden="true" /></button>
    </span>
  </div>;
}
