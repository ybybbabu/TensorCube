import { BookOpen, CalendarClock, Home, LayoutDashboard, Library, LogOut, Settings2, Wrench } from "lucide-react";

export type MainView = "home" | "mcp" | "skills" | "knowledge" | "interfaces" | "scheduled-tasks";

interface NavigationRailProps {
  activeView: MainView;
  onChange(view: MainView): void;
  onSettings(): void;
  onLogout(): void;
  showLogout?: boolean;
}

export function NavigationRail({ activeView, onChange, onSettings, onLogout, showLogout = true }: NavigationRailProps) {
  return (
    <nav className="navigation-rail" aria-label="Primary navigation">
      <div className="navigation-rail-main">
        <button className="navigation-rail-button" type="button" data-active={activeView === "home"} onClick={() => onChange("home")} aria-label="Home" title="Home">
          <Home size={18} aria-hidden="true" />
        </button>
        <button className="navigation-rail-button" type="button" data-active={activeView === "interfaces"} onClick={() => onChange("interfaces")} aria-label="Interface management" title="界面">
          <LayoutDashboard size={18} aria-hidden="true" />
        </button>
        <button className="navigation-rail-button" type="button" data-active={activeView === "scheduled-tasks"} onClick={() => onChange("scheduled-tasks")} aria-label="Scheduled tasks" title="定时任务">
          <CalendarClock size={18} aria-hidden="true" />
        </button>
        <button className="navigation-rail-button" type="button" data-active={activeView === "mcp"} onClick={() => onChange("mcp")} aria-label="MCP management" title="MCP management">
          <Wrench size={18} aria-hidden="true" />
        </button>
        <button className="navigation-rail-button" type="button" data-active={activeView === "skills"} onClick={() => onChange("skills")} aria-label="Skill management" title="Skill management">
          <BookOpen size={18} aria-hidden="true" />
        </button>
        <button className="navigation-rail-button" type="button" data-active={activeView === "knowledge"} onClick={() => onChange("knowledge")} aria-label="Knowledge base management" title="Knowledge base management">
          <Library size={18} aria-hidden="true" />
        </button>
      </div>
      <div className="navigation-rail-bottom">
        <button className="navigation-rail-button" type="button" onClick={onSettings} aria-label="Settings" title="Settings">
          <Settings2 size={18} aria-hidden="true" />
        </button>
        {showLogout ? <button className="navigation-rail-button" type="button" onClick={onLogout} aria-label="Log out" title="Log out">
          <LogOut size={18} aria-hidden="true" />
        </button> : null}
      </div>
    </nav>
  );
}
