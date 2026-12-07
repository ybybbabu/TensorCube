import { getBackendURL } from "./backendConfig";
import { getDesktopAcpBridge } from "./desktopAcp";
import type { RuntimeConfig } from "./runtimeConfig";

const probeTimeoutMs = 5000;

export type RuntimeConnectionProbe = (
  config: RuntimeConfig,
  accessToken: string,
) => Promise<void>;

export async function probeRuntimeConnection(
  config: RuntimeConfig,
  accessToken: string,
): Promise<void> {
  if (config.mode === "default") {
    await probeBackend(getBackendURL());
    return;
  }
  // Text-only mode: probe the desktop ACP bridge when present, else the
  // remote HTTP endpoint.
  if (getDesktopAcpBridge()) {
    await probeStdio(config);
    return;
  }
  await probeRemoteACP(config, accessToken);
}

export function connectionUnavailableMessage(config: RuntimeConfig) {
  return config.mode === "default" ? "Backend offline" : "Runtime offline";
}

async function probeBackend(baseURL: string) {
  const controller = new AbortController();
  const timeout = window.setTimeout(() => controller.abort(), probeTimeoutMs);
  try {
    const response = await fetch(`${baseURL}/healthz`, {
      method: "GET",
      cache: "no-store",
      signal: controller.signal,
    });
    if (!response.ok) {
      throw new Error(`health check returned ${response.status}`);
    }
  } finally {
    window.clearTimeout(timeout);
  }
}

async function probeRemoteACP(config: RuntimeConfig, accessToken: string) {
  const url = agentHealthURL(config.endpoint);
  const headers = accessToken ? { Authorization: `Bearer ${accessToken}` } : undefined;
  const controller = new AbortController();
  const timeout = window.setTimeout(() => {
    controller.abort();
  }, probeTimeoutMs);
  try {
    const response = await fetch(url, {
      method: "GET",
      headers,
      cache: "no-store",
      signal: controller.signal,
    });
    if (!response.ok) throw new Error(`runtime health check returned ${response.status}`);
  } finally {
    window.clearTimeout(timeout);
  }
}

async function probeStdio(config: RuntimeConfig) {
  const bridge = getDesktopAcpBridge();
  if (!bridge) {
    throw new Error("ACP stdio requires the desktop app");
  }
  const id = `health-${Date.now().toString(36)}`;
  let timeout = 0;
  try {
    await Promise.race([
      bridge.connect(id, {
        command: config.command,
        args: splitArgs(config.args),
        cwd: config.cwd || undefined,
      }),
      new Promise<never>((_, reject) => {
        timeout = window.setTimeout(
          () => reject(new Error("ACP stdio health check timed out")),
          probeTimeoutMs,
        );
      }),
    ]);
  } finally {
    window.clearTimeout(timeout);
    await bridge.close(id).catch(() => undefined);
  }
}

function agentHealthURL(endpoint: string) {
  const url = new URL(endpoint);
  if (url.protocol === "ws:") url.protocol = "http:";
  if (url.protocol === "wss:") url.protocol = "https:";
  const path = url.pathname.replace(/\/+$/, "");
  url.pathname = path === "/acp" || path === "/acp/ws" || path === ""
    ? "/acp/healthz"
    : `${path}/healthz`;
  url.search = "";
  return url.toString();
}

function splitArgs(value: string) {
  return value.match(/(?:[^\s"]+|"[^"]*")+/g)?.map((part) => part.replace(/^"|"$/g, "")) ?? [];
}
