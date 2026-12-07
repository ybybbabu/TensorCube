import { FormEvent, memo, useEffect, useRef, useState } from "react";
import type { FocusEvent as ReactFocusEvent, MouseEvent as ReactMouseEvent, ReactNode } from "react";
import { PRODUCT_NAME_COMPACT } from "../client/branding";
import { Check, ChevronDown, Edit3, FolderOpen, GitBranch, LoaderCircle, MessageSquare, MessageSquarePlus, MoreHorizontal, PanelLeftClose, PanelLeftOpen, Pin, PinOff, Search, Trash2, X } from "lucide-react";
import type { ToolActivity, TurnBlock } from "../state/runtimeReducer";
import type { InputAttachment } from "../client/contracts";
import type { UploadedConversationAttachment } from "../client/conversationClient";
import type { SelectedContext } from "../client/selectionContext";

export interface ChatMessage {
  id: string;
  serverMessageId?: string;
  /** The last stored row id merged into this grouped message; fork cuts here. */
  lastServerMessageId?: string;
  turnId?: string;
  kind?: "user" | "assistant_step" | "tool_call" | string;
  stepId?: string;
  stepIndex?: number;
  /** Tool call ids issued by this assistant step itself, from the stored protocol message. */
  stepToolCalls?: string[];
  /** Internal to history grouping: block index where each call's step ends. */
  stepEnds?: Record<string, number>;
  role: "user" | "assistant";
  text: string;
  status?: "completed" | "partial";
  turnStatus?: "started" | "streaming" | "processing" | "completed" | "failed" | "canceled";
  thought?: string;
  createdAt: number;
  toolActivities?: ToolActivity[];
  durationMs?: number;
  blocks?: TurnBlock[];
  attachments?: Pick<InputAttachment, "name" | "mime_type" | "size">[];
  inputAttachments?: InputAttachment[];
  storedAttachments?: UploadedConversationAttachment[];
  references?: SelectedContext[];
  /** Durable row sequence from the server; the backward paging cursor. */
  sequence?: number;
}

export interface WorkspaceConversation {
  id: string;
  type?: "conversation" | "team" | "side_chat" | string;
  parentConversationId?: string;
  sideChatContext?: string;
  title: string;
  pinned: boolean;
  updatedAt: number;
  serverConversationId?: string;
  runtimeConversationId?: string;
  version?: number;
  /** Kept optional for test fixtures and local integrations; App stores messages in its bounded cache. */
  messages?: ChatMessage[];
  description?: string;
  customInstructions?: string;
  projectPath?: string;
  members?: { id: string; personId?: string; name: string; description: string; roleDescription: string; position: number; isLeader: boolean; scheduleEnabled: boolean; scheduleIntervalSeconds: number; status: string; lastScheduledAt?: string; nextScheduledAt?: string }[];
  primaryWorkingDir?: string;
  additionalWorkingDirs?: string[];
  primaryMode?: "direct" | "worktree";
  additionalModes?: ("direct" | "worktree")[];
  primaryWorktreePath?: string;
  additionalWorktreePaths?: string[];
  widthMode?: "normal" | "wide" | "full";
  modelProviderId?: string;
  modelId?: string;
  reasoningEffort?: string;
  toolPermissionMode?: "approval" | "full_access";
  activeTurnId?: string;
  turnStatus?: "started" | "streaming" | "processing" | "completed" | "failed" | "canceled";
  isProcessing?: boolean;
  hasUnreadCompletion?: boolean;
}

interface ConversationSidebarProps {
  conversations: WorkspaceConversation[];
  messageCache?: Record<string, ChatMessage[]>;
  activeConversationId: string;
  isOpen: boolean;
  isCollapsed: boolean;
  onClose(): void;
  onToggleCollapsed(): void;
  onResizeStart(event: React.PointerEvent<HTMLButtonElement>): void;
  onNewConversation(): void;
  onSelectConversation(id: string): void;
  onTogglePin(id: string): void;
  onRename(id: string, title: string): Promise<boolean>;
  onDelete(id: string, hard?: boolean): Promise<boolean>;
}

