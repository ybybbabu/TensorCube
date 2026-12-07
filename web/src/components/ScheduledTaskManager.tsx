import {
  CalendarClock, Check, CirclePlay, Pause, Pencil, Play, Plus, RefreshCw,
  Trash2, X,
} from "lucide-react";
import { useEffect, useMemo, useState, type FormEvent } from "react";
import { DirectoryPicker } from "./DirectoryPicker";
import { ManagementList, ManagementListItem } from "./ManagementList";
import { ModelSelector } from "./ModelSelector";
import { WorkspaceDirectoryRow } from "./WorkspaceDirectoryRow";
import { loadModelProviders, type ModelProviderConfig } from "../client/modelProviderClient";
import type { WorkspaceConversation } from "./ConversationSidebar";
import {
  ScheduledTaskHttpClient,
  type ScheduledRecurrence,
  type ScheduledTargetMode,
  type ScheduledTask,
  type ScheduledTaskInput,
} from "../client/scheduledTaskClient";

interface ScheduledTaskManagerProps {
  accessToken: string;
  conversations: WorkspaceConversation[];
  defaultWorkingDir?: string;
}

const emptyDraft = (defaultWorkingDir = ""): ScheduledTaskInput => ({
  name: "",
  description: "",
  prompt: "",
  recurrence: "interval",
  interval_seconds: 300,
  cron_expression: "",
  timezone: "Asia/Shanghai",
  target_mode: "new_conversation",
  conversation_id: "",
  project_path: "",
  primary_working_dir: defaultWorkingDir,
  additional_working_dirs: [],
  primary_mode: "direct",
  additional_modes: [],
  active_skills: [],
});

