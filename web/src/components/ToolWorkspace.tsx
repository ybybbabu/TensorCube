import { FormEvent, useCallback, useEffect, useRef, useState } from "react";
import { FitAddon } from "@xterm/addon-fit";
import { Terminal } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import {
	FileCode2,
	FolderOpen,
  Bug,
	Globe2,
  Maximize2,
  MessageCircle,
  Minimize2,
  MoreHorizontal,
  PanelRightOpen,
  PanelRightClose,
  Plus,
	RotateCw,
	ShieldCheck,
	Terminal as TerminalIcon,
	X,
} from "lucide-react";
import { getBackendURL } from "../client/backendConfig";
import { getDesktopAcpBridge, getDesktopTerminal } from "../client/desktopAcp";
import { initialRuntimeState, type RuntimeState } from "../state/runtimeReducer";
import type { SelectedContext } from "../client/selectionContext";
import type { InputAttachment, SkillSummary } from "../client/contracts";
import type { ChatMessage, WorkspaceConversation } from "./ConversationSidebar";
import type { FileChangeBlockItem } from "../state/runtimeReducer";
import { SideChatPane } from "./SideChatPane";
import { DebugPanel } from "./DebugPanel";
import { EventTimeline } from "./EventTimeline";
import { RuntimeStatusGrid } from "./RuntimeStatusGrid";
import { useDismissableLayer } from "../hooks/useDismissableLayer";
import { SelectionContextAction } from "./SelectionContextAction";
import { FileTree, formatBytes, type FileTreeItem } from "./FileTree";

type ToolKind = "browser" | "terminal" | "debug" | "files" | "diff" | "audit" | "chat";

interface ToolTab {
  id: string;
  kind: ToolKind;
  title: string;
  url?: string;
  sideChatId?: string;
}

interface ToolWorkspaceProps {
  runtime: RuntimeState;
  conversationId?: string;
  accessToken?: string;
  primaryWorkingDir?: string;
  isOpen: boolean;
  isCollapsed: boolean;
  isExpanded: boolean;
  onClose(): void;
  onToggleCollapsed(): void;
  onToggleExpanded(): void;
  onResizeStart(event: React.PointerEvent<HTMLButtonElement>): void;
  onAddSelectedContext?(context: SelectedContext): void;
  onStartSideChat?(context: SelectedContext): void;
  sideChats?: WorkspaceConversation[];
  activeSideChatId?: string;
  sideChatMessages?: Record<string, ChatMessage[]>;
  sideChatRuntimes?: Record<string, RuntimeState>;
  sideChatContext?: SelectedContext[];
  onSelectSideChat?(id: string): void;
  onCreateSideChat?(): void;
  onModelChange?(conversationId: string, providerId: string, modelId: string, reasoningEffort: string): void;
  onPermissionModeChange?(conversationId: string, mode: "approval" | "full_access"): void;
  onSendSideChat?(id: string, text: string, attachments?: InputAttachment[], references?: SelectedContext[]): Promise<boolean>;
  onCancelSideChat?(id: string): void;
  onCloseSideChat?(id?: string): void;
  onDeleteSideChat?(id: string): void | Promise<void>;
  skills?: SkillSummary[];
  showDebugTools?: boolean;
  /** Bumped with a tab kind to open: message links ask for the diff or files
      tool without the user finding the add-menu. */
  tabRequest?: { kind: ToolKind; path?: string; turnChanges?: FileChangeBlockItem[]; nonce: number };
}

const initialTabs: ToolTab[] = [];
// xterm renders to a canvas and therefore cannot consume the CSS token directly.
const terminalFontSizeSM = 13;

