import { Plus, Trash2, Users, X } from "lucide-react";
import { useEffect, useState } from "react";
import type { WorkspaceConversation } from "./ConversationSidebar";
import { getBackendURL } from "../client/backendConfig";

type Member = NonNullable<WorkspaceConversation["members"]>[number];
type DispatchLog = { id: string; member_id: string; status: string; summary: string; started_at: string };

export function ConversationMembersDrawer({ conversation, accessToken }: { conversation: WorkspaceConversation; accessToken?: string }) {
  const [open, setOpen] = useState(false);
  const [members, setMembers] = useState<Member[]>(conversation.members ?? []);
  const [logs, setLogs] = useState<DispatchLog[]>([]);
  const [name, setName] = useState("");
  const [role, setRole] = useState("");
  const [description, setDescription] = useState("");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => setMembers(conversation.members ?? []), [conversation.members]);
  useEffect(() => {
    if (!open || !accessToken || !conversation.serverConversationId) return;
    const headers = { Authorization: `Bearer ${accessToken}` };
    void Promise.all([
      fetch(`${getBackendURL()}/v1/conversations/${encodeURIComponent(conversation.serverConversationId)}/members`, { headers }).then((response) => response.json()),
      fetch(`${getBackendURL()}/v1/conversations/${encodeURIComponent(conversation.serverConversationId)}/member-dispatches`, { headers }).then((response) => response.json()),
    ]).then(([memberBody, logBody]) => {
      setMembers((memberBody.items ?? []).map((item: Record<string, unknown>) => ({
        id: String(item.id), personId: item.person_id as string | undefined, name: String(item.name ?? ""), description: String(item.description ?? ""),
        roleDescription: String(item.role_description ?? ""), position: Number(item.position ?? 0), isLeader: Boolean(item.is_leader),
        scheduleEnabled: Boolean(item.schedule_enabled), scheduleIntervalSeconds: Number(item.schedule_interval_seconds ?? 300),
        status: String(item.status ?? "idle"), lastScheduledAt: item.last_scheduled_at as string | undefined, nextScheduledAt: item.next_scheduled_at as string | undefined,
      })));
      setLogs(logBody.items ?? []);
    }).catch(() => setError("无法读取成员状态"));
  }, [accessToken, conversation.serverConversationId, open]);

  const updateMember = async (member: Member, patch: Record<string, unknown>) => {
    if (!accessToken || !conversation.serverConversationId) return;
    setSaving(true);
    try {
      const response = await fetch(`${getBackendURL()}/v1/conversations/${encodeURIComponent(conversation.serverConversationId)}/members/${encodeURIComponent(member.id)}`, {
        method: "PATCH", headers: { Authorization: `Bearer ${accessToken}`, "Content-Type": "application/json" },
        body: JSON.stringify({ name: member.name, description: member.description, role_description: member.roleDescription, schedule_enabled: member.scheduleEnabled, schedule_interval_seconds: member.scheduleIntervalSeconds, ...patch }),
      });
      if (!response.ok) throw new Error(await response.text());
      const item = await response.json();
      setMembers((current) => current.map((candidate) => candidate.id === member.id ? { ...candidate, scheduleEnabled: Boolean(item.schedule_enabled), scheduleIntervalSeconds: Number(item.schedule_interval_seconds ?? 300), status: item.status ?? candidate.status } : candidate));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "保存成员失败");
    } finally {
      setSaving(false);
    }
  };

  const addMember = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!name.trim() || !accessToken || !conversation.serverConversationId) return;
    setSaving(true);
    try {
      const response = await fetch(`${getBackendURL()}/v1/conversations/${encodeURIComponent(conversation.serverConversationId)}/members`, {
        method: "POST", headers: { Authorization: `Bearer ${accessToken}`, "Content-Type": "application/json" },
        body: JSON.stringify({ name: name.trim(), description: description.trim(), role_description: role.trim() || "成员", schedule_enabled: false, schedule_interval_seconds: 300 }),
      });
      if (!response.ok) throw new Error(await response.text());
      const item = await response.json();
      setMembers((current) => [...current, { id: item.id, personId: item.person_id, name: item.name, description: item.description, roleDescription: item.role_description, position: item.position, isLeader: item.is_leader, scheduleEnabled: Boolean(item.schedule_enabled), scheduleIntervalSeconds: Number(item.schedule_interval_seconds ?? 300), status: item.status ?? "idle" }]);
      setName(""); setRole(""); setDescription("");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "添加成员失败");
    } finally {
      setSaving(false);
    }
  };

  const removeMember = async (member: Member) => {
    if (member.isLeader || !accessToken || !conversation.serverConversationId) return;
    setSaving(true);
    try {
      const response = await fetch(`${getBackendURL()}/v1/conversations/${encodeURIComponent(conversation.serverConversationId)}/members/${encodeURIComponent(member.id)}`, { method: "DELETE", headers: { Authorization: `Bearer ${accessToken}` } });
      if (!response.ok) throw new Error(await response.text());
      setMembers((current) => current.filter((candidate) => candidate.id !== member.id));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "删除成员失败");
    } finally {
      setSaving(false);
    }
  };

  return <div className="conversation-members-control">
    <button className="icon-button" type="button" onClick={() => setOpen(true)} aria-label="Conversation members" title="Conversation members"><Users size={18} aria-hidden="true" /></button>
    {open ? <><button className="drawer-backdrop" type="button" onClick={() => setOpen(false)} aria-label="Close members drawer" /><aside className="conversation-members-drawer" role="dialog" aria-modal="true" aria-label="Conversation members">
      <header><div><Users size={18} aria-hidden="true" /><strong>Conversation members</strong></div><button className="icon-button" type="button" onClick={() => setOpen(false)} aria-label="Close members drawer" title="Close"><X size={17} /></button></header>
      <div className="conversation-members-list">{members.map((member) => <div className="conversation-member-item" key={member.id}>
        <div><strong>{member.name}</strong><small>{member.isLeader ? "Leader" : member.roleDescription}</small></div>
        <label className="member-schedule-toggle"><input type="checkbox" checked={member.scheduleEnabled} disabled={saving} onChange={(event) => void updateMember(member, { schedule_enabled: event.target.checked })} /><span>调度</span></label>
        <input className="member-interval-input" type="number" min="10" step="10" value={member.scheduleIntervalSeconds || 300} disabled={saving} onChange={(event) => setMembers((current) => current.map((candidate) => candidate.id === member.id ? { ...candidate, scheduleIntervalSeconds: Number(event.target.value) } : candidate))} onBlur={() => void updateMember(member, { schedule_interval_seconds: Math.max(10, member.scheduleIntervalSeconds || 300) })} />
        <span className="member-status">{member.status}</span>
        {!member.isLeader ? <button className="icon-button danger-icon-button" type="button" onClick={() => void removeMember(member)} aria-label={`Remove ${member.name}`} title="Remove member"><Trash2 size={14} /></button> : null}
      </div>)}</div>
      <form className="conversation-member-add-form" onSubmit={(event) => void addMember(event)}><input placeholder="成员名称" value={name} onChange={(event) => setName(event.target.value)} /><input placeholder="角色" value={role} onChange={(event) => setRole(event.target.value)} /><input placeholder="职责描述" value={description} onChange={(event) => setDescription(event.target.value)} /><button type="submit" disabled={saving || !name.trim()}><Plus size={14} />添加成员</button></form>
      {error ? <p className="conversation-member-error" role="alert">{error}</p> : null}
      {logs.length ? <section className="conversation-dispatch-log"><strong>调度历史</strong>{logs.slice(0, 8).map((log) => <div key={log.id}><span>{new Date(log.started_at).toLocaleString()}</span><b>{log.status}</b><small>{log.summary}</small></div>)}</section> : null}
    </aside></> : null}
  </div>;
}
