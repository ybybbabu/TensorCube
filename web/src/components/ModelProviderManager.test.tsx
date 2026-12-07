import "@testing-library/jest-dom/vitest";
import { cleanup, render, screen, fireEvent, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ModelProviderManager } from "./ModelProviderManager";
import { MODEL_PROVIDERS_STORAGE_KEY, type ModelProviderConfig } from "../client/modelProviderClient";

const baseProvider: ModelProviderConfig = {
  id: "provider-1",
  name: "内网网关",
  protocol: "openai-responses",
  baseUrl: "http://gateway.test/v1",
  apiKey: "sk-test",
  models: [
    // Fully configured by the user: nothing from the catalog may overwrite this.
    { id: "glm-5.3", reasoningEffort: "high", maxContextTokens: 900000, maxOutputTokens: 65536, inputPricePerMillion: 1, outputPricePerMillion: 2 },
    // Partially configured: only the missing fields come from discovery.
    { id: "kimi-k3", maxOutputTokens: 32768 },
  ],
};

const defaultModel = {
  providerId: "",
  modelId: "",
  reasoningEffort: "",
  isSaving: false,
  status: "",
  onChange: vi.fn(),
  onSave: vi.fn(async () => true),
};

function jsonResponse(body: unknown) {
  return { ok: true, status: 200, text: async () => "", json: async () => body };
}

beforeEach(() => {
  window.localStorage.setItem(MODEL_PROVIDERS_STORAGE_KEY, JSON.stringify([baseProvider]));
});

afterEach(() => {
  cleanup();
  window.localStorage.clear();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test("discover 保留已配置模型的参数，仅新增模型使用目录值", async () => {
  // The mount effect also calls loadModelProviders; serve an empty list there
  // so the localStorage-seeded state stays in place.
  let call = 0;
  vi.stubGlobal("fetch", vi.fn().mockImplementation(async () => {
    call += 1;
    if (call === 1) return jsonResponse({ items: [] });
    return jsonResponse({
      models: [
        // The catalog knows nothing about the user's reasoning/pricing choices.
        { id: "glm-5.3", name: "GLM 5.3" },
        { id: "kimi-k3", name: "Kimi K3", max_context_tokens: 256000, max_output_tokens: 8192 },
        { id: "glm-5.4", name: "GLM 5.4", max_context_tokens: 900000 },
      ],
    });
  }));

  render(<ModelProviderManager accessToken="token" defaultModel={defaultModel} />);
  fireEvent.click(screen.getByRole("button", { name: /Discover models/ }));
  await waitFor(() => expect(screen.getByText("Models discovered. Save provider to persist.")).toBeInTheDocument());

  const glmRow = screen.getByDisplayValue("glm-5.3").closest(".model-definition-row") as HTMLElement;
  const glmEffort = glmRow.querySelector('select[aria-label="Reasoning effort"]') as HTMLSelectElement;
  expect(glmEffort.value).toBe("high");
  const glmContext = glmRow.querySelector('input[aria-label="Context window"]') as HTMLInputElement;
  expect(glmContext.value).toBe("900000");
  const glmMaxOutput = glmRow.querySelector('input[aria-label="Max output tokens"]') as HTMLInputElement;
  expect(glmMaxOutput.value).toBe("65536");
  const glmInputPrice = glmRow.querySelector('input[aria-label="Input price"]') as HTMLInputElement;
  expect(glmInputPrice.value).toBe("1");

  // kimi-k3 keeps its configured max output but fills context from the catalog.
  const kimiRow = screen.getByDisplayValue("kimi-k3").closest(".model-definition-row") as HTMLElement;
  const kimiContext = kimiRow.querySelector('input[aria-label="Context window"]') as HTMLInputElement;
  expect(kimiContext.value).toBe("256000");
  const kimiMaxOutput = kimiRow.querySelector('input[aria-label="Max output tokens"]') as HTMLInputElement;
  expect(kimiMaxOutput.value).toBe("32768");

  // New model appears with catalog values.
  const glm54Row = screen.getByDisplayValue("glm-5.4").closest(".model-definition-row") as HTMLElement;
  expect(glm54Row).not.toBeNull();
});

test("discover 后保存会把合并结果持久化", async () => {
  let call = 0;
  vi.stubGlobal("fetch", vi.fn().mockImplementation(async () => {
    call += 1;
    if (call === 1) return jsonResponse({ items: [] });
    if (call === 2) return jsonResponse({ models: [{ id: "glm-5.3" }] });
    return jsonResponse({
      id: "provider-1",
      name: "内网网关",
      protocol: "openai-responses",
      base_url: "http://gateway.test/v1",
      api_key: "sk-test",
      models: [
        { id: "glm-5.3", reasoning_effort: "high", max_output_tokens: 65536 },
      ],
    });
  }));

  render(<ModelProviderManager accessToken="token" defaultModel={defaultModel} />);
  fireEvent.click(screen.getByRole("button", { name: /Discover models/ }));
  await waitFor(() => expect(screen.getByText("Models discovered. Save provider to persist.")).toBeInTheDocument());
  fireEvent.click(screen.getByRole("button", { name: /Save provider/ }));
  await waitFor(() => expect(screen.getByText("Saved")).toBeInTheDocument());

  // The provider persisted through the shared store keeps the user's settings.
  const persisted = JSON.parse(window.localStorage.getItem(MODEL_PROVIDERS_STORAGE_KEY) ?? "[]") as ModelProviderConfig[];
  const glm = persisted[0]?.models.find((model) => model.id === "glm-5.3");
  expect(glm?.reasoningEffort).toBe("high");
  expect(glm?.maxOutputTokens).toBe(65536);
});
