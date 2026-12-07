import {
  Check, Gauge, Globe2, LayoutDashboard, Play, Plus, RefreshCw, Table2, Trash2, X,
} from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { InterfaceHttpClient, type CustomInterface, type CustomInterfaceSchema, type InterfaceAutomation, type InterfaceElement } from "../client/interfaceClient";
import { ModelSelector } from "./ModelSelector";
import { ManagementList, ManagementListItem } from "./ManagementList";
import { loadModelProviders, type ModelProviderConfig } from "../client/modelProviderClient";

interface InterfaceManagerProps {
  accessToken: string;
}

const emptySchema: CustomInterfaceSchema = {
  version: 1,
  layout: "grid",
  columns: 12,
  elements: [
    { id: "title", type: "heading", span: 12, props: { text: "我的界面" } },
    { id: "intro", type: "text", span: 12, props: { text: "通过对话让 Agent 创建和调整这个界面。" } },
  ],
};

export function InterfaceManager({ accessToken }: InterfaceManagerProps) {
  const client = useMemo(() => new InterfaceHttpClient(), []);
  const [items, setItems] = useState<CustomInterface[]>([]);
  const [selectedID, setSelectedID] = useState("");
  const [openIDs, setOpenIDs] = useState<string[]>([]);
  const [listCollapsed, setListCollapsed] = useState(false);
  const [selected, setSelected] = useState<CustomInterface | null>(null);
  const [automation, setAutomation] = useState<InterfaceAutomation | null>(null);
  const [automationLoading, setAutomationLoading] = useState(false);
  const [automationSaving, setAutomationSaving] = useState(false);
  const [automationRunning, setAutomationRunning] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [dialogOpen, setDialogOpen] = useState(false);
  const [refreshKey, setRefreshKey] = useState(0);
  // embed 元件的 host 白名单：部署级设置，管理页直接编辑。渲染时用它拦截
  // 未放行的 embed URL 并显示提示，而不是在创建/保存时拒绝。
  const [embedAllowHosts, setEmbedAllowHosts] = useState<string[]>([]);
  const [hostsOpen, setHostsOpen] = useState(false);
  const [hostsDraft, setHostsDraft] = useState("");
  const [hostsSaving, setHostsSaving] = useState(false);
  const [hostsError, setHostsError] = useState("");

  useEffect(() => {
    let canceled = false;
    void client.getSettings(accessToken).then((settings) => {
      if (!canceled) setEmbedAllowHosts(settings.embed_allow_hosts ?? []);
    }).catch(() => undefined);
    return () => { canceled = true; };
  }, [accessToken, client, refreshKey]);

  useEffect(() => {
    let canceled = false;
    setLoading(true);
    setError("");
    void client.list(accessToken).then((result) => {
      if (canceled) return;
      setItems(result.items);
      const ids = new Set(result.items.map((item) => item.id));
      setOpenIDs((open) => {
        const valid = open.filter((id) => ids.has(id));
        return valid.length > 0 ? valid : result.items[0]?.id ? [result.items[0].id] : [];
      });
      setSelectedID((current) => ids.has(current) ? current : result.items[0]?.id ?? "");
    }).catch((reason) => {
      if (!canceled) setError(reason instanceof Error ? reason.message : "无法读取界面");
    }).finally(() => {
      if (!canceled) setLoading(false);
    });
    return () => { canceled = true; };
  }, [accessToken, client, refreshKey]);

  useEffect(() => {
    if (!selectedID) {
      setSelected(null);
      setAutomation(null);
      return;
    }
    let canceled = false;
    void client.get(accessToken, selectedID).then((item) => {
      if (!canceled) setSelected(item);
    }).catch((reason) => {
      if (!canceled) setError(reason instanceof Error ? reason.message : "无法读取界面");
    });
    return () => { canceled = true; };
  }, [accessToken, client, selectedID, refreshKey]);

  useEffect(() => {
    if (!selectedID) return;
    let canceled = false;
    setAutomation(null);
    setAutomationLoading(true);
    void client.getAutomation(accessToken, selectedID).then((item) => {
      if (!canceled) setAutomation(item);
    }).catch((reason) => {
      if (!canceled) setError(reason instanceof Error ? reason.message : "无法读取界面指令");
    }).finally(() => {
      if (!canceled) setAutomationLoading(false);
    });
    return () => { canceled = true; };
  }, [accessToken, client, selectedID, refreshKey]);

  const remove = async () => {
    if (!selected || !window.confirm(`删除界面“${selected.name}”？`)) return;
    const removedID = selected.id;
    const nextOpenIDs = openIDs.filter((id) => id !== removedID);
    try {
      await client.remove(accessToken, removedID);
      setSelected(null);
      setAutomation(null);
      setOpenIDs(nextOpenIDs);
      setSelectedID((current) => current === removedID ? nextOpenIDs.at(-1) ?? "" : current);
      setRefreshKey((value) => value + 1);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "删除界面失败");
    }
  };

  const openHosts = async () => {
    setHostsError("");
    try {
      const settings = await client.getSettings(accessToken);
      setHostsDraft((settings.embed_allow_hosts ?? []).join("\n"));
      setHostsOpen(true);
    } catch (reason) {
      setHostsError(reason instanceof Error ? reason.message : "读取嵌入域名失败");
    }
  };

  const saveHosts = async () => {
    const hosts = hostsDraft.split(/[\n,]/).map((line) => line.trim()).filter(Boolean);
    setHostsSaving(true);
    setHostsError("");
    try {
      const settings = await client.updateSettings(accessToken, hosts);
      setHostsDraft((settings.embed_allow_hosts ?? []).join("\n"));
      setHostsOpen(false);
    } catch (reason) {
      setHostsError(reason instanceof Error ? reason.message : "保存嵌入域名失败");
    } finally {
      setHostsSaving(false);
    }
  };

  const openInterface = (id: string) => {
    setOpenIDs((current) => current.includes(id) ? current : [...current, id]);
    setSelectedID(id);
  };

  const closeInterface = (id: string) => {
    const next = openIDs.filter((item) => item !== id);
    setOpenIDs(next);
    if (selectedID === id) setSelectedID(next.at(-1) ?? "");
  };

  return (
    <section className="management-list-page" aria-label="界面管理">
      <header className="management-header">
        <div><LayoutDashboard size={19} aria-hidden="true" /><div><h2>界面</h2><p>创建个人操作台、数据看板、监控视图和设备控制界面。</p></div></div>
        <div className="management-header-actions">
          <button className="icon-button" type="button" onClick={() => setRefreshKey((value) => value + 1)} disabled={loading} aria-label="刷新界面" title="刷新"><RefreshCw size={16} /></button>
          <button className="secondary-button" type="button" onClick={() => { void openHosts(); }} title="embed 面板域名白名单"><Globe2 size={16} />嵌入域名</button>
          <button className="primary-button" type="button" onClick={() => setDialogOpen(true)}><Plus size={16} />新建界面</button>
        </div>
      </header>
      {error ? <p className="management-error" role="alert">{error}</p> : null}
      <div className="management-list-layout interface-layout" data-list-collapsed={listCollapsed}>
        <ManagementList
          title="我的界面"
          count={items.length}
          loading={loading}
          empty={{
            icon: <LayoutDashboard size={20} aria-hidden="true" />,
            title: "还没有界面",
            description: "可以新建一个空白界面，或直接在对话中让 Agent 创建。",
          }}
          collapsed={listCollapsed}
          onToggleCollapsed={() => setListCollapsed((value) => !value)}
        >
          {items.map((item) => (
            <ManagementListItem
              key={item.id}
              title={item.name}
              detail={item.description || "未填写描述"}
              icon={<LayoutDashboard size={16} aria-hidden="true" />}
              active={item.id === selectedID}
              onSelect={() => openInterface(item.id)}
            />
          ))}
        </ManagementList>
        <section className="interface-workspace">
          <div className="interface-tabs" role="tablist" aria-label="已打开的界面">
            {openIDs.map((id) => { const item = items.find((current) => current.id === id); if (!item) return null; return <div className="interface-tab" data-active={id === selectedID} key={id}><button type="button" role="tab" aria-selected={id === selectedID} onClick={() => setSelectedID(id)}>{item.name}</button><button className="interface-tab-close" type="button" onClick={() => closeInterface(id)} aria-label={`关闭 ${item.name}`} title="关闭"><X size={13} /></button></div>; })}
          </div>
          {!selected ? <div className="interface-empty interface-empty-large"><Gauge size={28} /><strong>选择一个界面</strong><span>界面可以用于信息看板、监控数据、新闻资讯、家庭设备和开发工具。</span></div> : (
            <>
              <div className="interface-toolbar">
                <div><LayoutDashboard size={17} /><div><strong>{selected.name}</strong><small>{selected.description || "由 Agent 和你共同维护的界面"}</small></div></div>
                <div className="interface-toolbar-actions">
                  <span className="interface-version">v{selected.version}</span>
                  <button className="icon-button danger-icon-button" type="button" onClick={() => void remove()} aria-label="删除界面" title="删除"><Trash2 size={16} /></button>
                </div>
              </div>
              <InterfaceRenderer schema={selected.schema} allowHosts={embedAllowHosts} onOpenHosts={() => { void openHosts(); }} />
              <InterfaceAutomationPanel
                interfaceID={selected.id}
                accessToken={accessToken}
                client={client}
                automation={automation}
                loading={automationLoading}
                saving={automationSaving}
                running={automationRunning}
                onChange={setAutomation}
                onSaving={setAutomationSaving}
                onRunning={setAutomationRunning}
                onError={setError}
              />
            </>
          )}
        </section>
      </div>
      {dialogOpen ? <CreateInterfaceDialog accessToken={accessToken} client={client} onCancel={() => setDialogOpen(false)} onSaved={(item) => { setItems((current) => [item, ...current]); setOpenIDs((current) => [...current, item.id]); setSelectedID(item.id); setDialogOpen(false); }} /> : null}
      {hostsOpen ? <div className="rename-dialog-overlay" role="presentation" onClick={(event) => { if (event.target === event.currentTarget) setHostsOpen(false); }}>
        <section className="rename-dialog interface-hosts-dialog" role="dialog" aria-modal="true" aria-labelledby="interface-hosts-title">
          <header><div><Globe2 size={18} aria-hidden="true" /><h2 id="interface-hosts-title">嵌入域名白名单</h2></div><button className="icon-button" type="button" onClick={() => setHostsOpen(false)} aria-label="关闭"><X size={17} /></button></header>
          <p className="interface-hosts-tip">每行一个 host（可含端口）。embed 元件只允许嵌入这些域名上的页面（如 Grafana 面板）；留空表示全部拒绝。</p>
          <textarea className="interface-hosts-input" rows={6} value={hostsDraft} onChange={(event) => setHostsDraft(event.target.value)} placeholder={"grafana.internal:3000\nkibana.internal:5601"} spellCheck={false} />
          {hostsError ? <p className="management-error" role="alert">{hostsError}</p> : null}
          <footer><button className="secondary-button" type="button" onClick={() => setHostsOpen(false)} disabled={hostsSaving}>取消</button><button className="primary-button" type="button" onClick={() => void saveHosts()} disabled={hostsSaving}><Check size={15} />{hostsSaving ? "保存中" : "保存"}</button></footer>
        </section>
      </div> : null}
    </section>
  );
}

