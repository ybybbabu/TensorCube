import { Plus, MessageSquarePlus, X } from "lucide-react";
import { useState, type FormEvent } from "react";
import { WorkspaceDirectoryRow } from "./WorkspaceDirectoryRow";
type DirectoryDraft = { path: string; mode: "direct" | "worktree" };

export interface ConversationCreationInput {
  title: string;
  description: string;
  primaryWorkingDir: string;
  primaryMode: "direct" | "worktree";
  additionalWorkingDirs: string[];
  additionalModes: ("direct" | "worktree")[];
}

interface NewConversationDialogProps {
  accessToken?: string;
  defaultDirectory: string;
  onCancel(): void;
  onConfirm(input: ConversationCreationInput): Promise<void>;
}

export function NewConversationDialog({ accessToken, defaultDirectory, onCancel, onConfirm }: NewConversationDialogProps) {
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [primary, setPrimary] = useState<DirectoryDraft>({ path: defaultDirectory, mode: "direct" });
  const [additional, setAdditional] = useState<DirectoryDraft[]>([]);
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState("");

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (creating) return;
    setCreating(true);
    setError("");
    try {
      await onConfirm({
        title: title.trim(),
        description: description.trim(),
        primaryWorkingDir: primary.path.trim(),
        primaryMode: primary.mode,
        additionalWorkingDirs: additional.map((item) => item.path.trim()).filter(Boolean),
        additionalModes: additional.filter((item) => item.path.trim()).map((item) => item.mode),
      });
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "创建对话失败。");
      setCreating(false);
    }
  };

  return (
    <div className="new-conversation-overlay">
      <form className="new-conversation-dialog" onSubmit={(event) => void submit(event)} role="dialog" aria-modal="true" aria-label="New conversation">
        <header>
          <div><MessageSquarePlus size={19} aria-hidden="true" /><div><h2>New conversation</h2><p>先设置可选信息，发送首条消息时才会创建会话。</p></div></div>
          <button className="icon-button" type="button" onClick={onCancel} aria-label="Close new conversation dialog" title="Close"><X size={17} aria-hidden="true" /></button>
        </header>

        <div className="new-conversation-body">
          <section className="new-conversation-section">
            <div className="section-heading"><strong>Conversation</strong><span>标题可以留空，首条消息发送后会自动生成。</span></div>
            <label><span>Title</span><input autoFocus value={title} maxLength={120} onChange={(event) => setTitle(event.target.value)} placeholder="例如：审查支付模块的并发问题" /></label>
            <label><span>Description</span><textarea rows={3} value={description} onChange={(event) => setDescription(event.target.value)} placeholder="描述任务目标、约束和希望得到的结果。" /></label>
          </section>

          <section className="new-conversation-section">
            <div className="section-heading"><strong>Workspace directories</strong><span>每个目录都可以独立使用原目录或 Git worktree。</span></div>
            <WorkspaceDirectoryRow accessToken={accessToken} directory={primary.path} label="Primary directory" primary worktree={primary.mode === "worktree"} onDirectoryChange={(path) => setPrimary((current) => ({ ...current, path }))} onWorktreeChange={(worktree) => setPrimary((current) => ({ ...current, mode: worktree ? "worktree" : "direct" }))} />
            <div className="additional-directory-heading"><span>Additional directories</span><button className="icon-button" type="button" onClick={() => setAdditional((current) => [...current, { path: "", mode: "direct" }])} aria-label="Add additional directory" title="Add additional directory"><Plus size={16} aria-hidden="true" /></button></div>
            {additional.map((item, index) => <WorkspaceDirectoryRow accessToken={accessToken} key={index} directory={item.path} label={`Additional directory ${index + 1}`} worktree={item.mode === "worktree"} onDirectoryChange={(path) => setAdditional((current) => current.map((entry, entryIndex) => entryIndex === index ? { ...entry, path } : entry))} onWorktreeChange={(worktree) => setAdditional((current) => current.map((entry, entryIndex) => entryIndex === index ? { ...entry, mode: worktree ? "worktree" : "direct" } : entry))} trailing={<button className="icon-button danger-icon-button composer-directory-remove" type="button" onClick={() => setAdditional((current) => current.filter((_, entryIndex) => entryIndex !== index))} aria-label={`Remove Additional directory ${index + 1}`} title={`Remove Additional directory ${index + 1}`}><X size={15} aria-hidden="true" /></button>} />)}
          </section>

        </div>
        {error ? <p className="new-conversation-error" role="alert">{error}</p> : null}
        <footer><button className="secondary-button" type="button" onClick={onCancel} disabled={creating}>Cancel</button><button className="primary-button" type="submit" disabled={creating}>{creating ? "Creating" : "Create conversation"}</button></footer>
      </form>
    </div>
  );
}
