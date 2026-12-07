import { Cable } from "lucide-react";
import type { RuntimeConfig, RuntimeMode } from "../client/runtimeConfig";

interface RuntimePickerProps {
  value: RuntimeConfig;
  desktop: boolean;
  onChange(value: RuntimeConfig): void;
}

export function RuntimePicker({ value, desktop, onChange }: RuntimePickerProps) {
  const set = <K extends keyof RuntimeConfig>(key: K, next: RuntimeConfig[K]) => {
    onChange({ ...value, [key]: next });
  };
  return (
    <section className="runtime-picker" aria-label="Agent runtime">
      <div className="panel-heading">
        <Cable size={18} aria-hidden="true" />
        <h2>Agent runtime</h2>
      </div>
      <label>
        <span>Connection</span>
        <select value={value.mode} onChange={(event) => set("mode", event.target.value as RuntimeMode)}>
          <option value="default">默认（全功能：语音 + 文本）</option>
          <option value="text-only">仅文本（ACP 接入{desktop ? "，桌面可用本地进程" : ""}）</option>
        </select>
      </label>
      {value.mode === "text-only" && !desktop ? (
        <label>
          <span>ACP endpoint</span>
          <input value={value.endpoint} onChange={(event) => set("endpoint", event.target.value)} />
        </label>
      ) : null}
      {value.mode === "text-only" ? (
        <label>
          <span>Working directory</span>
          <input value={value.cwd} onChange={(event) => set("cwd", event.target.value)} placeholder="Runtime workspace path" />
        </label>
      ) : null}
      {value.mode === "text-only" && desktop ? (
        <>
          <label>
            <span>Command</span>
            <input value={value.command} onChange={(event) => set("command", event.target.value)} />
          </label>
          <label>
            <span>Arguments</span>
            <input value={value.args} onChange={(event) => set("args", event.target.value)} />
          </label>
        </>
      ) : null}
    </section>
  );
}
