import { Check, Pencil, Plus, Trash2, Users, X } from "lucide-react";
import { useEffect, useState, type FormEvent } from "react";
import type { ConversationClientLike, PersonRecord } from "../client/conversationClient";
import { HttpError } from "../client/httpClient";

interface PeopleManagerProps {
  client: ConversationClientLike;
  accessToken: string;
}

interface PersonDraft {
  name: string;
  description: string;
}

const emptyDraft: PersonDraft = { name: "", description: "" };

export function PeopleManager({ client, accessToken }: PeopleManagerProps) {
  const [people, setPeople] = useState<PersonRecord[]>([]);
  const [dialog, setDialog] = useState<{ person?: PersonRecord } | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);

  const load = async () => {
    setLoading(true);
    setError("");
    try {
      setPeople(await client.people(accessToken));
    } catch {
      setError("Could not load the people library.");
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => { void load(); }, [accessToken, client]);

  const save = async (draft: PersonDraft, person?: PersonRecord) => {
    try {
      const saved = person
        ? await client.updatePerson(accessToken, person.id, draft)
        : await client.createPerson(accessToken, draft);
      setPeople((current) => person
        ? current.map((item) => item.id === saved.id ? saved : item)
        : [saved, ...current]);
      setDialog(null);
      setError("");
      return true;
    } catch {
      return false;
    }
  };

  const remove = async (person: PersonRecord) => {
    setError("");
    try {
      await client.removePerson(accessToken, person.id);
      setPeople((current) => current.filter((item) => item.id !== person.id));
    } catch (reason) {
      if (reason instanceof HttpError && reason.message.includes("invalid reference")) {
        setError("This person is used by a conversation and cannot be deleted.");
      } else {
        setError("Could not delete this person.");
      }
    }
  };

  return (
    <section className="people-manager" aria-label="People library">
      <header className="people-manager-header">
        <div><Users size={18} aria-hidden="true" /><div><h2>People management</h2><p>管理可以加入对话的人员档案。</p></div></div>
        <button className="primary-button" type="button" onClick={() => setDialog({})}><Plus size={16} aria-hidden="true" />Add person</button>
      </header>
      {error ? <p className="people-manager-error" role="alert">{error}</p> : null}
      {loading ? <p className="muted-status">Loading people...</p> : null}
      {!loading && people.length === 0 ? <div className="people-manager-empty"><Users size={22} aria-hidden="true" /><strong>No people yet</strong><span>先创建人员档案，再在新建对话时选择成员。</span></div> : null}
      {!loading && people.length > 0 ? <div className="people-manager-list">
        {people.map((person) => <article className="person-manager-row" key={person.id}>
          <div><strong>{person.name}</strong><p>{person.description || "No description"}</p></div>
          <div className="person-manager-actions">
            <button className="icon-button" type="button" onClick={() => setDialog({ person })} aria-label={`Edit ${person.name}`} title="Edit person"><Pencil size={15} aria-hidden="true" /></button>
            <button className="icon-button danger-icon-button" type="button" onClick={() => void remove(person)} aria-label={`Delete ${person.name}`} title="Delete person"><Trash2 size={15} aria-hidden="true" /></button>
          </div>
        </article>)}
      </div> : null}
      {dialog ? <PersonDialog person={dialog.person} onCancel={() => setDialog(null)} onSave={save} /> : null}
    </section>
  );
}

function PersonDialog({ person, onCancel, onSave }: {
  person?: PersonRecord;
  onCancel(): void;
  onSave(draft: PersonDraft, person?: PersonRecord): Promise<boolean>;
}) {
  const [draft, setDraft] = useState<PersonDraft>(person ? { name: person.name, description: person.description } : emptyDraft);
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const title = person ? "Edit person" : "Add person";

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const next = { name: draft.name.trim(), description: draft.description.trim() };
    if (!next.name || saving) {
      setError("Enter a name.");
      return;
    }
    setSaving(true);
    setError("");
    const saved = await onSave(next, person);
    setSaving(false);
    if (!saved) setError("Could not save this person.");
  };

  return <div className="person-dialog-overlay"><form className="person-dialog" onSubmit={(event) => void submit(event)} role="dialog" aria-modal="true" aria-label={title}>
    <header><div><Users size={18} aria-hidden="true" /><h2>{title}</h2></div><button className="icon-button" type="button" onClick={onCancel} aria-label="Close person dialog" title="Close"><X size={17} aria-hidden="true" /></button></header>
    <div className="person-dialog-body"><label><span>Name</span><input autoFocus required value={draft.name} onChange={(event) => setDraft((current) => ({ ...current, name: event.target.value }))} placeholder="Researcher" /></label><label><span>Description</span><textarea rows={4} value={draft.description} onChange={(event) => setDraft((current) => ({ ...current, description: event.target.value }))} placeholder="What perspective or expertise does this person bring?" /></label></div>
    {error ? <p className="person-dialog-error" role="alert">{error}</p> : null}
    <footer><button className="secondary-button" type="button" onClick={onCancel} disabled={saving}>Cancel</button><button className="primary-button" type="submit" disabled={saving}><Check size={16} aria-hidden="true" />{saving ? "Saving" : "Save person"}</button></footer>
  </form></div>;
}
