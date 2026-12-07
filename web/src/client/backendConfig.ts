interface ViteImportMeta {
  env?: {
    VITE_AGENT_API_URL?: string;
  };
}

interface DesktopRuntimeWindow extends Window {
  desktopBridge?: {
    serverURL?: string;
    acp?: unknown;
  };
}

export const DEFAULT_BACKEND_URL = "http://127.0.0.1:8085";

export function getBackendURL() {
  const desktopURL = typeof window === "undefined"
    ? undefined
    : (window as DesktopRuntimeWindow).desktopBridge?.serverURL;
  const buildTimeURL = (import.meta as ViteImportMeta).env?.VITE_AGENT_API_URL;

  return resolveBackendURL(desktopURL, buildTimeURL);
}

export function resolveBackendURL(
  runtimeURL?: string,
  buildTimeURL?: string,
) {
  return normalizeBackendURL(runtimeURL)
    ?? normalizeBackendURL(buildTimeURL)
    ?? DEFAULT_BACKEND_URL;
}

function normalizeBackendURL(value?: string) {
  const candidate = value?.trim();
  if (!candidate) return undefined;

  try {
    const url = new URL(candidate);
    if (url.protocol !== "http:" && url.protocol !== "https:") {
      return undefined;
    }
    return url.toString().replace(/\/+$/, "");
  } catch {
    return undefined;
  }
}
