import { ChevronRight, LoaderCircle } from "lucide-react";
import { useId, type ReactNode } from "react";

interface ManagementListProps {
  title: string;
  count: number;
  loading: boolean;
  empty: { icon: ReactNode; title: string; description?: string };
  children: ReactNode;
  collapsed?: boolean;
  onToggleCollapsed?(): void;
}

export function ManagementList({
  title, count, loading, empty, children, collapsed = false, onToggleCollapsed,
}: ManagementListProps) {
  const listID = useId();
  const toggleLabel = `${collapsed ? "展开" : "收起"}${title}`;
  return (
    <aside className="management-list" aria-label={title} data-collapsed={collapsed}>
      <header className="management-list-heading">
        <span className="management-list-title">{title}</span>
        <span className="management-list-count">{count}</span>
        {onToggleCollapsed ? (
          <button
            className="icon-button management-list-toggle"
            type="button"
            onClick={onToggleCollapsed}
            aria-label={toggleLabel}
            aria-expanded={!collapsed}
            aria-controls={listID}
            title={toggleLabel}
          >
            <ChevronRight size={14} aria-hidden="true" />
          </button>
        ) : null}
      </header>
      <div className="management-list-items" id={listID} aria-busy={loading}>
        {loading ? (
          <p className="management-list-status" role="status">
            <LoaderCircle size={15} className="spin" aria-hidden="true" />正在读取...
          </p>
        ) : count === 0 ? (
          <div className="management-list-empty">
            {empty.icon}<strong>{empty.title}</strong>
            {empty.description ? <span>{empty.description}</span> : null}
          </div>
        ) : null}
        {children}
      </div>
    </aside>
  );
}

interface ManagementListItemProps {
  title: string;
  detail: string;
  icon: ReactNode;
  active: boolean;
  onSelect(): void;
  label?: string;
  actions?: ReactNode;
}

export function ManagementListItem({ title, detail, icon, active, onSelect, label, actions }: ManagementListItemProps) {
  return (
    <div className="management-list-row" data-active={active}>
      <button
        className="management-list-select"
        type="button"
        onClick={onSelect}
        aria-label={label ?? title}
        aria-current={active || undefined}
        title={title}
      >
        <span className="management-list-icon">{icon}</span>
        <span className="management-list-copy">
          <strong>{title}</strong>
          <small title={detail}>{detail}</small>
        </span>
        {actions ? null : <ChevronRight className="management-list-chevron" size={14} aria-hidden="true" />}
      </button>
      {actions ? <div className="management-list-actions">{actions}</div> : null}
    </div>
  );
}
