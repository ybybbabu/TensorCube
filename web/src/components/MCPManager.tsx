import { Bot, LoaderCircle, Pencil, Plus, RefreshCw, Trash2, X } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import type { MCPServerConfig, MCPServerStatus } from "../client/contracts";
import { AgentHttpClient } from "../client/httpClient";

interface MCPManagerProps {
  servers: MCPServerConfig[];
  accessToken?: string;
  isValidating?: boolean;
  onMCPServersChange(servers: MCPServerConfig[]): Promise<void>;
}

const statusLabels = { starting: "启动中", ready: "可用", unavailable: "不可用", disabled: "已停用", unknown: "状态未知" };

export function MCPManager({ servers, accessToken, isValidating = false, onMCPServersChange }: MCPManagerProps) {
  const [statuses, setStatuses] = useState<MCPServerStatus[]>([]);
  const [isRefreshing, setIsRefreshing] = useState(false);
  const [statusError, setStatusError] = useState(false);
  const statusRequest = useRef<AbortController | null>(null);

  const refreshStatus = useCallback(async () => {
    if (!accessToken) return;
    statusRequest.current?.abort();
    const controller = new AbortController();
    statusRequest.current = controller;
    setIsRefreshing(true);
    setStatusError(false);
    try {
      const next = await new AgentHttpClient().listMCPStatus(accessToken, controller.signal);
      if (!controller.signal.aborted) setStatuses(next);
    } catch {
      if (!controller.signal.aborted) setStatusError(true);
    } finally {
      if (!controller.signal.aborted) {
        statusRequest.current = null;
        setIsRefreshing(false);
      }
    }
  }, [accessToken]);

  useEffect(() => {
    let active = true;
    setStatuses([]);
    setStatusError(false);
    setIsRefreshing(false);
    queueMicrotask(() => {
      if (active) void refreshStatus();
    });
    return () => {
      active = false;
      statusRequest.current?.abort();
      statusRequest.current = null;
    };
  }, [refreshStatus]);

  const saveServers = async (next: MCPServerConfig[]) => {
    await onMCPServersChange(next);
    statusRequest.current?.abort();
    statusRequest.current = null;
    setIsRefreshing(false);
    setStatuses((current) => current.filter(({ index }) => next[index] === servers[index]));
  };

  return <section className="panel config-panel mcp-manager" aria-busy={isValidating}>
    <header className="management-header">
      <div><Bot size={19} aria-hidden="true" /><div><h2>MCP 管理</h2><p>配置供 Agent 使用的本地进程和远程 MCP 服务。</p></div></div>
      <button className="icon-button" type="button" onClick={() => void refreshStatus()}
        disabled={!accessToken || isRefreshing || isValidating} aria-label="刷新 MCP 状态" title="刷新 MCP 状态">
        <RefreshCw size={16} className={isRefreshing ? "spin" : undefined} aria-hidden="true" />
      </button>
    </header>
    {statusError ? <p className="management-error" role="alert">无法刷新 MCP 状态</p> : null}
    <MCPServersSection servers={servers} statuses={statuses} isValidating={isValidating} onChange={saveServers} />
  </section>;
}

function MCPServersSection({ servers, statuses, isValidating = false, onChange }: { servers: MCPServerConfig[]; statuses: MCPServerStatus[]; isValidating?: boolean; onChange(servers: MCPServerConfig[]): Promise<void> }) {
  const [editor, setEditor] = useState<{ index: number; server: MCPServerConfig } | null>(null);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const busy = isValidating || pending;
  const saveServer = async (server: MCPServerConfig) => {
    const next = editor && editor.index < servers.length
      ? servers.map((item, index) => index === editor.index ? server : item)
      : [...servers, server];
    setPending(true);
    try {
      await onChange(next);
      setEditor(null);
    } finally {
      setPending(false);
    }
  };
  const applyChange = async (next: MCPServerConfig[]) => {
    setPending(true);
    setError("");
    try {
      await onChange(next);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Could not apply MCP configuration.");
    } finally {
      setPending(false);
    }
  };
  return <div className="directory-list-field mcp-list-field">
    <div className="directory-list-heading"><span>MCP servers</span><button className="icon-button" type="button" disabled={busy} onClick={() => setEditor({ index: servers.length, server: emptyMCPServer() })} aria-label="Add MCP server" title="Add MCP server"><Plus size={16} aria-hidden="true" /></button></div>
    <div className="mcp-server-list" aria-disabled={busy}>
      {servers.map((server, index) => <MCPServerRow key={`${server.name}-${index}`} server={server} index={index}
        status={statuses.find((item) => item.index === index && item.name === (server.name.trim() || `server_${index + 1}`))}
        disabled={busy}
        onToggle={() => void applyChange(servers.map((item, itemIndex) => itemIndex === index ? { ...item, enabled: item.enabled === false } : item))}
        onEdit={() => setEditor({ index, server })}
        onRemove={() => void applyChange(servers.filter((_, itemIndex) => itemIndex !== index))} />)}
    </div>
    {servers.length === 0 ? <span className="muted-status">No MCP servers mounted</span> : null}
    {error ? <p className="management-error" role="alert">{error}</p> : null}
    {editor ? <MCPServerDialog index={editor.index} initialServer={editor.server} isValidating={busy} onCancel={() => setEditor(null)} onSave={saveServer} /> : null}
  </div>;
}

