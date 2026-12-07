import { ArrowDown, Bot, Check, CheckCircle2, ChevronRight, CircleAlert, Copy, Expand, File, FileDiff, FileMinus2, FilePenLine, FilePlus2, FileSearch, FolderOpen, GitBranch, History, Image, Info, LoaderCircle, Maximize2, Minimize2, MoreHorizontal, PanelLeft, PanelRight, PanelRightOpen, Pencil, Pin, PinOff, PlugZap, Plus, SquareTerminal, Trash2, Wrench } from "lucide-react";
import { memo, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import type { FileChangeBlockItem, RuntimeState, ToolActivity, TurnBlock } from "../state/runtimeReducer";
import { RenameConversationDialog, type ChatMessage, type WorkspaceConversation } from "./ConversationSidebar";
import { TextComposer, type ConversationDraft } from "./TextComposer";
import type { RuntimeConnectionState } from "../hooks/useRuntimeConnection";
import type { InputAttachment, SkillSummary } from "../client/contracts";
import type { MCPServerConfig } from "../client/contracts";
import type { PersonRecord } from "../client/conversationClient";
import { getDesktopAcpBridge, openDesktopWorkspace } from "../client/desktopAcp";
import type { ModelProviderConfig } from "../client/modelProviderClient";
import { WorkspaceDirectoryRow } from "./WorkspaceDirectoryRow";
import { ModelSelector } from "./ModelSelector";
import { useDismissableLayer } from "../hooks/useDismissableLayer";
import { useVirtualRows } from "../hooks/useVirtualRows";
import { refreshContextUsage } from "../client/contextUsage";
import { buildSelectedContextPrompt, selectedContextPreview, type SelectedContext } from "../client/selectionContext";
import { SelectionContextAction } from "./SelectionContextAction";
import { getBackendURL } from "../client/backendConfig";
import { imagePreviewSource } from "../client/messageAttachments";

interface ConversationPaneProps {
  conversation?: WorkspaceConversation;
  messages?: ChatMessage[];
  runtime: RuntimeState;
  connection: RuntimeConnectionState;
  isSaving: boolean;
  isRecording: boolean;
  voiceInputText?: string;
  asrAvailable?: boolean;
  asrUnavailableReason?: string;
  isTurnActive: boolean;
  hasTurnHandle: boolean;
  onOpenConversations(): void;
  onNewConversation(): void;
  onOpenTools(): void;
  toolsCollapsed: boolean;
  onToggleTools(): void;
  onStartRecording(manualPrefix: string): void;
  onStopRecording(): void;
  onCancelTurn(): void;
  permissionMode: "approval" | "full_access";
  onPermissionModeChange(mode: "approval" | "full_access"): void;
  onSendText(text: string, attachments?: InputAttachment[]): Promise<boolean>;
  editingMessage?: { id: string; text: string; attachments?: InputAttachment[] };
  onEditMessage(messageId: string): void;
  onCancelEdit(): void;
  onSubmitEdit?(messageId: string, text: string): Promise<boolean>;
  widthMode: "normal" | "wide" | "full";
  onWidthModeChange(mode: "normal" | "wide" | "full"): void;
  onModelChange(providerId: string, modelId: string, reasoningEffort: string): void;
  onForkMessage(messageId: string): void;
  onTogglePin?(id: string): void;
  onRename?(id: string, title: string): Promise<boolean>;
  onWorkspaceChange?(primaryWorkingDir: string, additionalWorkingDirs: string[]): Promise<boolean>;
  onConversationInstructionsChange?(instructions: string): Promise<boolean>;
  onProjectInstructionsChange?(instructions: string): Promise<boolean>;
  skills?: SkillSummary[];
  people?: PersonRecord[];
  accessToken?: string;
  conversationDraft?: ConversationDraft;
  onConversationDraftChange?(draft: ConversationDraft): void;
  conversationCreateError?: string;
  contextSystemPrompt?: string;
  contextMcpServers?: MCPServerConfig[];
  historyLoaded?: boolean;
  /** The server holds rows before the oldest cached one. */
  hasEarlierHistory?: boolean;
  loadingEarlierHistory?: boolean;
  onLoadEarlierHistory?(): void;
  /** File links in tool cards and change blocks open this tool tab. */
  onOpenToolTab?: OpenToolTab;
  selectedContext?: SelectedContext[];
  onAddSelectedContext?(context: SelectedContext): void;
  onStartSideChat?(context: SelectedContext): void;
  onRemoveSelectedContext?(id: string): void;
}

type OpenToolTab = (kind: "files" | "diff" | "terminal" | "browser" | "debug" | "audit", path?: string, turnChanges?: FileChangeBlockItem[]) => void;

interface WorkspaceDiffStatus {
  branch: string;
  additions: number;
  deletions: number;
  files: number;
}

export function ConversationPane({
  conversation,
  messages,
  runtime,
  connection,
  isSaving,
  isRecording,
  voiceInputText,
  asrAvailable = true,
  asrUnavailableReason,
  isTurnActive,
  hasTurnHandle,
  onOpenConversations,
  onNewConversation,
  onOpenTools,
  toolsCollapsed,
  onToggleTools,
  onStartRecording,
  onStopRecording,
  onCancelTurn,
  permissionMode,
  onPermissionModeChange,
  onSendText,
  editingMessage,
  onEditMessage,
  onCancelEdit,
  onSubmitEdit,
  widthMode,
  onWidthModeChange,
  onModelChange,
  onForkMessage,
  onTogglePin,
  onRename,
  onWorkspaceChange,
  onConversationInstructionsChange,
  onProjectInstructionsChange,
  skills = [],
  people = [],
  accessToken,
  conversationDraft,
  onConversationDraftChange,
  conversationCreateError,
  contextSystemPrompt = "",
  contextMcpServers = [],
  historyLoaded = true,
  hasEarlierHistory = false,
  loadingEarlierHistory = false,
  onLoadEarlierHistory,
  onOpenToolTab,
  selectedContext = [],
  onAddSelectedContext = () => undefined,
  onStartSideChat,
  onRemoveSelectedContext = () => undefined,
}: ConversationPaneProps) {
  const conversationMessages = messages ?? conversation?.messages ?? [];
  const latestUserMessageId = latestUserMessageID(conversationMessages);
  const latestAssistant = [...conversationMessages].reverse().find((message) => message.role === "assistant");
  const planBlocks = isTurnActive || runtime.turnId
    ? runtime.turnBlocks
    : latestAssistant?.blocks ?? [];
  const executionPlan = planBlocks.find((block): block is Extract<TurnBlock, { kind: "plan" }> => block.kind === "plan");
  const primaryWorkspace = conversation
    ? (conversation.primaryMode === "worktree" && conversation.primaryWorktreePath) || conversation.primaryWorkingDir
    : undefined;
  const streamRef = useRef<HTMLDivElement>(null);
  const followOutputRef = useRef(true);
  const virtual = useVirtualRows(conversationMessages, streamRef, 140, 6);
  // Restores where the user left this conversation's stream; the pane remounts
  // on every switch, so the memory must live outside it.
  const scrollMemoryRef = useRef<Record<string, number>>({});
  const scrollMemoryKey = conversation?.id ?? "draft";
  const [awayFromBottom, setAwayFromBottom] = useState(false);
  const updateFollow = (stream: HTMLDivElement) => {
    followOutputRef.current = stream.scrollHeight - stream.scrollTop - stream.clientHeight < FOLLOW_BOTTOM_DISTANCE;
    setAwayFromBottom(!followOutputRef.current);
  };
  const [modelState, setModelState] = useState(() => readConversationModel(conversation?.id ?? "", conversation));
  const [providers, setProviders] = useState<ModelProviderConfig[]>(readModelProviders);
  const [moreOpen, setMoreOpen] = useState(false);
  const [renaming, setRenaming] = useState(false);
  const [openWithOpen, setOpenWithOpen] = useState(false);
  const [openWithError, setOpenWithError] = useState("");
  const [elapsedNow, setElapsedNow] = useState(() => Date.now());
  const [workspaceStatus, setWorkspaceStatus] = useState<WorkspaceDiffStatus>({ branch: "", additions: 0, deletions: 0, files: 0 });
  const [workspaceStatusVisible, setWorkspaceStatusVisible] = useState(false);
  const [workspaceStatusDetailsOpen, setWorkspaceStatusDetailsOpen] = useState(false);
  const moreRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const refresh = () => setProviders(readModelProviders());
    window.addEventListener("models:providers-changed", refresh);
    window.addEventListener("storage", refresh);
    return () => {
      window.removeEventListener("models:providers-changed", refresh);
      window.removeEventListener("storage", refresh);
    };
  }, []);
  useEffect(() => setModelState(readConversationModel(conversation?.id ?? "", conversation)), [conversation]);
  useEffect(() => {
    setWorkspaceStatusVisible(false);
    setWorkspaceStatusDetailsOpen(false);
    setWorkspaceStatus({ branch: "", additions: 0, deletions: 0, files: 0 });
  }, [conversation?.id]);
  useEffect(() => {
    if (!conversation?.serverConversationId || !accessToken) {
      setWorkspaceStatus({ branch: "", additions: 0, deletions: 0, files: 0 });
      return;
    }
    let canceled = false;
    let timer: number | undefined;
    const load = async () => {
      try {
        const response = await fetch(`${getBackendURL()}/v1/conversations/${encodeURIComponent(conversation.serverConversationId!)}/diff`, {
          headers: { Authorization: `Bearer ${accessToken}` },
        });
        if (!response.ok) return;
        const value = await response.json() as Partial<WorkspaceDiffStatus>;
        if (!canceled) {
          setWorkspaceStatus({
            branch: typeof value.branch === "string" ? value.branch : "",
            additions: typeof value.additions === "number" ? value.additions : 0,
            deletions: typeof value.deletions === "number" ? value.deletions : 0,
            files: typeof value.files === "number" ? value.files : 0,
          });
        }
      } catch {
        // Workspace status is supplementary UI and should not affect the turn.
      }
    };
    void load();
    if (isTurnActive) {
      timer = window.setInterval(() => void load(), 1000);
    }
    return () => {
      canceled = true;
      if (timer !== undefined) window.clearInterval(timer);
    };
  }, [accessToken, conversation?.serverConversationId, isTurnActive]);
  // Save the current scroll position whenever it changes, so switching back
  // later restores the user's reading spot instead of resetting.
  useEffect(() => {
    const stream = streamRef.current;
    if (!stream) return;
    const save = () => { scrollMemoryRef.current[scrollMemoryKey] = stream.scrollTop; };
    stream.addEventListener("scroll", save);
    return () => {
      stream.removeEventListener("scroll", save);
      save();
    };
  }, [scrollMemoryKey]);
  // On switch: restore the remembered position when one exists, otherwise
  // start at the bottom (the newest message).
  useEffect(() => {
    // A drag floor applies to the conversation it was set in.
    setComposerHeight(0);
  }, [conversation?.id]);
  useLayoutEffect(() => {
    const stream = streamRef.current;
    if (!stream) return;
    const remembered = scrollMemoryRef.current[scrollMemoryKey];
    if (remembered !== undefined) {
      stream.scrollTop = remembered;
      followOutputRef.current = stream.scrollHeight - stream.scrollTop - stream.clientHeight < FOLLOW_BOTTOM_DISTANCE;
    } else {
      followOutputRef.current = true;
      virtual.scrollToBottom();
    }
    updateFollow(stream);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [conversation?.id]);
  useLayoutEffect(() => {
    const stream = streamRef.current;
    if (!stream || !historyLoaded) return;
    // History just arrived (or is cached): go to the newest message unless a
    // remembered position exists for this conversation.
    if (scrollMemoryRef.current[scrollMemoryKey] !== undefined) return;
    followOutputRef.current = true;
    virtual.scrollToBottom();
    updateFollow(stream);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [historyLoaded, conversationMessages.length, virtual.totalHeight]);
  // Sending a message starts a turn. The view goes to the newest message and
  // resumes following, even if the user had scrolled back into the history.
  useLayoutEffect(() => {
    const stream = streamRef.current;
    if (!stream || !isTurnActive) return;
    followOutputRef.current = true;
    virtual.scrollToBottom();
    updateFollow(stream);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isTurnActive]);
  useDismissableLayer(moreOpen, moreRef, () => { setMoreOpen(false); setOpenWithOpen(false); });
  useEffect(() => {
    if (!isTurnActive || !runtime.turnStartedAt) return;
    const timer = window.setInterval(() => setElapsedNow(Date.now()), 250);
    return () => window.clearInterval(timer);
  }, [isTurnActive, runtime.turnStartedAt]);
  useEffect(() => {
    const stream = streamRef.current;
    if (!stream) return;
    if (followOutputRef.current) virtual.scrollToBottom();
    // Content growing below the viewport does not fire a scroll event, so the
    // "at the bottom" state is re-evaluated whenever the stream content changes,
    // for example while the model is streaming or a processing block is opened.
    updateFollow(stream);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [conversationMessages, historyLoaded, runtime.turnBlocks, runtime.asrPartial]);
  // Growth that is not a React re-render of the stream, such as a processing
  // block being expanded, fires no scroll event and, in practice, no reliable
  // resize notification either. A <details> fires a native toggle event when it
  // opens or closes. It does not bubble, so the stream listens in the capture
  // phase to be told about every block inside it.
  useEffect(() => {
    const stream = streamRef.current;
    if (!stream) return;
    const handler = () => updateFollow(stream);
    stream.addEventListener("toggle", handler, true);
    return () => stream.removeEventListener("toggle", handler, true);
  }, [conversation?.id]);
  const activeProvider = providers.find((provider) => provider.id === modelState.providerId);
  const draftModelState = conversationDraft
    ? { providerId: conversationDraft.modelProviderId, model: conversationDraft.modelId, reasoningEffort: conversationDraft.reasoningEffort }
    : modelState;
  const draftProvider = providers.find((provider) => provider.id === draftModelState.providerId);
  const selectedModel = (conversation ? activeProvider : draftProvider)?.models.find((model) => model.id === (conversation ? modelState.model : draftModelState.model));
  const contextUsage = useMemo(() => refreshContextUsage(runtime.contextUsage, {
    systemPrompt: `${contextSystemPrompt}\n\n${buildSelectedContextPrompt(selectedContext)}`,
    messages: conversationMessages,
    mcpServers: contextMcpServers,
    skills,
    prompt: "",
    maxContextTokens: selectedModel?.maxContextTokens,
  }), [contextMcpServers, contextSystemPrompt, conversationMessages, runtime.contextUsage, selectedContext, selectedModel?.maxContextTokens, skills]);
  // The composer reports its natural content height (workspace panel, textarea
  // rows, toolbar). Start at the compact two-row size so the first render does
  // not reserve the old six-row height before measurement completes.
  const [composerContentHeight, setComposerContentHeight] = useState(97);
  // User-chosen minimum height via drag or arrow keys; 0 means content decides.
  const [composerHeight, setComposerHeight] = useState(0);
  const composerResizeStart = useRef({ pointerY: 0, height: 240 });
  const resizingComposer = useRef(false);
  useEffect(() => {
    const move = (event: PointerEvent) => {
      if (!resizingComposer.current) return;
      const next = Math.max(120, Math.min(460, composerResizeStart.current.height + composerResizeStart.current.pointerY - event.clientY));
      setComposerHeight(next);
    };
    const stop = () => { resizingComposer.current = false; document.body.style.cursor = ""; };
    document.addEventListener("pointermove", move);
    document.addEventListener("pointerup", stop);
    return () => { document.removeEventListener("pointermove", move); document.removeEventListener("pointerup", stop); };
  }, []);
  // The composer reports its form height; the shell adds its own vertical
  // padding (9px + 14px) so the form is never squeezed or pushed past the
  // window edge by a few pixels.
  const COMPOSER_SHELL_PADDING = 23;
  // Content height drives the size; dragging or arrow keys raise the floor.
  // No artificial floor: a floor above the real content (textarea + toolbar ≈
  // 97px) would reserve dead space above the cursor inside the composer.
  const composerDisplayHeight = Math.max(composerHeight, Math.min(composerContentHeight, 460)) + COMPOSER_SHELL_PADDING;
  const liveBlocks = mergeMissingToolBlocks(runtime.turnBlocks, runtime.toolActivities);
  const hasLiveOutput = Boolean(liveBlocks.length || runtime.assistantText || runtime.thoughtText || runtime.toolActivities.length);
  const alreadyPersisted = Boolean(runtime.turnId && conversationMessages.some((message) => message.turnId === runtime.turnId));
  const liveTurnAlreadyInMessages = conversationMessages.some((message) => message.role === "assistant"
    && (runtime.turnId ? message.turnId === runtime.turnId : true));
  const showLiveTurn = isTurnActive || (!liveTurnAlreadyInMessages && hasLiveOutput && !alreadyPersisted);
  const changeModelSelection = (providerId: string, model: string, reasoningEffort: string) => {
    const next = { providerId, model, reasoningEffort };
    if (!conversation && conversationDraft && onConversationDraftChange) {
      onConversationDraftChange({
        ...conversationDraft,
        modelProviderId: next.providerId,
        modelId: next.model,
        reasoningEffort: next.reasoningEffort,
      });
      return;
    }
    if (!conversation) return;
    setModelState(next);
    window.localStorage.setItem(`models.conversation.${conversation.id}`, JSON.stringify(next));
    onModelChange(next.providerId, next.model, next.reasoningEffort);
  };
  const changePermissionMode = (mode: "approval" | "full_access") => {
    if (!conversation && conversationDraft && onConversationDraftChange) {
      onConversationDraftChange({ ...conversationDraft, toolPermissionMode: mode });
      return;
    }
    onPermissionModeChange(mode);
  };
  return (
    <section className="conversation-stage" data-width={widthMode} aria-label="Agent conversation">
      <header className="conversation-header">
        <button className="icon-button mobile-panel-button" type="button" onClick={onOpenConversations} aria-label="Open conversations" title="Open conversations">
          <PanelLeft size={18} aria-hidden="true" />
        </button>
        <div className="conversation-heading">
          <strong>{conversation?.title ?? "New conversation"}</strong>
        </div>
        <div className="conversation-header-actions">
          <div className="conversation-more-wrap" ref={moreRef}>
            <button className="icon-button" type="button" onClick={() => setMoreOpen((open) => !open)} aria-expanded={moreOpen} aria-controls="conversation-more-menu" aria-label="More conversation actions" title="More actions"><MoreHorizontal size={19} aria-hidden="true" /></button>
            {conversation ? <button className="icon-button workspace-status-toggle" data-active={workspaceStatusVisible} type="button" onClick={() => { setWorkspaceStatusVisible((visible) => !visible); setWorkspaceStatusDetailsOpen(false); }} aria-pressed={workspaceStatusVisible} aria-label={workspaceStatusVisible ? "Hide workspace changes" : "Show workspace changes"} title={workspaceStatusVisible ? "Hide workspace changes" : "Show workspace changes"}><GitBranch size={17} aria-hidden="true" /></button> : null}
            {moreOpen ? <div className="conversation-more-menu" id="conversation-more-menu" role="menu">
              {conversation && onTogglePin ? <button className="conversation-more-item" type="button" role="menuitem" onClick={() => { setMoreOpen(false); onTogglePin(conversation.id); }}>
                {conversation.pinned ? <PinOff size={14} aria-hidden="true" /> : <Pin size={14} aria-hidden="true" />}<span>{conversation.pinned ? "取消置顶" : "置顶对话"}</span>
              </button> : null}
              {conversation && onRename ? <button className="conversation-more-item" type="button" role="menuitem" onClick={() => { setMoreOpen(false); setRenaming(true); }}>
                <Pencil size={14} aria-hidden="true" /><span>重命名</span>
              </button> : null}
              <span className="conversation-more-label">Conversation width</span>
              <div className="conversation-width-control" role="group" aria-label="Conversation width">
                <button className="conversation-width-option" data-active={widthMode === "normal"} type="button" onClick={() => { onWidthModeChange("normal"); setMoreOpen(false); }} aria-label="Normal conversation width" title="Normal width"><Minimize2 size={15} aria-hidden="true" /><span>Normal</span></button>
                <button className="conversation-width-option" data-active={widthMode === "wide"} type="button" onClick={() => { onWidthModeChange("wide"); setMoreOpen(false); }} aria-label="Wide conversation width" title="Wide width"><Expand size={15} aria-hidden="true" /><span>Wide</span></button>
                <button className="conversation-width-option" data-active={widthMode === "full"} type="button" onClick={() => { onWidthModeChange("full"); setMoreOpen(false); }} aria-label="Full conversation width" title="Full width"><Maximize2 size={15} aria-hidden="true" /><span>Full</span></button>
              </div>
              {getDesktopAcpBridge() && primaryWorkspace ? <div className="conversation-open-with">
                <button className="conversation-more-submenu-trigger" type="button" onClick={() => setOpenWithOpen((open) => !open)} aria-expanded={openWithOpen}>打开方式 <span aria-hidden="true">›</span></button>
                {openWithOpen ? <div className="conversation-more-submenu" role="menu">
                  {([
                    ["file-manager", "文件管理器"],
                    ["vscode", "VS Code"],
                    ["zed", "Zed"],
                    ["cursor", "Cursor"],
                    ["terminal", "终端"],
                  ] as const).map(([kind, label]) => <button key={kind} type="button" onClick={() => {
                    setOpenWithError("");
                    void openDesktopWorkspace(kind, primaryWorkspace).catch((reason: unknown) => setOpenWithError(reason instanceof Error ? reason.message : "打开失败"));
                  }}>{label}</button>)}
                  {openWithError ? <small role="alert">{openWithError}</small> : null}
                </div> : null}
              </div> : null}
            </div> : null}
          </div>
      {conversation ? <ConversationDetailsPopover conversation={conversation} accessToken={accessToken} onWorkspaceChange={onWorkspaceChange} onInstructionsChange={onConversationInstructionsChange} onProjectInstructionsChange={onProjectInstructionsChange} /> : null}
      {conversation && renaming ? <RenameConversationDialog conversation={conversation} onCancel={() => setRenaming(false)} onSave={async (title) => {
        const saved = await (onRename ? onRename(conversation.id, title) : Promise.resolve(false));
        if (saved) setRenaming(false);
        return saved;
      }} /> : null}
          {conversation ? <button className="icon-button conversation-tools-button conversation-tools-float" type="button" onClick={onToggleTools} aria-label={toolsCollapsed ? "Show tools" : "Hide tools"} title={toolsCollapsed ? "Show tools" : "Hide tools"}>
            {toolsCollapsed ? <PanelRightOpen size={18} aria-hidden="true" /> : <PanelRight size={18} aria-hidden="true" />}
          </button> : null}
        </div>
      </header>

      {workspaceStatusVisible && conversation ? <WorkspaceStatusCapsule status={workspaceStatus} plan={executionPlan} live={isTurnActive} detailsOpen={workspaceStatusDetailsOpen} onToggleDetails={() => setWorkspaceStatusDetailsOpen((open) => !open)} /> : null}

      <div className="message-stream" ref={streamRef} onScroll={(event) => { virtual.onScroll(); updateFollow(event.currentTarget); }} aria-live="polite">
        {conversation && !historyLoaded ? (
          <div className="conversation-history-loading" role="status" aria-live="polite">
            <LoaderCircle size={16} aria-hidden="true" />
            <span>正在加载对话</span>
          </div>
        ) : !conversation ? (
          <div className="conversation-empty">
            <span><Bot size={24} aria-hidden="true" /></span>
            <strong>New conversation</strong>
            <small>填写消息后，将创建一个新的对话。</small>
          </div>
        ) : conversationMessages.length === 0 && !isTurnActive ? (
          <div className="conversation-empty">
            <span><Bot size={24} aria-hidden="true" /></span>
            <strong>New conversation</strong>
          </div>
        ) : null}

        {hasEarlierHistory && conversation ? (
          <div className="load-earlier-history">
            <button className="secondary-button" type="button" onClick={() => onLoadEarlierHistory?.()} disabled={loadingEarlierHistory}>
              {loadingEarlierHistory ? <LoaderCircle size={14} aria-hidden="true" /> : <History size={14} aria-hidden="true" />}
              {loadingEarlierHistory ? "正在加载更早消息" : "加载更早的消息"}
            </button>
          </div>
        ) : null}

        {historyLoaded ? <>
          {/* Windowed rendering: rows are absolutely positioned inside a
              height-tall spacer; only the visible window (plus overscan) is
              mounted, so DOM size stays constant as history grows. The live
              turn stays outside the virtual list: it streams constantly and
              must never unmount mid-turn. */}
          <div className="virtual-rows" style={{ height: virtual.totalHeight }}>
            {virtual.visible.map((message) => <div
              className="virtual-row"
              key={message.id}
              ref={(element) => { if (element) virtual.measure(message.id, element); }}
              style={virtual.itemStyle(message.id)}
            >
              <MessageBubble
                message={message}
                hidePlan
                onFork={onForkMessage}
                onEdit={message.role === "user" && message.id === latestUserMessageId ? onEditMessage : undefined}
                isEditing={editingMessage?.id === message.id}
                onCancelEdit={onCancelEdit}
                onSubmitEdit={onSubmitEdit}
                onOpenToolTab={onOpenToolTab}
              />
            </div>)}
          </div>

          {showLiveTurn ? (
            <article className="live-turn" aria-live="polite">
              <header className="live-turn-header">
                <div className="live-turn-elapsed">用时 {formatElapsed(runtime.turnStartedAt ? elapsedNow - runtime.turnStartedAt : 0)}</div>
                <div className="live-turn-divider" />
              </header>
              <div className="live-turn-content">
                {hasLiveOutput ? <AgentResponseBlocks blocks={liveBlocks} live hidePlan fallbackText={runtime.assistantText} fallbackThought={runtime.thoughtText} onOpenToolTab={onOpenToolTab} /> : null}
                <LiveTurnStatus
                  status={runtime.status}
                  phase={runtime.phase}
                  hasOutput={Boolean(runtime.turnBlocks.length || runtime.assistantText || runtime.thoughtText)}
                  isThinking={runtime.phase === "busy" && !runtime.toolActivities.some((activity) => activity.status === "pending" || activity.status === "awaiting_approval")}
                  isToolProcessing={runtime.toolActivities.some((activity) => activity.status === "pending" || activity.status === "awaiting_approval")}
                  retry={lastRetryBlock(runtime.turnBlocks)}
                />
              </div>
            </article>
          ) : null}

        </> : null}
        <SelectionContextAction containerRef={streamRef} source="conversation" allowedSelector=".chat-message, .live-turn" onAdd={onAddSelectedContext} onStartSideChat={onStartSideChat} />
      </div>

      <footer className="conversation-composer-shell" style={{ height: composerDisplayHeight }}>
        <div className="composer-resize-handle" role="separator" aria-label="Resize message input" aria-orientation="horizontal" tabIndex={0} onPointerDown={(event) => {
          event.preventDefault();
          event.currentTarget.setPointerCapture?.(event.pointerId);
          composerResizeStart.current = { pointerY: event.clientY, height: composerDisplayHeight };
          resizingComposer.current = true;
          document.body.style.cursor = "row-resize";
        }} onKeyDown={(event) => { if (event.key === "ArrowUp" || event.key === "ArrowDown") { event.preventDefault(); setComposerHeight((current) => Math.max(120, Math.min(460, current + (event.key === "ArrowUp" ? 20 : -20)))); } }}><span /></div>
        {awayFromBottom ? <button type="button" className="scroll-to-latest" aria-label="Scroll to latest message" title="回到底部"
          onClick={() => {
            const stream = streamRef.current;
            if (!stream) return;
            followOutputRef.current = true;
            setAwayFromBottom(false);
            virtual.scrollToBottom();
          }}>
          <ArrowDown size={16} aria-hidden="true" />
        </button> : null}
        <TextComposer
          errors={runtime.errors}
          disabled={isSaving || connection.phase !== "online"}
          status={isTurnActive ? runtime.status : connection.phase === "online" ? runtime.status : connection.status}
          statusPhase={isTurnActive ? runtime.phase : connection.phase === "online" ? runtime.phase : connection.phase === "offline" ? "error" : "busy"}
          isTurnActive={isTurnActive}
          isRecording={isRecording}
          voiceInputText={voiceInputText}
          asrAvailable={asrAvailable}
          asrUnavailableReason={asrUnavailableReason}
          hasTurnHandle={hasTurnHandle}
          onStartRecording={onStartRecording}
          onStopRecording={onStopRecording}
          onCancelTurn={onCancelTurn}
          onContentHeightChange={setComposerContentHeight}
          permissionMode={permissionMode}
          onPermissionModeChange={changePermissionMode}
          onSend={onSendText}
          skills={skills}
          people={people}
          accessToken={accessToken}
          conversationDraft={!conversation ? conversationDraft : undefined}
          onConversationDraftChange={!conversation ? onConversationDraftChange : undefined}
          selectedContext={selectedContext}
          onRemoveSelectedContext={onRemoveSelectedContext}
          contextUsage={contextUsage}
          contextCompaction={runtime.contextCompaction}
          error={conversationCreateError}
          modelControls={providers.length ? <ModelSelector
            providers={providers}
            providerId={conversation ? modelState.providerId : draftModelState.providerId}
            modelId={conversation ? modelState.model : draftModelState.model}
            reasoningEffort={conversation ? modelState.reasoningEffort : draftModelState.reasoningEffort}
            disabled={isTurnActive}
            ariaLabel="Conversation model"
            onChange={changeModelSelection}
          /> : undefined}
        />
      </footer>
    </section>
  );
}

// How far above the newest message the view may sit and still count as "at the
// bottom". Beyond this the scroll-to-latest button appears and new output is no
// longer followed. It is generous on purpose: following should only stop when
// the user has clearly scrolled back into the conversation.
export const FOLLOW_BOTTOM_DISTANCE = 320;

function LiveTurnStatus({ status, phase, hasOutput, isThinking, isToolProcessing, retry }: { status: string; phase: RuntimeState["phase"]; hasOutput: boolean; isThinking: boolean; isToolProcessing: boolean; retry?: Extract<TurnBlock, { kind: "retry" }> }) {
  const label = retry ? `${retry.message} ${retry.attempt}/${retry.maxAttempts}` : liveStatusLabel(status, phase, isThinking, isToolProcessing);
  return (
    <div className="live-turn-status" data-has-output={hasOutput} data-active={retry ? "true" : undefined} role="status" aria-live="polite">
      <span className={retry ? "activity-shimmer" : undefined}>{label}</span>
      <span className="live-turn-status-dots" aria-hidden="true"><i /><i /><i /></span>
    </div>
  );
}

function lastRetryBlock(blocks: TurnBlock[]) {
  const last = blocks[blocks.length - 1];
  return last?.kind === "retry" ? last : undefined;
}

function liveStatusLabel(status: string, phase: RuntimeState["phase"], isThinking: boolean, isToolProcessing: boolean) {
  const normalized = status.toLowerCase();
  if (normalized.includes("opening realtime") || normalized.includes("connect")) return "Connecting";
  if (isToolProcessing) return "Processing tool call";
  if (isThinking) return "Processing";
  if (normalized.includes("think") || normalized.includes("reason")) return "Processing";
  if (normalized.includes("tool") || normalized.includes("approv")) return "Processing tool call";
  if (normalized.includes("prepar")) return "Loading";
  if (normalized.includes("send")) return "Processing";
  if (phase === "busy") return "Processing";
  return status || "Processing";
}

function ToolActivityCard({ activity, onOpenToolTab }: { activity: RuntimeState["toolActivities"][number]; onOpenToolTab?: OpenToolTab }) {
	if (activity.name === "spawn_subagent" || activity.name === "wait_subagent" || activity.name === "cancel_subagent" || activity.name === "list_subagents") {
		return <SubagentActivityCard activity={activity} />;
	}
	const status = activity.status;
  const isRunning = status === "pending";
  const { Icon, category } = toolCategory(activity.name);
  const label = status === "awaiting_approval" ? "Waiting for approval" : status === "pending" ? "Running" : status === "completed" ? "Completed" : "Failed";
  const args = "arguments" in activity && activity.arguments !== undefined ? JSON.stringify(activity.arguments, null, 2) : "";
  const shellCommand = activity.name === "run_shell" && "arguments" in activity && activity.arguments && typeof activity.arguments === "object" && "command" in activity.arguments && typeof activity.arguments.command === "string"
    ? activity.arguments.command
    : "";
  const summary = toolActivitySummary(activity.name, activity.arguments);
  const patchFiles = activity.name === "apply_patch" && "result" in activity && activity.result ? parsePatchResult(activity.result.content) : undefined;
  const headline = patchFiles?.length
    ? `编辑文件 · ${patchFiles.length} 个文件 ${patchFiles.length <= 3 ? patchFiles.map((file) => file.path.split("/").pop()).join("、") : ""}`.trim()
    : summary;
  return <article className="tool-activity-card" data-status={status}>
    <details>
      <summary className="tool-activity-summary">
        <Icon className={`tool-activity-icon tool-activity-icon-${category}`} size={15} aria-hidden="true" />
        <strong className={isRunning ? "activity-shimmer" : undefined} title={summary}>{headline}</strong>
        {patchFiles?.length ? <span className="tool-activity-delta">
          <span className="file-change-add">+{patchFiles.reduce((total, file) => total + file.additions, 0)}</span>
          <span className="file-change-delete">-{patchFiles.reduce((total, file) => total + file.deletions, 0)}</span>
        </span> : null}
        <ToolActivityStatusIcon status={status} label={label} />
        <ChevronRight className="tool-activity-chevron" size={15} aria-hidden="true" />
      </summary>
      <div className="tool-activity-details">
        {shellCommand ? <CopyablePre label="Command" text={`$ ${shellCommand}`}><code>$ {shellCommand}</code></CopyablePre> : null}
        {"description" in activity && activity.description ? <p>{activity.description}</p> : null}
        {patchFiles?.length ? <ul className="patch-file-list">
          {patchFiles.map((file) => <li key={`${file.status}-${file.path}`}>
            <span className={`patch-file-status patch-file-status-${file.status.toLowerCase()}`}>{file.status}</span>
              <button type="button" className="patch-file-link" title={file.path} onClick={() => onOpenToolTab?.("diff", file.path)}>
              {file.moveFrom ? <>{file.moveFrom} → {file.path}</> : file.path}
            </button>
            <span className="patch-file-count"><span className="file-change-add">+{file.additions}</span><span className="file-change-delete">-{file.deletions}</span></span>
          </li>)}
        </ul> : null}
        {!shellCommand && args ? <CopyablePre label="Input" text={args}>{args}</CopyablePre> : null}
        {"result" in activity && activity.result ? <CopyablePre label="Output" text={activity.result.content}>{activity.result.content}</CopyablePre> : null}
      </div>
    </details>
	</article>;
}

// apply_patch results carry one line per file: a leading JSON object with the
// path and +/- counts, then a human-readable tail. Parse the JSON heads only;
// older results without them fall back to nothing (the plain output still
// shows below).
interface PatchFileSummary { status: string; path: string; moveFrom?: string; additions: number; deletions: number }
export function parsePatchResult(content: string): PatchFileSummary[] {
  const files: PatchFileSummary[] = [];
  for (const line of content.split("\n")) {
    const trimmed = line.trim();
    if (!trimmed.startsWith("{")) continue;
    try {
      const parsed = JSON.parse(trimmed.slice(0, trimmed.indexOf("}") + 1)) as Partial<PatchFileSummary>;
      if (typeof parsed.path !== "string" || typeof parsed.status !== "string") continue;
      files.push({
        status: parsed.status,
        path: parsed.path,
        moveFrom: typeof parsed.moveFrom === "string" ? parsed.moveFrom : undefined,
        additions: Number(parsed.additions) || 0,
        deletions: Number(parsed.deletions) || 0,
      });
    } catch { /* not one of our summary lines */ }
  }
  return files;
}

function BranchArrowIcon({ size = 14 }: { size?: number }) {
  return <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="square" strokeLinejoin="miter" aria-hidden="true">
    <path d="M2.5 10H7" />
    <path d="M7 10L11 6L16.5 2.5" />
    <path d="M16.5 2.5L13.6 1.9M16.5 2.5L15.9 5.4" />
    <path d="M7 10L10 14L14.5 17.5" />
    <path d="M14.5 17.5L11.5 17.9M14.5 17.5L14.1 14.5" />
  </svg>;
}

function ToolActivityStatusIcon({ status, label }: { status: RuntimeState["toolActivities"][number]["status"]; label: string }) {
  const className = status === "pending"
    ? "tool-activity-status-icon tool-activity-status-icon-pending"
    : status === "failed"
      ? "tool-activity-status-icon tool-activity-status-icon-failed"
      : status === "awaiting_approval"
        ? "tool-activity-status-icon tool-activity-status-icon-awaiting"
        : "tool-activity-status-icon tool-activity-status-icon-completed";
  const Icon = status === "pending" ? LoaderCircle : status === "completed" ? CheckCircle2 : CircleAlert;
  return <span className="tool-activity-status" data-label={label} role="img" aria-label={label} title={label}><Icon className={className} size={15} aria-hidden="true" /></span>;
}

function toolCategory(name: string) {
  const normalized = name.toLowerCase();
  if (normalized.startsWith("mcp__") || normalized.includes("mcp")) return { category: "mcp", Icon: PlugZap };
  if (normalized === "read_file" || normalized.startsWith("read_") || normalized.includes("list_")) return { category: "read", Icon: FileSearch };
  if (normalized === "write_file" || normalized.startsWith("write_") || normalized.includes("create_") || normalized.includes("update_")) return { category: "write", Icon: FilePenLine };
  if (normalized === "apply_patch" || normalized.includes("patch")) return { category: "patch", Icon: FileDiff };
  if (normalized === "run_shell" || normalized.includes("shell")) return { category: "shell", Icon: SquareTerminal };
  return { category: "builtin", Icon: Wrench };
}

function toolActivitySummary(name: string, argumentsValue: unknown) {
  const args = argumentsValue && typeof argumentsValue === "object" ? argumentsValue as Record<string, unknown> : {};
  const normalized = name.toLowerCase();
  if (normalized === "run_shell") return "执行 run_shell";
  if ((normalized === "read_file" || normalized === "write_file") && typeof args.path === "string") {
    return `${normalized === "read_file" ? "读取" : "写入"} ${args.path}`;
  }
  if (normalized === "apply_patch") return "编辑文件";
  if (normalized.startsWith("mcp__") || normalized.includes("mcp")) return `MCP · ${name}`;
  return `执行 ${name}`;
}

function SubagentActivityCard({ activity }: { activity: RuntimeState["toolActivities"][number] }) {
	const status = activity.status;
	const result = "result" in activity && activity.result ? parseSubagentPayload(activity.result.content) : undefined;
	const input = "arguments" in activity && activity.arguments && typeof activity.arguments === "object" ? activity.arguments as Record<string, unknown> : undefined;
	const role = typeof result?.role === "string" ? result.role : typeof input?.role === "string" ? input.role : "子 Agent";
	const task = typeof result?.task === "string" ? result.task : typeof input?.task === "string" ? input.task : "";
	const label = status === "pending" ? "Running" : status === "awaiting_approval" ? "Waiting for approval" : status === "completed" ? (result?.status === "completed" ? "Completed" : "Updated") : "Failed";
	return <article className="tool-activity-card subagent-activity-card" data-status={status}>
		<details>
			<summary className="tool-activity-summary"><Bot size={16} aria-hidden="true" /><strong>{role}</strong><ToolActivityStatusIcon status={status} label={label} /><ChevronRight className="tool-activity-chevron" size={15} aria-hidden="true" /></summary>
			<div className="tool-activity-details">
				{task ? <p className="subagent-task">{task}</p> : null}
				{typeof result?.result === "string" && result.result ? <div className="subagent-result"><AgentMarkdown text={result.result} /></div> : null}
				{input ? <CopyablePre label="Input" text={JSON.stringify(input, null, 2)}>{JSON.stringify(input, null, 2)}</CopyablePre> : null}{"result" in activity && activity.result ? <CopyablePre label="Output" text={activity.result.content}>{activity.result.content}</CopyablePre> : null}
			</div>
		</details>
	</article>;
}

function parseSubagentPayload(value: string): Record<string, unknown> | undefined {
	try {
		const parsed = JSON.parse(value) as unknown;
		return parsed && typeof parsed === "object" ? parsed as Record<string, unknown> : undefined;
	} catch {
		return undefined;
	}
}

export function AgentResponseBlocks({ blocks, live = false, hidePlan = false, fallbackText = "", fallbackThought = "", onOpenToolTab }: { blocks: TurnBlock[]; live?: boolean; hidePlan?: boolean; fallbackText?: string; fallbackThought?: string; onOpenToolTab?: OpenToolTab }) {
  const fileChanges = blocks.filter((block): block is Extract<TurnBlock, { kind: "file_changes" }> => block.kind === "file_changes");
  const plan = hidePlan ? undefined : blocks.find((block): block is Extract<TurnBlock, { kind: "plan" }> => block.kind === "plan");
  const responseBlocks = blocks.filter((block) => block.kind !== "file_changes" && block.kind !== "plan");
  const lastToolIndex = responseBlocks.reduce((lastIndex, block, index) => block.kind === "tool" ? index : lastIndex, -1);
  const hasThoughtBlock = responseBlocks.some((block) => block.kind === "thought");
  const hasTextBlock = responseBlocks.some((block) => block.kind === "text");
  const processing: TurnBlock[] = [
    ...(fallbackThought.trim() && !hasThoughtBlock ? [{ kind: "thought" as const, text: fallbackThought }] : []),
    ...(live
      ? responseBlocks
      : responseBlocks.filter((block, index) => block.kind !== "text" || index <= lastToolIndex)),
  ];
  const finalTextParts = live
    ? []
    : responseBlocks.flatMap((block, index) => block.kind === "text" && index > lastToolIndex ? [block.text] : []);
  const blockText = finalTextParts.join("\n\n").trim();
  const finalText = blockText || (!hasTextBlock && !live ? fallbackText.trim() : "");
  return (
    <>
      {processing.length || plan ? <AgentProcessingBlocks blocks={processing} plan={plan} live={live} onOpenToolTab={onOpenToolTab} /> : null}
      {finalText.trim() ? <AgentFinalResult text={finalText} live={live} onOpenToolTab={onOpenToolTab} /> : null}
      {fileChanges.map((block, index) => <FileChangesBlock block={block} key={`file-changes-${index}`} onOpenToolTab={onOpenToolTab} />)}
    </>
  );
}

function AgentProcessingBlocks({ blocks, plan, live, onOpenToolTab }: { blocks: TurnBlock[]; plan?: Extract<TurnBlock, { kind: "plan" }>; live: boolean; onOpenToolTab?: OpenToolTab }) {
  const [open, setOpen] = useState(live);
  const hasNonThoughtBlock = Boolean(plan) || blocks.some((block) => block.kind !== "thought");
  const activeToolName = blocks.reduce<string | undefined>((name, block) => block.kind === "tool" && block.activity.status === "pending" ? block.activity.name : name, undefined);
  return (
    <details className="agent-processing" open={open} onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary><ChevronRight className="agent-processing-chevron" size={14} aria-hidden="true" /><span>{hasNonThoughtBlock ? "处理过程" : "思考过程"}</span><small>{live ? "进行中" : `${blocks.length} 项`}</small>{activeToolName ? <small className="agent-processing-active-tool activity-shimmer">{activeToolName}</small> : null}</summary>
      <div className="agent-processing-content">
        {plan ? <PlanProgressBlock plan={plan} live={live} /> : null}
        {blocks.map((block, index) => {
          if (block.kind === "tool") return <ToolActivityCard activity={block.activity} key={`tool-${block.activity.id}-${index}`} onOpenToolTab={onOpenToolTab} />;
          if (block.kind === "retry") {
            return (
              <div className="message-retry" key={`retry-${block.attempt}-${index}`}>
                <LoaderCircle size={14} aria-hidden="true" className={live ? "spin" : undefined} />
                <span>{block.message} {block.attempt}/{block.maxAttempts}</span>
              </div>
            );
          }
          if (block.kind === "file_changes" || block.kind === "plan") return null;
          if (block.kind === "text") {
            return (
              <div className="agent-processing-message" key={`text-${index}`}>
                <div className="message-markdown"><AgentMarkdown text={block.text} onOpenFile={(path) => onOpenToolTab?.("files", path)} /></div>
              </div>
            );
          }
          if (block.kind !== "thought") return null;
          return (
            <ThoughtBlock key={`thought-${index}`} text={block.text} labeled={hasNonThoughtBlock} live={live} />
          );
        })}
      </div>
    </details>
  );
}

// 思考过程正文限高滚动。实时输出时跟随到最新一行，但用户往上翻看后不再抢滚动位置。
function ThoughtBlock({ text, labeled, live }: { text: string; labeled: boolean; live: boolean }) {
  const bodyRef = useRef<HTMLDivElement>(null);
  const followRef = useRef(true);
  useLayoutEffect(() => {
    const body = bodyRef.current;
    if (!live || !body || !followRef.current) return;
    body.scrollTop = body.scrollHeight;
  }, [live, text]);
  return (
    <div className="agent-processing-thought">
      {labeled ? <div className="agent-processing-label">思考过程</div> : null}
      <div className="message-markdown" ref={bodyRef} onScroll={(event) => {
        const body = event.currentTarget;
        followRef.current = body.scrollHeight - body.scrollTop - body.clientHeight < 24;
      }}><AgentMarkdown text={text} /></div>
    </div>
  );
}

function PlanProgressBlock({ plan, live }: { plan: Extract<TurnBlock, { kind: "plan" }>; live: boolean }) {
  const completed = plan.steps.filter((step) => step.status === "completed" || step.status === "skipped").length;
  const total = plan.steps.length;
  const percent = total ? Math.round((completed / total) * 100) : 0;
  return (
    <section className="agent-plan-block" aria-label="执行计划">
      <header>
        <div><strong>执行计划</strong><span>{completed}/{total}</span></div>
        <span>{live ? "进行中" : `${percent}%`}</span>
      </header>
      <div className="agent-plan-track" aria-label={`计划进度 ${percent}%`}><span style={{ width: `${percent}%` }} /></div>
      <ol className="agent-plan-steps">
        {plan.steps.map((step) => (
          <li key={step.id} data-status={step.status} data-current={plan.currentStepId === step.id}>
            <span className="agent-plan-marker" aria-hidden="true" />
            <div><strong>{step.title}</strong>{step.detail ? <small>{step.detail}</small> : null}</div>
          </li>
        ))}
      </ol>
      {plan.note ? <p className="agent-plan-note">{plan.note}</p> : null}
    </section>
  );
}

function AgentFinalResult({ text, live = false, onOpenToolTab }: { text: string; live?: boolean; onOpenToolTab?: OpenToolTab }) {
  return (
    <div className={`agent-final-result${live ? " live-output-block" : ""}`}>
      <div className="message-markdown"><AgentMarkdown text={text} onOpenFile={(path) => onOpenToolTab?.("files", path)} /></div>
    </div>
  );
}

// Memoized: streamed text grows token by token and every bubble re-render
// would otherwise re-parse the entire markdown from scratch.
const AgentMarkdown = memo(function AgentMarkdown({ text, onOpenFile }: { text: string; onOpenFile?: (path: string) => void }) {
  return <ReactMarkdown
    remarkPlugins={[remarkGfm]}
    components={{
      pre: ({ children }) => <div className="copyable-code-block">
        <CopyButton text={markdownText(children)} label="Copy code" />
        <pre>{children}</pre>
      </div>,
      code: (props) => {
        const { children, className, ...rest } = props;
        const value = markdownText(children).trim();
        const path = !className ? workspacePathFromHref(value) : undefined;
        if (path && onOpenFile) {
          return <button className="workspace-file-inline-link" type="button" onClick={() => onOpenFile(path)} title={`打开文件 ${path}`}><code {...rest}>{children}</code></button>;
        }
        return <code className={className} {...rest}>{children}</code>;
      },
      a: ({ href, children, ...props }) => {
        const path = workspacePathFromHref(href);
        return <a {...props} href={href} onClick={(event) => {
          if (!path || !onOpenFile) return;
          event.preventDefault();
          onOpenFile(path);
        }}>{children}</a>;
      },
    }}
  >{text}</ReactMarkdown>;
});

function workspacePathFromHref(href?: string) {
  const value = href?.trim();
  if (!value || value.startsWith("#") || /^[a-z][a-z0-9+.-]*:/i.test(value)) return undefined;
  const path = decodeURIComponent(value.split("#", 1)[0]).replace(/^\.\//, "");
  return path || undefined;
}

function markdownText(value: unknown): string {
  if (typeof value === "string" || typeof value === "number") return String(value);
  if (Array.isArray(value)) return value.map(markdownText).join("");
  if (value && typeof value === "object" && "props" in value) {
    return markdownText((value as { props?: { children?: unknown } }).props?.children);
  }
  return "";
}

function CopyButton({ text, label }: { text: string; label: string }) {
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await copyText(text);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1200);
    } catch {
      setCopied(false);
    }
  };
  return <button className="copy-content-button" type="button" onClick={() => void copy()} aria-label={copied ? "Copied" : label} title={copied ? "Copied" : label}>
    {copied ? <Check size={13} aria-hidden="true" /> : <Copy size={13} aria-hidden="true" />}
  </button>;
}

