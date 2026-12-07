import { BookOpen, Check, File, FilePenLine, Folder, FolderPlus, Plus, RefreshCw, Save, Trash2, X } from "lucide-react";
import type { FormEvent } from "react";
import { useEffect, useMemo, useRef, useState } from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { DirectoryPicker } from "./DirectoryPicker";
import { FileTree, formatBytes } from "./FileTree";
import { ManagementList, ManagementListItem } from "./ManagementList";
import { KnowledgeBaseHttpClient, type KnowledgeBase, type KnowledgeBaseFile } from "../client/knowledgeBaseClient";

interface KnowledgeBaseManagerProps {
  accessToken: string;
}
const textExtensions = new Set([".md", ".markdown", ".txt", ".json", ".yaml", ".yml", ".csv", ".toml", ".xml", ".html", ".css", ".js", ".ts", ".go", ".sql", ".sh"]);

function isEditable(path: string) {
  const dot = path.lastIndexOf(".");
  return dot >= 0 && textExtensions.has(path.slice(dot).toLowerCase());
}
export function KnowledgeBaseManager({ accessToken }: KnowledgeBaseManagerProps) {
  const client = useMemo(() => new KnowledgeBaseHttpClient(), []);
  const [bases, setBases] = useState<KnowledgeBase[]>([]);
  const [selectedID, setSelectedID] = useState("");
  const [tree, setTree] = useState<KnowledgeBaseFile[]>([]);
  const [expandedDirectories, setExpandedDirectories] = useState<Set<string>>(new Set());
  const [selectedFile, setSelectedFile] = useState<KnowledgeBaseFile | null>(null);
  const [content, setContent] = useState("");
  const [mode, setMode] = useState<"edit" | "preview">("edit");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [dialog, setDialog] = useState<"create" | "new-file" | "edit" | null>(null);
  const [renameTarget, setRenameTarget] = useState<KnowledgeBase | null>(null);
  const treeRequest = useRef(0);
  const selectedBase = bases.find((item) => item.id === selectedID);
  const selectedRoot = selectedBase?.root_path;
  const filesByDirectory = useMemo(() => {
    const result = new Map<string, KnowledgeBaseFile[]>();
    for (const file of tree) {
      const directory = file.path.slice(0, Math.max(0, file.path.lastIndexOf("/")));
      const siblings = result.get(directory);
      if (siblings) siblings.push(file);
      else result.set(directory, [file]);
    }
    return result;
  }, [tree]);

  const loadBases = async () => {
    setLoading(true);
    setError("");
    try {
      const result = await client.list(accessToken);
      setBases(result.items);
      setSelectedID((current) => result.items.some((item) => item.id === current) ? current : result.items[0]?.id ?? "");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "无法读取知识库");
    } finally {
      setLoading(false);
    }
  };

  const loadTree = async () => {
    const request = ++treeRequest.current;
    if (!selectedID) {
      return;
    }
    try {
      const { items } = await client.tree(accessToken, selectedID);
      if (request === treeRequest.current) setTree(items);
    } catch (reason) {
      if (request === treeRequest.current) setError(reason instanceof Error ? reason.message : "无法读取知识库目录");
    }
  };

  useEffect(() => { void loadBases(); }, [accessToken]);
  useEffect(() => {
    setTree([]);
    setExpandedDirectories(new Set());
    setSelectedFile(null);
    setContent("");
    void loadTree();
    return () => { treeRequest.current += 1; };
  }, [accessToken, selectedID, selectedRoot]);

  const toggleDirectory = (file: KnowledgeBaseFile) => {
    setExpandedDirectories((current) => {
      const next = new Set(current);
      if (next.has(file.path)) next.delete(file.path);
      else next.add(file.path);
      return next;
    });
  };

  const openFile = async (file: KnowledgeBaseFile) => {
    setSelectedFile(file);
    setError("");
    if (!isEditable(file.path)) {
      setContent("");
      return;
    }
    try {
      setContent((await client.readFile(accessToken, selectedID, file.path)).content);
      setMode("edit");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "无法读取文件");
    }
  };

  const saveFile = async () => {
    if (!selectedFile || !selectedID || !isEditable(selectedFile.path)) return;
    setSaving(true);
    setError("");
    try {
      await client.writeFile(accessToken, selectedID, selectedFile.path, content);
      await loadTree();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "保存文件失败");
    } finally {
      setSaving(false);
    }
  };

  const removeBase = async () => {
    const target = bases.find((item) => item.id === selectedID);
    if (!target) return;
    await confirmRemoveBase(target.id);
  };

  const confirmRemoveBase = async (id: string) => {
    const target = bases.find((item) => item.id === id);
    if (!target) return;
    if (!window.confirm(`删除知识库“${target.name}”？仅移除登记，目录中的文件不会被删除。`)) return;
    try {
      await client.remove(accessToken, id);
      if (selectedID === id) {
        setSelectedID("");
        setSelectedFile(null);
        setContent("");
      }
      await loadBases();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "删除知识库失败");
    }
  };

  const removeFile = async () => {
    if (!selectedFile || !selectedID) return;
    if (!window.confirm(`删除 ${selectedFile.path}？`)) return;
    try {
      await client.removeFile(accessToken, selectedID, selectedFile.path);
      setSelectedFile(null);
      setContent("");
      await loadTree();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "删除文件失败");
    }
  };

  return (
    <section className="management-list-page" aria-label="知识库管理">
      <header className="management-header">
        <div><BookOpen size={19} aria-hidden="true" /><div><h2>知识库</h2><p>管理 Agent 可查询的文本、图片和文档目录。</p></div></div>
        <div className="knowledge-base-header-actions">
          <button className="icon-button" type="button" onClick={() => void loadBases()} disabled={loading} aria-label="刷新知识库" title="刷新"><RefreshCw size={16} aria-hidden="true" /></button>
          <button className="primary-button" type="button" onClick={() => setDialog("create")}><Plus size={16} aria-hidden="true" />新建知识库</button>
        </div>
      </header>
      {error ? <p className="management-error" role="alert">{error}</p> : null}
      <div className="management-list-layout knowledge-base-layout">
        <ManagementList
          title="知识库"
          count={bases.length}
          loading={loading}
          empty={{ icon: <BookOpen size={20} aria-hidden="true" />, title: "还没有知识库" }}
        >
          {bases.map((item) => (
            <ManagementListItem
              key={item.id}
              title={item.name}
              detail={item.root_path}
              icon={<BookOpen size={16} aria-hidden="true" />}
              active={item.id === selectedID}
              label={`打开知识库 ${item.name}`}
              onSelect={() => setSelectedID(item.id)}
              actions={<>
                <button className="icon-button" type="button" onClick={() => { setRenameTarget(item); setDialog("edit"); }} aria-label={`编辑知识库 ${item.name}`} title="编辑名称与目录"><FilePenLine size={14} /></button>
                <button className="icon-button danger-icon-button" type="button" onClick={() => void confirmRemoveBase(item.id)} aria-label={`删除知识库 ${item.name}`} title="删除知识库"><Trash2 size={14} /></button>
              </>}
            />
          ))}
        </ManagementList>
        <section className="knowledge-base-workspace">
          {!selectedID ? <div className="knowledge-base-empty"><FolderPlus size={24} /><strong>选择或新建一个知识库</strong></div> : <>
            <div className="knowledge-base-toolbar">
              <div><Folder size={16} aria-hidden="true" /><strong>{selectedBase?.name}</strong></div>
              <button className="secondary-button" type="button" onClick={() => setDialog("new-file")}><FilePenLine size={15} aria-hidden="true" />新建文件</button>
            </div>
            <div className="knowledge-base-content">
              <nav className="knowledge-base-tree" aria-label="知识库文件目录">
                {tree.length === 0 ? <p className="muted-status">目录为空</p> : <FileTree
                  getChildren={(directory) => filesByDirectory.get(directory) ?? []}
                  expandedDirectories={expandedDirectories}
                  selectedPath={selectedFile?.path}
                  onToggleDirectory={toggleDirectory}
                  onOpenFile={(file) => void openFile(file)}
                />}
              </nav>
              <div className="knowledge-base-editor">
                {!selectedFile ? <div className="knowledge-base-empty"><FilePenLine size={22} /><span>选择一个文件开始编辑</span></div> : !isEditable(selectedFile.path) ? <div className="knowledge-base-empty"><File size={22} /><strong>{selectedFile.name}</strong><span>该文件类型可以在目录中管理，但暂不支持在线编辑。</span></div> : <>
                  <div className="knowledge-base-editor-header"><div><strong>{selectedFile.path}</strong><span>{formatBytes(selectedFile.size)}</span></div><div className="knowledge-base-editor-actions"><div className="segmented-control"><button type="button" data-active={mode === "edit"} onClick={() => setMode("edit")}>编辑</button><button type="button" data-active={mode === "preview"} onClick={() => setMode("preview")}>预览</button></div><button className="icon-button" type="button" onClick={() => void saveFile()} disabled={saving} aria-label="保存文件" title="保存"><Save size={16} /></button><button className="icon-button danger-icon-button" type="button" onClick={() => void removeFile()} aria-label="删除文件" title="删除"><Trash2 size={16} /></button></div></div>
                  {mode === "edit" ? <textarea className="knowledge-base-textarea" value={content} onChange={(event) => setContent(event.target.value)} spellCheck={false} /> : <article className="knowledge-base-preview"><ReactMarkdown remarkPlugins={[remarkGfm]}>{content}</ReactMarkdown></article>}
                </>}
              </div>
            </div>
          </>}
        </section>
      </div>
      {dialog === "create" ? <CreateKnowledgeBaseDialog accessToken={accessToken} client={client} onCancel={() => setDialog(null)} onSaved={async (item) => { setBases((current) => [item, ...current]); setSelectedID(item.id); setDialog(null); }} /> : null}
      {dialog === "edit" && renameTarget ? <EditKnowledgeBaseDialog accessToken={accessToken} client={client} knowledgeBase={renameTarget} onCancel={() => { setDialog(null); setRenameTarget(null); }} onSaved={async (item) => { setBases((current) => current.map((entry) => entry.id === item.id ? item : entry)); setDialog(null); setRenameTarget(null); }} /> : null}
      {dialog === "new-file" ? <NewFileDialog accessToken={accessToken} client={client} knowledgeBaseID={selectedID} onCancel={() => setDialog(null)} onSaved={async () => { setDialog(null); await loadTree(); }} /> : null}
    </section>
  );
}