function CreateInterfaceDialog({ accessToken, client, onCancel, onSaved }: { accessToken: string; client: InterfaceHttpClient; onCancel(): void; onSaved(item: CustomInterface): void }) {
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    setSaving(true);
    setError("");
    try {
      onSaved(await client.create(accessToken, { name: name.trim(), description: description.trim(), schema: { ...emptySchema, elements: emptySchema.elements.map((element) => ({ ...element, props: { ...element.props } })) } }));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "创建界面失败");
    } finally {
      setSaving(false);
    }
  };
  return <div className="interface-dialog-overlay"><form className="interface-dialog" onSubmit={(event) => void submit(event)} role="dialog" aria-modal="true" aria-label="新建界面">
    <header><div><LayoutDashboard size={18} /><strong>新建界面</strong></div><button className="icon-button" type="button" onClick={onCancel} aria-label="关闭"><X size={16} /></button></header>
    <div className="interface-dialog-body"><label><span>名称</span><input autoFocus required maxLength={120} value={name} onChange={(event) => setName(event.target.value)} placeholder="项目状态看板" /></label><label><span>描述</span><textarea rows={3} value={description} onChange={(event) => setDescription(event.target.value)} placeholder="这个界面用于展示什么信息？" /></label></div>
    {error ? <p className="management-error">{error}</p> : null}
    <footer><button className="secondary-button" type="button" onClick={onCancel}>取消</button><button className="primary-button" type="submit" disabled={saving || !name.trim()}><Check size={15} />{saving ? "创建中" : "创建界面"}</button></footer>
  </form></div>;
}