export function ConversationSidebar({
  conversations,
  messageCache = {},
  activeConversationId,
  isOpen,
  isCollapsed,
  onClose,
  onToggleCollapsed,
  onResizeStart,
  onNewConversation,
  onSelectConversation,
  onTogglePin,
  onRename,
  onDelete,
}: ConversationSidebarProps) {
  const [query, setQuery] = useState("");
  const [renameTarget, setRenameTarget] = useState<WorkspaceConversation | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<WorkspaceConversation | null>(null);
  const [collapsedGroups, setCollapsedGroups] = useState<Set<string>>(new Set());
  const [hoveredConversation, setHoveredConversation] = useState<{ item: WorkspaceConversation; top: number; left: number } | null>(null);
  const handleHover = (item: WorkspaceConversation, element: HTMLElement) => {
    const rect = element.getBoundingClientRect();
    const width = Math.min(360, window.innerWidth - 16);
    setHoveredConversation({
      item,
      top: Math.max(8, Math.min(rect.top, window.innerHeight - 220)),
      left: Math.max(8, Math.min(rect.right + 8, window.innerWidth - width - 8)),
    });
  };
  useEffect(() => {
    if (!hoveredConversation) return;
    const close = () => setHoveredConversation(null);
    const closeOnEscape = (event: KeyboardEvent) => { if (event.key === "Escape") close(); };
    document.addEventListener("pointerdown", close);
    document.addEventListener("keydown", closeOnEscape);
    return () => {
      document.removeEventListener("pointerdown", close);
      document.removeEventListener("keydown", closeOnEscape);
    };
  }, [hoveredConversation]);
  const normalizedQuery = query.trim().toLowerCase();
  const matched = conversations.filter((conversation) => {
    if (!normalizedQuery) return true;
    const messages = messageCache[conversation.id] ?? conversation.messages ?? [];
    return conversation.title.toLowerCase().includes(normalizedQuery)
      || messages.some((message) => message.text.toLowerCase().includes(normalizedQuery));
  });
  // Pins are a global quick-access list. Project grouping remains for normal
  // conversations, with the no-project group deliberately rendered last.
  const pinned = matched.filter((conversation) => conversation.pinned).sort((left, right) => right.updatedAt - left.updatedAt);
  const projectGroups = groupByProject(matched.filter((conversation) => Boolean(conversation.primaryWorkingDir || conversation.projectPath)).sort((left, right) => right.updatedAt - left.updatedAt));
  const conversationGroup = groupByProject(matched.filter((conversation) => !conversation.primaryWorkingDir && !conversation.projectPath && !conversation.pinned).sort((left, right) => right.updatedAt - left.updatedAt))[0];
  const toggleGroup = (id: string) => setCollapsedGroups((current) => {
    const next = new Set(current);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    return next;
  });

  return (
    <aside className="conversation-sidebar" data-open={isOpen} data-collapsed={isCollapsed} aria-label="Conversations">
      {!isCollapsed ? <button className="sidebar-resize-handle" type="button" onPointerDown={onResizeStart} aria-label="Resize conversations panel" title="Resize conversations panel" /> : null}
      <header className="sidebar-brand">
        <div className="brand-lockup">
          <img src="./agent-x-icon.png" alt="" />
          <div>
            <strong>{PRODUCT_NAME_COMPACT}</strong>
          </div>
        </div>
        <button className="icon-button sidebar-close" type="button" onClick={onToggleCollapsed} aria-label={isCollapsed ? "Expand conversations" : "Collapse conversations"} title={isCollapsed ? "Expand conversations" : "Collapse conversations"}>
          {isCollapsed ? <PanelLeftOpen size={18} aria-hidden="true" /> : <PanelLeftClose size={18} aria-hidden="true" />}
        </button>
        <button className="icon-button sidebar-dismiss" type="button" onClick={onClose} aria-label="Close conversations" title="Close conversations">
          <PanelLeftClose size={18} aria-hidden="true" />
        </button>
      </header>

      {isCollapsed ? <button className="sidebar-rail-expand" type="button" onClick={onToggleCollapsed} aria-label="Expand conversations" title="Expand conversations"><PanelLeftOpen size={18} aria-hidden="true" /></button> : null}

      <button className="new-conversation-button" type="button" onClick={onNewConversation}>
        <MessageSquarePlus size={17} aria-hidden="true" />
        New conversation
      </button>
      <label className="conversation-search">
        <Search size={15} aria-hidden="true" />
        <input type="search" aria-label="Search conversations" placeholder="Search" value={query} onChange={(event) => setQuery(event.target.value)} />
      </label>

      <nav className="conversation-nav" aria-label="Conversation list">
        {matched.length === 0 ? <p className="conversation-no-results">No conversations</p> : null}
        {pinned.length > 0 ? <CollapsibleConversationSection id="pinned" label="已置顶" count={pinned.length} icon={<Pin size={13} />} collapsed={collapsedGroups.has("pinned")} onToggle={() => toggleGroup("pinned")}>
          <ConversationGroup label="" conversations={pinned} activeConversationId={activeConversationId} showPinnedMarker={false} onSelect={onSelectConversation} onHover={handleHover} onLeave={() => setHoveredConversation(null)} onTogglePin={onTogglePin} onStartRename={setRenameTarget} onStartDelete={setDeleteTarget} />
        </CollapsibleConversationSection> : null}
        {projectGroups.length > 0 ? <CollapsibleConversationSection id="projects" label="项目" count={projectGroups.length} icon={<FolderOpen size={13} />} collapsed={collapsedGroups.has("projects")} onToggle={() => toggleGroup("projects")}>
          {projectGroups.map((group) => <section className="conversation-project-group" key={group.key}>
            <button className="conversation-project-heading" type="button" onClick={() => toggleGroup(`project:${group.key}`)} title={group.path} aria-expanded={!collapsedGroups.has(`project:${group.key}`)}>
              <span className="conversation-collapse-marker" aria-hidden="true"><ChevronDown size={14} strokeWidth={2} /></span>
              <FolderOpen size={13} aria-hidden="true" />
              <strong>{group.label}</strong>
              <span>{group.conversations.length}</span>
            </button>
            {!collapsedGroups.has(`project:${group.key}`) ? <ConversationGroup label="" conversations={group.conversations} activeConversationId={activeConversationId} projectScoped showPinnedMarker onSelect={onSelectConversation} onHover={handleHover} onLeave={() => setHoveredConversation(null)} onTogglePin={onTogglePin} onStartRename={setRenameTarget} onStartDelete={setDeleteTarget} /> : null}
          </section>)}
        </CollapsibleConversationSection> : null}
        {conversationGroup?.conversations.length ? <CollapsibleConversationSection id="conversations" label="最新" count={conversationGroup.conversations.length} icon={<MessageSquare size={13} />} collapsed={collapsedGroups.has("conversations")} onToggle={() => toggleGroup("conversations")}>
          <ConversationGroup label="" conversations={conversationGroup.conversations} activeConversationId={activeConversationId} showPinnedMarker onSelect={onSelectConversation} onHover={handleHover} onLeave={() => setHoveredConversation(null)} onTogglePin={onTogglePin} onStartRename={setRenameTarget} onStartDelete={setDeleteTarget} />
        </CollapsibleConversationSection> : null}
      </nav>
      {hoveredConversation ? <ConversationHoverCard {...hoveredConversation} /> : null}
      {renameTarget ? <RenameConversationDialog conversation={renameTarget} onCancel={() => setRenameTarget(null)} onSave={async (title) => {
        const saved = await onRename(renameTarget.id, title);
        if (saved) setRenameTarget(null);
        return saved;
      }} /> : null}
      {deleteTarget ? <DeleteConversationDialog conversation={deleteTarget} onCancel={() => setDeleteTarget(null)} onDelete={async (hard) => {
        const deleted = await onDelete(deleteTarget.id, hard);
        if (deleted) setDeleteTarget(null);
        return deleted;
      }} /> : null}
    </aside>
  );
}