// Long tool outputs would put every past output's full text into the DOM at
// once. Keep a preview inline and render the rest only on explicit request.
const TOOL_OUTPUT_COLLAPSE_CHARS = 2000;

function CopyablePre({ label, text, children }: { label: string; text: string; children: ReactNode }) {
  return <div className="copyable-tool-output">
    <strong>{label}</strong>
    <CopyButton text={text} label={`Copy ${label.toLowerCase()}`} />
    <LongOutput text={text}>{children}</LongOutput>
  </div>;
}

async function copyText(text: string) {
  if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return;
    } catch {
      // Fall through to the DOM clipboard path used by embedded desktop views.
    }
  }
  const input = document.createElement("textarea");
  input.value = text;
  input.setAttribute("readonly", "true");
  input.style.position = "fixed";
  input.style.opacity = "0";
  document.body.appendChild(input);
  input.select();
  const copied = document.execCommand("copy");
  input.remove();
  if (!copied) throw new Error("Clipboard is unavailable");
}

function LongOutput({ text, children }: { text: string; children: ReactNode }) {
  const [expanded, setExpanded] = useState(false);
  const collapsible = text.length > TOOL_OUTPUT_COLLAPSE_CHARS;
  if (!collapsible) return <pre>{children}</pre>;
  const preview = text.slice(0, TOOL_OUTPUT_COLLAPSE_CHARS);
  return <div className="collapsible-tool-output">
    <pre>{preview}…</pre>
    <button className="secondary-button tool-output-expand" type="button" onClick={() => setExpanded((current) => !current)}>
      {expanded ? "收起输出" : `展开全部 ${text.length.toLocaleString()} 字符`}
    </button>
    {expanded ? <pre>{children}</pre> : null}
  </div>;
}

