import type { MCPServerConfig, ModelProviderSelection, SerializedModelProviderSelection, SkillDetails, SkillSummary } from "./contracts";

export interface DesktopAcpProcessSpec {
  command: string;
  args?: string[];
  cwd?: string;
  env?: Record<string, string>;
  ownerId?: string;
}

export interface DesktopAcpSessionOptions {
  cwd: string;
  systemPrompt?: string;
  mcpServers?: unknown[];
  additionalDirectories?: string[];
  fileAccess?: import("./contracts").FileAccessPolicy;
  provider?: ModelProviderSelection | SerializedModelProviderSelection;
}

export interface DesktopAcpEvent {
  id: string;
  type: "session-update" | "stderr" | "exit";
  payload: unknown;
}

export interface DesktopAcpBridge {
  cwd: string;
  connect(id: string, spec: DesktopAcpProcessSpec): Promise<unknown>;
  newSession(id: string, options: DesktopAcpSessionOptions): Promise<{ sessionId: string }>;
  loadSession(id: string, sessionId: string, options: DesktopAcpSessionOptions): Promise<{ sessionId: string }>;
  prompt(id: string, text: string): Promise<{ stopReason: string }>;
  cancel(id: string): Promise<void>;
  close(id: string): Promise<void>;
  onEvent(listener: (event: DesktopAcpEvent) => void): () => void;
  respondPermission?(requestId: string, optionId: string): Promise<unknown>;
  onPermissionRequest?(listener: (request: unknown) => void): () => void;
  listSkills(id: string): Promise<SkillSummary[]>;
  readSkill(id: string, name: string): Promise<SkillDetails>;
  desktopCapabilities?(): Promise<MCPServerConfig | undefined>;
  showBrowser?(): Promise<unknown>;
  navigateBrowser?(url: string): Promise<unknown>;
  terminal?: {
    start(id: string, directory: string): Promise<unknown>;
    input(id: string, data: string): Promise<unknown>;
    resize(id: string, rows: number, cols: number): Promise<unknown>;
    close(id: string): Promise<unknown>;
    onEvent(listener: (event: { id: string; type: string; data?: string }) => void): () => void;
  };
}

interface DesktopWindow extends Window {
  desktopBridge?: {
    acp?: DesktopAcpBridge;
    pickDirectory?: () => Promise<string | undefined>;
  openWorkspace?: (kind: "file-manager" | "vscode" | "zed" | "cursor" | "terminal", directory: string) => Promise<void>;
    desktopCapabilities?: () => Promise<MCPServerConfig | undefined>;
    showBrowser?: () => Promise<unknown>;
    navigateBrowser?: (url: string) => Promise<unknown>;
    terminal?: DesktopAcpBridge["terminal"];
    tray?: {
      reportRecentConversations(entries: { id: string; title: string }[]): void;
      onNewConversation(listener: () => void): () => void;
      onOpenConversation(listener: (entry: { id: string; title: string }) => void): () => void;
    };
  };
}

/** The desktop tray integration; absent in the browser. */
export function getDesktopTray() {
  if (typeof window === "undefined") return undefined;
  return (window as DesktopWindow).desktopBridge?.tray;
}

export function getDesktopAcpBridge() {
  if (typeof window === "undefined") return undefined;
  return (window as DesktopWindow).desktopBridge?.acp;
}

export function getDesktopTerminal() {
  if (typeof window === "undefined") return undefined;
  return (window as DesktopWindow).desktopBridge?.terminal;
}

export function pickDesktopDirectory() {
  if (typeof window === "undefined") return Promise.resolve(undefined);
  return (window as DesktopWindow).desktopBridge?.pickDirectory?.() ?? Promise.resolve(undefined);
}

export function openDesktopWorkspace(kind: "file-manager" | "vscode" | "zed" | "cursor" | "terminal", directory: string) {
  if (typeof window === "undefined") return Promise.reject(new Error("Desktop workspace actions are unavailable"));
  return (window as DesktopWindow).desktopBridge?.openWorkspace?.(kind, directory)
    ?? Promise.reject(new Error("Desktop workspace actions are unavailable"));
}

export function getDesktopCapabilities() {
  if (typeof window === "undefined") return Promise.resolve(undefined);
  return (window as DesktopWindow).desktopBridge?.desktopCapabilities?.() ?? Promise.resolve(undefined);
}

export function showDesktopBrowser() {
  if (typeof window === "undefined") return Promise.reject(new Error("Desktop browser is unavailable"));
  return (window as DesktopWindow).desktopBridge?.showBrowser?.() ?? Promise.reject(new Error("Desktop browser is unavailable"));
}

export function navigateDesktopBrowser(url: string) {
  if (typeof window === "undefined") return Promise.reject(new Error("Desktop browser is unavailable"));
  return (window as DesktopWindow).desktopBridge?.navigateBrowser?.(url) ?? Promise.reject(new Error("Desktop browser is unavailable"));
}
