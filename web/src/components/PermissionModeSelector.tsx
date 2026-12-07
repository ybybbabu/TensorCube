import { Check, ChevronDown, ShieldCheck } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { MenuOption, PopoverSurface } from "./ui";

type PermissionMode = "approval" | "full_access";

const OPTIONS: Array<{ value: PermissionMode; label: string; description: string }> = [
  { value: "approval", label: "请求批准", description: "执行工具前请求确认" },
  {
    value: "full_access",
    label: "完全权限",
    description: "Agent 无需审批即可运行命令、修改或删除文件，可能造成数据丢失。",
  },
];

export function PermissionModeSelector({
  value,
  disabled = false,
  onChange,
}: {
  value: PermissionMode;
  disabled?: boolean;
  onChange(mode: PermissionMode): void;
}) {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const selected = OPTIONS.find((item) => item.value === value) ?? OPTIONS[0];

  useEffect(() => {
    if (!open) return;
    const dismiss = (event: PointerEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", dismiss);
    return () => document.removeEventListener("pointerdown", dismiss);
  }, [open]);

  return (
    <div ref={rootRef} className="permission-mode-selector">
      <span className="sr-only">Tool permission mode</span>
      <button
        className="permission-mode-trigger"
        data-mode={selected.value}
        type="button"
        aria-label="Tool permission mode"
        aria-expanded={open}
        aria-haspopup="menu"
        disabled={disabled}
        title={selected.label}
        onClick={() => setOpen((current) => !current)}
      >
        <ShieldCheck size={13} aria-hidden="true" />
        <span>{selected.label}</span>
        <ChevronDown size={12} aria-hidden="true" />
      </button>
      {open ? (
        <PopoverSurface className="permission-mode-menu" role="menu">
          {OPTIONS.map((item) => (
            <MenuOption
              className="permission-mode-option"
              data-mode={item.value}
              active={item.value === value}
              type="button"
              role="menuitemradio"
              aria-checked={item.value === value}
              key={item.value}
              onClick={() => {
                onChange(item.value);
                setOpen(false);
              }}
            >
              <span>
                <strong>{item.label}</strong>
                <small>{item.description}</small>
              </span>
              {item.value === value ? <Check size={13} aria-hidden="true" /> : null}
            </MenuOption>
          ))}
        </PopoverSurface>
      ) : null}
    </div>
  );
}
