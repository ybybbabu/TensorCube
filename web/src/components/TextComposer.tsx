import { FormEvent, KeyboardEvent, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Archive, ArrowUp, BarChart3, File, FolderOpen, GitBranch, Image, Mic, Plus, Square, Trash2, X } from "lucide-react";
import { AgentErrorDrawer } from "./AgentErrorDrawer";
import { PermissionModeSelector } from "./PermissionModeSelector";
import type { AgentError, RuntimePhase, RuntimeState } from "../state/runtimeReducer";
import type { SkillSummary } from "../client/contracts";
import type { PersonRecord } from "../client/conversationClient";
import type { InputAttachment } from "../client/contracts";
import { DirectoryPicker } from "./DirectoryPicker";
import { WorkspaceDirectoryRow } from "./WorkspaceDirectoryRow";
import type { SelectedContext } from "../client/selectionContext";
import { selectedContextLabel, selectedContextPreview } from "../client/selectionContext";
import { useDismissableLayer } from "../hooks/useDismissableLayer";

interface TextComposerProps {
  disabled: boolean;
  status: string;
  statusPhase: RuntimePhase;
  isTurnActive: boolean;
  isRecording: boolean;
  voiceInputText?: string;
  asrAvailable?: boolean;
  asrUnavailableReason?: string;
  hasTurnHandle: boolean;
  onStartRecording(manualPrefix: string): void;
  onStopRecording(): void;
  onCancelTurn(): void;
  permissionMode?: "approval" | "full_access";
  onPermissionModeChange?(mode: "approval" | "full_access"): void;
  /** Reports the composer's natural content height (rows + panels + toolbar). */
  onContentHeightChange?(height: number): void;
  onSend(text: string, attachments?: InputAttachment[], selectedContext?: SelectedContext[]): Promise<boolean>;
  editingMessage?: { id: string; text: string; attachments?: InputAttachment[] };
  onCancelEdit?(): void;
  modelControls?: ReactNode;
  skills?: SkillSummary[];
  accessToken?: string;
  people?: PersonRecord[];
  conversationDraft?: ConversationDraft;
  onConversationDraftChange?(draft: ConversationDraft): void;

  selectedContext?: SelectedContext[];
  onRemoveSelectedContext?(id: string): void;
  contextUsage?: { total_tokens: number; max_context_tokens: number; usage_ratio: number; system_prompt_tokens: number; history_tokens: number; tools_mcp_tokens: number; skill_tokens: number; current_prompt_tokens: number };
  contextCompaction?: RuntimeState["contextCompaction"];
  error?: string;
  errors?: AgentError[];
}

const COMPOSER_MIN_ROWS = 2;
const COMPOSER_MAX_ROWS = 6;

export function calculateComposerRows(contentHeight: number, paddingY: number, lineHeight: number) {
  if (!(contentHeight > 0) || !(lineHeight > 0)) return COMPOSER_MIN_ROWS;
  const measuredRows = Math.max(1, Math.round((contentHeight - paddingY) / lineHeight));
  return Math.max(COMPOSER_MIN_ROWS, Math.min(COMPOSER_MAX_ROWS, measuredRows));
}

export interface ConversationDraft {
  title: string;
  description: string;
  members: { personId?: string; name?: string; description?: string; roleDescription?: string; isLeader?: boolean; scheduleEnabled?: boolean; scheduleIntervalSeconds?: number }[];
  primaryWorkingDir: string;
  primaryMode: "direct" | "worktree";
  additionalWorkingDirs: string[];
  additionalModes: ("direct" | "worktree")[];
  modelProviderId: string;
  modelId: string;
  reasoningEffort: string;
  toolPermissionMode: "approval" | "full_access";
}