export function ToolWorkspace({ runtime, conversationId, accessToken, primaryWorkingDir, isOpen, isCollapsed, isExpanded, onClose, onToggleCollapsed, onToggleExpanded, onResizeStart, onAddSelectedContext = () => undefined, onStartSideChat, sideChats = [], activeSideChatId = "", sideChatMessages = {}, sideChatRuntimes = {}, sideChatContext = [], onSelectSideChat = () => undefined, onCreateSideChat = () => undefined, onModelChange, onPermissionModeChange, onSendSideChat = async () => false, onCancelSideChat = () => undefined, onCloseSideChat = () => undefined, onDeleteSideChat = () => undefined, skills = [], showDebugTools = false, tabRequest }: ToolWorkspaceProps) {
  const desktop = typeof window !== "undefined" && Boolean((window as Window & { desktopBridge?: unknown }).desktopBridge);
  const [tabs, setTabs] = useState(() => desktop ? initialTabs : initialTabs.filter((tab) => tab.kind !== "browser"));
  const [activeTabId, setActiveTabId] = useState("");
  const [addMenuOpen, setAddMenuOpen] = useState(false);
  const [pendingFile, setPendingFile] = useState<{ path: string; nonce: number }>();
  const [pendingDiffPath, setPendingDiffPath] = useState("");
  const [pendingTurnChanges, setPendingTurnChanges] = useState<FileChangeBlockItem[] | undefined>(undefined);
  const addMenuRef = useRef<HTMLDivElement>(null);
  const nextId = useRef(1);
  const handledTabRequestNonce = useRef<number | undefined>(undefined);
  const activeTab = tabs.find((tab) => tab.id === activeTabId);
  const selectedSideChatTabId = sideChats.some((chat) => chat.id === activeSideChatId)
    ? `chat-${activeSideChatId}`
    : "";
  useDismissableLayer(addMenuOpen, addMenuRef, () => setAddMenuOpen(false));

  useEffect(() => {
    setTabs((current) => {
      const nonChatTabs = current.filter((tab) => tab.kind !== "chat" && tab.kind !== "audit" && (showDebugTools || tab.kind !== "debug"));
      const chatTabs: ToolTab[] = sideChats.map((chat) => ({
        id: `chat-${chat.id}`,
        kind: "chat" as const,
        title: chat.title || "侧边聊天",
        sideChatId: chat.id,
      }));
      const next = [...nonChatTabs, ...chatTabs];
      if (current.length === next.length && current.every((tab, index) => tab.id === next[index].id && tab.title === next[index].title && tab.url === next[index].url && tab.sideChatId === next[index].sideChatId)) {
        return current;
      }
      return next;
    });
  }, [showDebugTools, sideChats]);

  useEffect(() => {
    if (selectedSideChatTabId) setActiveTabId(selectedSideChatTabId);
  }, [selectedSideChatTabId]);

  const addTab = useCallback((kind: ToolKind) => {
    const index = nextId.current++;
    const title = `${toolLabel(kind)} ${index}`;
    const tab: ToolTab = {
      id: `${kind}-${index}`,
      kind,
      title,
      url: kind === "browser" ? "" : undefined,
    };
    setTabs((current) => [...current, tab]);
    setActiveTabId(tab.id);
    setAddMenuOpen(false);
  }, []);

  // A link in the message stream asks for a specific tool tab: open the panel
  // (expanded state stays the caller's business), reuse an existing tab of
  // that kind, or create one.
  useEffect(() => {
    if (!tabRequest || tabRequest.nonce === handledTabRequestNonce.current) return;
    handledTabRequestNonce.current = tabRequest.nonce;
    const { kind, path, turnChanges } = tabRequest;
    if (kind === "audit" || (kind === "debug" && !showDebugTools)) return;

    const existing = tabs.find((tab) => tab.kind === kind);
    if (existing) setActiveTabId(existing.id);
    else addTab(kind);
    if (kind === "files" && path) setPendingFile({ path, nonce: tabRequest.nonce });
    if (kind === "diff") {
      setPendingDiffPath(path ?? "");
      setPendingTurnChanges(turnChanges);
    }
  }, [addTab, showDebugTools, tabRequest, tabs]);

  const closeTab = (id: string) => {
    const index = tabs.findIndex((tab) => tab.id === id);
    if (index === -1) return;
    const closing = tabs[index];
    if (closing.kind === "chat") onCloseSideChat(closing.sideChatId);
    const fallbackTabId = tabs[index - 1]?.id ?? tabs[index + 1]?.id ?? "";
    setTabs((current) => current.filter((tab) => tab.id !== id));
    setActiveTabId((current) => current === id ? fallbackTabId : current);
  };

  const updateTab = (id: string, patch: Partial<ToolTab>) => {
    setTabs((current) => current.map((tab) => tab.id === id ? { ...tab, ...patch } : tab));
  };

  return (
    <aside className="tool-workspace" data-open={isOpen} data-collapsed={isCollapsed} data-expanded={isExpanded} aria-label="Tools">
      {!isCollapsed ? <button className="tool-resize-handle" type="button" onPointerDown={onResizeStart} aria-label="Resize tools panel" title="Resize tools panel" /> : null}
      <header className="tool-tabbar">
        <div className="tool-tabs" role="tablist" aria-label="Open tools">
          {tabs.map((tab) => {
            const Icon = toolIcon(tab.kind);
            return (
              <div className="tool-tab" data-active={tab.id === activeTabId} key={tab.id}>
                <button type="button" role="tab" aria-selected={tab.id === activeTabId} onClick={() => { setActiveTabId(tab.id); if (tab.kind === "chat" && tab.sideChatId) onSelectSideChat(tab.sideChatId); }}>
                  <Icon size={14} aria-hidden="true" />
                  <span>{tab.title}</span>
                </button>
                <button className="tool-tab-close" type="button" onClick={() => closeTab(tab.id)} aria-label={`Close ${tab.title}`} title="Close tab">
                  <X size={12} aria-hidden="true" />
                </button>
              </div>
            );
          })}
        </div>

        <div className="tool-tab-actions">
          <div className="add-tool-wrap" ref={addMenuRef}>
            <button className="icon-button" type="button" onClick={() => setAddMenuOpen((open) => !open)} aria-label="New tool tab" title="New tool tab" aria-expanded={addMenuOpen}>
              <Plus size={16} aria-hidden="true" />
            </button>
            {addMenuOpen ? (
              <div className="add-tool-menu" role="menu">
                {desktop ? <button type="button" role="menuitem" onClick={() => addTab("browser")}><Globe2 size={15} aria-hidden="true" />Browser</button> : null}
                <button type="button" role="menuitem" onClick={() => addTab("terminal")}><TerminalIcon size={15} aria-hidden="true" />Terminal</button>
                {showDebugTools ? <button type="button" role="menuitem" onClick={() => addTab("debug")}><Bug size={15} aria-hidden="true" />Debug</button> : null}
                <button type="button" role="menuitem" onClick={() => addTab("files")}><FolderOpen size={15} aria-hidden="true" />Files</button>
                <button type="button" role="menuitem" onClick={() => addTab("diff")}><FileCode2 size={15} aria-hidden="true" />Diff</button>
                <button type="button" role="menuitem" onClick={() => { onCreateSideChat(); setAddMenuOpen(false); }}><MessageCircle size={15} aria-hidden="true" />Side chat</button>
              </div>
            ) : null}
          </div>
          <button className="icon-button tool-panel-close" type="button" onClick={onClose} aria-label="Close tools" title="Close tools">
            <PanelRightClose size={17} aria-hidden="true" />
          </button>
          <button className="icon-button tool-collapse-button" type="button" onClick={onToggleCollapsed} aria-label={isCollapsed ? "Expand tools" : "Collapse tools"} title={isCollapsed ? "Expand tools" : "Collapse tools"}>
            {isCollapsed ? <PanelRightOpen size={17} aria-hidden="true" /> : <PanelRightClose size={17} aria-hidden="true" />}
          </button>
          <button className="icon-button tool-expand-button" type="button" onClick={onToggleExpanded} aria-label={isExpanded ? "Restore tools panel" : "Expand tools panel"} title={isExpanded ? "Restore tools panel" : "Expand tools panel"}>
            {isExpanded ? <Minimize2 size={16} aria-hidden="true" /> : <Maximize2 size={16} aria-hidden="true" />}
          </button>
        </div>
      </header>

      <div className="tool-content">
        {!activeTab ? <ToolStarter onAdd={addTab} onCreateSideChat={onCreateSideChat} showDebugTools={showDebugTools} /> : null}
        {activeTab?.kind === "browser" ? <BrowserTool key={activeTab.id} tab={activeTab} onUpdate={updateTab} /> : null}
        {activeTab?.kind === "terminal" ? <TerminalTool key={activeTab.id} tab={activeTab} conversationId={conversationId} accessToken={accessToken} primaryWorkingDir={primaryWorkingDir} /> : null}
        {activeTab?.kind === "debug" ? <DebugTool runtime={runtime} /> : null}
        {activeTab?.kind === "files" ? <FilesTool conversationId={conversationId} accessToken={accessToken} fileRequest={pendingFile} onAddSelectedContext={onAddSelectedContext} onStartSideChat={onStartSideChat} /> : null}
        {activeTab?.kind === "diff" ? <DiffTool conversationId={conversationId} accessToken={accessToken} initialPath={pendingDiffPath} turnChanges={pendingTurnChanges} onAddSelectedContext={onAddSelectedContext} onStartSideChat={onStartSideChat} /> : null}
        {activeTab?.kind === "audit" ? <AuditTool conversationId={conversationId} accessToken={accessToken} /> : null}
        {activeTab?.kind === "chat" ? <SideChatPane
          sideChats={sideChats}
          activeSideChatId={activeTab.sideChatId ?? activeSideChatId}
          messages={sideChatMessages[activeTab.sideChatId ?? activeSideChatId] ?? []}
          runtime={sideChatRuntimes[activeTab.sideChatId ?? activeSideChatId] ?? initialRuntimeState}
          context={sideChatContext}
          onSend={(text, attachments, references) => onSendSideChat(activeTab.sideChatId ?? activeSideChatId, text, attachments, references)}
          onCancel={() => onCancelSideChat(activeTab.sideChatId ?? activeSideChatId)}
          onClose={() => onCloseSideChat(activeTab.sideChatId ?? activeSideChatId)}
          onDelete={() => onDeleteSideChat(activeTab.sideChatId ?? activeSideChatId)}
          onModelChange={onModelChange}
          onPermissionModeChange={onPermissionModeChange}
          skills={skills}
        /> : null}
      </div>
    </aside>
  );
}

