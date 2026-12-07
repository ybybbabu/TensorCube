export type RuntimeMode = "default" | "text-only";

export interface RuntimeConfig {
  mode: RuntimeMode;
  endpoint: string;
  command: string;
  args: string;
  cwd: string;
}

export const RUNTIME_CONFIG_STORAGE_KEY = "runtime.config";

export const DEFAULT_RUNTIME_CONFIG: RuntimeConfig = {
  mode: "default",
  endpoint: "http://127.0.0.1:8085/acp",
  command: "cube",
  args: "acp --stdio --config config/config.yaml",
  cwd: "",
};

export function readRuntimeConfig(): RuntimeConfig {
  if (typeof window === "undefined") return DEFAULT_RUNTIME_CONFIG;
  const defaults = DEFAULT_RUNTIME_CONFIG;
  try {
    const stored = window.localStorage.getItem(RUNTIME_CONFIG_STORAGE_KEY);
    if (!stored) return defaults;
    const value = JSON.parse(stored) as Partial<RuntimeConfig>;
    return {
      mode: migrateMode(value.mode, defaults.mode),
      endpoint: stringValue(value.endpoint, defaults.endpoint),
      command: stringValue(value.command, defaults.command),
      args: typeof value.args === "string" ? value.args : defaults.args,
      cwd: typeof value.cwd === "string" ? value.cwd : defaults.cwd,
    };
  } catch {
    return DEFAULT_RUNTIME_CONFIG;
  }
}

// Legacy four-mode values collapse into the two-state switch: legacy WS
// remains the default full-capability transport; every ACP flavor (http,
// websocket, stdio) is text-only mode.
function migrateMode(mode: unknown, fallback: RuntimeMode): RuntimeMode {
  switch (mode) {
    case "default":
    case "text-only":
      return mode;
    case "legacy":
      return "default";
    case "acp-http":
    case "acp-websocket":
    case "acp-stdio":
      return "text-only";
    default:
      return fallback;
  }
}

export function storeRuntimeConfig(config: RuntimeConfig) {
  window.localStorage.setItem(RUNTIME_CONFIG_STORAGE_KEY, JSON.stringify(config));
}

function stringValue(value: unknown, fallback: string): string {
  return typeof value === "string" && value.trim() !== "" ? value : fallback;
}

function isRuntimeMode(mode: unknown): mode is RuntimeMode {
  return mode === "default" || mode === "text-only";
}