function CreateKnowledgeBaseDialog({ accessToken, client, onCancel, onSaved }: { accessToken: string; client: KnowledgeBaseHttpClient; onCancel(): void; onSaved(item: KnowledgeBase): Promise<void> }) {
  const [name, setName] = useState("");
  const [rootPath, setRootPath] = useState("");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setSaving(true);
    try { await onSaved(await client.create(accessToken, { name: name.trim(), rootPath })); } catch (reason) { setError(reason instanceof Error ? reason.message : "创建知识库失败"); } finally { setSaving(false); }
  };
  return <div className="knowledge-base-dialog-overlay"><form className="knowledge-base-dialog" onSubmit={(event) => void submit(event)} role="dialog" aria-modal="true" aria-label="新建知识库"><header><div><BookOpen size={18} /><strong>新建知识库</strong></div><button className="icon-button" type="button" onClick={onCancel} aria-label="关闭"><X size={16} /></button></header><div className="knowledge-base-dialog-body"><label><span>名称</span><input autoFocus required value={name} onChange={(event) => setName(event.target.value)} placeholder="产品文档" /></label><DirectoryPicker accessToken={accessToken} label="知识库目录" value={rootPath} onChange={setRootPath} /></div>{error ? <p className="management-error">{error}</p> : null}<footer><button className="secondary-button" type="button" onClick={onCancel}>取消</button><button className="primary-button" type="submit" disabled={saving || !rootPath}><Check size={15} />{saving ? "保存中" : "保存"}</button></footer></form></div>;
}