function MCPServerRow({ server, index, status, disabled, onToggle, onEdit, onRemove }: { server: MCPServerConfig; index: number; status?: MCPServerStatus; disabled: boolean; onToggle(): void; onEdit(): void; onRemove(): void }) {
  const transport = server.transport ?? "stdio";
  const label = transport === "streamable_http" ? "Streamable HTTP" : "Local stdio";
  const detail = transport === "streamable_http" ? server.url || "No endpoint" : [server.command, ...(server.args ?? [])].filter(Boolean).join(" ") || "No command";
  const state = server.enabled === false ? "disabled" : status?.state ?? "unknown";
  const name = server.name || `MCP server ${index + 1}`;
  return <div className="mcp-server-row" data-disabled={server.enabled === false}>
    <div className="mcp-server-summary">
      <div className="mcp-server-heading">
        <strong>{name}</strong>
        <span className="mcp-server-status" data-state={state}>{statusLabels[state]}</span>
      </div>
      <span>{label}</span>
      <code title={detail}>{detail}</code>
      {state === "unavailable" && status?.reason ? <p className="mcp-server-reason">{status.reason}</p> : null}
    </div>
    <div className="mcp-server-actions">
      <button className="mcp-switch" type="button" role="switch" disabled={disabled} aria-checked={server.enabled !== false} onClick={onToggle} aria-label={`${server.enabled === false ? "Enable" : "Disable"} ${name}`} title={server.enabled === false ? "Enable MCP" : "Disable MCP"}><span aria-hidden="true" /></button>
      <button className="icon-button" type="button" disabled={disabled} onClick={onEdit} aria-label={`Edit ${name}`} title="Edit MCP"><Pencil size={15} aria-hidden="true" /></button>
      <button className="icon-button" type="button" disabled={disabled} onClick={onRemove} aria-label={`Remove ${name}`} title="Remove MCP"><Trash2 size={15} aria-hidden="true" /></button>
    </div>
  </div>;
}