export function ScheduledTaskManager({ accessToken, conversations, defaultWorkingDir = "" }: ScheduledTaskManagerProps) {
  const client = useMemo(() => new ScheduledTaskHttpClient(), []);
  const [items, setItems] = useState<ScheduledTask[]>([]);
  const [selectedID, setSelectedID] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [editing, setEditing] = useState<ScheduledTask | null>(null);
  const [refreshKey, setRefreshKey] = useState(0);

  const load = async () => {
    setLoading(true);
    setError("");
    try {
      const result = await client.list(accessToken);
      setItems(result.items);
      setSelectedID((current) => result.items.some((item) => item.id === current) ? current : result.items[0]?.id ?? "");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "无法读取定时任务");
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => { void load(); }, [accessToken, client, refreshKey]);

  const selected = items.find((item) => item.id === selectedID) ?? null;
  const runAction = async (action: () => Promise<unknown>) => {
    setError("");
    try {
      await action();
      await load();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "定时任务操作失败");
    }
  };

  const remove = async (item: ScheduledTask) => {
    if (!window.confirm(`删除定时任务“${item.name}”？`)) return;
    await runAction(() => client.remove(accessToken, item.id));
    if (selectedID === item.id) setSelectedID("");
  };

  return (
    <section className="management-list-page" aria-label="定时任务管理">
      <header className="management-header">
        <div><CalendarClock size={19} aria-hidden="true" /><div><h2>定时任务</h2><p>按一次性、间隔或 Cron 计划，让 Agent 自动执行任务。</p></div></div>
        <div className="management-header-actions">
          <button className="icon-button" type="button" onClick={() => setRefreshKey((value) => value + 1)} disabled={loading} aria-label="刷新定时任务" title="刷新"><RefreshCw size={16} /></button>
          <button className="primary-button" type="button" onClick={() => setEditing({ ...emptyDraft(defaultWorkingDir), id: "", status: "active", run_count: 0, created_at: "", updated_at: "" } as ScheduledTask)}><Plus size={16} />新建任务</button>
        </div>
      </header>
      {error ? <p className="management-error" role="alert">{error}</p> : null}
      <div className="management-list-layout scheduled-task-layout">
        <ManagementList
          title="我的任务"
          count={items.length}
          loading={loading}
          empty={{
            icon: <CalendarClock size={20} aria-hidden="true" />,
            title: "还没有定时任务",
            description: "创建后，任务会在后台按计划运行。",
          }}
        >
          {items.map((item) => (
            <ManagementListItem
              key={item.id}
              title={item.name}
              detail={formatSchedule(item)}
              icon={<span className={`scheduled-task-status-dot status-${item.status}`} title={statusLabel(item.status)} />}
              active={item.id === selectedID}
              onSelect={() => setSelectedID(item.id)}
            />
          ))}
        </ManagementList>
        <section className="scheduled-task-workspace">
          {!selected ? <div className="scheduled-task-empty scheduled-task-empty-large"><CalendarClock size={28} /><strong>选择一个定时任务</strong><span>任务可以绑定已有对话、项目，或每次创建新对话。</span></div> : (
            <>
              <div className="scheduled-task-toolbar">
                <div><CalendarClock size={17} /><div><strong>{selected.name}</strong><small>{formatTarget(selected)} · 已运行 {selected.run_count} 次</small></div></div>
                <div className="scheduled-task-actions">
                  <span className={`task-status-label status-${selected.status}`}>{statusLabel(selected.status)}</span>
                  <button className="icon-button" type="button" onClick={() => void runAction(() => selected.status === "paused" ? client.resume(accessToken, selected.id) : client.pause(accessToken, selected.id))} aria-label={selected.status === "paused" ? "恢复任务" : "暂停任务"} title={selected.status === "paused" ? "恢复" : "暂停"}>{selected.status === "paused" ? <CirclePlay size={15} /> : <Pause size={15} />}</button>
                  <button className="icon-button" type="button" onClick={() => void runAction(() => client.run(accessToken, selected.id))} aria-label="立即执行" title="立即执行"><Play size={15} /></button>
                  <button className="icon-button" type="button" onClick={() => setEditing(selected)} aria-label="编辑任务" title="编辑"><Pencil size={15} /></button>
                  <button className="icon-button danger-icon-button" type="button" onClick={() => void remove(selected)} aria-label="删除任务" title="删除"><Trash2 size={15} /></button>
                </div>
              </div>
              <div className="scheduled-task-detail">
                <div className="scheduled-task-summary-grid">
                  <div><span>计划</span><strong>{formatSchedule(selected)}</strong></div>
                  <div><span>下次运行</span><strong>{formatDate(selected.next_run_at) || "无"}</strong></div>
                  <div><span>最近运行</span><strong>{formatDate(selected.last_run_at) || "尚未运行"}</strong></div>
                </div>
                <div className="scheduled-task-prompt"><span>执行指令</span><p>{selected.prompt}</p></div>
                {selected.last_error ? <p className="management-error">{selected.last_error}</p> : null}
              </div>
            </>
          )}
        </section>
      </div>
      {editing ? <ScheduledTaskDialog accessToken={accessToken} client={client} conversations={conversations} defaultWorkingDir={defaultWorkingDir} task={editing.id ? editing : undefined} onCancel={() => setEditing(null)} onSaved={async () => { setEditing(null); await load(); }} /> : null}
    </section>
  );
}