function BrowserTool({ tab, onUpdate }: { tab: ToolTab; onUpdate(id: string, patch: Partial<ToolTab>): void }) {
  const [address, setAddress] = useState(tab.url ?? "");
  const desktop = typeof window !== "undefined" && Boolean((window as Window & { desktopBridge?: unknown }).desktopBridge);
  const browserContainerRef = useRef<HTMLDivElement>(null);
  const browserViewRef = useRef<(HTMLElement & { src: string }) | null>(null);

  useEffect(() => {
    if (!desktop || !browserContainerRef.current) return;
    const view = document.createElement("webview") as HTMLElement & { src: string };
    view.setAttribute("allowpopups", "true");
    view.setAttribute("partition", "persist:workspace-browser");
    view.src = tab.url || "about:blank";
    browserContainerRef.current.replaceChildren(view);
    browserViewRef.current = view;
    return () => {
      browserViewRef.current = null;
      view.remove();
    };
  }, [desktop]);

  useEffect(() => {
    if (!desktop || !browserViewRef.current) return;
    const nextURL = tab.url || "about:blank";
    if (browserViewRef.current.src !== nextURL) browserViewRef.current.src = nextURL;
  }, [desktop, tab.url]);

  const navigate = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const url = normalizeUrl(address);
    setAddress(url);
    onUpdate(tab.id, { url });
  };

  return (
    <section className="browser-tool" aria-label={tab.title}>
      <form className="browser-toolbar" onSubmit={navigate}>
        <Globe2 size={15} aria-hidden="true" />
        <input aria-label="Browser address" value={address} onChange={(event) => setAddress(event.target.value)} placeholder="Enter URL" />
      </form>
      {desktop ? <div ref={browserContainerRef} className="browser-viewport" aria-label="Embedded browser" /> : <div className="tool-empty"><Globe2 size={28} aria-hidden="true" /><strong>Browser unavailable</strong><span>Browser automation is available in the desktop app.</span></div>}
    </section>
  );
}