function DirectoryModeControl({
  value,
  onChange,
  compact = false,
}: {
  value: "direct" | "worktree";
  onChange(value: "direct" | "worktree"): void;
  compact?: boolean;
}) {
  return (
    <div className={`directory-mode-field${compact ? " directory-mode-field-compact" : ""}`}>
      {compact ? null : <span>Workspace mode</span>}
      <div className="directory-mode-control" role="group" aria-label="Mode">
        <button
          className="directory-mode-option"
          data-active={value === "direct"}
          type="button"
          onClick={() => onChange("direct")}
          aria-label="Selected directory"
          aria-pressed={value === "direct"}
          title="Run the agent in the selected directory"
        >
          <FolderOpen size={13} aria-hidden="true" />
          <span>Direct</span>
        </button>
        <button
          className="directory-mode-option"
          data-active={value === "worktree"}
          type="button"
          onClick={() => onChange("worktree")}
          aria-label="Temporary worktree"
          aria-pressed={value === "worktree"}
          title="Create a temporary worktree for this conversation"
        >
          <GitBranch size={13} aria-hidden="true" />
          <span>Worktree</span>
        </button>
      </div>
    </div>
  );
}

export function TextComposer({
  disabled,
  status,
  statusPhase,
  isTurnActive,
  isRecording,
  voiceInputText,
  asrAvailable = true,
  asrUnavailableReason,
  hasTurnHandle,
  onStartRecording,
  onStopRecording,
  onCancelTurn,
  permissionMode = "approval",
  onPermissionModeChange,
  onContentHeightChange,
  onSend,
  editingMessage,
  onCancelEdit,
  modelControls,
  skills = [],
  accessToken,
  people = [],
  conversationDraft,
  onConversationDraftChange,
  selectedContext = [],
  onRemoveSelectedContext,
  contextUsage,
  contextCompaction,
  error,
  errors = [],
}: TextComposerProps) {
  const [message, setMessage] = useState("");
  const composingRef = useRef(false);
  const [activeSkillIndex, setActiveSkillIndex] = useState(-1);
  const [newMember, setNewMember] = useState({ name: "", description: "", roleDescription: "", scheduleIntervalSeconds: "300" });
  const [attachments, setAttachments] = useState<InputAttachment[]>([]);
  const [attachmentError, setAttachmentError] = useState("");
  const [localErrors, setLocalErrors] = useState<AgentError[]>([]);
  const previousErrorSources = useRef<Array<string | undefined>>([]);
  useEffect(() => {
    if (voiceInputText === undefined) return;
    setMessage(voiceInputText);
  }, [voiceInputText]);
  useEffect(() => {
    const messages = [error, attachmentError, statusPhase === "error" ? status : undefined];
    // Compare each source against its own previous slot: filter's index is the
    // position in the OUTPUT array, so mapping first keeps the source slots
    // aligned with previousErrorSources.
    const incoming = messages
      .map((message, index) => ({ message, index }))
      .filter(({ message, index }) => Boolean(message)
        && message !== previousErrorSources.current[index] && !errors.some((item) => item.message === message))
      .map(({ message }) => message as string);
    previousErrorSources.current = messages;
    if (!incoming.length) return;
    setLocalErrors((current) => [...current, ...Array.from(new Set(incoming)).map((message, index) => ({
      id: `composer-${current.length + index}`, message, source: "请求失败", createdAt: new Date().toISOString(),
    }))]);
  }, [error, attachmentError, statusPhase, status, errors]);
  const drawerErrors = [...errors, ...localErrors.filter((item) => !errors.some((error) => error.message === item.message))]
    .sort((left, right) => Date.parse(left.createdAt) - Date.parse(right.createdAt));
  const attachmentInputRef = useRef<HTMLInputElement>(null);
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  // The composer grows with content from 2 to 6 rows, then scrolls: unbounded
  // growth would squeeze the message stream out of the window on long drafts.
  const autosizeTextarea = useCallback(() => {
    const textarea = textareaRef.current;
    if (!textarea) return;
    const style = window.getComputedStyle(textarea);
    const lineHeight = Number.parseFloat(style.lineHeight) || 21;
    const paddingY = (Number.parseFloat(style.paddingTop) || 0) + (Number.parseFloat(style.paddingBottom) || 0);
    // Collapse the flex item before measuring. An empty inline height lets the
    // parent stretch the textarea, which makes scrollHeight include the
    // stretched field instead of the text content.
    textarea.style.height = "0px";
    const contentHeight = textarea.scrollHeight;
    // Not laid out yet (hidden or zero-size): keep the intrinsic rows height
    // rather than collapsing the textarea to zero.
    if (!(contentHeight > 0)) {
      textarea.style.height = "0px";
      textarea.style.overflowY = "hidden";
      return;
    }
    // scrollHeight is an integer in browsers, so ceil can turn a precise
    // two-row value such as 46.8px into three rows. Round the measured line
    // count before applying the two-to-six-row bounds.
    const rows = calculateComposerRows(contentHeight, paddingY, lineHeight);
    const capped = Math.max(Math.min(contentHeight, rows * lineHeight + paddingY), COMPOSER_MIN_ROWS * lineHeight + paddingY);
    textarea.style.overflowY = contentHeight > rows * lineHeight + paddingY ? "auto" : "hidden";
    textarea.style.height = `${capped}px`;
  }, []);

  // Report the composer's natural height whenever the content changes. The
  // shell uses this to size itself to the content (workspace panel + textarea
  // rows + toolbar) instead of a fixed pixel height.
  const reportContentHeight = useCallback(() => {
    const form = textareaRef.current?.form;
    if (form && onContentHeightChange) {
      // Absolute children (skill suggestions, error drawer) do not count.
      const natural = Array.from(form.children).reduce((total, child) => {
        const element = child as HTMLElement;
        if (element.tagName === "UL" || element.classList.contains("skill-suggestions") || element.classList.contains("agent-error-drawer")) return total;
        const style = window.getComputedStyle(element);
        if (style.position === "absolute" || style.position === "fixed") return total;
        const contentHeight = element.classList.contains("text-composer-field")
          ? Math.max(element.offsetHeight, element.scrollHeight, textareaRef.current?.offsetHeight ?? 0)
          : element.offsetHeight;
        return total + contentHeight + (Number.parseFloat(style.marginTop) || 0) + (Number.parseFloat(style.marginBottom) || 0);
      }, form.offsetHeight > 0 ? 0 : 0);
      const formStyle = window.getComputedStyle(form);
      const frameHeight = [formStyle.paddingTop, formStyle.paddingBottom, formStyle.borderTopWidth, formStyle.borderBottomWidth]
        .reduce((total, value) => total + (Number.parseFloat(value) || 0), 0);
      onContentHeightChange(natural ? natural + frameHeight : form.offsetHeight);
    }
  }, [onContentHeightChange]);

  useEffect(() => {
    autosizeTextarea();
    reportContentHeight();
  }, [attachments.length, autosizeTextarea, message, reportContentHeight, selectedContext.length]);
  const trimmedMessage = message.trim();
  const cannotSend = disabled || isRecording || (!isTurnActive && trimmedMessage.length === 0 && attachments.length === 0);
  const skillQuery = useMemo(() => {
    const match = message.slice(0, message.length).match(/(?:^|\s)\$([A-Za-z_][A-Za-z0-9_-]*)?$/);
    return match ? (match[1] ?? "").toLowerCase() : null;
  }, [message]);
  const suggestions = skillQuery === null ? [] : skills.filter((skill) => {
    const query = skillQuery.trim();
    if (!query) return true;
    return skill.name.toLowerCase().includes(query)
      || skill.description.toLowerCase().includes(query);
  }).slice(0, 8);
  const liveContextUsage = useMemo(() => refreshPromptUsage(contextUsage, message), [contextUsage, message]);
  const updateDraft = (patch: Partial<ConversationDraft>) => {
    if (conversationDraft && onConversationDraftChange) {
      onConversationDraftChange({ ...conversationDraft, ...patch });
    }
  };

  useEffect(() => {
    if (editingMessage) {
      setMessage(editingMessage.text);
      setAttachments(editingMessage.attachments ?? []);
      setAttachmentError("");
    }
  }, [editingMessage]);

  const toggleMember = (person: PersonRecord) => {
    if (!conversationDraft) return;
    const selected = conversationDraft.members.some((member) => member.personId === person.id);
    updateDraft({
      members: selected
        ? conversationDraft.members.filter((member) => member.personId !== person.id)
        : [...conversationDraft.members, { personId: person.id, roleDescription: "成员" }],
    });
  };

  const addIndependentMember = () => {
    const name = newMember.name.trim();
    if (!conversationDraft || !name) return;
    const interval = Math.max(10, Number.parseInt(newMember.scheduleIntervalSeconds, 10) || 300);
    updateDraft({
      members: [...conversationDraft.members, {
        name,
        description: newMember.description.trim(),
        roleDescription: newMember.roleDescription.trim() || "成员",
        scheduleEnabled: false,
        scheduleIntervalSeconds: interval,
      }],
    });
    setNewMember({ name: "", description: "", roleDescription: "", scheduleIntervalSeconds: "300" });
  };

  const selectSkill = (skill: SkillSummary) => {
    setMessage((value) => value.replace(/\$(?:[A-Za-z_][A-Za-z0-9_-]*)?$/, `$${skill.name} `));
    setActiveSkillIndex(-1);
    window.setTimeout(() => {
      const textarea = textareaRef.current;
      if (!textarea) return;
      textarea.focus();
      const caret = textarea.value.length;
      textarea.setSelectionRange(caret, caret);
    }, 0);
  };

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (cannotSend) {
      return;
    }
    let sent = false;
    try {
      sent = selectedContext.length
      ? await onSend(trimmedMessage, attachments.length ? attachments : undefined, selectedContext)
      : attachments.length
        ? await onSend(trimmedMessage, attachments)
        : await onSend(trimmedMessage);
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "发送失败，请重试。";
      setLocalErrors((current) => [...current, { id: `composer-${current.length}`, message, source: "请求失败", createdAt: new Date().toISOString() }]);
    }
    if (sent) {
      setMessage("");
      setAttachments([]);
      setAttachmentError("");
      onCancelEdit?.();
    }
  };

  const addAttachments = async (files: FileList | null) => {
    if (!files?.length) return;
    setAttachmentError("");
    const next: InputAttachment[] = [];
    for (const file of Array.from(files)) {
      if (file.size > 10 * 1024 * 1024) {
        setAttachmentError(`${file.name} 超过 10MB，无法添加。`);
        continue;
      }
      const dataURL = await readFileAsDataURL(file);
      const base64 = dataURL.slice(dataURL.indexOf(",") + 1);
      const textContent = file.type.startsWith("text/") || /\.(md|markdown|json|csv|log|yaml|yml|xml|html|css|js|ts|go|py|java|rs|sql)$/i.test(file.name)
        ? await file.text()
        : undefined;
      next.push({ name: file.name, mime_type: file.type || "application/octet-stream", size: file.size, data_base64: base64, text_content: textContent });
    }
    setAttachments((current) => [...current, ...next]);
    if (attachmentInputRef.current) attachmentInputRef.current.value = "";
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.nativeEvent.isComposing || composingRef.current || event.keyCode === 229) {
      return;
    }
    if (suggestions.length > 0 && (event.key === "ArrowDown" || event.key === "ArrowUp")) {
      event.preventDefault();
      setActiveSkillIndex((current) => event.key === "ArrowDown"
        ? (current + 1) % suggestions.length
        : (current - 1 + suggestions.length) % suggestions.length);
      return;
    }
    if (suggestions.length > 0 && (event.key === "Enter" || event.key === "Tab")) {
      event.preventDefault();
      const skill = suggestions[Math.max(0, Math.min(activeSkillIndex, suggestions.length - 1))];
      selectSkill(skill);
      return;
    }
    if (suggestions.length > 0 && event.key === "Escape") {
      event.preventDefault();
      setActiveSkillIndex(-1);
      setMessage((value) => value.replace(/\$$/, ""));
      return;
    }
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      event.currentTarget.form?.requestSubmit();
    }
  };

  return (
    <form className="text-composer" onSubmit={submit}>
      {attachments.length ? <div className="composer-attachments" aria-label="Attachments">{attachments.map((attachment, index) => <div className="composer-attachment" key={`${attachment.name}-${index}`}><span>{attachment.mime_type.startsWith("image/") ? <Image size={14} /> : <File size={14} />}<span>{attachment.name}</span></span><button type="button" className="icon-button" onClick={() => setAttachments((current) => current.filter((_, itemIndex) => itemIndex !== index))} aria-label={`Remove ${attachment.name}`} title="Remove attachment"><X size={13} /></button></div>)}</div> : null}
      {selectedContext.length ? <div className="composer-selected-context" aria-label="已加入的消息上下文">
        {selectedContext.map((item) => <div className="composer-selected-context-item" key={item.id} title={item.text}>
          <span><strong>{selectedContextLabel(item)}</strong><small>{selectedContextPreview(item.text)}</small></span>
          <button className="icon-button" type="button" onClick={() => onRemoveSelectedContext?.(item.id)} aria-label={`移除${selectedContextLabel(item)}`} title="移除"><X size={13} aria-hidden="true" /></button>
        </div>)}
      </div> : null}
      <div className="text-composer-field">
        <label className="text-composer-input">
          <span className="sr-only">Text message</span>
          <textarea
            ref={textareaRef}
            aria-label="Text message"
            rows={2}
            value={message}
            onChange={(event) => setMessage(event.target.value)}
            onKeyDown={handleKeyDown}
            onCompositionStart={() => { composingRef.current = true; }}
            onCompositionEnd={() => { composingRef.current = false; }}
            disabled={disabled || isTurnActive || isRecording}
          />
          {suggestions.length ? <div className="skill-suggestions" role="listbox" aria-label="Skill suggestions">
            {suggestions.map((skill, index) => <button
              key={skill.name}
              type="button"
              role="option"
              aria-selected={index === activeSkillIndex}
              data-active={index === activeSkillIndex}
              onMouseDown={(event) => {
                event.preventDefault();
                selectSkill(skill);
              }}
            ><strong>${skill.name}</strong><span>{skill.description}</span></button>)}
          </div> : null}
        </label>
        <AgentErrorDrawer errors={drawerErrors} />
      </div>
      <div className="composer-toolbar">
        <div className="composer-voice-actions">
          <input ref={attachmentInputRef} className="sr-only" type="file" multiple accept="image/*,.txt,.md,.markdown,.json,.csv,.log,.yaml,.yml,.xml,.html,.css,.js,.ts,.go,.py,.java,.rs,.sql" onChange={(event) => void addAttachments(event.target.files)} />
          <button className="icon-button" type="button" onClick={() => attachmentInputRef.current?.click()} disabled={disabled || isTurnActive} aria-label="Add files and images" title="Add files and images"><Plus size={18} strokeWidth={2} aria-hidden="true" /></button>
          {asrAvailable || isRecording ? (
            <span title={isRecording ? undefined : asrUnavailableReason}>
              <button className="icon-button" type="button"
                onClick={() => isRecording ? onStopRecording() : onStartRecording(message)}
                disabled={!isRecording && (disabled || isTurnActive || Boolean(asrUnavailableReason))}
                aria-label={isRecording ? "Stop recording" : asrUnavailableReason ?? "Start recording"}
                title={isRecording ? "Stop recording" : asrUnavailableReason ?? "Start recording"}>
                {isRecording ? <Square size={16} aria-hidden="true" /> : <Mic size={17} aria-hidden="true" />}
              </button>
            </span>
          ) : null}
          {editingMessage ? <button className="composer-edit-cancel" type="button" onClick={() => { setMessage(""); setAttachments([]); setAttachmentError(""); onCancelEdit?.(); }} aria-label="Cancel edit" title="Cancel edit"><X size={15} aria-hidden="true" /></button> : null}
          {onPermissionModeChange ? <PermissionModeSelector value={permissionMode} onChange={onPermissionModeChange} disabled={isTurnActive} /> : null}
          {statusPhase !== "error" ? <span className="runtime-state" data-state={statusPhase} role="status">{status}</span> : null}
        </div>
        <ContextUsageIndicator usage={liveContextUsage} compaction={contextCompaction} />
        {modelControls}
        <button className="send-button" type={isTurnActive ? "button" : "submit"} onClick={isTurnActive ? onCancelTurn : undefined} disabled={isTurnActive ? disabled : cannotSend} aria-label={isTurnActive ? "Stop generation" : "Send message"} title={isTurnActive ? "Stop generation" : "Send message"}>
          {isTurnActive ? <Square size={14} aria-hidden="true" /> : <ArrowUp className="send-arrow" size={16} strokeWidth={2.2} aria-hidden="true" />}
        </button>
      </div>
      {!conversationDraft ? null : <section className="composer-workspace-card" aria-label="工作目录">
        <WorkspaceDirectoryRow
          accessToken={accessToken}
          directory={conversationDraft.primaryWorkingDir}
          label="选择主目录"
          primary
          worktree={conversationDraft.primaryMode === "worktree"}
          onDirectoryChange={(path) => updateDraft({ primaryWorkingDir: path })}
          onWorktreeChange={(worktree) => updateDraft({ primaryMode: worktree ? "worktree" : "direct" })}
          trailing={<button className="composer-add-directory" type="button" onClick={() => updateDraft({ additionalWorkingDirs: [...conversationDraft.additionalWorkingDirs, ""], additionalModes: [...conversationDraft.additionalModes, "direct"] })} aria-label="Add additional directory" title="Add additional directory"><Plus size={15} aria-hidden="true" /></button>}
        />
        {conversationDraft.additionalWorkingDirs.map((path, index) => <WorkspaceDirectoryRow
          key={`additional-${index}-${path}`}
          accessToken={accessToken}
          directory={path}
          label={`Additional directory ${index + 1}`}
          worktree={(conversationDraft.additionalModes[index] ?? "direct") === "worktree"}
          onDirectoryChange={(nextPath) => updateDraft({ additionalWorkingDirs: conversationDraft.additionalWorkingDirs.map((item, itemIndex) => itemIndex === index ? nextPath : item) })}
          onWorktreeChange={(worktree) => updateDraft({ additionalModes: conversationDraft.additionalModes.map((item, itemIndex) => itemIndex === index ? (worktree ? "worktree" : "direct") : item) })}
          trailing={<button className="icon-button danger-icon-button composer-directory-remove" type="button" onClick={() => updateDraft({ additionalWorkingDirs: conversationDraft.additionalWorkingDirs.filter((_, itemIndex) => itemIndex !== index), additionalModes: conversationDraft.additionalModes.filter((_, itemIndex) => itemIndex !== index) })} aria-label={`Remove additional directory ${index + 1}`} title="Remove additional directory"><Trash2 size={14} aria-hidden="true" /></button>}
        />)}
      </section>}
    </form>
  );
}