function FileChangesBlock({ block, onOpenToolTab }: { block: Extract<TurnBlock, { kind: "file_changes" }>; onOpenToolTab?: OpenToolTab }) {
  return (
    <section className="file-changes-block" aria-label="本轮文件修改">
      <header>
        <div><FileDiff size={16} aria-hidden="true" /><strong>本轮修改</strong><span>{block.files.length} 个文件</span></div>
        <div className="file-changes-summary"><span className="file-change-add">+{block.additions}</span><span className="file-change-delete">-{block.deletions}</span></div>
      </header>
      <div className="file-changes-list">
        {block.files.map((file) => {
          const Icon = file.status === "added" ? FilePlus2 : file.status === "deleted" ? FileMinus2 : FileDiff;
          return (
            <div className="file-change-item" key={`${file.status}-${file.path}`}>
              <button type="button" className="file-change-open" onClick={() => onOpenToolTab?.("diff", file.path, block.files)} title={`在 Diff 中打开 ${file.path}`}>
                <Icon size={14} aria-hidden="true" />
                <span className="file-change-path">{file.path}</span>
                <span className="file-change-count"><span className="file-change-add">+{file.additions}</span><span className="file-change-delete">-{file.deletions}</span></span>
              </button>
            </div>
          );
        })}
      </div>
    </section>
  );
}