function ScheduledTaskDialog({
  accessToken, client, conversations, defaultWorkingDir, task, onCancel, onSaved,
}: {
  accessToken: string;
  client: ScheduledTaskHttpClient;
  conversations: WorkspaceConversation[];
  defaultWorkingDir: string;
  task?: ScheduledTask;
  onCancel(): void;
  onSaved(): Promise<void>;
}) {
  const [draft, setDraft] = useState<ScheduledTaskInput>(() => task ? toInput(task) : emptyDraft(defaultWorkingDir));
  const [providers, setProviders] = useState<ModelProviderConfig[]>([]);
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    if (!accessToken) return;
    let canceled = false;
    void loadModelProviders(accessToken).then((items) => {
      if (!canceled) setProviders(items);
    }).catch(() => undefined);
    return () => { canceled = true; };
  }, [accessToken]);
  const [error, setError] = useState("");
  const set = <K extends keyof ScheduledTaskInput>(key: K, value: ScheduledTaskInput[K]) => setDraft((current) => ({ ...current, [key]: value }));
  const additionalDirs = draft.additional_working_dirs ?? [];
  const additionalModes = draft.additional_modes ?? [];
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (!draft.name?.trim() || !draft.prompt?.trim()) {
      setError("请填写任务名称和执行指令");
      return;
    }
    setSaving(true);
    setError("");
    try {
      const input = { ...draft, name: draft.name.trim(), prompt: draft.prompt.trim(), status: task?.status === "paused" ? "paused" : "active" } as ScheduledTaskInput;
      if (task) await client.update(accessToken, task.id, input);
      else await client.create(accessToken, input);
      await onSaved();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "保存定时任务失败");
    } finally {
      setSaving(false);
    }
  };
  return (
    <div className="scheduled-task-dialog-overlay">
      <form className="scheduled-task-dialog" onSubmit={(event) => void submit(event)} role="dialog" aria-modal="true" aria-label={task ? "编辑定时任务" : "新建定时任务"}>
        <header><div><CalendarClock size={18} /><strong>{task ? "编辑定时任务" : "新建定时任务"}</strong></div><button className="icon-button" type="button" onClick={onCancel} aria-label="关闭"><X size={16} /></button></header>
        <div className="scheduled-task-dialog-body">
          <div className="field-row"><label><span>名称</span><input autoFocus required value={draft.name ?? ""} onChange={(event) => set("name", event.target.value)} placeholder="每日检查项目状态" /></label><label><span>描述</span><input value={draft.description ?? ""} onChange={(event) => set("description", event.target.value)} placeholder="可选" /></label></div>
          <label><span>执行指令</span><textarea required rows={4} value={draft.prompt ?? ""} onChange={(event) => set("prompt", event.target.value)} placeholder="请检查当前项目的构建状态，并汇总异常。" /></label>
          <div className="field-row"><label className="model-select-field"><span>模型（可选）</span><ModelSelector providers={providers} placement="bottom" providerId={draft.model_provider_id ?? ""} modelId={draft.model_id ?? ""} reasoningEffort={draft.reasoning_effort ?? ""} onChange={(providerId, modelId, reasoningEffort) => setDraft((current) => ({ ...current, model_provider_id: providerId, model_id: modelId, reasoning_effort: reasoningEffort }))} /></label></div>
          <div className="scheduled-task-section"><strong>运行计划</strong><div className="segmented-control"><button type="button" data-active={draft.recurrence === "once"} onClick={() => set("recurrence", "once")}>一次性</button><button type="button" data-active={draft.recurrence === "interval"} onClick={() => set("recurrence", "interval")}>固定间隔</button><button type="button" data-active={draft.recurrence === "cron"} onClick={() => set("recurrence", "cron")}>Cron</button></div>
            {draft.recurrence === "interval" ? <label><span>间隔（秒）</span><input type="number" min={1} value={draft.interval_seconds ?? 300} onChange={(event) => set("interval_seconds", Math.max(1, Number(event.target.value) || 1))} /></label> : null}
            {draft.recurrence === "cron" ? <label><span>Cron 表达式</span><input value={draft.cron_expression ?? ""} onChange={(event) => set("cron_expression", event.target.value)} placeholder="0 */5 * * * *" /></label> : null}
          </div>
          <div className="scheduled-task-section"><strong>执行目标</strong><div className="segmented-control"><button type="button" data-active={draft.target_mode === "conversation"} onClick={() => set("target_mode", "conversation")}>已有对话</button><button type="button" data-active={draft.target_mode === "project"} onClick={() => set("target_mode", "project")}>项目</button><button type="button" data-active={draft.target_mode === "new_conversation"} onClick={() => set("target_mode", "new_conversation")}>新对话</button></div>
            {draft.target_mode === "conversation" ? <label><span>选择对话</span><select value={draft.conversation_id ?? ""} onChange={(event) => set("conversation_id", event.target.value)}><option value="">请选择对话</option>{conversations.map((conversation) => <option key={conversation.id} value={conversation.serverConversationId ?? conversation.id}>{conversation.title}</option>)}</select></label> : null}
            {draft.target_mode === "project" ? <DirectoryPicker accessToken={accessToken} label="项目主目录" value={draft.project_path ?? ""} onChange={(value) => set("project_path", value)} /> : null}
          </div>
          {draft.target_mode !== "conversation" ? <div className="scheduled-task-section"><strong>{draft.target_mode === "project" ? "项目配置" : "新对话目录"}</strong>
            <WorkspaceDirectoryRow
              accessToken={accessToken}
              directory={draft.primary_working_dir ?? ""}
              label="主目录"
              primary
              worktree={draft.primary_mode === "worktree"}
              onDirectoryChange={(path) => set("primary_working_dir", path)}
              onWorktreeChange={(worktree) => set("primary_mode", worktree ? "worktree" : "direct")}
              trailing={<button className="composer-add-directory" type="button" onClick={() => { set("additional_working_dirs", [...additionalDirs, ""]); set("additional_modes", [...additionalModes, "direct"]); }} aria-label="添加副目录" title="添加副目录"><Plus size={15} aria-hidden="true" /></button>}
            />
            {additionalDirs.map((directory, index) => <WorkspaceDirectoryRow
              key={`${directory}-${index}`}
              accessToken={accessToken}
              directory={directory}
              label={`副目录 ${index + 1}`}
              worktree={additionalModes[index] === "worktree"}
              onDirectoryChange={(path) => setDraft((current) => ({ ...current, additional_working_dirs: additionalDirs.map((item, itemIndex) => itemIndex === index ? path : item) }))}
              onWorktreeChange={(worktree) => setDraft((current) => ({ ...current, additional_modes: additionalModes.map((item, itemIndex) => itemIndex === index ? (worktree ? "worktree" : "direct") : item) }))}
              trailing={<button className="icon-button danger-icon-button composer-directory-remove" type="button" onClick={() => { set("additional_working_dirs", additionalDirs.filter((_, itemIndex) => itemIndex !== index)); set("additional_modes", additionalModes.filter((_, itemIndex) => itemIndex !== index)); }} aria-label={`删除副目录 ${index + 1}`} title="删除副目录"><Trash2 size={14} /></button>}
            />)}
          </div> : null}
        </div>
        {error ? <p className="management-error">{error}</p> : null}
        <footer><button className="secondary-button" type="button" onClick={onCancel} disabled={saving}>取消</button><button className="primary-button" type="submit" disabled={saving}><Check size={15} />{saving ? "保存中" : "保存任务"}</button></footer>
      </form>
    </div>
  );
}