function CollapsibleConversationSection({ id, label, count, icon, collapsed, onToggle, children }: { id: string; label: string; count: number; icon: ReactNode; collapsed: boolean; onToggle(): void; children: ReactNode }) {
  return <section className="conversation-section" data-section={id} data-collapsed={collapsed}>
    <button className="conversation-section-heading" type="button" onClick={onToggle} aria-expanded={!collapsed}>
      <span className="conversation-collapse-marker" aria-hidden="true"><ChevronDown size={14} strokeWidth={2} /></span>
      {icon}<strong>{label}</strong><span>{count}</span>
    </button>
    {!collapsed ? children : null}
  </section>;
}

interface ConversationProjectGroup {
  key: string;
  label: string;
  path: string;
  conversations: WorkspaceConversation[];
}

function groupByProject(conversations: WorkspaceConversation[]): ConversationProjectGroup[] {
  const groups = new Map<string, ConversationProjectGroup>();
  for (const conversation of conversations) {
    const path = (conversation.projectPath ?? conversation.primaryWorkingDir)?.trim() ?? "";
    const key = path || "__no_project__";
    const existing = groups.get(key);
    if (existing) {
      existing.conversations.push(conversation);
      continue;
    }
    groups.set(key, {
      key,
      path,
      label: path ? projectName(path) : "No project",
      conversations: [conversation],
    });
  }
  return [...groups.values()].sort((left, right) => {
    if (left.key === "__no_project__") return 1;
    if (right.key === "__no_project__") return -1;
    const leftUpdated = Math.max(...left.conversations.map((conversation) => conversation.updatedAt));
    const rightUpdated = Math.max(...right.conversations.map((conversation) => conversation.updatedAt));
    return rightUpdated - leftUpdated || left.label.localeCompare(right.label);
  });
}

