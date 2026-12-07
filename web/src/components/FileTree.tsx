import { ChevronDown, ChevronRight, FileCode2, Folder } from "lucide-react";
import type { CSSProperties, ReactNode } from "react";

export interface FileTreeItem {
  path: string;
  name: string;
  is_dir: boolean;
  size: number;
}

interface FileTreeProps<T extends FileTreeItem> {
  getChildren(directory: string): readonly T[];
  expandedDirectories: ReadonlySet<string>;
  loadingDirectories?: ReadonlySet<string>;
  selectedPath?: string;
  onToggleDirectory(item: T): void;
  onOpenFile(item: T): void;
}

export function FileTree<T extends FileTreeItem>({
  getChildren, expandedDirectories, loadingDirectories, selectedPath, onToggleDirectory, onOpenFile,
}: FileTreeProps<T>) {
  const renderDirectory = (directory: string, depth: number): ReactNode => getChildren(directory).map((item) => {
    const expanded = item.is_dir && expandedDirectories.has(item.path);
    const loading = item.is_dir && loadingDirectories?.has(item.path);
    return (
      <div key={item.path}>
        <button
          className="workspace-file-tree-row"
          data-selected={selectedPath === item.path}
          data-directory={item.is_dir}
          aria-expanded={item.is_dir ? expanded : undefined}
          style={{ "--tree-depth": depth } as CSSProperties}
          type="button"
          onClick={() => item.is_dir ? onToggleDirectory(item) : onOpenFile(item)}
        >
          <span className="workspace-file-tree-label">
            {item.is_dir
              ? expanded ? <ChevronDown size={14} aria-hidden="true" /> : <ChevronRight size={14} aria-hidden="true" />
              : <span className="workspace-file-tree-spacer" />}
            {item.is_dir ? <Folder size={15} aria-hidden="true" /> : <FileCode2 size={15} aria-hidden="true" />}
            <span title={item.name}>{item.name}</span>
          </span>
          {loading ? <span className="workspace-file-tree-loading">&hellip;</span> : !item.is_dir ? <small>{formatBytes(item.size)}</small> : null}
        </button>
        {expanded ? renderDirectory(item.path, depth + 1) : null}
      </div>
    );
  });

  return <>{renderDirectory("", 0)}</>;
}

export function formatBytes(size: number) {
  if (size < 1024) return `${size} B`;
  if (size < 1024 * 1024) return `${Math.round(size / 102.4) / 10} KB`;
  return `${Math.round(size / 104857.6) / 10} MB`;
}