function WorkspaceStatusCapsule({ status, plan, live, detailsOpen, onToggleDetails }: { status: WorkspaceDiffStatus; plan?: Extract<TurnBlock, { kind: "plan" }>; live: boolean; detailsOpen: boolean; onToggleDetails(): void }) {
  return (
    <div className="workspace-status-float" data-details-open={detailsOpen}>
      <div className="workspace-status-capsule">
        <GitBranch size={14} aria-hidden="true" />
        <span className="workspace-status-branch">{status.branch || "detached"}</span>
        <span className="workspace-status-add">+{status.additions}</span>
        <span className="workspace-status-delete">-{status.deletions}</span>
        {plan ? <span className="workspace-status-plan">执行计划 {plan.steps.filter((step) => step.status === "completed" || step.status === "skipped").length}/{plan.steps.length}</span> : null}
        <button className="icon-button" type="button" onClick={onToggleDetails} aria-expanded={detailsOpen} aria-label={detailsOpen ? "Collapse workspace changes" : "Expand workspace changes"} title={detailsOpen ? "Collapse details" : "Expand details"}>{detailsOpen ? <Minimize2 size={14} aria-hidden="true" /> : <Maximize2 size={14} aria-hidden="true" />}</button>
      </div>
      {detailsOpen ? <div className="workspace-status-details">
        <strong>工作区变更</strong>
        <span>分支：{status.branch || "detached"}</span>
        <span>变更文件：{status.files}</span>
        <span><i className="workspace-status-add">+{status.additions}</i> 新增行 · <i className="workspace-status-delete">-{status.deletions}</i> 删除行</span>
        {plan ? <PlanProgressBlock plan={plan} live={live} /> : null}
      </div> : null}
    </div>
  );
}