function TerminalTool({ tab, conversationId, accessToken, primaryWorkingDir }: { tab: ToolTab; conversationId?: string; accessToken?: string; primaryWorkingDir?: string }) {
  const terminalContainerRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const container = terminalContainerRef.current;
    if (!container) return;

    const terminal = new Terminal({
      cursorBlink: true,
      fontFamily: '"SFMono-Regular", Consolas, "Liberation Mono", monospace',
      fontSize: terminalFontSizeSM,
      scrollback: 5000,
      theme: {
        background: "#101318",
        foreground: "#e6edf3",
        cursor: "#7ee787",
        selectionBackground: "#264f78",
      },
    });
    const fitAddon = new FitAddon();
    terminal.loadAddon(fitAddon);
    terminal.open(container);
    fitAddon.fit();

    const desktopTerminal = getDesktopTerminal();
    if (desktopTerminal) {
      const sessionID = `terminal-${tab.id}-${Date.now().toString(36)}`;
      const unsubscribe = desktopTerminal.onEvent((message) => {
        if (message.id !== sessionID) return;
        if (message.type === "output") terminal.write(message.data ?? "");
        if (message.type === "ready") terminal.write(`\x1b[90m[workspace: ${message.data ?? "."}]\x1b[0m\r\n`);
        if (message.type === "error") terminal.write(`\r\n\x1b[31m${message.data ?? "Terminal error"}\x1b[0m\r\n`);
        if (message.type === "exit") terminal.write("\r\n\x1b[90mTerminal connection closed\x1b[0m\r\n");
      });
      const directory = primaryWorkingDir || getDesktopAcpBridge()?.cwd || "/";
      void desktopTerminal.start(sessionID, directory).catch((error: unknown) => terminal.write(`\r\n\x1b[31mTerminal connection failed: ${error instanceof Error ? error.message : "unknown error"}\x1b[0m\r\n`));
      const resizeObserver = new ResizeObserver(() => {
        fitAddon.fit();
        void desktopTerminal.resize(sessionID, terminal.rows, terminal.cols);
      });
      resizeObserver.observe(container);
      const dataDisposable = terminal.onData((data: string) => { void desktopTerminal.input(sessionID, data); });
      return () => {
        resizeObserver.disconnect();
        dataDisposable.dispose();
        unsubscribe();
        void desktopTerminal.close(sessionID);
        terminal.dispose();
      };
    }

    if (!conversationId || !accessToken) {
      terminal.writeln("\x1b[31mNo persisted conversation workspace is selected.\x1b[0m");
      return () => terminal.dispose();
    }

    const backendURL = new URL(getBackendURL());
    backendURL.protocol = backendURL.protocol === "https:" ? "wss:" : "ws:";
    backendURL.pathname = `${backendURL.pathname.replace(/\/+$/, "")}/v1/conversations/${encodeURIComponent(conversationId)}/terminal`;
    backendURL.search = `access_token=${encodeURIComponent(accessToken)}`;
    const socket = new WebSocket(backendURL.toString());

    const sendResize = () => {
      fitAddon.fit();
      if (socket.readyState === WebSocket.OPEN) {
        socket.send(JSON.stringify({ type: "resize", rows: terminal.rows, cols: terminal.cols }));
      }
    };
    const resizeObserver = new ResizeObserver(sendResize);
    resizeObserver.observe(container);
    const dataDisposable = terminal.onData((data) => {
      if (socket.readyState === WebSocket.OPEN) {
        socket.send(JSON.stringify({ type: "input", data }));
      }
    });

    socket.addEventListener("open", sendResize);
    socket.addEventListener("message", (event) => {
      try {
        const message = JSON.parse(String(event.data)) as { type?: string; data?: string };
        if (message.type === "output") terminal.write(message.data ?? "");
        if (message.type === "ready") terminal.write(`\x1b[90m[workspace: ${message.data ?? "."}]\x1b[0m\r\n`);
        if (message.type === "error") terminal.write(`\r\n\x1b[31m${message.data ?? "Terminal error"}\x1b[0m\r\n`);
      } catch {
        terminal.write("\r\n\x1b[31mInvalid terminal response\x1b[0m\r\n");
      }
    });
    socket.addEventListener("error", () => terminal.write("\r\n\x1b[31mTerminal connection failed\x1b[0m\r\n"));
    socket.addEventListener("close", () => terminal.write("\r\n\x1b[90mTerminal connection closed\x1b[0m\r\n"));

    return () => {
      resizeObserver.disconnect();
      dataDisposable.dispose();
      if (socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify({ type: "close" }));
      socket.close();
      terminal.dispose();
    };
  }, [conversationId, accessToken, tab.id]);

  return (
    <section className="terminal-tool" aria-label={tab.title}>
      <header><span>Native Terminal</span><MoreHorizontal size={16} aria-hidden="true" /></header>
      <div ref={terminalContainerRef} className="terminal-container" aria-label="Terminal output" />
    </section>
  );
}