function projectName(path: string) {
  const normalized = path.replace(/[\\/]+$/, "");
  const parts = normalized.split(/[\\/]/).filter(Boolean);
  return parts.at(-1) || path;
}

interface ConversationGroupProps {
  label: string;
  conversations: WorkspaceConversation[];
  activeConversationId: string;
  projectScoped?: boolean;
  showPinnedMarker?: boolean;
  onSelect(id: string): void;
  onHover(conversation: WorkspaceConversation, element: HTMLElement): void;
  onLeave(): void;
  onTogglePin(id: string): void;
  onStartRename(conversation: WorkspaceConversation): void;
  onStartDelete(conversation: WorkspaceConversation): void;
}

function ConversationGroup({
  label,
  conversations,
  activeConversationId,
  projectScoped = false,
  showPinnedMarker = true,
  onSelect,
  onHover,
  onLeave,
  onTogglePin,
  onStartRename,
  onStartDelete,
}: ConversationGroupProps) {
  if (conversations.length === 0) {
    return null;
  }

  return (
    <section className="conversation-group" data-project-group={!label} aria-label={`${label} conversations`}>
      {label ? <h2>{label}</h2> : null}
      {conversations.map((conversation) => (
        <ConversationRow
          key={conversation.id}
          conversation={conversation}
          active={conversation.id === activeConversationId}
          projectScoped={projectScoped}
          showPinnedMarker={showPinnedMarker}
          onSelect={onSelect}
          onHover={onHover}
          onLeave={onLeave}
          onTogglePin={onTogglePin}
          onStartRename={onStartRename}
          onStartDelete={onStartDelete}
        />
      ))}
    </section>
  );
}