function InterfaceAutomationPanel({
  interfaceID, accessToken, client, automation, loading, saving, running, onChange, onSaving, onRunning, onError,
}: {
  interfaceID: string;
  accessToken: string;
  client: InterfaceHttpClient;
  automation: InterfaceAutomation | null;
  loading: boolean;
  saving: boolean;
  running: boolean;
  onChange(value: InterfaceAutomation): void;
  onSaving(value: boolean): void;
  onRunning(value: boolean): void;
  onError(value: string): void;
}) {
  const [providers, setProviders] = useState<ModelProviderConfig[]>([]);
  useEffect(() => {
    if (!accessToken) return;
    let canceled = false;
    void loadModelProviders(accessToken).then((items) => {
      if (!canceled) setProviders(items);
    }).catch(() => undefined);
    return () => { canceled = true; };
  }, [accessToken]);
  if (loading || !automation) return <section className="interface-automation-panel"><span className="muted-status">正在读取界面指令...</span></section>;
  const update = (patch: Partial<InterfaceAutomation>) => onChange({ ...automation, ...patch });
  const save = async () => {
    if (!automation.prompt.trim()) {
      onError("请先填写界面指令");
      return;
    }
    onSaving(true);
    onError("");
    try {
      onChange(await client.saveAutomation(accessToken, interfaceID, {
        prompt: automation.prompt.trim(), recurrence: automation.recurrence,
        interval_seconds: automation.interval_seconds, cron_expression: automation.cron_expression ?? "",
        enabled: automation.enabled,
        model_provider_id: automation.model_provider_id ?? "",
        model_id: automation.model_id ?? "",
        reasoning_effort: automation.reasoning_effort ?? "",
      }));
    } catch (reason) {
      onError(reason instanceof Error ? reason.message : "保存界面指令失败");
    } finally {
      onSaving(false);
    }
  };
  const run = async () => {
    if (!automation.task_id) {
      onError("请先保存界面指令");
      return;
    }
    onRunning(true);
    onError("");
    try {
      await client.runAutomation(accessToken, interfaceID);
      onChange(await client.getAutomation(accessToken, interfaceID));
    } catch (reason) {
      onError(reason instanceof Error ? reason.message : "执行界面指令失败");
    } finally {
      onRunning(false);
    }
  };
  const toggleSchedule = async () => {
    if (!automation.task_id) {
      update({ enabled: !automation.enabled });
      return;
    }
    onError("");
    try {
      if (automation.enabled) await client.pauseAutomation(accessToken, interfaceID);
      else await client.resumeAutomation(accessToken, interfaceID);
      onChange(await client.getAutomation(accessToken, interfaceID));
    } catch (reason) {
      onError(reason instanceof Error ? reason.message : "更新界面计划失败");
    }
  };
  return <section className="interface-automation-panel">
    <div className="interface-automation-header"><div><strong>界面指令</strong><span>手动执行或按计划让 Agent 更新这个界面</span></div><div className="interface-automation-actions"><button className="secondary-button" type="button" onClick={() => void run()} disabled={running || saving || !automation.task_id}><Play size={14} />{running ? "执行中" : "立即执行"}</button><button className="primary-button" type="button" onClick={() => void save()} disabled={saving || !automation.prompt.trim()}><Check size={14} />{saving ? "保存中" : "保存指令"}</button></div></div>
    <label className="interface-automation-prompt"><span>执行指令</span><textarea rows={4} value={automation.prompt} onChange={(event) => update({ prompt: event.target.value })} placeholder="例如：获取今天的 AI 行业资讯，整理成适合这个界面展示的内容并更新界面。" /></label>
        <div className="field-row interface-automation-model"><label className="model-select-field"><span>模型（可选）</span><ModelSelector providers={providers} placement="bottom" providerId={automation.model_provider_id ?? ""} modelId={automation.model_id ?? ""} reasoningEffort={automation.reasoning_effort ?? ""} onChange={(providerId, modelId, reasoningEffort) => update({ model_provider_id: providerId, model_id: modelId, reasoning_effort: reasoningEffort })} /></label></div>
    <div className="interface-automation-schedule"><div className="interface-automation-schedule-title"><strong>自动执行计划</strong><label className="switch-control"><input type="checkbox" checked={automation.enabled} onChange={() => void toggleSchedule()} /><span>{automation.enabled ? "已启用" : "未启用"}</span></label></div><div className="segmented-control"><button type="button" data-active={automation.recurrence === "interval"} onClick={() => update({ recurrence: "interval" })}>固定间隔</button><button type="button" data-active={automation.recurrence === "cron"} onClick={() => update({ recurrence: "cron" })}>Cron</button><button type="button" data-active={automation.recurrence === "once"} onClick={() => update({ recurrence: "once" })}>一次性</button></div>{automation.recurrence === "interval" ? <label><span>间隔（秒）</span><input type="number" min={1} value={automation.interval_seconds || 86400} onChange={(event) => update({ interval_seconds: Math.max(1, Number(event.target.value) || 1) })} /></label> : null}{automation.recurrence === "cron" ? <label><span>Cron 表达式</span><input value={automation.cron_expression ?? ""} onChange={(event) => update({ cron_expression: event.target.value })} placeholder="0 9 * * *" /></label> : null}</div>
    <div className="interface-automation-meta"><span>状态：{automationStatusLabel(automation.status)}</span><span>下次执行：{formatInterfaceDate(automation.next_run_at) || "未安排"}</span><span>最近执行：{formatInterfaceDate(automation.last_run_at) || "尚未执行"}</span><span>已执行：{automation.run_count} 次</span></div>{automation.last_error ? <p className="management-error">{automation.last_error}</p> : null}
  </section>;
}

