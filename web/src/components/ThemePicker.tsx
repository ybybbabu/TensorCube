import { Palette } from "lucide-react";
import { themes, type ThemeId } from "../theme";

interface ThemePickerProps {
  value: ThemeId;
  compact?: boolean;
  onChange(theme: ThemeId): void;
}

export function ThemePicker({ value, compact = false, onChange }: ThemePickerProps) {
  return (
    <fieldset className="theme-picker" data-compact={compact}>
      <legend className={compact ? "sr-only" : undefined}>
        <Palette size={15} aria-hidden="true" />
        Theme
      </legend>
      <div className="theme-options" role="radiogroup" aria-label="Theme">
        {themes.map((theme) => (
          <button
            className="theme-option"
            data-theme-option={theme.id}
            data-selected={value === theme.id}
            key={theme.id}
            type="button"
            role="radio"
            aria-checked={value === theme.id}
            aria-label={theme.label}
            title={theme.label}
            onClick={() => onChange(theme.id)}
          >
            <span className="theme-swatch" aria-hidden="true">
              <i />
              <i />
            </span>
            {compact ? null : <span>{theme.label}</span>}
          </button>
        ))}
      </div>
    </fieldset>
  );
}