function toInput(task: ScheduledTask): ScheduledTaskInput {
  return {
    name: task.name, description: task.description, prompt: task.prompt, recurrence: task.recurrence,
    interval_seconds: task.interval_seconds, cron_expression: task.cron_expression, timezone: task.timezone ?? "Asia/Shanghai", target_mode: task.target_mode,
    conversation_id: task.conversation_id ?? "", project_path: task.project_path ?? "", agent_id: task.agent_id ?? "",
    model_provider_id: task.model_provider_id ?? "", model_id: task.model_id ?? "", reasoning_effort: task.reasoning_effort ?? "",
    primary_working_dir: task.primary_working_dir ?? "", additional_working_dirs: task.additional_working_dirs ?? [],
    primary_mode: task.primary_mode ?? "direct", additional_modes: task.additional_modes ?? [], mcp_servers: task.mcp_servers ?? [],
    active_skills: task.active_skills ?? [], status: task.status,
  };
}

function formatSchedule(task: Pick<ScheduledTask, "recurrence" | "interval_seconds" | "cron_expression">) {
  if (task.recurrence === "once") return "一次性";
  if (task.recurrence === "cron") return `Cron ${task.cron_expression}`;
  return `每 ${formatDuration(task.interval_seconds)}`;
}

function formatDuration(seconds: number) {
  if (seconds >= 86400 && seconds % 86400 === 0) return `${seconds / 86400} 天`;
  if (seconds >= 3600 && seconds % 3600 === 0) return `${seconds / 3600} 小时`;
  if (seconds >= 60 && seconds % 60 === 0) return `${seconds / 60} 分钟`;
  return `${seconds} 秒`;
}

function formatTarget(task: ScheduledTask) {
  if (task.target_mode === "conversation") return "绑定已有对话";
  if (task.target_mode === "project") return `项目 ${task.project_path || ""}`;
  return "每次创建新对话";
}

function formatDate(value?: string) {
  if (!value) return "";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

function statusLabel(status: ScheduledTask["status"]) {
  return ({ active: "运行中", paused: "已暂停", running: "执行中", completed: "已完成", error: "有错误" })[status] ?? status;
}
