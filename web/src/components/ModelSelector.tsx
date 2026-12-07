import { Check, ChevronDown, Gauge } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { ModelProviderConfig } from "../client/modelProviderClient";
import { MenuOption, PopoverSurface, ScrollArea } from "./ui";

const REASONING_LEVELS = [
  { value: "low", label: "轻度" },
  { value: "medium", label: "中" },
  { value: "high", label: "高" },
  { value: "xhigh", label: "最高" },
] as const;

interface ModelSelectorProps {
  providers: ModelProviderConfig[];
  providerId: string;
  modelId: string;
  reasoningEffort: string;
  disabled?: boolean;
  ariaLabel?: string;
  /** Preferred popup direction; forms use "bottom" so the menu opens below the trigger. */
  placement?: "top" | "bottom";
  onChange(providerId: string, modelId: string, reasoningEffort: string): void;
}

export function ModelSelector({
  providers,
  providerId,
  modelId,
  reasoningEffort,
  disabled = false,
  ariaLabel = "Model selector",
  placement = "top",
  onChange,
}: ModelSelectorProps) {
  const [open, setOpen] = useState(false);
  const [menuProviderId, setMenuProviderId] = useState(providerId);
  const [providerMenuOpen, setProviderMenuOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const provider = providers.find((item) => item.id === providerId);
  const menuProvider = providers.find((item) => item.id === menuProviderId) ?? providers[0];
  const selectedModel = provider?.models.find((item) => item.id === modelId);
  const configuredReasoningIndex = REASONING_LEVELS.findIndex((item) => item.value === reasoningEffort);
  const selectedReasoningIndex = configuredReasoningIndex >= 0 ? configuredReasoningIndex : 1;
  const reasoningLabel = REASONING_LEVELS[selectedReasoningIndex]?.label;
  const displayModel = selectedModel?.name || selectedModel?.id || modelId || "选择模型";
  const displaySelection = displayModel === "选择模型" ? displayModel : `${displayModel} · ${reasoningLabel}`;

  useEffect(() => {
    if (!open) return;
    const dismiss = (event: PointerEvent) => {
      const target = event.target;
      // The menu can be portaled to document.body (outside rootRef), so a
      // click inside it must not dismiss; detect its surface via the
      // closest popover ancestor.
      if (target instanceof Node && rootRef.current?.contains(target)) return;
      if (target instanceof Element && target.closest(".ui-popover-fixed")) return;
      setOpen(false);
    };
    document.addEventListener("pointerdown", dismiss);
    return () => document.removeEventListener("pointerdown", dismiss);
  }, [open]);

  useEffect(() => {
    if (!open) { setMenuProviderId(providerId); setProviderMenuOpen(false); }
  }, [open, providerId]);

  const selectModel = (nextModelId: string) => {
    const nextModel = menuProvider?.models.find((item) => item.id === nextModelId);
    onChange(menuProvider?.id ?? "", nextModelId, nextModel?.reasoningEffort || "medium");
  };

  const changeReasoning = (index: number) => {
    if (!providerId || !modelId) return;
    onChange(providerId, modelId, REASONING_LEVELS[index]?.value ?? "medium");
  };

  return (
    <div className="model-selector" ref={rootRef}>
      <button
        className="model-selector-trigger"
        type="button"
        aria-label={ariaLabel}
        aria-expanded={open}
        aria-haspopup="dialog"
        title={displaySelection}
        disabled={disabled || providers.length === 0}
        onClick={() => setOpen((current) => !current)}
      >
        <span>{displaySelection}</span>
        <ChevronDown size={13} aria-hidden="true" />
      </button>
      {open ? (
        <PopoverSurface className="model-selector-menu" anchorRef={rootRef} placement={placement} role="dialog" aria-label={ariaLabel}>
          <div className="model-selector-provider-row">
            <button
              className="model-selector-provider-chip"
              type="button"
              aria-haspopup="menu"
              aria-expanded={providerMenuOpen}
              title="切换供应商"
              onMouseEnter={() => setProviderMenuOpen(true)}
              onFocus={() => setProviderMenuOpen(true)}
              onClick={() => setProviderMenuOpen((current) => !current)}
            >
              <span>{menuProvider?.name || menuProvider?.id || "选择供应商"}</span>
              <ChevronDown size={12} aria-hidden="true" />
            </button>
            {providerMenuOpen ? <div className="model-selector-provider-popover" role="menu" onMouseLeave={() => setProviderMenuOpen(false)}>
              {providers.map((item) => (
                <MenuOption
                  className="model-selector-option"
                  active={item.id === menuProvider?.id}
                  type="button"
                  role="menuitemradio"
                  key={item.id}
                  onClick={() => { setMenuProviderId(item.id); setProviderMenuOpen(false); }}
                >
                  <span>{item.name || item.id}</span>
                  {item.id === providerId ? <Check size={13} aria-hidden="true" /> : null}
                </MenuOption>
              ))}
            </div> : null}
          </div>
          <ScrollArea className="model-selector-models" ariaLabel="模型列表">
            {menuProvider?.models.length ? menuProvider.models.map((item) => (
              <MenuOption
                className="model-selector-option"
                active={item.id === modelId && menuProvider.id === providerId}
                type="button"
                key={item.id}
                onClick={() => selectModel(item.id)}
              >
                <span>{item.name || item.id}</span>
                {item.id === modelId && menuProvider.id === providerId ? <Check size={13} aria-hidden="true" /> : null}
              </MenuOption>
            )) : <span className="model-selector-empty">暂无模型</span>}
          </ScrollArea>
          <div className="model-selector-reasoning">
            <div className="model-selector-reasoning-header">
              <span><Gauge size={13} aria-hidden="true" />推理强度</span>
              <strong>{REASONING_LEVELS[selectedReasoningIndex]?.label}</strong>
            </div>
            <input
              aria-label="推理强度"
              type="range"
              min="0"
              max={REASONING_LEVELS.length - 1}
              step="1"
              value={selectedReasoningIndex}
              disabled={!providerId || !modelId}
              onChange={(event) => changeReasoning(Number(event.target.value))}
            />
            <div className="model-selector-reasoning-labels">
              {REASONING_LEVELS.map((item) => <span key={item.value}>{item.label}</span>)}
            </div>
          </div>
        </PopoverSurface>
      ) : null}
    </div>
  );
}