function ConversationDetailsPopover({ conversation, accessToken, onWorkspaceChange, onInstructionsChange, onProjectInstructionsChange }: { conversation: WorkspaceConversation; accessToken?: string; onWorkspaceChange?: (primaryWorkingDir: string, additionalWorkingDirs: string[]) => Promise<boolean>; onInstructionsChange?: (instructions: string) => Promise<boolean>; onProjectInstructionsChange?: (instructions: string) => Promise<boolean> }) {
  const [open, setOpen] = useState(false);
  const [editing, setEditing] = useState(false);
  const [primaryWorkingDir, setPrimaryWorkingDir] = useState(conversation.primaryWorkingDir ?? "");
  const [additionalWorkingDirs, setAdditionalWorkingDirs] = useState(conversation.additionalWorkingDirs?.filter(Boolean) ?? []);
  const [saving, setSaving] = useState(false);
  const [instructions, setInstructions] = useState(conversation.customInstructions ?? "");
  const [projectInstructions, setProjectInstructions] = useState("");
  const detailsRef = useRef<HTMLDivElement>(null);
  const additionalModes = conversation.additionalModes ?? [];

  useDismissableLayer(open, detailsRef, () => setOpen(false));
  useEffect(() => {
    setPrimaryWorkingDir(conversation.primaryWorkingDir ?? "");
    setAdditionalWorkingDirs(conversation.additionalWorkingDirs?.filter(Boolean) ?? []);
    setEditing(false);
    setInstructions(conversation.customInstructions ?? "");
  }, [conversation.id, conversation.primaryWorkingDir, conversation.additionalWorkingDirs, conversation.customInstructions]);
  useEffect(() => {
    if (!open || !onProjectInstructionsChange || !conversation.primaryWorkingDir) return;
    void fetch(`${getBackendURL()}/v1/project-instructions?path=${encodeURIComponent(conversation.primaryWorkingDir)}`, {
      headers: accessToken ? { Authorization: `Bearer ${accessToken}` } : undefined,
    }).then((response) => response.ok ? response.json() as Promise<{ instructions?: string }> : Promise.reject(new Error("load failed")))
      .then((value) => setProjectInstructions(value.instructions ?? ""))
      .catch(() => undefined);
  }, [accessToken, conversation.primaryWorkingDir, onProjectInstructionsChange, open]);

  const saveWorkspace = async () => {
    if (!onWorkspaceChange) return;
    setSaving(true);
    try {
      if (await onWorkspaceChange(primaryWorkingDir.trim(), additionalWorkingDirs.map((path) => path.trim()).filter(Boolean))) {
        setEditing(false);
      }
    } finally {
      setSaving(false);
    }
  };

  const saveInstructions = async () => {
    if (!onInstructionsChange) return;
    setSaving(true);
    try {
      if (await onInstructionsChange(instructions)) setEditing(false);
    } finally {
      setSaving(false);
    }
  };

  const saveProjectInstructions = async () => {
    if (!onProjectInstructionsChange) return;
    setSaving(true);
    try {
      await onProjectInstructionsChange(projectInstructions);
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="conversation-details-wrap" ref={detailsRef}>
      <button className="icon-button" type="button" onClick={() => setOpen((visible) => !visible)} aria-expanded={open} aria-controls="conversation-details" aria-label="Conversation details" title="Conversation details"><Info size={18} aria-hidden="true" /></button>
      <section className="conversation-details-popover" data-open={open} id="conversation-details" role="dialog" aria-label="Conversation details" aria-hidden={!open}>
        <header><strong>Conversation details</strong>{onWorkspaceChange || onInstructionsChange || onProjectInstructionsChange ? <button className="icon-button" type="button" onClick={() => setEditing((value) => !value)} aria-label={editing ? "Close conversation settings" : "Edit conversation settings"} title={editing ? "Close conversation settings" : "Edit conversation settings"}><Pencil size={15} /></button> : null}</header>
        <dl>
          <div><dt>ID</dt><dd>{conversation.serverConversationId ?? conversation.id}</dd></div>
          {conversation.serverConversationId && conversation.serverConversationId !== conversation.id ? <div><dt>Local ID</dt><dd>{conversation.id}</dd></div> : null}
        </dl>
        {editing ? <div className="conversation-workspace-editor">
          {onInstructionsChange ? <label className="conversation-instructions-field"><span>对话自定义指令</span><textarea rows={5} value={instructions} onChange={(event) => setInstructions(event.target.value)} placeholder="仅对当前对话生效，优先级高于项目和用户指令。" /></label> : null}
          {onProjectInstructionsChange ? <label className="conversation-instructions-field"><span>项目自定义指令</span><textarea rows={5} value={projectInstructions} onChange={(event) => setProjectInstructions(event.target.value)} placeholder="对该项目下的对话生效，优先级低于当前对话指令。" /></label> : null}
          <WorkspaceDirectoryRow
            accessToken={accessToken}
            directory={primaryWorkingDir}
            label="Primary directory"
            primary
            showWorktree={false}
            onDirectoryChange={setPrimaryWorkingDir}
            trailing={<button className="composer-add-directory" type="button" onClick={() => setAdditionalWorkingDirs((current) => [...current, ""])} aria-label="Add additional directory" title="Add additional directory"><Plus size={15} /></button>}
          />
          {additionalWorkingDirs.map((directory, index) => <WorkspaceDirectoryRow
            accessToken={accessToken}
            directory={directory}
            label={`Additional directory ${index + 1}`}
            showWorktree={false}
            onDirectoryChange={(value) => setAdditionalWorkingDirs((current) => current.map((item, itemIndex) => itemIndex === index ? value : item))}
            trailing={<button className="icon-button danger-icon-button composer-directory-remove" type="button" onClick={() => setAdditionalWorkingDirs((current) => current.filter((_, itemIndex) => itemIndex !== index))} aria-label={`Remove additional directory ${index + 1}`} title="Remove additional directory"><Trash2 size={14} /></button>}
            key={`${index}-${directory}`}
          />)}
          <div className="conversation-workspace-editor-actions">
            {onWorkspaceChange ? <button className="secondary-button" type="button" disabled={saving} onClick={() => void saveWorkspace()}><Check size={14} />{saving ? "Saving" : "Save workspace"}</button> : null}
            {onInstructionsChange ? <button className="secondary-button" type="button" disabled={saving} onClick={() => void saveInstructions()}><Check size={14} />{saving ? "Saving" : "Save instructions"}</button> : null}
            {onProjectInstructionsChange ? <button className="secondary-button" type="button" disabled={saving} onClick={() => void saveProjectInstructions()}><Check size={14} />{saving ? "Saving" : "Save project instructions"}</button> : null}
          </div>
        </div> : <dl>
          <div><dt>Primary directory</dt><dd><span><FolderOpen size={14} aria-hidden="true" />{primaryWorkingDir || "Not set"}</span><small>{workspaceModeLabel(conversation.primaryMode)}{conversation.primaryWorktreePath ? ` · ${conversation.primaryWorktreePath}` : ""}</small></dd></div>
          <div><dt>Additional directories</dt><dd>{additionalWorkingDirs.length ? additionalWorkingDirs.map((directory, index) => <span key={`${directory}-${index}`}><FolderOpen size={14} aria-hidden="true" />{directory}<small>{workspaceModeLabel(additionalModes[index])}{conversation.additionalWorktreePaths?.[index] ? ` · ${conversation.additionalWorktreePaths[index]}` : ""}</small></span>) : "None"}</dd></div>
        </dl>}
      </section>
    </div>
  );
}

function workspaceModeLabel(mode?: "direct" | "worktree") {
  return mode === "worktree" ? "Temporary worktree" : "Selected directory";
}

function readModelProviders(): ModelProviderConfig[] {
  try {
    const items = JSON.parse(window.localStorage.getItem("models.providers") ?? "[]") as ModelProviderConfig[];
    return items
      .filter((provider) => provider && typeof provider.id === "string" && provider.id.trim() && typeof provider.name === "string" && provider.name.trim())
      .map((provider) => ({ ...provider, models: (provider.models ?? []).filter((model) => model && typeof model.id === "string" && model.id.trim()).map((model) => ({ ...model, id: model.id.trim() })) }));
  } catch { return []; }
}

function readConversationModel(conversationId: string, conversation?: WorkspaceConversation) {
  try {
    const stored = JSON.parse(window.localStorage.getItem(`models.conversation.${conversationId}`) ?? "{}") as { providerId?: string; model?: string; reasoningEffort?: string };
    const providerId = stored.providerId || conversation?.modelProviderId || "";
    const model = stored.model || conversation?.modelId || "";
    const configuredEffort = readModelProviders()
      .find((provider) => provider.id === providerId)
      ?.models.find((item) => item.id === model)
      ?.reasoningEffort;
    return {
      providerId,
      model,
      // An old local-storage entry may contain an empty string. Treat it as
      // missing so the provider's model definition can restore reasoning.
      reasoningEffort: stored.reasoningEffort?.trim() || conversation?.reasoningEffort?.trim() || configuredEffort?.trim() || "",
    };
  } catch { return { providerId: conversation?.modelProviderId ?? "", model: conversation?.modelId ?? "", reasoningEffort: conversation?.reasoningEffort ?? "" }; }
}

export const MessageBubble = memo(function MessageBubble({
  message,
  live = false,
  onFork,
  onEdit,
  isEditing = false,
  onCancelEdit,
  onSubmitEdit,
  hidePlan = false,
  onOpenToolTab,
}: {
  message: ChatMessage;
  live?: boolean;
  onFork?: (messageId: string) => void;
  onEdit?: (messageId: string) => void;
  isEditing?: boolean;
  onCancelEdit?: () => void;
  onSubmitEdit?: (messageId: string, text: string) => Promise<boolean>;
  hidePlan?: boolean;
  onOpenToolTab?: OpenToolTab;
}) {
  const [copied, setCopied] = useState(false);
  const [editText, setEditText] = useState(message.text);
  const [editSubmitting, setEditSubmitting] = useState(false);
  const editTextareaRef = useRef<HTMLTextAreaElement>(null);

  useEffect(() => {
    if (!isEditing) return;
    setEditText(message.text);
    window.setTimeout(() => editTextareaRef.current?.focus(), 0);
  }, [isEditing, message.text]);

  const copy = async () => {
    try {
      await copyText(message.text);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1200);
    } catch { /* Clipboard permission may be unavailable in an embedded browser. */ }
  };
  const submitEdit = async (event: import("react").FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const text = editText.trim();
    if ((!text && !message.attachments?.length) || !onSubmitEdit || editSubmitting) return;
    setEditSubmitting(true);
    try {
      const sent = await onSubmitEdit(message.id, text);
      if (!sent) return;
    } finally {
      setEditSubmitting(false);
    }
  };
  const handleEditKeyDown = (event: import("react").KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.nativeEvent.isComposing || event.keyCode === 229 || event.currentTarget.dataset.composing === "true") return;
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      event.currentTarget.form?.requestSubmit();
    }
  };
  return (
    <article className="chat-message" data-role={message.role} data-live={live}>
      <div>
        {isEditing ? (
          <form className="message-inline-editor" onSubmit={submitEdit}>
            <textarea
              ref={editTextareaRef}
              value={editText}
              onChange={(event) => setEditText(event.target.value)}
              onKeyDown={handleEditKeyDown}
              onCompositionStart={(event) => { event.currentTarget.dataset.composing = "true"; }}
              onCompositionEnd={(event) => { delete event.currentTarget.dataset.composing; }}
              aria-label="Edit message"
              disabled={editSubmitting}
              rows={Math.max(2, Math.min(8, editText.split("\n").length))}
            />
            <div className="message-inline-editor-actions">
              <button type="button" onClick={onCancelEdit} disabled={editSubmitting}>取消</button>
              <button type="submit" disabled={editSubmitting || (!editText.trim() && !message.attachments?.length)}>{editSubmitting ? "发送中..." : "发送"}</button>
            </div>
          </form>
        ) : <>
          {message.attachments?.length ? <MessageAttachments message={message} /> : null}
          {message.references?.length ? <div className="message-reference-context" aria-label="引用内容">
            {message.references.map((reference) => <div key={reference.id} title={reference.text}>
              <strong>引用内容</strong>
              <span>{selectedContextPreview(reference.text)}</span>
            </div>)}
          </div> : null}
          {message.blocks?.length ? <AgentResponseBlocks blocks={mergeMissingToolBlocks(message.blocks, message.toolActivities)} hidePlan={hidePlan} fallbackText={message.text} fallbackThought={message.thought} onOpenToolTab={onOpenToolTab} /> : <>
            {(message.toolActivities?.length || message.thought?.trim()) ? <AgentProcessingBlocks
              live={false}
              blocks={[
                ...(message.thought?.trim() ? [{ kind: "thought" as const, text: message.thought }] : []),
                ...(message.toolActivities ?? []).map((activity) => ({ kind: "tool" as const, activity })),
              ]}
            /> : null}
            {message.text ? <AgentFinalResult text={message.text} onOpenToolTab={onOpenToolTab} /> : null}
          </>}
          <div className="message-meta message-footer"><time dateTime={new Date(message.createdAt).toISOString()}>{formatMessageTime(message.createdAt)}</time>{message.durationMs !== undefined ? <span className="message-duration">用时 {formatDuration(message.durationMs)}</span> : null}<div className="message-actions"><button className="message-action" type="button" onClick={() => void copy()} aria-label="Copy message" title={copied ? "Copied" : "Copy message"}>{copied ? <Check size={14} aria-hidden="true" /> : <Copy size={14} aria-hidden="true" />}</button>{message.role === "user" && !live && onEdit ? <button className="message-action" type="button" onClick={() => onEdit(message.id)} aria-label="Edit and resend message" title="Edit and resend message"><Pencil size={14} aria-hidden="true" /></button> : null}{message.role === "assistant" && !live && onFork ? <button className="message-action message-action-fork" type="button" onClick={() => onFork(message.lastServerMessageId ?? message.serverMessageId ?? message.id)} aria-label="Fork conversation from this message" title="Fork conversation from this message"><BranchArrowIcon /></button> : null}</div></div>
        </>}
      </div>
    </article>
  );
});