function NewFileDialog({ accessToken, client, knowledgeBaseID, onCancel, onSaved }: { accessToken: string; client: KnowledgeBaseHttpClient; knowledgeBaseID: string; onCancel(): void; onSaved(): Promise<void> }) {
  const [fileName, setFileName] = useState("");
  const [content, setContent] = useState("# 新文档\n\n");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const normalizedFileName = normalizeMarkdownFileName(fileName);
  const fileNameError = validateMarkdownFileName(fileName);
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (fileNameError) {
      setError(fileNameError);
      return;
    }
    setSaving(true);
    setError("");
    try { await client.createFile(accessToken, knowledgeBaseID, normalizedFileName, content); await onSaved(); } catch (reason) { setError(reason instanceof Error ? reason.message : "新建文件失败"); } finally { setSaving(false); }
  };
  return <div className="knowledge-base-dialog-overlay"><form className="knowledge-base-dialog" onSubmit={(event) => void submit(event)} role="dialog" aria-modal="true" aria-label="新建 Markdown 文件"><header><div><FilePenLine size={18} /><strong>新建 Markdown 文件</strong></div><button className="icon-button" type="button" onClick={onCancel} aria-label="关闭"><X size={16} /></button></header><div className="knowledge-base-dialog-body"><label><span>文件名</span><input autoFocus required maxLength={120} value={fileName} onChange={(event) => { setFileName(event.target.value); setError(""); }} placeholder="getting-started" aria-invalid={Boolean(fileNameError)} /></label>{fileNameError ? <p className="management-error">{fileNameError}</p> : <p className="muted-status">保存时会自动添加 .md 后缀。</p>}<label><span>内容</span><textarea rows={9} value={content} onChange={(event) => setContent(event.target.value)} /></label></div>{error && error !== fileNameError ? <p className="management-error">{error}</p> : null}<footer><button className="secondary-button" type="button" onClick={onCancel}>取消</button><button className="primary-button" type="submit" disabled={saving || Boolean(fileNameError)}><Save size={15} />{saving ? "保存中" : "创建文件"}</button></footer></form></div>;
}

