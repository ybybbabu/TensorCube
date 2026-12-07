import { describe, expect, it } from "vitest";
import { DEFAULT_RUNTIME_CONFIG, readRuntimeConfig, RUNTIME_CONFIG_STORAGE_KEY } from "../client/runtimeConfig";

describe("runtime config", () => {
  it("defaults to the full-capability transport", () => {
    window.localStorage.removeItem(RUNTIME_CONFIG_STORAGE_KEY);
    expect(readRuntimeConfig()).toMatchObject({
      mode: "default",
    });
  });

  it("keeps the ACP endpoint for text-only mode", () => {
    window.localStorage.removeItem(RUNTIME_CONFIG_STORAGE_KEY);
    expect(DEFAULT_RUNTIME_CONFIG.endpoint).toBe("http://127.0.0.1:8085/acp");
  });

  it("migrates legacy four-mode values into the two-state switch", () => {
    window.localStorage.setItem(RUNTIME_CONFIG_STORAGE_KEY, JSON.stringify({
      ...DEFAULT_RUNTIME_CONFIG,
      mode: "legacy",
    }));
    expect(readRuntimeConfig().mode).toBe("default");

    window.localStorage.setItem(RUNTIME_CONFIG_STORAGE_KEY, JSON.stringify({
      ...DEFAULT_RUNTIME_CONFIG,
      mode: "acp-websocket",
    }));
    expect(readRuntimeConfig().mode).toBe("text-only");

    window.localStorage.setItem(RUNTIME_CONFIG_STORAGE_KEY, JSON.stringify({
      ...DEFAULT_RUNTIME_CONFIG,
      mode: "acp-stdio",
    }));
    expect(readRuntimeConfig().mode).toBe("text-only");
  });

  it("falls back to default for unknown stored modes", () => {
    window.localStorage.setItem(RUNTIME_CONFIG_STORAGE_KEY, JSON.stringify({
      ...DEFAULT_RUNTIME_CONFIG,
      mode: "nonsense",
    }));
    expect(readRuntimeConfig().mode).toBe("default");
  });
});