function DebugTool({ runtime }: { runtime: RuntimeState }) {
  return (
    <section className="review-tool" aria-label="Debug workspace">
      <RuntimeStatusGrid runtime={runtime} />
      <DebugPanel assistantText={runtime.assistantText} ttsState={runtime.ttsState} events={runtime.events} />
      <EventTimeline events={runtime.events} />
    </section>
  );
}

interface WorkspaceFileContent { path: string; size: number; content: string }

function FilesTool({ conversationId, accessToken, fileRequest, onAddSelectedContext, onStartSideChat }: { conversationId?: string; accessToken?: string; fileRequest?: { path: string; nonce: number }; onAddSelectedContext(context: SelectedContext): void; onStartSideChat?: (context: SelectedContext) => void }) {
  const [itemsByDirectory, setItemsByDirectory] = useState<Record<string, FileTreeItem[]>>({});
  const [expandedDirectories, setExpandedDirectories] = useState<Set<string>>(new Set());
  const [loadingDirectories, setLoadingDirectories] = useState<Set<string>>(new Set());
  const [selectedFile, setSelectedFile] = useState("");
  const [preview, setPreview] = useState<WorkspaceFileContent | null>(null);
  const [previewError, setPreviewError] = useState("");
  const [markdownMode, setMarkdownMode] = useState<"preview" | "source">("preview");
  const [treeWidth, setTreeWidth] = useState(230);
  const [error, setError] = useState("");
  const previewRef = useRef<HTMLElement>(null);
  const previewRequest = useRef<AbortController | null>(null);
  const resizingTree = useRef(false);

  const loadDirectory = (directory: string, force = false) => {
    if (!conversationId || !accessToken || (!force && Object.prototype.hasOwnProperty.call(itemsByDirectory, directory))) return;
    setLoadingDirectories((current) => new Set(current).add(directory));
    const query = directory ? `?path=${encodeURIComponent(directory)}` : "";
    void fetch(`${getBackendURL()}/v1/conversations/${encodeURIComponent(conversationId)}/files${query}`, { headers: { Authorization: `Bearer ${accessToken}` } })
      .then(async (response) => { if (!response.ok) throw new Error(await response.text()); return response.json() as Promise<{ items: FileTreeItem[] }>; })
      .then((body) => {
        setItemsByDirectory((current) => ({ ...current, [directory]: body.items }));
        setError("");
      })
      .catch((reason: unknown) => setError(reason instanceof Error ? reason.message : "Unable to load files"))
      .finally(() => setLoadingDirectories((current) => {
        const next = new Set(current);
        next.delete(directory);
        return next;
      }));
  };

  useEffect(() => {
    setItemsByDirectory({});
    setExpandedDirectories(new Set());
    setLoadingDirectories(new Set());
    clearPreview();
    setMarkdownMode("preview");
    setError("");
    loadDirectory("", true);
    return () => previewRequest.current?.abort();
  }, [conversationId, accessToken]);

  useEffect(() => {
    if (fileRequest) openFile(fileRequest.path);
  }, [fileRequest, conversationId, accessToken]);

  const clearPreview = () => {
    previewRequest.current?.abort();
    setSelectedFile("");
    setPreview(null);
    setPreviewError("");
  };

  const openFile = (path: string) => {
    clearPreview();
    setSelectedFile(path);
    setMarkdownMode("preview");
    if (!conversationId || !accessToken) {
      setPreviewError("请先选择已保存的对话。");
      return;
    }
    const request = new AbortController();
    previewRequest.current = request;
    void fetch(`${getBackendURL()}/v1/conversations/${encodeURIComponent(conversationId)}/files/content?path=${encodeURIComponent(path)}`, {
      headers: { Authorization: `Bearer ${accessToken}` },
      signal: request.signal,
    })
      .then(async (response) => {
        if (!response.ok) throw new Error((await response.text()) || `HTTP ${response.status}`);
        return response.json() as Promise<WorkspaceFileContent>;
      })
      .then((file) => { if (!request.signal.aborted) setPreview(file); })
      .catch((reason: unknown) => {
        if (!request.signal.aborted) setPreviewError(reason instanceof Error ? reason.message : "无法预览文件。");
      });
  };

  const toggleDirectory = (item: FileTreeItem) => {
    setExpandedDirectories((current) => {
      const next = new Set(current);
      if (next.has(item.path)) next.delete(item.path);
      else {
        next.add(item.path);
        loadDirectory(item.path);
      }
      return next;
    });
  };

  const startTreeResize = (event: React.PointerEvent<HTMLButtonElement>) => {
    event.preventDefault();
    resizingTree.current = true;
    const move = (moveEvent: PointerEvent) => {
      if (!resizingTree.current) return;
      const rect = previewRef.current?.parentElement?.getBoundingClientRect();
      if (!rect) return;
      setTreeWidth(Math.max(180, Math.min(420, rect.right - moveEvent.clientX)));
    };
    const stop = () => {
      resizingTree.current = false;
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", stop);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", stop, { once: true });
  };

  const markdownFile = Boolean(preview && /\.md(?:own)?$/i.test(preview.path));
  return <section className="workspace-data-tool files-tool" aria-label="Files">
    <header><div><FolderOpen size={16} aria-hidden="true" /><strong>Files</strong><span>{selectedFile || "."}</span></div><button className="icon-button" type="button" onClick={() => { setExpandedDirectories(new Set()); clearPreview(); loadDirectory("", true); }} aria-label="Refresh workspace tree" title="Refresh"><RotateCw size={15} /></button></header>
    {error ? <p className="workspace-error">{error}</p> : null}
    <div className="files-browser" style={{ "--files-tree-width": `${treeWidth}px` } as React.CSSProperties}>
      <section className="workspace-file-preview" ref={previewRef} aria-label="File preview">
        {previewError ? <p className="workspace-error" role="alert">{previewError}</p> : !preview ? <div className="workspace-empty"><FileCode2 size={22} /><span>{selectedFile ? "Loading preview..." : "Select a file from the tree"}</span></div> : <>
          <header className="workspace-file-preview-header">
            <div><strong title={preview.path}>{preview.path}</strong><small>{sourceLanguage(preview.path)} · {formatBytes(preview.size)}</small></div>
            {markdownFile ? <div className="workspace-file-mode-toggle" role="group" aria-label="Markdown view mode">
              <button type="button" data-active={markdownMode === "preview"} onClick={() => setMarkdownMode("preview")}>预览</button>
              <button type="button" data-active={markdownMode === "source"} onClick={() => setMarkdownMode("source")}>源码</button>
            </div> : null}
          </header>
          {markdownFile && markdownMode === "preview"
            ? <div className="workspace-markdown-preview"><ReactMarkdown remarkPlugins={[remarkGfm]}>{preview.content}</ReactMarkdown></div>
            : <pre className="workspace-code workspace-code-highlighted"><code dangerouslySetInnerHTML={{ __html: highlightCode(preview.content, preview.path) }} /></pre>}
        </>}
        <SelectionContextAction containerRef={previewRef} source="file" path={() => preview?.path} onAdd={onAddSelectedContext} onStartSideChat={onStartSideChat} />
      </section>
      <button className="files-divider" type="button" role="separator" aria-orientation="vertical" aria-label="Resize file tree" title="拖动调整目录宽度" onPointerDown={startTreeResize}><span /></button>
      <nav className="workspace-file-list workspace-file-tree" aria-label="Workspace file tree">
        <FileTree
          getChildren={(directory) => itemsByDirectory[directory] ?? []}
          expandedDirectories={expandedDirectories}
          loadingDirectories={loadingDirectories}
          selectedPath={selectedFile}
          onToggleDirectory={toggleDirectory}
          onOpenFile={(item) => openFile(item.path)}
        />
        {!loadingDirectories.size && (itemsByDirectory[""] ?? []).length === 0 ? <p className="workspace-empty">No files in workspace.</p> : null}
      </nav>
    </div>
  </section>;
}