function automationStatusLabel(status: InterfaceAutomation["status"]) {
  return ({ inactive: "未配置", active: "已启用", paused: "已暂停", running: "执行中", completed: "已完成", error: "有错误" } as Record<string, string>)[status] ?? status;
}

function formatInterfaceDate(value?: string) {
  if (!value) return "";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

function InterfaceRenderer({ schema, allowHosts, onOpenHosts }: { schema: CustomInterfaceSchema; allowHosts: string[]; onOpenHosts?(): void }) {
  const elements = Array.isArray(schema?.elements) ? schema.elements : [];
  return <div className="interface-canvas" style={{ "--interface-columns": schema?.columns || 12 } as React.CSSProperties}>{elements.map((element, index) => <InterfaceElementView key={element.id || index} element={element} allowHosts={allowHosts} onOpenHosts={onOpenHosts} />)}</div>;
}

function InterfaceElementView({ element, allowHosts, onOpenHosts }: { element: InterfaceElement; allowHosts: string[]; onOpenHosts?(): void }): ReactNode {
  const props = element.props || {};
  const children = element.children || element.elements || [];
  const span = Math.max(1, Math.min(12, Number(element.span) || 12));
  const style = { gridColumn: `span ${span}` };
  switch (element.type) {
    case "heading": return <div className="interface-element interface-heading" style={style}><h3>{textValue(props.text, "标题")}</h3></div>;
    case "text": return <div className="interface-element interface-text" style={style}>{textValue(props.text, "")}</div>;
    case "markdown": return <article className="interface-element interface-markdown" style={style}><ReactMarkdown remarkPlugins={[remarkGfm]}>{textValue(props.text ?? props.content, "")}</ReactMarkdown></article>;
    case "metric": return <div className="interface-element interface-metric" style={style}><span>{textValue(props.label, "指标")}</span><strong>{textValue(props.value, "--")}</strong>{props.delta ? <small>{textValue(props.delta, "")}</small> : null}</div>;
    case "status": return <div className="interface-element interface-status" style={style}><span className={`interface-status-dot ${String(props.tone || "neutral")}`} /><div><strong>{textValue(props.label, "状态")}</strong><small>{textValue(props.value, "未知")}</small></div></div>;
    case "tag": return <div className="interface-element interface-tag" style={style}><span>{textValue(props.text, "标签")}</span></div>;
    case "progress": return <div className="interface-element interface-progress" style={style}><div><span>{textValue(props.label, "进度")}</span><strong>{Number(props.value) || 0}%</strong></div><progress max={100} value={Math.max(0, Math.min(100, Number(props.value) || 0))} /></div>;
    case "table": return <div className="interface-element interface-table" style={style}><strong>{textValue(props.title, "数据表")}</strong><TableElement columns={props.columns} rows={props.rows} /></div>;
    case "list": return <div className="interface-element interface-list" style={style}><strong>{textValue(props.title, "列表")}</strong><ul>{arrayValue(props.items).map((item, index) => <li key={index}>{renderRichValue(item)}</li>)}</ul></div>;
    case "link": return <LinkElement props={props} style={style} />;
    case "button": return <div className="interface-element interface-control" style={style}><button type="button">{textValue(props.label || props.text, "操作")}</button></div>;
    case "input": return <div className="interface-element interface-control" style={style}><label>{textValue(props.label, "输入")}<input placeholder={textValue(props.placeholder, "")} /></label></div>;
    case "select": return <div className="interface-element interface-control" style={style}><label>{textValue(props.label, "选择")}<select defaultValue=""><option value="">请选择</option>{arrayValue(props.options).map((item, index) => <option key={index}>{String(item)}</option>)}</select></label></div>;
    case "switch": return <label className="interface-element interface-switch" style={style}><span>{textValue(props.label, "开关")}</span><input type="checkbox" /></label>;
    case "line_chart": return <ChartElement variant="line" props={props} style={style} />;
    case "bar_chart": return <ChartElement variant="bar" props={props} style={style} />;
    case "pie_chart": return <ChartElement variant="pie" props={props} style={style} />;
    case "chart": return <ChartElement variant={props.variant === "bar" || props.variant === "pie" ? props.variant : "line"} props={props} style={style} />;
    case "audio": return <MediaElement kind="audio" props={props} style={style} />;
    case "video": return <MediaElement kind="video" props={props} style={style} />;
    case "html": return <HtmlElement props={props} style={style} />;
    case "embed": return <EmbedElement props={props} style={style} allowHosts={allowHosts} onOpenHosts={onOpenHosts} />;
    case "group":
    case "columns": return <div className="interface-element interface-group" style={style}>{children.map((child, index) => <InterfaceElementView key={child.id || index} element={child} allowHosts={allowHosts} onOpenHosts={onOpenHosts} />)}</div>;
    default: return null;
  }
}

function TableElement({ columns, rows }: { columns: unknown; rows: unknown }) {
  const headers = arrayValue(columns);
  const data = Array.isArray(rows) ? rows : [];
  return <table><thead><tr>{headers.map((header, index) => <th key={index}>{renderRichValue(header)}</th>)}</tr></thead><tbody>{data.map((row, rowIndex) => <tr key={rowIndex}>{Array.isArray(row) ? row.map((value, index) => <td key={index}>{renderRichValue(value)}</td>) : <td colSpan={Math.max(headers.length, 1)}>{renderRichValue(row)}</td>}</tr>)}</tbody></table>;
}

function LinkElement({ props, style }: { props: Record<string, unknown>; style: React.CSSProperties }) {
  const href = safeMediaURL(props.url ?? props.href);
  if (!href) return null;
  return <div className="interface-element interface-link" style={style}><a href={href} target={props.target === "_self" ? "_self" : "_blank"} rel="noreferrer noopener">{textValue(props.text ?? props.label, href)}</a></div>;
}

function MediaElement({ kind, props, style }: { kind: "audio" | "video"; props: Record<string, unknown>; style: React.CSSProperties }) {
  const src = safeMediaURL(props.src ?? props.url);
  if (!src) return null;
  const title = textValue(props.title, kind === "audio" ? "音频" : "视频");
  const controls = props.controls !== false;
  return <div className={`interface-element interface-media interface-media-${kind}`} style={style}><strong>{title}</strong>{kind === "audio" ? <audio controls={controls} preload="metadata" src={src} /> : <video controls={controls} preload="metadata" src={src} />}</div>;
}

type ChartVariant = "line" | "bar" | "pie";
type ChartSeries = { name: string; values: number[]; color: string };

function ChartElement({ variant, props, style }: { variant: ChartVariant; props: Record<string, unknown>; style: React.CSSProperties }) {
  const labels = arrayValue(props.labels).map((value) => String(value));
  const series = readChartSeries(props);
  const title = textValue(props.title, variant === "line" ? "折线图" : variant === "bar" ? "柱状图" : "饼图");
  if (!series.some((item) => item.values.length > 0)) {
    return <div className="interface-element interface-chart" style={style}><strong>{title}</strong><span className="interface-chart-empty">暂无图表数据</span></div>;
  }
  return <div className="interface-element interface-chart" style={style}><strong>{title}</strong>{variant === "line" ? <LineChart labels={labels} series={series} /> : variant === "bar" ? <BarChart labels={labels} series={series} /> : <PieChart labels={labels} series={series} />}</div>;
}

function readChartSeries(props: Record<string, unknown>): ChartSeries[] {
  const colors = ["#7c5cff", "#20b8a6", "#f59e0b", "#ef6a8a", "#4f8cff"];
  if (Array.isArray(props.series)) {
    return props.series.map((item, index) => {
      const value = item && typeof item === "object" ? item as Record<string, unknown> : {};
      return { name: textValue(value.name, `系列 ${index + 1}`), values: numericArray(value.values ?? value.data), color: textValue(value.color, colors[index % colors.length]) };
    });
  }
  return [{ name: textValue(props.name, "数据"), values: numericArray(props.values ?? props.data), color: textValue(props.color, colors[0]) }];
}

function LineChart({ labels, series }: { labels: string[]; series: ChartSeries[] }) {
  const { min, max, x, y } = chartScale(labels, series);
  return <svg className="interface-chart-svg" viewBox="0 0 640 260" role="img" aria-label="折线图"><ChartGrid labels={labels} min={min} max={max} /><g>{series.map((item) => <polyline key={item.name} fill="none" stroke={item.color} strokeWidth="3" strokeLinejoin="round" strokeLinecap="round" points={item.values.map((value, index) => `${x(index, item.values.length)},${y(value)}`).join(" ")} />)}</g><ChartLegend series={series} /></svg>;
}

function BarChart({ labels, series }: { labels: string[]; series: ChartSeries[] }) {
  const { min, max, x, y } = chartScale(labels, series);
  const width = Math.max(8, Math.min(34, 52 / Math.max(series.length, 1)));
  return <svg className="interface-chart-svg" viewBox="0 0 640 260" role="img" aria-label="柱状图"><ChartGrid labels={labels} min={min} max={max} />{series.map((item, seriesIndex) => <g key={item.name}>{item.values.map((value, index) => <rect key={`${seriesIndex}-${index}`} fill={item.color} rx="3" x={x(index, item.values.length) - width * series.length / 2 + width * seriesIndex} y={Math.min(y(value), y(0))} width={width - 3} height={Math.max(1, Math.abs(y(value) - y(0)))} />)}</g>)}<ChartLegend series={series} /></svg>;
}

function PieChart({ labels, series }: { labels: string[]; series: ChartSeries[] }) {
  const values = series[0]?.values ?? [];
  const colors = ["#7c5cff", "#20b8a6", "#f59e0b", "#ef6a8a", "#4f8cff", "#8b9bb4"];
  const total = values.reduce((sum, value) => sum + Math.max(0, value), 0);
  let angle = -Math.PI / 2;
  return <div className="interface-pie-layout"><svg className="interface-pie-svg" viewBox="0 0 220 220" role="img" aria-label="饼图">{total > 0 ? values.map((value, index) => { const start = angle; const end = start + Math.max(0, value) / total * Math.PI * 2; angle = end; return <path key={index} d={piePath(110, 110, 82, start, end)} fill={colors[index % colors.length]} />; }) : null}<circle cx="110" cy="110" r="38" fill="var(--surface-soft)" /></svg><div className="interface-pie-legend">{values.map((value, index) => <span key={index}><i style={{ background: colors[index % colors.length] }} />{labels[index] || `项目 ${index + 1}`}<strong>{value}</strong></span>)}</div></div>;
}

function ChartGrid({ labels, min, max }: { labels: string[]; min: number; max: number }) {
  return <g className="interface-chart-grid"><line x1="42" y1="28" x2="624" y2="28" /><line x1="42" y1="112" x2="624" y2="112" /><line x1="42" y1="196" x2="624" y2="196" /><text x="6" y="32">{formatChartValue(max)}</text><text x="6" y="116">{formatChartValue((max + min) / 2)}</text><text x="6" y="200">{formatChartValue(min)}</text>{labels.map((label, index) => <text key={index} x={42 + (582 * index / Math.max(labels.length - 1, 1))} y="222" textAnchor="middle">{label}</text>)}</g>;
}

function ChartLegend({ series }: { series: ChartSeries[] }) {
  return <g className="interface-chart-legend">{series.map((item, index) => <g key={item.name} transform={`translate(${42 + index * 130},242)`}><circle cx="0" cy="0" r="4" fill={item.color} /><text x="8" y="4">{item.name}</text></g>)}</g>;
}

function chartScale(labels: string[], series: ChartSeries[]) {
  const values = series.flatMap((item) => item.values);
  const min = Math.min(0, ...values);
  const max = Math.max(1, ...values);
  return { min, max, x: (index: number, length: number) => 42 + 582 * index / Math.max(Math.max(labels.length, length) - 1, 1), y: (value: number) => 196 - ((value - min) / Math.max(max - min, 1)) * 168 };
}

function piePath(cx: number, cy: number, radius: number, start: number, end: number) {
  const x1 = cx + radius * Math.cos(start); const y1 = cy + radius * Math.sin(start);
  const x2 = cx + radius * Math.cos(end); const y2 = cy + radius * Math.sin(end);
  const largeArc = end - start > Math.PI ? 1 : 0;
  return `M ${cx} ${cy} L ${x1} ${y1} A ${radius} ${radius} 0 ${largeArc} 1 ${x2} ${y2} Z`;
}

function numericArray(value: unknown) {
  return arrayValue(value).map((item) => Number(item)).filter((item) => Number.isFinite(item));
}

function formatChartValue(value: number) {
  return Number.isInteger(value) ? String(value) : value.toFixed(1);
}

function renderRichValue(value: unknown): ReactNode {
  if (typeof value !== "string") return String(value ?? "");
  const parts: ReactNode[] = [];
  const pattern = /\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g;
  let cursor = 0;
  let match: RegExpExecArray | null;
  while ((match = pattern.exec(value)) !== null) {
    if (match.index > cursor) parts.push(value.slice(cursor, match.index));
    parts.push(<a key={`${match.index}-${match[2]}`} href={match[2]} target="_blank" rel="noreferrer noopener">{match[1]}</a>);
    cursor = pattern.lastIndex;
  }
  if (parts.length === 0) return value;
  if (cursor < value.length) parts.push(value.slice(cursor));
  return parts;
}

function safeMediaURL(value: unknown) {
  if (typeof value !== "string") return "";
  const url = value.trim();
  return /^(https?:\/\/|\/|\.\.?\/|data:(audio|video)\/)/i.test(url) && !/^javascript:/i.test(url) ? url : "";
}

function textValue(value: unknown, fallback: string) {
  return typeof value === "string" || typeof value === "number" ? String(value) : fallback;
}

function arrayValue(value: unknown) {
  return Array.isArray(value) ? value : [];
}


// html 元素：自包含 HTML 片段渲染在沙箱 iframe 里。sandbox="allow-scripts"
// 不带 allow-same-origin，iframe 是 opaque origin——脚本拿不到主页面的
// localStorage、cookie 或 DOM，网络也被 srcdoc 无外联的约束挡住。
// 高度通过 iframe 内部上报（仅 allow-scripts 下 postMessage 到 parent 不可用，
// 所以用固定高度档位 + resize 观察滚动高度兜底）。
function HtmlElement({ props, style }: { props: Record<string, unknown>; style: React.CSSProperties }): ReactNode {
  const content = textValue(props.content ?? props.html, "");
  const frameRef = useRef<HTMLIFrameElement>(null);
  const [height, setHeight] = useState(240);
  useEffect(() => {
    const frame = frameRef.current;
    if (!frame) return;
    const measure = () => {
      try {
        const doc = frame.contentDocument;
        if (doc && doc.body && doc.body.scrollHeight > 0) {
          setHeight(Math.min(2000, Math.max(80, doc.body.scrollHeight + 12)));
        }
      } catch { /* opaque origin: keep the default height */ }
    };
    const timer = window.setTimeout(measure, 300);
    return () => window.clearTimeout(timer);
  }, [content]);
  if (!content) return null;
  const document = `<!doctype html><html><head><meta charset="utf-8"><style>html,body{margin:0;padding:0;font:13px/1.5 Inter,system-ui,sans-serif;color:inherit;background:transparent}</style></head><body>${content}</body></html>`;
  return <div className="interface-element interface-html" style={style}>
    <iframe
      ref={frameRef}
      title="HTML 片段"
      sandbox="allow-scripts"
      srcDoc={document}
      style={{ height: `${height}px` }}
      onLoad={() => {
        const frame = frameRef.current;
        if (!frame) return;
        try {
          const doc = frame.contentDocument;
          if (doc && doc.body && doc.body.scrollHeight > 0) {
            setHeight(Math.min(2000, Math.max(80, doc.body.scrollHeight + 12)));
          }
        } catch { /* opaque origin */ }
      }}
    />
  </div>;
}


// embed 元素：受控链接面板（如 Grafana）。iframe 直连目标服务保持数据实时，
// sandbox 不带 allow-same-origin——主页面的登录态与 localStorage 对面板不可见；
// 白名单已在后端强制（interface.embed_allow_hosts）。
function EmbedElement({ props, style, allowHosts, onOpenHosts }: { props: Record<string, unknown>; style: React.CSSProperties; allowHosts: string[]; onOpenHosts?(): void }): ReactNode {
  const url = textValue(props.url, "");
  const height = Math.min(2000, Math.max(240, Number(props.height) || 420));
  if (!url) return null;
  // 渲染时校验 host 白名单：未放行显示提示卡，用户加白名单后立即恢复渲染。
  const hostAllowed = embedHostAllowed(url, allowHosts);
  if (!hostAllowed) {
    return <div className="interface-element interface-embed interface-embed-blocked" style={style}>
      <div className="interface-embed-blocked-card">
        <Globe2 size={18} aria-hidden="true" />
        <div>
          <strong>嵌入面板未放行</strong>
          <small title={url}>{url}</small>
          <p>该域名不在嵌入白名单里。到「嵌入域名」设置中添加 host 后即可显示。</p>
        </div>
        {onOpenHosts ? <button className="secondary-button" type="button" onClick={onOpenHosts}>去设置</button> : null}
      </div>
    </div>;
  }
  return <div className="interface-element interface-embed" style={style}>
    <iframe
      title={textValue(props.title, "嵌入面板")}
      sandbox="allow-scripts allow-forms allow-popups"
      src={url}
      style={{ height: `${height}px` }}
    />
  </div>;
}


// 与后端 EmbedAllowedHost 一致的 host 提取与比较：去掉 scheme/userinfo，
// 按 path/query/fragment 截断后整体（含端口）大小写不敏感比对。
function embedHostAllowed(rawURL: string, allowedHosts: string[]): boolean {
  if (!allowedHosts.length) return false;
  let rest = rawURL.trim().toLowerCase();
  rest = rest.startsWith("https://") ? rest.slice(8) : rest.startsWith("http://") ? rest.slice(7) : rest;
  for (const cut of ["/", "?", "#"]) {
    const idx = rest.indexOf(cut);
    if (idx >= 0) rest = rest.slice(0, idx);
  }
  const at = rest.indexOf("@");
  const host = at >= 0 ? rest.slice(at + 1) : rest;
  return allowedHosts.some((allowed) => host === allowed.trim().toLowerCase());
}
