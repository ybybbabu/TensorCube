import type { HTMLAttributes, ReactNode } from "react";

export interface ScrollAreaProps extends HTMLAttributes<HTMLDivElement> {
  children: ReactNode;
  ariaLabel?: string;
}

export function ScrollArea({ children, className = "", ariaLabel, ...props }: ScrollAreaProps) {
  return (
    <div className={`ui-scroll-area${className ? ` ${className}` : ""}`} {...props}>
      <div className="ui-scroll-area-viewport" aria-label={ariaLabel}>
        {children}
      </div>
    </div>
  );
}