function mergeMissingToolBlocks(blocks: TurnBlock[], activities?: ToolActivity[]) {
  if (!activities?.length) return blocks;
  const present = new Set(blocks.flatMap((block) => block.kind === "tool" ? [block.activity.id] : []));
  const missing = activities
    .filter((activity) => !present.has(activity.id))
    .map((activity) => ({ kind: "tool" as const, activity }));
  if (!missing.length) return blocks;
  const insertAt = blocks.reduce((index, block, blockIndex) => block.kind === "text" ? blockIndex : index, blocks.length);
  return [...blocks.slice(0, insertAt), ...missing, ...blocks.slice(insertAt)];
}

function latestUserMessageID(messages: ChatMessage[]) {
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    if (messages[index].role === "user") return messages[index].id;
  }
  return undefined;
}

function FileAttachmentIcon({ mime }: { mime: string }) {
  return mime.startsWith("image/") ? <Image size={13} aria-hidden="true" /> : <File size={13} aria-hidden="true" />;
}

function MessageAttachments({ message }: { message: ChatMessage }) {
  const inputs = [...(message.inputAttachments ?? [])];
  return <div className="message-attachments">
    {message.attachments?.map((attachment, index) => {
      const inputIndex = inputs.findIndex((input) => input.name === attachment.name
        && input.mime_type === attachment.mime_type && input.size === attachment.size);
      const input = inputIndex >= 0 ? inputs.splice(inputIndex, 1)[0] : undefined;
      const src = input ? imagePreviewSource(input) : undefined;
      return src
        ? <img key={index} className="message-attachment-image" src={src} alt={attachment.name} title={attachment.name} loading="lazy" />
        : <span key={index}><FileAttachmentIcon mime={attachment.mime_type} />{attachment.name}</span>;
    })}
  </div>;
}

function formatMessageTime(value: number) {
  const date = new Date(value);
  const pad = (part: number) => String(part).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

function formatDuration(value: number) {
  const totalSeconds = Math.max(0, Math.floor(value / 1000));
  const days = Math.floor(totalSeconds / 86400);
  const hours = Math.floor((totalSeconds % 86400) / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  const seconds = totalSeconds % 60;
  const parts: string[] = [];
  if (days > 0) parts.push(`${days}天`);
  if (hours > 0 || days > 0) parts.push(`${hours}小时`);
  if (minutes > 0 || hours > 0 || days > 0) parts.push(`${minutes}分钟`);
  parts.push(`${seconds}秒`);
  return parts.join("");
}

function formatElapsed(value: number) {
  const seconds = Math.max(0, Math.floor(value / 1000));
  const hours = Math.floor(seconds / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  const remaining = seconds % 60;
  if (hours > 0) return `${hours}小时${minutes}分钟${remaining}秒`;
  if (minutes > 0) return `${minutes}分钟${remaining}秒`;
  return `${remaining}秒`;
}
