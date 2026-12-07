import { BookOpen, Check, Eye, Plus, RefreshCw, X } from "lucide-react";
import { useEffect, useState } from "react";
import type { SkillCreateInput, SkillDetails, SkillSummary } from "../client/contracts";

interface SkillManagerProps {
  listSkills(): Promise<SkillSummary[]>;
  readSkill(name: string): Promise<SkillDetails>;
  createSkill?(input: SkillCreateInput): Promise<SkillSummary>;
}

export function SkillManager({ listSkills, readSkill, createSkill }: SkillManagerProps) {
  const [skills, setSkills] = useState<SkillSummary[]>([]);
  const [selected, setSelected] = useState<SkillDetails | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [createOpen, setCreateOpen] = useState(false);

  const refresh = async () => {
    setLoading(true);
    setError("");
    try {
      setSkills(await listSkills());
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "无法读取 Skill 列表");
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => { void refresh(); }, []);

  const open = async (name: string) => {
    setError("");
    try {
      setSelected(await readSkill(name));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "无法读取 Skill 内容");
    }
  };

  const add = async (input: SkillCreateInput) => {
    if (!createSkill) throw new Error("当前连接不支持添加 Skill");
    await createSkill(input);
    setCreateOpen(false);
    await refresh();
  };

  return (
    <section className="skill-manager" aria-label="Skill management">
      <header className="management-header">
        <div><BookOpen size={19} aria-hidden="true" /><div><h2>Skill 管理</h2><p>读取当前 Agent 进程用户目录下的 `~/.agents/skills/`。</p></div></div>
        <div className="management-header-actions">
          {createSkill ? <button className="primary-button" type="button" onClick={() => setCreateOpen(true)}><Plus size={16} aria-hidden="true" />添加 Skill</button> : null}
          <button className="icon-button" type="button" onClick={() => void refresh()} disabled={loading} aria-label="刷新 Skill" title="刷新 Skill"><RefreshCw size={16} aria-hidden="true" /></button>
        </div>
      </header>
      {error ? <p className="management-error" role="alert">{error}</p> : null}
      {loading ? <p className="muted-status">正在读取 Skill...</p> : null}
      {!loading && skills.length === 0 ? <div className="management-empty"><BookOpen size={24} aria-hidden="true" /><strong>暂无 Skill</strong><span>请在 `~/.agents/skills/` 下放置包含 `SKILL.md` 的目录。</span></div> : null}
      <div className="skill-list">
        {skills.map((skill) => <article className="skill-row" key={skill.name}>
          <div><strong>{skill.name}</strong><p>{skill.description || "无描述"}</p></div>
          <button className="icon-button" type="button" onClick={() => void open(skill.name)} aria-label={`查看 ${skill.name}`} title="查看 SKILL.md"><Eye size={16} aria-hidden="true" /></button>
        </article>)}
      </div>
      {selected ? <div className="skill-content-overlay" role="presentation"><section className="skill-content-dialog" role="dialog" aria-modal="true" aria-label={selected.name}>
        <header><div><BookOpen size={18} aria-hidden="true" /><div><strong>{selected.name}</strong><span>{selected.description}</span></div></div><button className="icon-button" type="button" onClick={() => setSelected(null)} aria-label="关闭 Skill 内容" title="关闭"><X size={16} aria-hidden="true" /></button></header>
        <pre>{selected.content}</pre>
      </section></div> : null}
      {createOpen ? <SkillCreateDialog onCancel={() => setCreateOpen(false)} onSave={add} /> : null}
    </section>
  );
}

function SkillCreateDialog({ onCancel, onSave }: { onCancel(): void; onSave(input: SkillCreateInput): Promise<void> }) {
  const [draft, setDraft] = useState<SkillCreateInput>({ name: "", description: "", content: "" });
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const save = async () => {
    if (!draft.name.trim() || !/^[A-Za-z_][A-Za-z0-9_-]*$/.test(draft.name.trim())) { setError("名称只能使用字母、数字、下划线和连字符，且不能以数字开头。"); return; }
    if (!draft.content.trim()) { setError("请填写 Skill 指令内容。"); return; }
    setSaving(true);
    try { await onSave({ ...draft, name: draft.name.trim(), description: draft.description.trim(), content: draft.content.trim() }); }
    catch (reason) { setError(reason instanceof Error ? reason.message : "创建 Skill 失败"); }
    finally { setSaving(false); }
  };
  const change = (patch: Partial<SkillCreateInput>) => setDraft((current) => ({ ...current, ...patch }));
  return <div className="skill-content-overlay" role="presentation"><section className="skill-create-dialog" role="dialog" aria-modal="true" aria-label="添加 Skill">
    <header><div><BookOpen size={18} aria-hidden="true" /><div><strong>添加 Skill</strong><span>保存到 ~/.agents/skills/</span></div></div><button className="icon-button" type="button" onClick={onCancel} aria-label="关闭" title="关闭"><X size={16} aria-hidden="true" /></button></header>
    <div className="skill-create-body"><label><span>名称</span><input autoFocus value={draft.name} placeholder="code-review" onChange={(event) => change({ name: event.target.value })} /></label><label><span>描述</span><input value={draft.description} placeholder="代码审查工作流" onChange={(event) => change({ description: event.target.value })} /></label><label><span>SKILL.md 指令内容</span><textarea rows={14} value={draft.content} placeholder="写入 Agent 执行该 Skill 时需要遵循的指令。" onChange={(event) => change({ content: event.target.value })} /></label></div>
    {error ? <p className="management-error" role="alert">{error}</p> : null}<footer><button className="secondary-button" type="button" onClick={onCancel}>取消</button><button className="primary-button" type="button" disabled={saving} onClick={() => void save()}><Check size={16} aria-hidden="true" />{saving ? "保存中" : "保存"}</button></footer>
  </section></div>;
}
