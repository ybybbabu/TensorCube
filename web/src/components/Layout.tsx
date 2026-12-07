import type { ReactNode } from "react";
import { DesktopTitleBar } from "./DesktopTitleBar";

interface LayoutProps {
  children: ReactNode;
}

export function Layout({ children }: LayoutProps) {
  return (
    <main className="workbench-shell">
      <h1 className="sr-only">Realtime agent control room</h1>
      <DesktopTitleBar />
      {children}
    </main>
  );
}