function MCPServerDialog({ index, initialServer, isValidating, onCancel, onSave }: { index: number; initialServer: MCPServerConfig; isValidating: boolean; onCancel(): void; onSave(server: MCPServerConfig): Promise<void> }) {
  const [server, setServer] = useState(initialServer);
  const [argsText, setArgsText] = useState(formatCommandArgs(initialServer.args));
  const [envText, setEnvText] = useState(formatJSONMap(initialServer.env));
  const [headersText, setHeadersText] = useState(formatJSONMap(initialServer.headers));
  const [error, setError] = useState("");
  const transport = server.transport ?? "stdio";
  useEffect(() => { setServer(initialServer); setArgsText(formatCommandArgs(initialServer.args)); setEnvText(formatJSONMap(initialServer.env)); setHeadersText(formatJSONMap(initialServer.headers)); setError(""); }, [initialServer]);
  const save = async () => {
    const env = parseJSONMap(envText);
    const headers = parseJSONMap(headersText);
    if (env === null || headers === null) { setError("Environment and headers must be JSON objects."); return; }
    if (!server.name.trim()) { setError("A server name is required."); return; }
    if (transport === "streamable_http" && !server.url?.trim()) { setError("An MCP endpoint is required."); return; }
    if (transport === "stdio" && !server.command.trim()) { setError("A command is required."); return; }
    try { await onSave({ ...server, args: transport === "stdio" ? splitCommandArgs(argsText) : server.args ?? [], enabled: server.enabled !== false, env, headers }); } catch (reason) { setError(reason instanceof Error ? reason.message : "Could not apply MCP configuration."); }
  };
  const change = (patch: Partial<MCPServerConfig>) => setServer((current) => ({ ...current, ...patch }));
  const field = `MCP server ${index + 1}`;
  return <div className="mcp-dialog-overlay" role="presentation"><section className="mcp-dialog" role="dialog" aria-modal="true" aria-label={field} aria-busy={isValidating}><header><div><strong>{field}</strong><span>{isValidating ? "正在验证配置" : transport === "streamable_http" ? "Remote connection" : "Local process"}</span></div><button className="icon-button" type="button" disabled={isValidating} onClick={onCancel} aria-label="Close MCP editor" title="Close"><X size={17} aria-hidden="true" /></button></header><div className="mcp-dialog-body"><label><span>Name</span><input disabled={isValidating} aria-label={`${field} name`} value={server.name} placeholder="Filesystem" onChange={(event) => change({ name: event.target.value })} autoFocus /></label><label><span>Transport</span><select disabled={isValidating} aria-label={`${field} transport`} value={transport} onChange={(event) => change({ transport: event.target.value as MCPServerConfig["transport"] })}><option value="stdio">Local stdio</option><option value="streamable_http">Streamable HTTP</option></select></label>{transport === "streamable_http" ? <><label className="mcp-dialog-wide"><span>Endpoint</span><input disabled={isValidating} aria-label={`${field} URL`} value={server.url ?? ""} placeholder="https://example.com/mcp" onChange={(event) => change({ url: event.target.value })} /></label><label className="mcp-dialog-wide"><span>Headers JSON</span><textarea disabled={isValidating} aria-label={`${field} headers`} rows={6} value={headersText} placeholder='{"Authorization":"Bearer ..."}' onChange={(event) => setHeadersText(event.target.value)} /></label></> : <><label><span>Command</span><input disabled={isValidating} aria-label={`${field} command`} value={server.command} placeholder="npx" onChange={(event) => change({ command: event.target.value })} /></label><label><span>Arguments</span><input disabled={isValidating} aria-label={`${field} arguments`} value={argsText} placeholder="-y @modelcontextprotocol/server-filesystem" onChange={(event) => setArgsText(event.target.value)} /></label><label className="mcp-dialog-wide"><span>Working directory</span><input disabled={isValidating} aria-label={`${field} working directory`} value={server.cwd ?? ""} placeholder="Optional" onChange={(event) => change({ cwd: event.target.value })} /></label><label className="mcp-dialog-wide"><span>Environment JSON</span><textarea disabled={isValidating} aria-label={`${field} environment`} rows={6} value={envText} placeholder='{"API_KEY":"..."}' onChange={(event) => setEnvText(event.target.value)} /></label></>}</div>{error ? <p className="mcp-dialog-error" role="alert">{error}</p> : null}<footer><button className="secondary-button" type="button" disabled={isValidating} onClick={onCancel}>Cancel</button><button className="primary-button" type="button" disabled={isValidating} onClick={() => void save()}>{isValidating ? <><LoaderCircle size={15} className="spin" aria-hidden="true" />正在验证…</> : "Save MCP"}</button></footer></section></div>;
}

function emptyMCPServer(): MCPServerConfig { return { name: "", enabled: true, transport: "stdio", command: "", args: [] }; }
function formatJSONMap(value?: Record<string, string>) { return value ? JSON.stringify(value, null, 2) : ""; }
function formatCommandArgs(value?: string[]) { return value?.join(" ") ?? ""; }
function parseJSONMap(value: string): Record<string, string> | undefined | null {
  try { const parsed: unknown = value.trim() ? JSON.parse(value) : undefined; if (parsed === undefined) return undefined; if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) return null; return parsed as Record<string, string>; } catch { return null; }
}
function splitCommandArgs(value: string) { return value.match(/(?:[^\s"]+|"[^"]*")+/g)?.map((part) => part.replace(/^"|"$/g, "")) ?? []; }