// Every streamed token re-renders App, and App rebuilds the conversation list
// with fresh objects (isProcessing/hasUnread flags). Memoized rows keep that
// churn from re-rendering the whole sidebar tree per token — only the row whose
// flags actually changed re-renders, which is what keeps the loading spinners
// animating smoothly while messages stream.
const ConversationRow = memo(function ConversationRow({
  conversation,
  active,
  projectScoped,
  showPinnedMarker,
  onSelect,
  onHover,
  onLeave,
  onTogglePin,
  onStartRename,
  onStartDelete,
}: {
  conversation: WorkspaceConversation;
  active: boolean;
  projectScoped: boolean;
  showPinnedMarker: boolean;
  onSelect(id: string): void;
  onHover(item: WorkspaceConversation, element: HTMLElement): void;
  onLeave(): void;
  onTogglePin(id: string): void;
  onStartRename(item: WorkspaceConversation): void;
  onStartDelete(item: WorkspaceConversation): void;
}) {
  const [contextMenu, setContextMenu] = useState<{ left: number; top: number } | null>(null);
  const hasStatus = Boolean(conversation.isProcessing || (conversation.hasUnreadCompletion && !active));
  const hover = (event: ReactMouseEvent<HTMLElement> | ReactFocusEvent<HTMLElement>) => onHover(conversation, event.currentTarget);
  const select = () => {
    if (!projectScoped || !conversation.pinned) onSelect(conversation.id);
  };
  const togglePin = () => onTogglePin(conversation.id);
  useEffect(() => {
    if (!contextMenu) return;
    const close = () => setContextMenu(null);
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") close();
    };
    document.addEventListener("pointerdown", close);
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("pointerdown", close);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [contextMenu]);
  const openContextMenu = (event: ReactMouseEvent<HTMLDivElement>) => {
    event.preventDefault();
    event.stopPropagation();
    const menuWidth = 144;
    const menuHeight = 122;
    setContextMenu({
      left: Math.max(8, Math.min(event.clientX, window.innerWidth - menuWidth - 8)),
      top: Math.max(8, Math.min(event.clientY, window.innerHeight - menuHeight - 8)),
    });
  };
  const closeContextMenu = () => setContextMenu(null);
  return (
    <div className="conversation-row" data-active={active} data-pinned={conversation.pinned} data-disabled={projectScoped && conversation.pinned} data-title-overflow={conversation.title.length > 24} onMouseEnter={hover} onMouseLeave={onLeave} onFocusCapture={hover} onContextMenu={openContextMenu}>
      <button
        className="conversation-select"
        type="button"
        onClick={select}
        disabled={projectScoped && conversation.pinned}
        aria-current={active ? "page" : undefined}
      >
        <strong className="conversation-title-line">
          <span className="conversation-pin-slot" data-pinned={showPinnedMarker && conversation.pinned}>{showPinnedMarker && conversation.pinned ? <Pin size={12} aria-hidden="true" /> : null}</span>
          <span className="conversation-title-text">{conversation.title}</span>
        </strong>
      </button>
      <span className="conversation-row-status" data-visible={hasStatus} aria-label={conversation.isProcessing ? "Agent is processing" : conversation.hasUnreadCompletion ? "Unread completed response" : undefined}>
        {conversation.isProcessing ? <LoaderCircle className="conversation-loading" size={14} aria-hidden="true" /> : conversation.hasUnreadCompletion && !active ? <i className="conversation-unread-dot" aria-hidden="true" /> : null}
      </span>
      <button
        className="icon-button pin-button"
        type="button"
        onClick={togglePin}
        aria-label={`${conversation.pinned ? "Unpin" : "Pin"} ${conversation.title}`}
        title={conversation.pinned ? "Unpin conversation" : "Pin conversation"}
      >
        {conversation.pinned ? <PinOff size={14} aria-hidden="true" /> : <Pin size={14} aria-hidden="true" />}
      </button>
      <ConversationMoreMenu conversation={conversation} onStartRename={onStartRename} onStartDelete={onStartDelete} />
      {contextMenu ? <div
        className="conversation-context-menu"
        role="menu"
        aria-label={`Actions for ${conversation.title}`}
        style={{ left: contextMenu.left, top: contextMenu.top }}
        onPointerDown={(event) => event.stopPropagation()}
      >
        <button type="button" role="menuitem" onClick={() => { closeContextMenu(); onTogglePin(conversation.id); }}>
          {conversation.pinned ? <PinOff size={14} aria-hidden="true" /> : <Pin size={14} aria-hidden="true" />}
          {conversation.pinned ? "取消置顶" : "置顶"}
        </button>
        <button type="button" role="menuitem" onClick={() => { closeContextMenu(); onStartRename(conversation); }}>
          <Edit3 size={14} aria-hidden="true" />重命名
        </button>
        <button className="conversation-context-menu-danger" type="button" role="menuitem" onClick={() => { closeContextMenu(); onStartDelete(conversation); }}>
          <Trash2 size={14} aria-hidden="true" />删除
        </button>
      </div> : null}
    </div>
  );
});

function ConversationHoverCard({ item, top, left }: { item: WorkspaceConversation; top: number; left: number }) {
  const primary = item.primaryWorkingDir?.trim() || item.projectPath?.trim() || "未设置";
  const mode = item.primaryMode === "worktree" ? "Worktree" : "Direct";
  return (
    <aside className="conversation-hover-card" style={{ top, left }} aria-hidden="true">
      <strong>{item.title || "未命名对话"}</strong>
      <div><FolderOpen size={14} aria-hidden="true" /><span>{primary}</span></div>
      <div><GitBranch size={14} aria-hidden="true" /><span>{mode}{item.additionalWorkingDirs?.length ? ` · 副目录 ${item.additionalWorkingDirs.length} 个` : ""}</span></div>
    </aside>
  );
}

