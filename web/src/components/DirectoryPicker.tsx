import { ArrowLeft, Check, ChevronRight, Folder, FolderOpen, LoaderCircle, X } from "lucide-react";
import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { listDirectories, type DirectoryBrowserItem } from "../client/filesystemClient";

function directoryName(path: string) {
  const normalized = path.replace(/[\\/]+$/, "");
  return normalized.split(/[\\/]/).filter(Boolean).pop() ?? "";
}

interface DirectoryPickerProps {
  accessToken?: string;
  label: string;
  value: string;
  required?: boolean;
  compact?: boolean;
  bare?: boolean;
  onChange(value: string): void;
}

export function DirectoryPicker({ accessToken, label, value, compact, bare, onChange }: DirectoryPickerProps) {
  const [open, setOpen] = useState(false);
  const [current, setCurrent] = useState("");
  const [parent, setParent] = useState("");
  const [items, setItems] = useState<DirectoryBrowserItem[]>([]);
  const [manualPath, setManualPath] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  const load = async (path = "") => {
    if (!accessToken) {
      setError("需要登录后浏览目录。");
      return;
    }
    setLoading(true);
    setError("");
    try {
      const result = await listDirectories(accessToken, path);
      setCurrent(result.current);
      setParent(result.parent);
      setItems(result.items);
      setManualPath(result.current);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "无法读取目录。");
    } finally {
      setLoading(false);
    }
  };

  const openPicker = () => {
    setManualPath(value);
    setOpen(true);
    void load(value.trim());
  };

  useEffect(() => {
    if (!open) return;
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false);
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [open]);

  return (
    <div className={`directory-picker${compact ? " directory-picker-compact" : ""}${bare ? " directory-picker-bare" : ""}`}>
      {compact ? null : <span className="directory-picker-heading">{label}</span>}
      <div className="directory-picker-control">
        <button className={`directory-picker-button${!compact && !bare ? " secondary-button" : ""}`} type="button" onClick={openPicker} disabled={!accessToken} aria-label={label} title={label}>
          <FolderOpen size={14} strokeWidth={1.5} aria-hidden="true" />{!compact && !bare ? "Browse" : null}
        </button>
        {bare && !value ? null : <span className="directory-picker-value" title={value || label} data-empty={!value}>
          <span>{compact ? directoryName(value) || value : value || "Not set"}</span>
        </span>}
      </div>

      {open ? createPortal(<div className="directory-browser-overlay" role="presentation" onMouseDown={(event) => { if (event.target === event.currentTarget) setOpen(false); }}>
        <section className="directory-browser-dialog" role="dialog" aria-modal="true" aria-label={`Select ${label}`}>
          <header>
            <div><FolderOpen size={18} aria-hidden="true" /><div><strong>Select directory</strong><span>{label}</span></div></div>
            <button className="icon-button" type="button" onClick={() => setOpen(false)} aria-label="Close directory browser" title="Close"><X size={17} aria-hidden="true" /></button>
          </header>
          <div className="directory-browser-toolbar">
            <button className="icon-button" type="button" onClick={() => void load(parent)} disabled={!parent || loading} aria-label="Go to parent directory" title="Parent directory"><ArrowLeft size={16} /></button>
            <input
              className="directory-browser-path"
              aria-label={`${label} path`}
              autoFocus
              value={manualPath}
              onChange={(event) => setManualPath(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "Enter") {
                  event.preventDefault();
                  const path = manualPath.trim();
                  if (path && !loading) void load(path);
                }
              }}
              placeholder="输入目录路径后回车"
            />
          </div>
          {error ? <p className="directory-browser-error" role="alert">{error}</p> : null}
          <div className="directory-browser-list">
            {loading ? <div className="directory-browser-loading"><LoaderCircle size={18} className="spin" />Loading directories...</div> : null}
            {!loading && items.map((item) => <div className="directory-browser-row" key={item.path}>
              <button type="button" onClick={() => void load(item.path)}><Folder size={16} aria-hidden="true" /><span>{item.name}</span><ChevronRight size={15} aria-hidden="true" /></button>
              <button className="icon-button" type="button" onClick={() => { onChange(item.path); setOpen(false); }} aria-label={`Select ${item.name}`} title="Select this directory"><Check size={15} /></button>
            </div>)}
            {!loading && items.length === 0 ? <p className="directory-browser-empty">No subdirectories.</p> : null}
          </div>
          <footer>
            <button className="secondary-button" type="button" onClick={() => setOpen(false)}>Cancel</button>
            <button className="primary-button" type="button" disabled={!current || loading} onClick={() => { onChange(current); setOpen(false); }}><Check size={15} aria-hidden="true" />Use this directory</button>
          </footer>
        </section>
      </div>, document.body) : null}
    </div>
  );
}
