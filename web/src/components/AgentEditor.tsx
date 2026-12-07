import { Bot, Check, Save, Plus, Trash2 } from "lucide-react";
import type { FormEvent } from "react";
import type { AgentConfig, DraftAgentConfig } from "../client/contracts";
import { DirectoryPicker } from "./DirectoryPicker";

interface AgentEditorProps {
  accessToken?: string;
  draft: DraftAgentConfig;
  agent: AgentConfig | null;
  status: string;
  isSaving: boolean;
  onDraftChange(draft: DraftAgentConfig): void;
  onSave(event: FormEvent<HTMLFormElement>): void;
}

export function AgentEditor({
  draft,
  agent,
  status,
  isSaving,
  onDraftChange,
  onSave,
  accessToken,
}: AgentEditorProps) {
  const fileAccess = draft.fileAccess ?? { mode: "workspace" as const, directories: [], allow_sensitive: false };
  return (
    <form className="panel config-panel" onSubmit={onSave}>
      <div className="panel-heading">
        <Bot size={18} aria-hidden="true" />
        <h2>Agent config</h2>
      </div>

      <div className="agent-basic-fields">
        <label>
          <span>工作模式</span>
          <select
            aria-label="工作模式"
            value={draft.systemPromptMode ?? "code"}
            onChange={(event) => onDraftChange({ ...draft, systemPromptMode: event.target.value as "code" | "work" })}
          >
            <option value="code">Code：软件开发</option>
            <option value="work">Work：通用协作</option>
          </select>
        </label>
        <label>
          <span>沙箱网络权限</span>
          <select
            aria-label="沙箱网络权限"
            value={draft.shellNetwork ?? "none"}
            onChange={(event) => onDraftChange({ ...draft, shellNetwork: event.target.value as "none" | "all" })}
          >
            <option value="none">关闭网络（Sandbox）</option>
            <option value="all">允许网络（Sandbox）</option>
          </select>
        </label>
        <label>
          <span>Git / SSH 凭据</span>
          <select
            aria-label="Git / SSH 凭据"
            value={draft.sshAccess ?? "none"}
            onChange={(event) => onDraftChange({ ...draft, sshAccess: event.target.value as "none" | "agent" | "host" })}
          >
            <option value="none">禁止访问</option>
            <option value="agent">使用宿主机 SSH Agent</option>
            <option value="host">直接使用宿主机 SSH</option>
          </select>
        </label>
        <label>
          <span>沙箱文件权限</span>
          <select aria-label="沙箱文件权限" value={fileAccess.mode} onChange={(event) => onDraftChange({
            ...draft, fileAccess: { ...fileAccess, mode: event.target.value as typeof fileAccess.mode },
          })}>
            <option value="workspace">工作区读写</option>
            <option value="custom">指定目录读写</option>
            <option value="all">所有目录读写</option>
          </select>
        </label>
      </div>
      <label className="agent-instructions-field">
        <span>用户 / Agent 自定义指令</span>
        <textarea
          rows={5}
          value={draft.customInstructions ?? ""}
          onChange={(event) => onDraftChange({ ...draft, customInstructions: event.target.value })}
          placeholder="例如：始终使用中文；修改代码前先运行相关测试。"
        />
      </label>
      {fileAccess.mode === "custom" ? <div className="sandbox-directory-list">
        {(fileAccess.directories ?? []).map((directory, index) => <div className="sandbox-directory-row" key={index}>
          <DirectoryPicker compact accessToken={accessToken} label={`允许写入目录 ${index + 1}`} value={directory} onChange={(value) => onDraftChange({
            ...draft, fileAccess: { ...fileAccess, directories: (fileAccess.directories ?? []).map((item, position) => position === index ? value : item) },
          })} />
          <button className="icon-button" type="button" title="移除目录" aria-label={`移除目录 ${index + 1}`} onClick={() => onDraftChange({
            ...draft, fileAccess: { ...fileAccess, directories: fileAccess.directories?.filter((_, position) => position !== index) },
          })}><Trash2 size={15} /></button>
        </div>)}
        <button type="button" className="secondary-button" onClick={() => onDraftChange({ ...draft, fileAccess: {
          ...fileAccess, directories: [...(fileAccess.directories ?? []), ""],
        } })}><Plus size={15} />添加目录</button>
      </div> : null}
      <label className="sandbox-sensitive-toggle">
        <input type="checkbox" checked={!fileAccess.allow_sensitive} onChange={(event) => onDraftChange({
          ...draft, fileAccess: { ...fileAccess, allow_sensitive: !event.target.checked },
        })} />
        <span>保护敏感路径</span>
      </label>
      <p className="muted-status">{fileAccess.mode === "all" ? "允许当前系统用户有权限访问的所有目录读写。" : "主、副目录可读写，其他非敏感目录只读。"}
        {!fileAccess.allow_sensitive ? " SSH 私钥、云凭据及容器凭据目录仍受保护。" : " 敏感路径保护已关闭。"}
      </p>
      {draft.sshAccess === "agent" ? <p className="muted-status">仅转发 SSH_AUTH_SOCK，并只读使用 known_hosts，不会复制私钥。</p> : null}
      {draft.sshAccess === "host" ? <p className="muted-status">沙箱允许读取宿主机 SSH 配置和私钥，适合没有可用 SSH Agent 的环境；请只在信任的任务中启用。</p> : null}

      <button className="primary-button" type="submit" disabled={isSaving}>
        <Save size={16} aria-hidden="true" />
        {isSaving ? "Saving" : "Save"}
      </button>

      {agent ? (
        <div className="saved-agent" aria-live="polite">
          <Check size={16} aria-hidden="true" />
          <div>
            <span>{status}</span>
          </div>
        </div>
      ) : (
        <p className="muted-status">{status}</p>
      )}
    </form>
  );
}