const ConversationMoreMenu = memo(function ConversationMoreMenu({ conversation, onStartRename, onStartDelete }: { conversation: WorkspaceConversation; onStartRename(conversation: WorkspaceConversation): void; onStartDelete(conversation: WorkspaceConversation): void }) {
  const [open, setOpen] = useState(false);
  const menuRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const close = (event: PointerEvent) => {
      if (!menuRef.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", close);
    return () => document.removeEventListener("pointerdown", close);
  }, [open]);

  return <div className="conversation-item-more" ref={menuRef}>
    <button className="icon-button" type="button" onClick={() => setOpen((value) => !value)} aria-label={`More actions for ${conversation.title}`} title="More actions"><MoreHorizontal size={15} aria-hidden="true" /></button>
    {open ? <div className="conversation-item-menu" role="menu">
      <button type="button" onClick={() => { setOpen(false); onStartRename(conversation); }}><Edit3 size={14} aria-hidden="true" />Rename</button>
      <button type="button" onClick={() => { setOpen(false); onStartDelete(conversation); }}><Trash2 size={14} aria-hidden="true" />Delete</button>
    </div> : null}
  </div>;
});

function DeleteConversationDialog({ conversation, onCancel, onDelete }: {
  conversation: WorkspaceConversation;
  onCancel(): void;
  onDelete(hard: boolean): Promise<boolean>;
}) {
  const [deleting, setDeleting] = useState(false);
  const [failed, setFailed] = useState(false);
  const [hard, setHard] = useState(false);

  const remove = async () => {
    if (deleting) return;
    setDeleting(true);
    setFailed(false);
    const deleted = await onDelete(hard);
    setDeleting(false);
    if (!deleted) setFailed(true);
  };

  return (
    <div className="rename-dialog-overlay" role="presentation">
      <section className="rename-dialog delete-conversation-dialog" role="dialog" aria-modal="true" aria-labelledby="delete-conversation-title">
        <header><div><Trash2 size={18} aria-hidden="true" /><h2 id="delete-conversation-title">Delete conversation</h2></div><button className="icon-button" type="button" onClick={onCancel} aria-label="Close delete dialog" title="Close"><X size={17} aria-hidden="true" /></button></header>
        <div className="delete-conversation-copy">
          <p>Delete <strong>{conversation.title}</strong>?</p>
          <span>Its history will be removed from your conversation list.</span>
        </div>
        <label className="delete-hard-option" title="删除后不可恢复">
            <input
              type="checkbox"
              checked={hard}
              onChange={(event) => setHard(event.currentTarget.checked)}
            />
          <span className="delete-hard-check" aria-hidden="true" />
          <span className="delete-hard-copy">
            <strong>物理删除消息记录</strong>
            <small>同时删除消息和处理记录，删除后不可恢复</small>
          </span>
        </label>
        {failed ? <p className="rename-error" role="alert">Could not delete the conversation</p> : null}
        <footer><button className="secondary-button" type="button" onClick={onCancel} disabled={deleting}>Cancel</button><button className="danger-button" type="button" onClick={() => void remove()} disabled={deleting}><Trash2 size={15} aria-hidden="true" />{deleting ? "Deleting" : "Delete"}</button></footer>
      </section>
    </div>
  );
}

export function RenameConversationDialog({ conversation, onCancel, onSave }: {
  conversation: WorkspaceConversation;
  onCancel(): void;
  onSave(title: string): Promise<boolean>;
}) {
  const [title, setTitle] = useState(conversation.title);
  const [saving, setSaving] = useState(false);
  const [failed, setFailed] = useState(false);

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const nextTitle = title.trim();
    if (!nextTitle || saving) return;
    setSaving(true);
    setFailed(false);
    const saved = await onSave(nextTitle);
    setSaving(false);
    if (!saved) setFailed(true);
  };

  return (
    <div className="rename-dialog-overlay" role="presentation">
      <form className="rename-dialog" onSubmit={submit} role="dialog" aria-modal="true" aria-labelledby="rename-dialog-title">
        <header><div><Edit3 size={18} aria-hidden="true" /><h2 id="rename-dialog-title">Rename conversation</h2></div><button className="icon-button" type="button" onClick={onCancel} aria-label="Close rename dialog" title="Close"><X size={17} aria-hidden="true" /></button></header>
        <label><span>Title</span><input autoFocus aria-label="Conversation title" value={title} maxLength={120} onChange={(event) => setTitle(event.target.value)} /></label>
        {failed ? <p className="rename-error" role="alert">Could not save the title</p> : null}
        <footer><button className="secondary-button" type="button" onClick={onCancel}>Cancel</button><button className="primary-button" type="submit" disabled={!title.trim() || saving}><Check size={15} aria-hidden="true" />{saving ? "Saving" : "Save"}</button></footer>
      </form>
    </div>
  );
}