function normalizeMarkdownFileName(value: string) {
  const trimmed = value.trim();
  return trimmed.toLowerCase().endsWith(".md") ? trimmed : `${trimmed}.md`;
}

function validateMarkdownFileName(value: string) {
  const trimmed = value.trim();
  if (!trimmed) return "请输入文件名。";
  if (trimmed === "." || trimmed === ".." || trimmed.includes("/") || trimmed.includes("\\") || /[<>:"|?*\u0000-\u001f]/u.test(trimmed) || /[. ]$/u.test(trimmed)) {
    return "文件名不能包含路径分隔符或非法字符。";
  }
  if (!trimmed.toLowerCase().endsWith(".md")) return "";
  return "";
}

function EditKnowledgeBaseDialog({ accessToken, client, knowledgeBase, onCancel, onSaved }: { accessToken: string; client: KnowledgeBaseHttpClient; knowledgeBase: KnowledgeBase; onCancel(): void; onSaved(item: KnowledgeBase): Promise<void> }) {
  const [name, setName] = useState(knowledgeBase.name);
  const [rootPath, setRootPath] = useState(knowledgeBase.root_path);
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setSaving(true);
    try { await onSaved(await client.update(accessToken, knowledgeBase.id, { name: name.trim(), rootPath })); } catch (reason) { setError(reason instanceof Error ? reason.message : "保存知识库失败"); } finally { setSaving(false); }
  };
  return <div className="knowledge-base-dialog-overlay"><form className="knowledge-base-dialog" onSubmit={(event) => void submit(event)} role="dialog" aria-modal="true" aria-label="编辑知识库"><header><div><BookOpen size={18} /><strong>编辑知识库</strong></div><button className="icon-button" type="button" onClick={onCancel} aria-label="关闭"><X size={16} /></button></header><div className="knowledge-base-dialog-body"><label><span>名称</span><input autoFocus required value={name} onChange={(event) => setName(event.target.value)} /></label><DirectoryPicker accessToken={accessToken} label="知识库目录" value={rootPath} onChange={setRootPath} /></div>{error ? <p className="management-error">{error}</p> : null}<footer><button className="secondary-button" type="button" onClick={onCancel}>取消</button><button className="primary-button" type="submit" disabled={saving || !name.trim() || !rootPath}><Check size={15} />{saving ? "保存中" : "保存"}</button></footer></form></div>;
}