function sourceLanguage(path: string) {
  const extension = path.split(".").pop()?.toLowerCase() ?? "";
  return ({ ts: "TypeScript", tsx: "TSX", js: "JavaScript", jsx: "JSX", go: "Go", py: "Python", java: "Java", rs: "Rust", json: "JSON", yaml: "YAML", yml: "YAML", css: "CSS", html: "HTML", sql: "SQL", sh: "Shell", bash: "Shell", md: "Markdown" } as Record<string, string>)[extension] ?? "Text";
}

function highlightCode(value: string, path: string) {
  const language = sourceLanguage(path);
  const keywords = new Set(({
    TypeScript: ["const", "let", "var", "function", "return", "if", "else", "for", "while", "import", "from", "export", "interface", "type", "class", "new", "async", "await", "true", "false", "null", "undefined"],
    TSX: ["const", "let", "var", "function", "return", "if", "else", "for", "while", "import", "from", "export", "interface", "type", "class", "new", "async", "await", "true", "false", "null", "undefined"],
    JavaScript: ["const", "let", "var", "function", "return", "if", "else", "for", "while", "import", "from", "export", "class", "new", "async", "await", "true", "false", "null", "undefined"],
    JSX: ["const", "let", "var", "function", "return", "if", "else", "for", "while", "import", "from", "export", "class", "new", "async", "await", "true", "false", "null", "undefined"],
    Go: ["package", "import", "func", "return", "if", "else", "for", "range", "type", "struct", "interface", "go", "defer", "var", "const", "true", "false", "nil"],
    Python: ["def", "return", "if", "else", "elif", "for", "while", "in", "import", "from", "class", "async", "await", "True", "False", "None"],
    Java: ["public", "private", "protected", "class", "static", "void", "return", "new", "if", "else", "for", "while", "true", "false", "null"],
    Rust: ["fn", "let", "mut", "pub", "struct", "enum", "impl", "trait", "use", "mod", "return", "if", "else", "match", "true", "false"],
    SQL: ["select", "from", "where", "insert", "into", "update", "delete", "join", "on", "group", "by", "order", "limit", "and", "or", "as"],
  } as Record<string, string[]>)[language] ?? []);
  const tokenPattern = /(\/\/.*|#.*|<!--.*?-->|\/\*.*?\*\/|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|`(?:\\.|[^`\\])*`|\b\d+(?:\.\d+)?\b|\b[A-Za-z_$][\w$]*\b)/g;
  return value.split("\n").map((line) => {
    let output = "";
    let cursor = 0;
    for (const match of line.matchAll(tokenPattern)) {
      const token = match[0];
      const start = match.index ?? 0;
      output += escapeHtml(line.slice(cursor, start));
      const className = token.startsWith("//") || token.startsWith("#") || token.startsWith("<!--") || token.startsWith("/*")
        ? "syntax-comment"
        : token.startsWith("\"") || token.startsWith("'") || token.startsWith("`")
          ? "syntax-string"
          : /^\d/.test(token)
            ? "syntax-number"
            : keywords.has(token) ? "syntax-keyword" : "";
      output += className ? `<span class="${className}">${escapeHtml(token)}</span>` : escapeHtml(token);
      cursor = start + token.length;
    }
    return output + escapeHtml(line.slice(cursor));
  }).join("\n");
}

function escapeHtml(value: string) {
  return value.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;").replace(/'/g, "&#39;");
}

function DiffTool({ conversationId, accessToken, initialPath = "", turnChanges, onAddSelectedContext, onStartSideChat }: { conversationId?: string; accessToken?: string; initialPath?: string; turnChanges?: FileChangeBlockItem[]; onAddSelectedContext(context: SelectedContext): void; onStartSideChat?: (context: SelectedContext) => void }) {
  const [data, setData] = useState<{ status: string; diff: string }>({ status: "", diff: "" });
  const [error, setError] = useState("");
  const [scope, setScope] = useState<"turn" | "git">(turnChanges?.length ? "turn" : "git");
  const [selectedPath, setSelectedPath] = useState(initialPath);
  const diffRef = useRef<HTMLElement>(null);
  const loadDiff = () => {
    setError("");
    return loadWorkspaceEndpoint<{ status: string; diff: string }>(conversationId, accessToken, "diff")
      .then(setData)
      .catch((reason) => setError(reason instanceof Error ? reason.message : "Unable to load diff"));
  };
  useEffect(() => {
    setData({ status: "", diff: "" });
    void loadDiff();
  }, [accessToken, conversationId]);
  useEffect(() => {
    setSelectedPath(initialPath);
    if (turnChanges?.length) setScope("turn");
  }, [initialPath, turnChanges]);
  const turnFile = turnChanges?.find((file) => file.path === selectedPath) ?? turnChanges?.[0];
  const visibleDiff = scope === "turn"
    ? turnFile?.diff ?? ""
    : selectedPath ? diffForPath(data.diff, selectedPath) || data.diff : data.diff;
  const filePaths = scope === "turn"
    ? (turnChanges ?? []).map((file) => file.path)
    : diffPaths(data.diff).split(", ").filter(Boolean);
  return <section className="workspace-data-tool" ref={diffRef}>
    <header><div><FileCode2 size={16} /><strong>Diff</strong><span>{scope === "turn" ? "本轮修改" : "Git 总体变更"}</span></div><button className="icon-button" type="button" onClick={() => void loadDiff()} aria-label="Refresh diff" title="Refresh diff"><RotateCw size={15} /></button></header>
    <div className="diff-scope-selector">
      <label htmlFor="diff-scope">显示范围</label>
      <select id="diff-scope" value={scope} onChange={(event) => { const next = event.target.value as "turn" | "git"; setScope(next); setSelectedPath(next === "turn" ? turnChanges?.[0]?.path ?? "" : ""); }}>
        <option value="turn" disabled={!turnChanges?.length}>本轮修改</option>
        <option value="git">Git 总体变更</option>
      </select>
    </div>
    {filePaths.length ? <nav className="diff-file-list" aria-label="Diff files">{filePaths.map((path) => <button type="button" data-active={path === selectedPath} key={path} onClick={() => setSelectedPath(path)}>{path}</button>)}</nav> : null}
    {error ? <p className="workspace-error">{error}</p> : <><pre className="workspace-status">{data.status || (scope === "turn" ? `${turnChanges?.length ?? 0} 个文件` : "Clean working tree")}</pre><pre className="workspace-code">{visibleDiff || (scope === "turn" ? "本轮没有文件修改。" : "No unstaged changes.")}</pre></>}
    <SelectionContextAction containerRef={diffRef} source="diff" path={() => selectedPath || (scope === "turn" ? filePaths.join(", ") : diffPaths(data.diff))} onAdd={onAddSelectedContext} onStartSideChat={onStartSideChat} />
  </section>;
}

function AuditTool({ conversationId, accessToken }: { conversationId?: string; accessToken?: string }) {
  const [items, setItems] = useState<{ severity: string; path: string; line?: string; message: string }[]>([]);
  const [error, setError] = useState("");
  const loadAudit = () => {
    setError("");
    return loadWorkspaceEndpoint<{ items: typeof items }>(conversationId, accessToken, "audit")
      .then((body) => setItems(body.items))
      .catch((reason) => setError(reason instanceof Error ? reason.message : "Unable to audit workspace"));
  };
  useEffect(() => {
    setItems([]);
    void loadAudit();
  }, [accessToken, conversationId]);
  return <section className="workspace-data-tool"><header><div><ShieldCheck size={16} /><strong>Audit</strong><span>Git whitespace checks</span></div><span className="audit-count">{items.length} findings</span></header>{error ? <p className="workspace-error">{error}</p> : items.length ? <div className="audit-list">{items.map((item, index) => <article key={`${item.path}-${item.line}-${index}`}><strong>{item.path}{item.line ? `:${item.line}` : ""}</strong><p>{item.message}</p></article>)}</div> : <div className="workspace-empty"><ShieldCheck size={24} /><strong>No findings</strong><span>Workspace checks are clean.</span></div>}</section>;
}

async function loadWorkspaceEndpoint<T>(conversationId: string | undefined, accessToken: string | undefined, endpoint: string): Promise<T> {
  if (!conversationId || !accessToken) throw new Error("Select a persisted conversation with a workspace");
  const response = await fetch(`${getBackendURL()}/v1/conversations/${encodeURIComponent(conversationId)}/${endpoint}`, { headers: { Authorization: `Bearer ${accessToken}` } });
  if (!response.ok) throw new Error(await response.text());
  return response.json() as Promise<T>;
}

function diffPaths(value: string) {
  const paths = Array.from(value.matchAll(/^diff --git a\/(.+?) b\/(.+)$/gm)).flatMap((match) => [match[1], match[2]]);
  return Array.from(new Set(paths)).join(", ");
}

function diffForPath(value: string, target: string) {
  const chunks = value.split(/(?=^diff --git )/m);
  return chunks.find((chunk) => chunk.includes(`a/${target}`) || chunk.includes(`b/${target}`))?.trim() ?? "";
}

function ToolStarter({ onAdd, onCreateSideChat, showDebugTools = false }: { onAdd(kind: ToolKind): void; onCreateSideChat(): void; showDebugTools?: boolean }) {
  const kinds: ToolKind[] = ["terminal", ...(showDebugTools ? ["debug" as const] : []), "files", "diff", "chat"];
  return (
    <div className="tool-empty tool-starter">
      <div className="tool-starter-heading">
        <strong>Workspace tools</strong>
        <span>Open a tool to inspect and work with this conversation.</span>
      </div>
      <div className="tool-starter-actions" role="group" aria-label="New workspace tool tabs">
        {kinds.map((kind) => {
          const Icon = toolIcon(kind);
          const label = toolLabel(kind);
          return <button key={kind} type="button" onClick={() => kind === "chat" ? onCreateSideChat() : onAdd(kind)} aria-label={label} title={label}><Icon size={17} aria-hidden="true" /><span>{label}</span></button>;
        })}
      </div>
    </div>
  );
}

function toolLabel(kind: ToolKind) {
  return kind.charAt(0).toUpperCase() + kind.slice(1);
}

function toolIcon(kind: ToolKind) {
  if (kind === "browser") return Globe2;
  if (kind === "terminal") return TerminalIcon;
  if (kind === "files") return FolderOpen;
  if (kind === "diff") return FileCode2;
  if (kind === "audit") return ShieldCheck;
  if (kind === "chat") return MessageCircle;
  return Bug;
}

function normalizeUrl(value: string) {
  const trimmed = value.trim();
  if (!trimmed) return "";
  return /^https?:\/\//i.test(trimmed) ? trimmed : `https://${trimmed}`;
}