function refreshPromptUsage(
  usage: TextComposerProps["contextUsage"],
  prompt: string,
): TextComposerProps["contextUsage"] {
  if (!usage) return usage;
  const currentPromptTokens = estimatePromptTokens(prompt);
  const totalTokens = Math.max(0, usage.total_tokens - usage.current_prompt_tokens + currentPromptTokens);
  return {
    ...usage,
    current_prompt_tokens: currentPromptTokens,
    total_tokens: totalTokens,
    usage_ratio: usage.max_context_tokens > 0 ? totalTokens / usage.max_context_tokens : 0,
  };
}

function estimatePromptTokens(value: string) {
  const trimmed = value.trim();
  return trimmed ? Math.max(1, Math.ceil(Array.from(trimmed).length / 4)) : 0;
}

function readFileAsDataURL(file: File) {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(typeof reader.result === "string" ? reader.result : "");
    reader.onerror = () => reject(reader.error ?? new Error("读取附件失败"));
    reader.readAsDataURL(file);
  });
}

function ContextUsageIndicator({ usage, compaction }: { usage?: TextComposerProps["contextUsage"]; compaction?: RuntimeState["contextCompaction"] }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const closeTimer = useRef<number | undefined>(undefined);
  useDismissableLayer(open, ref, () => setOpen(false));
  useEffect(() => () => window.clearTimeout(closeTimer.current), []);
  const show = () => { window.clearTimeout(closeTimer.current); setOpen(true); };
  // The panel floats a few pixels above the ring, so closing is delayed to let
  // the pointer cross that gap; re-entering the ring or the panel cancels it.
  const hideSoon = () => {
    window.clearTimeout(closeTimer.current);
    closeTimer.current = window.setTimeout(() => setOpen(false), 180);
  };
  const ratio = Math.max(0, Math.min(1, usage?.usage_ratio ?? 0));
  const percent = Math.round(ratio * 100);
  const label = usage ? `Context usage ${percent} percent` : "Context usage unavailable";
  // The arc is the ring's circumference less the unused part.
  const circumference = 2 * Math.PI * 8;
  // The ring only shows the ratio; the numbers are in the panel, which opens on hover.
  return <div className="context-usage-indicator" ref={ref} data-warning={ratio >= .8} data-open={open} onMouseEnter={show} onMouseLeave={hideSoon}>
    <button type="button" className="context-usage-trigger" onClick={() => setOpen((value) => !value)} onFocus={show} onBlur={hideSoon}
      aria-expanded={open} aria-label={label} title={usage ? `已使用 ${percent}% 上下文窗口` : "发送消息后显示上下文使用情况"}>
      <svg className="context-usage-ring" viewBox="0 0 20 20" aria-hidden="true">
        <circle className="context-usage-ring-track" cx="10" cy="10" r="8" />
        <circle className="context-usage-ring-value" cx="10" cy="10" r="8" style={{ strokeDasharray: String(circumference), strokeDashoffset: String(circumference * (1 - ratio)) }} />
      </svg>
    </button>
    {open ? <ContextUsagePanel usage={usage} compaction={compaction} onClose={() => setOpen(false)} /> : null}
  </div>;
}

