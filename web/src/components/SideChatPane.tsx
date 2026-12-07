import { MessageCircle, Trash2, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { InputAttachment, SkillSummary } from "../client/contracts";
import { readModelProviders, type ModelProviderConfig } from "../client/modelProviderClient";
import type { RuntimeState } from "../state/runtimeReducer";
import type { SelectedContext } from "../client/selectionContext";
import type { ChatMessage, WorkspaceConversation } from "./ConversationSidebar";
import { AgentResponseBlocks, MessageBubble } from "./ConversationPane";
import { ModelSelector } from "./ModelSelector";
import { TextComposer } from "./TextComposer";

interface SideChatPaneProps {
  sideChats: WorkspaceConversation[];
  activeSideChatId: string;
  messages: ChatMessage[];
  runtime: RuntimeState;
  context: SelectedContext[];
  skills?: SkillSummary[];
  onSend(text: string, attachments?: InputAttachment[], references?: SelectedContext[]): Promise<boolean>;
  onCancel(): void;
  onClose(): void;
  onDelete(): void | Promise<void>;
  onModelChange?(conversationId: string, providerId: string, modelId: string, reasoningEffort: string): void;
  onPermissionModeChange?(conversationId: string, mode: "approval" | "full_access"): void;
}

export function SideChatPane({
  sideChats,
  activeSideChatId,
  messages,
  runtime,
  context,
  skills = [],
  onSend,
  onCancel,
  onClose,
  onDelete,
  onModelChange,
  onPermissionModeChange,
}: SideChatPaneProps) {
  const streamRef = useRef<HTMLDivElement>(null);
  const [elapsedNow, setElapsedNow] = useState(() => Date.now());
  const [providers, setProviders] = useState<ModelProviderConfig[]>(readModelProviders);
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const active = sideChats.find((item) => item.id === activeSideChatId);
  const [modelState, setModelState] = useState(() => readConversationModel(active));
  const isTurnActive = runtime.phase === "busy";

  useEffect(() => {
    setModelState(readConversationModel(active));
  }, [active?.id, active?.modelProviderId, active?.modelId, active?.reasoningEffort]);

  useEffect(() => {
    const refresh = () => setProviders(readModelProviders());
    window.addEventListener("models:providers-changed", refresh);
    window.addEventListener("storage", refresh);
    return () => {
      window.removeEventListener("models:providers-changed", refresh);
      window.removeEventListener("storage", refresh);
    };
  }, []);

  useEffect(() => {
    if (!isTurnActive) return;
    const timer = window.setInterval(() => setElapsedNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [isTurnActive]);

  useEffect(() => {
    if (!streamRef.current) return;
    streamRef.current.scrollTop = Math.max(0, streamRef.current.scrollHeight - streamRef.current.clientHeight);
    // Thought text grows without changing turnBlocks; follow it too so the
    // live reasoning stays in view while streaming.
  }, [activeSideChatId, messages.length, runtime.turnBlocks.length, runtime.assistantText, runtime.thoughtText, runtime.status]);

  const updateModel = (next: { providerId: string; model: string; reasoningEffort: string }) => {
    setModelState(next);
    if (!active) return;
    window.localStorage.setItem(`models.conversation.${active.id}`, JSON.stringify(next));
    onModelChange?.(active.id, next.providerId, next.model, next.reasoningEffort);
  };

  const confirmDelete = async () => {
    if (deleting) return;
    setDeleting(true);
    try {
      await onDelete();
      setDeleteConfirmOpen(false);
    } finally {
      setDeleting(false);
    }
  };

  return (
    <section className="side-chat-pane" aria-label="Side chat">
      <header className="side-chat-header">
        <div><MessageCircle size={16} aria-hidden="true" /><strong>侧边聊天</strong><span>{active?.title ?? "选择一个侧边聊天"}</span></div>
        {active ? <div className="side-chat-header-actions">
          <button className="icon-button danger-icon-button" type="button" onClick={() => setDeleteConfirmOpen(true)} aria-label="Delete side chat" title="删除当前侧边聊天"><Trash2 size={15} aria-hidden="true" /></button>
          <button className="icon-button" type="button" onClick={onClose} aria-label="Close side chat" title="关闭当前侧边聊天"><X size={16} aria-hidden="true" /></button>
        </div> : null}
      </header>
      {!active ? <div className="side-chat-empty"><MessageCircle size={22} aria-hidden="true" /><span>从消息或文件中划选内容后发起侧边聊天。</span></div> : null}
      {active ? <div className="side-chat-content">
        <div className="side-chat-messages" ref={streamRef} aria-live="polite">
          {messages.map((message) => <MessageBubble key={message.id} message={message} />)}
          {isTurnActive && runtime.turnBlocks.length ? <article className="live-turn side-chat-live-turn">
            <header className="live-turn-header"><div className="live-turn-elapsed">用时 {formatElapsed(runtime.turnStartedAt ? elapsedNow - runtime.turnStartedAt : 0)}</div><div className="live-turn-divider" /></header>
            <div className="live-turn-content"><AgentResponseBlocks blocks={runtime.turnBlocks} live /></div>
          </article> : null}
          {isTurnActive && !runtime.turnBlocks.length ? <div className="side-chat-status" role="status">{runtime.status}</div> : null}
        </div>
        <TextComposer
          key={activeSideChatId}
          errors={runtime.errors}
          disabled={false}
          status={runtime.status}
          statusPhase={runtime.phase}
          isTurnActive={isTurnActive}
          isRecording={false}
          hasTurnHandle={Boolean(runtime.turnId)}
          onStartRecording={() => undefined}
          onStopRecording={() => undefined}
          onCancelTurn={onCancel}
          onSend={(text, attachments, references) => onSend(text, attachments, references)}
          skills={skills}
          selectedContext={context}
          onRemoveSelectedContext={() => undefined}
          permissionMode={active.toolPermissionMode ?? "approval"}
          onPermissionModeChange={onPermissionModeChange ? (mode) => onPermissionModeChange(active.id, mode) : undefined}
          modelControls={providers.length ? <ModelSelector
            providers={providers}
            providerId={modelState.providerId}
            modelId={modelState.model}
            reasoningEffort={modelState.reasoningEffort}
            disabled={isTurnActive}
            ariaLabel="Side chat model"
            onChange={(providerId, modelId, reasoningEffort) => updateModel({ providerId, model: modelId, reasoningEffort })}
          /> : undefined}
        />
      </div> : null}
      {deleteConfirmOpen && active ? <div className="side-chat-delete-overlay" role="presentation">
        <section className="side-chat-delete-dialog" role="dialog" aria-modal="true" aria-labelledby="side-chat-delete-title">
          <header><Trash2 size={17} aria-hidden="true" /><strong id="side-chat-delete-title">删除侧边聊天</strong></header>
          <p>确定删除“{active.title}”？对话记录将从列表中移除。</p>
          <footer><button className="secondary-button" type="button" onClick={() => setDeleteConfirmOpen(false)} disabled={deleting}>取消</button><button className="danger-button" type="button" onClick={() => void confirmDelete()} disabled={deleting}><Trash2 size={14} aria-hidden="true" />{deleting ? "删除中" : "确认删除"}</button></footer>
        </section>
      </div> : null}
    </section>
  );
}

function readConversationModel(conversation?: WorkspaceConversation) {
  let stored: { providerId?: string; model?: string; reasoningEffort?: string } = {};
  if (conversation) {
    try {
      stored = JSON.parse(window.localStorage.getItem(`models.conversation.${conversation.id}`) ?? "{}");
    } catch {
      stored = {};
    }
  }
  return {
    providerId: stored.providerId || conversation?.modelProviderId || "",
    model: stored.model || conversation?.modelId || "",
    reasoningEffort: stored.reasoningEffort || conversation?.reasoningEffort || "",
  };
}

function formatElapsed(value: number) {
  const seconds = Math.max(0, Math.floor(value / 1000));
  const minutes = Math.floor(seconds / 60);
  return minutes ? `${minutes}分${seconds % 60}秒` : `${seconds}秒`;
}
