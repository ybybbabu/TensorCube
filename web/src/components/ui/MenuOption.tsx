import type { ButtonHTMLAttributes, ReactNode } from "react";

export interface MenuOptionProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  children: ReactNode;
  active?: boolean;
}

export function MenuOption({ children, active = false, className = "", ...props }: MenuOptionProps) {
  return (
    <button
      {...props}
      className={`ui-menu-option${active ? " is-active" : ""}${className ? ` ${className}` : ""}`}
      data-active={active || undefined}
    >
      {children}
    </button>
  );
}