export function ContextUsagePanel({ usage, compaction, onClose }: { usage?: TextComposerProps["contextUsage"]; compaction?: RuntimeState["contextCompaction"]; onClose: () => void }) {
  const sections = usage ? [
    ["系统提示词", usage.system_prompt_tokens, "system"],
    ["历史消息", usage.history_tokens, "history"],
    ["Tool / MCP", usage.tools_mcp_tokens, "tools"],
    ["Skill", usage.skill_tokens, "skills"],
    ["当前输入", usage.current_prompt_tokens, "prompt"],
  ] as const : [];
  const total = usage?.total_tokens ?? 0;
  const max = usage?.max_context_tokens ?? 0;
  return <section className="context-usage-panel" aria-label="Context usage information">
    <header>
      <div><strong><BarChart3 size={15} aria-hidden="true" />上下文信息</strong><small>前端实时预估值</small></div>
      <button className="icon-button" type="button" onClick={onClose} aria-label="Close context information" title="关闭"><X size={15} aria-hidden="true" /></button>
    </header>
    {usage ? <>
      <div className="context-usage-total"><strong>{formatTokens(total)} <span>/ {formatTokens(max)}</span></strong><span>{Math.round(usage.usage_ratio * 100)}%</span></div>
      <div className="context-usage-track" aria-label={`Context usage ${Math.round(usage.usage_ratio * 100)} percent`}><span style={{ width: `${Math.min(100, Math.max(0, usage.usage_ratio * 100))}%` }} data-warning={usage.usage_ratio >= .8} /></div>
      <div className="context-usage-breakdown">{sections.map(([label, tokens, kind]) => <div className="context-usage-row" key={kind}><span><i data-kind={kind} />{label}</span><strong>{formatTokens(tokens)} <small>{total ? `${Math.round(tokens / total * 100)}%` : "0%"}</small></strong></div>)}</div>
    </> : <div className="context-usage-empty">发送一轮对话后显示详细信息</div>}
    <div className="context-compaction-state" data-status={compaction?.status ?? "idle"}>
      <div><Archive size={14} aria-hidden="true" /><strong>上下文压缩</strong><span>{compaction ? compactionLabel(compaction.status) : "未触发"}</span></div>
      {compaction?.status === "completed" ? <small>已压缩 {compaction.removed_messages} 条历史消息，节省 {formatTokens(Math.max(0, compaction.before_tokens - compaction.after_tokens))} tokens</small> : null}
      {compaction?.reason ? <small>{compaction.reason}</small> : null}
    </div>
  </section>;
}

function formatTokens(value: number) {
  if (value >= 1000) return `${(value / 1000).toFixed(value >= 10000 ? 0 : 1)}k`;
  return String(value);
}

function compactionLabel(status: "started" | "completed" | "failed") {
  if (status === "started") return "压缩中";
  if (status === "completed") return "已完成";
  return "失败";
}

function formatContextTokens(value: number) {
  return value >= 1000 ? `${(value / 1000).toFixed(value >= 10000 ? 0 : 1)}k` : String(value);
}
